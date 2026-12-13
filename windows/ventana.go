// Ventana de WebView2 con la web de lauds dentro.
//
// La ventana no lleva barra propia: la web es la aplicación. Los atajos de
// teclado (Ctrl+F5, F11 y Ctrl+Q) se capturan desde JavaScript y se pasan a Go
// por el puente que engancha Bind, sin tocar el bucle de mensajes de Win32.
// F5 a secas y Ctrl+T no se capturan aquí: los resuelve la web. Para poder
// probar los atajos sin pantalla, Accion no habla con una ventana real sino con
// la interfaz Ventana que deja en ventanaActiva main.go al crearla.
package main

import (
	"fmt"
	"log"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
)

// Título, icono y nombre del puente con el que se abre la ventana. El icono 1
// es el grupo que genera rsrc sin manifiesto; mientras no exista
// windows-empaquetado, el .exe compilado a mano sale sin icono y es lo esperado.
const (
	tituloVentana   = "lauds"
	iconoVentana    = 1
	carpetaWebView2 = "webview2"
	// sondaCarpetaDatos es el fichero de prueba que se crea y se borra antes de
	// entregarle la carpeta a WebView2. Si no se puede escribir, la vista se
	// quedaría colgada sin cuadro de error.
	sondaCarpetaDatos = "lauds-sonda"

	nombrePuente              = "laudsVentana"
	nombrePuenteSiempreEncima = "laudsSiempreEncima"
	nombrePuenteChincheta     = "laudsChincheta"
	nombrePuenteBandeja       = "laudsBandejaSistema"
	nombrePuenteAtajo         = "laudsAtajoVentana"
	nombrePuenteArranque      = "laudsArranqueWindows"
	// Puente que lee la entrada real del registro: la web deja de guardar este
	// ajuste y pregunta a la carcasa cada vez que pinta la opción.
	nombrePuenteEstadoArranque = "laudsArranqueWindowsEstado"

	// Puente de los enlaces externos: la página llama aquí con la URL de un
	// enlace target="_blank" y se abre en el navegador del sistema.
	nombrePuenteNavegador = "laudsNavegador"
)

// Acciones que acepta Chincheta. Se dan nombre para que su cadena no quede
// suelta en el switch ni en el mensaje de error.
const (
	chinchetaLeer     = "leer"
	chinchetaAlternar = "alternar"
)

// Nombres que acepta Accion. Son los que manda el JavaScript: los atajos de
// AtajosJS y la barra de ventana de la web.
const (
	accionRecargar         = "recargar"
	accionPantallaCompleta = "pantalla-completa"
	accionSalir            = "salir"
	// accionCerrarVentana es la X de la barra de lauds: con la bandeja puesta
	// oculta la ventana y sin ella la cierra. Va aparte de accionSalir, que es
	// Ctrl+Q y cierra la aplicación de verdad.
	accionCerrarVentana = "cerrar-ventana"
	accionMinimizar     = "minimizar"
	accionMaximizar     = "maximizar"
	accionMover         = "mover"

	// accionReintentar es el botón de la página de caída: vuelve a probar el
	// servidor y navega al destino si ya contesta.
	accionReintentar = "reintentar"

	// Redimensionar por el borde de arriba: sin barra de título, ese borde es
	// área de cliente y encima está WebView2, así que Windows no lo detecta
	// solo. La web manda el nombre y aquí se traduce al código de borde.
	accionRedimensionarArriba          = "redimensionar-arriba"
	accionRedimensionarArribaIzquierda = "redimensionar-arriba-izquierda"
	accionRedimensionarArribaDerecha   = "redimensionar-arriba-derecha"
)

// Índices y banderas de Win32 que se usan para alternar la pantalla completa.
// Se dan nombre para que no queden números sueltos por el código. GWL_STYLE es
// -16 y se expresa así para que valga tanto en 32 como en 64 bits.
const (
	gwlStyle    = ^uintptr(15)
	gwlpWndProc = ^uintptr(3)  // GWLP_WNDPROC es -4, en complemento a uno para 32 y 64 bits
	gwlExStyle  = ^uintptr(19) // GWL_EXSTYLE es -20, en complemento a uno para 32 y 64 bits

	wsOverlappedWindow = 0x00CF0000 // título, borde y botones de una ventana normal

	// WS_CAPTION es la barra de título y, con ella, el marco que la dibuja. Se
	// quita sola; los demás bits de wsOverlappedWindow (WS_THICKFRAME,
	// WS_MINIMIZEBOX, WS_MAXIMIZEBOX y WS_SYSMENU) se quedan a propósito.
	wsCaption = 0x00C00000

	// WS_THICKFRAME conservado y WS_MAXIMIZE los mira arribaAreaCliente para
	// decidir si toca subir el área de cliente hasta el borde de la ventana.
	wsThickFrame = 0x00040000
	wsMaximize   = 0x01000000

	// WS_MINIMIZEBOX es el bit que hace que Win+M («minimizar todo») minimice
	// la ventana. La chincheta lo quita mientras está puesta; el botón de
	// minimizar de lauds sigue funcionando porque llama a ShowWindow directo.
	wsMinimizeBox = 0x00020000

	// WS_EX_TOPMOST vive en el estilo extendido (GWL_EXSTYLE), no en el estilo
	// normal, y es el bit que de verdad dice si la ventana quedó por encima.
	wsExTopmost = 0x00000008

	// Posiciones z de SetWindowPos. HWND_TOPMOST y HWND_NOTOPMOST son -1 y -2,
	// que en uintptr se expresan con el complemento a uno para que valgan tanto
	// en 32 como en 64 bits.
	hwndTopmost   = ^uintptr(0)
	hwndNotopmost = ^uintptr(1)

	swpNoSize       = 0x0001
	swpNoMove       = 0x0002
	swpNoZOrder     = 0x0004
	swpNoActivate   = 0x0010
	swpFrameChanged = 0x0020
	swpShowWindow   = 0x0040

	smCxScreen = 0 // ancho del monitor principal
	smCyScreen = 1 // alto del monitor principal

	// Métricas del escritorio virtual, el que abarca todos los monitores. Sus
	// coordenadas pueden ser negativas si hay monitores a la izquierda o encima
	// del principal.
	smXVirtualScreen  = 76
	smYVirtualScreen  = 77
	smCxVirtualScreen = 78
	smCyVirtualScreen = 79

	swMaximize = 3 // showCmd de una ventana maximizada
	swMinimize = 6 // showCmd de una ventana minimizada
	swRestore  = 9 // showCmd que restaura una ventana maximizada o minimizada

	// swShowMinimized es el showCmd que GetWindowPlacement devuelve para una
	// ventana minimizada (no el SW_MINIMIZE que se usa para minimizarla).
	swShowMinimized = 2

	// swShowMinNoActive minimiza la ventana sin darle el foco: es como se abre
	// con --minimizado.
	swShowMinNoActive = 7

	// wpfRestoreToMaximized es la bandera de WINDOWPLACEMENT que dice que una
	// ventana minimizada volverá maximizada al restaurarse.
	wpfRestoreToMaximized = 0x0002

	// Arrastre y redimensionado de la ventana: se suelta la captura del ratón y
	// se finge un clic nativo sobre la zona que toca. Con htCaption la ventana
	// se mueve con su acoplado a los bordes; con los códigos de arriba,
	// redimensiona el bucle nativo.
	wmNcLButtonDown = 0x00A1
	htCaption       = 2
	htTop           = 12
	htTopLeft       = 13
	htTopRight      = 14

	// WM_NCCALCSIZE es donde Windows calcula el área de cliente; con wParam
	// distinto de cero lParam apunta a un NCCALCSIZE_PARAMS. La subclase lo
	// intercepta para quitar la franja de arriba.
	wmNcCalcSize = 0x0083

	// WM_CLOSE es el cierre normal de la ventana. Con la bandeja del sistema
	// puesta se convierte en ocultar; el cierre de verdad no pasa por aquí,
	// sino por Terminate.
	wmClose = 0x0010

	// SPI_GETWORKAREA es la consulta de SystemParametersInfoW que devuelve el
	// área de trabajo: el monitor principal sin la barra de tareas.
	spiGetWorkArea = 0x0030
)

// Funciones de user32.dll que no están en golang.org/x/sys y que se cargan con
// la parte de x/sys/windows que sí es dependencia del proyecto.
var (
	procGetWindowLongPtrW = windows.NewLazySystemDLL("user32.dll").NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW = windows.NewLazySystemDLL("user32.dll").NewProc("SetWindowLongPtrW")
	procSetWindowPos      = windows.NewLazySystemDLL("user32.dll").NewProc("SetWindowPos")
	procGetWindowRect     = windows.NewLazySystemDLL("user32.dll").NewProc("GetWindowRect")
	procGetSystemMetrics  = windows.NewLazySystemDLL("user32.dll").NewProc("GetSystemMetrics")

	procGetWindowPlacement = windows.NewLazySystemDLL("user32.dll").NewProc("GetWindowPlacement")
	procSetWindowPlacement = windows.NewLazySystemDLL("user32.dll").NewProc("SetWindowPlacement")
	procShowWindow         = windows.NewLazySystemDLL("user32.dll").NewProc("ShowWindow")

	procReleaseCapture = windows.NewLazySystemDLL("user32.dll").NewProc("ReleaseCapture")
	procSendMessageW   = windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageW")

	procCallWindowProcW = windows.NewLazySystemDLL("user32.dll").NewProc("CallWindowProcW")

	procSystemParametersInfoW = windows.NewLazySystemDLL("user32.dll").NewProc("SystemParametersInfoW")
)

// Subclase de la ventana para quitar la franja blanca de arriba. El
// procedimiento anterior de go-webview2 se guarda para devolverle todos los
// mensajes; el callback de Go se crea una sola vez porque NewCallback no libera
// los que crea. Todo esto corre en el hilo de la interfaz, dentro del Dispatch
// de quitarBarraDeTitulo.
var (
	procAnteriorVentana uintptr
	callbackVentana     uintptr
	prepararCallback    sync.Once
)

// rectangulo es el RECT de Win32 en los cuatro lados de la ventana.
type rectangulo struct {
	Izquierda int32
	Arriba    int32
	Derecha   int32
	Abajo     int32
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
// la ventana propuesta; el resto de la estructura (la posición propuesta) no
// hace falta para quitar la franja de arriba.
type parametrosNcCalcSize struct {
	Rgrc [3]rectangulo
}

// Lo que los puentes con la página necesitan de la ventana, y nada más. La
// ventana de verdad lo cumple; en las pruebas se pone una de mentira que solo
// apunta lo que le piden.
type Ventana interface {
	Recargar()
	ReintentarServidor()
	AlternarPantallaCompleta()
	Minimizar()
	AlternarMaximizada()
	MoverConElRaton()
	RedimensionarConElRaton(borde uintptr)
	PonerSiempreEncima(activo bool)
	ChinchetaPuesta() bool
	PonerChincheta(activo bool)
	PonerBandeja(activo bool)
	PonerAtajo(texto string) error
	Cerrar()
	Salir()
}

var ventanaActiva Ventana // la fija main.go al crear la ventana

// ventanaWebView es la Ventana de verdad: envuelve la WebView2 y guarda en
// memoria la geometría y el borde previos para poder volver de la pantalla
// completa. Eso no se escribe en lauds.ini.
type ventanaWebView struct {
	vista webview2.WebView

	// hiloInterfaz es el id del hilo que creó la vista: PonerAtajo lo compara
	// con el de quien llama para no hacer Dispatch desde el propio hilo de la
	// interfaz (se quedaría esperando a sí mismo).
	hiloInterfaz uint32

	// destino es la URL de lauds con las marcas de app e idioma. Se guarda para
	// que el reintento de la página de caída sepa adónde navegar; se escribe
	// antes de Run y solo se lee.
	destino string

	// conectado se pone a true la primera vez que se navega al destino desde la
	// página de caída, para que el botón y los reintentos automáticos no
	// naveguen dos veces ni prueben cuando ya no hace falta.
	conectado atomic.Bool

	completa           bool
	estiloGuardado     uintptr
	rectanguloGuardado rectangulo

	// Última geometría muestreada por la goroutine de estado, protegida por mu
	// porque la escribe el hilo de la interfaz y la lee main.go al cerrar.
	// chincheta va en el mismo candado porque EstadoActual la devuelve junto a
	// la geometría y la lee desde otro hilo.
	mu               sync.Mutex
	estadoMuestreado EstadoVentana
	hayMuestreo      bool
	chincheta        bool
	detenerMuestreo  chan struct{}
	esperaMuestreo   sync.WaitGroup

	// minimizadaDeArranque dice que la ventana se abrió minimizada por
	// --minimizado y que la página aún no ha decidido sobre la bandeja. Solo se
	// toca desde el hilo de la interfaz.
	minimizadaDeArranque bool
}

// MarcadorJS devuelve el JavaScript que marca la página como abierta por la
// carcasa de Windows. La web lee window.laudsCarcasa para decidir si enseña los
// ajustes que solo tienen sentido en el reproductor.
func MarcadorJS() string {
	return "window.laudsCarcasa = true;"
}

// AtajosJS devuelve el JavaScript que se inyecta en la página para capturar las
// teclas. Se engancha en fase de captura para que Ctrl+F5 y F11 no disparen el
// comportamiento del navegador antes de llegar aquí.
func AtajosJS() string {
	return fmt.Sprintf(plantillaAtajosJS,
		nombrePuente, accionRecargar,
		nombrePuente, accionPantallaCompleta,
		nombrePuente, accionSalir)
}

// plantillaAtajosJS lleva el nombre del puente y los de las acciones como
// marcadores, para que sean los mismos que usan Bind y Accion y no haya dos
// listas que se puedan separar.
const plantillaAtajosJS = `(function () {
  document.addEventListener('keydown', function (evento) {
    if (evento.ctrlKey && evento.key === 'F5') {
      evento.preventDefault();
      window.%s('%s');
    } else if (evento.key === 'F11') {
      evento.preventDefault();
      window.%s('%s');
    } else if (evento.ctrlKey && evento.code === 'KeyQ') {
      evento.preventDefault();
      window.%s('%s');
    }
  }, true);
})();
`

/* NavegadorJS devuelve el JavaScript que se inyecta en la página para que los
 * enlaces externos se abran en el navegador del sistema y no en una ventana de
 * WebView2. Un clic (o un clic central) sobre un enlace con target="_blank" —o
 * que apunta a otro origen— llama al puente laudsNavegador con su URL y se
 * cancela, de modo que WebView2 no llegue a pedir una ventana nueva. window.open
 * se sustituye por lo mismo: la web solo lo usa para abrir enlaces externos. */
func NavegadorJS() string {
	return fmt.Sprintf(plantillaNavegadorJS, nombrePuenteNavegador, nombrePuenteNavegador)
}

// plantillaNavegadorJS lleva el nombre del puente como marcador, para que sea
// el mismo que usan Bind y NavegadorJS y no haya dos listas que se separen.
const plantillaNavegadorJS = `(function () {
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
    window.%s(a.href);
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
      if (/^https?:$/.test(enlace.protocol)) window.%s(enlace.href);
    }
    return null;
  };
})();
`

// SoltarJS devuelve el JavaScript que impide que soltar un fichero o un enlace
// sobre la ventana sustituya la aplicación: sin esto, WebView2 navega hasta lo
// soltado. Escucha en window y en fase de burbuja, así que las zonas de la web
// que aceptan ficheros ya han recibido el evento, y no corta su propagación.
// Los arrastres internos de la web no llevan estos tipos y no se tocan.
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

// comprobarEnlaceExterno acepta solo enlaces http o https con host. Es pura
// para poder comprobarla sin abrir nada.
func comprobarEnlaceExterno(enlace string) error {
	analizada, err := url.Parse(enlace)
	if err != nil || analizada.Host == "" || (analizada.Scheme != "http" && analizada.Scheme != "https") {
		return fmt.Errorf("no se abre «%s» en el navegador: solo valen enlaces http o https con host", enlace)
	}
	return nil
}

// comprobarURLWeb exige una URL http o https con host antes de crear la ventana.
// La URL vacía no llega aquí: sin la clave «url» en lauds.ini, la carcasa
// arranca el servidor local y pone la suya. Es pura para poder comprobarla sin
// abrir nada.
func comprobarURLWeb(u string) error {
	analizada, err := url.Parse(strings.TrimSpace(u))
	if err != nil || analizada.Hostname() == "" || (analizada.Scheme != "http" && analizada.Scheme != "https") {
		return fmt.Errorf("la clave «url» de lauds.ini no vale: llegó «%s» y tiene que ser una dirección http o https con servidor, como «url = https://tu-servidor:32500»", u)
	}
	return nil
}

// URLConMarca devuelve la URL de lauds.ini con app=windows e idioma añadidos a
// la query: app=windows es como el servidor decide servir la variante con los
// botones de ventana, e idioma es el que ha decidido IdiomaDeWindows. Respeta
// la query que ya traiga y el fragmento; la query se reescribe siempre, así
// que un idioma que ya trajera la URL queda sustituido por el de Windows. Si
// la URL no se puede analizar se devuelve tal cual: comprobar que sirve es
// cosa de abrirVentana, que lo hace antes de crear nada.
func URLConMarca(u string, idioma string) string {
	analizada, err := url.Parse(u)
	if err != nil {
		return u
	}
	query := analizada.Query()
	query.Set("app", "windows")
	query.Set(ParamIdioma, idioma)
	analizada.RawQuery = query.Encode()
	return analizada.String()
}

// Accion ejecuta lo que manda el JavaScript: los atajos de AtajosJS y la barra
// de ventana de la web. Con ventanaActiva a nil avisa de que todavía no hay
// ventana; con un nombre que no está en la lista devuelve error y no llama a
// nada.
func Accion(nombre string) error {
	if ventanaActiva == nil {
		return fmt.Errorf("todavía no hay ventana abierta y no se puede ejecutar «%s»", nombre)
	}
	switch nombre {
	case accionRecargar:
		ventanaActiva.Recargar()
	case accionReintentar:
		ventanaActiva.ReintentarServidor()
	case accionPantallaCompleta:
		ventanaActiva.AlternarPantallaCompleta()
	case accionMinimizar:
		ventanaActiva.Minimizar()
	case accionMaximizar:
		ventanaActiva.AlternarMaximizada()
	case accionMover:
		ventanaActiva.MoverConElRaton()
	case accionRedimensionarArriba:
		ventanaActiva.RedimensionarConElRaton(htTop)
	case accionRedimensionarArribaIzquierda:
		ventanaActiva.RedimensionarConElRaton(htTopLeft)
	case accionRedimensionarArribaDerecha:
		ventanaActiva.RedimensionarConElRaton(htTopRight)
	case accionSalir:
		ventanaActiva.Salir()
	case accionCerrarVentana:
		ventanaActiva.Cerrar()
	default:
		return fmt.Errorf("acción desconocida «%s»: los nombres válidos son %s, %s, %s, %s, %s, %s, %s, %s, %s, %s y %s",
			nombre, accionRecargar, accionReintentar, accionPantallaCompleta, accionSalir, accionCerrarVentana, accionMinimizar, accionMaximizar, accionMover,
			accionRedimensionarArriba, accionRedimensionarArribaIzquierda, accionRedimensionarArribaDerecha)
	}
	return nil
}

// SiempreEncima aplica el ajuste de siempre encima a la ventana montada. Con
// ventanaActiva a nil avisa de que todavía no hay ventana, igual que Accion.
func SiempreEncima(activo bool) error {
	if ventanaActiva == nil {
		return fmt.Errorf("todavía no hay ventana abierta y no se puede poner siempre encima")
	}
	ventanaActiva.PonerSiempreEncima(activo)
	return nil
}

// BandejaSistema pone o quita el icono de la bandeja del sistema y, con él, el
// cierre que oculta en vez de terminar. Con ventanaActiva a nil avisa de que
// todavía no hay ventana, igual que SiempreEncima.
func BandejaSistema(activo bool) error {
	if ventanaActiva == nil {
		return fmt.Errorf("todavía no hay ventana abierta y no se puede poner la bandeja del sistema")
	}
	ventanaActiva.PonerBandeja(activo)
	return nil
}

// Chincheta atiende el botón de la chincheta de la barra de ventana: «leer»
// devuelve el estado actual, «alternar» lo invierte, lo aplica y devuelve el
// nuevo. Con ventanaActiva a nil avisa de que todavía no hay ventana, como
// Accion; con otra acción devuelve error nombrando las válidas.
func Chincheta(accion string) (bool, error) {
	if ventanaActiva == nil {
		return false, fmt.Errorf("todavía no hay ventana abierta y no se puede tocar la chincheta")
	}
	switch accion {
	case chinchetaLeer:
		return ventanaActiva.ChinchetaPuesta(), nil
	case chinchetaAlternar:
		nueva := !ventanaActiva.ChinchetaPuesta()
		ventanaActiva.PonerChincheta(nueva)
		return nueva, nil
	default:
		return false, fmt.Errorf("acción de chincheta desconocida «%s»: las válidas son %s y %s",
			accion, chinchetaLeer, chinchetaAlternar)
	}
}

// abrirVentana crea la ventana, recupera la geometría guardada si tiene sentido
// en el escritorio actual, engancha los atajos, navega a la web y entra en el
// bucle hasta que se cierra. La URL se comprueba antes de crear nada para no
// dejar una ventana a medias. Devuelve la última geometría muestreada y si se
// llegó a muestrear, para que main.go la escriba; el primer fallo corta sin
// abrir. Con minimizada, la ventana se abre minimizada sin robar el foco.
func abrirVentana(cfg Configuracion, guardado EstadoVentana, hayGuardado, minimizada bool) (EstadoVentana, bool, error) {
	if err := comprobarURLWeb(cfg.URL); err != nil {
		return EstadoVentana{}, false, err
	}
	area, hayArea := areaDeTrabajo()
	if hayArea {
		cfg = limitarAlArea(cfg, area)
	}

	// Antes de crear la vista: con una carpeta de datos inservible, WebView2 se
	// queda esperando sin cargar nada y sin enseñar un error. Se comprueba que
	// se puede crear y escribir en ella. En modo remoto no se toca el valor que
	// ya traía la biblioteca.
	if err := prepararDatosWebView(cfg); err != nil {
		return EstadoVentana{}, false, err
	}
	vista, err := crearVista(opcionesWebView(cfg))
	if err != nil {
		return EstadoVentana{}, false, err
	}
	if vista == nil {
		return EstadoVentana{}, false, fmt.Errorf("no se pudo crear la ventana de WebView2: hace falta el runtime de WebView2, que viene de serie en Windows 11 y se instala desde https://developer.microsoft.com/microsoft-edge/webview2/")
	}
	defer vista.Destroy()

	v := &ventanaWebView{vista: vista, hiloInterfaz: windows.GetCurrentThreadId()}
	ventanaActiva = v
	// Nada más crear la ventana y antes de navegar: la web hace de barra de
	// ventana, así que el marco del sistema sobra desde el principio.
	v.quitarBarraDeTitulo()
	if err := v.engancharAtajos(cfg.URL); err != nil {
		return EstadoVentana{}, false, err
	}
	if err := v.engancharNavegador(cfg.URL); err != nil {
		return EstadoVentana{}, false, err
	}
	if err := v.engancharSiempreEncima(cfg.URL); err != nil {
		return EstadoVentana{}, false, err
	}
	if err := v.engancharChincheta(cfg.URL); err != nil {
		return EstadoVentana{}, false, err
	}
	if err := v.engancharBandeja(cfg.URL); err != nil {
		return EstadoVentana{}, false, err
	}
	if err := v.engancharAtajo(cfg.URL); err != nil {
		return EstadoVentana{}, false, err
	}
	if err := v.engancharArranque(cfg.URL); err != nil {
		return EstadoVentana{}, false, err
	}
	// La chincheta va después de quitar la barra de título y antes de la
	// geometría: se aplica haya o no geometría usable, porque es un ajuste
	// independiente del tamaño y de la posición.
	if hayGuardado && guardado.Chincheta {
		v.PonerChincheta(true)
	}
	// Antes de navegar: si la geometría guardada cae dentro del escritorio
	// actual, se aplica. Si no, la ventana se abre como siempre, centrada y con
	// el tamaño de lauds.ini.
	// Con arranque minimizado la geometría y el minimizado van en un solo paso,
	// para no maximizar la ventana (y darle el foco) antes de minimizarla.
	usable := hayGuardado && EstadoUsable(guardado, v.escritorioVirtual())
	if !usable && hayArea {
		v.centrarEnArea(cfg, area)
	}
	switch {
	case usable && minimizada:
		v.aplicarEstadoMinimizado(guardado)
	case usable:
		v.aplicarEstado(guardado)
	case minimizada:
		v.minimizarAlArrancar()
	}
	idioma := IdiomaDeWindows()
	destino := URLConMarca(cfg.URL, idioma)
	v.destino = destino
	// La guarda va después de todos los Bind —los puentes ya existen— y antes
	// del marcador: se aplica a esta navegación y a las siguientes.
	vista.Init(GuardaJS(OrigenDe(destino)))
	vista.Init(MarcadorJS())
	vista.Init(AtajosJS())
	vista.Init(NavegadorJS())
	vista.Init(SoltarJS())
	var reintentos []*time.Timer
	if err := comprobarServidor(cfg.URL, plazoComprobarServidor); err != nil {
		log.Printf("[ventana] servidor sin responder: %v", err)
		vista.SetHtml(PaginaCaida(OrigenDe(cfg.URL), idioma, esperasArranque))
		reintentos = programarReintentos(esperasArranque, v.reintentoAutomatico)
	} else {
		vista.Navigate(destino)
	}
	v.muestrearEstado()
	vista.Run()
	pararReintentos(reintentos)
	v.pararMuestreo()
	// El icono de la bandeja se quita siempre al salir, esté puesto o no: es la
	// diferencia entre NIM_DELETE y dejar un icono huérfano en el área de
	// notificación hasta que el usuario pase el ratón por encima.
	quitarBandeja()
	estado, hayEstado := v.EstadoActual()
	return estado, hayEstado, nil
}

// rutaDatosWebView elige la carpeta de datos de WebView2 según el modo. En
// local cuelga de %LOCALAPPDATA%\lauds\webview2; en remoto se devuelve vacía
// para conservar la que ya usa quien tiene «url» en lauds.ini y no cerrarle la
// sesión al actualizar el .exe.
func rutaDatosWebView(local bool, getenv func(string) string) (string, error) {
	if !local {
		return "", nil
	}
	base := getenv("LOCALAPPDATA")
	if base == "" {
		return "", fmt.Errorf("No se encuentra la carpeta de datos del usuario (LOCALAPPDATA). lauds no puede guardar nada sin ella")
	}
	return filepath.Join(base, carpetaAplicacion, carpetaWebView2), nil
}

// prepararDatosWebView comprueba la carpeta de datos solo cuando hay una: en
// modo remoto queda vacía y se respeta la que ya usa la biblioteca.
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
// Cuando WebView2 devuelve un HRESULT de error, la librería puede acabar
// desreferenciando un entorno nil dentro de un callback; sin este recover la
// carcasa se caería en vez de enseñar su cuadro de error.
func crearVista(opciones webview2.WebViewOptions) (webview2.WebView, error) {
	return conRecover(func() webview2.WebView {
		return webview2.NewWithOptions(opciones)
	})
}

// conRecover ejecuta la creación y convierte un panic en un error normal. Se
// separa de crearVista para poder probar el recover sin abrir una ventana.
func conRecover(crear func() webview2.WebView) (vista webview2.WebView, err error) {
	defer func() {
		if r := recover(); r != nil {
			vista = nil
			err = fmt.Errorf("no se pudo crear la ventana de WebView2: %v. Comprueba que el runtime de WebView2 está instalado y que su carpeta de datos se puede escribir", r)
		}
	}()
	return crear(), nil
}

// opcionesWebView traduce la configuración a las opciones de la vista. Vive
// fuera de abrirVentana para poder comprobar sin pantalla que el DataPath sale
// del modo y que la ventana conserva sus opciones.
func opcionesWebView(cfg Configuracion) webview2.WebViewOptions {
	return webview2.WebViewOptions{
		Debug:         false,
		AutoFocus:     true,
		DataPath:      cfg.DatosWebView,
		WindowOptions: opcionesVentana(cfg),
	}
}

// opcionesVentana traduce la configuración leída a las opciones con las que se
// crea la ventana. Vive fuera de abrirVentana para poder comprobar sin pantalla
// que el título, el ancho, el alto y el icono salen de lauds.ini.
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
// El proceso no declara conciencia de DPI, así que estas coordenadas y las de la
// ventana están en la misma unidad y Windows escala el conjunto.
func areaDeTrabajo() (rectangulo, bool) {
	var area rectangulo
	ok, _, _ := procSystemParametersInfoW.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&area)), 0)
	return area, ok != 0
}

// limitarAlArea recorta el tamaño de lauds.ini para que la ventana quepa en el
// área de trabajo: en una pantalla pequeña, sus bordes y la barra de la web se
// quedarían fuera. Es pura para poder comprobarla sin pantalla.
func limitarAlArea(cfg Configuracion, area rectangulo) Configuracion {
	cfg.Ancho = min(cfg.Ancho, int(area.Derecha-area.Izquierda))
	cfg.Alto = min(cfg.Alto, int(area.Abajo-area.Arriba))
	return cfg
}

// posicionCentrada devuelve la esquina con la que una ventana de ese tamaño queda
// centrada en el área de trabajo. Es pura para poder comprobarla sin pantalla.
func posicionCentrada(ancho, alto int, area rectangulo) (x, y int) {
	x = int(area.Izquierda) + (int(area.Derecha-area.Izquierda)-ancho)/2
	y = int(area.Arriba) + (int(area.Abajo-area.Arriba)-alto)/2
	return x, y
}

// centrarEnArea coloca la ventana en el centro del área de trabajo: el centrado
// de go-webview2 mira la pantalla entera y dejaría la ventana más alta debajo de
// la barra de tareas. Toca Win32, así que va dentro de Dispatch.
func (v *ventanaWebView) centrarEnArea(cfg Configuracion, area rectangulo) {
	v.vista.Dispatch(func() {
		hwnd := uintptr(v.vista.Window())
		if hwnd == 0 {
			return
		}
		x, y := posicionCentrada(cfg.Ancho, cfg.Alto, area)
		_, _, _ = procSetWindowPos.Call(hwnd, 0, uintptr(x), uintptr(y), 0, 0,
			uintptr(swpNoSize|swpNoZOrder|swpNoActivate))
	})
}

// engancharAtajos expone Accion al JavaScript con el nombre del puente. Bind
// inyecta el JavaScript del puente, así que un fallo aquí es un fallo de
// inyección y se cuenta con la URL que se iba a cargar.
func (v *ventanaWebView) engancharAtajos(url string) error {
	if err := v.vista.Bind(nombrePuente, func(accion string) error { return Accion(accion) }); err != nil {
		return fmt.Errorf("no se pudo inyectar el puente «%s» de los atajos para la URL «%s»: %w; sin ese puente los atajos de teclado no funcionarán", nombrePuente, OrigenDe(url), err)
	}
	return nil
}

// engancharNavegador expone AbrirEnNavegador al JavaScript con el nombre del
// puente. Bind inyecta el JavaScript del puente, así que un fallo aquí es un
// fallo de inyección, igual que el de los atajos.
func (v *ventanaWebView) engancharNavegador(urlDestino string) error {
	if err := v.vista.Bind(nombrePuenteNavegador, func(enlace string) error { return AbrirEnNavegador(enlace) }); err != nil {
		return fmt.Errorf("no se pudo inyectar el puente «%s» de los enlaces externos para la URL «%s»: %w; sin ese puente los enlaces externos no se abrirán en el navegador del sistema", nombrePuenteNavegador, OrigenDe(urlDestino), err)
	}
	return nil
}

// engancharSiempreEncima expone SiempreEncima al JavaScript con el nombre del
// puente. Bind inyecta el JavaScript del puente, así que un fallo aquí es un
// fallo de inyección, igual que el de los atajos.
func (v *ventanaWebView) engancharSiempreEncima(url string) error {
	if err := v.vista.Bind(nombrePuenteSiempreEncima, func(activo bool) error { return SiempreEncima(activo) }); err != nil {
		return fmt.Errorf("no se pudo inyectar el puente «%s» del siempre encima para la URL «%s»: %w; sin ese puente el ajuste no llegará a la ventana", nombrePuenteSiempreEncima, OrigenDe(url), err)
	}
	return nil
}

// engancharChincheta expone Chincheta al JavaScript con el nombre del puente.
// Bind devuelve el booleano a la web, así que aquí solo se puede fallar
// inyectando el puente, igual que el de los atajos y el del siempre encima.
func (v *ventanaWebView) engancharChincheta(url string) error {
	if err := v.vista.Bind(nombrePuenteChincheta, func(accion string) (bool, error) { return Chincheta(accion) }); err != nil {
		return fmt.Errorf("no se pudo inyectar el puente «%s» de la chincheta para la URL «%s»: %w; sin ese puente el botón de fijar no funcionará", nombrePuenteChincheta, OrigenDe(url), err)
	}
	return nil
}

// engancharBandeja expone BandejaSistema al JavaScript con el nombre del
// puente: la página le dice si la opción «Funcionar en la bandeja del sistema»
// está puesta y la carcasa crea o quita el icono en caliente. Bind inyecta el
// JavaScript del puente, así que un fallo aquí es un fallo de inyección.
func (v *ventanaWebView) engancharBandeja(url string) error {
	if err := v.vista.Bind(nombrePuenteBandeja, func(activo bool) error { return BandejaSistema(activo) }); err != nil {
		return fmt.Errorf("no se pudo inyectar el puente «%s» de la bandeja del sistema para la URL «%s»: %w; sin ese puente la opción no llegará a la ventana", nombrePuenteBandeja, OrigenDe(url), err)
	}
	return nil
}

// engancharAtajo expone AtajoVentana al JavaScript con el nombre del puente: la
// página le pasa el atajo global guardado y la carcasa lo registra con
// RegisterHotKey. Bind inyecta el JavaScript del puente, así que un fallo aquí
// es un fallo de inyección, igual que el de los demás.
func (v *ventanaWebView) engancharAtajo(url string) error {
	if err := v.vista.Bind(nombrePuenteAtajo, func(texto string) error { return AtajoVentana(texto) }); err != nil {
		return fmt.Errorf("no se pudo inyectar el puente «%s» del atajo de la ventana para la URL «%s»: %w; sin ese puente el atajo no se aplicará", nombrePuenteAtajo, OrigenDe(url), err)
	}
	return nil
}

// engancharArranque expone ArranqueWindows y EstadoArranqueWindows al
// JavaScript: la página le dice si la opción «Lanzar minimizado al iniciar
// Windows» está puesta y la carcasa escribe o borra la entrada de arranque, y
// pregunta por el estado real de esa entrada para pintar el ajuste. Bind inyecta
// el JavaScript del puente, así que un fallo aquí es un fallo de inyección.
func (v *ventanaWebView) engancharArranque(url string) error {
	if err := v.vista.Bind(nombrePuenteArranque, func(activo bool) error { return ArranqueWindows(activo) }); err != nil {
		return fmt.Errorf("no se pudo inyectar el puente «%s» del arranque con Windows para la URL «%s»: %w; sin ese puente la opción no llegará a la ventana", nombrePuenteArranque, OrigenDe(url), err)
	}
	if err := v.vista.Bind(nombrePuenteEstadoArranque, func() (bool, error) { return EstadoArranqueWindows() }); err != nil {
		return fmt.Errorf("no se pudo inyectar el puente «%s» del estado del arranque con Windows para la URL «%s»: %w; sin ese puente la página no sabrá si lauds arranca con Windows", nombrePuenteEstadoArranque, OrigenDe(url), err)
	}
	return nil
}

// minimizarAlArrancar minimiza la ventana sin darle el foco y apunta que lo
// hizo el arranque, para que la bandeja pueda esconderla después. Toca Win32,
// así que va dentro de Dispatch.
func (v *ventanaWebView) minimizarAlArrancar() {
	v.vista.Dispatch(func() {
		hwnd := uintptr(v.vista.Window())
		if hwnd == 0 {
			return
		}
		v.minimizadaDeArranque = true
		_, _, _ = procShowWindow.Call(hwnd, swShowMinNoActive)
	})
}

// aplicarEstadoMinimizado coloca la ventana en la geometría guardada y la deja
// minimizada sin foco en un solo SetWindowPlacement; si la geometría era
// maximizada, al restaurarla volverá maximizada. Apunta que lo hizo el arranque.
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

// Recargar vuelve a cargar la página.
func (v *ventanaWebView) Recargar() {
	v.vista.Eval("location.reload()")
}

// ReintentarServidor vuelve a probar el servidor para el botón de la página de
// caída. Va en una gorrutina porque el puente no puede quedarse esperando al
// plazo; con éxito navega al destino guardado y, si falla, avisa a la página.
func (v *ventanaWebView) ReintentarServidor() {
	go func() {
		if err := comprobarServidor(v.destino, plazoComprobarServidor); err != nil {
			v.vista.Dispatch(func() {
				v.vista.Eval("window.laudsFalloReintento && window.laudsFalloReintento()")
			})
			return
		}
		v.navegarAlDestino()
	}()
}

// esperasArranque son los reintentos automáticos de la página de caída,
// contados desde que se enseña: al minuto y a los tres minutos. Esa página
// solo sale al abrir lauds, y al arrancar con Windows la red o la unidad del
// NAS pueden tardar en llegar.
var esperasArranque = []time.Duration{60 * time.Second, 180 * time.Second}

// programarReintentos arma un temporizador por espera que llama a intento.
// Cada temporizador corre en su propia gorrutina, como pide time.AfterFunc.
func programarReintentos(esperas []time.Duration, intento func()) []*time.Timer {
	temporizadores := make([]*time.Timer, 0, len(esperas))
	for _, espera := range esperas {
		temporizadores = append(temporizadores, time.AfterFunc(espera, intento))
	}
	return temporizadores
}

// pararReintentos desarma los temporizadores que aún no han saltado, para que
// ninguno toque la vista después de cerrar la ventana.
func pararReintentos(temporizadores []*time.Timer) {
	for _, t := range temporizadores {
		t.Stop()
	}
}

// reintentoAutomatico es lo que hace cada temporizador de esperasArranque:
// avisa a la página para que pase de la cuenta atrás a «probando», prueba el
// servidor y navega si contesta; si no, la página rebobina hacia el siguiente
// intento o, si era el último, enseña el aviso de fallo.
func (v *ventanaWebView) reintentoAutomatico() {
	if v.conectado.Load() {
		return
	}
	v.vista.Dispatch(func() {
		v.vista.Eval("window.laudsProbando && window.laudsProbando()")
	})
	if err := comprobarServidor(v.destino, plazoComprobarServidor); err != nil {
		log.Printf("[ventana] reintento automático sin respuesta: %v", err)
		v.vista.Dispatch(func() {
			v.vista.Eval("window.laudsFalloAutomatico && window.laudsFalloAutomatico()")
		})
		return
	}
	log.Printf("[ventana] reintento automático: el servidor ya responde")
	v.navegarAlDestino()
}

// navegarAlDestino deja la página de caída por lauds una sola vez, venga del
// botón o de un reintento automático.
func (v *ventanaWebView) navegarAlDestino() {
	if !v.conectado.CompareAndSwap(false, true) {
		return
	}
	v.vista.Dispatch(func() { v.vista.Navigate(v.destino) })
}

// pausaCierreJS pausa todo el audio y el vídeo de la página antes de destruir
// la vista: el servidor local corta el streaming al salir, pero WebView2 puede
// seguir sonando con lo que ya tiene en memoria. Es pura para poder
// comprobarla sin pantalla.
const pausaCierreJS = `document.querySelectorAll('audio, video').forEach(function (medio) { medio.pause(); });`

// prepararCierre pausa el audio de la página y esconde la ventana antes de
// destruir la vista: el cierre de verdad (Cerrar sin bandeja y Salir) no debe
// dejar sonando ni un instante la ventana que se va. La pausa es un Eval corto
// y el ocultado toca Win32 dentro de Dispatch, en el hilo de la interfaz.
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

// Cerrar atiende la X de la barra de lauds (la acción «cerrar-ventana»). Con
// la bandeja del sistema puesta y el icono en el área de notificación oculta
// la ventana para que la música siga sonando; sin icono, cierra, porque
// ocultarla la dejaría inalcanzable. Alt+F4 y el cierre del sistema no pasan
// por aquí: los atiende procVentana, que con bandeja oculta y sin ella prepara
// el cierre antes de dejar pasar WM_CLOSE. Ctrl+Q no pasa por aquí: es Salir.
func (v *ventanaWebView) Cerrar() {
	if debeOcultarAlCerrar(bandejaPuesta, cierreVentana) {
		v.ocultar()
		return
	}
	v.prepararCierre()
	v.vista.Terminate()
}

// Salir cierra la aplicación de verdad: es lo que hacen Ctrl+Q (la acción
// «salir») y el «Salir» del menú del icono de la bandeja.
func (v *ventanaWebView) Salir() {
	v.prepararCierre()
	v.vista.Terminate()
}

// quitarBarraTitulo quita WS_CAPTION del estilo de la ventana y deja el resto.
// Se quedan WS_THICKFRAME, WS_MINIMIZEBOX, WS_MAXIMIZEBOX y WS_SYSMENU: sin
// ellos se perderían el redimensionado por los bordes, el acoplado de Windows
// (Win+flechas y arrastrar contra un borde), la miniatura de la barra de tareas
// y el menú de Alt+Espacio. La franja que ese marco conserva arriba se quita
// después con la subclase (ver procVentana), solo en el borde de arriba y solo
// sin maximizar: así Windows sigue ajustando la ventana maximizada al área de
// trabajo y no tapa la barra de tareas ni se sale unos píxeles por cada lado.
// Es pura para poder comprobarla sin pantalla.
func quitarBarraTitulo(estilo uintptr) uintptr {
	return estilo &^ uintptr(wsCaption)
}

// estiloConChincheta aplica la chincheta al estilo: puesta quita
// WS_MINIMIZEBOX —con lo que Win+M deja de minimizar la ventana— y quitada lo
// vuelve a poner. No toca ningún otro bit: el resto del estilo (barra de
// título, marco, maximizar, menú) lo decide quien lo tenía. Es pura para poder
// comprobarla sin pantalla.
func estiloConChincheta(estilo uintptr, activo bool) uintptr {
	if activo {
		return estilo &^ uintptr(wsMinimizeBox)
	}
	return estilo | uintptr(wsMinimizeBox)
}

// quitarBarraDeTitulo aplica quitarBarraTitulo a la ventana recién creada. Toca
// Win32, así que va dentro de Dispatch, que corre en el hilo de la interfaz,
// igual que la alternancia de pantalla completa.
func (v *ventanaWebView) quitarBarraDeTitulo() {
	v.vista.Dispatch(func() {
		hwnd := uintptr(v.vista.Window())
		if hwnd == 0 {
			return
		}
		estilo, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlStyle)
		_, _, _ = procSetWindowLongPtrW.Call(hwnd, gwlStyle, quitarBarraTitulo(estilo))
		// Antes del SWP_FRAMECHANGED, que es el que obliga a recalcular el
		// marco y a mandar WM_NCCALCSIZE: sin barra de título hay que quitar
		// también la franja que Windows reserva arriba para el borde.
		instalarProcVentana(hwnd)
		_, _, _ = procSetWindowPos.Call(hwnd, 0, 0, 0, 0, 0,
			uintptr(swpNoMove|swpNoSize|swpNoZOrder|swpFrameChanged))
	})
}

// instalarProcVentana mete procVentana delante del procedimiento de go-webview2
// y guarda este para devolverle todos los mensajes. Tiene que correr en el hilo
// de la interfaz; el callback de Go se crea una sola vez porque NewCallback no
// libera los que crea.
func instalarProcVentana(hwnd uintptr) {
	prepararCallback.Do(func() {
		callbackVentana = windows.NewCallback(procVentana)
	})
	anterior, _, _ := procSetWindowLongPtrW.Call(hwnd, gwlpWndProc, callbackVentana)
	procAnteriorVentana = anterior
}

// procVentana es la subclase que atiende el icono de la bandeja y la franja
// blanca de arriba. Con WM_NCCALCSIZE y wParam distinto de cero, lParam apunta
// a NCCALCSIZE_PARAMS: se lee el borde de arriba que propone Windows, se le
// deja calcular a su procedimiento y, según el estilo, se sube el área de
// cliente hasta el borde de la ventana. Antes de eso atiende los mensajes del
// área de notificación: el aviso del icono (clic izquierdo y derecho) y el
// mensaje que difunde el Explorador al reiniciarse, y el de una segunda copia
// del .exe que pide mostrarse (msgMostrar). Con WM_CLOSE y la bandeja
// puesta, oculta en vez de cerrar; sin bandeja, prepara el cierre (pausa el
// audio y esconde la ventana) y deja pasar el mensaje. Cualquier otro mensaje
// va tal cual al procedimiento anterior.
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
	if atajoPuesto && msg == wmHotKey && wParam == idAtajoVentana {
		atenderAtajo(hwnd)
		return 0
	}
	if bandejaPuesta && msg == mensajeBandeja {
		bandejaActual.atender(lParam)
		return 0
	}
	if msg == wmClose {
		if debeOcultarAlCerrar(bandejaPuesta, cierreVentana) {
			_, _, _ = procShowWindow.Call(hwnd, swHide)
			return 0
		}
		// Ya en el hilo de la interfaz: se oculta aquí mismo, porque el
		// Dispatch de prepararCierre llegaría con la ventana ya destruida.
		_, _, _ = procShowWindow.Call(hwnd, swHide)
		if ventanaActiva != nil {
			if v, ok := ventanaActiva.(*ventanaWebView); ok {
				v.prepararCierre()
			}
		}
	}
	if msg == wmNcCalcSize && wParam != 0 {
		parametros := (*parametrosNcCalcSize)(unsafe.Pointer(lParam))
		arribaVentana := parametros.Rgrc[0].Arriba
		resultado, _, _ := procCallWindowProcW.Call(procAnteriorVentana, hwnd, msg, wParam, lParam)
		estilo, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlStyle)
		parametros.Rgrc[0].Arriba = arribaAreaCliente(arribaVentana, parametros.Rgrc[0].Arriba, estilo)
		return resultado
	}
	resultado, _, _ := procCallWindowProcW.Call(procAnteriorVentana, hwnd, msg, wParam, lParam)
	return resultado
}

// arribaAreaCliente decide dónde empieza el área de cliente por arriba. Con
// WS_THICKFRAME y sin WS_CAPTION ni WS_MAXIMIZE —ventana normal, ya sin barra
// de título— sube hasta arribaVentana y quita la franja blanca que Windows
// reserva para el borde de redimensionar. En cualquier otro caso devuelve
// arribaPorDefecto: maximizada Windows ya mete el área de cliente en el área de
// trabajo, a pantalla completa F11 quita WS_THICKFRAME y con barra de título el
// marco tiene que seguir. Es pura para poder comprobarla sin pantalla.
func arribaAreaCliente(arribaVentana, arribaPorDefecto int32, estilo uintptr) int32 {
	conMarco := estilo&wsThickFrame != 0
	sinBarraDeTitulo := estilo&wsCaption == 0
	sinMaximizar := estilo&wsMaximize == 0
	if conMarco && sinBarraDeTitulo && sinMaximizar {
		return arribaVentana
	}
	return arribaPorDefecto
}

// Minimizar minimiza la ventana con el comando nativo. Toca Win32, así que va
// dentro de Dispatch, como el resto de acciones de la ventana.
func (v *ventanaWebView) Minimizar() {
	v.vista.Dispatch(func() {
		hwnd := uintptr(v.vista.Window())
		if hwnd == 0 {
			return
		}
		_, _, _ = procShowWindow.Call(hwnd, swMinimize)
	})
}

// AlternarMaximizada maximiza la ventana o la restaura según cómo esté. Lo que
// decide es el showCmd de GetWindowPlacement, que es lo único que sabe si la
// ventana está maximizada de verdad. Toca Win32, así que va dentro de Dispatch.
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

// MoverConElRaton suelta la captura del ratón y finge un clic nativo sobre la
// zona de título, que deja arrastrar la ventana con el bucle de Windows y su
// acoplado a los bordes. La llamada no vuelve hasta que el usuario suelta, que
// es lo esperado. Toca Win32, así que va dentro de Dispatch.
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
// sobre el borde pedido, que deja redimensionar con el bucle de Windows. Hace
// lo mismo que MoverConElRaton con otro código de borde; la llamada no vuelve
// hasta que el usuario suelta. Toca Win32, así que va dentro de Dispatch.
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

// AlternarPantallaCompleta entra o sale de pantalla completa. Lo que toca Win32
// se hace dentro de Dispatch, porque tiene que correr en el hilo de la interfaz.
func (v *ventanaWebView) AlternarPantallaCompleta() {
	v.vista.Dispatch(func() {
		hwnd := uintptr(v.vista.Window())
		if hwnd == 0 {
			return
		}
		if v.completa {
			v.salirDePantallaCompleta(hwnd)
			v.completa = false
			return
		}
		v.entrarEnPantallaCompleta(hwnd)
		v.completa = true
	})
}

// PonerSiempreEncima pone la ventana por encima de las demás o la devuelve al
// orden normal según activo. Toca Win32, así que se hace dentro de Dispatch para
// que corra en el hilo de la interfaz, igual que AlternarPantallaCompleta.
func (v *ventanaWebView) PonerSiempreEncima(activo bool) {
	v.vista.Dispatch(func() {
		hwnd := uintptr(v.vista.Window())
		posicion, banderas, aplicar := ordenSiempreEncima(hwnd, activo)
		if !aplicar {
			return
		}
		_, _, _ = procSetWindowPos.Call(hwnd, posicion, 0, 0, 0, 0, banderas)
		// El primer SetWindowPos puede no cuajar —por ejemplo con la ventana
		// recién restaurada o con otro proceso tocando la pila—, así que se
		// comprueba el bit de verdad en GWL_EXSTYLE y se repite UNA sola vez.
		// No un bucle: si la segunda tampoco vale, la tercera tampoco, y un
		// bucle en el hilo de la interfaz congelaría la ventana.
		estilo, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlExStyle)
		if quedaPorAplicar(estilo, activo) {
			_, _, _ = procSetWindowPos.Call(hwnd, posicion, 0, 0, 0, 0, banderas)
		}
	})
}

// ordenSiempreEncima decide la llamada a SetWindowPos que deja la ventana por
// encima o en el orden normal. Vive aparte de PonerSiempreEncima para poder
// comprobar sin pantalla los valores de Win32: un número mal puesto aquí movería
// o redimensionaría la ventana sin que nadie se enterara. Las banderas no tocan
// SWP_NOZORDER —el orden es justo lo que se quiere cambiar— y añaden
// SWP_NOACTIVATE: cambiar la pila no tiene por qué robar el foco, y activar la
// ventana de paso es un efecto que nadie ha pedido.
func ordenSiempreEncima(hwnd uintptr, activo bool) (posicion uintptr, banderas uintptr, aplicar bool) {
	if hwnd == 0 {
		return 0, 0, false
	}
	posicion = hwndNotopmost
	if activo {
		posicion = hwndTopmost
	}
	return posicion, swpNoMove | swpNoSize | swpNoActivate, true
}

// quedaPorAplicar dice si el estilo extendido leído DESPUÉS del SetWindowPos no
// coincide con lo que se pidió: con activo falta el bit WS_EX_TOPMOST, o sin
// activo sobra. Vive aparte para poder comprobarlo sin pantalla y para que
// PonerSiempreEncima decida con un dato leído de la ventana, no con lo que se
// pidió.
func quedaPorAplicar(estiloExtendido uintptr, activo bool) bool {
	tieneTopmost := estiloExtendido&wsExTopmost != 0
	return activo != tieneTopmost
}

// PonerChincheta pone o quita la chincheta. Guarda el estado en memoria —lo lee
// EstadoActual desde otro hilo— y, si no se está a pantalla completa, quita o
// devuelve WS_MINIMIZEBOX de la ventana. Toca Win32, así que va dentro de
// Dispatch; a pantalla completa el estilo no es el normal y el cambio se
// aplicará al salir, donde se respeta el estado actual.
func (v *ventanaWebView) PonerChincheta(activo bool) {
	v.mu.Lock()
	v.chincheta = activo
	v.mu.Unlock()
	v.vista.Dispatch(func() {
		if v.completa {
			return
		}
		hwnd := uintptr(v.vista.Window())
		if hwnd == 0 {
			return
		}
		estilo, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlStyle)
		_, _, _ = procSetWindowLongPtrW.Call(hwnd, gwlStyle, estiloConChincheta(estilo, activo))
		// Tras cambiar el estilo hay que obligar a Windows a recalcular el
		// marco, igual que al quitar la barra de título.
		_, _, _ = procSetWindowPos.Call(hwnd, 0, 0, 0, 0, 0,
			uintptr(swpNoMove|swpNoSize|swpNoZOrder|swpNoActivate|swpFrameChanged))
	})
}

// ChinchetaPuesta devuelve el estado en memoria de la chincheta. Va con mu
// porque lo escribe el hilo de la interfaz y lo leen los puentes y EstadoActual.
func (v *ventanaWebView) ChinchetaPuesta() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.chincheta
}

// PonerAtajo valida el atajo en el hilo que llama y, si no es el de la
// interfaz, lo registra en el correcto con Dispatch y un canal. Desde el propio
// hilo de la interfaz se aplica directo: un Dispatch con espera se quedaría
// esperándose a sí mismo.
func (v *ventanaWebView) PonerAtajo(texto string) error {
	if _, _, err := analizarAtajo(texto); err != nil {
		return err
	}
	if windows.GetCurrentThreadId() == v.hiloInterfaz {
		hwnd := uintptr(v.vista.Window())
		if hwnd == 0 {
			return fmt.Errorf("la ventana todavía no tiene HWND y no se puede poner el atajo")
		}
		return registrarAtajo(hwnd, texto)
	}
	hecho := make(chan error, 1)
	v.vista.Dispatch(func() {
		hwnd := uintptr(v.vista.Window())
		if hwnd == 0 {
			hecho <- fmt.Errorf("la ventana todavía no tiene HWND y no se puede poner el atajo")
			return
		}
		hecho <- registrarAtajo(hwnd, texto)
	})
	return <-hecho
}

// entrarEnPantallaCompleta guarda el estilo y la geometría actuales, quita el
// borde y estira la ventana por todo el monitor principal.
func (v *ventanaWebView) entrarEnPantallaCompleta(hwnd uintptr) {
	estilo, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlStyle)
	v.estiloGuardado = estilo
	_, _, _ = procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&v.rectanguloGuardado)))

	_, _, _ = procSetWindowLongPtrW.Call(hwnd, gwlStyle, estilo&^uintptr(wsOverlappedWindow))

	ancho, _, _ := procGetSystemMetrics.Call(smCxScreen)
	alto, _, _ := procGetSystemMetrics.Call(smCyScreen)
	_, _, _ = procSetWindowPos.Call(hwnd, 0, 0, 0, ancho, alto, uintptr(swpNoZOrder|swpFrameChanged|swpShowWindow))
}

// salirDePantallaCompleta devuelve el borde y la geometría que se guardaron al
// entrar. El estilo guardado pasa antes por estiloConChincheta: mientras se
// estaba a pantalla completa se pudo alternar la chincheta y su estado en
// memoria es el que manda al salir.
func (v *ventanaWebView) salirDePantallaCompleta(hwnd uintptr) {
	_, _, _ = procSetWindowLongPtrW.Call(hwnd, gwlStyle, estiloConChincheta(v.estiloGuardado, v.ChinchetaPuesta()))
	ancho := uintptr(v.rectanguloGuardado.Derecha - v.rectanguloGuardado.Izquierda)
	alto := uintptr(v.rectanguloGuardado.Abajo - v.rectanguloGuardado.Arriba)
	_, _, _ = procSetWindowPos.Call(hwnd, 0,
		uintptr(v.rectanguloGuardado.Izquierda), uintptr(v.rectanguloGuardado.Arriba),
		ancho, alto,
		uintptr(swpNoZOrder|swpFrameChanged|swpShowWindow))
}

// escritorioVirtual devuelve el rectángulo que abarcan todos los monitores. Sus
// coordenadas pueden ser negativas si hay monitores a la izquierda o encima del
// principal, que es justo lo que hay que respetar al recuperar una ventana.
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
// correr en el hilo de la interfaz, igual que la alternancia de pantalla
// completa.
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
// restaurada de la ventana. Cuando la ventana se cierra, Run vuelve y
// pararMuestreo cierra el canal que termina la goroutine.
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
// minimizada. No muestrea en pantalla completa, para no confundir el tamaño del
// monitor entero con el de la ventana.
func (v *ventanaWebView) muestrearUnaVez() {
	v.vista.Dispatch(func() {
		if v.completa {
			return
		}
		hwnd := uintptr(v.vista.Window())
		if hwnd == 0 {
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
	})
}

// estaMaximizada dice si la ventana está maximizada o, minimizada, volverá
// maximizada al restaurarse; así un arranque minimizado no pierde el maximizado.
// Es pura para poder comprobarla sin pantalla.
func estaMaximizada(c colocacionVentana) bool {
	if c.MostrarComando == swShowMinimized {
		return c.Banderas&wpfRestoreToMaximized != 0
	}
	return c.MostrarComando == swMaximize
}

// EstadoActual devuelve la última geometría muestreada y si se llegó a
// muestrear alguna vez. La chincheta se lee del estado en memoria y no del
// muestreo: es un ajuste que no se sondea con GetWindowPlacement. Si la ventana
// se cerró antes del primer muestreo, no hay nada que escribir.
func (v *ventanaWebView) EstadoActual() (EstadoVentana, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	estado := v.estadoMuestreado
	estado.Chincheta = v.chincheta
	return estado, v.hayMuestreo
}
