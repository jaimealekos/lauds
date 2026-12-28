// Rutas de la memoria de radio: historial, deseos y tiempo.
package radio

import (
	"net/http"
	"time"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/web"
)

// mensajeFecha es el 400 de un desde/hasta que no es AAAA-MM-DD.
const mensajeFecha = "La fecha tiene que tener la forma AAAA-MM-DD"

// registrarMemoria añade las rutas del historial, los deseos y el tiempo.
func (r *Rutas) registrarMemoria(e *web.Enrutador) {
	e.Registrar("GET", "/api/radio/historial/dias", r.historialDias)
	e.Registrar("GET", "/api/radio/historial", r.historialDelDia)
	e.Registrar("GET", "/api/radio/deseos", r.deseosLista)
	e.Registrar("POST", "/api/radio/deseos", r.deseosAnadir)
	e.Registrar("DELETE", "/api/radio/deseos/:id", r.deseosQuitar)
	e.Registrar("GET", "/api/radio/tiempo", r.tiempoPeriodo)
}

// historialDias es GET /api/radio/historial/dias.
func (r *Rutas) historialDias(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	dias, err := r.historial.Dias()
	if err != nil {
		return err
	}
	web.EnviarJSON(w, http.StatusOK, dias, nil)
	return nil
}

// historialDelDia es GET /api/radio/historial?dia=AAAA-MM-DD.
func (r *Rutas) historialDelDia(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	entradas, err := r.historial.Dia(req.URL.Query().Get("dia"))
	if err != nil {
		return err
	}
	web.EnviarJSON(w, http.StatusOK, entradas, nil)
	return nil
}

// deseosLista es GET /api/radio/deseos.
func (r *Rutas) deseosLista(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	web.EnviarJSON(w, http.StatusOK, r.deseos.Lista(), nil)
	return nil
}

// cuerpoDeseo es el cuerpo de POST /api/radio/deseos.
type cuerpoDeseo struct {
	Emisora string `json:"emisora"`
	Nombre  string `json:"nombre"`
	Titulo  string `json:"titulo"`
}

// deseosAnadir es POST /api/radio/deseos: 201 con el deseo nuevo, o 200 con
// `repetido:true` si ya estaba.
func (r *Rutas) deseosAnadir(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	var cuerpo cuerpoDeseo
	if err := leerJSON(req, &cuerpo); err != nil {
		return err
	}
	deseo, err := r.deseos.Anadir(cuerpo.Emisora, cuerpo.Nombre, cuerpo.Titulo)
	if err != nil {
		return err
	}
	estado := http.StatusCreated
	if deseo.Repetido {
		estado = http.StatusOK
	}
	web.EnviarJSON(w, estado, deseo, nil)
	return nil
}

// deseosQuitar es DELETE /api/radio/deseos/:id.
func (r *Rutas) deseosQuitar(w http.ResponseWriter, req *http.Request, p web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	id := p["id"]
	if !idValido(id, largoIDDeseo) {
		return fallo.Nuevo(http.StatusNotFound, mensajeDeseoNoEsta)
	}
	if err := r.deseos.Quitar(id); err != nil {
		return err
	}
	web.Enviar(w, http.StatusNoContent, nil, nil)
	return nil
}

// filaTiempo es una fila de GET /api/radio/tiempo, con el nombre de la emisora
// añadido desde la lista o el historial.
type filaTiempo struct {
	Dia      string `json:"dia"`
	Emisora  string `json:"emisora"`
	Nombre   string `json:"nombre"`
	Segundos int64  `json:"segundos"`
}

// tiempoPeriodo es GET /api/radio/tiempo: solo exige sesión, responde aunque
// el módulo esté apagado.
func (r *Rutas) tiempoPeriodo(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if err := r.comprobar(req, false); err != nil {
		return err
	}
	consulta := req.URL.Query()
	desde, hasta := consulta.Get("desde"), consulta.Get("hasta")
	if !fechaValida(desde) || !fechaValida(hasta) {
		return fallo.Nuevo(http.StatusBadRequest, mensajeFecha)
	}
	filas, err := r.tiempo.Periodo(desde, hasta)
	if err != nil {
		return err
	}
	salida := make([]filaTiempo, 0, len(filas))
	for _, fila := range filas {
		// El nombre sale de la lista actual; si la emisora ya no existe, del
		// que se guardó con el tiempo.
		nombre := fila.Nombre
		if _, ok := r.emisoras.Obtener(fila.Emisora); ok {
			nombre = r.nombreDe(fila.Emisora)
		}
		salida = append(salida, filaTiempo{
			Dia:      fila.Dia,
			Emisora:  fila.Emisora,
			Nombre:   nombre,
			Segundos: fila.Segundos,
		})
	}
	web.EnviarJSON(w, http.StatusOK, salida, nil)
	return nil
}

// fechaValida dice si el texto es vacío (sin límite) o una fecha AAAA-MM-DD.
func fechaValida(valor string) bool {
	if valor == "" {
		return true
	}
	_, err := time.Parse("2006-01-02", valor)
	return err == nil
}
