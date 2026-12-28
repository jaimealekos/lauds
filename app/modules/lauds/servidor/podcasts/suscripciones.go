package podcasts

import (
	"errors"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/podcasts/almacen"
	"lauds/modules/lauds/servidor/web"
)

// podcastRespuesta es un podcast con su número de episodios nuevos y la fecha
// del más reciente.
type podcastRespuesta struct {
	almacen.Podcast
	Nuevos int   `json:"nuevos"`
	Ultimo int64 `json:"ultimo"`
}

// episodioRespuesta es un episodio con su estado y, si la hay, su descarga.
type episodioRespuesta struct {
	almacen.EpisodioEstado
	Descarga *almacen.Descarga `json:"descarga"`
}

// episodioDetalle añade el título del podcast a un episodio.
type episodioDetalle struct {
	almacen.EpisodioEstado
	Descarga      *almacen.Descarga `json:"descarga"`
	PodcastTitulo string            `json:"podcastTitulo"`
}

// avisoRespuesta es una fila de /avisos.
type avisoRespuesta struct {
	Episodio string `json:"episodio"`
	Podcast  string `json:"podcast"`
	Titulo   string `json:"titulo"`
	Fecha    int64  `json:"fecha"`
}

// lista es GET /api/podcasts.
func (r *Rutas) lista(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	podcasts := r.almacen.Podcasts()
	salida := make([]podcastRespuesta, 0, len(podcasts))
	for _, p := range podcasts {
		salida = append(salida, podcastRespuesta{
			Podcast: p,
			Nuevos:  r.almacen.Nuevos(p.ID),
			Ultimo:  r.ultimoDe(p.ID),
		})
	}
	web.EnviarJSON(w, http.StatusOK, map[string]any{"podcasts": salida}, nil)
	return nil
}

// ultimoDe es la fecha del episodio más reciente de un podcast.
func (r *Rutas) ultimoDe(podcastID string) int64 {
	var ultimo int64
	for _, e := range r.almacen.EpisodiosDe(podcastID) {
		if e.Fecha > ultimo {
			ultimo = e.Fecha
		}
	}
	return ultimo
}

// cuerpoSuscripcion es el cuerpo de POST /api/podcasts.
type cuerpoSuscripcion struct {
	Feed    string `json:"feed"`
	AppleID int64  `json:"appleId"`
}

// suscribir es POST /api/podcasts: lee el feed antes de guardar.
func (r *Rutas) suscribir(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	var cuerpo cuerpoSuscripcion
	if err := leerJSON(req, &cuerpo); err != nil {
		return err
	}
	ctx := req.Context()

	objetivo := strings.TrimSpace(cuerpo.Feed)
	appleID := cuerpo.AppleID
	if objetivo == "" && appleID == 0 {
		return fallo.Nuevo(http.StatusBadRequest, "Pega la URL de un feed o elige un podcast de Apple Podcasts")
	}
	if objetivo == "" {
		resultado, err := r.busqueda.PorAppleID(ctx, appleID)
		if err != nil {
			return err
		}
		objetivo = resultado.Feed
		if appleID == 0 {
			appleID = resultado.AppleID
		}
	}
	if _, ok := r.almacen.BuscarFeed(objetivo); ok {
		return fallo.Nuevo(http.StatusConflict, "Ese podcast ya está en tus suscripciones")
	}

	canal, _, _, err := r.leerFeed(ctx, objetivo, "", "")
	if err != nil {
		return fallo.Nuevo(http.StatusUnprocessableEntity, "Ese feed no es un podcast válido: "+err.Error())
	}
	podcast, err := r.almacen.Anadir(canal, appleID)
	if err != nil {
		return err
	}
	web.EnviarJSON(w, http.StatusCreated, podcast, nil)
	return nil
}

// buscar es GET /api/podcasts/buscar.
func (r *Rutas) buscar(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	limite, _ := strconv.Atoi(req.URL.Query().Get("limite"))
	resultados, err := r.busqueda.Buscar(req.Context(), req.URL.Query().Get("q"), limite)
	if err != nil {
		return err
	}
	web.EnviarJSON(w, http.StatusOK, resultados, nil)
	return nil
}

// cuerpoAjustes es el cuerpo de PUT /api/podcasts/:id.
type cuerpoAjustes struct {
	Velocidad     *float64 `json:"velocidad"`
	Orden         *string  `json:"orden"`
	Realce        *bool    `json:"realce"`
	Favorito      *bool    `json:"favorito"`
	AutoDescargar *int     `json:"autoDescargar"`
}

// cambiarAjustes es PUT /api/podcasts/:id.
func (r *Rutas) cambiarAjustes(w http.ResponseWriter, req *http.Request, p web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	id := p["id"]
	if !idValido(id) {
		return fallo.Nuevo(http.StatusNotFound, mensajeSinPodcast)
	}
	var cuerpo struct {
		Ajustes *cuerpoAjustes `json:"ajustes"`
	}
	if err := leerJSON(req, &cuerpo); err != nil {
		return err
	}
	cambios := almacen.CambiosAjustes{}
	if cuerpo.Ajustes != nil {
		cambios = almacen.CambiosAjustes{
			Velocidad:     cuerpo.Ajustes.Velocidad,
			Orden:         cuerpo.Ajustes.Orden,
			Realce:        cuerpo.Ajustes.Realce,
			Favorito:      cuerpo.Ajustes.Favorito,
			AutoDescargar: cuerpo.Ajustes.AutoDescargar,
		}
	}
	podcast, err := r.almacen.CambiarAjustes(id, cambios)
	if err != nil {
		return err
	}
	web.EnviarJSON(w, http.StatusOK, podcast, nil)
	return nil
}

// desuscribir es DELETE /api/podcasts/:id. Las descargas se quedan salvo
// ?descargas=1.
func (r *Rutas) desuscribir(w http.ResponseWriter, req *http.Request, p web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	id := p["id"]
	if !idValido(id) {
		return fallo.Nuevo(http.StatusNotFound, mensajeSinPodcast)
	}
	if req.URL.Query().Get("descargas") == "1" {
		for _, eid := range r.almacen.DescargasDePodcast(id) {
			if err := r.descargas.Borrar(eid); err != nil {
				log.Printf("[podcasts] no se pudo borrar la descarga %s: %v", eid, err)
			}
		}
	}
	if _, err := r.almacen.Quitar(id, false); err != nil {
		return err
	}
	r.borrarPortada(id)
	web.Enviar(w, http.StatusNoContent, nil, nil)
	return nil
}

// refrescar es POST /api/podcasts/:id/refrescar.
func (r *Rutas) refrescar(w http.ResponseWriter, req *http.Request, p web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	id := p["id"]
	if !idValido(id) {
		return fallo.Nuevo(http.StatusNotFound, mensajeSinPodcast)
	}
	podcast, ok := r.almacen.Podcast(id)
	if !ok {
		return fallo.Nuevo(http.StatusNotFound, mensajeSinPodcast)
	}
	etag, modificado := r.almacen.Cabeceras(id)
	canal, nuevoETag, nuevoModificado, err := r.leerFeed(req.Context(), podcast.Feed, etag, modificado)
	if errors.Is(err, errSinCambios) {
		web.EnviarJSON(w, http.StatusOK, map[string]int{"nuevos": 0}, nil)
		return nil
	}
	if err != nil {
		return fallo.Nuevo(http.StatusBadGateway, "No se pudo refrescar el podcast: "+err.Error())
	}
	nuevos, err := r.almacen.FusionarEpisodios(id, nuevoETag, nuevoModificado, canal.Episodios)
	if err != nil {
		return err
	}
	r.descargas.AutoDescargar()
	web.EnviarJSON(w, http.StatusOK, map[string]int{"nuevos": nuevos}, nil)
	return nil
}

// episodios es GET /api/podcasts/:id/episodios, en el orden del ajuste.
func (r *Rutas) episodios(w http.ResponseWriter, req *http.Request, p web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	id := p["id"]
	podcast, ok := r.almacen.Podcast(id)
	if !ok {
		return fallo.Nuevo(http.StatusNotFound, mensajeSinPodcast)
	}
	lista := r.almacen.EpisodiosDe(id)
	if podcast.Ajustes.Orden == almacen.OrdenAntiguos {
		sort.SliceStable(lista, func(i, j int) bool { return lista[i].Fecha < lista[j].Fecha })
	} else {
		sort.SliceStable(lista, func(i, j int) bool { return lista[i].Fecha > lista[j].Fecha })
	}
	salida := make([]episodioRespuesta, 0, len(lista))
	for _, e := range lista {
		salida = append(salida, episodioRespuesta{EpisodioEstado: e, Descarga: r.descargaDePtr(e.ID)})
	}
	web.EnviarJSON(w, http.StatusOK, salida, nil)
	return nil
}

// verEpisodio es GET /api/podcasts/episodio/:eid.
func (r *Rutas) verEpisodio(w http.ResponseWriter, req *http.Request, p web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	estado, podcast, ok := r.almacen.Episodio(p["eid"])
	if !ok {
		return fallo.Nuevo(http.StatusNotFound, mensajeSinEpisodio)
	}
	web.EnviarJSON(w, http.StatusOK, episodioDetalle{
		EpisodioEstado: estado,
		Descarga:       r.descargaDePtr(p["eid"]),
		PodcastTitulo:  podcast.Titulo,
	}, nil)
	return nil
}

// novedades es GET /api/podcasts/novedades.
func (r *Rutas) novedades(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	novedades := r.almacen.Novedades()
	if novedades == nil {
		novedades = []almacen.EpisodioEstado{}
	}
	web.EnviarJSON(w, http.StatusOK, novedades, nil)
	return nil
}

// seguir es GET /api/podcasts/seguir.
func (r *Rutas) seguir(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	empezados := recortar(r.almacen.Empezados(), maxSeguir)
	novedades := recortar(r.almacen.Novedades(), maxSeguir)
	web.EnviarJSON(w, http.StatusOK, map[string]any{
		"empezados": empezados,
		"novedades": novedades,
	}, nil)
	return nil
}

// empezados es GET /api/podcasts/empezados: todos los episodios empezados, del
// último escuchado al primero, para la pestaña «Seguir escuchando». A
// diferencia de /seguir, no recorta la lista: la pestaña los pide todos.
func (r *Rutas) empezados(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	empezados := r.almacen.Empezados()
	if empezados == nil {
		empezados = []almacen.EpisodioEstado{}
	}
	web.EnviarJSON(w, http.StatusOK, empezados, nil)
	return nil
}

// avisos es GET /api/podcasts/avisos?desde=unix.
func (r *Rutas) avisos(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	desde, err := strconv.ParseInt(req.URL.Query().Get("desde"), 10, 64)
	if err != nil {
		desde = r.ahora().Unix() - segundosAvisosPorDefecto
	}
	avisos := r.almacen.EpisodiosFavoritos(desde)
	salida := make([]avisoRespuesta, 0, len(avisos))
	for _, e := range avisos {
		salida = append(salida, avisoRespuesta{
			Episodio: e.ID,
			Podcast:  e.Podcast,
			Titulo:   e.Titulo,
			Fecha:    e.Fecha,
		})
	}
	web.EnviarJSON(w, http.StatusOK, salida, nil)
	return nil
}

// descargaDePtr devuelve la descarga de un episodio como puntero, o nil. Le
// añade el avance en curso, que solo existe en memoria mientras baja.
func (r *Rutas) descargaDePtr(eid string) *almacen.Descarga {
	d, ok := r.almacen.Descarga(eid)
	if !ok {
		return nil
	}
	d.Pct = r.descargas.Pct(eid)
	return &d
}

// recortar deja la lista con `max` elementos como mucho.
func recortar(lista []almacen.EpisodioEstado, max int) []almacen.EpisodioEstado {
	if lista == nil {
		return []almacen.EpisodioEstado{}
	}
	if len(lista) > max {
		return lista[:max]
	}
	return lista
}
