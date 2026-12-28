// Decisiones puras de la bandeja del sistema.
//
// Lo que toca Win32 vive en bandeja_windows.go; aquí quedan las decisiones que
// se pueden comprobar en Linux sin abrir ni tocar nada.
package main

// origenCierre dice de dónde viene un cierre. La X, Alt+F4 y WM_CLOSE son
// cierres de ventana, que con la bandeja puesta ocultan; «Salir» del menú y
// Ctrl+Q cierran la aplicación de verdad.
type origenCierre int

const (
	cierreVentana    origenCierre = iota // X, Alt+F4, WM_CLOSE
	cierreAplicacion                     // Ctrl+Q y el «Salir» del menú del icono
)

// debeOcultarAlCerrar decide si un cierre de ventana se convierte en ocultar.
// Solo se oculta si el icono está puesto de verdad y el origen es un cierre de
// ventana: «Salir» cierra la aplicación.
func debeOcultarAlCerrar(bandejaPuesta bool, origen origenCierre) bool {
	return bandejaPuesta && origen == cierreVentana
}

// debeEsconderTrasArrancar decide si, cuando la bandeja entra en el área de
// notificación, la ventana abierta minimizada por --minimizado se oculta en
// ella en vez de quedarse en la barra de tareas.
func debeEsconderTrasArrancar(minimizadaDeArranque, bandejaPuesta, iconica bool) bool {
	return minimizadaDeArranque && bandejaPuesta && iconica
}

// siguienteVisible invierte la visibilidad de la ventana: el clic izquierdo del
// icono muestra la oculta y oculta la visible.
func siguienteVisible(visible bool) bool {
	return !visible
}

// etiquetasMenuBandeja devuelve los dos textos del menú del icono.
func etiquetasMenuBandeja() (abrir, salir string) {
	return "Abrir", "Salir"
}
