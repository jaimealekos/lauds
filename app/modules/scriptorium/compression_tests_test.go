package scriptorium

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"lauds/common/catalog"
	"lauds/common/model"
	"lauds/modules/scriptorium/compression"
)

func int64Ptr(v int64) *int64       { return &v }
func float64Ptr(v float64) *float64 { return &v }

func testCompressionParams() compression.Params {
	return compression.Params{
		EfficientCodecs:  []string{"hevc"},
		TargetBPP:        map[string]float64{"2160p": 0.04, "1080p": 0.03, "720p": 0.025, "sd": 0.02},
		MinSizeBytes:     1,
		MinSavingBytes:   1,
		AudioBitsPerChan: 100000,
		FPSPerMegapixel:  10,
	}
}

func compressionSnapshot(readAt time.Time) *model.Snapshot {
	part1Size := int64(8_000_000_000)
	part2Size := int64(2_000_000_000)
	episodePartSize := int64(1000)
	return &model.Snapshot{
		Server: model.ServerPlex,
		ReadAt: readAt,
		Libraries: []model.Library{
			{ID: "lib1", Name: "Películas", Kind: model.LibraryMovies},
			{ID: "lib2", Name: "Otras", Kind: model.LibraryMovies},
		},
		Items: []model.Item{
			{
				ID:        "plex:item:1",
				Kind:      model.KindMovie,
				LibraryID: "lib1",
				Title:     "Una película",
				Media: []model.MediaVersion{{
					ID:            "v1",
					Width:         int64Ptr(1920),
					Height:        int64Ptr(1080),
					FrameRate:     float64Ptr(30),
					DurationMs:    int64Ptr(3600000),
					VideoCodec:    "h264",
					SizeBytes:     &part1Size,
					AudioChannels: int64Ptr(2),
					Parts:         []model.MediaPart{{ID: "p1", Path: "/media/una.mkv", SizeBytes: &part1Size}},
				}},
			},
			{
				ID:        "plex:item:2",
				Kind:      model.KindMovie,
				LibraryID: "lib2",
				Title:     "Otra película",
				Media: []model.MediaVersion{{
					ID:            "v2",
					Width:         int64Ptr(1280),
					Height:        int64Ptr(720),
					FrameRate:     float64Ptr(30),
					DurationMs:    int64Ptr(3600000),
					VideoCodec:    "h264",
					SizeBytes:     &part2Size,
					AudioChannels: int64Ptr(2),
					Parts:         []model.MediaPart{{ID: "p2", Path: "/media/otra.mkv", SizeBytes: &part2Size}},
				}},
			},
			{
				ID:        "plex:item:show",
				Kind:      model.KindShow,
				LibraryID: "lib1",
				Title:     "Serie",
			},
			{
				ID:        "plex:item:season",
				Kind:      model.KindSeason,
				LibraryID: "lib1",
				ParentID:  "plex:item:show",
				Title:     "Temporada 1",
				Index:     int64Ptr(1),
			},
			{
				ID:        "plex:item:ep",
				Kind:      model.KindEpisode,
				LibraryID: "lib1",
				ParentID:  "plex:item:season",
				Title:     "Piloto",
				Index:     int64Ptr(5),
				Media: []model.MediaVersion{{
					ID:    "ve",
					Parts: []model.MediaPart{{ID: "pe", Path: "/media/piloto.mkv", SizeBytes: &episodePartSize}},
				}},
			},
			{
				ID:        "plex:item:2parts",
				Kind:      model.KindMovie,
				LibraryID: "lib1",
				Title:     "Dos partes",
				Media: []model.MediaVersion{{
					ID: "v2p",
					Parts: []model.MediaPart{
						{ID: "a", Path: "/media/a.mkv", Index: 0},
						{ID: "b", Path: "/media/b.mkv", Index: 1},
					},
				}},
			},
			{
				ID:        "plex:item:0parts",
				Kind:      model.KindMovie,
				LibraryID: "lib1",
				Title:     "Sin partes",
				Media:     []model.MediaVersion{{ID: "v0", Parts: []model.MediaPart{}}},
			},
			{
				ID:        "plex:item:namedia",
				Kind:      model.KindMovie,
				LibraryID: "lib1",
				Title:     "Sin media",
			},
		},
	}
}

func TestCompressionCandidates(t *testing.T) {
	// Sin catálogo cargado.
	empty := newTestServer(t, testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return basicSnapshot(time.Now()), nil
	}))
	rec := doRequest(t, empty.Handler(), http.MethodGet, "/api/scriptorium/candidates", "", testRemoteLocal)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("sin catálogo: código %d, se esperaba 503", rec.Code)
	}
	decodeError(t, rec)

	// Con catálogo.
	now := time.Now()
	snap := compressionSnapshot(now)
	srv, _ := newLoadedCompressionServer(t, snap, "")
	params := testCompressionParams()
	expected := compression.Analyze(snap, params, compression.Exclusions{})
	if len(expected.Candidates) != 2 {
		t.Fatalf("fixture: %d candidatos, se esperaban 2", len(expected.Candidates))
	}

	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/scriptorium/candidates", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("candidates: código %d: %s", rec.Code, rec.Body.String())
	}
	var got candidatesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("candidates JSON: %v", err)
	}
	if got.Total != len(expected.Candidates) {
		t.Errorf("total = %d, se esperaba %d", got.Total, len(expected.Candidates))
	}
	if got.Examined != expected.Examined {
		t.Errorf("examined = %d, se esperaba %d", got.Examined, expected.Examined)
	}
	if !reflect.DeepEqual(got.Discarded, expected.Discarded) {
		t.Errorf("discarded = %v, se esperaba %v", got.Discarded, expected.Discarded)
	}
	if got.TotalSavingBytes != expected.TotalSavingBytes {
		t.Errorf("total_saving_bytes = %d, se esperaba %d", got.TotalSavingBytes, expected.TotalSavingBytes)
	}
	if math.Abs(got.TotalEncodeSeconds-expected.TotalEncodeSeconds) > 1e-6 {
		t.Errorf("total_encode_seconds = %v, se esperaba %v", got.TotalEncodeSeconds, expected.TotalEncodeSeconds)
	}
	if len(got.Candidates) != len(expected.Candidates) {
		t.Fatalf("candidatos = %d, se esperaban %d", len(got.Candidates), len(expected.Candidates))
	}
	for i := range expected.Candidates {
		if got.Candidates[i].ItemID != expected.Candidates[i].ItemID || got.Candidates[i].MediaID != expected.Candidates[i].MediaID {
			t.Errorf("orden[%d] = %s/%s, se esperaba %s/%s", i,
				got.Candidates[i].ItemID, got.Candidates[i].MediaID,
				expected.Candidates[i].ItemID, expected.Candidates[i].MediaID)
		}
	}

	// Filtro por biblioteca y totales antes de paginar.
	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/scriptorium/candidates?library=lib2&limit=1", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("candidates lib2: código %d", rec.Code)
	}
	var filtered candidatesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &filtered); err != nil {
		t.Fatalf("candidates lib2 JSON: %v", err)
	}
	if filtered.Total != 1 || len(filtered.Candidates) != 1 || filtered.Candidates[0].LibraryID != "lib2" {
		t.Errorf("filtro lib2 inesperado: %+v", filtered)
	}
	if filtered.Examined != expected.Examined || !reflect.DeepEqual(filtered.Discarded, expected.Discarded) {
		t.Errorf("examined/discarded deben ser del análisis entero: %+v", filtered)
	}
	if filtered.TotalSavingBytes != filtered.Candidates[0].SavingBytes {
		t.Errorf("total_saving_bytes filtrado = %d, se esperaba %d", filtered.TotalSavingBytes, filtered.Candidates[0].SavingBytes)
	}

	// Paginación: total y totales del conjunto filtrado antes de paginar.
	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/scriptorium/candidates?limit=1", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("candidates limit=1: código %d", rec.Code)
	}
	var paged candidatesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &paged); err != nil {
		t.Fatalf("candidates limit=1 JSON: %v", err)
	}
	if paged.Total != len(expected.Candidates) || len(paged.Candidates) != 1 {
		t.Errorf("paginación inesperada: total=%d len=%d", paged.Total, len(paged.Candidates))
	}
	if paged.TotalSavingBytes != expected.TotalSavingBytes {
		t.Errorf("total_saving_bytes paginado = %d, se esperaba %d", paged.TotalSavingBytes, expected.TotalSavingBytes)
	}

	// Filtro por kind sin coincidencias mantiene examined y discarded.
	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/scriptorium/candidates?kind=episode", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("candidates kind=episode: código %d", rec.Code)
	}
	var byKind candidatesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &byKind); err != nil {
		t.Fatalf("candidates kind JSON: %v", err)
	}
	if byKind.Total != 0 || len(byKind.Candidates) != 0 {
		t.Errorf("kind=episode inesperado: %+v", byKind)
	}
	if byKind.Examined != expected.Examined || !reflect.DeepEqual(byKind.Discarded, expected.Discarded) {
		t.Errorf("examined/discarded con filtro kind inesperados: %+v", byKind)
	}
}

func TestCompressionCandidatesLimitCap(t *testing.T) {
	const count = 1005
	partSize := int64(8_000_000_000)
	items := make([]model.Item, 0, count)
	for i := 0; i < count; i++ {
		items = append(items, model.Item{
			ID:        fmt.Sprintf("plex:item:%d", i),
			Kind:      model.KindMovie,
			LibraryID: "libbig",
			Title:     fmt.Sprintf("Película %d", i),
			Media: []model.MediaVersion{{
				ID:            "v1",
				Width:         int64Ptr(1920),
				Height:        int64Ptr(1080),
				FrameRate:     float64Ptr(30),
				DurationMs:    int64Ptr(3600000),
				VideoCodec:    "h264",
				SizeBytes:     &partSize,
				AudioChannels: int64Ptr(2),
				Parts:         []model.MediaPart{{ID: "p", Path: fmt.Sprintf("/media/%d.mkv", i), SizeBytes: &partSize}},
			}},
		})
	}
	snap := &model.Snapshot{
		Server: model.ServerPlex,
		ReadAt: time.Now(),
		Libraries: []model.Library{
			{ID: "libbig", Name: "Grande", Kind: model.LibraryMovies},
		},
		Items: items,
	}
	srv, _ := newLoadedCompressionServer(t, snap, "")
	rec := doRequest(t, srv.Handler(), http.MethodGet, "/api/scriptorium/candidates?limit=2000", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("candidates limit=2000: código %d", rec.Code)
	}
	var got candidatesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("JSON: %v", err)
	}
	if got.Total != count {
		t.Errorf("total = %d, se esperaba %d", got.Total, count)
	}
	if len(got.Candidates) != 1000 {
		t.Errorf("candidatos = %d, se esperaba el máximo 1000", len(got.Candidates))
	}
}

func TestCompressionProbesAndJobs(t *testing.T) {
	type recorded struct {
		method   string
		path     string
		rawQuery string
		body     []byte
	}
	var mu sync.Mutex
	var records []recorded
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		records = append(records, recorded{r.Method, r.URL.Path, r.URL.RawQuery, body})
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, `{"accepted":true}`)
	}))
	defer worker.Close()
	last := func() recorded {
		mu.Lock()
		defer mu.Unlock()
		if len(records) == 0 {
			t.Fatal("el trabajador no recibió ninguna petición")
		}
		return records[len(records)-1]
	}

	srv, _ := newLoadedCompressionServer(t, compressionSnapshot(time.Now()), worker.URL)

	// Sonda correcta: llega {"path":...} y la respuesta del trabajador pasa tal cual.
	rec := doRequest(t, srv.Handler(), http.MethodPost, "/api/scriptorium/probes", `{"item_id":"plex:item:1"}`, testRemoteLocal)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("probes: código %d: %s", rec.Code, rec.Body.String())
	}
	if rec.Body.String() != `{"accepted":true}` {
		t.Errorf("cuerpo probes = %q", rec.Body.String())
	}
	req := last()
	if req.method != http.MethodPost || req.path != "/probes" {
		t.Errorf("probes recibido = %s %s", req.method, req.path)
	}
	var probeBody map[string]any
	if err := json.Unmarshal(req.body, &probeBody); err != nil {
		t.Fatalf("cuerpo probes JSON: %v", err)
	}
	if len(probeBody) != 1 || probeBody["path"] != "/media/una.mkv" {
		t.Errorf("cuerpo probes = %v", probeBody)
	}

	// Sonda con media_id explícito.
	rec = doRequest(t, srv.Handler(), http.MethodPost, "/api/scriptorium/probes", `{"item_id":"plex:item:1","media_id":"v1"}`, testRemoteLocal)
	if rec.Code != http.StatusAccepted {
		t.Errorf("probes con media_id: código %d", rec.Code)
	}

	// Errores de resolución.
	rec = doRequest(t, srv.Handler(), http.MethodPost, "/api/scriptorium/probes", `{"item_id":"plex:item:999"}`, testRemoteLocal)
	if rec.Code != http.StatusNotFound {
		t.Errorf("probes elemento inexistente: código %d, se esperaba 404", rec.Code)
	}
	rec = doRequest(t, srv.Handler(), http.MethodPost, "/api/scriptorium/probes", `{"item_id":"plex:item:1","media_id":"nope"}`, testRemoteLocal)
	if rec.Code != http.StatusNotFound {
		t.Errorf("probes versión inexistente: código %d, se esperaba 404", rec.Code)
	}
	rec = doRequest(t, srv.Handler(), http.MethodPost, "/api/scriptorium/probes", `{"item_id":"plex:item:0parts"}`, testRemoteLocal)
	if rec.Code != http.StatusNotFound {
		t.Errorf("probes versión sin partes: código %d, se esperaba 404", rec.Code)
	}
	rec = doRequest(t, srv.Handler(), http.MethodPost, "/api/scriptorium/probes", `{"item_id":"plex:item:2parts"}`, testRemoteLocal)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("probes dos partes: código %d, se esperaba 422", rec.Code)
	}
	if got := decodeError(t, rec); got != "la sonda solo admite versiones de un fichero" {
		t.Errorf("mensaje dos partes = %q", got)
	}

	// Recomposición: path y título del candidato (fórmula de compression para episodios).
	rec = doRequest(t, srv.Handler(), http.MethodPost, "/api/scriptorium/jobs", `{"item_id":"plex:item:ep"}`, testRemoteLocal)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("jobs episodio: código %d: %s", rec.Code, rec.Body.String())
	}
	req = last()
	if req.method != http.MethodPost || req.path != "/jobs" {
		t.Errorf("jobs recibido = %s %s", req.method, req.path)
	}
	var jobBody map[string]any
	if err := json.Unmarshal(req.body, &jobBody); err != nil {
		t.Fatalf("cuerpo jobs JSON: %v", err)
	}
	if len(jobBody) != 2 || jobBody["path"] != "/media/piloto.mkv" || jobBody["title"] != "Serie · T01E05 · Piloto" {
		t.Errorf("cuerpo jobs episodio = %v", jobBody)
	}

	rec = doRequest(t, srv.Handler(), http.MethodPost, "/api/scriptorium/jobs", `{"item_id":"plex:item:1"}`, testRemoteLocal)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("jobs película: código %d", rec.Code)
	}
	req = last()
	jobBody = nil
	if err := json.Unmarshal(req.body, &jobBody); err != nil {
		t.Fatalf("cuerpo jobs película JSON: %v", err)
	}
	if jobBody["path"] != "/media/una.mkv" || jobBody["title"] != "Una película" {
		t.Errorf("cuerpo jobs película = %v", jobBody)
	}

	// Rutas del proxy de compresión.
	rec = doRequest(t, srv.Handler(), http.MethodPost, "/api/scriptorium/engine/jobs/7/approve", "", testRemoteLocal)
	if rec.Code != http.StatusAccepted {
		t.Errorf("approve: código %d", rec.Code)
	}
	req = last()
	if req.method != http.MethodPost || req.path != "/jobs/7/approve" {
		t.Errorf("approve recibido = %s %s", req.method, req.path)
	}
	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/scriptorium/engine/status", "", testRemoteLocal)
	if rec.Code != http.StatusAccepted {
		t.Errorf("status proxy: código %d", rec.Code)
	}
	req = last()
	if req.method != http.MethodGet || req.path != "/status" {
		t.Errorf("status recibido = %s %s", req.method, req.path)
	}
	doRequest(t, srv.Handler(), http.MethodGet, "/api/scriptorium/engine/jobs?x=1", "", testRemoteLocal)
	req = last()
	if req.path != "/jobs" || req.rawQuery != "x=1" {
		t.Errorf("query recibida = %s?%s", req.path, req.rawQuery)
	}
}

func TestCompressionTrailingSlashNotProxied(t *testing.T) {
	var calls int32
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.WriteHeader(http.StatusAccepted)
	}))
	defer worker.Close()
	srv, _ := newLoadedCompressionServer(t, compressionSnapshot(time.Now()), worker.URL)

	for _, target := range []string{"/api/scriptorium/engine/jobs/", "/api/scriptorium/engine/probes/"} {
		rec := doRequest(t, srv.Handler(), http.MethodPost, target,
			`{"path":"/media/una.mkv","title":"libre"}`, testRemoteLocal)
		if rec.Code != http.StatusNotFound {
			t.Errorf("POST %s: código %d, se esperaba 404: %s", target, rec.Code, rec.Body.String())
		}
	}
	if got := atomic.LoadInt32(&calls); got != 0 {
		t.Fatalf("el trabajador recibió %d peticiones; se esperaban 0", got)
	}
}

func TestProbesBodyTooLarge(t *testing.T) {
	srv, _ := newLoadedCompressionServer(t, compressionSnapshot(time.Now()), "")
	body := `{"item_id":"` + strings.Repeat("a", maxMediaRequestBody+1) + `"}`
	rec := doRequest(t, srv.Handler(), http.MethodPost, "/api/scriptorium/probes", body, testRemoteLocal)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("cuerpo demasiado grande: código %d, se esperaba 413", rec.Code)
	}
	decodeError(t, rec)
}

func TestCompressionProxyDown(t *testing.T) {
	closed := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	closedURL := closed.URL
	closed.Close()

	opts := testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return basicSnapshot(time.Now()), nil
	})
	opts.CompressionURL = closedURL
	srv := newTestServer(t, opts)

	rec := doRequest(t, srv.Handler(), http.MethodGet, "/api/scriptorium/engine/status", "", testRemoteLocal)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("servicio caído: código %d, se esperaba 502", rec.Code)
	}
	msg := decodeError(t, rec)
	for _, want := range []string{"compresion", closedURL, "contenedor bibliotecario-trabajador"} {
		if !strings.Contains(msg, want) {
			t.Errorf("mensaje %q no contiene %q", msg, want)
		}
	}
}

func TestCompressionCandidatesFilterByItem(t *testing.T) {
	srv, _ := newLoadedCompressionServer(t, compressionSnapshot(time.Now()), "")
	rec := doRequest(t, srv.Handler(), http.MethodGet, "/api/scriptorium/candidates?item=plex:item:1", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("candidates item: código %d", rec.Code)
	}
	var got candidatesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("JSON: %v", err)
	}
	if got.Total == 0 || len(got.Candidates) != got.Total {
		t.Fatalf("filtro item inesperado: total=%d candidatos=%d", got.Total, len(got.Candidates))
	}
	for _, candidate := range got.Candidates {
		if candidate.ItemID != "plex:item:1" {
			t.Errorf("candidato de otro elemento: %s", candidate.ItemID)
		}
	}
	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/scriptorium/candidates?item=plex:item:no-existe", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("candidates item inexistente: código %d", rec.Code)
	}
	got = candidatesResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("JSON: %v", err)
	}
	if got.Total != 0 || len(got.Candidates) != 0 {
		t.Errorf("item inexistente debería dar lista vacía: total=%d len=%d", got.Total, len(got.Candidates))
	}
}

func TestScriptoriumRoutes(t *testing.T) {
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, r.URL.Path)
	}))
	defer worker.Close()
	srv, _ := newLoadedCompressionServer(t, compressionSnapshot(time.Now()), worker.URL)
	defer srv.Close()
	rec := doRequest(t, srv.Handler(), http.MethodGet, "/api/scriptorium/candidates?limit=1", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Errorf("candidates: código %d: %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/scriptorium/engine/status", "", testRemoteLocal)
	if rec.Code != http.StatusOK || rec.Body.String() != "/status" {
		t.Errorf("engine/status = %d %q", rec.Code, rec.Body.String())
	}
}
