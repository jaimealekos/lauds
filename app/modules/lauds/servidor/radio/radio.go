// La API HTTP /api/radio: junta los paquetes de radio, monta el gestor de
// directo y arranca sus bucles.
//
// Aquí vive lo común a todas las rutas: el tipo Rutas, la comprobación de
// sesión y módulo, los helpers de JSON y de ids y los callbacks del gestor.
// Cada familia de rutas tiene su fichero (catalogo_rutas.go, memoria_rutas.go,
// emisoras_rutas.go y directo_rutas.go) y la autocuración, curar.go.
package radio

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
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"lauds/modules/lauds/servidor/ajustes"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/radio/catalogo"
	"lauds/modules/lauds/servidor/radio/directo"
	"lauds/modules/lauds/servidor/radio/emisoras"
	"lauds/modules/lauds/servidor/radio/historial"
	"lauds/modules/lauds/servidor/radio/logos"
	"lauds/modules/lauds/servidor/radio/origen"
	"lauds/modules/lauds/servidor/sesiones"
	"lauds/modules/lauds/servidor/web"
)

const (
	// mensajeApagado es el 409 de todas las rutas con el módulo apagado.
	mensajeApagado = "El módulo Radio está apagado: actívalo en Ajustes › Sonido › Módulos"
	// prefijoPrevia marca las emisoras del catálogo que solo se oyen en la
	// previa: sus títulos no se anotan ni su tiempo se suma.
	prefijoPrevia = "previa-"
	// largoIDEmisora y largoIDDeseo son los largos admitidos en las rutas.
	largoIDEmisora = 12
	largoIDDeseo   = 8
	// mensajeEmisoraNoEsta y mensajeDeseoNoEsta son los 404 de un id
	// inexistente (o que no tiene la forma admitida).
	mensajeEmisoraNoEsta = "Esa emisora ya no está en tu lista"
	mensajeDeseoNoEsta   = "Esa canción ya no está en la lista de deseos"
	// topeJSON es el máximo de los cuerpos JSON de la API de radio.
	topeJSON = 64 << 10
	// esperaPrimerBucle y periodoBucle son el arranque y el ritmo del bucle
	// diario de poda.
	esperaPrimerBucle = 5 * time.Minute
	periodoBucle      = 24 * time.Hour
)

// Rutas atiende la API de radio y guarda sus almacenes y su gestor de directo.
// Todo es privado: se usa a través de Nuevo y Registrar.
type Rutas struct {
	sesiones *sesiones.Almacen
	ajustes  func() ajustes.Ajustes
	carpeta  string

	emisoras  *emisoras.Almacen
	historial *historial.Historial
	deseos    *historial.Deseos
	tiempo    *historial.Tiempo
	busqueda  *logos.Buscador
	catalogo  *catalogo.Cliente
	wikidata  *logos.Wikidata
	wikipedia *logos.Wikipedia
	directo   *directo.Gestor

	// candidatas guarda, por emisora, la última búsqueda de logos de internet:
	// sus imágenes ya medidas y el plazo en que siguen servibles.
	candidatas   map[string]busquedaLogos
	candidatasMu sync.Mutex

	// previas guarda las emisoras del catálogo ya pedidas para la previa,
	// para no volver a llamar al catálogo en un rato.
	previas   map[string]previaGuardada
	previasMu sync.Mutex

	// logosMu serializa Guardar+Anotar del logo para que la búsqueda
	// automática y la puesta a mano no se pisen el fichero.
	logosMu sync.Mutex

	// curando marca las emisoras con una curación en curso, para no curar la
	// misma dos veces a la vez.
	curando   map[string]bool
	curandoMu sync.Mutex

	// colaLogos y colaCuracion llevan los trabajos de segundo plano a sus
	// gorrutinas: separadas para que un logo nuevo no espere detrás de una
	// curación lenta.
	colaLogos    chan tareaCola
	colaCuracion chan tareaCola

	// Inyectables para las pruebas; Nuevo los deja con las funciones reales.
	abrir  func(ctx context.Context, url string) (directo.Fuente, error)
	probar func(ctx context.Context, url string) (origen.Sonda, error)
}

// Nuevo crea DATA_DIR/radio, DATA_DIR/radio/logos y DATA_DIR/radio/historial,
// carga emisoras, deseos y tiempo (con avisos al registro) y prepara el gestor
// de directo con su Abrir, su búfer y sus callbacks.
func Nuevo(s *sesiones.Almacen, ajustes func() ajustes.Ajustes, carpetaDatos string) (*Rutas, error) {
	base := filepath.Join(carpetaDatos, "radio")
	carpetaLogos := filepath.Join(base, "logos")
	if err := os.MkdirAll(carpetaLogos, 0o755); err != nil {
		return nil, fmt.Errorf("no se pudo crear la carpeta de logos: %w", err)
	}

	almacenEmisoras, aviso, err := emisoras.Cargar(filepath.Join(base, "emisoras.json"))
	if err != nil {
		return nil, fmt.Errorf("no se pudieron leer las emisoras: %w", err)
	}
	if aviso != "" {
		log.Printf("radio: %s", aviso)
	}
	historialRadio, err := historial.NuevoHistorial(filepath.Join(base, "historial"), time.Now)
	if err != nil {
		return nil, fmt.Errorf("no se pudo preparar el historial: %w", err)
	}
	deseos, aviso, err := historial.CargarDeseos(filepath.Join(base, "deseos.json"), time.Now)
	if err != nil {
		return nil, fmt.Errorf("no se pudieron leer los deseos: %w", err)
	}
	if aviso != "" {
		log.Printf("radio: %s", aviso)
	}
	tiempo, aviso, err := historial.CargarTiempo(filepath.Join(base, "tiempo.json"))
	if err != nil {
		return nil, fmt.Errorf("no se pudo leer el tiempo de radio: %w", err)
	}
	if aviso != "" {
		log.Printf("radio: %s", aviso)
	}

	r := &Rutas{
		sesiones:     s,
		ajustes:      ajustes,
		carpeta:      base,
		emisoras:     almacenEmisoras,
		historial:    historialRadio,
		deseos:       deseos,
		tiempo:       tiempo,
		busqueda:     &logos.Buscador{Carpeta: carpetaLogos},
		catalogo:     &catalogo.Cliente{},
		wikidata:     &logos.Wikidata{},
		wikipedia:    &logos.Wikipedia{},
		candidatas:   make(map[string]busquedaLogos),
		previas:      make(map[string]previaGuardada),
		curando:      make(map[string]bool),
		colaLogos:    make(chan tareaCola, topeCola),
		colaCuracion: make(chan tareaCola, topeCola),
	}
	r.abrir = func(ctx context.Context, url string) (directo.Fuente, error) {
		return origen.Abrir(ctx, nil, url)
	}
	r.probar = func(ctx context.Context, url string) (origen.Sonda, error) {
		return origen.Probar(ctx, nil, url)
	}
	r.directo = directo.NuevoGestor(directo.Opciones{
		Abrir:        r.abrir,
		MinutosBufer: func() int { return ajustes().RadioMinutosDirecto },
		AlTitulo:     r.alTitulo,
		AlCaer:       r.alCaer,
		AlTiempo:     r.alTiempo,
	})
	return r, nil
}

// Registrar añade todas las rutas: catálogo, memoria, emisoras y directo.
func (r *Rutas) Registrar(e *web.Enrutador) {
	r.registrarCatalogo(e)
	r.registrarMemoria(e)
	r.registrarEmisoras(e)
	r.registrarDirecto(e)
}

// Arrancar lanza el bucle diario de poda y la cola de segundo plano y, cuando
// ctx acaba, cierra el gestor de directo para cortar los flujos abiertos. No
// bloquea.
func (r *Rutas) Arrancar(ctx context.Context) {
	// El cierre va en su propia gorrutina: así el gestor de directo se cierra
	// en cuanto ctx acaba, aunque el bucle diario esté esperando su temporizador.
	go func() {
		<-ctx.Done()
		r.directo.Cerrar()
	}()
	go r.bucleDiario(ctx)
	go r.procesarColaLogos(ctx)
	go r.procesarColaCuracion(ctx)
}

// bucleDiario poda el historial y el tiempo de radio a los 5 minutos de
// arrancar y luego cada 24 h. Con el módulo encendido, además repasa las
// emisoras (autocuración y logos).
func (r *Rutas) bucleDiario(ctx context.Context) {
	temporizador := time.NewTimer(esperaPrimerBucle)
	defer temporizador.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-temporizador.C:
		}
		dias := r.ajustes().RadioDiasHistorial
		if err := r.historial.Podar(dias); err != nil {
			log.Printf("radio: no se pudo podar el historial: %v", err)
		}
		if err := r.tiempo.Podar(dias); err != nil {
			log.Printf("radio: no se pudo podar el tiempo de radio: %v", err)
		}
		if r.ajustes().RadioActivo {
			r.revisarEmisoras(ctx)
		}
		temporizador.Reset(periodoBucle)
	}
}

// alTitulo anota en el historial un título que suena, si pasa el filtro y no es
// de una previa. El nombre de la emisora se resuelve de la lista o del propio
// historial.
func (r *Rutas) alTitulo(id, titulo string, hora time.Time) {
	if strings.HasPrefix(id, prefijoPrevia) {
		return
	}
	nombre := r.nombreDe(id)
	if !tituloAnotable(titulo, nombre) {
		return
	}
	entrada := historial.Entrada{Hora: hora.Unix(), Emisora: id, Nombre: nombre, Titulo: titulo}
	if err := r.historial.Anotar(entrada); err != nil {
		log.Printf("radio: no se pudo anotar el título de %s: %v", id, err)
	}
}

// alCaer encola la autocuración de la emisora que se ha caído, saltándose el
// mínimo entre curaciones: si acaba de caerse, se cura ya. No puede curarla
// aquí mismo: curar puede llamar a Parar, que espera a que termine la
// gorrutina del sintonizador, que es la que ejecuta este aviso.
func (r *Rutas) alCaer(id string) {
	r.encolar(tareaCola{id: id, curar: true, forzar: true})
}

// alTiempo suma el tiempo escuchado, salvo el de las previas.
func (r *Rutas) alTiempo(id string, desde, hasta time.Time) {
	if strings.HasPrefix(id, prefijoPrevia) {
		return
	}
	nombre := ""
	if e, ok := r.emisoras.Obtener(id); ok {
		nombre = e.Nombre
	}
	if err := r.tiempo.Sumar(id, nombre, desde, hasta); err != nil {
		log.Printf("radio: no se pudo anotar el tiempo de %s: %v", id, err)
	}
}

// comprobar exige sesión de Plex y, salvo en /tiempo, el módulo encendido, en
// ese orden.
func (r *Rutas) comprobar(req *http.Request, exigirModulo bool) error {
	if _, err := r.sesiones.Servidor(req); err != nil {
		return err
	}
	if exigirModulo && !r.ajustes().RadioActivo {
		return fallo.Nuevo(http.StatusConflict, mensajeApagado)
	}
	return nil
}

// nombreDe busca el nombre de una emisora en la lista y, si ya no está, en lo
// último del historial.
func (r *Rutas) nombreDe(id string) string {
	if e, ok := r.emisoras.Obtener(id); ok && strings.TrimSpace(e.Nombre) != "" {
		return e.Nombre
	}
	if ultimos := r.historial.Ultimos(id, 1); len(ultimos) > 0 {
		return ultimos[0].Nombre
	}
	return ""
}

// leerJSON lee un cuerpo JSON con el tope de 64 KB de la API de radio. Un
// cuerpo vacío deja destino como estaba; uno que no sea JSON válido da 400.
// web.LeerJSON usa un tope fijo de 5 MB y no admite uno por parámetro, así que
// se mantiene esta versión con el tope propio de radio.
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

// mensajeRed traduce un fallo de red a una frase clara para quien usa lauds.
// Reconoce plazos agotados, DNS, conexión rechazada, TLS y los estados HTTP
// que ya vengan redactados; si no lo reconoce, deja el mensaje original (que
// los paquetes de radio ya escriben en castellano).
func mensajeRed(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "la emisora no respondió a tiempo"
	}
	var dns *net.DNSError
	if errors.As(err, &dns) {
		return "no se encuentra el servidor de la emisora"
	}
	var tlsErr *tls.RecordHeaderError
	if errors.As(err, &tlsErr) {
		return "el servidor de la emisora falló al negociar TLS"
	}
	var cert *x509.UnknownAuthorityError
	if errors.As(err, &cert) {
		return "el certificado de la emisora no es de fiar"
	}
	var op *net.OpError
	if errors.As(err, &op) {
		if errors.Is(op.Err, syscall.ECONNREFUSED) {
			return "la emisora rechazó la conexión"
		}
		if op.Timeout() {
			return "la emisora no respondió a tiempo"
		}
	}
	var propio *fallo.Error
	if errors.As(err, &propio) {
		return fmt.Sprintf("la emisora respondió %d", propio.Estado)
	}
	return err.Error()
}

// tituloAnotable aplica el «Filtro de títulos para el historial»: se descartan
// los que, recortados y sin distinguir mayúsculas, son iguales al nombre de la
// emisora, tienen menos de 3 runas o no contienen ninguna letra.
func tituloAnotable(titulo, emisora string) bool {
	limpio := strings.TrimSpace(titulo)
	if utf8.RuneCountInString(limpio) < 3 {
		return false
	}
	if !tieneLetra(limpio) {
		return false
	}
	return !strings.EqualFold(limpio, strings.TrimSpace(emisora))
}

// tieneLetra dice si el texto lleva al menos una letra.
func tieneLetra(texto string) bool {
	for _, r := range texto {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

// idValido indica si el id tiene el largo y los caracteres admitidos: solo
// cifras hex minúsculas.
func idValido(id string, largo int) bool {
	if len(id) != largo {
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
