package exportar

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"lauds/modules/lauds/servidor/js"
)

// Largo máximo de un nombre seguro, en puntos de código (LARGO_MAXIMO_NOMBRE
// de zip.js). JavaScript lo mide con Array.from, que no parte un par sustituto.
const largoMaximoNombre = 120

var (
	// Lo que no puede ir en un nombre de Windows: separadores, comodines,
	// comillas y controles.
	prohibidos = regexp.MustCompile(`[\\/:*?"<>|\x00-\x1f]`)
	// Tramos de dos o más espacios de JavaScript (no los de Go, que son solo
	// ASCII y no incluyen U+000B).
	espaciosSeguidos = regexp.MustCompile(js.ClaseEspacio + `{2,}`)
	// Nombres de dispositivo que Windows reserva; la base es lo que hay antes
	// del primer punto.
	reservado = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[1-9]|lpt[1-9])$`)
	// Extensión de una a ocho letras o dígitos ASCII. La clase no es (?i)[a-z0-9]
	// para no casar con U+212A ni U+017F, que Go pliega a K y s.
	extensionValida = regexp.MustCompile(`^\.[A-Za-z0-9]{1,8}$`)
	// Los saltos de línea rompen una línea del formato M3U8.
	finDeLinea = strings.NewReplacer("\r", " ", "\n", " ")
)

// Pista es lo que «Exportar» usa de una pista: los campos de slimTrack con su
// misma clave JSON. La ruta la rellena con datos ya descodificados; las
// etiquetas sirven para leer los vectores.
type Pista struct {
	Titulo     string `json:"t"`            // título
	Artista    string `json:"a"`            // artista del álbum
	Interprete string `json:"oa,omitempty"` // intérprete real, si es otro
	Duracion   int64  `json:"d"`            // milisegundos; 0 si no se sabe
	Fichero    string `json:"f"`            // ruta del fichero original
	Parte      string `json:"p"`            // clave de la parte en Plex
}

// espacioOPunto es lo que sobra en los extremos de un nombre: espacios de
// JavaScript y puntos.
func espacioOPunto(r rune) bool {
	return r == '.' || js.EsEspacio(r)
}

// NombreSeguro equivale a nombreSeguro: un nombre de fichero que cualquier
// sistema acepta. Cambia por _ lo que no puede ir en un nombre de Windows,
// junta los espacios, quita espacios y puntos de los extremos, recorta a
// largoMaximoNombre sin partir un emoji y antepone _ a los nombres reservados.
// Nunca devuelve "".
func NombreSeguro(texto string) string {
	s := prohibidos.ReplaceAllString(texto, "_")
	s = espaciosSeguidos.ReplaceAllString(s, " ")
	s = strings.TrimFunc(s, espacioOPunto)
	if utf8.RuneCountInString(s) > largoMaximoNombre {
		// Índice de byte donde empieza el punto de código n.º 121.
		corte := len(s)
		n := 0
		for i := range s {
			if n == largoMaximoNombre {
				corte = i
				break
			}
			n++
		}
		s = strings.TrimRightFunc(s[:corte], espacioOPunto)
	}
	base, _, _ := strings.Cut(s, ".")
	if reservado.MatchString(base) {
		s = "_" + s
	}
	if s == "" {
		return "_"
	}
	return s
}

// extensionDe equivale a extensionDe de zip.js: la extensión del último tramo
// de una ruta, en minúsculas, si tiene entre uno y ocho caracteres
// alfanuméricos; si no, cadena vacía.
func extensionDe(ruta string) string {
	ultimo := ruta[strings.LastIndexAny(ruta, "\\/")+1:]
	punto := strings.LastIndex(ultimo, ".")
	if punto <= 0 {
		return ""
	}
	ext := ultimo[punto:]
	if extensionValida.MatchString(ext) {
		return strings.ToLower(ext)
	}
	return ""
}

// artistaYTitulo es el texto que comparten los nombres y la lista: el
// intérprete real por delante del artista del álbum, unidos al título por
// « - », o «Pista» si faltan los dos.
func artistaYTitulo(p Pista) string {
	artista := p.Interprete
	if artista == "" {
		artista = p.Artista
	}
	switch {
	case artista != "" && p.Titulo != "":
		return artista + " - " + p.Titulo
	case artista != "":
		return artista
	case p.Titulo != "":
		return p.Titulo
	}
	return "Pista"
}

// NombresDePistas equivale a nombresDePistas: el nombre con el que cada pista
// entra en el zip, en orden. El número va desde 1 con ceros a la anchura del
// total (mínimo dos cifras); la extensión sale del fichero original y, si no
// tiene una válida, de la clave de la parte. Nunca devuelve nil.
func NombresDePistas(pistas []Pista) []string {
	ancho := max(2, len(strconv.Itoa(len(pistas))))
	nombres := make([]string, 0, len(pistas))
	for i, p := range pistas {
		ext := extensionDe(p.Fichero)
		if ext == "" {
			ext = extensionDe(p.Parte)
		}
		nombres = append(nombres, fmt.Sprintf("%0*d - %s%s",
			ancho, i+1, NombreSeguro(artistaYTitulo(p)), ext))
	}
	return nombres
}

// ListaM3u8 equivale a listaM3u8: la lista en formato M3U8, con nombres[i] como
// fichero de pistas[i]. Los segundos valen -1 si no se sabe la duración; los
// saltos de línea del texto se cambian por espacios.
func ListaM3u8(pistas []Pista, nombres []string) string {
	var b strings.Builder
	b.WriteString("#EXTM3U\n")
	for i, p := range pistas {
		segundos := int64(-1)
		if p.Duracion != 0 {
			segundos = int64(js.Redondear(float64(p.Duracion) / 1000))
		}
		nombre := ""
		if i < len(nombres) {
			nombre = nombres[i]
		}
		fmt.Fprintf(&b, "#EXTINF:%d,%s\n%s\n", segundos, finDeLinea.Replace(artistaYTitulo(p)), nombre)
	}
	return b.String()
}
