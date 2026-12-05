// Coincidencia entre el nombre de fichero de una candidata y el de la emisora.
package logos

import (
	"net/url"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"
)

// minimoCoincidencia es el largo mínimo de una variante normalizada para que
// cuente como coincidencia.
const minimoCoincidencia = 4

// CoincideNombre devuelve la longitud normalizada de la variante más larga que
// aparece en el último tramo de la ruta de la URL; 0 si no casa ninguna. El
// tramo pierde la extensión y la consulta, y se compara en minúsculas, sin
// tildes y sin nada que no sea letra o número. Las variantes ya vienen
// expandidas y las de menos de minimoCoincidencia caracteres no cuentan.
func CoincideNombre(direccion string, variantes []string) int {
	u, err := url.Parse(strings.TrimSpace(direccion))
	if err != nil {
		return 0
	}
	fichero := path.Base(u.Path)
	if fichero == "." || fichero == "/" || fichero == "" {
		return 0
	}
	if extension := path.Ext(fichero); extension != "" {
		fichero = strings.TrimSuffix(fichero, extension)
	}
	fichero = normalizarNombre(fichero)
	if fichero == "" {
		return 0
	}

	mayor := 0
	for _, variante := range variantes {
		normalizada := normalizarNombre(variante)
		longitud := utf8.RuneCountInString(normalizada)
		if longitud < minimoCoincidencia || longitud <= mayor {
			continue
		}
		if strings.Contains(fichero, normalizada) {
			mayor = longitud
		}
	}
	return mayor
}

// normalizarNombre deja solo letras y números en minúsculas y quita las
// tildes y otros signos diacríticos habituales.
func normalizarNombre(texto string) string {
	var salida strings.Builder
	for _, letra := range strings.ToLower(texto) {
		switch letra {
		case 'á', 'à', 'ä', 'â', 'ã', 'å':
			letra = 'a'
		case 'é', 'è', 'ë', 'ê':
			letra = 'e'
		case 'í', 'ì', 'ï', 'î':
			letra = 'i'
		case 'ó', 'ò', 'ö', 'ô', 'õ':
			letra = 'o'
		case 'ú', 'ù', 'ü', 'û':
			letra = 'u'
		case 'ç':
			letra = 'c'
		case 'ñ':
			letra = 'n'
		}
		if unicode.IsLetter(letra) || unicode.IsDigit(letra) {
			salida.WriteRune(letra)
		}
	}
	return salida.String()
}
