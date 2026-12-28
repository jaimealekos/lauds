//go:build windows

// Ventana de WebView2 con el espejo local de lauds dentro.
//
// La ventana no enseña la barra de título nativa de Windows: los botones de
// minimizar, maximizar o restaurar y cerrar los pinta el JavaScript inyectado
// en la web (BarraVentanaJS) y llaman al puente laudsVentana. La subclase
// quita WS_CAPTION y recorta la franja de arriba con WM_NCCALCSIZE. También se
// enganchan los puentes de los enlaces externos, la pantalla completa del
// reproductor y el soltar ficheros.
package main

import (
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
)

// Título, icono y nombres de la ventana.
const (
	tituloVentana = "lauds"
	iconoVentana  = 1
	// sondaCarpetaDatos es el fichero de prueba que se crea y se borra antes de
	// entregarle la carpeta a WebView2. Si no se puede escribir, la vista se
	// quedaría colgada sin cuadro de error.
	sondaCarpetaDatos = "lauds-sonda"
)

// Índices y banderas de Win32 que se usan para la subclase y la geometría. Se
// dan nombre para que no queden números sueltos por el código.
const (
	gwlpWndProc = ^uintptr(3) // GWLP_WNDPROC es -4, en complemento a uno para 32 y 64 bits

	swpNoSize       = 0x0001
	swpNoMove       = 0x0002
	swpNoZOrder     = 0x0004
	swpNoActivate   = 0x0010
	swpFrameChanged = 0x0020
	swpShowWindow   = 0x0040

	// Métricas del escritorio virtual, el que abarca todos los monitores. Sus
	// coordenadas pueden ser negativas si hay monitores a la izquierda o encima
	// del principal.
	smXVirtualScreen  = 76
	smYVirtualScreen  = 77
	smCxVirtualScreen = 78
	smCyVirtualScreen = 79

	swMaximize = 3 // showCmd de una ventana maximizada
	swRestore  = 9 // showCmd que restaura una ventana maximizada o minimizada

	// swShowMinimized es el showCmd que GetWindowPlacement devuelve para una
	// ventana minimizada.
	swShowMinimized = 2

	// swShowMinNoActive minimiza la ventana sin darle el foco: es como se abre
	// con --minimizado.
	swShowMinNoActive = 7

	// wpfRestoreToMaximized es la bandera de WINDOWPLACEMENT que dice que una
	// ventana minimizada volverá maximizada al restaurarse.
	wpfRestoreToMaximized = 0x0002

	// WM_CLOSE es el cierre normal de la ventana. Con la bandeja del sistema
	// puesta se convierte en ocultar; el cierre de verdad no pasa por aquí,
	// sino por Terminate.
	wmClose = 0x0010

	// WM_NCCALCSIZE es donde Windows calcula el área de cliente. La subclase lo
	// intercepta para quitar la franja de arriba que reserva el marco.
	wmNcCalcSize = 0x0083

	// WM_ENDSESSION avisa de que Windows va a cerrar la sesión cuando wParam
	// no es cero.
	wmEndSession = 0x0016

	// SPI_GETWORKAREA es la consulta de SystemParametersInfoW que devuelve el
	// área de trabajo: el monitor principal sin la barra de tareas.
	spiGetWorkArea = 0x0030
)

// Funciones de user32.dll que no están en golang.org/x/sys y que se cargan con
// la parte de x/sys/windows que sí es dependencia del proyecto.
var (
	procSetWindowLongPtrW = windows.NewLazySystemDLL("user32.dll").NewProc("SetWindowLongPtrW")
	procSetWindowPos      = windows.NewLazySystemDLL("user32.dll").NewProc("SetWindowPos")
	procGetSystemMetrics  = windows.NewLazySystemDLL("user32.dll").NewProc("GetSystemMetrics")

	procGetWindowPlacement = windows.NewLazySystemDLL("user32.dll").NewProc("GetWindowPlacement")
	procSetWindowPlacement = windows.NewLazySystemDLL("user32.dll").NewProc("SetWindowPlacement")
	procShowWindow         = windows.NewLazySystemDLL("user32.dll").NewProc("ShowWindow")

	procCallWindowProcW = windows.NewLazySystemDLL("user32.dll").NewProc("CallWindowProcW")

	procSystemParametersInfoW = windows.NewLazySystemDLL("user32.dll").NewProc("SystemParametersInfoW")
)

// Subclase de la ventana para atender el icono de la bandeja, el mensaje de
// mostrarse de una segunda instancia y WM_CLOSE. El procedimiento anterior de
// go-webview2 se guarda para devolverle todos los mensajes; el callback de Go
// se crea una sola vez porque NewCallback no libera los que crea.
var (
	procAnteriorVentana uintptr
	callbackVentana     uintptr
	prepararCallback    sync.Once
)

// inicializa la apertura real de la ventana en Windows.
func init() {
	abrirVentana = abrirVentanaWebView
	estadoVentanaActual = func() (EstadoVentana, bool) {
		if ventanaActual == nil {
			return EstadoVentana{}, false
		}
		return ventanaActual.EstadoActual()
	}
}

// punto es el POINT de Win32, con coordenadas que pueden ser negativas.
type punto struct {
	X int32
	Y int32
}

// colocacionVentana es la WINDOWPLACEMENT de Win32: además de la posición
// restaurada guarda si la ventana está maximizada o minimizada. El campo
// Longitud tiene que valer unsafe.Sizeof antes de llamar a GetWindowPlacement.
type colocacionVentana struct {
	Longitud         uint32
	Banderas         uint32
	MostrarComando   uint32
	Minimo           punto
	Maximo           punto
	RectanguloNormal rectangulo
}

// parametrosNcCalcSize es el primer campo de NCCALCSIZE_PARAMS: los tres
// rectángulos que Windows calcula al recolocar el marco. Solo se lee rgrc[0],
// la ventana propuesta; el resto de la estructura no hace falta para quitar la
// franja de arriba.
type parametrosNcCalcSize struct {
	Rgrc [3]rectangulo
}

var ventanaActual *ventanaWebView // la fija abrirVentanaWebView al crear la ventana

// ventanaWebView es la ventana de verdad: envuelve la WebView2 y guarda en
// memoria la última geometría muestreada.
type ventanaWebView struct {
	vista webview2.WebView

	// Última geometría muestreada por la goroutine de estado, protegida por mu
	// porque la escribe el hilo de la interfaz y la lee el arranque al cerrar.
	mu               sync.Mutex
	estadoMuestreado EstadoVentana
	apariencia       string // la elegida en la web; la protege mu
	deDia            bool   // el modo con el que está pintado el fondo; lo protege mu
	hayMuestreo      bool
	detenerMuestreo  chan struct{}
	esperaMuestreo   sync.WaitGroup

	// minimizadaDeArranque dice que la ventana se abrió minimizada por
	// --minimizado y que la bandeja aún no la ha escondido. Solo se toca desde
	// el hilo de la interfaz.
	minimizadaDeArranque bool

	// pantallaCompleta guarda el estado de la pantalla completa del
	// reproductor. Solo se toca desde el hilo de la interfaz.
	pantallaCompleta *estadoPantallaCompleta

	// carga es la fase de la ventana de carga. Solo se toca desde el hilo de la
	// interfaz.
	carga faseCarga
}

// NavegadorJS devuelve el JavaScript que se inyecta en la página para que los
// enlaces externos se abran en el navegador del sistema y no en una ventana de
// WebView2. Un clic (o un clic central) sobre un enlace con target="_blank" —o
// que apunta a otro origen— llama al puente con su URL y se cancela, de modo
// que WebView2 no llegue a pedir una ventana nueva.
func NavegadorJS() string {
	return fmt.Sprintf(plantillaNavegadorJS, nombrePuenteNavegador, nombrePuenteNavegador)
}

// plantillaNavegadorJS lleva el nombre del puente como marcador.
const plantillaNavegadorJS = `(function () {
  // El puente solo existe en la página principal: desde un marco del mismo
  // origen (Descargas) se llama al de arriba.
  var raiz = window;
  try {
    if (window.top.location.origin === location.origin) raiz = window.top;
  } catch (error) { /* marco de otro origen: se queda con su propia ventana */ }
  function anchorDe(nodo) {
    return nodo && nodo.closest ? nodo.closest('a[href]') : null;
  }
  function externa(a) {
    if (!/^https?:\/\//i.test(a.href)) return false;
    return a.target === '_blank' || new URL(a.href).origin !== location.origin;
  }
  function abrirSiExterna(a, evento) {
    if (!a || !externa(a)) return;
    evento.preventDefault();
    raiz.%s(a.href);
  }
  document.addEventListener('click', function (evento) {
    abrirSiExterna(anchorDe(evento.target), evento);
  }, true);
  document.addEventListener('auxclick', function (evento) {
    if (evento.button !== 1) return;
    abrirSiExterna(anchorDe(evento.target), evento);
  }, true);
  window.open = function (destino) {
    if (destino) {
      var enlace = new URL(destino, location.href);
      if (/^https?:$/.test(enlace.protocol)) raiz.%s(enlace.href);
    }
    return null;
  };
})();
`

// SoltarJS devuelve el JavaScript que impide que soltar un fichero o un enlace
// sobre la ventana sustituya la aplicación: sin esto, WebView2 navega hasta lo
// soltado. Escucha en window y en fase de burbuja, así que las zonas de la web
// que aceptan ficheros ya han recibido el evento, y no corta su propagación.
func SoltarJS() string {
	return plantillaSoltarJS
}

const plantillaSoltarJS = `(function () {
  function evitarNavegacion(evento) {
    var tipos = evento.dataTransfer ? Array.from(evento.dataTransfer.types) : [];
    if (tipos.indexOf('Files') !== -1) {
      evento.preventDefault();
    } else if (tipos.indexOf('text/uri-list') !== -1) {
      var destino = evento.target;
      var editable = destino && destino.closest && destino.closest('input, textarea, [contenteditable]');
      if (!editable) evento.preventDefault();
    }
  }
  window.addEventListener('dragover', evitarNavegacion);
  window.addEventListener('drop', evitarNavegacion);
})();
`

// AbrirEnNavegador abre un enlace externo en el navegador por defecto del
// sistema. Solo acepta http y https: cualquier otro esquema (javascript:, file:)
// se rechaza, porque esta función es la que recibe la URL desde la página.
func AbrirEnNavegador(enlace string) error {
	if err := comprobarEnlaceExterno(enlace); err != nil {
		return err
	}
	if err := exec.Command("rundll32", "url.dll,FileProtocolHandler", enlace).Start(); err != nil {
		return fmt.Errorf("no se pudo abrir «%s» en el navegador del sistema: %w", enlace, err)
	}
	return nil
}

// comprobarEnlaceExterno acepta solo enlaces http o https con host.
func comprobarEnlaceExterno(enlace string) error {
	analizada, err := url.Parse(enlace)
	if err != nil || analizada.Host == "" || (analizada.Scheme != "http" && analizada.Scheme != "https") {
		return fmt.Errorf("no se abre «%s» en el navegador: solo valen enlaces http o https con host", enlace)
	}
	return nil
}

// comprobarURLWeb exige una URL http o https con host antes de crear la ventana.
func comprobarURLWeb(u string) error {
	analizada, err := url.Parse(strings.TrimSpace(u))
	if err != nil || analizada.Hostname() == "" || (analizada.Scheme != "http" && analizada.Scheme != "https") {
		return fmt.Errorf("la dirección del espejo «%s» no vale: tiene que ser una dirección http o https con servidor", u)
	}
	return nil
}

// abrirVentanaWebView crea la ventana, recupera la geometría guardada si tiene
// sentido en el escritorio actual, engancha los puentes y navega al espejo o
// enseña la página de caída con el motivo. Devuelve la última geometría
// muestreada y si se llegó a muestrear.
func abrirVentanaWebView(cfg Configuracion, p arranqueVentana) (EstadoVentana, bool, error) {
	if p.Motivo == "" {
		if err := comprobarURLWeb(p.Destino); err != nil {
			return EstadoVentana{}, false, err
		}
	}
	area, hayArea := areaDeTrabajo()
	if hayArea {
		cfg = limitarAlArea(cfg, area)
	}
	if err := prepararDatosWebView(cfg); err != nil {
		return EstadoVentana{}, false, err
	}
	dia := esDeDia(p.Guardado.Apariencia, sistemaDeDia())
	vista, err := crearFueraDePantalla(dia, func() (webview2.WebView, error) { return crearVista(opcionesWebView(cfg)) })
	if err != nil {
		return EstadoVentana{}, false, err
	}
	if vista == nil {
		return EstadoVentana{}, false, fmt.Errorf("no se pudo crear la ventana de WebView2: hace falta el runtime de WebView2, que viene de serie en Windows 11 y se instala desde https://developer.microsoft.com/microsoft-edge/webview2/")
	}
	defer vista.Destroy()

	v := &ventanaWebView{vista: vista, apariencia: p.Guardado.Apariencia, deDia: dia}
	ventanaActual = v
	defer func() { ventanaActual = nil }()
	v.instalarSubclase()
	v.pintarFondo(dia)
	v.quitarBarraEstado()
	if err := v.engancharNavegador(); err != nil {
		return EstadoVentana{}, false, err
	}
	if err := v.engancharApariencia(); err != nil {
		return EstadoVentana{}, false, err
	}
	if err := v.engancharVentana(); err != nil {
		return EstadoVentana{}, false, err
	}
	if err := v.engancharPantallaCompleta(); err != nil {
		return EstadoVentana{}, false, err
	}

	usable := p.HayGuardado && EstadoUsable(p.Guardado, v.escritorioVirtual())
	final := p.Guardado
	if !usable {
		if !hayArea {
			area = v.escritorioVirtual()
		}
		x, y := posicionCentrada(cfg.Ancho, cfg.Alto, area)
		final = EstadoVentana{Ancho: cfg.Ancho, Alto: cfg.Alto, X: x, Y: y}
	}
	// La pantalla de carga solo tiene sentido si la ventana se ve y hay web que cargar.
	if !p.Minimizada && p.Motivo == "" {
		if err := v.prepararCarga(p.Destino); err != nil {
			return EstadoVentana{}, false, err
		}
	}
	vista.SetSize(anchoMinimo, altoMinimo, webview2.HintMin)
	if p.Minimizada {
		// Windows la enseña un instante antes de minimizarla: va recortada del todo.
		vista.Dispatch(func() { v.recortar(rectangulo{}) })
		v.aplicarEstadoMinimizado(final)
		vista.Dispatch(v.quitarRecorte)
	} else {
		v.aplicarEstado(final)
	}
	// La bandeja queda siempre puesta: cerrar la ventana la esconde y el espejo
	// sigue sincronizando. Va después de minimizar para esconderla ya en el
	// icono si se abrió con --minimizado.
	v.activarBandeja()

	vista.Init(GuardaJS(OrigenDe(p.Destino)))
	vista.Init(AparienciaJS(OrigenDe(p.Destino)))
	vista.Init(BarraVentanaJS())
	vista.Init(NavegadorJS())
	vista.Init(SoltarJS())
	vista.Init(PantallaCompletaJS())
	if p.Motivo != "" {
		vista.SetHtml(PaginaCaida(p.Motivo, dia))
	} else {
		vista.Navigate(p.Destino)
	}
	v.muestrearEstado()
	vista.Run()
	v.pararMuestreo()
	// El icono de la bandeja se quita siempre al salir, esté puesto o no.
	quitarBandeja()
	estado, hayEstado := v.EstadoActual()
	return estado, hayEstado, nil
}

// prepararDatosWebView comprueba la carpeta de datos de WebView2 si hay una.
func prepararDatosWebView(cfg Configuracion) error {
	if cfg.DatosWebView == "" {
		return nil
	}
	return prepararCarpetaDatos(cfg.DatosWebView)
}

// prepararCarpetaDatos crea la carpeta de datos de WebView2 y comprueba que se
// puede escribir en ella con un fichero de prueba que se borra al acabar. Sin
// esta comprobación, una carpeta inservible deja la ventana colgada al menos 15
// segundos y sin cuadro de error.
func prepararCarpetaDatos(ruta string) error {
	if err := os.MkdirAll(ruta, 0o755); err != nil {
		return fmt.Errorf("no se pudo preparar la carpeta de datos de WebView2 «%s»: %w. Comprueba que no haya un fichero en su lugar y que tienes permiso para escribir en ella", ruta, err)
	}
	sonda := filepath.Join(ruta, sondaCarpetaDatos)
	if err := os.WriteFile(sonda, nil, 0o644); err != nil {
		return fmt.Errorf("no se pudo escribir en la carpeta de datos de WebView2 «%s»: %w. Comprueba que tienes permiso para escribir en ella", ruta, err)
	}
	if err := os.Remove(sonda); err != nil {
		return fmt.Errorf("no se pudo limpiar la prueba de escritura de la carpeta de datos de WebView2 «%s»: %w", ruta, err)
	}
	return nil
}

// crearVista crea la WebView2 recogiendo cualquier panic de go-webview2.
func crearVista(opciones webview2.WebViewOptions) (webview2.WebView, error) {
	return conRecover(func() webview2.WebView {
		return webview2.NewWithOptions(opciones)
	})
}

// conRecover ejecuta la creación y convierte un panic en un error normal.
func conRecover(crear func() webview2.WebView) (vista webview2.WebView, err error) {
	defer func() {
		if r := recover(); r != nil {
			vista = nil
			err = fmt.Errorf("no se pudo crear la ventana de WebView2: %v. Comprueba que el runtime de WebView2 está instalado y que su carpeta de datos se puede escribir", r)
		}
	}()
	return crear(), nil
}

// opcionesWebView traduce la configuración a las opciones de la vista.
func opcionesWebView(cfg Configuracion) webview2.WebViewOptions {
	return webview2.WebViewOptions{
		Debug:         false,
		AutoFocus:     true,
		DataPath:      cfg.DatosWebView,
		WindowOptions: opcionesVentana(cfg),
	}
}

// opcionesVentana traduce la configuración leída a las opciones con las que se
// crea la ventana.
func opcionesVentana(cfg Configuracion) webview2.WindowOptions {
	return webview2.WindowOptions{
		Title:  tituloVentana,
		Width:  uint(cfg.Ancho),
		Height: uint(cfg.Alto),
		IconId: iconoVentana,
		Center: true,
	}
}

// areaDeTrabajo pregunta a Windows por el área de trabajo del monitor principal.
func areaDeTrabajo() (rectangulo, bool) {
	var area rectangulo
	ok, _, _ := procSystemParametersInfoW.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&area)), 0)
	return area, ok != 0
}

// limitarAlArea recorta el tamaño de lauds.ini para que la ventana
// quepa en el área de trabajo.
func limitarAlArea(cfg Configuracion, area rectangulo) Configuracion {
	cfg.Ancho = min(cfg.Ancho, int(area.Derecha-area.Izquierda))
	cfg.Alto = min(cfg.Alto, int(area.Abajo-area.Arriba))
	return cfg
}

// posicionCentrada devuelve la esquina con la que una ventana de ese tamaño queda
// centrada en el área de trabajo.
func posicionCentrada(ancho, alto int, area rectangulo) (x, y int) {
	x = int(area.Izquierda) + (int(area.Derecha-area.Izquierda)-ancho)/2
	y = int(area.Arriba) + (int(area.Abajo-area.Arriba)-alto)/2
	return x, y
}

// instalarSubclase quita WS_CAPTION del estilo de la ventana conservando el
// marco y los botones nativos, mete procVentana delante del procedimiento de
// go-webview2 y fuerza el recálculo del marco en el mismo Dispatch. Todo corre
// en el hilo de la interfaz.
func (v *ventanaWebView) instalarSubclase() {
	v.vista.Dispatch(func() {
		hwnd := uintptr(v.vista.Window())
		if hwnd == 0 {
			return
		}
		estilo, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlStyle)
		_, _, _ = procSetWindowLongPtrW.Call(hwnd, gwlStyle, quitarBarraTitulo(estilo))
		instalarProcVentana(hwnd)
		_, _, _ = procSetWindowPos.Call(hwnd, 0, 0, 0, 0, 0,
			uintptr(swpNoMove|swpNoSize|swpNoZOrder|swpNoActivate|swpFrameChanged))
	})
}

// engancharNavegador expone AbrirEnNavegador al JavaScript con el nombre del
// puente.
func (v *ventanaWebView) engancharNavegador() error {
	if err := v.vista.Bind(nombrePuenteNavegador, func(enlace string) error { return AbrirEnNavegador(enlace) }); err != nil {
		return fmt.Errorf("no se pudo inyectar el puente «%s» de los enlaces externos: %w; sin ese puente los enlaces externos no se abrirán en el navegador del sistema", nombrePuenteNavegador, err)
	}
	return nil
}

// aplicarEstadoMinimizado coloca la ventana en la geometría guardada y la deja
// minimizada sin foco en un solo SetWindowPlacement; si la geometría era
// maximizada, al restaurarla volverá maximizada.
func (v *ventanaWebView) aplicarEstadoMinimizado(e EstadoVentana) {
	v.vista.Dispatch(func() {
		hwnd := uintptr(v.vista.Window())
		if hwnd == 0 {
			return
		}
		v.minimizadaDeArranque = true
		colocacion := colocacionVentana{
			MostrarComando: swShowMinNoActive,
			RectanguloNormal: rectangulo{
				Izquierda: int32(e.X),
				Arriba:    int32(e.Y),
				Derecha:   int32(e.X + e.Ancho),
				Abajo:     int32(e.Y + e.Alto),
			},
		}
		colocacion.Longitud = uint32(unsafe.Sizeof(colocacion))
		if e.Maximizada {
			colocacion.Banderas = wpfRestoreToMaximized
		}
		_, _, _ = procSetWindowPlacement.Call(hwnd, uintptr(unsafe.Pointer(&colocacion)))
	})
}

// pausaCierreJS pausa todo el audio y el vídeo de la página antes de destruir
// la vista: el servidor local corta el streaming al salir, pero WebView2 puede
// seguir sonando con lo que ya tiene en memoria.
const pausaCierreJS = `document.querySelectorAll('audio, video').forEach(function (medio) { medio.pause(); });`

// prepararCierre pausa el audio de la página y esconde la ventana antes de
// destruir la vista: el cierre de verdad (Salir) no debe dejar sonando ni un
// instante la ventana que se va.
func (v *ventanaWebView) prepararCierre() {
	v.vista.Eval(pausaCierreJS)
	v.vista.Dispatch(func() {
		hwnd := uintptr(v.vista.Window())
		if hwnd == 0 {
			return
		}
		_, _, _ = procShowWindow.Call(hwnd, swHide)
	})
}

// Salir cierra la aplicación de verdad: es lo que hace «Salir» en el menú del
// icono de la bandeja.
func (v *ventanaWebView) Salir() {
	v.prepararCierre()
	v.vista.Terminate()
}

// instalarProcVentana mete procVentana delante del procedimiento de go-webview2
// y guarda este para devolverle todos los mensajes.
func instalarProcVentana(hwnd uintptr) {
	prepararCallback.Do(func() {
		callbackVentana = windows.NewCallback(procVentana)
	})
	anterior, _, _ := procSetWindowLongPtrW.Call(hwnd, gwlpWndProc, callbackVentana)
	procAnteriorVentana = anterior
}

// procVentana es la subclase que atiende el icono de la bandeja, el mensaje de
// mostrarse de una segunda instancia, WM_CLOSE y WM_NCCALCSIZE. Con
// WM_NCCALCSIZE y wParam distinto de cero, lParam apunta a NCCALCSIZE_PARAMS:
// se lee el borde de arriba que propone Windows, se le deja calcular a su
// procedimiento y, según el estilo, se sube el área de cliente hasta el borde
// de la ventana.
func procVentana(hwnd, msg, wParam, lParam uintptr) uintptr {
	if mensajeTaskbarCreated != 0 && msg == mensajeTaskbarCreated {
		if bandejaActual != nil {
			bandejaActual.reponer()
		}
		return 0
	}
	if msgMostrar != 0 && msg == msgMostrar {
		mostrarVentana(hwnd)
		return 0
	}
	if bandejaPuesta && msg == mensajeBandeja {
		bandejaActual.atender(lParam)
		return 0
	}
	if msg == wmEndSession && wParam != 0 {
		if ventanaActual != nil {
			ventanaActual.muestrearAhora()
		}
		if alTerminarSesion != nil {
			alTerminarSesion()
		}
		return 0
	}
	if msg == wmClose {
		if debeOcultarAlCerrar(bandejaPuesta, cierreVentana) {
			if ventanaActual != nil {
				ventanaActual.muestrearAhora()
			}
			_, _, _ = procShowWindow.Call(hwnd, swHide)
			if guardarEstadoVentana != nil {
				guardarEstadoVentana()
			}
			return 0
		}
		// Ya en el hilo de la interfaz: se oculta aquí mismo, porque el
		// Dispatch de prepararCierre llegaría con la ventana ya destruida.
		_, _, _ = procShowWindow.Call(hwnd, swHide)
		if ventanaActual != nil {
			ventanaActual.prepararCierre()
		}
	}
	if msg == wmNcCalcSize && wParam != 0 {
		// lParam es la dirección de NCCALCSIZE_PARAMS que manda Windows; se
		// construye el puntero con unsafe.Add para no convertir un uintptr
		// suelto a unsafe.Pointer, que go vet marca como posible error.
		parametros := (*parametrosNcCalcSize)(unsafe.Add(unsafe.Pointer(nil), lParam))
		arribaVentana := parametros.Rgrc[0].Arriba
		resultado, _, _ := procCallWindowProcW.Call(procAnteriorVentana, hwnd, msg, wParam, lParam)
		estilo, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlStyle)
		parametros.Rgrc[0].Arriba = arribaAreaCliente(arribaVentana, parametros.Rgrc[0].Arriba, estilo)
		return resultado
	}
	resultado, _, _ := procCallWindowProcW.Call(procAnteriorVentana, hwnd, msg, wParam, lParam)
	return resultado
}

// escritorioVirtual devuelve el rectángulo que abarcan todos los monitores.
func (v *ventanaWebView) escritorioVirtual() rectangulo {
	x, _, _ := procGetSystemMetrics.Call(smXVirtualScreen)
	y, _, _ := procGetSystemMetrics.Call(smYVirtualScreen)
	ancho, _, _ := procGetSystemMetrics.Call(smCxVirtualScreen)
	alto, _, _ := procGetSystemMetrics.Call(smCyVirtualScreen)
	return rectangulo{
		Izquierda: int32(x),
		Arriba:    int32(y),
		Derecha:   int32(x + ancho),
		Abajo:     int32(y + alto),
	}
}

// aplicarEstado coloca la ventana en la geometría guardada y, si tocaba, la
// maximiza. Va dentro de Dispatch porque SetWindowPos y ShowWindow tienen que
// correr en el hilo de la interfaz.
func (v *ventanaWebView) aplicarEstado(e EstadoVentana) {
	v.vista.Dispatch(func() {
		hwnd := uintptr(v.vista.Window())
		if hwnd == 0 {
			return
		}
		_, _, _ = procSetWindowPos.Call(hwnd, 0,
			uintptr(e.X), uintptr(e.Y),
			uintptr(e.Ancho), uintptr(e.Alto),
			uintptr(swpNoZOrder|swpFrameChanged|swpShowWindow))
		if e.Maximizada {
			_, _, _ = procShowWindow.Call(hwnd, swMaximize)
		}
	})
}

// muestrearEstado arranca una goroutine que cada segundo apunta la geometría
// restaurada de la ventana.
func (v *ventanaWebView) muestrearEstado() {
	v.detenerMuestreo = make(chan struct{})
	v.esperaMuestreo.Add(1)
	go func() {
		defer v.esperaMuestreo.Done()
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-v.detenerMuestreo:
				return
			case <-ticker.C:
				v.muestrearUnaVez()
			}
		}
	}()
}

// pararMuestreo cierra el canal que para la goroutine de muestreo y espera a
// que termine, para que ningún muestreo en curso quede a medias antes de leer
// EstadoActual.
func (v *ventanaWebView) pararMuestreo() {
	if v.detenerMuestreo != nil {
		close(v.detenerMuestreo)
	}
	v.esperaMuestreo.Wait()
}

// muestrearUnaVez lee la colocación de la ventana y guarda la geometría de
// rcNormalPosition, que es la restaurada aunque la ventana esté maximizada o
// minimizada.
func (v *ventanaWebView) muestrearUnaVez() {
	v.vista.Dispatch(func() {
		v.muestrearAhora()
	})
}

// muestrearAhora lee la colocación de la ventana en el hilo actual de la
// interfaz.
func (v *ventanaWebView) muestrearAhora() {
	hwnd := uintptr(v.vista.Window())
	if hwnd == 0 {
		return
	}
	if v.pantallaCompleta != nil && v.pantallaCompleta.estaActiva() {
		return
	}
	var colocacion colocacionVentana
	colocacion.Longitud = uint32(unsafe.Sizeof(colocacion))
	if ok, _, _ := procGetWindowPlacement.Call(hwnd, uintptr(unsafe.Pointer(&colocacion))); ok == 0 {
		return
	}
	r := colocacion.RectanguloNormal
	v.mu.Lock()
	v.estadoMuestreado = EstadoVentana{
		Ancho:      int(r.Derecha - r.Izquierda),
		Alto:       int(r.Abajo - r.Arriba),
		X:          int(r.Izquierda),
		Y:          int(r.Arriba),
		Maximizada: estaMaximizada(colocacion),
	}
	v.hayMuestreo = true
	v.mu.Unlock()
}

// estaMaximizada dice si la ventana está maximizada o, minimizada, volverá
// maximizada al restaurarse.
func estaMaximizada(c colocacionVentana) bool {
	if c.MostrarComando == swShowMinimized {
		return c.Banderas&wpfRestoreToMaximized != 0
	}
	return c.MostrarComando == swMaximize
}

// EstadoActual devuelve la última geometría muestreada y si se llegó a
// muestrear alguna vez.
func (v *ventanaWebView) EstadoActual() (EstadoVentana, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	estado := v.estadoMuestreado
	estado.Apariencia = v.apariencia
	return estado, v.hayMuestreo
}
