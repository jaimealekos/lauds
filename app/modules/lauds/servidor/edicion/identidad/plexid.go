// Peticiones a Plex que no están en `plexed`: playlists de audio completas,
// colecciones de una sección y de un disco, y las escrituras para reasignar
// (añadir/mover/quitar de playlist y añadir a colección).
package identidad

import (
	"context"
	"fmt"
	"net/url"
	"strconv"

	"lauds/modules/lauds/servidor/edicion/plexed"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/js"
	"lauds/modules/lauds/servidor/modelo"
	"lauds/modules/lauds/servidor/plex"
)

// prefijoURI es la parte de la uri server://… de un elemento de Plex.
const prefijoURI = "/com.plexapp.plugins.library/library/metadata/"

// coleccion es una colección de la sección: clave y título.
type coleccion struct {
	Clave  int64
	Titulo string
}

// coleccionesSeccion es GET /library/sections/<id>/collections.
func (i *Identidad) coleccionesSeccion(ctx context.Context, srv plex.Servidor, seccion int64) ([]coleccion, error) {
	ruta := "/library/sections/" + strconv.FormatInt(seccion, 10) + "/collections"
	var respuesta modelo.Respuesta
	if err := i.Plex.Cliente.JSON(ctx, srv.BaseURI, ruta, i.opciones(srv), &respuesta); err != nil {
		return nil, err
	}
	cols := make([]coleccion, 0, len(respuesta.MediaContainer.Metadata))
	for _, md := range respuesta.MediaContainer.Metadata {
		cols = append(cols, coleccion{Clave: md.RatingKey.Entero(), Titulo: string(md.Title)})
	}
	return cols, nil
}

// respuestaColeccionesDisco es GET /library/metadata/<disco>: solo la lista
// Collection[].tag de su único Metadata.
type respuestaColeccionesDisco struct {
	MediaContainer struct {
		Metadata []struct {
			Collection []struct {
				Tag string `json:"tag"`
			} `json:"Collection"`
		} `json:"Metadata"`
	} `json:"MediaContainer"`
}

// coleccionesDeDisco son los títulos de las colecciones que contienen el disco.
func (i *Identidad) coleccionesDeDisco(ctx context.Context, srv plex.Servidor, disco int64) ([]string, error) {
	ruta := "/library/metadata/" + strconv.FormatInt(disco, 10)
	var respuesta respuestaColeccionesDisco
	if err := i.Plex.Cliente.JSON(ctx, srv.BaseURI, ruta, i.opciones(srv), &respuesta); err != nil {
		return nil, err
	}
	if len(respuesta.MediaContainer.Metadata) == 0 {
		return []string{}, nil
	}
	titulos := make([]string, 0)
	for _, c := range respuesta.MediaContainer.Metadata[0].Collection {
		titulos = append(titulos, c.Tag)
	}
	return titulos, nil
}

// playlistsAudio es GET /playlists?playlistType=audio, sin las inteligentes.
func (i *Identidad) playlistsAudio(ctx context.Context, srv plex.Servidor) ([]modelo.Playlist, error) {
	var respuesta modelo.Respuesta
	if err := i.Plex.Cliente.JSON(ctx, srv.BaseURI, "/playlists?playlistType=audio",
		i.opciones(srv), &respuesta); err != nil {
		return nil, err
	}
	salida := make([]modelo.Playlist, 0, len(respuesta.MediaContainer.Metadata))
	for _, md := range respuesta.MediaContainer.Metadata {
		pl := modelo.PlaylistDe(md)
		if pl.Inteligente {
			continue
		}
		salida = append(salida, pl)
	}
	return salida, nil
}

// itemsPlaylist es GET /playlists/<k>/items, reducido a clave + playlistItemID.
func (i *Identidad) itemsPlaylist(ctx context.Context, srv plex.Servidor, playlist int64) ([]ElementoLista, error) {
	ruta := "/playlists/" + strconv.FormatInt(playlist, 10) + "/items"
	var respuesta modelo.Respuesta
	if err := i.Plex.Cliente.JSON(ctx, srv.BaseURI, ruta, i.opciones(srv), &respuesta); err != nil {
		return nil, err
	}
	items := make([]ElementoLista, 0, len(respuesta.MediaContainer.Metadata))
	for _, md := range respuesta.MediaContainer.Metadata {
		items = append(items, ElementoLista{
			ClavePista: md.RatingKey.Entero(),
			IDElemento: md.PlaylistItemID.Entero(),
		})
	}
	return items, nil
}

// discosRecientes es la consulta de discos añadidos desde `desde` (unix s).
func (i *Identidad) discosRecientes(ctx context.Context, srv plex.Servidor, seccion, desde int64) ([]int64, error) {
	return i.discosPorTiempo(ctx, srv, seccion, "addedAt", desde)
}

// discosActualizados es la consulta de discos cambiados desde `desde` (unix s):
// Plex recrea un disco conservando el `addedAt` original pero con un
// `updatedAt` nuevo, así que el `addedAt` solo no basta para casarlo.
func (i *Identidad) discosActualizados(ctx context.Context, srv plex.Servidor, seccion, desde int64) ([]int64, error) {
	return i.discosPorTiempo(ctx, srv, seccion, "updatedAt", desde)
}

// discosPorTiempo pide a Plex los discos de la sección con el campo de tiempo
// (`addedAt` o `updatedAt`) a partir de `desde`.
func (i *Identidad) discosPorTiempo(ctx context.Context, srv plex.Servidor, seccion int64, campo string, desde int64) ([]int64, error) {
	valores := url.Values{}
	valores.Set("type", "9")
	valores.Set("sort", campo+":desc")
	valores.Set(campo+">>", strconv.FormatInt(desde, 10))
	valores.Set("X-Plex-Container-Size", strconv.Itoa(topeDiscosRecientes))
	ruta := "/library/sections/" + strconv.FormatInt(seccion, 10) + "/all?" + valores.Encode()

	var respuesta modelo.Respuesta
	if err := i.Plex.Cliente.JSON(ctx, srv.BaseURI, ruta, i.opciones(srv), &respuesta); err != nil {
		return nil, err
	}
	claves := make([]int64, 0, len(respuesta.MediaContainer.Metadata))
	for _, md := range respuesta.MediaContainer.Metadata {
		claves = append(claves, md.RatingKey.Entero())
	}
	return claves, nil
}

// agregarAPlaylist añade una pista al final de la playlist. El playlistItemID con
// el que queda hay que leerlo después (idNuevoDe).
func (i *Identidad) agregarAPlaylist(ctx context.Context, srv plex.Servidor, playlist, pista int64) error {
	uri := "server://" + srv.MachineID + prefijoURI + strconv.FormatInt(pista, 10)
	ruta := "/playlists/" + strconv.FormatInt(playlist, 10) + "/items?uri=" + js.CodificarComponente(uri)
	return i.mandar(ctx, srv, ruta, "PUT")
}

// moverEnPlaylist coloca el elemento después de `anterior`; 0 lo pone primero.
func (i *Identidad) moverEnPlaylist(ctx context.Context, srv plex.Servidor, playlist, item, anterior int64) error {
	ruta := "/playlists/" + strconv.FormatInt(playlist, 10) + "/items/" +
		strconv.FormatInt(item, 10) + "/move"
	if anterior != 0 {
		ruta += "?after=" + strconv.FormatInt(anterior, 10)
	}
	return i.mandar(ctx, srv, ruta, "PUT")
}

// quitarDePlaylist borra un elemento de la playlist.
func (i *Identidad) quitarDePlaylist(ctx context.Context, srv plex.Servidor, playlist, item int64) error {
	ruta := "/playlists/" + strconv.FormatInt(playlist, 10) + "/items/" + strconv.FormatInt(item, 10)
	return i.mandar(ctx, srv, ruta, "DELETE")
}

// agregarAColeccion mete un disco en una colección.
func (i *Identidad) agregarAColeccion(ctx context.Context, srv plex.Servidor, coleccion, disco int64) error {
	uri := "server://" + srv.MachineID + prefijoURI + strconv.FormatInt(disco, 10)
	ruta := "/library/collections/" + strconv.FormatInt(coleccion, 10) + "/items?uri=" +
		js.CodificarComponente(uri)
	return i.mandar(ctx, srv, ruta, "PUT")
}

// mandar hace una petición de escritura y convierte un estado fuera de 2xx en
// un *fallo.Error.
func (i *Identidad) mandar(ctx context.Context, srv plex.Servidor, ruta, metodo string) error {
	o := i.opciones(srv)
	o.Metodo = metodo
	respuesta, err := i.Plex.Cliente.Pedir(ctx, srv.BaseURI, ruta, o)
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

// opciones son las de una petición de lectura a Plex.
func (i *Identidad) opciones(srv plex.Servidor) plex.Opciones {
	return plex.Opciones{Token: srv.Token, Plazo: plexed.PlazoPeticion}
}

// clavesDeTitulos traduce los títulos del disco a claves de la sección, por
// título exacto.
func clavesDeTitulos(cols []coleccion, titulos []string) []int64 {
	claves := make([]int64, 0, len(titulos))
	for _, titulo := range titulos {
		for _, c := range cols {
			if c.Titulo == titulo {
				claves = append(claves, c.Clave)
				break
			}
		}
	}
	return claves
}
