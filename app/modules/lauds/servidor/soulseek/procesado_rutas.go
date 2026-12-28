package soulseek

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"lauds/modules/lauds/servidor/caratulas"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/soulseek/procesado"
	"lauds/modules/lauds/servidor/soulseek/protocolo"
	"lauds/modules/lauds/servidor/soulseek/puntuacion"
	"lauds/modules/lauds/servidor/soulseek/trabajos"
	"lauds/modules/lauds/servidor/web"
)

const (
	mensajeNoProcesable        = "Solo se puede procesar un trabajo que espera en «Procesar»"
	mensajeRGMBID              = "El identificador de MusicBrainz del disco no es válido"
	mensajeSinCaratula         = "Este trabajo no tiene carátula propuesta"
	mensajeCaratulaPropiaFalta = "Falta la imagen"
	mensajeCaratulaPropiaMala  = "La carátula tiene que ser JPEG o PNG"
)

// topeCaratulaPropia es lo máximo que se acepta de la imagen que el usuario
// sube como carátula de un trabajo (15 MB).
const topeCaratulaPropia = 15 << 20

var reRGMBID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// opcionesProcesado son las dependencias de la propuesta: MusicBrainz solo
// si soulseekEtiquetar está encendido.
func (r *Rutas) opcionesProcesado() procesado.Opciones {
	o := procesado.Opciones{Lector: r.lector}
	if r.catalogo != nil && r.ajustes().SoulseekEtiquetar {
		o.Catalogo, o.Portadas = r.catalogo, r.catalogo
	}
	return o
}

// crearSueltoRuta atiende POST /api/soulseek/trabajos con suelto=true: baja
// una carpeta de la búsqueda sin disco asignado y la deja por procesar. Con
// `fichero` (una ruta de red) baja solo esa pista, no la carpeta entera (T49).
func (r *Rutas) crearSueltoRuta(w http.ResponseWriter, req *http.Request, srv plex.Servidor, idBusqueda, idFuente, fichero string, tamano int64) error {
	descargas, err := r.carpetaDescargas()
	if err != nil {
		return err
	}
	busqueda, err := r.verBusqueda(idBusqueda)
	if err != nil {
		return err
	}
	if r.esHitRun() {
		if err := r.asegurar(req.Context(), req.Method, req.URL.Path); err != nil {
			return err
		}
	}
	var elegida *puntuacion.Fuente
	for i := range busqueda.Fuentes {
		if busqueda.Fuentes[i].ID == idFuente {
			elegida = &busqueda.Fuentes[i]
			break
		}
	}
	if elegida == nil {
		return fallo.Nuevo(http.StatusNotFound, mensajeFuenteNoEsta)
	}
	fuente := *elegida
	unFichero := false
	if fichero != "" {
		if elegida.Carpeta == "" || protocolo.NombreDe(fichero) == "" ||
			!strings.HasPrefix(fichero, elegida.Carpeta+`\`) {
			return fallo.Nuevo(http.StatusBadRequest, mensajePistaFuera)
		}
		if tamano <= 0 {
			tamano = -1
		}
		fuente.Ficheros = []puntuacion.Fichero{{Nombre: protocolo.NombreDe(fichero), Ruta: fichero, Tamano: tamano}}
		unFichero = true
	}
	// T22: deduce artista y disco de la carpeta de red y busca una portada
	// fiable (MusicBrainz + Cover Art Archive); sin ella, el navegador pinta el
	// distintivo. El número de pistas del anuncio, si se conoce, filtra.
	nombre := protocolo.NombreDe(elegida.Carpeta)
	artista, _, _ := procesado.DatosDeCarpeta(nombre)
	if artista == "" {
		artista = elegida.Usuario
	}
	// T39: prueba las hipótesis de la ruta entera (artista en la carpeta de
	// arriba, subcarpetas técnicas…) y deja el usuario de Soulseek como último
	// recurso; sin portada fiable el navegador pinta el distintivo.
	rgmbid, caratula := "", ""
	if !unFichero {
		if id, ok := procesado.PortadaDeRuta(req.Context(), r.opcionesProcesado(), elegida.Carpeta, elegida.Pistas,
			procesado.Hipotesis{Artista: elegida.Usuario, Disco: procesado.AlbumDeRuta(elegida.Carpeta)}); ok {
			rgmbid = id
			caratula = prefijoCaratula + id
		}
	}
	trabajo, err := r.trabajos.Crear(trabajos.Peticion{
		Busqueda:         busqueda.ID,
		Fuente:           fuente,
		Suelto:           true,
		UnFichero:        unFichero,
		Artista:          artista,
		Disco:            nombre,
		RGMBID:           rgmbid,
		Caratula:         caratula,
		CarpetaDescargas: descargas,
		Servidor:         srv,
	})
	if err != nil {
		return err
	}
	web.EnviarJSON(w, http.StatusCreated, trabajo, nil)
	return nil
}

// carpetaDescargas es la carpeta de descargas según el ajuste y las raíces de
// música configuradas.
func (r *Rutas) carpetaDescargas() (string, error) {
	descargas, err := trabajos.CarpetaDescargas(r.ajustes().SoulseekCarpetaDescargas, r.raices())
	if err != nil {
		return "", fallo.Nuevo(http.StatusBadRequest, err.Error())
	}
	return descargas, nil
}

// raices son las carpetas de música configuradas en Edición.
func (r *Rutas) raices() []string {
	return r.ajustes().Traductor().Locales()
}

// porProcesar busca un trabajo por procesar y su carpeta; 404 si no existe y
// 409 si no está por procesar.
func (r *Rutas) porProcesar(id string) (trabajos.Trabajo, string, error) {
	if !reIDTrabajo.MatchString(id) {
		return trabajos.Trabajo{}, "", fallo.Nuevo(http.StatusNotFound, mensajeTrabajoNoEsta)
	}
	trabajo, carpeta, err := r.trabajos.CarpetaPorProcesar(id)
	switch {
	case errors.Is(err, trabajos.ErrNoExiste):
		return trabajos.Trabajo{}, "", fallo.Nuevo(http.StatusNotFound, mensajeTrabajoNoEsta)
	case errors.Is(err, trabajos.ErrNoProcesable):
		return trabajos.Trabajo{}, "", fallo.Nuevo(http.StatusConflict, mensajeNoProcesable)
	case err != nil:
		return trabajos.Trabajo{}, "", err
	}
	return trabajo, carpeta, nil
}

// vuelo es un cálculo de propuesta en curso: quien pida la propuesta del mismo
// trabajo espera su resultado en vez de lanzar otra consulta a MusicBrainz.
type vuelo struct {
	hecho chan struct{}
	p     procesado.Propuesta
	err   error
}

// proponerTrabajo calcula la propuesta de un trabajo ya descargado y, de paso,
// completa su carátula (Transferencias) si aún no tiene ninguna. Deduplica por
// id: si otro ya la está calculando, espera su resultado (T40).
func (r *Rutas) proponerTrabajo(ctx context.Context, id, carpeta, nombre string) (procesado.Propuesta, error) {
	v, propio := r.unirAVuelo(id)
	if !propio {
		select {
		case <-v.hecho:
			return v.p, v.err
		case <-ctx.Done():
			return procesado.Propuesta{}, ctx.Err()
		}
	}
	propuesta, err := procesado.Proponer(ctx, carpeta, nombre, r.opcionesProcesado())
	if err == nil {
		r.completarCaratula(id, propuesta)
	}
	r.cerrarVuelo(id, v, propuesta, err)
	return propuesta, err
}

// unirAVuelo apunta a quien calcula la propuesta de ese trabajo; propio es
// false si ya lo estaba calculando otro y hay que esperar su resultado.
func (r *Rutas) unirAVuelo(id string) (*vuelo, bool) {
	r.vuelosMu.Lock()
	defer r.vuelosMu.Unlock()
	if v, hay := r.vuelos[id]; hay {
		return v, false
	}
	v := &vuelo{hecho: make(chan struct{})}
	r.vuelos[id] = v
	return v, true
}

// cerrarVuelo deja el resultado a quien lo espere.
func (r *Rutas) cerrarVuelo(id string, v *vuelo, p procesado.Propuesta, err error) {
	r.vuelosMu.Lock()
	v.p, v.err = p, err
	delete(r.vuelos, id)
	close(v.hecho)
	r.vuelosMu.Unlock()
}

// completarCaratula pone al trabajo el rgmbid y la carátula que salen de la
// propuesta (T39), si no tenía ya ninguna. La imagen de la carpeta se sirve por
// /portada.
func (r *Rutas) completarCaratula(id string, p procesado.Propuesta) {
	switch p.Caratula.Origen {
	case procesado.OrigenMusicBrainz:
		if p.RGMBID != "" {
			r.trabajos.PonerCaratula(id, p.RGMBID, prefijoCaratula+p.RGMBID)
		}
	case procesado.OrigenCarpeta, procesado.OrigenIncrustada:
		r.trabajos.PonerCaratula(id, p.RGMBID, "/api/soulseek/trabajos/"+id+"/portada")
	}
}

// propuestaRuta atiende GET /api/soulseek/trabajos/:id/propuesta: devuelve la
// propuesta guardada si sigue valiendo y, si no, la recalcula y la guarda.
func (r *Rutas) propuestaRuta(w http.ResponseWriter, req *http.Request, p web.Params) error {
	if _, err := r.comprobarModulo(req); err != nil {
		return err
	}
	id := p["id"]
	trabajo, carpeta, err := r.porProcesar(id)
	if err != nil {
		return err
	}
	if guardada, ok := r.trabajos.PropuestaGuardada(id); ok {
		web.EnviarJSON(w, http.StatusOK, guardada, nil)
		return nil
	}
	// La firma se captura antes de proponer: si la carpeta cambia mientras se
	// calcula, la propuesta vieja no se guarda con una firma que la valide.
	firma := r.trabajos.FirmaDe(id)
	propuesta, err := r.proponerTrabajo(req.Context(), id, carpeta, trabajo.Disco)
	if err != nil {
		return err
	}
	r.trabajos.GuardarPropuesta(id, propuesta, firma)
	web.EnviarJSON(w, http.StatusOK, propuesta, nil)
	return nil
}

// portadaRuta atiende GET /api/soulseek/trabajos/:id/portada: sirve la imagen
// de la propia carpeta del trabajo (cover.jpg, folder.jpg, front.jpg…) de
// cualquier estado. 404 si no hay ninguna.
func (r *Rutas) portadaRuta(w http.ResponseWriter, req *http.Request, p web.Params) error {
	if _, err := r.comprobarModulo(req); err != nil {
		return err
	}
	id := p["id"]
	if !reIDTrabajo.MatchString(id) {
		return fallo.Nuevo(http.StatusNotFound, mensajeTrabajoNoEsta)
	}
	_, carpeta, err := r.trabajos.CarpetaDe(id)
	if errors.Is(err, trabajos.ErrNoExiste) {
		return fallo.Nuevo(http.StatusNotFound, mensajeTrabajoNoEsta)
	}
	if err != nil {
		return err
	}
	audio, err := procesado.Audio(carpeta)
	if errors.Is(err, fs.ErrNotExist) {
		return fallo.Nuevo(http.StatusNotFound, mensajeSinCaratula)
	}
	if err != nil {
		// No es que falte la carpeta: un fallo real (permisos, E/S…) se registra
		// y sube como 500, no se disfraza de 404.
		return err
	}
	elegida := procesado.ElegirCaratula(req.Context(), carpeta, audio, "", procesado.Opciones{Lector: r.lector})
	if elegida.Caratula.Origen == procesado.OrigenNinguna {
		return fallo.Nuevo(http.StatusNotFound, mensajeSinCaratula)
	}
	enviarCaratula(w, elegida)
	return nil
}

// enviarCaratula sirve una carátula ya validada por procesado, sin dejar que el
// navegador deduzca otro tipo de su contenido, que viene de un par remoto.
func enviarCaratula(w http.ResponseWriter, elegida procesado.Elegida) {
	web.Enviar(w, http.StatusOK, elegida.Datos, map[string]string{
		"Content-Type":           elegida.Mime,
		"X-Content-Type-Options": "nosniff",
	})
}

// caratulaPropuestaRuta atiende GET /api/soulseek/trabajos/:id/caratula: la
// carátula de la carpeta (la suelta o la incrustada) o, con ?rgmbid= y
// soulseekEtiquetar, la de Cover Art Archive si la local falta o es pequeña.
// 404 si no hay ninguna. No calcula la propuesta entera.
func (r *Rutas) caratulaPropuestaRuta(w http.ResponseWriter, req *http.Request, p web.Params) error {
	if _, err := r.comprobarModulo(req); err != nil {
		return err
	}
	rgmbid := req.URL.Query().Get("rgmbid")
	if rgmbid != "" && !reRGMBID.MatchString(rgmbid) {
		return fallo.Nuevo(http.StatusBadRequest, mensajeRGMBID)
	}
	_, carpeta, err := r.porProcesar(p["id"])
	if err != nil {
		return err
	}
	audio, err := procesado.Audio(carpeta)
	if err != nil {
		return err
	}
	elegida := procesado.ElegirCaratula(req.Context(), carpeta, audio, rgmbid, r.opcionesProcesado())
	if elegida.Caratula.Origen == procesado.OrigenNinguna {
		return fallo.Nuevo(http.StatusNotFound, mensajeSinCaratula)
	}
	enviarCaratula(w, elegida)
	return nil
}

// caratulaPropiaRuta atiende POST /api/soulseek/trabajos/:id/caratula-propia:
// la imagen cruda (JPEG o PNG, hasta topeCaratulaPropia) que el usuario sube
// como carátula del trabajo. Se guarda junto a su carpeta y desde entonces es
// la carátula elegida, por delante del arte de la carpeta y de la búsqueda.
func (r *Rutas) caratulaPropiaRuta(w http.ResponseWriter, req *http.Request, p web.Params) error {
	if _, err := r.comprobarModulo(req); err != nil {
		return err
	}
	id := p["id"]
	if !reIDTrabajo.MatchString(id) {
		return fallo.Nuevo(http.StatusNotFound, mensajeTrabajoNoEsta)
	}
	if _, _, err := r.porProcesar(id); err != nil {
		return err
	}
	datos, err := web.LeerCuerpo(req, topeCaratulaPropia)
	if err != nil {
		return err
	}
	if len(datos) == 0 {
		return fallo.Nuevo(http.StatusBadRequest, mensajeCaratulaPropiaFalta)
	}
	ext := ""
	switch http.DetectContentType(datos) {
	case "image/jpeg":
		ext = "jpg"
	case "image/png":
		ext = "png"
	default:
		return fallo.Nuevo(http.StatusBadRequest, mensajeCaratulaPropiaMala)
	}
	if err := r.trabajos.GuardarCaratulaPropia(id, ext, datos); err != nil {
		switch {
		case errors.Is(err, trabajos.ErrNoExiste):
			return fallo.Nuevo(http.StatusNotFound, mensajeTrabajoNoEsta)
		case errors.Is(err, trabajos.ErrNoProcesable):
			return fallo.Nuevo(http.StatusConflict, mensajeNoProcesable)
		}
		return err
	}
	ancho, alto := caratulas.MedirCaratula(datos)
	web.EnviarJSON(w, http.StatusOK, procesado.Caratula{Origen: procesado.OrigenPropia, Ancho: ancho, Alto: alto}, nil)
	return nil
}

// cuerpoProcesar es el cuerpo de POST /api/soulseek/trabajos/:id/procesar.
type cuerpoProcesar struct {
	Artista       string                  `json:"artista"`
	Disco         string                  `json:"disco"`
	Anio          string                  `json:"anio"`
	RGMBID        string                  `json:"rgmbid"`
	Pistas        []trabajos.PistaProceso `json:"pistas"`
	Caratula      *caratulaCuerpo         `json:"caratula"` // elegida a mano (T41)
	Destino       string                  `json:"destino"`
	NombreCarpeta string                  `json:"nombreCarpeta"`
}

// caratulaCuerpo es la carátula que el usuario eligió a mano en la pestaña
// Procesar: de MusicBrainz (rgmbid) o de iTunes (url).
type caratulaCuerpo struct {
	Origen string `json:"origen"`
	RGMBID string `json:"rgmbid"`
	URL    string `json:"url"`
}

// caratulaElegida valida la carátula elegida a mano (T41): UUID de MusicBrainz
// o URL https de la CDN de iTunes. nil = no se fuerza ninguna.
func caratulaElegida(c *caratulaCuerpo) (*trabajos.CaratulaForzada, error) {
	if c == nil {
		return nil, nil
	}
	switch c.Origen {
	case "musicbrainz":
		if !reRGMBID.MatchString(c.RGMBID) {
			return nil, fallo.Nuevo(http.StatusBadRequest, mensajeCaratulaInvalida)
		}
		return &trabajos.CaratulaForzada{Origen: "musicbrainz", RGMBID: c.RGMBID}, nil
	case "itunes":
		if !caratulas.URLItunesValida(c.URL) {
			return nil, fallo.Nuevo(http.StatusBadRequest, mensajeCaratulaInvalida)
		}
		return &trabajos.CaratulaForzada{Origen: "itunes", URL: c.URL}, nil
	case "deezer":
		if !caratulas.URLDeezerValida(c.URL) {
			return nil, fallo.Nuevo(http.StatusBadRequest, mensajeCaratulaInvalida)
		}
		return &trabajos.CaratulaForzada{Origen: "deezer", URL: c.URL}, nil
	default:
		return nil, fallo.Nuevo(http.StatusBadRequest, mensajeCaratulaInvalida)
	}
}

// anioDe lee el año del cuerpo: "" es sin año.
func anioDe(texto string) (int, error) {
	texto = strings.TrimSpace(texto)
	if texto == "" {
		return 0, nil
	}
	anio, err := strconv.Atoi(texto)
	if err != nil || anio < 0 || anio > anioMaximo {
		return 0, fallo.Nuevo(http.StatusBadRequest, mensajeAnioInvalido)
	}
	return anio, nil
}

// procesarRuta atiende POST /api/soulseek/trabajos/:id/procesar.
func (r *Rutas) procesarRuta(w http.ResponseWriter, req *http.Request, p web.Params) error {
	srv, err := r.comprobarModulo(req)
	if err != nil {
		return err
	}
	id := p["id"]
	if !reIDTrabajo.MatchString(id) {
		return fallo.Nuevo(http.StatusNotFound, mensajeTrabajoNoEsta)
	}
	var cuerpo cuerpoProcesar
	if err := web.LeerJSON(req, &cuerpo); err != nil {
		return err
	}
	anio, err := anioDe(cuerpo.Anio)
	if err != nil {
		return err
	}
	if cuerpo.RGMBID != "" && !reRGMBID.MatchString(cuerpo.RGMBID) {
		return fallo.Nuevo(http.StatusBadRequest, mensajeRGMBID)
	}
	forzada, err := caratulaElegida(cuerpo.Caratula)
	if err != nil {
		return err
	}
	d, err := r.validarDisco(req, srv, datosDisco{
		Artista: cuerpo.Artista, Disco: cuerpo.Disco, Anio: anio, RGMBID: cuerpo.RGMBID,
		Destino: cuerpo.Destino, NombreCarpeta: cuerpo.NombreCarpeta,
	})
	if err != nil {
		return err
	}
	trabajo, err := r.trabajos.Procesar(id, trabajos.PeticionProcesar{
		Artista: d.Artista, Disco: d.Disco, Anio: d.Anio, RGMBID: d.RGMBID, Pistas: cuerpo.Pistas,
		Caratula: forzada,
		Destino:  d.Destino, NombreCarpeta: d.NombreCarpeta, Servidor: srv,
	})
	if err != nil {
		return errorDeProcesar(err, d.NombreCarpeta, d.Destino)
	}
	web.EnviarJSON(w, http.StatusOK, trabajo, nil)
	return nil
}

// errorDeProcesar traduce los errores centinela de Procesar a su estado HTTP.
func errorDeProcesar(err error, nombre, destino string) error {
	switch {
	case errors.Is(err, trabajos.ErrNoExiste):
		return fallo.Nuevo(http.StatusNotFound, mensajeTrabajoNoEsta)
	case errors.Is(err, trabajos.ErrNoProcesable):
		return fallo.Nuevo(http.StatusConflict, mensajeNoProcesable)
	case errors.Is(err, trabajos.ErrProcesoInvalido):
		return fallo.Nuevo(http.StatusBadRequest, err.Error())
	}
	return errorDeCrear(err, nombre, destino)
}
