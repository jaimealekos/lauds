package podcasts

import (
	"net/http"
	"sort"
	"strings"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/podcasts/almacen"
	"lauds/modules/lauds/servidor/web"
)

// segundosMaximos es lo máximo que se suma de una vez al tiempo de un podcast
// (un día entero).
const segundosMaximos = 86400

// cuerpoEstado es el cuerpo de PUT /api/podcasts/estado.
type cuerpoEstado struct {
	IDs    []string `json:"ids"`
	Estado *string  `json:"estado"`
	Pos    *int     `json:"pos"`
}

// estadoPoner es PUT /api/podcasts/estado: el cambio en lote de P2.
func (r *Rutas) estadoPoner(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	var cuerpo cuerpoEstado
	if err := leerJSON(req, &cuerpo); err != nil {
		return err
	}
	resultado, err := r.almacen.Estados(cuerpo.IDs, cuerpo.Estado, cuerpo.Pos)
	if err != nil {
		return err
	}
	web.EnviarJSON(w, http.StatusOK, resultado, nil)
	return nil
}

// colaVer es GET /api/podcasts/cola.
func (r *Rutas) colaVer(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	cola, sonando := r.almacen.Cola()
	web.EnviarJSON(w, http.StatusOK, map[string]any{"cola": cola, "sonando": sonando}, nil)
	return nil
}

// colaGuardar es PUT /api/podcasts/cola.
func (r *Rutas) colaGuardar(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	var cuerpo struct {
		Cola    []string `json:"cola"`
		Sonando *string  `json:"sonando"`
	}
	if err := leerJSON(req, &cuerpo); err != nil {
		return err
	}
	cola, sonando, err := r.almacen.GuardarCola(cuerpo.Cola, cuerpo.Sonando)
	if err != nil {
		return err
	}
	web.EnviarJSON(w, http.StatusOK, map[string]any{"cola": cola, "sonando": sonando}, nil)
	return nil
}

// descargaItem es una descarga con su episodio, para ordenar.
type descargaItem struct {
	estado        almacen.EpisodioEstado
	descarga      almacen.Descarga
	podcastTitulo string
}

// descargasLista es GET /api/podcasts/descargas?orden=.
func (r *Rutas) descargasLista(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	orden := req.URL.Query().Get("orden")
	if orden == "" {
		orden = "descarga"
	}

	var items []descargaItem
	for eid, descarga := range r.almacen.Descargas() {
		estado, podcast, ok := r.almacen.Episodio(eid)
		if !ok {
			continue
		}
		items = append(items, descargaItem{estado: estado, descarga: descarga, podcastTitulo: podcast.Titulo})
	}
	if err := ordenarDescargas(items, orden); err != nil {
		return err
	}

	salida := make([]episodioRespuesta, 0, len(items))
	for i := range items {
		// Ya tenemos la descarga de la iteración anterior: solo le falta el
		// avance en curso, que vive en memoria. Nada de releer el almacén por fila.
		descarga := items[i].descarga
		descarga.Pct = r.descargas.Pct(items[i].estado.ID)
		salida = append(salida, episodioRespuesta{EpisodioEstado: items[i].estado, Descarga: &descarga})
	}
	web.EnviarJSON(w, http.StatusOK, salida, nil)
	return nil
}

// ordenarDescargas ordena la lista según el criterio. Un criterio desconocido
// es un 400.
func ordenarDescargas(items []descargaItem, orden string) error {
	switch orden {
	case "descarga":
		sort.SliceStable(items, func(i, j int) bool { return items[i].descarga.Fecha > items[j].descarga.Fecha })
	case "fecha":
		sort.SliceStable(items, func(i, j int) bool { return items[i].estado.Fecha > items[j].estado.Fecha })
	case "podcast":
		sort.SliceStable(items, func(i, j int) bool {
			a := strings.ToLower(items[i].podcastTitulo)
			b := strings.ToLower(items[j].podcastTitulo)
			if a != b {
				return a < b
			}
			return items[i].estado.Fecha > items[j].estado.Fecha
		})
	case "duracion":
		sort.SliceStable(items, func(i, j int) bool { return items[i].estado.Duracion > items[j].estado.Duracion })
	case "escuchado":
		sort.SliceStable(items, func(i, j int) bool {
			a := items[i].estado.Estado.Estado == almacen.EstadoEscuchado
			b := items[j].estado.Estado.Estado == almacen.EstadoEscuchado
			if a != b {
				return !a
			}
			return items[i].estado.Fecha > items[j].estado.Fecha
		})
	default:
		return fallo.Nuevo(http.StatusBadRequest, "El orden tiene que ser descarga, fecha, podcast, duracion o escuchado")
	}
	return nil
}

// descargasAnadir es POST /api/podcasts/descargas.
func (r *Rutas) descargasAnadir(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	var cuerpo struct {
		IDs []string `json:"ids"`
	}
	if err := leerJSON(req, &cuerpo); err != nil {
		return err
	}
	resultado := make(map[string]almacen.Descarga, len(cuerpo.IDs))
	for _, eid := range cuerpo.IDs {
		descarga, err := r.descargas.Encolar(eid)
		if err != nil {
			return err
		}
		resultado[eid] = descarga
	}
	web.EnviarJSON(w, http.StatusAccepted, resultado, nil)
	return nil
}

// descargasBorrar es DELETE /api/podcasts/descargas/:eid.
func (r *Rutas) descargasBorrar(w http.ResponseWriter, req *http.Request, p web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	if err := r.descargas.Borrar(p["eid"]); err != nil {
		return err
	}
	web.Enviar(w, http.StatusNoContent, nil, nil)
	return nil
}

// tiempoRespuesta es una fila de GET /api/podcasts/tiempo.
type tiempoRespuesta struct {
	Dia      string `json:"dia"`
	Podcast  string `json:"podcast"`
	Titulo   string `json:"titulo"`
	Segundos int    `json:"segundos"`
}

// tiempoSumar es POST /api/podcasts/tiempo (P16).
func (r *Rutas) tiempoSumar(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	var cuerpo struct {
		Podcast  string `json:"podcast"`
		Segundos int    `json:"segundos"`
	}
	if err := leerJSON(req, &cuerpo); err != nil {
		return err
	}
	if cuerpo.Segundos < 0 {
		return fallo.Nuevo(http.StatusBadRequest, "Los segundos no pueden ser negativos")
	}
	if cuerpo.Segundos > segundosMaximos {
		return fallo.Nuevo(http.StatusBadRequest, "Los segundos no pueden pasar de 86400")
	}
	if _, ok := r.almacen.Podcast(cuerpo.Podcast); !ok {
		return fallo.Nuevo(http.StatusNotFound, mensajeSinPodcast)
	}
	if err := r.almacen.SumarTiempo(cuerpo.Podcast, cuerpo.Segundos); err != nil {
		return err
	}
	web.Enviar(w, http.StatusNoContent, nil, nil)
	return nil
}

// tiempoVer es GET /api/podcasts/tiempo?desde=&hasta=. No exige el módulo
// encendido: laudstats lo consulta aunque Podcasts esté apagado.
func (r *Rutas) tiempoVer(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if err := r.comprobar(req, false); err != nil {
		return err
	}
	filas := r.almacen.Tiempo(req.URL.Query().Get("desde"), req.URL.Query().Get("hasta"))
	salida := make([]tiempoRespuesta, 0, len(filas))
	for _, fila := range filas {
		titulo := ""
		if podcast, ok := r.almacen.Podcast(fila.Podcast); ok {
			titulo = podcast.Titulo
		}
		salida = append(salida, tiempoRespuesta{
			Dia:      fila.Dia,
			Podcast:  fila.Podcast,
			Titulo:   titulo,
			Segundos: fila.Segundos,
		})
	}
	web.EnviarJSON(w, http.StatusOK, salida, nil)
	return nil
}
