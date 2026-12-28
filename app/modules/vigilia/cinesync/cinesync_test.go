package cinesync

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"reflect"
	"testing"
	"time"

	"lauds/common/syncpack"
	"lauds/modules/vigilia/cine"
)

type testChunk struct {
	Family  string   `json:"family"`
	Library string   `json:"library"`
	Bucket  int      `json:"bucket"`
	Cols    []string `json:"cols"`
	Rows    [][]any  `json:"rows"`
}

func decodeChunk(t *testing.T, ext *syncpack.Extension, ref syncpack.ChunkRef) testChunk {
	t.Helper()
	compressed, ok := ext.Chunks[ref.Hash]
	if !ok {
		t.Fatalf("el paquete %s no está en la extensión", ref.Hash)
	}
	reader, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		t.Fatalf("gzip de %s: %v", ref.Hash, err)
	}
	defer reader.Close()
	plain, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("descomprimir %s: %v", ref.Hash, err)
	}
	dec := json.NewDecoder(bytes.NewReader(plain))
	dec.UseNumber()
	var chunk testChunk
	if err := dec.Decode(&chunk); err != nil {
		t.Fatalf("paquete %s no JSON: %v", ref.Hash, err)
	}
	if len(chunk.Rows) != ref.Rows {
		t.Errorf("%s: filas = %d, referencia dice %d", chunk.Family, len(chunk.Rows), ref.Rows)
	}
	return chunk
}

func sampleLibrary() (*cine.Library, *cine.Info) {
	lib := &cine.Library{
		People: []cine.LibraryPerson{
			{
				PersonBrief: cine.PersonBrief{
					ID: "nm1", Name: "Persona Uno", Birth: 1970, Death: 2020,
					Professions: []string{"director", "writer"}, CreditCount: 30,
					Photo: "tmdb-uno",
				},
				Owned: 5,
			},
			{
				PersonBrief: cine.PersonBrief{
					ID: "nm2", Name: "Persona Dos", CreditCount: 20,
				},
				Owned: 1,
			},
			{
				PersonBrief: cine.PersonBrief{
					ID: "nm3", Name: "Persona Tres", Birth: 1980,
					Professions: []string{"actor"}, CreditCount: 10,
				},
				Owned: 2,
			},
		},
		Casts: []cine.Cast{
			{Title: "ttB", Person: "nm2", Role: "actor", Order: 2, Part: "Papel B2"},
			{Title: "ttA", Person: "nm1", Role: "director", Order: 0},
			{Title: "ttB", Person: "nm1", Role: "actor", Order: 1, Part: "Papel B1"},
			{Title: "ttA", Person: "nm3", Role: "actor", Order: 1, Part: "Papel A1"},
		},
		Credits: []cine.LibraryCredit{
			{Person: "nm1", Title: "ttB", Role: "actor", Order: 2, Part: "Papel B2"},
			{Person: "nm2", Title: "ttA", Role: "director", Order: 0},
			{Person: "nm1", Title: "ttA", Role: "writer", Order: 1, Part: "Guion"},
			{Person: "nm3", Title: "ttA", Role: "actor", Order: 1, Part: "Papel A1"},
			{Person: "nm2", Title: "ttB", Role: "actor", Order: 1, Part: "Papel B1"},
		},
		FullCasts: []cine.FullCast{
			{
				Cast:  cine.Cast{Title: "ttB", Person: "tm2", Role: "actor", Order: 2, Part: "Extra", Extra: true},
				Name:  "Persona Extra",
				Photo: "tmdb-extra",
			},
			{
				Cast:  cine.Cast{Title: "ttA", Person: "nm1", Role: "visual_effects", Order: 10000, Part: "Jefa"},
				Name:  "Persona Uno",
				Photo: "tmdb-uno",
			},
		},
		Titles: map[string]*cine.Title{
			"ttA": {
				ID: "ttA", Type: "movie", Name: "Película A", Original: "Movie A",
				Year: 1999, Runtime: 120, Genres: []string{"Drama"}, Rating: 8.5, Votes: 1000,
			},
			"ttB": {
				ID: "ttB", Type: "tvSeries", Name: "Serie B",
				Year: 2005, Runtime: 45, Rating: 7.25, Votes: 250,
			},
		},
	}
	info := &cine.Info{
		BuiltAt:  time.Date(2026, 12, 20, 9, 30, 0, 0, time.UTC),
		SourceAt: time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC),
		Titles:   7,
		People:   42,
		Credits:  99,
	}
	return lib, info
}

func TestBuildFamiliesAndManifest(t *testing.T) {
	lib, info := sampleLibrary()
	ext, err := Build(lib, info, 2)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	doc, ok := ext.Doc.(*manifestCine)
	if !ok {
		t.Fatalf("Doc = %T, se esperaba *manifestCine", ext.Doc)
	}
	if doc.BuiltAt != "2026-12-20T09:30:00Z" || doc.SourceAt != "2026-12-15T00:00:00Z" {
		t.Errorf("built_at/source_at = %q/%q", doc.BuiltAt, doc.SourceAt)
	}
	if doc.Titles != 7 || doc.PeopleTotal != 42 {
		t.Errorf("titles/people_total = %d/%d", doc.Titles, doc.PeopleTotal)
	}
	if len(doc.People) != 2 || len(doc.Casts) != 2 || len(doc.Credits) != 3 || len(doc.FullCasts) != 1 {
		t.Fatalf("paquetes people/casts/credits/fullcasts = %d/%d/%d/%d",
			len(doc.People), len(doc.Casts), len(doc.Credits), len(doc.FullCasts))
	}
	if len(ext.Hashes) != len(ext.Chunks) {
		t.Errorf("hashes = %d, paquetes = %d", len(ext.Hashes), len(ext.Chunks))
	}

	peopleSeen := map[string]bool{}
	for bucket, ref := range doc.People {
		chunk := decodeChunk(t, ext, ref)
		if chunk.Family != "people" || chunk.Library != "" || chunk.Bucket != bucket {
			t.Errorf("people cubo %d: cuerpo %q/%q/%d", bucket, chunk.Family, chunk.Library, chunk.Bucket)
		}
		if !reflect.DeepEqual(chunk.Cols, peopleColumns) {
			t.Errorf("columnas people = %v", chunk.Cols)
		}
		for _, row := range chunk.Rows {
			id := row[0].(string)
			peopleSeen[id] = true
			if id == "nm1" {
				if row[1] != "Persona Uno" || row[7] != "tmdb-uno" {
					t.Errorf("fila nm1 inesperada: %v", row)
				}
			}
		}
	}
	if len(peopleSeen) != 3 {
		t.Errorf("personas = %d, se esperaban 3", len(peopleSeen))
	}

	castsSeen := 0
	for bucket, ref := range doc.Casts {
		chunk := decodeChunk(t, ext, ref)
		if chunk.Family != "casts" || chunk.Library != "" || chunk.Bucket != bucket {
			t.Errorf("casts cubo %d: cuerpo %q/%q/%d", bucket, chunk.Family, chunk.Library, chunk.Bucket)
		}
		if !reflect.DeepEqual(chunk.Cols, castsColumns) {
			t.Errorf("columnas casts = %v", chunk.Cols)
		}
		for _, row := range chunk.Rows {
			if row[5] != false {
				t.Errorf("extra de casts = %v, se esperaba false", row[5])
			}
			castsSeen++
		}
	}
	if castsSeen != 4 {
		t.Errorf("casts = %d, se esperaban 4", castsSeen)
	}

	creditsSeen := 0
	for bucket, ref := range doc.Credits {
		chunk := decodeChunk(t, ext, ref)
		if chunk.Family != "credits" || chunk.Library != "" || chunk.Bucket != bucket {
			t.Errorf("credits cubo %d: cuerpo %q/%q/%d", bucket, chunk.Family, chunk.Library, chunk.Bucket)
		}
		if !reflect.DeepEqual(chunk.Cols, creditsColumns) {
			t.Errorf("columnas credits = %v", chunk.Cols)
		}
		for _, row := range chunk.Rows {
			if row[0] == "nm1" && row[1] == "ttA" {
				if row[5] != "movie" || row[6] != "Película A" || row[9] != json.Number("120") {
					t.Errorf("crédito nm1/ttA inesperado: %v", row)
				}
			}
			creditsSeen++
		}
	}
	if creditsSeen != 5 {
		t.Errorf("créditos = %d, se esperaban 5", creditsSeen)
	}
}

func TestBuildEmptyFamiliesHaveOnePackage(t *testing.T) {
	info := &cine.Info{
		BuiltAt:  time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
		SourceAt: time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC),
	}
	ext, err := Build(&cine.Library{}, info, 2)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	doc := ext.Doc.(*manifestCine)
	families := map[string][]syncpack.ChunkRef{
		"people":    doc.People,
		"casts":     doc.Casts,
		"credits":   doc.Credits,
		"fullcasts": doc.FullCasts,
	}
	for family, refs := range families {
		if len(refs) != 1 {
			t.Errorf("%s: paquetes = %d, se esperaba 1 aunque esté vacío", family, len(refs))
			continue
		}
		chunk := decodeChunk(t, ext, refs[0])
		if chunk.Family != family || chunk.Library != "" || chunk.Bucket != 0 {
			t.Errorf("%s vacío: cuerpo %q/%q/%d", family, chunk.Family, chunk.Library, chunk.Bucket)
		}
		if len(chunk.Rows) != 0 || refs[0].Rows != 0 {
			t.Errorf("%s vacío: filas = %d", family, len(chunk.Rows))
		}
	}
}

func TestBuildFullCastsColumnsAndChange(t *testing.T) {
	lib, info := sampleLibrary()
	first, err := Build(lib, info, 1)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	doc := first.Doc.(*manifestCine)
	if len(doc.FullCasts) != 2 {
		t.Fatalf("fullcasts = %d paquetes, se esperaban 2", len(doc.FullCasts))
	}
	wantCols := []string{"title", "person", "name", "photo", "role", "order", "part", "extra"}
	seen := 0
	for bucket, ref := range doc.FullCasts {
		chunk := decodeChunk(t, first, ref)
		if chunk.Family != "fullcasts" || chunk.Library != "" || chunk.Bucket != bucket {
			t.Errorf("fullcasts cubo %d: cuerpo %q/%q/%d", bucket, chunk.Family, chunk.Library, chunk.Bucket)
		}
		if !reflect.DeepEqual(chunk.Cols, wantCols) {
			t.Errorf("columnas fullcasts = %v", chunk.Cols)
		}
		for _, row := range chunk.Rows {
			switch row[0] {
			case "ttA":
				if row[1] != "nm1" || row[2] != "Persona Uno" || row[7] != false {
					t.Errorf("fila ttA inesperada: %v", row)
				}
			case "ttB":
				if row[1] != "tm2" || row[2] != "Persona Extra" || row[7] != true {
					t.Errorf("fila ttB inesperada: %v", row)
				}
			}
			seen++
		}
	}
	if seen != 2 {
		t.Errorf("filas fullcasts = %d, se esperaban 2", seen)
	}

	lib.FullCasts[0].Name = "Persona Extra Cambiada"
	second, err := Build(lib, info, 1)
	if err != nil {
		t.Fatalf("Build tras cambio: %v", err)
	}
	doc2 := second.Doc.(*manifestCine)
	if reflect.DeepEqual(doc.FullCasts, doc2.FullCasts) {
		t.Error("cambiar fullcasts no cambió sus paquetes")
	}
	if !reflect.DeepEqual(doc.People, doc2.People) ||
		!reflect.DeepEqual(doc.Casts, doc2.Casts) ||
		!reflect.DeepEqual(doc.Credits, doc2.Credits) {
		t.Error("cambiar fullcasts no debía cambiar las otras familias")
	}
}

func TestBuildNilIsEmptyExtension(t *testing.T) {
	ext, err := Build(nil, nil, 2)
	if err != nil {
		t.Fatalf("Build nil: %v", err)
	}
	if ext.Doc != nil || len(ext.Hashes) != 0 || len(ext.Chunks) != 0 {
		t.Errorf("extensión nula inesperada: %+v", ext)
	}
}
