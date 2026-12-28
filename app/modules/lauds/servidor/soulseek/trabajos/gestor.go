// Este paquete lleva cada trabajo de «disco entero» de la cola de Soulseek a la
// biblioteca: lista de la carpeta, descarga, abandono de fuentes, verificación,
// mover, etiquetar, carátula, escaneo de Plex y espera del índice. También
// guarda el historial de éxito de los usuarios.
//
// Todo el estado vive bajo un único cerrojo, y nunca se llama a una interfaz
// inyectada con el cerrojo tomado.
package trabajos

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"lauds/modules/lauds/servidor/ajustes"
	"lauds/modules/lauds/servidor/edicion/ficheros"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/soulseek/descargas"
	"lauds/modules/lauds/servidor/soulseek/procesado"
	"lauds/modules/lauds/servidor/soulseek/puntuacion"
)

// Estados de Trabajo.Estado (texto exacto de la arquitectura).
const (
	EnCola      = "en-cola"
	Conectando  = "conectando"
	Esperando   = "esperando"
	Descargando = "descargando"
	Verificando = "verificando"
	Moviendo    = "moviendo"
	Etiquetando = "etiquetando"
	Escaneando  = "escaneando"
	PorProcesar = "por-procesar" // trabajo suelto ya descargado, a la espera de «Procesar»
	Listo       = "listo"
	Fallido     = "fallido"
	Cancelado   = "cancelado"
)

// Valores por defecto de Opciones (0 en Opciones = este valor).
const (
	MaxActivos       = 2
	MaxProcesados    = 1                // procesados a la vez: no pelean por el disco (T85)
	MaxIntentos      = 3                // fuentes por trabajo
	MaxAlternativas  = 3                // alternativas guardadas al crear
	EsperaCarpeta    = 30 * time.Second // FolderContents
	Revision         = time.Second      // cada cuánto se miran las descargas
	GuardadoProgreso = 10 * time.Second
	TopeDesconexion  = 10 * time.Minute // SinConexionDesde
	TopeSinEmpezar   = 30 * time.Minute // en cola sin un byte
	TopeIndice       = 10 * time.Minute
	EsperaIndice     = 30 * time.Second // entre reconstrucciones del índice
	RefrescoCaratula = 60 * time.Second // repaso del thumb de un disco nuevo
	TamanoPortada    = 1200
	// MaxFicherosCarpeta es el tope de ficheros que se bajan de una carpeta: da
	// para una discografía entera y frena una lista hostil.
	MaxFicherosCarpeta = 10_000
)

// longitudID son los bytes aleatorios de un id (12 hex).
const longitudID = 6

// FuenteBreve es la fuente que ve la interfaz.
type FuenteBreve struct {
	Usuario string `json:"usuario"`
	Carpeta string `json:"carpeta"`
}

// Espera explica por qué un trabajo en «esperando» aún no recibe bytes.
// Detalle: conectando, indirecta, desconectado, sin-respuesta, cola, rechazada.
type Espera struct {
	Detalle string `json:"detalle"`
	Puesto  *int   `json:"puesto,omitempty"` // en «cola»: el puesto en la cola del par, si se sabe
	Motivo  string `json:"motivo,omitempty"` // en «rechazada»: lo que dijo el par
	Desde   int64  `json:"desde"`            // unix s: desde cuándo se espera con esta fuente
}

// Fichero es el estado de un fichero de la lista del intento actual, para la
// interfaz (T67): su ruta de red en el par y cómo va su descarga. Los ceros se
// omiten porque un trabajo terminado solo manda ruta y estado (T67).
type Fichero struct {
	Ruta     string `json:"ruta"`               // ruta de red del par
	Total    int64  `json:"total,omitempty"`    // tamaño anunciado
	Bytes    int64  `json:"bytes,omitempty"`    // bytes recibidos
	Estado   string `json:"estado"`             // Fase de descargas
	Posicion int    `json:"posicion,omitempty"` // puesto en la cola remota; 0 si no se sabe
}

// Trabajo es un disco en la cola: forma exacta de la arquitectura.
type Trabajo struct {
	ID            string      `json:"id"` // 12 hex de crypto/rand
	Artista       string      `json:"artista"`
	Disco         string      `json:"disco"`
	Anio          int         `json:"anio"`
	RGMBID        string      `json:"rgmbid"`
	Caratula      string      `json:"caratula"`
	Destino       string      `json:"destino"`
	NombreCarpeta string      `json:"nombreCarpeta"`
	RutaFinal     string      `json:"rutaFinal,omitempty"`
	ClaveDisco    int64       `json:"claveDisco,omitempty"`
	Suelto        bool        `json:"suelto,omitempty"` // carpeta bajada desde la búsqueda libre, sin disco asignado
	Estado        string      `json:"estado"`
	Procesando    bool        `json:"procesando,omitempty"` // procesado sin terminar (en cola o en marcha)
	EsperaRed     bool        `json:"esperaRed"`            // red parada: se retoma al conectar
	Progreso      float64     `json:"progreso"`             // 0..1
	Bytes         int64       `json:"bytes"`
	Total         int64       `json:"total"`
	Velocidad     int64       `json:"velocidad"`
	Ficheros      []Fichero   `json:"ficheros,omitempty"` // estado por fichero (T67); no se persiste
	PosicionCola  *int        `json:"posicionCola,omitempty"`
	Espera        *Espera     `json:"espera,omitempty"` // detalle mientras no llegan bytes
	Fuente        FuenteBreve `json:"fuente"`
	Intento       int         `json:"intento"` // 1..3
	Error         string      `json:"error,omitempty"`
	// AvisoCaratula es un aviso no fatal del procesado (T41): la carátula
	// elegida a mano no bajó y se siguió con el arte de la carpeta.
	AvisoCaratula string `json:"avisoCaratula,omitempty"`
	Creado        int64  `json:"creado"`              // unix s
	Terminado     int64  `json:"terminado,omitempty"` // unix s
}

// Peticion es lo que soulseek-rutas ya validó (destino dentro de una raíz,
// nombre válido) para crear un trabajo.
type Peticion struct {
	Busqueda         string                     // id de la búsqueda (puede caducar)
	Fuente           puntuacion.Fuente          // la elegida
	Alternativas     []puntuacion.Fuente        // se guardan las MaxAlternativas primeras
	Pistas           []puntuacion.PistaEsperada // tracklist de la búsqueda (para alternativas)
	Artista, Disco   string
	Anio             int
	RGMBID, Caratula string
	Destino          string // absoluta y limpia
	NombreCarpeta    string
	Suelto           bool          // sin disco: al verificar queda en PorProcesar y no se mueve
	UnFichero        bool          // suelto de una sola pista: no pide la carpeta entera al par
	CarpetaDescargas string        // absoluta; el trabajo baja en CarpetaDescargas/<id>
	Servidor         plex.Servidor // el de la sesión que lo pidió (escaneo e índice)
}

// Opciones es lo que no depende de la conexión con Soulseek.
type Opciones struct {
	Carpeta     string                 // DATA_DIR/soulseek (se crea)
	Ajustes     func() ajustes.Ajustes // SoulseekCalidad y SoulseekEtiquetar, leídos en cada uso
	MusicBrainz MusicBrainz
	Etiquetas   Etiquetas        // nil = EtiquetasReales{}
	Lector      procesado.Lector // carátula incrustada al procesar; nil = procesado.LectorReal{}
	Caratulas   Caratulas        // carátula elegida a mano al procesar (T41); nil = no se puede forzar
	Plex        Plex
	Indice      Indice
	Ahora       func() time.Time // nil = time.Now
	// Tiempos: 0 = el valor por defecto de las constantes de arriba (las pruebas los acortan).
	MaxActivos    int // descargas a la vez
	MaxProcesados int // procesados a la vez (T85), carril aparte de las descargas
	// Topes de lo que anuncia una fuente; pasarlos la abandona.
	MaxFicherosCarpeta int   // 0 = MaxFicherosCarpeta
	MaxTamanoFichero   int64 // 0 = descargas.MaxTamanoFicheroPorDefecto
	// EspacioLibre da los bytes libres de una carpeta; nil = descargas.EspacioLibre.
	EspacioLibre func(ruta string) (uint64, error)
	EsperaCarpeta, Revision, GuardadoProgreso, TopeDesconexion, TopeSinEmpezar,
	TopeIndice, EsperaIndice, RefrescoCaratula time.Duration
}

// Red es lo que sí depende de la conexión; llega en Arrancar.
type Red struct {
	Descargas Descargas
	Buscador  Buscador
	// Proponer calcula la propuesta de un trabajo ya descargado (pestaña
	// Procesar) para que se guarde y la pestaña la lea al momento; nil = no se
	// calcula ninguna propuesta (T40).
	Proponer func(ctx context.Context, id, carpeta, nombre string) (procesado.Propuesta, error)
}

// Errores de la API.
var (
	ErrNoExiste        = errors.New("ese trabajo no existe")
	ErrYaActivo        = errors.New("ya hay una descarga en marcha de ese disco")
	ErrYaExiste        = errors.New("ya existe esa carpeta en el destino")
	ErrNoReintentable  = errors.New("solo se reintenta un trabajo fallido o cancelado")
	ErrNoProcesable    = errors.New("solo se procesa un trabajo por procesar")
	ErrProcesoInvalido = errors.New("los datos para procesar no son válidos")
)

// errorTexto lleva el mensaje para el usuario y el error centinela que se
// puede comprobar con errors.Is.
type errorTexto struct {
	texto  string
	centro error
}

func (e *errorTexto) Error() string { return e.texto }
func (e *errorTexto) Unwrap() error { return e.centro }

// Gestor lleva la cola de trabajos.
type Gestor struct {
	o         Opciones
	renombrar func(de, a string) error

	muMover   sync.Mutex // serializa elegir nombre y mover entre trabajos; se toma antes que mu
	mu        sync.Mutex
	regs      []*registro
	historial map[string]puntuacion.Historial
	red       Red
	parar     context.CancelFunc
	arrancado bool
	// redParada la pone Hit&Run al desconectar: no se lanzan trabajos que
	// necesiten la red hasta ReanudarRed.
	redParada  bool
	wg         sync.WaitGroup
	aviso      chan struct{}
	propuestas chan string
	refrescos  map[claveRefresco]*time.Timer // refrescos de carátula aplazados
}

// Nuevo crea Opciones.Carpeta y carga los tres ficheros. No lanza gorrutinas.
func Nuevo(o Opciones) (*Gestor, error) {
	if o.Carpeta == "" {
		return nil, errors.New("Falta la carpeta de datos de Soulseek (Opciones.Carpeta)")
	}
	if err := os.MkdirAll(o.Carpeta, 0o755); err != nil {
		return nil, fmt.Errorf("No se pudo crear la carpeta de datos %s: %w", o.Carpeta, err)
	}
	if o.Etiquetas == nil {
		o.Etiquetas = EtiquetasReales{}
	}
	if o.Lector == nil {
		o.Lector = procesado.LectorReal{}
	}
	rellenar(&o.MaxActivos, MaxActivos)
	rellenar(&o.MaxProcesados, MaxProcesados)
	rellenar(&o.MaxFicherosCarpeta, MaxFicherosCarpeta)
	if o.MaxTamanoFichero <= 0 {
		o.MaxTamanoFichero = descargas.MaxTamanoFicheroPorDefecto
	}
	if o.EspacioLibre == nil {
		o.EspacioLibre = descargas.EspacioLibre
	}
	o.EsperaCarpeta = duracionOr(o.EsperaCarpeta, EsperaCarpeta)
	o.Revision = duracionOr(o.Revision, Revision)
	o.GuardadoProgreso = duracionOr(o.GuardadoProgreso, GuardadoProgreso)
	o.TopeDesconexion = duracionOr(o.TopeDesconexion, TopeDesconexion)
	o.TopeSinEmpezar = duracionOr(o.TopeSinEmpezar, TopeSinEmpezar)
	o.TopeIndice = duracionOr(o.TopeIndice, TopeIndice)
	o.EsperaIndice = duracionOr(o.EsperaIndice, EsperaIndice)
	o.RefrescoCaratula = duracionOr(o.RefrescoCaratula, RefrescoCaratula)

	g := &Gestor{
		o:          o,
		renombrar:  os.Rename,
		historial:  map[string]puntuacion.Historial{},
		aviso:      make(chan struct{}, 1),
		propuestas: make(chan string, 64),
		refrescos:  map[claveRefresco]*time.Timer{},
	}
	g.cargarTodo()
	return g, nil
}

func rellenar(v *int, defecto int) {
	if *v <= 0 {
		*v = defecto
	}
}

func duracionOr(v, defecto time.Duration) time.Duration {
	if v <= 0 {
		return defecto
	}
	return v
}

func (g *Gestor) ahora() time.Time {
	if g.o.Ahora != nil {
		return g.o.Ahora()
	}
	return time.Now()
}

func (g *Gestor) ajustes() ajustes.Ajustes {
	if g.o.Ajustes != nil {
		return g.o.Ajustes()
	}
	return ajustes.Ajustes{}
}

// Arrancar lanza el planificador con esa red. Los trabajos activos siguen donde
// estaban. Si ya estaba arrancado, primero Detener.
func (g *Gestor) Arrancar(ctx context.Context, r Red) {
	g.Detener()
	g.mu.Lock()
	cctx, parar := context.WithCancel(ctx)
	g.red = r
	g.parar = parar
	g.arrancado = true
	g.wg.Add(1)
	g.mu.Unlock()
	go g.planificar(cctx)
	if r.Proponer != nil {
		g.wg.Add(1)
		go g.calcularPropuestas(cctx, r)
	}
	g.avisar()
}

// Detener para todas las gorrutinas y espera a que acaben; los trabajos se
// quedan en su estado para el próximo Arrancar. Es idempotente.
func (g *Gestor) Detener() {
	g.mu.Lock()
	parar := g.parar
	g.parar = nil
	g.arrancado = false
	for k, t := range g.refrescos {
		t.Stop()
		delete(g.refrescos, k)
	}
	g.mu.Unlock()
	if parar != nil {
		parar()
	}
	g.wg.Wait()
}

// avisar despierta al planificador sin bloquear.
func (g *Gestor) avisar() {
	select {
	case g.aviso <- struct{}{}:
	default:
	}
}

// planificar mantiene como mucho MaxActivos descargas y MaxProcesados
// procesados a la vez (G1): dos carriles independientes (T85).
func (g *Gestor) planificar(ctx context.Context) {
	defer g.wg.Done()
	for {
		g.lanzarPendientes(ctx)
		select {
		case <-ctx.Done():
			return
		case <-g.aviso:
		}
	}
}

// lanzarPendientes arranca, por antigüedad, los trabajos que caben en su
// carril: las descargas hasta MaxActivos y los procesados hasta MaxProcesados.
// Un procesado (solo disco local y aviso a Plex) no ocupa ni espera huecos de
// descarga (T85). Con la red parada, los que necesitan descargar esperan.
func (g *Gestor) lanzarPendientes(ctx context.Context) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if ctx.Err() != nil {
		return
	}
	descargas, procesados := 0, 0
	for _, r := range g.regs {
		if !r.corriendo {
			continue
		}
		if r.Proceso != nil {
			procesados++
		} else {
			descargas++
		}
	}
	pendientes := make([]*registro, 0, len(g.regs))
	for _, r := range g.regs {
		if !r.corriendo && !enReposo(r.Trabajo.Estado) {
			pendientes = append(pendientes, r)
		}
	}
	sort.SliceStable(pendientes, func(i, j int) bool {
		return pendientes[i].Trabajo.Creado < pendientes[j].Trabajo.Creado
	})
	for _, r := range pendientes {
		if g.redParada && necesitaRed(r) {
			continue
		}
		if r.Proceso != nil {
			if procesados >= g.o.MaxProcesados {
				continue
			}
			procesados++
		} else {
			if descargas >= g.o.MaxActivos {
				continue
			}
			descargas++
		}
		g.lanzar(ctx, r)
	}
}

// lanzar arranca la gorrutina de un trabajo. Se llama con el cerrojo tomado.
func (g *Gestor) lanzar(ctx context.Context, r *registro) {
	rctx, cancelar := context.WithCancel(ctx)
	r.corriendo = true
	r.cancelar = cancelar
	r.hecho = make(chan struct{})
	r.inicioFuente = g.ahora()
	g.wg.Add(1)
	go g.correr(rctx, r, g.red)
}

func terminado(estado string) bool {
	return estado == Listo || estado == Fallido || estado == Cancelado
}

// enReposo dice si un trabajo no necesita gorrutina: terminado, o suelto a la
// espera de que el usuario lo procese. No cuenta para el límite de activos.
func enReposo(estado string) bool {
	return terminado(estado) || estado == PorProcesar
}

func nuevoID() string {
	b := make([]byte, longitudID)
	if _, err := rand.Read(b); err != nil {
		panic(fmt.Sprintf("crypto/rand no funciona: %v", err))
	}
	return hex.EncodeToString(b)
}

// buscar devuelve la posición del trabajo en g.regs, o -1. Con el cerrojo tomado.
func (g *Gestor) buscar(id string) int {
	for i, r := range g.regs {
		if r.Trabajo.ID == id {
			return i
		}
	}
	return -1
}

// hayActivoConRGMBID dice si otro trabajo no terminado lleva ese RGMBID.
// Con el cerrojo tomado.
func (g *Gestor) hayActivoConRGMBID(rgmbid, salvo string) bool {
	if rgmbid == "" {
		return false
	}
	for _, r := range g.regs {
		if r.Trabajo.ID != salvo && r.Trabajo.RGMBID == rgmbid && !terminado(r.Trabajo.Estado) {
			return true
		}
	}
	return false
}

func errCarpetaRelativa(ruta string) error {
	return fallo.Nuevo(http.StatusBadRequest, fmt.Sprintf("La carpeta de descargas tiene que ser una ruta absoluta y es «%s»: corrige soulseekCarpetaDescargas", ruta))
}

func errYaActivo() error {
	return &errorTexto{"Ya hay una descarga en marcha de ese disco: mírala en Descargas", ErrYaActivo}
}

// Crear añade un trabajo a la cola.
func (g *Gestor) Crear(p Peticion) (Trabajo, error) {
	if !filepath.IsAbs(p.CarpetaDescargas) {
		return Trabajo{}, errCarpetaRelativa(p.CarpetaDescargas)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.hayActivoConRGMBID(p.RGMBID, "") {
		return Trabajo{}, errYaActivo()
	}
	if _, err := os.Lstat(filepath.Join(p.Destino, p.NombreCarpeta)); !p.Suelto && err == nil {
		return Trabajo{}, &errorTexto{
			fmt.Sprintf("Ya existe «%s» en %s: cambia el nombre de la carpeta", p.NombreCarpeta, p.Destino),
			ErrYaExiste,
		}
	}
	alternativas := p.Alternativas
	if len(alternativas) > MaxAlternativas {
		alternativas = alternativas[:MaxAlternativas]
	}
	r := &registro{
		Trabajo: Trabajo{
			ID: nuevoID(), Artista: p.Artista, Disco: p.Disco, Anio: p.Anio,
			RGMBID: p.RGMBID, Caratula: p.Caratula, Destino: p.Destino,
			NombreCarpeta: p.NombreCarpeta, Suelto: p.Suelto, Estado: EnCola, Intento: 1,
			Fuente: FuenteBreve{Usuario: p.Fuente.Usuario, Carpeta: p.Fuente.Carpeta},
			Creado: g.ahora().Unix(),
		},
		Busqueda:         p.Busqueda,
		Fuente:           p.Fuente,
		Original:         p.Fuente,
		UnFichero:        p.UnFichero,
		Alternativas:     append([]puntuacion.Fuente{}, alternativas...),
		Pistas:           append([]puntuacion.PistaEsperada{}, p.Pistas...),
		CarpetaDescargas: p.CarpetaDescargas,
		Servidor:         p.Servidor,
	}
	normalizar(r)
	g.regs = append(g.regs, r)
	g.guardarTrabajos()
	g.avisar()
	return g.paraAPI(r), nil
}

// copiaTrabajo copia un Trabajo sin compartir la lista de ficheros ni los
// punteros de PosicionCola y Espera.
func copiaTrabajo(t Trabajo) Trabajo {
	if len(t.Ficheros) > 0 {
		t.Ficheros = append([]Fichero(nil), t.Ficheros...)
	}
	if t.PosicionCola != nil {
		pos := *t.PosicionCola
		t.PosicionCola = &pos
	}
	if t.Espera != nil {
		espera := *t.Espera
		if espera.Puesto != nil {
			puesto := *espera.Puesto
			espera.Puesto = &puesto
		}
		t.Espera = &espera
	}
	return t
}

// paraAPI da la copia de un registro que sale por la API: como copiaTrabajo,
// más los campos derivados. Procesando: un trabajo con Proceso y sin terminar
// es un disco ya bajado que espera turno para procesar (T85). EsperaRed: la red
// está parada y el trabajo sigue pendiente de descargar.
func (g *Gestor) paraAPI(r *registro) Trabajo {
	t := copiaTrabajo(r.Trabajo)
	t.Procesando = r.Proceso != nil && !terminado(r.Trabajo.Estado)
	t.EsperaRed = g.redParada && !enReposo(r.Trabajo.Estado) && necesitaRed(r)
	return t
}

// comprobarDestino exige que el destino guardado siga dentro de las carpetas
// de música configuradas: al reintentar o reanudar un movimiento no basta con
// lo que se validó al crear el trabajo.
func (g *Gestor) comprobarDestino(destino string) error {
	guarda, err := ficheros.NuevaGuarda(g.ajustes().Traductor().Locales())
	if err != nil {
		return err
	}
	_, err = guarda.Dentro(destino)
	return err
}

// Reintentar vuelve a poner en cola un trabajo fallido o cancelado (P7). Uno
// procesado que falló antes del escaneo vuelve a «por-procesar» para que el
// usuario lo revise.
func (g *Gestor) Reintentar(id string) (Trabajo, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	i := g.buscar(id)
	if i < 0 {
		return Trabajo{}, fmt.Errorf("%w: %s", ErrNoExiste, id)
	}
	r := g.regs[i]
	if r.Trabajo.Estado != Fallido && r.Trabajo.Estado != Cancelado {
		return Trabajo{}, &errorTexto{"Solo se puede reintentar un trabajo fallido o cancelado", ErrNoReintentable}
	}
	if !filepath.IsAbs(r.CarpetaDescargas) {
		return Trabajo{}, errCarpetaRelativa(r.CarpetaDescargas)
	}
	// Un suelto sin procesar aún no tiene destino: se elige en Procesar.
	sinDestino := r.Trabajo.Suelto && r.Trabajo.Destino == ""
	if !sinDestino {
		if err := g.comprobarDestino(r.Trabajo.Destino); err != nil {
			return Trabajo{}, err
		}
	}
	if g.hayActivoConRGMBID(r.Trabajo.RGMBID, id) {
		return Trabajo{}, errYaActivo()
	}
	if r.Proceso != nil && !(r.Trabajo.RutaFinal != "" && r.PasoFallido == Escaneando) {
		return g.volverAProcesar(r)
	}
	retoma := r.Trabajo.RutaFinal != "" && (r.PasoFallido == Etiquetando || r.PasoFallido == Escaneando)
	if !retoma {
		r.Fuente = r.Original
		r.Trabajo.Fuente = FuenteBreve{Usuario: r.Original.Usuario, Carpeta: r.Original.Carpeta}
		r.Trabajo.Intento = 1
		r.Trabajo.RutaFinal = ""
		r.Trabajo.ClaveDisco = 0
		r.Trabajo.Progreso, r.Trabajo.Bytes, r.Trabajo.Total = 0, 0, 0
		r.Descartadas = []string{}
		r.Ficheros = []ficheroLista{}
		r.Trabajo.Ficheros = nil
		r.PasoFallido = ""
	}
	r.Trabajo.Error = ""
	r.Trabajo.Terminado = 0
	r.Trabajo.Velocidad = 0
	r.Trabajo.PosicionCola = nil
	r.Trabajo.Espera = nil
	r.Trabajo.Estado = EnCola
	g.guardarTrabajos()
	g.avisar()
	return g.paraAPI(r), nil
}

// Cancelar cancela un trabajo activo (borra su carpeta de descargas, nunca la
// biblioteca), quita uno terminado de la lista o descarta uno por procesar
// (lo quita y borra su carpeta de trabajo).
func (g *Gestor) Cancelar(id string) error {
	g.mu.Lock()
	i := g.buscar(id)
	if i < 0 {
		g.mu.Unlock()
		return fmt.Errorf("%w: %s", ErrNoExiste, id)
	}
	r := g.regs[i]
	if terminado(r.Trabajo.Estado) {
		g.regs = append(g.regs[:i], g.regs[i+1:]...)
		g.guardarTrabajos()
		g.mu.Unlock()
		return nil
	}
	if r.Trabajo.Estado == PorProcesar {
		g.regs = append(g.regs[:i], g.regs[i+1:]...)
		g.guardarTrabajos()
		carpeta := carpetaTrabajo(r)
		g.mu.Unlock()
		borrarCarpeta(carpeta)
		return nil
	}
	if r.cancelar != nil {
		r.cancelar()
	}
	hecho := r.hecho
	r.Trabajo.Estado = Cancelado
	r.Trabajo.Terminado = g.ahora().Unix()
	r.Trabajo.Velocidad = 0
	r.Trabajo.PosicionCola = nil
	r.Trabajo.Espera = nil
	marcarFicherosCancelados(&r.Trabajo)
	carpeta := carpetaTrabajo(r)
	g.guardarTrabajos()
	g.mu.Unlock()

	if hecho != nil {
		<-hecho
	}
	if err := os.RemoveAll(carpeta); err != nil {
		log.Printf("soulseek: no se pudo borrar %s al cancelar: %v", carpeta, err)
	}
	return nil
}

// LimpiarTerminados quita todos los listo, fallido y cancelado.
func (g *Gestor) LimpiarTerminados() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	activos := g.regs[:0]
	for _, r := range g.regs {
		if !terminado(r.Trabajo.Estado) {
			activos = append(activos, r)
		}
	}
	g.regs = activos
	g.guardarTrabajos()
	return nil
}

// Listar da los activos (creado asc) y luego los terminados (terminado desc).
// Los terminados solo mandan de cada fichero la ruta y su estado (T67): la
// lista entera con bytes y totales engordaba cada sondeo de 2 s.
func (g *Gestor) Listar() []Trabajo {
	g.mu.Lock()
	defer g.mu.Unlock()
	activos := []Trabajo{}
	hechos := []Trabajo{}
	for _, r := range g.regs {
		if terminado(r.Trabajo.Estado) {
			t := g.paraAPI(r)
			t.Ficheros = ficherosResumen(&t, r.Ficheros)
			hechos = append(hechos, t)
		} else {
			activos = append(activos, g.paraAPI(r))
		}
	}
	sort.SliceStable(activos, func(i, j int) bool { return activos[i].Creado < activos[j].Creado })
	sort.SliceStable(hechos, func(i, j int) bool { return hechos[i].Terminado > hechos[j].Terminado })
	return append(activos, hechos...)
}

// Resumen da el número de trabajos activos y su progreso conjunto.
func (g *Gestor) Resumen() (activos int, progreso float64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	var bytes, total int64
	for _, r := range g.regs {
		if enReposo(r.Trabajo.Estado) {
			continue
		}
		activos++
		bytes += r.Trabajo.Bytes
		total += r.Trabajo.Total
	}
	if total > 0 {
		progreso = float64(bytes) / float64(total)
	}
	return activos, progreso
}

// HayTrafico dice si algún trabajo moverá bytes ahora mismo: alguno recibió
// bytes en los últimos umbral o tiene una descarga en Fase Descargando. El
// estado pegado «descargando» de un trabajo con varios ficheros no basta: puede
// tener uno completo y el siguiente esperando en una cola ajena.
func (g *Gestor) HayTrafico(umbral time.Duration) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	ahora := g.ahora()
	for _, r := range g.regs {
		if !r.ultimoByte.IsZero() && ahora.Sub(r.ultimoByte) < umbral {
			return true
		}
		if r.descargaEnMarcha {
			return true
		}
	}
	return false
}

// PausarRed corta los trabajos que están en el paso de descarga sin marcarlos
// fallidos y deja de lanzarlos hasta ReanudarRed. La usan Hit&Run y cualquier
// desconexión: los que esperan en una cola ajena se vuelven a pedir al
// reconectar.
func (g *Gestor) PausarRed() {
	g.mu.Lock()
	g.redParada = true
	var cancelar []context.CancelFunc
	for _, r := range g.regs {
		if !necesitaRed(r) {
			continue
		}
		r.descargaEnMarcha = false
		if r.corriendo && r.cancelar != nil {
			cancelar = append(cancelar, r.cancelar)
		}
	}
	g.mu.Unlock()
	for _, c := range cancelar {
		c()
	}
}

// ReanudarRed vuelve a lanzar los trabajos que necesitan la red. Es idempotente.
func (g *Gestor) ReanudarRed() {
	g.mu.Lock()
	pausada := g.redParada
	g.redParada = false
	g.mu.Unlock()
	if pausada {
		g.avisar()
	}
}

// necesitaRed dice si un trabajo tiene que empezar por el paso de descarga.
// Con el cerrojo tomado.
func necesitaRed(r *registro) bool {
	return pasoInicial(*r) == Conectando
}

// CarpetaDescargas es el ajuste si no es "" (tiene que ser absoluto); si no,
// <padre de raices[0]>/.lauds-descargas.
func CarpetaDescargas(ajuste string, raices []string) (string, error) {
	if ajuste != "" {
		if !filepath.IsAbs(ajuste) {
			return "", errors.New("soulseekCarpetaDescargas tiene que ser una ruta absoluta")
		}
		return filepath.Clean(ajuste), nil
	}
	if len(raices) == 0 {
		return "", errors.New("No hay carpetas de música: indícalas en Ajustes › Sonido › Módulos › Edición, o pon una carpeta de descargas")
	}
	return filepath.Join(filepath.Dir(filepath.Clean(raices[0])), ".lauds-descargas"), nil
}

// carpetaTrabajo es donde baja el trabajo: CarpetaDescargas/<id>.
func carpetaTrabajo(r *registro) string {
	return filepath.Join(r.CarpetaDescargas, r.Trabajo.ID)
}
