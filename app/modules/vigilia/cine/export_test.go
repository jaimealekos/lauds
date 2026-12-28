// Pruebas de Export y de la sustitución de la base con Store abierto.
package cine

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
)

func TestExportBiblioteca(t *testing.T) {
	store, _ := openFull(t)
	lib, err := store.Export(context.Background(), []string{"tt0133093", "tt0234215", "malo", "tt9999999"})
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
	}
	if len(lib.People) != len(wantPeople) {
		t.Fatalf("People = %d; se esperaban %d: %+v", len(lib.People), len(wantPeople), lib.People)
	}
	for i, want := range wantPeople {
		got := lib.People[i]
		if got.ID != want.id || got.Owned != want.owned {
			t.Errorf("People[%d] = %s/%d; se esperaba %s/%d", i, got.ID, got.Owned, want.id, want.owned)
		}
	}
	if lib.People[2].Name != "Lana Wachowski" || lib.People[2].CreditCount != 5 {
		t.Errorf("People[2] = %+v", lib.People[2])
	}

	type castWant struct {
		title  string
		person string
		role   string
		order  int
		part   string
	}
	wantCasts := []castWant{
		{"tt0133093", "nm0000206", "actor", 1, "Neo"},
		{"tt0133093", "nm0005251", "actor", 2, "Trinity"},
		{"tt0133093", "nm0000100", "actor", 3, "Morpheus"},
		{"tt0133093", "nm0000110", "actor", 4, "Agent Smith"},
		{"tt0133093", "nm0000206", "producer", 5, ""},
		{"tt0133093", "nm0000120", "director", 1000, ""},
		{"tt0133093", "nm0000120", "writer", 1001, ""},
		{"tt0234215", "nm0000206", "actor", 1, "Neo"},
		{"tt0234215", "nm0005251", "actor", 2, "Trinity"},
		{"tt0234215", "nm0000120", "director", 1000, ""},
		{"tt0234215", "nm0000120", "writer", 1001, ""},
	}
	if len(lib.Casts) != len(wantCasts) {
		t.Fatalf("Casts = %d; se esperaban %d", len(lib.Casts), len(wantCasts))
	}
	for i, want := range wantCasts {
		got := lib.Casts[i]
		if got.Title != want.title || got.Person != want.person || got.Role != want.role ||
			got.Order != want.order || got.Part != want.part {
			t.Errorf("Casts[%d] = %+v; se esperaba %+v", i, got, want)
		}
	}

	if len(lib.Credits) != 15 {
		t.Fatalf("Credits = %d; se esperaban 15", len(lib.Credits))
	}
	counts := map[string]int{}
	var order []string
	for _, credit := range lib.Credits {
		counts[credit.Person]++
		if len(order) == 0 || order[len(order)-1] != credit.Person {
			order = append(order, credit.Person)
		}
	}
	wantOrder := []string{"nm0000100", "nm0000110", "nm0000120", "nm0000206", "nm0005251"}
	if !reflect.DeepEqual(order, wantOrder) {
		t.Errorf("orden de personas en Credits = %v; se esperaba %v", order, wantOrder)
	}
	wantCounts := map[string]int{
		"nm0000100": 1, "nm0000110": 1, "nm0000120": 5, "nm0000206": 5, "nm0005251": 3,
	}
	if !reflect.DeepEqual(counts, wantCounts) {
		t.Errorf("créditos por persona = %v; se esperaba %v", counts, wantCounts)
	}

	var keanu []LibraryCredit
	for _, credit := range lib.Credits {
		if credit.Person == "nm0000206" {
			keanu = append(keanu, credit)
		}
	}
	wantKeanu := []struct {
		title string
		role  string
	}{
		{"tt0133094", "actor"},
		{"tt0234215", "actor"},
		{"tt0242653", "actor"},
		{"tt0133093", "actor"},
		{"tt0133093", "producer"},
	}
	if len(keanu) != len(wantKeanu) {
		t.Fatalf("créditos de Keanu = %d; se esperaban %d", len(keanu), len(wantKeanu))
	}
	for i, want := range wantKeanu {
		if keanu[i].Title != want.title || keanu[i].Role != want.role {
			t.Errorf("crédito %d de Keanu = %s/%s; se esperaba %s/%s",
				i, keanu[i].Title, keanu[i].Role, want.title, want.role)
		}
	}

	wantTitles := map[string]string{
		"tt0133093": "Matrix",
		"tt0133094": "John Wick",
		"tt0234215": "The Matrix Reloaded",
		"tt0242653": "The Matrix Revolutions",
	}
	if len(lib.Titles) != len(wantTitles) {
		t.Fatalf("Titles = %d; se esperaban %d: %v", len(lib.Titles), len(wantTitles), lib.Titles)
	}
	for id, name := range wantTitles {
		title, ok := lib.Titles[id]
		if !ok {
			t.Errorf("falta el título %s en Titles", id)
			continue
		}
		if title.ID != id || title.Name != name {
			t.Errorf("Titles[%s] = %+v; se esperaba %q", id, title, name)
		}
	}
	for i, credit := range lib.Credits {
		if _, ok := lib.Titles[credit.Title]; !ok {
			t.Errorf("el crédito %d lleva el título %s, que no está en Titles", i, credit.Title)
		}
	}

	empty, err := store.Export(context.Background(), []string{"malo"})
	if err != nil {
		t.Fatalf("Export sin ids válidos: %v", err)
	}
	if len(empty.People) != 0 || len(empty.Casts) != 0 || len(empty.Credits) != 0 || len(empty.Titles) != 0 {
		t.Errorf("Export sin ids válidos = %+v; se esperaba vacío", empty)
	}
}

func TestExportYMissingConMuchosIDs(t *testing.T) {
	store, _ := openFull(t)
	ids := make([]string, 0, 20000)
	for i := 0; i < 20000; i++ {
		ids = append(ids, formatID("tt", int64(5000000+i)))
	}
	ids[0] = "tt0133093"
	ctx := context.Background()

	missing, err := store.Missing(ctx, ids)
	if err != nil {
		t.Fatalf("Missing con 20.000 ids: %v", err)
	}
	if len(missing) != 19999 {
		t.Fatalf("Missing con 20.000 ids = %d resultados; se esperaban 19999", len(missing))
	}
	if missing[0] != "tt5000001" || missing[len(missing)-1] != "tt5019999" {
		t.Errorf("Missing con 20.000 ids = %q...%q; se esperaba tt5000001...tt5019999",
			missing[0], missing[len(missing)-1])
	}

	lib, err := store.Export(ctx, ids)
	if err != nil {
		t.Fatalf("Export con 20.000 ids: %v", err)
	}
	single, err := store.Export(ctx, []string{"tt0133093"})
	if err != nil {
		t.Fatalf("Export con un id: %v", err)
	}
	if !reflect.DeepEqual(lib, single) {
		t.Errorf("Export con 20.000 ids no coincide con Export del único id existente")
	}
}

func TestStoreVeBuildNueva(t *testing.T) {
	store, env := openFull(t)
	if _, err := store.Info(context.Background()); err != nil {
		t.Fatalf("Info inicial: %v", err)
	}

	halfSource := filepath.Join(t.TempDir(), "half")
	writeFixture(t, halfSource, halfFixture())
	if _, err := Build(context.Background(), BuildOptions{
		SQLite:    env.binary,
		DBPath:    env.db,
		SourceDir: halfSource,
		MinRatio:  0.4,
	}); err != nil {
		t.Fatalf("Build de sustitución: %v", err)
	}

	info, err := store.Info(context.Background())
	if err != nil {
		t.Fatalf("Info con Store abierto: %v", err)
	}
	if info.Titles != 4 || info.People != 6 || info.Credits != 12 {
		t.Errorf("Info tras sustituir = %+v; se esperaba 4/6/12", info)
	}
	if _, err := store.Title(context.Background(), "tt0234215"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Title eliminado = %v; se esperaba ErrNotFound", err)
	}
	if _, err := store.Title(context.Background(), "tt0133093"); err != nil {
		t.Errorf("Title presente tras sustituir: %v", err)
	}
}
