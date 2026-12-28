package apuntes

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"time"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/js"
	"lauds/modules/lauds/servidor/modelo"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/sesiones"
	"lauds/modules/lauds/servidor/web"
)

// PlazoMeta es lo que se espera a Plex en la lectura y en la escritura del
// summary (20 s, el timeoutMs de editarMeta).
const PlazoMeta = 20 * time.Second

// Rutas atiende PUT /api/apuntes/:key. Los dos primeros campos son
// obligatorios. Se crea una vez y se comparte entre peticiones. El receptor de
// sus métodos es `a` (como en servidor/letras/letras.go), porque dentro de un
// manejador `r` es la petición.
type Rutas struct {
	Sesiones *sesiones.Almacen // sesiones de lauds
	Plex     *plex.Cliente     // metadatos de Plex
	// Reindexar, si no es nil, avisa de que el índice de esa sección quedó
	// viejo tras escribir. main le pasa el método `Reindexar` de
	// servidor-biblioteca, que agrupa las reconstrucciones aplazadas con el
	// retardo de programarReindex. Sección 0: no se llama.
	Reindexar func(srv plex.Servidor, seccionID int64)
}

// Registrar añade PUT /api/apuntes/:key al enrutador.
func (a *Rutas) Registrar(e *web.Enrutador) {
	e.Registrar(http.MethodPut, "/api/apuntes/:key", a.atender)
}

// cuerpo es el cuerpo JSON de PUT /api/apuntes/:key: el apunte ya tal cual
// (vacío o ausente borra) y la sección para reindexar (0 o ausente, ninguna).
type cuerpo struct {
	Texto   string `json:"texto"`
	Section int64  `json:"section"`
}

// respuestaOK es la respuesta 200 de PUT /api/apuntes/:key.
type respuestaOK struct {
	OK bool `json:"ok"`
}

// atender guarda o borra el apunte de un álbum, un artista o una pista, sin
// pisar la reseña ni la biografía que Plex pone debajo de la marca.
func (a *Rutas) atender(w http.ResponseWriter, r *http.Request, p web.Params) error {
	var ctx context.Context = r.Context()

	srv, err := a.Sesiones.Servidor(r)
	if err != nil {
		return err
	}
	var datos cuerpo
	if err := web.LeerJSON(r, &datos); err != nil {
		return err
	}

	var resp modelo.Respuesta
	ruta := "/library/metadata/" + url.PathEscape(p["key"])
	err = a.Plex.JSON(ctx, srv.BaseURI, ruta,
		plex.Opciones{Token: srv.Token, Plazo: PlazoMeta}, &resp)
	if err != nil {
		return err
	}
	if len(resp.MediaContainer.Metadata) == 0 {
		return fallo.Nuevo(http.StatusNotFound, "Ese elemento no existe en Plex")
	}

	md := resp.MediaContainer.Metadata[0]
	tipo := string(md.Type)
	summary := string(md.Summary)

	var nuevo string
	var bloquear bool
	switch tipo {
	case "album", "artist":
		_, textoPlex := Separar(summary)
		apunte := js.Recortar(datos.Texto)
		nuevo = Juntar(apunte, textoPlex)
		bloquear = apunte != ""
	case "track":
		nuevo = js.Recortar(datos.Texto)
		bloquear = nuevo != ""
	default:
		return fallo.Nuevo(http.StatusBadRequest, "Ese elemento no admite apuntes")
	}

	bloqueo := "0"
	if bloquear {
		bloqueo = "1"
	}
	rutaEdit := "/library/metadata/" + url.PathEscape(p["key"]) + "?" +
		url.Values{"summary.value": {nuevo}, "summary.locked": {bloqueo}}.Encode()
	respuesta, err := a.Plex.Pedir(ctx, srv.BaseURI, rutaEdit, plex.Opciones{
		Token:  srv.Token,
		Metodo: http.MethodPut,
		Plazo:  PlazoMeta,
	})
	if err != nil {
		return err
	}
	defer respuesta.Body.Close()
	if respuesta.StatusCode < 200 || respuesta.StatusCode > 299 {
		// Se vacía el cuerpo antes de cerrarlo para poder reutilizar la
		// conexión, como hace plex.Cliente.JSON.
		io.Copy(io.Discard, respuesta.Body)
		return fallo.Nuevo(respuesta.StatusCode, "Plex rechazó el apunte")
	}

	if datos.Section != 0 && a.Reindexar != nil {
		a.Reindexar(srv, datos.Section)
	}
	web.EnviarJSON(w, http.StatusOK, respuestaOK{OK: true}, nil)
	return nil
}
