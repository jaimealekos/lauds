package sqlitecli

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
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

// createDB crea una base temporal y ejecuta las sentencias dadas con el
// sqlite3 real.
func createDB(t *testing.T, binary string, sql string) string {
	t.Helper()
	db := filepath.Join(t.TempDir(), "test.db")
	cmd := exec.Command(binary, db, sql)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("no se pudo crear la base: %v: %s", err, output)
	}
	return db
}

// createTwoRows crea la base con dos filas que usan varias pruebas.
func createTwoRows(t *testing.T, binary string) string {
	t.Helper()
	return createDB(t, binary, `
CREATE TABLE items (id INTEGER, name TEXT, score REAL);
INSERT INTO items VALUES (1, 'uno', 1.5), (2, 'dos', NULL);
`)
}

// waitForPID espera a que el ayudante escriba su PID y lo devuelve.
func waitForPID(t *testing.T, pidFile string) int {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		data, err := os.ReadFile(pidFile)
		if err == nil {
			if pid, convErr := strconv.Atoi(strings.TrimSpace(string(data))); convErr == nil {
				return pid
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("no se pudo leer el PID del ayudante en %s: %v", pidFile, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestQueryTwoRowsInOrderAndTypes(t *testing.T) {
	binary := sqliteBinary(t)
	db := createTwoRows(t, binary)

	var rows []Row
	err := New(binary).Query(context.Background(), db, "SELECT id, name, score FROM items ORDER BY id", func(row Row) error {
		rows = append(rows, row)
		return nil
	})
	if err != nil {
		t.Fatalf("error = %v; se esperaba nil", err)
	}
	if len(rows) != 2 {
		t.Fatalf("filas = %d; se esperaban 2", len(rows))
	}
	if v, ok := rows[0].Int("id"); !ok || v != 1 {
		t.Fatalf("Int(id) = (%d,%v); se esperaba (1,true)", v, ok)
	}
	if v, ok := rows[0].String("name"); !ok || v != "uno" {
		t.Fatalf("String(name) = (%q,%v); se esperaba (\"uno\",true)", v, ok)
	}
	if v, ok := rows[0].Float("score"); !ok || v != 1.5 {
		t.Fatalf("Float(score) = (%v,%v); se esperaba (1.5,true)", v, ok)
	}
	if v, ok := rows[1].Int("id"); !ok || v != 2 {
		t.Fatalf("Int(id) = (%d,%v); se esperaba (2,true)", v, ok)
	}
	if v, ok := rows[1].String("name"); !ok || v != "dos" {
		t.Fatalf("String(name) = (%q,%v); se esperaba (\"dos\",true)", v, ok)
	}
	if _, ok := rows[1].Float("score"); ok {
		t.Fatal("Float(score) debía ser false con un NULL")
	}
}

func TestQueryLongSQLViaStdin(t *testing.T) {
	binary := sqliteBinary(t)
	db := createDB(t, binary, "CREATE TABLE items (id INTEGER);")
	query := "SELECT 1 AS n /*" + strings.Repeat("a", 300000) + "*/"

	var got int64
	called := false
	err := New(binary).Query(context.Background(), db, query, func(row Row) error {
		called = true
		v, ok := row.Int("n")
		if !ok {
			return errors.New("Int(n) devolvió false")
		}
		got = v
		return nil
	})
	if err != nil {
		t.Fatalf("Query con SQL largo: %v; se esperaba nil", err)
	}
	if !called || got != 1 {
		t.Fatalf("Query con SQL largo = (%v, %d); se esperaba (true, 1)", called, got)
	}
}

func TestQueryNoRows(t *testing.T) {
	binary := sqliteBinary(t)
	db := createTwoRows(t, binary)

	calls := 0
	err := New(binary).Query(context.Background(), db, "SELECT id FROM items WHERE id < 0", func(Row) error {
		calls++
		return nil
	})
	if err != nil {
		t.Fatalf("error = %v; se esperaba nil", err)
	}
	if calls != 0 {
		t.Fatalf("fn se llamó %d veces; se esperaba 0", calls)
	}
}

func TestQueryCallbackErrorKillsProcess(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "pid")
	script := filepath.Join(dir, "sqlite3-helper")
	scriptContent := "#!/bin/sh\n" +
		"echo $$ > \"$PID_HELPER\"\n" +
		"printf '[{\"a\":1}'\n" +
		"exec sleep 300\n"
	if err := os.WriteFile(script, []byte(scriptContent), 0o755); err != nil {
		t.Fatalf("no se pudo escribir el ayudante: %v", err)
	}
	t.Setenv("PID_HELPER", pidFile)

	sentinel := errors.New("parar")
	calls := 0
	start := time.Now()
	done := make(chan error, 1)
	go func() {
		done <- New(script).Query(context.Background(), "b.db", "SELECT 1", func(Row) error {
			calls++
			return sentinel
		})
	}()
	pid := waitForPID(t, pidFile)
	defer func() { _ = syscall.Kill(pid, syscall.SIGKILL) }()

	select {
	case err := <-done:
		elapsed := time.Since(start)
		if elapsed >= 5*time.Second {
			t.Fatalf("Query tardó %v; debía volver en menos de 5s", elapsed)
		}
		if !errors.Is(err, sentinel) {
			t.Fatalf("error = %v; se esperaba el centinela de fn", err)
		}
		if calls != 1 {
			t.Fatalf("fn se llamó %d veces; se esperaba 1", calls)
		}
	case <-time.After(5 * time.Second):
		_ = syscall.Kill(pid, syscall.SIGKILL)
		select {
		case <-done:
		case <-time.After(time.Second):
		}
		t.Fatalf("Query no volvió en 5s; el proceso %d seguía vivo", pid)
	}
	if err := syscall.Kill(pid, 0); err == nil {
		t.Fatalf("el proceso %d sigue vivo tras devolver el error de fn", pid)
	}
}

func TestExecutableNotFound(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "sqlite3-que-no-existe")
	err := New(missing).Query(context.Background(), "b.db", "SELECT 1", func(Row) error { return nil })
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("error = %v; se esperaba ErrNotFound", err)
	}
	if err == nil || !strings.Contains(err.Error(), missing) {
		t.Fatalf("error = %v; se esperaba que nombrara %q", err, missing)
	}
}

func TestInvalidSQL(t *testing.T) {
	binary := sqliteBinary(t)
	db := createDB(t, binary, "CREATE TABLE items (id INTEGER);")

	err := New(binary).Query(context.Background(), db, "SELECT * FROM tabla_que_no_existe", func(Row) error { return nil })
	if err == nil {
		t.Fatal("se esperaba error con SQL inválido")
	}
	if !strings.Contains(err.Error(), "sqlite3 falló con "+db) {
		t.Fatalf("error = %v; se esperaba el mensaje de fallo de sqlite3", err)
	}
	if !strings.Contains(err.Error(), "tabla_que_no_existe") {
		t.Fatalf("error = %v; se esperaba el texto de stderr de sqlite3", err)
	}
}

func TestQueryTimeout(t *testing.T) {
	binary := sqliteBinary(t)
	db := createDB(t, binary, "CREATE TABLE items (id INTEGER);")

	slow := "WITH RECURSIVE cnt(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM cnt WHERE x < 1000000) SELECT x FROM cnt"
	err := NewWithTimeout(binary, time.Millisecond).Query(context.Background(), db, slow, func(Row) error { return nil })
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v; se esperaba context.DeadlineExceeded", err)
	}
	if !strings.Contains(err.Error(), "sqlite3 no terminó en 1ms con "+db) {
		t.Fatalf("error = %v; se esperaba el mensaje de plazo agotado", err)
	}
}

func TestStringQuotesNewlinesNonASCII(t *testing.T) {
	binary := sqliteBinary(t)
	db := createDB(t, binary, "CREATE TABLE items (id INTEGER);")
	want := "\"ñ\n😀\""
	query := "SELECT '" + strings.ReplaceAll(want, "'", "''") + "' AS s"

	var got string
	err := New(binary).Query(context.Background(), db, query, func(row Row) error {
		v, ok := row.String("s")
		if !ok {
			return errors.New("String(s) devolvió false")
		}
		got = v
		return nil
	})
	if err != nil {
		t.Fatalf("error = %v; se esperaba nil", err)
	}
	if got != want {
		t.Fatalf("String(s) = %q; se esperaba %q", got, want)
	}
}

func TestLargeIntegerAndFraction(t *testing.T) {
	binary := sqliteBinary(t)
	db := createDB(t, binary, "CREATE TABLE items (id INTEGER);")

	var row Row
	err := New(binary).Query(context.Background(), db, "SELECT 4611686018427387904 AS big, 3.5 AS frac", func(r Row) error {
		row = r
		return nil
	})
	if err != nil {
		t.Fatalf("error = %v; se esperaba nil", err)
	}
	const wantBig = int64(1 << 62)
	if v, ok := row.Int("big"); !ok || v != wantBig {
		t.Fatalf("Int(big) = (%d,%v); se esperaba (%d,true)", v, ok, wantBig)
	}
	if _, ok := row.Int("frac"); ok {
		t.Fatal("Int(frac) debía ser false para 3.5")
	}
	if v, ok := row.Float("frac"); !ok || v != 3.5 {
		t.Fatalf("Float(frac) = (%v,%v); se esperaba (3.5,true)", v, ok)
	}
}

func TestExecBackup(t *testing.T) {
	binary := sqliteBinary(t)
	db := createTwoRows(t, binary)
	dest := filepath.Join(t.TempDir(), "copia.db")

	if err := New(binary).Exec(context.Background(), db, ".backup "+dest); err != nil {
		t.Fatalf("Exec(.backup) error = %v; se esperaba nil", err)
	}
	if _, err := os.Stat(dest); err != nil {
		t.Fatalf("no existe el fichero de copia: %v", err)
	}

	var rows []Row
	if err := New(binary).Query(context.Background(), dest, "SELECT id, name FROM items ORDER BY id", func(row Row) error {
		rows = append(rows, row)
		return nil
	}); err != nil {
		t.Fatalf("consulta de la copia: error = %v; se esperaba nil", err)
	}
	if len(rows) != 2 {
		t.Fatalf("filas de la copia = %d; se esperaban 2", len(rows))
	}
	if v, ok := rows[0].Int("id"); !ok || v != 1 {
		t.Fatalf("Int(id) = (%d,%v); se esperaba (1,true)", v, ok)
	}
	if v, ok := rows[1].String("name"); !ok || v != "dos" {
		t.Fatalf("String(name) = (%q,%v); se esperaba (\"dos\",true)", v, ok)
	}
}

func TestExecExecutableNotFound(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "sqlite3-que-no-existe")
	err := New(missing).Exec(context.Background(), "b.db", ".backup destino.db")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("error = %v; se esperaba ErrNotFound", err)
	}
}

func TestExecInvalidCommand(t *testing.T) {
	binary := sqliteBinary(t)
	db := createDB(t, binary, "CREATE TABLE items (id INTEGER);")

	err := New(binary).Exec(context.Background(), db, "SELECT * FROM tabla_que_no_existe")
	if err == nil {
		t.Fatal("se esperaba error con SQL inválido")
	}
	if !strings.Contains(err.Error(), "sqlite3 falló con "+db) {
		t.Fatalf("error = %v; se esperaba el mensaje de fallo de sqlite3", err)
	}
	if !strings.Contains(err.Error(), "tabla_que_no_existe") {
		t.Fatalf("error = %v; se esperaba el texto de stderr de sqlite3", err)
	}
}

func TestExecTimeout(t *testing.T) {
	binary := sqliteBinary(t)
	db := createDB(t, binary, "CREATE TABLE items (id INTEGER);")

	slow := "WITH RECURSIVE cnt(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM cnt WHERE x < 1000000) SELECT x FROM cnt"
	err := NewWithTimeout(binary, time.Millisecond).Exec(context.Background(), db, slow)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v; se esperaba context.DeadlineExceeded", err)
	}
	if !strings.Contains(err.Error(), "sqlite3 no terminó en 1ms con "+db) {
		t.Fatalf("error = %v; se esperaba el mensaje de plazo agotado", err)
	}
}

func TestQueryWithImmutableURI(t *testing.T) {
	binary := sqliteBinary(t)
	db := createTwoRows(t, binary)

	uri := "file:" + db + "?immutable=1"
	count := 0
	if err := New(binary).Query(context.Background(), uri, "SELECT id FROM items ORDER BY id", func(row Row) error {
		count++
		return nil
	}); err != nil {
		t.Fatalf("error = %v; se esperaba nil", err)
	}
	if count != 2 {
		t.Fatalf("filas = %d; se esperaban 2", count)
	}
}

func TestRowCases(t *testing.T) {
	row := Row{
		"entero": json.Number("3"),
		"exacto": json.Number("3.0"),
		"frac":   json.Number("3.5"),
		"grande": json.Number("4611686018427387904"),
		"texto":  "3",
		"nulo":   nil,
		"real":   2.5,
		"fuera":  json.Number("99999999999999999999"),
		"bool":   true,
	}
	if v, ok := row.Int("entero"); !ok || v != 3 {
		t.Fatalf("Int(entero) = (%d,%v); se esperaba (3,true)", v, ok)
	}
	if v, ok := row.Int("exacto"); !ok || v != 3 {
		t.Fatalf("Int(exacto) = (%d,%v); se esperaba (3,true)", v, ok)
	}
	if _, ok := row.Int("frac"); ok {
		t.Fatal("Int(frac) debía ser false")
	}
	if v, ok := row.Int("grande"); !ok || v != int64(1<<62) {
		t.Fatalf("Int(grande) = (%d,%v); se esperaba (%d,true)", v, ok, int64(1<<62))
	}
	if v, ok := row.Float("frac"); !ok || v != 3.5 {
		t.Fatalf("Float(frac) = (%v,%v); se esperaba (3.5,true)", v, ok)
	}
	if v, ok := row.Float("real"); !ok || v != 2.5 {
		t.Fatalf("Float(real) = (%v,%v); se esperaba (2.5,true)", v, ok)
	}
	if _, ok := row.Float("nulo"); ok {
		t.Fatal("Float(nulo) debía ser false")
	}
	if _, ok := row.Int("nulo"); ok {
		t.Fatal("Int(nulo) debía ser false")
	}
	if _, ok := row.String("nulo"); ok {
		t.Fatal("String(nulo) debía ser false")
	}
	if _, ok := row.String("entero"); ok {
		t.Fatal("String(entero) debía ser false")
	}
	if _, ok := row.Int("texto"); ok {
		t.Fatal("Int(texto) debía ser false")
	}
	if _, ok := row.Float("texto"); ok {
		t.Fatal("Float(texto) debía ser false")
	}
	if _, ok := row.Int("fuera"); ok {
		t.Fatal("Int(fuera) debía ser false")
	}
	if _, ok := row.Int("ausente"); ok {
		t.Fatal("Int(ausente) debía ser false")
	}
	if _, ok := row.Float("ausente"); ok {
		t.Fatal("Float(ausente) debía ser false")
	}
	if _, ok := row.String("ausente"); ok {
		t.Fatal("String(ausente) debía ser false")
	}
	if _, ok := row.Int("bool"); ok {
		t.Fatal("Int(bool) debía ser false")
	}
}

func TestInvalidJSONOutput(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "sqlite3-malo")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nprintf 'no es json'\n"), 0o755); err != nil {
		t.Fatalf("no se pudo escribir el ayudante: %v", err)
	}
	err := New(script).Query(context.Background(), "b.db", "SELECT 1", func(Row) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "salida de sqlite3 no válida") {
		t.Fatalf("error = %v; se esperaba «salida de sqlite3 no válida»", err)
	}
}

func TestPartialJSONOutputIncludesStderr(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "sqlite3-parcial")
	scriptContent := "#!/bin/sh\n" +
		"printf '[{\"a\":1}'\n" +
		"printf 'Error: fallo de prueba\\n' >&2\n" +
		"exit 1\n"
	if err := os.WriteFile(script, []byte(scriptContent), 0o755); err != nil {
		t.Fatalf("no se pudo escribir el ayudante: %v", err)
	}
	err := New(script).Query(context.Background(), "b.db", "SELECT 1", func(Row) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "salida de sqlite3 no válida") {
		t.Fatalf("error = %v; se esperaba «salida de sqlite3 no válida»", err)
	}
	if !strings.Contains(err.Error(), "Error: fallo de prueba") {
		t.Fatalf("error = %v; se esperaba la primera línea de stderr", err)
	}
}

func TestQueryRejectsMultipleStatements(t *testing.T) {
	binary := sqliteBinary(t)
	db := createTwoRows(t, binary)
	rows := 0
	err := New(binary).Query(context.Background(), db, "SELECT 1 AS a; SELECT 2 AS b;", func(Row) error {
		rows++
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "más de un resultado") {
		t.Fatalf("error = %v; se esperaba error de consulta con varias sentencias", err)
	}
	if rows != 1 {
		t.Fatalf("filas entregadas = %d; se esperaba 1 antes del error", rows)
	}
}

func TestNewWithTimeoutNonPositive(t *testing.T) {
	for _, timeout := range []time.Duration{0, -time.Second} {
		runner := NewWithTimeout("", timeout)
		if runner.timeout != DefaultTimeout {
			t.Fatalf("timeout = %v; se esperaba DefaultTimeout (%v)", runner.timeout, DefaultTimeout)
		}
	}
}

func TestContextCanceled(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "sqlite3-lento")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nexec sleep 30\n"), 0o755); err != nil {
		t.Fatalf("no se pudo escribir el ayudante: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(20*time.Millisecond, cancel)
	defer cancel()
	err := NewWithTimeout(script, 10*time.Second).Query(ctx, "b.db", "SELECT 1", func(Row) error { return nil })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v; se esperaba context.Canceled", err)
	}
}
