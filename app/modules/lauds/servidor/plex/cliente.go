// Cliente HTTP contra Plex y plex.tv.
//
// Porta el «cliente Plex» de server.js: cabeceras de identificación, plazos,
// errores sin secretos y descodificación de JSON. Todo el servidor habla con
// Plex a través de este paquete para que el token y las URLs con query no se
// cuelen en un error ni en un registro.
package plex

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"time"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/version"
)

// Plazos y conexiones reutilizables del cliente. Están con nombre para que no
// queden números sueltos por el código.
const (
	// PlazoPorDefecto es el de plexFetch cuando no se indica otro.
	PlazoPorDefecto = 30 * time.Second
	// PlazoIdentidad es lo que se espera a cada conexión candidata.
	PlazoIdentidad = 4 * time.Second
	// ConexionesLibresPorServidor: conexiones inactivas que se guardan por
	// servidor para reutilizarlas (carátulas y audio piden mucho en paralelo).
	ConexionesLibresPorServidor = 32
	// PlazoLecturaJSON es lo que puede tardar en llegar el cuerpo de JSON una
	// vez llegadas las cabeceras: holgado para una biblioteca entera sin paginar.
	PlazoLecturaJSON = 10 * time.Minute
	// TopeJSON es el tamaño máximo en bytes de un cuerpo que lee JSON.
	TopeJSON = 256 << 20
	// maximoRedirecciones es el tope de la política por defecto de net/http,
	// que CheckRedirect sustituye.
	maximoRedirecciones = 10
)

// errOtroHost corta una redirección a otro host: el token va en la cabecera
// X-Plex-Token y net/http lo reenviaría.
var errOtroHost = errors.New("redirección a otro host cortada para no reenviarle el token")

// Cliente habla con un servidor Plex cualquiera y con plex.tv. El identificador
// de cliente y el transporte son del proceso; la base de plex.tv se separa para
// poder apuntar las pruebas a un servidor local.
type Cliente struct {
	IDCliente string       // X-Plex-Client-Identifier (config.json)
	HTTP      *http.Client // transporte
	PlexTV    string       // base de plex.tv, sin barra final
	// plazoIdentidad sustituye a PlazoIdentidad si no es 0 (pruebas).
	plazoIdentidad time.Duration
	// topeJSON sustituye a TopeJSON si no es 0 (pruebas).
	topeJSON int64
}

// Opciones ajusta una petición concreta. Los valores cero son los del
// JavaScript: GET, sin cuerpo, sin token y con el plazo por defecto.
type Opciones struct {
	Token  string        // va en la cabecera X-Plex-Token si no está vacío
	Metodo string        // "" = GET
	Plazo  time.Duration // 0 = PlazoPorDefecto
	// PlazoLectura limita la lectura del cuerpo desde que llegan las cabeceras;
	// 0 = sin plazo (el audio dura lo que dure). JSON pone PlazoLecturaJSON.
	PlazoLectura time.Duration
	Cuerpo       []byte            // nil = sin cuerpo
	Cabeceras    map[string]string // se aplican encima de las de cliente
}

// Nuevo crea un Cliente con PlexTV "https://plex.tv" y un http.Client cuyo
// Transport es un Clone de http.DefaultTransport con MaxIdleConnsPerHost =
// ConexionesLibresPorServidor.
func Nuevo(idCliente string) *Cliente {
	transporte := http.DefaultTransport.(*http.Transport).Clone()
	transporte.MaxIdleConnsPerHost = ConexionesLibresPorServidor
	return &Cliente{
		IDCliente: idCliente,
		HTTP:      &http.Client{Transport: transporte, CheckRedirect: comprobarRedireccion},
		PlexTV:    "https://plex.tv",
	}
}

// comprobarRedireccion deja seguir las redirecciones dentro del mismo host.
func comprobarRedireccion(peticion *http.Request, anteriores []*http.Request) error {
	if len(anteriores) >= maximoRedirecciones {
		return fmt.Errorf("más de %d redirecciones", maximoRedirecciones)
	}
	if peticion.URL.Host != anteriores[0].URL.Host {
		return errOtroHost
	}
	return nil
}

// Pedir equivale a plexFetch: base + ruta, sin mirar el estado.
func (c *Cliente) Pedir(ctx context.Context, base, ruta string, o Opciones) (*http.Response, error) {
	return c.pedir(ctx, base, ruta, o, "Plex")
}

// pedir hace la petición y traduce los fallos. servicio es «Plex» para un
// servidor de la casa y «plex.tv» para la nube, que es lo único que cambia en
// los mensajes devueltos.
func (c *Cliente) pedir(ctx context.Context, base, ruta string, o Opciones, servicio string) (*http.Response, error) {
	plazo := o.Plazo
	if plazo == 0 {
		plazo = PlazoPorDefecto
	}
	metodo := o.Metodo
	if metodo == "" {
		metodo = http.MethodGet
	}
	var cuerpo io.Reader
	if o.Cuerpo != nil {
		cuerpo = bytes.NewReader(o.Cuerpo)
	}

	// Plazo solo cubre hasta las cabeceras: se crea un contexto hijo que se
	// cancela cuando vence el temporizador, y se para en cuanto llega la
	// respuesta. Lo que venga después lo vigila PlazoLectura.
	ctxHijo, cancelar := context.WithCancel(ctx)
	peticion, err := http.NewRequestWithContext(ctxHijo, metodo, base+ruta, cuerpo)
	if err != nil {
		cancelar()
		return nil, c.falloConexion(base, ruta, servicio, err)
	}
	c.aplicarCabeceras(peticion.Header, o.Token, o.Cabeceras)

	cronometro := time.AfterFunc(plazo, cancelar)
	respuesta, err := c.HTTP.Do(peticion)
	if err != nil {
		// Quien pidió se fue: no es un fallo de Plex y no se registra nada.
		if ctx.Err() != nil {
			cronometro.Stop()
			cancelar()
			return nil, ctx.Err()
		}
		if !cronometro.Stop() {
			cancelar()
			log.Printf("[plex] %s%s no respondió en %v", origenDe(base), caminoSinQuery(ruta), plazo)
			return nil, fallo.Nuevo(504, servicio+" no respondió a tiempo")
		}
		cancelar()
		return nil, c.falloConexion(base, ruta, servicio, err)
	}
	if !cronometro.Stop() {
		// Venció justo al llegar las cabeceras: la respuesta ya no es fiable.
		respuesta.Body.Close()
		cancelar()
		log.Printf("[plex] %s%s no respondió en %v", origenDe(base), caminoSinQuery(ruta), plazo)
		return nil, fallo.Nuevo(504, servicio+" no respondió a tiempo")
	}
	vigilado := &cuerpoCancelable{ReadCloser: respuesta.Body, cancelar: cancelar}
	if o.PlazoLectura > 0 {
		vigilado.cronometro = time.AfterFunc(o.PlazoLectura, func() {
			log.Printf("[plex] %s%s no acabó de enviar el cuerpo en %v", origenDe(base), caminoSinQuery(ruta), o.PlazoLectura)
			cancelar()
		})
	}
	respuesta.Body = vigilado
	return respuesta, nil
}

// JSON equivale a plexJson: exige 2xx y descodifica el cuerpo en destino.
func (c *Cliente) JSON(ctx context.Context, base, ruta string, o Opciones, destino any) error {
	if o.PlazoLectura == 0 {
		o.PlazoLectura = PlazoLecturaJSON
	}
	respuesta, err := c.Pedir(ctx, base, ruta, o)
	if err != nil {
		return err
	}
	defer respuesta.Body.Close()

	camino := caminoSinQuery(ruta)
	if respuesta.StatusCode < 200 || respuesta.StatusCode > 299 {
		// Se descarta el cuerpo para poder reutilizar la conexión.
		io.Copy(io.Discard, respuesta.Body)
		return fallo.Nuevo(respuesta.StatusCode, fmt.Sprintf("Plex %d en %s", respuesta.StatusCode, camino))
	}
	tope := c.topeJSON
	if tope == 0 {
		tope = TopeJSON
	}
	datos, err := io.ReadAll(io.LimitReader(respuesta.Body, tope+1))
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return c.falloConexion(base, ruta, "Plex", err)
	}
	if int64(len(datos)) > tope {
		log.Printf("[plex] %s%s pasa del tope de %d bytes", origenDe(base), camino, tope)
		return fallo.Nuevo(502, "Respuesta de Plex demasiado grande")
	}
	if len(datos) == 0 {
		return nil
	}
	if err := json.Unmarshal(datos, destino); err != nil {
		log.Printf("[plex] respuesta inesperada de %s%s: %v", origenDe(base), camino, err)
		return fallo.Nuevo(502, "Respuesta de Plex no es JSON")
	}
	return nil
}

// aplicarCabeceras pone las cabeceras con las que el cliente se identifica ante
// Plex y encima las de la petición, como el spread del JavaScript.
func (c *Cliente) aplicarCabeceras(cabeceras http.Header, token string, extra map[string]string) {
	cabeceras.Set("X-Plex-Client-Identifier", c.IDCliente)
	cabeceras.Set("X-Plex-Product", version.Nombre)
	cabeceras.Set("X-Plex-Version", version.Numero)
	cabeceras.Set("X-Plex-Platform", "Web")
	cabeceras.Set("X-Plex-Device", dispositivoPlex())
	cabeceras.Set("X-Plex-Device-Name", version.Nombre)
	cabeceras.Set("Accept", "application/json")
	if token != "" {
		cabeceras.Set("X-Plex-Token", token)
	}
	for clave, valor := range extra {
		cabeceras.Set(clave, valor)
	}
}

// dispositivoPlex es el sistema donde corre lauds, para X-Plex-Device.
func dispositivoPlex() string {
	if runtime.GOOS == "windows" {
		return "Windows"
	}
	return "Linux"
}

// falloConexion traduce un error de red al 502 del contrato. Del *url.Error se
// toma solo su causa: el error entero lleva la URL con la query y el token.
func (c *Cliente) falloConexion(base, ruta, servicio string, err error) error {
	causa := err
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		causa = urlErr.Err
	}
	log.Printf("[plex] no se pudo conectar con %s%s: %v", origenDe(base), caminoSinQuery(ruta), causa)
	return fallo.Nuevo(502, "No se pudo conectar con "+servicio)
}

// origenDe deja base como esquema://host[:puerto], para los registros. Si no se
// entiende como URL, la devuelve entrecomillada y sin query ni credenciales.
func origenDe(base string) string {
	u, err := url.Parse(base)
	if err != nil || u.Scheme == "" {
		limpia := base
		if i := strings.IndexAny(limpia, "?#"); i >= 0 {
			limpia = limpia[:i]
		}
		if i := strings.LastIndexByte(limpia, '@'); i >= 0 {
			limpia = limpia[i+1:]
		}
		return strconv.Quote(limpia)
	}
	return u.Scheme + "://" + u.Host
}

// caminoSinQuery quita la query de la ruta: la query puede llevar el token.
func caminoSinQuery(ruta string) string {
	if i := strings.IndexByte(ruta, '?'); i >= 0 {
		return ruta[:i]
	}
	return ruta
}

// cuerpoCancelable cierra el cuerpo de la respuesta y cancela el contexto hijo,
// que es lo que corta la petición si quedaba algo por llegar.
type cuerpoCancelable struct {
	io.ReadCloser
	cancelar   context.CancelFunc
	cronometro *time.Timer // el de PlazoLectura; nil si no hay
}

// Close cierra el cuerpo y cancela la petición.
func (c *cuerpoCancelable) Close() error {
	if c.cronometro != nil {
		c.cronometro.Stop()
	}
	err := c.ReadCloser.Close()
	c.cancelar()
	return err
}
