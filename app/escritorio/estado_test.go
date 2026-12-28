// Pruebas de estado.go. Cada caso es independiente y no toca la red: el estado
// solo se analiza a partir de texto o de ficheros locales, y EstadoUsable es una
// función pura sobre dos rectángulos.
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func compararEstado(t *testing.T, obtenido, esperado EstadoVentana) {
	t.Helper()
	if obtenido.Ancho != esperado.Ancho {
		t.Errorf("Ancho: se esperaba %d y llegó %d", esperado.Ancho, obtenido.Ancho)
	}
	if obtenido.Alto != esperado.Alto {
		t.Errorf("Alto: se esperaba %d y llegó %d", esperado.Alto, obtenido.Alto)
	}
	if obtenido.X != esperado.X {
		t.Errorf("X: se esperaba %d y llegó %d", esperado.X, obtenido.X)
	}
	if obtenido.Y != esperado.Y {
		t.Errorf("Y: se esperaba %d y llegó %d", esperado.Y, obtenido.Y)
	}
	if obtenido.Maximizada != esperado.Maximizada {
		t.Errorf("Maximizada: se esperaba %v y llegó %v", esperado.Maximizada, obtenido.Maximizada)
	}
}

func TestAnalizarEstadoCompleto(t *testing.T) {
	texto := "# estado de prueba\nancho = 1280\nalto = 860\nx = 120\ny = 40\nmaximizada = si\n"
	estado, err := AnalizarEstado(texto)
	if err != nil {
		t.Fatalf("no se esperaba error y llegó: %v", err)
	}
	compararEstado(t, estado, EstadoVentana{Ancho: 1280, Alto: 860, X: 120, Y: 40, Maximizada: true})
}

func TestAnalizarEstadoRecortaBom(t *testing.T) {
	estado, err := AnalizarEstado("\uFEFFancho = 1000\n")
	if err != nil {
		t.Fatalf("no se esperaba error y llegó: %v", err)
	}
	if estado.Ancho != 1000 {
		t.Errorf("Ancho: se esperaba 1000 y llegó %d", estado.Ancho)
	}
}

func TestAnalizarEstadoIgnoraBlancosYAceptaNegativos(t *testing.T) {
	texto := "\n   # comentario\nX = -1920\nY = -200\n\nMAXIMIZADA = no\n"
	estado, err := AnalizarEstado(texto)
	if err != nil {
		t.Fatalf("no se esperaba error y llegó: %v", err)
	}
	if estado.X != -1920 || estado.Y != -200 || estado.Maximizada {
		t.Errorf("estado inesperado: %+v", estado)
	}
}

func TestAnalizarEstadoLineaSinIgual(t *testing.T) {
	_, err := AnalizarEstado("ancho = 800\nalto\n")
	if err == nil {
		t.Fatal("se esperaba error y no hubo ninguno")
	}
	if !strings.Contains(err.Error(), "línea 2") {
		t.Errorf("el error debería mencionar «línea 2», y fue: %v", err)
	}
}

func TestAnalizarEstadoClaveDesconocida(t *testing.T) {
	_, err := AnalizarEstado("ancho = 800\ncolor = rojo\n")
	if err == nil {
		t.Fatal("se esperaba error y no hubo ninguno")
	}
	for _, fragmento := range []string{"línea 2", "color", "ancho", "alto", "x", "y", "maximizada"} {
		if !strings.Contains(err.Error(), fragmento) {
			t.Errorf("el error debería contener %q y fue: %v", fragmento, err)
		}
	}
}

func TestAnalizarEstadoValorNoNumerico(t *testing.T) {
	_, err := AnalizarEstado("ancho = 800\nalto = mucho\n")
	if err == nil {
		t.Fatal("se esperaba error y no hubo ninguno")
	}
	if !strings.Contains(err.Error(), "línea 2") || !strings.Contains(err.Error(), "alto") {
		t.Errorf("el error debería nombrar la línea y la clave, y fue: %v", err)
	}
}

func TestAnalizarEstadoBooleanoInvalido(t *testing.T) {
	_, err := AnalizarEstado("maximizada = quizá\n")
	if err == nil {
		t.Fatal("se esperaba error y no hubo ninguno")
	}
	if !strings.Contains(err.Error(), "maximizada") || !strings.Contains(err.Error(), "si") {
		t.Errorf("el error debería explicar el valor esperado y fue: %v", err)
	}
}

func TestLeerEstadoFicheroInexistente(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "no-existe.ini")
	estado, hay, err := LeerEstado(ruta)
	if err != nil {
		t.Fatalf("no se esperaba error y llegó: %v", err)
	}
	if hay {
		t.Error("sin fichero no debería haber estado guardado")
	}
	compararEstado(t, estado, EstadoVentana{})
}

func TestLeerEstadoRutaNoLegible(t *testing.T) {
	_, _, err := LeerEstado(t.TempDir())
	if err == nil {
		t.Fatal("se esperaba error al leer un directorio y no hubo ninguno")
	}
}

func TestEscribirYLeerEstado(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "lauds-estado.ini")
	original := EstadoVentana{Ancho: 1024, Alto: 768, X: -300, Y: 150, Maximizada: true}
	if err := EscribirEstado(ruta, original); err != nil {
		t.Fatalf("EscribirEstado no debería fallar y falló: %v", err)
	}
	leido, hay, err := LeerEstado(ruta)
	if err != nil {
		t.Fatalf("LeerEstado no debería fallar y falló: %v", err)
	}
	if !hay {
		t.Error("con el fichero escrito debería haber estado guardado")
	}
	compararEstado(t, leido, original)
}

func TestEscribirEstadoUsaCrLfYCabecera(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "lauds-estado.ini")
	if err := EscribirEstado(ruta, EstadoVentana{Ancho: 900, Alto: 600}); err != nil {
		t.Fatalf("EscribirEstado no debería fallar y falló: %v", err)
	}
	datos, err := os.ReadFile(ruta)
	if err != nil {
		t.Fatalf("no se pudo leer el estado recién escrito: %v", err)
	}
	texto := string(datos)
	if !strings.Contains(texto, "\r\n") {
		t.Errorf("el estado debería usar saltos \\r\\n y fue: %q", texto)
	}
	if restante := strings.ReplaceAll(texto, "\r\n", ""); strings.Contains(restante, "\n") {
		t.Errorf("no debería haber saltos \\n sueltos y fue: %q", texto)
	}
	if !strings.Contains(texto, "lauds") || !strings.Contains(texto, "lauds.ini") {
		t.Errorf("la cabecera debería nombrar lauds y lauds.ini, y fue: %q", texto)
	}
	if strings.Contains(texto, "bibliotecario") {
		t.Errorf("la cabecera no debería nombrar bibliotecario y fue: %q", texto)
	}
	if strings.Contains(texto, "chincheta") {
		t.Errorf("el estado no debería tener la clave de lauds «chincheta»: %q", texto)
	}
}

func TestEscribirEstadoNoDejaTemporales(t *testing.T) {
	carpeta := t.TempDir()
	ruta := filepath.Join(carpeta, "lauds-estado.ini")
	if err := EscribirEstado(ruta, EstadoVentana{Ancho: 900, Alto: 600}); err != nil {
		t.Fatalf("EscribirEstado no debería fallar y falló: %v", err)
	}
	entradas, err := os.ReadDir(carpeta)
	if err != nil {
		t.Fatalf("no se pudo leer la carpeta de prueba: %v", err)
	}
	if len(entradas) != 1 || entradas[0].Name() != "lauds-estado.ini" {
		t.Errorf("tras escribir solo debería quedar el ini y quedaron %v", entradas)
	}
}

func TestEstadoUsableDentroDelEscritorio(t *testing.T) {
	estado := EstadoVentana{Ancho: 1200, Alto: 800, X: 100, Y: 100}
	virtual := rectangulo{Izquierda: 0, Arriba: 0, Derecha: 1920, Abajo: 1080}
	if !EstadoUsable(estado, virtual) {
		t.Error("una ventana entera dentro del escritorio debería ser usable")
	}
}

func TestEstadoUsableDemasiadoPequena(t *testing.T) {
	virtual := rectangulo{Izquierda: 0, Arriba: 0, Derecha: 1920, Abajo: 1080}
	if EstadoUsable(EstadoVentana{Ancho: 899, Alto: 800, X: 100, Y: 100}, virtual) {
		t.Error("un ancho por debajo de 900 no debería ser usable")
	}
	if EstadoUsable(EstadoVentana{Ancho: 1200, Alto: 599, X: 100, Y: 100}, virtual) {
		t.Error("un alto por debajo de 600 no debería ser usable")
	}
}

func TestEstadoUsableFueraDelEscritorio(t *testing.T) {
	estado := EstadoVentana{Ancho: 1000, Alto: 700, X: 3000, Y: 2000}
	virtual := rectangulo{Izquierda: 0, Arriba: 0, Derecha: 1920, Abajo: 1080}
	if EstadoUsable(estado, virtual) {
		t.Error("una ventana fuera del escritorio no debería ser usable")
	}
}

func TestEstadoUsableNegativaDentroDeVirtualNegativo(t *testing.T) {
	estado := EstadoVentana{Ancho: 1000, Alto: 700, X: -1200, Y: -600}
	virtual := rectangulo{Izquierda: -1920, Arriba: -1080, Derecha: 0, Abajo: 0}
	if !EstadoUsable(estado, virtual) {
		t.Error("una ventana con coordenadas negativas dentro del virtual negativo debería ser usable")
	}
}

func TestEstadoUsableSolapeMinimo(t *testing.T) {
	virtual := rectangulo{Izquierda: 0, Arriba: 0, Derecha: 1920, Abajo: 1080}
	if EstadoUsable(EstadoVentana{Ancho: 1000, Alto: 700, X: 1900, Y: 100}, virtual) {
		t.Error("un solape de 20 píxeles de ancho no debería ser usable")
	}
	if EstadoUsable(EstadoVentana{Ancho: 1000, Alto: 700, X: 100, Y: 1050}, virtual) {
		t.Error("un solape de 30 píxeles de alto no debería ser usable")
	}
}

func TestEstadoUsableEnElMinimo(t *testing.T) {
	estado := EstadoVentana{Ancho: anchoMinimo, Alto: altoMinimo, X: 100, Y: 100}
	virtual := rectangulo{Izquierda: 0, Arriba: 0, Derecha: 1920, Abajo: 1080}
	if !EstadoUsable(estado, virtual) {
		t.Error("una ventana de exactamente el mínimo dentro del escritorio debería ser usable")
	}
}
