package vigilia

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"lauds/common/catalog"
	"lauds/common/model"
	"lauds/modules/vigilia/cine"
)

// buildAPITMDbDB crea una base de cine mínima con datos de TMDb.
func buildAPITMDbDB(t *testing.T, binary string) string {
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
INSERT INTO people VALUES (206, 'Keanu Reeves', 'keanu reeves', 1964, NULL, 'actor', 1, 'tmdb-keanu', 6384);
INSERT INTO people VALUES (-123, 'Olivia Nueva', 'olivia nueva', NULL, NULL, NULL, 1, 'tmdb-olivia', 123);
INSERT INTO credits VALUES (206, 133093, 'actor', 1, 'Neo', 0, 0);
INSERT INTO credits VALUES (-123, 133093, 'actor', 5, 'Olivia papel', 1, 0);
INSERT INTO tmdb_titles VALUES (133093);
INSERT INTO words VALUES ('keanu', 206);
INSERT INTO words VALUES ('olivia', -123);
INSERT INTO meta VALUES ('built_at', '%s'), ('source_at', '%s'), ('titles', '1'), ('people', '2'), ('credits', '2'), ('photos', '2'), ('schema', '2'), ('tmdb_updated_at', '2026-12-19T09:30:00Z'), ('tmdb_fingerprint', 'huella');
`, now, now)
	cmd := exec.Command(binary, db)
	cmd.Stdin = strings.NewReader(sql)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sqlite3 no pudo construir la base de cine: %v: %s", err, out)
	}
	return db
}

func TestTMDbPortraitRoutes(t *testing.T) {
	photoDir := t.TempDir()
	wantPhoto := []byte{0xff, 0xd8, 0xff, 0xd9}
	if err := os.WriteFile(filepath.Join(photoDir, "retrato1.jpg"), wantPhoto, 0o644); err != nil {
		t.Fatalf("escribir retrato: %v", err)
	}

	snap := &model.Snapshot{
		Server:    model.ServerPlex,
		ReadAt:    time.Now(),
		Libraries: []model.Library{{ID: "lib1", Name: "Películas", Kind: model.LibraryMovies}},
		Items: []model.Item{{
			ID:        "plex:item:1",
			Kind:      model.KindMovie,
			LibraryID: "lib1",
			Title:     "Una película",
		}},
	}

	opts := testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return snap, nil
	})
	opts.CinePhotosDir = photoDir
	srv := newTestServer(t, opts)
	defer srv.Close()
	handler := srv.Handler()

	rec := doRequest(t, handler, http.MethodGet, "/api/biblioteca/img/185/tmdb-retrato1.jpg", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET retrato = %d: %s", rec.Code, rec.Body.String())
	}
	if !bytes.Equal(rec.Body.Bytes(), wantPhoto) {
		t.Fatal("el retrato no se sirvió tal cual")
	}
	if got := rec.Header().Get("Content-Type"); got != "image/jpeg" {
		t.Errorf("Content-Type = %q; se esperaba image/jpeg", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Errorf("Cache-Control = %q", got)
	}
	etag := rec.Header().Get("ETag")
	if etag == "" {
		t.Error("retrato sin ETag")
	}

	head := doRequest(t, handler, http.MethodHead, "/api/biblioteca/img/185/tmdb-retrato1.jpg", "", testRemoteLocal)
	if head.Code != http.StatusOK || head.Body.Len() != 0 {
		t.Errorf("HEAD retrato = %d con %d bytes", head.Code, head.Body.Len())
	}
	if got := head.Header().Get("ETag"); got != etag {
		t.Errorf("ETag HEAD = %q; se esperaba %q", got, etag)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/biblioteca/img/185/tmdb-retrato1.jpg", nil)
	req.RemoteAddr = testRemoteLocal
	req.Header.Set("If-None-Match", etag)
	notModified := httptest.NewRecorder()
	handler.ServeHTTP(notModified, req)
	if notModified.Code != http.StatusNotModified {
		t.Errorf("If-None-Match = %d; se esperaba 304", notModified.Code)
	}

	for _, target := range []string{
		"/api/biblioteca/img/185/tmdb-../x.jpg",
		"/api/biblioteca/img/185/tmdb-a.b.jpg",
		"/api/biblioteca/img/185/tmdb-.jpg",
		"/api/biblioteca/img/185/tmdb-retrato1.png",
		"/api/biblioteca/img/0/tmdb-retrato1.jpg",
		"/api/biblioteca/img/-1/tmdb-retrato1.jpg",
		"/api/biblioteca/img/abc/tmdb-retrato1.jpg",
		"/api/biblioteca/img/185/tmdb-noexiste.jpg",
	} {
		rec := doRequest(t, handler, http.MethodGet, target, "", testRemoteLocal)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: código %d; se esperaba 404", target, rec.Code)
			continue
		}
		if msg := decodeError(t, rec); msg != "no hay retrato" {
			t.Errorf("%s: mensaje = %q", target, msg)
		}
	}

	rec = doRequest(t, handler, http.MethodGet, "/api/biblioteca/img/185/tmdb-retrato1.jpg", "", testRemotePublic)
	if rec.Code != http.StatusForbidden {
		t.Errorf("retrato desde IP pública = %d; se esperaba 403", rec.Code)
	}

	rec = doRequest(t, handler, http.MethodGet, "/api/biblioteca/img/185/portada.jpg", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET miniatura normal = %d: %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "image/jpeg" {
		t.Errorf("Content-Type de miniatura normal = %q", got)
	}

	noPhotos := newTestServer(t, testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return snap, nil
	}))
	defer noPhotos.Close()
	rec = doRequest(t, noPhotos.Handler(), http.MethodGet, "/api/biblioteca/img/185/tmdb-retrato1.jpg", "", testRemoteLocal)
	if rec.Code != http.StatusNotFound || decodeError(t, rec) != "no hay retrato" {
		t.Errorf("sin CinePhotosDir = %d: %s", rec.Code, rec.Body.String())
	}
}

func TestAPICineStatusTMDbFieldsAndPersonTM(t *testing.T) {
	binary := apiCineSQLiteBinary(t)
	db := buildAPITMDbDB(t, binary)
	snap := apiCineSnapshot(time.Now(), "tt0133093")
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
	waitCineStatus(t, srv.Handler(), func(st cineStatusResponse) bool {
		return st.State == "idle" && st.Info != nil && st.Info.Photos == 2
	})

	rec := doRequest(t, srv.Handler(), http.MethodGet, "/api/core/status", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/core/status = %d: %s", rec.Code, rec.Body.String())
	}
	var status struct {
		Cine struct {
			State         string     `json:"state"`
			BuiltAt       *time.Time `json:"built_at"`
			TMDbUpdatedAt string     `json:"tmdb_updated_at"`
			Photos        int64      `json:"photos"`
		} `json:"cine"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
		t.Fatalf("/api/core/status JSON: %v: %s", err, rec.Body.String())
	}
	if status.Cine.TMDbUpdatedAt != "2026-12-19T09:30:00Z" {
		t.Errorf("tmdb_updated_at = %q", status.Cine.TMDbUpdatedAt)
	}
	if status.Cine.Photos != 2 {
		t.Errorf("photos = %d; se esperaban 2", status.Cine.Photos)
	}

	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/vigilia/cine/people/tm0123", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/vigilia/cine/people/tm0123 = %d: %s", rec.Code, rec.Body.String())
	}
	var person cine.Person
	if err := json.Unmarshal(rec.Body.Bytes(), &person); err != nil {
		t.Fatalf("persona tm JSON: %v", err)
	}
	if person.ID != "tm0000123" || person.Name != "Olivia Nueva" || person.Photo != "tmdb-olivia" {
		t.Errorf("persona tm inesperada: %+v", person.PersonBrief)
	}
}

// buildNoTMDbCineDB crea una base de cine al día con Matrix y sin reparto de
// TMDb (tmdb_titles vacío).
func buildNoTMDbCineDB(t *testing.T, binary string) string {
	t.Helper()
	db := filepath.Join(t.TempDir(), "cine.db")
	// Base al día sin reparto de TMDb: tmdb_titles vacío.
	sql := fmt.Sprintf(`CREATE TABLE titles (id INTEGER PRIMARY KEY, type TEXT NOT NULL, title TEXT NOT NULL, title_es TEXT, original TEXT, year INTEGER, runtime INTEGER, genres TEXT, rating REAL, votes INTEGER);
CREATE TABLE people (id INTEGER PRIMARY KEY, name TEXT NOT NULL, name_norm TEXT NOT NULL, birth INTEGER, death INTEGER, professions TEXT, credits_n INTEGER NOT NULL, photo TEXT, tmdb INTEGER);
CREATE TABLE credits (person INTEGER NOT NULL, title INTEGER NOT NULL, role TEXT NOT NULL, ord INTEGER NOT NULL, part TEXT, src INTEGER NOT NULL DEFAULT 0, extra INTEGER NOT NULL DEFAULT 0);
CREATE TABLE tmdb_titles (title INTEGER PRIMARY KEY);
CREATE TABLE words (word TEXT NOT NULL, person INTEGER NOT NULL);
CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
INSERT INTO titles VALUES (133093, 'movie', 'The Matrix', 'Matrix', NULL, 1999, 136, 'Action,Sci-Fi', 8.7, 2000000);
INSERT INTO people VALUES (206, 'Keanu Reeves', 'keanu reeves', 1964, NULL, 'actor', 1, NULL, NULL);
INSERT INTO credits VALUES (206, 133093, 'actor', 1, 'Neo', 0, 0);
INSERT INTO words VALUES ('keanu', 206);
INSERT INTO meta VALUES ('built_at', '%s'), ('source_at', '%s'), ('titles', '1'), ('people', '1'), ('credits', '1'), ('schema', '2');
`, time.Now().UTC().Format(time.RFC3339), time.Now().UTC().Format(time.RFC3339))
	cmd := exec.Command(binary, db)
	cmd.Stdin = strings.NewReader(sql)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sqlite3 no pudo construir la base de cine: %v: %s", err, out)
	}
	return db
}

func TestAPIMissingTMDbTriggersUpdate(t *testing.T) {
	binary := apiCineSQLiteBinary(t)
	db := buildNoTMDbCineDB(t, binary)

	var calls int32
	update := func(ctx context.Context) error {
		atomic.AddInt32(&calls, 1)
		return nil
	}
	snap := &model.Snapshot{
		Server:    model.ServerPlex,
		ReadAt:    time.Now(),
		Libraries: []model.Library{{ID: "lib1", Name: "Películas", Kind: model.LibraryMovies}},
		Items: []model.Item{{
			ID: "plex:item:1", Kind: model.KindMovie, LibraryID: "lib1", Title: "Matrix",
			ExternalIDs: map[string]string{"imdb": "tt0133093", "tmdb": "550"},
		}},
	}
	opts := testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return snap, nil
	})
	opts.Cine = cine.Open(db, binary)
	opts.CineUpdate = update
	opts.CineRefreshInterval = 24 * time.Hour
	opts.CineMinInterval = time.Hour
	srv := newTestServer(t, opts)
	defer srv.Close()

	waitCycles(t, srv, 1)
	if err := srv.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for atomic.LoadInt32(&calls) < 1 {
		if time.Now().After(deadline) {
			t.Fatalf("timeout esperando CineUpdate por MissingTMDb; stderr: %s", srv.logger.Writer())
		}
		time.Sleep(10 * time.Millisecond)
	}
	waitCineStatus(t, srv.Handler(), func(st cineStatusResponse) bool {
		return st.State == "idle" && st.LibraryTitles == 1
	})
	baseCalls := atomic.LoadInt32(&calls)
	if baseCalls != 1 {
		t.Fatalf("llamadas = %d; se esperaba 1", baseCalls)
	}

	srv.cineMu.Lock()
	cycles := srv.cineCycles
	srv.cineMu.Unlock()
	if err := srv.Refresh(context.Background()); err != nil {
		t.Fatalf("segundo Refresh: %v", err)
	}
	waitCyclesAfter(t, srv, cycles)
	if got := atomic.LoadInt32(&calls); got != baseCalls {
		t.Fatalf("dentro de CineMinInterval se llamó %d veces; se esperaba %d", got, baseCalls)
	}

	rec := doRequest(t, srv.Handler(), http.MethodPost, "/api/vigilia/cine/refresh", "", testRemoteLocal)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("POST /api/vigilia/cine/refresh = %d: %s", rec.Code, rec.Body.String())
	}
	deadline = time.Now().Add(10 * time.Second)
	for atomic.LoadInt32(&calls) < baseCalls+1 {
		if time.Now().After(deadline) {
			t.Fatalf("POST /api/vigilia/cine/refresh no forzó la actualización")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func waitCycles(t *testing.T, srv *testServer, want uint64) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		srv.cineMu.Lock()
		cycles := srv.cineCycles
		srv.cineMu.Unlock()
		if cycles >= want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timeout esperando %d ciclos de cine", want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func waitCyclesAfter(t *testing.T, srv *testServer, previous uint64) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		srv.cineMu.Lock()
		cycles := srv.cineCycles
		srv.cineMu.Unlock()
		if cycles > previous {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("timeout esperando el siguiente ciclo de cine")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Una película que TMDb no tiene sigue en MissingTMDb tras actualizar: el
// ciclo siguiente no debe volver a lanzar la actualización por ella.
func TestAPIMissingTMDbRemembered(t *testing.T) {
	binary := apiCineSQLiteBinary(t)
	db := buildNoTMDbCineDB(t, binary)
	var calls int32
	snap := &model.Snapshot{
		Server:    model.ServerPlex,
		ReadAt:    time.Now(),
		Libraries: []model.Library{{ID: "lib1", Name: "Películas", Kind: model.LibraryMovies}},
		Items: []model.Item{{
			ID: "plex:item:1", Kind: model.KindMovie, LibraryID: "lib1", Title: "Matrix",
			ExternalIDs: map[string]string{"imdb": "tt0133093", "tmdb": "550"},
		}},
	}
	opts := testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return snap, nil
	})
	opts.Cine = cine.Open(db, binary)
	opts.CineUpdate = func(context.Context) error { // no consigue el reparto
		atomic.AddInt32(&calls, 1)
		return nil
	}
	opts.CineRefreshInterval = 24 * time.Hour
	opts.CineMinInterval = time.Nanosecond
	srv := newTestServer(t, opts)
	defer srv.Close()

	waitCycles(t, srv, 1)
	for round := 0; round < 2; round++ {
		srv.cineMu.Lock()
		cycles := srv.cineCycles
		srv.cineMu.Unlock()
		if err := srv.Refresh(context.Background()); err != nil {
			t.Fatalf("Refresh %d: %v", round, err)
		}
		waitCyclesAfter(t, srv, cycles)
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("CineUpdate se llamó %d veces; se esperaba 1 (la película sigue sin reparto y ya se conoce)", got)
	}
}

// Con una base que ya vale, la exportación se publica antes de una
// actualización larga, no al acabarla.
func TestAPICineExportBeforeLongUpdate(t *testing.T) {
	binary := apiCineSQLiteBinary(t)
	db := buildNoTMDbCineDB(t, binary)
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	defer close(release)
	snap := &model.Snapshot{
		Server:    model.ServerPlex,
		ReadAt:    time.Now(),
		Libraries: []model.Library{{ID: "lib1", Name: "Películas", Kind: model.LibraryMovies}},
		Items: []model.Item{{
			ID: "plex:item:1", Kind: model.KindMovie, LibraryID: "lib1", Title: "Matrix",
			ExternalIDs: map[string]string{"imdb": "tt0133093", "tmdb": "550"},
		}},
	}
	opts := testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return snap, nil
	})
	opts.Cine = cine.Open(db, binary)
	opts.CineUpdate = func(ctx context.Context) error { // no acaba hasta el final de la prueba
		select {
		case started <- struct{}{}:
		default:
		}
		select {
		case <-release:
		case <-ctx.Done():
		}
		return nil
	}
	// La base ya está vieja: todos los ciclos quieren actualizar, también el
	// de arranque, que aún no tiene la biblioteca y debe esperar a la lectura.
	opts.CineRefreshInterval = time.Nanosecond
	opts.CineMinInterval = time.Hour
	srv := newTestServer(t, opts)
	defer srv.Close()

	waitCycles(t, srv, 1)
	if err := srv.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("no empezó la actualización")
	}
	// El ciclo de arranque publica un cine vacío (sin biblioteca): hace falta
	// ver las personas de Matrix, que solo salen de la exportación con ids.
	deadline := time.Now().Add(10 * time.Second)
	for {
		rec := doRequest(t, srv.Handler(), http.MethodGet, "/api/biblioteca/sync/manifest", "", testRemoteLocal)
		var manifest struct {
			Cine *struct {
				People []struct {
					Rows int `json:"rows"`
				} `json:"people"`
			} `json:"cine"`
		}
		rows := 0
		if rec.Code == http.StatusOK && json.Unmarshal(rec.Body.Bytes(), &manifest) == nil && manifest.Cine != nil {
			for _, ref := range manifest.Cine.People {
				rows += ref.Rows
			}
		}
		if rows > 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("mientras dura la actualización, el manifiesto no tiene las personas de la biblioteca")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
