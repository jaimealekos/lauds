// Pruebas de las conversiones comunes.
package plexreader

import (
	"reflect"
	"testing"

	"lauds/common/model"
)

func TestAppendUniqueConservaPrimero(t *testing.T) {
	list := []string{}
	list = appendUnique(list, "Drama")
	list = appendUnique(list, "Accion")
	list = appendUnique(list, "Drama")
	want := []string{"Drama", "Accion"}
	if !reflect.DeepEqual(list, want) {
		t.Fatalf("lista = %v; se esperaba %v", list, want)
	}
}

func TestParseExtraData(t *testing.T) {
	values, ok := parseExtraData(`{"ma:bitDepth":"10","n":1,"obj":{"a":1},"url":"no"}`)
	if !ok {
		t.Fatal("parseExtraData debía ser válido")
	}
	want := map[string]string{"ma:bitDepth": "10", "n": "1", "obj": `{"a":1}`}
	if !reflect.DeepEqual(values, want) {
		t.Fatalf("valores = %v; se esperaba %v", values, want)
	}
}

func TestAddExtraDataInvalido(t *testing.T) {
	var report model.Report
	details := map[string]string{}
	addExtraData(details, "{roto", "elemento 7", &report)
	if details["extra_data"] != "{roto" {
		t.Fatalf("extra_data = %q", details["extra_data"])
	}
	if len(report.Warnings) != 1 {
		t.Fatalf("avisos = %d; se esperaba 1", len(report.Warnings))
	}
}

func TestExternalIDsFromGuid(t *testing.T) {
	cases := []struct {
		guid string
		want map[string]string
	}{
		{"plex://movie/abc", map[string]string{"plex": "plex://movie/abc"}},
		{"com.plexapp.agents.imdb://tt9?lang=es", map[string]string{"imdb": "tt9"}},
		{"com.plexapp.agents.themoviedb://12?x=1", map[string]string{"tmdb": "12"}},
		{"com.plexapp.agents.thetvdb://34/5?x=1", map[string]string{}},
		{"raro://x", map[string]string{}},
	}
	for _, tc := range cases {
		got := map[string]string{}
		externalIDsFromGuid(tc.guid, got)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%q -> %v; se esperaba %v", tc.guid, got, tc.want)
		}
	}
}
