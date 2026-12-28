// Letras de las pistas: GET /api/lyrics/:key.
//
// Responde con la letra de una pista de Plex buscándola, en cascada, en el
// fichero .lrc o .txt que haya junto al audio, en el flujo de letra de Plex y
// en LRCLIB (la única que sale a internet, apagable con GB_LETRAS_FUERA=0), y
// guarda en memoria las últimas respuestas para no repetir el trabajo. Porta el
// bloque «letras» de server.js (líneas 1655-1842).
package letras

import (
	"net/http"
	"reflect"
	"sync"
	"time"

	"lauds/modules/lauds/servidor/carpetas"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/js"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/sesiones"
	"lauds/modules/lauds/servidor/web"
)

const (
	// TopeCache es TOPE_LETRAS: respuestas que guarda la caché como mucho.
	TopeCache = 500
	// PlazoMetadatos es el timeoutMs de la consulta de la pista a Plex.
	PlazoMetadatos = 15 * time.Second
	// PlazoFlujo es el timeoutMs de cada flujo de letra de Plex.
	PlazoFlujo = 8 * time.Second
	// PlazoLRCLIB es el del AbortController de LRCLIB, que cubre también la
	// lectura del cuerpo.
	PlazoLRCLIB = 8 * time.Second
	// BaseLRCLIBPorDefecto es la base de la API de LRCLIB.
	BaseLRCLIBPorDefecto = "https://lrclib.net"
	// PlazoTraduccion cubre cada petición a Google o a MyMemory, cuerpo incluido.
	PlazoTraduccion = 10 * time.Second
	// BaseGooglePorDefecto es la base del punto gtx de Google Translate.
	BaseGooglePorDefecto = "https://translate.googleapis.com"
	// BaseMyMemoryPorDefecto es la base de la API de MyMemory.
	BaseMyMemoryPorDefecto = "https://api.mymemory.translated.net"
	// TraduccionMaxLineas es el máximo de líneas por petición.
	TraduccionMaxLineas = 400
	// TraduccionMaxCaracteres es el máximo de caracteres en total por petición.
	TraduccionMaxCaracteres = 20000
	// TraduccionTrozo es el máximo de caracteres (runas) por petición a Google.
	TraduccionTrozo = 1500
	// TraduccionMyMemoryMax es el máximo de caracteres por petición a MyMemory.
	TraduccionMyMemoryMax = 500
	// TraduccionDeteccion es cuántos caracteres de la letra bastan para detectar.
	TraduccionDeteccion = 500
	// TraduccionCache es el número máximo de traducciones guardadas.
	TraduccionCache = 200
)

// Letras atiende GET /api/lyrics/:key. Se crea una vez con Nuevo y se comparte
// entre peticiones: es seguro usarlo desde varias gorrutinas. Los campos
// exportados no se cambian después de la primera petición.
type Letras struct {
	Sesiones     *sesiones.Almacen // sesiones de lauds
	Plex         *plex.Cliente     // metadatos y flujos de letra de Plex
	LetrasFuera  bool              // LETRAS_FUERA: se consulta LRCLIB
	BaseLRCLIB   string            // base de LRCLIB, sin barra final
	BaseGoogle   string            // base del punto gtx de Google, sin barra final
	BaseMyMemory string            // base de MyMemory, sin barra final
	HTTP         *http.Client      // cliente de LRCLIB y de traducción; nunca el de Plex
	Traductor    carpetas.Fuente   // rutas de Plex a este equipo; nil no traduce

	plazoMetadatos  time.Duration // PlazoMetadatos; las pruebas lo acortan
	plazoFlujo      time.Duration // PlazoFlujo; las pruebas lo acortan
	plazoLRCLIB     time.Duration // PlazoLRCLIB; las pruebas lo acortan
	plazoTraduccion time.Duration // PlazoTraduccion; las pruebas lo acortan

	mu          sync.Mutex                     // protege cache, orden, paresUsados y la caché de traducciones
	cache       map[string]any                 // claveCache → *conLetra o sinLetra
	orden       []string                       // claves de cache, de la más antigua a la más nueva
	paresUsados carpetas.Traductor             // pares con los que se llenó la caché
	trad        map[string]respuestaTraduccion // claveTraduccion → respuesta
	ordenTrad   []string                       // claves de trad, de la más antigua a la más nueva
}

// Nuevo crea las rutas de letras con la caché vacía, BaseLRCLIB =
// BaseLRCLIBPorDefecto, HTTP = &http.Client{} y los plazos de las constantes.
// letrasFuera es os.Getenv("GB_LETRAS_FUERA") != "0", que calcula main.
func Nuevo(almacen *sesiones.Almacen, cliente *plex.Cliente, letrasFuera bool) *Letras {
	return &Letras{
		Sesiones:        almacen,
		Plex:            cliente,
		LetrasFuera:     letrasFuera,
		BaseLRCLIB:      BaseLRCLIBPorDefecto,
		BaseGoogle:      BaseGooglePorDefecto,
		BaseMyMemory:    BaseMyMemoryPorDefecto,
		HTTP:            &http.Client{},
		plazoMetadatos:  PlazoMetadatos,
		plazoFlujo:      PlazoFlujo,
		plazoLRCLIB:     PlazoLRCLIB,
		plazoTraduccion: PlazoTraduccion,
		cache:           make(map[string]any),
		trad:            make(map[string]respuestaTraduccion),
	}
}

// Registrar añade GET /api/lyrics/:key y POST /api/traduccion al enrutador.
func (l *Letras) Registrar(e *web.Enrutador) {
	e.Registrar(http.MethodGet, "/api/lyrics/:key", l.atender)
	e.Registrar(http.MethodPost, "/api/traduccion", l.traducir)
}

// sinLetra es la respuesta cuando ninguna fuente dio letra.
type sinLetra struct {
	Hay          bool `json:"hay"`          // siempre false
	BuscadoFuera bool `json:"buscadoFuera"` // Letras.LetrasFuera
}

// Tipos de /library/metadata/<key>. Las hojas son any y se leen con textoDe y
// numeroDe (convención 9 sin el paquete modelo, del que este no depende).
type respuestaPista struct {
	MediaContainer *contenedorPista `json:"MediaContainer"`
}

type contenedorPista struct {
	Metadata []*pistaPlex `json:"Metadata"`
}

type pistaPlex struct {
	Title            any         `json:"title"`
	OriginalTitle    any         `json:"originalTitle"`
	GrandparentTitle any         `json:"grandparentTitle"`
	ParentTitle      any         `json:"parentTitle"`
	Duration         any         `json:"duration"`
	Media            []medioPlex `json:"Media"`
}

type medioPlex struct {
	Part []partePlex `json:"Part"`
}

type partePlex struct {
	File   any         `json:"file"`
	Stream []flujoPlex `json:"Stream"`
}

// atender es el manejador de GET /api/lyrics/:key.
func (l *Letras) atender(w http.ResponseWriter, r *http.Request, p web.Params) error {
	servidor, err := l.Sesiones.Servidor(r)
	if err != nil {
		return err
	}
	l.actualizarPares()
	key := p["key"]
	clave := claveCache(servidor, key)
	if valor, ok := l.leer(clave); ok {
		web.EnviarJSON(w, http.StatusOK, valor, nil)
		return nil
	}

	var datos respuestaPista
	err = l.Plex.JSON(r.Context(), servidor.BaseURI,
		"/library/metadata/"+js.CodificarComponente(key),
		plex.Opciones{Token: servidor.Token, Plazo: l.plazoMetadatos}, &datos)
	if err != nil {
		if r.Context().Err() != nil {
			return r.Context().Err()
		}
		return fallo.Nuevo(502, "No se pudo consultar la pista")
	}
	if datos.MediaContainer == nil {
		return fallo.Nuevo(502, "No se pudo consultar la pista")
	}
	if len(datos.MediaContainer.Metadata) == 0 || datos.MediaContainer.Metadata[0] == nil {
		return fallo.Nuevo(404, "Pista no encontrada")
	}
	md := datos.MediaContainer.Metadata[0]

	ruta := ""
	flujos := make([]flujoPlex, 0)
	for _, medio := range md.Media {
		for _, parte := range medio.Part {
			if texto := textoDe(parte.File); texto != "" {
				ruta = texto
			}
			for _, f := range parte.Stream {
				if tipo, ok := numeroDe(f.StreamType); ok && tipo == 4 && textoDe(f.Key) != "" {
					flujos = append(flujos, f)
				}
			}
		}
	}

	var salida any
	falloRed := false
	local, hayLocal := l.Traductor.Actual().ALocal(ruta)
	if letra := letraDeDisco(local); hayLocal && letra != nil {
		salida = letra
	} else if letra, falloPlex := l.letraDePlex(r.Context(), servidor, flujos); letra != nil {
		salida = letra
	} else {
		artista := textoDe(md.OriginalTitle)
		if artista == "" {
			artista = textoDe(md.GrandparentTitle)
		}
		ms, _ := numeroDe(md.Duration)
		letra, falloFuera := l.letraDeFuera(r.Context(), artista, textoDe(md.Title), textoDe(md.ParentTitle), ms/1000)
		if letra != nil {
			salida = letra
		}
		falloRed = falloPlex || falloFuera
	}
	guardable := true
	if salida == nil {
		if r.Context().Err() != nil {
			return r.Context().Err()
		}
		salida = sinLetra{Hay: false, BuscadoFuera: l.LetrasFuera}
		// Un «sin letra» por un fallo de red no es una respuesta: la próxima vez
		// se vuelve a preguntar.
		guardable = !falloRed
	}

	if guardable {
		l.guardar(clave, salida)
	}
	web.EnviarJSON(w, http.StatusOK, salida, nil)
	return nil
}

// claveCache separa la caché por servidor: la misma key es otra pista en otro
// Plex. Sin MachineID (sesiones viejas) identifica al servidor su dirección.
func claveCache(servidor plex.Servidor, key string) string {
	id := servidor.MachineID
	if id == "" {
		id = servidor.BaseURI
	}
	return id + "\x00" + key
}

// actualizarPares vacía la caché cuando cambian los pares configurados. No vale
// comparar la huella: sin pares y con pares identidad da lo mismo (""), y la
// caché guarda rutas locales. Se comparan los traductores enteros, que son
// inmutables.
func (l *Letras) actualizarPares() {
	actual := l.Traductor.Actual()
	l.mu.Lock()
	defer l.mu.Unlock()
	if reflect.DeepEqual(l.paresUsados, actual) {
		return
	}
	l.paresUsados = actual
	l.cache = make(map[string]any)
	l.orden = nil
}

// leer devuelve la respuesta guardada para key, si la hay.
func (l *Letras) leer(key string) (any, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	valor, ok := l.cache[key]
	return valor, ok
}

// guardar es guardarLetra: guarda valor para key y echa la más antigua si
// la caché está llena.
func (l *Letras) guardar(key string, valor any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.cache) >= TopeCache {
		delete(l.cache, l.orden[0])
		l.orden = l.orden[1:]
	}
	if _, ok := l.cache[key]; !ok {
		l.orden = append(l.orden, key)
	}
	l.cache[key] = valor
}
