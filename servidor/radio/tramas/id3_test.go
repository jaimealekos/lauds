package tramas

import (
	"strings"
	"testing"
)

// id3Syncsafe arma el entero syncsafe de 4 bytes.
func id3Syncsafe(n int) []byte {
	return []byte{byte(n >> 21 & 0x7F), byte(n >> 14 & 0x7F), byte(n >> 7 & 0x7F), byte(n & 0x7F)}
}

// id3Normal arma el entero normal de 4 bytes.
func id3Normal(n int) []byte {
	return []byte{byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n)}
}

// id3Marco arma un marco completo (id + tamaño + flags + cuerpo) para la
// versión indicada.
func id3Marco(version int, id string, cuerpo []byte) []byte {
	m := []byte(id)
	if version >= id3Version24 {
		m = append(m, id3Syncsafe(len(cuerpo))...)
	} else {
		m = append(m, id3Normal(len(cuerpo))...)
	}
	m = append(m, 0, 0) // flags del marco
	return append(m, cuerpo...)
}

// id3Etiqueta arma una etiqueta ID3v2 con la versión, los flags y el cuerpo
// indicados; el tamaño de cabecera va en syncsafe.
func id3Etiqueta(version int, flags byte, cuerpo []byte) []byte {
	e := []byte{'I', 'D', '3', byte(version), 0, flags}
	e = append(e, id3Syncsafe(len(cuerpo))...)
	return append(e, cuerpo...)
}

func TestTituloID3Latin1(t *testing.T) {
	// «Canción» con la ó en ISO-8859-1 (0xF3).
	cuerpo := []byte{0x00, 'C', 'a', 'n', 'c', 'i', 0xF3, 'n'}
	e := id3Etiqueta(id3Version23, 0, id3Marco(id3Version23, "TIT2", cuerpo))
	if got := TituloID3(e); got != "Canción" {
		t.Fatalf("TituloID3() = %q, se esperaba %q", got, "Canción")
	}
}

func TestTituloID3TituloYInterprete(t *testing.T) {
	cuerpo := id3Marco(id3Version23, "TIT2", []byte{0x00, 'S', 'o', 'n', 'g'})
	cuerpo = append(cuerpo, id3Marco(id3Version23, "TPE1", []byte{0x00, 'A', 'r', 't', 'i', 's', 't'})...)
	e := id3Etiqueta(id3Version23, 0, cuerpo)
	if got := TituloID3(e); got != "Artist - Song" {
		t.Fatalf("TituloID3() = %q, se esperaba %q", got, "Artist - Song")
	}
}

func TestTituloID3SoloTitulo(t *testing.T) {
	cuerpo := id3Marco(id3Version23, "TIT2", []byte{0x00, 'S', 'o', 'l', 'o'})
	e := id3Etiqueta(id3Version23, 0, cuerpo)
	if got := TituloID3(e); got != "Solo" {
		t.Fatalf("TituloID3() = %q, se esperaba %q", got, "Solo")
	}
}

func TestTituloID3UTF16ConBOM(t *testing.T) {
	// «Song» en UTF-16 little-endian con BOM.
	cuerpo := []byte{0x01, 0xFF, 0xFE, 'S', 0, 'o', 0, 'n', 0, 'g', 0}
	e := id3Etiqueta(id3Version23, 0, id3Marco(id3Version23, "TIT2", cuerpo))
	if got := TituloID3(e); got != "Song" {
		t.Fatalf("TituloID3() = %q, se esperaba %q", got, "Song")
	}
}

func TestTituloID3UTF16BE(t *testing.T) {
	// «Song» en UTF-16 big-endian con BOM.
	cuerpo := []byte{0x01, 0xFE, 0xFF, 0, 'S', 0, 'o', 0, 'n', 0, 'g'}
	e := id3Etiqueta(id3Version23, 0, id3Marco(id3Version23, "TIT2", cuerpo))
	if got := TituloID3(e); got != "Song" {
		t.Fatalf("TituloID3() = %q, se esperaba %q", got, "Song")
	}
}

func TestTituloID3V24SyncsafeGrande(t *testing.T) {
	titulo := strings.Repeat("A", 200) // marco de 201 bytes: > 127
	cuerpo := id3Marco(id3Version24, "TIT2", append([]byte{0x03}, []byte(titulo)...))
	e := id3Etiqueta(id3Version24, 0, cuerpo)
	if got := TituloID3(e); got != titulo {
		t.Fatalf("TituloID3() con %d Aes dio %d caracteres", len(titulo), len(got))
	}
}

func TestTituloID3SinTitulo(t *testing.T) {
	cuerpo := id3Marco(id3Version23, "TPE1", []byte{0x00, 'A', 'r', 't', 'i', 's', 't'})
	e := id3Etiqueta(id3Version23, 0, cuerpo)
	if got := TituloID3(e); got != "" {
		t.Fatalf("TituloID3() = %q, se esperaba \"\"", got)
	}
}

func TestTituloID3NoEsID3(t *testing.T) {
	if got := TituloID3([]byte("no es una etiqueta")); got != "" {
		t.Fatalf("TituloID3() = %q, se esperaba \"\"", got)
	}
}

func TestTituloID3Version2NoSoportada(t *testing.T) {
	e := id3Etiqueta(2, 0, id3Marco(2, "TIT2", []byte{0x00, 'S', 'o', 'n', 'g'}))
	if got := TituloID3(e); got != "" {
		t.Fatalf("TituloID3() con versión 2 = %q, se esperaba \"\"", got)
	}
}

func TestTituloID3TruncadaNoPanico(t *testing.T) {
	titulo := strings.Repeat("A", 200)
	completa := id3Etiqueta(id3Version24, 0, id3Marco(id3Version24, "TIT2", append([]byte{0x03}, []byte(titulo)...)))
	mitad := completa[:len(completa)/2]

	got := TituloID3(mitad)
	if got == "" || len(got) >= len(titulo) {
		t.Fatalf("TituloID3() truncada = %q (longitud %d), se esperaba un título parcial", got, len(got))
	}
}

func TestTituloID3CabeceraExtendidaV23(t *testing.T) {
	// Cabecera extendida v2.3: tamaño normal 6 + 6 bytes.
	ext := append(id3Normal(6), make([]byte, 6)...)
	cuerpo := append(ext, id3Marco(id3Version23, "TIT2", []byte{0x00, 'S', 'o', 'n', 'g'})...)
	e := id3Etiqueta(id3Version23, id3FlagExtension, cuerpo)
	if got := TituloID3(e); got != "Song" {
		t.Fatalf("TituloID3() con cabecera extendida v2.3 = %q, se esperaba %q", got, "Song")
	}
}

func TestTituloID3CabeceraExtendidaV24(t *testing.T) {
	// Cabecera extendida v2.4: el tamaño 6 incluye los propios 4 bytes, más
	// 1 byte de número de flags y 1 byte de flags.
	ext := append(id3Syncsafe(6), 0, 0)
	cuerpo := append(ext, id3Marco(id3Version24, "TIT2", []byte{0x03, 'S', 'o', 'n', 'g'})...)
	e := id3Etiqueta(id3Version24, id3FlagExtension, cuerpo)
	if got := TituloID3(e); got != "Song" {
		t.Fatalf("TituloID3() con cabecera extendida v2.4 = %q, se esperaba %q", got, "Song")
	}
}
