// Rutas HTTP del manifiesto, los paquetes y los eventos SSE.
package sync

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"lauds/common/syncpack"
)

const maxChunkAgeSeconds = 31536000 // un año

// Handler devuelve las rutas HTTP del módulo.
func (p *Publisher) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/sync/manifest", p.handleManifest)
	mux.HandleFunc("GET /api/sync/chunk/{hash}", p.handleChunk)
	mux.HandleFunc("GET /api/sync/events", p.handleEvents)
	mux.HandleFunc("/api/sync/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, fmt.Sprintf("ruta desconocida: %s %s", r.Method, r.URL.Path))
	})
	return mux
}

func (p *Publisher) handleManifest(w http.ResponseWriter, r *http.Request) {
	p.mu.RLock()
	version := p.version
	manifest := p.manifest
	p.mu.RUnlock()
	if version == "" {
		writeError(w, http.StatusServiceUnavailable, "el catálogo aún no está cargado")
		return
	}
	etag := `"` + version + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Add("Vary", "Accept-Encoding")
	if matchesIfNoneMatch(r, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if acceptsGzip(r) {
		compressed, err := syncpack.Gzip(manifest)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		w.Header().Set("Content-Encoding", "gzip")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(compressed)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(manifest)
}

func (p *Publisher) handleChunk(w http.ResponseWriter, r *http.Request) {
	hash := r.PathValue("hash")
	p.mu.RLock()
	compressed, ok := p.chunks[hash]
	if !ok {
		compressed, ok = p.prevChunks[hash]
	}
	p.mu.RUnlock()
	if !ok {
		writeError(w, http.StatusNotFound, fmt.Sprintf("no existe el paquete %q", hash))
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", fmt.Sprintf("public, max-age=%d, immutable", maxChunkAgeSeconds))
	w.Header().Set("ETag", `"`+hash+`"`)
	w.Header().Add("Vary", "Accept-Encoding")
	if acceptsGzip(r) {
		w.Header().Set("Content-Encoding", "gzip")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(compressed)
		return
	}
	plain, err := gunzipBytes(compressed)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(plain)
}

func (p *Publisher) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "el servidor no admite streaming SSE")
		return
	}

	updates := make(chan string, 1)
	p.mu.Lock()
	p.subscribers[updates] = struct{}{}
	version := p.version
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.subscribers, updates)
		p.mu.Unlock()
	}()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	if version != "" {
		if err := writeVersionEvent(w, version); err != nil {
			return
		}
	}
	flusher.Flush()

	ticker := time.NewTicker(p.keepAlive)
	defer ticker.Stop()
	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case next := <-updates:
			if err := writeVersionEvent(w, next); err != nil {
				return
			}
			flusher.Flush()
		case <-ticker.C:
			if _, err := io.WriteString(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func writeVersionEvent(w io.Writer, version string) error {
	_, err := fmt.Fprintf(w, "event: version\ndata: %s\n\n", version)
	return err
}

func matchesIfNoneMatch(r *http.Request, etag string) bool {
	for _, header := range r.Header.Values("If-None-Match") {
		for _, part := range strings.Split(header, ",") {
			candidate := strings.TrimSpace(part)
			if candidate == "" {
				continue
			}
			if candidate == "*" {
				return true
			}
			if strings.HasPrefix(candidate, "W/") || strings.HasPrefix(candidate, "w/") {
				candidate = strings.TrimSpace(candidate[2:])
			}
			if candidate == etag {
				return true
			}
		}
	}
	return false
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

func gunzipBytes(data []byte) ([]byte, error) {
	reader, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("sync: abriendo gzip: %w", err)
	}
	defer reader.Close()
	plain, err := io.ReadAll(reader)
	if err != nil {
		return nil, fmt.Errorf("sync: descomprimiendo paquete: %w", err)
	}
	return plain, nil
}

func writeError(w http.ResponseWriter, status int, message string) {
	data, _ := json.Marshal(map[string]string{"error": message})
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(append(data, '\n'))
}
