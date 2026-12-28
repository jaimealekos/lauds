//go:build windows

// Llamadas Win32 de la pantalla completa del reproductor. La lógica de estado
// vive en pantalla_completa.go; aquí solo se implementa ventanaNativa con
// user32.dll y se engancha el puente de la página.
package main

import (
	"fmt"
	"log"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	// gwlStyle es GWL_STYLE (-16) en complemento a uno, como gwlpWndProc.
	gwlStyle = ^uintptr(15)

	// monitorDefaultToNearest es MONITOR_DEFAULTTONEAREST.
	monitorDefaultToNearest = 2

	// hwndTop es HWND_TOP.
	hwndTop = 0
)

// Funciones de user32.dll para la pantalla completa.
var (
	procGetWindowLongPtrW = windows.NewLazySystemDLL("user32.dll").NewProc("GetWindowLongPtrW")
	procGetWindowRect     = windows.NewLazySystemDLL("user32.dll").NewProc("GetWindowRect")
	procIsZoomed          = windows.NewLazySystemDLL("user32.dll").NewProc("IsZoomed")
	procMonitorFromWindow = windows.NewLazySystemDLL("user32.dll").NewProc("MonitorFromWindow")
	procGetMonitorInfoW   = windows.NewLazySystemDLL("user32.dll").NewProc("GetMonitorInfoW")
)

// infoMonitor es la MONITORINFO de Win32: el rectángulo completo del monitor y
// el área de trabajo. CbSize tiene que valer unsafe.Sizeof antes de llamarla.
type infoMonitor struct {
	CbSize   uint32
	Monitor  rectangulo
	Trabajo  rectangulo
	Banderas uint32
}

// ventanaWin32 implementa ventanaNativa sobre el HWND de la vista. Todos sus
// métodos se llaman dentro de Dispatch, en el hilo de la interfaz.
type ventanaWin32 struct {
	v *ventanaWebView
}

// hwnd devuelve el HWND de la vista, o 0 si todavía no hay ventana.
func (w ventanaWin32) hwnd() uintptr {
	return uintptr(w.v.vista.Window())
}

// obtenerEstilo lee GWL_STYLE de la ventana.
func (w ventanaWin32) obtenerEstilo() (uintptr, error) {
	hwnd := w.hwnd()
	if hwnd == 0 {
		return 0, fmt.Errorf("la ventana aún no tiene HWND")
	}
	estilo, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlStyle)
	if estilo == 0 {
		return 0, fmt.Errorf("GetWindowLongPtrW devolvió un estilo vacío")
	}
	return estilo, nil
}

// fijarEstilo fija GWL_STYLE de la ventana.
func (w ventanaWin32) fijarEstilo(estilo uintptr) error {
	hwnd := w.hwnd()
	if hwnd == 0 {
		return fmt.Errorf("la ventana aún no tiene HWND")
	}
	anterior, _, _ := procSetWindowLongPtrW.Call(hwnd, gwlStyle, estilo)
	if anterior == 0 {
		return fmt.Errorf("SetWindowLongPtrW rechazó el estilo %#x", estilo)
	}
	return nil
}

// obtenerGeometria lee el rectángulo actual de la ventana.
func (w ventanaWin32) obtenerGeometria() (rectangulo, error) {
	hwnd := w.hwnd()
	if hwnd == 0 {
		return rectangulo{}, fmt.Errorf("la ventana aún no tiene HWND")
	}
	var r rectangulo
	if ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r))); ok == 0 {
		return rectangulo{}, fmt.Errorf("GetWindowRect falló")
	}
	return r, nil
}

// estaMaximizada dice si la ventana está maximizada.
func (w ventanaWin32) estaMaximizada() bool {
	hwnd := w.hwnd()
	if hwnd == 0 {
		return false
	}
	ok, _, _ := procIsZoomed.Call(hwnd)
	return ok != 0
}

// rectanguloMonitor devuelve el rectángulo completo del monitor donde está la
// ventana.
func (w ventanaWin32) rectanguloMonitor() (rectangulo, error) {
	hwnd := w.hwnd()
	if hwnd == 0 {
		return rectangulo{}, fmt.Errorf("la ventana aún no tiene HWND")
	}
	monitor, _, _ := procMonitorFromWindow.Call(hwnd, monitorDefaultToNearest)
	if monitor == 0 {
		return rectangulo{}, fmt.Errorf("MonitorFromWindow no encontró monitor")
	}
	info := infoMonitor{CbSize: uint32(unsafe.Sizeof(infoMonitor{}))}
	if ok, _, _ := procGetMonitorInfoW.Call(monitor, uintptr(unsafe.Pointer(&info))); ok == 0 {
		return rectangulo{}, fmt.Errorf("GetMonitorInfoW falló")
	}
	return info.Monitor, nil
}

// ponerEnRectangulo coloca la ventana en el rectángulo recibido, sin borde de
// marco tras el cambio de estilo.
func (w ventanaWin32) ponerEnRectangulo(r rectangulo) error {
	hwnd := w.hwnd()
	if hwnd == 0 {
		return fmt.Errorf("la ventana aún no tiene HWND")
	}
	ancho := uintptr(r.Derecha - r.Izquierda)
	alto := uintptr(r.Abajo - r.Arriba)
	ok, _, _ := procSetWindowPos.Call(hwnd, hwndTop,
		uintptr(r.Izquierda), uintptr(r.Arriba), ancho, alto,
		uintptr(swpFrameChanged|swpShowWindow))
	if ok == 0 {
		return fmt.Errorf("SetWindowPos falló al colocar la ventana en (%d, %d, %d, %d)", r.Izquierda, r.Arriba, ancho, alto)
	}
	return nil
}

// restaurarVentana devuelve el estilo y la geometría guardados y, si estaba
// maximizada, la vuelve a maximizar.
func (w ventanaWin32) restaurarVentana(estilo uintptr, r rectangulo, maximizada bool) error {
	if err := w.fijarEstilo(estilo); err != nil {
		return err
	}
	hwnd := w.hwnd()
	if hwnd == 0 {
		return fmt.Errorf("la ventana aún no tiene HWND")
	}
	ancho := uintptr(r.Derecha - r.Izquierda)
	alto := uintptr(r.Abajo - r.Arriba)
	ok, _, _ := procSetWindowPos.Call(hwnd, hwndTop,
		uintptr(r.Izquierda), uintptr(r.Arriba), ancho, alto,
		uintptr(swpNoZOrder|swpFrameChanged|swpShowWindow))
	if ok == 0 {
		return fmt.Errorf("SetWindowPos falló al restaurar la ventana en (%d, %d, %d, %d)", r.Izquierda, r.Arriba, ancho, alto)
	}
	if maximizada {
		_, _, _ = procShowWindow.Call(hwnd, swMaximize)
	}
	return nil
}

// engancharPantallaCompleta expone ponerPantallaCompleta al JavaScript con el
// nombre del puente.
func (v *ventanaWebView) engancharPantallaCompleta() error {
	if err := v.vista.Bind(nombrePuentePantallaCompleta, func(activar bool) error {
		v.vista.Dispatch(func() {
			v.ponerPantallaCompleta(activar)
		})
		return nil
	}); err != nil {
		return fmt.Errorf("no se pudo inyectar el puente «%s» de la pantalla completa: %w; el reproductor no podrá salir de la ventana", nombrePuentePantallaCompleta, err)
	}
	return nil
}

// ponerPantallaCompleta entra o sale de pantalla completa según pida la
// página. Los errores de Win32 se registran y no rompen la página.
func (v *ventanaWebView) ponerPantallaCompleta(activar bool) {
	if v.pantallaCompleta == nil {
		v.pantallaCompleta = &estadoPantallaCompleta{ventana: ventanaWin32{v: v}}
	}
	var err error
	if activar {
		err = v.pantallaCompleta.entrar()
	} else {
		err = v.pantallaCompleta.salir()
	}
	if err != nil {
		log.Printf("pantalla completa: %v", err)
	}
}
