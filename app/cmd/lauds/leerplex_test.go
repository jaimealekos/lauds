package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"lauds/common/sqlitecli"
)

// sqliteBinary resuelve el sqlite3 real de la variable SQLITE3 (por defecto
// "sqlite3"). Si la ruta es relativa, la busca también desde los directorios
// superiores porque `go test` ejecuta el binario dentro del directorio del
// paquete y el encargo pasa SQLITE3 relativo a la raíz del módulo.
func sqliteBinary(t *testing.T) string {
	t.Helper()
	raw := os.Getenv("SQLITE3")
	if raw == "" {
		raw = "sqlite3"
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

// buildFixture crea db con el esquema y los datos de la fixture de plexreader.
func buildFixture(t *testing.T, binary, db, extraSQL string) {
	t.Helper()
	dir := filepath.Join("..", "..", "common", "plexreader", "testdata")
	schema, err := os.ReadFile(filepath.Join(dir, "esquema-plex.sql"))
	if err != nil {
		t.Fatalf("no se pudo leer el esquema de la fixture: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "datos.sql"))
	if err != nil {
		t.Fatalf("no se pudo leer los datos de la fixture: %v", err)
	}
	sql := string(schema) + "\n" + string(data) + "\n" + extraSQL
	cmd := exec.Command(binary, db)
	cmd.Stdin = strings.NewReader(sql)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sqlite3 falló al construir la fixture %s: %v: %s", db, err, output)
	}
}

// libraryNames lee de la fixture los nombres de sus bibliotecas.
func libraryNames(t *testing.T, binary, db string) []string {
	t.Helper()
	r := sqlitecli.New(binary)
	var names []string
	err := r.Query(context.Background(), db, "SELECT name FROM library_sections ORDER BY id", func(row sqlitecli.Row) error {
		name, ok := row.String("name")
		if !ok {
			return errors.New("la columna name no es texto")
		}
		names = append(names, name)
		return nil
	})
	if err != nil {
		t.Fatalf("no se pudieron leer las bibliotecas de %s: %v", db, err)
	}
	return names
}

// writer es un proceso sqlite3 abierto con el que se simula a Plex vivo.
type writer struct {
	cmd   *exec.Cmd
	stdin io.WriteCloser
}

// startWriter deja abierto un proceso sqlite3 sobre db que ejecuta sql y
// espera a que las sentencias terminen antes de devolver.
func startWriter(t *testing.T, binary, db, sql string) *writer {
	t.Helper()
	cmd := exec.Command(binary, "-batch", db)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatalf("no se pudo abrir la entrada de sqlite3: %v", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("no se pudo abrir la salida de sqlite3: %v", err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("no se pudo lanzar el escritor sqlite3: %v", err)
	}
	t.Cleanup(func() {
		_ = stdin.Close()
		_ = cmd.Wait()
	})

	if _, err := io.WriteString(stdin, sql+"\nSELECT 'listo';\n"); err != nil {
		t.Fatalf("no se pudo escribir en sqlite3: %v", err)
	}
	reader := bufio.NewReader(stdout)
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("el escritor sqlite3 no confirmó: %v: %s", err, stderr.String())
		}
		if strings.TrimSpace(line) == "listo" {
			break
		}
	}
	return &writer{cmd: cmd, stdin: stdin}
}

// liveWALFixture crea una base con la fixture de plexreader en modo WAL y deja
// abierto un escritor con una fila que solo está en el -wal.
func liveWALFixture(t *testing.T, binary, live string) *writer {
	t.Helper()
	buildFixture(t, binary, live, "PRAGMA journal_mode=WAL;")
	w := startWriter(t, binary, live, `
PRAGMA wal_autocheckpoint=0;
INSERT INTO accounts (name) VALUES ('solo-wal');
`)
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(live + suffix); err != nil {
			t.Fatalf("no existe %s tras abrir el escritor: %v", live+suffix, err)
		}
	}
	return w
}

// copyFilesIn devuelve las copias plex-*.db de dir.
func copyFilesIn(t *testing.T, dir string) []string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(dir, "plex-*.db"))
	if err != nil {
		t.Fatalf("no se pudo buscar copias en %s: %v", dir, err)
	}
	return matches
}

// fileContains comprueba que el fichero path contiene el texto dado.
func fileContains(t *testing.T, path, text string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("no se pudo leer %s: %v", path, err)
	}
	if !strings.Contains(string(data), text) {
		t.Fatalf("%s no contiene %q:\n%s", path, text, data)
	}
}

func TestRunWithoutSubcommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("código = %d; se esperaba 2", code)
	}
	if !strings.Contains(stderr.String(), "Uso:") || !strings.Contains(stderr.String(), "leer-plex") {
		t.Fatalf("stderr sin uso: %q", stderr.String())
	}
}

func TestRunUnknownSubcommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"otra"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("código = %d; se esperaba 2", code)
	}
	if !strings.Contains(stderr.String(), "otra") {
		t.Fatalf("stderr sin el subcomando desconocido: %q", stderr.String())
	}
	if !strings.Contains(stderr.String(), "leer-plex") {
		t.Fatalf("stderr sin uso: %q", stderr.String())
	}
}

func TestRunLeerPlexEmptyOutput(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"leer-plex", "-salida", "", "-copia", "/no/existe"}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("código = %d; se esperaba 1", code)
	}
	if !strings.Contains(stderr.String(), "-salida") {
		t.Fatalf("stderr sin -salida: %q", stderr.String())
	}
}

func TestRunLeerPlexBadFlag(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"leer-plex", "-desconocido"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("código = %d; se esperaba 2", code)
	}
	if !strings.Contains(stderr.String(), "desconocido") {
		t.Fatalf("stderr sin el flag: %q", stderr.String())
	}
	if !strings.Contains(stderr.String(), "leer-plex") {
		t.Fatalf("stderr sin uso: %q", stderr.String())
	}
}

func TestRunLeerPlexExtraArgument(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"leer-plex", "extra"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("código = %d; se esperaba 2", code)
	}
	if !strings.Contains(stderr.String(), "extra") {
		t.Fatalf("stderr sin el argumento sobrante: %q", stderr.String())
	}
}

func TestRunLeerPlexWithSnapshot(t *testing.T) {
	binary := sqliteBinary(t)
	fixture := filepath.Join(t.TempDir(), "fixture.db")
	buildFixture(t, binary, fixture, "")

	before, err := os.Stat(fixture)
	if err != nil {
		t.Fatalf("no se pudo mirar la fixture: %v", err)
	}
	names := libraryNames(t, binary, fixture)
	if len(names) == 0 {
		t.Fatalf("la fixture no tiene bibliotecas")
	}

	out := filepath.Join(t.TempDir(), "salida")
	var stdout, stderr bytes.Buffer
	code := run([]string{"leer-plex", "-copia", fixture, "-salida", out, "-sqlite", binary}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("código = %d; stderr: %s", code, stderr.String())
	}

	entries, err := os.ReadDir(out)
	if err != nil {
		t.Fatalf("no se pudo leer la salida %s: %v", out, err)
	}
	got := make(map[string]bool, len(entries))
	for _, entry := range entries {
		got[entry.Name()] = true
	}
	want := []string{
		"libraries.json",
		"items.jsonl",
		"collections.json",
		"playlists.json",
		"users.json",
		"user_states.jsonl",
		"history.jsonl",
		"report.json",
	}
	if len(got) != len(want) {
		t.Fatalf("la salida tiene %d ficheros (%v); se esperaban %d", len(got), got, len(want))
	}
	for _, name := range want {
		if !got[name] {
			t.Fatalf("falta %s en la salida %s", name, out)
		}
	}

	for _, name := range names {
		if !strings.Contains(stdout.String(), name) {
			t.Fatalf("stdout sin la biblioteca %q:\n%s", name, stdout.String())
		}
	}
	if !strings.Contains(stdout.String(), out) {
		t.Fatalf("stdout sin la ruta de salida %q:\n%s", out, stdout.String())
	}

	reportData, err := os.ReadFile(filepath.Join(out, "report.json"))
	if err != nil {
		t.Fatalf("no se pudo leer report.json: %v", err)
	}
	var report struct {
		SourcePath string `json:"source_path"`
	}
	if err := json.Unmarshal(reportData, &report); err != nil {
		t.Fatalf("report.json no es JSON válido: %v", err)
	}
	if report.SourcePath != fixture {
		t.Fatalf("source_path = %q; se esperaba %q", report.SourcePath, fixture)
	}

	after, err := os.Stat(fixture)
	if err != nil {
		t.Fatalf("no se pudo mirar la fixture tras la lectura: %v", err)
	}
	if after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
		t.Fatalf("la fixture cambió: antes %d/%v, después %d/%v",
			before.Size(), before.ModTime(), after.Size(), after.ModTime())
	}
}

func TestRunLeerPlexMissingSnapshot(t *testing.T) {
	binary := sqliteBinary(t)
	missing := filepath.Join(t.TempDir(), "no-existe.db")
	out := filepath.Join(t.TempDir(), "salida")
	var stdout, stderr bytes.Buffer
	code := run([]string{"leer-plex", "-copia", missing, "-salida", out, "-sqlite", binary}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("código = %d; se esperaba 1", code)
	}
	if !strings.Contains(stderr.String(), "-copia") {
		t.Fatalf("stderr sin -copia: %q", stderr.String())
	}
}

func TestRunLeerPlexLiveBaseDeletesCopy(t *testing.T) {
	binary := sqliteBinary(t)
	live := filepath.Join(t.TempDir(), "plex.db")
	liveWALFixture(t, binary, live)
	work := t.TempDir()
	out := filepath.Join(t.TempDir(), "salida")

	var stdout, stderr bytes.Buffer
	code := run([]string{"leer-plex", "-base", live, "-trabajo", work, "-salida", out, "-sqlite", binary}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("código = %d; stderr: %s", code, stderr.String())
	}
	if copies := copyFilesIn(t, work); len(copies) != 0 {
		t.Fatalf("quedaron copias en %s: %v", work, copies)
	}
	fileContains(t, filepath.Join(out, "users.json"), "solo-wal")
}

func TestRunLeerPlexLiveBaseKeepsCopyWithFlag(t *testing.T) {
	binary := sqliteBinary(t)
	live := filepath.Join(t.TempDir(), "plex.db")
	liveWALFixture(t, binary, live)
	work := t.TempDir()
	out := filepath.Join(t.TempDir(), "salida")

	var stdout, stderr bytes.Buffer
	code := run([]string{"leer-plex", "-base", live, "-trabajo", work, "-salida", out, "-sqlite", binary, "-conservar-copia"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("código = %d; stderr: %s", code, stderr.String())
	}
	if copies := copyFilesIn(t, work); len(copies) != 1 {
		t.Fatalf("se esperaba una copia en %s y hay %v", work, copies)
	}
	fileContains(t, filepath.Join(out, "users.json"), "solo-wal")
}

func TestRunLeerPlexCanceledContext(t *testing.T) {
	binary := sqliteBinary(t)
	live := filepath.Join(t.TempDir(), "plex.db")
	liveWALFixture(t, binary, live)
	work := t.TempDir()
	out := filepath.Join(t.TempDir(), "salida")

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	var stdout, stderr bytes.Buffer
	code := runLeerPlex(ctx, []string{"-base", live, "-trabajo", work, "-salida", out, "-sqlite", binary}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("código = %d; se esperaba 1", code)
	}
	if copies := copyFilesIn(t, work); len(copies) != 0 {
		t.Fatalf("quedaron copias en %s: %v", work, copies)
	}
}

func TestRunLeerPlexCancelsOnSIGHUP(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "arrancado")
	script := filepath.Join(t.TempDir(), "sqlite3-lento")
	body := "#!/bin/sh\n: > \"$LEER_MARKER\"\nexec sleep 60\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatalf("no se pudo crear el sqlite3 falso: %v", err)
	}
	t.Setenv("LEER_MARKER", marker)
	dummy := filepath.Join(t.TempDir(), "copia.db")
	if err := os.WriteFile(dummy, []byte("x"), 0o644); err != nil {
		t.Fatalf("no se pudo crear la copia: %v", err)
	}

	var stdout, stderr bytes.Buffer
	done := make(chan int, 1)
	go func() {
		done <- run([]string{
			"leer-plex", "-copia", dummy, "-trabajo", t.TempDir(),
			"-salida", t.TempDir(), "-sqlite", script,
		}, &stdout, &stderr)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("el sqlite3 falso no arrancó; stderr: %s", stderr.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := syscall.Kill(os.Getpid(), syscall.SIGHUP); err != nil {
		t.Fatalf("enviar SIGHUP: %v", err)
	}
	select {
	case code := <-done:
		if code != 1 {
			t.Fatalf("código = %d; se esperaba 1; stderr: %s", code, stderr.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("leer-plex no se detuvo con SIGHUP")
	}
}
