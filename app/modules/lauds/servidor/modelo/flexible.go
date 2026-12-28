// Tipos flexibles para los campos sueltos de Plex.
//
// Plex manda unos campos como número y otros como cadena, no siempre igual, y a
// veces null o nada; server.js hacía +x, x || 0, x || cadena vacía o !!x y
// seguía. Estos tipos hacen lo mismo al descodificar y nunca fallan: el valor
// cero es el de un campo ausente y Presente separa un número real de uno
// que no vino.
package modelo

import (
	"encoding/json"
	"math"
	"regexp"
	"strconv"

	"lauds/modules/lauds/servidor/js"
)

// numeroDecimal es la forma de un número que +s convierte como número. Va
// primero porque strconv.ParseFloat acepta textos que para +s son NaN (Inf,
// nan, 0x1p-2).
var numeroDecimal = regexp.MustCompile(`^[+-]?([0-9]+\.?[0-9]*|\.[0-9]+)([eE][+-]?[0-9]+)?$`)

// Numero es un valor suelto de Plex leído como +x en JavaScript. Su valor cero
// es el de un campo ausente.
type Numero struct {
	valor    float64 // +x, nunca NaN, infinito ni -0
	presente bool    // x != null
}

// UnmarshalJSON acepta cualquier valor JSON y nunca devuelve error.
func (n *Numero) UnmarshalJSON(datos []byte) error {
	*n = Numero{}
	if len(datos) == 0 {
		return nil
	}
	switch datos[0] {
	case 'n': // null: no está presente
		return nil
	case 't':
		n.valor = 1
	case 'f', '{', '[':
		n.valor = 0
	case '"':
		var s string
		if err := json.Unmarshal(datos, &s); err == nil {
			n.valor = NumeroDeTexto(s)
		}
	default:
		v, err := strconv.ParseFloat(string(datos), 64)
		if err == nil && !math.IsInf(v, 0) && v != 0 {
			n.valor = v
		}
	}
	n.presente = true
	return nil
}

// Valor es +x, con 0 donde JavaScript daba NaN, un infinito o -0.
func (n Numero) Valor() float64 {
	if math.IsNaN(n.valor) || math.IsInf(n.valor, 0) || n.valor == 0 {
		return 0
	}
	return n.valor
}

// Entero es Valor truncado hacia cero y saturado a los límites de int64.
func (n Numero) Entero() int64 {
	v := n.Valor()
	if v >= math.MaxInt64 {
		return math.MaxInt64
	}
	if v <= math.MinInt64 {
		return math.MinInt64
	}
	return int64(v)
}

// Presente es x != null: false si el campo faltaba o valía null.
func (n Numero) Presente() bool {
	return n.presente
}

// NumeroDeTexto es +s para una cadena, con 0 donde JavaScript daba NaN, un
// infinito o -0.
func NumeroDeTexto(s string) float64 {
	s = js.Recortar(s)
	if !numeroDecimal.MatchString(s) {
		return 0
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v == 0 {
		return 0
	}
	return v
}

// Texto es un valor suelto de Plex leído como x || "": la cadena si lo es, y ""
// con cualquier otro tipo.
type Texto string

// UnmarshalJSON acepta cualquier valor JSON y nunca devuelve error.
func (t *Texto) UnmarshalJSON(datos []byte) error {
	*t = ""
	if len(datos) > 0 && datos[0] == '"' {
		var s string
		if err := json.Unmarshal(datos, &s); err == nil {
			*t = Texto(s)
		}
	}
	return nil
}

// Logico es un valor suelto de Plex leído como !!x.
type Logico bool

// UnmarshalJSON acepta cualquier valor JSON y nunca devuelve error.
func (l *Logico) UnmarshalJSON(datos []byte) error {
	*l = false
	if len(datos) == 0 {
		return nil
	}
	switch datos[0] {
	case 't', '{', '[':
		*l = true
	case 'f', 'n':
		*l = false
	case '"':
		*l = len(datos) > 2
	default:
		v, _ := strconv.ParseFloat(string(datos), 64)
		*l = v != 0
	}
	return nil
}
