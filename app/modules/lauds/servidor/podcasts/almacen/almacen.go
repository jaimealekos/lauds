// El almacén de podcasts: suscripciones, episodios, estado, descargas y tiempo.
//
// Todo vive bajo `DATA_DIR/podcasts/` con la forma de `podcasts-arquitectura.md`
// y se reescribe con `disco.GuardarJSON` (temporal + rename), siempre bajo un
// único mutex: dos operaciones a la vez no se pisan en disco ni en memoria.
// `Cargar` lee lo que haya al arrancar; un fichero ausente deja esa parte vacía,
// uno con JSON roto se aparta a `.roto-<marca>` con un aviso (no tumba el arranque
// y el siguiente guardado no lo pisa) y un error de E/S aborta.
package almacen

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"lauds/modules/lauds/servidor/disco"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/podcasts/feed"
)

// Nombres de los ficheros y carpetas del módulo.
const (
	FicheroSuscripciones = "suscripciones.json"
	FicheroEstado        = "estado.json"
	FicheroDescargas     = "descargas.json"
	FicheroTiempo        = "tiempo.json"
	CarpetaEpisodios     = "episodios"
	CarpetaPortadas      = "portadas"
	CarpetaAudio         = "audio"
)

// Estados de un episodio. `EstadoVisto` no se guarda nunca: es el que se
// calcula para un episodio sin entrada cuya fecha no es posterior al alta del
// podcast (así, suscribirse a un podcast con 500 episodios no llena Novedades).
const (
	EstadoNuevo     = "nuevo"
	EstadoEmpezado  = "empezado"
	EstadoEscuchado = "escuchado"
	EstadoVisto     = "visto"
)

// Órdenes de la lista de episodios de un podcast.
const (
	OrdenNuevos   = "nuevos"
	OrdenAntiguos = "antiguos"
)

// Estados por los que pasa una descarga.
const (
	DescargaEnCola  = "cola"
	DescargaBajando = "bajando"
	DescargaLista   = "lista"
	DescargaFallo   = "fallo"
)

// Límites de los ajustes de un podcast.
const (
	VelocidadMinima = 0.8
	VelocidadMaxima = 2.0
)

// formatoDia es el de `dia` en tiempo.json y del día del servidor.
const formatoDia = "2006-01-02"

// AjustesPodcast son los ajustes por podcast. Los campos van sin omitempty para
// que el JSON guardado lleve siempre su valor.
type AjustesPodcast struct {
	Velocidad     float64 `json:"velocidad"`
	Orden         string  `json:"orden"`
	Realce        bool    `json:"realce"`
	Favorito      bool    `json:"favorito"`
	AutoDescargar int     `json:"autoDescargar"`
}

// Podcast es una suscripción.
type Podcast struct {
	ID          string         `json:"id"`
	Feed        string         `json:"feed"`
	Titulo      string         `json:"titulo"`
	Autor       string         `json:"autor"`
	Descripcion string         `json:"descripcion"`
	Web         string         `json:"web"`
	Portada     string         `json:"portada"`
	AppleID     int64          `json:"appleId"`
	Alta        int64          `json:"alta"`
	Ajustes     AjustesPodcast `json:"ajustes"`
}

// EstadoEpisodio es lo que se guarda por episodio en estado.json.
type EstadoEpisodio struct {
	Pos    int    `json:"pos"`
	Estado string `json:"estado"`
	Act    int64  `json:"act"`
}

// Descarga es el estado de la descarga de un episodio.
type Descarga struct {
	Ruta   string `json:"ruta"`
	Bytes  int64  `json:"bytes"`
	Fecha  int64  `json:"fecha"`
	Estado string `json:"estado"`
	Error  string `json:"error,omitempty"`
	// Pct es el avance de una descarga en curso (0-100). Solo vive en memoria:
	// lo rellena la API al responder y nunca se guarda en disco (se omite).
	Pct *int `json:"pct,omitempty"`
}

// Tiempo es una fila de tiempo.json (P16).
type Tiempo struct {
	Dia      string `json:"dia"`
	Podcast  string `json:"podcast"`
	Segundos int    `json:"segundos"`
}

// EpisodioEstado es un episodio con su estado calculado, en los nombres de la
// arquitectura. Se incrusta en las respuestas de la API.
type EpisodioEstado struct {
	feed.Episodio
	Estado EstadoEpisodio `json:"estado"`
}

// FicheroEpisodios es el contenido de episodios/<podcastId>.json.
type FicheroEpisodios struct {
	ETag       string          `json:"etag"`
	Modificado string          `json:"modificado"`
	Leido      int64           `json:"leido"`
	Episodios  []feed.Episodio `json:"episodios"`
}

// CambiosAjustes son los ajustes editables de un podcast; nil es «no lo toques».
type CambiosAjustes struct {
	Velocidad     *float64
	Orden         *string
	Realce        *bool
	Favorito      *bool
	AutoDescargar *int
}

// suscripcionesDoc es la forma del fichero suscripciones.json.
type suscripcionesDoc struct {
	Podcasts []Podcast `json:"podcasts"`
}

// Estado es el contenido de estado.json.
type Estado struct {
	Episodios map[string]EstadoEpisodio `json:"episodios"`
	Cola      []string                  `json:"cola"`
	Sonando   string                    `json:"sonando"`
}

// Almacen guarda todo el módulo en memoria y en disco. El mutex protege la
// memoria y la escritura.
type Almacen struct {
	mu        sync.Mutex
	base      string
	podcasts  []Podcast
	episodios map[string]FicheroEpisodios
	estado    Estado
	descargas map[string]Descarga
	tiempo    []Tiempo
	ahora     func() time.Time
}

// Cargar deja listo el almacén sobre `base`, crea las carpetas que faltan y lee
// los ficheros. Devuelve los avisos (ficheros apartados por JSON roto) para que
// quien llama los registre. Un error es siempre de E/S: al crear carpetas, al leer
// un fichero o al apartar uno roto.
func Cargar(base string) (*Almacen, []string, error) {
	for _, carpeta := range []string{base, filepath.Join(base, CarpetaEpisodios), filepath.Join(base, CarpetaPortadas)} {
		if err := os.MkdirAll(carpeta, 0o755); err != nil {
			return nil, nil, fmt.Errorf("no se pudo crear la carpeta %s: %w", carpeta, err)
		}
	}

	a := &Almacen{
		base:      base,
		podcasts:  []Podcast{},
		episodios: map[string]FicheroEpisodios{},
		estado:    Estado{Episodios: map[string]EstadoEpisodio{}, Cola: []string{}},
		descargas: map[string]Descarga{},
		tiempo:    []Tiempo{},
		ahora:     time.Now,
	}
	var avisos []string
	leer := func(ruta string, destino any) (bool, error) {
		hay, aviso, err := leerFichero(ruta, destino)
		if aviso != "" {
			avisos = append(avisos, aviso)
		}
		return hay, err
	}

	var suscripciones suscripcionesDoc
	hay, err := leer(a.ruta(FicheroSuscripciones), &suscripciones)
	if err != nil {
		return nil, nil, err
	}
	if hay && suscripciones.Podcasts != nil {
		a.podcasts = suscripciones.Podcasts
	}

	for _, p := range a.podcasts {
		var fichero FicheroEpisodios
		hay, err := leer(a.rutaEpisodios(p.ID), &fichero)
		if err != nil {
			return nil, nil, err
		}
		if !hay {
			fichero = FicheroEpisodios{}
		}
		if fichero.Episodios == nil {
			fichero.Episodios = []feed.Episodio{}
		}
		a.episodios[p.ID] = fichero
	}

	var estado Estado
	hay, err = leer(a.ruta(FicheroEstado), &estado)
	if err != nil {
		return nil, nil, err
	}
	if hay {
		a.estado = normalizarEstado(estado)
	}

	var descargas map[string]Descarga
	hay, err = leer(a.ruta(FicheroDescargas), &descargas)
	if err != nil {
		return nil, nil, err
	}
	if hay && descargas != nil {
		a.descargas = descargas
	}

	var tiempo []Tiempo
	hay, err = leer(a.ruta(FicheroTiempo), &tiempo)
	if err != nil {
		return nil, nil, err
	}
	if hay && tiempo != nil {
		a.tiempo = tiempo
	}

	return a, avisos, nil
}

// leerFichero lee un JSON en destino y dice si lo hay. Si está roto lo aparta a
// <ruta>.roto-<marca> y devuelve el aviso; si no se puede apartar es un error,
// porque el siguiente guardado lo pisaría.
func leerFichero(ruta string, destino any) (bool, string, error) {
	datos, err := os.ReadFile(ruta)
	if errors.Is(err, fs.ErrNotExist) {
		return false, "", nil
	}
	if err != nil {
		return false, "", fmt.Errorf("no se pudo leer %s: %w", ruta, err)
	}
	motivo := json.Unmarshal(datos, destino)
	if motivo == nil {
		return true, "", nil
	}
	apartado := ruta + ".roto-" + time.Now().Format("20060102-150405")
	if err := os.Rename(ruta, apartado); err != nil {
		return false, "", fmt.Errorf("%s tiene el JSON roto (%v) y no se pudo apartar; apártalo a mano: %w", ruta, motivo, err)
	}
	return false, fmt.Sprintf("%s tiene el JSON roto (%v): se ha apartado como %s y se empieza sin esos datos", filepath.Base(ruta), motivo, apartado), nil
}

// RutaBase es la carpeta del módulo (DATA_DIR/podcasts).
func (a *Almacen) RutaBase() string { return a.base }

// RutaDescargasPorDefecto es la carpeta de descargas cuando el ajuste está
// vacío: DATA_DIR/podcasts/audio.
func (a *Almacen) RutaDescargasPorDefecto() string { return filepath.Join(a.base, CarpetaAudio) }

// Podcasts devuelve una copia de la lista de suscripciones, en orden de alta.
func (a *Almacen) Podcasts() []Podcast {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.copiaPodcasts()
}

// Podcast devuelve la suscripción con ese id.
func (a *Almacen) Podcast(id string) (Podcast, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.podcastDe(id)
}

// BuscarFeed devuelve la suscripción con esa URL de feed (recortada).
func (a *Almacen) BuscarFeed(feedURL string) (Podcast, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.buscarFeed(feedURL)
}

// Anadir crea una suscripción a partir del canal ya leído de un feed. Devuelve
// 409 si ya está y escribe primero el fichero de episodios y luego la lista.
func (a *Almacen) Anadir(canal feed.Canal, appleID int64) (Podcast, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if _, ok := a.buscarFeed(canal.Feed); ok {
		return Podcast{}, fallo.Nuevo(409, "Ese podcast ya está en tus suscripciones")
	}
	for _, p := range a.podcasts {
		if p.ID == canal.ID {
			return Podcast{}, fallo.Nuevo(409, "Ese podcast ya está en tus suscripciones")
		}
	}

	podcast := Podcast{
		ID:          canal.ID,
		Feed:        canal.Feed,
		Titulo:      canal.Titulo,
		Autor:       canal.Autor,
		Descripcion: canal.Descripcion,
		Web:         canal.Web,
		Portada:     canal.Portada,
		AppleID:     appleID,
		Alta:        a.ahora().Unix(),
		Ajustes:     ajustesPorDefecto(),
	}
	fichero := FicheroEpisodios{
		Episodios: canal.Episodios,
		Leido:     a.ahora().Unix(),
	}
	if fichero.Episodios == nil {
		fichero.Episodios = []feed.Episodio{}
	}
	if err := disco.GuardarJSON(a.rutaEpisodios(podcast.ID), fichero); err != nil {
		return Podcast{}, err
	}
	podcasts := append(a.copiaPodcasts(), podcast)
	if err := disco.GuardarJSON(a.ruta(FicheroSuscripciones), suscripcionesDoc{Podcasts: podcasts}); err != nil {
		return Podcast{}, err
	}
	a.podcasts = podcasts
	a.episodios[podcast.ID] = fichero
	return podcast, nil
}

// CambiarAjustes aplica los campos no nulos (PUT /api/podcasts/:id).
func (a *Almacen) CambiarAjustes(id string, cambios CambiosAjustes) (Podcast, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	i := a.indice(id)
	if i < 0 {
		return Podcast{}, fallo.Nuevo(404, "Ese podcast ya no está en tus suscripciones")
	}
	podcasts := a.copiaPodcasts()
	ajustes := &podcasts[i].Ajustes

	if cambios.Velocidad != nil {
		if *cambios.Velocidad < VelocidadMinima || *cambios.Velocidad > VelocidadMaxima {
			return Podcast{}, fallo.Nuevo(400, fmt.Sprintf("La velocidad tiene que estar entre %.1f y %.1f", VelocidadMinima, VelocidadMaxima))
		}
		ajustes.Velocidad = *cambios.Velocidad
	}
	if cambios.Orden != nil {
		if *cambios.Orden != OrdenNuevos && *cambios.Orden != OrdenAntiguos {
			return Podcast{}, fallo.Nuevo(400, "El orden tiene que ser «nuevos» o «antiguos»")
		}
		ajustes.Orden = *cambios.Orden
	}
	if cambios.Realce != nil {
		ajustes.Realce = *cambios.Realce
	}
	if cambios.Favorito != nil {
		ajustes.Favorito = *cambios.Favorito
	}
	if cambios.AutoDescargar != nil {
		if *cambios.AutoDescargar < 0 {
			return Podcast{}, fallo.Nuevo(400, "La auto-descarga no puede ser negativa")
		}
		ajustes.AutoDescargar = *cambios.AutoDescargar
	}

	if err := disco.GuardarJSON(a.ruta(FicheroSuscripciones), suscripcionesDoc{Podcasts: podcasts}); err != nil {
		return Podcast{}, err
	}
	a.podcasts = podcasts
	return podcasts[i], nil
}

// Quitar da de baja una suscripción: borra su fichero de episodios y sus
// entradas de estado y cola. Con conDescargas=true quita además las entradas de
// descarga y devuelve las descargas quitadas para que quien llama borre sus
// ficheros (el almacén no toca el audio).
func (a *Almacen) Quitar(id string, conDescargas bool) ([]Descarga, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	i := a.indice(id)
	if i < 0 {
		return nil, fallo.Nuevo(404, "Ese podcast ya no está en tus suscripciones")
	}

	podcasts := a.copiaPodcasts()
	podcasts = append(podcasts[:i], podcasts[i+1:]...)
	episodios := a.episodios[id].Episodios

	estado := Estado{
		Episodios: a.copiaEstados(),
		Cola:      []string{},
		Sonando:   a.estado.Sonando,
	}
	quitados := map[string]bool{}
	for _, e := range episodios {
		delete(estado.Episodios, e.ID)
		quitados[e.ID] = true
	}
	for _, eid := range a.estado.Cola {
		if !quitados[eid] {
			estado.Cola = append(estado.Cola, eid)
		}
	}
	if quitados[estado.Sonando] {
		estado.Sonando = ""
	}

	descargas := a.copiaDescargas()
	var quitadas []Descarga
	if conDescargas {
		for _, e := range episodios {
			if d, ok := descargas[e.ID]; ok {
				quitadas = append(quitadas, d)
				delete(descargas, e.ID)
			}
		}
	}

	if err := disco.GuardarJSON(a.ruta(FicheroEstado), estado); err != nil {
		return nil, err
	}
	if err := disco.GuardarJSON(a.ruta(FicheroDescargas), descargas); err != nil {
		return nil, err
	}
	if err := disco.GuardarJSON(a.ruta(FicheroSuscripciones), suscripcionesDoc{Podcasts: podcasts}); err != nil {
		return nil, err
	}
	if err := os.Remove(a.rutaEpisodios(id)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("no se pudo borrar los episodios de %s: %w", id, err)
	}

	a.podcasts = podcasts
	delete(a.episodios, id)
	a.estado = estado
	a.descargas = descargas
	return quitadas, nil
}

// Cabeceras devuelve el ETag y el Last-Modified guardados del feed de un
// podcast, para el refresco condicional.
func (a *Almacen) Cabeceras(id string) (string, string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	f := a.episodios[id]
	return f.ETag, f.Modificado
}

// ajustesPorDefecto son los ajustes de un podcast recién suscrito.
func ajustesPorDefecto() AjustesPodcast {
	return AjustesPodcast{Velocidad: 1, Orden: OrdenNuevos}
}

// normalizarEstado deja el estado recién leído con sus mapas y listas no nulos.
func normalizarEstado(estado Estado) Estado {
	if estado.Episodios == nil {
		estado.Episodios = map[string]EstadoEpisodio{}
	}
	if estado.Cola == nil {
		estado.Cola = []string{}
	}
	return estado
}

// ruta arma la ruta de un fichero de la carpeta del módulo.
func (a *Almacen) ruta(nombre string) string { return filepath.Join(a.base, nombre) }

// rutaEpisodios arma la ruta del fichero de episodios de un podcast.
func (a *Almacen) rutaEpisodios(id string) string {
	return filepath.Join(a.base, CarpetaEpisodios, id+".json")
}

// indice devuelve la posición del podcast o -1. Hay que tener el mutex.
func (a *Almacen) indice(id string) int {
	for i, p := range a.podcasts {
		if p.ID == id {
			return i
		}
	}
	return -1
}

// podcastDe busca un podcast por id. Hay que tener el mutex.
func (a *Almacen) podcastDe(id string) (Podcast, bool) {
	if i := a.indice(id); i >= 0 {
		return a.podcasts[i], true
	}
	return Podcast{}, false
}

// buscarFeed busca por URL de feed normalizada. Hay que tener el mutex.
func (a *Almacen) buscarFeed(feedURL string) (Podcast, bool) {
	objetivo := strings.TrimSpace(feedURL)
	for _, p := range a.podcasts {
		if strings.TrimSpace(p.Feed) == objetivo {
			return p, true
		}
	}
	return Podcast{}, false
}

// copiaPodcasts devuelve una copia de la lista.
func (a *Almacen) copiaPodcasts() []Podcast {
	podcasts := make([]Podcast, len(a.podcasts))
	copy(podcasts, a.podcasts)
	return podcasts
}

// copiaDescargas devuelve una copia del mapa de descargas.
func (a *Almacen) copiaDescargas() map[string]Descarga {
	descargas := make(map[string]Descarga, len(a.descargas))
	for eid, d := range a.descargas {
		descargas[eid] = d
	}
	return descargas
}

// copiaEstados devuelve una copia del mapa de estados. Hay que tener el mutex.
func (a *Almacen) copiaEstados() map[string]EstadoEpisodio {
	estados := make(map[string]EstadoEpisodio, len(a.estado.Episodios))
	for eid, est := range a.estado.Episodios {
		estados[eid] = est
	}
	return estados
}

// ordenarPorFecha deja los episodios con la fecha más reciente primero.
func ordenarPorFecha(episodios []EpisodioEstado) {
	sort.SliceStable(episodios, func(i, j int) bool {
		return episodios[i].Fecha > episodios[j].Fecha
	})
}
