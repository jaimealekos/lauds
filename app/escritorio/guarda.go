// Guarda del origen y puentes de la carcasa.
//
// WebView2 no distingue de origen: una página ajena que llegue a cargarse
// hereda los puentes de la carcasa. GuardaJS los borra fuera del origen de
// lauds y devuelve la página a él.
package main

import (
	"fmt"
	"net/url"
	"strings"
)

// Nombres de los puentes que la ventana expone a la página. GuardaJS los
// recorre para borrarlos fuera del origen; si se añade un puente, se añade aquí.
//
// Conservan el nombre «bibliotecario...» a propósito: la web los invoca por
// esos nombres y el .exe anterior también los expone, así que cambiarlos
// rompería la web publicada y la convivencia con la versión vieja.
const (
	nombrePuenteNavegador        = "bibliotecarioNavegador"
	nombrePuentePantallaCompleta = "bibliotecarioPantallaCompleta"
	nombrePuenteVentana          = "laudsVentana"
)

// nombresPuente es la lista única de los puentes que se inyectan en la página.
var nombresPuente = []string{
	nombrePuenteNavegador,
	nombrePuentePantallaCompleta,
	nombrePuenteVentana,
}

// GuardaJS devuelve el JavaScript que borra los puentes fuera del origen de
// lauds y devuelve la página a él. Las líneas «delete» salen de
// nombresPuente, para que no haya dos listas que se puedan separar; el origen va
// entrecomillado con %q.
func GuardaJS(origen string) string {
	var borrados strings.Builder
	for _, nombre := range nombresPuente {
		fmt.Fprintf(&borrados, "  delete window.%s;\n", nombre)
	}
	return fmt.Sprintf(plantillaGuardaJS, origen, borrados.String(), origen)
}

// plantillaGuardaJS lleva el origen, el destino y las líneas de borrado como
// marcadores. La página de SetHtml es about:blank y se deja pasar: es la página
// de caída, que no tiene que cargar recursos externos.
const plantillaGuardaJS = `(function () {
  var ok = %q;
  if (location.origin === ok) return;
  if (window === window.top && location.href === 'about:blank') return;
%s  try { delete window.external.invoke; } catch (e) {}
  try { Object.defineProperty(window.chrome, 'webview', { value: undefined, configurable: false, writable: false }); } catch (e) {}
  if (window === window.top) location.replace(%q);
})();
`

// OrigenDe devuelve el origen de una URL, esquema://host[:puerto], o "" si no
// se puede analizar. El host va en minúsculas y se quita el puerto por defecto
// (80 en http, 443 en https), que es lo que da location.origin en el navegador:
// si no coincidieran, la guarda se dispararía en la propia página. Es puro para
// poder comprobarlo sin abrir nada.
func OrigenDe(u string) string {
	analizada, err := url.Parse(u)
	if err != nil || analizada.Scheme == "" || analizada.Host == "" {
		return ""
	}
	esquema := strings.ToLower(analizada.Scheme)
	host := strings.ToLower(analizada.Hostname())
	if host == "" {
		return ""
	}
	puerto := analizada.Port()
	if puerto == "" || (esquema == "http" && puerto == "80") || (esquema == "https" && puerto == "443") {
		return esquema + "://" + host
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return esquema + "://" + host + ":" + puerto
}
