// Las estructuras reducidas que viajan al navegador.
//
// Las claves son cortas porque el índice de toda la biblioteca (36.000 pistas)
// viaja entero al navegador; los campos que el JavaScript pone solo a veces
// llevan omitempty. Son slimTrack, slimAlbum, slimPlaylist y slimCollection de
// server/server.js, más blurColors y la lista de géneros.
package modelo

import (
	"regexp"
	"strconv"
	"strings"
)

// colorHex es la forma de una esquina de UltraBlurColors: seis cifras
// hexadecimales, sin almohadilla. Equivale a /^[0-9a-f]{6}$/i.
var colorHex = regexp.MustCompile(`^[0-9a-fA-F]{6}$`)

// Pista es slimTrack: una pista del índice o de una playlist con las claves
// cortas de Node. Los campos con omitempty son los que el JavaScript pone solo
// a veces.
type Pista struct {
	Clave        int64    `json:"k"`            // ratingKey
	Titulo       string   `json:"t"`            // title
	Artista      string   `json:"a"`            // grandparentTitle
	ClaveArtista int64    `json:"ak"`           // grandparentRatingKey
	TituloAlbum  string   `json:"b"`            // parentTitle
	ClaveAlbum   int64    `json:"bk"`           // parentRatingKey
	NumeroPista  int64    `json:"n"`            // index
	Duracion     int64    `json:"d"`            // milisegundos
	Anio         int64    `json:"y"`            // 0 si no se sabe
	AnadidaEn    int64    `json:"ad"`           // addedAt, segundos
	Caratula     string   `json:"th"`           // ruta de Plex de la carátula
	Fichero      string   `json:"f"`            // ruta del fichero en el NAS
	Tamano       int64    `json:"z"`            // bytes
	Codec        string   `json:"c"`            // audioCodec o container
	RutaParte    string   `json:"p"`            // Part.key, para pedir el audio
	ArtistaPista string   `json:"oa,omitempty"` // originalTitle
	NumeroDisco  int64    `json:"dn,omitempty"` // parentIndex, solo si > 1
	Nota         *float64 `json:"r,omitempty"`  // userRating de 0 a 10
	Escuchas     int64    `json:"vc,omitempty"` // viewCount
	EscuchadaEn  int64    `json:"lv,omitempty"` // lastViewedAt, segundos
	NotaEn       int64    `json:"rt,omitempty"` // lastRatedAt, segundos
	Bitrate      int64    `json:"br,omitempty"` // Media.bitrate, kbps
	Ap           string   `json:"ap,omitempty"` // apunte de lauds, solo en el índice
}

// Album es slimAlbum: un álbum como lo pinta el editor de colecciones.
type Album struct {
	Clave        int64    `json:"k"`  // ratingKey
	Titulo       string   `json:"t"`  // title
	Artista      string   `json:"a"`  // parentTitle
	ClaveArtista int64    `json:"ak"` // parentRatingKey
	Anio         int64    `json:"y"`  // year
	Duracion     int64    `json:"d"`  // milisegundos
	Caratula     string   `json:"th"` // thumb o parentThumb
	AnadidoEn    int64    `json:"ad"` // addedAt, segundos
	Generos      []string `json:"g"`  // nunca nil
	Estudio      string   `json:"st"` // studio
}

// Playlist es slimPlaylist.
type Playlist struct {
	Clave       int64  `json:"key"`
	Titulo      string `json:"title"`
	Inteligente bool   `json:"smart"`
	NumPistas   int64  `json:"leafCount"`
	Duracion    int64  `json:"duration"`
	Caratula    string `json:"thumb"`
	Resumen     string `json:"summary"`
	CambiadaEn  int64  `json:"updatedAt"`
	CreadaEn    int64  `json:"addedAt"`
}

// Coleccion es slimCollection.
type Coleccion struct {
	Clave        int64  `json:"key"`
	Titulo       string `json:"title"`
	Inteligente  bool   `json:"smart"`
	Subtipo      string `json:"subtype"`
	NumElementos int64  `json:"leafCount"` // childCount
	Caratula     string `json:"thumb"`
	Resumen      string `json:"summary"`
	AnioMinimo   int64  `json:"minYear"`
	AnioMaximo   int64  `json:"maxYear"`
	CambiadaEn   int64  `json:"updatedAt"`
	CreadaEn     int64  `json:"addedAt"`
}

// PistaDe reduce el elemento de metadatos de una pista. anioActual es el año
// en curso: el año sacado de la carpeta solo vale hasta el siguiente.
func PistaDe(md Metadatos, anioActual int) Pista {
	medio := Medio{}
	if len(md.Media) > 0 {
		medio = md.Media[0]
	}
	parte := Parte{}
	if len(medio.Part) > 0 {
		parte = medio.Part[0]
	}

	p := Pista{
		Clave:        md.RatingKey.Entero(),
		Titulo:       string(md.Title),
		Artista:      string(md.GrandparentTitle),
		ClaveArtista: md.GrandparentRatingKey.Entero(),
		TituloAlbum:  string(md.ParentTitle),
		ClaveAlbum:   md.ParentRatingKey.Entero(),
		NumeroPista:  md.Index.Entero(),
		Duracion:     primerEntero(md.Duration, parte.Duration),
		AnadidaEn:    md.AddedAt.Entero(),
		Caratula:     CaratulaPropia(primerTexto(md.ParentThumb, md.Thumb), md.GrandparentRatingKey.Entero()),
		Fichero:      string(parte.File),
		Tamano:       parte.Size.Entero(),
		Codec:        primerTexto(medio.AudioCodec, parte.Container),
		RutaParte:    string(parte.Key),
	}
	if anio := primerEntero(md.ParentYear, md.Year); anio != 0 {
		p.Anio = anio
	} else {
		p.Anio = int64(AnioDeRuta(string(parte.File), anioActual))
	}
	if artistaPista := string(md.OriginalTitle); artistaPista != "" && artistaPista != p.Artista {
		p.ArtistaPista = artistaPista
	}
	if disco := md.ParentIndex.Entero(); disco > 1 {
		p.NumeroDisco = disco
	}
	if md.UserRating.Presente() {
		nota := md.UserRating.Valor()
		p.Nota = &nota
	}
	p.Escuchas = md.ViewCount.Entero()
	p.EscuchadaEn = md.LastViewedAt.Entero()
	p.NotaEn = md.LastRatedAt.Entero()
	p.Bitrate = medio.Bitrate.Entero()
	return p
}

// AlbumDe reduce el elemento de metadatos de un álbum.
func AlbumDe(md Metadatos) Album {
	return Album{
		Clave:        md.RatingKey.Entero(),
		Titulo:       string(md.Title),
		Artista:      string(md.ParentTitle),
		ClaveArtista: md.ParentRatingKey.Entero(),
		Anio:         md.Year.Entero(),
		Duracion:     md.Duration.Entero(),
		Caratula:     CaratulaPropia(string(md.Thumb), md.ParentRatingKey.Entero()),
		AnadidoEn:    md.AddedAt.Entero(),
		Generos:      GenerosDe(md),
		Estudio:      string(md.Studio),
	}
}

// PlaylistDe reduce el elemento de metadatos de una playlist.
func PlaylistDe(md Metadatos) Playlist {
	return Playlist{
		Clave:       md.RatingKey.Entero(),
		Titulo:      string(md.Title),
		Inteligente: bool(md.Smart),
		NumPistas:   md.LeafCount.Entero(),
		Duracion:    md.Duration.Entero(),
		Caratula:    primerTexto(md.Thumb, md.Composite),
		Resumen:     string(md.Summary),
		CambiadaEn:  md.UpdatedAt.Entero(),
		CreadaEn:    md.AddedAt.Entero(),
	}
}

// ColeccionDe reduce el elemento de metadatos de una colección.
func ColeccionDe(md Metadatos) Coleccion {
	return Coleccion{
		Clave:        md.RatingKey.Entero(),
		Titulo:       string(md.Title),
		Inteligente:  bool(md.Smart),
		Subtipo:      string(md.Subtype),
		NumElementos: md.ChildCount.Entero(),
		Caratula:     primerTexto(md.Thumb, md.Composite),
		Resumen:      string(md.Summary),
		AnioMinimo:   md.MinYear.Entero(),
		AnioMaximo:   md.MaxYear.Entero(),
		CambiadaEn:   md.UpdatedAt.Entero(),
		CreadaEn:     md.AddedAt.Entero(),
	}
}

// ColoresDe es blurColors: las cuatro esquinas de UltraBlurColors separadas por
// comas, o "" si alguna no es un color de seis cifras hexadecimales.
func ColoresDe(md Metadatos) string {
	u := md.UltraBlurColors
	esquinas := []Texto{u.TopLeft, u.TopRight, u.BottomRight, u.BottomLeft}
	colores := make([]string, 0, len(esquinas))
	for _, esquina := range esquinas {
		if !colorHex.MatchString(string(esquina)) {
			return ""
		}
		colores = append(colores, string(esquina))
	}
	return strings.Join(colores, ",")
}

// GenerosDe es la lista de etiquetas de Genre, en orden; nunca nil.
func GenerosDe(md Metadatos) []string {
	generos := make([]string, 0, len(md.Genre))
	for _, genero := range md.Genre {
		generos = append(generos, string(genero.Tag))
	}
	return generos
}

// primerEntero devuelve el primer Entero() distinto de 0, o 0 si no hay
// ninguno.
func primerEntero(numeros ...Numero) int64 {
	for _, numero := range numeros {
		if v := numero.Entero(); v != 0 {
			return v
		}
	}
	return 0
}

// primerTexto devuelve el primer texto no vacío, o "" si no hay ninguno.
// CaratulaPropia devuelve thumb salvo que sea la foto del artista. Plex rellena
// la carátula de un disco que no tiene portada propia (o que no puede leer)
// con la imagen de su artista, /library/metadata/<clave del artista>/thumb; en
// un recopilatorio ese «artista» es Various Artists o un sello, y su imagen es
// la portada de otro disco cualquiera. Mejor el hueco que una carátula falsa.
func CaratulaPropia(thumb string, claveArtista int64) string {
	if claveArtista != 0 && strings.HasPrefix(thumb, "/library/metadata/"+strconv.FormatInt(claveArtista, 10)+"/") {
		return ""
	}
	return thumb
}

func primerTexto(textos ...Texto) string {
	for _, texto := range textos {
		if texto != "" {
			return string(texto)
		}
	}
	return ""
}
