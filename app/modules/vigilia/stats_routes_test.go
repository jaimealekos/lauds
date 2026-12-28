package vigilia

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"lauds/common/catalog"
	"lauds/common/model"
)

func withStatsClock(t *testing.T, now time.Time) {
	t.Helper()
	prev := statsNow
	statsNow = func() time.Time { return now }
	t.Cleanup(func() { statsNow = prev })
}

func withStatsLocation(t *testing.T, loc *time.Location) {
	t.Helper()
	prev := time.Local
	time.Local = loc
	t.Cleanup(func() { time.Local = prev })
}

func statsTestLocation(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		t.Fatalf("cargar Europe/Madrid: %v", err)
	}
	return loc
}

func statsRouteSnapshot(now time.Time) *model.Snapshot {
	durMovie := int64(120 * 60000)
	durEp := int64(30 * 60000)
	year := int64(2000)
	index := int64(1)
	movie := model.Item{
		ID: "plex:item:m1", Kind: model.KindMovie, LibraryID: "lib-movies", Title: "Peli",
		Year: &year, DurationMs: &durMovie,
		People: []model.Person{{Name: "DirUno", Role: model.RoleDirector, Order: 1}},
		Genres: []string{"Drama"}, AudienceRating: float64Ptr(8.0),
	}
	show := model.Item{ID: "plex:item:s1", Kind: model.KindShow, LibraryID: "lib-shows", Title: "Serie", Year: &year}
	season := model.Item{ID: "plex:item:se1", Kind: model.KindSeason, LibraryID: "lib-shows", ParentID: show.ID, Title: "T1", Index: &index}
	ep := model.Item{
		ID: "plex:item:ep1", Kind: model.KindEpisode, LibraryID: "lib-shows", ParentID: season.ID,
		Title: "Cap", Index: &index, DurationMs: &durEp,
	}
	history := []model.HistoryEntry{
		{UserID: "plex:user:1", ItemID: movie.ID, Kind: model.KindMovie, Title: movie.Title,
			ViewedAt: timePtr(now.Add(-2 * time.Hour)), Details: map[string]string{"device": "Salón"}},
		{UserID: "plex:user:2", ItemID: ep.ID, Kind: model.KindEpisode, Title: ep.Title,
			ViewedAt: timePtr(now.Add(-1 * time.Hour)), Details: map[string]string{"device_id": "7"}},
	}
	return &model.Snapshot{
		ReadAt: now,
		Libraries: []model.Library{
			{ID: "lib-movies", Name: "Películas", Kind: model.LibraryMovies},
			{ID: "lib-shows", Name: "Series", Kind: model.LibraryShows},
		},
		Items: []model.Item{movie, show, season, ep},
		Users: []model.User{
			{ID: "plex:user:1", Name: "Ana"},
			{ID: "plex:user:2", Name: "Ana"},
		},
		History: history,
	}
}

func float64Ptr(v float64) *float64  { return &v }
func timePtr(v time.Time) *time.Time { return &v }

func newStatsTestServer(t *testing.T, snap *model.Snapshot, refresh bool) *testServer {
	t.Helper()
	opts := testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) { return snap, nil })
	srv := newTestServer(t, opts)
	t.Cleanup(func() { _ = srv.Close() })
	if refresh {
		if err := srv.Refresh(context.Background()); err != nil {
			t.Fatalf("Refresh: %v", err)
		}
	}
	return srv
}

func TestStatsRoutesOKAndGzip(t *testing.T) {
	loc := statsTestLocation(t)
	withStatsLocation(t, loc)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, loc)
	withStatsClock(t, now)
	srv := newStatsTestServer(t, statsRouteSnapshot(now), true)
	targets := []string{
		"/api/vigilia/stats/status",
		"/api/vigilia/stats/summary",
		"/api/vigilia/stats/detail?mode=month_current",
		"/api/vigilia/stats/plays?mode=month_current",
		"/api/vigilia/stats/tops?dim=movies",
		"/api/vigilia/stats/rhythms",
		"/api/vigilia/stats/sessions",
		"/api/vigilia/stats/findings",
		"/api/vigilia/stats/library",
		"/api/vigilia/stats/ideas",
		"/api/vigilia/stats/year?year=2026",
		"/api/vigilia/stats/person?name=DirUno",
	}
	for _, target := range targets {
		rec := doRequest(t, srv.Handler(), http.MethodGet, target, "", testRemoteLocal)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d: %s", target, rec.Code, rec.Body.String())
		}
		if !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") || !json.Valid(rec.Body.Bytes()) {
			t.Fatalf("GET %s no devolvió JSON válido: %s", target, rec.Body.String())
		}
	}

	snap := statsRouteSnapshot(now)
	dur := int64(60 * 60000)
	snap.Items = make([]model.Item, 0, 30)
	snap.History = make([]model.HistoryEntry, 0, 205)
	for i := 0; i < 30; i++ {
		snap.Items = append(snap.Items, model.Item{
			ID: fmt.Sprintf("plex:item:x%02d", i), Kind: model.KindMovie, LibraryID: "lib-movies",
			Title: fmt.Sprintf("Peli %02d", i), DurationMs: &dur,
		})
	}
	for i := 0; i < 205; i++ {
		idx := i % 30
		snap.History = append(snap.History, model.HistoryEntry{
			UserID: "plex:user:1", ItemID: fmt.Sprintf("plex:item:x%02d", idx),
			Kind: model.KindMovie, Title: fmt.Sprintf("Peli %02d", idx),
			ViewedAt: timePtr(now.Add(-time.Duration(i) * time.Minute)),
		})
	}
	big := newStatsTestServer(t, snap, true)
	for _, target := range []string{
		"/api/vigilia/stats/tops?dim=movies",
		"/api/vigilia/stats/plays?mode=month_current",
	} {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		req.RemoteAddr = testRemoteLocal
		req.Header.Set("Accept-Encoding", "gzip")
		rec := httptest.NewRecorder()
		big.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET gzip %s = %d: %s", target, rec.Code, rec.Body.String())
		}
		if rec.Header().Get("Content-Encoding") != "gzip" {
			t.Fatalf("GET %s no salió comprimido (cabeceras %v)", target, rec.Header())
		}
		zr, err := gzip.NewReader(bytes.NewReader(rec.Body.Bytes()))
		if err != nil {
			t.Fatalf("abrir gzip de %s: %v", target, err)
		}
		body, err := io.ReadAll(zr)
		_ = zr.Close()
		if err != nil || !json.Valid(body) {
			t.Fatalf("cuerpo gzip de %s inválido: %v: %s", target, err, body)
		}
	}
}

func TestStatsRouteDefaultsAndLimits(t *testing.T) {
	loc := statsTestLocation(t)
	withStatsLocation(t, loc)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, loc)
	withStatsClock(t, now)
	dur := int64(60 * 60000)
	snap := &model.Snapshot{
		ReadAt:    now,
		Libraries: []model.Library{{ID: "lib-movies", Name: "Películas", Kind: model.LibraryMovies}},
	}
	items := make([]model.Item, 0, 30)
	for i := 0; i < 30; i++ {
		items = append(items, model.Item{
			ID: fmt.Sprintf("plex:item:x%02d", i), Kind: model.KindMovie, LibraryID: "lib-movies",
			Title: fmt.Sprintf("Peli %02d", i), DurationMs: &dur,
		})
	}
	snap.Items = items
	history := make([]model.HistoryEntry, 0, 205)
	for i := 0; i < 205; i++ {
		idx := i % 30
		history = append(history, model.HistoryEntry{
			UserID: "plex:user:1", ItemID: fmt.Sprintf("plex:item:x%02d", idx),
			Kind: model.KindMovie, Title: fmt.Sprintf("Peli %02d", idx),
			ViewedAt: timePtr(now.Add(-time.Duration(i) * time.Minute)),
		})
	}
	snap.History = history
	srv := newStatsTestServer(t, snap, true)

	rec := doRequest(t, srv.Handler(), http.MethodGet, "/api/vigilia/stats/tops?dim=movies", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("tops por defecto = %d: %s", rec.Code, rec.Body.String())
	}
	var tops []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &tops); err != nil {
		t.Fatalf("tops JSON: %v", err)
	}
	if len(tops) != 25 {
		t.Fatalf("tops por defecto = %d filas; se esperaban 25", len(tops))
	}
	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/vigilia/stats/tops?dim=movies&limit=500", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("tops limit 500 = %d", rec.Code)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &tops); err != nil || len(tops) != 30 {
		t.Fatalf("tops limit 500 = %d filas, %v", len(tops), err)
	}
	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/vigilia/stats/plays?mode=month_current", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("plays por defecto = %d: %s", rec.Code, rec.Body.String())
	}
	var page struct {
		Total int              `json:"total"`
		Rows  []map[string]any `json:"rows"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatalf("plays JSON: %v", err)
	}
	if page.Total != 205 || len(page.Rows) != 200 {
		t.Fatalf("plays por defecto = total %d, filas %d; se esperaba 205/200", page.Total, len(page.Rows))
	}
	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/vigilia/stats/plays?mode=month_current&limit=500", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("plays limit 500 = %d", rec.Code)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil || len(page.Rows) != 205 {
		t.Fatalf("plays limit 500 = %d filas, %v", len(page.Rows), err)
	}
}

func TestStatsRoutesErrors(t *testing.T) {
	loc := statsTestLocation(t)
	withStatsLocation(t, loc)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, loc)
	withStatsClock(t, now)
	srv := newStatsTestServer(t, statsRouteSnapshot(now), true)

	routes := []string{
		"/api/vigilia/stats/status",
		"/api/vigilia/stats/summary",
		"/api/vigilia/stats/detail",
		"/api/vigilia/stats/plays",
		"/api/vigilia/stats/tops",
		"/api/vigilia/stats/rhythms",
		"/api/vigilia/stats/sessions",
		"/api/vigilia/stats/findings",
		"/api/vigilia/stats/library",
		"/api/vigilia/stats/ideas",
		"/api/vigilia/stats/year",
		"/api/vigilia/stats/person",
	}
	for _, route := range routes {
		rec := doRequest(t, srv.Handler(), http.MethodPost, route, "{}", testRemoteLocal)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("POST %s = %d; se esperaba 405", route, rec.Code)
		}
		if rec.Header().Get("Allow") != http.MethodGet {
			t.Fatalf("Allow de %s = %q; se esperaba GET", route, rec.Header().Get("Allow"))
		}
		_ = decodeError(t, rec)
	}

	badTargets := []string{
		"/api/vigilia/stats/status?period=malo",
		"/api/vigilia/stats/summary?period=malo",
		"/api/vigilia/stats/library?period=malo",
		"/api/vigilia/stats/ideas?period=malo",
		"/api/vigilia/stats/detail?mode=malo",
		"/api/vigilia/stats/detail?mode=week&back=-1",
		"/api/vigilia/stats/detail?back=abc",
		"/api/vigilia/stats/plays?mode=week_current&limit=0",
		"/api/vigilia/stats/plays?mode=week_current&limit=501",
		"/api/vigilia/stats/plays?mode=week_current&limit=-1",
		"/api/vigilia/stats/plays?mode=week_current&offset=-1",
		"/api/vigilia/stats/plays?limit=abc",
		"/api/vigilia/stats/tops?dim=malo",
		"/api/vigilia/stats/tops?dim=movies&limit=0",
		"/api/vigilia/stats/tops?dim=movies&limit=501",
		"/api/vigilia/stats/year?year=abc",
	}
	for _, target := range badTargets {
		rec := doRequest(t, srv.Handler(), http.MethodGet, target, "", testRemoteLocal)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("GET %s = %d: %s; se esperaba 400", target, rec.Code, rec.Body.String())
		}
		_ = decodeError(t, rec)
	}

	for _, target := range []string{
		"/api/vigilia/stats/person?name=Nadie",
		"/api/vigilia/stats/person",
	} {
		rec := doRequest(t, srv.Handler(), http.MethodGet, target, "", testRemoteLocal)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("GET %s = %d: %s; se esperaba 404", target, rec.Code, rec.Body.String())
		}
		_ = decodeError(t, rec)
	}

	empty := newStatsTestServer(t, statsRouteSnapshot(now), false)
	rec := doRequest(t, empty.Handler(), http.MethodGet, "/api/vigilia/stats/status", "", testRemoteLocal)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status sin catálogo = %d; se esperaba 503", rec.Code)
	}
	_ = decodeError(t, rec)
}

func TestStatsCacheFollowsSnapshotPointer(t *testing.T) {
	loc := statsTestLocation(t)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, loc)
	snap1 := statsRouteSnapshot(now)
	snap2 := statsRouteSnapshot(now)
	current := snap1
	opts := testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) { return current, nil })
	srv := newTestServer(t, opts)
	t.Cleanup(func() { _ = srv.Close() })
	if err := srv.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	d1, ok := srv.Module.statsDataset()
	if !ok || d1 == nil {
		t.Fatal("sin Dataset con el catálogo cargado")
	}
	d2, ok := srv.Module.statsDataset()
	if !ok || d2 != d1 {
		t.Fatalf("mismo Snapshot debía reutilizar el Dataset")
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, ok := srv.Module.statsDataset()
			if !ok || got != d1 {
				t.Errorf("lectura concurrente no reutilizó el Dataset")
			}
		}()
	}
	wg.Wait()
	current = snap2
	if err := srv.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh 2: %v", err)
	}
	d3, ok := srv.Module.statsDataset()
	if !ok || d3 == nil || d3 == d1 {
		t.Fatalf("Snapshot nuevo debía rehacer el Dataset")
	}
}
