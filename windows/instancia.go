// Instancia única del ejecutable de lauds.
//
// El .exe vive en una carpeta compartida con otra máquina, pero un mutex con
// prefijo «Local\» es de la sesión de Windows, así que solo impide una segunda
// copia en la misma sesión. La copia que llega la segunda avisa a la primera con
// un mensaje registrado y sale sin abrir ventana.
package main

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// nombreMutexInstancia es el nombre fijo del mutex. «Local\» lo limita a la
// sesión de Windows actual.
const nombreMutexInstancia = `Local\lauds-carcasa`

// nombreMensajeMostrar es el nombre con el que se registra el mensaje que la
// segunda copia difunde para que la primera se ponga delante.
const nombreMensajeMostrar = "lauds-mostrar"

// asfwAny es el valor de AllowSetForegroundWindow que deja a cualquier proceso
// pasar al primer plano; la primera copia lo necesita para ponerse delante.
const asfwAny = ^uint32(0)

// hwndBroadcast es el destino de PostMessage que llega a todas las ventanas de
// primer nivel.
const hwndBroadcast = 0xFFFF

var (
	procAllowSetForegroundWindow = windows.NewLazySystemDLL("user32.dll").NewProc("AllowSetForegroundWindow")

	// procCreateMutexW se llama a mano: windows.CreateMutex de x/sys solo
	// devuelve error si el handle es 0 y se traga ERROR_ALREADY_EXISTS, que
	// llega con un handle válido.
	procCreateMutexW = windows.NewLazySystemDLL("kernel32.dll").NewProc("CreateMutexW")

	// msgMostrar es el mensaje registrado que atiende procVentana. Vale 0 hasta
	// que tomarInstancia lo registra.
	msgMostrar uintptr

	// handleMutexInstancia es el mutex de esta copia. Se cierra al terminar la
	// ventana, antes de parar el servidor, para que reabrir en ese hueco no
	// salga sin ventana.
	handleMutexInstancia windows.Handle
)

// crearMutex crea (o abre, si ya existe) el mutex con nombre y dice si ya
// existía, es decir, si otra copia lo creó antes. Guarda el handle para poder
// soltarlo al cerrar la ventana.
func crearMutex(nombre string) (yaExistia bool, err error) {
	nombreUTF16, err := windows.UTF16PtrFromString(nombre)
	if err != nil {
		return false, fmt.Errorf("no se pudo preparar el nombre del mutex «%s»: %w", nombre, err)
	}
	handle, _, errLlamada := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(nombreUTF16)))
	if handle == 0 {
		return false, fmt.Errorf("no se pudo crear el mutex «%s» que evita abrir lauds dos veces: %w; cierra otras copias de lauds y vuelve a abrirlo", nombre, errLlamada)
	}
	handleMutexInstancia = windows.Handle(handle)
	return errLlamada == windows.ERROR_ALREADY_EXISTS, nil
}

// liberarInstancia cierra el mutex de esta copia. Es idempotente: el handle se
// pone a cero al cerrarlo, así que llamarlo dos veces no hace daño.
func liberarInstancia() {
	if handleMutexInstancia == 0 {
		return
	}
	_ = windows.CloseHandle(handleMutexInstancia)
	handleMutexInstancia = 0
}

// registrarMensajeMostrar registra una sola vez el mensaje de «ponte delante».
// Tiene que correr antes de subclasificar la ventana para que procVentana lo
// conozca.
func registrarMensajeMostrar() error {
	nombre, err := windows.UTF16PtrFromString(nombreMensajeMostrar)
	if err != nil {
		return fmt.Errorf("no se pudo preparar el nombre del mensaje «%s»: %w", nombreMensajeMostrar, err)
	}
	mensaje, _, errLlamada := procRegisterWindowMsg.Call(uintptr(unsafe.Pointer(nombre)))
	if mensaje == 0 {
		return fmt.Errorf("Windows no registró el mensaje «%s»: %w; cierra otras copias de lauds y vuelve a abrirlo", nombreMensajeMostrar, errLlamada)
	}
	msgMostrar = mensaje
	return nil
}

// tomarInstancia registra el mensaje y crea el mutex. Devuelve true si esta es
// la primera copia. Si ya había otra, la avisa para que se ponga delante y
// devuelve false: quien llama debe salir sin abrir ventana.
func tomarInstancia() (primera bool, err error) {
	if err := registrarMensajeMostrar(); err != nil {
		return false, err
	}
	yaExistia, err := crearMutex(nombreMutexInstancia)
	if err != nil {
		return false, err
	}
	if yaExistia {
		avisarPrimeraInstancia()
		return false, nil
	}
	return true, nil
}

// avisarPrimeraInstancia le da permiso a la primera copia para pasar al primer
// plano y le difunde el mensaje de mostrarse. Si falla no hay nada que hacer:
// la segunda copia sale igualmente.
func avisarPrimeraInstancia() {
	_, _, _ = procAllowSetForegroundWindow.Call(uintptr(asfwAny))
	_, _, _ = procPostMessageW.Call(hwndBroadcast, msgMostrar, 0, 0)
}
