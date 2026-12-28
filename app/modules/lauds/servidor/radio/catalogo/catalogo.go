// Cliente HTTP del catálogo libre Radio Browser (api.radio-browser.info).
//
// Buscar emisoras, pedirlas por uuid o por URL, listar países y anotar un clic.
// Todo el servidor habla con el catálogo a través de este paquete. Nunca
// devuelve una emisora sin rellenar: los campos de la API se traducen a los
// nuestros y se decide si lauds la puede convertir.
package catalogo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand"
	"net"
	"net/http"
	neturl "net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/version"
)

// Plazos, límites y cachés del cliente. Están con nombre para que no queden
// números sueltos por el código.
const (
	// plazoPorDefecto es el Timeout del http.Client cuando no se da uno.
	plazoPorDefecto = 10 * time.Second
	// agentePorDefecto es el User-Agent cuando no se indica otro.
	agentePorDefecto = version.Agente + " (radio)"
	// limitePorDefecto es el «limit» de Buscar cuando la consulta no trae uno.
	limitePorDefecto = 50
	// limiteMaximo es el tope de resultados que se piden al catálogo.
	limiteMaximo = 100
	// tamanoMaximo es lo máximo que se acepta del cuerpo de una respuesta.
	tamanoMaximo = 4 << 20
	// intentosMaximos es cuántos servidores se prueban por llamada.
	intentosMaximos = 3
	// duracionServidores es lo que se guarda la lista de servidores.
	duracionServidores = time.Hour
	// duracionPaises es lo que se guarda la lista de países.
	duracionPaises = 24 * time.Hour
	// plazoOperacion es el plazo global de una operación, aunque se prueben
	// varios servidores.
	plazoOperacion = 15 * time.Second
	// cuarentenaServidor es lo que se aparta un servidor que acaba de fallar.
	cuarentenaServidor = 5 * time.Minute
	// plazoDNS es lo que puede tardar la consulta SRV de descubrimiento.
	plazoDNS = 3 * time.Second
)

// plantillaError502 es el texto con el que se resume que ningún servidor
// respondió. El hueco lleva un resumen en castellano; el detalle técnico de
// cada intento queda en el registro.
const plantillaError502 = "No se pudo conectar con Radio Browser (%s); revisa la conexión del NAS a internet"

// mensajeTapado es el resumen que se enseña cuando el fallo es de red y no
// tenemos un texto propio ya redactado.
const mensajeTapado = "Radio Browser no responde; prueba en un momento"

// mensajeTamanoExcedido es el 502 cuando la respuesta pasa del tope.
const mensajeTamanoExcedido = "La respuesta de Radio Browser pasa de 4 MB"

// Emisora es una emisora del catálogo, ya en nuestros nombres.
type Emisora struct {
	UUID       string   `json:"uuid"`
	Nombre     string   `json:"nombre"`
	URL        string   `json:"url"` // url_resolved; si vacío, url
	Favicon    string   `json:"favicon"`
	Web        string   `json:"web"`   // homepage
	Pais       string   `json:"pais"`  // countrycode (ISO 3166-1 alfa-2)
	Codec      string   `json:"codec"` // tal cual viene (MP3, AAC, AAC+, UNKNOWN…)
	Bitrate    int      `json:"bitrate"`
	HLS        bool     `json:"hls"`       // hls == 1
	Etiquetas  []string `json:"etiquetas"` // tags separados por coma, recortados, sin vacíos
	Votos      int      `json:"votos"`
	Compatible bool     `json:"compatible"` // lauds la puede convertir (ver Reglas)
}

// Pais es un país del catálogo con cuántas emisoras tiene.
type Pais struct {
	Codigo   string `json:"codigo"`
	Nombre   string `json:"nombre"`
	Emisoras int    `json:"emisoras"`
}

// Consulta es lo que se pide a Buscar. Los campos vacíos no se envían.
type Consulta struct {
	Nombre, Pais, Etiqueta string
	Limite                 int // 0 = 50; tope 100
}

// ErrNoEncontrada es el fallo que devuelve PorUUID cuando el catálogo ya no
// conoce la emisora.
var ErrNoEncontrada = fallo.Nuevo(404, "Esa emisora ya no está en Radio Browser")

// patronUUID admite solo lo que puede formar parte de un uuid.
var patronUUID = regexp.MustCompile(`^[0-9a-fA-F-]+$`)

// clientePorDefecto se usa cuando el Cliente no trae uno.
var clientePorDefecto = &http.Client{Timeout: plazoPorDefecto}

// Cliente habla con el catálogo. Los campos exportados son la configuración; el
// resto son las cachés, protegidas por el cerrojo para poder usarlo desde varias
// gorrutinas.
type Cliente struct {
	HTTP       *http.Client    // nil = cliente con Timeout 10 s
	Servidores func() []string // nil = descubrimiento real (ver Reglas); devuelve URLs base "https://host"
	Agente     string          // "" = agentePorDefecto

	mu                sync.Mutex
	cacheServidores   []string
	cacheServidoresEn time.Time
	cachePaises       []Pais
	cachePaisesEn     time.Time
	caidos            map[string]time.Time

	// muDescubrir serializa el descubrimiento DNS: si llegan peticiones
	// concurrentes, solo la primera consulta a internet y las demás esperan su
	// resultado.
	muDescubrir sync.Mutex
}

// estacion es una emisora tal cual la manda la API, para descodificarla.
type estacion struct {
	UUID        string `json:"stationuuid"`
	Nombre      string `json:"name"`
	URL         string `json:"url"`
	URLResuelta string `json:"url_resolved"`
	Homepage    string `json:"homepage"`
	Favicon     string `json:"favicon"`
	Tags        string `json:"tags"`
	Pais        string `json:"countrycode"`
	Codec       string `json:"codec"`
	Bitrate     int    `json:"bitrate"`
	HLS         int    `json:"hls"`
	Votos       int    `json:"votes"`
}

// aEmisora traduce una estación al modelo de la casa.
func (e estacion) aEmisora() Emisora {
	direccion := e.URLResuelta
	if direccion == "" {
		direccion = e.URL
	}
	emisora := Emisora{
		UUID:      e.UUID,
		Nombre:    e.Nombre,
		URL:       direccion,
		Favicon:   e.Favicon,
		Web:       e.Homepage,
		Pais:      e.Pais,
		Codec:     e.Codec,
		Bitrate:   e.Bitrate,
		HLS:       e.HLS == 1,
		Etiquetas: separarEtiquetas(e.Tags),
		Votos:     e.Votos,
	}
	emisora.Compatible = esCompatible(emisora)
	return emisora
}

// esCompatible dice si lauds puede convertir el codec de la emisora: HLS
// siempre, y los codecs que sabe tratar o desconoce.
func esCompatible(e Emisora) bool {
	if e.HLS {
		return true
	}
	switch strings.ToUpper(strings.TrimSpace(e.Codec)) {
	case "MP3", "AAC", "AAC+", "UNKNOWN":
		return true
	default:
		return false
	}
}

// separarEtiquetas parte los tags por coma, recorta cada uno y descarta vacíos.
func separarEtiquetas(tags string) []string {
	salida := []string{}
	for _, etiqueta := range strings.Split(tags, ",") {
		if etiqueta = strings.TrimSpace(etiqueta); etiqueta != "" {
			salida = append(salida, etiqueta)
		}
	}
	return salida
}

// clienteHTTP devuelve el transporte a usar.
func (c *Cliente) clienteHTTP() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return clientePorDefecto
}

// agente es el User-Agent con el que se identifica el cliente.
func (c *Cliente) agente() string {
	if c.Agente != "" {
		return c.Agente
	}
	return agentePorDefecto
}

// Buscar pide al catálogo las emisoras que casan con la consulta.
func (c *Cliente) Buscar(ctx context.Context, q Consulta) ([]Emisora, error) {
	nombre := strings.TrimSpace(q.Nombre)
	pais := strings.TrimSpace(q.Pais)
	etiqueta := strings.TrimSpace(q.Etiqueta)
	if nombre == "" && pais == "" && etiqueta == "" {
		return nil, fallo.Nuevo(400, "Escribe un nombre, un país o un género para buscar")
	}

	limite := q.Limite
	if limite <= 0 {
		limite = limitePorDefecto
	}
	if limite > limiteMaximo {
		limite = limiteMaximo
	}

	valores := neturl.Values{}
	if nombre != "" {
		valores.Set("name", nombre)
	}
	if pais != "" {
		valores.Set("countrycode", pais)
	}
	if etiqueta != "" {
		valores.Set("tag", etiqueta)
	}
	valores.Set("limit", strconv.Itoa(limite))
	valores.Set("hidebroken", "true")
	valores.Set("order", "clickcount")
	valores.Set("reverse", "true")

	var estaciones []estacion
	if err := c.pedirJSON(ctx, "/json/stations/search?"+valores.Encode(), &estaciones); err != nil {
		return nil, err
	}
	emisoras := make([]Emisora, 0, len(estaciones))
	for _, e := range estaciones {
		emisoras = append(emisoras, e.aEmisora())
	}
	return emisoras, nil
}

// PorUUID pide una emisora por su uuid. Un uuid con caracteres fuera de
// [0-9a-fA-F-] se rechaza sin llamar al catálogo.
func (c *Cliente) PorUUID(ctx context.Context, uuid string) (Emisora, error) {
	if !patronUUID.MatchString(uuid) {
		return Emisora{}, fallo.Nuevo(400, "El uuid de la emisora no es válido")
	}
	var estaciones []estacion
	if err := c.pedirJSON(ctx, "/json/stations/byuuid/"+uuid, &estaciones); err != nil {
		return Emisora{}, err
	}
	if len(estaciones) == 0 {
		return Emisora{}, ErrNoEncontrada
	}
	return estaciones[0].aEmisora(), nil
}

// PorURL busca una emisora por su URL exacta. El bool dice si estaba.
func (c *Cliente) PorURL(ctx context.Context, url string) (Emisora, bool, error) {
	ruta := "/json/stations/byurl?url=" + neturl.QueryEscape(url)
	var estaciones []estacion
	if err := c.pedirJSON(ctx, ruta, &estaciones); err != nil {
		return Emisora{}, false, err
	}
	if len(estaciones) == 0 {
		return Emisora{}, false, nil
	}
	return estaciones[0].aEmisora(), true, nil
}

// Paises devuelve los países del catálogo, sin códigos vacíos, ordenados por
// nombre. El resultado se guarda 24 h.
func (c *Cliente) Paises(ctx context.Context) ([]Pais, error) {
	c.mu.Lock()
	if c.cachePaises != nil && time.Since(c.cachePaisesEn) < duracionPaises {
		paises := copiarPaises(c.cachePaises)
		c.mu.Unlock()
		return paises, nil
	}
	hayCaducada := c.cachePaises != nil
	caducada := copiarPaises(c.cachePaises)
	c.mu.Unlock()

	var lista []struct {
		ISO    string `json:"iso_3166_1"`
		Nombre string `json:"name"`
		Total  int    `json:"stationcount"`
	}
	if err := c.pedirJSON(ctx, "/json/countries", &lista); err != nil {
		// Si ya teníamos una lista, aunque esté caducada, es mejor servirla que
		// dejar la sección de países sin nada.
		if hayCaducada && !esCancelacion(err) {
			log.Printf("radio: no se pudo refrescar la lista de países; se sirve la guardada: %v", err)
			return caducada, nil
		}
		return nil, err
	}
	paises := make([]Pais, 0, len(lista))
	for _, p := range lista {
		if strings.TrimSpace(p.ISO) == "" {
			continue
		}
		paises = append(paises, Pais{Codigo: p.ISO, Nombre: p.Nombre, Emisoras: p.Total})
	}
	sort.Slice(paises, func(i, j int) bool { return paises[i].Nombre < paises[j].Nombre })

	c.mu.Lock()
	c.cachePaises = paises
	c.cachePaisesEn = time.Now()
	c.mu.Unlock()
	return copiarPaises(paises), nil
}

// Clic anota una reproducción en el catálogo. No devuelve error: si falla, solo
// queda en el registro.
func (c *Cliente) Clic(ctx context.Context, uuid string) {
	if !patronUUID.MatchString(uuid) {
		log.Printf("radio: uuid de emisora no válido para el clic: %q", uuid)
		return
	}
	var destino struct{}
	if err := c.pedirJSON(ctx, "/json/url/"+uuid, &destino); err != nil {
		log.Printf("radio: no se pudo anotar el clic de %s: %v", uuid, err)
	}
}

// copiarPaises devuelve una copia para que quien llama no altere la caché.
func copiarPaises(paises []Pais) []Pais {
	copia := make([]Pais, len(paises))
	copy(copia, paises)
	return copia
}

// listaServidores devuelve las bases que se van a probar. Con Servidores puesto
// se usa tal cual; si no, el descubrimiento real con su caché.
func (c *Cliente) listaServidores(ctx context.Context) []string {
	if c.Servidores != nil {
		return c.Servidores()
	}
	return c.servidoresDescubiertos(ctx)
}

// servidoresEnCache devuelve una copia de la lista guardada si todavía vale.
func (c *Cliente) servidoresEnCache() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cacheServidores != nil && time.Since(c.cacheServidoresEn) < duracionServidores {
		return append([]string(nil), c.cacheServidores...)
	}
	return nil
}

// servidoresDescubiertos busca los servidores y los baraja. La lista se guarda
// una hora y el descubrimiento DNS se comparte entre peticiones concurrentes.
func (c *Cliente) servidoresDescubiertos(ctx context.Context) []string {
	if servidores := c.servidoresEnCache(); servidores != nil {
		return servidores
	}

	c.muDescubrir.Lock()
	defer c.muDescubrir.Unlock()

	// Otra gorrutina pudo descubrirlos mientras esperábamos.
	if servidores := c.servidoresEnCache(); servidores != nil {
		return servidores
	}

	servidores := descubrirServidores(ctx)
	rand.Shuffle(len(servidores), func(i, j int) {
		servidores[i], servidores[j] = servidores[j], servidores[i]
	})

	c.mu.Lock()
	c.cacheServidores = servidores
	c.cacheServidoresEn = time.Now()
	c.mu.Unlock()
	return append([]string(nil), servidores...)
}

// descubrirServidores pregunta por DNS los servidores de Radio Browser. Si el
// descubrimiento falla o no da nada, usa la lista fija de siempre.
func descubrirServidores(ctx context.Context) []string {
	ctx, cancelar := context.WithTimeout(ctx, plazoDNS)
	defer cancelar()

	_, registros, err := net.DefaultResolver.LookupSRV(ctx, "api", "tcp", "radio-browser.info")
	if err == nil {
		servidores := make([]string, 0, len(registros))
		for _, registro := range registros {
			if host := strings.TrimSuffix(registro.Target, "."); host != "" {
				servidores = append(servidores, "https://"+host)
			}
		}
		if len(servidores) > 0 {
			return servidores
		}
	}
	return []string{
		"https://de1.api.radio-browser.info",
		"https://de2.api.radio-browser.info",
		"https://fi1.api.radio-browser.info",
		"https://nl1.api.radio-browser.info",
	}
}

// ordenarServidores pone delante los que no están en cuarentena. Un servidor
// que acaba de fallar se aparta unos minutos, pero si todos están apartados se
// prueban igualmente.
func (c *Cliente) ordenarServidores(servidores []string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	ahora := time.Now()
	vivos := make([]string, 0, len(servidores))
	apartados := make([]string, 0, len(servidores))
	for _, base := range servidores {
		if cuando, ok := c.caidos[base]; ok {
			if ahora.Sub(cuando) < cuarentenaServidor {
				apartados = append(apartados, base)
				continue
			}
			delete(c.caidos, base)
		}
		vivos = append(vivos, base)
	}
	return append(vivos, apartados...)
}

// marcarCaido apunta que un servidor no respondió, para apartarlo un rato.
func (c *Cliente) marcarCaido(base string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.caidos == nil {
		c.caidos = make(map[string]time.Time)
	}
	c.caidos[base] = time.Now()
}

// esCancelacion dice si el error es del contexto (el cliente se fue o se agotó
// el plazo), no del servidor.
func esCancelacion(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// pedirJSON prueba servidores en orden hasta que uno devuelve 2xx con JSON que
// se pueda descodificar en destino. Un fallo de red, un 5xx o un JSON roto pasan
// al siguiente. Si ninguno sirve, devuelve el 502 del contrato.
func (c *Cliente) pedirJSON(ctx context.Context, ruta string, destino any) error {
	ctx, cancelar := context.WithTimeout(ctx, plazoOperacion)
	defer cancelar()

	servidores := c.ordenarServidores(c.listaServidores(ctx))
	if len(servidores) == 0 {
		return fallo.Nuevo(502, fmt.Sprintf(plantillaError502, "sin servidores disponibles"))
	}

	var ultimo error
	intentos := 0
	for _, base := range servidores {
		if intentos >= intentosMaximos {
			break
		}
		intentos++

		datos, err := c.pedirUno(ctx, base, ruta)
		if err != nil {
			log.Printf("radio: %s%s: %v", base, caminoSinQuery(ruta), err)
			ultimo = err
			if !esCancelacion(err) {
				c.marcarCaido(base)
			}
			continue
		}
		if err := json.Unmarshal(datos, destino); err != nil {
			log.Printf("radio: %s%s: respuesta no es JSON: %v", base, caminoSinQuery(ruta), err)
			ultimo = fallo.Nuevo(502, "La respuesta de Radio Browser no es JSON")
			c.marcarCaido(base)
			continue
		}
		return nil
	}

	// Si el cliente se fue, devolvemos su cancelación para que la ruta no la
	// convierta en un 500. El resto de fallos dan el 502 de siempre.
	if errors.Is(ctx.Err(), context.Canceled) {
		return ctx.Err()
	}
	return fallo.Nuevo(502, fmt.Sprintf(plantillaError502, descripcion(ultimo)))
}

// descripcion resume un fallo para el mensaje que verá quien usa lauds. Los
// errores de red de Go no se enseñan tal cual; los fallos que ya redactamos
// nosotros sí.
func descripcion(err error) string {
	var propio *fallo.Error
	if errors.As(err, &propio) {
		return propio.Mensaje
	}
	return mensajeTapado
}

// pedirUno hace una petición a un servidor concreto y devuelve el cuerpo.
func (c *Cliente) pedirUno(ctx context.Context, base, ruta string) ([]byte, error) {
	peticion, err := http.NewRequestWithContext(ctx, http.MethodGet, base+ruta, nil)
	if err != nil {
		return nil, err
	}
	peticion.Header.Set("User-Agent", c.agente())

	respuesta, err := c.clienteHTTP().Do(peticion)
	if err != nil {
		return nil, err
	}
	defer respuesta.Body.Close()

	if respuesta.StatusCode < 200 || respuesta.StatusCode > 299 {
		// Se descarta el cuerpo para reutilizar la conexión, pero sin pasar del
		// tope de tamaño; el fallo al descartar solo va al registro.
		if _, err := io.Copy(io.Discard, io.LimitReader(respuesta.Body, tamanoMaximo)); err != nil {
			log.Printf("radio: %s%s: al descartar la respuesta: %v", base, caminoSinQuery(ruta), err)
		}
		return nil, fallo.Nuevo(respuesta.StatusCode, fmt.Sprintf("Radio Browser respondió %d en %s", respuesta.StatusCode, caminoSinQuery(ruta)))
	}
	datos, err := io.ReadAll(io.LimitReader(respuesta.Body, tamanoMaximo+1))
	if err != nil {
		return nil, err
	}
	if len(datos) > tamanoMaximo {
		return nil, fallo.Nuevo(502, mensajeTamanoExcedido)
	}
	return datos, nil
}

// caminoSinQuery quita la query de la ruta, que en los registros solo estorba.
func caminoSinQuery(ruta string) string {
	if i := strings.IndexByte(ruta, '?'); i >= 0 {
		return ruta[:i]
	}
	return ruta
}
