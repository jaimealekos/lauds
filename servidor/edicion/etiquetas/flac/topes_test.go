package flac

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// flacConRelleno escribe un FLAC con n bloques de relleno del mayor tamaño.
func flacConRelleno(t *testing.T, n int) string {
	t.Helper()
	relleno := make([]byte, maxBloque)
	bloques := []bloquePrueba{{tipoStreaminfo, make([]byte, tamanoStreaminfo)}}
	for range n {
		bloques = append(bloques, bloquePrueba{tipoPadding, relleno})
	}
	ruta := filepath.Join(t.TempDir(), "a.flac")
	if err := os.WriteFile(ruta, armarFLAC(bloques, audioDePrueba()), 0o644); err != nil {
		t.Fatal(err)
	}
	return ruta
}

func TestMetadatosSobreElTopeSeRechazan(t *testing.T) {
	_, err := Leer(flacConRelleno(t, topeMetadatos/maxBloque+1))
	if !errors.Is(err, ErrCorrupto) {
		t.Fatalf("err = %v, se esperaba ErrCorrupto", err)
	}
}

func TestMetadatosBajoElTopeSeLeen(t *testing.T) {
	if _, err := Leer(flacConRelleno(t, topeMetadatos/maxBloque-1)); err != nil {
		t.Fatalf("Leer: %v", err)
	}
}
