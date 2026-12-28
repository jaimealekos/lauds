package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"lauds/cmd/lauds/internal/config"
	"lauds/common/model"
	"lauds/modules/vigilia/cine"
)

// tmdbFakeState registra las peticiones al TMDb falso.
type tmdbFakeState struct {
	mu             sync.Mutex
	movieRequests  []string
	personRequests []string
	imageRequests  []string
	unauthorized   bool
}

func (s *tmdbFakeState) snapshot() (movies, people, images int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.movieRequests), len(s.personRequests), len(s.imageRequests)
}

func startTMDbFake(t *testing.T) (*httptest.Server, *tmdbFakeState) {
	t.Helper()
	state := &tmdbFakeState{}
	handler := http.NewServeMux()
	handler.HandleFunc("/movie/", func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/credits") {
			http.NotFound(w, r)
			return
		}
		state.mu.Lock()
		state.movieRequests = append(state.movieRequests, r.URL.Path)
		unauthorized := state.unauthorized
		state.mu.Unlock()
		if unauthorized {
			http.Error(w, "no autorizado", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":550,"cast":[
{"id":6384,"name":"Keanu Reeves","character":"Neo","order":0,"profile_path":"/keanu.jpg"},
{"id":999,"name":"Extra Uno","character":"Party Guest (uncredited)","order":1,"profile_path":"/extra.jpg"}
],"crew":[
{"id":789,"name":"Supervisor FX","job":"Supervisor","department":"Visual Effects","profile_path":"/fx.jpg"},
{"id":790,"name":"Compositor","job":"Music Supervisor","department":"Sound","profile_path":""}
]}`)
	})
	handler.HandleFunc("/person/", func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/external_ids") {
			http.NotFound(w, r)
			return
		}
		state.mu.Lock()
		state.personRequests = append(state.personRequests, r.URL.Path)
		state.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"imdb_id":""}`)
	})
	handler.HandleFunc("/img/", func(w http.ResponseWriter, r *http.Request) {
		state.mu.Lock()
		state.imageRequests = append(state.imageRequests, r.URL.Path)
		state.mu.Unlock()
		if r.URL.Path == "/img/missing.jpg" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write([]byte{0xff, 0xd8, 0xff, 0xd9})
	})
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return srv, state
}

func writeExportItems(t *testing.T, exportDir string, items []model.Item) {
	t.Helper()
	if err := os.MkdirAll(exportDir, 0o755); err != nil {
		t.Fatalf("crear exportación: %v", err)
	}
	var buf bytes.Buffer
	for _, item := range items {
		data, err := json.Marshal(item)
		if err != nil {
			t.Fatalf("serializar elemento de exportación: %v", err)
		}
		buf.Write(data)
		buf.WriteByte('\n')
	}
	if err := os.WriteFile(filepath.Join(exportDir, "items.jsonl"), buf.Bytes(), 0o644); err != nil {
		t.Fatalf("escribir items.jsonl: %v", err)
	}
}

func writeCineTMDbConfig(t *testing.T, sqlite, dir, exportDir, imdbURL, tmdbURL string) string {
	t.Helper()
	data, err := json.Marshal(map[string]any{
		"sqlite":     sqlite,
		"export_dir": exportDir,
		"cine": map[string]any{
			"enabled":   true,
			"dir":       dir,
			"base_url":  imdbURL,
			"min_ratio": 0.9,
			"tmdb": map[string]any{
				"enabled":   true,
				"base_url":  tmdbURL,
				"image_url": tmdbURL + "/img",
				"rps":       50,
				"refresh":   "720h",
			},
		},
	})
	if err != nil {
		t.Fatalf("preparar configuración: %v", err)
	}
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("escribir configuración: %v", err)
	}
	return path
}

func queryCineSQLite(t *testing.T, binary, db, query string) string {
	t.Helper()
	cmd := exec.Command(binary, db, query)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("sqlite3 con %q: %v: %s", query, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestCineActualizarTMDbConFotosYFullCasts(t *testing.T) {
	binary := sqliteBinary(t)
	dir := t.TempDir()
	exportDir := filepath.Join(dir, "exportacion")
	writeExportItems(t, exportDir, []model.Item{{
		ID: "plex:item:1", Kind: model.KindMovie, LibraryID: "lib1", Title: "Matrix",
		ExternalIDs: map[string]string{"tmdb": "550", "imdb": "tt0000001"},
	}})
	lastMod := time.Date(2026, 12, 18, 10, 20, 30, 0, time.UTC)
	imdbSrv, _ := startCineFixtureServer(t, cineFixture(t, 2), lastMod)
	tmdbSrv, fake := startTMDbFake(t)
	tokenPath := filepath.Join(dir, "tmdb.token")
	if err := os.WriteFile(tokenPath, []byte("token-secreto\n"), 0o644); err != nil {
		t.Fatalf("escribir token: %v", err)
	}
	configPath := writeCineTMDbConfig(t, binary, dir, exportDir, imdbSrv.URL, tmdbSrv.URL)
	dbPath := filepath.Join(dir, "cine.db")

	var stdout, stderr bytes.Buffer
	code := run([]string{"cine-actualizar", "-config", configPath}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("primera ejecución: código = %d; stderr: %s", code, stderr.String())
	}
	if _, err := os.Stat(dbPath); err != nil {
		t.Fatalf("no se creó cine.db: %v", err)
	}
	if got := queryCineSQLite(t, binary, dbPath, "SELECT count(*) FROM tmdb_titles"); got != "1" {
		t.Errorf("tmdb_titles = %s; se esperaba 1", got)
	}
	if got := queryCineSQLite(t, binary, dbPath, "SELECT count(*) FROM credits WHERE src = 1"); got != "3" {
		t.Errorf("créditos TMDb = %s; se esperaban 3", got)
	}
	if got := queryCineSQLite(t, binary, dbPath, "SELECT count(*) FROM credits WHERE src = 1 AND extra = 1"); got != "1" {
		t.Errorf("créditos TMDb extra = %s; se esperaba 1", got)
	}
	if got := queryCineSQLite(t, binary, dbPath, "SELECT COALESCE(photo,'') FROM people WHERE id = -6384"); got != "tmdb-keanu" {
		t.Errorf("photo de -6384 = %q; se esperaba tmdb-keanu", got)
	}
	if got := queryCineSQLite(t, binary, dbPath, "SELECT COALESCE(photo,'') FROM people WHERE id = -789"); got != "tmdb-fx" {
		t.Errorf("photo de -789 = %q; se esperaba tmdb-fx", got)
	}
	if got := queryCineSQLite(t, binary, dbPath, "SELECT count(*) FROM people WHERE photo IS NOT NULL"); got != "2" {
		t.Errorf("personas con photo = %s; se esperaban 2", got)
	}
	info, err := cine.Open(dbPath, binary).Info(context.Background())
	if err != nil {
		t.Fatalf("Info: %v", err)
	}
	if info.Photos != 2 || info.TMDbUpdatedAt.IsZero() {
		t.Errorf("Info = %+v; se esperaban Photos 2 y TMDbUpdatedAt no cero", info)
	}
	lib, err := cine.Open(dbPath, binary).Export(context.Background(), []string{"tt0000001"})
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	if len(lib.FullCasts) != 3 {
		t.Fatalf("FullCasts = %d; se esperaban 3: %+v", len(lib.FullCasts), lib.FullCasts)
	}
	if lib.FullCasts[0].Name != "Keanu Reeves" || lib.FullCasts[0].Photo != "tmdb-keanu" {
		t.Errorf("FullCasts[0] = %+v", lib.FullCasts[0])
	}
	if missing, err := cine.Open(dbPath, binary).MissingTMDb(context.Background(), []string{"tt0000001"}); err != nil || len(missing) != 0 {
		t.Errorf("MissingTMDb = %v, %v; se esperaba vacío", missing, err)
	}
	firstDB, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("leer cine.db: %v", err)
	}
	moviesBefore, peopleBefore, imagesBefore := fake.snapshot()
	if moviesBefore == 0 {
		t.Fatal("TMDb no recibió ninguna petición de película")
	}

	stdout.Reset()
	stderr.Reset()
	code = run([]string{"cine-actualizar", "-config", configPath}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("segunda ejecución: código = %d; stderr: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "base de cine al día") {
		t.Errorf("segunda ejecución sin «base de cine al día»: %q", stdout.String())
	}
	if strings.Contains(stdout.String(), "importando") {
		t.Errorf("la segunda ejecución no debía reconstruir: %q", stdout.String())
	}
	secondDB, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("leer cine.db tras 304: %v", err)
	}
	if !bytes.Equal(firstDB, secondDB) {
		t.Error("cine.db cambió en la segunda ejecución sin cambios")
	}
	moviesAfter, peopleAfter, imagesAfter := fake.snapshot()
	if moviesAfter != moviesBefore || peopleAfter != peopleBefore || imagesAfter != imagesBefore {
		t.Errorf("la segunda pasada hizo peticiones a TMDb: %d/%d/%d → %d/%d/%d",
			moviesBefore, peopleBefore, imagesBefore, moviesAfter, peopleAfter, imagesAfter)
	}
}

func TestCineActualizarTMDbLimite(t *testing.T) {
	binary := sqliteBinary(t)
	dir := t.TempDir()
	exportDir := filepath.Join(dir, "exportacion")
	writeExportItems(t, exportDir, []model.Item{
		{ID: "plex:item:1", Kind: model.KindMovie, LibraryID: "lib1", Title: "A",
			ExternalIDs: map[string]string{"tmdb": "550", "imdb": "tt0000001"}},
		{ID: "plex:item:2", Kind: model.KindMovie, LibraryID: "lib1", Title: "B",
			ExternalIDs: map[string]string{"tmdb": "551", "imdb": "tt0000002"}},
	})
	lastMod := time.Date(2026, 12, 18, 10, 20, 30, 0, time.UTC)
	imdbSrv, _ := startCineFixtureServer(t, cineFixture(t, 2), lastMod)
	tmdbSrv, fake := startTMDbFake(t)
	if err := os.WriteFile(filepath.Join(dir, "tmdb.token"), []byte("token"), 0o644); err != nil {
		t.Fatalf("escribir token: %v", err)
	}
	configPath := writeCineTMDbConfig(t, binary, dir, exportDir, imdbSrv.URL, tmdbSrv.URL)
	var stdout, stderr bytes.Buffer
	code := run([]string{"cine-actualizar", "-config", configPath, "-tmdb-limite", "1"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("cine-actualizar -tmdb-limite 1: código = %d; stderr: %s", code, stderr.String())
	}
	fake.mu.Lock()
	requests := append([]string(nil), fake.movieRequests...)
	fake.mu.Unlock()
	if len(requests) != 1 || requests[0] != "/movie/550/credits" {
		t.Errorf("peticiones de película = %v; se esperaba solo /movie/550/credits", requests)
	}
	if _, err := os.Stat(filepath.Join(dir, "tmdb", "salida")); !os.IsNotExist(err) {
		t.Errorf("con -tmdb-limite no debía crearse la salida normal; Stat = %v", err)
	}
	limitedTitles, err := os.ReadFile(filepath.Join(dir, "tmdb", "salida-limite", "titulos.tsv"))
	if err != nil {
		t.Fatalf("leer salida-limite/titulos.tsv: %v", err)
	}
	if !strings.Contains(string(limitedTitles), "tt0000001") || strings.Contains(string(limitedTitles), "tt0000002") {
		t.Errorf("salida-limite/titulos.tsv = %q; se esperaba solo tt0000001", limitedTitles)
	}
}

func TestCineActualizarTMDbSinToken(t *testing.T) {
	binary := sqliteBinary(t)
	dir := t.TempDir()
	exportDir := filepath.Join(dir, "exportacion")
	writeExportItems(t, exportDir, []model.Item{{
		ID: "plex:item:1", Kind: model.KindMovie, LibraryID: "lib1", Title: "A",
		ExternalIDs: map[string]string{"tmdb": "550", "imdb": "tt0000001"},
	}})
	lastMod := time.Date(2026, 12, 18, 10, 20, 30, 0, time.UTC)
	imdbSrv, _ := startCineFixtureServer(t, cineFixture(t, 2), lastMod)
	tmdbSrv, _ := startTMDbFake(t)
	configPath := writeCineTMDbConfig(t, binary, dir, exportDir, imdbSrv.URL, tmdbSrv.URL)
	tokenPath := filepath.Join(dir, "tmdb.token")
	var stdout, stderr bytes.Buffer
	code := run([]string{"cine-actualizar", "-config", configPath}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("sin token: código = %d; stderr: %s", code, stderr.String())
	}
	wantLine := "TMDb: sin token en " + tokenPath + "; se omite"
	if !strings.Contains(stdout.String(), wantLine) {
		t.Errorf("stdout sin %q: %q", wantLine, stdout.String())
	}
	dbPath := filepath.Join(dir, "cine.db")
	if got := queryCineSQLite(t, binary, dbPath, "SELECT count(*) FROM tmdb_titles"); got != "0" {
		t.Errorf("tmdb_titles = %s; se esperaba 0", got)
	}
	if got := queryCineSQLite(t, binary, dbPath, "SELECT count(*) FROM credits WHERE src = 1"); got != "0" {
		t.Errorf("créditos TMDb = %s; se esperaba 0", got)
	}
	info, err := cine.Open(dbPath, binary).Info(context.Background())
	if err != nil {
		t.Fatalf("Info: %v", err)
	}
	if !info.TMDbUpdatedAt.IsZero() || info.Photos != 0 {
		t.Errorf("Info sin TMDb = %+v", info)
	}
}

func TestCineActualizarTMDbSinExportacion(t *testing.T) {
	binary := sqliteBinary(t)
	dir := t.TempDir()
	exportDir := filepath.Join(dir, "exportacion-vacia")
	if err := os.MkdirAll(exportDir, 0o755); err != nil {
		t.Fatalf("crear exportación: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tmdb.token"), []byte("token"), 0o644); err != nil {
		t.Fatalf("escribir token: %v", err)
	}
	lastMod := time.Date(2026, 12, 18, 10, 20, 30, 0, time.UTC)
	imdbSrv, _ := startCineFixtureServer(t, cineFixture(t, 2), lastMod)
	tmdbSrv, _ := startTMDbFake(t)
	configPath := writeCineTMDbConfig(t, binary, dir, exportDir, imdbSrv.URL, tmdbSrv.URL)
	var stdout, stderr bytes.Buffer
	code := run([]string{"cine-actualizar", "-config", configPath}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("sin exportación: código = %d; stderr: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "TMDb: aún no hay exportación de la biblioteca; se omite") {
		t.Errorf("stdout sin el aviso de exportación: %q", stdout.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "cine.db")); err != nil {
		t.Fatalf("no se creó cine.db sin exportación: %v", err)
	}
}

func TestCineActualizarTMDbTokenMalo(t *testing.T) {
	binary := sqliteBinary(t)
	dir := t.TempDir()
	exportDir := filepath.Join(dir, "exportacion")
	writeExportItems(t, exportDir, []model.Item{{
		ID: "plex:item:1", Kind: model.KindMovie, LibraryID: "lib1", Title: "A",
		ExternalIDs: map[string]string{"tmdb": "550", "imdb": "tt0000001"},
	}})
	if err := os.WriteFile(filepath.Join(dir, "tmdb.token"), []byte("token-secreto"), 0o644); err != nil {
		t.Fatalf("escribir token: %v", err)
	}
	lastMod := time.Date(2026, 12, 18, 10, 20, 30, 0, time.UTC)
	imdbSrv, _ := startCineFixtureServer(t, cineFixture(t, 2), lastMod)
	tmdbSrv, fake := startTMDbFake(t)
	fake.mu.Lock()
	fake.unauthorized = true
	fake.mu.Unlock()
	configPath := writeCineTMDbConfig(t, binary, dir, exportDir, imdbSrv.URL, tmdbSrv.URL)
	var stdout, stderr bytes.Buffer
	code := run([]string{"cine-actualizar", "-config", configPath}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("token malo: código = %d; stderr: %s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "TMDb rechaza el token") {
		t.Errorf("stderr sin el error de token: %q", stderr.String())
	}
	if strings.Contains(stderr.String(), "token-secreto") || strings.Contains(stdout.String(), "token-secreto") {
		t.Errorf("la salida contiene el token: %q / %q", stdout.String(), stderr.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "cine.db")); err != nil {
		t.Fatalf("no se creó cine.db con token malo: %v", err)
	}
}

func TestTmdbStartupState(t *testing.T) {
	dir := t.TempDir()
	off := config.Config{Cine: config.Cine{TMDb: config.CineTMDb{Enabled: false}}}
	if got := tmdbStartupState(off); got != "no" {
		t.Errorf("tmdbStartupState desactivado = %q; se esperaba no", got)
	}
	cfg := config.Config{Cine: config.Cine{Dir: dir, TMDb: config.CineTMDb{Enabled: true}}}
	if got := tmdbStartupState(cfg); got != "sin token" {
		t.Errorf("tmdbStartupState sin fichero = %q; se esperaba sin token", got)
	}
	tokenPath := filepath.Join(dir, "tmdb.token")
	if err := os.WriteFile(tokenPath, []byte("  \n"), 0o644); err != nil {
		t.Fatalf("escribir token vacío: %v", err)
	}
	if got := tmdbStartupState(cfg); got != "sin token" {
		t.Errorf("tmdbStartupState con token vacío = %q; se esperaba sin token", got)
	}
	if err := os.WriteFile(tokenPath, []byte(" token-valido \n"), 0o644); err != nil {
		t.Fatalf("escribir token: %v", err)
	}
	if got := tmdbStartupState(cfg); got != "sí" {
		t.Errorf("tmdbStartupState con token = %q; se esperaba sí", got)
	}
}

func TestRunServirCineLineaArranqueYRetrato(t *testing.T) {
	binary := sqliteBinary(t)
	dir := t.TempDir()
	buildCineFixtureDB(t, binary, filepath.Join(dir, "cine.db"))
	photoDir := filepath.Join(dir, "tmdb", "fotos")
	if err := os.MkdirAll(photoDir, 0o755); err != nil {
		t.Fatalf("crear carpeta de retratos: %v", err)
	}
	photo := []byte("retrato-de-prueba")
	if err := os.WriteFile(filepath.Join(photoDir, "keanu.jpg"), photo, 0o644); err != nil {
		t.Fatalf("escribir retrato: %v", err)
	}
	configPath := writeCineServirConfig(t, binary, dir, true)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	opts := servirOptions{
		read: func(ctx context.Context) (*model.Snapshot, error) {
			return &model.Snapshot{
				ReadAt:    time.Now(),
				Libraries: []model.Library{{ID: "lib1", Name: "Películas", Kind: model.LibraryMovies}},
			}, nil
		},
	}
	var stdout, stderr lockedBuffer
	codes := startServirWith(ctx, opts, configPath, &stdout, &stderr)
	addr := waitAddress(t, &stdout, &stderr)
	if !strings.Contains(stderr.String(), "tmdb=sin token") {
		t.Errorf("stderr sin la línea de arranque con tmdb=sin token: %q", stderr.String())
	}
	resp, err := http.Get("http://" + addr + "/api/biblioteca/img/185/tmdb-keanu.jpg")
	if err != nil {
		t.Fatalf("GET retrato: %v", err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatalf("leer retrato: %v", err)
	}
	if resp.StatusCode != http.StatusOK || !bytes.Equal(body, photo) {
		t.Fatalf("GET retrato = %d con %q", resp.StatusCode, body)
	}
	cancel()
	if code := waitServeCode(t, codes, &stderr); code != 0 {
		t.Fatalf("código = %d; stderr: %s", code, stderr.String())
	}
}
