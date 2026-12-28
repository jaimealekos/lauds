package soulseek

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"

	"lauds/modules/lauds/servidor/edicion/ficheros"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/soulseek/puntuacion"
	"lauds/modules/lauds/servidor/soulseek/trabajos"
	"lauds/modules/lauds/servidor/web"
)

const (
	mensajeFaltanArtistaDisco = "Faltan el artista o el disco"
	mensajeAnioInvalido       = "Año no válido: tiene que estar entre 0 y 9999"
	mensajeCaratulaInvalida   = "Carátula no válida"
	mensajeLimpiar            = "Para limpiar la lista hace falta ?terminados=1"
	mensajeYaActivo           = "Ya hay una descarga en marcha de ese disco: mírala en Descargas"
	mensajeNoReintentable     = "Solo se puede reintentar un trabajo fallido o cancelado"
	mensajeSinCarpetasMusica  = "Para llevar discos a la biblioteca, indica antes tus carpetas de música en Ajustes › Sonido › Módulos › Edición"
	anioMaximo                = 9999
)

// datosDisco es el cuerpo de un trabajo.
type datosDisco struct {
	Artista       string `json:"artista"`
	Disco         string `json:"disco"`
	Anio          int    `json:"anio"`
	RGMBID        string `json:"rgmbid"`
	Caratula      string `json:"caratula"`
	Destino       string `json:"destino"`
	NombreCarpeta string `json:"nombreCarpeta"`
}

// discoValidado son los datos de un disco ya comprobados.
type discoValidado struct {
	datosDisco
	carpetaDescargas string
}

// validarDisco comprueba artista, disco, año, carátula, destino (dentro de una
// raíz, carpeta existente), nombre de carpeta y carpeta de descargas. Deja
// artista y disco recortados y el destino limpio.
func (r *Rutas) validarDisco(req *http.Request, srv plex.Servidor, d datosDisco) (discoValidado, error) {
	d.Artista, d.Disco = strings.TrimSpace(d.Artista), strings.TrimSpace(d.Disco)
	if d.Artista == "" || d.Disco == "" {
		return discoValidado{}, fallo.Nuevo(http.StatusBadRequest, mensajeFaltanArtistaDisco)
	}
	if d.Anio < 0 || d.Anio > anioMaximo {
		return discoValidado{}, fallo.Nuevo(http.StatusBadRequest, mensajeAnioInvalido)
	}
	if d.Caratula != "" && !strings.HasPrefix(d.Caratula, prefijoCaratula) {
		return discoValidado{}, fallo.Nuevo(http.StatusBadRequest, mensajeCaratulaInvalida)
	}
	traductor := r.ajustes().Traductor()
	if !traductor.Hay() {
		return discoValidado{}, fallo.Nuevo(http.StatusConflict, mensajeSinCarpetasMusica)
	}
	guarda, err := ficheros.NuevaGuarda(traductor.Locales())
	if err != nil {
		return discoValidado{}, err
	}
	destino, err := guarda.Dentro(d.Destino)
	if err != nil {
		return discoValidado{}, err
	}
	if info, err := os.Stat(destino); err != nil || !info.IsDir() {
		return discoValidado{}, fallo.Nuevo(http.StatusBadRequest,
			fmt.Sprintf("La carpeta de destino no existe: %s", destino))
	}
	if err := ficheros.ComprobarNombre(d.NombreCarpeta); err != nil {
		return discoValidado{}, err
	}
	descargas, err := trabajos.CarpetaDescargas(r.ajustes().SoulseekCarpetaDescargas, guarda.Raices())
	if err != nil {
		return discoValidado{}, fallo.Nuevo(http.StatusBadRequest, err.Error())
	}
	d.Destino = destino
	return discoValidado{datosDisco: d, carpetaDescargas: descargas}, nil
}

// crearTrabajoRuta atiende POST /api/soulseek/trabajos.
func (r *Rutas) crearTrabajoRuta(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	srv, err := r.comprobarModulo(req)
	if err != nil {
		return err
	}
	var cuerpo struct {
		datosDisco
		Busqueda string `json:"busqueda"`
		Fuente   string `json:"fuente"`
		Suelto   bool   `json:"suelto"`
		Fichero  string `json:"fichero"` // ruta de red de una pista concreta (suelto de una sola)
		Tamano   int64  `json:"tamano"`  // su tamaño, si se sabe
	}
	if err := web.LeerJSON(req, &cuerpo); err != nil {
		return err
	}
	if cuerpo.Suelto {
		return r.crearSueltoRuta(w, req, srv, cuerpo.Busqueda, cuerpo.Fuente, cuerpo.Fichero, cuerpo.Tamano)
	}
	d, err := r.validarDisco(req, srv, cuerpo.datosDisco)
	if err != nil {
		return err
	}
	busqueda, err := r.verBusqueda(cuerpo.Busqueda)
	if err != nil {
		return err
	}
	// En «siempre» el motor ya está conectado o lo gestiona la sesión; en
	// Hit&Run hay que conectar antes de crear el trabajo.
	if r.esHitRun() {
		if err := r.asegurar(req.Context(), req.Method, req.URL.Path); err != nil {
			return err
		}
	}
	var elegida *puntuacion.Fuente
	for i := range busqueda.Fuentes {
		if busqueda.Fuentes[i].ID == cuerpo.Fuente {
			elegida = &busqueda.Fuentes[i]
			break
		}
	}
	if elegida == nil {
		return fallo.Nuevo(http.StatusNotFound, mensajeFuenteNoEsta)
	}
	trabajo, err := r.trabajos.Crear(trabajos.Peticion{
		Busqueda:         busqueda.ID,
		Fuente:           *elegida,
		Alternativas:     puntuacion.Alternativas(busqueda.Fuentes, *elegida, nil),
		Pistas:           r.pistasDe(busqueda.ID),
		Artista:          d.Artista,
		Disco:            d.Disco,
		Anio:             d.Anio,
		RGMBID:           d.RGMBID,
		Caratula:         d.Caratula,
		Destino:          d.Destino,
		NombreCarpeta:    d.NombreCarpeta,
		CarpetaDescargas: d.carpetaDescargas,
		Servidor:         srv,
	})
	if err != nil {
		return errorDeCrear(err, d.NombreCarpeta, d.Destino)
	}
	web.EnviarJSON(w, http.StatusCreated, trabajo, nil)
	return nil
}

// errorDeCrear traduce los errores centinela de trabajos a su 409 con el texto
// fijo; el resto sigue como está.
func errorDeCrear(err error, nombre, destino string) error {
	switch {
	case errors.Is(err, trabajos.ErrYaActivo):
		return fallo.Nuevo(http.StatusConflict, mensajeYaActivo)
	case errors.Is(err, trabajos.ErrYaExiste):
		return fallo.Nuevo(http.StatusConflict,
			fmt.Sprintf("Ya existe «%s» en %s: cambia el nombre de la carpeta", nombre, destino))
	}
	return err
}

// listarTrabajosRuta atiende GET /api/soulseek/trabajos.
func (r *Rutas) listarTrabajosRuta(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if _, err := r.comprobarModulo(req); err != nil {
		return err
	}
	r.tocarSiHayAlgoVivo()
	lista := r.trabajos.Listar()
	if lista == nil {
		lista = []trabajos.Trabajo{}
	}
	web.EnviarJSON(w, http.StatusOK, lista, nil)
	return nil
}

// reintentarTrabajoRuta atiende POST /api/soulseek/trabajos/:id/reintentar.
func (r *Rutas) reintentarTrabajoRuta(w http.ResponseWriter, req *http.Request, p web.Params) error {
	if _, err := r.comprobarModulo(req); err != nil {
		return err
	}
	id := p["id"]
	if !reIDTrabajo.MatchString(id) {
		return fallo.Nuevo(http.StatusNotFound, mensajeTrabajoNoEsta)
	}
	if r.esHitRun() {
		if err := r.asegurar(req.Context(), req.Method, req.URL.Path); err != nil {
			return err
		}
	}
	trabajo, err := r.trabajos.Reintentar(id)
	switch {
	case errors.Is(err, trabajos.ErrNoExiste):
		return fallo.Nuevo(http.StatusNotFound, mensajeTrabajoNoEsta)
	case errors.Is(err, trabajos.ErrNoReintentable):
		return fallo.Nuevo(http.StatusConflict, mensajeNoReintentable)
	case errors.Is(err, trabajos.ErrYaActivo):
		return fallo.Nuevo(http.StatusConflict, mensajeYaActivo)
	case err != nil:
		return err
	}
	web.EnviarJSON(w, http.StatusOK, trabajo, nil)
	return nil
}

// cancelarTrabajoRuta atiende DELETE /api/soulseek/trabajos/:id.
func (r *Rutas) cancelarTrabajoRuta(w http.ResponseWriter, req *http.Request, p web.Params) error {
	if _, err := r.comprobarModulo(req); err != nil {
		return err
	}
	id := p["id"]
	if !reIDTrabajo.MatchString(id) {
		return fallo.Nuevo(http.StatusNotFound, mensajeTrabajoNoEsta)
	}
	if err := r.trabajos.Cancelar(id); err != nil {
		if errors.Is(err, trabajos.ErrNoExiste) {
			return fallo.Nuevo(http.StatusNotFound, mensajeTrabajoNoEsta)
		}
		return err
	}
	web.Enviar(w, http.StatusNoContent, nil, nil)
	return nil
}

// limpiarTrabajosRuta atiende DELETE /api/soulseek/trabajos?terminados=1.
func (r *Rutas) limpiarTrabajosRuta(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if _, err := r.comprobarModulo(req); err != nil {
		return err
	}
	if req.URL.Query().Get("terminados") != "1" {
		return fallo.Nuevo(http.StatusBadRequest, mensajeLimpiar)
	}
	if err := r.trabajos.LimpiarTerminados(); err != nil {
		return err
	}
	web.Enviar(w, http.StatusNoContent, nil, nil)
	return nil
}
