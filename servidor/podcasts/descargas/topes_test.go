package descargas

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

// D9: lo que llega justo al tope se da por bueno; un byte más es un error, no una
// copia truncada.
func TestCopiarConTope(t *testing.T) {
	var destino bytes.Buffer
	if err := copiarConTope(&destino, strings.NewReader("12345"), 5); err != nil {
		t.Fatalf("justo en el tope: %v", err)
	}
	if destino.String() != "12345" {
		t.Errorf("copiado = %q", destino.String())
	}
	if err := copiarConTope(&destino, strings.NewReader("123456"), 5); !errors.Is(err, errDescargaGrande) {
		t.Fatalf("pasado el tope: %v, quería errDescargaGrande", err)
	}
}

// D12: el nombre se limita en bytes, sin partir un carácter.
func TestSaneadoLimitaBytes(t *testing.T) {
	for _, nombre := range []string{strings.Repeat("é", 200), strings.Repeat("音", 200), strings.Repeat("a", 200)} {
		limpio := saneado(nombre, "porDefecto")
		if len(limpio) > topeAvisoNombre || len(limpio) < topeAvisoNombre-3 {
			t.Errorf("saneado de %d bytes, tope %d", len(limpio), topeAvisoNombre)
		}
		if !utf8.ValidString(limpio) {
			t.Errorf("saneado partió un carácter: %q", limpio)
		}
	}
	if got := saneado("corto", "porDefecto"); got != "corto" {
		t.Errorf("saneado = %q", got)
	}
}
