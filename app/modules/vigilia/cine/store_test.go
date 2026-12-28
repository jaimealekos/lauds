// Pruebas de las consultas de Store.
package cine

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestPersonConCreditoYFiltros(t *testing.T) {
	store, _ := openFull(t)
	person := mustPerson(t, store, "nm0000206")
	if person.ID != "nm0000206" || person.Name != "Keanu Reeves" {
		t.Fatalf("persona = %+v", person.PersonBrief)
	}
	if person.Birth != 1964 || person.Death != 0 {
		t.Errorf("nacimiento/muerte = %d/%d; se esperaban 1964/0", person.Birth, person.Death)
	}
	if !reflect.DeepEqual(person.Professions, []string{"actor", "producer"}) {
		t.Errorf("Professions = %v; se esperaba [actor producer]", person.Professions)
	}
	if person.CreditCount != 5 {
		t.Errorf("CreditCount = %d; se esperaba 5", person.CreditCount)
	}
	wantCredits := []struct {
		title  string
		role   string
		order  int
		part   string
		year   int
		name   string
		orig   string
		genres []string
	}{
		{"tt0133094", "actor", 1, "John Wick", 2014, "John Wick", "", []string{"Action", "Crime"}},
		{"tt0234215", "actor", 1, "Neo", 2003, "The Matrix Reloaded", "", []string{"Action", "Sci-Fi"}},
		{"tt0242653", "actor", 1, "Neo", 2003, "The Matrix Revolutions", "", []string{"Action", "Sci-Fi"}},
		{"tt0133093", "actor", 1, "Neo", 1999, "Matrix", "The Matrix", []string{"Action", "Sci-Fi"}},
		{"tt0133093", "producer", 5, "", 1999, "Matrix", "The Matrix", []string{"Action", "Sci-Fi"}},
	}
	if len(person.Credits) != len(wantCredits) {
		t.Fatalf("créditos = %d; se esperaban %d", len(person.Credits), len(wantCredits))
	}
	for i, want := range wantCredits {
		got := person.Credits[i]
		if got.Person != "nm0000206" || got.Title.ID != want.title || got.Role != want.role ||
			got.Order != want.order || got.Part != want.part {
			t.Errorf("crédito %d = %+v; se esperaba %+v", i, got, want)
			continue
		}
		if got.Title.Year != want.year || got.Title.Name != want.name || got.Title.Original != want.orig ||
			!reflect.DeepEqual(got.Title.Genres, want.genres) {
			t.Errorf("título del crédito %d = %+v; se esperaba %+v", i, got.Title, want)
		}
	}

	pedro := mustPerson(t, store, "nm0000469")
	if pedro.ID != "nm0000469" || pedro.Name != "Pedro Almodóvar" {
		t.Fatalf("Pedro = %+v", pedro.PersonBrief)
	}
	if !reflect.DeepEqual(pedro.Professions, []string{"writer", "director"}) {
		t.Errorf("Professions de Pedro = %v", pedro.Professions)
	}
	wantOrder := []struct {
		title string
		role  string
	}{
		{"tt0000007", "director"},
		{"tt0000006", "director"},
		{"tt0000006", "writer"},
		{"tt0000005", "director"},
		{"tt0000005", "writer"},
		{"tt0000008", "director"},
	}
	if len(pedro.Credits) != len(wantOrder) {
		t.Fatalf("créditos de Pedro = %d; se esperaban %d", len(pedro.Credits), len(wantOrder))
	}
	for i, want := range wantOrder {
		got := pedro.Credits[i]
		if got.Title.ID != want.title || got.Role != want.role {
			t.Errorf("crédito %d de Pedro = %s/%s; se esperaba %s/%s",
				i, got.Title.ID, got.Role, want.title, want.role)
		}
	}
	last := pedro.Credits[len(pedro.Credits)-1].Title
	if last.ID != "tt0000008" || last.Type != "short" || last.Name != "Cortometraje" ||
		last.Original != "Original Short" || last.Year != 0 || last.Runtime != 0 ||
		last.Rating != 0 || last.Votes != 0 || last.Genres == nil || len(last.Genres) != 0 {
		t.Errorf("título sin datos = %+v", last)
	}
}

func TestTitleConCreditosOrdenados(t *testing.T) {
	store, _ := openFull(t)
	card, err := store.Title(context.Background(), "tt0133093")
	if err != nil {
		t.Fatalf("Title: %v", err)
	}
	title := card.Title
	if title.ID != "tt0133093" || title.Type != "movie" || title.Name != "Matrix" ||
		title.Original != "The Matrix" || title.Year != 1999 || title.Runtime != 136 ||
		title.Rating != 8.7 || title.Votes != 2000000 ||
		!reflect.DeepEqual(title.Genres, []string{"Action", "Sci-Fi"}) {
		t.Fatalf("título = %+v", title)
	}
	want := []struct {
		person string
		role   string
		order  int
		part   string
	}{
		{"nm0000120", "director", 1000, ""},
		{"nm0000120", "writer", 1001, ""},
		{"nm0000206", "actor", 1, "Neo"},
		{"nm0005251", "actor", 2, "Trinity"},
		{"nm0000100", "actor", 3, "Morpheus"},
		{"nm0000110", "actor", 4, "Agent Smith"},
		{"nm0000206", "producer", 5, ""},
	}
	if len(card.Credits) != len(want) {
		t.Fatalf("créditos = %d; se esperaban %d", len(card.Credits), len(want))
	}
	for i, w := range want {
		got := card.Credits[i]
		if got.Person.ID != w.person || got.Role != w.role || got.Order != w.order || got.Part != w.part {
			t.Errorf("crédito %d de título = %+v; se esperaba %+v", i, got, w)
		}
	}
	if card.Credits[2].Person.Name != "Keanu Reeves" || card.Credits[2].Person.Birth != 1964 ||
		card.Credits[2].Person.CreditCount != 5 {
		t.Errorf("persona del crédito actor = %+v", card.Credits[2].Person)
	}
}

func TestPersonYTitleErrores(t *testing.T) {
	store, env := openFull(t)
	if _, err := store.Person(context.Background(), "nm9"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Person(nm9) = %v; se esperaba ErrNotFound", err)
	}
	if _, err := store.Person(context.Background(), "x1"); !errors.Is(err, ErrBadID) {
		t.Errorf("Person(x1) = %v; se esperaba ErrBadID", err)
	}
	if _, err := store.Title(context.Background(), "tt7777777"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Title(tt7777777) = %v; se esperaba ErrNotFound", err)
	}
	if _, err := store.Title(context.Background(), "nm0000206"); !errors.Is(err, ErrBadID) {
		t.Errorf("Title(nm0000206) = %v; se esperaba ErrBadID", err)
	}

	missing := Open(filepath.Join(t.TempDir(), "no-existe.db"), env.binary)
	if _, err := missing.Info(context.Background()); !errors.Is(err, ErrNoDB) {
		t.Errorf("Info sin fichero = %v; se esperaba ErrNoDB", err)
	}
	if _, err := missing.Person(context.Background(), "nm0000206"); !errors.Is(err, ErrNoDB) {
		t.Errorf("Person sin fichero = %v; se esperaba ErrNoDB", err)
	}
}

func TestSearch(t *testing.T) {
	store, _ := openFull(t)
	got, err := store.Search(context.Background(), "almodo", 10)
	if err != nil {
		t.Fatalf("Search(almodo): %v", err)
	}
	if len(got) != 1 || got[0].ID != "nm0000469" || got[0].Name != "Pedro Almodóvar" {
		t.Fatalf("Search(almodo) = %+v", got)
	}
	got, err = store.Search(context.Background(), "pedro alm", 10)
	if err != nil {
		t.Fatalf("Search(pedro alm): %v", err)
	}
	if len(got) != 1 || got[0].ID != "nm0000469" {
		t.Fatalf("Search(pedro alm) = %+v", got)
	}
	got, err = store.Search(context.Background(), "pedro x", 10)
	if err != nil {
		t.Fatalf("Search(pedro x): %v", err)
	}
	if len(got) != 0 {
		t.Errorf("Search(pedro x) = %+v; se esperaba vacío", got)
	}
	got, err = store.Search(context.Background(), "pedro a", 10)
	if err != nil {
		t.Fatalf("Search(pedro a): %v", err)
	}
	if len(got) != 1 || got[0].ID != "nm0000469" {
		t.Errorf("Search(pedro a) = %+v; se esperaba Pedro Almodóvar", got)
	}

	// Solo palabras cortas: tienen que coincidir enteras («la» no es prefijo).
	got, err = store.Search(context.Background(), "la", 10)
	if err != nil {
		t.Fatalf("Search(la): %v", err)
	}
	if len(got) != 0 {
		t.Errorf("Search(la) = %+v; se esperaba vacío", got)
	}
	// Una palabra corta junto a una larga filtra a los candidatos de la larga.
	got, err = store.Search(context.Background(), "la wach", 10)
	if err != nil {
		t.Fatalf("Search(la wach): %v", err)
	}
	if len(got) != 1 || got[0].ID != "nm0000120" {
		t.Errorf("Search(la wach) = %+v; se esperaba Lana Wachowski", got)
	}

	got, err = store.Search(context.Background(), "   ", 10)
	if err != nil || len(got) != 0 {
		t.Errorf("Search(espacios) = %+v, %v; se esperaba lista vacía sin error", got, err)
	}
}

func TestInyeccionSQL(t *testing.T) {
	store, _ := openFull(t)
	ctx := context.Background()
	for _, q := range []string{
		`' OR '1'='1`,
		`"; DROP TABLE people; --`,
		`pedro' --`,
	} {
		if _, err := store.Search(ctx, q, 10); err != nil {
			t.Errorf("Search(%q): %v", q, err)
		}
	}
	info, err := store.Info(ctx)
	if err != nil {
		t.Fatalf("Info tras Search con inyección: %v", err)
	}
	if info.Titles != 8 || info.People != 6 || info.Credits != 21 {
		t.Errorf("las tablas cambiaron tras Search con inyección: %+v", info)
	}
	if _, err := store.Person(ctx, "nm0000206"); err != nil {
		t.Errorf("Person tras Search con inyección: %v", err)
	}

	badIDs := []string{"tt1; --", "tt0133093' OR '1'='1", "tt1) OR (1=1"}
	for _, id := range badIDs {
		missing, err := store.Missing(ctx, []string{id, "tt7777777"})
		if err != nil {
			t.Errorf("Missing con id %q: %v", id, err)
			continue
		}
		if !reflect.DeepEqual(missing, []string{"tt7777777"}) {
			t.Errorf("Missing con id %q = %v; se esperaba [tt7777777]", id, missing)
		}
		lib, err := store.Export(ctx, []string{id})
		if err != nil {
			t.Errorf("Export con id %q: %v", id, err)
			continue
		}
		if len(lib.People) != 0 || len(lib.Casts) != 0 || len(lib.Credits) != 0 || len(lib.Titles) != 0 {
			t.Errorf("Export con id %q = %+v; se esperaba vacío", id, lib)
		}
	}
	if _, err := store.Title(ctx, "tt1; --"); !errors.Is(err, ErrBadID) {
		t.Errorf("Title(tt1; --) = %v; se esperaba ErrBadID", err)
	}
	if _, err := store.Person(ctx, "nm1' --"); !errors.Is(err, ErrBadID) {
		t.Errorf("Person(nm1' --) = %v; se esperaba ErrBadID", err)
	}
}

func TestInfoExigeLasCincoClaves(t *testing.T) {
	for _, key := range []string{"built_at", "source_at", "titles", "people", "credits"} {
		t.Run(key, func(t *testing.T) {
			store, env := openFull(t)
			runSQLite(t, env.binary, env.db, "DELETE FROM meta WHERE key = '"+key+"'")
			_, err := store.Info(context.Background())
			if err == nil {
				t.Fatalf("Info sin %s debía dar error", key)
			}
			if !strings.Contains(err.Error(), key) {
				t.Errorf("error de Info sin %s = %v; debía nombrar la clave", key, err)
			}
		})
	}
}

func TestColumnaNumericaInvalida(t *testing.T) {
	store, env := openFull(t)
	runSQLite(t, env.binary, env.db, "UPDATE titles SET year = 'no-es-numero' WHERE id = 133093")
	_, err := store.Title(context.Background(), "tt0133093")
	if err == nil {
		t.Fatal("Title con year no numérico debía dar error")
	}
	if !strings.Contains(err.Error(), "year") {
		t.Errorf("error de Title con year no numérico = %v; debía nombrar la columna", err)
	}
	_, err = store.Person(context.Background(), "nm0000206")
	if err == nil {
		t.Fatal("Person con crédito de year no numérico debía dar error")
	}
	if !strings.Contains(err.Error(), "year") {
		t.Errorf("error de Person con year no numérico = %v; debía nombrar la columna", err)
	}
}

func TestMissing(t *testing.T) {
	store, _ := openFull(t)
	got, err := store.Missing(context.Background(), []string{"tt0133093", "tt7777777", "malo", "tt7777777"})
	if err != nil {
		t.Fatalf("Missing: %v", err)
	}
	want := []string{"tt7777777"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Missing = %v; se esperaba %v", got, want)
	}
	got, err = store.Missing(context.Background(), nil)
	if err != nil || len(got) != 0 {
		t.Errorf("Missing(nil) = %v, %v; se esperaba vacío sin error", got, err)
	}
	got, err = store.Missing(context.Background(), []string{"nm0000206", "malo"})
	if err != nil || len(got) != 0 {
		t.Errorf("Missing(solo inválidos) = %v, %v; se esperaba vacío sin error", got, err)
	}
}

func TestSearchOrdersByCreditCount(t *testing.T) {
	binary := sqliteBinary(t)
	tmp := t.TempDir()
	data := fullFixture()
	data.people = append(data.people, []string{"130", "Lana Lauren", "lana lauren", "", "", ""})
	data.words = append(data.words, []string{"lana", "130"}, []string{"lauren", "130"})
	writeFixture(t, filepath.Join(tmp, "src"), data)
	db := filepath.Join(tmp, "cine.db")
	if _, err := Build(t.Context(), BuildOptions{SQLite: binary, DBPath: db, SourceDir: filepath.Join(tmp, "src")}); err != nil {
		t.Fatalf("Build: %v", err)
	}
	got, err := Open(db, binary).Search(t.Context(), "lana", 10)
	if err != nil {
		t.Fatalf("Search(lana): %v", err)
	}
	if len(got) != 2 || got[0].ID != "nm0000120" || got[0].CreditCount != 5 || got[1].ID != "nm0000130" || got[1].CreditCount != 0 {
		t.Errorf("Search(lana) = %+v; se esperaba Lana Wachowski (5) y luego Lana Lauren (0)", got)
	}
	got, err = Open(db, binary).Search(t.Context(), "lana", 0)
	if err != nil {
		t.Fatalf("Search(lana, 0): %v", err)
	}
	if len(got) != 1 || got[0].ID != "nm0000120" {
		t.Errorf("Search(lana, 0) = %+v; el límite 0 se ajusta a 1 y debía dar solo Lana Wachowski", got)
	}
}
