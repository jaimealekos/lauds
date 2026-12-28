// Utilidades comunes de las pruebas de plexreader.
package plexreader

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"lauds/common/sqlitecli"
)

// sqliteBinary resuelve sqlite3 desde SQLITE3 (por defecto sqlite3) buscando
// también hacia arriba si la ruta es relativa.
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

// fixtureDB crea la base de prueba con el esquema y los datos de la fixture.
func fixtureDB(t *testing.T) (string, *sqlitecli.Runner) {
	t.Helper()
	binary := sqliteBinary(t)
	db := createFixtureDB(t, binary)
	return "file:" + db + "?immutable=1", sqlitecli.New(binary)
}

// createFixtureDB crea una base temporal con el esquema real y datos.sql.
func createFixtureDB(t *testing.T, binary string) string {
	t.Helper()
	schema, err := os.ReadFile(filepath.Join("testdata", "esquema-plex.sql"))
	if err != nil {
		t.Fatalf("no se pudo leer el esquema: %v", err)
	}
	data, err := os.ReadFile(filepath.Join("testdata", "datos.sql"))
	if err != nil {
		t.Fatalf("no se pudo leer datos.sql: %v", err)
	}
	return createDBWithSQL(t, binary, string(schema)+"\n"+string(data))
}

// createDBWithSQL crea una base temporal y ejecuta el SQL dado.
func createDBWithSQL(t *testing.T, binary, sql string) string {
	t.Helper()
	db := filepath.Join(t.TempDir(), "plex.db")
	cmd := exec.Command(binary, db)
	cmd.Stdin = strings.NewReader(sql)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("no se pudo crear la base: %v: %s", err, output)
	}
	return db
}
