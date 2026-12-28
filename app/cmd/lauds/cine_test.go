package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

var cineSourceHeaders = map[string][]string{
	"title.basics": {
		"tconst", "titleType", "primaryTitle", "originalTitle", "isAdult",
		"startYear", "endYear", "runtimeMinutes", "genres",
	},
	"title.akas": {
		"titleId", "ordering", "title", "region", "language", "types",
		"attributes", "isOriginalTitle",
	},
	"title.ratings":    {"tconst", "averageRating", "numVotes"},
	"title.principals": {"tconst", "ordering", "nconst", "category", "job", "characters"},
	"title.crew":       {"tconst", "directors", "writers"},
	"name.basics":      {"nconst", "primaryName", "birthYear", "deathYear", "primaryProfession", "knownForTitles"},
}

// cineFixture prepara los seis .tsv.gz con títulos de relleno suficientes para
// que imdb.Convert y cine.Build tengan algo que contar.
func cineFixture(t *testing.T, titles int) map[string][]byte {
	t.Helper()
	var basics [][]string
	for i := 1; i <= titles; i++ {
		id := fmt.Sprintf("tt%07d", i)
		basics = append(basics, []string{id, "movie", fmt.Sprintf("Película %d", i), fmt.Sprintf("Película %d", i), "0", "2000", `\N`, "90", "Drama"})
	}
	rows := map[string][][]string{
		"title.basics":     basics,
		"title.akas":       nil,
		"title.ratings":    nil,
		"title.principals": nil,
		"title.crew":       nil,
		"name.basics":      nil,
	}
	payloads := make(map[string][]byte, len(cineSourceHeaders))
	for name, header := range cineSourceHeaders {
		payloads[name+".tsv.gz"] = gzipTSV(t, header, rows[name])
	}
	return payloads
}

func gzipTSV(t *testing.T, header []string, rows [][]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	if _, err := gz.Write([]byte(strings.Join(header, "\t") + "\n")); err != nil {
		t.Fatalf("escribiendo cabecera: %v", err)
	}
	for _, row := range rows {
		if _, err := gz.Write([]byte(strings.Join(row, "\t") + "\n")); err != nil {
			t.Fatalf("escribiendo fila: %v", err)
		}
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("cerrando gzip: %v", err)
	}
	return buf.Bytes()
}

// cineFixtureState permite cambiar lo que sirve el httptest entre ejecuciones.
type cineFixtureState struct {
	mu       sync.Mutex
	lastMod  time.Time
	payloads map[string][]byte
}

func (s *cineFixtureState) set(lastMod time.Time, payloads map[string][]byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastMod = lastMod
	s.payloads = payloads
}

func startCineFixtureServer(t *testing.T, payloads map[string][]byte, lastMod time.Time) (*httptest.Server, *cineFixtureState) {
	t.Helper()
	state := &cineFixtureState{lastMod: lastMod, payloads: payloads}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		state.mu.Lock()
		mod := state.lastMod
		body, ok := state.payloads[name]
		state.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		if ims := r.Header.Get("If-Modified-Since"); ims != "" {
			if since, err := http.ParseTime(ims); err == nil && !since.Before(mod) {
				w.WriteHeader(http.StatusNotModified)
				return
			}
		}
		w.Header().Set("Last-Modified", mod.UTC().Format(http.TimeFormat))
		_, _ = w.Write(body)
	})
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return srv, state
}

func writeCineTestConfig(t *testing.T, sqlite, dir, baseURL string) string {
	t.Helper()
	data, err := json.Marshal(map[string]any{
		"sqlite": sqlite,
		"cine": map[string]any{
			"enabled":   true,
			"dir":       dir,
			"base_url":  baseURL,
			"min_ratio": 0.9,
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

func TestCineActualizarCreaAlDiaYForzar(t *testing.T) {
	binary := sqliteBinary(t)
	lastMod := time.Date(2026, 12, 18, 10, 20, 30, 0, time.UTC)
	srv, _ := startCineFixtureServer(t, cineFixture(t, 2), lastMod)
	dir := t.TempDir()
	configPath := writeCineTestConfig(t, binary, dir, srv.URL)
	dbPath := filepath.Join(dir, "cine.db")
	workDir := filepath.Join(dir, "trabajo")

	var stdout, stderr bytes.Buffer
	code := run([]string{"cine-actualizar", "-config", configPath}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("primera ejecución: código = %d; stderr: %s", code, stderr.String())
	}
	if _, err := os.Stat(dbPath); err != nil {
		t.Fatalf("no se creó cine.db: %v", err)
	}
	if _, err := os.Stat(workDir); !os.IsNotExist(err) {
		t.Fatalf("trabajo debía borrarse tras construir; Stat = %v", err)
	}
	progressRE := regexp.MustCompile(`(?m)^\d{2}:\d{2}:\d{2} títulos$`)
	if !progressRE.MatchString(stdout.String()) {
		t.Errorf("stdout sin frase de progreso con hora:\n%s", stdout.String())
	}
	firstDB, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("leer cine.db: %v", err)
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
		t.Error("cine.db cambió en la segunda ejecución sin -forzar")
	}

	stdout.Reset()
	stderr.Reset()
	code = run([]string{"cine-actualizar", "-config", configPath, "-forzar"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("ejecución con -forzar: código = %d; stderr: %s", code, stderr.String())
	}
	if strings.Contains(stdout.String(), "base de cine al día") {
		t.Errorf("con -forzar no debía decir «al día»: %q", stdout.String())
	}
	if !strings.Contains(stdout.String(), "importando") {
		t.Errorf("con -forzar debía reconstruir: %q", stdout.String())
	}
	forcedDB, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("leer cine.db tras -forzar: %v", err)
	}
	if bytes.Equal(secondDB, forcedDB) {
		t.Error("cine.db no se reconstruyó con -forzar")
	}
	if _, err := os.Stat(workDir); !os.IsNotExist(err) {
		t.Fatalf("trabajo debía borrarse tras -forzar; Stat = %v", err)
	}
}

func TestCineActualizarEncogidaNoPisaBase(t *testing.T) {
	binary := sqliteBinary(t)
	lastMod := time.Date(2026, 12, 18, 10, 20, 30, 0, time.UTC)
	srv, state := startCineFixtureServer(t, cineFixture(t, 2), lastMod)
	dir := t.TempDir()
	configPath := writeCineTestConfig(t, binary, dir, srv.URL)
	dbPath := filepath.Join(dir, "cine.db")

	var stdout, stderr bytes.Buffer
	if code := run([]string{"cine-actualizar", "-config", configPath}, &stdout, &stderr); code != 0 {
		t.Fatalf("construcción inicial: código = %d; stderr: %s", code, stderr.String())
	}
	goodDB, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("leer cine.db: %v", err)
	}

	state.set(lastMod.Add(time.Hour), cineFixture(t, 1))
	stdout.Reset()
	stderr.Reset()
	code := run([]string{"cine-actualizar", "-config", configPath, "-forzar"}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("ejecución encogida: código = %d; se esperaba 1; stderr: %s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "demasiado pequeña") {
		t.Errorf("stderr sin el error de encogimiento: %q", stderr.String())
	}
	afterDB, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("leer cine.db tras ErrShrunk: %v", err)
	}
	if !bytes.Equal(goodDB, afterDB) {
		t.Error("la base buena se pisó tras ErrShrunk")
	}
	workDir := filepath.Join(dir, "trabajo")
	if _, err := os.Stat(workDir); err != nil {
		t.Fatalf("trabajo debía conservarse tras el fallo; Stat = %v", err)
	}

	// IMDb ya no cambia (304), pero la última construcción no terminó:
	// no puede decir «al día»; vuelve a intentarlo (y vuelve a fallar).
	stdout.Reset()
	stderr.Reset()
	code = run([]string{"cine-actualizar", "-config", configPath}, &stdout, &stderr)
	if strings.Contains(stdout.String(), "base de cine al día") {
		t.Errorf("tras una construcción fallida no debía decir «al día»: %q", stdout.String())
	}
	if code != 1 {
		t.Fatalf("reintento: código = %d; se esperaba 1; stderr: %s", code, stderr.String())
	}
}

func TestCineActualizarSinBaseReconstruyeAunqueNoCambie(t *testing.T) {
	binary := sqliteBinary(t)
	lastMod := time.Date(2026, 12, 18, 10, 20, 30, 0, time.UTC)
	srv, _ := startCineFixtureServer(t, cineFixture(t, 2), lastMod)
	dir := t.TempDir()
	configPath := writeCineTestConfig(t, binary, dir, srv.URL)
	dbPath := filepath.Join(dir, "cine.db")

	var stdout, stderr bytes.Buffer
	if code := run([]string{"cine-actualizar", "-config", configPath}, &stdout, &stderr); code != 0 {
		t.Fatalf("construcción inicial: código = %d; stderr: %s", code, stderr.String())
	}
	if err := os.Remove(dbPath); err != nil {
		t.Fatalf("borrar cine.db de prueba: %v", err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"cine-actualizar", "-config", configPath}, &stdout, &stderr); code != 0 {
		t.Fatalf("segunda ejecución: código = %d; stderr: %s", code, stderr.String())
	}
	if strings.Contains(stdout.String(), "base de cine al día") {
		t.Errorf("sin cine.db no debía decir «al día»: %q", stdout.String())
	}
	if _, err := os.Stat(dbPath); err != nil {
		t.Fatalf("no se reconstruyó cine.db: %v", err)
	}
}

func TestCineActualizarBloqueoExclusivo(t *testing.T) {
	binary := sqliteBinary(t)
	dir := t.TempDir()
	configPath := writeCineTestConfig(t, binary, dir, "http://127.0.0.1:1")
	lockPath := filepath.Join(dir, "cine-actualizar.lock")
	lock, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		t.Fatalf("abrir cerrojo: %v", err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatalf("tomar cerrojo: %v", err)
	}

	var stdout, stderr bytes.Buffer
	code := run([]string{"cine-actualizar", "-config", configPath}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("código = %d; se esperaba 1; stderr: %s", code, stderr.String())
	}
	want := "ya hay otra cine-actualizar en marcha sobre " + dir
	if !strings.Contains(stderr.String(), want) {
		t.Errorf("stderr sin %q: %q", want, stderr.String())
	}
}

func TestCineActualizarDesactivado(t *testing.T) {
	data, err := json.Marshal(map[string]any{
		"cine": map[string]any{"enabled": false},
	})
	if err != nil {
		t.Fatalf("preparar configuración: %v", err)
	}
	configPath := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(configPath, data, 0o644); err != nil {
		t.Fatalf("escribir configuración: %v", err)
	}

	var stdout, stderr bytes.Buffer
	code := run([]string{"cine-actualizar", "-config", configPath}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("código = %d; se esperaba 2", code)
	}
	if !strings.Contains(strings.ToLower(stderr.String()), "cine") {
		t.Errorf("stderr sin mensaje sobre cine: %q", stderr.String())
	}
}
