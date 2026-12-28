// La semántica de JavaScript sobre JSON crudo.
//
// La ficha técnica y la pista recorren la respuesta de Plex con `||`, `[0]` y
// `for…of` sin comprobar tipos, y lo que sale (un `{}`, un 404 o un `TypeError`
// con estado 500) depende de la forma del JSON. Para dar lo mismo sin
// descodificar a tipos de Go se trabaja sobre json.RawMessage con estas
// funciones. Los RawMessage que devuelven no se modifican después: se comparten.
package medios

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"unicode/utf16"
	"unicode/utf8"

	"lauds/modules/lauds/servidor/js"
)

// claseJSON es el tipo de JavaScript de un valor JSON crudo.
type claseJSON int

const (
	indefinido claseJSON = iota // nil o vacío: la propiedad no existe
	nulo
	booleano
	numero
	texto
	lista
	objeto
)

// claseDe mira el primer byte significativo del valor, como typeof más el caso
// de null.
func claseDe(v json.RawMessage) claseJSON {
	s := bytes.TrimLeft(v, " \t\r\n")
	if len(s) == 0 {
		return indefinido
	}
	switch s[0] {
	case 'n':
		return nulo
	case 't', 'f':
		return booleano
	case '"':
		return texto
	case '[':
		return lista
	case '{':
		return objeto
	default:
		return numero
	}
}

// numeroDe es el número que ve JavaScript. v es siempre un número JSON ya
// validado; un número enorme da ±Inf y uno diminuto da 0, como en JavaScript.
func numeroDe(v json.RawMessage) float64 {
	f, _ := strconv.ParseFloat(string(bytes.TrimSpace(v)), 64)
	return f
}

// verdadero es la verdad de JavaScript: indefinido y nulo son falsos; un
// booleano vale por su letra; un número es falso si es 0 (incluidos -0 y los
// que desbordan a 0); un texto es falso solo si está vacío; listas y objetos
// son siempre verdaderos.
func verdadero(v json.RawMessage) bool {
	switch claseDe(v) {
	case indefinido, nulo:
		return false
	case booleano:
		s := bytes.TrimLeft(v, " \t\r\n")
		return len(s) > 0 && s[0] == 't'
	case numero:
		return numeroDe(v) != 0
	case texto:
		return !bytes.Equal(bytes.TrimSpace(v), []byte(`""`))
	case lista, objeto:
		return true
	}
	return false
}

// propiedades lee las propiedades de v. Indefinido y nulo dan el TypeError de
// V8; un objeto da su mapa; cualquier otra clase da un mapa nil sin error,
// porque leer de un mapa nil da el undefined. nombre solo sirve para el mensaje.
func propiedades(v json.RawMessage, nombre string) (map[string]json.RawMessage, error) {
	switch claseDe(v) {
	case indefinido:
		return nil, errors.New("Cannot read properties of undefined (reading '" + nombre + "')")
	case nulo:
		return nil, errors.New("Cannot read properties of null (reading '" + nombre + "')")
	case objeto:
		var m map[string]json.RawMessage
		if err := json.Unmarshal(v, &m); err != nil {
			return nil, err
		}
		return m, nil
	default:
		return nil, nil
	}
}

// primero es (v || [])[0]. Un texto da su primera unidad UTF-16 escrita como
// texto JSON; un objeto, su propiedad "0"; una lista, su primer elemento; un
// número o un booleano, nada.
func primero(v json.RawMessage) (json.RawMessage, error) {
	if !verdadero(v) {
		return nil, nil
	}
	switch claseDe(v) {
	case lista:
		var elementosLista []json.RawMessage
		if err := json.Unmarshal(v, &elementosLista); err != nil {
			return nil, err
		}
		if len(elementosLista) == 0 {
			return nil, nil
		}
		return elementosLista[0], nil
	case objeto:
		m, err := propiedades(v, "0")
		if err != nil {
			return nil, err
		}
		return m["0"], nil
	case texto:
		return primeraUnidad(bytes.TrimSpace(v)), nil
	default: // numero, booleano
		return nil, nil
	}
}

// primeraUnidad porta `s[0]` de un texto JSON. Ya se ha comprobado que s[0] es
// la comilla de apertura.
func primeraUnidad(s []byte) json.RawMessage {
	if len(s) >= 3 && s[1] == '\\' && s[2] == 'u' {
		return json.RawMessage(`"` + string(s[1:7]) + `"`)
	}
	if len(s) >= 3 && s[1] == '\\' {
		return json.RawMessage(`"` + string(s[1:3]) + `"`)
	}
	r, tam := utf8.DecodeRune(s[1:])
	if r == utf8.RuneError && tam == 1 {
		return json.RawMessage(`"\ufffd"`)
	}
	if r > 0xFFFF {
		alto, _ := utf16.EncodeRune(r)
		return json.RawMessage(fmt.Sprintf("\"\\u%04x\"", alto))
	}
	return json.RawMessage(`"` + string(s[1:1+tam]) + `"`)
}

// elementos es lo que recorre `for (const x of v || [])`. Un texto no da
// ninguno; un número, un booleano u objeto dan el TypeError de V8.
func elementos(v json.RawMessage) ([]json.RawMessage, error) {
	if !verdadero(v) {
		return nil, nil
	}
	switch claseDe(v) {
	case lista:
		var lista []json.RawMessage
		if err := json.Unmarshal(v, &lista); err != nil {
			return nil, err
		}
		return lista, nil
	case texto:
		return nil, nil
	case numero:
		return nil, errors.New("number " + numeroJS(numeroDe(v)) + " is not iterable (cannot read property Symbol(Symbol.iterator))")
	case booleano:
		return nil, errors.New("boolean true is not iterable (cannot read property Symbol(Symbol.iterator))")
	default: // objeto
		return nil, errors.New("object is not iterable (cannot read property Symbol(Symbol.iterator))")
	}
}

// primerVerdadero es a || b: el primero que sea verdadero, o nil.
func primerVerdadero(valores ...json.RawMessage) json.RawMessage {
	for _, v := range valores {
		if verdadero(v) {
			return v
		}
	}
	return nil
}

// enteroJS es parseInt(s, 10) con resultado float64, que no pierde lo que
// JavaScript da por encima de 2^53. Sin cifras devuelve (0, false), el NaN.
func enteroJS(s string) (float64, bool) {
	i := 0
	for i < len(s) {
		r, tam := utf8.DecodeRuneInString(s[i:])
		if !js.EsEspacio(r) {
			break
		}
		i += tam
	}
	negativo := false
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		negativo = s[i] == '-'
		i++
	}
	inicio := i
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == inicio {
		return 0, false
	}
	f, _ := strconv.ParseFloat(s[inicio:i], 64)
	if negativo {
		f = -f
	}
	return f, true
}

// numeroJS es String(f). El 0 y el -0 salen como "0"; los infinitos, con su
// nombre; el resto, con la grafía de json.Marshal, que coincide con la de
// JavaScript.
func numeroJS(f float64) string {
	switch {
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	case f == 0:
		return "0"
	}
	b, _ := json.Marshal(f)
	return string(b)
}
