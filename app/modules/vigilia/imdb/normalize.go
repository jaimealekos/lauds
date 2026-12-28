// Módulo imdb: descarga los ficheros públicos de IMDb y los convierte en
// intermedios filtrados, en streaming y con poca memoria.
package imdb

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Normalize pasa a minúsculas, quita tildes y diacríticos latinos, cambia
// todo lo que no sea letra o dígito por un espacio y junta los espacios.
func Normalize(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	needSpace := false
	for _, r := range s {
		r = unicode.ToLower(r)
		if r >= 0x0300 && r <= 0x036F {
			continue // marcas combinantes: se quitan sin dejar hueco
		}
		mapped := foldRune(r)
		for _, mr := range mapped {
			if unicode.IsLetter(mr) || unicode.IsDigit(mr) {
				if needSpace && b.Len() > 0 {
					b.WriteByte(' ')
				}
				needSpace = false
				b.WriteRune(mr)
			} else {
				needSpace = true
			}
		}
	}
	return b.String()
}

// Words devuelve las palabras distintas de Normalize(s) de 2 o más runas, en
// orden de aparición.
func Words(s string) []string {
	fields := strings.Fields(Normalize(s))
	seen := make(map[string]struct{}, len(fields))
	out := make([]string, 0, len(fields))
	for _, word := range fields {
		if utf8.RuneCountInString(word) < 2 {
			continue
		}
		if _, ok := seen[word]; ok {
			continue
		}
		seen[word] = struct{}{}
		out = append(out, word)
	}
	return out
}

// foldRune traduce una runa ya pasada a minúsculas a su forma sin diacríticos
// ni ligaduras. Lo que no está en la tabla se deja tal cual.
func foldRune(r rune) string {
	if s, ok := latinFold[r]; ok {
		return s
	}
	return string(r)
}

var latinFold = map[rune]string{
	'á': "a", 'à': "a", 'â': "a", 'ä': "a", 'ã': "a", 'å': "a", 'ā': "a", 'ă': "a", 'ą': "a",
	'æ': "ae",
	'ć': "c", 'ĉ': "c", 'ċ': "c", 'č': "c",
	'ç': "c",
	'ď': "d", 'đ': "d", 'ð': "d",
	'é': "e", 'è': "e", 'ê': "e", 'ë': "e", 'ē': "e", 'ĕ': "e", 'ė': "e", 'ę': "e", 'ě': "e",
	'ĝ': "g", 'ğ': "g", 'ġ': "g", 'ģ': "g",
	'ĥ': "h", 'ħ': "h",
	'í': "i", 'ì': "i", 'î': "i", 'ï': "i", 'ĩ': "i", 'ī': "i", 'ĭ': "i", 'į': "i", 'ı': "i",
	'ĵ': "j",
	'ķ': "k",
	'ĺ': "l", 'ļ': "l", 'ľ': "l", 'ŀ': "l", 'ł': "l",
	'ñ': "n", 'ń': "n", 'ņ': "n", 'ň': "n", 'ŉ': "n", 'ŋ': "n",
	'ó': "o", 'ò': "o", 'ô': "o", 'ö': "o", 'õ': "o", 'ō': "o", 'ŏ': "o", 'ő': "o", 'ø': "o",
	'œ': "oe",
	'ŕ': "r", 'ŗ': "r", 'ř': "r",
	'ś': "s", 'ŝ': "s", 'ş': "s", 'š': "s", 'ſ': "s", 'ș': "s",
	'ß': "ss",
	'ţ': "t", 'ť': "t", 'ŧ': "t", 'ț': "t",
	'þ': "th",
	'ú': "u", 'ù': "u", 'û': "u", 'ü': "u", 'ũ': "u", 'ū': "u", 'ŭ': "u", 'ů': "u", 'ű': "u", 'ų': "u",
	'ŵ': "w",
	'ý': "y", 'ÿ': "y", 'ŷ': "y",
	'ź': "z", 'ż': "z", 'ž': "z",
}
