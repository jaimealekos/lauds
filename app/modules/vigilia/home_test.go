package vigilia

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"lauds/common/catalog"
	"lauds/common/model"
	"lauds/common/plexapi"
)

func withHomeClock(t *testing.T, now time.Time) {
	t.Helper()
	prev := homeNow
	homeNow = func() time.Time { return now }
	t.Cleanup(func() { homeNow = prev })
}

func newHomeTestServer(t *testing.T, snap *model.Snapshot, plexClient *plexapi.Client, refresh bool) *testServer {
	t.Helper()
	opts := testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return snap, nil
	})
	opts.Plex = plexClient
	srv := newTestServer(t, opts)
	t.Cleanup(func() { _ = srv.Close() })
	if refresh {
		if err := srv.Refresh(context.Background()); err != nil {
			t.Fatalf("Refresh: %v", err)
		}
	}
	return srv
}

func newHomePlexClient(t *testing.T, baseURL string) *plexapi.Client {
	t.Helper()
	prefs := filepath.Join(t.TempDir(), "Preferences.xml")
	if err := os.WriteFile(prefs, []byte(`<Preferences PlexOnlineToken="token-home"/>`), 0o600); err != nil {
		t.Fatalf("escribir Preferences.xml: %v", err)
	}
	client, err := plexapi.New(plexapi.Options{
		BaseURL:   baseURL,
		PrefsPath: prefs,
		ClientID:  "bibliotecario-nas",
		Logger:    log.New(io.Discard, "", 0),
	})
	if err != nil {
		t.Fatalf("plexapi.New: %v", err)
	}
	return client
}

func homeTimePtr(v time.Time) *time.Time { return &v }

func getHome(t *testing.T, srv *testServer, target string) (*httptest.ResponseRecorder, homeResponse) {
	t.Helper()
	rec := doRequest(t, srv.Handler(), http.MethodGet, target, "", testRemoteLocal)
	var resp homeResponse
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("respuesta home no JSON: %v: %s", err, rec.Body.String())
		}
	}
	return rec, resp
}

func homeResumeIDs(resume []homeResumeEntry) []string {
	ids := make([]string, 0, len(resume))
	for _, entry := range resume {
		ids = append(ids, entry.ID)
	}
	return ids
}

func TestHomePremieresDatesTieAndFilter(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.Local)
	withHomeClock(t, now)
	snap := &model.Snapshot{
		Server: model.ServerPlex,
		ReadAt: now,
		Libraries: []model.Library{
			{ID: "lib-movies", Kind: model.LibraryMovies, Source: model.Source{Server: model.ServerPlex, NativeID: "3"}},
			{ID: "lib-shows", Kind: model.LibraryShows, Source: model.Source{Server: model.ServerPlex, NativeID: "4"}},
			{ID: "lib-videos", Kind: model.LibraryVideos, Source: model.Source{Server: model.ServerPlex, NativeID: "5"}},
		},
		Items: []model.Item{
			{ID: "plex:item:old", Kind: model.KindMovie, LibraryID: "lib-movies", ReleaseDate: "2020-01-01"},
			{ID: "plex:item:today", Kind: model.KindMovie, LibraryID: "lib-movies", ReleaseDate: "2026-06-15"},
			{ID: "plex:item:tie-b", Kind: model.KindMovie, LibraryID: "lib-movies", ReleaseDate: "2025-05-05"},
			{ID: "plex:item:tie-a", Kind: model.KindMovie, LibraryID: "lib-movies", ReleaseDate: "2025-05-05"},
			{ID: "plex:item:future", Kind: model.KindMovie, LibraryID: "lib-movies", ReleaseDate: "2026-06-16"},
			{ID: "plex:item:year-only", Kind: model.KindMovie, LibraryID: "lib-movies", ReleaseDate: "2024"},
			{ID: "plex:item:month-only", Kind: model.KindMovie, LibraryID: "lib-movies", ReleaseDate: "2024-05"},
			{ID: "plex:item:bad-date", Kind: model.KindMovie, LibraryID: "lib-movies", ReleaseDate: "2024-13-01"},
			{ID: "plex:item:show", Kind: model.KindShow, LibraryID: "lib-movies", ReleaseDate: "2025-01-01"},
			{ID: "plex:item:video", Kind: model.KindVideo, LibraryID: "lib-movies", ReleaseDate: "2025-01-01"},
			{ID: "plex:item:movie-in-videos", Kind: model.KindMovie, LibraryID: "lib-videos", ReleaseDate: "2025-01-01"},
			{ID: "plex:item:movie-in-shows", Kind: model.KindMovie, LibraryID: "lib-shows", ReleaseDate: "2025-01-01"},
		},
	}
	srv := newHomeTestServer(t, snap, nil, true)

	rec, resp := getHome(t, srv, "/api/vigilia/home")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET home = %d: %s", rec.Code, rec.Body.String())
	}
	want := []string{"plex:item:today", "plex:item:tie-a", "plex:item:tie-b", "plex:item:old"}
	if strings.Join(resp.Premieres, ",") != strings.Join(want, ",") {
		t.Fatalf("premieres = %v; se esperaba %v", resp.Premieres, want)
	}
	if resp.ResumeSource != "catalog" || len(resp.Resume) != 0 || len(resp.Closet) != 0 {
		t.Fatalf("resto de respuesta inesperado: %+v", resp)
	}
}

func TestHomeResumeFromPlexLimitsAndUnknownIDs(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.Local)
	withHomeClock(t, now)
	dur := int64(10000)
	items := make([]model.Item, 0)
	for i := 1; i <= 5; i++ {
		items = append(items, model.Item{
			ID:         fmt.Sprintf("plex:item:%d", i),
			Kind:       model.KindMovie,
			LibraryID:  "lib-movies",
			DurationMs: &dur,
		})
	}
	snap := &model.Snapshot{
		Server: model.ServerPlex,
		ReadAt: now,
		Libraries: []model.Library{
			{ID: "lib-movies", Kind: model.LibraryMovies, Source: model.Source{Server: model.ServerPlex, NativeID: "3"}},
		},
		Items: items,
	}
	var gotQuery string
	plex := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/library/sections/3/all" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		gotQuery = r.URL.RawQuery
		_, _ = io.WriteString(w, `{"MediaContainer":{"Metadata":[`+
			`{"ratingKey":"1","viewOffset":500,"duration":10000,"lastViewedAt":1700000100},`+
			`{"ratingKey":"2","viewOffset":9000,"duration":10000,"lastViewedAt":1700000200},`+
			`{"ratingKey":"3","viewOffset":499,"duration":10000,"lastViewedAt":1700000300},`+
			`{"ratingKey":"4","viewOffset":9001,"duration":10000,"lastViewedAt":1700000400},`+
			`{"ratingKey":"5","viewOffset":1000,"duration":0,"lastViewedAt":1700000500},`+
			`{"ratingKey":"999","viewOffset":5000,"duration":10000,"lastViewedAt":1700000600},`+
			`{"ratingKey":"2","duration":10000,"lastViewedAt":1700000700}`+
			`]}}`)
	}))
	defer plex.Close()
	srv := newHomeTestServer(t, snap, newHomePlexClient(t, plex.URL), true)

	rec, resp := getHome(t, srv, "/api/vigilia/home")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET home = %d: %s", rec.Code, rec.Body.String())
	}
	if resp.ResumeSource != "plex" {
		t.Fatalf("resume_source = %q; se esperaba plex", resp.ResumeSource)
	}
	if len(resp.Resume) != 2 {
		t.Fatalf("resume = %+v; se esperaban 2 elementos", resp.Resume)
	}
	if resp.Resume[0].ID != "plex:item:2" || resp.Resume[0].PositionMs != 9000 || resp.Resume[0].DurationMs != 10000 {
		t.Fatalf("primer resume = %+v; se esperaba plex:item:2 al 9000/10000", resp.Resume[0])
	}
	if resp.Resume[1].ID != "plex:item:1" || resp.Resume[1].PositionMs != 500 || resp.Resume[1].DurationMs != 10000 {
		t.Fatalf("segundo resume = %+v; se esperaba plex:item:1 al 500/10000", resp.Resume[1])
	}
	if !strings.Contains(gotQuery, "X-Plex-Container-Size=60") {
		t.Fatalf("consulta a Plex = %q; se esperaba el tope de 60", gotQuery)
	}
}

func fallbackHomeSnapshot(now time.Time) *model.Snapshot {
	dur := int64(10000)
	zero := int64(0)
	return &model.Snapshot{
		Server: model.ServerPlex,
		ReadAt: now,
		Libraries: []model.Library{
			{ID: "lib-movies", Kind: model.LibraryMovies, Source: model.Source{Server: model.ServerPlex, NativeID: "3"}},
		},
		Items: []model.Item{
			{ID: "plex:item:1", Kind: model.KindMovie, LibraryID: "lib-movies", DurationMs: &dur},
			{ID: "plex:item:2", Kind: model.KindMovie, LibraryID: "lib-movies", DurationMs: &dur},
			{ID: "plex:item:3", Kind: model.KindMovie, LibraryID: "lib-movies", DurationMs: &dur},
			{ID: "plex:item:4", Kind: model.KindMovie, LibraryID: "lib-movies", DurationMs: &dur},
			{ID: "plex:item:5", Kind: model.KindMovie, LibraryID: "lib-movies"},
			{ID: "plex:item:6", Kind: model.KindMovie, LibraryID: "lib-movies", DurationMs: &zero},
			{ID: "plex:item:7", Kind: model.KindMovie, LibraryID: "lib-movies", DurationMs: &dur},
		},
		UserStates: []model.UserState{
			{UserID: "plex:user:1", ItemID: "plex:item:1", PositionMs: int64Ptr(500), LastPlayedAt: homeTimePtr(time.Date(2026, 6, 10, 10, 0, 0, 0, time.UTC))},
			{UserID: "plex:user:1", ItemID: "plex:item:2", PositionMs: int64Ptr(9000), LastPlayedAt: homeTimePtr(time.Date(2026, 6, 12, 10, 0, 0, 0, time.UTC))},
			{UserID: "plex:user:1", ItemID: "plex:item:3", PositionMs: int64Ptr(499), LastPlayedAt: homeTimePtr(time.Date(2026, 6, 11, 10, 0, 0, 0, time.UTC))},
			{UserID: "plex:user:1", ItemID: "plex:item:4", PositionMs: int64Ptr(9001), LastPlayedAt: homeTimePtr(time.Date(2026, 6, 11, 10, 0, 0, 0, time.UTC))},
			{UserID: "plex:user:1", ItemID: "plex:item:5", PositionMs: int64Ptr(5000)},
			{UserID: "plex:user:1", ItemID: "plex:item:6", PositionMs: int64Ptr(1000)},
			{UserID: "plex:user:2", ItemID: "plex:item:7", PositionMs: int64Ptr(5000), LastPlayedAt: homeTimePtr(time.Date(2026, 6, 13, 10, 0, 0, 0, time.UTC))},
		},
	}
}

func assertCatalogFallbackResume(t *testing.T, resp homeResponse) {
	t.Helper()
	if resp.ResumeSource != "catalog" {
		t.Fatalf("resume_source = %q; se esperaba catalog", resp.ResumeSource)
	}
	if len(resp.Resume) != 2 {
		t.Fatalf("resume = %+v; se esperaban 2 elementos", resp.Resume)
	}
	if resp.Resume[0].ID != "plex:item:2" || resp.Resume[0].PositionMs != 9000 || resp.Resume[0].DurationMs != 10000 {
		t.Fatalf("primer resume = %+v; se esperaba plex:item:2 al 9000/10000", resp.Resume[0])
	}
	if resp.Resume[1].ID != "plex:item:1" || resp.Resume[1].PositionMs != 500 || resp.Resume[1].DurationMs != 10000 {
		t.Fatalf("segundo resume = %+v; se esperaba plex:item:1 al 500/10000", resp.Resume[1])
	}
}

func TestHomeResumeFallbackWithoutClientAndPlexError(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.Local)
	withHomeClock(t, now)

	t.Run("sin cliente", func(t *testing.T) {
		srv := newHomeTestServer(t, fallbackHomeSnapshot(now), nil, true)
		rec, resp := getHome(t, srv, "/api/vigilia/home")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET home = %d: %s", rec.Code, rec.Body.String())
		}
		assertCatalogFallbackResume(t, resp)
	})

	t.Run("Plex con error", func(t *testing.T) {
		plex := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer plex.Close()
		srv := newHomeTestServer(t, fallbackHomeSnapshot(now), newHomePlexClient(t, plex.URL), true)
		rec, resp := getHome(t, srv, "/api/vigilia/home")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET home = %d: %s", rec.Code, rec.Body.String())
		}
		assertCatalogFallbackResume(t, resp)
	})
}

func TestHomeResumeFallbackWhenPlexIsSlow(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.Local)
	withHomeClock(t, now)
	started := make(chan struct{}, 1)
	plex := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case started <- struct{}{}:
		default:
		}
		<-r.Context().Done()
	}))
	defer plex.Close()
	srv := newHomeTestServer(t, fallbackHomeSnapshot(now), newHomePlexClient(t, plex.URL), true)

	start := time.Now()
	rec, resp := getHome(t, srv, "/api/vigilia/home")
	elapsed := time.Since(start)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET home = %d: %s", rec.Code, rec.Body.String())
	}
	assertCatalogFallbackResume(t, resp)
	select {
	case <-started:
	default:
		t.Fatal("no se llegó a pedir InProgress a Plex")
	}
	if elapsed > 4*time.Second {
		t.Fatalf("la petición tardó %s; el tope de Plex es de 2 s", elapsed)
	}
}

func TestHomeClosetEligibilityAndOtherAccount(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.Local)
	withHomeClock(t, now)
	old := now.AddDate(0, 0, -400)
	recent := now.AddDate(0, 0, -100)
	dur := int64(10000)
	snap := &model.Snapshot{
		Server: model.ServerPlex,
		ReadAt: now,
		Libraries: []model.Library{
			{ID: "lib-movies", Kind: model.LibraryMovies, Source: model.Source{Server: model.ServerPlex, NativeID: "3"}},
		},
		Items: []model.Item{
			{ID: "plex:item:in1", Kind: model.KindMovie, LibraryID: "lib-movies", AddedAt: homeTimePtr(old)},
			{ID: "plex:item:in-other", Kind: model.KindMovie, LibraryID: "lib-movies", AddedAt: homeTimePtr(old), DurationMs: &dur},
			{ID: "plex:item:out-owner", Kind: model.KindMovie, LibraryID: "lib-movies", AddedAt: homeTimePtr(old)},
			{ID: "plex:item:out-recent", Kind: model.KindMovie, LibraryID: "lib-movies", AddedAt: homeTimePtr(recent)},
			{ID: "plex:item:out-nil", Kind: model.KindMovie, LibraryID: "lib-movies"},
			{ID: "plex:item:out-premiere", Kind: model.KindMovie, LibraryID: "lib-movies", AddedAt: homeTimePtr(old), ReleaseDate: "2020-01-01"},
			{ID: "plex:item:out-resume", Kind: model.KindMovie, LibraryID: "lib-movies", AddedAt: homeTimePtr(old), DurationMs: &dur},
			{ID: "plex:item:out-show", Kind: model.KindShow, LibraryID: "lib-movies", AddedAt: homeTimePtr(old)},
			{ID: "plex:item:out-video", Kind: model.KindVideo, LibraryID: "lib-movies", AddedAt: homeTimePtr(old)},
		},
		UserStates: []model.UserState{
			{UserID: "plex:user:1", ItemID: "plex:item:out-owner", PlayCount: 1},
			{UserID: "plex:user:2", ItemID: "plex:item:in-other", PlayCount: 2, PositionMs: int64Ptr(5000), LastPlayedAt: homeTimePtr(now)},
			{UserID: "plex:user:1", ItemID: "plex:item:out-resume", PlayCount: 0, PositionMs: int64Ptr(5000), LastPlayedAt: homeTimePtr(now)},
		},
	}
	srv := newHomeTestServer(t, snap, nil, true)

	rec, resp := getHome(t, srv, "/api/vigilia/home")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET home = %d: %s", rec.Code, rec.Body.String())
	}
	if strings.Join(resp.Premieres, ",") != "plex:item:out-premiere" {
		t.Fatalf("premieres = %v; se esperaba solo out-premiere", resp.Premieres)
	}
	if got := homeResumeIDs(resp.Resume); strings.Join(got, ",") != "plex:item:out-resume" {
		t.Fatalf("resume = %v; se esperaba solo out-resume (la otra cuenta no cuenta)", got)
	}
	gotCloset := append([]string(nil), resp.Closet...)
	sort.Strings(gotCloset)
	wantCloset := []string{"plex:item:in-other", "plex:item:in1"}
	if strings.Join(gotCloset, ",") != strings.Join(wantCloset, ",") {
		t.Fatalf("closet = %v; se esperaba %v", gotCloset, wantCloset)
	}
}

func TestHomeClosetSeedStableAndDateDefault(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.Local)
	withHomeClock(t, now)
	old := now.AddDate(0, 0, -400)
	items := make([]model.Item, 0, 8)
	for i := 1; i <= 8; i++ {
		items = append(items, model.Item{
			ID:        fmt.Sprintf("plex:item:%02d", i),
			Kind:      model.KindMovie,
			LibraryID: "lib-movies",
			AddedAt:   homeTimePtr(old),
		})
	}
	snap := &model.Snapshot{
		Server: model.ServerPlex,
		ReadAt: now,
		Libraries: []model.Library{
			{ID: "lib-movies", Kind: model.LibraryMovies, Source: model.Source{Server: model.ServerPlex, NativeID: "3"}},
		},
		Items: items,
	}
	srv := newHomeTestServer(t, snap, nil, true)

	getCloset := func(target string) []string {
		t.Helper()
		rec, resp := getHome(t, srv, target)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d: %s", target, rec.Code, rec.Body.String())
		}
		if len(resp.Closet) != len(items) {
			t.Fatalf("closet de %s tiene %d elementos; se esperaban %d", target, len(resp.Closet), len(items))
		}
		return resp.Closet
	}

	first := getCloset("/api/vigilia/home?seed=7")
	second := getCloset("/api/vigilia/home?seed=7")
	if strings.Join(first, ",") != strings.Join(second, ",") {
		t.Fatalf("misma semilla dio órdenes distintos: %v y %v", first, second)
	}
	other := getCloset("/api/vigilia/home?seed=8")
	if strings.Join(first, ",") == strings.Join(other, ",") {
		t.Fatalf("semillas distintas dieron el mismo orden: %v", first)
	}
	byDate := getCloset("/api/vigilia/home")
	explicitDate := getCloset("/api/vigilia/home?seed=20260615")
	if strings.Join(byDate, ",") != strings.Join(explicitDate, ",") {
		t.Fatalf("sin semilla (%v) no coincide con la fecha local (%v)", byDate, explicitDate)
	}
}

func TestHomeEmptyListsAndErrors(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.Local)
	withHomeClock(t, now)
	emptySnap := &model.Snapshot{
		Server: model.ServerPlex,
		ReadAt: now,
		Libraries: []model.Library{
			{ID: "lib-movies", Kind: model.LibraryMovies, Source: model.Source{Server: model.ServerPlex, NativeID: "3"}},
		},
	}

	t.Run("listas vacías como arrays", func(t *testing.T) {
		srv := newHomeTestServer(t, emptySnap, nil, true)
		rec, resp := getHome(t, srv, "/api/vigilia/home")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET home = %d: %s", rec.Code, rec.Body.String())
		}
		if resp.Premieres == nil || resp.Resume == nil || resp.Closet == nil {
			t.Fatalf("las listas vacías deben ser [] y no null: %s", rec.Body.String())
		}
		if len(resp.Premieres) != 0 || len(resp.Resume) != 0 || len(resp.Closet) != 0 {
			t.Fatalf("listas inesperadas: %+v", resp)
		}
	})

	t.Run("405 con Allow GET", func(t *testing.T) {
		srv := newHomeTestServer(t, emptySnap, nil, true)
		rec := doRequest(t, srv.Handler(), http.MethodPost, "/api/vigilia/home", "", testRemoteLocal)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("POST home = %d; se esperaba 405", rec.Code)
		}
		if allow := rec.Header().Get("Allow"); allow != http.MethodGet {
			t.Fatalf("Allow = %q; se esperaba GET", allow)
		}
		_ = decodeError(t, rec)
	})

	t.Run("400 semilla no entera", func(t *testing.T) {
		srv := newHomeTestServer(t, emptySnap, nil, true)
		for _, target := range []string{"/api/vigilia/home?seed=abc", "/api/vigilia/home?seed=1.5", "/api/vigilia/home?seed="} {
			rec, _ := getHome(t, srv, target)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("GET %s = %d; se esperaba 400", target, rec.Code)
			}
			_ = decodeError(t, rec)
		}
	})

	t.Run("503 catálogo sin cargar", func(t *testing.T) {
		srv := newHomeTestServer(t, emptySnap, nil, false)
		rec, _ := getHome(t, srv, "/api/vigilia/home")
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("GET home sin catálogo = %d; se esperaba 503", rec.Code)
		}
		_ = decodeError(t, rec)
	})
}
