// Plex de pruebas, reloj inyectable y utilidades compartidas por las pruebas
// del paquete. Nada sale a la red: todo va contra un httptest local.
package indice

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/plex"
)

// T0 es el instante fijo del reloj de pruebas, en milisegundos: 14 de
// noviembre de 2023.
const T0 = int64(1_700_000_000_000)

// rutaRevision es la consulta barata de la revisión para la sección 1.
const rutaRevision = "/library/sections/1/all?type=10&sort=lastRatedAt:desc&X-Plex-Container-Start=0&X-Plex-Container-Size=1"

// reloj es a.ahora inyectable: con cerrojo y solo se mueve con avanzar.
type reloj struct {
	mu sync.Mutex
	ms int64
}

func (r *reloj) ahora() int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.ms
}

func (r *reloj) avanzar(ms int64) {
	r.mu.Lock()
	r.ms += ms
	r.mu.Unlock()
}

// respuestaManual es una respuesta preparada por la prueba para la siguiente
// petición de ese tipo.
type respuestaManual struct {
	estado int
	cuerpo string
}

// plexDePrueba es un Plex de mentira atendido por httptest: apunta cada petición,
// sirve las páginas cargadas de cada type (o el contenedor vacío cuando se
// acaban) y puede dejar una petición esperando a que la prueba la suelte.
type plexDePrueba struct {
	t        *testing.T
	srv      *httptest.Server
	servidor plex.Servidor

	mu             sync.Mutex
	paginasPorTipo map[string][]string
	manuales       map[string][]respuestaManual
	lista          []string
	contador       map[string]int
	pararEn        map[string]int
	suelta         map[string]chan struct{}
}

// plexFalso levanta el servidor y devuelve el Plex de pruebas.
func plexFalso(t *testing.T) *plexDePrueba {
	t.Helper()
	p := &plexDePrueba{
		t:              t,
		paginasPorTipo: map[string][]string{},
		manuales:       map[string][]respuestaManual{},
		contador:       map[string]int{},
		pararEn:        map[string]int{},
		suelta:         map[string]chan struct{}{},
	}
	p.srv = httptest.NewServer(http.HandlerFunc(p.manejar))
	t.Cleanup(p.srv.Close)
	p.servidor = plex.Servidor{
		BaseURI:   p.srv.URL,
		Token:     "TOKEN-SECRETO",
		Nombre:    "Servidor",
		MachineID: "m1",
	}
	return p
}

// manejar atiende una petición: la apunta, espera si toca, y responde con la
// respuesta manual o con la siguiente página del type.
func (p *plexDePrueba) manejar(w http.ResponseWriter, r *http.Request) {
	tipo := r.URL.Query().Get("type")

	p.mu.Lock()
	p.lista = append(p.lista, r.URL.RequestURI())
	p.contador[tipo]++
	numero := p.contador[tipo]
	bloquear := p.pararEn[tipo] != 0 && p.pararEn[tipo] == numero
	canal := p.suelta[tipo]
	p.mu.Unlock()

	if bloquear {
		<-canal
	}

	p.mu.Lock()
	var manual *respuestaManual
	if cola := p.manuales[tipo]; len(cola) > 0 {
		m := cola[0]
		manual = &m
		p.manuales[tipo] = cola[1:]
	}
	estado := http.StatusOK
	cuerpo := `{"MediaContainer":{"size":0}}`
	if manual != nil {
		estado = manual.estado
		cuerpo = manual.cuerpo
	} else if paginas := p.paginasPorTipo[tipo]; len(paginas) > 0 {
		cuerpo = paginas[0]
		p.paginasPorTipo[tipo] = paginas[1:]
	}
	p.mu.Unlock()

	w.WriteHeader(estado)
	io.WriteString(w, cuerpo)
}

// paginas carga las páginas (cuerpos JSON) que se servirán, en orden, para ese
// type.
func (p *plexDePrueba) paginas(tipo string, cuerpos ...string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.paginasPorTipo[tipo] = append([]string(nil), cuerpos...)
}

// responder prepara una respuesta a mano (estado y cuerpo) para la siguiente
// petición de ese type, sin consumir página.
func (p *plexDePrueba) responder(tipo string, estado int, cuerpo string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.manuales[tipo] = append(p.manuales[tipo], respuestaManual{estado: estado, cuerpo: cuerpo})
}

// peticiones devuelve una copia de las rutas pedidas, en orden.
func (p *plexDePrueba) peticiones() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.lista...)
}

// parar deja al manejador de la petición n.ª de ese type esperando a soltar.
func (p *plexDePrueba) parar(tipo string, n int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.pararEn[tipo] = n
	if p.suelta[tipo] == nil {
		p.suelta[tipo] = make(chan struct{})
	}
}

// soltar libera al manejador que estaba parado para ese type.
func (p *plexDePrueba) soltar(tipo string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if canal := p.suelta[tipo]; canal != nil {
		close(canal)
		p.suelta[tipo] = nil
		p.pararEn[tipo] = 0
	}
}

// almacenDePrueba devuelve un Almacen con su carpeta temporal, su propio reloj
// de pruebas en T0 y la espera al fondo al terminar.
func almacenDePrueba(t *testing.T) (*Almacen, *reloj) {
	t.Helper()
	return almacenEn(t, t.TempDir())
}

// almacenEn es almacenDePrueba con la carpeta de datos que diga la prueba.
func almacenEn(t *testing.T, carpeta string) (*Almacen, *reloj) {
	t.Helper()
	a := Nuevo(plex.Nuevo("id-prueba"), carpeta)
	r := &reloj{ms: T0}
	a.ahora = r.ahora
	t.Cleanup(a.esperarFondo)
	return a, r
}

// seccionPrueba es la sección que usan casi todas las pruebas.
func seccionPrueba() Seccion {
	return Seccion{ID: 1, Titulo: "Música", Ubicaciones: []string{"/m"}}
}

// clavePrueba es la clave del servidor m1 y la sección 1.
func clavePrueba() clave {
	return clave{maquina: "m1", seccion: 1}
}

// registro desvía el registro a un búfer y lo restaura al terminar.
func registro(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	anterior := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(anterior) })
	return &buf
}

// esperarA mira cond cada milisegundo y falla a los 100 ms.
func esperarA(t *testing.T, cond func() bool) {
	t.Helper()
	limite := time.Now().Add(5 * time.Second)
	for time.Now().Before(limite) {
		if cond() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("la condición no se cumplió en 5 s")
}

// comprimido es el gzip de nivel 6 del texto, para partir de un fichero ya
// escrito.
func comprimido(t *testing.T, texto string) []byte {
	t.Helper()
	var buf bytes.Buffer
	escritor, err := gzip.NewWriterLevel(&buf, NivelGzip)
	if err != nil {
		t.Fatalf("gzip.NewWriterLevel falló: %v", err)
	}
	if _, err := io.WriteString(escritor, texto); err != nil {
		t.Fatalf("no se pudo comprimir: %v", err)
	}
	if err := escritor.Close(); err != nil {
		t.Fatalf("no se pudo cerrar el gzip: %v", err)
	}
	return buf.Bytes()
}

// descomprimido deshace comprimido.
func descomprimido(t *testing.T, gz []byte) string {
	t.Helper()
	lector, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		t.Fatalf("gzip.NewReader falló: %v", err)
	}
	datos, err := io.ReadAll(lector)
	if err != nil {
		t.Fatalf("no se pudo descomprimir: %v", err)
	}
	if err := lector.Close(); err != nil {
		t.Fatalf("no se pudo cerrar el gzip: %v", err)
	}
	return string(datos)
}

// cargaDe descodifica el gzip de un índice en un mapa genérico.
func cargaDe(t *testing.T, gz []byte) map[string]any {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal([]byte(descomprimido(t, gz)), &v); err != nil {
		t.Fatalf("el índice no es JSON: %v", err)
	}
	return v
}

// pagina arma un MediaContainer con totalSize y los metadatos dados.
func pagina(total int, metadatos ...string) string {
	if len(metadatos) == 0 {
		return fmt.Sprintf(`{"MediaContainer":{"totalSize":%d}}`, total)
	}
	return fmt.Sprintf(`{"MediaContainer":{"totalSize":%d,"Metadata":[%s]}}`,
		total, strings.Join(metadatos, ","))
}

// sinTotal arma un MediaContainer con size y los metadatos dados, sin
// totalSize.
func sinTotal(size int, metadatos ...string) string {
	if len(metadatos) == 0 {
		return fmt.Sprintf(`{"MediaContainer":{"size":%d}}`, size)
	}
	return fmt.Sprintf(`{"MediaContainer":{"size":%d,"Metadata":[%s]}}`,
		size, strings.Join(metadatos, ","))
}
