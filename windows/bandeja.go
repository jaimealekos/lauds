// Icono de lauds en el área de notificación de Windows (la bandeja del
// sistema). Es la parte de la carcasa que atiende la opción «Funcionar en la
// bandeja del sistema»: con la opción puesta, cerrar la ventana la oculta en
// vez de terminar —la música sigue sonando— y el icono sirve para volver a
// mostrarla y para salir de verdad.
//
// Todo lo que toca Win32 va dentro del hilo de la interfaz (el Dispatch de la
// ventana); las decisiones puras (ocultar o cerrar, alternar visibilidad y los
// textos del menú) viven aparte para poder comprobarlas sin pantalla.
package main

import (
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Identificador y mensajes del icono. Solo hay un icono, así que su id es fijo.
const (
	bandejaId = 1

	// Mensaje con el que Shell_NotifyIcon avisa a la ventana de lo que pasa
	// con el icono: por lParam llega el mensaje del ratón. WM_APP+1 no choca
	// con los mensajes que ya usa go-webview2 para su cola de Dispatch (WM_APP).
	mensajeBandeja = 0x8000 + 1

	wmLButtonUp = 0x0202
	wmRButtonUp = 0x0205
	wmNull      = 0x0000
)

// Banderas de Shell_NotifyIcon, del icono y del menú del icono. Se dan nombre
// para que no queden números sueltos por el código.
const (
	nimAdd    = 0
	nimDelete = 2

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004

	idMenuAbrir = 1
	idMenuSalir = 2

	mfString        = 0x00000000
	tpmBotonDerecho = 0x00000002
	tpmNoNotify     = 0x00000080
	tpmReturnCmd    = 0x00000100

	// LoadImageW con IMAGE_ICON y LR_SHARED: carga la imagen del icono del
	// ejecutable al tamaño de icono pequeño de la bandeja. Las métricas
	// (SM_CXSMICON y SM_CYSMICON) las devuelve GetSystemMetrics.
	imagenIcono = 1
	lrShared    = 0x00008000
	smCxSmIcon  = 49
	smCySmIcon  = 50
)

// Funciones de shell32, user32 y kernel32 que no están en golang.org/x/sys y
// que se cargan con la parte de x/sys/windows que ya es dependencia.
var (
	procShellNotifyIconW = windows.NewLazySystemDLL("shell32.dll").NewProc("Shell_NotifyIconW")

	procLoadImageW          = windows.NewLazySystemDLL("user32.dll").NewProc("LoadImageW")
	procCreatePopupMenu     = windows.NewLazySystemDLL("user32.dll").NewProc("CreatePopupMenu")
	procAppendMenuW         = windows.NewLazySystemDLL("user32.dll").NewProc("AppendMenuW")
	procTrackPopupMenu      = windows.NewLazySystemDLL("user32.dll").NewProc("TrackPopupMenu")
	procDestroyMenu         = windows.NewLazySystemDLL("user32.dll").NewProc("DestroyMenu")
	procGetCursorPos        = windows.NewLazySystemDLL("user32.dll").NewProc("GetCursorPos")
	procSetForegroundWindow = windows.NewLazySystemDLL("user32.dll").NewProc("SetForegroundWindow")
	procIsWindowVisible     = windows.NewLazySystemDLL("user32.dll").NewProc("IsWindowVisible")
	procIsIconic            = windows.NewLazySystemDLL("user32.dll").NewProc("IsIconic")
	procPostMessageW        = windows.NewLazySystemDLL("user32.dll").NewProc("PostMessageW")
	procRegisterWindowMsg   = windows.NewLazySystemDLL("user32.dll").NewProc("RegisterWindowMessageW")

	procGetModuleHandleW = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW")
)

// swHide y swShow son los comandos de ShowWindow: ocultar sin destruir la
// ventana —lo que deja la música sonando— y volver a enseñarla en su estado.
const (
	swHide = 0
	swShow = 5
)

// origenCierre dice de dónde viene un cierre. La X de la barra de lauds,
// Alt+F4 y WM_CLOSE son cierres de ventana, que con la bandeja puesta ocultan;
// Ctrl+Q (la acción «salir») cierra la aplicación de verdad.
type origenCierre int

const (
	cierreVentana    origenCierre = iota // X, Alt+F4, WM_CLOSE
	cierreAplicacion                     // Ctrl+Q y el «Salir» del menú del icono
)

// datosBandeja es la NOTIFYICONDATAW de Win32 hasta dwInfoFlags: los campos que
// hacen falta para añadir el icono con mensaje, icono y tooltip. El tamaño que
// se le pasa a Windows es el de esta estructura, que coincide con el de la
// versión 2 de la API en cada arquitectura.
type datosBandeja struct {
	CbSize           uint32
	Hwnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
}

// bandeja es el icono de la ventana: guarda el HWND al que Windows manda los
// avisos, los textos del menú (ya en el idioma que decidió IdiomaDeWindows al
// crearlo) y las dos acciones que puede pedir el usuario.
type bandeja struct {
	hwnd           uintptr
	textoAbrir     string
	textoSalir     string
	mostrarOcultar func()
	mostrar        func()
	salir          func()
}

// bandejaActual es la bandeja que ha pedido la página, o nil si la opción está
// apagada. bandejaPuesta dice si el icono llegó a entrar de verdad en el área
// de notificación: si NIM_ADD falla (por ejemplo, porque el Explorador aún no
// está listo) la bandeja se queda pedida pero no puesta, y se reintenta con el
// mensaje TaskbarCreated. La decisión de ocultar al cerrar mira bandejaPuesta,
// no bandejaActual: sin icono, ocultar la ventana la dejaría inalcanzable.
var (
	bandejaActual *bandeja
	bandejaPuesta bool
)

// mensajeTaskbarCreated es el mensaje que Windows registra y difunde cuando el
// Explorador arranca o se reinicia. Si vale 0, no se pudo registrar y no hay
// nada que atender. Se registra una sola vez, al crear el primer icono.
var mensajeTaskbarCreated uintptr

// debeOcultarAlCerrar decide si un cierre de ventana (botón X, Alt+F4,
// WM_CLOSE) se convierte en ocultar. Solo se oculta si el icono está puesto de
// verdad y el origen es un cierre de ventana: Ctrl+Q y el «Salir» del menú
// cierran la aplicación. Es pura para poder comprobarla sin pantalla.
func debeOcultarAlCerrar(bandejaPuesta bool, origen origenCierre) bool {
	return bandejaPuesta && origen == cierreVentana
}

// debeEsconderTrasArrancar decide si, cuando la página pide la bandeja, la
// ventana abierta minimizada por --minimizado se oculta en ella en vez de
// quedarse en la barra de tareas. Solo si el icono está puesto y la ventana
// sigue minimizada: si el usuario ya la abrió, no se toca. Es pura para poder
// comprobarla sin pantalla.
func debeEsconderTrasArrancar(minimizadaDeArranque, bandejaPuesta, iconica bool) bool {
	return minimizadaDeArranque && bandejaPuesta && iconica
}

// siguienteVisible invierte la visibilidad de la ventana: el clic izquierdo del
// icono muestra la oculta y oculta la visible. Es pura para poder comprobarlo
// sin pantalla.
func siguienteVisible(visible bool) bool {
	return !visible
}

// etiquetasMenuBandeja devuelve los dos textos del menú del icono en el idioma
// de la carcasa. Es pura y vive aparte para poder comprobar los dos idiomas sin
// abrir nada.
func etiquetasMenuBandeja(idioma string) (abrir, salir string) {
	if idioma == IdiomaEspanol {
		return "Abrir", "Salir"
	}
	return "Open", "Exit"
}

// ponerBandeja enciende o apaga la bandeja según lo pedido. Lo llama el puente
// de la página cuando cambia la opción, así que se puede alternar en caliente
// sin reiniciar. Si el icono no llega a entrar, se queda pedido y TaskbarCreated
// lo reintenta. Tiene que correr en el hilo de la interfaz.
func ponerBandeja(hwnd uintptr, activo bool, mostrarOcultar, mostrar, salir func()) {
	if !activo {
		quitarBandeja()
		return
	}
	if bandejaActual == nil {
		registrarTaskbarCreated()
		abrir, cerrar := etiquetasMenuBandeja(IdiomaDeWindows())
		bandejaActual = &bandeja{
			hwnd:           hwnd,
			textoAbrir:     abrir,
			textoSalir:     cerrar,
			mostrarOcultar: mostrarOcultar,
			mostrar:        mostrar,
			salir:          salir,
		}
	}
	if !bandejaPuesta {
		bandejaPuesta = colocarIcono(bandejaActual, true)
	}
}

// quitarBandeja borra el icono del área de notificación y olvida su estado. Se
// llama al desactivar la opción y siempre al salir.
func quitarBandeja() {
	if bandejaActual != nil && bandejaPuesta {
		borrarIcono(bandejaActual)
	}
	bandejaActual = nil
	bandejaPuesta = false
}

// registrarTaskbarCreated registra el mensaje que avisa de que el Explorador ha
// arrancado o se ha reiniciado, para volver a poner el icono.
func registrarTaskbarCreated() {
	if mensajeTaskbarCreated != 0 {
		return
	}
	nombre, err := windows.UTF16PtrFromString("TaskbarCreated")
	if err != nil {
		fmt.Fprintf(os.Stderr, "no se pudo preparar el registro del mensaje «TaskbarCreated»: %v\n", err)
		return
	}
	mensaje, _, _ := procRegisterWindowMsg.Call(uintptr(unsafe.Pointer(nombre)))
	if mensaje == 0 {
		fmt.Fprintln(os.Stderr, "Windows no registró el mensaje «TaskbarCreated»: si el Explorador se reinicia, el icono de lauds no se repondrá")
		return
	}
	mensajeTaskbarCreated = mensaje
}

// colocarIcono hace la llamada de Shell_NotifyIcon para añadir o borrar el
// icono de la bandeja. Devuelve false si Windows la rechaza.
func colocarIcono(b *bandeja, alta bool) bool {
	datos := datosBandeja{
		CbSize:           uint32(unsafe.Sizeof(datosBandeja{})),
		Hwnd:             b.hwnd,
		UID:              bandejaId,
		UFlags:           nifMessage | nifIcon | nifTip,
		UCallbackMessage: mensajeBandeja,
		HIcon:            iconoDelEjecutable(),
	}
	copiarUTF16(datos.SzTip[:], tituloVentana)
	accion := uintptr(nimDelete)
	if alta {
		accion = nimAdd
	}
	ok, _, _ := procShellNotifyIconW.Call(accion, uintptr(unsafe.Pointer(&datos)))
	if ok == 0 {
		if alta {
			fmt.Fprintln(os.Stderr, "no se pudo poner el icono de lauds en la bandeja del sistema: Windows rechazó Shell_NotifyIconW")
		}
		return false
	}
	return true
}

// borrarIcono quita el icono del área de notificación (NIM_DELETE), que es la
// forma de no dejar un icono huérfano al salir.
func borrarIcono(b *bandeja) {
	colocarIcono(b, false)
}

// iconoDelEjecutable carga una imagen del icono del propio .exe (el grupo 1 que
// genera rsrc) al tamaño del icono pequeño de la bandeja, para que sea el mismo
// que el de la ventana y la barra de tareas. Devuelve 0 si el .exe no lleva
// icono, y entonces Windows enseña un hueco: es lo esperado mientras no exista
// windows-empaquetado.
func iconoDelEjecutable() uintptr {
	instancia, _, _ := procGetModuleHandleW.Call(0)
	ancho, _, _ := procGetSystemMetrics.Call(smCxSmIcon)
	alto, _, _ := procGetSystemMetrics.Call(smCySmIcon)
	icono, _, _ := procLoadImageW.Call(instancia, iconoVentana, imagenIcono, ancho, alto, lrShared)
	return icono
}

// copiarUTF16 copia una cadena a un buffer UTF-16 como el de la NOTIFYICONDATA,
// que Windows espera terminado en cero y truncado al ancho del campo.
func copiarUTF16(destino []uint16, texto string) {
	codigos, err := windows.UTF16FromString(texto)
	if err != nil {
		fmt.Fprintf(os.Stderr, "no se pudo convertir «%s» a UTF-16 para el tooltip de la bandeja: %v\n", texto, err)
		return
	}
	if len(codigos) > len(destino) {
		codigos = codigos[:len(destino)]
		codigos[len(codigos)-1] = 0
	}
	copy(destino, codigos)
}

// atender procesa el aviso que manda Windows al icono. lParam lleva el mensaje
// del ratón; el clic izquierdo alterna la visibilidad y el derecho abre el
// menú. Cualquier otra cosa no hace nada (el doble clic no cuenta aparte, para
// no alternar tres veces).
func (b *bandeja) atender(lParam uintptr) {
	switch uint32(lParam) & 0xFFFF {
	case wmLButtonUp:
		if b.mostrarOcultar != nil {
			b.mostrarOcultar()
		}
	case wmRButtonUp:
		b.menu()
	}
}

// reponer vuelve a añadir el icono. Se llama con TaskbarCreated, que es cuando
// el Explorador se reinicia y se lleva por delante los iconos; también reintenta
// el alta si la primera vez falló.
func (b *bandeja) reponer() {
	bandejaPuesta = colocarIcono(b, true)
}

// menu abre el menú emergente del icono con «Abrir» y «Salir» y ejecuta lo que
// elija el usuario. Se llama desde el procedimiento de ventana, ya en el hilo
// de la interfaz. TrackPopupMenu devuelve el comando elegido (TPM_RETURNCMD),
// así que no hay que atender WM_COMMAND.
func (b *bandeja) menu() {
	menu := crearMenu(b.textoAbrir, b.textoSalir)
	if menu == 0 {
		return
	}
	defer procDestroyMenu.Call(menu)

	// Windows exige poner la ventana en primer plano antes de abrir el menú;
	// sin ello el menú se queda abierto al hacer clic fuera.
	_, _, _ = procSetForegroundWindow.Call(b.hwnd)
	var posicion punto
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&posicion)))
	comando, _, _ := procTrackPopupMenu.Call(menu, tpmBotonDerecho|tpmNoNotify|tpmReturnCmd,
		uintptr(posicion.X), uintptr(posicion.Y), 0, b.hwnd, 0)
	_, _, _ = procPostMessageW.Call(b.hwnd, wmNull, 0, 0)

	switch comando {
	case idMenuAbrir:
		if b.mostrar != nil {
			b.mostrar()
		}
	case idMenuSalir:
		if b.salir != nil {
			b.salir()
		}
	}
}

// crearMenu arma el menú emergente del icono con los dos textos recibidos. Es
// pura respecto a Windows en el sentido de que solo construye; abre y cierra
// quien la llama.
func crearMenu(textoAbrir, textoSalir string) uintptr {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return 0
	}
	abrir, err := windows.UTF16PtrFromString(textoAbrir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "no se pudo preparar el texto «%s» del menú de la bandeja: %v\n", textoAbrir, err)
		procDestroyMenu.Call(menu)
		return 0
	}
	salir, err := windows.UTF16PtrFromString(textoSalir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "no se pudo preparar el texto «%s» del menú de la bandeja: %v\n", textoSalir, err)
		procDestroyMenu.Call(menu)
		return 0
	}
	_, _, _ = procAppendMenuW.Call(menu, mfString, idMenuAbrir, uintptr(unsafe.Pointer(abrir)))
	_, _, _ = procAppendMenuW.Call(menu, mfString, idMenuSalir, uintptr(unsafe.Pointer(salir)))
	return menu
}

// ventanaVisible dice si la ventana se está viendo de verdad. Una ventana
// minimizada cuenta como no visible: con el clic izquierdo del icono lo que
// toca es restaurarla y traerla al frente, no volver a ocultarla. Se pregunta a
// Windows en vez de guardar un estado propio, que se desincronizaría con lo que
// hace el usuario por fuera (Win+M, acoplar, etc.).
func ventanaVisible(hwnd uintptr) bool {
	visible, _, _ := procIsWindowVisible.Call(hwnd)
	if visible == 0 {
		return false
	}
	iconica, _, _ := procIsIconic.Call(hwnd)
	return iconica == 0
}

// mostrarVentana trae la ventana al frente: si está minimizada la restaura y si
// solo estaba oculta la vuelve a enseñar. No la desmaximiza: ShowWindow con
// SW_SHOW respeta la colocación que Windows tenga guardada.
func mostrarVentana(hwnd uintptr) {
	iconica, _, _ := procIsIconic.Call(hwnd)
	if iconica != 0 {
		_, _, _ = procShowWindow.Call(hwnd, swRestore)
	} else {
		_, _, _ = procShowWindow.Call(hwnd, swShow)
	}
	_, _, _ = procSetForegroundWindow.Call(hwnd)
}

// PonerBandeja pone o quita el icono de la bandeja del sistema. Es la acción
// que pide el puente de la página al cambiar la opción; se puede alternar en
// caliente sin reiniciar. Toca Win32, así que va dentro de Dispatch.
func (v *ventanaWebView) PonerBandeja(activo bool) {
	v.vista.Dispatch(func() {
		hwnd := uintptr(v.vista.Window())
		if hwnd == 0 {
			return
		}
		ponerBandeja(hwnd, activo, v.alternarVisibilidad, v.mostrarVentana, v.Salir)
		v.esconderTrasArrancar(hwnd)
	})
}

// esconderTrasArrancar oculta la ventana si se abrió minimizada por el arranque
// y la bandeja ya está puesta. Solo actúa en la primera respuesta de la página
// sobre la bandeja: después, minimizar es cosa del usuario.
func (v *ventanaWebView) esconderTrasArrancar(hwnd uintptr) {
	if !v.minimizadaDeArranque {
		return
	}
	v.minimizadaDeArranque = false
	iconica, _, _ := procIsIconic.Call(hwnd)
	if debeEsconderTrasArrancar(true, bandejaPuesta, iconica != 0) {
		_, _, _ = procShowWindow.Call(hwnd, swHide)
	}
}

// alternarVisibilidad enseña la ventana si estaba oculta (o minimizada) y la
// oculta si estaba viéndose. Es lo que hace el clic izquierdo del icono.
func (v *ventanaWebView) alternarVisibilidad() {
	hwnd := uintptr(v.vista.Window())
	if hwnd == 0 {
		return
	}
	if siguienteVisible(ventanaVisible(hwnd)) {
		mostrarVentana(hwnd)
		return
	}
	_, _, _ = procShowWindow.Call(hwnd, swHide)
}

// mostrarVentana trae la ventana al frente sin alternar: es lo que hace
// «Abrir» del menú del icono.
func (v *ventanaWebView) mostrarVentana() {
	hwnd := uintptr(v.vista.Window())
	if hwnd == 0 {
		return
	}
	mostrarVentana(hwnd)
}

// ocultar esconde la ventana sin destruirla: el cierre de ventana con la
// bandeja puesta pasa por aquí, y es lo que deja la música sonando.
func (v *ventanaWebView) ocultar() {
	v.vista.Dispatch(func() {
		hwnd := uintptr(v.vista.Window())
		if hwnd == 0 {
			return
		}
		_, _, _ = procShowWindow.Call(hwnd, swHide)
	})
}
