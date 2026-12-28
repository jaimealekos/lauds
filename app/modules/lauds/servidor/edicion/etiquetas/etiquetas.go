// Fachada única para leer y escribir los campos de lauds en un fichero de
// audio, eligiendo FLAC o ID3v2 por la extensión.
//
// Es un módulo trivial: no conoce el formato por dentro (eso lo hacen
// `etiquetas/flac` e `etiquetas/id3`), solo traduce el modelo de campos de
// lauds a las claves de cada formato. No toca Plex ni HTTP.
package etiquetas

import (
	"errors"
	"path/filepath"
	"strconv"
	"strings"

	"lauds/modules/lauds/servidor/edicion/etiquetas/flac"
	"lauds/modules/lauds/servidor/edicion/etiquetas/id3"
)

// Etiquetas son los campos que lauds entiende de una pista.
type Etiquetas struct {
	Titulo           string
	Artista          string // de la pista
	Disco            string // título del álbum
	ArtistaDisco     string // artista del álbum
	Anio             int    // 0 = sin año
	Genero           string
	Compilacion      bool   // marca de recopilatorio
	NumeroDisco      int    // 0 = sin número
	NumeroPista      int    // 0 = sin número
	MBIDGrupo        string // release group
	MBIDEdicion      string // release
	MBIDGrabacion    string // recording
	MBIDPista        string // release track
	MBIDArtista      string
	MBIDArtistaDisco string
	Caratula         bool // hay al menos una imagen incrustada
}

// Cambios: solo se escribe lo que no es nil. Texto "" o número 0 = quitar.
type Cambios struct {
	Titulo, Artista, Disco, ArtistaDisco, Genero                                    *string
	Anio, NumeroDisco, NumeroPista                                                  *int
	MBIDGrupo, MBIDEdicion, MBIDGrabacion, MBIDPista, MBIDArtista, MBIDArtistaDisco *string
	Compilacion                                                                     *bool
}

// ErrFormatoNoSoportado: la extensión no tiene escritor de etiquetas.
var ErrFormatoNoSoportado = errors.New("formato sin escritor de etiquetas (solo FLAC y MP3)")

// errMime es el error de una imagen que no es JPEG ni PNG.
var errMime = errors.New("la imagen tiene que ser JPEG o PNG")

// Claves Vorbis (FLAC) de la tabla del contrato.
const (
	claveTitulo           = "TITLE"
	claveArtista          = "ARTIST"
	claveDisco            = "ALBUM"
	claveArtistaDisco     = "ALBUMARTIST"
	claveAnio             = "DATE"
	claveGenero           = "GENRE"
	claveCompilacion      = "COMPILATION"
	claveNumeroDisco      = "DISCNUMBER"
	claveNumeroPista      = "TRACKNUMBER"
	claveMBIDGrupo        = "MUSICBRAINZ_RELEASEGROUPID"
	claveMBIDEdicion      = "MUSICBRAINZ_ALBUMID"
	claveMBIDGrabacion    = "MUSICBRAINZ_TRACKID"
	claveMBIDPista        = "MUSICBRAINZ_RELEASETRACKID"
	claveMBIDArtista      = "MUSICBRAINZ_ARTISTID"
	claveMBIDArtistaDisco = "MUSICBRAINZ_ALBUMARTISTID"
)

// frameCompilacion es el frame ID3 de la marca de recopilatorio.
const frameCompilacion = "TCMP"

// aliasVarios son los nombres normalizados de «varios artistas» que lauds
// reconoce como recopilatorio (tarea 42). «V.A.» queda «va» al quitar el punto.
// La reutilizan el procesado de Soulseek y la guarda de coherencia.
var aliasVarios = map[string]bool{
	"various artists": true,
	"various":         true,
	"va":              true,
	"v/a":             true,
	"varios":          true,
	"varios artistas": true,
	"artistas varios": true,
	"divers":          true,
	"verschiedene":    true,
}

// normalizarArtistaVarios deja un nombre listo para comparar: minúsculas, sin
// puntos y con los espacios de sobra fuera.
func normalizarArtistaVarios(nombre string) string {
	sinPuntos := strings.ReplaceAll(strings.ToLower(nombre), ".", "")
	return strings.Join(strings.Fields(sinPuntos), " ")
}

// EsVariosArtistas dice si un nombre de artista del álbum es un alias de
// «varios artistas» («Various Artists», «VA», «V.A.», «Varios», «Divers»…).
func EsVariosArtistas(nombre string) bool {
	return aliasVarios[normalizarArtistaVarios(nombre)]
}

// Descripciones TXXX (ID3) de la tabla del contrato.
const (
	descMBIDGrupo        = "MusicBrainz Release Group Id"
	descMBIDEdicion      = "MusicBrainz Album Id"
	descMBIDPista        = "MusicBrainz Release Track Id"
	descMBIDArtista      = "MusicBrainz Artist Id"
	descMBIDArtistaDisco = "MusicBrainz Album Artist Id"
)

// Formato devuelve "flac", "mp3" u "otro" por la extensión (sin distinguir
// mayúsculas).
func Formato(ruta string) string {
	switch strings.ToLower(filepath.Ext(ruta)) {
	case ".flac":
		return "flac"
	case ".mp3":
		return "mp3"
	default:
		return "otro"
	}
}

// Editable es Formato(ruta) != "otro".
func Editable(ruta string) bool {
	return Formato(ruta) != "otro"
}

// Leer devuelve los campos de lauds del fichero. Un formato sin escritor
// devuelve ErrFormatoNoSoportado sin abrirlo.
func Leer(ruta string) (Etiquetas, error) {
	switch Formato(ruta) {
	case "flac":
		return leerFLAC(ruta)
	case "mp3":
		return leerID3(ruta)
	default:
		return Etiquetas{}, ErrFormatoNoSoportado
	}
}

// Escribir aplica los cambios no nil y escribe una sola vez. Sin cambios no
// abre el fichero. Un formato sin escritor devuelve ErrFormatoNoSoportado.
func Escribir(ruta string, c Cambios) error {
	switch Formato(ruta) {
	case "flac":
		if c.Vacio() {
			return nil
		}
		return escribirFLAC(ruta, c)
	case "mp3":
		if c.Vacio() {
			return nil
		}
		return escribirID3(ruta, c)
	default:
		return ErrFormatoNoSoportado
	}
}

// PonerImagen sustituye las portadas frontales (tipo 3) por esta y conserva las
// imágenes de otros tipos. mime ∈ {"image/jpeg","image/png"}.
func PonerImagen(ruta string, datos []byte, mime string) error {
	if mime != "image/jpeg" && mime != "image/png" {
		return errMime
	}
	switch Formato(ruta) {
	case "flac":
		return imagenFLAC(ruta, datos, mime)
	case "mp3":
		return imagenID3(ruta, datos, mime)
	default:
		return ErrFormatoNoSoportado
	}
}

// Vacio dice si c no cambia nada.
func (c Cambios) Vacio() bool {
	return c == Cambios{}
}

// leerFLAC traduce los comentarios Vorbis al modelo de lauds.
func leerFLAC(ruta string) (Etiquetas, error) {
	fe, err := flac.Leer(ruta)
	if err != nil {
		return Etiquetas{}, err
	}
	c := fe.Comentarios
	return Etiquetas{
		Titulo:           textoVorbis(c, claveTitulo),
		Artista:          textoVorbis(c, claveArtista),
		Disco:            textoVorbis(c, claveDisco),
		ArtistaDisco:     textoVorbis(c, claveArtistaDisco),
		Anio:             anioDe(c.Valor(claveAnio)),
		Genero:           textoVorbis(c, claveGenero),
		Compilacion:      strings.TrimSpace(c.Valor(claveCompilacion)) == "1",
		NumeroDisco:      numeroAntesDeBarra(c.Valor(claveNumeroDisco)),
		NumeroPista:      numeroAntesDeBarra(c.Valor(claveNumeroPista)),
		MBIDGrupo:        strings.TrimSpace(c.Valor(claveMBIDGrupo)),
		MBIDEdicion:      strings.TrimSpace(c.Valor(claveMBIDEdicion)),
		MBIDGrabacion:    strings.TrimSpace(c.Valor(claveMBIDGrabacion)),
		MBIDPista:        strings.TrimSpace(c.Valor(claveMBIDPista)),
		MBIDArtista:      strings.TrimSpace(c.Valor(claveMBIDArtista)),
		MBIDArtistaDisco: strings.TrimSpace(c.Valor(claveMBIDArtistaDisco)),
		Caratula:         len(fe.Imagenes) > 0,
	}, nil
}

// leerID3 traduce los frames ID3 al modelo de lauds.
func leerID3(ruta string) (Etiquetas, error) {
	e, err := id3.Leer(ruta)
	if err != nil {
		return Etiquetas{}, err
	}
	return Etiquetas{
		Titulo:           strings.TrimSpace(e.Texto("TIT2")),
		Artista:          strings.TrimSpace(e.Texto("TPE1")),
		Disco:            strings.TrimSpace(e.Texto("TALB")),
		ArtistaDisco:     strings.TrimSpace(e.Texto("TPE2")),
		Anio:             anioDe(e.Texto("TDRC")),
		Genero:           strings.TrimSpace(id3.Genero(e.Texto("TCON"))),
		Compilacion:      strings.TrimSpace(e.Texto(frameCompilacion)) == "1",
		NumeroDisco:      numeroAntesDeBarra(e.Texto("TPOS")),
		NumeroPista:      numeroAntesDeBarra(e.Texto("TRCK")),
		MBIDGrupo:        strings.TrimSpace(e.TextoUsuario(descMBIDGrupo)),
		MBIDEdicion:      strings.TrimSpace(e.TextoUsuario(descMBIDEdicion)),
		MBIDGrabacion:    strings.TrimSpace(e.UFID(id3.DuenoMusicBrainz)),
		MBIDPista:        strings.TrimSpace(e.TextoUsuario(descMBIDPista)),
		MBIDArtista:      strings.TrimSpace(e.TextoUsuario(descMBIDArtista)),
		MBIDArtistaDisco: strings.TrimSpace(e.TextoUsuario(descMBIDArtistaDisco)),
		Caratula:         len(e.Imagenes()) > 0,
	}, nil
}

// formaCampo dice cómo se escribe un campo aparte de un texto simple.
type formaCampo int

const (
	formaTexto formaCampo = iota
	formaAnio
	formaNumero
	formaCompilacion
)

// campoEtiqueta enlaza un campo de Cambios con sus claves en los dos formatos y
// su forma de escribirlo. Es la única tabla: la usan los dos escritores y
// clavesDe, para que no se puedan desincronizar. La primera clave de cada lista
// es la que se escribe; las demás solo se capturan para deshacer.
type campoEtiqueta struct {
	forma   formaCampo
	flac    []string
	id3     []string
	texto   func(Cambios) *string
	entero  func(Cambios) *int
	bandera func(Cambios) *bool
}

// camposDeEtiqueta es la tabla única de campos, en el orden de escritura.
var camposDeEtiqueta = []campoEtiqueta{
	{formaTexto, []string{claveTitulo}, []string{"TIT2"}, func(c Cambios) *string { return c.Titulo }, nil, nil},
	{formaTexto, []string{claveArtista}, []string{"TPE1"}, func(c Cambios) *string { return c.Artista }, nil, nil},
	{formaTexto, []string{claveDisco}, []string{"TALB"}, func(c Cambios) *string { return c.Disco }, nil, nil},
	{formaTexto, []string{claveArtistaDisco, claveMBIDArtistaDisco}, []string{"TPE2", prefijoTXXX + descMBIDArtistaDisco}, func(c Cambios) *string { return c.ArtistaDisco }, nil, nil},
	{formaTexto, []string{claveGenero}, []string{"TCON"}, func(c Cambios) *string { return c.Genero }, nil, nil},
	{formaCompilacion, []string{claveCompilacion}, []string{frameCompilacion}, nil, nil, func(c Cambios) *bool { return c.Compilacion }},
	{formaAnio, []string{claveAnio}, []string{"TDRC"}, nil, func(c Cambios) *int { return c.Anio }, nil},
	{formaNumero, []string{claveNumeroDisco}, []string{"TPOS"}, nil, func(c Cambios) *int { return c.NumeroDisco }, nil},
	{formaNumero, []string{claveNumeroPista}, []string{"TRCK"}, nil, func(c Cambios) *int { return c.NumeroPista }, nil},
	{formaTexto, []string{claveMBIDGrupo}, []string{prefijoTXXX + descMBIDGrupo}, func(c Cambios) *string { return c.MBIDGrupo }, nil, nil},
	{formaTexto, []string{claveMBIDEdicion}, []string{prefijoTXXX + descMBIDEdicion}, func(c Cambios) *string { return c.MBIDEdicion }, nil, nil},
	{formaTexto, []string{claveMBIDGrabacion}, []string{prefijoUFID + id3.DuenoMusicBrainz}, func(c Cambios) *string { return c.MBIDGrabacion }, nil, nil},
	{formaTexto, []string{claveMBIDPista}, []string{prefijoTXXX + descMBIDPista}, func(c Cambios) *string { return c.MBIDPista }, nil, nil},
	{formaTexto, []string{claveMBIDArtista}, []string{prefijoTXXX + descMBIDArtista}, func(c Cambios) *string { return c.MBIDArtista }, nil, nil},
	{formaTexto, []string{claveMBIDArtistaDisco}, []string{prefijoTXXX + descMBIDArtistaDisco}, func(c Cambios) *string { return c.MBIDArtistaDisco }, nil, nil},
}

// tocado dice si el campo trae algún valor en estos cambios.
func (campo campoEtiqueta) tocado(c Cambios) bool {
	switch {
	case campo.texto != nil:
		return campo.texto(c) != nil
	case campo.entero != nil:
		return campo.entero(c) != nil
	default:
		return campo.bandera(c) != nil
	}
}

// escribirFLAC aplica el campo a los comentarios si viene en los cambios.
func (campo campoEtiqueta) escribirFLAC(com *flac.Comentarios, c Cambios) {
	clave := campo.flac[0]
	switch campo.forma {
	case formaCompilacion:
		fijarCompilacion(com, campo.bandera(c))
	case formaAnio:
		fijarAnio(com, campo.entero(c))
	case formaNumero:
		fijarNumero(com, clave, com.Valor(clave), campo.entero(c))
	default:
		fijarTexto(com, clave, campo.texto(c))
	}
}

// escribirID3 aplica el campo a los frames si viene en los cambios. El prefijo
// de la clave dice si es un TXXX o un UFID.
func (campo campoEtiqueta) escribirID3(e *id3.Etiqueta, c Cambios) {
	clave := campo.id3[0]
	switch campo.forma {
	case formaCompilacion:
		fijarCompilacionID3(e, campo.bandera(c))
	case formaAnio:
		if anio := campo.entero(c); anio != nil {
			e.FijarTexto(clave, textoAnio(*anio))
		}
	case formaNumero:
		fijarNumeroID3(e, clave, e.Texto(clave), campo.entero(c))
	case formaTexto:
		switch {
		case strings.HasPrefix(clave, prefijoTXXX):
			fijarTextoUsuarioID3(e, strings.TrimPrefix(clave, prefijoTXXX), campo.texto(c))
		case strings.HasPrefix(clave, prefijoUFID):
			if valor := campo.texto(c); valor != nil {
				e.FijarUFID(strings.TrimPrefix(clave, prefijoUFID), *valor)
			}
		default:
			fijarTextoID3(e, clave, campo.texto(c))
		}
	}
}

// escribirFLAC aplica los cambios a los comentarios y escribe una vez.
func escribirFLAC(ruta string, c Cambios) error {
	fe, err := flac.Leer(ruta)
	if err != nil {
		return err
	}
	com := fe.Comentarios
	c = coherenciaArtistaDisco(c, textoVorbis(com, claveArtistaDisco),
		strings.TrimSpace(com.Valor(claveMBIDArtistaDisco)))
	for _, campo := range camposDeEtiqueta {
		campo.escribirFLAC(&com, c)
	}
	fe.Comentarios = com
	return flac.Escribir(ruta, fe)
}

// escribirID3 aplica los cambios a los frames y escribe una vez.
func escribirID3(ruta string, c Cambios) error {
	e, err := id3.Leer(ruta)
	if err != nil {
		return err
	}
	c = coherenciaArtistaDisco(c, strings.TrimSpace(e.Texto("TPE2")),
		strings.TrimSpace(e.TextoUsuario(descMBIDArtistaDisco)))
	for _, campo := range camposDeEtiqueta {
		campo.escribirID3(&e, c)
	}
	return id3.Escribir(ruta, e)
}

// imagenFLAC sustituye las portadas frontales por la nueva y conserva el resto
// de tipos en su orden.
func imagenFLAC(ruta string, datos []byte, mime string) error {
	fe, err := flac.Leer(ruta)
	if err != nil {
		return err
	}
	nueva := flac.Imagen{Tipo: flac.TipoPortada, Mime: mime, Datos: datos}
	fe.Imagenes = reemplazarPortada(fe.Imagenes, nueva, func(img flac.Imagen) bool {
		return img.Tipo == flac.TipoPortada
	})
	return flac.Escribir(ruta, fe)
}

// imagenID3 sustituye las portadas frontales por la nueva y conserva el resto
// de tipos en su orden.
func imagenID3(ruta string, datos []byte, mime string) error {
	e, err := id3.Leer(ruta)
	if err != nil {
		return err
	}
	nueva := id3.Imagen{Tipo: id3.TipoPortada, Mime: mime, Datos: datos}
	imgs := e.Imagenes()
	e.FijarImagenes(reemplazarPortada(imgs, nueva, func(img id3.Imagen) bool {
		return img.Tipo == id3.TipoPortada
	}))
	return id3.Escribir(ruta, e)
}

// reemplazarPortada deja la nueva portada donde estaba la primera que cumpla
// esPortada y quita las demás de ese tipo; las de otros tipos no se tocan. Si
// no había portada, va al final.
func reemplazarPortada[T any](imgs []T, nueva T, esPortada func(T) bool) []T {
	destino := make([]T, 0, len(imgs)+1)
	puesta := false
	for _, img := range imgs {
		if esPortada(img) {
			if !puesta {
				destino = append(destino, nueva)
				puesta = true
			}
			continue
		}
		destino = append(destino, img)
	}
	if !puesta {
		destino = append(destino, nueva)
	}
	return destino
}

// textoVorbis devuelve el primer valor de esa clave, recortado.
func textoVorbis(c flac.Comentarios, clave string) string {
	return strings.TrimSpace(c.Valor(clave))
}

// fijarTexto quita con "". Fijar ya escribe la clave en mayúsculas.
func fijarTexto(c *flac.Comentarios, clave string, valor *string) {
	if valor == nil {
		return
	}
	c.Fijar(clave, strings.TrimSpace(*valor))
}

// fijarTextoID3 escribe un frame de texto salvo que el campo sea nil.
func fijarTextoID3(e *id3.Etiqueta, id string, valor *string) {
	if valor == nil {
		return
	}
	e.FijarTexto(id, strings.TrimSpace(*valor))
}

// fijarTextoUsuarioID3 escribe un TXXX salvo que el campo sea nil.
func fijarTextoUsuarioID3(e *id3.Etiqueta, descripcion string, valor *string) {
	if valor == nil {
		return
	}
	e.FijarTextoUsuario(descripcion, strings.TrimSpace(*valor))
}

// fijarCompilacion escribe «1» si es recopilatorio; false quita la marca.
func fijarCompilacion(c *flac.Comentarios, marca *bool) {
	if marca == nil {
		return
	}
	if *marca {
		c.Fijar(claveCompilacion, "1")
		return
	}
	c.Quitar(claveCompilacion)
}

// fijarCompilacionID3 escribe el frame TCMP a «1» o lo quita.
func fijarCompilacionID3(e *id3.Etiqueta, marca *bool) {
	if marca == nil {
		return
	}
	if *marca {
		e.FijarTexto(frameCompilacion, "1")
		return
	}
	e.FijarTexto(frameCompilacion, "")
}

// fijarAnio escribe «1979» sustituyendo la fecha entera; 0 quita el campo.
func fijarAnio(c *flac.Comentarios, anio *int) {
	if anio == nil {
		return
	}
	c.Fijar(claveAnio, textoAnio(*anio))
}

// fijarNumero conserva el «/total» del valor viejo; 0 quita el campo.
func fijarNumero(c *flac.Comentarios, clave, actual string, nuevo *int) {
	if nuevo == nil {
		return
	}
	if *nuevo == 0 {
		c.Quitar(clave)
		return
	}
	c.Fijar(clave, numeroConTotal(actual, *nuevo))
}

// fijarNumeroID3 conserva el «/total» del valor viejo; 0 quita el frame.
func fijarNumeroID3(e *id3.Etiqueta, id, actual string, nuevo *int) {
	if nuevo == nil {
		return
	}
	if *nuevo == 0 {
		e.FijarTexto(id, "")
		return
	}
	e.FijarTexto(id, numeroConTotal(actual, *nuevo))
}

// textoAnio formatea un año; 0 devuelve "" (que quita el campo).
func textoAnio(anio int) string {
	if anio == 0 {
		return ""
	}
	return strconv.Itoa(anio)
}

// numeroConTotal respeta el total viejo («3/12» → «4/12»); sin total, el nuevo.
func numeroConTotal(actual string, nuevo int) string {
	if partes := strings.SplitN(strings.TrimSpace(actual), "/", 2); len(partes) == 2 {
		return strconv.Itoa(nuevo) + "/" + strings.TrimSpace(partes[1])
	}
	return strconv.Itoa(nuevo)
}

// anioDe saca los primeros cuatro dígitos de una fecha; sin ellos, 0.
func anioDe(fecha string) int {
	fecha = strings.TrimSpace(fecha)
	if len(fecha) < 4 {
		return 0
	}
	for i := 0; i < 4; i++ {
		if fecha[i] < '0' || fecha[i] > '9' {
			return 0
		}
	}
	anio, err := strconv.Atoi(fecha[:4])
	if err != nil {
		return 0
	}
	return anio
}

// numeroAntesDeBarra devuelve el entero antes de "/"; ilegible o negativo, 0.
func numeroAntesDeBarra(valor string) int {
	valor = strings.TrimSpace(valor)
	if i := strings.IndexByte(valor, '/'); i >= 0 {
		valor = valor[:i]
	}
	valor = strings.TrimSpace(valor)
	n, err := strconv.Atoi(valor)
	if err != nil || n < 0 {
		return 0
	}
	return n
}
