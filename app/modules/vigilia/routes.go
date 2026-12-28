// Montaje de las rutas HTTP de vigilia.
package vigilia

import (
	"fmt"
	"net/http"

	"lauds/core/host"
	"lauds/core/httpx"
)

// Mount registra las rutas nuevas (/api/vigilia/...).
func (m *Module) Mount(r *host.Router) {
	add := func(suffix string, h http.Handler) {
		h = httpx.GzipJSON(h)
		r.Handle("/cine/"+suffix, h)
	}
	add("status", http.HandlerFunc(m.handleCineStatus))
	add("refresh", http.HandlerFunc(m.handleCineRefresh))
	add("people/{id}", http.HandlerFunc(m.handleCinePerson))
	add("titles/{id}", http.HandlerFunc(m.handleCineTitle))
	add("search", http.HandlerFunc(m.handleCineSearch))
	r.Handle("/home", httpx.GzipJSON(http.HandlerFunc(m.handleHome)))
	m.mountStatsRoutes(r)
	m.mountPlayRoutes(r)
}

func (m *Module) mountPlayRoutes(r *host.Router) {
	if !m.play.Enabled || m.playRegistry == nil {
		disabled := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			writeError(w, http.StatusNotFound, errPlayDisabled)
		})
		r.Handle("/play/", disabled)
		return
	}
	notFound := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		writeError(w, http.StatusNotFound, fmt.Sprintf("ruta desconocida: %s %s", req.Method, req.URL.Path))
	})
	routes := []struct {
		suffix  string
		handler http.Handler
	}{
		{"item/{id}", http.HandlerFunc(m.handlePlayItem)},
		{"start", http.HandlerFunc(m.handlePlayStart)},
		{"direct/{session}", http.HandlerFunc(m.handlePlayDirect)},
		{"remux/{session}", http.HandlerFunc(m.handlePlayRemux)},
		{"subtitle/{session}", http.HandlerFunc(m.handlePlaySubtitle)},
		{"plex/{session}/{rest...}", http.HandlerFunc(m.handlePlayPlex)},
		{"progress/{session}", http.HandlerFunc(m.handlePlayProgress)},
	}
	for _, route := range routes {
		r.Handle("/play/"+route.suffix, route.handler)
	}
	r.Handle("/play/", notFound)
}
