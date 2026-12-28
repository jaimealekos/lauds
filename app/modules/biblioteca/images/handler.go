// Servidor HTTP de miniaturas: GET /img/{w}/{key}.jpg.
package images

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
)

const (
	cacheControlImmutable = "public, max-age=31536000, immutable"
	cacheControlNoStore   = "no-store"
)

// Handler sirve las miniaturas por GET /img/{w}/{file}, con file = <key>.jpg.
func (s *Store) Handler() http.Handler {
	return http.HandlerFunc(s.serveImage)
}

func (s *Store) serveImage(w http.ResponseWriter, r *http.Request) {
	if source, ok := s.sourceHandler(r.URL.Path); ok {
		source.ServeHTTP(w, r)
		return
	}
	if r.Method != http.MethodGet {
		writeImageError(w, http.StatusMethodNotAllowed, "método no permitido")
		return
	}
	const imgPrefix = "/img/"
	if !strings.HasPrefix(r.URL.Path, imgPrefix) {
		writeImageError(w, http.StatusNotFound, "no encontrado")
		return
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, imgPrefix), "/")
	if len(parts) != 2 {
		writeImageError(w, http.StatusNotFound, "no encontrado")
		return
	}
	width, err := strconv.Atoi(parts[0])
	if err != nil || !s.widthSet[width] {
		writeImageError(w, http.StatusNotFound, "ancho no permitido")
		return
	}
	file := parts[1]
	if !strings.HasSuffix(file, ".jpg") {
		writeImageError(w, http.StatusNotFound, "no encontrado")
		return
	}
	key := strings.TrimSuffix(file, ".jpg")
	if key == "" {
		writeImageError(w, http.StatusNotFound, "no encontrado")
		return
	}

	s.mu.RLock()
	o, ok := s.known[key]
	s.mu.RUnlock()
	if !ok {
		writeImageError(w, http.StatusNotFound, "clave desconocida")
		return
	}

	etag := fmt.Sprintf("\"%s-%d\"", key, width)
	thumbPath := s.thumbPath(width, key)
	if _, err := os.Stat(thumbPath); err == nil {
		s.serveThumb(w, r, thumbPath, etag)
		return
	} else if !os.IsNotExist(err) {
		writeImageError(w, http.StatusNotFound, "no se pudo leer la miniatura")
		return
	}
	if s.isMissing(key) {
		writeImageError(w, http.StatusNotFound, "la portada no existe en disco")
		return
	}
	if s.isFailed(key) {
		writeImageError(w, http.StatusNotFound, "la miniatura falló hace poco; no se reintenta")
		return
	}
	if err := s.generateThumb(key, width, o); err != nil {
		if s.sourceIsGone(o, err) {
			writeImageError(w, http.StatusNotFound, "la portada no existe en disco")
			return
		}
		s.logger.Printf("images: no se pudo generar la miniatura %s (%d): %v", key, width, err)
		writeImageError(w, http.StatusNotFound, "no se pudo generar la miniatura")
		return
	}
	s.serveThumb(w, r, thumbPath, etag)
}

func (s *Store) serveThumb(w http.ResponseWriter, r *http.Request, path, etag string) {
	data, err := os.ReadFile(path)
	if err != nil {
		writeImageError(w, http.StatusNotFound, "no se pudo leer la miniatura")
		return
	}
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", cacheControlImmutable)
	if strings.TrimSpace(r.Header.Get("If-None-Match")) == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func writeImageError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", cacheControlNoStore)
	w.WriteHeader(status)
	body, err := json.Marshal(map[string]string{"error": message})
	if err != nil {
		return
	}
	_, _ = w.Write(append(body, '\n'))
}
