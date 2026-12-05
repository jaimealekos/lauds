package exportar

import (
	"slices"
	"testing"
)

// TestNombreSeguroCasos cubre los casos que el JavaScript trata sin decirlo:
// reservados con y sin extensión, espacios de JavaScript que no lo son de Go,
// controles y saltos de línea.
func TestNombreSeguroCasos(t *testing.T) {
	casos := map[string]string{
		`AC/DC: "Back" <In> Black?`: "AC_DC_ _Back_ _In_ Black_",
		"CON.flac":                  "_CON.flac",
		"con.":                      "_con",
		"lpt1 .txt":                 "lpt1 .txt",
		"a . . b":                   "a . . b",
		"a\u00A0\u00A0.":            "a",
		".\u0085x\u0085":            "\u0085x\u0085",
		"a\u200B\u200Bb":            "a\u200B\u200Bb",
		"a\u3000\u2028b":            "a b",
		"a\r\n b":                   "a__ b",
	}
	for texto, esperado := range casos {
		if obtenido := NombreSeguro(texto); obtenido != esperado {
			t.Errorf("NombreSeguro(%q) = %q, se esperaba %q", texto, obtenido, esperado)
		}
	}
	if obtenido := NombreSeguro(""); obtenido != "_" {
		t.Errorf("NombreSeguro(\"\") = %q, se esperaba \"_\"", obtenido)
	}
}

// TestExtensionDeCasos cubre la clase de la extensión: la K y la s que Go
// plegaría de más, la extensión al principio del nombre y las rutas sin ella.
func TestExtensionDeCasos(t *testing.T) {
	casos := map[string]string{
		"/m/01.\u212A":    "",
		"/m/01.\u017F":    "",
		"/m/01.Mp3":       ".mp3",
		"/m/01.flac/":     "",
		`C:/m\a.b\01.OGG`: ".ogg",
		".":               "",
	}
	for ruta, esperado := range casos {
		if obtenido := extensionDe(ruta); obtenido != esperado {
			t.Errorf("extensionDe(%q) = %q, se esperaba %q", ruta, obtenido, esperado)
		}
	}
}

// TestNombresDePistasCasos comprueba que sin pistas nunca sale nil, que el
// número lleva ceros a la anchura del total y que el intérprete real manda
// sobre el artista.
func TestNombresDePistasCasos(t *testing.T) {
	for _, pistas := range [][]Pista{nil, {}} {
		obtenido := NombresDePistas(pistas)
		if obtenido == nil {
			t.Fatal("NombresDePistas devolvió nil")
		}
		if len(obtenido) != 0 {
			t.Errorf("NombresDePistas(%v) = %v, se esperaba vacío", pistas, obtenido)
		}
	}

	obtenido := NombresDePistas([]Pista{
		{Titulo: "T", Artista: "A", Interprete: "O", Fichero: "/m/x.FLAC", Parte: "/library/parts/1/2/file.mp3"},
		{Titulo: " .T. ", Parte: "/library/parts/1/2/file.m4a"},
	})
	esperado := []string{"01 - O - T.flac", "02 - T.m4a"}
	if !slices.Equal(obtenido, esperado) {
		t.Errorf("NombresDePistas = %q, se esperaba %q", obtenido, esperado)
	}
}

// TestListaM3u8Casos recorre las duraciones que redondean, el texto sin
// nombre y los saltos de línea del título.
func TestListaM3u8Casos(t *testing.T) {
	casos := []struct {
		pistas  []Pista
		nombres []string
		salida  string
	}{
		{
			[]Pista{{Titulo: "T", Artista: "A", Interprete: "O", Duracion: -1500}},
			[]string{"n"},
			"#EXTM3U\n#EXTINF:-1,O - T\nn\n",
		},
		{
			[]Pista{{Titulo: "T", Artista: "A", Duracion: 1000}},
			nil,
			"#EXTM3U\n#EXTINF:1,A - T\n\n",
		},
		{
			[]Pista{{Titulo: "T", Duracion: -400}, {Artista: "A", Duracion: 499}, {Duracion: 500}},
			[]string{"1", "2", "3"},
			"#EXTM3U\n#EXTINF:0,T\n1\n#EXTINF:0,A\n2\n#EXTINF:1,Pista\n3\n",
		},
		{
			[]Pista{{Titulo: "a\rb\nc", Artista: "A", Duracion: 1}},
			[]string{"x"},
			"#EXTM3U\n#EXTINF:0,A - a b c\nx\n",
		},
	}
	for _, caso := range casos {
		if obtenido := ListaM3u8(caso.pistas, caso.nombres); obtenido != caso.salida {
			t.Errorf("ListaM3u8(%+v, %q) = %q, se esperaba %q", caso.pistas, caso.nombres, obtenido, caso.salida)
		}
	}
}
