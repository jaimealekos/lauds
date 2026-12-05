// Idioma de la interfaz que la carcasa pasa a la página en la URL.
//
// Windows dice en qué idioma quiere su interfaz; la web (contrato
// idiomas-tablas) decide qué pintar a partir del parámetro «idioma» de la
// URL, junto a app=windows, en vez de fiarse de lo que WebView2 herede de
// Edge.
package main

import (
	"strings"

	"golang.org/x/sys/windows"
)

// ParamIdioma es el parámetro de la URL con el que la carcasa dice a la
// página en qué idioma tiene que pintarse. Va junto a app=windows.
const ParamIdioma = "idioma"

// Los valores que viajan en el parámetro y el idioma al que se cae cuando
// Windows no dice nada.
const (
	IdiomaEspanol    = "es"
	IdiomaIngles     = "en"
	IdiomaPorDefecto = IdiomaIngles
)

// IdiomaDeEtiquetas aplica la regla de la casa a una lista de etiquetas BCP 47
// como la que devuelve Windows o navigator.languages: solo decide la PRIMERA;
// si es «es» o empieza por «es-», sin distinguir mayúsculas, devuelve
// IdiomaEspanol; cualquier otra cosa, IdiomaPorDefecto. Lista vacía o con la
// primera cadena vacía, lo mismo.
func IdiomaDeEtiquetas(etiquetas []string) string {
	if len(etiquetas) == 0 || etiquetas[0] == "" {
		return IdiomaPorDefecto
	}
	primera := etiquetas[0]
	if esEspanol(primera) {
		return IdiomaEspanol
	}
	return IdiomaPorDefecto
}

// esEspanol dice si una etiqueta BCP 47 es «es» o empieza por «es-», sin
// distinguir mayúsculas de minúsculas (vale «ES-mx»).
func esEspanol(etiqueta string) bool {
	if strings.EqualFold(etiqueta, IdiomaEspanol) {
		return true
	}
	return len(etiqueta) >= 3 && strings.EqualFold(etiqueta[:3], "es-")
}

// IdiomaDeWindows lee el idioma preferido de la interfaz de Windows y lo
// reduce con IdiomaDeEtiquetas. Nunca falla: si la llamada a Windows da error
// o no devuelve nada, IdiomaPorDefecto. No se registra nada: que Windows no
// conteste no es un fallo.
func IdiomaDeWindows() string {
	etiquetas, err := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME)
	if err != nil || len(etiquetas) == 0 {
		return IdiomaPorDefecto
	}
	return IdiomaDeEtiquetas(etiquetas)
}
