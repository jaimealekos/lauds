// Pruebas de la importación y consulta de los intermedios de TMDb.
package cine

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// writeTMDBFixture escribe una salida de tmdb de prueba y devuelve su updated_at.
func writeTMDBFixture(t *testing.T, dir string) time.Time {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("no se pudo crear %s: %v", dir, err)
	}
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatalf("no se pudo escribir %s: %v", name, err)
		}
	}
	write("personas.tsv", "tmdb\timdb\tname\tphoto\n"+
		"123\t\tOlivia Nueva\ttmdb-olivia.jpg\n"+
		"456\t\tFigurante Extra\t\n"+
		"789\tnm0099999\tSin Ficha IMDb\ttmdb-789.jpg\n"+
		"6384\tnm0000206\tKeanu Reeves\ttmdb-keanu.jpg\n")
	write("creditos.tsv", "title\tperson\trole\tord\tpart\textra\n"+
		"tt0133093\t456\tactor\t0\tFigurante papel\t1\n"+
		"tt0133093\t6384\tactor\t1\tNeo\t0\n"+
		"tt0133093\t123\tactor\t5\t\"Doc\" Brown\t0\n"+
		"tt0133093\t789\tvisual_effects\t10000\tVisual Effects Supervisor\t0\n"+
		"tt0133093\t123\tsound_department\t10001\tSonido\t0\n"+
		"tt0234215\t123\tactor\t9\tExtra de Olivia\t1\n"+
		"tt7777777\t123\tactor\t1\tTítulo ausente\t0\n")
	write("titulos.tsv", "title\n"+
		"tt0133093\n"+
		"tt0234215\n")
	write("meta.json", `{"updated_at":"2026-12-19T09:30:00Z","fingerprint":"huella-tmdb-1","movies":2,"people":4,"credits":7,"photos":3}`)
	return time.Date(2026, 12, 19, 9, 30, 0, 0, time.UTC)
}

// setupTMDbFull construye la base con la fixture de IMDb y su salida de TMDb.
func setupTMDbFull(t *testing.T) (testEnv, time.Time) {
	t.Helper()
	binary := sqliteBinary(t)
	tmp := t.TempDir()
	source := filepath.Join(tmp, "src")
	writeFixture(t, source, fullFixture())
	tmdbDir := filepath.Join(tmp, "tmdb", "salida")
	updated := writeTMDBFixture(t, tmdbDir)
	db := filepath.Join(tmp, "cine.db")
	info, err := Build(t.Context(), BuildOptions{
		SQLite: binary, DBPath: db, SourceDir: source, TMDbDir: tmdbDir,
	})
	if err != nil {
		t.Fatalf("Build con TMDb: %v", err)
	}
	return testEnv{binary: binary, source: source, db: db, info: info}, updated
}

// querySQLite ejecuta una consulta y devuelve su salida recortada.
func querySQLite(t *testing.T, binary, db, sql string) string {
	t.Helper()
	cmd := exec.Command(binary, db, sql)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("sqlite3 con %q: %v: %s", sql, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestBuildImportaTMDb(t *testing.T) {
	env, updated := setupTMDbFull(t)
	if env.info.Titles != 8 || env.info.People != 6 || env.info.Credits != 21 {
		t.Errorf("recuentos = %d/%d/%d; se esperaban 8/6/21", env.info.Titles, env.info.People, env.info.Credits)
	}
	if env.info.Photos != 3 {
		t.Errorf("Photos = %d; se esperaban 3", env.info.Photos)
	}
	if !env.info.TMDbUpdatedAt.Equal(updated) {
		t.Errorf("TMDbUpdatedAt = %v; se esperaba %v", env.info.TMDbUpdatedAt, updated)
	}
	if env.info.TMDbFingerprint != "huella-tmdb-1" {
		t.Errorf("TMDbFingerprint = %q; se esperaba huella-tmdb-1", env.info.TMDbFingerprint)
	}

	if got, want := querySQLite(t, env.binary, env.db, "SELECT photo, tmdb FROM people WHERE id = 206"), "tmdb-keanu.jpg|6384"; got != want {
		t.Errorf("persona IMDb con TMDb = %q; se esperaba %q", got, want)
	}
	got := querySQLite(t, env.binary, env.db,
		"SELECT id, name, name_norm, COALESCE(birth,''), COALESCE(death,''), COALESCE(professions,''), credits_n, COALESCE(photo,''), tmdb FROM people WHERE id = -123")
	want := "-123|Olivia Nueva|olivia nueva||||3|tmdb-olivia.jpg|123"
	if got != want {
		t.Errorf("persona nueva = %q; se esperaba %q", got, want)
	}
	if got, want := querySQLite(t, env.binary, env.db, "SELECT id, name, COALESCE(photo,''), credits_n FROM people WHERE id = -456"), "-456|Figurante Extra||1"; got != want {
		t.Errorf("figurante = %q; se esperaba %q", got, want)
	}
	if got, want := querySQLite(t, env.binary, env.db, "SELECT id, tmdb, credits_n FROM people WHERE id = -789"), "-789|789|1"; got != want {
		t.Errorf("persona con imdb inexistente = %q; se esperaba %q", got, want)
	}
	if got := querySQLite(t, env.binary, env.db, "SELECT count(*) FROM credits WHERE src = 1"); got != "5" {
		t.Errorf("créditos TMDb = %s; se esperaban 5", got)
	}
	if got := querySQLite(t, env.binary, env.db, "SELECT count(*) FROM credits WHERE src = 1 AND person = 206"); got != "0" {
		t.Errorf("crédito actor repetido de IMDb: %s filas; se esperaba 0", got)
	}
	if got := querySQLite(t, env.binary, env.db, "SELECT count(*) FROM credits WHERE title = 7777777"); got != "0" {
		t.Errorf("créditos de título ausente = %s; se esperaba 0", got)
	}
	if got, want := querySQLite(t, env.binary, env.db, "SELECT title FROM tmdb_titles ORDER BY title"), "133093\n234215"; got != want {
		t.Errorf("tmdb_titles = %q; se esperaba %q", got, want)
	}
	if got := querySQLite(t, env.binary, env.db, "SELECT value FROM meta WHERE key = 'tmdb_fingerprint'"); got != "huella-tmdb-1" {
		t.Errorf("meta.tmdb_fingerprint = %q; se esperaba huella-tmdb-1", got)
	}

	info, err := Open(env.db, env.binary).Info(t.Context())
	if err != nil {
		t.Fatalf("Info: %v", err)
	}
	if info.Photos != 3 || !info.TMDbUpdatedAt.Equal(updated) ||
		info.Titles != 8 || info.People != 6 || info.Credits != 21 ||
		info.TMDbFingerprint != "huella-tmdb-1" {
		t.Errorf("Info guardada = %+v; se esperaban Photos 3, TMDbUpdatedAt %v y huella huella-tmdb-1", info, updated)
	}
}

func TestPersonTMDb(t *testing.T) {
	env, _ := setupTMDbFull(t)
	store := Open(env.db, env.binary)

	person := mustPerson(t, store, "tm123")
	if person.ID != "tm0000123" || person.Name != "Olivia Nueva" || person.Photo != "tmdb-olivia.jpg" {
		t.Fatalf("persona tm123 = %+v", person.PersonBrief)
	}
	if person.Birth != 0 || person.Death != 0 || len(person.Professions) != 0 || person.CreditCount != 3 {
		t.Errorf("datos de tm123 = %+v", person.PersonBrief)
	}
	if len(person.Credits) != 3 {
		t.Fatalf("créditos de tm123 = %d; se esperaban 3", len(person.Credits))
	}
	seen := map[string]bool{}
	for _, credit := range person.Credits {
		if credit.Person != "tm0000123" {
			t.Errorf("crédito de tm123 con persona %q", credit.Person)
		}
		seen[credit.Title.ID+"/"+credit.Role] = true
	}
	for _, key := range []string{"tt0133093/actor", "tt0133093/sound_department", "tt0234215/actor"} {
		if !seen[key] {
			t.Errorf("falta el crédito %s en tm123: %v", key, seen)
		}
	}

	if _, err := store.Person(t.Context(), "tmx"); !errors.Is(err, ErrBadID) {
		t.Errorf("Person(tmx) = %v; se esperaba ErrBadID", err)
	}
	if _, err := store.Person(t.Context(), "tm999"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Person(tm999) = %v; se esperaba ErrNotFound", err)
	}

	keanu := mustPerson(t, store, "nm0000206")
	if keanu.Photo != "tmdb-keanu.jpg" {
		t.Errorf("Photo de Keanu = %q; se esperaba tmdb-keanu.jpg", keanu.Photo)
	}

	found, err := store.Search(t.Context(), "olivia", 10)
	if err != nil {
		t.Fatalf("Search(olivia): %v", err)
	}
	if len(found) != 1 || found[0].ID != "tm0000123" || found[0].Photo != "tmdb-olivia.jpg" {
		t.Errorf("Search(olivia) = %+v; se esperaba tm0000123", found)
	}
}

func TestTitleConTMDb(t *testing.T) {
	env, _ := setupTMDbFull(t)
	store := Open(env.db, env.binary)
	card, err := store.Title(t.Context(), "tt0133093")
	if err != nil {
		t.Fatalf("Title: %v", err)
	}
	want := []struct {
		person string
		role   string
		order  int
		part   string
		extra  bool
	}{
		{"nm0000120", "director", 1000, "", false},
		{"nm0000120", "writer", 1001, "", false},
		{"nm0000206", "actor", 1, "Neo", false},
		{"nm0005251", "actor", 2, "Trinity", false},
		{"nm0000100", "actor", 3, "Morpheus", false},
		{"nm0000110", "actor", 4, "Agent Smith", false},
		{"tm0000123", "actor", 5, "\"Doc\" Brown", false},
		{"tm0000456", "actor", 0, "Figurante papel", true},
		{"nm0000206", "producer", 5, "", false},
		{"tm0000789", "visual_effects", 10000, "Visual Effects Supervisor", false},
		{"tm0000123", "sound_department", 10001, "Sonido", false},
	}
	if len(card.Credits) != len(want) {
		t.Fatalf("créditos = %d; se esperaban %d: %+v", len(card.Credits), len(want), card.Credits)
	}
	for i, w := range want {
		got := card.Credits[i]
		if got.Person.ID != w.person || got.Role != w.role || got.Order != w.order || got.Part != w.part || got.Extra != w.extra {
			t.Errorf("crédito %d = %+v; se esperaba %+v", i, got, w)
		}
	}
	if card.Credits[6].Person.Photo != "tmdb-olivia.jpg" {
		t.Errorf("Photo de Olivia en el título = %q", card.Credits[6].Person.Photo)
	}
	if card.Credits[7].Person.Photo != "" {
		t.Errorf("Photo del figurante en el título = %q; se esperaba vacía", card.Credits[7].Person.Photo)
	}
}

func TestExportTMDb(t *testing.T) {
	env, _ := setupTMDbFull(t)
	store := Open(env.db, env.binary)
	lib, err := store.Export(t.Context(), []string{"tt0133093", "tt0234215", "malo"})
	if err != nil {
		t.Fatalf("Export: %v", err)
	}

	wantPeople := []struct {
		id    string
		owned int
	}{
		{"nm0000100", 1},
		{"nm0000110", 1},
		{"nm0000120", 2},
		{"nm0000206", 2},
		{"nm0005251", 2},
		{"tm0000123", 1},
		{"tm0000789", 1},
	}
	if len(lib.People) != len(wantPeople) {
		t.Fatalf("People = %d; se esperaban %d: %+v", len(lib.People), len(wantPeople), lib.People)
	}
	for i, want := range wantPeople {
		got := lib.People[i]
		if got.ID != want.id || got.Owned != want.owned {
			t.Errorf("People[%d] = %s/%d; se esperaba %s/%d", i, got.ID, got.Owned, want.id, want.owned)
		}
		if got.ID == "tm0000456" {
			t.Errorf("el figurante tm0000456 no debía estar en People")
		}
	}
	if lib.People[5].Photo != "tmdb-olivia.jpg" || lib.People[5].Name != "Olivia Nueva" {
		t.Errorf("LibraryPerson tm0000123 = %+v", lib.People[5])
	}

	if len(lib.Casts) != 11 {
		t.Fatalf("Casts = %d; se esperaban 11", len(lib.Casts))
	}
	for i, cast := range lib.Casts {
		if strings.HasPrefix(cast.Person, "tm") || cast.Extra || cast.Role == "visual_effects" || cast.Role == "sound_department" {
			t.Errorf("Casts[%d] = %+v; no debía traer créditos de TMDb", i, cast)
		}
	}

	wantFullCasts := []struct {
		title  string
		person string
		role   string
		order  int
		part   string
		extra  bool
		name   string
		photo  string
	}{
		{"tt0133093", "tm0000456", "actor", 0, "Figurante papel", true, "Figurante Extra", ""},
		{"tt0133093", "tm0000123", "actor", 5, "\"Doc\" Brown", false, "Olivia Nueva", "tmdb-olivia.jpg"},
		{"tt0133093", "tm0000789", "visual_effects", 10000, "Visual Effects Supervisor", false, "Sin Ficha IMDb", "tmdb-789.jpg"},
		{"tt0133093", "tm0000123", "sound_department", 10001, "Sonido", false, "Olivia Nueva", "tmdb-olivia.jpg"},
		{"tt0234215", "tm0000123", "actor", 9, "Extra de Olivia", true, "Olivia Nueva", "tmdb-olivia.jpg"},
	}
	if len(lib.FullCasts) != len(wantFullCasts) {
		t.Fatalf("FullCasts = %d; se esperaban %d: %+v", len(lib.FullCasts), len(wantFullCasts), lib.FullCasts)
	}
	for i, want := range wantFullCasts {
		got := lib.FullCasts[i]
		if got.Title != want.title || got.Person != want.person || got.Role != want.role ||
			got.Order != want.order || got.Part != want.part || got.Extra != want.extra ||
			got.Name != want.name || got.Photo != want.photo {
			t.Errorf("FullCasts[%d] = %+v; se esperaba %+v", i, got, want)
		}
	}

	counts := map[string]int{}
	var order []string
	for _, credit := range lib.Credits {
		counts[credit.Person]++
		if len(order) == 0 || order[len(order)-1] != credit.Person {
			order = append(order, credit.Person)
		}
		if _, ok := lib.Titles[credit.Title]; !ok {
			t.Errorf("el crédito lleva el título %s, que no está en Titles", credit.Title)
		}
	}
	wantOrder := []string{"nm0000100", "nm0000110", "nm0000120", "nm0000206", "nm0005251", "tm0000123", "tm0000789"}
	if strings.Join(order, ",") != strings.Join(wantOrder, ",") {
		t.Errorf("orden de personas en Credits = %v; se esperaba %v", order, wantOrder)
	}
	wantCounts := map[string]int{
		"nm0000100": 1, "nm0000110": 1, "nm0000120": 5, "nm0000206": 5, "nm0005251": 3,
		"tm0000123": 2, "tm0000789": 1,
	}
	for person, want := range wantCounts {
		if counts[person] != want {
			t.Errorf("créditos de %s = %d; se esperaban %d", person, counts[person], want)
		}
	}
	if len(counts) != len(wantCounts) {
		t.Errorf("personas en Credits = %d; se esperaban %d: %v", len(counts), len(wantCounts), counts)
	}
	for _, credit := range lib.Credits {
		if credit.Person == "tm0000123" && credit.Title == "tt0234215" {
			t.Errorf("tm123 no debía tener en Credits su crédito figurante de tt0234215: %+v", credit)
		}
	}
	if len(lib.Titles) != 4 {
		t.Errorf("Titles = %d; se esperaban 4: %v", len(lib.Titles), lib.Titles)
	}
}

func TestMissingTMDb(t *testing.T) {
	env, _ := setupTMDbFull(t)
	store := Open(env.db, env.binary)
	got, err := store.MissingTMDb(t.Context(), []string{"tt0133093", "tt0234215", "tt0000005", "malo", "tt0000005"})
	if err != nil {
		t.Fatalf("MissingTMDb: %v", err)
	}
	if len(got) != 1 || got[0] != "tt0000005" {
		t.Errorf("MissingTMDb = %v; se esperaba [tt0000005]", got)
	}
	got, err = store.MissingTMDb(t.Context(), nil)
	if err != nil || len(got) != 0 {
		t.Errorf("MissingTMDb(nil) = %v, %v; se esperaba vacío sin error", got, err)
	}
	got, err = store.MissingTMDb(t.Context(), []string{"nm0000206", "malo"})
	if err != nil || len(got) != 0 {
		t.Errorf("MissingTMDb(solo inválidos) = %v, %v; se esperaba vacío sin error", got, err)
	}
}

func TestBuildOmitePersonaTMDbSinCreditos(t *testing.T) {
	binary := sqliteBinary(t)
	tmp := t.TempDir()
	source := filepath.Join(tmp, "src")
	writeFixture(t, source, fullFixture())
	tmdbDir := filepath.Join(tmp, "tmdb", "salida")
	if err := os.MkdirAll(tmdbDir, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"personas.tsv": "tmdb\timdb\tname\tphoto\n999\t\tSolo Ausente\ttmdb-999.jpg\n",
		"creditos.tsv": "title\tperson\trole\tord\tpart\textra\ntt7777777\t999\tactor\t0\tPapel\t0\n",
		"titulos.tsv":  "title\ntt7777777\n",
		"meta.json":    `{"updated_at":"2026-12-19T09:30:00Z","fingerprint":"huella-x","movies":1,"people":1,"credits":1,"photos":1}`,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(tmdbDir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	db := filepath.Join(tmp, "cine.db")
	if _, err := Build(t.Context(), BuildOptions{
		SQLite: binary, DBPath: db, SourceDir: source, TMDbDir: tmdbDir,
	}); err != nil {
		t.Fatalf("Build: %v", err)
	}
	if got := querySQLite(t, binary, db, "SELECT count(*) FROM people WHERE id = -999"); got != "0" {
		t.Errorf("personas tm sin créditos = %s; se esperaba 0", got)
	}
	if got := querySQLite(t, binary, db, "SELECT count(*) FROM words WHERE person = -999"); got != "0" {
		t.Errorf("palabras de la persona tm sin créditos = %s; se esperaba 0", got)
	}
}

func TestBuildSinTMDb(t *testing.T) {
	binary := sqliteBinary(t)
	tmp := t.TempDir()
	source := filepath.Join(tmp, "src")
	writeFixture(t, source, fullFixture())
	tmdbDir := filepath.Join(tmp, "tmdb-sin-meta")
	if err := os.MkdirAll(tmdbDir, 0o755); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(tmp, "cine.db")
	info, err := Build(t.Context(), BuildOptions{
		SQLite: binary, DBPath: db, SourceDir: source, TMDbDir: tmdbDir,
	})
	if err != nil {
		t.Fatalf("Build sin meta de TMDb: %v", err)
	}
	if !info.TMDbUpdatedAt.IsZero() || info.Photos != 0 {
		t.Errorf("Info sin TMDb = %+v; se esperaban TMDbUpdatedAt cero y Photos 0", info)
	}
	if info.Titles != 8 || info.People != 6 || info.Credits != 21 {
		t.Errorf("recuentos sin TMDb = %d/%d/%d; se esperaban 8/6/21", info.Titles, info.People, info.Credits)
	}
	store := Open(db, binary)
	stored, err := store.Info(t.Context())
	if err != nil {
		t.Fatalf("Info: %v", err)
	}
	if !stored.TMDbUpdatedAt.IsZero() || stored.Photos != 0 {
		t.Errorf("Info guardada sin TMDb = %+v; se esperaban TMDbUpdatedAt cero y Photos 0", stored)
	}
	missing, err := store.MissingTMDb(t.Context(), []string{"tt0133093"})
	if err != nil || len(missing) != 1 || missing[0] != "tt0133093" {
		t.Errorf("MissingTMDb sin TMDb = %v, %v; se esperaba [tt0133093]", missing, err)
	}
}
