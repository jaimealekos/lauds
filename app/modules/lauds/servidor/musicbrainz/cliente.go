// Cliente de MusicBrainz y Cover Art Archive.
//
// Todas las consultas de MusicBrainz pasan por el mismo punto, que respeta el
// límite de una petición por segundo, reintenta cuando el servicio está ocupado
// y guarda la respuesta en disco siete días. Las portadas van aparte, contra
// Cover Art Archive, que es otro servicio y no comparte el límite.
package musicbrainz

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"lauds/modules/lauds/servidor/disco"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/version"
)

// Bases, agente y plazos del cliente.
const (
	// BaseMB es la base de la API de MusicBrainz.
	BaseMB = "https://musicbrainz.org/ws/2"
	// BasePortadas es la base de Cover Art Archive.
	BasePortadas = "https://coverartarchive.org"
	// AgenteUsuario identifica a lauds ante MusicBrainz, como pide su política.
	AgenteUsuario = version.Agente + " ( https://github.com/jaimealekos/lauds )"
	// EsperaEntrePeticiones es el límite de MusicBrainz: una petición por segundo.
	EsperaEntrePeticiones = time.Second
	// PlazoPeticion es lo máximo que se espera a una petición.
	PlazoPeticion = 15 * time.Second
	// ReintentosOcupado es cuántas veces se intenta en total cuando MusicBrainz
	// responde 503 o 429, esperando 2 s y luego 4 s entre intentos.
	ReintentosOcupado = 3
	// VidaCache es lo que vale una respuesta JSON guardada.
	VidaCache = 7 * 24 * time.Hour
	// VidaSinPortada es lo que vale la marca de «ese disco no tiene portada».
	VidaSinPortada = 24 * time.Hour
	// TopeJSON es lo máximo que se acepta de una respuesta JSON de MusicBrainz.
	TopeJSON = 8 << 20
	// TopeImagen es lo máximo que se acepta de una portada.
	TopeImagen = 20 << 20
	// MaxFicherosCache es cuántas respuestas se guardan como mucho; pasadas
	// esas, se borran las más viejas.
	MaxFicherosCache = 500
	// EsperaReintentoBase es lo que se espera tras el primer 503/429; el
	// segundo espera el doble.
	EsperaReintentoBase = 2 * time.Second
)

// Errores de la casa. No son *fallo.Error: las rutas los distinguen para darles
// su estado y su mensaje.
var (
	// ErrNoEncontrado es el 404 de MusicBrainz.
	ErrNoEncontrado = errors.New("MusicBrainz no tiene ese dato")
	// ErrSinPortada es el 404 de Cover Art Archive.
	ErrSinPortada = errors.New("ese disco no tiene portada en Cover Art Archive")
	// ErrMBIDInvalido es un identificador que no tiene la forma de MBID.
	ErrMBIDInvalido = errors.New("identificador de MusicBrainz no válido")
)

// reMBID es la forma exacta de un MBID: hexadecimal en minúsculas, con sus
// guiones.
var reMBID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// Cliente habla con MusicBrainz y Cover Art Archive. Base y BasePortadas son
// inyectables para las pruebas.
type Cliente struct {
	Base         string       // "" = BaseMB
	BasePortadas string       // "" = BasePortadas
	HTTP         *http.Client // nil = http.DefaultClient

	carpetaConsultas string
	carpetaPortadas  string

	// turno serializa las peticiones a MusicBrainz: solo una a la vez, de modo
	// que la separación que se mide en el servidor no baje del límite por el
	// jitter entre que se reserva el turno y llega la petición. mu protege la
	// hora de la última petición.
	turno chan struct{}
	mu    sync.Mutex
	// ultima es cuándo terminó la última petición a MusicBrainz.
	ultima time.Time
	// espera es EsperaEntrePeticiones; las pruebas la ponen a 0.
	espera time.Duration
	// ahora es el reloj del cliente; las pruebas lo adelantan para caducar la
	// caché sin esperar.
	ahora func() time.Time
}

// entradaCache es cómo se guarda una respuesta de MusicBrainz: cuándo se pidió
// y el cuerpo tal cual, además de la URL relativa (sin la base) por si hace
// falta depurar.
type entradaCache struct {
	H      int64           `json:"h"`
	URL    string          `json:"url"`
	Cuerpo json.RawMessage `json:"cuerpo"`
}

// Nuevo crea las carpetas de caché bajo DATA_DIR/musicbrainz y devuelve el
// cliente listo, con las bases reales y el reloj de verdad.
func Nuevo(carpetaDatos string) (*Cliente, error) {
	base := filepath.Join(carpetaDatos, "musicbrainz")
	consultas := filepath.Join(base, "consultas")
	portadas := filepath.Join(base, "portadas")
	if err := os.MkdirAll(consultas, 0o755); err != nil {
		return nil, fmt.Errorf("no se pudo crear la caché de consultas de MusicBrainz: %w", err)
	}
	if err := os.MkdirAll(portadas, 0o755); err != nil {
		return nil, fmt.Errorf("no se pudo crear la caché de portadas: %w", err)
	}
	cliente := &Cliente{
		Base:             BaseMB,
		BasePortadas:     BasePortadas,
		HTTP:             &http.Client{Timeout: PlazoPeticion},
		carpetaConsultas: consultas,
		carpetaPortadas:  portadas,
		turno:            make(chan struct{}, 1),
		espera:           EsperaEntrePeticiones,
		ahora:            time.Now,
	}
	cliente.purgarCache()
	return cliente, nil
}

// reloj devuelve la hora del cliente, con el reloj real si no se inyectó uno.
func (c *Cliente) reloj() time.Time {
	if c.ahora != nil {
		return c.ahora()
	}
	return time.Now()
}

// baseMB es la base de la API con su valor por defecto.
func (c *Cliente) baseMB() string {
	if c.Base != "" {
		return c.Base
	}
	return BaseMB
}

// basePortadas es la base de Cover Art Archive con su valor por defecto.
func (c *Cliente) basePortadas() string {
	if c.BasePortadas != "" {
		return c.BasePortadas
	}
	return BasePortadas
}

// clienteHTTP devuelve el transporte a usar.
func (c *Cliente) clienteHTTP() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

// esMBID dice si el texto tiene la forma exacta de un MBID.
func esMBID(mbid string) bool {
	return reMBID.MatchString(mbid)
}

// conFormato añade fmt=json a una ruta, con ? o con & según ya lleve query.
func conFormato(ruta string) string {
	if strings.Contains(ruta, "?") {
		return ruta + "&fmt=json"
	}
	return ruta + "?fmt=json"
}

// pedir hace una consulta a MusicBrainz y deja el JSON en destino, sirviendo la
// caché si aún vale o si la petición falla y hay copia caducada.
func (c *Cliente) pedir(ctx context.Context, ruta string, destino any) error {
	rutaCompleta := conFormato(ruta)
	entrada, hayCache := c.leerCache(rutaCompleta)
	if hayCache && c.reloj().Sub(time.Unix(entrada.H, 0)) < VidaCache {
		if err := descodificar(entrada.Cuerpo, destino); err == nil {
			if !esVacio(destino) {
				return nil
			}
			// Una búsqueda sin resultados no se cachea: se pide de nuevo, para
			// que el «no hay nada» de ayer no tape el de hoy (T64).
		} else {
			// La copia vigente está ilegible: se pide de nuevo.
			log.Printf("musicbrainz: copia de caché ilegible de %s; se pide de nuevo", rutaCompleta)
		}
	}

	cuerpo, err := c.pedirConReintentos(ctx, rutaCompleta)
	if err != nil {
		return c.servirCopiaCaducada(ctx, rutaCompleta, entrada, hayCache, destino, err)
	}
	if err := descodificar(cuerpo, destino); err != nil {
		// Un 200 que no es JSON tampoco debe dejarnos sin la copia caducada.
		return c.servirCopiaCaducada(ctx, rutaCompleta, entrada, hayCache, destino, err)
	}
	if !esVacio(destino) {
		c.guardarCache(rutaCompleta, cuerpo)
	}
	return nil
}

// esVacio dice si una respuesta descodificada no trae datos: las búsquedas que
// no encuentran nada. Solo sirve para no guardar en caché un «no hay nada» que
// taparía un hallazgo posterior (T64).
func esVacio(destino any) bool {
	return valorVacio(reflect.ValueOf(destino))
}

// valorVacio dice si un valor no trae nada: nil, una lista o un mapa sin
// entradas, o un struct con todos sus campos vacíos. Ojo: una lista vacía pero
// no nil cuenta como vacía (IsZero no la vería).
func valorVacio(v reflect.Value) bool {
	for v.IsValid() && (v.Kind() == reflect.Ptr || v.Kind() == reflect.Interface) {
		if v.IsNil() {
			return true
		}
		v = v.Elem()
	}
	if !v.IsValid() {
		return true
	}
	switch v.Kind() {
	case reflect.Slice, reflect.Map:
		return v.Len() == 0
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if !valorVacio(v.Field(i)) {
				return false
			}
		}
		return true
	}
	return v.IsZero()
}

// servirCopiaCaducada devuelve la copia guardada si la hay, el fallo no es un
// 404 (que es una respuesta válida de MusicBrainz) y quien pidió sigue ahí. Si
// no, devuelve el fallo.
func (c *Cliente) servirCopiaCaducada(ctx context.Context, rutaCompleta string, entrada entradaCache, hayCache bool, destino any, err error) error {
	if hayCache && !errors.Is(err, ErrNoEncontrado) && ctx.Err() == nil {
		log.Printf("musicbrainz: se sirve la copia guardada de %s: %v", rutaCompleta, err)
		if errCopia := descodificar(entrada.Cuerpo, destino); errCopia == nil {
			return nil
		}
	}
	return err
}

// descodificar deja el JSON en destino o devuelve el 502 de respuesta rota.
func descodificar(cuerpo []byte, destino any) error {
	if err := json.Unmarshal(cuerpo, destino); err != nil {
		return fallo.Nuevo(http.StatusBadGateway, "MusicBrainz respondió algo que no es JSON")
	}
	return nil
}

// pedirConReintentos hace la petición respetando el límite global y reintenta
// cuando MusicBrainz responde 503 o 429.
func (c *Cliente) pedirConReintentos(ctx context.Context, rutaCompleta string) ([]byte, error) {
	ctxHijo, cancelar := context.WithTimeout(ctx, PlazoPeticion)
	defer cancelar()

	for intento := 0; intento < ReintentosOcupado; intento++ {
		if err := c.esperarTurno(ctxHijo); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, fallo.Nuevo(http.StatusBadGateway, "MusicBrainz no responde: "+causa(err))
		}

		cuerpo, estado, err := c.hacerPeticion(ctxHijo, rutaCompleta)
		c.liberarTurno()
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			// Un cuerpo que pasa del tope ya trae su 502 redactado.
			var propio *fallo.Error
			if errors.As(err, &propio) {
				return nil, propio
			}
			return nil, fallo.Nuevo(http.StatusBadGateway, "MusicBrainz no responde: "+causa(err))
		}

		switch {
		case estado == http.StatusNotFound:
			return nil, ErrNoEncontrado
		case estado == http.StatusServiceUnavailable || estado == http.StatusTooManyRequests:
			if intento+1 >= ReintentosOcupado {
				return nil, fallo.Nuevo(http.StatusBadGateway, "MusicBrainz está saturado: prueba dentro de un rato")
			}
			if err := c.esperarReintento(ctxHijo, intento); err != nil {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				return nil, fallo.Nuevo(http.StatusBadGateway, "MusicBrainz no responde: "+causa(err))
			}
		case estado >= 400:
			return nil, fallo.Nuevo(http.StatusBadGateway, fmt.Sprintf("MusicBrainz respondió %d", estado))
		default:
			return cuerpo, nil
		}
	}
	return nil, fallo.Nuevo(http.StatusBadGateway, "MusicBrainz está saturado: prueba dentro de un rato")
}

// esperarTurno toma el turno del límite global: si la última petición terminó
// hace menos de `espera`, duerme lo que falta, siempre que ctx siga vivo.
func (c *Cliente) esperarTurno(ctx context.Context) error {
	turno := c.canalTurno()
	select {
	case turno <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}

	c.mu.Lock()
	ultima := c.ultima
	c.mu.Unlock()

	if c.espera > 0 && !ultima.IsZero() {
		if falta := ultima.Add(c.espera).Sub(c.reloj()); falta > 0 {
			temporizador := time.NewTimer(falta)
			defer temporizador.Stop()
			select {
			case <-ctx.Done():
				c.soltarTurno()
				return ctx.Err()
			case <-temporizador.C:
			}
		}
	}
	return nil
}

// canalTurno devuelve el canal de turno, creándolo si el cliente se construyó
// sin pasar por Nuevo.
func (c *Cliente) canalTurno() chan struct{} {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.turno == nil {
		c.turno = make(chan struct{}, 1)
	}
	return c.turno
}

// soltarTurno suelta el turno sin tocar la hora de la última petición: para
// cuando la espera se canceló y no se llegó a pedir nada.
func (c *Cliente) soltarTurno() {
	<-c.canalTurno()
}

// liberarTurno apunta la hora en que terminó la petición y suelta el turno.
func (c *Cliente) liberarTurno() {
	c.mu.Lock()
	c.ultima = c.reloj()
	c.mu.Unlock()
	<-c.canalTurno()
}

// esperarReintento duerme lo que toca antes del siguiente intento por saturación:
// 2 s y luego 4 s, escalados con la espera para que las pruebas no esperen.
func (c *Cliente) esperarReintento(ctx context.Context, intento int) error {
	factor := float64(c.espera) / float64(EsperaEntrePeticiones)
	if factor <= 0 {
		return nil
	}
	espera := time.Duration(float64(EsperaReintentoBase) * factor * float64(int(1)<<intento))
	temporizador := time.NewTimer(espera)
	defer temporizador.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-temporizador.C:
		return nil
	}
}

// hacerPeticion lanza un GET con las cabeceras de la casa. Devuelve el cuerpo
// (vacío en los estados no 2xx), el estado y el error de red.
func (c *Cliente) hacerPeticion(ctx context.Context, rutaCompleta string) ([]byte, int, error) {
	peticion, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseMB()+rutaCompleta, nil)
	if err != nil {
		return nil, 0, err
	}
	peticion.Header.Set("User-Agent", AgenteUsuario)
	peticion.Header.Set("Accept", "application/json")

	respuesta, err := c.clienteHTTP().Do(peticion)
	if err != nil {
		return nil, 0, err
	}
	defer respuesta.Body.Close()

	if respuesta.StatusCode >= 400 {
		// Se descarta el cuerpo para poder reutilizar la conexión.
		io.Copy(io.Discard, respuesta.Body)
		return nil, respuesta.StatusCode, nil
	}
	cuerpo, err := io.ReadAll(io.LimitReader(respuesta.Body, TopeJSON+1))
	if err != nil {
		return nil, respuesta.StatusCode, err
	}
	if len(cuerpo) > TopeJSON {
		return nil, respuesta.StatusCode, fallo.Nuevo(http.StatusBadGateway,
			fmt.Sprintf("MusicBrainz respondió más de %d MiB", TopeJSON>>20))
	}
	return cuerpo, respuesta.StatusCode, nil
}

// causa resume un fallo de red para el mensaje que verá quien usa lauds. Del
// *url.Error solo sale su causa, sin la URL ni la query.
func causa(err error) string {
	if err == nil {
		return "sin detalle"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "se agotó el plazo"
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return urlErr.Err.Error()
	}
	return err.Error()
}

// rutaCache es la ruta del fichero de caché de una consulta: SHA-1 en
// hexadecimal de la URL sin la base.
func (c *Cliente) rutaCache(rutaCompleta string) string {
	suma := sha1.Sum([]byte(rutaCompleta))
	return filepath.Join(c.carpetaConsultas, hex.EncodeToString(suma[:])+".json")
}

// leerCache devuelve la entrada guardada de una consulta, si la hay y se puede
// leer.
func (c *Cliente) leerCache(rutaCompleta string) (entradaCache, bool) {
	var entrada entradaCache
	if c.carpetaConsultas == "" {
		return entrada, false
	}
	if err := disco.LeerJSON(c.rutaCache(rutaCompleta), &entrada); err != nil || entrada.Cuerpo == nil {
		return entrada, false
	}
	return entrada, true
}

// guardarCache apunta la respuesta de una consulta con la hora del reloj y
// purga la caché.
func (c *Cliente) guardarCache(rutaCompleta string, cuerpo []byte) {
	if c.carpetaConsultas == "" {
		return
	}
	entrada := entradaCache{H: c.reloj().Unix(), URL: rutaCompleta, Cuerpo: json.RawMessage(cuerpo)}
	datos, err := json.Marshal(entrada)
	if err != nil {
		log.Printf("musicbrainz: no se pudo preparar la caché de %s: %v", rutaCompleta, err)
		return
	}
	if err := disco.EscribirAtomico(c.rutaCache(rutaCompleta), datos); err != nil {
		log.Printf("musicbrainz: no se pudo guardar la caché de %s: %v", rutaCompleta, err)
		return
	}
	c.purgarCache()
}

// entradaConFecha es un fichero de caché con su ruta, para poder ordenarlos.
type entradaConFecha struct {
	ruta string
	h    int64
}

// purgarCache borra las entradas de caché caducadas o ilegibles y, si aún hay
// demasiadas, las más viejas hasta dejar MaxFicherosCache.
func (c *Cliente) purgarCache() {
	if c.carpetaConsultas == "" {
		return
	}
	ficheros, err := os.ReadDir(c.carpetaConsultas)
	if err != nil {
		log.Printf("musicbrainz: no se pudo leer la caché %s: %v", c.carpetaConsultas, err)
		return
	}
	ahora := c.reloj()
	vivas := make([]entradaConFecha, 0, len(ficheros))
	for _, fichero := range ficheros {
		if fichero.IsDir() || filepath.Ext(fichero.Name()) != ".json" {
			continue
		}
		ruta := filepath.Join(c.carpetaConsultas, fichero.Name())
		var entrada entradaCache
		if err := disco.LeerJSON(ruta, &entrada); err != nil {
			c.borrarCache(ruta)
			continue
		}
		if ahora.Sub(time.Unix(entrada.H, 0)) >= VidaCache {
			c.borrarCache(ruta)
			continue
		}
		vivas = append(vivas, entradaConFecha{ruta: ruta, h: entrada.H})
	}
	if len(vivas) <= MaxFicherosCache {
		return
	}
	sort.Slice(vivas, func(i, j int) bool { return vivas[i].h < vivas[j].h })
	for _, entrada := range vivas[:len(vivas)-MaxFicherosCache] {
		c.borrarCache(entrada.ruta)
	}
}

// borrarCache quita un fichero de caché y registra el fallo si no puede.
func (c *Cliente) borrarCache(ruta string) {
	if err := os.Remove(ruta); err != nil {
		log.Printf("musicbrainz: no se pudo borrar la caché %s: %v", ruta, err)
	}
}
