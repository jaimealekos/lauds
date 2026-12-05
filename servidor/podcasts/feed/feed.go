// Lee un feed RSS 2.0 de podcast y lo traduce a los tipos de la arquitectura.
//
// Acepta los espacios de nombres habituales (itunes, content, podcast) sin
// depender de sus URL: encaja por nombre local, que es lo que hacen los feeds
// reales más a menudo de lo que parece. Tolera las entidades HTML sueltas
// (&nbsp;, &mdash;…) y las codificaciones declaradas ISO-8859-1 y Windows-1252,
// con conversión propia. Cero red: `Leer` recibe el contenido ya descargado.
package feed

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"strconv"
	"strings"
	"time"
)

// Transcripcion es la transcripción que anuncia un episodio.
type Transcripcion struct {
	URL  string `json:"url"`
	Tipo string `json:"tipo"`
}

// Episodio es un episodio del feed, ya en los nombres de la arquitectura.
type Episodio struct {
	ID            string         `json:"id"`
	Podcast       string         `json:"podcast"`
	GUID          string         `json:"guid"`
	Titulo        string         `json:"titulo"`
	Fecha         int64          `json:"fecha"`
	Duracion      int            `json:"duracion"`
	Audio         string         `json:"audio"`
	Tipo          string         `json:"tipo"`
	Bytes         int64          `json:"bytes"`
	Notas         string         `json:"notas"`
	Enlace        string         `json:"enlace"`
	Imagen        string         `json:"imagen"`
	Temporada     int            `json:"temporada"`
	Numero        int            `json:"numero"`
	Capitulos     string         `json:"capitulos"`
	Transcripcion *Transcripcion `json:"transcripcion"`
}

// Canal es lo que devuelve `Leer`: los datos del podcast y sus episodios.
type Canal struct {
	ID          string     `json:"id"`
	Feed        string     `json:"feed"`
	Titulo      string     `json:"titulo"`
	Autor       string     `json:"autor"`
	Descripcion string     `json:"descripcion"`
	Web         string     `json:"web"`
	Portada     string     `json:"portada"`
	Episodios   []Episodio `json:"episodios"`
}

// topeFeed es lo máximo que se acepta leer de un feed; si se supera, es un
// error explícito en vez de intentar analizarlo.
const topeFeed = 20 << 20

// tiposTranscripcion son los tipos admitidos, en orden de preferencia.
var tiposTranscripcion = []string{
	"application/json",
	"text/vtt",
	"application/x-subrip",
	"application/srt",
}

// formatosFecha son los formatos de pubDate que se prueban, de RFC 1123 a las
// variantes habituales con y sin día de la semana.
var formatosFecha = []string{
	time.RFC1123Z,
	time.RFC1123,
	time.RFC822Z,
	time.RFC822,
	"Mon, 2 Jan 2006 15:04:05 -0700",
	"Mon, 2 Jan 2006 15:04:05 MST",
	"2 Jan 2006 15:04:05 -0700",
	"2 Jan 2006 15:04:05 MST",
	"2 Jan 2006 15:04 -0700",
	time.RFC3339,
	"2006-01-02 15:04:05",
}

// extensionesAudio son las extensiones que se aceptan cuando el enclosure no
// declara tipo MIME.
var extensionesAudio = map[string]bool{
	"aac": true, "aif": true, "aiff": true, "flac": true, "m4a": true,
	"m4b": true, "mp2": true, "mp3": true, "oga": true, "ogg": true,
	"opus": true, "wav": true, "wma": true,
}

// zonas son los desplazamientos de las abreviaturas de zona horaria que
// aparecen en los pubDate. Si la abreviatura no está, la fecha se descarta.
var zonas = map[string]int{
	"EST": -5 * 3600, "EDT": -4 * 3600,
	"CST": -6 * 3600, "CDT": -5 * 3600,
	"MST": -7 * 3600, "MDT": -6 * 3600,
	"PST": -8 * 3600, "PDT": -7 * 3600,
	"GMT": 0, "UT": 0, "UTC": 0,
	"CET": 3600, "CEST": 7200, "BST": 3600,
}

// Leer analiza el feed y devuelve el canal con sus episodios. Los episodios sin
// `enclosure` de audio se descartan. `feedURL` es la URL del feed, de la que
// salen los identificadores.
func Leer(r io.Reader, feedURL string) (Canal, error) {
	datos, err := io.ReadAll(io.LimitReader(r, topeFeed+1))
	if err != nil {
		return Canal{}, fmt.Errorf("No se pudo leer el feed %s: %s", feedURL, err)
	}
	if len(datos) > topeFeed {
		return Canal{}, fmt.Errorf("El feed %s pasa de %d MB", feedURL, topeFeed>>20)
	}
	datos = preparar(datos)

	var doc rssDoc
	if err := xml.Unmarshal(datos, &doc); err != nil {
		return Canal{}, fmt.Errorf("El feed %s no es RSS válido: %s", feedURL, err)
	}
	if doc.Channel == nil {
		return Canal{}, fmt.Errorf("La dirección %s no es un feed: no tiene canal RSS", feedURL)
	}

	identificador := IDDeFeed(feedURL)
	canal := Canal{
		ID:          identificador,
		Feed:        feedURL,
		Titulo:      textoPlano(doc.Channel.Titulo),
		Autor:       textoPlano(primerNoVacio(doc.Channel.Autor, doc.Channel.Editor)),
		Descripcion: doc.Channel.Descripcion,
		Web:         strings.TrimSpace(doc.Channel.Web),
		Portada:     portada(doc.Channel.Imagen),
		Episodios:   []Episodio{},
	}

	for _, it := range doc.Channel.Episodios {
		audio := strings.TrimSpace(it.Enclosure.URL)
		if audio == "" || !esAudio(it.Enclosure.Tipo, audio) {
			continue
		}
		guid := strings.TrimSpace(it.GUID.Valor)
		episodio := Episodio{
			ID:            IDDeEpisodio(identificador, guid, audio),
			Podcast:       identificador,
			GUID:          guid,
			Titulo:        textoPlano(it.Titulo),
			Fecha:         aFecha(it.Fecha),
			Duracion:      aDuracion(it.Duracion),
			Audio:         audio,
			Tipo:          strings.TrimSpace(it.Enclosure.Tipo),
			Bytes:         aEntero64(it.Enclosure.Bytes),
			Notas:         notasDe(it),
			Enlace:        strings.TrimSpace(it.Enlace),
			Imagen:        strings.TrimSpace(it.Imagen.Href),
			Temporada:     aEntero(it.Temporada),
			Numero:        aEntero(it.Numero),
			Capitulos:     strings.TrimSpace(it.Capitulos.URL),
			Transcripcion: elegirTranscripcion(it.Transcripciones),
		}
		canal.Episodios = append(canal.Episodios, episodio)
	}
	return canal, nil
}

// textoPlano limpia un texto corto del feed (título, autor): hay feeds que meten
// entidades HTML dentro de un CDATA (`<![CDATA[&quot;Hola&quot;]]>`, esRadio) y
// el XML las deja tal cual. Se deshacen hasta dos veces (un `&amp;quot;` doble
// también): un título nunca lleva entidades a propósito.
func textoPlano(texto string) string {
	for i := 0; i < 2 && strings.Contains(texto, "&"); i++ {
		texto = html.UnescapeString(texto)
	}
	return strings.TrimSpace(texto)
}

// IDDeFeed calcula el id del podcast: los 16 primeros dígitos hexadecimales del
// sha1 de la URL del feed. La normalización es quitar los espacios de los
// extremos.
func IDDeFeed(feedURL string) string {
	return hash16(strings.TrimSpace(feedURL))
}

// IDDeEpisodio calcula el id del episodio: los 16 primeros dígitos hexadecimales
// del sha1 de `podcastId + guid`; sin guid, el de `podcastId + audio`.
func IDDeEpisodio(podcastID, guid, audio string) string {
	referencia := guid
	if referencia == "" {
		referencia = audio
	}
	return hash16(podcastID + referencia)
}

// hash16 devuelve los 8 primeros bytes del sha1 de un texto en hexadecimal.
func hash16(texto string) string {
	suma := sha1.Sum([]byte(texto))
	return hex.EncodeToString(suma[:8])
}

// preparar deja los bytes listos para el descodificador XML: quita el BOM,
// convierte la codificación declarada a UTF-8 y arregla las entidades sueltas.
func preparar(datos []byte) []byte {
	datos = quitarBOM(datos)
	datos = aUTF8(datos)
	datos = declararUTF8(datos)
	return arreglarEntidades(datos)
}

// declararUTF8 reescribe a utf-8 el valor de `encoding` de la declaración XML.
// Como los bytes ya se convirtieron a UTF-8, la declaración original (ISO-8859-1
// o Windows-1252) haría que el descodificador se negase.
func declararUTF8(datos []byte) []byte {
	if codificacionDeclarada(datos) == "" {
		return datos
	}
	texto := string(datos)
	i := strings.Index(texto, "encoding")
	if i < 0 {
		return datos
	}
	resto := texto[i+len("encoding"):]
	j := strings.IndexByte(resto, '=')
	if j < 0 {
		return datos
	}
	k := j + 1
	for k < len(resto) && (resto[k] == ' ' || resto[k] == '\t') {
		k++
	}
	if k >= len(resto) || (resto[k] != '"' && resto[k] != '\'') {
		return datos
	}
	comilla := resto[k]
	ini := k + 1
	fin := strings.IndexByte(resto[ini:], comilla)
	if fin < 0 {
		return datos
	}
	return []byte(texto[:i] + "encoding" + resto[:ini] + "utf-8" + resto[ini+fin:])
}

// quitarBOM quita el BOM UTF-8 inicial, si lo hay.
func quitarBOM(datos []byte) []byte {
	return bytes.TrimPrefix(datos, []byte{0xEF, 0xBB, 0xBF})
}

// aUTF8 convierte a UTF-8 el contenido si la declaración XML dice que está en
// ISO-8859-1 o Windows-1252. Cualquier otra codificación se deja tal cual.
func aUTF8(datos []byte) []byte {
	codificacion := codificacionDeclarada(datos)
	switch strings.ToLower(codificacion) {
	case "iso-8859-1", "latin1", "latin-1":
		return latin1AUTF8(datos, false)
	case "windows-1252", "cp1252":
		return latin1AUTF8(datos, true)
	default:
		return datos
	}
}

// codificacionDeclarada busca el `encoding="…"` de la declaración XML en la
// cabecera del documento (los primeros 256 bytes).
func codificacionDeclarada(datos []byte) string {
	cabecera := datos
	if len(cabecera) > 256 {
		cabecera = cabecera[:256]
	}
	texto := string(cabecera)
	i := strings.Index(texto, "encoding")
	if i < 0 {
		return ""
	}
	resto := texto[i+len("encoding"):]
	j := strings.IndexByte(resto, '=')
	if j < 0 {
		return ""
	}
	resto = strings.TrimSpace(resto[j+1:])
	if len(resto) == 0 || (resto[0] != '"' && resto[0] != '\'') {
		return ""
	}
	comilla := resto[0]
	resto = resto[1:]
	if fin := strings.IndexByte(resto, comilla); fin >= 0 {
		return strings.TrimSpace(resto[:fin])
	}
	return ""
}

// latin1AUTF8 convierte byte a byte a UTF-8; con windows1252=true aplica el
// mapa de los caracteres imprimibles 0x80–0x9F de Windows-1252 (que
// ISO-8859-1 deja como caracteres de control).
func latin1AUTF8(datos []byte, windows1252 bool) []byte {
	var b bytes.Buffer
	b.Grow(len(datos))
	for _, c := range datos {
		if windows1252 && c >= 0x80 && c <= 0x9F {
			if r, ok := mapaWindows1252[c]; ok {
				b.WriteRune(r)
				continue
			}
		}
		b.WriteRune(rune(c))
	}
	return b.Bytes()
}

// mapaWindows1252 traduce los bytes 0x80–0x9F que Windows-1252 dibuja.
var mapaWindows1252 = map[byte]rune{
	0x80: '\u20AC', 0x82: '\u201A', 0x83: '\u0192', 0x84: '\u201E',
	0x85: '\u2026', 0x86: '\u2020', 0x87: '\u2021', 0x88: '\u02C6',
	0x89: '\u2030', 0x8A: '\u0160', 0x8B: '\u2039', 0x8C: '\u0152',
	0x8E: '\u017D', 0x91: '\u2018', 0x92: '\u2019', 0x93: '\u201C',
	0x94: '\u201D', 0x95: '\u2022', 0x96: '\u2013', 0x97: '\u2014',
	0x98: '\u02DC', 0x99: '\u2122', 0x9A: '\u0161', 0x9B: '\u203A',
	0x9C: '\u0153', 0x9E: '\u017E', 0x9F: '\u0178',
}

// arreglarEntidades recorre el documento y sustituye las entidades HTML que XML
// no conoce por su carácter, y los `&` sueltos por `&amp;`. Las entidades
// propias de XML (amp, lt, gt, quot, apos y numéricas) se dejan intactas.
func arreglarEntidades(datos []byte) []byte {
	var b bytes.Buffer
	b.Grow(len(datos))
	for i := 0; i < len(datos); {
		if datos[i] != '&' {
			b.WriteByte(datos[i])
			i++
			continue
		}
		fin, nombre := entidadEn(datos, i)
		if fin < 0 {
			b.WriteString("&amp;")
			i++
			continue
		}
		switch {
		case esEntidadXML(nombre):
			b.Write(datos[i : fin+1])
		default:
			// Si XML no conoce la entidad, UnescapeString devuelve el texto
			// tal cual; escribirlo escapado conserva el literal `&foo;`.
			escribirEscapado(&b, html.UnescapeString("&"+nombre+";"))
		}
		i = fin + 1
	}
	return b.Bytes()
}

// entidadEn, empezando en el `&` de la posición i, busca el `;` que cierra una
// entidad. Devuelve -1 si no hay una entidad razonable (demasiado larga o con
// separadores por medio).
func entidadEn(datos []byte, i int) (int, string) {
	limite := i + 40
	if limite >= len(datos) {
		limite = len(datos) - 1
	}
	for j := i + 1; j <= limite; j++ {
		switch datos[j] {
		case ';':
			return j, string(datos[i+1 : j])
		case '&', '<', ' ', '\t', '\n', '\r':
			return -1, ""
		}
	}
	return -1, ""
}

// esEntidadXML indica si una entidad la conoce XML por sí mismo.
func esEntidadXML(nombre string) bool {
	switch nombre {
	case "amp", "lt", "gt", "quot", "apos":
		return true
	}
	return numeroEntidad(nombre)
}

// numeroEntidad reconoce las referencias numéricas `#123` y `#x1F600`.
func numeroEntidad(nombre string) bool {
	if len(nombre) < 2 || nombre[0] != '#' {
		return false
	}
	digitos := nombre[1:]
	if digitos[0] == 'x' || digitos[0] == 'X' {
		digitos = digitos[1:]
		if digitos == "" {
			return false
		}
		for i := 0; i < len(digitos); i++ {
			if !esHex(digitos[i]) {
				return false
			}
		}
		return true
	}
	for i := 0; i < len(digitos); i++ {
		if digitos[i] < '0' || digitos[i] > '9' {
			return false
		}
	}
	return true
}

// esHex indica si un byte es un dígito hexadecimal.
func esHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

// escribirEscapado escribe texto como contenido XML.
func escribirEscapado(b *bytes.Buffer, texto string) {
	for _, r := range texto {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		default:
			b.WriteRune(r)
		}
	}
}

// portada elige la imagen del canal: `itunes:image@href` si está, si no
// `image/url`.
func portada(imagen rssImagen) string {
	if href := strings.TrimSpace(imagen.Href); href != "" {
		return href
	}
	return strings.TrimSpace(imagen.URL)
}

// notasDe elige las notas del episodio: `content:encoded` si lo hay, si no
// `description`, tal cual vienen del feed.
func notasDe(item rssItem) string {
	if strings.TrimSpace(item.Encoded) != "" {
		return item.Encoded
	}
	return item.Descripcion
}

// elegirTranscripcion elige la primera transcripción de un tipo admitido, por
// orden de preferencia. Devuelve nil si no hay ninguna que sepamos leer.
func elegirTranscripcion(anuncios []rssTranscript) *Transcripcion {
	for _, tipo := range tiposTranscripcion {
		for _, anuncio := range anuncios {
			url := strings.TrimSpace(anuncio.URL)
			if url == "" {
				continue
			}
			if strings.EqualFold(tipoBase(anuncio.Tipo), tipo) {
				return &Transcripcion{URL: url, Tipo: tipo}
			}
		}
	}
	return nil
}

// tipoBase deja un MIME sin parámetros y en minúsculas.
func tipoBase(tipo string) string {
	if i := strings.IndexByte(tipo, ';'); i >= 0 {
		tipo = tipo[:i]
	}
	return strings.TrimSpace(tipo)
}

// aFecha convierte un pubDate en unix; 0 si no hay fecha válida. Las
// abreviaturas de zona horaria se traducen a su desplazamiento; una desconocida
// descarta la fecha en vez de tomarla como UTC.
func aFecha(texto string) int64 {
	texto = strings.TrimSpace(texto)
	if texto == "" {
		return 0
	}
	if zona, ok := zonaAlfabetica(texto); ok {
		desplazamiento, conocida := zonas[strings.ToUpper(zona)]
		if !conocida {
			return 0
		}
		texto = texto[:len(texto)-len(zona)] + textoDeOffset(desplazamiento)
	}
	for _, formato := range formatosFecha {
		if t, err := time.Parse(formato, texto); err == nil {
			return t.Unix()
		}
	}
	return 0
}

// zonaAlfabetica devuelve el último token de la fecha si es solo letras (una
// abreviatura de zona horaria).
func zonaAlfabetica(texto string) (string, bool) {
	i := strings.LastIndexByte(texto, ' ')
	if i < 0 || i == len(texto)-1 {
		return "", false
	}
	zona := texto[i+1:]
	for j := 0; j < len(zona); j++ {
		if c := zona[j]; c < 'A' || c > 'Z' && c < 'a' || c > 'z' {
			return "", false
		}
	}
	return zona, true
}

// textoDeOffset formatea un desplazamiento en segundos como `+HHMM`.
func textoDeOffset(segundos int) string {
	signo := "+"
	if segundos < 0 {
		signo = "-"
		segundos = -segundos
	}
	return fmt.Sprintf("%s%02d%02d", signo, segundos/3600, (segundos%3600)/60)
}

// aDuracion convierte `itunes:duration` a segundos; admite segundos, mm:ss y
// hh:mm:ss. 0 si no se sabe leer.
func aDuracion(texto string) int {
	texto = strings.TrimSpace(texto)
	if texto == "" {
		return 0
	}
	if !strings.Contains(texto, ":") {
		segundos, err := strconv.Atoi(texto)
		if err != nil || segundos < 0 {
			return 0
		}
		return segundos
	}
	partes := strings.Split(texto, ":")
	if len(partes) > 3 {
		return 0
	}
	total := 0
	for _, parte := range partes {
		n, err := strconv.Atoi(strings.TrimSpace(parte))
		if err != nil || n < 0 {
			return 0
		}
		total = total*60 + n
	}
	return total
}

// aEntero64 convierte el `length` del enclosure; 0 si no es un número.
func aEntero64(texto string) int64 {
	n, err := strconv.ParseInt(strings.TrimSpace(texto), 10, 64)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// aEntero convierte a entero un `itunes:season` o `itunes:episode` («Temporada
// 2» no es un número); 0 si no se sabe leer.
func aEntero(texto string) int {
	n, err := strconv.Atoi(strings.TrimSpace(texto))
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// esAudio decide si un enclosure es de audio: tipo `audio/*` o, si no declara
// tipo, una extensión de audio conocida. El vídeo y lo demás se descartan.
func esAudio(tipo, url string) bool {
	tipo = strings.ToLower(strings.TrimSpace(tipo))
	if tipo != "" {
		return strings.HasPrefix(tipo, "audio/")
	}
	ruta := url
	if i := strings.IndexAny(ruta, "?#"); i >= 0 {
		ruta = ruta[:i]
	}
	i := strings.LastIndexByte(ruta, '.')
	if i < 0 {
		return false
	}
	return extensionesAudio[strings.ToLower(ruta[i+1:])]
}

// primerNoVacio devuelve el primer texto con contenido, recortado.
func primerNoVacio(valores ...string) string {
	for _, valor := range valores {
		if recortado := strings.TrimSpace(valor); recortado != "" {
			return recortado
		}
	}
	return ""
}
