// Análisis de listas HLS (maestras y de medios), sin tocar red ni disco.
//
// `EsHLS` reconoce una lista; `Analizar` la convierte en `Maestra` o `Media`
// resolviendo las URIs contra una base; `ElegirVariante` decide qué lista de
// medios escuchar. El resto del paquete (demultiplexor y lector, en otros
// ficheros) usa estas piezas.
package hls

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Variante es una entrada de #EXT-X-STREAM-INF y la lista de medios que sigue.
type Variante struct {
	URL    string
	Ancho  int    // BANDWIDTH
	Codecs string // CODECS
	Audio  string // AUDIO (id de grupo)
}

// Medio es una pista de audio alternativa de #EXT-X-MEDIA TYPE=AUDIO.
type Medio struct { // #EXT-X-MEDIA TYPE=AUDIO
	Grupo, Nombre, URL string
	PorDefecto         bool
}

// Maestra es una lista maestra: variantes y pistas de audio.
type Maestra struct {
	Variantes []Variante
	Medios    []Medio
}

// Clave es el estado de cifrado que afecta a los segmentos siguientes.
type Clave struct {
	Metodo string // "NONE" | "AES-128" (otro → error al usarla)
	URL    string
	IV     []byte // nil = derivar de la secuencia
}

// Segmento es un trozo de la lista de medios.
type Segmento struct {
	URL       string
	Duracion  time.Duration
	Secuencia int64
	Clave     *Clave // nil = sin cifrar
}

// Media es una lista de medios: la que se reproduce en directo.
type Media struct {
	Segmentos        []Segmento
	DuracionObjetivo time.Duration
	Fin              bool   // #EXT-X-ENDLIST
	Mapa             string // URI de #EXT-X-MAP (fMP4), o ""
}

var (
	ErrNoEsHLS = errors.New("La lista no es HLS: falta #EXTM3U al principio")
	ErrFMP4    = errors.New("La emisora emite HLS en fMP4, que lauds todavía no sabe convertir; busca otra URL de la misma emisora")
	ErrCodecTS = errors.New("El HLS de la emisora no lleva audio AAC ni MP3")
	ErrCifrado = errors.New("La emisora cifra su HLS con un método que lauds no admite (solo AES-128)")
)

// Etiquetas HLS que se reconocen.
const (
	etiquetaM3U            = "#EXTM3U"
	etiquetaStreamInf      = "#EXT-X-STREAM-INF:"
	etiquetaMedia          = "#EXT-X-MEDIA:"
	etiquetaTargetDuration = "#EXT-X-TARGETDURATION:"
	etiquetaMediaSequence  = "#EXT-X-MEDIA-SEQUENCE:"
	etiquetaKey            = "#EXT-X-KEY:"
	etiquetaInf            = "#EXTINF:"
	etiquetaEndList        = "#EXT-X-ENDLIST"
	etiquetaMap            = "#EXT-X-MAP:"
)

// Valores de atributos que se comparan.
const (
	metodoNinguno = "NONE"
)

// marcasBOM es el BOM UTF-8 que puede preceder a la lista.
var marcasBOM = []byte{0xEF, 0xBB, 0xBF}

// EsHLS dice si el texto es una lista HLS (empieza por #EXTM3U, tras BOM y
// espacios, y contiene #EXT-X-TARGETDURATION, #EXT-X-STREAM-INF o
// #EXT-X-MEDIA-SEQUENCE).
func EsHLS(datos []byte) bool {
	if !empiezaM3U(datos) {
		return false
	}
	return bytes.Contains(datos, []byte(etiquetaTargetDuration)) ||
		bytes.Contains(datos, []byte(etiquetaStreamInf)) ||
		bytes.Contains(datos, []byte(etiquetaMediaSequence))
}

// Analizar devuelve una de las dos (la otra nil). URLs absolutas contra base.
func Analizar(datos []byte, base *url.URL) (*Maestra, *Media, error) {
	if !empiezaM3U(datos) {
		return nil, nil, ErrNoEsHLS
	}
	lineas := partirLineas(datos)
	if esMaestra(lineas) {
		maestra := analizarMaestra(lineas, base)
		return maestra, nil, nil
	}
	media, err := analizarMedia(lineas, base)
	if err != nil {
		return nil, nil, err
	}
	return nil, media, nil
}

// codecsVideo son los codecs que indican que una variante lleva vídeo.
var codecsVideo = []string{"avc1", "hvc1", "hev1", "mp4v"}

// ElegirVariante devuelve la URL de la lista de medios a escuchar. Si hay
// alguna variante solo de audio, descarta las que llevan vídeo; entre las que
// quedan gana la de mayor BANDWIDTH (a igualdad, la primera). Si la elegida
// tiene grupo AUDIO, se usa el medio de ese grupo.
func ElegirVariante(m *Maestra) string {
	if m == nil || len(m.Variantes) == 0 {
		return ""
	}
	haySoloAudio := false
	for i := range m.Variantes {
		if !tieneVideo(m.Variantes[i].Codecs) {
			haySoloAudio = true
			break
		}
	}
	var mejor *Variante
	for i := range m.Variantes {
		v := &m.Variantes[i]
		if haySoloAudio && tieneVideo(v.Codecs) {
			continue
		}
		if mejor == nil || v.Ancho > mejor.Ancho {
			mejor = v
		}
	}
	if mejor == nil {
		return ""
	}
	if mejor.Audio != "" {
		if url := medioDelGrupo(m, mejor.Audio); url != "" {
			return url
		}
	}
	return mejor.URL
}

// tieneVideo dice si un CODECS lleva alguno de los codecs de vídeo conocidos.
func tieneVideo(codecs string) bool {
	for _, c := range strings.Split(strings.ToLower(codecs), ",") {
		c = strings.TrimSpace(c)
		for _, v := range codecsVideo {
			if strings.HasPrefix(c, v) {
				return true
			}
		}
	}
	return false
}

// medioDelGrupo devuelve la URL del medio DEFAULT (o el primero con URL) del
// grupo indicado; "" si no hay ninguno con URL.
func medioDelGrupo(m *Maestra, grupo string) string {
	var primero string
	for i := range m.Medios {
		medio := m.Medios[i]
		if medio.Grupo != grupo || medio.URL == "" {
			continue
		}
		if medio.PorDefecto {
			return medio.URL
		}
		if primero == "" {
			primero = medio.URL
		}
	}
	return primero
}

// empiezaM3U comprueba el arranque de la lista tras BOM y espacios iniciales.
func empiezaM3U(datos []byte) bool {
	d := bytes.TrimPrefix(datos, marcasBOM)
	d = bytes.TrimLeft(d, " \t\r\n")
	return bytes.HasPrefix(d, []byte(etiquetaM3U))
}

// partirLineas separa en líneas, acepta CRLF o LF y descarta BOM y espacios.
func partirLineas(datos []byte) []string {
	texto := strings.TrimPrefix(string(datos), "\ufeff")
	lineas := strings.Split(texto, "\n")
	for i := range lineas {
		lineas[i] = strings.TrimSpace(strings.TrimRight(lineas[i], "\r"))
	}
	return lineas
}

// esMaestra decide si la lista es maestra por la presencia de variantes.
func esMaestra(lineas []string) bool {
	for _, linea := range lineas {
		if strings.HasPrefix(linea, etiquetaStreamInf) {
			return true
		}
	}
	return false
}

// analizarMaestra recoge variantes y pistas de audio.
func analizarMaestra(lineas []string, base *url.URL) *Maestra {
	maestra := &Maestra{}
	var atributosVariante map[string]string
	for _, linea := range lineas {
		if linea == "" {
			continue
		}
		if strings.HasPrefix(linea, "#") {
			switch {
			case strings.HasPrefix(linea, etiquetaStreamInf):
				atributosVariante = atributos(linea[len(etiquetaStreamInf):])
			case strings.HasPrefix(linea, etiquetaMedia):
				anadirMedio(maestra, atributos(linea[len(etiquetaMedia):]), base)
			}
			continue
		}
		if atributosVariante != nil {
			maestra.Variantes = append(maestra.Variantes, Variante{
				URL:    absoluta(base, linea),
				Ancho:  entero(atributosVariante["BANDWIDTH"]),
				Codecs: atributosVariante["CODECS"],
				Audio:  atributosVariante["AUDIO"],
			})
			atributosVariante = nil
		}
	}
	return maestra
}

// anadirMedio añade una pista de #EXT-X-MEDIA si es de audio.
func anadirMedio(maestra *Maestra, attrs map[string]string, base *url.URL) {
	tipo := strings.ToUpper(attrs["TYPE"])
	if tipo != "" && tipo != "AUDIO" {
		return
	}
	maestra.Medios = append(maestra.Medios, Medio{
		Grupo:      attrs["GROUP-ID"],
		Nombre:     attrs["NAME"],
		URL:        absoluta(base, attrs["URI"]),
		PorDefecto: strings.EqualFold(attrs["DEFAULT"], "YES"),
	})
}

// analizarMedia recorre la lista de segmentos aplicando secuencia y clave.
func analizarMedia(lineas []string, base *url.URL) (*Media, error) {
	media := &Media{}
	var (
		clave       *Clave
		secuencia   int64
		duracion    time.Duration
		haySegmento bool
	)
	for _, linea := range lineas {
		if linea == "" {
			continue
		}
		if strings.HasPrefix(linea, "#") {
			switch {
			case strings.HasPrefix(linea, etiquetaTargetDuration):
				media.DuracionObjetivo = segundos(linea[len(etiquetaTargetDuration):])
			case strings.HasPrefix(linea, etiquetaMediaSequence):
				secuencia = int64(entero(linea[len(etiquetaMediaSequence):]))
			case strings.HasPrefix(linea, etiquetaKey):
				nueva, err := claveDeAtributos(atributos(linea[len(etiquetaKey):]), base)
				if err != nil {
					return nil, err
				}
				clave = nueva
			case strings.HasPrefix(linea, etiquetaInf):
				duracion = duracionEXTINF(linea[len(etiquetaInf):])
				haySegmento = true
			case strings.HasPrefix(linea, etiquetaEndList):
				media.Fin = true
			case strings.HasPrefix(linea, etiquetaMap):
				media.Mapa = absoluta(base, atributos(linea[len(etiquetaMap):])["URI"])
			}
			continue
		}
		if !haySegmento {
			continue
		}
		media.Segmentos = append(media.Segmentos, Segmento{
			URL:       absoluta(base, linea),
			Duracion:  duracion,
			Secuencia: secuencia,
			Clave:     clave,
		})
		secuencia++
		haySegmento = false
	}
	return media, nil
}

// claveDeAtributos arma la clave de un #EXT-X-KEY; nil si es METHOD=NONE.
func claveDeAtributos(attrs map[string]string, base *url.URL) (*Clave, error) {
	metodo := strings.ToUpper(attrs["METHOD"])
	if metodo == metodoNinguno {
		return nil, nil
	}
	iv, err := ivHexadecimal(attrs["IV"])
	if err != nil {
		return nil, err
	}
	return &Clave{
		Metodo: metodo,
		URL:    absoluta(base, attrs["URI"]),
		IV:     iv,
	}, nil
}

// atributos separa los pares CLAVE=valor de una línea, admitiendo comas dentro
// de un valor entrecomillado. Las claves se normalizan a mayúsculas.
func atributos(s string) map[string]string {
	attrs := map[string]string{}
	i := 0
	for i < len(s) {
		for i < len(s) && (s[i] == ',' || s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i >= len(s) {
			break
		}
		inicio := i
		for i < len(s) && s[i] != '=' && s[i] != ',' {
			i++
		}
		nom := strings.ToUpper(strings.TrimSpace(s[inicio:i]))
		if i >= len(s) || s[i] != '=' {
			continue
		}
		i++
		var valor string
		if i < len(s) && s[i] == '"' {
			i++
			inicio = i
			for i < len(s) && s[i] != '"' {
				i++
			}
			valor = s[inicio:i]
			if i < len(s) {
				i++
			}
		} else {
			inicio = i
			for i < len(s) && s[i] != ',' {
				i++
			}
			valor = strings.TrimSpace(s[inicio:i])
		}
		if nom != "" {
			attrs[nom] = valor
		}
	}
	return attrs
}

// ivHexadecimal descifra un IV "0x…" (o sin prefijo) a bytes; nil si vacío.
func ivHexadecimal(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
		s = s[2:]
	}
	if s == "" {
		return nil, nil
	}
	if len(s)%2 != 0 {
		s = "0" + s
	}
	iv := make([]byte, len(s)/2)
	if _, err := hex.Decode(iv, []byte(s)); err != nil {
		log.Printf("radio: IV hexadecimal inválido %q: %v", s, err)
		return nil, errors.New("La emisora trae un IV de cifrado que no es hexadecimal válido")
	}
	if len(iv) > tamBloque {
		return nil, fmt.Errorf("IV inválido %q: %d bytes, el IV de HLS mide %d", s, len(iv), tamBloque)
	}
	if len(iv) < tamBloque {
		// El IV de HLS es de 128 bits: un hexadecimal más corto se rellena a la
		// izquierda con ceros.
		completo := make([]byte, tamBloque)
		copy(completo[tamBloque-len(iv):], iv)
		iv = completo
	}
	return iv, nil
}

// duracionEXTINF lee los segundos de "#EXTINF:<seg>,…".
func duracionEXTINF(s string) time.Duration {
	if i := strings.IndexByte(s, ','); i >= 0 {
		s = s[:i]
	}
	seg, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0
	}
	return time.Duration(seg * float64(time.Second))
}

// segundos convierte un número entero de segundos a duración.
func segundos(s string) time.Duration {
	return time.Duration(entero(s)) * time.Second
}

// entero parsea un entero decimal; 0 si no vale.
func entero(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0
	}
	return n
}

// absoluta resuelve una URI relativa contra base; sin base la deja tal cual.
func absoluta(base *url.URL, ref string) string {
	if ref == "" || base == nil {
		return ref
	}
	u, err := url.Parse(ref)
	if err != nil {
		return ref
	}
	return base.ResolveReference(u).String()
}
