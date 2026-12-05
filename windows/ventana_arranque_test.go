// Pruebas del arranque de la ventana que no abren WebView2: el recover de la
// creación, la carpeta de datos por modo y la comprobación de escritura.
package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jchv/go-webview2"
)

// Un panic dentro de go-webview2 se convierte en error para que main.go lo
// lleve a comunicarFallo en vez de dejar caer el proceso.
func TestCrearVistaRecuperaElPanicDeWebView2(t *testing.T) {
	vista, err := conRecover(func() webview2.WebView {
		panic("HRESULT 0x80070005")
	})
	if err == nil {
		t.Fatal("el panic debería convertirse en error")
	}
	if vista != nil {
		t.Errorf("con panic no debería devolverse vista y llegó %v", vista)
	}
	for _, fragmento := range []string{"WebView2", "0x80070005"} {
		if !strings.Contains(err.Error(), fragmento) {
			t.Errorf("el error debería contener %q y fue: %v", fragmento, err)
		}
	}
}

// En modo local la carpeta de datos cuelga de LOCALAPPDATA; en remoto se deja
// vacía para no cambiar la que ya usa quien tiene «url» en lauds.ini.
func TestRutaDatosWebViewEligePorModo(t *testing.T) {
	local := filepath.Join("C:", "Users", "ana", "AppData", "Local")

	t.Run("local", func(t *testing.T) {
		ruta, err := rutaDatosWebView(true, func(clave string) string {
			if clave == "LOCALAPPDATA" {
				return local
			}
			return ""
		})
		if err != nil {
			t.Fatalf("no se esperaba error: %v", err)
		}
		esperada := filepath.Join(local, "lauds", "webview2")
		if ruta != esperada {
			t.Errorf("la carpeta local debería ser %q y es %q", esperada, ruta)
		}
	})

	t.Run("remoto", func(t *testing.T) {
		ruta, err := rutaDatosWebView(false, func(string) string { return local })
		if err != nil {
			t.Fatalf("en remoto no se esperaba error: %v", err)
		}
		if ruta != "" {
			t.Errorf("en remoto la carpeta debería quedar vacía y es %q", ruta)
		}
	})

	t.Run("sin LOCALAPPDATA", func(t *testing.T) {
		_, err := rutaDatosWebView(true, func(string) string { return "" })
		if err == nil {
			t.Fatal("sin LOCALAPPDATA debería fallar")
		}
		if !strings.Contains(err.Error(), "LOCALAPPDATA") {
			t.Errorf("el error debería nombrar LOCALAPPDATA y fue: %v", err)
		}
	})
}

// El DataPath que llega a la vista es el de la configuración; en remoto queda
// vacío, que es el valor que ya traía la biblioteca.
func TestOpcionesWebViewLlevanElDataPathDelModo(t *testing.T) {
	local := Configuracion{Ancho: 800, Alto: 600, DatosWebView: filepath.Join("C:", "datos", "webview2")}
	if opciones := opcionesWebView(local); opciones.DataPath != local.DatosWebView {
		t.Errorf("el DataPath local debería ser %q y es %q", local.DatosWebView, opciones.DataPath)
	}
	if opciones := opcionesWebView(Configuracion{Ancho: 800, Alto: 600}); opciones.DataPath != "" {
		t.Errorf("el DataPath remoto debería quedar vacío y es %q", opciones.DataPath)
	}
	if !opcionesWebView(local).AutoFocus {
		t.Error("la vista debería conservar AutoFocus")
	}
}

// En remoto (sin DatosWebView) no se prepara nada; en local sí se comprueba la
// carpeta antes de crear la vista.
func TestPrepararDatosWebViewSoloActuaEnLocal(t *testing.T) {
	if err := prepararDatosWebView(Configuracion{}); err != nil {
		t.Errorf("en remoto no debería preparar nada y falló: %v", err)
	}
	ruta := filepath.Join(t.TempDir(), "webview2")
	if err := prepararDatosWebView(Configuracion{DatosWebView: ruta}); err != nil {
		t.Fatalf("en local debería preparar la carpeta: %v", err)
	}
	if _, err := os.Stat(ruta); err != nil {
		t.Errorf("no se creó la carpeta local: %v", err)
	}
}

// Una carpeta que se puede crear y escribir pasa la comprobación y no deja la
// sonda detrás.
func TestPrepararCarpetaDatosCreaYEscribe(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "webview2")
	if err := prepararCarpetaDatos(ruta); err != nil {
		t.Fatalf("no se esperaba error: %v", err)
	}
	info, err := os.Stat(ruta)
	if err != nil {
		t.Fatalf("no se creó la carpeta: %v", err)
	}
	if !info.IsDir() {
		t.Errorf("%q debería ser una carpeta", ruta)
	}
	if _, err := os.Stat(filepath.Join(ruta, sondaCarpetaDatos)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("la sonda debería haberse borrado y no está: %v", err)
	}
}

// Un fichero en el lugar de la carpeta es el caso que dejaba la ventana colgada:
// ahora falla antes de crear la vista con un error que nombra la ruta.
func TestPrepararCarpetaDatosFallaSiHayUnFichero(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "webview2")
	if err := os.WriteFile(ruta, []byte("no soy una carpeta"), 0o644); err != nil {
		t.Fatalf("no se pudo preparar el fichero: %v", err)
	}
	err := prepararCarpetaDatos(ruta)
	if err == nil {
		t.Fatal("con un fichero en su lugar debería fallar")
	}
	for _, fragmento := range []string{ruta, "permiso"} {
		if !strings.Contains(err.Error(), fragmento) {
			t.Errorf("el error debería contener %q y fue: %v", fragmento, err)
		}
	}
}

// El hilo de la interfaz se fija en un init de main.go: sin eso, crear la vista
// desde otra goroutine dio panic y cuelgues en las pruebas de viabilidad.
func TestMainFijaElHiloDeLaInterfaz(t *testing.T) {
	fuente, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatalf("no se pudo leer main.go: %v", err)
	}
	codigo := string(fuente)
	if !strings.Contains(codigo, "func init()") || !strings.Contains(codigo, "runtime.LockOSThread()") {
		t.Error("main.go debería fijar el hilo de la interfaz con runtime.LockOSThread en init")
	}
}
