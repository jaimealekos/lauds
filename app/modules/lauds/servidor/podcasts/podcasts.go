// La API HTTP /api/podcasts: suscripciones, episodios, estado, cola, descargas,
// tiempo, el actualizador de feeds y el proxy de audio.
//
// Aquí vive lo común: el tipo Rutas, la comprobación de sesión y módulo, los
// helpers de JSON y de ids y la lectura de feeds. Cada familia de rutas tiene su
// fichero. Se monta en servidor.go como la radio.
package podcasts

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"lauds/modules/lauds/servidor/ajustes"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/podcasts/almacen"
	"lauds/modules/lauds/servidor/podcasts/capitulos"
	"lauds/modules/lauds/servidor/podcasts/catalogo"
	"lauds/modules/lauds/servidor/podcasts/descargas"
	"lauds/modules/lauds/servidor/podcasts/feed"
	"lauds/modules/lauds/servidor/podcasts/red"
	"lauds/modules/lauds/servidor/podcasts/transcripciones"
	"lauds/modules/lauds/servidor/sesiones"
	"lauds/modules/lauds/servidor/version"
	"lauds/modules/lauds/servidor/web"
)

const (
	// prefijo es el prefijo de todas las rutas del módulo.
	prefijo = "/api/podcasts"
	// carpeta es la carpeta del módulo dentro de DATA_DIR.
	carpeta = "podcasts"
	// largoID es el largo de los ids de podcast y de episodio (16 hex).
	largoID = 16
	// topeCacheEpisodios es el máximo de episodios que guarda en memoria cada
	// caché de capítulos y de transcripciones.
	topeCacheEpisodios = 128
	// topeJSON es el máximo de los cuerpos JSON de la API.
	topeJSON = 64 << 10
	// plazoHTTP es el tope de las peticiones de feed, portada, capítulos y
	// transcripción.
	plazoHTTP = 20 * time.Second
	// plazoFeed es el tope de la lectura de un feed (el contrato pide 20 s).
	plazoFeed = 20 * time.Second
	// plazoPortada es el tope de la descarga de una portada.
	plazoPortada = 20 * time.Second
	// plazoCapitulos es el tope de la descarga del JSON de capítulos.
	plazoCapitulos = 20 * time.Second
	// plazoTranscripcion es el tope de la descarga de una transcripción.
	plazoTranscripcion = 20 * time.Second
	// topeAudioRange es lo máximo que se pide por Range para leer la etiqueta
	// ID3 de un audio remoto (el tope del propio paquete capitulos).
	topeAudioRange = 4 << 20
	// topePortadaBytes es lo máximo que se acepta de una portada.
	topePortadaBytes = 8 << 20
	// redireccionesMaximas es el tope de redirecciones del proxy de audio.
	redireccionesMaximas = 10
	// segundosCachePortada es el max-age con el que se sirve una portada ya
	// cacheada.
	segundosCachePortada = 86400
	// segundosAvisosPorDefecto es el `desde` de los avisos si no lo ponen.
	segundosAvisosPorDefecto = 3600
	// maxSeguir es el máximo de elementos que devuelve /seguir.
	maxSeguir = 12
	// agentePorDefecto es el User-Agent de las peticiones de red del módulo.
	agentePorDefecto = version.Agente + " (podcasts)"
	// mensajeApagado es el 404 de todas las rutas con el módulo apagado.
	mensajeApagado = "El módulo Podcasts está apagado: actívalo en Ajustes › Sonido › Módulos"
	// mensajeSinEpisodio es el 404 de un episodio inexistente.
	mensajeSinEpisodio = "Ese episodio ya no está en tus podcasts"
	// mensajeSinPodcast es el 404 de un podcast inexistente.
	mensajeSinPodcast = "Ese podcast ya no está en tus suscripciones"
	// mensajeSinPortada es el 404 de un podcast sin portada.
	mensajeSinPortada = "Ese podcast no tiene portada"
	// mensajeSinTranscripcion es el 404 de un episodio sin transcripción.
	mensajeSinTranscripcion = "Ese episodio no tiene transcripción"
	// mensajeSinCapitulos es el 404 de un episodio sin capítulos.
	mensajeSinCapitulos = "Ese episodio no tiene capítulos"
)

// errSinCambios es el resultado del refresco cuando el feed responde 304.
var errSinCambios = errors.New("el feed no ha cambiado")

// Dependencias es lo que la API necesita de fuera.
type Dependencias struct {
	Sesiones     *sesiones.Almacen
	Ajustes      func() ajustes.Ajustes
	CarpetaDatos string
}

// Rutas atiende la API de podcasts. Todo es privado: se usa por Nuevo,
// Registrar y Arrancar.
type Rutas struct {
	sesiones *sesiones.Almacen
	ajustes  func() ajustes.Ajustes
	carpeta  string

	almacen   *almacen.Almacen
	descargas *descargas.Descargador
	busqueda  *catalogo.Cliente

	// cliente es el de feed, portada, capítulos y transcripción.
	cliente *http.Client
	// clienteAudio es el del proxy de audio: sigue hasta redireccionesMaximas.
	clienteAudio *http.Client
	// ahora es el reloj; inyectable para las pruebas.
	ahora func() time.Time

	// capitulosCache y transcripcionCache guardan el resultado ya convertido
	// por episodio.
	capitulosMu        sync.Mutex
	capitulosCache     map[string][]capitulos.Capitulo
	transcripcionMu    sync.Mutex
	transcripcionCache map[string][]transcripciones.Segmento
}

// Nuevo prepara el almacén, el descargador y los clientes HTTP. No arranca
// gorrutinas ni habla con nadie por la red.
func Nuevo(d Dependencias) (*Rutas, error) {
	base := filepath.Join(d.CarpetaDatos, carpeta)
	almacenPodcasts, avisos, err := almacen.Cargar(base)
	if err != nil {
		return nil, err
	}
	for _, aviso := range avisos {
		log.Printf("[podcasts] %s", aviso)
	}

	r := &Rutas{
		sesiones:           d.Sesiones,
		ajustes:            d.Ajustes,
		carpeta:            base,
		almacen:            almacenPodcasts,
		busqueda:           &catalogo.Cliente{},
		cliente:            red.Cliente(),
		clienteAudio:       clienteProxy(),
		ahora:              time.Now,
		capitulosCache:     map[string][]capitulos.Capitulo{},
		transcripcionCache: map[string][]transcripciones.Segmento{},
	}
	r.descargas = descargas.Nuevo(almacenPodcasts, descargas.Opciones{
		Carpeta: func() string {
			if d.Ajustes == nil {
				return ""
			}
			return d.Ajustes().PodcastsCarpetaDescargas
		},
		Ahora: r.ahora,
	})
	return r, nil
}

// clienteProxy arma el http.Client del proxy de audio, que sigue redirecciones
// hasta redireccionesMaximas con el guardián SSRF en cada conexión.
func clienteProxy() *http.Client {
	cliente := red.Cliente()
	cliente.CheckRedirect = func(_ *http.Request, via []*http.Request) error {
		if len(via) >= redireccionesMaximas {
			return fmt.Errorf("demasiadas redirecciones")
		}
		return nil
	}
	return cliente
}

// Registrar añade todas las rutas. Las concretas van antes que las que llevan
// parámetro para que el enrutador no se las coma (`/api/podcasts/estado` antes
// que `/api/podcasts/:id`).
func (r *Rutas) Registrar(e *web.Enrutador) {
	e.Registrar(http.MethodGet, prefijo, r.lista)
	e.Registrar(http.MethodPost, prefijo, r.suscribir)
	e.Registrar(http.MethodGet, prefijo+"/buscar", r.buscar)
	e.Registrar(http.MethodGet, prefijo+"/novedades", r.novedades)
	e.Registrar(http.MethodGet, prefijo+"/seguir", r.seguir)
	e.Registrar(http.MethodGet, prefijo+"/empezados", r.empezados)
	e.Registrar(http.MethodGet, prefijo+"/cola", r.colaVer)
	e.Registrar(http.MethodPut, prefijo+"/cola", r.colaGuardar)
	e.Registrar(http.MethodPut, prefijo+"/estado", r.estadoPoner)
	e.Registrar(http.MethodGet, prefijo+"/descargas", r.descargasLista)
	e.Registrar(http.MethodPost, prefijo+"/descargas", r.descargasAnadir)
	e.Registrar(http.MethodDelete, prefijo+"/descargas/:eid", r.descargasBorrar)
	e.Registrar(http.MethodGet, prefijo+"/tiempo", r.tiempoVer)
	e.Registrar(http.MethodPost, prefijo+"/tiempo", r.tiempoSumar)
	e.Registrar(http.MethodGet, prefijo+"/avisos", r.avisos)
	e.Registrar(http.MethodPut, prefijo+"/:id", r.cambiarAjustes)
	e.Registrar(http.MethodDelete, prefijo+"/:id", r.desuscribir)
	e.Registrar(http.MethodPost, prefijo+"/:id/refrescar", r.refrescar)
	e.Registrar(http.MethodGet, prefijo+"/:id/episodios", r.episodios)
	e.Registrar(http.MethodGet, prefijo+"/:id/portada", r.portada)
	e.Registrar(http.MethodGet, prefijo+"/episodio/:eid", r.verEpisodio)
	e.Registrar(http.MethodGet, prefijo+"/episodio/:eid/audio", r.audio)
	e.Registrar(http.MethodGet, prefijo+"/episodio/:eid/capitulos", r.capitulosRuta)
	e.Registrar(http.MethodGet, prefijo+"/episodio/:eid/transcripcion", r.transcripcionRuta)
}

// comprobar exige sesión de Plex y, salvo en GET /tiempo, el módulo encendido,
// en ese orden. Con el módulo apagado responde 404 (no 409 como la radio).
func (r *Rutas) comprobar(req *http.Request, exigirModulo bool) error {
	if _, err := r.sesiones.Servidor(req); err != nil {
		return err
	}
	if exigirModulo && !r.ajustes().PodcastsActivo {
		return fallo.Nuevo(http.StatusNotFound, mensajeApagado)
	}
	return nil
}

// leerJSON lee un cuerpo JSON con el tope propio de la API. Un cuerpo vacío no
// es fallo; uno inválido da 400.
func leerJSON(req *http.Request, destino any) error {
	datos, err := web.LeerCuerpo(req, topeJSON)
	if err != nil {
		return err
	}
	if len(datos) == 0 {
		return nil
	}
	if err := json.Unmarshal(datos, destino); err != nil {
		return fallo.Nuevo(http.StatusBadRequest, "JSON inválido")
	}
	return nil
}

// leerFeed descarga y analiza un feed. `etag` y `modificado` permiten el
// refresco condicional: con 304 devuelve errSinCambios. Devuelve el ETag y el
// Last-Modified nuevos.
func (r *Rutas) leerFeed(ctx context.Context, url, etag, modificado string) (feed.Canal, string, string, error) {
	contexto, cancelar := context.WithTimeout(ctx, plazoFeed)
	defer cancelar()

	peticion, err := http.NewRequestWithContext(contexto, http.MethodGet, url, nil)
	if err != nil {
		return feed.Canal{}, etag, modificado, fmt.Errorf("La dirección del feed no es válida")
	}
	peticion.Header.Set("User-Agent", agentePorDefecto)
	if etag != "" {
		peticion.Header.Set("If-None-Match", etag)
	}
	if modificado != "" {
		peticion.Header.Set("If-Modified-Since", modificado)
	}

	respuesta, err := r.cliente.Do(peticion)
	if err != nil {
		if errors.Is(err, red.ErrLocal) {
			return feed.Canal{}, etag, modificado, red.ErrLocal
		}
		return feed.Canal{}, etag, modificado, fmt.Errorf("No se pudo leer el feed; revisa la conexión del NAS a internet")
	}
	defer respuesta.Body.Close()

	if respuesta.StatusCode == http.StatusNotModified {
		return feed.Canal{}, etag, modificado, errSinCambios
	}
	if respuesta.StatusCode < 200 || respuesta.StatusCode > 299 {
		return feed.Canal{}, etag, modificado, fmt.Errorf("El feed respondió %d", respuesta.StatusCode)
	}

	final := url
	if respuesta.Request != nil && respuesta.Request.URL != nil {
		final = respuesta.Request.URL.String()
	}
	canal, err := feed.Leer(respuesta.Body, final)
	if err != nil {
		return feed.Canal{}, etag, modificado, err
	}
	return canal, respuesta.Header.Get("ETag"), respuesta.Header.Get("Last-Modified"), nil
}

// mensajeRed traduce un fallo de red a una frase clara para quien usa lauds.
func mensajeRed(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, red.ErrLocal) {
		return red.ErrLocal.Error()
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "no respondió a tiempo"
	}
	var dns *net.DNSError
	if errors.As(err, &dns) {
		return "no se encuentra el servidor"
	}
	var tlsErr *tls.RecordHeaderError
	if errors.As(err, &tlsErr) {
		return "el servidor falló al negociar TLS"
	}
	var cert *x509.UnknownAuthorityError
	if errors.As(err, &cert) {
		return "el certificado no es de fiar"
	}
	var op *net.OpError
	if errors.As(err, &op) {
		if errors.Is(op.Err, syscall.ECONNREFUSED) {
			return "el servidor rechazó la conexión"
		}
		if op.Timeout() {
			return "no respondió a tiempo"
		}
	}
	return err.Error()
}

// idValido indica si el id tiene el largo y los caracteres admitidos: 16 cifras
// hex minúsculas.
func idValido(id string) bool {
	if len(id) != largoID {
		return false
	}
	for i := 0; i < len(id); i++ {
		if !esCifraHex(id[i]) {
			return false
		}
	}
	return true
}

// esCifraHex dice si el byte es una cifra hexadecimal minúscula.
func esCifraHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f'
}
