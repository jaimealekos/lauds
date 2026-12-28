// La API HTTP /api/musicbrainz: las consultas de MusicBrainz y Cover Art
// Archive, y el atajo para sacar el MBID de un artista de Plex.
//
// El cliente lo comparten Edición y Soulseek; estas rutas solo lo exponen.
// Todas exigen sesión con servidor Plex y que al menos uno de los dos módulos
// esté encendido.
package musicbrainz

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"lauds/modules/lauds/servidor/ajustes"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/sesiones"
	"lauds/modules/lauds/servidor/web"
)

// mensajeApagado es el 409 de todas las rutas con los dos módulos apagados.
const mensajeApagado = "Los módulos Edición y Soulseek están apagados: activa uno en Ajustes › Sonido › Módulos"

const (
	// puntosCandidatoFuerte es la puntuación de MusicBrainz para una coincidencia
	// clara de nombre.
	puntosCandidatoFuerte = 100
	// maxCandidatosPlex es cuántos candidatos se ofrecen cuando ninguno es
	// fuerte.
	maxCandidatosPlex = 5
)

// Rutas atiende la API de MusicBrainz. Todo es privado: se usa a través de
// NuevasRutas y Registrar.
type Rutas struct {
	cliente     *Cliente
	sesiones    *sesiones.Almacen
	plex        *plex.Cliente
	leerAjustes func() ajustes.Ajustes
}

// NuevasRutas junta el cliente, los almacenes y el lector de ajustes que
// necesitan las rutas.
func NuevasRutas(c *Cliente, s *sesiones.Almacen, p *plex.Cliente, leerAjustes func() ajustes.Ajustes) *Rutas {
	return &Rutas{cliente: c, sesiones: s, plex: p, leerAjustes: leerAjustes}
}

// Registrar añade todas las rutas de MusicBrainz al enrutador.
func (r *Rutas) Registrar(e *web.Enrutador) {
	e.Registrar(http.MethodGet, "/api/musicbrainz/artistas", r.artistas)
	e.Registrar(http.MethodGet, "/api/musicbrainz/artista/:mbid", r.artista)
	e.Registrar(http.MethodGet, "/api/musicbrainz/artista/:mbid/discos", r.discos)
	e.Registrar(http.MethodGet, "/api/musicbrainz/disco/:rgmbid", r.disco)
	e.Registrar(http.MethodGet, "/api/musicbrainz/ediciones", r.ediciones)
	e.Registrar(http.MethodGet, "/api/musicbrainz/edicion/:mbid", r.edicion)
	e.Registrar(http.MethodGet, "/api/musicbrainz/caratula/:rgmbid", r.caratula)
	e.Registrar(http.MethodGet, "/api/musicbrainz/plex-artista/:key", r.artistaPlex)
}

// comprobar exige sesión con servidor Plex y que Edición o Soulseek esté
// encendido, en ese orden.
func (r *Rutas) comprobar(req *http.Request) (plex.Servidor, error) {
	servidor, err := r.sesiones.Servidor(req)
	if err != nil {
		return plex.Servidor{}, err
	}
	a := r.leerAjustes()
	if !a.EdicionActivo && !a.SoulseekActivo {
		return plex.Servidor{}, fallo.Nuevo(http.StatusConflict, mensajeApagado)
	}
	return servidor, nil
}

// traducir da estado y mensaje a los errores propios del cliente. Los que ya son
// *fallo.Error pasan tal cual.
func traducir(err error) error {
	switch {
	case errors.Is(err, ErrNoEncontrado):
		return fallo.Nuevo(http.StatusNotFound, "MusicBrainz no tiene ese dato")
	case errors.Is(err, ErrMBIDInvalido):
		return fallo.Nuevo(http.StatusBadRequest, "Identificador de MusicBrainz no válido")
	case errors.Is(err, ErrSinPortada):
		return fallo.Nuevo(http.StatusNotFound, "Ese disco no tiene carátula en Cover Art Archive")
	default:
		return err
	}
}

// artistas atiende GET /api/musicbrainz/artistas?q=.
func (r *Rutas) artistas(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if _, err := r.comprobar(req); err != nil {
		return err
	}
	artistas, err := r.cliente.BuscarArtistas(req.Context(), req.URL.Query().Get("q"))
	if err != nil {
		return traducir(err)
	}
	web.EnviarJSON(w, http.StatusOK, artistas, nil)
	return nil
}

// artista atiende GET /api/musicbrainz/artista/:mbid.
func (r *Rutas) artista(w http.ResponseWriter, req *http.Request, p web.Params) error {
	if _, err := r.comprobar(req); err != nil {
		return err
	}
	artista, err := r.cliente.Artista(req.Context(), p["mbid"])
	if err != nil {
		return traducir(err)
	}
	web.EnviarJSON(w, http.StatusOK, artista, nil)
	return nil
}

// discos atiende GET /api/musicbrainz/artista/:mbid/discos.
func (r *Rutas) discos(w http.ResponseWriter, req *http.Request, p web.Params) error {
	if _, err := r.comprobar(req); err != nil {
		return err
	}
	discos, err := r.cliente.DiscosDeArtista(req.Context(), p["mbid"])
	if err != nil {
		return traducir(err)
	}
	web.EnviarJSON(w, http.StatusOK, discos, nil)
	return nil
}

// disco atiende GET /api/musicbrainz/disco/:rgmbid.
func (r *Rutas) disco(w http.ResponseWriter, req *http.Request, p web.Params) error {
	if _, err := r.comprobar(req); err != nil {
		return err
	}
	disco, err := r.cliente.Disco(req.Context(), p["rgmbid"])
	if err != nil {
		return traducir(err)
	}
	web.EnviarJSON(w, http.StatusOK, disco, nil)
	return nil
}

// ediciones atiende GET /api/musicbrainz/ediciones?artista=&titulo=.
func (r *Rutas) ediciones(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if _, err := r.comprobar(req); err != nil {
		return err
	}
	ediciones, err := r.cliente.BuscarEdiciones(req.Context(),
		req.URL.Query().Get("artista"), req.URL.Query().Get("titulo"))
	if err != nil {
		return traducir(err)
	}
	web.EnviarJSON(w, http.StatusOK, ediciones, nil)
	return nil
}

// edicion atiende GET /api/musicbrainz/edicion/:mbid.
func (r *Rutas) edicion(w http.ResponseWriter, req *http.Request, p web.Params) error {
	if _, err := r.comprobar(req); err != nil {
		return err
	}
	edicion, err := r.cliente.Edicion(req.Context(), p["mbid"])
	if err != nil {
		return traducir(err)
	}
	web.EnviarJSON(w, http.StatusOK, edicion, nil)
	return nil
}

// caratula atiende GET /api/musicbrainz/caratula/:rgmbid?t=250|500|1200. Sin t
// se sirve la de 500. La imagen se cachea un año en el navegador.
func (r *Rutas) caratula(w http.ResponseWriter, req *http.Request, p web.Params) error {
	if _, err := r.comprobar(req); err != nil {
		return err
	}
	tamano := tamanoCaratula500
	if valor := req.URL.Query().Get("t"); valor != "" {
		if n, err := strconv.Atoi(valor); err == nil {
			tamano = n
		} else {
			tamano = 0
		}
	}
	datos, tipo, err := r.cliente.Portada(req.Context(), p["rgmbid"], tamano)
	if err != nil {
		return traducir(err)
	}
	web.Enviar(w, http.StatusOK, datos, map[string]string{
		"Content-Type":  tipo,
		"Cache-Control": "private, max-age=31536000, immutable",
	})
	return nil
}

// artistaPlex atiende GET /api/musicbrainz/plex-artista/:key.
func (r *Rutas) artistaPlex(w http.ResponseWriter, req *http.Request, p web.Params) error {
	servidor, err := r.comprobar(req)
	if err != nil {
		return err
	}
	resultado, err := r.ArtistaDePlex(req.Context(), servidor, p["key"])
	if err != nil {
		return traducir(err)
	}
	web.EnviarJSON(w, http.StatusOK, resultado, nil)
	return nil
}

// ResultadoPlex es la respuesta de MusicBrainz para un artista de Plex: o se
// sabe su MBID, o se ofrecen candidatos para elegir. Los candidatos nunca son
// nil.
type ResultadoPlex struct {
	MBID       string      `json:"mbid"`
	Nombre     string      `json:"nombre"`
	Candidatos []ArtistaMB `json:"candidatos"`
}

// estructuraPlex es la parte de la respuesta de Plex que hace falta aquí. Se
// declara local porque es la forma propia de Plex, no un tipo compartido.
type estructuraPlex struct {
	MediaContainer struct {
		Metadata []struct {
			Title string `json:"title"`
			Type  string `json:"type"`
			// GuidPlex recoge la clave `guid` (texto «plex://artist/…») que
			// Plex manda junto a `Guid`; sin este campo, encoding/json la
			// metería en Guid (empareja sin distinguir mayúsculas) y fallaría.
			GuidPlex string `json:"guid"`
			Guid     []struct {
				ID string `json:"id"`
			} `json:"Guid"`
		} `json:"Metadata"`
	} `json:"MediaContainer"`
}

// ArtistaDePlex saca el MBID de un artista de Plex. Si Plex ya trae un Guid
// mbid:// se usa tal cual, sin consultar MusicBrainz; si no, se buscan
// candidatos por el nombre y se devuelven los que casan con seguridad.
func (r *Rutas) ArtistaDePlex(ctx context.Context, servidor plex.Servidor, clave string) (ResultadoPlex, error) {
	n, err := strconv.ParseInt(clave, 10, 64)
	if err != nil || n <= 0 {
		return ResultadoPlex{}, fallo.Nuevo(http.StatusBadRequest, "La clave de Plex no es válida")
	}

	var respuesta estructuraPlex
	ruta := "/library/metadata/" + clave + "?includeGuids=1"
	if err := r.plex.JSON(ctx, servidor.BaseURI, ruta, plex.Opciones{Token: servidor.Token}, &respuesta); err != nil {
		return ResultadoPlex{}, err
	}
	if len(respuesta.MediaContainer.Metadata) == 0 {
		return ResultadoPlex{}, fallo.Nuevo(http.StatusBadRequest, "Eso no es un artista de Plex")
	}
	artista := respuesta.MediaContainer.Metadata[0]
	if artista.Type != "artist" {
		return ResultadoPlex{}, fallo.Nuevo(http.StatusBadRequest, "Eso no es un artista de Plex")
	}

	for _, guid := range artista.Guid {
		if strings.HasPrefix(guid.ID, "mbid://") {
			if mbid := strings.TrimPrefix(guid.ID, "mbid://"); esMBID(mbid) {
				return ResultadoPlex{
					MBID:       mbid,
					Nombre:     artista.Title,
					Candidatos: []ArtistaMB{},
				}, nil
			}
		}
	}

	candidatos, err := r.cliente.BuscarArtistas(ctx, artista.Title)
	if err != nil {
		return ResultadoPlex{}, traducir(err)
	}
	fuertes := make([]ArtistaMB, 0)
	for _, candidato := range candidatos {
		if candidato.Puntos == puntosCandidatoFuerte && plegar(candidato.Nombre) == plegar(artista.Title) {
			fuertes = append(fuertes, candidato)
		}
	}
	switch {
	case len(fuertes) == 1:
		return ResultadoPlex{MBID: fuertes[0].MBID, Nombre: artista.Title, Candidatos: []ArtistaMB{}}, nil
	case len(fuertes) > 1:
		return ResultadoPlex{Nombre: artista.Title, Candidatos: fuertes}, nil
	default:
		tope := maxCandidatosPlex
		if len(candidatos) < tope {
			tope = len(candidatos)
		}
		return ResultadoPlex{Nombre: artista.Title, Candidatos: candidatos[:tope]}, nil
	}
}

// plegar deja un nombre comparable: minúsculas, sin acentos y sin espacios de
// sobra, para casar el nombre de Plex con el de MusicBrainz.
func plegar(texto string) string {
	return strings.TrimSpace(strings.Map(sinAcento, strings.ToLower(strings.TrimSpace(texto))))
}

// sinAcento quita el acento de las letras latinas que se usan en los nombres de
// artistas.
func sinAcento(r rune) rune {
	if base, hay := baseAcentos[r]; hay {
		return base
	}
	return r
}

// baseAcentos relaciona cada letra acentuada con su letra base.
var baseAcentos = map[rune]rune{
	'á': 'a', 'à': 'a', 'ä': 'a', 'â': 'a', 'ã': 'a', 'å': 'a', 'ā': 'a', 'ă': 'a', 'ą': 'a',
	'é': 'e', 'è': 'e', 'ë': 'e', 'ê': 'e', 'ē': 'e', 'ĕ': 'e', 'ė': 'e', 'ę': 'e', 'ě': 'e',
	'í': 'i', 'ì': 'i', 'ï': 'i', 'î': 'i', 'ī': 'i', 'ĭ': 'i', 'į': 'i', 'ı': 'i',
	'ó': 'o', 'ò': 'o', 'ö': 'o', 'ô': 'o', 'õ': 'o', 'ø': 'o', 'ō': 'o', 'ŏ': 'o', 'ő': 'o',
	'ú': 'u', 'ù': 'u', 'ü': 'u', 'û': 'u', 'ū': 'u', 'ŭ': 'u', 'ů': 'u', 'ű': 'u', 'ų': 'u',
	'ñ': 'n', 'ń': 'n', 'ņ': 'n', 'ň': 'n',
	'ç': 'c', 'ć': 'c', 'ĉ': 'c', 'ċ': 'c', 'č': 'c',
	'ý': 'y', 'ÿ': 'y', 'ŷ': 'y',
	'ß': 's', 'ś': 's', 'ŝ': 's', 'ş': 's', 'š': 's',
	'ź': 'z', 'ż': 'z', 'ž': 'z',
	'ł': 'l', 'ĺ': 'l', 'ľ': 'l', 'ļ': 'l',
	'ğ': 'g', 'ĝ': 'g', 'ġ': 'g', 'ģ': 'g',
	'đ': 'd', 'ď': 'd',
	'ŕ': 'r', 'ř': 'r', 'ŗ': 'r',
	'ť': 't', 'ţ': 't',
}
