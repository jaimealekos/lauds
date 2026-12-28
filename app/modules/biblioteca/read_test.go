package biblioteca

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func sqliteBinary(t *testing.T) string {
	t.Helper()
	raw := os.Getenv("SQLITE3")
	if raw == "" {
		t.Skip("SQLITE3 vacío: se omite la prueba de lectura real")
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

// buildLiveWALFixture crea una base viva con la fixture de plexreader en modo
// WAL y deja un escritor abierto para que existan -wal y -shm.
func buildLiveWALFixture(t *testing.T, binary, live string) {
	t.Helper()
	dir := filepath.Join("..", "..", "common", "plexreader", "testdata")
	schema, err := os.ReadFile(filepath.Join(dir, "esquema-plex.sql"))
	if err != nil {
		t.Fatalf("leer esquema de prueba: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "datos.sql"))
	if err != nil {
		t.Fatalf("leer datos de prueba: %v", err)
	}
	sql := string(schema) + "\n" + string(data) + "\nPRAGMA journal_mode=WAL;\n"
	cmd := exec.Command(binary, live)
	cmd.Stdin = strings.NewReader(sql)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sqlite3 no pudo crear la base viva: %v: %s", err, out)
	}

	writer := exec.Command(binary, "-batch", live)
	stdin, err := writer.StdinPipe()
	if err != nil {
		t.Fatalf("abrir stdin del escritor: %v", err)
	}
	stdout, err := writer.StdoutPipe()
	if err != nil {
		t.Fatalf("abrir stdout del escritor: %v", err)
	}
	var stderr bytes.Buffer
	writer.Stderr = &stderr
	if err := writer.Start(); err != nil {
		t.Fatalf("lanzar el escritor sqlite3: %v", err)
	}
	t.Cleanup(func() {
		_ = stdin.Close()
		_ = writer.Wait()
	})
	if _, err := io.WriteString(stdin, "PRAGMA wal_autocheckpoint=0;\nINSERT INTO accounts (name) VALUES ('solo-wal');\nSELECT 'listo';\n"); err != nil {
		t.Fatalf("escribir en sqlite3: %v", err)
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
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(live + suffix); err != nil {
			t.Fatalf("no existe %s tras abrir el escritor: %v", live+suffix, err)
		}
	}
}

func TestReadSnapshotReturnsCloseError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("con root los permisos del directorio no impiden borrar")
	}
	binary := sqliteBinary(t)
	live := filepath.Join(t.TempDir(), "plex.db")
	buildLiveWALFixture(t, binary, live)
	work := t.TempDir()
	t.Cleanup(func() { _ = os.Chmod(work, 0o755) })

	script := filepath.Join(t.TempDir(), "sqlite3-bloquea-borrado")
	body := `#!/bin/sh
for a in "$@"; do
    if [ "$a" = "-json" ]; then
        chmod 500 "$READ_SNAPSHOT_WORKDIR"
    fi
done
exec "$READ_SNAPSHOT_SQLITE" "$@"
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatalf("escribir sqlite3 de prueba: %v", err)
	}
	t.Setenv("READ_SNAPSHOT_SQLITE", binary)
	t.Setenv("READ_SNAPSHOT_WORKDIR", work)

	mod := &Module{cfg: Config{
		PlexDB:  live,
		WorkDir: work,
		SQLite:  script,
	}}
	snapshot, err := mod.readSnapshot(context.Background())
	if err == nil || !strings.Contains(err.Error(), "no se pudo borrar la copia temporal") {
		t.Fatalf("readSnapshot = %v; se esperaba el error de Close de la copia", err)
	}
	if snapshot == nil {
		t.Fatal("readSnapshot no devolvió la instantánea leída")
	}
}
