// Pruebas de main.go. El cuadro de mensaje se sustituye: nada se abre en pantalla.
package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// cuadroApuntado es una llamada a mostrarCuadro vista por la prueba.
type cuadroApuntado struct {
	texto string
	icono uint32
}

// apuntarCuadros cambia mostrarCuadro por una que apunta y la restaura al acabar.
func apuntarCuadros(t *testing.T) *[]cuadroApuntado {
	t.Helper()
	anterior := mostrarCuadro
	t.Cleanup(func() { mostrarCuadro = anterior })
	vistos := &[]cuadroApuntado{}
	mostrarCuadro = func(texto string, icono uint32) {
		*vistos = append(*vistos, cuadroApuntado{texto, icono})
	}
	return vistos
}

// Un fallo de arranque llega al cuadro de mensaje, con su texto y como error.
func TestComunicarFalloAvisaEnUnCuadro(t *testing.T) {
	vistos := apuntarCuadros(t)
	comunicarFallo(errors.New("falta la URL"))
	if len(*vistos) != 1 {
		t.Fatalf("se esperaba un cuadro y hubo %d", len(*vistos))
	}
	if (*vistos)[0].texto != "falta la URL" {
		t.Errorf("texto inesperado: %q", (*vistos)[0].texto)
	}
	if (*vistos)[0].icono != windows.MB_ICONERROR {
		t.Errorf("debería llevar el icono de error y lleva %#x", (*vistos)[0].icono)
	}
}

// Un estado que no se entiende avisa y deja seguir sin estado.
func TestLeerEstadoOAvisarConEstadoRaroSigueSinEstado(t *testing.T) {
	vistos := apuntarCuadros(t)
	ruta := filepath.Join(t.TempDir(), "lauds-estado.ini")
	if err := os.WriteFile(ruta, []byte("esto no es un estado\n"), 0o600); err != nil {
		t.Fatalf("no se pudo preparar el fichero: %v", err)
	}
	estado, hay := leerEstadoOAvisar(ruta)
	if hay {
		t.Errorf("no debería haber estado y llegó %+v", estado)
	}
	if len(*vistos) != 1 {
		t.Fatalf("se esperaba un aviso y hubo %d", len(*vistos))
	}
	if !strings.Contains((*vistos)[0].texto, ruta) {
		t.Errorf("el aviso debería nombrar el fichero, y fue: %q", (*vistos)[0].texto)
	}
	if (*vistos)[0].icono != windows.MB_ICONWARNING {
		t.Errorf("debería llevar el icono de aviso y lleva %#x", (*vistos)[0].icono)
	}
}

// Un estado bueno, o ninguno, no molesta con avisos.
func TestLeerEstadoOAvisarSinProblemasNoAvisa(t *testing.T) {
	vistos := apuntarCuadros(t)
	carpeta := t.TempDir()
	if _, hay := leerEstadoOAvisar(filepath.Join(carpeta, "no-existe.ini")); hay {
		t.Error("sin fichero no debería haber estado")
	}
	ruta := filepath.Join(carpeta, "lauds-estado.ini")
	if err := EscribirEstado(ruta, EstadoVentana{Ancho: 900, Alto: 700}); err != nil {
		t.Fatalf("no se pudo preparar el estado: %v", err)
	}
	if estado, hay := leerEstadoOAvisar(ruta); !hay || estado.Ancho != 900 {
		t.Errorf("debería leerse el estado y llegó %+v (hay=%v)", estado, hay)
	}
	if len(*vistos) != 0 {
		t.Errorf("no debería haber avisos y hubo %+v", *vistos)
	}
}

// Con la protección puesta, un WebView2Loader.dll junto al ejecutable no se carga:
// es el ataque que se quiere evitar. Se usa la DLL real, copiada junto a la prueba.
// Es la única prueba que cambia la búsqueda de DLL del proceso, y lo que cargan
// las demás viene de System32, que sigue permitido.
func TestProtegerCargaDeDllIgnoraLaDllJuntoAlExe(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("no se pudo localizar el ejecutable de la prueba: %v", err)
	}
	datos, err := os.ReadFile("../vendor/github.com/jchv/go-webview2/webviewloader/sdk/x64/WebView2Loader.dll")
	if err != nil {
		t.Fatalf("no se pudo leer la DLL de vendor: %v", err)
	}
	copia := filepath.Join(filepath.Dir(exe), "WebView2Loader.dll")
	if err := os.WriteFile(copia, datos, 0o600); err != nil {
		t.Fatalf("no se pudo copiar la DLL junto a la prueba: %v", err)
	}
	t.Cleanup(func() { os.Remove(copia) })

	if err := protegerCargaDeDll(); err != nil {
		t.Fatalf("no se esperaba error y llegó: %v", err)
	}
	if err := windows.NewLazyDLL("WebView2Loader").Load(); err == nil {
		t.Error("se cargó la DLL que hay junto al ejecutable")
	}
}
