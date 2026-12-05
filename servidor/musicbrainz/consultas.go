// Consultas a MusicBrainz: artistas, discografía, discos y ediciones.
//
// Aquí viven las formas de la API de MusicBrainz tal cual llegan y su traducción
// a los tipos de la casa. Todo pasa por Cliente.pedir, que es quien limita,
// reintenta y cachea.
package musicbrainz

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// Límites y páginas de las consultas a MusicBrainz.
const (
	// limiteArtistas es cuántos artistas devuelve una búsqueda.
	limiteArtistas = 10
	// limiteDiscos es cuántos discos se piden por página de discografía.
	limiteDiscos = 100
	// paginasDiscos es el tope de páginas de una discografía.
	paginasDiscos = 10
	// limiteEdiciones es cuántas ediciones devuelve la búsqueda del editor.
	limiteEdiciones = 25
	// anioDigitos es cuántos dígitos iniciales de una fecha forman el año.
	anioDigitos = 4
)

// ArtistaMB es un artista de MusicBrainz. Generos y Etiquetas solo llegan
// rellenos en Artista(); en las búsquedas van vacíos (nunca nil).
type ArtistaMB struct {
	MBID           string   `json:"mbid"`
	Nombre         string   `json:"nombre"`
	Orden          string   `json:"orden"`
	Tipo           string   `json:"tipo"`
	Pais           string   `json:"pais"`
	Desambiguacion string   `json:"desambiguacion"`
	Inicio         string   `json:"inicio"`
	Fin            string   `json:"fin"`
	Puntos         int      `json:"puntos"`
	Generos        []string `json:"generos"`
	Etiquetas      []string `json:"etiquetas"`
}

// DiscoResumen es un disco (release-group) sin su tracklist.
type DiscoResumen struct {
	RGMBID      string   `json:"rgmbid"`
	Titulo      string   `json:"titulo"`
	Tipo        string   `json:"tipo"`
	Secundarios []string `json:"secundarios"`
	Fecha       string   `json:"fecha"`
	Anio        int      `json:"anio"`
	Artista     string   `json:"artista"`
	// Colaboracion marca el disco cuyo crédito no es solo el artista pedido
	// (varios artistas, o uno distinto). Solo lo rellena DiscosDeArtista.
	Colaboracion bool `json:"colaboracion"`
}

// PistaMB es una pista de una edición concreta.
type PistaMB struct {
	Disco         int    `json:"disco"`
	Numero        int    `json:"numero"`
	Titulo        string `json:"titulo"`
	Artista       string `json:"artista"`
	Duracion      int    `json:"duracion"`
	MBIDGrabacion string `json:"mbidGrabacion"`
	MBIDPista     string `json:"mbidPista"`
}

// DiscoMB es una edición concreta con sus pistas, más los datos del disco
// (release-group) que comparte con las demás ediciones.
type DiscoMB struct {
	DiscoResumen
	MBIDEdicion      string    `json:"mbidEdicion"`
	MBIDArtistaDisco string    `json:"mbidArtistaDisco"`
	Pistas           []PistaMB `json:"pistas"`
}

// EdicionMB es una edición resumida, para el editor de discos.
type EdicionMB struct {
	MBID    string `json:"mbid"`
	RGMBID  string `json:"rgmbid"`
	Titulo  string `json:"titulo"`
	Artista string `json:"artista"`
	Fecha   string `json:"fecha"`
	Pais    string `json:"pais"`
	Estado  string `json:"estado"`
	Formato string `json:"formato"`
	Pistas  int    `json:"pistas"`
	Puntos  int    `json:"puntos"`
}

// generoMB es una entrada de genres o de tags: nombre y votos.
type generoMB struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// creditoMB es un tramo del crédito de un artista: el nombre acreditado, su
// nexo («feat.», «&»…) y el artista en sí.
type creditoMB struct {
	Name       string `json:"name"`
	JoinPhrase string `json:"joinphrase"`
	Artist     struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"artist"`
}

// artistaMB es un artista tal cual lo manda MusicBrainz.
type artistaMB struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	SortName       string `json:"sort-name"`
	Type           string `json:"type"`
	Country        string `json:"country"`
	Disambiguation string `json:"disambiguation"`
	LifeSpan       struct {
		Begin string `json:"begin"`
		End   string `json:"end"`
	} `json:"life-span"`
	Score  int        `json:"score"`
	Genres []generoMB `json:"genres"`
	Tags   []generoMB `json:"tags"`
}

// grupoRefMB es la parte común de un release-group que aparece dentro de un
// release (release-group anidado).
type grupoRefMB struct {
	ID               string   `json:"id"`
	PrimaryType      string   `json:"primary-type"`
	SecondaryTypes   []string `json:"secondary-types"`
	FirstReleaseDate string   `json:"first-release-date"`
}

// grupoMB es un release-group del listado, con su título y su crédito.
type grupoMB struct {
	grupoRefMB
	Title        string      `json:"title"`
	ArtistCredit []creditoMB `json:"artist-credit"`
}

// medioMB es un medio (disco) de una edición, con sus pistas si se pidieron.
type medioMB struct {
	Position   int       `json:"position"`
	Format     string    `json:"format"`
	TrackCount int       `json:"track-count"`
	Tracks     []pistaMB `json:"tracks"`
}

// pistaMB es una pista tal cual la manda MusicBrainz.
type pistaMB struct {
	ID           string      `json:"id"`
	Position     int         `json:"position"`
	Number       string      `json:"number"`
	Title        string      `json:"title"`
	Length       int         `json:"length"`
	ArtistCredit []creditoMB `json:"artist-credit"`
	Recording    struct {
		ID     string `json:"id"`
		Title  string `json:"title"`
		Length int    `json:"length"`
	} `json:"recording"`
}

// edicionMB es una edición tal cual la manda MusicBrainz.
type edicionMB struct {
	ID           string      `json:"id"`
	Title        string      `json:"title"`
	Date         string      `json:"date"`
	Country      string      `json:"country"`
	Status       string      `json:"status"`
	Score        int         `json:"score"`
	ArtistCredit []creditoMB `json:"artist-credit"`
	ReleaseGroup grupoRefMB  `json:"release-group"`
	Media        []medioMB   `json:"media"`
}

// BuscarArtistas busca artistas por nombre. La consulta se recorta y una vacía
// no llama a MusicBrainz.
func (c *Cliente) BuscarArtistas(ctx context.Context, consulta string) ([]ArtistaMB, error) {
	texto := strings.TrimSpace(consulta)
	if texto == "" {
		return []ArtistaMB{}, nil
	}
	q := `artist:"` + escaparConsulta(texto) + `" OR ` + texto
	ruta := "/artist?query=" + url.QueryEscape(q) + "&limit=" + strconv.Itoa(limiteArtistas)

	var respuesta struct {
		Artistas []artistaMB `json:"artists"`
	}
	if err := c.pedir(ctx, ruta, &respuesta); err != nil {
		return nil, err
	}
	salida := make([]ArtistaMB, 0, len(respuesta.Artistas))
	for _, a := range respuesta.Artistas {
		salida = append(salida, a.aArtistaMB())
	}
	return salida, nil
}

// Artista pide un artista con sus géneros y etiquetas, de más votos a menos.
func (c *Cliente) Artista(ctx context.Context, mbid string) (ArtistaMB, error) {
	if !esMBID(mbid) {
		return ArtistaMB{}, ErrMBIDInvalido
	}
	var artista artistaMB
	if err := c.pedir(ctx, "/artist/"+mbid+"?inc=tags+genres", &artista); err != nil {
		return ArtistaMB{}, err
	}
	return artista.aArtistaMB(), nil
}

// DiscosDeArtista devuelve la discografía de un artista, paginada de 100 en 100
// hasta agotar el contador (tope de 10 páginas) y ordenada por año y título.
// Marca como colaboración los discos cuyo crédito no es solo ese artista.
func (c *Cliente) DiscosDeArtista(ctx context.Context, mbid string) ([]DiscoResumen, error) {
	if !esMBID(mbid) {
		return nil, ErrMBIDInvalido
	}
	salida := []DiscoResumen{}
	for pagina := 0; pagina < paginasDiscos; pagina++ {
		var respuesta struct {
			Total  int       `json:"release-group-count"`
			Grupos []grupoMB `json:"release-groups"`
		}
		ruta := fmt.Sprintf("/release-group?artist=%s&inc=artist-credits&limit=%d&offset=%d", mbid, limiteDiscos, pagina*limiteDiscos)
		if err := c.pedir(ctx, ruta, &respuesta); err != nil {
			return nil, err
		}
		for _, g := range respuesta.Grupos {
			disco := g.aDiscoResumen()
			disco.Colaboracion = esColaboracion(g.ArtistCredit, mbid)
			salida = append(salida, disco)
		}
		if len(respuesta.Grupos) == 0 || len(salida) >= respuesta.Total {
			break
		}
	}
	ordenarDiscos(salida)
	return salida, nil
}

// Disco devuelve la edición representativa de un disco, con los datos del grupo
// (fecha de primera publicación, tipo y secundarios) puestos encima.
func (c *Cliente) Disco(ctx context.Context, rgmbid string) (DiscoMB, error) {
	if !esMBID(rgmbid) {
		return DiscoMB{}, ErrMBIDInvalido
	}
	var lista struct {
		Ediciones []edicionMB `json:"releases"`
	}
	if err := c.pedir(ctx, "/release?release-group="+rgmbid+"&inc=media&limit="+strconv.Itoa(limiteDiscos), &lista); err != nil {
		return DiscoMB{}, err
	}
	breves := make([]EdicionBreve, 0, len(lista.Ediciones))
	for _, e := range lista.Ediciones {
		if !esMBID(e.ID) {
			continue
		}
		breves = append(breves, EdicionBreve{
			MBID:   e.ID,
			Estado: e.Status,
			Fecha:  e.Date,
			Pistas: totalPistas(e.Media),
		})
	}
	mbid, hay := Representativa(breves)
	if !hay {
		return DiscoMB{}, ErrNoEncontrado
	}
	disco, err := c.Edicion(ctx, mbid)
	if err != nil {
		return DiscoMB{}, err
	}

	var grupo grupoRefMB
	if err := c.pedir(ctx, "/release-group/"+rgmbid, &grupo); err != nil {
		return DiscoMB{}, err
	}
	disco.RGMBID = rgmbid
	disco.Tipo = grupo.PrimaryType
	disco.Secundarios = grupo.SecondaryTypes
	if disco.Secundarios == nil {
		disco.Secundarios = []string{}
	}
	disco.Fecha = grupo.FirstReleaseDate
	disco.Anio = anioDe(grupo.FirstReleaseDate)
	return disco, nil
}

// Edicion devuelve una edición concreta con sus pistas, de todos sus medios.
func (c *Cliente) Edicion(ctx context.Context, mbid string) (DiscoMB, error) {
	if !esMBID(mbid) {
		return DiscoMB{}, ErrMBIDInvalido
	}
	var edicion edicionMB
	ruta := "/release/" + mbid + "?inc=recordings+artist-credits+release-groups"
	if err := c.pedir(ctx, ruta, &edicion); err != nil {
		return DiscoMB{}, err
	}

	secundarios := edicion.ReleaseGroup.SecondaryTypes
	if secundarios == nil {
		secundarios = []string{}
	}
	disco := DiscoMB{
		DiscoResumen: DiscoResumen{
			RGMBID:      edicion.ReleaseGroup.ID,
			Titulo:      edicion.Title,
			Tipo:        edicion.ReleaseGroup.PrimaryType,
			Secundarios: secundarios,
			Fecha:       edicion.Date,
			Anio:        anioDe(edicion.Date),
			Artista:     unirCredito(edicion.ArtistCredit),
		},
		MBIDEdicion:      edicion.ID,
		MBIDArtistaDisco: primerArtistaID(edicion.ArtistCredit),
		Pistas:           []PistaMB{},
	}
	for _, medio := range edicion.Media {
		for _, pista := range medio.Tracks {
			duracion := pista.Length
			if duracion == 0 {
				duracion = pista.Recording.Length
			}
			disco.Pistas = append(disco.Pistas, PistaMB{
				Disco:         medio.Position,
				Numero:        pista.Position,
				Titulo:        pista.Title,
				Artista:       unirCredito(pista.ArtistCredit),
				Duracion:      duracion,
				MBIDGrabacion: pista.Recording.ID,
				MBIDPista:     pista.ID,
			})
		}
	}
	sort.SliceStable(disco.Pistas, func(i, j int) bool {
		if disco.Pistas[i].Disco != disco.Pistas[j].Disco {
			return disco.Pistas[i].Disco < disco.Pistas[j].Disco
		}
		return disco.Pistas[i].Numero < disco.Pistas[j].Numero
	})
	return disco, nil
}

// BuscarEdiciones busca ediciones por artista y título, para el editor de discos.
// Con los dos vacíos no llama a MusicBrainz.
func (c *Cliente) BuscarEdiciones(ctx context.Context, artista, titulo string) ([]EdicionMB, error) {
	t := strings.TrimSpace(titulo)
	a := strings.TrimSpace(artista)
	if t == "" && a == "" {
		return []EdicionMB{}, nil
	}
	partes := make([]string, 0, 2)
	if t != "" {
		partes = append(partes, `release:"`+escaparConsulta(t)+`"`)
	}
	if a != "" {
		partes = append(partes, `artist:"`+escaparConsulta(a)+`"`)
	}
	q := strings.Join(partes, " AND ")
	ruta := "/release?query=" + url.QueryEscape(q) + "&limit=" + strconv.Itoa(limiteEdiciones)

	var respuesta struct {
		Ediciones []edicionMB `json:"releases"`
	}
	if err := c.pedir(ctx, ruta, &respuesta); err != nil {
		return nil, err
	}
	salida := make([]EdicionMB, 0, len(respuesta.Ediciones))
	for _, e := range respuesta.Ediciones {
		salida = append(salida, e.aEdicionMB())
	}
	return salida, nil
}

// escaparConsulta escapa la barra invertida y las comillas dobles de un texto
// para meterlo en una consulta de MusicBrainz.
func escaparConsulta(texto string) string {
	texto = strings.ReplaceAll(texto, `\`, `\\`)
	return strings.ReplaceAll(texto, `"`, `\"`)
}

// aArtistaMB traduce un artista de la API al modelo de la casa.
func (a artistaMB) aArtistaMB() ArtistaMB {
	return ArtistaMB{
		MBID:           a.ID,
		Nombre:         a.Name,
		Orden:          a.SortName,
		Tipo:           a.Type,
		Pais:           a.Country,
		Desambiguacion: a.Disambiguation,
		Inicio:         a.LifeSpan.Begin,
		Fin:            a.LifeSpan.End,
		Puntos:         a.Score,
		Generos:        nombresPorVotos(a.Genres),
		Etiquetas:      nombresPorVotos(a.Tags),
	}
}

// aDiscoResumen traduce un release-group del listado al modelo de la casa.
func (g grupoMB) aDiscoResumen() DiscoResumen {
	secundarios := g.SecondaryTypes
	if secundarios == nil {
		secundarios = []string{}
	}
	return DiscoResumen{
		RGMBID:      g.ID,
		Titulo:      g.Title,
		Tipo:        g.PrimaryType,
		Secundarios: secundarios,
		Fecha:       g.FirstReleaseDate,
		Anio:        anioDe(g.FirstReleaseDate),
		Artista:     unirCredito(g.ArtistCredit),
	}
}

// aEdicionMB traduce una edición a la forma del editor de discos.
func (e edicionMB) aEdicionMB() EdicionMB {
	formatos := make([]string, 0, len(e.Media))
	pistas := 0
	for _, medio := range e.Media {
		if medio.Format != "" {
			formatos = append(formatos, medio.Format)
		}
		pistas += totalPistas([]medioMB{medio})
	}
	return EdicionMB{
		MBID:    e.ID,
		RGMBID:  e.ReleaseGroup.ID,
		Titulo:  e.Title,
		Artista: unirCredito(e.ArtistCredit),
		Fecha:   e.Date,
		Pais:    e.Country,
		Estado:  e.Status,
		Formato: strings.Join(formatos, "+"),
		Pistas:  pistas,
		Puntos:  e.Score,
	}
}

// nombresPorVotos devuelve los nombres de genres o tags de más votos a menos.
// Nunca devuelve nil.
func nombresPorVotos(lista []generoMB) []string {
	ordenada := append([]generoMB(nil), lista...)
	sort.SliceStable(ordenada, func(i, j int) bool {
		return ordenada[i].Count > ordenada[j].Count
	})
	salida := make([]string, 0, len(ordenada))
	for _, g := range ordenada {
		salida = append(salida, g.Name)
	}
	return salida
}

// unirCredito concatena el nombre y el nexo de cada tramo del crédito.
func unirCredito(credito []creditoMB) string {
	var texto strings.Builder
	for _, tramo := range credito {
		texto.WriteString(tramo.Name)
		texto.WriteString(tramo.JoinPhrase)
	}
	return texto.String()
}

// esColaboracion dice si un crédito no pertenece solo al artista pedido: tiene
// varios artistas o uno solo que es otro. Sin crédito, o con un único artista
// sin identificador, no se puede afirmar que lo sea.
func esColaboracion(credito []creditoMB, mbid string) bool {
	if len(credito) == 0 {
		return false
	}
	if len(credito) > 1 {
		return true
	}
	id := credito[0].Artist.ID
	return id != "" && !strings.EqualFold(id, mbid)
}

// primerArtistaID devuelve el MBID del primer artista del crédito, o "".
func primerArtistaID(credito []creditoMB) string {
	if len(credito) == 0 {
		return ""
	}
	return credito[0].Artist.ID
}

// totalPistas cuenta las pistas de unos medios: el track-count y, si no hay,
// las pistas que vengan.
func totalPistas(medios []medioMB) int {
	total := 0
	for _, medio := range medios {
		if medio.TrackCount > 0 {
			total += medio.TrackCount
			continue
		}
		total += len(medio.Tracks)
	}
	return total
}

// anioDe saca el año de los cuatro primeros dígitos de una fecha de
// MusicBrainz. Si no son cuatro dígitos, no hay año.
func anioDe(fecha string) int {
	if len(fecha) < anioDigitos {
		return 0
	}
	for i := 0; i < anioDigitos; i++ {
		if fecha[i] < '0' || fecha[i] > '9' {
			return 0
		}
	}
	n, err := strconv.Atoi(fecha[:anioDigitos])
	if err != nil {
		return 0
	}
	return n
}

// ordenarDiscos ordena una discografía por año ascendente (los sin año al
// final) y, a igualdad de año, por título.
func ordenarDiscos(discos []DiscoResumen) {
	sort.SliceStable(discos, func(i, j int) bool {
		a, b := discos[i], discos[j]
		if a.Anio != b.Anio {
			if a.Anio == 0 {
				return false
			}
			if b.Anio == 0 {
				return true
			}
			return a.Anio < b.Anio
		}
		return a.Titulo < b.Titulo
	})
}
