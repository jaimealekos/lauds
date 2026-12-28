package imdb

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const nul = `\N`

var sourceHeaders = map[string][]string{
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

type sourceFixture map[string][][]string

func writeSource(t *testing.T, dir, name string, rows [][]string) {
	t.Helper()
	header := sourceHeaders[name]
	if header == nil {
		t.Fatalf("sin cabecera para %s", name)
	}
	writeSourceWithHeader(t, dir, name, header, rows)
}

func writeSourceWithHeader(t *testing.T, dir, name string, header []string, rows [][]string) {
	t.Helper()
	path := filepath.Join(dir, name+".tsv.gz")
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("no se pudo crear %s: %v", path, err)
	}
	gz := gzip.NewWriter(f)
	if _, err := gz.Write([]byte(strings.Join(header, "\t") + "\n")); err != nil {
		t.Fatalf("escribiendo cabecera: %v", err)
	}
	for _, row := range rows {
		if _, err := gz.Write([]byte(strings.Join(row, "\t") + "\n")); err != nil {
			t.Fatalf("escribiendo fila: %v", err)
		}
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("cerrando gzip de %s: %v", name, err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("cerrando %s: %v", name, err)
	}
}

func writeAllSources(t *testing.T, dir string, fx sourceFixture) {
	t.Helper()
	for _, name := range []string{"title.basics", "title.akas", "title.ratings", "title.principals", "title.crew", "name.basics"} {
		writeSource(t, dir, name, fx[name])
	}
}

func readRecords(t *testing.T, path string) [][]string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("no se pudo leer %s: %v", path, err)
	}
	parts := bytes.Split(data, []byte{recordSep})
	out := make([][]string, 0, len(parts))
	for _, part := range parts {
		if len(part) == 0 {
			continue
		}
		fields := bytes.Split(part, []byte{fieldSep})
		row := make([]string, len(fields))
		for i, f := range fields {
			row[i] = string(f)
		}
		out = append(out, row)
	}
	return out
}

func recordsByID(rows [][]string) map[string][]string {
	m := make(map[string][]string, len(rows))
	for _, row := range rows {
		m[row[0]] = row
	}
	return m
}

func TestConvertFilterAndTitleES(t *testing.T) {
	src := t.TempDir()
	out := filepath.Join(t.TempDir(), "out")
	fx := sourceFixture{
		"title.basics": {
			{"tt0000001", "movie", "The Matrix", "The Matrix", "0", "1999", nul, "136", "Action,Sci-Fi"},
			{"tt0000002", "tvEpisode", "Episode", "Episode", "0", "2020", nul, "30", "Drama"},
			{"tt0000003", "videoGame", "Game", "Game", "0", "2021", nul, nul, "Action"},
			{"tt0000004", "movie", "Adult", "Adult", "1", "2000", nul, "90", "Adult"},
			{"tt0000010", "movie", "Uno", "Uno Original", "0", "2001", nul, "101", "Drama"},
			{"tt0000011", "movie", "Dos", nul, "0", "2002", nul, "102", "Comedia"},
			{"tt0000012", "movie", "Tres", nul, "0", "2003", nul, "103", "Drama"},
			{"tt0000013", "movie", "Cuatro", nul, "0", "2004", nul, "104", "Drama"},
		},
		"title.ratings": {
			{"tt0000001", "8.7", "2000000"},
			{"tt0000010", "7.5", "1000"},
		},
		"title.akas": {
			{"tt0000010", "1", "Trabajo", "ES", "es", "working", nul, "0"},
			{"tt0000010", "5", "Display", "ES", "es", "imdbDisplay", nul, "0"},
			{"tt0000010", "3", "SinTipo", "ES", "es", nul, nul, "0"},
			{"tt0000011", "1", "TrabajoDos", "ES", "es", "working", nul, "0"},
			{"tt0000011", "3", "SinTipoDos", "ES", "es", nul, nul, "0"},
			{"tt0000012", "1", "TrabajoTres", "ES", "es", "working", nul, "0"},
			{"tt0000013", "1", "Cuatro", "ES", "es", "imdbDisplay", nul, "0"},
		},
	}
	writeAllSources(t, src, fx)

	counts, err := Convert(context.Background(), src, out, nil)
	if err != nil {
		t.Fatalf("Convert: %v", err)
	}
	if counts.Titles != 5 || counts.Credits != 0 || counts.People != 0 || counts.Words != 0 {
		t.Fatalf("recuentos inesperados: %+v", counts)
	}
	rows := readRecords(t, filepath.Join(out, FileTitles))
	if len(rows) != 5 {
		t.Fatalf("títulos = %d, quiero 5: %v", len(rows), rows)
	}
	byID := recordsByID(rows)
	for _, excluded := range []string{"2", "3", "4"} {
		if _, ok := byID[excluded]; ok {
			t.Errorf("el título %s no debería estar", excluded)
		}
	}
	m := byID["1"]
	if m == nil {
		t.Fatal("falta tt0000001")
	}
	wantMatrix := []string{"1", "movie", "The Matrix", "", "", "1999", "136", "Action,Sci-Fi", "8.7", "2000000"}
	if !equalStrings(m, wantMatrix) {
		t.Errorf("Matrix = %q, quiero %q", m, wantMatrix)
	}

	checkTitleES := func(id, want string) {
		t.Helper()
		row := byID[id]
		if row == nil {
			t.Fatalf("falta el título %s", id)
		}
		if row[3] != want {
			t.Errorf("title_es de %s = %q, quiero %q", id, row[3], want)
		}
	}
	checkTitleES("10", "Display")
	checkTitleES("11", "SinTipoDos")
	checkTitleES("12", "")
	checkTitleES("13", "")
	if byID["10"][4] != "Uno Original" {
		t.Errorf("original de 10 = %q", byID["10"][4])
	}
	if byID["10"][8] != "7.5" || byID["10"][9] != "1000" {
		t.Errorf("nota de 10 = %q/%q", byID["10"][8], byID["10"][9])
	}
	if byID["11"][8] != "" || byID["11"][9] != "" {
		t.Errorf("título sin nota debería tener nota vacía: %q/%q", byID["11"][8], byID["11"][9])
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

type creditKey struct {
	person, title, role string
}

func TestConvertCreditsAndPeople(t *testing.T) {
	src := t.TempDir()
	out := filepath.Join(t.TempDir(), "out")
	fx := sourceFixture{
		"title.basics": {
			{"tt0000001", "movie", "A", nul, "0", "2000", nul, "90", "Drama"},
			{"tt0000002", "tvEpisode", "Episode", nul, "0", "2001", nul, "30", "Drama"},
			{"tt0000003", "movie", "C", nul, "0", "2002", nul, "100", "Drama"},
		},
		"title.principals": {
			{"tt0000001", "1", "nm0000001", "actress", nul, `["Neo","Thomas Anderson"]`},
			{"tt0000001", "2", "nm0000002", "actor", nul, nul},
			{"tt0000001", "3", "nm0000003", "self", nul, nul},
			{"tt0000001", "4", "nm0000004", "archive_footage", nul, nul},
			{"tt0000001", "5", "nm0000005", "writer", "screenplay", nul},
			{"tt0000001", "6", "nm0000001", "actor", "other", `["Other"]`},
			{"tt0000001", "7", "nm0000006", "director", nul, nul},
			{"tt0000001", "8", "nm0000014", "cinematographer", nul, "Sin JSON [raro]"},
			{"tt0000002", "1", "nm0000020", "actor", nul, nul},
		},
		"title.crew": {
			{"tt0000001", "nm0000006,nm0000010", "nm0000002,nm0000005"},
			{"tt0000002", "nm0000021", nul},
			{"tt0000003", "nm0000007", "nm0000008,nm0000009"},
		},
		"name.basics": {
			{"nm0000001", "Keanu\x1fReeves", "1964", nul, "actor", "tt0000001"},
			{"nm0000002", "Ana", "1970", nul, "actress,writer", "tt0000001"},
			{"nm0000003", "NoSale", "1970", nul, "self", nul},
			{"nm0000004", "Tampoco", "1970", nul, "archive_footage", nul},
			{"nm0000005", "Guionista", "1970", nul, "writer", nul},
			{"nm0000006", "Directora", "1970", nul, "director", nul},
			{"nm0000007", "SoloCrew", "1970", nul, "director", nul},
			{"nm0000008", "Escritor", "1970", nul, "writer", nul},
			{"nm0000009", "Escritor Dos", "1970", nul, "writer", nul},
			{"nm0000010", "Otro Director", "1970", nul, "director", nul},
			{"nm0000014", "Tecnico", "1970", nul, "cinematographer", nul},
			{"nm0000020", "Episodio", "1970", nul, "actor", nul},
			{"nm0000021", "EpisodioDirector", "1970", nul, "director", nul},
		},
	}
	writeAllSources(t, src, fx)

	counts, err := Convert(context.Background(), src, out, nil)
	if err != nil {
		t.Fatalf("Convert: %v", err)
	}
	credits := readRecords(t, filepath.Join(out, FileCredits))
	byKey := make(map[creditKey][]string, len(credits))
	for _, row := range credits {
		if len(row) != 5 {
			t.Fatalf("crédito con %d campos: %q", len(row), row)
		}
		k := creditKey{row[0], row[1], row[2]}
		if _, dup := byKey[k]; dup {
			t.Errorf("crédito repetido: %+v", k)
		}
		byKey[k] = row
	}

	wantCredits := []struct {
		key  creditKey
		ord  string
		part string
	}{
		{creditKey{"1", "1", "actor"}, "1", "Neo / Thomas Anderson"},
		{creditKey{"2", "1", "actor"}, "2", ""},
		{creditKey{"5", "1", "writer"}, "5", "screenplay"},
		{creditKey{"6", "1", "director"}, "7", ""},
		{creditKey{"14", "1", "cinematographer"}, "8", "Sin JSON raro"},
		{creditKey{"10", "1", "director"}, "1001", ""},
		{creditKey{"2", "1", "writer"}, "1000", ""},
		{creditKey{"7", "3", "director"}, "1000", ""},
		{creditKey{"8", "3", "writer"}, "1000", ""},
		{creditKey{"9", "3", "writer"}, "1001", ""},
	}
	for _, w := range wantCredits {
		row, ok := byKey[w.key]
		if !ok {
			t.Errorf("falta crédito %+v", w.key)
			continue
		}
		if row[3] != w.ord || row[4] != w.part {
			t.Errorf("crédito %+v = ord %q part %q, quiero %q/%q", w.key, row[3], row[4], w.ord, w.part)
		}
	}
	if len(credits) != len(wantCredits) {
		t.Errorf("créditos = %d, quiero %d: %v", len(credits), len(wantCredits), credits)
	}
	for _, bad := range []creditKey{
		{"3", "1", "actor"}, {"4", "1", "actor"},
		{"20", "2", "actor"}, {"21", "2", "director"},
		{"6", "1", "director_no"},
	} {
		if _, ok := byKey[bad]; ok {
			t.Errorf("crédito no esperado: %+v", bad)
		}
	}

	people := readRecords(t, filepath.Join(out, FilePeople))
	if int64(len(people)) != counts.People {
		t.Errorf("people.txt tiene %d filas y Counts.People = %d", len(people), counts.People)
	}
	peopleByID := recordsByID(people)
	for _, id := range []string{"1", "2", "5", "6", "7", "8", "9", "10", "14"} {
		if _, ok := peopleByID[id]; !ok {
			t.Errorf("falta la persona %s en people.txt", id)
		}
	}
	for _, id := range []string{"3", "4", "20", "21"} {
		if _, ok := peopleByID[id]; ok {
			t.Errorf("la persona %s no debería estar en people.txt", id)
		}
	}
	p1 := peopleByID["1"]
	if p1 == nil {
		t.Fatal("falta persona 1")
	}
	if p1[1] != "KeanuReeves" {
		t.Errorf("nombre limpiado = %q, quiero KeanuReeves", p1[1])
	}
	if p1[2] != "keanu reeves" {
		t.Errorf("name_norm = %q", p1[2])
	}

	words := readRecords(t, filepath.Join(out, FileWords))
	if int64(len(words)) != counts.Words {
		t.Errorf("words.txt tiene %d filas y Counts.Words = %d", len(words), counts.Words)
	}
	wordPairs := make(map[string]bool, len(words))
	for _, row := range words {
		wordPairs[row[0]+"|"+row[1]] = true
	}
	if !wordPairs["keanu|1"] || !wordPairs["reeves|1"] {
		t.Errorf("faltan palabras de persona 1: %v", words)
	}
	if wordPairs["nosale|3"] {
		t.Error("no debería haber palabras de una persona sin crédito")
	}
	if counts.Credits != int64(len(credits)) {
		t.Errorf("Counts.Credits = %d y credits.txt = %d", counts.Credits, len(credits))
	}
}

func TestConvertByteOrderAndErrors(t *testing.T) {
	t.Run("orden de bytes", func(t *testing.T) {
		src := t.TempDir()
		out := filepath.Join(t.TempDir(), "out")
		fx := sourceFixture{
			"title.basics": {
				{"tt10000000", "movie", "Diez millones", nul, "0", "2020", nul, "90", "Drama"},
				{"tt9999999", "movie", "Nueve millones", nul, "0", "2020", nul, "91", "Drama"},
			},
			"title.ratings": {
				{"tt10000000", "6.1", "11"},
				{"tt9999999", "6.2", "22"},
			},
			"title.akas": {
				{"tt10000000", "1", "Mil", "ES", "es", "imdbDisplay", nul, "0"},
				{"tt9999999", "1", "Nueve", "ES", "es", "imdbDisplay", nul, "0"},
			},
		}
		writeAllSources(t, src, fx)
		if _, err := Convert(context.Background(), src, out, nil); err != nil {
			t.Fatalf("Convert: %v", err)
		}
		rows := readRecords(t, filepath.Join(out, FileTitles))
		if len(rows) != 2 || rows[0][0] != "10000000" || rows[1][0] != "9999999" {
			t.Fatalf("orden inesperado: %v", rows)
		}
		if rows[0][8] != "6.1" || rows[0][9] != "11" || rows[0][3] != "Mil" {
			t.Errorf("cruce mal para tt10000000: %v", rows[0])
		}
		if rows[1][8] != "6.2" || rows[1][9] != "22" || rows[1][3] != "Nueve" {
			t.Errorf("cruce mal para tt9999999: %v", rows[1])
		}
	})

	t.Run("desordenado", func(t *testing.T) {
		src := t.TempDir()
		out := filepath.Join(t.TempDir(), "out")
		writeAllSources(t, src, sourceFixture{
			"title.basics": {
				{"tt0000001", "movie", "A", nul, "0", "2000", nul, "90", "Drama"},
			},
			"title.ratings": {
				{"tt0000002", "6.0", "10"},
				{"tt0000001", "7.0", "20"},
			},
		})
		if err := os.MkdirAll(out, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(out, FileMeta), []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := Convert(context.Background(), src, out, nil)
		if !errors.Is(err, ErrUnsorted) {
			t.Fatalf("error = %v, quiero ErrUnsorted", err)
		}
		if !strings.Contains(err.Error(), "title.ratings") || !strings.Contains(err.Error(), "línea 3") {
			t.Errorf("error sin fichero/línea: %v", err)
		}
		if _, statErr := os.Stat(filepath.Join(out, FileMeta)); !errors.Is(statErr, os.ErrNotExist) {
			t.Errorf("meta.json debería haberse borrado al empezar, stat err = %v", statErr)
		}
	})

	t.Run("columnas insuficientes", func(t *testing.T) {
		src := t.TempDir()
		out := filepath.Join(t.TempDir(), "out")
		writeAllSources(t, src, sourceFixture{
			"title.basics": {
				{"tt0000001", "movie", "A"},
			},
		})
		_, err := Convert(context.Background(), src, out, nil)
		if err == nil {
			t.Fatal("se esperaba error por columnas")
		}
		if !strings.Contains(err.Error(), "title.basics") || !strings.Contains(err.Error(), "línea 2") {
			t.Errorf("error = %v", err)
		}
	})

	t.Run("id inválido", func(t *testing.T) {
		src := t.TempDir()
		out := filepath.Join(t.TempDir(), "out")
		writeAllSources(t, src, sourceFixture{
			"title.basics": {
				{"xx0000001", "movie", "A", nul, "0", "2000", nul, "90", "Drama"},
			},
		})
		_, err := Convert(context.Background(), src, out, nil)
		if err == nil || !strings.Contains(err.Error(), "title.basics") {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("fuente ausente", func(t *testing.T) {
		src := t.TempDir()
		out := filepath.Join(t.TempDir(), "out")
		_, err := Convert(context.Background(), src, out, nil)
		if err == nil || !strings.Contains(err.Error(), "falta ") || !strings.Contains(err.Error(), "ejecuta primero la descarga") {
			t.Fatalf("error = %v", err)
		}
	})
}

func TestConvertMeta(t *testing.T) {
	src := t.TempDir()
	out := filepath.Join(t.TempDir(), "out")
	writeAllSources(t, src, sourceFixture{
		"title.basics": {
			{"tt0000001", "movie", "A", nul, "0", "2000", nul, "90", "Drama"},
		},
		"title.principals": {
			{"tt0000001", "1", "nm0000001", "actor", nul, `["A"]`},
		},
		"name.basics": {
			{"nm0000001", "Ana", "1970", nul, "actress", nul},
		},
	})
	base := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	var latest time.Time
	for i, name := range Sources {
		when := base.Add(time.Duration(i) * time.Hour)
		latest = when
		path := filepath.Join(src, name+".tsv.gz")
		if err := os.Chtimes(path, when, when); err != nil {
			t.Fatalf("Chtimes %s: %v", name, err)
		}
	}
	counts, err := Convert(context.Background(), src, out, nil)
	if err != nil {
		t.Fatalf("Convert: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(out, FileMeta))
	if err != nil {
		t.Fatalf("meta.json: %v", err)
	}
	var meta struct {
		ConvertedAt string `json:"converted_at"`
		SourceAt    string `json:"source_at"`
		Counts      Counts `json:"counts"`
	}
	if err := json.Unmarshal(data, &meta); err != nil {
		t.Fatalf("meta.json inválido: %v", err)
	}
	if meta.Counts != counts {
		t.Errorf("meta.counts = %+v, Convert devolvió %+v", meta.Counts, counts)
	}
	if counts.Titles != 1 || counts.People != 1 || counts.Credits != 1 || counts.Words != 1 {
		t.Errorf("recuentos inesperados: %+v", counts)
	}
	if _, err := time.Parse(time.RFC3339, meta.ConvertedAt); err != nil {
		t.Errorf("converted_at no es RFC 3339: %q", meta.ConvertedAt)
	}
	sourceAt, err := time.Parse(time.RFC3339, meta.SourceAt)
	if err != nil {
		t.Fatalf("source_at no es RFC 3339: %q", meta.SourceAt)
	}
	if !sourceAt.Equal(latest) {
		t.Errorf("source_at = %s, quiero %s", sourceAt, latest)
	}
}

func TestConvertContextCanceled(t *testing.T) {
	src := t.TempDir()
	out := filepath.Join(t.TempDir(), "out")
	writeAllSources(t, src, sourceFixture{})

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Convert(ctx, src, out, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("contexto ya cancelado: error = %v", err)
	}

	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	_, err := Convert(ctx2, src, out, func(string) { cancel2() })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("contexto cancelado durante Convert: error = %v", err)
	}
}

func TestConvertRejectsHugeID(t *testing.T) {
	src := t.TempDir()
	out := filepath.Join(t.TempDir(), "out")
	writeAllSources(t, src, sourceFixture{
		"title.basics": {
			{"tt99999999999", "movie", "A", nul, "0", "2000", nul, "90", "Drama"},
		},
	})
	_, err := Convert(context.Background(), src, out, nil)
	if err == nil {
		t.Fatal("se esperaba error por id enorme")
	}
	for _, want := range []string{"title.basics.tsv.gz", "línea 2", "tt99999999999"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error = %v, falta %q", err, want)
		}
	}
}

func TestConvertHeaderValidation(t *testing.T) {
	t.Run("columna que falta", func(t *testing.T) {
		src := t.TempDir()
		out := filepath.Join(t.TempDir(), "out")
		writeAllSources(t, src, sourceFixture{})
		writeSourceWithHeader(t, src, "title.basics", sourceHeaders["title.basics"][:8], nil)
		_, err := Convert(context.Background(), src, out, nil)
		if err == nil {
			t.Fatal("se esperaba error de cabecera")
		}
		if !strings.Contains(err.Error(), "title.basics") || !strings.Contains(err.Error(), "genres") {
			t.Errorf("error = %v", err)
		}
	})

	t.Run("nombre de columna distinto", func(t *testing.T) {
		src := t.TempDir()
		out := filepath.Join(t.TempDir(), "out")
		writeAllSources(t, src, sourceFixture{})
		header := append([]string(nil), sourceHeaders["title.ratings"]...)
		header[1] = "rating"
		writeSourceWithHeader(t, src, "title.ratings", header, nil)
		_, err := Convert(context.Background(), src, out, nil)
		if err == nil {
			t.Fatal("se esperaba error de cabecera")
		}
		if !strings.Contains(err.Error(), "title.ratings") || !strings.Contains(err.Error(), "averageRating") {
			t.Errorf("error = %v", err)
		}
	})
}

func TestConvertTooManyColumns(t *testing.T) {
	src := t.TempDir()
	out := filepath.Join(t.TempDir(), "out")
	writeAllSources(t, src, sourceFixture{
		"title.basics": {
			{"tt0000001", "movie", "A", nul, "0", "2000", nul, "90", "Drama", "sobra"},
		},
	})
	_, err := Convert(context.Background(), src, out, nil)
	if err == nil {
		t.Fatal("se esperaba error por columnas de más")
	}
	for _, want := range []string{"title.basics", "línea 2", "columnas"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error = %v, falta %q", err, want)
		}
	}
}

type cancelAfterErrCalls struct {
	context.Context
	cancel context.CancelFunc
	calls  int
	limit  int
}

func (c *cancelAfterErrCalls) Err() error {
	c.calls++
	if c.calls >= c.limit {
		c.cancel()
	}
	return c.Context.Err()
}

func TestConvertContextCanceledMidPass(t *testing.T) {
	src := t.TempDir()
	out := filepath.Join(t.TempDir(), "out")
	rows := make([][]string, 0, ctxCheckRows+10)
	for i := 1; i <= ctxCheckRows+10; i++ {
		id := fmt.Sprintf("tt%07d", i)
		rows = append(rows, []string{id, "movie", "Peli", nul, "0", "2000", nul, "90", "Drama"})
	}
	writeAllSources(t, src, sourceFixture{"title.basics": rows})

	base, cancel := context.WithCancel(context.Background())
	defer cancel()
	ctx := &cancelAfterErrCalls{Context: base, cancel: cancel, limit: 3}
	_, err := Convert(ctx, src, out, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, quiero context.Canceled", err)
	}
	if _, statErr := os.Stat(filepath.Join(out, FileMeta)); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("meta.json no debería existir tras cancelar, stat err = %v", statErr)
	}
}

func TestRowProgress(t *testing.T) {
	var msgs []string
	p := rowProgress{label: "créditos", fn: func(s string) { msgs = append(msgs, s) }}
	for i := int64(0); i < progressEveryRows*2+1; i++ {
		p.row()
	}
	want := []string{"créditos: 1 millón", "créditos: 2 millones"}
	if len(msgs) != len(want) {
		t.Fatalf("mensajes = %v, quiero %v", msgs, want)
	}
	for i := range want {
		if msgs[i] != want[i] {
			t.Errorf("mensaje %d = %q, quiero %q", i, msgs[i], want[i])
		}
	}
	var nop rowProgress
	nop.row()
}

func TestCleanField(t *testing.T) {
	in := "a\x1eb\x1fc\r\nd\ne\rf"
	want := "abc d e f"
	if got := cleanField(in); got != want {
		t.Errorf("cleanField(%q) = %q, quiero %q", in, got, want)
	}
	if got := cleanField("normal"); got != "normal" {
		t.Errorf("cleanField normal = %q", got)
	}
}
