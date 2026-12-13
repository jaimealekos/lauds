// Atajo global configurable para mostrar u ocultar la ventana del .exe.
//
// El atajo se registra con RegisterHotKey en el hilo de la interfaz y llega a
// procVentana como WM_HOTKEY. El parser (analizarAtajo) y la decisión de qué
// hacer al pulsarlo (decisionAtajo) son puros, para poder probarlos sin
// pantalla; el estado del registro vive solo en el hilo de la interfaz.
package main

import (
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/sys/windows"
)

// Identificador del atajo, mensaje de Win32 y bits de los modificadores. El id
// 2 no choca con ningún otro RegisterHotKey de la carcasa.
const (
	idAtajoVentana = 2
	wmHotKey       = 0x0312

	modAlt      = 0x0001
	modControl  = 0x0002
	modShift    = 0x0004
	modWin      = 0x0008
	modNoRepeat = 0x4000
)

// Funciones de user32 que no están en golang.org/x/sys.
var (
	procRegisterHotKey      = windows.NewLazySystemDLL("user32.dll").NewProc("RegisterHotKey")
	procUnregisterHotKey    = windows.NewLazySystemDLL("user32.dll").NewProc("UnregisterHotKey")
	procGetForegroundWindow = windows.NewLazySystemDLL("user32.dll").NewProc("GetForegroundWindow")
)

// Estado del atajo registrado. Solo lo toca el hilo de la interfaz.
var (
	atajoPuesto bool
	atajoMods   uintptr
	atajoTecla  uintptr
)

// formatoAtajo es el mismo texto que da el servidor, para que el error diga cómo
// corregirlo.
const formatoAtajo = "usa Ctrl, Alt, Shift o Win con una letra, un número o una tecla de F1 a F24"

// analizarAtajo traduce el texto del ajuste a los modificadores de Win32 y al
// código de tecla virtual. Vacío es 0, 0, nil (sin atajo). Misma gramática que
// el servidor: uno o más modificadores sin repetir y una única tecla.
func analizarAtajo(texto string) (uintptr, uintptr, error) {
	texto = strings.TrimSpace(texto)
	if texto == "" {
		return 0, 0, nil
	}
	partes := strings.Split(texto, "+")
	if len(partes) < 2 {
		return 0, 0, fmt.Errorf("atajo «%s» no válido: %s", texto, formatoAtajo)
	}
	tecla, ok := teclaVirtual(partes[len(partes)-1])
	if !ok {
		return 0, 0, fmt.Errorf("atajo «%s» no válido: %s", texto, formatoAtajo)
	}
	var modificadores uintptr
	vistos := make(map[string]bool, len(partes)-1)
	for _, parte := range partes[:len(partes)-1] {
		var canon string
		var bit uintptr
		switch strings.ToLower(strings.TrimSpace(parte)) {
		case "ctrl", "control":
			canon, bit = "ctrl", modControl
		case "alt":
			canon, bit = "alt", modAlt
		case "shift":
			canon, bit = "shift", modShift
		case "win", "windows":
			canon, bit = "win", modWin
		default:
			return 0, 0, fmt.Errorf("atajo «%s» no válido: %s", texto, formatoAtajo)
		}
		if vistos[canon] {
			return 0, 0, fmt.Errorf("atajo «%s» no válido: %s", texto, formatoAtajo)
		}
		vistos[canon] = true
		modificadores |= bit
	}
	return modificadores, tecla, nil
}

// teclaVirtual traduce una tecla a su código virtual de Win32: letra o dígito
// ASCII y F1-F24 (0x70 + n - 1).
func teclaVirtual(texto string) (uintptr, bool) {
	texto = strings.TrimSpace(texto)
	if len(texto) == 1 {
		c := texto[0]
		if c >= 'a' && c <= 'z' {
			c -= 'a' - 'A'
		}
		if (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			return uintptr(c), true
		}
		return 0, false
	}
	if len(texto) >= 2 && (texto[0] == 'F' || texto[0] == 'f') {
		n, err := strconv.Atoi(texto[1:])
		if err == nil && n >= 1 && n <= 24 {
			return uintptr(0x70 + n - 1), true
		}
	}
	return 0, false
}

// accionAtajo es lo que se hace al pulsar el atajo.
type accionAtajo int

const (
	atajoMinimizar accionAtajo = iota
	atajoOcultar
	atajoMostrar
)

// decisionAtajo dice qué hacer cuando llega WM_HOTKEY: si la ventana no está en
// primer plano, mostrarla; si lo está, esconderla con la bandeja puesta y
// minimizarla sin ella. Es pura para poder probarla sin pantalla.
func decisionAtajo(enPrimerPlano, bandejaPuesta bool) accionAtajo {
	if !enPrimerPlano {
		return atajoMostrar
	}
	if bandejaPuesta {
		return atajoOcultar
	}
	return atajoMinimizar
}

// AtajoVentana aplica el atajo global de la ventana. Con ventanaActiva a nil
// avisa de que todavía no hay ventana, igual que SiempreEncima.
func AtajoVentana(texto string) error {
	if ventanaActiva == nil {
		return fmt.Errorf("todavía no hay ventana abierta y no se puede poner el atajo de la ventana")
	}
	return ventanaActiva.PonerAtajo(texto)
}

// registrarAtajo pone el atajo en la ventana y recuerda si quedó puesto. Si
// Windows lo rechaza, repone el anterior para no dejar la ventana sin ninguno.
// Tiene que correr en el hilo de la interfaz.
func registrarAtajo(hwnd uintptr, texto string) error {
	modificadores, tecla, err := analizarAtajo(texto)
	if err != nil {
		return err
	}
	if atajoPuesto && modificadores == atajoMods && tecla == atajoTecla {
		return nil
	}
	anterioresMods, anterioresTecla := atajoMods, atajoTecla
	anteriorPuesto := atajoPuesto
	if atajoPuesto {
		_, _, _ = procUnregisterHotKey.Call(hwnd, idAtajoVentana)
		atajoPuesto = false
	}
	if modificadores == 0 && tecla == 0 {
		atajoMods, atajoTecla = 0, 0
		return nil
	}
	ok, _, _ := procRegisterHotKey.Call(hwnd, idAtajoVentana, modificadores|modNoRepeat, tecla)
	if ok == 0 {
		if anteriorPuesto {
			if repuesto, _, _ := procRegisterHotKey.Call(hwnd, idAtajoVentana, anterioresMods|modNoRepeat, anterioresTecla); repuesto != 0 {
				atajoPuesto = true
				atajoMods, atajoTecla = anterioresMods, anterioresTecla
			} else {
				atajoMods, atajoTecla = 0, 0
			}
		}
		return fmt.Errorf("Windows no aceptó el atajo «%s»: puede que otra aplicación lo esté usando; elige otra combinación", texto)
	}
	atajoPuesto = true
	atajoMods, atajoTecla = modificadores, tecla
	return nil
}

// atenderAtajo ejecuta lo que toca al recibir WM_HOTKEY del atajo de la
// ventana. Corre en el hilo de la interfaz, dentro de procVentana.
func atenderAtajo(hwnd uintptr) {
	primero, _, _ := procGetForegroundWindow.Call()
	switch decisionAtajo(primero == hwnd, bandejaPuesta) {
	case atajoMostrar:
		mostrarVentana(hwnd)
	case atajoOcultar:
		_, _, _ = procShowWindow.Call(hwnd, swHide)
	case atajoMinimizar:
		_, _, _ = procShowWindow.Call(hwnd, swMinimize)
	}
}
