package soulseek

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/soulseek/busqueda"
	"lauds/modules/lauds/servidor/soulseek/puntuacion"
	"lauds/modules/lauds/servidor/web"
)

// Busqueda es el estado de una búsqueda con sus fuentes ya puntuadas.
type Busqueda struct {
	ID         string              `json:"id"`
	Estado     string              `json:"estado"` // buscando|terminada
	Consulta   string              `json:"consulta"`
	Respuestas int                 `json:"respuestas"`
	Fuentes    []puntuacion.Fuente `json:"fuentes"` // nunca nil
	Ocultas    int                 `json:"ocultas"`
	Inicio     int64               `json:"inicio"`   // unix s: cuándo empezó (T24)
	Duracion   int                 `json:"duracion"` // segundos que escucha respuestas (T24)
}

// lanzarBusquedaRuta atiende POST /api/soulseek/busquedas.
func (r *Rutas) lanzarBusquedaRuta(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if _, err := r.comprobarModulo(req); err != nil {
		return err
	}
	var cuerpo struct {
		Consulta string                     `json:"consulta"`
		Artista  string                     `json:"artista"`
		Disco    string                     `json:"disco"`
		Pistas   []puntuacion.PistaEsperada `json:"pistas"`
	}
	if err := web.LeerJSON(req, &cuerpo); err != nil {
		return err
	}
	artista, disco := strings.TrimSpace(cuerpo.Artista), strings.TrimSpace(cuerpo.Disco)
	consulta := strings.TrimSpace(cuerpo.Consulta)
	libre := artista == "" && disco == "" && consulta != ""
	if artista == "" && disco == "" && !libre {
		return fallo.Nuevo(http.StatusBadRequest, mensajeBusquedaVacia)
	}
	m := r.motorActual()
	if m == nil {
		return fallo.Nuevo(http.StatusConflict, mensajeNoConectado)
	}
	if err := r.asegurar(req.Context(), req.Method, req.URL.Path); err != nil {
		return err
	}
	var id string
	var err error
	if libre {
		id, err = m.buscador.LanzarLibre(consulta)
	} else {
		id, err = m.buscador.Lanzar(strings.TrimSpace(artista + " " + disco))
	}
	switch {
	case errors.Is(err, busqueda.ErrVacia):
		return fallo.Nuevo(http.StatusBadRequest, mensajeBusquedaVacia)
	case errors.Is(err, busqueda.ErrDemasiadas):
		return fallo.Nuevo(http.StatusTooManyRequests,
			fmt.Sprintf("Hay demasiadas búsquedas en marcha (%d): espera a que acaben", maxBusquedas))
	case err != nil:
		return fallo.Nuevo(http.StatusServiceUnavailable, mensajeLanzar(err))
	}
	pistas := cuerpo.Pistas
	if libre || pistas == nil {
		pistas = []puntuacion.PistaEsperada{}
	}
	r.mu.Lock()
	r.pistas[id] = pistas
	if libre {
		r.libres[id] = true
	}
	r.mu.Unlock()
	web.EnviarJSON(w, http.StatusCreated, map[string]string{"id": id}, nil)
	return nil
}

// mensajeLanzar es el texto de un fallo al lanzar; busqueda ya antepone el
// prefijo cuando el fallo es de envío.
func mensajeLanzar(err error) string {
	if texto := err.Error(); strings.HasPrefix(texto, prefijoLanzar) {
		return texto
	}
	return prefijoLanzar + err.Error()
}

// verBusqueda lee una búsqueda y la puntúa. Un id mal formado, sin motor o
// desconocido es una búsqueda caducada (y se olvidan sus pistas).
func (r *Rutas) verBusqueda(id string) (Busqueda, error) {
	caducada := fallo.Nuevo(http.StatusNotFound, mensajeBusquedaCaduc)
	m := r.motorActual()
	if !reIDBusqueda.MatchString(id) || m == nil {
		return Busqueda{}, caducada
	}
	inst, err := m.buscador.Ver(id)
	if err != nil {
		if errors.Is(err, busqueda.ErrNoExiste) {
			r.olvidarPistas(id)
			return Busqueda{}, caducada
		}
		return Busqueda{}, err
	}
	r.mu.Lock()
	pistas := r.pistas[id]
	libre := r.libres[id]
	r.mu.Unlock()
	opciones := puntuacion.Opciones{
		Esperadas: pistas,
		Calidad:   r.ajustes().SoulseekCalidad,
		Historial: r.trabajos.Historial(),
	}
	if libre {
		// La búsqueda libre no filtra por calidad (lo hace el navegador) y enseña más fuentes.
		opciones.Calidad, opciones.Tope = "cualquiera", topeFuentesLibre
	}
	lista := puntuacion.Puntuar(inst.Resultados, opciones)
	estado := "buscando"
	if inst.Terminada {
		estado = "terminada"
	}
	return Busqueda{
		ID: id, Estado: estado, Consulta: inst.Consulta, Respuestas: inst.Respuestas,
		Fuentes: lista.Fuentes, Ocultas: lista.Ocultas,
		Inicio: inst.Inicio.Unix(), Duracion: int(inst.Duracion / time.Second),
	}, nil
}

// pistasDe devuelve las pistas guardadas de una búsqueda.
func (r *Rutas) pistasDe(id string) []puntuacion.PistaEsperada {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.pistas[id]
}

// olvidarPistas borra las pistas guardadas de una búsqueda y su marca de libre.
func (r *Rutas) olvidarPistas(id string) {
	r.mu.Lock()
	delete(r.pistas, id)
	delete(r.libres, id)
	r.mu.Unlock()
}

// verBusquedaRuta atiende GET /api/soulseek/busquedas/:id.
func (r *Rutas) verBusquedaRuta(w http.ResponseWriter, req *http.Request, p web.Params) error {
	if _, err := r.comprobarModulo(req); err != nil {
		return err
	}
	b, err := r.verBusqueda(p["id"])
	if err != nil {
		return err
	}
	// Solo una búsqueda aún viva mantiene la conexión.
	if b.Estado == "buscando" {
		r.tocar()
	}
	web.EnviarJSON(w, http.StatusOK, b, nil)
	return nil
}

// borrarBusquedaRuta atiende DELETE /api/soulseek/busquedas/:id: 204 siempre.
func (r *Rutas) borrarBusquedaRuta(w http.ResponseWriter, req *http.Request, p web.Params) error {
	if _, err := r.comprobarModulo(req); err != nil {
		return err
	}
	id := p["id"]
	if m := r.motorActual(); m != nil && reIDBusqueda.MatchString(id) {
		m.buscador.Borrar(id)
	}
	r.olvidarPistas(id)
	web.Enviar(w, http.StatusNoContent, nil, nil)
	return nil
}
