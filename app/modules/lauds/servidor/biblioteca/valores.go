// Los ayudantes de consulta, cuerpos y secciones de Plex que comparten las
// rutas de la biblioteca.
//
// Porta de server/server.js el sectionParam de las rutas de /api/library, la
// lectura de cuerpos de las mutaciones, el «es verdadero» de JavaScript y el
// trozo común de pedir las secciones a Plex y elegir la que pide el navegador.
// parametro y leerObjeto son palabra por palabra los del contrato
// servidor-colecciones: un paquete de rutas no importa otro.
package biblioteca

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/indice"
	"lauds/modules/lauds/servidor/js"
	"lauds/modules/lauds/servidor/modelo"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/web"
)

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
// de dos cifras hexadecimales es ese byte; cualquier otro `%` se queda igual.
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

// seccionDe equivale al parseInt(?section) con su comprobación: el número de la
// sección que piden tres de las cuatro rutas de /api/library, o el 400 «Falta
// ?section=». Un `5abc`, un `5.9` o un `1e3` dan 5, 5 y 1, como en JavaScript;
// un `-3` llega a Plex tal cual.
func seccionDe(consulta string) (int64, error) {
	n, ok := js.Entero(parametro(consulta, "section"))
	if !ok || n == 0 {
		return 0, fallo.Nuevo(400, "Falta ?section=")
	}
	return n, nil
}

// leerObjeto lee un cuerpo JSON que tiene que ser un objeto (o venir vacío),
// como readJsonBody (server.js 579-585) más la desestructuración de las rutas.
func leerObjeto(r *http.Request, destino any) error {
	var crudo json.RawMessage
	if err := web.LeerJSON(r, &crudo); err != nil {
		return err
	}
	if len(crudo) == 0 {
		return nil
	}
	if string(crudo) == "null" {
		return fallo.Nuevo(400, "JSON inválido")
	}
	if err := json.Unmarshal(crudo, destino); err != nil {
		return fallo.Nuevo(400, "JSON inválido")
	}
	return nil
}

// veraz es el «es verdadero» de JavaScript sobre un valor de JSON.parse. Es
// falso para un valor ausente, `null`, `false`, `""` y un número cuyo valor es
// cero; es verdadero para todo lo demás, incluidos `"0"`, `"false"`, `[]` y
// `{}`.
func veraz(crudo json.RawMessage) bool {
	if len(crudo) == 0 {
		return false
	}
	switch crudo[0] {
	case 'n', 'f':
		return false
	case '"':
		return len(crudo) > 2
	case 't', '{', '[':
		return true
	default:
		v, err := strconv.ParseFloat(string(crudo), 64)
		return err != nil || v != 0
	}
}

// respuestaSecciones es la respuesta de /library/sections con los dos campos
// del escaneo que modelo.Respuesta no trae. Se descodifica entera aquí, y no en
// modelo.Respuesta, porque refreshing y scannedAt solo los mira este paquete.
type respuestaSecciones struct {
	MediaContainer struct {
		Directory []seccionCruda `json:"Directory"`
	} `json:"MediaContainer"`
}

// UnmarshalJSON descodifica como modelo.Respuesta: deja sin tocar cada valor
// con una forma equivocada, sigue con el resto y no devuelve esos errores de
// tipo.
func (r *respuestaSecciones) UnmarshalJSON(datos []byte) error {
	*r = respuestaSecciones{}
	type sinMetodos respuestaSecciones
	err := json.Unmarshal(datos, (*sinMetodos)(r))
	var deTipo *json.UnmarshalTypeError
	if errors.As(err, &deTipo) {
		return nil
	}
	return err
}

// seccionCruda es un elemento de MediaContainer.Directory: los campos de
// modelo.Directorio (key, title, Location) más los del escaneo.
type seccionCruda struct {
	modelo.Directorio
	Refreshing json.RawMessage `json:"refreshing"`
	ScannedAt  json.RawMessage `json:"scannedAt"`
}

// pedirSecciones pide /library/sections y devuelve su Directory, que puede ser
// nil. Es la consulta que repiten tres rutas y el reindexado aplazado.
func pedirSecciones(ctx context.Context, cliente *plex.Cliente, servidor plex.Servidor) ([]seccionCruda, error) {
	var respuesta respuestaSecciones
	err := cliente.JSON(ctx, servidor.BaseURI, "/library/sections",
		plex.Opciones{Token: servidor.Token, Plazo: plazoSecciones}, &respuesta)
	if err != nil {
		return nil, err
	}
	return respuesta.MediaContainer.Directory, nil
}

// buscarSeccion es el .find(d => +d.key === sectionId) de Node: el primer
// elemento cuya key sea id, y un bool que dice si lo encontró. Como seccionDe
// nunca devuelve 0, una key ilegible (que da 0) nunca casa.
func buscarSeccion(secciones []seccionCruda, id int64) (seccionCruda, bool) {
	for _, d := range secciones {
		if d.Key.Entero() == id {
			return d, true
		}
	}
	return seccionCruda{}, false
}

// seccionEntera junta las dos anteriores y monta la sección del índice: pide
// las secciones a Plex, busca la pedida y la convierte con indice.SeccionDe.
func seccionEntera(ctx context.Context, cliente *plex.Cliente, servidor plex.Servidor, seccionID int64) (indice.Seccion, error) {
	secciones, err := pedirSecciones(ctx, cliente, servidor)
	if err != nil {
		return indice.Seccion{}, err
	}
	d, hay := buscarSeccion(secciones, seccionID)
	if !hay {
		return indice.Seccion{}, fallo.Nuevo(404, "Sección no encontrada")
	}
	return indice.SeccionDe(seccionID, d.Directorio), nil
}
