// Rutas de las playlists de audio.
//
// Porta de server/server.js las diez rutas de /api/playlists: listar, ver los
// elementos de una lista con la fecha en que entró cada pista, descargarla
// entera como zip en streaming, crearla, renombrarla o cambiarle el resumen,
// borrarla, añadirle pistas, quitarle una, moverla y cambiarle la carátula.
// No calcula nada por su cuenta: la forma de las pistas y las playlists es de
// modelo, las fechas de alta de fechas y los nombres, la lista y el zip de
// exportar.
package listas

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"lauds/modules/lauds/servidor/carpetas"
	"lauds/modules/lauds/servidor/exportar"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/js"
	"lauds/modules/lauds/servidor/modelo"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/sesiones"
	"lauds/modules/lauds/servidor/web"
)

const (
	// plazoElementos es el timeoutMs de /playlists/:key/items, tanto al
	// pintar la lista como al exportarla.
	plazoElementos = 60 * time.Second
	// tipoAudio es el playlistType y el type de Plex de las playlists de
	// audio, las únicas que lauds toca.
	tipoAudio = "audio"
	// playlistNormal es el smart de Plex de una playlist que no es
	// inteligente.
	playlistNormal = "0"
	// tipoImagenPorDefecto es el Content-Type de una carátula que llega sin
	// él.
	tipoImagenPorDefecto = "image/jpeg"
	// prefijoURI es el principio de la uri server://… con la que Plex recibe
	// una lista de pistas.
	prefijoURI = "/com.plexapp.plugins.library/library/metadata/"
)

// parteExportable es la ruta de la parte (la clave p de slimTrack) de una
// pista que sí se puede bajar: /library/parts/<id>/<id>/<nombre>.
var parteExportable = regexp.MustCompile(
	`^/library/parts/\d+/\d+/[A-Za-z0-9._-]+$`)

// FechasDeAlta da, para una playlist, playlistItemID → instante en que esa
// pista entró en ella (segundos Unix). Nunca devuelve nil: sin datos, mapa
// vacío. La cumple *fechas.Lector (módulo servidor-fechas), que es lo que
// pone main; las pruebas ponen otra cosa.
type FechasDeAlta interface {
	DeAlta(ctx context.Context, playlistKey string) map[int64]int64
}

// Rutas atiende las rutas de las playlists de audio (server.js 912-1134).
// Los tres primeros campos son obligatorios; Traductor nil no traduce.
type Rutas struct {
	Plex      *plex.Cliente     // los servidores Plex
	Sesiones  *sesiones.Almacen // sesiones del navegador (cookie gbsid)
	Fechas    FechasDeAlta      // cuándo entró cada pista en la lista
	Traductor carpetas.Fuente   // rutas de Plex a este equipo
}

// cuerpoCrear es el cuerpo de POST /api/playlists.
type cuerpoCrear struct {
	Title string   `json:"title"`
	Keys  []*int64 `json:"keys"` // un null de la lista queda nil
}

// cuerpoCambiar es el cuerpo de PUT /api/playlists/:key. Title y Summary son
// nil si faltan o valen null.
type cuerpoCambiar struct {
	Title   *string `json:"title"`
	Summary *string `json:"summary"`
}

// cuerpoAnadir es el cuerpo de PUT /api/playlists/:key/items.
type cuerpoAnadir struct {
	Keys []*int64 `json:"keys"`
}

// cuerpoMover es el cuerpo de PUT /api/playlists/:key/items/:itemId/move.
type cuerpoMover struct {
	After int64 `json:"after"`
}

// respuestaListar es la respuesta de GET /api/playlists.
type respuestaListar struct {
	Playlists []modelo.Playlist `json:"playlists"`
}

// elemento es una pista de GET /api/playlists/:key/items: slimTrack más ii
// (el playlistItemID, la identidad de la pista DENTRO de esta lista) y pa
// (cuándo entró en ella, si la base de datos de Plex lo sabe).
type elemento struct {
	modelo.Pista
	ClaveElemento int64 `json:"ii"`
	AltaEnLista   int64 `json:"pa,omitempty"`
}

// respuestaElementos es la respuesta de GET /api/playlists/:key/items.
// Duration es la duración de la lista entera, en milisegundos.
type respuestaElementos struct {
	Items    []elemento `json:"items"`
	Duration int64      `json:"duration"`
}

// respuestaCrear es la respuesta de POST /api/playlists; Playlist es nil
// (sale null) si Plex no devuelve la playlist creada.
type respuestaCrear struct {
	Playlist *modelo.Playlist `json:"playlist"`
}

// respuestaOK es la respuesta {"ok":true} de las demás escrituras.
type respuestaOK struct {
	OK bool `json:"ok"`
}

// respuestaAnadir es la respuesta de PUT /api/playlists/:key/items, con las
// dos cuentas que devuelve Plex.
type respuestaAnadir struct {
	OK        bool  `json:"ok"`
	Added     int64 `json:"added"`
	LeafCount int64 `json:"leafCount"`
}

// Registrar añade las diez rutas al enrutador, en el orden de server.js.
func (l *Rutas) Registrar(e *web.Enrutador) {
	e.Registrar("GET", "/api/playlists", l.listar)
	e.Registrar("GET", "/api/playlists/:key/items", l.elementos)
	e.Registrar("GET", "/api/playlists/:key/zip", l.zip)
	e.Registrar("POST", "/api/playlists", l.crear)
	e.Registrar("PUT", "/api/playlists/:key", l.cambiar)
	e.Registrar("DELETE", "/api/playlists/:key", l.borrar)
	e.Registrar("PUT", "/api/playlists/:key/items", l.anadir)
	e.Registrar("DELETE", "/api/playlists/:key/items/:itemId", l.quitar)
	e.Registrar("PUT", "/api/playlists/:key/items/:itemId/move", l.mover)
	e.Registrar("POST", "/api/playlists/:key/poster", l.caratula)
}

// listar equivale a GET /api/playlists (server.js 912-917).
func (l *Rutas) listar(w http.ResponseWriter, r *http.Request, _ web.Params) error {
	servidor, err := l.Sesiones.Servidor(r)
	if err != nil {
		return err
	}

	var respuesta modelo.Respuesta
	if err := l.Plex.JSON(r.Context(), servidor.BaseURI,
		"/playlists?playlistType="+tipoAudio,
		plex.Opciones{Token: servidor.Token}, &respuesta); err != nil {
		return err
	}

	lista := make([]modelo.Playlist, 0)
	for _, md := range respuesta.MediaContainer.Metadata {
		lista = append(lista, modelo.PlaylistDe(md))
	}
	web.EnviarJSON(w, 200, respuestaListar{Playlists: lista}, nil)
	return nil
}

// elementos equivale a GET /api/playlists/:key/items (server.js 967-981).
func (l *Rutas) elementos(w http.ResponseWriter, r *http.Request, p web.Params) error {
	servidor, err := l.Sesiones.Servidor(r)
	if err != nil {
		return err
	}

	var respuesta modelo.Respuesta
	if err := l.Plex.JSON(r.Context(), servidor.BaseURI,
		"/playlists/"+js.CodificarComponente(p["key"])+"/items",
		plex.Opciones{Token: servidor.Token, Plazo: plazoElementos}, &respuesta); err != nil {
		return err
	}

	altas := l.Fechas.DeAlta(r.Context(), p["key"])
	items := make([]elemento, 0)
	anio := time.Now().Year()
	for _, md := range respuesta.MediaContainer.Metadata {
		clave := md.PlaylistItemID.Entero()
		item := elemento{Pista: modelo.PistaDe(md, anio), ClaveElemento: clave}
		item.Pista.Fichero = l.Traductor.Actual().LocalOIgual(item.Pista.Fichero)
		if altas[clave] != 0 {
			item.AltaEnLista = altas[clave]
		}
		items = append(items, item)
	}
	web.EnviarJSON(w, 200, respuestaElementos{
		Items:    items,
		Duration: respuesta.MediaContainer.Duration.Entero(),
	}, nil)
	return nil
}

// zip equivale a GET /api/playlists/:key/zip (server.js 989-1041): la .m3u8
// primero y después los ficheros originales, en streaming y sin comprimir.
func (l *Rutas) zip(w http.ResponseWriter, r *http.Request, p web.Params) error {
	servidor, err := l.Sesiones.Servidor(r)
	if err != nil {
		return err
	}

	var respuesta modelo.Respuesta
	if err := l.Plex.JSON(r.Context(), servidor.BaseURI,
		"/playlists/"+js.CodificarComponente(p["key"])+"/items",
		plex.Opciones{Token: servidor.Token, Plazo: plazoElementos}, &respuesta); err != nil {
		return err
	}

	pistas := l.pistasDe(respuesta.MediaContainer.Metadata, time.Now().Year())
	titulo := string(respuesta.MediaContainer.Title)
	if titulo == "" {
		titulo = "Playlist " + p["key"]
	}

	if len(pistas) == 0 {
		return fallo.Nuevo(404, "La playlist está vacía: no hay nada que exportar")
	}
	for _, pista := range pistas {
		if !parteExportable.MatchString(pista.Parte) {
			return fallo.Nuevo(422, fmt.Sprintf(
				"La pista «%s» no tiene fichero en Plex: no se puede exportar la playlist",
				pista.Titulo))
		}
	}

	nombres := exportar.NombresDePistas(pistas)
	nombreSeguro := exportar.NombreSeguro(titulo)
	m3u8 := exportar.ListaM3u8(pistas, nombres)
	entradas := make([]exportar.Entrada, 0, len(pistas)+1)
	entradas = append(entradas, exportar.Entrada{
		Nombre: nombreSeguro + ".m3u8",
		Abrir: func(context.Context) (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader(m3u8)), nil
		},
	})
	for i, pista := range pistas {
		entradas = append(entradas, exportar.Entrada{
			Nombre: nombres[i],
			Abrir: func(ctx context.Context) (io.ReadCloser, error) {
				respuesta, err := l.Plex.Pedir(ctx, servidor.BaseURI, pista.Parte, plex.Opciones{Token: servidor.Token})
				if err != nil {
					return nil, err
				}
				if respuesta.StatusCode != http.StatusOK {
					respuesta.Body.Close()
					return nil, fmt.Errorf("No se pudo leer «%s»: Plex respondió %d", pista.Titulo, respuesta.StatusCode)
				}
				return respuesta.Body, nil
			},
		})
	}

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", exportar.DisposicionAdjunto(nombreSeguro+".zip"))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)

	if err := exportar.EscribirZip(r.Context(), w, entradas, time.Now()); err != nil {
		if r.Context().Err() != nil {
			return err
		}
		log.Printf("[zip] playlist %s: %v", p["key"], err)
		return err
	}
	return nil
}

// crear equivale a POST /api/playlists (server.js 1043-1053).
func (l *Rutas) crear(w http.ResponseWriter, r *http.Request, _ web.Params) error {
	servidor, err := l.Sesiones.Servidor(r)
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

	consulta := url.Values{}
	consulta.Set("type", tipoAudio)
	consulta.Set("smart", playlistNormal)
	consulta.Set("title", cuerpo.Title)
	consulta.Set("uri", uriDePistas(servidor.MachineID, cuerpo.Keys))

	var respuesta modelo.Respuesta
	if err := l.Plex.JSON(r.Context(), servidor.BaseURI, "/playlists?"+consulta.Encode(),
		plex.Opciones{Token: servidor.Token, Metodo: "POST"}, &respuesta); err != nil {
		return err
	}

	if len(respuesta.MediaContainer.Metadata) == 0 {
		web.EnviarJSON(w, 200, respuestaCrear{}, nil)
		return nil
	}
	playlist := modelo.PlaylistDe(respuesta.MediaContainer.Metadata[0])
	web.EnviarJSON(w, 200, respuestaCrear{Playlist: &playlist}, nil)
	return nil
}

// cambiar equivale a PUT /api/playlists/:key (server.js 1055-1066).
func (l *Rutas) cambiar(w http.ResponseWriter, r *http.Request, p web.Params) error {
	servidor, err := l.Sesiones.Servidor(r)
	if err != nil {
		return err
	}

	var cuerpo cuerpoCambiar
	if err := leerObjeto(r, &cuerpo); err != nil {
		return err
	}

	consulta := url.Values{}
	if cuerpo.Title != nil {
		consulta.Set("title", *cuerpo.Title)
	}
	if cuerpo.Summary != nil {
		consulta.Set("summary", *cuerpo.Summary)
	}
	if len(consulta) == 0 {
		return fallo.Nuevo(400, "Nada que cambiar")
	}

	ruta := "/playlists/" + js.CodificarComponente(p["key"]) + "?" + consulta.Encode()
	if err := l.mandar(r.Context(), servidor, ruta, plex.Opciones{Metodo: "PUT"},
		"Plex rechazó el cambio"); err != nil {
		return err
	}
	web.EnviarJSON(w, 200, respuestaOK{OK: true}, nil)
	return nil
}

// borrar equivale a DELETE /api/playlists/:key (server.js 1068-1075).
func (l *Rutas) borrar(w http.ResponseWriter, r *http.Request, p web.Params) error {
	servidor, err := l.Sesiones.Servidor(r)
	if err != nil {
		return err
	}

	if err := l.mandar(r.Context(), servidor, "/playlists/"+js.CodificarComponente(p["key"]),
		plex.Opciones{Metodo: "DELETE"}, "No se pudo borrar"); err != nil {
		return err
	}
	web.EnviarJSON(w, 200, respuestaOK{OK: true}, nil)
	return nil
}

// anadir equivale a PUT /api/playlists/:key/items (server.js 1077-1087).
func (l *Rutas) anadir(w http.ResponseWriter, r *http.Request, p web.Params) error {
	servidor, err := l.Sesiones.Servidor(r)
	if err != nil {
		return err
	}

	var cuerpo cuerpoAnadir
	if err := leerObjeto(r, &cuerpo); err != nil {
		return err
	}
	if len(cuerpo.Keys) == 0 {
		return fallo.Nuevo(400, "Faltan pistas")
	}

	uri := uriDePistas(servidor.MachineID, cuerpo.Keys)
	ruta := "/playlists/" + js.CodificarComponente(p["key"]) + "/items?uri=" +
		js.CodificarComponente(uri)

	var respuesta modelo.Respuesta
	if err := l.Plex.JSON(r.Context(), servidor.BaseURI, ruta,
		plex.Opciones{Token: servidor.Token, Metodo: "PUT"}, &respuesta); err != nil {
		return err
	}
	web.EnviarJSON(w, 200, respuestaAnadir{
		OK:        true,
		Added:     respuesta.MediaContainer.LeafCountAdded.Entero(),
		LeafCount: respuesta.MediaContainer.LeafCount.Entero(),
	}, nil)
	return nil
}

// quitar equivale a DELETE /api/playlists/:key/items/:itemId (server.js
// 1089-1097).
func (l *Rutas) quitar(w http.ResponseWriter, r *http.Request, p web.Params) error {
	servidor, err := l.Sesiones.Servidor(r)
	if err != nil {
		return err
	}

	ruta := "/playlists/" + js.CodificarComponente(p["key"]) + "/items/" +
		js.CodificarComponente(p["itemId"])
	if err := l.mandar(r.Context(), servidor, ruta, plex.Opciones{Metodo: "DELETE"},
		"No se pudo quitar la pista"); err != nil {
		return err
	}
	web.EnviarJSON(w, 200, respuestaOK{OK: true}, nil)
	return nil
}

// mover equivale a PUT /api/playlists/:key/items/:itemId/move (server.js
// 1099-1110). after es el playlistItemID de la pista que queda delante; 0 la
// pone la primera.
func (l *Rutas) mover(w http.ResponseWriter, r *http.Request, p web.Params) error {
	servidor, err := l.Sesiones.Servidor(r)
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
	ruta := "/playlists/" + js.CodificarComponente(p["key"]) + "/items/" +
		js.CodificarComponente(p["itemId"]) + "/move" + consulta
	if err := l.mandar(r.Context(), servidor, ruta, plex.Opciones{Metodo: "PUT"},
		"No se pudo mover la pista"); err != nil {
		return err
	}
	web.EnviarJSON(w, 200, respuestaOK{OK: true}, nil)
	return nil
}

// caratula equivale a POST /api/playlists/:key/poster (server.js 1112-1133):
// una URL con ?url= o una imagen en el cuerpo.
func (l *Rutas) caratula(w http.ResponseWriter, r *http.Request, p web.Params) error {
	servidor, err := l.Sesiones.Servidor(r)
	if err != nil {
		return err
	}

	remota := parametro(r.URL.RawQuery, "url")
	ruta := "/library/metadata/" + js.CodificarComponente(p["key"]) + "/posters"
	if remota != "" {
		err = l.mandar(r.Context(), servidor, ruta+"?url="+js.CodificarComponente(remota),
			plex.Opciones{Metodo: "POST"}, "Plex rechazó la carátula")
	} else {
		datos, errLectura := web.LeerCuerpo(r, 0)
		if errLectura != nil {
			return errLectura
		}
		if len(datos) == 0 {
			return fallo.Nuevo(400, "Falta la imagen")
		}
		tipo := r.Header.Get("Content-Type")
		if tipo == "" {
			tipo = tipoImagenPorDefecto
		}
		err = l.mandar(r.Context(), servidor, ruta, plex.Opciones{
			Metodo:    "POST",
			Cuerpo:    datos,
			Cabeceras: map[string]string{"Content-Type": tipo},
		}, "Plex rechazó la carátula")
	}
	if err != nil {
		return err
	}
	web.EnviarJSON(w, 200, respuestaOK{OK: true}, nil)
	return nil
}

// mandar es plexFetch seguido de «if (!r.ok) throw new HttpError(r.status,
// mensaje)»: pide ruta a Plex con el token del servidor, cierra el cuerpo de
// la respuesta sin leerlo y convierte un estado fuera de 200-299 en un fallo.
func (l *Rutas) mandar(ctx context.Context, servidor plex.Servidor, ruta string, o plex.Opciones, mensaje string) error {
	o.Token = servidor.Token
	respuesta, err := l.Plex.Pedir(ctx, servidor.BaseURI, ruta, o)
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

// pistasDe reduce los elementos de una respuesta de Plex a lo que «Exportar»
// necesita de cada pista, en orden y sin descartar ninguna.
func (l *Rutas) pistasDe(md []modelo.Metadatos, anioActual int) []exportar.Pista {
	pistas := make([]exportar.Pista, 0, len(md))
	for _, m := range md {
		pista := modelo.PistaDe(m, anioActual)
		pistas = append(pistas, exportar.Pista{
			Titulo:     pista.Titulo,
			Artista:    pista.Artista,
			Interprete: pista.ArtistaPista,
			Duracion:   pista.Duracion,
			Fichero:    l.Traductor.Actual().LocalOIgual(pista.Fichero),
			Parte:      pista.RutaParte,
		})
	}
	return pistas
}
