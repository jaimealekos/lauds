// Semántica de JavaScript que el servidor Node usaba sin decirlo.
//
// Go y JavaScript no coinciden en cosas que, al migrar el servidor, cambian el
// resultado: \s, parseInt, encodeURIComponent, toFixed, Math.round y el recorte
// de cadenas. Este paquete las reproduce tal cual, con los valores comprobados
// contra Node 24, para no tener que pensar en cada sitio qué haría el
// JavaScript.
package js

import (
	"math"
	"math/big"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ClaseEspacio es la clase \s de JavaScript escrita para el regexp de Go, cuyo
// \s es solo ASCII y además no incluye U+000B. Todo \s de una expresión de
// JavaScript se porta con esta clase, nunca con el \s de Go.
const ClaseEspacio = `[\t\n\v\f\r \x{00A0}\x{1680}\x{2000}-\x{200A}\x{2028}\x{2029}\x{202F}\x{205F}\x{3000}\x{FEFF}]`

// EsEspacio devuelve true exactamente para los caracteres que casan con \s en
// JavaScript. U+0085 y U+200B no están entre ellos.
func EsEspacio(c rune) bool {
	switch {
	case c >= '\t' && c <= '\r': // U+0009–U+000D
		return true
	case c == ' ':
		return true
	case c == '\u00A0':
		return true
	case c == '\u1680':
		return true
	case c >= '\u2000' && c <= '\u200A':
		return true
	case c == '\u2028' || c == '\u2029':
		return true
	case c == '\u202F' || c == '\u205F':
		return true
	case c == '\u3000':
		return true
	case c == '\uFEFF':
		return true
	}
	return false
}

// Recortar equivale a String.prototype.trim: quita por los dos lados los
// caracteres de EsEspacio.
func Recortar(s string) string {
	return strings.TrimFunc(s, EsEspacio)
}

// Entero equivale a parseInt(s, 10): salta los espacios del principio, admite
// un signo + o - y toma los dígitos ASCII que sigan. Sin ningún dígito devuelve
// (0, false), que es el NaN de JavaScript; si el número no cabe en int64,
// satura al máximo o al mínimo, donde JavaScript daría Infinity.
func Entero(s string) (int64, bool) {
	i := 0
	for i < len(s) {
		r, tam := utf8.DecodeRuneInString(s[i:])
		if !EsEspacio(r) {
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
	n, err := strconv.ParseInt(s[inicio:i], 10, 64)
	if err != nil {
		// Con solo dígitos, el único error posible es que no quepa.
		if negativo {
			return math.MinInt64, true
		}
		return math.MaxInt64, true
	}
	if negativo {
		return -n, true
	}
	return n, true
}

// CodificarComponente equivale a encodeURIComponent: deja igual A-Z a-z 0-9 y
// - _ . ! ~ * ' ( ), y cada otro byte del UTF-8 sale como %XX en mayúsculas.
func CodificarComponente(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' ||
			c == '-' || c == '_' || c == '.' || c == '!' || c == '~' ||
			c == '*' || c == '\'' || c == '(' || c == ')' {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&0x0F])
	}
	return b.String()
}

// FijarDecimales equivale a Number.prototype.toFixed(decimales), con decimales
// entre 0 y 20. El redondeo se hace sobre el valor binario exacto con math/big,
// nunca con strconv ni fmt, que redondean los empates al par: el empate exacto
// se resuelve hacia arriba, como JavaScript.
func FijarDecimales(x float64, decimales int) string {
	if math.IsNaN(x) {
		return "NaN"
	}
	if math.IsInf(x, 1) {
		return "Infinity"
	}
	if math.IsInf(x, -1) {
		return "-Infinity"
	}
	negativo := x < 0 // el -0 no cuenta como negativo
	absoluto := math.Abs(x)
	if absoluto >= 1e21 {
		// Es el mismo texto que String(x): notación exponencial.
		texto := strconv.FormatFloat(absoluto, 'e', -1, 64)
		if negativo {
			return "-" + texto
		}
		return texto
	}
	racional := new(big.Rat).SetFloat64(absoluto)
	potencia := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(decimales)), nil)
	racional.Mul(racional, new(big.Rat).SetInt(potencia))
	texto := redondearMitadArriba(racional).String()
	if decimales > 0 {
		for len(texto) <= decimales {
			texto = "0" + texto
		}
		texto = texto[:len(texto)-decimales] + "." + texto[len(texto)-decimales:]
	}
	if negativo {
		return "-" + texto
	}
	return texto
}

// redondearMitadArriba devuelve el entero más cercano al racional no negativo
// r, y el mayor de los dos si queda justo en medio.
func redondearMitadArriba(r *big.Rat) *big.Int {
	cociente := new(big.Int)
	resto := new(big.Int)
	cociente.QuoRem(r.Num(), r.Denom(), resto)
	if new(big.Int).Lsh(resto, 1).Cmp(r.Denom()) >= 0 {
		cociente.Add(cociente, big.NewInt(1))
	}
	return cociente
}

// Redondear equivale a Math.round: redondea al entero más cercano y, en el
// empate, hacia arriba. Un cero resultante se devuelve como +0. NaN e
// infinitos se devuelven tal cual.
func Redondear(x float64) float64 {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return x
	}
	f := math.Floor(x)
	if x-f >= 0.5 {
		f++
	}
	if f == 0 {
		return 0 // +0
	}
	return f
}
