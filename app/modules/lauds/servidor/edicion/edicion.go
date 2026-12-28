// La API HTTP /api/edicion: junta la guarda de rutas, las etiquetas, Plex, la
// identidad y el índice para editar la biblioteca en el disco del NAS.
//
// Aquí vive lo común a todas las rutas: el tipo Rutas, la comprobación de
// sesión y módulo, las secciones de música de Plex y los ayudantes de ids. Cada
// familia de rutas tiene su fichero (disco_rutas.go, carpetas_rutas.go,
// deshacer.go), la cola de operaciones está en operaciones.go, el trabajo en
// segundo plano en asentar.go y el registro en registro.go.
package edicion

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"lauds/modules/lauds/servidor/ajustes"
	"lauds/modules/lauds/servidor/caratulas"
	"lauds/modules/lauds/servidor/carpetas"
	"lauds/modules/lauds/servidor/edicion/ficheros"
	"lauds/modules/lauds/servidor/edicion/identidad"
	"lauds/modules/lauds/servidor/edicion/plexed"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/indice"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/sesiones"
	"lauds/modules/lauds/servidor/web"
)

const (
	// mensajeApagado es el 409 de todas las rutas con el módulo apagado.
	mensajeApagado = "El módulo Edición está apagado: actívalo en Ajustes › Sonido › Módulos"
	// carpetaEdicion es la subcarpeta de DATA_DIR de este módulo.
	carpetaEdicion = "edicion"
	// vidaSecciones es lo que se recuerdan las secciones de música de Plex.
	vidaSecciones = 60 * time.Second
	// topeAsentar es lo máximo que dura el trabajo en segundo plano de una
	// operación.
	topeAsentar = 20 * time.Minute
	// vidaOperacion es lo que una operación terminada sigue en memoria.
	vidaOperacion = time.Hour
	// largoIDOperacion es el largo (en caracteres hexadecimales) de un id.
	largoIDOperacion = 12
	// topeImagen es el máximo de una carátula subida.
	topeImagen = 10 << 20
)

// reIDOperacion es la forma de un id de operación.
var reIDOperacion = regexp.MustCompile(`^[0-9a-f]{12}$`)

// Dependencias son las piezas que Nuevo necesita.
type Dependencias struct {
	Sesiones     *sesiones.Almacen
	Ajustes      func() ajustes.Ajustes
	CarpetaDatos string
	Plex         *plex.Cliente
	Indice       *indice.Almacen
	Caratulas    *caratulas.Rutas
	Escuchas     identidad.Escuchas // nil si laudstats no cargó
}

// accesoPlex es lo que este paquete usa de plexed.Plex; las pruebas lo
// sustituyen por un doble en memoria (los plazos de plexed son privados).
type accesoPlex interface {
	Secciones(ctx context.Context, srv plex.Servidor) ([]plexed.Seccion, error)
	Disco(ctx context.Context, srv plex.Servidor, clave int64) (plexed.Disco, error)
	DiscoPorCarpeta(ctx context.Context, srv plex.Servidor, seccion int64, carpeta string) (int64, bool, error)
	PistasDeDisco(ctx context.Context, srv plex.Servidor, clave int64) ([]plexed.Pista, error)
	EscanearCarpeta(ctx context.Context, srv plex.Servidor, seccion int64, carpeta string) (bool, error)
	VaciarPapelera(ctx context.Context, srv plex.Servidor, seccion int64) error
	Refrescar(ctx context.Context, srv plex.Servidor, disco int64) (bool, error)
	FijarCampos(ctx context.Context, srv plex.Servidor, clave int64, campos map[string]string, bloquear bool) error
	Desbloquear(ctx context.Context, srv plex.Servidor, clave int64, campos []string) error
	DiscosDeArtista(ctx context.Context, srv plex.Servidor, artista int64) ([]plexed.Disco, error)
	BuscarArtista(ctx context.Context, srv plex.Servidor, seccion int64, titulo string) (plexed.Artista, bool, error)
	FusionarArtistas(ctx context.Context, srv plex.Servidor, destino, origen int64) error
	RenombrarArtista(ctx context.Context, srv plex.Servidor, seccion, artista int64, titulo string) error
}

// accesoIdentidad es lo que este paquete usa de identidad.Identidad.
type accesoIdentidad interface {
	Fotografiar(ctx context.Context, srv plex.Servidor, seccion indice.Seccion, carpetas []string) (identidad.Foto, error)
	Reasignar(ctx context.Context, srv plex.Servidor, foto identidad.Foto, mapa map[string]string) (identidad.Informe, error)
}

// entradaSecciones es una lista de secciones recordada hasta caduca. huella
// resume los pares con los que se tradujeron sus ubicaciones: al cambiarlos,
// la entrada se descarta.
type entradaSecciones struct {
	secciones []plexed.Seccion
	caduca    time.Time
	huella    string
}

// Rutas atiende la API de edición. Todo es privado: se usa a través de Nuevo y
// Registrar.
type Rutas struct {
	sesiones *sesiones.Almacen
	ajustes  func() ajustes.Ajustes
	carpeta  string

	plex        accesoPlex
	identidad   accesoIdentidad
	reconstruir func(ctx context.Context, srv plex.Servidor, seccion indice.Seccion) error
	// bajarCaratula baja la carátula elegida por internet (T102): es el Bajar de
	// carátulas, inyectable en pruebas.
	bajarCaratula func(ctx context.Context, e caratulas.Eleccion) ([]byte, string, error)

	registro *registro
	ops      *operaciones
	turno    chan struct{}
	fondo    sync.WaitGroup
	disco    sync.WaitGroup

	// capa es la capa de rutas del índice (nil sin índice, o en pruebas).
	capa capaRutas
	// cola es el único trabajador que confirma los movimientos con Plex.
	cola *cola
	// cerrar avisa al trabajador y a los reintentos de que se apaga.
	cerrar    chan struct{}
	cerrarUna sync.Once
	ctxBase   context.Context
	cancelar  context.CancelFunc

	// Estos plazos son campos para que las pruebas los acorten; los valores
	// por defecto son las constantes documentadas en cola.go.
	intervaloConfirmar     time.Duration
	plazoConfirmar         time.Duration
	topeDiscosConfirmar    int
	esperaReindexarRetraso time.Duration
	reintentosPlex         []time.Duration

	reindexMu         sync.Mutex
	reindexPendientes map[string]*reindexMaquina
	reindexTimer      *time.Timer
	reindexEsperas    []chan error

	seccionesMu sync.Mutex
	secciones   map[string]entradaSecciones

	// ahora es el reloj, inyectable en las pruebas.
	ahora func() time.Time
}

// Nuevo crea DATA_DIR/edicion, carga y poda registro.jsonl (líneas de más de
// 30 días o ilegibles fuera, con aviso al log; reescritura atómica solo si
// quitó algo), recarga las operaciones pendientes y arranca su trabajador.
func Nuevo(d Dependencias) (*Rutas, error) {
	base := filepath.Join(d.CarpetaDatos, carpetaEdicion)
	if err := os.MkdirAll(base, 0o755); err != nil {
		return nil, fmt.Errorf("no se pudo crear la carpeta de edición %s: %w", base, err)
	}
	r := &Rutas{
		sesiones:  d.Sesiones,
		ajustes:   d.Ajustes,
		carpeta:   base,
		turno:     make(chan struct{}, 1),
		secciones: make(map[string]entradaSecciones),
		ahora:     time.Now,
	}
	r.cerrar = make(chan struct{})
	r.ctxBase, r.cancelar = context.WithCancel(context.Background())
	r.ops = nuevasOperaciones(func() time.Time { return r.ahora() })
	reg, err := cargarRegistro(filepath.Join(base, ficheroRegistro), r.ahora())
	if err != nil {
		return nil, err
	}
	r.registro = reg
	r.intervaloConfirmar = intervaloConfirmar
	r.plazoConfirmar = plazoConfirmar
	r.topeDiscosConfirmar = topeDiscosConfirmar
	r.esperaReindexarRetraso = esperaReindexar
	r.reintentosPlex = append([]time.Duration(nil), reintentosPlex...)
	if d.Indice != nil {
		r.capa = d.Indice
	}
	r.cola = nuevaCola(r)
	r.cola.cargarPendientes()
	go r.cola.bucle()

	if d.Plex != nil {
		accesoReal := plexed.Nuevo(d.Plex)
		accesoReal.Traductor = carpetas.Fuente(func() carpetas.Traductor {
			return d.Ajustes().Traductor()
		})
		r.plex = accesoReal
		r.identidad = &identidad.Identidad{Plex: accesoReal, Indice: d.Indice, Escuchas: d.Escuchas}
	}
	if d.Indice != nil {
		r.reconstruir = d.Indice.Reconstruir
	}
	if d.Caratulas != nil {
		r.bajarCaratula = d.Caratulas.Bajar
	}
	return r, nil
}

// Registrar añade todas las rutas de edición al enrutador.
func (r *Rutas) Registrar(e *web.Enrutador) {
	e.Registrar(http.MethodGet, "/api/edicion/disco/:key", r.leerDiscoRuta)
	e.Registrar(http.MethodPut, "/api/edicion/disco/:key", r.editarDiscoRuta)
	e.Registrar(http.MethodPut, "/api/edicion/disco/:key/caratula", r.caratulaRuta)
	e.Registrar(http.MethodDelete, "/api/edicion/disco/:key", r.borrarDiscoRuta)
	e.Registrar(http.MethodPost, "/api/edicion/disco/:key/borrar-pistas", r.borrarPistasRuta)
	e.Registrar(http.MethodGet, "/api/edicion/carpetas", r.listarCarpetasRuta)
	e.Registrar(http.MethodPost, "/api/edicion/carpetas", r.crearCarpetaRuta)
	e.Registrar(http.MethodPut, "/api/edicion/carpetas/renombrar", r.renombrarRuta)
	e.Registrar(http.MethodPut, "/api/edicion/carpetas/mover", r.moverRuta)
	e.Registrar(http.MethodPost, "/api/edicion/carpetas/borrar", r.borrarCarpetasRuta)
	e.Registrar(http.MethodGet, "/api/edicion/operaciones", r.operacionesRuta)
	e.Registrar(http.MethodGet, "/api/edicion/operaciones/:id", r.operacionRuta)
	e.Registrar(http.MethodPost, "/api/edicion/operaciones/:id/deshacer", r.deshacerRuta)
	e.Registrar(http.MethodPost, "/api/edicion/operaciones/:id/descartar", r.descartarRuta)
}

// reindexMaquina son las secciones por reconstruir de una máquina, con su sesión.
type reindexMaquina struct {
	srv       plex.Servidor
	secciones []plexed.Seccion
}

// esperarFondo espera a que acaben los «asentar» y la cola (para las pruebas).
func (r *Rutas) esperarFondo() {
	r.fondo.Wait()
}

// Cerrar para el trabajador sin perder lo pendiente: la cola ya está guardada
// en disco y se retomará al arrancar.
func (r *Rutas) Cerrar() {
	r.cerrarUna.Do(func() {
		close(r.cerrar)
		r.cancelar()
	})
	<-r.cola.hecho
	r.disco.Wait()
}

// parando dice si el servidor ya se está apagando.
func (r *Rutas) parando() bool {
	select {
	case <-r.cerrar:
		return true
	default:
		return false
	}
}

// contexto es lo que una petición ya comprobada necesita.
type contexto struct {
	srv       plex.Servidor
	secciones []plexed.Seccion
	guarda    *ficheros.Guarda
	usuario   string
	// deshaciendo: los nombres de carpeta son los originales, que quizá se
	// crearon fuera de lauds y no pasan la validación de un nombre nuevo.
	deshaciendo bool
	// fotoPrevia es la foto de la operación aún sin confirmar que se deshace:
	// vale para el deshacer aunque Plex no responda.
	fotoPrevia *identidad.Foto
	// id y tipo los pone la cola para que el trabajo de disco apunte su capa y
	// su operación.
	id   string
	tipo string
	// mapaInmediato es el mapa que la respuesta inicial puede adelantar.
	mapaInmediato map[string]string
}

// comprobarModulo exige sesión con servidor Plex y el módulo encendido, en ese
// orden.
func (r *Rutas) comprobarModulo(req *http.Request) (plex.Servidor, error) {
	srv, err := r.sesiones.Servidor(req)
	if err != nil {
		return plex.Servidor{}, err
	}
	if !r.ajustes().EdicionActivo {
		return plex.Servidor{}, fallo.Nuevo(http.StatusConflict, mensajeApagado)
	}
	r.cola.arrancar(srv)
	return srv, nil
}

// comprobar es comprobarModulo más las secciones de música y la guarda de
// rutas sobre sus raíces.
func (r *Rutas) comprobar(req *http.Request) (contexto, error) {
	srv, err := r.comprobarModulo(req)
	if err != nil {
		return contexto{}, err
	}
	secciones, err := r.seccionesDe(req.Context(), srv)
	if err != nil {
		return contexto{}, err
	}
	guarda, err := ficheros.NuevaGuarda(r.ajustes().Traductor().Locales())
	if err != nil {
		return contexto{}, err
	}
	c := contexto{srv: srv, secciones: secciones, guarda: guarda}
	if s, ok := r.sesiones.Obtener(req); ok && s.User != nil {
		c.usuario = s.User.Username
	}
	return c, nil
}

// seccionesDe devuelve las secciones de música, con caché de vidaSecciones por
// servidor.
func (r *Rutas) seccionesDe(ctx context.Context, srv plex.Servidor) ([]plexed.Seccion, error) {
	huella := r.huellaSecciones()
	r.seccionesMu.Lock()
	entrada, hay := r.secciones[srv.MachineID]
	r.seccionesMu.Unlock()
	if hay && entrada.huella == huella && r.ahora().Before(entrada.caduca) {
		return entrada.secciones, nil
	}
	secciones, err := r.plex.Secciones(ctx, srv)
	if err != nil {
		// Con Plex caído valen las últimas conocidas: un deshacer sin confirmar
		// no necesita más, y lo que necesite a Plex fallará en su paso.
		if hay && entrada.huella == huella {
			log.Printf("[edicion] se usan las secciones recordadas: %v", err)
			return entrada.secciones, nil
		}
		return nil, err
	}
	r.seccionesMu.Lock()
	r.secciones[srv.MachineID] = entradaSecciones{secciones: secciones, caduca: r.ahora().Add(vidaSecciones), huella: huella}
	r.seccionesMu.Unlock()
	return secciones, nil
}

// huellaSecciones resume los pares del momento para saber si la caché de
// secciones sigue valiendo: la huella sola no distingue pares identidad.
func (r *Rutas) huellaSecciones() string {
	traductor := r.ajustes().Traductor()
	return traductor.Huella() + "\x00" + strings.Join(traductor.Locales(), "\x00")
}

// cambiarNombre renombra ruta: con la validación de un nombre nuevo o, al
// deshacer, devolviéndole el original.
func (c contexto) cambiarNombre(ruta, nombre string) (string, error) {
	if c.deshaciendo {
		return c.guarda.RestaurarNombre(ruta, nombre)
	}
	return c.guarda.Renombrar(ruta, nombre)
}

// claveDe lee la clave de disco de la ruta: un entero positivo.
func claveDe(p web.Params) (int64, error) {
	clave, err := strconv.ParseInt(p["key"], 10, 64)
	if err != nil || clave <= 0 {
		return 0, fallo.Nuevo(http.StatusBadRequest, "Clave inválida")
	}
	return clave, nil
}

// seccionIndice arma la sección del índice que corresponde a una sección de
// Plex.
func seccionIndice(s plexed.Seccion) indice.Seccion {
	return indice.Seccion{ID: s.ID, Titulo: s.Titulo, Ubicaciones: s.Ubicaciones}
}

// seccionDe busca la sección que contiene ruta o falla con el 400 de «fuera de
// la biblioteca».
func (c contexto) seccionDe(ruta string) (plexed.Seccion, error) {
	s, ok := plexed.SeccionDeRuta(c.secciones, ruta)
	if !ok {
		return plexed.Seccion{}, fallo.Nuevo(http.StatusBadRequest, "Esa carpeta está fuera de la biblioteca de música")
	}
	return s, nil
}
