// Leer discos y pistas de Plex, fijar o desbloquear campos y valorar.
//
// Cubre lo que el editor y la identidad piden a Plex: los metadatos de un
// álbum, sus pistas con el fichero del disco, el PUT de campos con bloqueo
// (misma forma que `biblioteca.editarMeta`) y el rating.
package plexed

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/js"
	"lauds/modules/lauds/servidor/modelo"
	"lauds/modules/lauds/servidor/plex"
)

// topeDiscosTitulo acota la búsqueda de álbumes por título.
const topeDiscosTitulo = 50

// camposValidos son los campos que FijarCampos admite. `summary` solo lo admite
// FijarResumen.
var camposValidos = map[string]bool{
	"title": true, "year": true, "originalTitle": true,
	"index": true, "parentIndex": true, "genre": true,
}

// Disco es un álbum de Plex con lo que necesita el editor.
type Disco struct {
	Clave        int64
	Seccion      int64 // librarySectionID
	Titulo       string
	Artista      string // parentTitle
	ClaveArtista int64  // parentRatingKey
	Anio         int
	Generos      []string // Genre[].tag; nunca nil
	Estrellas    float64  // userRating 0–10; 0 = sin
	Resumen      string   // summary
	Bloqueados   []string // Field[] con locked=true: "title", "genre"…
}

// Pista es una pista de un disco de Plex.
type Pista struct {
	Clave         int64
	Titulo        string
	Artista       string // originalTitle si lo hay; si no, grandparentTitle
	ArtistaPropio bool   // true si viene de originalTitle
	Disco         int    // parentIndex (1 si falta)
	Numero        int    // index
	Fichero       string // Media[0].Part[0].file
	Estrellas     float64
	Resumen       string
	Guid          string // guid de Plex (plex://track/…, local://…)
}

// generoPlex es Genre[] de un elemento.
type generoPlex struct {
	Tag modelo.Texto `json:"tag"`
}

// partePlex es Media[].Part: el fichero de audio.
type partePlex struct {
	File modelo.Texto `json:"file"`
}

// medioPlex es Media[] de una pista.
type medioPlex struct {
	Part []partePlex `json:"Part"`
}

// campoPlex es Field[]: un campo editable y si está bloqueado.
type campoPlex struct {
	Name   modelo.Texto    `json:"name"`
	Locked json.RawMessage `json:"locked"`
}

// elementoPlex es un Metadata de Plex, con los campos que usan el editor y el
// refresco. No se amplía modelo.Metadatos: faltan librarySectionID, guid y
// Field.
type elementoPlex struct {
	RatingKey        modelo.Numero `json:"ratingKey"`
	LibrarySectionID modelo.Numero `json:"librarySectionID"`
	Title            modelo.Texto  `json:"title"`
	ParentTitle      modelo.Texto  `json:"parentTitle"`
	GrandparentTitle modelo.Texto  `json:"grandparentTitle"`
	OriginalTitle    modelo.Texto  `json:"originalTitle"`
	ParentRatingKey  modelo.Numero `json:"parentRatingKey"`
	Year             modelo.Numero `json:"year"`
	Index            modelo.Numero `json:"index"`
	ParentIndex      modelo.Numero `json:"parentIndex"`
	UserRating       modelo.Numero `json:"userRating"`
	Summary          modelo.Texto  `json:"summary"`
	Guid             modelo.Texto  `json:"guid"`
	UpdatedAt        modelo.Numero `json:"updatedAt"`
	Genre            []generoPlex  `json:"Genre"`
	Media            []medioPlex   `json:"Media"`
	Field            []campoPlex   `json:"Field"`
}

// respuestaPlex es un MediaContainer genérico con Metadata.
type respuestaPlex struct {
	MediaContainer struct {
		Metadata []elementoPlex `json:"Metadata"`
	} `json:"MediaContainer"`
}

// Disco lee el álbum de Plex. Un elemento que no existe (404 o Metadata vacío)
// es el 404 «Ese elemento no existe en Plex».
func (p *Plex) Disco(ctx context.Context, srv plex.Servidor, clave int64) (Disco, error) {
	var respuesta respuestaPlex
	err := p.Cliente.JSON(ctx, srv.BaseURI,
		"/library/metadata/"+js.CodificarComponente(strconv.FormatInt(clave, 10)),
		p.opciones(srv), &respuesta)
	if err != nil {
		return Disco{}, errorElemento(err)
	}
	if len(respuesta.MediaContainer.Metadata) == 0 {
		return Disco{}, fallo.Nuevo(404, "Ese elemento no existe en Plex")
	}

	return discoDe(respuesta.MediaContainer.Metadata[0]), nil
}

// discoDe pasa un Metadata de álbum de Plex a Disco.
func discoDe(e elementoPlex) Disco {
	disco := Disco{
		Clave:        e.RatingKey.Entero(),
		Seccion:      e.LibrarySectionID.Entero(),
		Titulo:       string(e.Title),
		Artista:      string(e.ParentTitle),
		ClaveArtista: e.ParentRatingKey.Entero(),
		Anio:         int(e.Year.Entero()),
		Estrellas:    e.UserRating.Valor(),
		Resumen:      string(e.Summary),
		Generos:      make([]string, 0, len(e.Genre)),
	}
	for _, g := range e.Genre {
		disco.Generos = append(disco.Generos, string(g.Tag))
	}
	for _, c := range e.Field {
		if verdadero(c.Locked) {
			disco.Bloqueados = append(disco.Bloqueados, string(c.Name))
		}
	}
	return disco
}

// PistasDeDisco es /library/metadata/<clave>/children, ordenadas por disco,
// número y fichero.
func (p *Plex) PistasDeDisco(ctx context.Context, srv plex.Servidor, clave int64) ([]Pista, error) {
	var respuesta respuestaPlex
	err := p.Cliente.JSON(ctx, srv.BaseURI,
		"/library/metadata/"+js.CodificarComponente(strconv.FormatInt(clave, 10))+"/children",
		p.opciones(srv), &respuesta)
	if err != nil {
		return nil, errorElemento(err)
	}

	pistas := make([]Pista, 0, len(respuesta.MediaContainer.Metadata))
	for _, e := range respuesta.MediaContainer.Metadata {
		pista := Pista{
			Clave:     e.RatingKey.Entero(),
			Titulo:    string(e.Title),
			Numero:    int(e.Index.Entero()),
			Estrellas: e.UserRating.Valor(),
			Resumen:   string(e.Summary),
			Guid:      string(e.Guid),
		}
		if e.OriginalTitle != "" {
			pista.Artista = string(e.OriginalTitle)
			pista.ArtistaPropio = true
		} else {
			pista.Artista = string(e.GrandparentTitle)
		}
		pista.Disco = 1
		if e.ParentIndex.Presente() && e.ParentIndex.Entero() > 0 {
			pista.Disco = int(e.ParentIndex.Entero())
		}
		if len(e.Media) > 0 && len(e.Media[0].Part) > 0 {
			pista.Fichero = p.Traductor.Actual().LocalOIgual(string(e.Media[0].Part[0].File))
		}
		pistas = append(pistas, pista)
	}

	sort.SliceStable(pistas, func(i, j int) bool {
		a, b := pistas[i], pistas[j]
		if a.Disco != b.Disco {
			return a.Disco < b.Disco
		}
		if a.Numero != b.Numero {
			return a.Numero < b.Numero
		}
		return a.Fichero < b.Fichero
	})
	return pistas, nil
}

// FijarCampos hace un PUT /library/metadata/<clave> con, por campo,
// `<campo>.value=<valor>` y `<campo>.locked=1|0`. Un campo que no está en
// camposValidos es un error de programación (500). Un mapa vacío no hace
// petición.
func (p *Plex) FijarCampos(ctx context.Context, srv plex.Servidor, clave int64, campos map[string]string, bloquear bool) error {
	return p.fijarCampos(ctx, srv, clave, campos, bloquear, false)
}

// FijarResumen escribe summary (bloqueado). La usa identidad.
func (p *Plex) FijarResumen(ctx context.Context, srv plex.Servidor, clave int64, resumen string) error {
	return p.fijarCampos(ctx, srv, clave, map[string]string{"summary": resumen}, true, true)
}

// fijarCampos es FijarCampos con la opción de admitir summary.
func (p *Plex) fijarCampos(ctx context.Context, srv plex.Servidor, clave int64, campos map[string]string, bloquear, admitirResumen bool) error {
	valores := url.Values{}
	for campo, valor := range campos {
		if campo != "summary" && !camposValidos[campo] {
			return fallo.Nuevo(500, fmt.Sprintf("Campo de Plex no admitido: %s", campo))
		}
		if campo == "summary" && !admitirResumen {
			return fallo.Nuevo(500, "Campo de Plex no admitido: summary")
		}
		if campo == "genre" {
			// Para quitar los géneros que había hay que leerlos antes.
			disco, err := p.Disco(ctx, srv, clave)
			if err != nil {
				return err
			}
			if len(disco.Generos) > 0 {
				valores.Set("genre[].tag.tag-", strings.Join(disco.Generos, ","))
			}
			valores.Set("genre[0].tag.tag", valor)
			valores.Set("genre.locked", bloqueo(bloquear))
			continue
		}
		valores.Set(campo+".value", valor)
		valores.Set(campo+".locked", bloqueo(bloquear))
	}
	if len(valores) == 0 {
		return nil
	}

	ruta := "/library/metadata/" + js.CodificarComponente(strconv.FormatInt(clave, 10)) + "?" + valores.Encode()
	respuesta, err := p.Cliente.Pedir(ctx, srv.BaseURI, ruta,
		plex.Opciones{Token: srv.Token, Metodo: "PUT", Plazo: PlazoPeticion})
	if err != nil {
		return err
	}
	estado := respuesta.StatusCode
	respuesta.Body.Close()
	if estado < 200 || estado > 299 {
		return fallo.Nuevo(estado, fmt.Sprintf("Plex rechazó el cambio (%d)", estado))
	}
	return nil
}

// Desbloquear hace un PUT con `<campo>.locked=0` por campo. Una lista vacía no
// hace petición.
func (p *Plex) Desbloquear(ctx context.Context, srv plex.Servidor, clave int64, campos []string) error {
	if len(campos) == 0 {
		return nil
	}
	valores := url.Values{}
	for _, campo := range campos {
		if !camposValidos[campo] {
			return fallo.Nuevo(500, fmt.Sprintf("Campo de Plex no admitido: %s", campo))
		}
		valores.Set(campo+".locked", "0")
	}
	ruta := "/library/metadata/" + js.CodificarComponente(strconv.FormatInt(clave, 10)) + "?" + valores.Encode()
	respuesta, err := p.Cliente.Pedir(ctx, srv.BaseURI, ruta,
		plex.Opciones{Token: srv.Token, Metodo: "PUT", Plazo: PlazoPeticion})
	if err != nil {
		return err
	}
	estado := respuesta.StatusCode
	respuesta.Body.Close()
	if estado < 200 || estado > 299 {
		return fallo.Nuevo(estado, fmt.Sprintf("Plex rechazó el cambio (%d)", estado))
	}
	return nil
}

// Valorar pone las estrellas (0–10; 0 = quitar → rating=-1).
func (p *Plex) Valorar(ctx context.Context, srv plex.Servidor, clave int64, estrellas float64) error {
	if math.IsNaN(estrellas) || estrellas < 0 || estrellas > 10 {
		return fallo.Nuevo(500, "La valoración debe estar entre 0 y 10")
	}
	nota := "-1"
	if estrellas != 0 {
		nota = strconv.FormatFloat(estrellas, 'f', -1, 64)
	}
	valores := url.Values{}
	valores.Set("key", strconv.FormatInt(clave, 10))
	valores.Set("identifier", "com.plexapp.plugins.library")
	valores.Set("rating", nota)
	respuesta, err := p.Cliente.Pedir(ctx, srv.BaseURI, "/:/rate?"+valores.Encode(),
		plex.Opciones{Token: srv.Token, Metodo: "PUT", Plazo: PlazoPeticion})
	if err != nil {
		return err
	}
	estado := respuesta.StatusCode
	respuesta.Body.Close()
	if estado < 200 || estado > 299 {
		return fallo.Nuevo(estado, fmt.Sprintf("Plex rechazó el cambio (%d)", estado))
	}
	return nil
}

// errorElemento convierte el 404 de Plex en el 404 del contrato.
func errorElemento(err error) error {
	var falloPlex *fallo.Error
	if errors.As(err, &falloPlex) && falloPlex.Estado == 404 {
		return fallo.Nuevo(404, "Ese elemento no existe en Plex")
	}
	return err
}

// bloqueo es el valor de `.locked` para el booleano de bloquear.
func bloqueo(bloquear bool) string {
	if bloquear {
		return "1"
	}
	return "0"
}

// DiscoPorCarpeta busca en Plex el álbum cuya carpeta es `carpeta`. Es el
// último recurso del casado cuando Plex dio a un disco clave nueva sin tocar
// `addedAt` ni `updatedAt`: se prueban los títulos deducidos del nombre de la
// carpeta y se comprueba la ruta de las pistas del álbum candidato. Devuelve
// false sin error si no lo encuentra.
func (p *Plex) DiscoPorCarpeta(ctx context.Context, srv plex.Servidor, seccion int64, carpeta string) (int64, bool, error) {
	objetivo := filepath.Clean(carpeta)
	for _, titulo := range titulosDeCarpeta(filepath.Base(objetivo)) {
		claves, err := p.discosPorTitulo(ctx, srv, seccion, titulo)
		if err != nil {
			return 0, false, err
		}
		for _, clave := range claves {
			pistas, err := p.PistasDeDisco(ctx, srv, clave)
			if err != nil {
				return 0, false, err
			}
			for _, pi := range pistas {
				if pi.Fichero != "" && dentroDeRuta(objetivo, filepath.Dir(pi.Fichero)) {
					return clave, true, nil
				}
			}
		}
	}
	return 0, false, nil
}

// discosPorTitulo devuelve las claves de los álbumes de la sección cuyo título
// contiene `titulo` (la búsqueda por título de `/all`).
func (p *Plex) discosPorTitulo(ctx context.Context, srv plex.Servidor, seccion int64, titulo string) ([]int64, error) {
	valores := url.Values{}
	valores.Set("type", "9")
	valores.Set("title", titulo)
	valores.Set("X-Plex-Container-Size", strconv.Itoa(topeDiscosTitulo))
	ruta := "/library/sections/" + strconv.FormatInt(seccion, 10) + "/all?" + valores.Encode()

	var respuesta respuestaPlex
	if err := p.Cliente.JSON(ctx, srv.BaseURI, ruta, p.opciones(srv), &respuesta); err != nil {
		return nil, err
	}
	claves := make([]int64, 0, len(respuesta.MediaContainer.Metadata))
	for _, md := range respuesta.MediaContainer.Metadata {
		claves = append(claves, md.RatingKey.Entero())
	}
	return claves, nil
}

// titulosDeCarpeta saca los títulos probables de un álbum a partir del nombre
// de su carpeta, que sigue el patrón de la biblioteca («Artista - Año -
// Título [FLAC]»). El sufijo de formato y el año se quitan; el título suele ser
// lo que va tras el último « - ». Devuelve candidatos sin repetir, y vacío si
// no hay ninguno (pura).
func titulosDeCarpeta(nombre string) []string {
	sinSufijo := nombre
	if i := strings.LastIndex(nombre, " ["); i > 0 && strings.HasSuffix(nombre, "]") {
		sinSufijo = nombre[:i]
	}
	candidatos := []string{nombre, sinSufijo}
	if i := strings.LastIndex(sinSufijo, " - "); i >= 0 {
		candidatos = append(candidatos, sinSufijo[i+3:])
	}
	vistos := map[string]bool{}
	salida := make([]string, 0, len(candidatos))
	for _, c := range candidatos {
		c = strings.TrimSpace(c)
		if c == "" || vistos[c] {
			continue
		}
		vistos[c] = true
		salida = append(salida, c)
	}
	return salida
}
