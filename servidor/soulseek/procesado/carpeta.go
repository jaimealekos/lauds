package procesado

import (
	"regexp"
	"strconv"
	"strings"
)

// datosCarpeta es lo que dice el nombre de una carpeta de disco.
type datosCarpeta struct {
	artista, disco string
	anio           int // 0 = no dice
}

var (
	reArtistaAnioDisco = regexp.MustCompile(`^(.+?)\s+-\s+((?:19|20)\d\d)\s+-\s+(.+)$`)
	reArtistaDiscoAnio = regexp.MustCompile(`^(.+?)\s+-\s+(.+?)\s*[(\[]((?:19|20)\d\d)[)\]]`)
	reArtistaDisco     = regexp.MustCompile(`^(.+?)\s+-\s+(.+)$`)
	reAnioSuelto       = regexp.MustCompile(`(?:^|\D)((?:19|20)\d\d)(?:\D|$)`)
	reGrupoFinal       = regexp.MustCompile(`\s*[(\[]([^)\]]*)[)\]]\s*$`)
	reTecnico          = regexp.MustCompile(`(?i)^(?:flac|mp3|ape|alac|wv|lossless|v0|v2|web|cdda?|vinyl|\d{4}|\d+(?:[-/ ]\d+)*\s*(?:bit|khz|kbps|k)?(?:[-/ ]\d+\s*(?:bit|khz|kbps|k)?)*)$`)
)

// analizarNombreCarpeta entiende «Artista - Año - Disco», «Artista - Disco
// (Año)» y «Artista - Disco»; sin « - » todo el nombre es el disco. Los grupos
// técnicos del final ([FLAC], [24-96], (2005)) no entran en el disco.
func analizarNombreCarpeta(nombre string) datosCarpeta {
	nombre = strings.TrimSpace(nombre)
	var d datosCarpeta
	if m := reArtistaAnioDisco.FindStringSubmatch(nombre); m != nil {
		d.artista, d.anio, d.disco = m[1], atoiSeguro(m[2]), m[3]
	} else if m := reArtistaDiscoAnio.FindStringSubmatch(nombre); m != nil {
		d.artista, d.disco, d.anio = m[1], m[2], atoiSeguro(m[3])
	} else if m := reArtistaDisco.FindStringSubmatch(nombre); m != nil {
		d.artista, d.disco = m[1], m[2]
	} else {
		d.disco = nombre
	}
	if d.anio == 0 {
		if m := reAnioSuelto.FindStringSubmatch(nombre); m != nil {
			d.anio = atoiSeguro(m[1])
		}
	}
	d.artista = strings.TrimSpace(d.artista)
	d.disco = quitarGruposTecnicos(d.disco)
	return d
}

// quitarGruposTecnicos recorta del final del disco los grupos entre corchetes
// o paréntesis que solo dicen formato, calidad o año.
func quitarGruposTecnicos(disco string) string {
	for {
		m := reGrupoFinal.FindStringSubmatchIndex(disco)
		if m == nil || !reTecnico.MatchString(strings.TrimSpace(disco[m[2]:m[3]])) {
			return strings.TrimSpace(disco)
		}
		disco = disco[:m[0]]
	}
}

func atoiSeguro(texto string) int {
	n, _ := strconv.Atoi(texto)
	return n
}

// DatosDeCarpeta deduce artista, disco y año del nombre de una carpeta de red
// (las mismas reglas que usa Proponer). El servidor lo usa para el artista y el
// disco del trabajo suelto y para buscar su portada (T22).
func DatosDeCarpeta(nombre string) (artista, disco string, anio int) {
	d := analizarNombreCarpeta(nombre)
	return d.artista, d.disco, d.anio
}
