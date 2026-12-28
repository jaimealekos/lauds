// Formato del bloque de apuntes dentro del summary de Plex.
//
// Plex no tiene campo de notas: para playlist, colección y pista el summary
// entero es el apunte. Álbum y artista sí traen su propia reseña o biografía,
// y el apunte de lauds va ARRIBA, separado por una marca fija, dejando intacto
// el texto que baja Plex. Este paquete define ese formato en funciones puras,
// sin red, disco ni estado, para que el resto del servidor lo comparta.
package apuntes

import (
	"strings"

	"lauds/modules/lauds/servidor/js"
)

// Marca es la línea que separa el apunte del texto original de Plex. Es fija y
// se guarda tal cual; el texto de Plex nunca se toca.
const Marca = "--- lauds ---"

// Separar parte un summary de Plex en el apunte de lauds y el texto original.
// Sin marca: apunte "" y el summary entero como texto. No falla nunca.
func Separar(summary string) (apunte string, texto string) {
	lineas := strings.Split(summary, "\n")
	for i, linea := range lineas {
		// TrimSuffix admite la marca escrita con final \r\n, y Recortar los
		// espacios que alguien le haya dejado alrededor al editarla a mano.
		if js.Recortar(strings.TrimSuffix(linea, "\r")) != Marca {
			continue
		}
		apunte = js.Recortar(strings.Join(lineas[:i], "\n"))
		// Tras la marca pueden quedar varias líneas vacías (la nuestra es una);
		// se saltan todas, pero no se recorta nada del texto que venga detrás.
		j := i + 1
		for j < len(lineas) && strings.TrimSuffix(lineas[j], "\r") == "" {
			j++
		}
		return apunte, strings.Join(lineas[j:], "\n")
	}
	return "", summary
}

// Juntar monta el summary que se guarda en Plex: el apunte arriba, la marca y
// el texto original debajo. Con apunte vacío devuelve texto sin tocar (sin
// marca), de modo que borrar un apunte que no existía no escribe nada raro.
func Juntar(apunte string, texto string) string {
	a := js.Recortar(apunte)
	if a == "" {
		return texto
	}
	t := js.Recortar(texto)
	if t == "" {
		return a + "\n\n" + Marca
	}
	return a + "\n\n" + Marca + "\n\n" + t
}

// DeFicha es el apunte de un álbum o un artista tal y como lo lee el índice:
// solo el bloque de arriba, nunca la reseña entera. "" si no hay apunte.
func DeFicha(summary string) string {
	apunte, _ := Separar(summary)
	return js.Recortar(apunte)
}

// DePista es el apunte de una pista: su summary entero, recortado. "" si no
// hay apunte.
func DePista(summary string) string {
	return js.Recortar(summary)
}
