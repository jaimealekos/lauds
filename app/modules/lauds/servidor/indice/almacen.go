// Índice completo de una sección de la biblioteca, en caché.
//
// Porta la caché de índices de server.js: el JSON comprimido con gzip se guarda
// en memoria y en disco, se construye paginando a Plex en segundo plano y se
// parchea sin reconstruirlo cuando se pone una nota desde lauds. Una
// construcción en marcha es una promesa compartida: quien llega mientras tanto
// se suma a ella en vez de arrancar otra. Cada entrada guarda la base (lo que
// dio Plex más los confirmados) y el publicado (la base con la capa de rutas
// aplicada). `construidoEn` es el builtAt publicado y cambia con las rutas;
// `construidoReal` es la hora de la construcción real y es la que usan la
// caducidad y la revisión barata. `revisadoEn` es cuándo se comprobó que seguía
// valiendo.
package indice

import (
	"context"
	"runtime"
	"sync"
	"time"

	"lauds/modules/lauds/servidor/carpetas"
	"lauds/modules/lauds/servidor/modelo"
	"lauds/modules/lauds/servidor/plex"
)

const (
	// TTL es INDEX_TTL_MS: mientras no pase este tiempo desde la última
	// revisión, el índice se da por bueno sin preguntar a Plex.
	TTL = 10 * time.Minute
	// TTLVersion es el TTL de la comprobación que hace GET /api/library/version:
	// corto para que un disco que Plex añade por su cuenta llegue a Inicio en
	// menos de un minuto. Cuesta una consulta a Plex de una sola pista.
	TTLVersion = 30 * time.Second
	// EdadMaxima es INDEX_MAX_EDAD_MS: un índice construido hace más que esto
	// se reconstruye aunque Plex no dé otra señal (ediciones de metadatos).
	EdadMaxima = 24 * time.Hour
	// TamanoPagina es el X-Plex-Container-Size de cada página.
	TamanoPagina = 1000
	// PlazoPagina es el plazo de cada página (timeoutMs: 120000).
	PlazoPagina = 120 * time.Second
	// PlazoRevision es el plazo de la consulta barata (timeoutMs: 8000).
	PlazoRevision = 8 * time.Second
	// NivelGzip es el nivel de compresión del índice ({ level: 6 }).
	NivelGzip = 6
)

// Seccion es la sección de la biblioteca de un índice. Viaja tal cual en la
// clave "section" del índice.
type Seccion struct {
	ID          int64    `json:"id"`
	Titulo      string   `json:"title"`
	Ubicaciones []string `json:"locations"` // nunca nil al publicar
}

// SeccionDe arma la sección id con su directorio de /library/sections:
// { id, title: dir.title, locations: (dir.Location || []).map(l => l.path) }.
func SeccionDe(id int64, d modelo.Directorio) Seccion {
	ubicaciones := make([]string, 0, len(d.Location))
	for _, l := range d.Location {
		ubicaciones = append(ubicaciones, string(l.Path))
	}
	return Seccion{ID: id, Titulo: string(d.Title), Ubicaciones: ubicaciones}
}

// Publicado es un índice listo para servir: el JSON comprimido con gzip y su
// ETag entre comillas. GZ se comparte con la caché y nadie lo modifica.
type Publicado struct {
	GZ   []byte
	ETag string
}

// Progreso es el avance de una construcción en marcha.
type Progreso struct {
	Hechas int64  `json:"done"`
	Total  int64  `json:"total"`
	Fase   string `json:"phase"` // "tracks" o "albums"
}

// Estado es el cuerpo de GET /api/library/status.
type Estado struct {
	Construyendo bool      `json:"building"`
	Progreso     *Progreso `json:"progress"` // nil sale null
	ConstruidoEn *int64    `json:"builtAt"`  // milisegundos; nil sale null
}

// VersionIndice es el cuerpo de GET /api/library/version: la marca de la
// última reconstrucción del índice, sin leer el disco ni Plex.
type VersionIndice struct {
	ConstruidoEn *int64 `json:"builtAt"` // milisegundos; nil sale null
}

// Almacen guarda los índices de todas las secciones de todos los servidores
// Plex, en memoria y en <carpetaDatos>, las notas y escuchas recientes de cada
// servidor y la capa de rutas pendientes de la edición instantánea. Es seguro
// entre gorrutinas.
type Almacen struct {
	// Traductor traduce al publicar las rutas que vienen de Plex.
	Traductor carpetas.Fuente

	cliente *plex.Cliente
	carpeta string       // GB_DATA_DIR
	ahora   func() int64 // milisegundos Unix; las pruebas lo sustituyen
	windows bool         // comparar rutas sin mayúsculas y con \, como Windows; fijo tras Nuevo, se lee sin cerrojo
	// publicar calcula un índice con cambios de ruta aplicados; las pruebas lo
	// sustituyen para provocar fallos. Es publicarDesdeBase.
	publicar func(base []byte, cambios []cambioRuta, publicadoEn int64, windows bool) ([]byte, error)
	// costura, si no es nil, se llama en los puntos costura*. Solo la ponen las
	// pruebas, para meter un cambio en la ventana entre calcular y publicar.
	costura func(punto string)

	mu       sync.Mutex
	entradas map[clave]*entrada                          // indexCache
	notas    map[string]map[int64]modelo.NotaReciente    // notasRecientes
	escuchas map[string]map[int64]modelo.EscuchaReciente // escuchasRecientes
	rutas    map[claveRutas][]cambioRuta                 // capa de rutas pendiente
	// confirmadas guarda las rutas que salieron de la capa y que aún tienen
	// que aplicar las construcciones que empezaron antes de la confirmación.
	confirmadas map[claveRutas][]cambioConfirmado
	hechas      map[claveRutas][]string // últimas claves confirmadas (maxHechas), para no readmitir reintentos
	secuencia   int64                   // orden de llegada de cambios y confirmaciones
	rutasRotas  error                   // la capa ilegible se apartó; no se escribe hasta reiniciar

	escritura      sync.Mutex     // publicar y escribir en disco, en orden
	rutasEscritura sync.Mutex     // la capa se escribe entera y en orden
	fondo          sync.WaitGroup // construcciones y parches en marcha
}

// Puntos de la costura: justo después de leer lo que se va a calcular y antes de
// volver a coger a.mu para publicarlo.
const (
	costuraParche       = "parche"       // parchearUnaVez, con a.escritura
	costuraRecalculo    = "recalculo"    // recalcularPublicado, con a.escritura
	costuraCarga        = "carga"        // cargarDeDisco, sin cerrojos
	costuraPartes       = "partes"       // mapaDePartes, sin cerrojos
	costuraCapa         = "capa"         // cambiarCapa, con a.rutasEscritura
	costuraConstruccion = "construccion" // construir, sin cerrojos, antes de publicar
	costuraPublicacion  = "publicacion"  // publicarConstruccion, con a.escritura
)

// enCostura llama a la costura de las pruebas, si la hay.
func (a *Almacen) enCostura(punto string) {
	if a.costura != nil {
		a.costura(punto)
	}
}

// clave es indexKey: un índice por servidor Plex, sección y pares de rutas.
type clave struct {
	maquina string // machineId del servidor
	seccion int64
	huella  string // Traductor.Huella(); "" si no hay pares o son identidad
}

// huella resume los pares de rutas del momento.
func (a *Almacen) huella() string {
	return a.Traductor.Actual().Huella()
}

// entrada es un valor de indexCache.
type entrada struct {
	huella          string        // la clave con la que se creó; fija su ruta en disco
	base            []byte        // gz del índice tal como lo dio Plex más los confirmados
	gz              []byte        // gz publicado: base con la capa aplicada; == base si no hay capa
	etag            string        // etagDe(gz)
	generacion      uint64        // sube con cada cambio de base o de capa
	construidoEn    int64         // builtAt publicado, ms; cambia con las rutas
	construidoReal  int64         // hora de la construcción real, ms; no cambia con las rutas
	revisadoEn      int64         // revisadoAt, ms; 0 = nunca; solo en memoria
	totalSize       int64         // totalSize del índice
	seccion         Seccion       // metadatos para reconstruir desde Version
	revisando       bool          // una comprobación barata en marcha
	construccion    *construccion // building; nil si no hay una en marcha
	pendiente       *construccion // reconstrucción encolada; nil si no hay
	progreso        *Progreso     // progress; nil fuera de una construcción
	parcheando      bool
	parchePendiente bool

	partes           map[string]string // RutaParte -> Fichero de hoy; nil hasta que se pide
	partesGeneracion uint64            // generación con la que se calculó partes
}

// construccion es una construcción en marcha (o encolada): la promesa
// entry.construccion o entry.pendiente.
type construccion struct {
	hecha  chan struct{} // se cierra al terminar, bien o mal
	err    error         // se fija antes de cerrar hecha y se lee después
	inicio int64         // secuencia de la capa al arrancar
}

// Nuevo crea un Almacen vacío que habla con Plex por cliente y guarda los
// índices en carpetaDatos. Recarga la capa de rutas pendientes; los índices no
// se leen hasta que se pide uno.
func Nuevo(cliente *plex.Cliente, carpetaDatos string) *Almacen {
	a := &Almacen{
		cliente:     cliente,
		carpeta:     carpetaDatos,
		ahora:       func() int64 { return time.Now().UnixMilli() },
		windows:     runtime.GOOS == "windows",
		publicar:    publicarDesdeBase,
		entradas:    map[clave]*entrada{},
		notas:       map[string]map[int64]modelo.NotaReciente{},
		escuchas:    map[string]map[int64]modelo.EscuchaReciente{},
		rutas:       map[claveRutas][]cambioRuta{},
		confirmadas: map[claveRutas][]cambioConfirmado{},
		hechas:      map[claveRutas][]string{},
	}
	a.cargarRutas()
	return a
}

// Obtener es la parte de GET /api/library/index que toca la caché: el índice
// de la sección desde memoria o disco; si no hay o refrescar es true, espera a
// que se construya; si lo hay pero Plex dice que está viejo, lanza la
// reconstrucción en segundo plano y devuelve el que había. ctx es el de la
// petición: cubre la consulta a Plex y la espera, nunca la construcción.
func (a *Almacen) Obtener(ctx context.Context, servidor plex.Servidor, seccion Seccion, refrescar bool) (Publicado, error) {
	k := clave{maquina: servidor.MachineID, seccion: seccion.ID, huella: a.huella()}
	a.mu.Lock()
	e := a.entradas[k]
	a.mu.Unlock()
	if e == nil {
		e = a.cargarDeDisco(servidor, seccion.ID, k.huella)
	}

	var sinGZ bool
	if e != nil {
		a.mu.Lock()
		e.seccion = seccion
		sinGZ = e.gz == nil
		a.mu.Unlock()
	}
	if refrescar {
		// Un refresco no se suma a una construcción que pudo empezar antes del
		// cambio (otra descarga que todavía no estaba): encola una
		// reconstrucción de cero y espera a esa, como Reconstruir.
		nueva, c := a.encolarReconstruccion(servidor, seccion)
		return a.esperar(ctx, nueva, c)
	}
	if e == nil || sinGZ {
		nueva, c := a.iniciar(servidor, seccion)
		return a.esperar(ctx, nueva, c)
	}

	if a.revisarCaducado(ctx, servidor, seccion.ID, e, TTL) {
		// En segundo plano: se sirve lo que había.
		a.iniciar(servidor, seccion)
	}

	a.mu.Lock()
	publicado := Publicado{GZ: e.gz, ETag: e.etag}
	a.mu.Unlock()
	return publicado, nil
}

// soloPistas es lo único que PistasDe necesita del índice publicado.
type soloPistas struct {
	Pistas []modelo.Pista `json:"tracks"`
}

// PistasDe devuelve las pistas del índice de esa sección (el de memoria o el
// de disco; si no hay ninguno, lo construye como Obtener con refrescar=false).
// Descomprime y descodifica el Publicado; solo la lista "tracks".
func (a *Almacen) PistasDe(ctx context.Context, servidor plex.Servidor, seccion Seccion) ([]modelo.Pista, error) {
	publicado, err := a.Obtener(ctx, servidor, seccion, false)
	if err != nil {
		return nil, err
	}
	return pistasDeGZ(publicado.GZ)
}

// Estado es GET /api/library/status: lo que hay en memoria del índice de la
// sección, sin leer el disco ni preguntar a Plex.
func (a *Almacen) Estado(servidor plex.Servidor, seccionID int64) Estado {
	k := clave{maquina: servidor.MachineID, seccion: seccionID, huella: a.huella()}
	a.mu.Lock()
	defer a.mu.Unlock()
	e := a.entradas[k]
	if e == nil {
		return Estado{}
	}
	estado := Estado{Construyendo: e.construccion != nil}
	if e.progreso != nil {
		progreso := *e.progreso
		estado.Progreso = &progreso
	}
	if e.construidoEn != 0 {
		construidoEn := e.construidoEn
		estado.ConstruidoEn = &construidoEn
	}
	return estado
}

// Version es GET /api/library/version: lo que el navegador consulta para saber
// si el índice cambió. Antes de responder hace la comprobación barata de
// caducidad —la consulta a Plex va limitada por el TTL y nunca hay dos a la
// vez— y, si el índice está viejo, lanza su reconstrucción en segundo plano sin
// esperarla: esta respuesta trae el builtAt actual y la siguiente ya verá el
// nuevo. No lee el disco hasta que hace falta cargar la entrada, y sin entrada
// devuelve builtAt nulo.
func (a *Almacen) Version(ctx context.Context, servidor plex.Servidor, seccionID int64) VersionIndice {
	k := clave{maquina: servidor.MachineID, seccion: seccionID, huella: a.huella()}
	a.mu.Lock()
	e := a.entradas[k]
	a.mu.Unlock()
	if e == nil {
		e = a.cargarDeDisco(servidor, seccionID, k.huella)
	}
	if e == nil {
		return VersionIndice{}
	}

	a.mu.Lock()
	enMarcha := e.construccion != nil || e.pendiente != nil
	seccion := e.seccion
	a.mu.Unlock()

	if !enMarcha && seccion.ID != 0 && a.revisarCaducado(ctx, servidor, seccionID, e, TTLVersion) {
		a.iniciar(servidor, seccion)
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	version := VersionIndice{}
	if e.construidoEn != 0 {
		construidoEn := e.construidoEn
		version.ConstruidoEn = &construidoEn
	}
	return version
}

// Reconstruir es lo que hace programarReindex al vencer su espera: construye el
// índice de la sección de cero y espera al resultado. Si ya hay una construcción
// en marcha no la tira ni lanza otra en paralelo: deja una sola reconstrucción
// pendiente que arranca al terminar la actual (de cero, porque la actual pudo
// empezar antes del cambio), y todas las llamadas que lleguen mientras tanto se
// suman a esa misma pendiente. Sin construcción en marcha, como siempre: se
// olvida el índice y se construye uno nuevo.
func (a *Almacen) Reconstruir(ctx context.Context, servidor plex.Servidor, seccion Seccion) error {
	e, c := a.encolarReconstruccion(servidor, seccion)
	_, err := a.esperar(ctx, e, c)
	return err
}

// encolarReconstruccion deja lista una reconstrucción de cero de la sección y
// devuelve la entrada y la construcción a la que sumarse. Si ya hay una
// reconstrucción encolada, todas se suman a ella. Si hay una construcción en
// marcha (que pudo empezar antes del cambio), se encola una sola
// reconstrucción sobre la misma entrada y se espera a esa. Sin nada en marcha,
// se olvida lo cacheado y se construye de cero.
func (a *Almacen) encolarReconstruccion(servidor plex.Servidor, seccion Seccion) (*entrada, *construccion) {
	k := clave{maquina: servidor.MachineID, seccion: seccion.ID, huella: a.huella()}
	a.mu.Lock()
	defer a.mu.Unlock()
	e := a.entradas[k]
	switch {
	case e != nil && e.pendiente != nil:
		return e, e.pendiente
	case e != nil && e.construccion != nil:
		c := &construccion{hecha: make(chan struct{})}
		e.pendiente = c
		return e, c
	default:
		delete(a.entradas, k)
		e = &entrada{huella: k.huella}
		a.entradas[k] = e
		return e, a.lanzar(servidor, seccion, e)
	}
}

// iniciar es la parte síncrona de buildIndex. Se llama con a.mu libre.
// Devuelve la entrada y la construcción a la que sumarse.
func (a *Almacen) iniciar(servidor plex.Servidor, seccion Seccion) (*entrada, *construccion) {
	k := clave{maquina: servidor.MachineID, seccion: seccion.ID, huella: a.huella()}
	a.mu.Lock()
	defer a.mu.Unlock()
	e := a.entradas[k]
	if e != nil && e.construccion != nil {
		return e, e.construccion
	}
	if e == nil {
		// Una entrada que ya existía conserva su gz, su etag y sus fechas
		// hasta que la construcción publique.
		e = &entrada{huella: k.huella}
		a.entradas[k] = e
	}
	return e, a.lanzar(servidor, seccion, e)
}

// lanzar crea y arranca una construcción de cero sobre e. Se llama con a.mu
// cogido y devuelve la promesa a la que sumarse.
func (a *Almacen) lanzar(servidor plex.Servidor, seccion Seccion, e *entrada) *construccion {
	e.seccion = seccion
	c := &construccion{hecha: make(chan struct{})}
	a.arrancar(servidor, seccion, e, c)
	return c
}

// arrancar pone en marcha la construcción de la promesa c sobre e. Se llama con
// a.mu cogido.
func (a *Almacen) arrancar(servidor plex.Servidor, seccion Seccion, e *entrada, c *construccion) {
	c.inicio = a.secuencia
	e.progreso = &Progreso{Hechas: 0, Total: 0, Fase: "tracks"}
	e.construccion = c
	a.fondo.Add(1)
	go a.construir(servidor, seccion, e, c)
}

// arrancarPendiente lanza la reconstrucción encolada, si la hay, reutilizando su
// promesa: quien la esperaba despierta cuando acabe la construcción nueva. Se
// llama con a.mu cogido y con e.construccion ya en nil.
func (a *Almacen) arrancarPendiente(servidor plex.Servidor, seccion Seccion, e *entrada) {
	if e.pendiente == nil {
		return
	}
	c := e.pendiente
	e.pendiente = nil
	a.arrancar(servidor, seccion, e, c)
}

// esperar espera a que termine la construcción c (o a que lo haga ctx) y
// devuelve el índice publicado en la entrada e, con el parche ya aplicado si
// llegó a publicarse.
func (a *Almacen) esperar(ctx context.Context, e *entrada, c *construccion) (Publicado, error) {
	select {
	case <-c.hecha:
	case <-ctx.Done():
		// La construcción sigue en su gorrutina.
		return Publicado{}, ctx.Err()
	}
	if c.err != nil {
		return Publicado{}, c.err
	}
	a.mu.Lock()
	publicado := Publicado{GZ: e.gz, ETag: e.etag}
	a.mu.Unlock()
	return publicado, nil
}

// notasDe es notasDe de Node: el mapa de notas del servidor, creado si no
// existe. Se llama con a.mu cogido.
func (a *Almacen) notasDe(maquina string) map[int64]modelo.NotaReciente {
	notas := a.notas[maquina]
	if notas == nil {
		notas = map[int64]modelo.NotaReciente{}
		a.notas[maquina] = notas
	}
	return notas
}

// escuchasDe es el hermano de notasDe para las escuchas: el mapa de escuchas
// del servidor, creado si no existe. Se llama con a.mu cogido.
func (a *Almacen) escuchasDe(maquina string) map[int64]modelo.EscuchaReciente {
	escuchas := a.escuchas[maquina]
	if escuchas == nil {
		escuchas = map[int64]modelo.EscuchaReciente{}
		a.escuchas[maquina] = escuchas
	}
	return escuchas
}

// esperarFondo espera a las construcciones y parches en marcha. Solo lo llaman
// las pruebas.
func (a *Almacen) esperarFondo() {
	a.fondo.Wait()
}
