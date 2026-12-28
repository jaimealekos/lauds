// La API HTTP /api/soulseek: junta la sesión con el servidor de Soulseek, la
// red de peers, las búsquedas, las descargas y los trabajos de disco entero, y
// los monta o desmonta según los ajustes y la cuenta.
//
// Aquí vive lo común a todas las rutas: el tipo Rutas, la comprobación de
// sesión y módulo, las secciones de música de Plex y la vigilancia de ajustes.
// Cada familia de rutas tiene su fichero (cuenta.go, estado.go,
// puerto_rutas.go, busquedas_rutas.go, trabajos_rutas.go) y el motor, motor.go.
package soulseek

import (
	"context"
	"errors"
	"io/fs"
	"log"
	"net"
	"net/http"
	"path/filepath"
	"regexp"
	"sync"
	"time"

	"lauds/modules/lauds/servidor/ajustes"
	"lauds/modules/lauds/servidor/caratulas"
	carpetasrutas "lauds/modules/lauds/servidor/carpetas"
	"lauds/modules/lauds/servidor/disco"
	"lauds/modules/lauds/servidor/edicion/plexed"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/indice"
	"lauds/modules/lauds/servidor/musicbrainz"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/sesiones"
	"lauds/modules/lauds/servidor/soulseek/procesado"
	"lauds/modules/lauds/servidor/soulseek/puntuacion"
	"lauds/modules/lauds/servidor/soulseek/sesion"
	"lauds/modules/lauds/servidor/soulseek/trabajos"
	"lauds/modules/lauds/servidor/web"
)

const (
	// IntervaloAjustes es cada cuánto se sondean soulseekActivo y soulseekPuerto.
	IntervaloAjustes = 2 * time.Second
	// PlazoProbar es el tope del login de prueba.
	PlazoProbar = 15 * time.Second
	// DireccionServidor es el servidor público de Soulseek.
	DireccionServidor = "server.slsknet.org:2242"

	// carpetaSoulseek es la subcarpeta de DATA_DIR de este módulo.
	carpetaSoulseek = "soulseek"
	// ficheroCuenta es la cuenta de Soulseek dentro de esa carpeta.
	ficheroCuenta = "cuenta.json"
	// intentosPuerto son los puertos siguientes al preferido que se prueban.
	intentosPuerto = 5
	// maxBusquedas es el tope de búsquedas recogiendo a la vez.
	maxBusquedas = 20
	// topeFuentesLibre son las fuentes que enseña una búsqueda libre.
	topeFuentesLibre = 200
	// prefijoCaratula es lo único con lo que puede empezar una carátula.
	prefijoCaratula = "/api/musicbrainz/caratula/"
)

// Textos fijos de los errores (los traduce public/js/errores-servidor.js).
const (
	mensajeApagado         = "El módulo Soulseek está apagado: actívalo en Ajustes › Sonido › Módulos"
	mensajeNoConectado     = "Soulseek no está conectado: pulsa «Conectar» o revisa la cuenta en Ajustes › Sonido › Módulos"
	mensajeSigueConectando = "Soulseek sigue conectando; prueba otra vez en unos segundos"
	mensajeBusquedaCaduc   = "Esa búsqueda ya caducó: vuelve a buscar"
	prefijoLanzar          = "No se pudo lanzar la búsqueda: "
	mensajeBusquedaVacia   = "La búsqueda está vacía: escribe artista o disco"
	mensajeFuenteNoEsta    = "Esa fuente ya no está en la búsqueda: elige otra"
	mensajeTrabajoNoEsta   = "Ese trabajo no existe"
	mensajeCarpetaInvalida = "Falta el usuario o la carpeta del par"
	mensajeCarpetaCerrada  = "Soulseek se está apagando: vuelve a intentarlo en unos segundos"
	mensajePistaFuera      = "Esa pista no está en la carpeta de la fuente"
)

var (
	reIDBusqueda = regexp.MustCompile(`^[0-9a-f]{16}$`)
	reIDTrabajo  = regexp.MustCompile(`^[0-9a-f]{12}$`)
)

// Dependencias son las piezas que Nuevo necesita.
type Dependencias struct {
	Sesiones     *sesiones.Almacen
	Ajustes      func() ajustes.Ajustes
	CarpetaDatos string // DATA_DIR; este paquete usa DATA_DIR/soulseek
	Plex         *plex.Cliente
	Indice       *indice.Almacen
	MusicBrainz  *musicbrainz.Cliente // el mismo de edición
	// Caratulas es la búsqueda de carátulas por internet compartida con
	// Edición (T102).
	Caratulas *caratulas.Rutas
	// URLPruebaPuerto es el servicio externo que comprueba si el puerto está
	// abierto desde Internet; vacío usa URLPruebaPuertoPorDefecto.
	URLPruebaPuerto string
	// MaxTamanoFichero y MaxFicherosCarpeta sustituyen a los topes de
	// GB_SOULSEEK_* cuando son positivos; 0 los lee de esas variables.
	MaxTamanoFichero   int64
	MaxFicherosCarpeta int
}

// catalogoMB es lo que se usa de *musicbrainz.Cliente para proponer un disco
// suelto: casar la edición y bajar la carátula.
type catalogoMB interface {
	procesado.Catalogo
	procesado.Portadas
}

// Rutas atiende la API de Soulseek. Todo es privado: se usa a través de Nuevo,
// Registrar y Arrancar.
type Rutas struct {
	sesiones *sesiones.Almacen
	ajustes  func() ajustes.Ajustes
	carpeta  string

	trabajos *trabajos.Gestor
	catalogo catalogoMB       // nil = sin MusicBrainz
	lector   procesado.Lector // etiquetas y carátula incrustada de la propuesta
	// maxTamanoFichero es el tope por fichero de las descargas (ver topes.go).
	maxTamanoFichero int64
	// urlPruebaPuerto es el servicio externo que comprueba el puerto de escucha.
	urlPruebaPuerto string
	// plazoComprobarPuerto es el tope de esa comprobación; inyectable en pruebas.
	plazoComprobarPuerto time.Duration
	// margenComprobarPuerto y pasoComprobarPuerto gobiernan la espera a que
	// llegue la conexión de prueba del servicio; inyectables en pruebas.
	margenComprobarPuerto time.Duration
	pasoComprobarPuerto   time.Duration

	// bajarCaratula baja la carátula elegida a mano (T41): es el Bajar de
	// carátulas, inyectable en pruebas.
	bajarCaratula func(context.Context, caratulas.Eleccion) ([]byte, string, error)

	// Solo para pruebas: servidor de Soulseek, escucha, plazo de sondeo y
	// acceso a Plex (para comprobar su traductor).
	marcar           sesion.Marcador
	escuchar         func(direccion string) (net.Listener, error)
	direccion        string
	intervaloAjustes time.Duration
	intervaloHitRun  time.Duration
	plazoHitRun      time.Duration
	plex             *plexed.Plex

	// aplicarMu serializa montar y parar el motor, guardar la cuenta y el login
	// de prueba sin motor; se toma antes que mu y se mantiene mientras se espera
	// a las gorrutinas del motor.
	aplicarMu sync.Mutex

	// vuelos deduplica por id el cálculo de la propuesta en curso: quien pida la
	// misma espera su resultado en vez de lanzar otra consulta a MusicBrainz.
	vuelosMu sync.Mutex
	vuelos   map[string]*vuelo

	mu             sync.Mutex
	cuenta         cuentaSoulseek
	motor          *motor
	errMontaje     string
	aplicadoActivo bool
	aplicadoPuerto int
	ctx            context.Context // el de Arrancar; nil antes
	pistas         map[string][]puntuacion.PistaEsperada
	libres         map[string]bool // búsquedas de texto libre
	fondo          sync.WaitGroup

	ahora func() time.Time
}

// Nuevo crea DATA_DIR/soulseek, lee cuenta.json (ausente: sin cuenta; ilegible:
// aviso al log y sin cuenta) y crea el gestor de trabajos. No arranca
// gorrutinas ni conecta.
func Nuevo(d Dependencias) (*Rutas, error) {
	base := filepath.Join(d.CarpetaDatos, carpetaSoulseek)
	maxTamanoFichero, maxFicherosCarpeta := topesDeEntorno()
	if d.MaxTamanoFichero > 0 {
		maxTamanoFichero = d.MaxTamanoFichero
	}
	if d.MaxFicherosCarpeta > 0 {
		maxFicherosCarpeta = d.MaxFicherosCarpeta
	}
	opciones := trabajos.Opciones{
		Carpeta:            base,
		Ajustes:            d.Ajustes,
		Etiquetas:          trabajos.EtiquetasReales{},
		MaxTamanoFichero:   maxTamanoFichero,
		MaxFicherosCarpeta: maxFicherosCarpeta,
	}
	urlPrueba := d.URLPruebaPuerto
	if urlPrueba == "" {
		urlPrueba = URLPruebaPuertoPorDefecto
	}
	r := &Rutas{
		sesiones:              d.Sesiones,
		ajustes:               d.Ajustes,
		carpeta:               base,
		urlPruebaPuerto:       urlPrueba,
		maxTamanoFichero:      maxTamanoFichero,
		plazoComprobarPuerto:  PlazoComprobarPuerto,
		margenComprobarPuerto: margenLlegadaPrueba,
		pasoComprobarPuerto:   pasoLlegadaPrueba,
		direccion:             DireccionServidor,
		intervaloAjustes:      IntervaloAjustes,
		intervaloHitRun:       intervaloHitRun,
		plazoHitRun:           plazoConectarHitRun,
		pistas:                map[string][]puntuacion.PistaEsperada{},
		libres:                map[string]bool{},
		vuelos:                map[string]*vuelo{},
		lector:                procesado.LectorReal{},
		ahora:                 time.Now,
	}
	if d.Plex != nil {
		acceso := plexed.Nuevo(d.Plex)
		acceso.Traductor = carpetasrutas.Fuente(func() carpetasrutas.Traductor {
			return d.Ajustes().Traductor()
		})
		r.plex = acceso
		opciones.Plex = acceso
	}
	if d.MusicBrainz != nil {
		opciones.MusicBrainz = d.MusicBrainz
		r.catalogo = d.MusicBrainz
	}
	if d.Caratulas != nil {
		r.bajarCaratula = d.Caratulas.Bajar
	}
	if d.Indice != nil {
		opciones.Indice = d.Indice
	}
	// La carátula elegida a mano la resuelve este mismo paquete (T41).
	opciones.Caratulas = r
	gestor, err := trabajos.Nuevo(opciones)
	if err != nil {
		return nil, err
	}
	r.trabajos = gestor
	r.cuenta = leerCuenta(filepath.Join(base, ficheroCuenta))
	return r, nil
}

// leerCuenta lee cuenta.json; sin fichero o ilegible, una cuenta vacía.
func leerCuenta(ruta string) cuentaSoulseek {
	var c cuentaSoulseek
	err := disco.LeerJSON(ruta, &c)
	if err == nil {
		return c
	}
	if !errors.Is(err, fs.ErrNotExist) {
		log.Printf("[soulseek] no se pudo leer %s, se sigue sin cuenta: %v", ruta, err)
	}
	return cuentaSoulseek{}
}

// Registrar añade todas las rutas de Soulseek al enrutador.
func (r *Rutas) Registrar(e *web.Enrutador) {
	e.Registrar(http.MethodGet, "/api/soulseek/estado", r.estadoRuta)
	e.Registrar(http.MethodGet, "/api/soulseek/cuenta", r.leerCuentaRuta)
	e.Registrar(http.MethodPut, "/api/soulseek/cuenta", r.guardarCuentaRuta)
	e.Registrar(http.MethodPost, "/api/soulseek/probar", r.probarRuta)
	e.Registrar(http.MethodPost, "/api/soulseek/puerto/comprobar", r.comprobarPuertoRuta)
	e.Registrar(http.MethodPost, "/api/soulseek/conectar", r.conectarRuta)
	e.Registrar(http.MethodPost, "/api/soulseek/desconectar", r.desconectarRuta)
	e.Registrar(http.MethodPost, "/api/soulseek/busquedas", r.lanzarBusquedaRuta)
	e.Registrar(http.MethodGet, "/api/soulseek/busquedas/:id", r.verBusquedaRuta)
	e.Registrar(http.MethodDelete, "/api/soulseek/busquedas/:id", r.borrarBusquedaRuta)
	e.Registrar(http.MethodGet, "/api/soulseek/carpetas", r.contenidoCarpetaRuta)
	e.Registrar(http.MethodGet, "/api/soulseek/trabajos", r.listarTrabajosRuta)
	e.Registrar(http.MethodPost, "/api/soulseek/trabajos", r.crearTrabajoRuta)
	e.Registrar(http.MethodPost, "/api/soulseek/trabajos/:id/reintentar", r.reintentarTrabajoRuta)
	e.Registrar(http.MethodGet, "/api/soulseek/trabajos/:id/propuesta", r.propuestaRuta)
	e.Registrar(http.MethodGet, "/api/soulseek/trabajos/:id/caratula", r.caratulaPropuestaRuta)
	e.Registrar(http.MethodGet, "/api/soulseek/trabajos/:id/portada", r.portadaRuta)
	e.Registrar(http.MethodPost, "/api/soulseek/trabajos/:id/caratula-propia", r.caratulaPropiaRuta)
	e.Registrar(http.MethodPost, "/api/soulseek/trabajos/:id/procesar", r.procesarRuta)
	e.Registrar(http.MethodDelete, "/api/soulseek/trabajos/:id", r.cancelarTrabajoRuta)
	e.Registrar(http.MethodDelete, "/api/soulseek/trabajos", r.limpiarTrabajosRuta)
}

// Arrancar aplica los ajustes una vez (conecta si soulseekActivo y hay cuenta)
// y lanza el sondeo de ajustes. Al acabar ctx para el motor. No bloquea.
func (r *Rutas) Arrancar(ctx context.Context) {
	r.mu.Lock()
	r.ctx = ctx
	r.mu.Unlock()
	r.aplicar()
	r.fondo.Add(2)
	go r.vigilar(ctx)
	go r.vigilarHitRun(ctx)
}

// vigilar sondea los ajustes hasta que termina ctx y entonces para el motor.
func (r *Rutas) vigilar(ctx context.Context) {
	defer r.fondo.Done()
	reloj := time.NewTicker(r.intervaloAjustes)
	defer reloj.Stop()
	for {
		select {
		case <-ctx.Done():
			r.pararMotor()
			return
		case <-reloj.C:
			if r.ajustesCambiaron() {
				r.aplicar()
			}
		}
	}
}

// Esperar bloquea hasta que acaba la vigilancia y con ella el motor, una vez
// cancelado el contexto de Arrancar.
func (r *Rutas) Esperar() {
	r.fondo.Wait()
}

// ajustesCambiaron dice si soulseekActivo o soulseekPuerto difieren de lo
// último aplicado.
func (r *Rutas) ajustesCambiaron() bool {
	aj := r.ajustes()
	r.mu.Lock()
	defer r.mu.Unlock()
	return aj.SoulseekActivo != r.aplicadoActivo || aj.SoulseekPuerto != r.aplicadoPuerto
}

// comprobarModulo exige sesión con servidor Plex y el módulo encendido, en ese
// orden.
func (r *Rutas) comprobarModulo(req *http.Request) (plex.Servidor, error) {
	srv, err := r.sesiones.Servidor(req)
	if err != nil {
		return plex.Servidor{}, err
	}
	if !r.ajustes().SoulseekActivo {
		return plex.Servidor{}, fallo.Nuevo(http.StatusConflict, mensajeApagado)
	}
	return srv, nil
}
