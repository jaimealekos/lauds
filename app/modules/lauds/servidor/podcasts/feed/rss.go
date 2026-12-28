package feed

// Los tipos de abajo son el espejo del RSS 2.0 que se descodifica. Los campos
// se casan por nombre local, así que los prefijos de espacio de nombres
// (`itunes:`, `content:`, `podcast:`) se ignoran sin depender de su URL.

// rssDoc es el documento entero. Channel es puntero para distinguir un feed sin
// <channel> (una página HTML, por ejemplo) de un canal vacío.
type rssDoc struct {
	Channel *rssCanal `xml:"channel"`
}

// rssCanal es el <channel>.
type rssCanal struct {
	Titulo      string    `xml:"title"`
	Autor       string    `xml:"author"`         // itunes:author
	Editor      string    `xml:"managingEditor"` // fallback del autor
	Descripcion string    `xml:"description"`
	Web         string    `xml:"link"`
	Imagen      rssImagen `xml:"image"`
	Episodios   []rssItem `xml:"item"`
}

// rssImagen vale para `itunes:image` (atributo href) y para el `image` de RSS
// (elemento url hijo).
type rssImagen struct {
	Href string `xml:"href,attr"`
	URL  string `xml:"url"`
}

// rssItem es un <item>.
type rssItem struct {
	GUID            rssGUID         `xml:"guid"`
	Titulo          string          `xml:"title"`
	Fecha           string          `xml:"pubDate"`
	Duracion        string          `xml:"duration"` // itunes:duration
	Enclosure       rssEnclosure    `xml:"enclosure"`
	Encoded         string          `xml:"encoded"` // content:encoded
	Descripcion     string          `xml:"description"`
	Enlace          string          `xml:"link"`
	Imagen          rssImagen       `xml:"image"` // itunes:image
	Temporada       string          `xml:"season"`
	Numero          string          `xml:"episode"`
	Capitulos       rssCapitulos    `xml:"chapters"`
	Transcripciones []rssTranscript `xml:"transcript"`
}

// rssGUID es el <guid>; el texto va en el cuerpo, salvo que sea un atributo.
type rssGUID struct {
	Valor string `xml:",chardata"`
}

// rssEnclosure es el <enclosure> del audio.
type rssEnclosure struct {
	URL   string `xml:"url,attr"`
	Tipo  string `xml:"type,attr"`
	Bytes string `xml:"length,attr"`
}

// rssCapitulos es `podcast:chapters`.
type rssCapitulos struct {
	URL string `xml:"url,attr"`
}

// rssTranscript es `podcast:transcript`.
type rssTranscript struct {
	URL  string `xml:"url,attr"`
	Tipo string `xml:"type,attr"`
}
