package procesado

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"lauds/modules/lauds/servidor/edicion/etiquetas"
	"lauds/modules/lauds/servidor/soulseek/puntuacion"
)

// numeroSinPista ordena al final las pistas sin número reconocible.
const numeroSinPista = 1 << 30

// fichero es un fichero de audio de la carpeta del trabajo.
type fichero struct {
	rel    string // relativo a la carpeta, con barras normales
	abs    string
	nombre string
	disco  int // número de su carpeta CDn, o 0 si no está en una
}

var (
	reDiscoPista     = regexp.MustCompile(`^\d{1,2}-\d{2}[\s._)-]+`)
	rePistaInicial   = regexp.MustCompile(`^\d{1,3}(?:[\s._)-]+|$)`)
	reDigitosAlFinal = regexp.MustCompile(`\d+$`)
)

// Audio devuelve las rutas (relativas, con barras normales) de los ficheros de
// audio de la carpeta.
func Audio(carpeta string) ([]string, error) {
	lista, err := listarAudio(carpeta)
	if err != nil {
		return nil, err
	}
	rutas := make([]string, len(lista))
	for i, f := range lista {
		rutas[i] = f.rel
	}
	return rutas, nil
}

// listarAudio recorre la carpeta y devuelve sus ficheros de audio.
func listarAudio(carpeta string) ([]fichero, error) {
	var lista []fichero
	err := filepath.WalkDir(carpeta, func(ruta string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !puntuacion.EsAudio(puntuacion.Extension(d.Name())) {
			return nil
		}
		rel, err := filepath.Rel(carpeta, ruta)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		lista = append(lista, fichero{rel: rel, abs: ruta, nombre: d.Name(), disco: discoDeRuta(rel)})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("No se pudo recorrer la carpeta %s: %w", carpeta, err)
	}
	return lista, nil
}

// discoDeRuta es el número de la primera carpeta CDn de la ruta, o 0.
func discoDeRuta(rel string) int {
	tramos := strings.Split(rel, "/")
	for _, t := range tramos[:len(tramos)-1] {
		if puntuacion.EsCarpetaDeDisco(t) {
			n, _ := strconv.Atoi(reDigitosAlFinal.FindString(strings.TrimSpace(t)))
			return n
		}
	}
	return 0
}

// leerTodas lee las etiquetas de todos los ficheros, en el mismo orden.
func leerTodas(audio []fichero, l Lector) []Leida {
	leidas := make([]Leida, len(audio))
	for i, f := range audio {
		leidas[i] = leerFichero(l, f.abs)
	}
	return leidas
}

// mayoria devuelve el valor más repetido (sin distinguir mayúsculas; empate: el
// primero en aparecer), cuántas veces sale y cuántos valores no estaban vacíos.
func mayoria(valores []string) (valor string, votos, total int) {
	cuenta := map[string]int{}
	var orden []string
	for _, v := range valores {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		total++
		clave := strings.ToLower(v)
		if cuenta[clave] == 0 {
			orden = append(orden, v)
		}
		cuenta[clave]++
	}
	for _, v := range orden {
		if n := cuenta[strings.ToLower(v)]; n > votos {
			valor, votos = v, n
		}
	}
	return valor, votos, total
}

// EsVariosArtistas dice si un nombre de artista del álbum es un alias de
// «varios artistas»; la lista vive en `servidor/edicion/etiquetas`.
func EsVariosArtistas(nombre string) bool {
	return etiquetas.EsVariosArtistas(nombre)
}

// votoAlbumArtista deja el ALBUMARTIST listo para contar la mayoría: todos los
// alias de varios suman como un único voto común.
func votoAlbumArtista(nombre string) string {
	if EsVariosArtistas(nombre) {
		return ArtistaVarios
	}
	return strings.TrimSpace(nombre)
}

// reColaboracion recorta de un ARTIST el «feat./ft./featuring/with/vs.» y lo que
// le sigue, para que «Pixies feat. X» y «Pixies» cuenten como el mismo artista.
var reColaboracion = regexp.MustCompile(`(?i)\s+(?:feat|ft|featuring|with|vs)\.?\s+.+$`)

// sinColaboracion quita el sufijo de colaboración de un nombre de artista.
func sinColaboracion(artista string) string {
	return strings.TrimSpace(reColaboracion.ReplaceAllString(artista, ""))
}

// carpetaDeVarios dice si el nombre de una carpeta empieza por un alias de
// varios artistas («VA - Disco», «V.A. - Disco (2001)»).
func carpetaDeVarios(nombre string) bool {
	prefijo := nombre
	if antes, _, ok := strings.Cut(nombre, " - "); ok {
		prefijo = antes
	}
	return EsVariosArtistas(prefijo)
}

// mayoriaDeCompilacion dice si más de la mitad de las pistas llevan la marca de
// recopilatorio (COMPILATION=1 / TCMP=1).
func mayoriaDeCompilacion(leidas []Leida) bool {
	if len(leidas) == 0 {
		return false
	}
	marcadas := 0
	for _, l := range leidas {
		if l.Compilacion {
			marcadas++
		}
	}
	return marcadas*2 > len(leidas)
}

// decidirArtista elige el artista del disco y si es un recopilatorio:
//   - (a) la mayoría de ALBUMARTIST (los alias de varios cuentan como un solo
//     voto): si es un alias, es recopilatorio; si no, ese es el artista y manda
//     sobre (b) y (c) (la marca se retira al escribir);
//   - (b) la mayoría de las pistas lleva la marca de recopilatorio;
//   - (c) el nombre de la carpeta empieza por un alias de varios;
//   - (d) sin ALBUMARTIST, el ARTIST que lleva más de la mitad de las pistas
//     (quitados antes los sufijos de colaboración); si ninguno llega a la mitad
//     pero el artista de la carpeta (el que deduce el nombre) es el más
//     repetido, se usa ese; si no, «Various Artists» (varios es true).
//
// Sin etiquetas y sin alias en la carpeta devuelve "".
func decidirArtista(leidas []Leida, nombreCarpeta, artistaCarpeta string) (artista string, varios bool) {
	albumArtistas := make([]string, len(leidas))
	artistas := make([]string, len(leidas))
	for i, l := range leidas {
		albumArtistas[i], artistas[i] = votoAlbumArtista(l.ArtistaDisco), sinColaboracion(l.Artista)
	}
	if v, _, _ := mayoria(albumArtistas); v != "" {
		if EsVariosArtistas(v) {
			return ArtistaVarios, true
		}
		return v, false
	}
	if mayoriaDeCompilacion(leidas) {
		return ArtistaVarios, true
	}
	if carpetaDeVarios(nombreCarpeta) {
		return ArtistaVarios, true
	}
	v, votos, total := mayoria(artistas)
	switch {
	case total == 0:
		return "", false
	case votos*2 > total:
		return v, false
	case artistaCarpeta != "" && strings.EqualFold(artistaCarpeta, v):
		return artistaCarpeta, false
	}
	return ArtistaVarios, true
}

// decidirDisco elige la mayoría de ALBUM, o el disco que sale de la carpeta.
func decidirDisco(leidas []Leida, deCarpeta string) string {
	discos := make([]string, len(leidas))
	for i, l := range leidas {
		discos[i] = l.Disco
	}
	if v, _, _ := mayoria(discos); v != "" {
		return v
	}
	return deCarpeta
}

// anioPlausible dice si un año es de un disco real.
func anioPlausible(anio, actual int) bool {
	return anio >= anioMinimo && anio <= actual+margenAnio
}

// decidirAnio elige el año plausible más antiguo entre las etiquetas (DATE y
// originales) y el de la carpeta. 0 = ninguno.
func decidirAnio(leidas []Leida, deCarpeta, actual int) int {
	candidatos := []int{deCarpeta}
	for _, l := range leidas {
		candidatos = append(candidatos, l.Anio, l.AnioOriginal)
	}
	elegido := 0
	for _, a := range candidatos {
		if anioPlausible(a, actual) && (elegido == 0 || a < elegido) {
			elegido = a
		}
	}
	return elegido
}

// anioAlInicio lee un año si el texto empieza por 4 cifras.
func anioAlInicio(texto string) int {
	texto = strings.TrimSpace(texto)
	if len(texto) < 4 {
		return 0
	}
	n, err := strconv.Atoi(texto[:4])
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// armarPistas ordena las pistas por disco, número y nombre, y les da título
// (etiqueta o nombre de fichero) y artista (etiqueta o el del disco). En un
// recopilatorio, una pista sin ARTIST lo saca del nombre «NN - Artista - Título»;
// si el nombre tampoco lo dice, se queda sin artista (no «Various Artists»).
func armarPistas(audio []fichero, leidas []Leida, artistaDisco string, varios bool) []Pista {
	pistas := make([]Pista, len(audio))
	for i, f := range audio {
		l := leidas[i]
		disco := f.disco
		if disco == 0 {
			disco = max(l.NumeroDisco, discoPorDefecto)
		}
		numero := l.NumeroPista
		if numero == 0 {
			numero = puntuacion.NumeroDePista(f.nombre)
		}
		artista := strings.TrimSpace(l.Artista)
		titulo := strings.TrimSpace(l.Titulo)
		if varios && artista == "" {
			if deArtista, deTitulo := partirNombrePista(f.nombre); deArtista != "" {
				artista = deArtista
				if titulo == "" {
					titulo = deTitulo
				}
			}
		}
		if titulo == "" {
			titulo = tituloDeFichero(f.nombre, artista, artistaDisco)
		}
		if artista == "" && !varios {
			artista = artistaDisco
		}
		pistas[i] = Pista{Ruta: f.rel, Disco: disco, Numero: numero, Titulo: titulo, Artista: artista}
	}
	sort.SliceStable(pistas, func(i, j int) bool {
		a, b := pistas[i], pistas[j]
		if a.Disco != b.Disco {
			return a.Disco < b.Disco
		}
		if na, nb := ordenNumero(a.Numero), ordenNumero(b.Numero); na != nb {
			return na < nb
		}
		return a.Ruta < b.Ruta
	})
	numerarHuecos(pistas)
	return pistas
}

func ordenNumero(n int) int {
	if n == 0 {
		return numeroSinPista
	}
	return n
}

// numerarHuecos da a las pistas sin número su posición dentro del disco.
func numerarHuecos(pistas []Pista) {
	posicion := map[int]int{}
	for i := range pistas {
		posicion[pistas[i].Disco]++
		if pistas[i].Numero == 0 {
			pistas[i].Numero = posicion[pistas[i].Disco]
		}
	}
}

// tituloDeFichero saca el título del nombre de un fichero: sin extensión, sin
// número de pista al principio y sin el artista conocido que lo antecede.
func tituloDeFichero(nombre string, artistas ...string) string {
	titulo := strings.TrimSuffix(nombre, filepath.Ext(nombre))
	if quitado := reDiscoPista.ReplaceAllString(titulo, ""); quitado != titulo {
		titulo = quitado
	} else {
		titulo = rePistaInicial.ReplaceAllString(titulo, "")
	}
	titulo = strings.TrimSpace(titulo)
	if antes, despues, ok := strings.Cut(titulo, " - "); ok {
		for _, a := range artistas {
			if a != "" && strings.EqualFold(strings.TrimSpace(antes), strings.TrimSpace(a)) {
				return strings.TrimSpace(despues)
			}
		}
	}
	return titulo
}
