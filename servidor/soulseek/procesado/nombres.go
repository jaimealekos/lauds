package procesado

import (
	"fmt"
	"strings"
)

// caracteresInvalidos no pueden ir en un nombre de fichero de Windows ni de Linux.
const caracteresInvalidos = `<>:"/\|?*`

// extensionesBasura son las que se borran de una carpeta procesada.
var extensionesBasura = map[string]bool{"url": true, "lnk": true, "db": true, "exe": true}

// nombresBasura son los ficheros basura que se reconocen por su nombre entero.
var nombresBasura = map[string]bool{"thumbs.db": true, "desktop.ini": true}

// EsBasura dice si un fichero se borra al procesar: accesos directos, bases de
// miniaturas y ejecutables. Se conservan .cue, .log e imágenes.
func EsBasura(nombre string) bool {
	minuscula := strings.ToLower(nombre)
	if nombresBasura[minuscula] {
		return true
	}
	i := strings.LastIndexByte(minuscula, '.')
	return i >= 0 && extensionesBasura[minuscula[i+1:]]
}

// LimpiarNombre cambia por «_» los caracteres no válidos en un nombre de
// fichero y quita los espacios y puntos del final.
func LimpiarNombre(texto string) string {
	var b strings.Builder
	for _, r := range texto {
		if r < ' ' || strings.ContainsRune(caracteresInvalidos, r) {
			r = '_'
		}
		b.WriteRune(r)
	}
	return strings.TrimRight(strings.TrimSpace(b.String()), ". ")
}

// NombrePista es el nombre de fichero de una pista: «NN - Artista - Título.ext».
// ext lleva el punto. Un artista o título vacío se omite.
func NombrePista(numero int, artista, titulo, ext string) string {
	partes := []string{fmt.Sprintf("%02d", numero)}
	for _, parte := range []string{artista, titulo} {
		if limpio := LimpiarNombre(parte); limpio != "" {
			partes = append(partes, limpio)
		}
	}
	return strings.Join(partes, " - ") + ext
}

// CarpetaDeDisco es la subcarpeta de un disco de un álbum múltiple: «CD1».
func CarpetaDeDisco(numero int) string {
	return fmt.Sprintf("CD%d", numero)
}

// prefijosNoArtista son comienzos de un tramo que es una parte o un disco, no un
// artista: «Parte 2 - Título», «CD1 - Título», «Acto 3 - Título».
var prefijosNoArtista = []string{"parte", "part", "pt.", "cd", "disc", "act", "acto"}

// pareceArtista dice si el primer tramo de un nombre puede ser un artista: no
// empieza por una palabra de parte o disco (heurística de la tarea 42).
func pareceArtista(texto string) bool {
	b := strings.ToLower(strings.TrimSpace(texto))
	for _, p := range prefijosNoArtista {
		if !strings.HasPrefix(b, p) {
			continue
		}
		if resto := b[len(p):]; resto == "" || resto[0] < 'a' || resto[0] > 'z' {
			return false
		}
	}
	return true
}

// partirNombrePista saca el artista y el título del nombre de una pista de
// recopilatorio: «NN - Artista - Título» o «NN. Artista - Título» (también
// «1-05 Artista - Título» y «03_Artista - Título»). Solo se toma el primer
// tramo como artista si no empieza por «Parte/Part/Pt./CD/Disc/Act/Acto»
// (entonces todo el texto es el título). Sin artista reconocible devuelve el
// título entero y el artista vacío.
func partirNombrePista(nombre string) (artista, titulo string) {
	titulo = tituloDeFichero(nombre)
	if antes, despues, ok := strings.Cut(titulo, " - "); ok {
		if a := strings.TrimSpace(antes); a != "" && pareceArtista(a) {
			return a, strings.TrimSpace(despues)
		}
	}
	return "", titulo
}
