package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"lauds/common/model"
	"lauds/core/configfile"
)

// lockedBuffer es un bytes.Buffer seguro para leerlo mientras otra goroutine escribe.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// startServir lanza runServir en una goroutine y devuelve el canal con su código.
func startServir(ctx context.Context, args []string, stdout, stderr io.Writer) <-chan int {
	codeCh := make(chan int, 1)
	go func() {
		codeCh <- runServir(ctx, args, stdout, stderr)
	}()
	return codeCh
}

// waitAddress espera en stdout la línea con la dirección real de escucha.
func waitAddress(t *testing.T, out *lockedBuffer, errOut *lockedBuffer) string {
	t.Helper()
	const prefix = "lauds: escuchando en "
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		text := out.String()
		if idx := strings.Index(text, prefix); idx >= 0 {
			rest := text[idx+len(prefix):]
			if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
				return strings.TrimSpace(rest[:nl])
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timeout esperando la dirección en stdout: %q; stderr: %s", out.String(), errOut.String())
	return ""
}

// waitLoaded sondea /api/core/status hasta que el catálogo esté cargado.
func waitLoaded(t *testing.T, base string, timeout time.Duration, out, errOut *lockedBuffer) {
	t.Helper()
	client := &http.Client{Timeout: 5 * time.Second}
	deadline := time.Now().Add(timeout)
	var last string
	for {
		resp, err := client.Get(base + "/api/core/status")
		if err != nil {
			last = err.Error()
		} else {
			body, readErr := io.ReadAll(resp.Body)
			resp.Body.Close()
			if readErr != nil {
				last = readErr.Error()
			} else {
				last = string(body)
				if resp.StatusCode == http.StatusOK {
					var status struct {
						Catalog struct {
							Loaded    bool   `json:"loaded"`
							LastError string `json:"last_error"`
						} `json:"catalog"`
					}
					if json.Unmarshal(body, &status) == nil && status.Catalog.Loaded {
						return
					}
				}
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("timeout esperando loaded; última respuesta: %s\nstdout: %s\nstderr: %s",
				last, out.String(), errOut.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// waitServeCode espera el código de salida de runServir.
func waitServeCode(t *testing.T, codes <-chan int, stderr *lockedBuffer) int {
	t.Helper()
	select {
	case code := <-codes:
		return code
	case <-time.After(20 * time.Second):
		t.Fatalf("timeout esperando que servir termine; stderr: %s", stderr.String())
		return -1
	}
}

func TestRunServirFixture(t *testing.T) {
	binary := sqliteBinary(t)
	fixture := filepath.Join(t.TempDir(), "fixture.db")
	buildFixture(t, binary, fixture, "")
	names := libraryNames(t, binary, fixture)
	if len(names) == 0 {
		t.Fatalf("la fixture no tiene bibliotecas")
	}

	work := t.TempDir()
	t.Chdir(work)
	t.Setenv("PATH", filepath.Dir(binary)+string(os.PathListSeparator)+os.Getenv("PATH"))
	configPath := writeServirTestConfig(t, "0s")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var stdout, stderr lockedBuffer
	codes := startServir(ctx, []string{
		"-copia", fixture,
		"-escuchar", "127.0.0.1:0",
		"-config", configPath,
	}, &stdout, &stderr)

	addr := waitAddress(t, &stdout, &stderr)
	base := "http://" + addr
	waitLoaded(t, base, 10*time.Second, &stdout, &stderr)

	resp, err := http.Get(base + "/api/biblioteca/libraries")
	if err != nil {
		t.Fatalf("GET /api/biblioteca/libraries: %v", err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatalf("no se pudo leer /api/biblioteca/libraries: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/biblioteca/libraries = %d: %s", resp.StatusCode, body)
	}
	var libs []struct {
		Library struct {
			Name string `json:"name"`
		} `json:"library"`
	}
	if err := json.Unmarshal(body, &libs); err != nil {
		t.Fatalf("/api/biblioteca/libraries no es JSON válido: %v: %s", err, body)
	}
	got := map[string]bool{}
	for _, lib := range libs {
		got[lib.Library.Name] = true
	}
	for _, name := range names {
		if !got[name] {
			t.Fatalf("falta la biblioteca %q en /api/biblioteca/libraries: %s", name, body)
		}
	}

	cancel()
	if code := waitServeCode(t, codes, &stderr); code != 0 {
		t.Fatalf("código = %d; se esperaba 0; stderr: %s", code, stderr.String())
	}
}

func TestRunServirBrokenConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config-roto.json")
	if err := os.WriteFile(path, []byte("{roto"), 0o644); err != nil {
		t.Fatalf("no se pudo escribir %s: %v", path, err)
	}
	var stdout, stderr lockedBuffer
	code := runServir(context.Background(), []string{"-config", path}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("código = %d; se esperaba 2; stderr: %s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), path) {
		t.Fatalf("stderr sin el nombre del fichero %q: %q", path, stderr.String())
	}
}

func TestRunServirPortOccupied(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("no se pudo ocupar un puerto de prueba: %v", err)
	}
	defer ln.Close()
	addr := ln.Addr().String()
	configPath := writeServirTestConfig(t, "0s")

	var stdout, stderr lockedBuffer
	var reads int64
	opts := servirOptions{
		read: func(context.Context) (*model.Snapshot, error) {
			atomic.AddInt64(&reads, 1)
			return &model.Snapshot{ReadAt: time.Now()}, nil
		},
	}
	code := runServirWith(context.Background(), []string{
		"-config", configPath,
		"-escuchar", addr,
	}, &stdout, &stderr, opts)
	if code != 1 {
		t.Fatalf("código = %d; se esperaba 1; stderr: %s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), addr) {
		t.Fatalf("stderr sin la dirección %q: %q", addr, stderr.String())
	}
	if strings.Contains(stdout.String(), "lauds: escuchando en") {
		t.Fatalf("con el puerto ocupado no debe anunciarse la dirección: %q", stdout.String())
	}
	if got := atomic.LoadInt64(&reads); got != 0 {
		t.Fatalf("con el puerto ocupado no debe arrancar la lectura de Plex; se llamó %d veces", got)
	}
}

func TestRunServirRealPlexCandidates(t *testing.T) {
	realDB := os.Getenv("BIBLIOTECARIO_PLEXDB_REAL")
	if realDB == "" {
		t.Skip("BIBLIOTECARIO_PLEXDB_REAL no definida")
	}
	if _, err := os.Stat(realDB); err != nil {
		t.Skipf("no existe la base real %s: %v", realDB, err)
	}

	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.json")
	configJSON, err := json.Marshal(map[string]any{
		"export_dir":    "",
		"sqlite":        sqliteBinary(t),
		"plex_data_dir": t.TempDir(),
		"images_dir":    t.TempDir(),
		"web_dir":       "",
		"health":        map[string]any{"removal_log": filepath.Join(t.TempDir(), "borrados.jsonl")},
		"cine":          map[string]any{"enabled": false},
	})
	if err != nil {
		t.Fatalf("no se pudo preparar la configuración: %v", err)
	}
	if err := os.WriteFile(configPath, configJSON, 0o644); err != nil {
		t.Fatalf("no se pudo escribir %s: %v", configPath, err)
	}
	t.Chdir(dir)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var stdout, stderr lockedBuffer
	codes := startServir(ctx, []string{
		"-config", configPath,
		"-copia", realDB,
		"-escuchar", "127.0.0.1:0",
	}, &stdout, &stderr)

	addr := waitAddress(t, &stdout, &stderr)
	base := "http://" + addr
	waitLoaded(t, base, 10*time.Minute, &stdout, &stderr)

	resp, err := http.Get(base + "/api/scriptorium/candidates?limit=5")
	if err != nil {
		t.Fatalf("GET /api/scriptorium/candidates: %v", err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatalf("no se pudo leer /api/scriptorium/candidates: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/scriptorium/candidates = %d: %s", resp.StatusCode, body)
	}
	var payload struct {
		Candidates []struct {
			Score float64 `json:"score"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("respuesta no es JSON válido: %v: %s", err, body)
	}
	if len(payload.Candidates) != 5 {
		t.Fatalf("se esperaban 5 candidatos y hay %d: %s", len(payload.Candidates), body)
	}
	for i := 1; i < len(payload.Candidates); i++ {
		if payload.Candidates[i].Score > payload.Candidates[i-1].Score {
			t.Fatalf("score no descendente en %d: %v > %v", i,
				payload.Candidates[i].Score, payload.Candidates[i-1].Score)
		}
	}

	cancel()
	if code := waitServeCode(t, codes, &stderr); code != 0 {
		t.Fatalf("código = %d; se esperaba 0; stderr: %s", code, stderr.String())
	}
}

// writeServirTestConfig escribe una configuración mínima de servir para pruebas.
func writeServirTestConfig(t *testing.T, interval string) string {
	t.Helper()
	data, err := json.Marshal(map[string]any{
		"listen":           "127.0.0.1:0",
		"refresh_interval": interval,
		"export_dir":       "",
		"plex_data_dir":    t.TempDir(),
		"images_dir":       t.TempDir(),
		"web_dir":          "",
		"health":           map[string]any{"removal_log": filepath.Join(t.TempDir(), "borrados.jsonl")},
		"cine":             map[string]any{"enabled": false},
	})
	if err != nil {
		t.Fatalf("no se pudo preparar la configuración: %v", err)
	}
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("no se pudo escribir %s: %v", path, err)
	}
	return path
}

// startServirWith lanza runServirWith en una goroutine con las opciones dadas.
func startServirWith(ctx context.Context, opts servirOptions, configPath string, stdout, stderr io.Writer) <-chan int {
	codeCh := make(chan int, 1)
	go func() {
		codeCh <- runServirWith(ctx, []string{"-config", configPath}, stdout, stderr, opts)
	}()
	return codeCh
}

func TestRunServirServeFailureWithInterval(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("no se pudo ocupar un puerto: %v", err)
	}
	defer ln.Close()
	addr := ln.Addr().String()
	data, err := json.Marshal(map[string]any{
		"listen":           addr,
		"refresh_interval": "10ms",
		"export_dir":       "",
		"plex_data_dir":    t.TempDir(),
		"images_dir":       t.TempDir(),
		"web_dir":          "",
		"health":           map[string]any{"removal_log": filepath.Join(t.TempDir(), "borrados.jsonl")},
		"cine":             map[string]any{"enabled": false},
	})
	if err != nil {
		t.Fatalf("preparar configuración: %v", err)
	}
	configPath := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(configPath, data, 0o644); err != nil {
		t.Fatalf("escribir configuración: %v", err)
	}
	opts := servirOptions{
		read: func(ctx context.Context) (*model.Snapshot, error) {
			return &model.Snapshot{ReadAt: time.Now()}, nil
		},
	}
	var stdout, stderr lockedBuffer
	codes := startServirWith(context.Background(), opts, configPath, &stdout, &stderr)
	select {
	case code := <-codes:
		if code != 1 {
			t.Fatalf("código = %d; se esperaba 1; stderr: %s", code, stderr.String())
		}
		if !strings.Contains(stderr.String(), addr) {
			t.Fatalf("stderr sin la dirección %q: %q", addr, stderr.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("runServir no volvió tras fallar Serve; stdout: %s; stderr: %s", stdout.String(), stderr.String())
	}
}

func TestRunServirShutdownCancelsRead(t *testing.T) {
	configPath := writeServirTestConfig(t, "0s")
	started := make(chan struct{})
	canceled := make(chan error, 1)
	var startOnce sync.Once
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	opts := servirOptions{
		read: func(readCtx context.Context) (*model.Snapshot, error) {
			startOnce.Do(func() { close(started) })
			<-readCtx.Done()
			canceled <- readCtx.Err()
			return nil, readCtx.Err()
		},
	}
	var stdout, stderr lockedBuffer
	codes := startServirWith(ctx, opts, configPath, &stdout, &stderr)
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		cancel()
		t.Fatalf("la lectura no empezó; stdout: %s; stderr: %s", stdout.String(), stderr.String())
	}
	cancel()
	if code := waitServeCode(t, codes, &stderr); code != 0 {
		t.Fatalf("código = %d; se esperaba 0; stderr: %s", code, stderr.String())
	}
	select {
	case err := <-canceled:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("la lectura recibió %v; se esperaba context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatalf("la lectura no observó la cancelación")
	}
}

func TestRunServirIntervalRereads(t *testing.T) {
	configPath := writeServirTestConfig(t, "20ms")
	var calls int64
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	opts := servirOptions{
		read: func(ctx context.Context) (*model.Snapshot, error) {
			atomic.AddInt64(&calls, 1)
			return &model.Snapshot{ReadAt: time.Now()}, nil
		},
	}
	var stdout, stderr lockedBuffer
	codes := startServirWith(ctx, opts, configPath, &stdout, &stderr)
	deadline := time.Now().Add(5 * time.Second)
	for atomic.LoadInt64(&calls) < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	reached := atomic.LoadInt64(&calls) >= 2
	cancel()
	code := waitServeCode(t, codes, &stderr)
	if !reached {
		t.Fatalf("Read se llamó %d veces; se esperaban al menos 2; stderr: %s", atomic.LoadInt64(&calls), stderr.String())
	}
	if code != 0 {
		t.Fatalf("código = %d; se esperaba 0; stderr: %s", code, stderr.String())
	}
}

func TestRunServirIntervalLogsError(t *testing.T) {
	configPath := writeServirTestConfig(t, "20ms")
	datePattern := regexp.MustCompile(`\d{4}/\d{2}/\d{2} \d{2}:\d{2}:\d{2}`)
	var calls int64
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	opts := servirOptions{
		read: func(ctx context.Context) (*model.Snapshot, error) {
			if atomic.AddInt64(&calls, 1) == 1 {
				return &model.Snapshot{ReadAt: time.Now()}, nil
			}
			return nil, errors.New("fallo simulado de relectura")
		},
	}
	var stdout, stderr lockedBuffer
	codes := startServirWith(ctx, opts, configPath, &stdout, &stderr)
	deadline := time.Now().Add(5 * time.Second)
	found := false
	for time.Now().Before(deadline) {
		text := stderr.String()
		if strings.Contains(text, "relectura de Plex fallida") &&
			strings.Contains(text, "fallo simulado de relectura") &&
			datePattern.MatchString(text) {
			found = true
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	code := waitServeCode(t, codes, &stderr)
	if code != 0 {
		t.Fatalf("código = %d; se esperaba 0; stderr: %s", code, stderr.String())
	}
	if !found {
		t.Fatalf("stderr sin el error de relectura con fecha: %q", stderr.String())
	}
}

func writeThirdDeliveryConfig(t *testing.T, sqlite string) string {
	t.Helper()
	data, err := json.Marshal(map[string]any{
		"listen":           "127.0.0.1:0",
		"refresh_interval": "0s",
		"export_dir":       "",
		"sqlite":           sqlite,
		"plex_data_dir":    t.TempDir(),
		"images_dir":       t.TempDir(),
		"web_dir":          "",
		"health":           map[string]any{"removal_log": filepath.Join(t.TempDir(), "borrados.jsonl")},
		"cine":             map[string]any{"enabled": false},
	})
	if err != nil {
		t.Fatalf("no se pudo preparar la configuración: %v", err)
	}
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("no se pudo escribir %s: %v", path, err)
	}
	return path
}

func TestRunServirTerceraEntregaWebYSync(t *testing.T) {
	binary := sqliteBinary(t)
	fixture := filepath.Join(t.TempDir(), "fixture.db")
	buildFixture(t, binary, fixture, "")
	t.Chdir(t.TempDir())

	webDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(webDir, "index.html"), []byte("<html>primera</html>"), 0o644); err != nil {
		t.Fatalf("escribir index.html: %v", err)
	}
	configPath := writeThirdDeliveryConfig(t, binary)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var stdout, stderr lockedBuffer
	codes := startServir(ctx, []string{
		"-config", configPath,
		"-copia", fixture,
		"-web", webDir,
		"-portadas", t.TempDir(),
	}, &stdout, &stderr)

	addr := waitAddress(t, &stdout, &stderr)
	base := "http://" + addr
	waitLoaded(t, base, 10*time.Second, &stdout, &stderr)

	resp, err := http.Get(base + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatalf("leer /: %v", err)
	}
	if resp.StatusCode != http.StatusOK || string(body) != "<html>primera</html>" {
		t.Fatalf("GET / = %d %q", resp.StatusCode, body)
	}

	resp, err = http.Get(base + "/api/biblioteca/sync/manifest")
	if err != nil {
		t.Fatalf("GET /api/biblioteca/sync/manifest: %v", err)
	}
	body, err = io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatalf("leer manifiesto: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/biblioteca/sync/manifest = %d: %s", resp.StatusCode, body)
	}
	var manifest struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(body, &manifest); err != nil || manifest.Version == "" {
		t.Fatalf("manifiesto inesperado: %v %s", err, body)
	}

	// SIGHUP recarga la web sin reiniciar.
	if err := os.WriteFile(filepath.Join(webDir, "index.html"), []byte("<html>recargada</html>"), 0o644); err != nil {
		t.Fatalf("reescribir index.html: %v", err)
	}
	if err := syscall.Kill(os.Getpid(), syscall.SIGHUP); err != nil {
		t.Fatalf("enviar SIGHUP: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	reloaded := false
	for time.Now().Before(deadline) {
		resp, err = http.Get(base + "/")
		if err != nil {
			t.Fatalf("GET / tras SIGHUP: %v", err)
		}
		body, err = io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			t.Fatalf("leer / tras SIGHUP: %v", err)
		}
		if resp.StatusCode == http.StatusOK && string(body) == "<html>recargada</html>" {
			reloaded = true
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !reloaded {
		t.Fatalf("la web no se recargó con SIGHUP; stderr: %s", stderr.String())
	}

	cancel()
	if code := waitServeCode(t, codes, &stderr); code != 0 {
		t.Fatalf("código = %d; se esperaba 0; stderr: %s", code, stderr.String())
	}
}

func TestRunServirWebInexistente(t *testing.T) {
	configPath := writeServirTestConfig(t, "0s")
	missingWeb := filepath.Join(t.TempDir(), "no-existe-web")
	var stdout, stderr lockedBuffer
	code := runServir(context.Background(), []string{
		"-config", configPath,
		"-web", missingWeb,
	}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("código = %d; se esperaba 1; stderr: %s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), missingWeb) {
		t.Fatalf("stderr sin la carpeta %q: %q", missingWeb, stderr.String())
	}
}

func TestRunServirReadFalsoWebYSync(t *testing.T) {
	webDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(webDir, "index.html"), []byte("<html>falsa</html>"), 0o644); err != nil {
		t.Fatalf("escribir index.html: %v", err)
	}
	configPath := writeServirTestConfig(t, "0s")
	opts := servirOptions{
		read: func(ctx context.Context) (*model.Snapshot, error) {
			return &model.Snapshot{
				ReadAt: time.Now(),
				Libraries: []model.Library{
					{ID: "lib1", Name: "Películas", Kind: model.LibraryMovies},
				},
				Items: []model.Item{
					{ID: "plex:item:1", Kind: model.KindMovie, LibraryID: "lib1", Title: "Una"},
				},
			}, nil
		},
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var stdout, stderr lockedBuffer
	codes := make(chan int, 1)
	go func() {
		codes <- runServirWith(ctx, []string{"-config", configPath, "-web", webDir}, &stdout, &stderr, opts)
	}()

	addr := waitAddress(t, &stdout, &stderr)
	base := "http://" + addr
	waitLoaded(t, base, 10*time.Second, &stdout, &stderr)

	resp, err := http.Get(base + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatalf("leer /: %v", err)
	}
	if resp.StatusCode != http.StatusOK || string(body) != "<html>falsa</html>" {
		t.Fatalf("GET / = %d %q", resp.StatusCode, body)
	}

	resp, err = http.Get(base + "/api/biblioteca/sync/manifest")
	if err != nil {
		t.Fatalf("GET /api/biblioteca/sync/manifest: %v", err)
	}
	body, err = io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatalf("leer manifiesto: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/biblioteca/sync/manifest = %d: %s", resp.StatusCode, body)
	}
	var manifest struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(body, &manifest); err != nil || manifest.Version == "" {
		t.Fatalf("manifiesto inesperado: %v %s", err, body)
	}

	cancel()
	if code := waitServeCode(t, codes, &stderr); code != 0 {
		t.Fatalf("código = %d; se esperaba 0; stderr: %s", code, stderr.String())
	}
}
func TestRunServirRemovalLogError(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "bloqueo")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatalf("escribir bloqueo: %v", err)
	}
	badLog := filepath.Join(blocker, "borrados.jsonl")
	data, err := json.Marshal(map[string]any{
		"listen":           "127.0.0.1:0",
		"refresh_interval": "0s",
		"export_dir":       "",
		"plex_data_dir":    t.TempDir(),
		"images_dir":       t.TempDir(),
		"web_dir":          "",
		"health":           map[string]any{"removal_log": badLog},
		"cine":             map[string]any{"enabled": false},
	})
	if err != nil {
		t.Fatalf("preparar configuración: %v", err)
	}
	configPath := filepath.Join(dir, "config.json")
	if err := os.WriteFile(configPath, data, 0o644); err != nil {
		t.Fatalf("escribir configuración: %v", err)
	}
	var stdout, stderr lockedBuffer
	code := runServir(context.Background(), []string{"-config", configPath}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("código = %d; se esperaba 1; stderr: %s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "no se pudo crear la carpeta del registro") {
		t.Fatalf("stderr sin el error del registro: %q", stderr.String())
	}
}

// buildCineFixtureDB crea una cine.db mínima con un título, una persona y un crédito.
func buildCineFixtureDB(t *testing.T, binary, db string) {
	t.Helper()
	now := time.Now().UTC().Format(time.RFC3339)
	sql := fmt.Sprintf(`CREATE TABLE titles (id INTEGER PRIMARY KEY, type TEXT NOT NULL, title TEXT NOT NULL, title_es TEXT, original TEXT, year INTEGER, runtime INTEGER, genres TEXT, rating REAL, votes INTEGER);
CREATE TABLE people (id INTEGER PRIMARY KEY, name TEXT NOT NULL, name_norm TEXT NOT NULL, birth INTEGER, death INTEGER, professions TEXT, credits_n INTEGER NOT NULL, photo TEXT, tmdb INTEGER);
CREATE TABLE credits (person INTEGER NOT NULL, title INTEGER NOT NULL, role TEXT NOT NULL, ord INTEGER NOT NULL, part TEXT, src INTEGER NOT NULL DEFAULT 0, extra INTEGER NOT NULL DEFAULT 0);
CREATE TABLE tmdb_titles (title INTEGER PRIMARY KEY);
CREATE TABLE words (word TEXT NOT NULL, person INTEGER NOT NULL);
CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
INSERT INTO titles VALUES (133093, 'movie', 'The Matrix', 'Matrix', NULL, 1999, 136, 'Action,Sci-Fi', 8.7, 2000000);
INSERT INTO people VALUES (206, 'Keanu Reeves', 'keanu reeves', 1964, NULL, 'actor', 1, NULL, NULL);
INSERT INTO people VALUES (120, 'Lana Wachowski', 'lana wachowski', 1965, NULL, 'director', 1, NULL, NULL);
INSERT INTO credits VALUES (120, 133093, 'director', 1000, NULL, 0, 0);
INSERT INTO credits VALUES (206, 133093, 'actor', 1, 'Neo', 0, 0);
INSERT INTO words VALUES ('keanu', 206);
INSERT INTO words VALUES ('reeves', 206);
INSERT INTO meta VALUES ('built_at', '%s'), ('source_at', '%s'), ('titles', '1'), ('people', '2'), ('credits', '2'), ('schema', '2');
`, now, now)
	cmd := exec.Command(binary, db)
	cmd.Stdin = strings.NewReader(sql)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sqlite3 no pudo crear la base de cine: %v: %s", err, out)
	}
}

func writeCineServirConfig(t *testing.T, binary, dir string, enabled bool) string {
	t.Helper()
	data, err := json.Marshal(map[string]any{
		"listen":           "127.0.0.1:0",
		"refresh_interval": "0s",
		"export_dir":       "",
		"sqlite":           binary,
		"plex_data_dir":    t.TempDir(),
		"images_dir":       t.TempDir(),
		"web_dir":          "",
		"health":           map[string]any{"removal_log": filepath.Join(t.TempDir(), "borrados.jsonl")},
		"cine": map[string]any{
			"enabled":  enabled,
			"dir":      dir,
			"base_url": "http://127.0.0.1:1",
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

func TestRunServirCineDesactivado(t *testing.T) {
	configPath := writeServirTestConfig(t, "0s")
	opts := servirOptions{
		read: func(ctx context.Context) (*model.Snapshot, error) {
			return &model.Snapshot{
				ReadAt:    time.Now(),
				Libraries: []model.Library{{ID: "lib1", Name: "Películas", Kind: model.LibraryMovies}},
				Items:     []model.Item{{ID: "plex:item:1", Kind: model.KindMovie, LibraryID: "lib1", Title: "Una"}},
			}, nil
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var stdout, stderr lockedBuffer
	codes := make(chan int, 1)
	go func() {
		codes <- runServirWith(ctx, []string{"-config", configPath}, &stdout, &stderr, opts)
	}()
	addr := waitAddress(t, &stdout, &stderr)
	base := "http://" + addr
	waitLoaded(t, base, 10*time.Second, &stdout, &stderr)

	resp, err := http.Get(base + "/api/vigilia/cine/status")
	if err != nil {
		t.Fatalf("GET /api/vigilia/cine/status: %v", err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatalf("leer /api/vigilia/cine/status: %v", err)
	}
	if resp.StatusCode != http.StatusNotFound || !strings.Contains(string(body), "la base de cine está desactivada") {
		t.Fatalf("GET /api/vigilia/cine/status = %d: %s", resp.StatusCode, body)
	}

	resp, err = http.Get(base + "/api/core/status")
	if err != nil {
		t.Fatalf("GET /api/core/status: %v", err)
	}
	body, err = io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatalf("leer /api/core/status: %v", err)
	}
	var status struct {
		Cine struct {
			State   string     `json:"state"`
			BuiltAt *time.Time `json:"built_at"`
		} `json:"cine"`
	}
	if err := json.Unmarshal(body, &status); err != nil {
		t.Fatalf("/api/core/status JSON: %v", err)
	}
	if status.Cine.State != "idle" || status.Cine.BuiltAt != nil {
		t.Fatalf("cine en /api/core/status = %+v", status.Cine)
	}

	cancel()
	if code := waitServeCode(t, codes, &stderr); code != 0 {
		t.Fatalf("código = %d; stderr: %s", code, stderr.String())
	}
}

func TestRunServirCineConBase(t *testing.T) {
	binary := sqliteBinary(t)
	dir := t.TempDir()
	buildCineFixtureDB(t, binary, filepath.Join(dir, "cine.db"))
	configPath := writeCineServirConfig(t, binary, dir, true)
	opts := servirOptions{
		read: func(ctx context.Context) (*model.Snapshot, error) {
			return &model.Snapshot{
				ReadAt:    time.Now(),
				Libraries: []model.Library{{ID: "lib1", Name: "Películas", Kind: model.LibraryMovies}},
				Items: []model.Item{{
					ID: "plex:item:1", Kind: model.KindMovie, LibraryID: "lib1", Title: "Matrix",
					ExternalIDs: map[string]string{"imdb": "tt0133093"},
				}},
			}, nil
		},
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var stdout, stderr lockedBuffer
	codes := make(chan int, 1)
	go func() {
		codes <- runServirWith(ctx, []string{"-config", configPath}, &stdout, &stderr, opts)
	}()
	addr := waitAddress(t, &stdout, &stderr)
	base := "http://" + addr
	waitLoaded(t, base, 10*time.Second, &stdout, &stderr)

	deadline := time.Now().Add(10 * time.Second)
	var lastStatus string
	for {
		resp, err := http.Get(base + "/api/vigilia/cine/status")
		if err == nil {
			body, readErr := io.ReadAll(resp.Body)
			resp.Body.Close()
			if readErr == nil && resp.StatusCode == http.StatusOK {
				lastStatus = string(body)
				var st struct {
					State string `json:"state"`
					Info  *struct {
						BuiltAt string `json:"built_at"`
						Titles  int64  `json:"titles"`
					} `json:"info"`
					LibraryTitles int `json:"library_titles"`
					Missing       int `json:"missing"`
				}
				if json.Unmarshal(body, &st) == nil && st.State == "idle" && st.Info != nil &&
					st.Info.BuiltAt != "" && st.LibraryTitles == 1 && st.Missing == 0 {
					break
				}
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("timeout esperando el ciclo de cine; último: %s; stderr: %s", lastStatus, stderr.String())
		}
		time.Sleep(20 * time.Millisecond)
	}

	resp, err := http.Get(base + "/api/vigilia/cine/titles/tt0133093")
	if err != nil {
		t.Fatalf("GET /api/vigilia/cine/titles: %v", err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatalf("leer título: %v", err)
	}
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "The Matrix") {
		t.Fatalf("GET /api/vigilia/cine/titles/tt0133093 = %d: %s", resp.StatusCode, body)
	}

	resp, err = http.Get(base + "/api/vigilia/cine/people/nm0000206")
	if err != nil {
		t.Fatalf("GET /api/vigilia/cine/people: %v", err)
	}
	body, err = io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatalf("leer persona: %v", err)
	}
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Keanu Reeves") {
		t.Fatalf("GET /api/vigilia/cine/people/nm0000206 = %d: %s", resp.StatusCode, body)
	}

	resp, err = http.Get(base + "/api/vigilia/cine/search?q=keanu")
	if err != nil {
		t.Fatalf("GET /api/vigilia/cine/search: %v", err)
	}
	body, err = io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatalf("leer búsqueda: %v", err)
	}
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "nm0000206") {
		t.Fatalf("GET /api/vigilia/cine/search = %d: %s", resp.StatusCode, body)
	}

	resp, err = http.Get(base + "/api/core/status")
	if err != nil {
		t.Fatalf("GET /api/core/status: %v", err)
	}
	body, err = io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatalf("leer /api/core/status: %v", err)
	}
	var status struct {
		Cine struct {
			State   string     `json:"state"`
			BuiltAt *time.Time `json:"built_at"`
		} `json:"cine"`
	}
	if err := json.Unmarshal(body, &status); err != nil {
		t.Fatalf("/api/core/status JSON: %v", err)
	}
	if status.Cine.State != "idle" || status.Cine.BuiltAt == nil {
		t.Fatalf("cine en /api/core/status = %+v", status.Cine)
	}

	cancel()
	if code := waitServeCode(t, codes, &stderr); code != 0 {
		t.Fatalf("código = %d; stderr: %s", code, stderr.String())
	}
}

// writeCineUpdateScript escribe un script sh falso para newCineUpdate.
func writeCineUpdateScript(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "cine-actualizar.sh")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatalf("escribir script de prueba: %v", err)
	}
	return path
}

func TestNewCineUpdateLogsStdoutAndStderr(t *testing.T) {
	script := writeCineUpdateScript(t, `echo "línea de stdout"
echo "línea de stderr" >&2
`)
	var out lockedBuffer
	logger := log.New(&out, "", 0)
	update := newCineUpdate(script, "config.json", 0, logger)
	if err := update(context.Background()); err != nil {
		t.Fatalf("newCineUpdate: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, "cine: línea de stdout\n") {
		t.Errorf("stdout sin prefijo en el registro: %q", got)
	}
	if !strings.Contains(got, "cine: línea de stderr\n") {
		t.Errorf("stderr sin prefijo en el registro: %q", got)
	}
}

func TestNewCineUpdateFailureIncludesLastStderrLine(t *testing.T) {
	script := writeCineUpdateScript(t, `echo "aviso previo" >&2
echo "error final: disco lleno" >&2
exit 3
`)
	var out lockedBuffer
	logger := log.New(&out, "", 0)
	update := newCineUpdate(script, "config.json", 0, logger)
	err := update(context.Background())
	if err == nil {
		t.Fatal("se esperaba error del script")
	}
	if !strings.Contains(err.Error(), "error final: disco lleno") {
		t.Fatalf("el error no incluye la última línea de stderr: %v", err)
	}
}

func TestNewCineUpdateCancelKillsProcessGroup(t *testing.T) {
	script := writeCineUpdateScript(t, `echo "inicio"
sleep 60 &
sleep 60
`)
	var out lockedBuffer
	logger := log.New(&out, "", 0)
	update := newCineUpdate(script, "config.json", 0, logger)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		result <- update(ctx)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(out.String(), "cine: inicio") {
		if time.Now().After(deadline) {
			cancel()
			t.Fatalf("el script no arrancó; registro: %q", out.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error de cancelación = %v; se esperaba context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("la cancelación no mató el grupo de procesos a tiempo")
	}
}

// writePlayServirConfig escribe una configuración de servir con el bloque play dado.
func writePlayServirConfig(t *testing.T, play map[string]any) string {
	t.Helper()
	data, err := json.Marshal(map[string]any{
		"listen":           "127.0.0.1:0",
		"refresh_interval": "0s",
		"export_dir":       "",
		"plex_data_dir":    t.TempDir(),
		"images_dir":       t.TempDir(),
		"web_dir":          "",
		"health":           map[string]any{"removal_log": filepath.Join(t.TempDir(), "borrados.jsonl")},
		"cine":             map[string]any{"enabled": false},
		"play":             play,
	})
	if err != nil {
		t.Fatalf("no se pudo preparar la configuración: %v", err)
	}
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("no se pudo escribir %s: %v", path, err)
	}
	return path
}

func TestRunServirPlayEnabledStatus(t *testing.T) {
	prefs := filepath.Join(t.TempDir(), "Preferences.xml")
	if err := os.WriteFile(prefs, []byte(`<Preferences PlexOnlineToken="token-cli"/>`), 0o600); err != nil {
		t.Fatalf("no se pudo escribir Preferences.xml: %v", err)
	}
	configPath := writePlayServirConfig(t, map[string]any{
		"enabled":          true,
		"plex_url":         "http://127.0.0.1:1",
		"plex_preferences": prefs,
		"client_id":        "bibliotecario-prueba",
		"remux_url":        "http://127.0.0.1:1",
		"max_sessions":     2,
		"session_ttl":      "1h",
		"watched_ratio":    0.9,
		"max_bitrate_kbps": 20000,
		"resolution":       "1920x1080",
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	opts := servirOptions{
		read: func(ctx context.Context) (*model.Snapshot, error) {
			return &model.Snapshot{ReadAt: time.Now()}, nil
		},
	}
	var stdout, stderr lockedBuffer
	codes := startServirWith(ctx, opts, configPath, &stdout, &stderr)
	addr := waitAddress(t, &stdout, &stderr)
	base := "http://" + addr
	waitLoaded(t, base, 10*time.Second, &stdout, &stderr)

	resp, err := http.Get(base + "/api/core/status")
	if err != nil {
		t.Fatalf("GET /api/core/status: %v", err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatalf("leer /api/core/status: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/core/status = %d: %s", resp.StatusCode, body)
	}
	var status struct {
		Play struct {
			Enabled bool `json:"enabled"`
		} `json:"play"`
	}
	if err := json.Unmarshal(body, &status); err != nil {
		t.Fatalf("/api/core/status JSON: %v: %s", err, body)
	}
	if !status.Play.Enabled {
		t.Fatalf("play.enabled = false en /api/core/status: %s", body)
	}
	cancel()
	if code := waitServeCode(t, codes, &stderr); code != 0 {
		t.Fatalf("código = %d; se esperaba 0; stderr: %s", code, stderr.String())
	}
}

func TestRunServirPlayDisabledRoute(t *testing.T) {
	configPath := writePlayServirConfig(t, map[string]any{"enabled": false})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	opts := servirOptions{
		read: func(ctx context.Context) (*model.Snapshot, error) {
			return &model.Snapshot{ReadAt: time.Now()}, nil
		},
	}
	var stdout, stderr lockedBuffer
	codes := startServirWith(ctx, opts, configPath, &stdout, &stderr)
	addr := waitAddress(t, &stdout, &stderr)
	base := "http://" + addr
	waitLoaded(t, base, 10*time.Second, &stdout, &stderr)

	resp, err := http.Get(base + "/api/vigilia/play/item/x")
	if err != nil {
		t.Fatalf("GET /api/vigilia/play/item/x: %v", err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatalf("leer /api/vigilia/play/item/x: %v", err)
	}
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("GET /api/vigilia/play/item/x = %d: %s", resp.StatusCode, body)
	}
	var payload struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("respuesta no JSON: %v: %s", err, body)
	}
	if payload.Error != "la reproducción está desactivada" {
		t.Fatalf("mensaje = %q", payload.Error)
	}
	cancel()
	if code := waitServeCode(t, codes, &stderr); code != 0 {
		t.Fatalf("código = %d; se esperaba 0; stderr: %s", code, stderr.String())
	}
}

func TestRunServirSIGHUPWithoutWebIgnored(t *testing.T) {
	configPath := writeServirTestConfig(t, "0s")
	opts := servirOptions{
		read: func(ctx context.Context) (*model.Snapshot, error) {
			return &model.Snapshot{ReadAt: time.Now()}, nil
		},
	}
	var stdout, stderr lockedBuffer
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	codes := startServirWith(ctx, opts, configPath, &stdout, &stderr)
	addr := waitAddress(t, &stdout, &stderr)
	base := "http://" + addr
	waitLoaded(t, base, 10*time.Second, &stdout, &stderr)

	if err := syscall.Kill(os.Getpid(), syscall.SIGHUP); err != nil {
		t.Fatalf("enviar SIGHUP: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(stderr.String(), "SIGHUP sin web; se ignora") {
		if time.Now().After(deadline) {
			t.Fatalf("no se registró el SIGHUP sin web; stderr: %s", stderr.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	resp, err := http.Get(base + "/api/core/status")
	if err != nil {
		t.Fatalf("el servidor no sigue vivo tras SIGHUP: %v", err)
	}
	resp.Body.Close()

	cancel()
	if code := waitServeCode(t, codes, &stderr); code != 0 {
		t.Fatalf("código = %d; se esperaba 0; stderr: %s", code, stderr.String())
	}
}

func TestLoadI18nLogsError(t *testing.T) {
	webDir := t.TempDir()
	var out lockedBuffer
	logger := log.New(&out, "", 0)
	if cat := loadI18n(webDir, t.TempDir(), []string{"core"}, logger); cat != nil {
		t.Fatalf("se esperaba catálogo nil sin languages.json; llegó %+v", cat)
	}
	got := out.String()
	if !strings.Contains(got, "no se pudieron cargar los textos de idioma") ||
		!strings.Contains(got, "languages.json") {
		t.Fatalf("registro sin el error de i18n.Load: %q", got)
	}
}

func TestCineUpdaterLogsDecodeSectionError(t *testing.T) {
	var out lockedBuffer
	logger := log.New(&out, "", 0)
	file := &configfile.File{Modules: map[string]json.RawMessage{
		"vigilia": json.RawMessage(`{"cine":{"nice":"no-es-un-numero"}}`),
	}}
	if fn := cineUpdater(file, nil, "config.json", logger); fn != nil {
		t.Fatal("cineUpdater no debería devolver función con la configuración rota")
	}
	got := out.String()
	if !strings.Contains(got, "no se pudo leer la configuración de vigilia") ||
		!strings.Contains(got, "modules.vigilia") {
		t.Fatalf("registro sin el error de DecodeSection: %q", got)
	}
}
