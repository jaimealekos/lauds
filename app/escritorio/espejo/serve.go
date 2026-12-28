// Rutas HTTP locales del espejo: web, manifiesto, paquetes, SSE y pasarela.
package espejo

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed pagina_inicio.html
var paginaInicio []byte

const (
	chunkMaxAge       = 31536000
	ssePingPeriod     = 25 * time.Second
	estadoMinInterval = 250 * time.Millisecond
)

type handler struct {
	m *Mirror
}

func (h handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.m.serveHTTP(w, r)
}

// hostEsLocal dice si host es la dirección de la propia pasarela, con el
// puerto real en el que escucha.
func (m *Mirror) hostEsLocal(host string) bool {
	if m.localHost == "" {
		return false
	}
	if strings.EqualFold(host, m.localHost) {
		return true
	}
	_, port, err := net.SplitHostPort(m.localHost)
	if err != nil {
		return false
	}
	return strings.EqualFold(host, net.JoinHostPort("localhost", port))
}

// origenEsLocal dice si una cabecera Origin apunta a la propia pasarela.
func (m *Mirror) origenEsLocal(origin string) bool {
	analizada, err := url.Parse(origin)
	if err != nil || analizada.Host == "" {
		return false
	}
	if analizada.Scheme != "http" && analizada.Scheme != "https" {
		return false
	}
	return m.hostEsLocal(analizada.Host)
}

// peticionPermitida rechaza los cruces de origen en métodos que modifican:
// Sec-Fetch-Site cross-site o un Origin que no sea la propia pasarela.
func (m *Mirror) peticionPermitida(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	if strings.EqualFold(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")), "cross-site") {
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" && !m.origenEsLocal(origin) {
		return false
	}
	return true
}

func (m *Mirror) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if !m.hostEsLocal(r.Host) {
		writeJSONError(w, http.StatusForbidden, "Host no permitido")
		return
	}
	if !m.peticionPermitida(r) {
		writeJSONError(w, http.StatusForbidden, "origen no permitido")
		return
	}
	p := r.URL.Path
	switch {
	case p == "/api/biblioteca/sync/manifest" || p == "/api/sync/manifest":
		m.handleManifest(w, r)
	case strings.HasPrefix(p, "/api/biblioteca/sync/chunk/") || strings.HasPrefix(p, "/api/sync/chunk/"):
		m.handleChunk(w, r)
	case p == "/api/biblioteca/sync/events" || p == "/api/sync/events" || p == "/api/local/events":
		m.handleEvents(w, r)
	case p == "/api/local/status":
		m.handleStatus(w, r)
	case strings.HasPrefix(p, "/api/biblioteca/img/") || strings.HasPrefix(p, "/img/"):
		m.handleImg(w, r)
	case strings.HasPrefix(p, "/api/"):
		m.proxy.ServeHTTP(w, r)
	default:
		m.handleWeb(w, r)
	}
}

func methodAllowed(w http.ResponseWriter, r *http.Request, methods ...string) bool {
	for _, method := range methods {
		if r.Method == method {
			return true
		}
	}
	w.Header().Set("Allow", strings.Join(methods, ", "))
	http.Error(w, "método no permitido", http.StatusMethodNotAllowed)
	return false
}

func writeJSONError(w http.ResponseWriter, statusCode int, message string) {
	data, _ := json.Marshal(map[string]string{"error": message})
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	_, _ = w.Write(append(data, '\n'))
}

func (m *Mirror) handleManifest(w http.ResponseWriter, r *http.Request) {
	if !methodAllowed(w, r, http.MethodGet, http.MethodHead) {
		return
	}
	m.mu.RLock()
	raw := m.catalogRaw
	version := m.catalog.Version
	m.mu.RUnlock()
	if version == "" {
		writeJSONError(w, http.StatusServiceUnavailable, "el catálogo aún no está cargado")
		return
	}
	etag := `"` + version + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Add("Vary", "Accept-Encoding")
	if requestMatchesETag(r, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if acceptsGzip(r) {
		compressed, err := m.cachedGzip("manifest:"+version, raw)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		w.Header().Set("Content-Encoding", "gzip")
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(compressed)
		}
		return
	}
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(raw)
	}
}

func trimChunkPrefix(p string) string {
	if strings.HasPrefix(p, "/api/biblioteca/sync/chunk/") {
		return strings.TrimPrefix(p, "/api/biblioteca/sync/chunk/")
	}
	return strings.TrimPrefix(p, "/api/sync/chunk/")
}

func (m *Mirror) handleChunk(w http.ResponseWriter, r *http.Request) {
	if !methodAllowed(w, r, http.MethodGet, http.MethodHead) {
		return
	}
	hash := trimChunkPrefix(r.URL.Path)
	if hash == "" || strings.Contains(hash, "/") {
		writeJSONError(w, http.StatusNotFound, "ruta de paquete no válida")
		return
	}
	m.objMu.RLock()
	m.mu.RLock()
	_, okCurrent := m.currentChunks[hash]
	_, okPrev := m.prevChunks[hash]
	m.mu.RUnlock()
	if !okCurrent && !okPrev {
		m.objMu.RUnlock()
		writeJSONError(w, http.StatusNotFound, fmt.Sprintf("no existe el paquete %q", hash))
		return
	}
	compressed, err := m.readObject(hash)
	m.objMu.RUnlock()
	if err != nil {
		writeJSONError(w, http.StatusNotFound, fmt.Sprintf("no existe el paquete %q en disco", hash))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", fmt.Sprintf("public, max-age=%d, immutable", chunkMaxAge))
	w.Header().Set("ETag", `"`+hash+`"`)
	w.Header().Add("Vary", "Accept-Encoding")
	if acceptsGzip(r) {
		w.Header().Set("Content-Encoding", "gzip")
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(compressed)
		}
		return
	}
	plain, err := gunzipBytes(compressed)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(plain)
	}
}

func (m *Mirror) handleStatus(w http.ResponseWriter, r *http.Request) {
	if !methodAllowed(w, r, http.MethodGet, http.MethodHead) {
		return
	}
	data, err := m.statusJSON()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(append(data, '\n'))
	}
}

// localSub guarda lo que falta por enviar a un suscriptor SSE local: los
// eventos version/web nunca se descartan y los de estado se agrupan al último.
type localSub struct {
	mu        sync.Mutex
	urgent    []string
	hasEstado bool
	wake      chan struct{}
}

func newLocalSub() *localSub {
	return &localSub{wake: make(chan struct{}, 1)}
}

func (s *localSub) signal() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (m *Mirror) handleEvents(w http.ResponseWriter, r *http.Request) {
	if !methodAllowed(w, r, http.MethodGet) {
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSONError(w, http.StatusInternalServerError, "el servidor no admite streaming SSE")
		return
	}
	sub := newLocalSub()
	m.subsMu.Lock()
	if m.subs == nil {
		m.subs = make(map[*localSub]struct{})
	}
	m.subs[sub] = struct{}{}
	m.subsMu.Unlock()
	defer func() {
		m.subsMu.Lock()
		delete(m.subs, sub)
		m.subsMu.Unlock()
	}()

	m.mu.RLock()
	version := m.catalog.Version
	webVersion := m.web.Version
	st := m.status
	m.mu.RUnlock()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)

	writeEvent := func(msg string) bool {
		if _, err := io.WriteString(w, msg); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}
	if version != "" && !writeEvent("event: version\ndata: "+version+"\n\n") {
		return
	}
	if webVersion != "" && !writeEvent("event: web\ndata: "+webVersion+"\n\n") {
		return
	}
	if data, err := json.Marshal(st); err == nil {
		if !writeEvent("event: estado\ndata: " + string(data) + "\n\n") {
			return
		}
	}
	lastEstado := time.Now()

	writeUrgent := func() bool {
		for {
			sub.mu.Lock()
			if len(sub.urgent) == 0 {
				sub.mu.Unlock()
				return true
			}
			msg := sub.urgent[0]
			sub.urgent = sub.urgent[1:]
			sub.mu.Unlock()
			if !writeEvent(msg) {
				return false
			}
		}
	}
	writeEstado := func() bool {
		sub.mu.Lock()
		if !sub.hasEstado {
			sub.mu.Unlock()
			return true
		}
		if time.Since(lastEstado) < estadoMinInterval {
			sub.mu.Unlock()
			return true
		}
		sub.hasEstado = false
		sub.mu.Unlock()
		data, err := m.statusJSON()
		if err != nil {
			return true
		}
		lastEstado = time.Now()
		return writeEvent("event: estado\ndata: " + string(data) + "\n\n")
	}

	estadoTicker := time.NewTicker(estadoMinInterval)
	defer estadoTicker.Stop()
	pingTicker := time.NewTicker(ssePingPeriod)
	defer pingTicker.Stop()
	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case <-sub.wake:
			if !writeUrgent() || !writeEstado() {
				return
			}
		case <-estadoTicker.C:
			if !writeUrgent() || !writeEstado() {
				return
			}
		case <-pingTicker.C:
			if !writeUrgent() || !writeEstado() || !writeEvent(": ping\n\n") {
				return
			}
		}
	}
}

func (m *Mirror) broadcastUrgent(msg string) {
	m.subsMu.Lock()
	defer m.subsMu.Unlock()
	for sub := range m.subs {
		sub.mu.Lock()
		sub.urgent = append(sub.urgent, msg)
		sub.mu.Unlock()
		sub.signal()
	}
}

func (m *Mirror) broadcastEstado() {
	m.subsMu.Lock()
	defer m.subsMu.Unlock()
	for sub := range m.subs {
		sub.mu.Lock()
		sub.hasEstado = true
		sub.mu.Unlock()
		sub.signal()
	}
}

func (m *Mirror) handleWeb(w http.ResponseWriter, r *http.Request) {
	if !methodAllowed(w, r, http.MethodGet, http.MethodHead) {
		return
	}
	p := r.URL.Path
	if strings.Contains(p, "..") || strings.Contains(p, `\`) {
		http.NotFound(w, r)
		return
	}
	m.objMu.RLock()
	m.mu.RLock()
	webVersion := m.web.Version
	files := m.web.Files
	m.mu.RUnlock()
	if webVersion == "" || len(files) == 0 {
		m.objMu.RUnlock()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(paginaInicio)
		}
		return
	}
	rel := strings.TrimPrefix(p, "/")
	var hash string
	if rel == "" || rel == "index.html" {
		hash = files["index.html"]
		rel = "index.html"
	} else if h, ok := files[rel]; ok {
		hash = h
	} else if path.Ext(rel) == "" {
		hash = files["index.html"]
		rel = "index.html"
	}
	if hash == "" {
		m.objMu.RUnlock()
		http.NotFound(w, r)
		return
	}
	data, err := m.readObject(hash)
	m.objMu.RUnlock()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	base := hash
	if len(base) > 16 {
		base = base[:16]
	}
	etag := `"` + base + `"`
	useGzip := compressible(rel) && acceptsGzip(r)
	if useGzip {
		etag = `"` + base + "-gzip" + `"`
	}
	w.Header().Set("Content-Type", contentTypeFor(rel))
	w.Header().Set("Cache-Control", "no-cache")
	if compressible(rel) {
		w.Header().Add("Vary", "Accept-Encoding")
	}
	w.Header().Set("ETag", etag)
	if rel == "index.html" {
		// La página compara esta versión con la que anuncia el SSE para saber si
		// se ha quedado vieja (core/web/js/web-nueva.js).
		w.Header().Set("Server-Timing", `web;desc="`+webVersion+`"`)
	}
	if requestMatchesETag(r, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	body := data
	if useGzip {
		compressed, err := m.cachedGzip("web:"+hash, data)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		body = compressed
		w.Header().Set("Content-Encoding", "gzip")
	}
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(body)
	}
}

func (m *Mirror) cachedGzip(key string, plain []byte) ([]byte, error) {
	m.gzipMu.Lock()
	defer m.gzipMu.Unlock()
	if m.gzipCache == nil {
		m.gzipCache = make(map[string][]byte)
	}
	if data, ok := m.gzipCache[key]; ok {
		return data, nil
	}
	data, err := gzipBytes(plain, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	m.gzipCache[key] = data
	return data, nil
}

// pruneGzipCache quita las variantes gzip que ya no son de la versión actual
// ni de la anterior.
func (m *Mirror) pruneGzipCache(curCatVer, prevCatVer string, curWeb, prevWeb webManifest) {
	keepManifest := make(map[string]struct{})
	if curCatVer != "" {
		keepManifest[curCatVer] = struct{}{}
	}
	if prevCatVer != "" {
		keepManifest[prevCatVer] = struct{}{}
	}
	keepWeb := make(map[string]struct{})
	for _, h := range curWeb.Files {
		if h != "" {
			keepWeb[h] = struct{}{}
		}
	}
	for _, h := range prevWeb.Files {
		if h != "" {
			keepWeb[h] = struct{}{}
		}
	}
	m.gzipMu.Lock()
	defer m.gzipMu.Unlock()
	for key := range m.gzipCache {
		switch {
		case strings.HasPrefix(key, "manifest:"):
			if _, ok := keepManifest[strings.TrimPrefix(key, "manifest:")]; !ok {
				delete(m.gzipCache, key)
			}
		case strings.HasPrefix(key, "web:"):
			if _, ok := keepWeb[strings.TrimPrefix(key, "web:")]; !ok {
				delete(m.gzipCache, key)
			}
		}
	}
}

func contentTypeFor(name string) string {
	ext := strings.ToLower(path.Ext(name))
	switch ext {
	case ".js":
		return "text/javascript; charset=utf-8"
	case ".woff2":
		return "font/woff2"
	case ".webmanifest":
		return "application/manifest+json"
	}
	if t := mime.TypeByExtension(ext); t != "" {
		return t
	}
	return "application/octet-stream"
}

func compressible(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".html", ".css", ".js", ".json", ".svg", ".webmanifest", ".txt":
		return true
	}
	return false
}

func (m *Mirror) newGateway() http.Handler {
	transport := m.client.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	return &httputil.ReverseProxy{
		Transport: transport,
		Director: func(req *http.Request) {
			req.URL.Scheme = m.baseURL.Scheme
			req.URL.Host = m.baseURL.Host
			req.URL.Path = joinURLPath(m.baseURL.Path, req.URL.Path)
			req.URL.RawPath = ""
			req.Host = m.baseURL.Host
			// El NAS rechaza orígenes ajenos; ya se validó el origen local.
			req.Header.Del("Origin")
			req.Header.Del("Sec-Fetch-Site")
			// Un valor nil en la clave hace que ReverseProxy no añada X-Forwarded-For.
			req.Header["X-Forwarded-For"] = nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			writeJSONError(w, http.StatusBadGateway, fmt.Sprintf("no se puede llegar al NAS (%v)", err))
		},
		ErrorLog: m.logger,
	}
}

func joinURLPath(base, suffix string) string {
	if base == "" || base == "/" {
		return suffix
	}
	return strings.TrimRight(base, "/") + suffix
}

func acceptsGzip(r *http.Request) bool {
	header := r.Header.Get("Accept-Encoding")
	for _, part := range strings.Split(header, ",") {
		fields := strings.SplitN(strings.TrimSpace(part), ";", 2)
		name := strings.ToLower(strings.TrimSpace(fields[0]))
		if name != "gzip" && name != "*" {
			continue
		}
		if len(fields) == 2 {
			param := strings.ToLower(strings.TrimSpace(fields[1]))
			if strings.HasPrefix(param, "q=") {
				value := strings.TrimSpace(strings.TrimPrefix(param, "q="))
				if q, err := strconv.ParseFloat(value, 64); err == nil && q <= 0 {
					continue
				}
			}
		}
		return true
	}
	return false
}

func matchesIfNoneMatch(header, etag string) bool {
	if header == "" {
		return false
	}
	for _, part := range strings.Split(header, ",") {
		token := strings.TrimSpace(part)
		if token == "*" {
			return true
		}
		token = strings.TrimPrefix(token, "W/")
		if token == etag {
			return true
		}
	}
	return false
}

func requestMatchesETag(r *http.Request, etag string) bool {
	for _, header := range r.Header.Values("If-None-Match") {
		if matchesIfNoneMatch(header, etag) {
			return true
		}
	}
	return false
}

func gzipBytes(data []byte, level int) ([]byte, error) {
	var buf bytes.Buffer
	w, err := gzip.NewWriterLevel(&buf, level)
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(data); err != nil {
		_ = w.Close()
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func gunzipBytes(data []byte) ([]byte, error) {
	reader, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("espejo: abriendo gzip: %w", err)
	}
	defer reader.Close()
	plain, err := io.ReadAll(reader)
	if err != nil {
		return nil, fmt.Errorf("espejo: descomprimiendo: %w", err)
	}
	return plain, nil
}

func readResponseBody(resp *http.Response) ([]byte, error) {
	var reader io.Reader = resp.Body
	if strings.EqualFold(resp.Header.Get("Content-Encoding"), "gzip") {
		gz, err := gzip.NewReader(resp.Body)
		if err != nil {
			return nil, err
		}
		defer gz.Close()
		reader = gz
	}
	return io.ReadAll(reader)
}
