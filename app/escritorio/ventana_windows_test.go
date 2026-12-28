//go:build windows

// Pruebas de las funciones puras de ventana.go. No abren ninguna ventana ni
// tocan la red.
package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unsafe"

	"github.com/jchv/go-webview2"
)

func TestPausaCierreJSPausaAudioYVideo(t *testing.T) {
	for _, fragmento := range []string{"audio", "video", "pause", "querySelectorAll"} {
		if !strings.Contains(pausaCierreJS, fragmento) {
			t.Errorf("pausaCierreJS debería contener %q: %s", fragmento, pausaCierreJS)
		}
	}
}

func TestEstaMaximizada(t *testing.T) {
	if !estaMaximizada(colocacionVentana{MostrarComando: swMaximize}) {
		t.Error("swMaximize debería contar como maximizada")
	}
	if !estaMaximizada(colocacionVentana{MostrarComando: swShowMinimized, Banderas: wpfRestoreToMaximized}) {
		t.Error("una minimizada que volverá maximizada debería contar como maximizada")
	}
	if estaMaximizada(colocacionVentana{MostrarComando: swRestore}) {
		t.Error("swRestore no debería contar como maximizada")
	}
}

func TestComprobarURLWeb(t *testing.T) {
	for _, valida := range []string{"http://127.0.0.1:32519", "https://ejemplo:9443/ruta"} {
		if err := comprobarURLWeb(valida); err != nil {
			t.Errorf("comprobarURLWeb(%q) no debería fallar: %v", valida, err)
		}
	}
	for _, mala := range []string{"", "ftp://ejemplo", "http:///sin-host", "no es url"} {
		if err := comprobarURLWeb(mala); err == nil {
			t.Errorf("comprobarURLWeb(%q) debería fallar", mala)
		}
	}
}

func TestComprobarEnlaceExternoSoloAceptaHttpConHost(t *testing.T) {
	for _, buena := range []string{"http://ejemplo.com", "https://ejemplo.com/a?b=c"} {
		if err := comprobarEnlaceExterno(buena); err != nil {
			t.Errorf("comprobarEnlaceExterno(%q) no debería fallar: %v", buena, err)
		}
	}
	for _, mala := range []string{"javascript:alert(1)", "file:///etc/passwd", "mailto:x@y", "http:///sin-host", ""} {
		if err := comprobarEnlaceExterno(mala); err == nil {
			t.Errorf("comprobarEnlaceExterno(%q) debería fallar", mala)
		}
	}
}

func TestLimitarAlAreaYPosicionCentrada(t *testing.T) {
	area := rectangulo{Izquierda: 0, Arriba: 40, Derecha: 1920, Abajo: 1080}
	cfg := Configuracion{Ancho: 3000, Alto: 2000}
	limitada := limitarAlArea(cfg, area)
	if limitada.Ancho != 1920 || limitada.Alto != 1040 {
		t.Errorf("limitarAlArea dio %+v", limitada)
	}
	x, y := posicionCentrada(1000, 700, area)
	if x != 460 || y != 210 {
		t.Errorf("posicionCentrada dio (%d, %d), se esperaba (460, 210)", x, y)
	}
}

func TestOpcionesVentanaYWebView(t *testing.T) {
	cfg := Configuracion{Ancho: 1200, Alto: 800, DatosWebView: "datos"}
	opciones := opcionesWebView(cfg)
	if opciones.DataPath != "datos" || !opciones.AutoFocus {
		t.Errorf("opcionesWebView inesperadas: %+v", opciones)
	}
	if opciones.WindowOptions.Title != "lauds" || opciones.WindowOptions.Width != 1200 || opciones.WindowOptions.Height != 800 || opciones.WindowOptions.IconId != iconoVentana {
		t.Errorf("WindowOptions inesperadas: %+v", opciones.WindowOptions)
	}
}

func TestCrearVistaRecuperaElPanic(t *testing.T) {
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

func TestLaVistaDeGoWebView2SigueTeniendoElCampoBrowser(t *testing.T) {
	ruta := filepath.Join("vendor", "github.com", "jchv", "go-webview2", "webview.go")
	fuente, err := os.ReadFile(ruta)
	if err != nil {
		t.Fatalf("no se pudo leer %s: %v", ruta, err)
	}
	archivo, err := parser.ParseFile(token.NewFileSet(), ruta, fuente, 0)
	if err != nil {
		t.Fatalf("no se pudo analizar %s: %v", ruta, err)
	}
	encontrado := false
	for _, decl := range archivo.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.TYPE {
			continue
		}
		for _, spec := range gen.Specs {
			tipo, ok := spec.(*ast.TypeSpec)
			if !ok || tipo.Name.Name != "webview" {
				continue
			}
			estructura, ok := tipo.Type.(*ast.StructType)
			if !ok {
				continue
			}
			for _, campo := range estructura.Fields.List {
				for _, nombre := range campo.Names {
					if nombre.Name == campoBrowser {
						encontrado = true
					}
				}
			}
		}
	}
	if !encontrado {
		t.Fatal("webview2.webview ya no tiene el campo browser: ajustesDe necesita revisarse")
	}
}

// vistaWebViewFalsa implementa webview2.WebView sin abrir ninguna ventana.
type vistaWebViewFalsa struct{}

func (vistaWebViewFalsa) Run()                            {}
func (vistaWebViewFalsa) Terminate()                      {}
func (vistaWebViewFalsa) Dispatch(func())                 {}
func (vistaWebViewFalsa) Destroy()                        {}
func (vistaWebViewFalsa) Window() unsafe.Pointer          { return nil }
func (vistaWebViewFalsa) SetTitle(string)                 {}
func (vistaWebViewFalsa) SetSize(int, int, webview2.Hint) {}
func (vistaWebViewFalsa) Navigate(string)                 {}
func (vistaWebViewFalsa) SetHtml(string)                  {}
func (vistaWebViewFalsa) Init(string)                     {}
func (vistaWebViewFalsa) Eval(string)                     {}
func (vistaWebViewFalsa) Bind(string, interface{}) error  { return nil }

// vistaWebViewConBrowser tiene el campo browser como la vista real de
// go-webview2, para probar el camino de reflect y unsafe sin crear una vista.
type vistaWebViewConBrowser struct {
	vistaWebViewFalsa
	browser interface{}
}

func TestAjustesDeExplicaQueFaltaLaVistaElCampoOElChromium(t *testing.T) {
	if _, err := ajustesDe(nil); err == nil {
		t.Error("ajustesDe(nil) debería dar error")
	}
	if _, err := ajustesDe(vistaWebViewFalsa{}); err == nil || !strings.Contains(err.Error(), "browser") {
		t.Errorf("ajustesDe debería explicar que falta el campo browser y dio: %v", err)
	}
	falsa := &vistaWebViewConBrowser{browser: "no es un Chromium"}
	if _, err := ajustesDe(falsa); err == nil || !strings.Contains(err.Error(), "Chromium") {
		t.Errorf("ajustesDe debería explicar que browser no lleva un *edge.Chromium y dio: %v", err)
	}
}
