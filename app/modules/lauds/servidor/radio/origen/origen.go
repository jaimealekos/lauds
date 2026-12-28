// Abre la URL de una emisora —siguiendo listas .pls/.m3u, redirecciones, ICY o
// HLS— y entrega tramas y títulos uno a uno; también prueba una URL.
//
// Se apoya en radio-listas (URLs), radio-tramas (detección y troceo), radio-icy
// (metadatos) y radio-hls (listas HLS). Es la puerta que usan radio-directo y
// radio-rutas para reproducir una emisora.
package origen

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"lauds/modules/lauds/servidor/podcasts/red"
	"lauds/modules/lauds/servidor/radio/hls"
	"lauds/modules/lauds/servidor/radio/icy"
	"lauds/modules/lauds/servidor/radio/listas"
	"lauds/modules/lauds/servidor/radio/tramas"
	"lauds/modules/lauds/servidor/version"
)

// Agente es el User-Agent con el que se pide todo a la emisora.
const Agente = version.Agente + " (radio)"

// ErrCodec: el flujo no es MP3 ni AAC.
var ErrCodec = errors.New("Formato no admitido")

// Parámetros de sondeo, lectura, listas y prueba.
const (
	tamSondeo      = 8 << 10   // bytes que se miran para decidir el codec
	tamLectura     = 16 << 10  // bytes por lectura en Siguiente
	maxLista       = 256 << 10 // tope de una lista .pls/.m3u/.m3u8
	maxProfundidad = 4         // listas encadenadas que se siguen
	plazoProbar    = 8 * time.Second
	audioProbar    = 3 * time.Second

	// plazoCodecDefecto es lo que se espera a ver una trama válida antes de
	// dar la emisora por inservible; es variable para poder acortarlo en las
	// pruebas.
	plazoCodecDefecto = 15 * time.Second

	// plazoListaDefecto acota el intento de las URLs de una lista .pls/.m3u;
	// es variable para poder acortarlo en las pruebas.
	plazoListaDefecto = 25 * time.Second

	// dialEmisora es el plazo de conexión a la emisora.
	dialEmisora = 10 * time.Second

	// topeTituloBytes es lo máximo que se conserva del título de una emisora.
	topeTituloBytes = 512

	// variableRedLocal, a "1", deja sintonizar emisoras en la red local, el bucle
	// local o Tailscale. Apagada por defecto: una lista o una redirección de una
	// emisora hostil no debe llegar a la red del servidor.
	variableRedLocal = "GB_RADIO_RED_LOCAL"
)

// permitirRedLocal es el valor de variableRedLocal al arrancar.
var permitirRedLocal = redLocalPermitida(os.Getenv)

// redLocalPermitida lee variableRedLocal del entorno.
func redLocalPermitida(getenv func(string) string) bool {
	return getenv(variableRedLocal) == "1"
}

// ConfigurarRedLocal fija si se pueden sintonizar emisoras en la red local, con
// el valor de GB_RADIO_RED_LOCAL o el de la configuración del módulo.
func ConfigurarRedLocal(permitir bool) {
	permitirRedLocal = permitir
}

// controlEmisora es el guardián del dial de las emisoras: mira la IP de cada
// conexión, también las de listas y redirecciones.
func controlEmisora(tipo, direccion string, conexion syscall.RawConn) error {
	if permitirRedLocal {
		return nil
	}
	return red.Control(tipo, direccion, conexion)
}

// errSinDatos: la emisora dejó de mandar bytes.
var errSinDatos = errors.New("La emisora dejó de mandar audio")

// errSinTramas: la emisora manda bytes que no son audio reconocible.
var errSinTramas = errors.New("La emisora no envía audio reconocible")

// plazoSinDatos es lo que se espera sin recibir un byte antes de rendirse. Es
// una variable para que las pruebas puedan acortarlo.
var plazoSinDatos = 20 * time.Second

// plazoCodec es el plazo sin tramas válidas antes de rendirse.
var plazoCodec = plazoCodecDefecto

// plazoLista es el plazo global para probar las URLs de un .pls/.m3u.
var plazoLista = plazoListaDefecto

// plazoApertura acota la fase de apertura de una lista: leerla y abrir el HLS
// inicial. Es una variable para que las pruebas puedan acortarlo.
var plazoApertura = 15 * time.Second

// clienteCompartido es el cliente HTTP de todas las emisoras: un único
// Transport de paquete reutiliza las conexiones en vez de abrir uno por
// apertura. Sin plazo global (el flujo es infinito).
var clienteCompartido = &http.Client{Transport: transporteEmisoras()}

// transporteEmisoras arma el Transport que admiten las emisoras, incluidas las
// de Shoutcast v1 que responden «ICY 200 OK» en vez de «HTTP/1.x». El ajuste se
// hace envolviendo la conexión (http) o la conexión TLS (https).
func transporteEmisoras() *http.Transport {
	dialer := &net.Dialer{Timeout: dialEmisora, Control: controlEmisora}
	dial := func(ctx context.Context, red, direccion string) (net.Conn, error) {
		conn, err := dialer.DialContext(ctx, red, direccion)
		if err != nil {
			return nil, err
		}
		return &conexionICY{Conn: conn}, nil
	}
	return &http.Transport{
		ResponseHeaderTimeout: dialEmisora,
		DialContext:           dial,
		DialTLSContext: func(ctx context.Context, red, direccion string) (net.Conn, error) {
			conn, err := dialer.DialContext(ctx, red, direccion)
			if err != nil {
				return nil, err
			}
			host, _, err := net.SplitHostPort(direccion)
			if err != nil {
				host = direccion
			}
			segura := tls.Client(conn, &tls.Config{ServerName: host})
			ctxTLS, cancelar := context.WithTimeout(ctx, dialEmisora)
			defer cancelar()
			if err := segura.HandshakeContext(ctxTLS); err != nil {
				return nil, err
			}
			return &conexionICY{Conn: segura}, nil
		},
		IdleConnTimeout:     90 * time.Second,
		TLSHandshakeTimeout: dialEmisora,
	}
}

// conexionICY reescribe, solo en los primeros bytes de la respuesta, la línea
// de estado «ICY » de Shoutcast v1 por «HTTP/1.0 » para que net/http la admita.
type conexionICY struct {
	net.Conn
	buf   []byte
	err   error
	hecho bool
}

// Read entrega los bytes de la respuesta reescribiendo la primera línea si hace
// falta. El resto de la conexión pasa tal cual.
func (c *conexionICY) Read(p []byte) (int, error) {
	if len(c.buf) > 0 {
		n := copy(p, c.buf)
		c.buf = c.buf[n:]
		return n, nil
	}
	if c.err != nil {
		return 0, c.err
	}
	if !c.hecho {
		c.primeraLinea()
		if len(c.buf) > 0 {
			n := copy(p, c.buf)
			c.buf = c.buf[n:]
			return n, nil
		}
		if c.err != nil {
			return 0, c.err
		}
	}
	return c.Conn.Read(p)
}

// primeraLinea junta al menos cuatro bytes, reescribe la línea de estado si es
// «ICY » y deja el resto a la espera de Read.
func (c *conexionICY) primeraLinea() {
	c.hecho = true
	for len(c.buf) < 4 {
		tmp := make([]byte, 4-len(c.buf))
		n, err := c.Conn.Read(tmp)
		if n > 0 {
			c.buf = append(c.buf, tmp[:n]...)
		}
		if err != nil {
			c.err = err
			return
		}
	}
	if bytes.HasPrefix(c.buf, []byte("ICY ")) {
		c.buf = append([]byte("HTTP/1.0 "), c.buf[4:]...)
	}
}

// Flujo es una emisora abierta. Cumple directo.Fuente.
type Flujo struct {
	Nombre string // icy-name, o ""
	Kbps   int    // icy-br, o 0
	HLS    bool

	cuerpo    io.Reader
	cerrar    func() error
	troceador *tramas.Troceador
	codec     tramas.Codec
	buffer    []byte

	cancelar  context.CancelFunc
	vigilante *time.Timer
	errFin    error

	// plazoVigilante es el plazo del vigilante de esta emisora: el normal o,
	// en HLS, el que marca su TARGETDURATION.
	plazoVigilante time.Duration

	// inicio y hayTrama sirven para exigir una trama válida en plazoCodec.
	inicio   time.Time
	hayTrama bool

	mu          sync.Mutex
	titulos     []string
	errSinDatos error
}

// Abrir conecta y deja el flujo listo para Siguiente. cliente nil = cliente
// propio.
func Abrir(ctx context.Context, cliente *http.Client, url string) (*Flujo, error) {
	return abrir(ctx, cliente, url, 0)
}

// abrir es Abrir con la profundidad de listas encadenadas ya contada.
func abrir(ctx context.Context, cliente *http.Client, direccion string, profundidad int) (*Flujo, error) {
	if profundidad > maxProfundidad {
		return nil, fmt.Errorf("Demasiadas listas encadenadas en %s", direccion)
	}
	if cliente == nil {
		cliente = clienteCompartido
	}

	ctxPeticion, cancelar := context.WithCancel(ctx)
	peticion, err := http.NewRequestWithContext(ctxPeticion, http.MethodGet, direccion, nil)
	if err != nil {
		cancelar()
		return nil, err
	}
	peticion.Header.Set("User-Agent", Agente)
	peticion.Header.Set("Icy-MetaData", "1")
	peticion.Header.Set("Accept", "*/*")

	respuesta, err := cliente.Do(peticion)
	if err != nil {
		cancelar()
		log.Printf("radio: no se pudo abrir %s: %v", direccion, err)
		if errors.Is(err, red.ErrLocal) {
			return nil, fmt.Errorf("La dirección %s apunta a la red local; para sintonizarla, arranca lauds con %s=1", direccion, variableRedLocal)
		}
		if strings.Contains(err.Error(), "ICY") {
			return nil, errors.New("La emisora responde con el protocolo ICY (Shoutcast v1), que lauds no pudo abrir; prueba otra URL de la misma emisora")
		}
		return nil, fmt.Errorf("No se pudo conectar con la emisora %s", direccion)
	}
	if respuesta.StatusCode >= 400 {
		respuesta.Body.Close()
		cancelar()
		return nil, fmt.Errorf("La emisora respondió %d en %s", respuesta.StatusCode, direccion)
	}

	tipo := tipoBase(respuesta.Header.Get("Content-Type"))
	if esLista(tipo, direccion) {
		return abrirLista(ctx, cancelar, cliente, direccion, respuesta, profundidad)
	}
	return abrirAudio(cancelar, respuesta, tipo)
}

// abrirLista resuelve una respuesta que es una lista: HLS o .pls/.m3u. La
// lectura de la lista está acotada por plazoApertura.
func abrirLista(ctx context.Context, cancelar context.CancelFunc, cliente *http.Client, direccion string, respuesta *http.Response, profundidad int) (*Flujo, error) {
	datos, err := leerLista(ctx, respuesta.Body)
	respuesta.Body.Close()
	cancelar()
	if err != nil {
		return nil, err
	}
	if len(datos) > maxLista {
		return nil, fmt.Errorf("La lista de %s pasa de %d KB", direccion, maxLista>>10)
	}
	if hls.EsHLS(datos) {
		// Las URL relativas de la lista se resuelven contra la respuesta final
		// (tras redirecciones), no contra la dirección pedida.
		return abrirHLS(ctx, cliente, respuesta.Request.URL.String())
	}

	urls := listas.URLs(datos)
	if len(urls) == 0 {
		return nil, fmt.Errorf("La dirección %s no es audio ni una lista de emisoras", direccion)
	}
	// El conjunto de intentos está acotado por un plazo global; cada emisora
	// que abra conserva el contexto original (el plazo no debe cortar el
	// directo una vez elegida).
	ctxLista, cancelarLista := context.WithTimeout(ctx, plazoLista)
	defer cancelarLista()
	var ultimo error
	for _, u := range urls {
		if ctxLista.Err() != nil {
			break
		}
		f, err := abrir(ctx, cliente, u, profundidad+1)
		if err == nil {
			return f, nil
		}
		ultimo = err
	}
	if ultimo == nil {
		return nil, fmt.Errorf("Ninguna dirección de la lista de %s suena", direccion)
	}
	return nil, ultimo
}

// leerLista lee una lista acotando el tiempo: si se agota plazoApertura,
// cierra el cuerpo para desbloquear la lectura.
func leerLista(ctx context.Context, cuerpo io.ReadCloser) ([]byte, error) {
	ctx, cancelar := context.WithTimeout(ctx, plazoApertura)
	defer cancelar()
	fin := make(chan struct{})
	defer close(fin)
	go func() {
		select {
		case <-ctx.Done():
			_ = cuerpo.Close()
		case <-fin:
		}
	}()
	return io.ReadAll(io.LimitReader(cuerpo, maxLista+1))
}

// abrirHLS deja el flujo servido por radio-hls. El lector usa el contexto
// durante toda su vida, así que la apertura se acota con un temporizador que
// solo cancela si hls.Abrir tarda más de plazoApertura.
func abrirHLS(ctx context.Context, cliente *http.Client, direccion string) (*Flujo, error) {
	ctx, cancelar := context.WithCancel(ctx)
	f := &Flujo{buffer: make([]byte, tamLectura)}
	agotado := time.AfterFunc(plazoApertura, cancelar)
	lector, codec, err := hls.Abrir(ctx, cliente, direccion, f.encolarTitulo)
	agotado.Stop()
	if err != nil {
		cancelar()
		return nil, err
	}
	f.cuerpo = lector
	f.cerrar = lector.Close
	f.cancelar = cancelar
	f.codec = codec
	f.troceador = tramas.NuevoTroceador(codec)
	f.HLS = true
	f.inicio = time.Now()
	// En HLS los trozos se publican cada TARGETDURATION: el vigilante debe dar
	// margen a tres de ellos, aunque pase de los 20 s de un flujo directo.
	f.plazoVigilante = plazoSinDatos
	if tres := 3 * lector.Objetivo(); tres > f.plazoVigilante {
		f.plazoVigilante = tres
	}
	f.vigilante = time.AfterFunc(f.plazoVigilante, f.agotar)
	return f, nil
}

// abrirAudio decide el codec de un flujo directo y lo deja listo.
func abrirAudio(cancelar context.CancelFunc, respuesta *http.Response, tipo string) (*Flujo, error) {
	crudo := bufio.NewReaderSize(respuesta.Body, tamSondeo)
	f := &Flujo{
		Nombre:         respuesta.Header.Get("icy-name"),
		Kbps:           entero(respuesta.Header.Get("icy-br")),
		cuerpo:         crudo,
		cerrar:         respuesta.Body.Close,
		cancelar:       cancelar,
		buffer:         make([]byte, tamLectura),
		plazoVigilante: plazoSinDatos,
	}
	f.vigilante = time.AfterFunc(f.plazoVigilante, f.agotar)

	primeros, err := crudo.Peek(tamSondeo)
	if err != nil && err != io.EOF && err != bufio.ErrBufferFull {
		fallo := f.errorVigilante()
		f.Cerrar()
		if fallo != nil {
			return nil, fallo
		}
		log.Printf("radio: no se pudo leer %s: %v", respuesta.Request.URL, err)
		return nil, fmt.Errorf("No se pudo leer el audio de %s", respuesta.Request.URL)
	}
	codec, ok := tramas.DetectarCodec(tipo, primeros)
	if !ok {
		f.Cerrar()
		formato := tipo
		if formato == "" {
			formato = "un formato desconocido"
		}
		return nil, fmt.Errorf("%w: la emisora emite en %s; lauds solo convierte MP3 y AAC", ErrCodec, formato)
	}
	f.codec = codec
	f.troceador = tramas.NuevoTroceador(codec)

	if metaint := entero(respuesta.Header.Get("icy-metaint")); metaint > 0 {
		f.cuerpo = icy.NuevoLector(crudo, metaint, f.encolarTitulo)
	}
	f.inicio = time.Now()
	f.reiniciarVigilante()
	return f, nil
}

// Siguiente devuelve el siguiente título o trama; io.EOF al agotarse el cuerpo.
func (f *Flujo) Siguiente() (tramas.Elemento, error) {
	for {
		if el, ok := f.desencolarTitulo(); ok {
			return el, nil
		}
		if el, ok := f.troceador.Siguiente(); ok {
			if el.Trama != nil {
				f.hayTrama = true
			}
			return el, nil
		}
		if f.errFin != nil {
			if err := f.errorVigilante(); err != nil {
				return tramas.Elemento{}, err
			}
			if errors.Is(f.errFin, io.EOF) {
				return tramas.Elemento{}, io.EOF
			}
			return tramas.Elemento{}, f.errFin
		}
		if !f.hayTrama && !f.inicio.IsZero() && time.Since(f.inicio) > plazoCodec {
			return tramas.Elemento{}, errSinTramas
		}

		n, err := f.cuerpo.Read(f.buffer)
		if n > 0 {
			f.reiniciarVigilante()
			f.troceador.Escribir(f.buffer[:n])
		}
		if err != nil {
			if e := f.errorVigilante(); e != nil {
				return tramas.Elemento{}, e
			}
			f.errFin = err
		}
	}
}

// Codec es el codec ya detectado del flujo.
func (f *Flujo) Codec() tramas.Codec {
	return f.codec
}

// Cerrar cancela el contexto y cierra el cuerpo; se puede llamar dos veces.
func (f *Flujo) Cerrar() {
	if f.vigilante != nil {
		f.vigilante.Stop()
	}
	if f.cancelar != nil {
		f.cancelar()
	}
	if f.cerrar != nil {
		_ = f.cerrar()
		f.cerrar = nil
	}
}

// encolarTitulo guarda un título para que Siguiente lo entregue.
func (f *Flujo) encolarTitulo(titulo string) {
	if titulo == "" {
		return
	}
	titulo = recortarTitulo(titulo)
	f.mu.Lock()
	f.titulos = append(f.titulos, titulo)
	f.mu.Unlock()
}

// recortarTitulo deja el título en topeTituloBytes sin partir un carácter.
func recortarTitulo(titulo string) string {
	if len(titulo) <= topeTituloBytes {
		return titulo
	}
	corte := topeTituloBytes
	for corte > 0 && !utf8.RuneStart(titulo[corte]) {
		corte--
	}
	return titulo[:corte]
}

// desencolarTitulo saca el título más antiguo, si lo hay.
func (f *Flujo) desencolarTitulo() (tramas.Elemento, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.titulos) == 0 {
		return tramas.Elemento{}, false
	}
	titulo := f.titulos[0]
	f.titulos = f.titulos[1:]
	return tramas.Elemento{Titulo: titulo}, true
}

// agotar es lo que hace el vigilante al no recibir bytes: apunta el motivo y
// cancela la petición para desbloquear la lectura.
func (f *Flujo) agotar() {
	f.mu.Lock()
	f.errSinDatos = errSinDatos
	f.mu.Unlock()
	if f.cancelar != nil {
		f.cancelar()
	}
}

// errorVigilante devuelve el error del vigilante, si saltó.
func (f *Flujo) errorVigilante() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.errSinDatos
}

// reiniciarVigilante vuelve a armar el plazo tras recibir bytes.
func (f *Flujo) reiniciarVigilante() {
	if f.vigilante != nil {
		plazo := f.plazoVigilante
		if plazo <= 0 {
			plazo = plazoSinDatos
		}
		f.vigilante.Reset(plazo)
	}
}

// Sonda es el resultado de probar una URL.
type Sonda struct {
	Codec   string `json:"codec"`
	Bitrate int    `json:"bitrate"`
	HLS     bool   `json:"hls"`
	Titulo  string `json:"titulo"`
	Nombre  string `json:"nombre"`
}

// Probar abre la URL, lee hasta 3 s de audio (o 8 s de reloj, lo que antes
// llegue; o hasta ver un título si ya hay 3 s) y cierra.
func Probar(ctx context.Context, cliente *http.Client, direccion string) (Sonda, error) {
	ctx, cancelar := context.WithTimeout(ctx, plazoProbar)
	defer cancelar()

	f, err := Abrir(ctx, cliente, direccion)
	if err != nil {
		if ctx.Err() != nil {
			return Sonda{}, errors.New("La emisora no mandó audio en 8 segundos")
		}
		return Sonda{}, err
	}
	defer f.Cerrar()

	sonda := Sonda{
		Codec:   string(f.Codec()),
		Bitrate: f.Kbps,
		HLS:     f.HLS,
		Nombre:  f.Nombre,
	}
	var duracion time.Duration
	suma, tramasLeidas := 0, 0
	for {
		if duracion >= audioProbar || ctx.Err() != nil {
			break
		}
		el, err := f.Siguiente()
		if el.Titulo != "" {
			sonda.Titulo = el.Titulo
		}
		if el.Trama != nil {
			duracion += el.Trama.Duracion
			if k := f.troceador.Kbps(); k > 0 {
				suma += k
				tramasLeidas++
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) || tramasLeidas > 0 {
				break
			}
			if ctx.Err() != nil {
				return Sonda{}, errors.New("La emisora no mandó audio en 8 segundos")
			}
			return Sonda{}, err
		}
	}
	if tramasLeidas == 0 {
		return Sonda{}, errors.New("La emisora no mandó audio en 8 segundos")
	}
	if sonda.Bitrate == 0 {
		sonda.Bitrate = suma / tramasLeidas
	}
	return sonda, nil
}

// tipoBase deja el Content-Type sin parámetros y en minúsculas.
func tipoBase(c string) string {
	if i := strings.IndexByte(c, ';'); i >= 0 {
		c = c[:i]
	}
	return strings.ToLower(strings.TrimSpace(c))
}

// esLista dice si el tipo o la ruta apuntan a una lista de emisoras.
func esLista(tipo, direccion string) bool {
	switch tipo {
	case "audio/x-scpls", "audio/scpls", "audio/x-mpegurl", "audio/mpegurl",
		"application/vnd.apple.mpegurl", "application/x-mpegurl",
		"application/pls+xml", "text/plain", "text/html":
		return true
	}
	ruta := strings.ToLower(direccion)
	if i := strings.IndexAny(ruta, "?#"); i >= 0 {
		ruta = ruta[:i]
	}
	return strings.HasSuffix(ruta, ".pls") ||
		strings.HasSuffix(ruta, ".m3u") ||
		strings.HasSuffix(ruta, ".m3u8")
}

// entero convierte una cabecera numérica; 0 si no es un número.
func entero(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0
	}
	return n
}
