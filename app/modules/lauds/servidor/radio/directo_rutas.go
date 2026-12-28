// Rutas del directo: el flujo de audio, su estado y la previa de una emisora
// del catálogo. Se apoyan en el gestor de directo (radio-directo).
package radio

import (
	"context"
	"math"
	"net/http"
	"strconv"
	"time"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/radio/catalogo"
	"lauds/modules/lauds/servidor/radio/directo"
	"lauds/modules/lauds/servidor/radio/historial"
	"lauds/modules/lauds/servidor/web"
)

const (
	// estadoParada es la conexión de una emisora que no tiene sintonizador.
	estadoParada = "parada"
	// duracionPrevia es lo que se guarda en memoria la emisora de una previa.
	duracionPrevia = 10 * time.Minute
	// mensajeFaltaUUID es el 400 de la previa cuando no se indica el uuid.
	mensajeFaltaUUID = "Falta el uuid de la emisora"
)

// previaGuardada es una emisora del catálogo cacheada para servir previas.
type previaGuardada struct {
	emisora catalogo.Emisora
	en      time.Time
}

// registrarDirecto añade la previa (ruta fija) y el flujo y el estado de una
// emisora. La previa va antes que las paramétricas.
func (r *Rutas) registrarDirecto(e *web.Enrutador) {
	e.Registrar("GET", "/api/radio/previa", r.directoPrevia)
	e.Registrar("GET", "/api/radio/:id/flujo", r.directoFlujo)
	e.Registrar("GET", "/api/radio/:id/estado", r.directoEstado)
}

// directoFlujo es GET /api/radio/:id/flujo: sirve el audio de una emisora.
func (r *Rutas) directoFlujo(w http.ResponseWriter, req *http.Request, p web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	id := p["id"]
	if !idValido(id, largoIDEmisora) {
		return fallo.Nuevo(http.StatusNotFound, mensajeEmisoraNoEsta)
	}
	emisora, ok := r.emisoras.Obtener(id)
	if !ok {
		return fallo.Nuevo(http.StatusNotFound, mensajeEmisoraNoEsta)
	}
	return r.directo.Servir(w, req, id, emisora.URL, r.retrasoDe(req))
}

// entradaUltima es un título del historial con lo justo que pide el estado.
type entradaUltima struct {
	Hora   int64  `json:"h"`
	Titulo string `json:"t"`
}

// respuestaEstado es el estado del sintonizador con sus últimos títulos.
type respuestaEstado struct {
	directo.Estado
	Ultimos []entradaUltima `json:"ultimos"`
}

// directoEstado es GET /api/radio/:id/estado: la foto del sintonizador y los
// últimos títulos de la emisora.
func (r *Rutas) directoEstado(w http.ResponseWriter, req *http.Request, p web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	id := p["id"]
	if !idValido(id, largoIDEmisora) {
		return fallo.Nuevo(http.StatusNotFound, mensajeEmisoraNoEsta)
	}
	estado, ok := r.directo.Estado(id, r.retrasoDe(req))
	if !ok {
		estado = directo.Estado{Conexion: estadoParada}
	}
	web.EnviarJSON(w, http.StatusOK, respuestaEstado{
		Estado:  estado,
		Ultimos: ultimosDe(r.historial.Ultimos(id, 5)),
	}, nil)
	return nil
}

// directoPrevia es GET /api/radio/previa: suena una emisora del catálogo sin
// añadirla, con la caché de duracionPrevia.
func (r *Rutas) directoPrevia(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	uuid := req.URL.Query().Get("uuid")
	if uuid == "" {
		return fallo.Nuevo(http.StatusBadRequest, mensajeFaltaUUID)
	}
	emisora, err := r.previaDelCatalogo(req.Context(), uuid)
	if err != nil {
		return err
	}
	return r.directo.Servir(w, req, prefijoPrevia+uuid, emisora.URL, 0)
}

// previaDelCatalogo devuelve la emisora del catálogo, de la caché si aún vale.
func (r *Rutas) previaDelCatalogo(ctx context.Context, uuid string) (catalogo.Emisora, error) {
	r.previasMu.Lock()
	guardada, ok := r.previas[uuid]
	r.previasMu.Unlock()
	if ok && time.Since(guardada.en) < duracionPrevia {
		return guardada.emisora, nil
	}

	emisora, err := r.catalogo.PorUUID(ctx, uuid)
	if err != nil {
		return catalogo.Emisora{}, err
	}
	r.previasMu.Lock()
	// Al insertar se purgan las caducadas, para que el mapa no crezca sin fin.
	for clave, valor := range r.previas {
		if time.Since(valor.en) >= duracionPrevia {
			delete(r.previas, clave)
		}
	}
	r.previas[uuid] = previaGuardada{emisora: emisora, en: time.Now()}
	r.previasMu.Unlock()
	return emisora, nil
}

// retrasoDe lee el retraso de la query en segundos, lo deja en cero si no es un
// número válido o es negativo y lo recorta a lo que guarda el búfer.
func (r *Rutas) retrasoDe(req *http.Request) time.Duration {
	maximo := time.Duration(r.ajustes().RadioMinutosDirecto) * time.Minute
	segundos, err := strconv.ParseFloat(req.URL.Query().Get("retraso"), 64)
	if err != nil || math.IsNaN(segundos) || math.IsInf(segundos, 0) || segundos < 0 {
		return 0
	}
	if segundos >= maximo.Seconds() {
		return maximo
	}
	return time.Duration(segundos * float64(time.Second))
}

// ultimosDe traduce las entradas del historial a lo que publica el estado.
func ultimosDe(entradas []historial.Entrada) []entradaUltima {
	salida := make([]entradaUltima, 0, len(entradas))
	for _, e := range entradas {
		salida = append(salida, entradaUltima{Hora: e.Hora, Titulo: e.Titulo})
	}
	return salida
}
