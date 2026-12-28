// Rutas HTTP del módulo de biblioteca.
package biblioteca

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"lauds/common/catalog"
	"lauds/common/model"
	"lauds/core/host"
	"lauds/core/httpx"
	"lauds/modules/biblioteca/health"
	"lauds/modules/biblioteca/removal"
)

func (m *Module) gzipJSON(next http.Handler) http.Handler {
	return httpx.GzipJSON(next)
}

// Mount registra las rutas nuevas (/api/biblioteca/...).
func (m *Module) Mount(r *host.Router) {
	gz := func(h http.Handler) http.Handler { return m.gzipJSON(h) }
	type route struct {
		method  string
		path    string
		handler http.Handler
	}
	var routes []route
	add := func(method, path string, h http.Handler) {
		routes = append(routes, route{method: method, path: path, handler: h})
	}
	add(http.MethodGet, "/libraries", gz(http.HandlerFunc(m.handleLibraries)))
	add(http.MethodGet, "/items", gz(http.HandlerFunc(m.handleItems)))
	add(http.MethodGet, "/items/{id}", gz(http.HandlerFunc(m.handleItem)))
	add(http.MethodGet, "/report", gz(http.HandlerFunc(m.handleReport)))
	add(http.MethodPost, "/refresh", gz(http.HandlerFunc(m.handleRefresh)))
	add(http.MethodGet, "/health", gz(http.HandlerFunc(m.handleHealth)))
	add(http.MethodGet, "/health/deletions", gz(http.HandlerFunc(m.handleHealthDeletions)))
	deleteHandler := gz(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			writeError(w, http.StatusMethodNotAllowed, fmt.Sprintf("método no permitido: %s", r.Method))
			return
		}
		m.handleHealthDelete(w, r)
	}))
	for _, item := range routes {
		pattern := item.path
		if item.method != "" {
			pattern = item.method + " " + item.path
		}
		r.Handle(pattern, item.handler)
	}
	r.Handle("/health/delete", deleteHandler)
	if m.sync != nil {
		syncHandler := m.sync.Handler()
		r.Handle("/sync/", rewritePathPrefix("/api/biblioteca/sync", "/api/sync", syncHandler))
	}
	imagesHandler := m.imageHandler()
	r.Handle("/img/", rewritePathPrefix("/api/biblioteca/img", "/img", imagesHandler))
}

func rewritePathPrefix(from, to string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, from) {
			cloned := r.Clone(r.Context())
			urlCopy := *r.URL
			urlCopy.Path = to + strings.TrimPrefix(r.URL.Path, from)
			cloned.URL = &urlCopy
			r = cloned
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	httpx.WriteJSON(w, status, v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	httpx.WriteError(w, status, "", msg)
}

func (m *Module) handleLibraries(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, m.catalog.Libraries())
}

func (m *Module) handleReport(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, m.catalog.Report())
}

func (m *Module) handleItems(w http.ResponseWriter, r *http.Request) {
	values := r.URL.Query()
	query := catalog.Query{
		LibraryID: values.Get("library"),
		Kind:      values.Get("kind"),
		ParentID:  values.Get("parent"),
		Text:      values.Get("q"),
		Sort:      values.Get("sort"),
	}
	switch query.Sort {
	case "", "title", "added", "size", "year":
	default:
		writeError(w, http.StatusBadRequest, fmt.Sprintf("parámetro sort no válido: %q", query.Sort))
		return
	}
	offset, err := queryInt(r, "offset", 0)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	limit, err := queryInt(r, "limit", 0)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	query.Offset = offset
	query.Limit = limit
	writeJSON(w, http.StatusOK, m.catalog.Search(query))
}

func (m *Module) handleItem(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	detail, ok := m.catalog.Item(id)
	if !ok {
		writeError(w, http.StatusNotFound, fmt.Sprintf("no existe el elemento %q", id))
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (m *Module) handleRefresh(w http.ResponseWriter, r *http.Request) {
	if !m.RefreshInBackground() {
		writeError(w, http.StatusConflict, ErrBusy.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, struct {
		Refreshing bool `json:"refreshing"`
	}{Refreshing: true})
}

func (m *Module) handleHealth(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	report := m.healthReport
	m.mu.Unlock()
	if !m.catalog.Loaded() || report == nil {
		writeError(w, http.StatusServiceUnavailable, "el catálogo aún no está cargado")
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (m *Module) handleHealthDeletions(w http.ResponseWriter, r *http.Request) {
	entries := []removal.Entry{}
	if m.removal == nil {
		writeJSON(w, http.StatusOK, struct {
			Entries []removal.Entry `json:"entries"`
		}{entries})
		return
	}
	limit, err := queryInt(r, "limit", 100)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if limit < 1 || limit > 1000 {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("parámetro limit fuera de rango 1..1000: %d", limit))
		return
	}
	entries, err = m.removal.Entries(limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("no se pudo leer el registro de borrados: %v", err))
		return
	}
	if entries == nil {
		entries = []removal.Entry{}
	}
	writeJSON(w, http.StatusOK, struct {
		Entries []removal.Entry `json:"entries"`
	}{entries})
}

func (m *Module) handleHealthDelete(w http.ResponseWriter, r *http.Request) {
	if m.removal == nil {
		writeError(w, http.StatusForbidden, "el borrado está desactivado en la configuración")
		return
	}
	if !m.catalog.Loaded() {
		writeError(w, http.StatusServiceUnavailable, "el catálogo aún no está cargado")
		return
	}
	req, ok := decodeRemovalRequest(w, r)
	if !ok {
		return
	}
	m.mu.Lock()
	snap := m.healthSnap
	report := m.healthReport
	m.mu.Unlock()
	if snap == nil || report == nil {
		writeError(w, http.StatusServiceUnavailable, "el catálogo aún no está cargado")
		return
	}
	entries, err := m.deleteRemoval(snap, report, req)
	if err != nil {
		switch {
		case errors.Is(err, removal.ErrNotFound):
			writeError(w, http.StatusNotFound, err.Error())
			return
		case errors.Is(err, removal.ErrRejected), errors.Is(err, removal.ErrChanged):
			writeError(w, http.StatusConflict, err.Error())
			return
		default:
			if hasDeletedEntry(entries) {
				m.reanalyzeAfterRemoval(snap)
			}
			body := struct {
				Error   string          `json:"error"`
				Entries []removal.Entry `json:"entries,omitempty"`
			}{Error: err.Error()}
			if len(entries) > 0 {
				body.Entries = entries
			}
			writeJSON(w, http.StatusInternalServerError, body)
			return
		}
	}
	m.reanalyzeAfterRemoval(snap)
	if entries == nil {
		entries = []removal.Entry{}
	}
	writeJSON(w, http.StatusOK, struct {
		Entries []removal.Entry `json:"entries"`
	}{entries})
}

func (m *Module) deleteRemoval(snap *model.Snapshot, report *health.Report, req removal.Request) ([]removal.Entry, error) {
	if m.removeFn != nil {
		return m.removeFn(snap, report, req)
	}
	return m.removal.Delete(snap, report, req)
}

func hasDeletedEntry(entries []removal.Entry) bool {
	for _, entry := range entries {
		if entry.Result == "borrado" {
			return true
		}
	}
	return false
}

func decodeRemovalRequest(w http.ResponseWriter, r *http.Request) (removal.Request, bool) {
	var req removal.Request
	if r.Body == nil {
		writeError(w, http.StatusBadRequest, "cuerpo JSON no válido: falta el cuerpo")
		return req, false
	}
	body := http.MaxBytesReader(w, r.Body, maxRemovalBody)
	dec := json.NewDecoder(body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusBadRequest, "el cuerpo de la petición supera el máximo de 64 KB")
		} else {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("cuerpo JSON no válido: %v", err))
		}
		return req, false
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			err = errors.New("datos sobrantes tras el objeto JSON")
		}
		writeError(w, http.StatusBadRequest, fmt.Sprintf("cuerpo JSON no válido: %v", err))
		return req, false
	}
	return req, true
}

func queryInt(r *http.Request, name string, def int) (int, error) {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return def, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("parámetro %s no válido: %q", name, raw)
	}
	return n, nil
}
