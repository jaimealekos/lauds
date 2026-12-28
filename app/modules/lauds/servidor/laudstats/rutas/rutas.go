// Package rutas sirve la API HTTP de laudstats bajo /api/laudstats/..., con la
// misma sesión de lauds, la misma caché de cinco minutos y los mismos cuerpos,
// errores y códigos que el panel de starsmusic.
//
// Porta _filtros, _entero, _wrapped, _api, _calcular y do_GET/do_POST de
// starsmusic/app/server.py (86-134, 234-316, 377-385) y la ruta /api/estado de
// 305-315. Lo que desaparece (setup, login, logout, estáticos, config,
// credenciales, puerto y la firma de la cookie) es ahora cosa de lauds.
package rutas

import (
	"errors"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/laudstats/almacen"
	"lauds/modules/lauds/servidor/laudstats/detalle"
	"lauds/modules/lauds/servidor/laudstats/inspiracion"
	"lauds/modules/lauds/servidor/laudstats/metricas"
	"lauds/modules/lauds/servidor/laudstats/periodos"
	"lauds/modules/lauds/servidor/laudstats/plexapi"
	"lauds/modules/lauds/servidor/laudstats/sincro"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/plexdb"
	"lauds/modules/lauds/servidor/sesiones"
	"lauds/modules/lauds/servidor/web"
)

// Dependencias son los colaboradores que necesita Rutas. Loc es la misma zona
// horaria que usan Metricas y Periodos; Cliente sirve para construir la fuente
// HTTP de sincronización y Arranque es informativo para /estado.
type Dependencias struct {
	Almacen        *almacen.Almacen
	Metricas       *metricas.Calculadora
	Detalle        *detalle.Calculadora
	Inspiracion    *inspiracion.Calculadora
	Periodos       *periodos.Calculadora
	Sincro         *sincro.Sincronizador
	Sesiones       *sesiones.Almacen
	Loc            *time.Location
	Cliente        *plex.Cliente
	Arranque       time.Time
	EstadoBasePlex func() plexdb.Estado
}

// ttlCache y maxCache son TTL_CACHE_S y MAX_CACHE de server.py:33-37.
const (
	ttlCache = 300 * time.Second
	maxCache = 200
)

// entradaCache es una entrada de la caché: el instante en que se calculó y el
// dato ya calculado.
type entradaCache struct {
	en    time.Time
	datos any
}

// Rutas sirve la API de laudstats. fuenteFijada se pone a true bajo muFuente
// la primera vez que una petición con sesión válida intenta fijar la fuente
// HTTP del sincronizador; las siguientes no repiten el intento.
type Rutas struct {
	d Dependencias

	muFuente     sync.Mutex
	fuenteFijada bool

	muCache sync.Mutex
	cache   map[string]entradaCache
}

// Nuevo crea las rutas con sus dependencias.
func Nuevo(d Dependencias) *Rutas {
	return &Rutas{d: d, cache: make(map[string]entradaCache)}
}

// Registrar apunta las rutas en el enrutador. La ruta de cola va la última:
// el enrutador se queda con la primera que case y las literales tienen que
// probarse antes que ella.
func (r *Rutas) Registrar(e *web.Enrutador) {
	e.Registrar(http.MethodGet, "/api/laudstats/resumen", r.conCache(r.resumen))
	e.Registrar(http.MethodGet, "/api/laudstats/tops", r.conCache(r.tops))
	e.Registrar(http.MethodGet, "/api/laudstats/linea", r.conCache(r.linea))
	e.Registrar(http.MethodGet, "/api/laudstats/reloj", r.conCache(r.reloj))
	e.Registrar(http.MethodGet, "/api/laudstats/calor", r.conCache(r.calor))
	e.Registrar(http.MethodGet, "/api/laudstats/dispositivos", r.conCache(r.dispositivos))
	e.Registrar(http.MethodGet, "/api/laudstats/sesiones", r.conCache(r.sesionesResumen))
	e.Registrar(http.MethodGet, "/api/laudstats/descubrimiento", r.conCache(r.descubrimiento))
	e.Registrar(http.MethodGet, "/api/laudstats/biblioteca", r.conCache(r.biblioteca))
	e.Registrar(http.MethodGet, "/api/laudstats/inspiracion", r.conCache(r.inspiracion))
	e.Registrar(http.MethodGet, "/api/laudstats/artista", r.conCache(r.artista))
	e.Registrar(http.MethodGet, "/api/laudstats/wrapped", r.conCache(r.wrapped))
	e.Registrar(http.MethodGet, "/api/laudstats/detalle", r.conCache(r.detalle))
	e.Registrar(http.MethodGet, "/api/laudstats/escuchas", r.conCache(r.escuchas))
	e.Registrar(http.MethodGet, "/api/laudstats/estado", r.estado)
	e.Registrar(http.MethodPost, "/api/laudstats/sync", r.sync)
	e.Registrar(http.MethodGet, "/api/laudstats/:resto", r.desconocido)
}

// --- sesión y fuente de sincronización ---

// fijarFuenteAPI es la llamada real a Sincro.FijarFuenteAPI, aislada en una
// variable de paquete para que las pruebas puedan contar cuántas veces se
// invoca sin depender de una fuente Plex real (convención 5 de
// servidor-base).
var fijarFuenteAPI = func(s *sincro.Sincronizador, f sincro.FuenteAPI) {
	s.FijarFuenteAPI(f)
}

// requerirSesion exige sesión de lauds con la cuenta verificada. Con una
// válida, de paso intenta fijar la fuente HTTP del sincronizador (una sola vez
// en toda la vida de Rutas).
func (r *Rutas) requerirSesion(req *http.Request) (sesiones.Sesion, error) {
	s, ok := r.d.Sesiones.Obtener(req)
	if !ok || s.User == nil || s.User.UUID == "" {
		return sesiones.Sesion{}, fallo.Nuevo(http.StatusUnauthorized, "Sesión no iniciada")
	}
	r.fijarFuenteSiNecesario(req)
	return s, nil
}

// fijarFuenteSiNecesario hace el intento descrito en el contrato: bajo
// cerrojo, solo la primera petición con sesión válida llama a
// Sesiones.Servidor y, si hay servidor y Cliente, fija la fuente API.
func (r *Rutas) fijarFuenteSiNecesario(req *http.Request) {
	r.muFuente.Lock()
	if r.fuenteFijada {
		r.muFuente.Unlock()
		return
	}
	r.fuenteFijada = true
	r.muFuente.Unlock()

	srv, err := r.d.Sesiones.Servidor(req)
	if err == nil && r.d.Cliente != nil {
		fijarFuenteAPI(r.d.Sincro, plexapi.Nuevo(r.d.Cliente, srv))
	}
}

// --- caché (server.py:33-83, 236-254) ---

func (r *Rutas) desdeCache(clave string) (any, bool) {
	r.muCache.Lock()
	defer r.muCache.Unlock()
	ent, ok := r.cache[clave]
	if !ok || time.Since(ent.en) >= ttlCache {
		return nil, false
	}
	return ent.datos, true
}

// guardarEnCache anota la entrada y, si se pasa de maxCache, tira primero las
// caducadas y, si aún sobran, las más viejas.
func (r *Rutas) guardarEnCache(clave string, datos any) {
	r.muCache.Lock()
	defer r.muCache.Unlock()
	r.cache[clave] = entradaCache{en: time.Now(), datos: datos}
	if len(r.cache) <= maxCache {
		return
	}
	corte := time.Now().Add(-ttlCache)
	for k, v := range r.cache {
		if v.en.Before(corte) {
			delete(r.cache, k)
		}
	}
	if len(r.cache) <= maxCache {
		return
	}
	claves := make([]string, 0, len(r.cache))
	for k := range r.cache {
		claves = append(claves, k)
	}
	sort.Slice(claves, func(i, j int) bool { return r.cache[claves[i]].en.Before(r.cache[claves[j]].en) })
	for _, k := range claves[:len(r.cache)-maxCache] {
		delete(r.cache, k)
	}
}

func (r *Rutas) vaciarCache() {
	r.muCache.Lock()
	defer r.muCache.Unlock()
	r.cache = make(map[string]entradaCache)
}

// calculador computa el dato de una ruta cacheable a partir de la petición, el
// conjunto actual y el filtro común ya resuelto.
type calculador func(req *http.Request, d *almacen.Datos, f metricas.Filtro) (any, error)

// conCache exige sesión, sirve de caché si hay una entrada viva y, si no,
// calcula fuera del cerrojo de la caché (equivale a _api, server.py:235-254).
func (r *Rutas) conCache(fn calculador) web.Manejador {
	return func(w http.ResponseWriter, req *http.Request, p web.Params) error {
		if _, err := r.requerirSesion(req); err != nil {
			return err
		}
		clave := req.URL.RequestURI()
		if datos, ok := r.desdeCache(clave); ok {
			web.EnviarJSON(w, http.StatusOK, datos, nil)
			return nil
		}
		d := r.d.Almacen.Datos()
		f := r.filtro(req)
		datos, err := fn(req, d, f)
		if err != nil {
			return err
		}
		r.guardarEnCache(clave, datos)
		web.EnviarJSON(w, http.StatusOK, datos, nil)
		return nil
	}
}

// desconocido es la ruta de cola: cualquier otra bajo /api/laudstats/ que no
// case con una de las anteriores.
func (r *Rutas) desconocido(w http.ResponseWriter, req *http.Request, p web.Params) error {
	if _, err := r.requerirSesion(req); err != nil {
		return err
	}
	return fallo.Nuevo(http.StatusNotFound, "endpoint desconocido")
}

// --- _filtros y _entero (server.py:86-115) ---

// reNDias, reAnyo, reCuenta y reSeccion son las formas que _filtros reconoce.
var (
	reNDias   = regexp.MustCompile(`^[0-9]+d$`)
	reAnyo    = regexp.MustCompile(`^[0-9]{4}$`)
	reCuenta  = regexp.MustCompile(`^-?[0-9]+$`)
	reSeccion = regexp.MustCompile(`^[0-9]+$`)
)

// filtro construye el Filtro común a partir de la query (server.py:86-102).
func (r *Rutas) filtro(req *http.Request) metricas.Filtro {
	q := req.URL.Query()
	ahora := time.Now().Unix()
	periodo := q.Get("periodo")
	if periodo == "" {
		periodo = "all"
	}

	desde, hasta := int64(0), ahora+86400
	switch {
	case reNDias.MatchString(periodo):
		n, err := strconv.ParseInt(periodo[:len(periodo)-1], 10, 64)
		if err != nil {
			// Desborda un int64 (Python, con enteros de precisión arbitraria, daría
			// un desde muy negativo, es decir todo el historial): satura a 0.
			desde = 0
		} else {
			desde = ahora - n*86400
		}
	case reAnyo.MatchString(periodo):
		anyo, _ := strconv.Atoi(periodo)
		desde = time.Date(anyo, time.January, 1, 0, 0, 0, 0, r.d.Loc).Unix()
		hasta = time.Date(anyo+1, time.January, 1, 0, 0, 0, 0, r.d.Loc).Unix()
	}

	f := metricas.Filtro{Desde: desde, Hasta: hasta}
	if valor := q.Get("cuenta"); reCuenta.MatchString(valor) {
		v, _ := strconv.ParseInt(valor, 10, 64)
		f.Cuenta = &v
	}
	if valor := q.Get("seccion"); reSeccion.MatchString(valor) {
		v, _ := strconv.ParseInt(valor, 10, 64)
		f.Seccion = &v
	}
	return f
}

// entero es _entero (server.py:105-115): el entero de la query, recortado a
// [minimo, maximo]; si no se puede leer, devuelve porDefecto tal cual, sin
// recortar (server.py:105-115 lo devuelve directo en la rama de error).
func entero(q url.Values, nombre string, porDefecto, minimo, maximo int) int {
	v, err := strconv.Atoi(strings.TrimSpace(q.Get(nombre)))
	if err != nil {
		return porDefecto
	}
	if v < minimo {
		v = minimo
	}
	if v > maximo {
		v = maximo
	}
	return v
}

// --- rutas de solo lectura ---

func (r *Rutas) resumen(req *http.Request, d *almacen.Datos, f metricas.Filtro) (any, error) {
	return r.d.Metricas.Resumen(d, f), nil
}

func (r *Rutas) tops(req *http.Request, d *almacen.Datos, f metricas.Filtro) (any, error) {
	q := req.URL.Query()
	dim := q.Get("dim")
	if dim == "" {
		dim = "artistas"
	}
	n := entero(q, "n", 25, 1, 100)
	filas := r.d.Metricas.Tops(d, f, dim, n)
	if filas == nil {
		return nil, fallo.Nuevo(http.StatusNotFound, "endpoint desconocido")
	}
	return filas, nil
}

func (r *Rutas) linea(req *http.Request, d *almacen.Datos, f metricas.Filtro) (any, error) {
	gran := req.URL.Query().Get("gran")
	if gran == "" {
		gran = "mes"
	}
	filas := r.d.Metricas.LineaTiempo(d, f, gran)
	if filas == nil {
		return nil, fallo.Nuevo(http.StatusNotFound, "endpoint desconocido")
	}
	return filas, nil
}

func (r *Rutas) reloj(req *http.Request, d *almacen.Datos, f metricas.Filtro) (any, error) {
	return r.d.Metricas.Reloj(d, f), nil
}

func (r *Rutas) calor(req *http.Request, d *almacen.Datos, f metricas.Filtro) (any, error) {
	return r.d.Metricas.Calor(d, f), nil
}

func (r *Rutas) dispositivos(req *http.Request, d *almacen.Datos, f metricas.Filtro) (any, error) {
	return r.d.Metricas.Dispositivos(d, f), nil
}

func (r *Rutas) sesionesResumen(req *http.Request, d *almacen.Datos, f metricas.Filtro) (any, error) {
	return r.d.Metricas.Sesiones(d, f), nil
}

func (r *Rutas) descubrimiento(req *http.Request, d *almacen.Datos, f metricas.Filtro) (any, error) {
	return r.d.Metricas.Descubrimiento(d, f), nil
}

func (r *Rutas) biblioteca(req *http.Request, d *almacen.Datos, f metricas.Filtro) (any, error) {
	return r.d.Metricas.Biblioteca(d, f), nil
}

func (r *Rutas) inspiracion(req *http.Request, d *almacen.Datos, f metricas.Filtro) (any, error) {
	return r.d.Inspiracion.Todas(d, f), nil
}

func (r *Rutas) artista(req *http.Request, d *almacen.Datos, f metricas.Filtro) (any, error) {
	nombre := req.URL.Query().Get("nombre")
	ficha := r.d.Metricas.Artista(d, nombre)
	if ficha == nil {
		return map[string]any{"error": "sin datos"}, nil
	}
	return ficha, nil
}

// wrapped es _wrapped (server.py:118-134): conserva cuenta y sección de f, el
// resto del rango lo fija Detalle.Wrapped con el año pedido.
func (r *Rutas) wrapped(req *http.Request, d *almacen.Datos, f metricas.Filtro) (any, error) {
	anyoActual := time.Now().In(r.d.Loc).Year()
	anyo := entero(req.URL.Query(), "anyo", anyoActual, 1900, 2999)
	return r.d.Detalle.Wrapped(d, anyo, f), nil
}

// detalleConEtiqueta añade etiqueta, desde y hasta a detalle.Detalle
// (server.py:285-296).
type detalleConEtiqueta struct {
	detalle.Detalle
	Etiqueta string `json:"etiqueta"`
	Desde    int64  `json:"desde"`
	Hasta    int64  `json:"hasta"`
}

func (r *Rutas) detalle(req *http.Request, d *almacen.Datos, f metricas.Filtro) (any, error) {
	q := req.URL.Query()
	modo := q.Get("modo")
	if modo == "" {
		modo = periodos.MesCurso
	}
	atras := entero(q, "atras", 0, 0, 400)
	desde, hasta, etiqueta, ok := r.d.Periodos.Rango(modo, atras, time.Now().Unix())
	if !ok {
		return map[string]any{"error": "periodo desconocido"}, nil
	}
	fd := f
	fd.Desde, fd.Hasta = desde, hasta
	return detalleConEtiqueta{
		Detalle:  r.d.Detalle.Detalle(d, fd),
		Etiqueta: etiqueta,
		Desde:    desde,
		Hasta:    hasta,
	}, nil
}

// escuchasConEtiqueta añade etiqueta a detalle.Escuchas (server.py:296-300).
type escuchasConEtiqueta struct {
	detalle.Escuchas
	Etiqueta string `json:"etiqueta"`
}

func (r *Rutas) escuchas(req *http.Request, d *almacen.Datos, f metricas.Filtro) (any, error) {
	q := req.URL.Query()
	modo := q.Get("modo")
	if modo == "" {
		modo = periodos.MesCurso
	}
	atras := entero(q, "atras", 0, 0, 400)
	desde, hasta, etiqueta, ok := r.d.Periodos.Rango(modo, atras, time.Now().Unix())
	if !ok {
		return map[string]any{"error": "periodo desconocido"}, nil
	}
	fd := f
	fd.Desde, fd.Hasta = desde, hasta
	n := entero(q, "n", 200, 1, 1000)
	off := entero(q, "off", 0, 0, math.MaxInt)
	return escuchasConEtiqueta{
		Escuchas: r.d.Detalle.Escuchas(d, fd, n, off),
		Etiqueta: etiqueta,
	}, nil
}

// --- estado (server.py:305-315, store.py:294-306) ---

// filaCuentaEstado es una fila de la lista de cuentas de /estado.
type filaCuentaEstado struct {
	ID     int64  `json:"id"`
	Nombre string `json:"nombre"`
	Plays  int    `json:"plays"`
}

// respuestaEstado es el cuerpo de /estado.
type respuestaEstado struct {
	Meta      map[string]string  `json:"meta"`
	Filas     map[string]int     `json:"filas"`
	UptimeS   int64              `json:"uptime_s"`
	Secciones []almacen.Seccion  `json:"secciones"`
	Cuentas   []filaCuentaEstado `json:"cuentas"`
	BasePlex  *plexdb.Estado     `json:"base_plex,omitempty"`
}

// estado es un manejador sin caché: el estado de la guarda de Plex y el uptime
// tienen que ser los de ese momento. Sigue exigiendo sesión.
func (r *Rutas) estado(w http.ResponseWriter, req *http.Request, p web.Params) error {
	if _, err := r.requerirSesion(req); err != nil {
		return err
	}
	d := r.d.Almacen.Datos()
	filas := map[string]int{
		"escuchas":   len(d.Escuchas),
		"stats_plex": len(d.Stats),
		"pistas":     len(d.Pistas),
		"albumes":    len(d.Albumes),
		"artistas":   len(d.Artistas),
		"etiquetas":  len(d.Etiquetas),
		"similares":  len(d.Similares),
		"ajustes":    len(d.Ajustes),
	}

	secciones := make([]almacen.Seccion, len(d.Secciones))
	copy(secciones, d.Secciones)
	sort.Slice(secciones, func(i, j int) bool { return secciones[i].ID < secciones[j].ID })

	plays := map[int64]int{}
	for i := range d.Escuchas {
		plays[d.Escuchas[i].Cuenta]++
	}
	cuentas := make([]filaCuentaEstado, 0, len(d.Cuentas))
	for _, c := range d.Cuentas {
		n := plays[c.ID]
		if n == 0 && c.ID != 1 {
			continue
		}
		cuentas = append(cuentas, filaCuentaEstado{ID: c.ID, Nombre: c.Nombre, Plays: n})
	}
	sort.Slice(cuentas, func(i, j int) bool {
		if cuentas[i].Plays != cuentas[j].Plays {
			return cuentas[i].Plays > cuentas[j].Plays
		}
		return cuentas[i].ID < cuentas[j].ID
	})

	respuesta := respuestaEstado{
		Meta:      d.Meta,
		Filas:     filas,
		UptimeS:   int64(time.Since(r.d.Arranque).Seconds()),
		Secciones: secciones,
		Cuentas:   cuentas,
	}
	if r.d.EstadoBasePlex != nil {
		estado := r.d.EstadoBasePlex()
		respuesta.BasePlex = &estado
	}
	web.EnviarJSON(w, http.StatusOK, respuesta, nil)
	return nil
}

// --- sync (server.py:377-385) ---

func (r *Rutas) sync(w http.ResponseWriter, req *http.Request, p web.Params) error {
	if _, err := r.requerirSesion(req); err != nil {
		return err
	}
	resumen, err := r.d.Sincro.Sincronizar(req.Context(), true)
	if err != nil {
		if errors.Is(err, sincro.ErrSinSecciones) {
			web.EnviarJSON(w, http.StatusOK, map[string]any{"error": "sin secciones musicales"}, nil)
			return nil
		}
		return fallo.Nuevo(http.StatusInternalServerError, err.Error())
	}
	r.vaciarCache()
	web.EnviarJSON(w, http.StatusOK, resumen, nil)
	return nil
}
