package exportar

import (
	"strings"

	"lauds/modules/lauds/servidor/js"
)

// El reparto de la sílaba Hangul: 0xAC00 es el primer código y 0xD7A3 el
// último; 28 son las 27 consonantes finales más «ninguna». Las sílabas sin
// consonante final se descomponen en dos jamo (dos unidades UTF-16).
const (
	primeraSilabaHangul = 0xAC00
	ultimaSilabaHangul  = 0xD7A3
	finalesHangul       = 28
	primeraMarca        = 0x0300 // marcas diacríticas combinantes
	ultimaMarca         = 0x036F
	ultimoBMP           = 0xFFFF // lo que cabe en una unidad UTF-16
)

// Caracteres que encodeURIComponent deja pasar y en esta cabecera sobran.
var sobrantes = strings.NewReplacer("'", "%27", "(", "%28", ")", "%29", "*", "%2A")

// asciiDe da el texto que deja r en el filename= de disposicionAdjunto de Node:
// su descomposición si la tabla la trae, y si no lo que JavaScript deja para
// cada punto de código por separado.
func asciiDe(r rune) string {
	if texto, ok := descomponer(r); ok {
		return texto
	}
	switch {
	case r >= primeraSilabaHangul && r <= ultimaSilabaHangul:
		if (r-primeraSilabaHangul)%finalesHangul == 0 {
			return "__"
		}
		return "___"
	case r >= primeraMarca && r <= ultimaMarca:
		return ""
	case r == '"' || r == '\\':
		return "_"
	case r >= ' ' && r <= '~':
		return string(r)
	case r > ultimoBMP:
		return "__"
	}
	return "_"
}

// DisposicionAdjunto equivale a disposicionAdjunto: el valor de la cabecera
// Content-Disposition que descarga el fichero nombreFichero, con el nombre en
// ASCII para los clientes viejos y el de verdad codificado en filename*.
func DisposicionAdjunto(nombreFichero string) string {
	var ascii strings.Builder
	for _, r := range nombreFichero {
		ascii.WriteString(asciiDe(r))
	}
	codificado := sobrantes.Replace(js.CodificarComponente(nombreFichero))
	return `attachment; filename="` + ascii.String() + `"; filename*=UTF-8''` + codificado
}
