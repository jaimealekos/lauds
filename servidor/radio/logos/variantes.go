// Variantes del nombre de una emisora para las búsquedas de logo.
package logos

import (
	"regexp"
	"strings"
)

// reFrecuencia reconoce una frecuencia suelta, como «102.5».
var reFrecuencia = regexp.MustCompile(`^\d+[.,]\d+$`)

// reFrecuenciaFM reconoce la frecuencia pegada a la banda, como «FM102.5».
var reFrecuenciaFM = regexp.MustCompile(`(?i)^(fm|am)\d+(?:[.,]\d+)?$`)

// reNumero reconoce un número que puede ser una frecuencia.
var reNumero = regexp.MustCompile(`^\d+(?:[.,]\d+)?$`)

// genericos son las palabras finales que no distinguen una emisora.
var genericos = map[string]bool{
	"españa": true, "spain": true, "principal": true, "directo": true,
	"online": true, "live": true, "oficial": true, "hd": true,
	"fm": true, "am": true,
}

// VariantesNombre devuelve, sin repetir y en orden, como mucho cuatro formas
// de buscar el nombre: el nombre tal cual; la parte anterior a un separador
// (« - », « – », « | » o « (»); la posterior a « - »/« – » si tiene al menos
// dos palabras; y el nombre sin sus palabras finales genéricas.
func VariantesNombre(nombre string) []string {
	nombre = strings.TrimSpace(nombre)
	if nombre == "" {
		return []string{}
	}

	variantes := make([]string, 0, 4)
	vistas := make(map[string]bool)
	añadir := func(variante string) {
		variante = strings.TrimSpace(variante)
		if variante == "" || vistas[variante] {
			return
		}
		vistas[variante] = true
		variantes = append(variantes, variante)
	}

	añadir(nombre)

	antes, despues, esGuion := separarNombre(nombre)
	añadir(antes)
	if esGuion && len(strings.Fields(despues)) >= 2 {
		añadir(despues)
	}
	añadir(sinGenericos(nombre))

	if len(variantes) > 4 {
		variantes = variantes[:4]
	}
	return variantes
}

// separarNombre parte por el primer separador que aparezca y dice si era un
// guion (los únicos cuyo lado derecho vale como variante).
func separarNombre(nombre string) (antes, despues string, esGuion bool) {
	separadores := []string{" - ", " – ", " | ", " ("}
	indice := -1
	separador := ""
	for _, s := range separadores {
		if i := strings.Index(nombre, s); i >= 0 && (indice < 0 || i < indice) {
			indice = i
			separador = s
		}
	}
	if indice < 0 {
		return nombre, "", false
	}
	antes = strings.TrimSpace(nombre[:indice])
	despues = strings.TrimSpace(nombre[indice+len(separador):])
	return antes, despues, separador == " - " || separador == " – "
}

// sinGenericos quita del final las palabras que no identifican la emisora,
// incluidas las bandas y frecuencias.
func sinGenericos(nombre string) string {
	palabras := strings.Fields(nombre)
	for len(palabras) > 0 {
		ultima := minusculas(palabras[len(palabras)-1])
		if len(palabras) >= 2 && ultima == "vivo" && minusculas(palabras[len(palabras)-2]) == "en" {
			palabras = palabras[:len(palabras)-2]
			continue
		}
		if reFrecuenciaFM.MatchString(ultima) || reFrecuencia.MatchString(ultima) {
			palabras = palabras[:len(palabras)-1]
			continue
		}
		if genericos[ultima] {
			palabras = palabras[:len(palabras)-1]
			// «FM»/«AM» arrastra la frecuencia que lleve detrás.
			if (ultima == "fm" || ultima == "am") && len(palabras) > 0 {
				if reNumero.MatchString(minusculas(palabras[len(palabras)-1])) {
					palabras = palabras[:len(palabras)-1]
				}
			}
			continue
		}
		if reNumero.MatchString(ultima) && len(palabras) >= 2 {
			anterior := minusculas(palabras[len(palabras)-2])
			if anterior == "fm" || anterior == "am" {
				palabras = palabras[:len(palabras)-2]
				continue
			}
		}
		break
	}
	resultado := strings.TrimSpace(strings.Join(palabras, " "))
	return strings.TrimSpace(strings.TrimRight(resultado, " -–|("))
}

// minusculas recorta la puntuación final y devuelve la palabra en minúsculas.
func minusculas(palabra string) string {
	return strings.ToLower(strings.TrimRight(palabra, ".,;:!?¡¿()[]{}"))
}
