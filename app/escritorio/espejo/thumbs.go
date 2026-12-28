// Miniaturas: caché en disco, petición al vuelo y precarga tras cada versión.
package espejo

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	thumbTimeout      = 8 * time.Second
	thumbParallel     = 4 // peticiones simultáneas al NAS en total (precarga + al vuelo)
	thumbBudgetBytes  = int64(2) << 30
	defaultThumbWidth = 240
)

func (m *Mirror) readThumb(width int, key string) ([]byte, bool) {
	data, err := os.ReadFile(m.thumbPath(width, key))
	if err != nil {
		return nil, false
	}
	return data, true
}

func (m *Mirror) thumbExists(width int, key string) bool {
	info, err := os.Stat(m.thumbPath(width, key))
	return err == nil && info.Mode().IsRegular()
}

func (m *Mirror) storeThumb(width int, key string, data []byte) error {
	return writeAtomic(m.thumbPath(width, key), data, 0o644)
}

func trimImgPrefix(p string) string {
	if strings.HasPrefix(p, "/api/biblioteca/img/") {
		return strings.TrimPrefix(p, "/api/biblioteca/img/")
	}
	return strings.TrimPrefix(p, "/img/")
}

func (m *Mirror) handleImg(w http.ResponseWriter, r *http.Request) {
	if !methodAllowed(w, r, http.MethodGet, http.MethodHead) {
		return
	}
	rest := trimImgPrefix(r.URL.Path)
	parts := strings.Split(rest, "/")
	if len(parts) != 2 {
		writeJSONError(w, http.StatusNotFound, "ruta de miniatura no válida")
		return
	}
	width, err := strconv.Atoi(parts[0])
	if err != nil || width <= 0 {
		writeJSONError(w, http.StatusNotFound, "ancho de miniatura no válido")
		return
	}
	file := parts[1]
	if !strings.HasSuffix(file, ".jpg") {
		writeJSONError(w, http.StatusNotFound, "miniatura no válida")
		return
	}
	key := strings.TrimSuffix(file, ".jpg")
	if !validPathPart(key) || strings.Contains(key, ".") {
		writeJSONError(w, http.StatusNotFound, "clave de miniatura no válida")
		return
	}
	data, ok := m.readThumb(width, key)
	if !ok {
		ctx, cancel := context.WithTimeout(r.Context(), thumbTimeout)
		data, err = m.fetchThumb(ctx, width, key)
		cancel()
		if err != nil {
			w.Header().Set("Cache-Control", "no-store")
			writeJSONError(w, http.StatusNotFound, fmt.Sprintf("no se puede obtener la miniatura %s: %v", key, err))
			return
		}
	}
	etag := `"` + key + "-" + strconv.Itoa(width) + `"`
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", fmt.Sprintf("public, max-age=%d, immutable", chunkMaxAge))
	w.Header().Set("ETag", etag)
	if requestMatchesETag(r, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}

// thumbResponseError es una respuesta del NAS que no es 200 (por ejemplo un
// 404 de una miniatura que ya no existe).
type thumbResponseError struct {
	text string
}

func (e *thumbResponseError) Error() string { return fmt.Sprintf("el NAS respondió %s", e.text) }

// downloadThumb pide una miniatura al NAS (como mucho 4 peticiones a la vez) y
// la guarda. Un fallo de disco devuelve los bytes recibidos junto al diskError.
func (m *Mirror) downloadThumb(ctx context.Context, width int, key string) ([]byte, error) {
	select {
	case m.thumbSem <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-m.thumbSem }()

	if data, ok := m.readThumb(width, key); ok {
		return data, nil
	}
	reqCtx, cancel := context.WithTimeout(ctx, thumbTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet,
		m.nasURL(fmt.Sprintf("/api/biblioteca/img/%d/%s.jpg", width, key)), nil)
	if err != nil {
		return nil, err
	}
	resp, err := m.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, &thumbResponseError{text: resp.Status}
	}
	data, err := readResponseBody(resp)
	if err != nil {
		return nil, err
	}
	m.recordContactSuccess()
	if err := m.storeThumb(width, key, data); err != nil {
		diskErr := &diskError{err: err}
		m.logger.Printf("espejo: no se puede guardar la miniatura %d/%s: %v", width, key, err)
		m.updateStatus(func(s *status) {
			s.Error = diskErr.Error()
		})
		return data, diskErr
	}
	return data, nil
}

// fetchThumb es la petición al vuelo: si no se puede guardar en disco, sirve
// igualmente la miniatura recién bajada.
func (m *Mirror) fetchThumb(ctx context.Context, width int, key string) ([]byte, error) {
	data, err := m.downloadThumb(ctx, width, key)
	var diskErr *diskError
	if errors.As(err, &diskErr) {
		return data, nil
	}
	return data, err
}

func (m *Mirror) preloadWidth(cat catalogManifest) int {
	if m.opts.ThumbWidth > 0 {
		return m.opts.ThumbWidth
	}
	for _, w := range cat.Widths {
		if w > 0 {
			return w
		}
	}
	return defaultThumbWidth
}

func (m *Mirror) cancelThumbPreload() {
	m.thumbMu.Lock()
	cancel := m.thumbCancel
	m.thumbCancel = nil
	m.thumbMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (m *Mirror) startThumbPreload(cat catalogManifest) {
	width := m.preloadWidth(cat)
	keys := m.imageKeysOf(cat)
	parent := m.ctx
	if parent == nil {
		return
	}
	ctx, cancel := context.WithCancel(parent)
	m.thumbMu.Lock()
	old := m.thumbCancel
	m.thumbCancel = cancel
	m.thumbPending = false
	m.thumbMu.Unlock()
	if old != nil {
		old()
	}
	if !m.spawn(func() {
		defer cancel()
		m.runThumbPreload(ctx, width, keys)
	}) {
		cancel()
	}
}

func (m *Mirror) reanudarPrecargaSiPendiente(cat catalogManifest) {
	if cat.Version == "" {
		return
	}
	m.thumbMu.Lock()
	pending := m.thumbPending
	m.thumbMu.Unlock()
	if pending {
		m.startThumbPreload(cat)
	}
}

func (m *Mirror) runThumbPreload(ctx context.Context, width int, keys []string) {
	total := len(keys)
	done := 0
	for _, key := range keys {
		if m.thumbExists(width, key) {
			done++
		}
	}
	m.updateStatus(func(s *status) {
		s.Thumbnails = thumbProgress{Done: done, Total: total}
	})

	for _, key := range keys {
		if ctx.Err() != nil {
			return
		}
		if m.thumbExists(width, key) {
			continue
		}
		_, err := m.downloadThumb(ctx, width, key)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			var diskErr *diskError
			var respErr *thumbResponseError
			switch {
			case errors.As(err, &diskErr):
				return
			case errors.As(err, &respErr):
				m.logger.Printf("espejo: miniatura %d/%s: %v", width, key, err)
				continue
			default:
				m.logger.Printf("espejo: miniatura %d/%s: %v", width, key, err)
				m.thumbMu.Lock()
				m.thumbPending = true
				m.thumbMu.Unlock()
				return
			}
		}
		done++
		current := done
		m.updateStatus(func(s *status) {
			s.Thumbnails = thumbProgress{Done: current, Total: total}
		})
	}
}

// cleanupThumbnailsIfNeeded borra las miniaturas que no están en el catálogo
// actual solo si el total en disco pasa de 2 GiB.
func (m *Mirror) cleanupThumbnailsIfNeeded() {
	root := m.imagesRoot()
	var total int64
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			m.logger.Printf("espejo: leyendo %s al medir miniaturas: %v", p, walkErr)
			return nil
		}
		if d.IsDir() {
			return nil
		}
		info, infoErr := d.Info()
		if infoErr != nil {
			m.logger.Printf("espejo: no se puede medir %s: %v", p, infoErr)
			return nil
		}
		total += info.Size()
		return nil
	})
	if err != nil {
		m.logger.Printf("espejo: recorriendo %s al medir miniaturas: %v", root, err)
	}
	if total <= thumbBudgetBytes {
		return
	}
	keys := m.currentImageKeys()
	keep := make(map[string]struct{}, len(keys))
	for _, k := range keys {
		keep[k] = struct{}{}
	}
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			m.logger.Printf("espejo: leyendo %s al limpiar miniaturas: %v", p, walkErr)
			return nil
		}
		if d.IsDir() {
			return nil
		}
		name := d.Name()
		if !strings.HasSuffix(name, ".jpg") {
			return nil
		}
		key := strings.TrimSuffix(name, ".jpg")
		if _, ok := keep[key]; !ok {
			if rmErr := os.Remove(p); rmErr != nil {
				m.logger.Printf("espejo: no se puede borrar la miniatura %s: %v", p, rmErr)
			}
		}
		return nil
	})
	if err != nil {
		m.logger.Printf("espejo: recorriendo %s al limpiar miniaturas: %v", root, err)
	}
}
