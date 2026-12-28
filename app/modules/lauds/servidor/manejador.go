package servidor

import (
	"net/http"
	"net/url"
	"strings"

	"lauds/modules/lauds/servidor/estatico"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/web"
)

const (
	prefijoAPI        = "/api/"
	metodoNoPermitido = "Método no permitido" // cuerpo del 405
	rutaNoEncontrada  = "Ruta no encontrada"  // error del 404 de /api/
	rutaMalCodificada = "Ruta mal codificada" // error del 400 de conCamino

	// politicaContenido es la CSP de todas las respuestas. Solo limita scripts,
	// objetos, base y marcos: los estilos en línea y las imágenes y el audio
	// remotos de la web quedan libres. La carcasa de Windows inyecta su código
	// por WebView2, al que la CSP no afecta.
	politicaContenido = "script-src 'self'; object-src 'none'; base-uri 'self'; frame-ancestors 'none'"
)

// Atendedor atiende una petición si le corresponde y dice si lo ha hecho. Lo
// cumple *web.Enrutador.
type Atendedor interface {
	Atender(w http.ResponseWriter, r *http.Request) bool
}

// Ficheros responde con un fichero de la carpeta pública. Lo cumple
// *estatico.Estaticos.
type Ficheros interface {
	Servir(w http.ResponseWriter, r *http.Request, camino string) error
}

// Partes son las piezas del manejador principal, en su orden de atención.
type Partes struct {
	API       Atendedor // enrutador de /api/…
	Estaticos Ficheros  // ficheros de la carpeta pública, con GET y HEAD
}

// NuevoManejador devuelve el manejador principal de server.js 2010-2028:
// /api/ al enrutador (404 JSON si nadie la atiende), 405 a cualquier método
// que no sea GET ni HEAD, y lo demás a los estáticos. Toda respuesta sale con
// las cabeceras de seguridad, que una ruta puede cambiar por las suyas.
func NuevoManejador(p Partes) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ponerCabecerasDeSeguridad(w.Header())
		camino := estatico.Camino(r)
		peticion, err := conCamino(r, camino)
		if err != nil {
			web.EnviarError(w, fallo.Nuevo(http.StatusBadRequest, rutaMalCodificada))
			return
		}
		if strings.HasPrefix(camino, prefijoAPI) {
			if !p.API.Atender(w, peticion) {
				web.EnviarError(w, fallo.Nuevo(http.StatusNotFound, rutaNoEncontrada))
			}
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			web.Enviar(w, http.StatusMethodNotAllowed, []byte(metodoNoPermitido), nil)
			return
		}
		web.Proteger(w, r, func(w http.ResponseWriter, r *http.Request) error {
			return p.Estaticos.Servir(w, r, camino)
		})
	})
}

// ponerCabecerasDeSeguridad pone las cabeceras comunes antes de que atienda
// nadie: las rutas con política propia (logos) las pisan con su Set.
func ponerCabecerasDeSeguridad(h http.Header) {
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "same-origin")
	h.Set("Content-Security-Policy", politicaContenido)
}

// conCamino devuelve una copia superficial de r con una copia superficial de
// r.URL en la que Path es camino ya descodificado y RawPath es camino. Es lo
// que `web.Enrutador.Atender` necesita: en Node la ruta llegaba ya resuelta
// por `new URL`, y Go la reescribe para que `EscapedPath()` dé el camino que
// calculó `estatico.Camino`.
func conCamino(r *http.Request, camino string) (*http.Request, error) {
	sinEscapes, err := url.PathUnescape(camino)
	if err != nil {
		return nil, err
	}
	copia := new(http.Request)
	*copia = *r
	u := new(url.URL)
	*u = *r.URL
	u.Path = sinEscapes
	u.RawPath = camino
	copia.URL = u
	return copia, nil
}
