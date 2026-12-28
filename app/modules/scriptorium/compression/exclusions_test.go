package compression_test

import (
	"fmt"
	"reflect"
	"testing"

	"lauds/common/model"
	"lauds/modules/scriptorium/compression"
)

func versionConRutas(id string, rutas ...string) model.MediaVersion {
	v := validVersion(id)
	size := v.SizeBytes
	streams := v.Parts[0].Streams
	v.Parts = make([]model.MediaPart, len(rutas))
	for i, ruta := range rutas {
		v.Parts[i] = model.MediaPart{
			ID:        fmt.Sprintf("%s-p%d", id, i+1),
			Path:      ruta,
			Index:     int64(i),
			SizeBytes: size,
			Streams:   streams,
		}
	}
	return v
}

func TestExclusionsClean(t *testing.T) {
	in := compression.Exclusions{
		Libraries: []string{" lib1 ", "", "lib2", "lib1"},
		Folders:   []string{" /v/PELIS/ ", "", "/v/PELIS", "/v/a/../b", "/v/a/../b/"},
		Names:     []string{" El Padrino ", "", "El Padrino", "CAMION"},
	}
	got, err := in.Clean()
	if err != nil {
		t.Fatalf("Clean: %v", err)
	}
	want := compression.Exclusions{
		Libraries: []string{"lib1", "lib2"},
		Folders:   []string{"/v/PELIS", "/v/b"},
		Names:     []string{"El Padrino", "CAMION"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Clean = %+v, se esperaba %+v", got, want)
	}

	empty, err := (compression.Exclusions{}).Clean()
	if err != nil {
		t.Fatalf("Clean vacío: %v", err)
	}
	if empty.Libraries == nil || empty.Folders == nil || empty.Names == nil {
		t.Fatalf("Clean deja listas nil: %+v", empty)
	}
}

func TestExclusionsCleanErrors(t *testing.T) {
	cases := []struct {
		nombre string
		in     compression.Exclusions
	}{
		{"carpeta relativa", compression.Exclusions{Folders: []string{"PELIS"}}},
		{"carpeta raíz", compression.Exclusions{Folders: []string{"/"}}},
		{"carpeta puntos", compression.Exclusions{Folders: []string{"..."}}},
		{"nombre sin letra ni cifra", compression.Exclusions{Names: []string{"..."}}},
		{"nombre de signos", compression.Exclusions{Names: []string{"!!! ---"}}},
	}
	for _, tc := range cases {
		t.Run(tc.nombre, func(t *testing.T) {
			if _, err := tc.in.Clean(); err == nil {
				t.Fatalf("Clean(%+v) no devolvió error", tc.in)
			}
		})
	}
}

func TestExcludedLibrary(t *testing.T) {
	enLib1 := movie("m1", "Peli A", validVersion("v1"))
	enLib1.LibraryID = "lib1"
	otra := movie("m2", "Peli B", validVersion("v2"))
	otra.LibraryID = "lib2"
	sinPartes := movie("m3", "Peli C", model.MediaVersion{ID: "v3"})
	sinPartes.LibraryID = "lib1"

	got := compression.Analyze(snapshot(enLib1, otra, sinPartes), params(),
		compression.Exclusions{Libraries: []string{"lib1"}})
	if got.Examined != 3 {
		t.Fatalf("Examined = %d, se esperaba 3", got.Examined)
	}
	if got.Discarded["excluded"] != 2 || len(got.Discarded) != 1 {
		t.Fatalf("Discarded = %v, se esperaba sólo excluded=2", got.Discarded)
	}
	if len(got.Candidates) != 1 || got.Candidates[0].ItemID != "m2" || got.Candidates[0].LibraryID != "lib2" {
		t.Fatalf("Candidates = %+v, se esperaba sólo m2 de lib2", got.Candidates)
	}
}

func TestExcludedFolder(t *testing.T) {
	cases := []struct {
		nombre  string
		carpeta string
		ruta    string
		exenta  bool
	}{
		{"contenida", "/v/PELIS", "/v/PELIS/a/b.mkv", true},
		{"con barra final", "/v/PELIS/", "/v/PELIS/a/b.mkv", true},
		{"tramo entero", "/v/PELIS", "/v/PELIS2/b.mkv", false},
		{"distingue mayúsculas", "/v/PELIS", "/v/pelis/a.mkv", false},
	}
	for _, tc := range cases {
		t.Run(tc.nombre, func(t *testing.T) {
			item := movie("m1", "Peli", versionConRutas("v1", tc.ruta))
			got := compression.Analyze(snapshot(item), params(),
				compression.Exclusions{Folders: []string{tc.carpeta}})
			if got.Examined != 1 {
				t.Fatalf("Examined = %d, se esperaba 1", got.Examined)
			}
			if tc.exenta {
				if got.Discarded["excluded"] != 1 || len(got.Discarded) != 1 || len(got.Candidates) != 0 {
					t.Fatalf("se esperaba exenta: Discarded=%v Candidates=%d", got.Discarded, len(got.Candidates))
				}
				return
			}
			if len(got.Candidates) != 1 || len(got.Discarded) != 0 {
				t.Fatalf("no debía estar exenta: Discarded=%v Candidates=%+v", got.Discarded, got.Candidates)
			}
		})
	}

	multi := versionConRutas("vm", "/v/otro/a.mkv", "/v/PELIS/c.mkv")
	got := compression.Analyze(snapshot(movie("mm", "Peli", multi)), params(),
		compression.Exclusions{Folders: []string{"/v/PELIS"}})
	if got.Examined != 1 || got.Discarded["excluded"] != 1 || len(got.Candidates) != 0 {
		t.Fatalf("basta una parte: Examined=%d Discarded=%v Candidates=%d",
			got.Examined, got.Discarded, len(got.Candidates))
	}
}

func TestExcludedName(t *testing.T) {
	t.Run("el padrino en el fichero", func(t *testing.T) {
		item := movie("m1", "Otra película", versionConRutas("v1", "/media/El.Padrino.II.mkv"))
		got := compression.Analyze(snapshot(item), params(),
			compression.Exclusions{Names: []string{"el padrino"}})
		if got.Discarded["excluded"] != 1 || len(got.Candidates) != 0 {
			t.Fatalf("Discarded=%v Candidates=%d", got.Discarded, len(got.Candidates))
		}
	})
	t.Run("cine no casa con Cinema", func(t *testing.T) {
		item := movie("m1", "Cinema Paradiso", validVersion("v1"))
		got := compression.Analyze(snapshot(item), params(),
			compression.Exclusions{Names: []string{"cine"}})
		if len(got.Candidates) != 1 || len(got.Discarded) != 0 {
			t.Fatalf("Discarded=%v Candidates=%+v", got.Discarded, got.Candidates)
		}
	})
	t.Run("CAMION casa con Camión", func(t *testing.T) {
		item := movie("m1", "Camión", validVersion("v1"))
		got := compression.Analyze(snapshot(item), params(),
			compression.Exclusions{Names: []string{"CAMION"}})
		if got.Discarded["excluded"] != 1 || len(got.Candidates) != 0 {
			t.Fatalf("Discarded=%v Candidates=%d", got.Discarded, len(got.Candidates))
		}
	})
	t.Run("palabras seguidas", func(t *testing.T) {
		item := movie("m1", "El Padrino", validVersion("v1"))
		got := compression.Analyze(snapshot(item), params(),
			compression.Exclusions{Names: []string{"padrino el"}})
		if len(got.Candidates) != 1 || len(got.Discarded) != 0 {
			t.Fatalf("Discarded=%v Candidates=%+v", got.Discarded, got.Candidates)
		}
	})
	t.Run("título de la serie excluye episodios", func(t *testing.T) {
		show := model.Item{ID: "show1", Kind: model.KindShow, Title: "Serie Azul"}
		season := model.Item{ID: "season1", Kind: model.KindSeason, ParentID: "show1", Title: "Temporada", Index: i64(1)}
		ep := model.Item{
			ID:        "ep1",
			Kind:      model.KindEpisode,
			ParentID:  "season1",
			Title:     "Piloto",
			Index:     i64(2),
			LibraryID: "lib1",
			Media:     []model.MediaVersion{validVersion("ve")},
		}
		got := compression.Analyze(snapshot(show, season, ep), params(),
			compression.Exclusions{Names: []string{"serie azul"}})
		if got.Examined != 1 || got.Discarded["excluded"] != 1 || len(got.Candidates) != 0 {
			t.Fatalf("Examined=%d Discarded=%v Candidates=%d",
				got.Examined, got.Discarded, len(got.Candidates))
		}
	})
}

func TestExclusionsEmptyListsSameResult(t *testing.T) {
	s := snapshot(movie("m1", "Una película", validVersion("v1")))
	sin := compression.Analyze(s, params(), compression.Exclusions{})
	vacias := compression.Analyze(s, params(), compression.Exclusions{
		Libraries: []string{},
		Folders:   []string{},
		Names:     []string{},
	})
	if !reflect.DeepEqual(sin, vacias) {
		t.Fatalf("listas vacías cambian el resultado: %+v vs %+v", sin, vacias)
	}
	if sin.Examined != 1 || len(sin.Candidates) != 1 {
		t.Fatalf("Examined=%d Candidates=%d", sin.Examined, len(sin.Candidates))
	}
	if _, ok := sin.Discarded["excluded"]; ok {
		t.Fatalf("sin exentos no debe aparecer excluded: %v", sin.Discarded)
	}
}
