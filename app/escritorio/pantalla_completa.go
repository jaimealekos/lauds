// Lógica de la pantalla completa del reproductor, sin Win32.
//
// WebView2 sin ayuda del anfitrión deja el elemento en pantalla completa solo
// dentro de la ventana. El puente de la página pide a este estado entrar y
// salir; aquí se guarda lo necesario para restaurar la ventana al salir y se
// decide qué hacer en cada llamada. Las llamadas Win32 van en
// pantalla_completa_windows.go.
package main

import "fmt"

// wsOverlappedWindow es WS_OVERLAPPEDWINDOW: el marco normal de la ventana con
// título, borde, botones de minimizar, maximizar y cerrar.
const wsOverlappedWindow = 0x00CF0000

// ventanaNativa abstrae las llamadas Win32 que necesita el estado de pantalla
// completa, para poder probarlo con un falso sin Windows.
type ventanaNativa interface {
	obtenerEstilo() (uintptr, error)
	fijarEstilo(estilo uintptr) error
	obtenerGeometria() (rectangulo, error)
	estaMaximizada() bool
	rectanguloMonitor() (rectangulo, error)
	ponerEnRectangulo(r rectangulo) error
	restaurarVentana(estilo uintptr, r rectangulo, maximizada bool) error
}

// estadoPantallaCompleta guarda si la ventana está en pantalla completa y lo
// que tenía antes para restaurarlo al salir. Solo se usa desde el hilo de la
// interfaz.
type estadoPantallaCompleta struct {
	ventana    ventanaNativa
	activa     bool
	estilo     uintptr
	geometria  rectangulo
	maximizada bool
}

// entrar pone la ventana en pantalla completa. Si ya lo estaba, no repite las
// llamadas ni pisa lo guardado.
func (e *estadoPantallaCompleta) entrar() error {
	if e.activa {
		return nil
	}
	estilo, err := e.ventana.obtenerEstilo()
	if err != nil {
		return fmt.Errorf("no se pudo leer el estilo de la ventana: %w", err)
	}
	geometria, err := e.ventana.obtenerGeometria()
	if err != nil {
		return fmt.Errorf("no se pudo leer la geometría de la ventana: %w", err)
	}
	monitor, err := e.ventana.rectanguloMonitor()
	if err != nil {
		return fmt.Errorf("no se pudo leer el rectángulo del monitor: %w", err)
	}
	e.estilo = estilo
	e.geometria = geometria
	e.maximizada = e.ventana.estaMaximizada()
	e.activa = true
	if err := e.ventana.fijarEstilo(estilo &^ wsOverlappedWindow); err != nil {
		return fmt.Errorf("no se pudo quitar el marco de la ventana: %w", err)
	}
	if err := e.ventana.ponerEnRectangulo(monitor); err != nil {
		return fmt.Errorf("no se pudo colocar la ventana en el monitor: %w", err)
	}
	return nil
}

// salir devuelve la ventana a su estilo y geometría normales. Si no estaba en
// pantalla completa, no hace nada.
func (e *estadoPantallaCompleta) salir() error {
	if !e.activa {
		return nil
	}
	e.activa = false
	if err := e.ventana.restaurarVentana(e.estilo, e.geometria, e.maximizada); err != nil {
		return fmt.Errorf("no se pudo restaurar la ventana: %w", err)
	}
	return nil
}

// estaActiva dice si la ventana está ahora mismo en pantalla completa.
func (e *estadoPantallaCompleta) estaActiva() bool {
	return e.activa
}

// PantallaCompletaJS devuelve el JavaScript que se inyecta en la página para
// avisar al puente de cuándo el reproductor entra o sale de pantalla completa.
func PantallaCompletaJS() string {
	return fmt.Sprintf(plantillaPantallaCompletaJS,
		nombrePuentePantallaCompleta, nombrePuentePantallaCompleta,
		nombrePuentePantallaCompleta, nombrePuentePantallaCompleta)
}

// plantillaPantallaCompletaJS lleva el nombre del puente como marcador.
const plantillaPantallaCompletaJS = `(function () {
  if (window.%s && !document.fullscreenElement) window.%s(false);
  document.addEventListener('fullscreenchange', function () {
    if (window.%s) window.%s(!!document.fullscreenElement);
  });
})();
`
