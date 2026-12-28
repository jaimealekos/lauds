// Rutas de las colecciones de álbumes de Plex.
//
// Porta de server/server.js sectionParam, forzarOrdenManual y las nueve rutas
// de /api/collections (server.js 1198-1345), con los mismos mensajes, códigos
// de estado y peticiones a Plex que el servidor Node. La reducción de cada
// colección y de cada álbum la pone el paquete modelo (slimCollection y
// slimAlbum).
package colecciones

import (
	"context"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/js"
	"lauds/modules/lauds/servidor/modelo"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/sesiones"
	"lauds/modules/lauds/servidor/web"
)

const (
	// plazoElementos es el timeoutMs de /library/collections/:key/children.
	plazoElementos = 60 * time.Second
	// plazoOrdenManual es el timeoutMs de forzarOrdenManual.
	plazoOrdenManual = 8 * time.Second
	// tipoColeccion es el type de Plex con el que se crea una colección.
	tipoColeccion = "9"
	// coleccionNormal es el smart de Plex de una colección que no es inteligente.
	coleccionNormal = "0"
	// tipoEdicionColeccion es el type de /library/sections/:s/all con el que se
	// cambia el título o la descripción de una colección.
	tipoEdicionColeccion = "18"
	// campoBloqueado es el valor de title.locked y summary.locked: el agente de
	// Plex no vuelve a tocar el campo.
	campoBloqueado = "1"
	// ordenPersonalizado es el collectionSort de Plex del orden a mano.
	ordenPersonalizado = "2"
	// subtipoAlbum es el subtipo de las colecciones de álbumes.
	subtipoAlbum = "album"
	// tipoImagenPorDefecto es el Content-Type de una carátula que llega sin él.
	tipoImagenPorDefecto = "image/jpeg"
)

// Rutas atiende las rutas de las colecciones de álbumes (server.js 1198-1345).
// Los dos campos son obligatorios.
type Rutas struct {
	Plex     *plex.Cliente     // los servidores Plex
	Sesiones *sesiones.Almacen // sesiones del navegador (cookie gbsid)
}

// cuerpoCrear es el cuerpo de POST /api/collections.
type cuerpoCrear struct {
	Title   string   `json:"title"`
	Section int64    `json:"section"`
	Keys    []*int64 `json:"keys"` // un null de la lista queda nil
}

// cuerpoCambiar es el cuerpo de PUT /api/collections/:key. Title y Summary son
// nil si faltan o valen null.
type cuerpoCambiar struct {
	Title   *string `json:"title"`
	Summary *string `json:"summary"`
	Section int64   `json:"section"`
}

// cuerpoAnadir es el cuerpo de PUT /api/collections/:key/items.
type cuerpoAnadir struct {
	Keys []*int64 `json:"keys"`
}

// cuerpoMover es el cuerpo de PUT /api/collections/:key/items/:itemId/move.
type cuerpoMover struct {
	After int64 `json:"after"`
}

// respuestaListar es la respuesta de GET /api/collections.
type respuestaListar struct {
	Collections []modelo.Coleccion `json:"collections"`
}

// elemento es un álbum de GET /api/collections/:key/items: slimAlbum más ii,
// que en una colección es la propia clave del álbum.
type elemento struct {
	modelo.Album
	ClaveElemento int64 `json:"ii"`
}

// respuestaElementos es la respuesta de GET /api/collections/:key/items.
type respuestaElementos struct {
	Items []elemento `json:"items"`
}

// respuestaCrear es la respuesta de POST /api/collections; Collection es nil
// (sale null) si Plex no devuelve la colección creada.
type respuestaCrear struct {
	Collection *modelo.Coleccion `json:"collection"`
}

// respuestaOK es la respuesta {"ok":true} de las demás escrituras.
type respuestaOK struct {
	OK bool `json:"ok"`
}

// respuestaAnadir es la respuesta de PUT /api/collections/:key/items.
type respuestaAnadir struct {
	OK    bool `json:"ok"`
	Added int  `json:"added"`
}

// Registrar añade las nueve rutas al enrutador, en el orden de server.js.
func (c *Rutas) Registrar(e *web.Enrutador) {
	e.Registrar("GET", "/api/collections", c.listar)
	e.Registrar("GET", "/api/collections/:key/items", c.elementos)
	e.Registrar("POST", "/api/collections", c.crear)
	e.Registrar("PUT", "/api/collections/:key", c.cambiar)
	e.Registrar("DELETE", "/api/collections/:key", c.borrar)
	e.Registrar("PUT", "/api/collections/:key/items", c.anadir)
	e.Registrar("DELETE", "/api/collections/:key/items/:itemId", c.quitar)
	e.Registrar("PUT", "/api/collections/:key/items/:itemId/move", c.mover)
	e.Registrar("POST", "/api/collections/:key/poster", c.caratula)
}

// mandar es plexFetch seguido de «if (!r.ok) throw new HttpError(r.status,
// mensaje)»: pide ruta a Plex con el token del servidor, cierra el cuerpo de la
// respuesta sin leerlo y convierte un estado fuera de 200-299 en un fallo.
func (c *Rutas) mandar(ctx context.Context, servidor plex.Servidor, ruta string, o plex.Opciones, mensaje string) error {
	o.Token = servidor.Token
	respuesta, err := c.Plex.Pedir(ctx, servidor.BaseURI, ruta, o)
	if err != nil {
		return err
	}
	estado := respuesta.StatusCode
	respuesta.Body.Close()
	if estado < 200 || estado > 299 {
		return fallo.Nuevo(estado, mensaje)
	}
	return nil
}

// forzarOrdenManual pasa la colección clave al orden personalizado de Plex. No
// devuelve nada: un fallo solo se registra.
func (c *Rutas) forzarOrdenManual(ctx context.Context, servidor plex.Servidor, clave string) {
	ruta := "/library/metadata/" + js.CodificarComponente(clave) +
		"/prefs?collectionSort=" + ordenPersonalizado
	respuesta, err := c.Plex.Pedir(ctx, servidor.BaseURI, ruta,
		plex.Opciones{Token: servidor.Token, Metodo: "PUT", Plazo: plazoOrdenManual})
	if err == nil {
		respuesta.Body.Close()
		return
	}
	if ctx.Err() != nil {
		return
	}
	log.Printf("[colecciones] no se pudo fijar el orden manual: %v", err)
}

// listar equivale a GET /api/collections (server.js 1220-1231).
func (c *Rutas) listar(w http.ResponseWriter, r *http.Request, _ web.Params) error {
	servidor, err := c.Sesiones.Servidor(r)
	if err != nil {
		return err
	}
	seccion, err := seccionDe(r.URL.RawQuery)
	if err != nil {
		return err
	}

	var respuesta modelo.Respuesta
	err = c.Plex.JSON(r.Context(), servidor.BaseURI,
		"/library/sections/"+seccion+"/collections",
		plex.Opciones{Token: servidor.Token}, &respuesta)
	if err != nil {
		return err
	}

	lista := make([]modelo.Coleccion, 0)
	for _, md := range respuesta.MediaContainer.Metadata {
		coleccion := modelo.ColeccionDe(md)
		if coleccion.Subtipo == "" || coleccion.Subtipo == subtipoAlbum {
			lista = append(lista, coleccion)
		}
	}
	web.EnviarJSON(w, 200, respuestaListar{Collections: lista}, nil)
	return nil
}

// elementos equivale a GET /api/collections/:key/items (server.js 1233-1245).
func (c *Rutas) elementos(w http.ResponseWriter, r *http.Request, p web.Params) error {
	servidor, err := c.Sesiones.Servidor(r)
	if err != nil {
		return err
	}

	var respuesta modelo.Respuesta
	err = c.Plex.JSON(r.Context(), servidor.BaseURI,
		"/library/collections/"+js.CodificarComponente(p["key"])+"/children",
		plex.Opciones{Token: servidor.Token, Plazo: plazoElementos}, &respuesta)
	if err != nil {
		return err
	}

	items := make([]elemento, 0)
	for _, md := range respuesta.MediaContainer.Metadata {
		album := modelo.AlbumDe(md)
		items = append(items, elemento{Album: album, ClaveElemento: album.Clave})
	}
	web.EnviarJSON(w, 200, respuestaElementos{Items: items}, nil)
	return nil
}

// crear equivale a POST /api/collections (server.js 1247-1262).
func (c *Rutas) crear(w http.ResponseWriter, r *http.Request, _ web.Params) error {
	servidor, err := c.Sesiones.Servidor(r)
	if err != nil {
		return err
	}

	var cuerpo cuerpoCrear
	if err := leerObjeto(r, &cuerpo); err != nil {
		return err
	}
	if cuerpo.Title == "" {
		return fallo.Nuevo(400, "Falta el título")
	}
	if cuerpo.Section == 0 {
		return fallo.Nuevo(400, "Falta la sección")
	}
	if len(cuerpo.Keys) == 0 {
		return fallo.Nuevo(400, "Una colección nueva necesita al menos un álbum")
	}

	consulta := url.Values{}
	consulta.Set("type", tipoColeccion)
	consulta.Set("title", cuerpo.Title)
	consulta.Set("smart", coleccionNormal)
	consulta.Set("sectionId", strconv.FormatInt(cuerpo.Section, 10))
	consulta.Set("uri", uriDeAlbumes(servidor.MachineID, cuerpo.Keys))
	ruta := "/library/collections?" + consulta.Encode()

	var respuesta modelo.Respuesta
	err = c.Plex.JSON(r.Context(), servidor.BaseURI, ruta,
		plex.Opciones{Token: servidor.Token, Metodo: "POST"}, &respuesta)
	if err != nil {
		return err
	}

	if len(respuesta.MediaContainer.Metadata) == 0 {
		web.EnviarJSON(w, 200, respuestaCrear{}, nil)
		return nil
	}
	coleccion := modelo.ColeccionDe(respuesta.MediaContainer.Metadata[0])
	c.forzarOrdenManual(r.Context(), servidor, strconv.FormatInt(coleccion.Clave, 10))
	web.EnviarJSON(w, 200, respuestaCrear{Collection: &coleccion}, nil)
	return nil
}

// cambiar equivale a PUT /api/collections/:key (server.js 1264-1277).
func (c *Rutas) cambiar(w http.ResponseWriter, r *http.Request, p web.Params) error {
	servidor, err := c.Sesiones.Servidor(r)
	if err != nil {
		return err
	}

	var cuerpo cuerpoCambiar
	if err := leerObjeto(r, &cuerpo); err != nil {
		return err
	}
	if cuerpo.Section == 0 {
		return fallo.Nuevo(400, "Falta la sección")
	}

	consulta := url.Values{}
	consulta.Set("type", tipoEdicionColeccion)
	consulta.Set("id", p["key"])
	if cuerpo.Title != nil {
		consulta.Set("title.value", *cuerpo.Title)
		consulta.Set("title.locked", campoBloqueado)
	}
	if cuerpo.Summary != nil {
		consulta.Set("summary.value", *cuerpo.Summary)
		consulta.Set("summary.locked", campoBloqueado)
	}
	ruta := "/library/sections/" + strconv.FormatInt(cuerpo.Section, 10) +
		"/all?" + consulta.Encode()

	if err := c.mandar(r.Context(), servidor, ruta,
		plex.Opciones{Metodo: "PUT"}, "Plex rechazó el cambio"); err != nil {
		return err
	}
	web.EnviarJSON(w, 200, respuestaOK{OK: true}, nil)
	return nil
}

// borrar equivale a DELETE /api/collections/:key (server.js 1279-1286). El
// cuerpo de la petición no se lee.
func (c *Rutas) borrar(w http.ResponseWriter, r *http.Request, p web.Params) error {
	servidor, err := c.Sesiones.Servidor(r)
	if err != nil {
		return err
	}
	if err := c.mandar(r.Context(), servidor,
		"/library/collections/"+js.CodificarComponente(p["key"]),
		plex.Opciones{Metodo: "DELETE"}, "No se pudo borrar"); err != nil {
		return err
	}
	web.EnviarJSON(w, 200, respuestaOK{OK: true}, nil)
	return nil
}

// anadir equivale a PUT /api/collections/:key/items (server.js 1288-1301).
func (c *Rutas) anadir(w http.ResponseWriter, r *http.Request, p web.Params) error {
	servidor, err := c.Sesiones.Servidor(r)
	if err != nil {
		return err
	}

	var cuerpo cuerpoAnadir
	if err := leerObjeto(r, &cuerpo); err != nil {
		return err
	}
	if len(cuerpo.Keys) == 0 {
		return fallo.Nuevo(400, "Faltan álbumes")
	}

	uri := uriDeAlbumes(servidor.MachineID, cuerpo.Keys)
	ruta := "/library/collections/" + js.CodificarComponente(p["key"]) +
		"/items?uri=" + js.CodificarComponente(uri)
	if err := c.mandar(r.Context(), servidor, ruta,
		plex.Opciones{Metodo: "PUT"}, "Plex rechazó los álbumes"); err != nil {
		return err
	}
	c.forzarOrdenManual(r.Context(), servidor, p["key"])
	web.EnviarJSON(w, 200, respuestaAnadir{OK: true, Added: len(cuerpo.Keys)}, nil)
	return nil
}

// quitar equivale a DELETE /api/collections/:key/items/:itemId (server.js
// 1303-1310). El cuerpo de la petición no se lee.
func (c *Rutas) quitar(w http.ResponseWriter, r *http.Request, p web.Params) error {
	servidor, err := c.Sesiones.Servidor(r)
	if err != nil {
		return err
	}
	if err := c.mandar(r.Context(), servidor,
		"/library/collections/"+js.CodificarComponente(p["key"])+
			"/children/"+js.CodificarComponente(p["itemId"]),
		plex.Opciones{Metodo: "DELETE"}, "No se pudo quitar el álbum"); err != nil {
		return err
	}
	web.EnviarJSON(w, 200, respuestaOK{OK: true}, nil)
	return nil
}

// mover equivale a PUT /api/collections/:key/items/:itemId/move (server.js
// 1312-1323).
func (c *Rutas) mover(w http.ResponseWriter, r *http.Request, p web.Params) error {
	servidor, err := c.Sesiones.Servidor(r)
	if err != nil {
		return err
	}

	var cuerpo cuerpoMover
	if err := leerObjeto(r, &cuerpo); err != nil {
		return err
	}

	consulta := ""
	if cuerpo.After != 0 {
		consulta = "?after=" + js.CodificarComponente(strconv.FormatInt(cuerpo.After, 10))
	}
	ruta := "/library/collections/" + js.CodificarComponente(p["key"]) +
		"/items/" + js.CodificarComponente(p["itemId"]) + "/move" + consulta
	if err := c.mandar(r.Context(), servidor, ruta,
		plex.Opciones{Metodo: "PUT"}, "No se pudo mover el álbum"); err != nil {
		return err
	}
	web.EnviarJSON(w, 200, respuestaOK{OK: true}, nil)
	return nil
}

// caratula equivale a POST /api/collections/:key/poster (server.js 1325-1345).
func (c *Rutas) caratula(w http.ResponseWriter, r *http.Request, p web.Params) error {
	servidor, err := c.Sesiones.Servidor(r)
	if err != nil {
		return err
	}

	remota := parametro(r.URL.RawQuery, "url")
	ruta := "/library/collections/" + js.CodificarComponente(p["key"]) + "/posters"
	if remota != "" {
		// El cuerpo de la petición no se lee, aunque traiga algo.
		if err := c.mandar(r.Context(), servidor,
			ruta+"?url="+js.CodificarComponente(remota),
			plex.Opciones{Metodo: "POST"}, "Plex rechazó la imagen"); err != nil {
			return err
		}
		web.EnviarJSON(w, 200, respuestaOK{OK: true}, nil)
		return nil
	}

	datos, err := web.LeerCuerpo(r, 0)
	if err != nil {
		return err
	}
	if len(datos) == 0 {
		return fallo.Nuevo(400, "Falta la imagen")
	}
	tipo := r.Header.Get("Content-Type")
	if tipo == "" {
		tipo = tipoImagenPorDefecto
	}
	if err := c.mandar(r.Context(), servidor, ruta,
		plex.Opciones{Metodo: "POST", Cuerpo: datos,
			Cabeceras: map[string]string{"Content-Type": tipo}},
		"Plex rechazó la imagen"); err != nil {
		return err
	}
	web.EnviarJSON(w, 200, respuestaOK{OK: true}, nil)
	return nil
}
