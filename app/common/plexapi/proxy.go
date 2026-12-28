// Pasarela hacia los segmentos y listas HLS de Plex.
package plexapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
)

func writeJSONError(w http.ResponseWriter, status int, message string) {
	body, err := json.Marshal(map[string]string{"error": message})
	if err != nil {
		http.Error(w, message, status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	w.Write(body)
}

// Proxy devuelve un handler que reenvía a Plex las peticiones HLS de una
// sesión, quitando stripPrefix del camino.
func (c *Client) Proxy(stripPrefix string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeJSONError(w, http.StatusMethodNotAllowed, "método no permitido")
			return
		}
		rest := strings.TrimPrefix(r.URL.Path, stripPrefix)
		rest = strings.TrimPrefix(rest, "/")
		slash := strings.IndexByte(rest, '/')
		if slash < 0 {
			writeJSONError(w, http.StatusNotFound, "no encontrado")
			return
		}
		session := rest[:slash]
		resto := rest[slash+1:]
		if session == "" || session == "." || session == ".." || resto == "" || strings.Contains(resto, "..") {
			writeJSONError(w, http.StatusNotFound, "no encontrado")
			return
		}
		if !allowedProxyTarget(r, session, resto) {
			writeJSONError(w, http.StatusNotFound, "no encontrado")
			return
		}
		token, err := c.currentToken()
		if err != nil {
			writeJSONError(w, http.StatusBadGateway, err.Error())
			return
		}
		base, err := url.Parse(c.baseURL)
		if err != nil {
			writeJSONError(w, http.StatusBadGateway, "Plex no responde (BaseURL no válida)")
			return
		}
		proxy := &httputil.ReverseProxy{
			Director: func(req *http.Request) {
				req.URL.Scheme = base.Scheme
				req.URL.Host = base.Host
				req.URL.Path = "/video/:/transcode/universal/" + resto
				req.URL.RawPath = ""
				req.Host = base.Host
				req.Header.Del("Cookie")
				req.Header.Del("Authorization")
				req.Header.Del("Origin")
				req.Header.Del("Referer")
				req.Header.Del("X-Forwarded-For")
				// ReverseProxy vuelve a añadir X-Forwarded-For si la clave no
				// existe; con un valor nil la omite también.
				req.Header["X-Forwarded-For"] = nil
				c.setPlexHeaders(req, token)
			},
			ModifyResponse: func(resp *http.Response) error {
				if resp.StatusCode == http.StatusUnauthorized {
					c.invalidateToken(token)
				}
				stripResponseHeaders(resp.Header, token)
				return nil
			},
			ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
				detail := redactToken(err.Error(), token)
				c.logger.Printf("plexapi: pasarela: %s", detail)
				writeJSONError(w, http.StatusBadGateway, fmt.Sprintf("Plex no responde (%s)", detail))
			},
			ErrorLog:      c.logger,
			FlushInterval: -1,
		}
		proxy.ServeHTTP(w, r)
	})
}

// allowedProxyTarget rechaza lo que no pertenece a la sesión indicada: la
// parada (la hace StopTranscode), caminos «session/...» de otra sesión y
// peticiones que pidan otra sesión por consulta o cabecera.
func allowedProxyTarget(r *http.Request, session, resto string) bool {
	if resto == "stop" {
		return false
	}
	if strings.HasPrefix(resto, "session/") {
		next := strings.TrimPrefix(resto, "session/")
		if i := strings.IndexByte(next, '/'); i >= 0 {
			next = next[:i]
		}
		if next != session {
			return false
		}
	}
	query := r.URL.Query()
	for _, key := range []string{"session", "X-Plex-Session-Identifier"} {
		for _, value := range query[key] {
			if value != session {
				return false
			}
		}
	}
	for _, value := range r.Header.Values("X-Plex-Session-Identifier") {
		if value != session {
			return false
		}
	}
	return true
}

func stripResponseHeaders(header http.Header, token string) {
	header.Del("Set-Cookie")
	if token == "" {
		return
	}
	for key, values := range header {
		kept := values[:0]
		for _, value := range values {
			if strings.Contains(value, token) {
				continue
			}
			kept = append(kept, value)
		}
		if len(kept) == 0 {
			header.Del(key)
		} else {
			header[key] = kept
		}
	}
}
