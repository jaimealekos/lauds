// Guarda del origen y comprobación del servidor.
//
// WebView2 no distingue de origen: una página ajena que llegue a cargarse
// hereda los puentes de la carcasa. GuardaJS los borra fuera del origen de
// lauds y devuelve la página a casa; comprobarServidor decide antes de navegar
// si hay que enseñar la página de caída.
package main

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// plazoComprobarServidor es lo que se espera al servidor antes de considerar
// que no responde y enseñar la página de caída.
const plazoComprobarServidor = 5 * time.Second

// nombresPuente es la lista única de los puentes que se inyectan en la página.
// GuardaJS la recorre para borrarlos fuera del origen y las pruebas la usan para
// exigir una línea por nombre: si se añade un puente, se añade aquí.
var nombresPuente = []string{
	nombrePuente,
	nombrePuenteSiempreEncima,
	nombrePuenteChincheta,
	nombrePuenteBandeja,
	nombrePuenteArranque,
	nombrePuenteNavegador,
	nombrePuenteEstadoArranque,
}

// GuardaJS devuelve el JavaScript que borra los puentes fuera del origen de
// lauds y devuelve la página a él. Las líneas «delete» salen de nombresPuente,
// para que no haya dos listas que se puedan separar; el origen va entrecomillado
// con %q. La vuelta lleva app=windows e idioma con URLConMarca: sin esas marcas
// la web no pinta los botones de la ventana.
func GuardaJS(origen string) string {
	var borrados strings.Builder
	for _, nombre := range nombresPuente {
		fmt.Fprintf(&borrados, "  delete window.%s;\n", nombre)
	}
	destino := URLConMarca(origen, IdiomaDeWindows())
	return fmt.Sprintf(plantillaGuardaJS, origen, borrados.String(), destino)
}

// plantillaGuardaJS lleva el origen, el destino y las líneas de borrado como
// marcadores. La página de SetHtml es about:blank y se deja pasar: es la página
// de caída, que necesita los puentes para reintentar y cerrar.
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
// si no coincidieran, la guarda se dispararía en la propia página de lauds. Es
// puro para poder comprobarlo sin abrir nada.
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

// comprobarServidor pide la URL una vez con el plazo indicado. Cualquier
// respuesta HTTP vale, un 403 incluido; solo falla un error de red. La query se
// quita antes de pedir para no enviar un secreto de más.
func comprobarServidor(u string, plazo time.Duration) error {
	analizada, err := url.Parse(u)
	if err != nil {
		return fmt.Errorf("no se pudo analizar la URL «%s» para comprobar el servidor: %w", u, err)
	}
	analizada.RawQuery = ""
	analizada.ForceQuery = false
	analizada.Fragment = ""

	// Sin seguir redirecciones: una respuesta 3xx ya es una respuesta y no
	// tiene por qué llevar la comprobación a otro servidor.
	cliente := &http.Client{
		Timeout: plazo,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	respuesta, err := cliente.Get(analizada.String())
	if err != nil {
		return fmt.Errorf("el servidor «%s» no respondió en %s: %w", analizada.String(), plazo, err)
	}
	respuesta.Body.Close()
	return nil
}
