package soulseek

import (
	"bytes"
	"image"
	pngpkg "image/png"
	"net/http"
	"testing"
)

// TestCaratulaConHTMLNoSeSirve: un cover.jpg remoto con HTML dentro da 404 en
// las dos rutas, no un text/html desde el origen de lauds.
func TestCaratulaConHTMLNoSeSirve(t *testing.T) {
	e := nuevoEntorno(t, true)
	const id = "0123456789ab"
	html := []byte("<html><script>alert(1)</script></html>")
	montarPorProcesar(t, e, id, map[string][]byte{"01.flac": []byte("x"), "cover.jpg": html})

	for _, final := range []string{"/portada", "/caratula"} {
		e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/soulseek/trabajos/" + id + final}).
			esperarError(t, http.StatusNotFound, mensajeSinCaratula)
	}
}

// TestCaratulaSeSirveConNosniff: una imagen de verdad sale con su tipo y nosniff.
func TestCaratulaSeSirveConNosniff(t *testing.T) {
	e := nuevoEntorno(t, true)
	const id = "0123456789ab"
	var png bytes.Buffer
	if err := pngpkg.Encode(&png, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	montarPorProcesar(t, e, id, map[string][]byte{"01.flac": []byte("x"), "cover.png": png.Bytes()})

	for _, final := range []string{"/portada", "/caratula"} {
		r := e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/soulseek/trabajos/" + id + final})
		if r.estado != http.StatusOK {
			t.Fatalf("%s: estado = %d (%s)", final, r.estado, r.cuerpo)
		}
		if got := r.cabeceras.Get("Content-Type"); got != "image/png" {
			t.Errorf("%s: Content-Type = %q", final, got)
		}
		if got := r.cabeceras.Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s: X-Content-Type-Options = %q", final, got)
		}
	}
}

func TestTopesDeEntorno(t *testing.T) {
	t.Setenv(envMaxFicheroMiB, "100")
	t.Setenv(envMaxFicherosCarpeta, "7")
	if tam, n := topesDeEntorno(); tam != 100<<20 || n != 7 {
		t.Fatalf("topes = %d, %d", tam, n)
	}
	t.Setenv(envMaxFicheroMiB, "")
	t.Setenv(envMaxFicherosCarpeta, "-3")
	if tam, n := topesDeEntorno(); tam != 0 || n != 0 {
		t.Fatalf("sin variable o con un valor no válido rige el defecto: %d, %d", tam, n)
	}
}
