// Rutas HTTP del análisis de compresión.
package scriptorium

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"lauds/common/model"
	"lauds/core/httpx"
	"lauds/modules/scriptorium/compression"
)

const (
	maxMediaRequestBody = 1 << 20
)

type candidatesResponse struct {
	Total              int                     `json:"total"`
	Examined           int64                   `json:"examined"`
	Discarded          map[string]int64        `json:"discarded"`
	TotalSavingBytes   int64                   `json:"total_saving_bytes"`
	TotalEncodeSeconds float64                 `json:"total_encode_seconds"`
	Candidates         []compression.Candidate `json:"candidates"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	httpx.WriteJSON(w, status, v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	httpx.WriteError(w, status, "", msg)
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

// currentAnalysis devuelve el análisis vigente; lo recalcula si cambió la
// generación del catálogo o la versión de las exenciones.
func (m *Module) currentAnalysis() (*compression.Analysis, bool) {
	if !m.catalog.Loaded() {
		return nil, false
	}
	gen := m.catalog.Generation()
	m.mu.Lock()
	exclGen := m.exclusionsGen
	excl := cloneExclusions(m.exclusions)
	if m.analysis != nil && m.analysisGen == gen && m.analysisExclGen == exclGen {
		analysis := m.analysis
		m.mu.Unlock()
		return analysis, true
	}
	m.mu.Unlock()
	snap := m.catalog.Snapshot()
	if snap == nil {
		return nil, false
	}
	computed := compression.Analyze(snap, m.params, excl)
	m.mu.Lock()
	stored := false
	if m.exclusionsGen == exclGen && (m.analysis == nil || m.analysisGen != gen || m.analysisExclGen != exclGen) {
		m.analysis = &computed
		m.analysisGen = gen
		m.analysisExclGen = exclGen
		stored = true
	}
	var analysis *compression.Analysis
	if stored {
		analysis = m.analysis
	} else if m.analysis != nil && m.analysisGen == gen && m.analysisExclGen == m.exclusionsGen {
		analysis = m.analysis
	} else {
		analysis = &computed
	}
	m.mu.Unlock()
	return analysis, true
}

func (m *Module) handleCandidates(w http.ResponseWriter, r *http.Request) {
	analysis, ok := m.currentAnalysis()
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "el catálogo no está cargado")
		return
	}
	values := r.URL.Query()
	library := values.Get("library")
	kind := values.Get("kind")
	item := values.Get("item")
	offset, err := queryInt(r, "offset", 0)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	limit, err := queryInt(r, "limit", 100)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}

	filtered := make([]compression.Candidate, 0, len(analysis.Candidates))
	var totalSaving int64
	var totalEncode float64
	for _, candidate := range analysis.Candidates {
		if library != "" && candidate.LibraryID != library {
			continue
		}
		if kind != "" && candidate.Kind != kind {
			continue
		}
		if item != "" && candidate.ItemID != item {
			continue
		}
		filtered = append(filtered, candidate)
		totalSaving += candidate.SavingBytes
		totalEncode += candidate.EncodeSeconds
	}

	total := len(filtered)
	items := make([]compression.Candidate, 0)
	if offset < total {
		end := offset + limit
		if end > total {
			end = total
		}
		items = append(items, filtered[offset:end]...)
	}
	discarded := analysis.Discarded
	if discarded == nil {
		discarded = map[string]int64{}
	}
	writeJSON(w, http.StatusOK, candidatesResponse{
		Total:              total,
		Examined:           analysis.Examined,
		Discarded:          discarded,
		TotalSavingBytes:   totalSaving,
		TotalEncodeSeconds: totalEncode,
		Candidates:         items,
	})
}

type mediaRequest struct {
	ItemID  string `json:"item_id"`
	MediaID string `json:"media_id"`
}

type resolvedMedia struct {
	item    model.Item
	mediaID string
	path    string
}

func decodeMediaRequest(w http.ResponseWriter, r *http.Request) (mediaRequest, bool) {
	var req mediaRequest
	if r.Body != nil {
		r.Body = http.MaxBytesReader(w, r.Body, maxMediaRequestBody)
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "el cuerpo de la petición supera el máximo de 1 MiB")
			return req, false
		}
		writeError(w, http.StatusBadRequest, fmt.Sprintf("cuerpo JSON no válido: %v", err))
		return req, false
	}
	return req, true
}

func (m *Module) resolveMedia(req mediaRequest) (resolvedMedia, int, string) {
	detail, ok := m.catalog.Item(req.ItemID)
	if !ok {
		return resolvedMedia{}, http.StatusNotFound, fmt.Sprintf("no existe el elemento %q", req.ItemID)
	}
	var version *model.MediaVersion
	if req.MediaID == "" {
		if len(detail.Item.Media) == 0 {
			return resolvedMedia{}, http.StatusNotFound, fmt.Sprintf("el elemento %q no tiene versiones de medio", req.ItemID)
		}
		version = &detail.Item.Media[0]
	} else {
		for i := range detail.Item.Media {
			if detail.Item.Media[i].ID == req.MediaID {
				version = &detail.Item.Media[i]
				break
			}
		}
		if version == nil {
			return resolvedMedia{}, http.StatusNotFound, fmt.Sprintf("no existe la versión %q del elemento %q", req.MediaID, req.ItemID)
		}
	}
	if len(version.Parts) == 0 {
		return resolvedMedia{}, http.StatusNotFound, "la versión del medio no tiene partes"
	}
	if len(version.Parts) > 1 {
		return resolvedMedia{}, http.StatusUnprocessableEntity, "la sonda solo admite versiones de un fichero"
	}
	return resolvedMedia{
		item:    detail.Item,
		mediaID: version.ID,
		path:    version.Parts[0].Path,
	}, 0, ""
}

func (m *Module) handleProbes(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeMediaRequest(w, r)
	if !ok {
		return
	}
	resolved, status, msg := m.resolveMedia(req)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	m.forwardCompression(w, r, "/probes", probePayload{Path: resolved.path})
}

func (m *Module) handleJobs(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeMediaRequest(w, r)
	if !ok {
		return
	}
	resolved, status, msg := m.resolveMedia(req)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	title := m.candidateTitle(resolved.item, resolved.mediaID)
	m.forwardCompression(w, r, "/jobs", jobPayload{Path: resolved.path, Title: title})
}

func (m *Module) candidateTitle(item model.Item, mediaID string) string {
	if analysis, ok := m.currentAnalysis(); ok {
		for _, candidate := range analysis.Candidates {
			if candidate.ItemID == item.ID && candidate.MediaID == mediaID {
				return candidate.Title
			}
		}
	}
	byID := make(map[string]*model.Item)
	if snap := m.catalog.Snapshot(); snap != nil {
		for i := range snap.Items {
			byID[snap.Items[i].ID] = &snap.Items[i]
		}
	}
	return compression.ItemTitle(&item, byID)
}
