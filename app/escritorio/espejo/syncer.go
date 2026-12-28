// Bucle de sincronización con el NAS: manifiestos, descargas, SSE y sondeo.
package espejo

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const nasSSEIdleTimeout = 60 * time.Second

type hashMismatchError struct {
	hash string
}

func (e *hashMismatchError) Error() string {
	return fmt.Sprintf("el hash no coincide para el paquete %s", e.hash)
}

type nasError struct {
	err error
}

func (e *nasError) Error() string { return e.err.Error() }
func (e *nasError) Unwrap() error { return e.err }

type diskError struct {
	err error
}

func (e *diskError) Error() string { return fmt.Sprintf("error de disco: %v", e.err) }
func (e *diskError) Unwrap() error { return e.err }

// objectGoneError es un 404 del NAS para un paquete o fichero web: el NAS
// responde, pero ese objeto ya no está en la versión que sirve.
type objectGoneError struct {
	msg string
}

func (e *objectGoneError) Error() string { return e.msg }

func sleepCtx(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func (m *Mirror) triggerSync() {
	select {
	case m.syncCh <- struct{}{}:
	default:
	}
}

func (m *Mirror) pollInterval() time.Duration {
	if atomic.LoadInt32(&m.sseConnected) == 1 {
		return 10 * m.poll
	}
	return m.poll
}

func (m *Mirror) syncLoop(ctx context.Context) {
	m.cleanTemps()
	m.triggerSync()
	primero := true
	for {
		interval := m.pollInterval()
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-m.syncCh:
			timer.Stop()
			if ctx.Err() == nil {
				m.syncOnce(ctx)
				if primero {
					primero = false
					m.reanudarPrecargaTrasArranque()
				}
			}
		case <-timer.C:
			if ctx.Err() == nil {
				m.syncOnce(ctx)
				if primero {
					primero = false
					m.reanudarPrecargaTrasArranque()
				}
			}
		}
	}
}

// reanudarPrecargaTrasArranque lanza la precarga si ya hay catálogo en disco y
// no hay ninguna en marcha: al reiniciar con la misma versión no cambia el
// catálogo, así que nadie más la arrancaría.
func (m *Mirror) reanudarPrecargaTrasArranque() {
	m.mu.RLock()
	cat := m.catalog
	m.mu.RUnlock()
	if cat.Version == "" {
		return
	}
	m.thumbMu.Lock()
	idle := m.thumbCancel == nil
	m.thumbMu.Unlock()
	if idle {
		m.startThumbPreload(cat)
	}
}

func (m *Mirror) syncOnce(ctx context.Context) {
	m.mu.RLock()
	curCatVer := m.catalog.Version
	curWebVer := m.web.Version
	curCatRaw := m.catalogRaw
	curCat := m.catalog
	curWebRaw := m.webRaw
	curWeb := m.web
	m.mu.RUnlock()

	newCatRaw, newCat, catChanged, err := m.fetchCatalogManifest(ctx, curCatVer)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		m.markContactFailed(err)
		return
	}
	newWebRaw, newWeb, webChanged, err := m.fetchWebManifest(ctx, curWebVer)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		m.markContactFailed(err)
		return
	}

	if !catChanged && !webChanged {
		if !m.objectsChecked && m.faltanObjetos(curCat, curWeb) {
			// Sigue como una descarga normal de los objetos que falten, sin
			// cambiar de versión ni difundir eventos.
		} else {
			m.objectsChecked = true
			m.updateStatus(func(s *status) {
				s.NAS = "conectado"
				s.Error = ""
				s.Pending = 0
				s.LastContact = nowRFC3339()
			})
			m.reanudarPrecargaSiPendiente(curCat)
			return
		}
	}

	targetCatRaw, targetCat := curCatRaw, curCat
	if catChanged {
		targetCatRaw, targetCat = newCatRaw, newCat
	}
	targetWebRaw, targetWeb := curWebRaw, curWeb
	if webChanged {
		targetWebRaw, targetWeb = newWebRaw, newWeb
	}

	webHashes := make([]string, 0, len(targetWeb.Files))
	paths := make([]string, 0, len(targetWeb.Files))
	for p := range targetWeb.Files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		if h := targetWeb.Files[p]; h != "" {
			webHashes = append(webHashes, h)
		}
	}
	type downloadGroup struct {
		hashes []string
		web    bool
	}
	groups := []downloadGroup{
		{hashes: manifestRefs(targetCat, "top")},
		{hashes: webHashes, web: true},
		{hashes: manifestRefs(targetCat, "details")},
		{hashes: manifestRefs(targetCat, "health")},
		{hashes: manifestRefs(targetCat, "people")},
		{hashes: manifestRefs(targetCat, "casts")},
		{hashes: manifestRefs(targetCat, "children")},
		{hashes: manifestRefs(targetCat, "credits")},
		{hashes: manifestRefs(targetCat, "fullcasts")},
	}
	seen := make(map[string]struct{})
	var phases []downloadGroup
	total := 0
	for _, group := range groups {
		var phase []string
		for _, hash := range group.hashes {
			if hash == "" {
				continue
			}
			if _, ok := seen[hash]; ok {
				continue
			}
			seen[hash] = struct{}{}
			if m.objectExists(hash) {
				continue
			}
			phase = append(phase, hash)
		}
		if len(phase) > 0 {
			phases = append(phases, downloadGroup{hashes: phase, web: group.web})
			total += len(phase)
		}
	}

	m.updateStatus(func(s *status) {
		s.NAS = "sincronizando"
		s.Error = ""
		s.Pending = total
		s.LastContact = nowRFC3339()
	})

	remaining := int64(total)
	for _, phase := range phases {
		if err := m.downloadPhase(ctx, phase.hashes, phase.web, &remaining); err != nil {
			if ctx.Err() != nil {
				return
			}
			var diskErr *diskError
			var mismatch *hashMismatchError
			var gone *objectGoneError
			switch {
			case errors.As(err, &diskErr):
				m.updateStatus(func(s *status) {
					s.NAS = "conectado"
					s.Error = diskErr.Error()
				})
			case errors.As(err, &mismatch):
				m.updateStatus(func(s *status) {
					s.NAS = "conectado"
					s.Error = mismatch.Error()
				})
			case errors.As(err, &gone):
				m.updateStatus(func(s *status) {
					s.NAS = "conectado"
					s.Error = gone.Error()
				})
			default:
				m.markContactFailed(err)
			}
			return
		}
	}

	if err := m.saveActual(targetCatRaw, targetWebRaw); err != nil {
		diskErr := &diskError{err: fmt.Errorf("escribiendo actual.json: %w", err)}
		m.updateStatus(func(s *status) {
			s.NAS = "conectado"
			s.Error = diskErr.Error()
		})
		return
	}
	m.objectsChecked = true

	changedVersion := targetCat.Version != curCatVer
	changedWeb := targetWeb.Version != curWebVer

	m.mu.Lock()
	oldStatus := m.status
	oldCat := m.catalog
	oldWeb := m.web
	if changedVersion {
		m.prevChunks = m.currentChunks
		m.prevCatalogObjects = catalogChunkSet(oldCat)
	}
	if changedWeb {
		m.prevWebObjects = webHashSet(oldWeb)
	}
	m.catalogRaw = append([]byte(nil), targetCatRaw...)
	m.catalog = targetCat
	m.webRaw = append([]byte(nil), targetWebRaw...)
	m.web = targetWeb
	m.currentChunks = catalogChunkSet(targetCat)
	m.currentObjects = objectSet(targetCat, targetWeb)
	m.status.Version = targetCat.Version
	m.status.Web = targetWeb.Version
	m.status.NAS = "conectado"
	m.status.Error = ""
	m.status.Pending = 0
	m.status.LastContact = nowRFC3339()
	if changedVersion {
		m.status.Thumbnails = thumbProgress{}
	}
	newStatus := m.status
	m.mu.Unlock()

	if changedVersion {
		m.broadcastUrgent("event: version\ndata: " + targetCat.Version + "\n\n")
	}
	if changedWeb {
		m.broadcastUrgent("event: web\ndata: " + targetWeb.Version + "\n\n")
	}
	if newStatus != oldStatus {
		m.broadcastEstado()
	}

	m.pruneGzipCache(targetCat.Version, curCatVer, targetWeb, curWeb)
	m.cleanupAfterSwitch()
	if changedVersion {
		m.cancelThumbPreload()
		m.startThumbPreload(targetCat)
	}
}

func (m *Mirror) fetchCatalogManifest(ctx context.Context, currentVersion string) ([]byte, catalogManifest, bool, error) {
	raw, changed, err := m.fetchManifestRaw(ctx, "/api/biblioteca/sync/manifest", currentVersion)
	if err != nil || !changed {
		return raw, catalogManifest{}, false, err
	}
	var man catalogManifest
	if err := json.Unmarshal(raw, &man); err != nil {
		return nil, catalogManifest{}, false, &nasError{err: fmt.Errorf("manifiesto del catálogo no válido: %w", err)}
	}
	if man.Version == "" {
		return nil, catalogManifest{}, false, &nasError{err: fmt.Errorf("manifiesto del catálogo sin versión")}
	}
	if man.Version == currentVersion {
		return raw, man, false, nil
	}
	return raw, man, true, nil
}

func (m *Mirror) fetchWebManifest(ctx context.Context, currentVersion string) ([]byte, webManifest, bool, error) {
	raw, changed, err := m.fetchManifestRaw(ctx, "/web/manifest.json", currentVersion)
	if err != nil || !changed {
		return raw, webManifest{}, false, err
	}
	var man webManifest
	if err := json.Unmarshal(raw, &man); err != nil {
		return nil, webManifest{}, false, &nasError{err: fmt.Errorf("manifiesto de la web no válido: %w", err)}
	}
	if man.Version == "" {
		return nil, webManifest{}, false, &nasError{err: fmt.Errorf("manifiesto de la web sin versión")}
	}
	if man.Version == currentVersion {
		return raw, man, false, nil
	}
	return raw, man, true, nil
}

func (m *Mirror) fetchManifestRaw(ctx context.Context, urlPath, currentVersion string) (raw []byte, changed bool, err error) {
	defer func() {
		m.lastPollOK.Store(err == nil)
	}()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.nasURL(urlPath), nil)
	if err != nil {
		return nil, false, &nasError{err: err}
	}
	if currentVersion != "" {
		req.Header.Set("If-None-Match", `"`+currentVersion+`"`)
	}
	resp, err := m.client.Do(req)
	if err != nil {
		return nil, false, &nasError{err: err}
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified {
		m.recordContactSuccess()
		return nil, false, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, false, &nasError{err: fmt.Errorf("%s respondió %s", urlPath, resp.Status)}
	}
	raw, err = readResponseBody(resp)
	if err != nil {
		return nil, false, &nasError{err: err}
	}
	m.recordContactSuccess()
	return raw, true, nil
}

func (m *Mirror) downloadPhase(ctx context.Context, hashes []string, web bool, remaining *int64) error {
	if len(hashes) == 0 {
		return nil
	}
	phaseCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	jobs := make(chan string)
	workers := m.parallel
	if workers > len(hashes) {
		workers = len(hashes)
	}
	if workers < 1 {
		workers = 1
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	var firstErr error
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			for hash := range jobs {
				if phaseCtx.Err() != nil {
					continue
				}
				if err := m.fetchObject(phaseCtx, hash, web); err != nil {
					mu.Lock()
					if firstErr == nil {
						firstErr = err
						cancel()
					}
					mu.Unlock()
					continue
				}
				n := atomic.AddInt64(remaining, -1)
				m.updateStatus(func(s *status) { s.Pending = int(n) })
			}
		}()
	}
feed:
	for _, hash := range hashes {
		select {
		case <-phaseCtx.Done():
			break feed
		case jobs <- hash:
		}
	}
	close(jobs)
	wg.Wait()
	return firstErr
}

// fetchObject baja un objeto (paquete o fichero web), comprueba su hash y lo
// guarda. Reintenta una vez si el hash no cuadra y 3 veces con espera ante
// fallos de red.
func (m *Mirror) fetchObject(ctx context.Context, hash string, web bool) error {
	if m.objectExists(hash) {
		return nil
	}
	backoffs := []time.Duration{time.Second, 3 * time.Second, 9 * time.Second}
	retry := 0
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var lastMismatch error
		var lastNet error
		for hashTry := 0; hashTry < 2; hashTry++ {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			data, plain, err := m.getObject(ctx, hash, web)
			if err != nil {
				var gone *objectGoneError
				if errors.As(err, &gone) {
					return err
				}
				lastNet = err
				break
			}
			m.recordContactSuccess()
			if sha256Hex(plain) == hash {
				if err := m.storeObject(hash, data); err != nil {
					return &diskError{err: err}
				}
				return nil
			}
			lastMismatch = &hashMismatchError{hash: hash}
		}
		if lastMismatch != nil && lastNet == nil {
			return lastMismatch
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if retry >= len(backoffs) {
			if lastNet != nil {
				return &nasError{err: lastNet}
			}
			if web {
				return fmt.Errorf("no se pudo bajar el fichero web %s", hash)
			}
			return fmt.Errorf("no se pudo bajar el paquete %s", hash)
		}
		wait := backoffs[retry]
		retry++
		if !sleepCtx(ctx, wait) {
			return ctx.Err()
		}
	}
}

// getObject devuelve los bytes que se guardan en disco y el contenido plano
// para comprobar el hash.
func (m *Mirror) getObject(ctx context.Context, hash string, web bool) (stored, plain []byte, err error) {
	if !validPathPart(hash) {
		return nil, nil, fmt.Errorf("hash no válido: %q", hash)
	}
	if web {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.nasURL("/web/file/"+hash), nil)
		if err != nil {
			return nil, nil, err
		}
		req.Header.Set("Accept-Encoding", "identity")
		resp, err := m.client.Do(req)
		if err != nil {
			return nil, nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusNotFound {
			return nil, nil, &objectGoneError{msg: fmt.Sprintf("fichero web %s respondió %s", hash, resp.Status)}
		}
		if resp.StatusCode != http.StatusOK {
			return nil, nil, fmt.Errorf("fichero web %s respondió %s", hash, resp.Status)
		}
		body, err := readResponseBody(resp)
		if err != nil {
			return nil, nil, err
		}
		return body, body, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.nasURL("/api/biblioteca/sync/chunk/"+hash), nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Accept-Encoding", "gzip")
	resp, err := m.client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil, &objectGoneError{msg: fmt.Sprintf("chunk %s respondió %s", hash, resp.Status)}
	}
	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("chunk %s respondió %s", hash, resp.Status)
	}
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, nil, err
	}
	if strings.EqualFold(resp.Header.Get("Content-Encoding"), "gzip") {
		plain, err = gunzipBytes(raw)
		if err != nil {
			// Cuerpo gzip roto: se trata como hash que no cuadra (reintento inmediato una vez).
			return raw, nil, nil
		}
		return raw, plain, nil
	}
	plain = raw
	stored, err = gzipBytes(raw, gzip.DefaultCompression)
	if err != nil {
		return nil, nil, err
	}
	return stored, plain, nil
}

func (m *Mirror) nasSSELoop(ctx context.Context) {
	backoff := time.Second
	for {
		if ctx.Err() != nil {
			return
		}
		connected, err := m.consumeNASSSE(ctx)
		atomic.StoreInt32(&m.sseConnected, 0)
		if ctx.Err() != nil {
			return
		}
		if connected {
			backoff = time.Second
			// Despertar al sincronizador para que pase a sondear cada Poll.
			m.triggerSync()
		}
		if err != nil && !connected && !errors.Is(err, context.Canceled) && !m.lastPollOK.Load() {
			m.markContactFailed(err)
		}
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		if backoff < maxBackoff {
			backoff *= 2
			if backoff > maxBackoff {
				backoff = maxBackoff
			}
		}
	}
}

type sseRead struct {
	line string
	err  error
}

func (m *Mirror) consumeNASSSE(ctx context.Context) (bool, error) {
	connCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(connCtx, http.MethodGet, m.nasURL("/api/biblioteca/sync/events"), nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Cache-Control", "no-cache")
	resp, err := m.sseClient.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("/api/biblioteca/sync/events respondió %s", resp.Status)
	}
	atomic.StoreInt32(&m.sseConnected, 1)
	m.recordContactSuccess()

	reads := make(chan sseRead, 16)
	go func() {
		reader := bufio.NewReader(resp.Body)
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				select {
				case reads <- sseRead{err: err}:
				case <-connCtx.Done():
				}
				return
			}
			select {
			case reads <- sseRead{line: line}:
			case <-connCtx.Done():
				return
			}
		}
	}()

	idle := time.NewTimer(nasSSEIdleTimeout)
	defer idle.Stop()
	resetIdle := func() {
		if !idle.Stop() {
			select {
			case <-idle.C:
			default:
			}
		}
		idle.Reset(nasSSEIdleTimeout)
	}

	var event, data string
	for {
		select {
		case <-ctx.Done():
			return true, ctx.Err()
		case msg := <-reads:
			if msg.err != nil {
				if ctx.Err() != nil {
					return true, ctx.Err()
				}
				return true, msg.err
			}
			resetIdle()
			line := strings.TrimRight(msg.line, "\r\n")
			if line == "" {
				if event == "version" && data != "" && data != m.currentCatalogVersion() {
					m.triggerSync()
				}
				event, data = "", ""
				continue
			}
			if strings.HasPrefix(line, ":") {
				continue
			}
			field, value, found := strings.Cut(line, ":")
			if !found {
				field, value = line, ""
			} else {
				value = strings.TrimPrefix(value, " ")
			}
			switch field {
			case "event":
				event = value
			case "data":
				if data == "" {
					data = value
				} else {
					data += "\n" + value
				}
			}
		case <-idle.C:
			return true, fmt.Errorf("SSE del NAS sin datos en %v", nasSSEIdleTimeout)
		}
	}
}
