// Utilidades comunes y fixtures de las pruebas de cine.
package cine

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fixtureData contiene las filas de los cuatro intermedios.
type fixtureData struct {
	titles  [][]string
	people  [][]string
	credits [][]string
	words   [][]string
}

// sqliteBinary resuelve sqlite3 desde SQLITE3, como el resto del proyecto.
func sqliteBinary(t *testing.T) string {
	t.Helper()
	raw := os.Getenv("SQLITE3")
	if raw == "" {
		t.Skip("SQLITE3 vacío: se omiten las pruebas de cine")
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

// cleanField aplica las reglas del formato de intermedios de imdb.
func cleanField(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, string(rune(0x1E)), "")
	s = strings.ReplaceAll(s, string(rune(0x1F)), "")
	return s
}

// writeIntermediate escribe un fichero de intermedios con el formato acordado.
func writeIntermediate(t *testing.T, path string, rows [][]string) {
	t.Helper()
	var b strings.Builder
	for _, row := range rows {
		for i, field := range row {
			if i > 0 {
				b.WriteByte(0x1F)
			}
			b.WriteString(cleanField(field))
		}
		b.WriteByte(0x1E)
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatalf("no se pudo escribir %s: %v", path, err)
	}
}

// writeFixture escribe los cuatro intermedios y meta.json en dir.
func writeFixture(t *testing.T, dir string, data fixtureData) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("no se pudo crear %s: %v", dir, err)
	}
	writeIntermediate(t, filepath.Join(dir, "titles.txt"), data.titles)
	writeIntermediate(t, filepath.Join(dir, "people.txt"), data.people)
	writeIntermediate(t, filepath.Join(dir, "credits.txt"), data.credits)
	writeIntermediate(t, filepath.Join(dir, "words.txt"), data.words)

	meta := map[string]any{
		"converted_at": "2026-12-18T11:00:00Z",
		"source_at":    "2026-12-18T10:20:30Z",
		"counts": map[string]int{
			"titles":  len(data.titles),
			"people":  len(data.people),
			"credits": len(data.credits),
			"words":   len(data.words),
		},
	}
	raw, err := json.Marshal(meta)
	if err != nil {
		t.Fatalf("meta.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "meta.json"), raw, 0o644); err != nil {
		t.Fatalf("no se pudo escribir meta.json: %v", err)
	}
}

// fullFixture son 8 títulos, 6 personas y 21 créditos.
func fullFixture() fixtureData {
	return fixtureData{
		titles: [][]string{
			{"133093", "movie", "The Matrix", "Matrix", "", "1999", "136", "Action,Sci-Fi", "8.7", "2000000"},
			{"234215", "movie", "The Matrix Reloaded", "", "", "2003", "138", "Action,Sci-Fi", "7.2", "600000"},
			{"242653", "movie", "The Matrix Revolutions", "", "", "2003", "129", "Action,Sci-Fi", "6.7", "500000"},
			{"133094", "movie", "John Wick", "", "", "2014", "101", "Action,Crime", "7.4", "700000"},
			{"5", "movie", "Todo sobre mi madre", "", "", "1999", "101", "Drama", "7.9", "100000"},
			{"6", "movie", "Hable con ella", "", "", "2002", "112", "Drama,Romance", "7.9", "90000"},
			{"7", "movie", "Dolor y gloria", "", "", "2019", "113", "Drama", "7.5", "50000"},
			{"8", "short", "Cortometraje", "", "Original Short", "", "", "", "", ""},
		},
		people: [][]string{
			{"206", "Keanu Reeves", "keanu reeves", "1964", "", "actor,producer"},
			{"5251", "Carrie-Anne Moss", "carrie anne moss", "1967", "", "actress"},
			{"469", "Pedro Almodóvar", "pedro almodovar", "1949", "", "writer,director"},
			{"100", "Laurence Fishburne", "laurence fishburne", "1961", "", "actor"},
			{"110", "Hugo Weaving", "hugo weaving", "1960", "", "actor"},
			{"120", "Lana Wachowski", "lana wachowski", "1965", "", "director,writer"},
		},
		credits: [][]string{
			{"120", "133093", "director", "1000", ""},
			{"120", "133093", "writer", "1001", ""},
			{"206", "133093", "actor", "1", "Neo"},
			{"5251", "133093", "actor", "2", "Trinity"},
			{"100", "133093", "actor", "3", "Morpheus"},
			{"110", "133093", "actor", "4", "Agent Smith"},
			{"206", "133093", "producer", "5", ""},
			{"120", "234215", "director", "1000", ""},
			{"120", "234215", "writer", "1001", ""},
			{"206", "234215", "actor", "1", "Neo"},
			{"5251", "234215", "actor", "2", "Trinity"},
			{"120", "242653", "director", "1000", ""},
			{"206", "242653", "actor", "1", "Neo"},
			{"5251", "242653", "actor", "2", "Trinity"},
			{"206", "133094", "actor", "1", "John Wick"},
			{"469", "5", "director", "1000", ""},
			{"469", "5", "writer", "1001", ""},
			{"469", "6", "director", "1000", ""},
			{"469", "6", "writer", "1001", ""},
			{"469", "7", "director", "1000", ""},
			{"469", "8", "director", "1000", ""},
		},
		words: [][]string{
			{"keanu", "206"}, {"reeves", "206"},
			{"carrie", "5251"}, {"anne", "5251"}, {"moss", "5251"},
			{"pedro", "469"}, {"almodovar", "469"},
			{"laurence", "100"}, {"fishburne", "100"},
			{"hugo", "110"}, {"weaving", "110"},
			{"lana", "120"}, {"wachowski", "120"},
		},
	}
}

// halfFixture es la mitad de títulos (4) con las mismas 6 personas.
func halfFixture() fixtureData {
	full := fullFixture()
	keepTitles := map[string]bool{"133093": true, "5": true, "6": true, "8": true}
	data := fixtureData{people: full.people, words: full.words}
	for _, row := range full.titles {
		if keepTitles[row[0]] {
			data.titles = append(data.titles, row)
		}
	}
	for _, row := range full.credits {
		if keepTitles[row[1]] {
			data.credits = append(data.credits, row)
		}
	}
	return data
}

type testEnv struct {
	binary string
	source string
	db     string
	info   Info
}

// setupFull construye una base con la fixture completa.
func setupFull(t *testing.T) testEnv {
	t.Helper()
	binary := sqliteBinary(t)
	tmp := t.TempDir()
	source := filepath.Join(tmp, "src")
	writeFixture(t, source, fullFixture())
	db := filepath.Join(tmp, "cine.db")
	info, err := Build(t.Context(), BuildOptions{SQLite: binary, DBPath: db, SourceDir: source})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	return testEnv{binary: binary, source: source, db: db, info: info}
}

// openFull abre la base de la fixture completa.
func openFull(t *testing.T) (*Store, testEnv) {
	t.Helper()
	env := setupFull(t)
	return Open(env.db, env.binary), env
}

// runSQLite ejecuta una sentencia en una base de prueba.
func runSQLite(t *testing.T, binary, db, sql string) {
	t.Helper()
	cmd := exec.Command(binary, db, sql)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sqlite3 con %q: %v: %s", sql, err, output)
	}
}

// mustPerson obtiene una persona o falla la prueba.
func mustPerson(t *testing.T, store *Store, id string) *Person {
	t.Helper()
	person, err := store.Person(t.Context(), id)
	if err != nil {
		t.Fatalf("Person(%s): %v", id, err)
	}
	return person
}
