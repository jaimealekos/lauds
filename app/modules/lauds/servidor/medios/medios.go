// Rutas que sirven lo que se ve y se oye de una pista.
//
// Estas son las únicas rutas del servidor que pasan bytes de Plex al navegador
// (carátula y audio) y las que piden a Plex la ficha técnica y los metadatos
// crudos. El token de Plex solo viaja hacia Plex, nunca al navegador ni a un
// registro: la imagen lo lleva en la query de una URL que solo ve Plex y el
// audio en una cabecera. Porta la parte de server.js que va de la línea 1607 a
// la 1935.
package medios

import (
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"sync"
	"time"

	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/sesiones"
	"lauds/modules/lauds/servidor/web"
)

const (
	// PlazoTec es el timeoutMs de /api/tec/:key: lo que se espera a las
	// cabeceras de Plex.
	PlazoTec = 12 * time.Second
	// PlazoImagen es el timeoutMs de /api/img.
	PlazoImagen = 20 * time.Second
	// TopeCacheTec es el número máximo de fichas técnicas guardadas.
	TopeCacheTec = 3000
	// TopeImagen es el tamaño máximo en bytes de una carátula de /api/img: de
	// sobra para ladoMaximo por ladoMaximo sin comprimir.
	TopeImagen = 20 << 20
)

// EsperasAudio son las pausas entre intentos cuando Plex niega el audio de una
// parte (tarea 120): al reescanear una carpeta recién añadida, Plex termina las
// sesiones de direct play y responde con error durante unos segundos. Un
// intento por pausa más el primero; en total, como mucho 3,5 s de espera antes
// de dar el error al navegador.
var EsperasAudio = []time.Duration{500 * time.Millisecond, time.Second, 2 * time.Second}

const (
	ladoPorDefecto = 160  // ancho de /api/img si falta o no es un número
	ladoMaximo     = 1200 // tope del ancho y del alto
)

// Rutas sirve las carátulas, el audio, la ficha técnica y los metadatos crudos
// de una pista. servidor.go rellena Plex, Sesiones, Ficheros y Traductor; lo
// demás empieza a cero. Se usa siempre por puntero, porque lleva un cerrojo.
type Rutas struct {
	Plex     *plex.Cliente
	Sesiones *sesiones.Almacen

	// Ficheros resuelve la parte a una ruta local; Traductor da los pares para
	// la guarda. Con cualquiera de los dos a nil, el audio se pide a Plex.
	Ficheros  Ficheros
	Traductor Traductor

	// Inyectables para las pruebas; 0 es el valor de producción.
	plazoTec     time.Duration   // 0 = PlazoTec
	plazoImagen  time.Duration   // 0 = PlazoImagen
	plazoAudio   time.Duration   // 0 = el de Pedir, plex.PlazoPorDefecto
	topeTec      int             // 0 = TopeCacheTec
	topeImagen   int64           // 0 = TopeImagen
	esperasAudio []time.Duration // nil = EsperasAudio

	mu       sync.Mutex
	cacheTec map[string]json.RawMessage // claveTec de la pista → cuerpo de la respuesta
	ordenTec []string                   // claves de cacheTec, de la más antigua a la más nueva
}

// Registrar añade al enrutador, en este orden, GET /api/tec/:key, GET
// /api/img, GET /api/audio, GET /api/audio/:partId/:gen/:nombre y GET
// /api/track/:key.
func (m *Rutas) Registrar(e *web.Enrutador) {
	e.Registrar("GET", "/api/tec/:key", m.atenderTec)
	e.Registrar("GET", "/api/img", m.atenderImagen)
	e.Registrar("GET", "/api/audio", m.atenderAudio)
	e.Registrar("GET", "/api/audio/:partId/:gen/:nombre", m.atenderAudioTramos)
	e.Registrar("GET", "/api/track/:key", m.atenderPista)
}

// parametro equivale a URLSearchParams.get(nombre) sobre consulta, que es
// r.URL.RawQuery. Devuelve "" si el parámetro no está.
//
// Node no descarta ningún par, mientras que url.ParseQuery tira los que llevan
// `;` o un escape mal formado; por eso se analiza a mano con las reglas del
// application/x-www-form-urlencoded del estándar WHATWG.
func parametro(consulta, nombre string) string {
	for _, trozo := range strings.Split(consulta, "&") {
		if trozo == "" {
			continue
		}
		nom, valor := trozo, ""
		if i := strings.IndexByte(trozo, '='); i >= 0 {
			nom, valor = trozo[:i], trozo[i+1:]
		}
		if descodificarFormulario(nom) == nombre {
			return descodificarFormulario(valor)
		}
	}
	return ""
}

// descodificarFormulario descodifica un nombre o un valor de la query como
// application/x-www-form-urlencoded: cada `+` es un espacio y cada `%` seguido
// de dos cifras hexadecimales es ese byte; cualquier otro `%` se queda igual, y
// cada racha de UTF-8 inválido se sustituye por U+FFFD, como en Node.
func descodificarFormulario(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '+':
			b.WriteByte(' ')
		case c == '%' && i+2 < len(s) && esHex(s[i+1]) && esHex(s[i+2]):
			b.WriteByte(hexValor(s[i+1])<<4 | hexValor(s[i+2]))
			i += 2
		default:
			b.WriteByte(c)
		}
	}
	return strings.ToValidUTF8(b.String(), "\uFFFD")
}

// esHex indica si el byte es una cifra hexadecimal, en mayúscula o minúscula.
func esHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

// hexValor devuelve el valor de una cifra hexadecimal; no se llama con otra cosa.
func hexValor(c byte) byte {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10
	default:
		return c - 'A' + 10
	}
}

// causaSinURL quita el *url.Error, que lleva la URL entera con su query.
func causaSinURL(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}
