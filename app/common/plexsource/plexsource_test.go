package plexsource

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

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

// runSQL ejecuta sentencias con el sqlite3 real y falla si devuelve error.
func runSQL(t *testing.T, binary, db, sql string) {
	t.Helper()
	cmd := exec.Command(binary, db, sql)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sqlite3 falló sobre %s: %v: %s", db, err, output)
	}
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

// liveWAL crea una base en modo WAL y deja abierto un escritor con una fila
// que solo está en el -wal (sin checkpoint).
func liveWAL(t *testing.T, binary, live string) *writer {
	t.Helper()
	runSQL(t, binary, live, `
PRAGMA journal_mode=WAL;
CREATE TABLE items (id INTEGER, name TEXT);
INSERT INTO items VALUES (1, 'uno');
`)
	w := startWriter(t, binary, live, `
PRAGMA wal_autocheckpoint=0;
INSERT INTO items VALUES (2, 'solo-wal');
`)
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(live + suffix); err != nil {
			t.Fatalf("no existe %s tras abrir el escritor: %v", live+suffix, err)
		}
	}
	return w
}

// readNames lee los nombres de la tabla items de la base indicada por db.
func readNames(t *testing.T, r *sqlitecli.Runner, db string) []string {
	t.Helper()
	var names []string
	err := r.Query(context.Background(), db, "SELECT name FROM items ORDER BY id", func(row sqlitecli.Row) error {
		name, ok := row.String("name")
		if !ok {
			return errors.New("la columna name no es texto")
		}
		names = append(names, name)
		return nil
	})
	if err != nil {
		t.Fatalf("no se pudo leer %s: %v", db, err)
	}
	return names
}

// dirEntries devuelve los nombres de las entradas de dir.
func dirEntries(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("no se pudo leer el directorio %s: %v", dir, err)
	}
	names := make([]string, len(entries))
	for i, entry := range entries {
		names[i] = entry.Name()
	}
	return names
}

// copyFileIn devuelve el único fichero plex-*.db de dir.
func copyFileIn(t *testing.T, dir string) string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(dir, "plex-*.db"))
	if err != nil {
		t.Fatalf("no se pudo buscar la copia en %s: %v", dir, err)
	}
	if len(matches) != 1 {
		t.Fatalf("se esperaba una copia en %s y hay %v", dir, matches)
	}
	return matches[0]
}

func TestPrepareLiveCopiesWALRows(t *testing.T) {
	binary := sqliteBinary(t)
	live := filepath.Join(t.TempDir(), "plex.db")
	liveWAL(t, binary, live)
	work := t.TempDir()
	r := sqlitecli.New(binary)

	copied, err := Prepare(context.Background(), r, Options{LivePath: live, WorkDir: work})
	if err != nil {
		t.Fatalf("Prepare falló: %v", err)
	}
	defer copied.Close()

	if !strings.HasPrefix(copied.Path(), "file:") || !strings.HasSuffix(copied.Path(), "?immutable=1") {
		t.Fatalf("Path() = %q; se esperaba file:...?immutable=1", copied.Path())
	}
	if copied.Origin() != live {
		t.Fatalf("Origin() = %q; se esperaba %q", copied.Origin(), live)
	}
	copyFileIn(t, work)

	names := readNames(t, r, copied.Path())
	if len(names) != 2 || names[0] != "uno" || names[1] != "solo-wal" {
		t.Fatalf("filas de la copia = %v; se esperaban [uno solo-wal]", names)
	}
}

func TestCloseDeletesCopyUnlessKeep(t *testing.T) {
	binary := sqliteBinary(t)
	live := filepath.Join(t.TempDir(), "plex.db")
	liveWAL(t, binary, live)
	r := sqlitecli.New(binary)

	work := t.TempDir()
	copied, err := Prepare(context.Background(), r, Options{LivePath: live, WorkDir: work})
	if err != nil {
		t.Fatalf("Prepare falló: %v", err)
	}
	copyPath := copyFileIn(t, work)
	if err := copied.Close(); err != nil {
		t.Fatalf("Close falló: %v", err)
	}
	if _, err := os.Stat(copyPath); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("la copia %s sigue existiendo tras Close: %v", copyPath, err)
	}
	if err := copied.Close(); err != nil {
		t.Fatalf("el segundo Close falló: %v", err)
	}

	keepWork := t.TempDir()
	kept, err := Prepare(context.Background(), r, Options{LivePath: live, WorkDir: keepWork, Keep: true})
	if err != nil {
		t.Fatalf("Prepare con Keep falló: %v", err)
	}
	keptPath := copyFileIn(t, keepWork)
	if err := kept.Close(); err != nil {
		t.Fatalf("Close con Keep falló: %v", err)
	}
	if _, err := os.Stat(keptPath); err != nil {
		t.Fatalf("la copia %s se borró con Keep: %v", keptPath, err)
	}
}

func TestPlexStoppedWhenSHMDoesNotExist(t *testing.T) {
	binary := sqliteBinary(t)
	dir := t.TempDir()
	live := filepath.Join(dir, "plex.db")
	runSQL(t, binary, live, `
PRAGMA journal_mode=WAL;
CREATE TABLE items (id INTEGER, name TEXT);
INSERT INTO items VALUES (1, 'uno');
`)
	before := dirEntries(t, dir)

	r := sqlitecli.New(binary)
	copied, err := Prepare(context.Background(), r, Options{
		LivePath: live,
		WorkDir:  t.TempDir(),
	})
	if copied != nil {
		copied.Close()
		t.Fatalf("Prepare devolvió copia con Plex parado")
	}
	if !errors.Is(err, ErrPlexStopped) {
		t.Fatalf("error = %v; se esperaba ErrPlexStopped", err)
	}
	if !strings.Contains(err.Error(), "falta") || !strings.Contains(err.Error(), "-copia") {
		t.Fatalf("mensaje sin detalle del contrato: %v", err)
	}
	after := dirEntries(t, dir)
	if strings.Join(before, ",") != strings.Join(after, ",") {
		t.Fatalf("el directorio de la base cambió: antes %v, después %v", before, after)
	}
}

func TestForeignOwnerStopsBeforeBackup(t *testing.T) {
	binary := sqliteBinary(t)
	live := filepath.Join(t.TempDir(), "plex.db")
	liveWAL(t, binary, live)

	realOwner := ownerOf
	defer func() { ownerOf = realOwner }()

	baseUID, err := realOwner(live)
	if err != nil {
		t.Fatalf("no se pudo leer el uid de la base: %v", err)
	}
	ownerOf = func(path string) (int, error) {
		if path == live+"-wal" {
			return baseUID + 77, nil
		}
		return realOwner(path)
	}

	work := t.TempDir()
	r := sqlitecli.New(binary)
	copied, err := Prepare(context.Background(), r, Options{LivePath: live, WorkDir: work})
	if copied != nil {
		copied.Close()
		t.Fatalf("Prepare devolvió copia con dueño ajeno")
	}
	if !errors.Is(err, ErrForeignOwner) {
		t.Fatalf("error = %v; se esperaba ErrForeignOwner", err)
	}
	if !strings.Contains(err.Error(), "es del uid") || !strings.Contains(err.Error(), "NO lo borres") {
		t.Fatalf("mensaje sin detalle del contrato: %v", err)
	}
	if entries := dirEntries(t, work); len(entries) != 0 {
		t.Fatalf("se ejecutó el .backup: hay %v en WorkDir", entries)
	}
}

func TestRaceAfterBackupDeletesCopy(t *testing.T) {
	binary := sqliteBinary(t)
	live := filepath.Join(t.TempDir(), "plex.db")
	liveWAL(t, binary, live)

	realOwner := ownerOf
	defer func() { ownerOf = realOwner }()

	fakeBase := os.Getuid() + 1000
	calls := map[string]int{}
	ownerOf = func(path string) (int, error) {
		switch path {
		case live:
			return fakeBase, nil
		case live + "-wal", live + "-shm":
			calls[path]++
			if calls[path] == 1 {
				return fakeBase, nil
			}
			return os.Getuid(), nil
		default:
			return realOwner(path)
		}
	}

	work := t.TempDir()
	r := sqlitecli.New(binary)
	copied, err := Prepare(context.Background(), r, Options{LivePath: live, WorkDir: work})
	if copied != nil {
		copied.Close()
		t.Fatalf("Prepare devolvió copia en carrera")
	}
	if !errors.Is(err, ErrRace) {
		t.Fatalf("error = %v; se esperaba ErrRace", err)
	}
	if !strings.HasPrefix(err.Error(), "tras copiar, ") {
		t.Fatalf("mensaje sin prefijo de carrera: %v", err)
	}
	if entries := dirEntries(t, work); len(entries) != 0 {
		t.Fatalf("la copia quedó en WorkDir tras la carrera: %v", entries)
	}
}

func TestSnapshotExisting(t *testing.T) {
	binary := sqliteBinary(t)
	snap := filepath.Join(t.TempDir(), "copia.db")
	runSQL(t, binary, snap, "CREATE TABLE items (id INTEGER, name TEXT); INSERT INTO items VALUES (1, 'uno');")
	r := sqlitecli.New(binary)

	copied, err := Prepare(context.Background(), r, Options{SnapshotPath: snap})
	if err != nil {
		t.Fatalf("Prepare con SnapshotPath falló: %v", err)
	}
	if !strings.HasPrefix(copied.Path(), "file:") || !strings.HasSuffix(copied.Path(), "?immutable=1") {
		t.Fatalf("Path() = %q; se esperaba file:...?immutable=1", copied.Path())
	}
	if copied.Origin() != snap {
		t.Fatalf("Origin() = %q; se esperaba %q", copied.Origin(), snap)
	}
	names := readNames(t, r, copied.Path())
	if len(names) != 1 || names[0] != "uno" {
		t.Fatalf("filas = %v; se esperaba [uno]", names)
	}
	if err := copied.Close(); err != nil {
		t.Fatalf("Close falló: %v", err)
	}
	if _, err := os.Stat(snap); err != nil {
		t.Fatalf("Close borró el snapshot: %v", err)
	}
}

func TestSnapshotMissing(t *testing.T) {
	binary := sqliteBinary(t)
	missing := filepath.Join(t.TempDir(), "no-existe.db")
	r := sqlitecli.New(binary)

	copied, err := Prepare(context.Background(), r, Options{SnapshotPath: missing})
	if copied != nil {
		copied.Close()
		t.Fatalf("Prepare devolvió copia de un snapshot inexistente")
	}
	if err == nil {
		t.Fatalf("se esperaba error con SnapshotPath inexistente")
	}
	if !strings.Contains(err.Error(), missing) || !strings.Contains(err.Error(), "-copia") {
		t.Fatalf("error sin ruta o -copia: %v", err)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("el error no envuelve os.ErrNotExist: %v", err)
	}
}

func TestPathWithSpaceAndHash(t *testing.T) {
	binary := sqliteBinary(t)
	baseDir := filepath.Join(t.TempDir(), "dir con #")
	if err := os.MkdirAll(baseDir, 0o755); err != nil {
		t.Fatalf("no se pudo crear el directorio: %v", err)
	}
	live := filepath.Join(baseDir, "plex.db")
	liveWAL(t, binary, live)
	work := filepath.Join(t.TempDir(), "trabajo con # \\ \"x")
	r := sqlitecli.New(binary)

	copied, err := Prepare(context.Background(), r, Options{LivePath: live, WorkDir: work})
	if err != nil {
		t.Fatalf("Prepare con ruta con espacio y # falló: %v", err)
	}
	defer copied.Close()

	if !strings.Contains(copied.Path(), "trabajo%20con%20%23%20%5C%20%22x") {
		t.Fatalf("Path() sin escapar = %q", copied.Path())
	}
	names := readNames(t, r, copied.Path())
	if len(names) != 2 || names[1] != "solo-wal" {
		t.Fatalf("filas de la copia = %v; se esperaban dos con solo-wal", names)
	}
}

func TestBackupFailureDeletesPartialCopy(t *testing.T) {
	binary := sqliteBinary(t)
	live := filepath.Join(t.TempDir(), "plex.db")
	liveWAL(t, binary, live)

	script := filepath.Join(t.TempDir(), "sqlite3-falso")
	scriptBody := `#!/bin/sh
arg="$3"
path="${arg#.backup }"
path="${path#\"}"
path="${path%\"}"
: > "$path"
exit 1
`
	if err := os.WriteFile(script, []byte(scriptBody), 0o755); err != nil {
		t.Fatalf("no se pudo crear el sqlite3 falso: %v", err)
	}

	work := t.TempDir()
	copied, err := Prepare(context.Background(), sqlitecli.New(script), Options{LivePath: live, WorkDir: work})
	if copied != nil {
		copied.Close()
		t.Fatalf("Prepare devolvió copia con .backup fallido")
	}
	if err == nil || !strings.Contains(err.Error(), "no se pudo copiar") {
		t.Fatalf("error = %v; se esperaba fallo al copiar", err)
	}
	if entries := dirEntries(t, work); len(entries) != 0 {
		t.Fatalf("la copia a medias quedó en WorkDir: %v", entries)
	}
}

func TestMissingLiveAndUncreatableWorkDir(t *testing.T) {
	binary := sqliteBinary(t)
	r := sqlitecli.New(binary)

	missing := filepath.Join(t.TempDir(), "no-existe.db")
	copied, err := Prepare(context.Background(), r, Options{
		LivePath: missing,
		WorkDir:  t.TempDir(),
	})
	if copied != nil {
		copied.Close()
		t.Fatalf("Prepare devolvió copia de una base viva inexistente")
	}
	if err == nil || !strings.Contains(err.Error(), missing) || !strings.Contains(err.Error(), "-copia") {
		t.Fatalf("error sin ruta o -copia: %v", err)
	}

	live := filepath.Join(t.TempDir(), "plex.db")
	liveWAL(t, binary, live)
	file := filepath.Join(t.TempDir(), "fichero")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatalf("no se pudo crear el fichero: %v", err)
	}
	work := filepath.Join(file, "sub")
	copied, err = Prepare(context.Background(), r, Options{LivePath: live, WorkDir: work})
	if copied != nil {
		copied.Close()
		t.Fatalf("Prepare devolvió copia con WorkDir imposible")
	}
	if err == nil || !strings.Contains(err.Error(), "no se puede crear el directorio de trabajo "+work) {
		t.Fatalf("error de WorkDir sin detalle: %v", err)
	}
}

func TestPrepareNamesAreUnique(t *testing.T) {
	binary := sqliteBinary(t)
	live := filepath.Join(t.TempDir(), "plex.db")
	liveWAL(t, binary, live)
	work := t.TempDir()
	r := sqlitecli.New(binary)

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			copied, err := Prepare(context.Background(), r, Options{LivePath: live, WorkDir: work, Keep: true})
			if err != nil {
				errs <- err
				return
			}
			_ = copied.Close()
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("Prepare concurrente falló: %v", err)
	}
	matches, err := filepath.Glob(filepath.Join(work, "plex-*.db"))
	if err != nil {
		t.Fatalf("no se pudo buscar las copias: %v", err)
	}
	if len(matches) != 2 || matches[0] == matches[1] {
		t.Fatalf("se esperaban dos copias con nombres distintos y hay %v", matches)
	}
}
