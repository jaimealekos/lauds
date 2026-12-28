// Pasarela HTTP hacia el motor de compresión del trabajador.
package scriptorium

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"strings"
)

type probePayload struct {
	Path string `json:"path"`
}

type jobPayload struct {
	Path  string `json:"path"`
	Title string `json:"title"`
}

func (m *Module) compressionHandler(prefix string) http.Handler {
	proxy := m.compressionProxy(prefix)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			suffix := strings.TrimPrefix(r.URL.Path, prefix)
			switch strings.Trim(suffix, "/") {
			case "jobs", "probes":
				writeError(w, http.StatusNotFound, fmt.Sprintf("ruta desconocida: %s %s", r.Method, r.URL.Path))
				return
			}
		}
		proxy.ServeHTTP(w, r)
	})
}

func (m *Module) compressionProxy(prefix string) http.Handler {
	return &httputil.ReverseProxy{
		Transport: m.transport,
		Director: func(req *http.Request) {
			rewriteTarget(req, m.compressionBase, prefix, "")
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			m.writeGatewayError(w, "compresion", m.compressionURL, err)
		},
		ErrorLog: m.logger,
	}
}

func (m *Module) forwardCompression(w http.ResponseWriter, r *http.Request, endpoint string, payload any) {
	body, err := json.Marshal(payload)
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("error interno: %v", err))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), gatewayTimeout)
	defer cancel()
	target := endpointURL(m.compressionBase, endpoint)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("error interno: %v", err))
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := m.gatewayClient.Do(req)
	if err != nil {
		m.writeGatewayError(w, "compresion", m.compressionURL, err)
		return
	}
	defer resp.Body.Close()
	if contentType := resp.Header.Get("Content-Type"); contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	w.WriteHeader(resp.StatusCode)
	if _, err := io.Copy(w, resp.Body); err != nil {
		m.logger.Printf("scriptorium: error al copiar la respuesta de compresion: %v", err)
	}
}

func (m *Module) writeGatewayError(w http.ResponseWriter, service, baseURL string, err error) {
	msg := fmt.Sprintf("el servicio %s no responde en %s: %v; comprueba el contenedor bibliotecario-trabajador", service, baseURL, err)
	writeError(w, http.StatusBadGateway, msg)
}
