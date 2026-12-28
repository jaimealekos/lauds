// El artista padre de un disco en Plex: sus discos, buscarlo por título,
// fusionarlo con otro y renombrarlo.
//
// Plex no deja cambiar el artista de un disco ya importado (rechaza con 400 el
// cambio de parentTitle), así que el editor mueve el disco cambiando el
// artista entero: fusionándolo con el que ya existe o renombrándolo.
package plexed

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/js"
	"lauds/modules/lauds/servidor/plex"
)

// tipoArtista es el type de Plex para artistas en /library/sections/<s>/all.
const tipoArtista = "8"

// Artista es un artista de una sección de música de Plex.
type Artista struct {
	Clave  int64
	Titulo string
}

// DiscosDeArtista devuelve los discos que cuelgan del artista.
func (p *Plex) DiscosDeArtista(ctx context.Context, srv plex.Servidor, artista int64) ([]Disco, error) {
	var respuesta respuestaPlex
	err := p.Cliente.JSON(ctx, srv.BaseURI,
		"/library/metadata/"+js.CodificarComponente(strconv.FormatInt(artista, 10))+"/children",
		p.opciones(srv), &respuesta)
	if err != nil {
		return nil, errorElemento(err)
	}
	discos := make([]Disco, 0, len(respuesta.MediaContainer.Metadata))
	for _, e := range respuesta.MediaContainer.Metadata {
		discos = append(discos, discoDe(e))
	}
	return discos, nil
}

// BuscarArtista busca en la sección un artista con ese título exacto, sin
// distinguir mayúsculas. El filtro de Plex puede devolver de más: la
// comparación final es de aquí.
func (p *Plex) BuscarArtista(ctx context.Context, srv plex.Servidor, seccion int64, titulo string) (Artista, bool, error) {
	valores := url.Values{}
	valores.Set("type", tipoArtista)
	valores.Set("title", titulo)
	var respuesta respuestaPlex
	err := p.Cliente.JSON(ctx, srv.BaseURI, rutaSeccionTodo(seccion)+"?"+valores.Encode(),
		p.opciones(srv), &respuesta)
	if err != nil {
		return Artista{}, false, err
	}
	for _, e := range respuesta.MediaContainer.Metadata {
		if strings.EqualFold(string(e.Title), titulo) {
			return Artista{Clave: e.RatingKey.Entero(), Titulo: string(e.Title)}, true, nil
		}
	}
	return Artista{}, false, nil
}

// FusionarArtistas funde el artista origen en destino: sus discos pasan a
// destino y origen desaparece.
func (p *Plex) FusionarArtistas(ctx context.Context, srv plex.Servidor, destino, origen int64) error {
	valores := url.Values{}
	valores.Set("ids", strconv.FormatInt(origen, 10))
	ruta := "/library/metadata/" + js.CodificarComponente(strconv.FormatInt(destino, 10)) + "/merge?" + valores.Encode()
	return p.ponerEnPlex(ctx, srv, ruta)
}

// RenombrarArtista pone el título del artista (bloqueado) y deja que Plex
// recalcule su orden.
func (p *Plex) RenombrarArtista(ctx context.Context, srv plex.Servidor, seccion, artista int64, titulo string) error {
	valores := url.Values{}
	valores.Set("type", tipoArtista)
	valores.Set("id", strconv.FormatInt(artista, 10))
	valores.Set("title.value", titulo)
	valores.Set("title.locked", "1")
	valores.Set("titleSort.value", titulo)
	valores.Set("titleSort.locked", "0")
	return p.ponerEnPlex(ctx, srv, rutaSeccionTodo(seccion)+"?"+valores.Encode())
}

// rutaSeccionTodo es /library/sections/<s>/all.
func rutaSeccionTodo(seccion int64) string {
	return "/library/sections/" + js.CodificarComponente(strconv.FormatInt(seccion, 10)) + "/all"
}

// ponerEnPlex hace un PUT sin cuerpo y exige un 2xx.
func (p *Plex) ponerEnPlex(ctx context.Context, srv plex.Servidor, ruta string) error {
	respuesta, err := p.Cliente.Pedir(ctx, srv.BaseURI, ruta,
		plex.Opciones{Token: srv.Token, Metodo: "PUT", Plazo: PlazoPeticion})
	if err != nil {
		return err
	}
	estado := respuesta.StatusCode
	respuesta.Body.Close()
	if estado < 200 || estado > 299 {
		return fallo.Nuevo(estado, fmt.Sprintf(
			"Plex rechazó el cambio (%d): revisa que el artista exista y que el token tenga permiso de escritura", estado))
	}
	return nil
}
