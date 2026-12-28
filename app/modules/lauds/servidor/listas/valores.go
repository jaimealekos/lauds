// Semántica de JavaScript sobre la query y los cuerpos de las rutas de
// playlists.
//
// Node leía la query con URLSearchParams, que no descarta ningún par, y los
// cuerpos JSON con readJsonBody. url.ParseQuery y r.URL.Query() no valen
// porque tiran los pares que llevan «;» o un escape mal formado (un
// `url=http%ZZ` dejaría la carátula sin URL). Este fichero reúne esas reglas
// para las diez rutas de servidor-listas.
package listas

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/web"
)

// parametro equivale a URLSearchParams.get(nombre) sobre consulta, que es
// r.URL.RawQuery. Devuelve "" si el parámetro no está.
//
// Node no descarta ningún par, mientras que url.ParseQuery tira los que llevan
// «;» o un escape mal formado; por eso se analiza a mano con las reglas del
// application/x-www-form-urlencoded del estándar WHATWG.
func parametro(consulta, nombre string) string {
	for _, trozo := range strings.Split(consulta, "&") {
		if trozo == "" {
			continue
		}
		nom, valor, _ := strings.Cut(trozo, "=")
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

// uriDePistas es la uri server://… con la que Plex recibe una lista de pistas:
// cada clave por strconv.FormatInt y una clave nil como "", que es lo que hace
// el keys.join(',') de JavaScript.
func uriDePistas(machineID string, claves []*int64) string {
	partes := make([]string, 0, len(claves))
	for _, clave := range claves {
		if clave == nil {
			partes = append(partes, "")
			continue
		}
		partes = append(partes, strconv.FormatInt(*clave, 10))
	}
	return "server://" + machineID + prefijoURI + strings.Join(partes, ",")
}
