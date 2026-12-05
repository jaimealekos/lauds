package modelo

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestPistaDeAnioDeRuta(t *testing.T) {
	entrada := `{"ratingKey":"1","Media":[{"Part":[{"file":"/m/A - 2027 - B/01.flac"}]}]}`
	var md Metadatos
	if err := json.Unmarshal([]byte(entrada), &md); err != nil {
		t.Fatalf("json.Unmarshal devolvió error: %v", err)
	}
	if obtenido := PistaDe(md, 2026).Anio; obtenido != 2027 {
		t.Errorf("Anio con anioActual 2026 = %d, se esperaba 2027", obtenido)
	}
	if obtenido := PistaDe(md, 2025).Anio; obtenido != 0 {
		t.Errorf("Anio con anioActual 2025 = %d, se esperaba 0", obtenido)
	}
}

func TestPistaDeNotaCero(t *testing.T) {
	var md Metadatos
	if err := json.Unmarshal([]byte(`{"ratingKey":"1","userRating":-0}`), &md); err != nil {
		t.Fatalf("json.Unmarshal devolvió error: %v", err)
	}
	datos, err := json.Marshal(PistaDe(md, 2026))
	if err != nil {
		t.Fatalf("json.Marshal devolvió error: %v", err)
	}
	if !strings.Contains(string(datos), `"r":0`) {
		t.Errorf("JSON sin \"r\":0: %s", datos)
	}
	if strings.Contains(string(datos), "-0") {
		t.Errorf("JSON contiene -0: %s", datos)
	}
}

func TestPistaDeNumeroDisco(t *testing.T) {
	var uno Metadatos
	if err := json.Unmarshal([]byte(`{"parentIndex":1}`), &uno); err != nil {
		t.Fatalf("json.Unmarshal devolvió error: %v", err)
	}
	datos, _ := json.Marshal(PistaDe(uno, 2026))
	if strings.Contains(string(datos), `"dn"`) {
		t.Errorf("parentIndex 1 no debe dar dn: %s", datos)
	}

	var tres Metadatos
	if err := json.Unmarshal([]byte(`{"parentIndex":"3"}`), &tres); err != nil {
		t.Fatalf("json.Unmarshal devolvió error: %v", err)
	}
	datos, _ = json.Marshal(PistaDe(tres, 2026))
	if !strings.Contains(string(datos), `"dn":3`) {
		t.Errorf("parentIndex \"3\" debe dar dn 3: %s", datos)
	}
}

func TestReducidasVacias(t *testing.T) {
	casos := []struct {
		nombre   string
		datos    []byte
		esperado string
	}{
		{
			"PistaDe",
			mustJSON(t, PistaDe(Metadatos{}, 2026)),
			`{"k":0,"t":"","a":"","ak":0,"b":"","bk":0,"n":0,"d":0,"y":0,"ad":0,"th":"","f":"","z":0,"c":"","p":""}`,
		},
		{
			"AlbumDe",
			mustJSON(t, AlbumDe(Metadatos{})),
			`{"k":0,"t":"","a":"","ak":0,"y":0,"d":0,"th":"","ad":0,"g":[],"st":""}`,
		},
		{
			"PlaylistDe",
			mustJSON(t, PlaylistDe(Metadatos{})),
			`{"key":0,"title":"","smart":false,"leafCount":0,"duration":0,"thumb":"","summary":"","updatedAt":0,"addedAt":0}`,
		},
		{
			"ColeccionDe",
			mustJSON(t, ColeccionDe(Metadatos{})),
			`{"key":0,"title":"","smart":false,"subtype":"","leafCount":0,"thumb":"","summary":"","minYear":0,"maxYear":0,"updatedAt":0,"addedAt":0}`,
		},
	}
	for _, caso := range casos {
		if string(caso.datos) != caso.esperado {
			t.Errorf("%s = %s, se esperaba %s", caso.nombre, caso.datos, caso.esperado)
		}
	}
}

// mustJSON codifica v o falla la prueba; evita repetir el manejo del error en la
// tabla.
func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	datos, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("json.Marshal devolvió error: %v", err)
	}
	return datos
}

func TestPistaJSONIdaYVuelta(t *testing.T) {
	nota := 7.5
	original := Pista{Clave: 1, Titulo: "Tema", Nota: &nota, NumeroDisco: 2, NotaEn: 5}
	datos, err := json.Marshal(original)
	if err != nil {
		t.Fatalf("json.Marshal devolvió error: %v", err)
	}
	var vuelta Pista
	if err := json.Unmarshal(datos, &vuelta); err != nil {
		t.Fatalf("json.Unmarshal devolvió error: %v", err)
	}
	if !reflect.DeepEqual(original, vuelta) {
		t.Errorf("ida y vuelta = %+v, se esperaba %+v", vuelta, original)
	}

	sinNota := Pista{Clave: 1, Titulo: "Tema", NumeroDisco: 2, NotaEn: 5}
	datos, err = json.Marshal(sinNota)
	if err != nil {
		t.Fatalf("json.Marshal devolvió error: %v", err)
	}
	if strings.Contains(string(datos), `"r"`) {
		t.Errorf("JSON sin Nota no debe contener \"r\": %s", datos)
	}
	var vueltaSinNota Pista
	if err := json.Unmarshal(datos, &vueltaSinNota); err != nil {
		t.Fatalf("json.Unmarshal devolvió error: %v", err)
	}
	if !reflect.DeepEqual(sinNota, vueltaSinNota) {
		t.Errorf("ida y vuelta sin nota = %+v, se esperaba %+v", vueltaSinNota, sinNota)
	}
}

// TestPistaDeNoRellenaAp: el apunte no sale de PistaDe; lo pone el índice. Con
// omitempty, una pista sin apunte no cambia su JSON.
func TestPistaDeNoRellenaAp(t *testing.T) {
	datos := mustJSON(t, PistaDe(Metadatos{Summary: "apunte"}, 2026))
	if strings.Contains(string(datos), `"ap"`) {
		t.Errorf("PistaDe no debe rellenar ap: %s", datos)
	}
}

// TestPistaApJSON: el apunte sale con la clave `ap` y el vacío se omite.
func TestPistaApJSON(t *testing.T) {
	conAp := mustJSON(t, Pista{Clave: 1, Ap: "nota"})
	if !strings.Contains(string(conAp), `"ap":"nota"`) {
		t.Errorf("JSON sin ap: %s", conAp)
	}
	sinAp := mustJSON(t, Pista{Clave: 1})
	if strings.Contains(string(sinAp), `"ap"`) {
		t.Errorf("JSON con ap vacío: %s", sinAp)
	}
}

// Un disco sin portada propia llega de Plex con la imagen de su artista
// (Kompakt Total 26 con la de un disco de Boys Rapper's, 23-10): no es suya.
func TestCaratulaPropiaDescartaLaDelArtista(t *testing.T) {
	casos := []struct {
		thumb   string
		artista int64
		quiero  string
	}{
		{"/library/metadata/140655/thumb/1764678388", 140655, ""},
		{"/library/metadata/143572/thumb/1", 140655, "/library/metadata/143572/thumb/1"},
		{"/library/metadata/1406550/thumb/1", 140655, "/library/metadata/1406550/thumb/1"},
		{"/library/metadata/5/thumb/1", 0, "/library/metadata/5/thumb/1"},
		{"", 140655, ""},
	}
	for _, c := range casos {
		if got := CaratulaPropia(c.thumb, c.artista); got != c.quiero {
			t.Errorf("CaratulaPropia(%q, %d) = %q, quiero %q", c.thumb, c.artista, got, c.quiero)
		}
	}
}
