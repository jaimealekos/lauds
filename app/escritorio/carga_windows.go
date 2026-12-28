//go:build windows

// Llamadas Win32 de la ventana de carga: la ventana nace fuera de la pantalla,
// va a su geometría definitiva recortada del todo, se recorta a la caja negra
// cuando esta tiene dibujo y al terminar la carga pierde el recorte.
package main

import (
	"fmt"
	"log"
	"os"
	"runtime"
	"strconv"
	"time"
	"unsafe"

	"github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
)

const (
	// whCbt es WH_CBT y hcbtCreateWnd su aviso de «se va a crear una ventana»,
	// el único momento en que se puede cambiar dónde nace.
	whCbt         = 5
	hcbtCreateWnd = 3

	// estiloVentanaNueva es WS_OVERLAPPEDWINDOW, con el que go-webview2 crea la suya.
	estiloVentanaNueva = 0x00CF0000

	// fueraDePantalla queda lejos de cualquier monitor.
	fueraDePantalla = -32000

	// gclpHbrBackground es GCLP_HBRBACKGROUND (-10) en complemento a uno.
	gclpHbrBackground = ^uintptr(9)

	// El fondo del programa, de noche (#0a0c12) y de día (#f2f0e9), como COLORREF,
	// que va en orden BGR, y como lo lee WebView2, en ARGB.
	fondoVentanaNoche = 0x00120C0A
	fondoVentanaDia   = 0x00E9F0F2
	fondoWebViewNoche = "0xFF0A0C12"
	fondoWebViewDia   = "0xFFF2F0E9"
	variableFondo     = "WEBVIEW2_DEFAULT_BACKGROUND_COLOR"
)

var (
	procSetWindowsHookExW   = windows.NewLazySystemDLL("user32.dll").NewProc("SetWindowsHookExW")
	procUnhookWindowsHookEx = windows.NewLazySystemDLL("user32.dll").NewProc("UnhookWindowsHookEx")
	procCallNextHookEx      = windows.NewLazySystemDLL("user32.dll").NewProc("CallNextHookEx")
	procSetClassLongPtrW    = windows.NewLazySystemDLL("user32.dll").NewProc("SetClassLongPtrW")
	procSetWindowRgn        = windows.NewLazySystemDLL("user32.dll").NewProc("SetWindowRgn")
	procGetClientRect       = windows.NewLazySystemDLL("user32.dll").NewProc("GetClientRect")
	procClientToScreen      = windows.NewLazySystemDLL("user32.dll").NewProc("ClientToScreen")
	procCreateRectRgn       = windows.NewLazySystemDLL("gdi32.dll").NewProc("CreateRectRgn")
	procCreateSolidBrush    = windows.NewLazySystemDLL("gdi32.dll").NewProc("CreateSolidBrush")
)

// creacionVentana es la CREATESTRUCTW de Win32.
type creacionVentana struct {
	Parametros, Instancia, Menu, Padre uintptr
	Alto, Ancho, Y, X                  int32
	Estilo                             int32
	Nombre, Clase                      uintptr
	EstiloExtendido                    uint32
}

// avisoCreacion es la CBT_CREATEWNDW de Win32.
type avisoCreacion struct {
	Creacion     *creacionVentana
	InsertarTras uintptr
}

// crearFueraDePantalla ejecuta la creación de la vista haciendo que su ventana
// nazca fuera de la pantalla: go-webview2 la enseña nada más crearla, con la
// barra de título y antes de que haya nada que ver.
func crearFueraDePantalla(dia bool, crear func() (webview2.WebView, error)) (webview2.WebView, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	fondoWebView := fondoWebViewNoche
	if dia {
		fondoWebView = fondoWebViewDia
	}
	if err := os.Setenv(variableFondo, fondoWebView); err != nil {
		log.Printf("ventana de carga: no se pudo fijar el fondo de WebView2: %v", err)
	}
	gancho, _, err := procSetWindowsHookExW.Call(whCbt, windows.NewCallback(alCrearVentana), 0, uintptr(windows.GetCurrentThreadId()))
	if gancho == 0 {
		log.Printf("ventana de carga: la ventana se verá mientras se crea: %v", err)
		return crear()
	}
	defer func() { _, _, _ = procUnhookWindowsHookEx.Call(gancho) }()
	return crear()
}

// alCrearVentana aparta la ventana principal; las internas de WebView2 llevan
// otro estilo y no se tocan.
func alCrearVentana(codigo, wParam, lParam uintptr) uintptr {
	if codigo == hcbtCreateWnd {
		aviso := (*avisoCreacion)(unsafe.Add(unsafe.Pointer(nil), lParam))
		if c := aviso.Creacion; c.Padre == 0 && c.Estilo&estiloVentanaNueva == estiloVentanaNueva {
			c.X, c.Y = fueraDePantalla, fueraDePantalla
		}
	}
	resultado, _, _ := procCallNextHookEx.Call(0, codigo, wParam, lParam)
	return resultado
}

// faseCarga dice qué se ve de la ventana. Solo avanza, y solo se toca desde el
// hilo de la interfaz.
type faseCarga int

const (
	sinCarga    faseCarga = iota // la ventana entera
	cargaOculta                  // nada: la caja aún no tiene dibujo
	cargaEnCaja                  // solo la caja
)

// prepararCarga engancha el puente de la carga y oculta la ventana recortándola
// del todo. No se esconde, ni se saca de la pantalla, ni se hace transparente:
// así WebView2 no dibujaría, o Windows la reharía al enseñarla, y se vería un
// cuadro que aparece y desaparece. Va antes de colocarla.
func (v *ventanaWebView) prepararCarga(destino string) error {
	if err := v.vista.Bind(nombrePuenteCarga, func(aviso string) error {
		switch aviso {
		case cargaPintada:
			v.vista.Dispatch(v.ensenarCaja)
		case cargaLista:
			v.vista.Dispatch(v.terminarCarga)
		default:
			return fmt.Errorf("aviso de carga desconocido «%s»: los válidos son %s y %s", aviso, cargaPintada, cargaLista)
		}
		return nil
	}); err != nil {
		return fmt.Errorf("no se pudo inyectar el puente «%s» de la ventana de carga: %w", nombrePuenteCarga, err)
	}
	v.carga = cargaOculta
	v.vista.Init(CargaJS(OrigenDe(destino), strconv.FormatInt(time.Now().UnixNano(), 36)))
	v.vista.Dispatch(func() { v.recortar(rectangulo{}) })
	time.AfterFunc(esperaCaja, func() { v.vista.Dispatch(v.ensenarCaja) })
	time.AfterFunc(esperaCarga, func() { v.vista.Dispatch(v.terminarCarga) })
	return nil
}

// ensenarCaja deja ver de la ventana solo la caja, en el centro de la página.
func (v *ventanaWebView) ensenarCaja() {
	if v.carga != cargaOculta {
		return
	}
	pagina, err := v.paginaEnVentana()
	if err != nil {
		log.Printf("ventana de carga: se enseña entera: %v", err)
		v.terminarCarga()
		return
	}
	v.carga = cargaEnCaja
	v.recortar(cajaCentrada(pagina))
}

// terminarCarga enseña la ventana entera de una vez y avisa a la página.
func (v *ventanaWebView) terminarCarga() {
	if v.carga == sinCarga {
		return
	}
	v.carga = sinCarga
	v.quitarRecorte()
	v.vista.Eval("window.dispatchEvent(new Event('" + eventoVentanaEntera + "'))")
}

// recortar deja ver solo ese rectángulo, en coordenadas de la ventana. Windows se
// queda con la región: no hay que liberarla.
func (v *ventanaWebView) recortar(r rectangulo) {
	region, _, _ := procCreateRectRgn.Call(uintptr(r.Izquierda), uintptr(r.Arriba), uintptr(r.Derecha), uintptr(r.Abajo))
	if ok, _, err := procSetWindowRgn.Call(uintptr(v.vista.Window()), region, 1); ok == 0 {
		log.Printf("ventana de carga: no se pudo recortar la ventana: %v", err)
	}
}

// quitarRecorte vuelve a dejar ver la ventana entera.
func (v *ventanaWebView) quitarRecorte() {
	if ok, _, err := procSetWindowRgn.Call(uintptr(v.vista.Window()), 0, 1); ok == 0 {
		log.Printf("ventana de carga: no se pudo quitar el recorte: %v", err)
	}
}

// paginaEnVentana devuelve el hueco de la página en coordenadas de la ventana.
func (v *ventanaWebView) paginaEnVentana() (rectangulo, error) {
	marco, err := ventanaWin32{v: v}.obtenerGeometria()
	if err != nil {
		return rectangulo{}, err
	}
	hwnd := uintptr(v.vista.Window())
	var cliente rectangulo
	if ok, _, err := procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&cliente))); ok == 0 {
		return rectangulo{}, fmt.Errorf("no se pudo leer el tamaño de la página: %w", err)
	}
	var origen struct{ X, Y int32 }
	if ok, _, err := procClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&origen))); ok == 0 {
		return rectangulo{}, fmt.Errorf("no se pudo situar la página en la ventana: %w", err)
	}
	x, y := origen.X-marco.Izquierda, origen.Y-marco.Arriba
	return rectangulo{Izquierda: x, Arriba: y, Derecha: x + cliente.Derecha, Abajo: y + cliente.Abajo}, nil
}

// pintarFondo da el color del modo a lo que la web aún no ha cubierto.
func (v *ventanaWebView) pintarFondo(dia bool) {
	fondoVentana := uintptr(fondoVentanaNoche)
	if dia {
		fondoVentana = fondoVentanaDia
	}
	v.vista.Dispatch(func() {
		if brocha, _, _ := procCreateSolidBrush.Call(fondoVentana); brocha != 0 {
			_, _, _ = procSetClassLongPtrW.Call(uintptr(v.vista.Window()), gclpHbrBackground, brocha)
		}
	})
}
