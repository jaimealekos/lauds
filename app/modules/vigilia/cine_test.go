package vigilia

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"lauds/common/catalog"
	"lauds/common/model"
	"lauds/modules/vigilia/cine"
)

// apiCineSQLiteBinary resuelve sqlite3 desde SQLITE3; si falta, se salta.
func apiCineSQLiteBinary(t *testing.T) string {
	t.Helper()
	raw := os.Getenv("SQLITE3")
	if raw == "" {
		t.Skip("SQLITE3 vacío: se omiten las pruebas de cine de la API")
	}
	if !filepath.IsAbs(raw) && strings.ContainsAny(raw, `/\`) {
		if dir, err := os.Getwd(); err == nil {
			for {
				candidate := filepath.Join(dir, raw)
				if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
					return candidate
				}
				parent := filepath.Dir(dir)
				if parent == dir {
					break
				}
				dir = parent
			}
		}
	}
	path, err := exec.LookPath(raw)
	if err != nil {
		t.Skipf("sqlite3 no disponible en %q: %v", raw, err)
	}
	return path
}

// buildAPICineDB crea una base de cine con dos películas, sus personas y créditos.
func buildAPICineDB(t *testing.T, binary string) string {
	t.Helper()
	db := filepath.Join(t.TempDir(), "cine.db")
	now := time.Now().UTC().Format(time.RFC3339)
	sql := fmt.Sprintf(`CREATE TABLE titles (id INTEGER PRIMARY KEY, type TEXT NOT NULL, title TEXT NOT NULL, title_es TEXT, original TEXT, year INTEGER, runtime INTEGER, genres TEXT, rating REAL, votes INTEGER);
CREATE TABLE people (id INTEGER PRIMARY KEY, name TEXT NOT NULL, name_norm TEXT NOT NULL, birth INTEGER, death INTEGER, professions TEXT, credits_n INTEGER NOT NULL, photo TEXT, tmdb INTEGER);
CREATE TABLE credits (person INTEGER NOT NULL, title INTEGER NOT NULL, role TEXT NOT NULL, ord INTEGER NOT NULL, part TEXT, src INTEGER NOT NULL DEFAULT 0, extra INTEGER NOT NULL DEFAULT 0);
CREATE TABLE tmdb_titles (title INTEGER PRIMARY KEY);
CREATE TABLE words (word TEXT NOT NULL, person INTEGER NOT NULL);
CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
INSERT INTO titles VALUES (133093, 'movie', 'The Matrix', 'Matrix', NULL, 1999, 136, 'Action,Sci-Fi', 8.7, 2000000);
INSERT INTO titles VALUES (5, 'movie', 'Todo sobre mi madre', NULL, NULL, 1999, 101, 'Drama', 7.9, 100000);
INSERT INTO people VALUES (206, 'Keanu Reeves', 'keanu reeves', 1964, NULL, 'actor,producer', 1, NULL, NULL);
INSERT INTO people VALUES (469, 'Pedro Almodóvar', 'pedro almodovar', 1949, NULL, 'writer,director', 2, NULL, NULL);
INSERT INTO people VALUES (120, 'Lana Wachowski', 'lana wachowski', 1965, NULL, 'director,writer', 2, NULL, NULL);
INSERT INTO credits VALUES (120, 133093, 'director', 1000, NULL, 0, 0);
INSERT INTO credits VALUES (120, 133093, 'writer', 1001, NULL, 0, 0);
INSERT INTO credits VALUES (206, 133093, 'actor', 1, 'Neo', 0, 0);
INSERT INTO credits VALUES (469, 5, 'director', 1000, NULL, 0, 0);
INSERT INTO credits VALUES (469, 5, 'writer', 1001, NULL, 0, 0);
INSERT INTO words VALUES ('keanu', 206);
INSERT INTO words VALUES ('reeves', 206);
INSERT INTO words VALUES ('pedro', 469);
INSERT INTO words VALUES ('almodovar', 469);
INSERT INTO words VALUES ('lana', 120);
INSERT INTO words VALUES ('wachowski', 120);
INSERT INTO meta VALUES ('built_at', '%s'), ('source_at', '%s'), ('titles', '2'), ('people', '3'), ('credits', '5'), ('schema', '2');
`, now, now)
	cmd := exec.Command(binary, db)
	cmd.Stdin = strings.NewReader(sql)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sqlite3 no pudo construir la base de cine: %v: %s", err, out)
	}
	return db
}

func apiCineSnapshot(readAt time.Time, ids ...string) *model.Snapshot {
	items := make([]model.Item, 0, len(ids))
	for i, id := range ids {
		items = append(items, model.Item{
			ID:          fmt.Sprintf("plex:item:%d", i+1),
			Kind:        model.KindMovie,
			LibraryID:   "lib1",
			Title:       "Película " + id,
			ExternalIDs: map[string]string{"imdb": id},
		})
	}
	return &model.Snapshot{
		Server:    model.ServerPlex,
		ReadAt:    readAt,
		Libraries: []model.Library{{ID: "lib1", Name: "Películas", Kind: model.LibraryMovies}},
		Items:     items,
	}
}

func waitCineStatus(t *testing.T, handler http.Handler, want func(cineStatusResponse) bool) cineStatusResponse {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	var lastBody string
	for {
		rec := doRequest(t, handler, http.MethodGet, "/api/vigilia/cine/status", "", testRemoteLocal)
		if rec.Code == http.StatusOK {
			var st cineStatusResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &st); err == nil {
				lastBody = rec.Body.String()
				if want(st) {
					return st
				}
			}
		} else {
			lastBody = fmt.Sprintf("código %d: %s", rec.Code, rec.Body.String())
		}
		if time.Now().After(deadline) {
			t.Fatalf("timeout esperando /api/vigilia/cine/status; último: %s", lastBody)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

type manifestCineJSON struct {
	Version string `json:"version"`
	Cine    *struct {
		People  []json.RawMessage `json:"people"`
		Casts   []json.RawMessage `json:"casts"`
		Credits []json.RawMessage `json:"credits"`
	} `json:"cine"`
}

func waitManifestCine(t *testing.T, handler http.Handler, wantPeople bool) manifestCineJSON {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	var lastBody string
	for {
		rec := doRequest(t, handler, http.MethodGet, "/api/biblioteca/sync/manifest", "", testRemoteLocal)
		if rec.Code == http.StatusOK {
			lastBody = rec.Body.String()
			var manifest manifestCineJSON
			if err := json.Unmarshal(rec.Body.Bytes(), &manifest); err == nil {
				if manifest.Cine != nil &&
					(!wantPeople || (len(manifest.Cine.People) > 0 && len(manifest.Cine.Casts) > 0 && len(manifest.Cine.Credits) > 0)) {
					return manifest
				}
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("timeout esperando manifiesto con cine; último: %s", lastBody)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestSixthDeliveryCineBaseAndRoutes(t *testing.T) {
	binary := apiCineSQLiteBinary(t)
	db := buildAPICineDB(t, binary)
	snap := apiCineSnapshot(time.Now(), "tt0133093", "tt0000005")
	opts := testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return snap, nil
	})
	opts.Cine = cine.Open(db, binary)
	opts.CineRefreshInterval = time.Hour
	opts.CineMinInterval = time.Hour
	srv := newTestServer(t, opts)
	defer srv.Close()
	if err := srv.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	st := waitCineStatus(t, srv.Handler(), func(st cineStatusResponse) bool {
		return st.State == "idle" && st.Info != nil && st.LibraryTitles == 2 && st.Missing == 0
	})
	if st.Error != "" {
		t.Errorf("error inesperado: %q", st.Error)
	}
	if st.Info.Titles != 2 || st.Info.People != 3 || st.Info.Credits != 5 {
		t.Errorf("info inesperada: %+v", st.Info)
	}
	if st.Info.BuiltAt.IsZero() {
		t.Error("info.built_at vacío")
	}

	manifest := waitManifestCine(t, srv.Handler(), true)
	if manifest.Cine == nil {
		t.Fatal("manifiesto sin cine")
	}

	rec := doRequest(t, srv.Handler(), http.MethodGet, "/api/vigilia/cine/people/nm0000206", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/vigilia/cine/people = %d: %s", rec.Code, rec.Body.String())
	}
	var person cine.Person
	if err := json.Unmarshal(rec.Body.Bytes(), &person); err != nil {
		t.Fatalf("persona JSON: %v", err)
	}
	if person.ID != "nm0000206" || person.Name != "Keanu Reeves" || len(person.Credits) == 0 {
		t.Fatalf("persona inesperada: %+v", person)
	}

	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/vigilia/cine/titles/tt0133093", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/vigilia/cine/titles = %d: %s", rec.Code, rec.Body.String())
	}
	var card cine.TitleCard
	if err := json.Unmarshal(rec.Body.Bytes(), &card); err != nil {
		t.Fatalf("título JSON: %v", err)
	}
	if card.Title.ID != "tt0133093" || card.Title.Name != "Matrix" || len(card.Credits) == 0 {
		t.Fatalf("título inesperado: %+v", card)
	}

	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/vigilia/cine/search?q=keanu&limit=10", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/vigilia/cine/search = %d: %s", rec.Code, rec.Body.String())
	}
	var search cineSearchResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &search); err != nil {
		t.Fatalf("búsqueda JSON: %v", err)
	}
	if len(search.People) != 1 || search.People[0].ID != "nm0000206" {
		t.Fatalf("búsqueda inesperada: %+v", search.People)
	}

	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/vigilia/cine/search?q=", "", testRemoteLocal)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"people":[]`) {
		t.Fatalf("búsqueda vacía = %d: %s", rec.Code, rec.Body.String())
	}

	for _, target := range []string{
		"/api/vigilia/cine/people/tt123",
		"/api/vigilia/cine/titles/nm0000206",
		"/api/vigilia/cine/search?q=keanu&limit=0",
		"/api/vigilia/cine/search?q=keanu&limit=101",
		"/api/vigilia/cine/search?q=keanu&limit=abc",
	} {
		rec := doRequest(t, srv.Handler(), http.MethodGet, target, "", testRemoteLocal)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: código %d: %s", target, rec.Code, rec.Body.String())
		}
		if msg := decodeError(t, rec); msg == "" {
			t.Errorf("%s: 400 sin mensaje", target)
		}
	}
	for _, target := range []string{
		"/api/vigilia/cine/people/nm999999",
		"/api/vigilia/cine/titles/tt9999999",
	} {
		rec := doRequest(t, srv.Handler(), http.MethodGet, target, "", testRemoteLocal)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s: código %d: %s", target, rec.Code, rec.Body.String())
		}
		_ = decodeError(t, rec)
	}

	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/vigilia/cine/refresh", "", testRemoteLocal)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET /api/vigilia/cine/refresh: código %d: %s", rec.Code, rec.Body.String())
	}
	_ = decodeError(t, rec)

	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/core/status", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/core/status = %d", rec.Code)
	}
	var status struct {
		Cine struct {
			State   string     `json:"state"`
			BuiltAt *time.Time `json:"built_at"`
		} `json:"cine"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
		t.Fatalf("/api/core/status JSON: %v", err)
	}
	if status.Cine.State != "idle" || status.Cine.BuiltAt == nil {
		t.Fatalf("cine en /api/core/status = %+v", status.Cine)
	}
}

func TestSixthDeliveryCineDisabled(t *testing.T) {
	srv := newTestServer(t, testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return apiCineSnapshot(time.Now()), nil
	}))
	defer srv.Close()

	for _, target := range []string{"/api/vigilia/cine/status", "/api/vigilia/cine/people/nm0000206", "/api/vigilia/cine/titles/tt0133093", "/api/vigilia/cine/search?q=keanu"} {
		rec := doRequest(t, srv.Handler(), http.MethodGet, target, "", testRemoteLocal)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s: código %d: %s", target, rec.Code, rec.Body.String())
		}
		if msg := decodeError(t, rec); msg != "la base de cine está desactivada" {
			t.Errorf("%s: mensaje = %q", target, msg)
		}
	}
	rec := doRequest(t, srv.Handler(), http.MethodPost, "/api/vigilia/cine/refresh", "", testRemoteLocal)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("POST /api/vigilia/cine/refresh desactivado: código %d: %s", rec.Code, rec.Body.String())
	}
	if msg := decodeError(t, rec); msg != "la base de cine está desactivada" {
		t.Errorf("mensaje desactivado = %q", msg)
	}

	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/core/status", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/core/status = %d", rec.Code)
	}
	var status struct {
		Cine struct {
			State   string     `json:"state"`
			BuiltAt *time.Time `json:"built_at"`
		} `json:"cine"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
		t.Fatalf("/api/core/status JSON: %v", err)
	}
	if status.Cine.State != "idle" || status.Cine.BuiltAt != nil {
		t.Fatalf("cine desactivado en /api/core/status = %+v", status.Cine)
	}
}

func TestSixthDeliveryCineNoDB(t *testing.T) {
	store := cine.Open(filepath.Join(t.TempDir(), "cine.db"), "sqlite3")
	opts := testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return apiCineSnapshot(time.Now(), "tt0133093"), nil
	})
	opts.Cine = store
	opts.CineRefreshInterval = time.Hour
	opts.CineMinInterval = time.Hour
	srv := newTestServer(t, opts)
	defer srv.Close()

	for _, target := range []string{
		"/api/vigilia/cine/people/nm0000206",
		"/api/vigilia/cine/titles/tt0133093",
		"/api/vigilia/cine/search?q=keanu",
	} {
		rec := doRequest(t, srv.Handler(), http.MethodGet, target, "", testRemoteLocal)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s: código %d: %s", target, rec.Code, rec.Body.String())
		}
		if msg := decodeError(t, rec); msg != "aún no hay base de cine" {
			t.Errorf("%s: mensaje = %q", target, msg)
		}
	}
	waitCineStatus(t, srv.Handler(), func(st cineStatusResponse) bool { return st.Info == nil })
}

func TestSixthDeliveryCineUpdateAndMinInterval(t *testing.T) {
	binary := apiCineSQLiteBinary(t)
	sourceDB := buildAPICineDB(t, binary)
	data, err := os.ReadFile(sourceDB)
	if err != nil {
		t.Fatalf("leer base de prueba: %v", err)
	}
	dbPath := filepath.Join(t.TempDir(), "cine.db")
	var calls int32
	update := func(ctx context.Context) error {
		atomic.AddInt32(&calls, 1)
		return os.WriteFile(dbPath, data, 0o644)
	}
	var current atomic.Pointer[model.Snapshot]
	current.Store(apiCineSnapshot(time.Now(), "tt0133093"))
	opts := testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return current.Load(), nil
	})
	opts.Cine = cine.Open(dbPath, binary)
	opts.CineUpdate = update
	opts.CineRefreshInterval = time.Hour
	opts.CineMinInterval = time.Hour
	srv := newTestServer(t, opts)
	defer srv.Close()
	if err := srv.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	waitCineStatus(t, srv.Handler(), func(st cineStatusResponse) bool {
		return st.State == "idle" && st.Info != nil && st.LibraryTitles == 1 && st.Missing == 0
	})
	waitManifestCine(t, srv.Handler(), true)
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("CineUpdate llamado %d veces; se esperaba 1", got)
	}

	current.Store(apiCineSnapshot(time.Now(), "tt0133093", "tt9999999"))
	if err := srv.Refresh(context.Background()); err != nil {
		t.Fatalf("segundo Refresh: %v", err)
	}
	waitCineStatus(t, srv.Handler(), func(st cineStatusResponse) bool {
		return st.State == "idle" && st.LibraryTitles == 2 && st.Missing == 1
	})
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("dentro de CineMinInterval CineUpdate se llamó %d veces; se esperaba 1", got)
	}

	rec := doRequest(t, srv.Handler(), http.MethodPost, "/api/vigilia/cine/refresh", "", testRemoteLocal)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("POST /api/vigilia/cine/refresh = %d: %s", rec.Code, rec.Body.String())
	}
	var accepted struct {
		State string `json:"state"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &accepted); err != nil || accepted.State == "" {
		t.Fatalf("respuesta de refresh inesperada: %v: %s", err, rec.Body.String())
	}
	deadline := time.Now().Add(10 * time.Second)
	for atomic.LoadInt32(&calls) < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := atomic.LoadInt32(&calls); got != 2 {
		t.Fatalf("POST /api/vigilia/cine/refresh no forzó la actualización: %d llamadas", got)
	}
	waitCineStatus(t, srv.Handler(), func(st cineStatusResponse) bool {
		return st.State == "idle" && st.LibraryTitles == 2
	})
}

func TestSixthDeliveryCineRefreshConflict(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var startOnce sync.Once
	var releaseOnce sync.Once
	releaseFn := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseFn()
	update := func(ctx context.Context) error {
		startOnce.Do(func() { close(started) })
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	opts := testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return apiCineSnapshot(time.Now(), "tt0133093"), nil
	})
	opts.Cine = cine.Open(filepath.Join(t.TempDir(), "cine.db"), "sqlite3")
	opts.CineUpdate = update
	opts.CineRefreshInterval = time.Hour
	opts.CineMinInterval = time.Hour
	srv := newTestServer(t, opts)
	// La actualización la lanza el ciclo que trae la biblioteca (lectura de Plex).
	waitCycles(t, srv, 1)
	if err := srv.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("CineUpdate no empezó")
	}
	rec := doRequest(t, srv.Handler(), http.MethodPost, "/api/vigilia/cine/refresh", "", testRemoteLocal)
	if rec.Code != http.StatusConflict {
		t.Fatalf("POST /api/vigilia/cine/refresh durante actualización = %d: %s", rec.Code, rec.Body.String())
	}
	if msg := decodeError(t, rec); msg != "ya se está actualizando la base de cine" {
		t.Errorf("mensaje 409 = %q", msg)
	}
	releaseFn()
	if err := srv.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

func TestSixthDeliveryCineUpdateErrorKeepsBase(t *testing.T) {
	binary := apiCineSQLiteBinary(t)
	db := buildAPICineDB(t, binary)
	var calls int32
	update := func(ctx context.Context) error {
		atomic.AddInt32(&calls, 1)
		return errors.New("fallo simulado de actualización de cine")
	}
	snap := apiCineSnapshot(time.Now(), "tt0133093", "tt9999999")
	opts := testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return snap, nil
	})
	opts.Cine = cine.Open(db, binary)
	opts.CineUpdate = update
	opts.CineRefreshInterval = time.Hour
	opts.CineMinInterval = time.Hour
	srv := newTestServer(t, opts)
	defer srv.Close()
	if err := srv.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	st := waitCineStatus(t, srv.Handler(), func(st cineStatusResponse) bool {
		return st.State == "error" && strings.Contains(st.Error, "fallo simulado") && st.LibraryTitles == 2
	})
	if st.Info == nil {
		t.Fatal("la base anterior debería seguir en info")
	}
	if atomic.LoadInt32(&calls) != 1 {
		t.Fatalf("CineUpdate llamado %d veces; se esperaba 1", atomic.LoadInt32(&calls))
	}

	rec := doRequest(t, srv.Handler(), http.MethodGet, "/api/vigilia/cine/titles/tt0133093", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("título tras error = %d: %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/vigilia/cine/people/nm0000206", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("persona tras error = %d: %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/vigilia/cine/search?q=keanu", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("búsqueda tras error = %d: %s", rec.Code, rec.Body.String())
	}

	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/core/status", "", testRemoteLocal)
	var status struct {
		Cine struct {
			State string `json:"state"`
		} `json:"cine"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
		t.Fatalf("/api/core/status JSON: %v", err)
	}
	if status.Cine.State != "error" {
		t.Fatalf("cine.state en /api/core/status = %q", status.Cine.State)
	}
}

func TestSixthDeliveryCineNoReexportSameIDs(t *testing.T) {
	binary := apiCineSQLiteBinary(t)
	db := buildAPICineDB(t, binary)
	store := cine.Open(db, binary)
	snap := apiCineSnapshot(time.Now(), "tt0133093", "tt0000005")
	opts := testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return snap, nil
	})
	opts.Cine = store
	opts.CineRefreshInterval = time.Hour
	opts.CineMinInterval = time.Hour
	srv := newTestServer(t, opts)
	defer srv.Close()
	if err := srv.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	waitCineStatus(t, srv.Handler(), func(st cineStatusResponse) bool {
		return st.State == "idle" && st.Info != nil && st.LibraryTitles == 2 && st.Missing == 0
	})

	srv.cineMu.Lock()
	cyclesBefore := srv.cineCycles
	srv.cineMu.Unlock()
	var exports int32
	srv.cineMu.Lock()
	srv.cineExportFn = func(ctx context.Context, ids []string) (*cine.Library, error) {
		atomic.AddInt32(&exports, 1)
		return store.Export(ctx, ids)
	}
	srv.cineMu.Unlock()

	if err := srv.Refresh(context.Background()); err != nil {
		t.Fatalf("segundo Refresh: %v", err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		srv.cineMu.Lock()
		cycles := srv.cineCycles
		srv.cineMu.Unlock()
		if cycles > cyclesBefore {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("timeout esperando el segundo ciclo de cine")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := atomic.LoadInt32(&exports); got != 0 {
		t.Fatalf("se volvió a exportar %d veces con los mismos ids y la misma base", got)
	}
}

func TestSixthDeliveryCineStatusOnlyGet(t *testing.T) {
	opts := testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return apiCineSnapshot(time.Now()), nil
	})
	opts.Cine = cine.Open(filepath.Join(t.TempDir(), "cine.db"), "sqlite3")
	opts.CineRefreshInterval = time.Hour
	opts.CineMinInterval = time.Hour
	srv := newTestServer(t, opts)
	defer srv.Close()

	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		rec := doRequest(t, srv.Handler(), method, "/api/vigilia/cine/status", "", testRemoteLocal)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s /api/vigilia/cine/status = %d: %s", method, rec.Code, rec.Body.String())
		}
		if allow := rec.Header().Get("Allow"); allow != http.MethodGet {
			t.Errorf("Allow = %q; se esperaba GET", allow)
		}
		if msg := decodeError(t, rec); msg == "" {
			t.Errorf("%s /api/vigilia/cine/status: 405 sin mensaje", method)
		}
	}
	rec := doRequest(t, srv.Handler(), http.MethodGet, "/api/vigilia/cine/status", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/vigilia/cine/status = %d: %s", rec.Code, rec.Body.String())
	}
}

func TestSixthDeliveryCineRefreshRetornaConUpdateBloqueado(t *testing.T) {
	started := make(chan struct{})
	var startOnce sync.Once
	update := func(ctx context.Context) error {
		startOnce.Do(func() { close(started) })
		<-ctx.Done()
		return ctx.Err()
	}
	opts := testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return apiCineSnapshot(time.Now(), "tt0133093"), nil
	})
	opts.Cine = cine.Open(filepath.Join(t.TempDir(), "cine.db"), "sqlite3")
	opts.CineUpdate = update
	opts.CineRefreshInterval = time.Hour
	opts.CineMinInterval = time.Hour
	srv := newTestServer(t, opts)
	defer srv.Close()
	// La actualización la lanza el ciclo que trae la biblioteca (lectura de Plex).
	waitCycles(t, srv, 1)
	if err := srv.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("CineUpdate no empezó")
	}

	begin := time.Now()
	if err := srv.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if elapsed := time.Since(begin); elapsed > 2*time.Second {
		t.Fatalf("Refresh tardó %v con CineUpdate bloqueado", elapsed)
	}
}

func TestCineIDsOfSoloPeliculasSeriesYVideos(t *testing.T) {
	snap := &model.Snapshot{Items: []model.Item{
		{Kind: model.KindMovie, ExternalIDs: map[string]string{"imdb": "tt0000003"}},
		{Kind: model.KindShow, ExternalIDs: map[string]string{"imdb": "tt0000001"}},
		{Kind: model.KindVideo, ExternalIDs: map[string]string{"imdb": " tt0000002 "}},
		{Kind: model.KindEpisode, ExternalIDs: map[string]string{"imdb": "tt0000009"}},
		{Kind: model.KindSeason, ExternalIDs: map[string]string{"imdb": "tt0000008"}},
		{Kind: model.KindMovie, ExternalIDs: map[string]string{"imdb": "tt0000003"}},
		{Kind: model.KindMovie},
	}}
	got := cineIDsOf(snap)
	want := []string{"tt0000001", "tt0000002", "tt0000003"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("cineIDsOf = %v; se esperaba %v (sin episodios ni temporadas)", got, want)
	}
}

func TestCineSoloActualizaPorIDsQueFaltanNuevos(t *testing.T) {
	binary := apiCineSQLiteBinary(t)
	sourceDB := buildAPICineDB(t, binary)
	data, err := os.ReadFile(sourceDB)
	if err != nil {
		t.Fatalf("leer base de prueba: %v", err)
	}
	dbPath := filepath.Join(t.TempDir(), "cine.db")
	var calls int32
	update := func(ctx context.Context) error {
		atomic.AddInt32(&calls, 1)
		return os.WriteFile(dbPath, data, 0o644)
	}
	var current atomic.Pointer[model.Snapshot]
	// tt9999999 no está en IMDb: sigue faltando tras actualizar.
	current.Store(apiCineSnapshot(time.Now(), "tt0133093", "tt9999999"))
	opts := testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return current.Load(), nil
	})
	opts.Cine = cine.Open(dbPath, binary)
	opts.CineUpdate = update
	opts.CineRefreshInterval = time.Hour
	opts.CineMinInterval = time.Nanosecond
	srv := newTestServer(t, opts)
	defer srv.Close()

	refreshAndWait := func(titles int) {
		t.Helper()
		if err := srv.Refresh(context.Background()); err != nil {
			t.Fatalf("Refresh: %v", err)
		}
		waitCineStatus(t, srv.Handler(), func(st cineStatusResponse) bool {
			return st.State == "idle" && st.LibraryTitles == titles && st.Missing == titles-1
		})
	}
	// La primera lectura actualiza (sin base al arrancar, y tt9999999 falta).
	refreshAndWait(2)
	base := atomic.LoadInt32(&calls)
	if base == 0 {
		t.Fatal("primera lectura: CineUpdate no se llamó")
	}
	refreshAndWait(2)
	if got := atomic.LoadInt32(&calls); got != base {
		t.Fatalf("el mismo id que IMDb no tiene volvió a lanzar la actualización: %d llamadas; se esperaban %d", got, base)
	}
	current.Store(apiCineSnapshot(time.Now(), "tt0133093", "tt9999999", "tt8888888"))
	refreshAndWait(3)
	if got := atomic.LoadInt32(&calls); got != base+1 {
		t.Fatalf("un id nuevo que falta debía lanzar la actualización: %d llamadas; se esperaban %d", got, base+1)
	}
}
