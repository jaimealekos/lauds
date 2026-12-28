//go:build windows

// Llamadas Win32 de la barra propia de la ventana y puente de sus botones.
//
// La decisión de qué hace cada acción y el JavaScript de la barra viven en
// barra.go; aquí se implementan las acciones sobre la ventana de WebView2, se
// expone el puente laudsVentana y se apaga la barra de estado de WebView2.
package main

import (
	"fmt"
	"log"
	"reflect"
	"unsafe"

	"github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"
)

const (
	// wmNcLButtonDown es el mensaje de clic sobre una zona no cliente. Se finge
	// sobre la zona de arrastre o el borde para que mueva o redimensione el
	// bucle nativo de Windows.
	wmNcLButtonDown = 0x00A1

	// swMinimize es el showCmd de una ventana minimizada.
	swMinimize = 6

	// campoBrowser es el nombre del campo sin exportar de go-webview2 por el
	// que se llega a sus ajustes. Una prueba comprueba que sigue existiendo.
	campoBrowser = "browser"
)

// Funciones de user32.dll para mover y redimensionar la ventana con el ratón.
var (
	procReleaseCapture = windows.NewLazySystemDLL("user32.dll").NewProc("ReleaseCapture")
	procSendMessageW   = windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageW")
)

// engancharVentana expone laudsVentana al JavaScript con el nombre del puente.
// Bind inyecta el JavaScript del puente, así que un fallo aquí es un fallo de
// inyección y los botones de la barra propia no funcionarían.
func (v *ventanaWebView) engancharVentana() error {
	if err := v.vista.Bind(nombrePuenteVentana, func(accion string) (bool, error) {
		return ejecutarAccionVentana(accion, v)
	}); err != nil {
		return fmt.Errorf("no se pudo inyectar el puente «%s» de la barra de ventana: %w; sin ese puente los botones de la ventana no funcionarán", nombrePuenteVentana, err)
	}
	return nil
}

// quitarBarraEstado apaga la barra de estado de WebView2, que es donde se ven
// las direcciones de los enlaces al pasar por encima. Si go-webview2 no expone
// los ajustes como se espera, se registra y la aplicación sigue.
func (v *ventanaWebView) quitarBarraEstado() {
	ajustes, err := ajustesDe(v.vista)
	if err != nil {
		log.Printf("barra de estado de WebView2: %v", err)
		return
	}
	if err := ajustes.PutIsStatusBarEnabled(false); err != nil {
		log.Printf("barra de estado de WebView2: no se pudo desactivar: %v", err)
	}
}

// ajustesDe llega a los ajustes de WebView2 a través del campo sin exportar
// browser de go-webview2. Comprueba con error explícito que la vista es una
// estructura, que tiene el campo browser y que dentro lleva un *edge.Chromium.
// Es la única función que usa reflect y unsafe para esto.
func ajustesDe(vista webview2.WebView) (*edge.ICoreWebViewSettings, error) {
	if vista == nil {
		return nil, fmt.Errorf("la vista de WebView2 es nil")
	}
	valor := reflect.ValueOf(vista)
	if valor.Kind() == reflect.Pointer {
		if valor.IsNil() {
			return nil, fmt.Errorf("la vista de WebView2 es nil")
		}
		valor = valor.Elem()
	}
	if valor.Kind() != reflect.Struct {
		return nil, fmt.Errorf("la vista de WebView2 no es una estructura, es %s: go-webview2 cambió de forma", valor.Kind())
	}
	if !valor.CanAddr() {
		copia := reflect.New(valor.Type()).Elem()
		copia.Set(valor)
		valor = copia
	}
	campo := valor.FieldByName(campoBrowser)
	if !campo.IsValid() {
		return nil, fmt.Errorf("la vista de WebView2 no tiene el campo «%s»: go-webview2 cambió", campoBrowser)
	}
	if campo.Kind() != reflect.Interface {
		return nil, fmt.Errorf("el campo «%s» de la vista de WebView2 ya no es una interfaz, es %s: go-webview2 cambió", campoBrowser, campo.Kind())
	}
	valorCampo := reflect.NewAt(campo.Type(), unsafe.Pointer(campo.UnsafeAddr())).Elem()
	interfaz := valorCampo.Interface()
	chromium, ok := interfaz.(*edge.Chromium)
	if !ok || chromium == nil {
		return nil, fmt.Errorf("el campo «%s» de la vista de WebView2 no guarda un *edge.Chromium, guarda %T: go-webview2 cambió", campoBrowser, interfaz)
	}
	ajustes, err := chromium.GetSettings()
	if err != nil {
		return nil, fmt.Errorf("no se pudieron leer los ajustes de WebView2: %w", err)
	}
	if ajustes == nil {
		return nil, fmt.Errorf("WebView2 devolvió ajustes vacíos")
	}
	return ajustes, nil
}

// EstaMaximizada dice si la ventana está maximizada ahora (IsZoomed). El
// puente la devuelve para que la web pinte el botón central.
func (v *ventanaWebView) EstaMaximizada() bool {
	hwnd := uintptr(v.vista.Window())
	if hwnd == 0 {
		return false
	}
	ok, _, _ := procIsZoomed.Call(hwnd)
	return ok != 0
}

// Minimizar minimiza la ventana con el comando nativo. Toca Win32, así que va
// dentro de Dispatch.
func (v *ventanaWebView) Minimizar() {
	v.vista.Dispatch(func() {
		hwnd := uintptr(v.vista.Window())
		if hwnd == 0 {
			return
		}
		_, _, _ = procShowWindow.Call(hwnd, swMinimize)
	})
}

// AlternarMaximizada maximiza la ventana o la restaura según cómo esté. Decide
// con el showCmd de GetWindowPlacement, que es lo que sabe si está maximizada
// de verdad. Toca Win32, así que va dentro de Dispatch.
func (v *ventanaWebView) AlternarMaximizada() {
	v.vista.Dispatch(func() {
		hwnd := uintptr(v.vista.Window())
		if hwnd == 0 {
			return
		}
		var colocacion colocacionVentana
		colocacion.Longitud = uint32(unsafe.Sizeof(colocacion))
		if ok, _, _ := procGetWindowPlacement.Call(hwnd, uintptr(unsafe.Pointer(&colocacion))); ok == 0 {
			return
		}
		comando := uintptr(swMaximize)
		if colocacion.MostrarComando == swMaximize {
			comando = swRestore
		}
		_, _, _ = procShowWindow.Call(hwnd, comando)
	})
}

// Cerrar atiende la X de la barra propia: manda WM_CLOSE a la ventana para
// pasar por el mismo camino que el cierre nativo (con bandeja se oculta), sin
// salir de la aplicación. Toca Win32, así que va dentro de Dispatch.
func (v *ventanaWebView) Cerrar() {
	v.vista.Dispatch(func() {
		hwnd := uintptr(v.vista.Window())
		if hwnd == 0 {
			return
		}
		_, _, _ = procPostMessageW.Call(hwnd, wmClose, 0, 0)
	})
}

// MoverConElRaton suelta la captura del ratón y finge un clic nativo sobre la
// zona de título para arrastrar la ventana con el bucle de Windows. Toca Win32
// y va dentro de Dispatch.
func (v *ventanaWebView) MoverConElRaton() {
	v.vista.Dispatch(func() {
		hwnd := uintptr(v.vista.Window())
		if hwnd == 0 {
			return
		}
		_, _, _ = procReleaseCapture.Call()
		_, _, _ = procSendMessageW.Call(hwnd, wmNcLButtonDown, htCaption, 0)
	})
}

// RedimensionarConElRaton suelta la captura del ratón y finge un clic nativo
// sobre el borde pedido para redimensionar con el bucle de Windows. Toca Win32
// y va dentro de Dispatch.
func (v *ventanaWebView) RedimensionarConElRaton(borde uintptr) {
	v.vista.Dispatch(func() {
		hwnd := uintptr(v.vista.Window())
		if hwnd == 0 {
			return
		}
		_, _, _ = procReleaseCapture.Call()
		_, _, _ = procSendMessageW.Call(hwnd, wmNcLButtonDown, borde, 0)
	})
}
