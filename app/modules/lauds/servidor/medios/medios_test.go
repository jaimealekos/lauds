package medios

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/sesiones"
	"lauds/modules/lauds/servidor/web"
)

// pistaEjemplo es la pista que el Plex falso sirve donde se cite.
const pistaEjemplo = `{"MediaContainer":{"size":1,"Metadata":[{"ratingKey":"123","key":"/library/metadata/123","type":"track","title":"Canción","Media":[{"id":1,"duration":200000,"bitrate":1015,"audioChannels":2,"audioCodec":"flac","container":"flac","Part":[{"id":2,"key":"/library/parts/2/1700000000/file.flac","size":25000000,"Stream":[{"id":3,"streamType":2,"codec":"flac","channels":2,"bitrate":1015,"bitDepth":24,"samplingRate":96000},{"id":4,"streamType":3,"codec":"lrc"}]}]}]}]}}`

// plexFalso es un Plex de mentira que recuerda las peticiones recibidas.
type plexFalso struct {
	manejador  func(http.ResponseWriter, *http.Request)
	servidor   *httptest.Server
	mu         sync.Mutex
	peticiones []*http.Request
}

// ServeHTTP guarda una copia de la petición y se la pasa al manejador.
func (p *plexFalso) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	copia := r.Clone(r.Context())
	copia.Body = nil
	p.mu.Lock()
	p.peticiones = append(p.peticiones, copia)
	p.mu.Unlock()
	p.manejador(w, r)
}

// contar devuelve cuántas peticiones ha recibido.
func (p *plexFalso) contar() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.peticiones)
}

// ultima devuelve la última petición recibida, o nil.
func (p *plexFalso) ultima() *http.Request {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.peticiones) == 0 {
		return nil
	}
	return p.peticiones[len(p.peticiones)-1]
}

// registroSeguro es un búfer de registro con cerrojo, para leerlo sin carreras.
type registroSeguro struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (r *registroSeguro) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.buf.Write(p)
}

func (r *registroSeguro) String() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.buf.String()
}

// entorno reúne el Plex falso, el almacén de sesiones y el enrutador montado.
type entorno struct {
	t         *testing.T
	plex      *plexFalso
	enrutador *web.Enrutador
	rutas     *Rutas
	almacen   *sesiones.Almacen
	dir       string
	registro  *registroSeguro
}

// nuevoEntorno monta el entorno común: Plex falso, sessions.json con la sesión
// de prueba y sin-servidor, cliente de Plex y rutas registradas.
func nuevoEntorno(t *testing.T, manejador func(http.ResponseWriter, *http.Request)) *entorno {
	t.Helper()
	pf := &plexFalso{manejador: manejador}
	pf.servidor = httptest.NewServer(pf)
	t.Cleanup(pf.servidor.Close)
	return montarEntorno(t, pf.servidor.URL, pf)
}

// montarEntorno monta el entorno con la base de Plex dada y captura el registro
// hasta que acabe la prueba. pf puede ser nil (por ejemplo, puerto cerrado).
func montarEntorno(t *testing.T, baseURI string, pf *plexFalso) *entorno {
	t.Helper()
	registro := &registroSeguro{}
	anterior := log.Writer()
	log.SetOutput(registro)
	t.Cleanup(func() { log.SetOutput(anterior) })

	dir := t.TempDir()
	almacen := cargarAlmacen(t, dir, map[string]*plex.Servidor{
		"sesion-de-prueba": {BaseURI: baseURI, Token: "TOKEN-SECRETO", Nombre: "Prueba", MachineID: "m1"},
		"sin-servidor":     nil,
	})
	rutas := &Rutas{Plex: plex.Nuevo("id-prueba"), Sesiones: almacen}
	e := web.NuevoEnrutador()
	rutas.Registrar(e)
	return &entorno{t: t, plex: pf, enrutador: e, rutas: rutas, almacen: almacen, dir: dir, registro: registro}
}

// cargarAlmacen escribe sessions.json con las sesiones dadas y lo carga.
func cargarAlmacen(t *testing.T, dir string, servidores map[string]*plex.Servidor) *sesiones.Almacen {
	t.Helper()
	ahora := time.Now().UnixMilli()
	conjunto := make(map[string]*sesiones.Sesion, len(servidores))
	for id, servidor := range servidores {
		conjunto[id] = &sesiones.Sesion{ID: id, CreatedAt: ahora, TouchedAt: ahora, Server: servidor}
	}
	datos, err := json.Marshal(conjunto)
	if err != nil {
		t.Fatalf("no se pudieron codificar las sesiones: %v", err)
	}
	ruta := filepath.Join(dir, "sessions.json")
	if err := os.WriteFile(ruta, datos, 0600); err != nil {
		t.Fatalf("no se pudo escribir sessions.json: %v", err)
	}
	return sesiones.Cargar(ruta)
}

// pedir atiende una petición con el enrutador y devuelve el grabador. La cookie
// vacía significa sin cabecera Cookie.
func (e *entorno) pedir(metodo, objetivo, cookie string) *httptest.ResponseRecorder {
	e.t.Helper()
	return atender(e.enrutador, metodo, objetivo, cookie)
}

// atender sirve una petición con el enrutador y devuelve el grabador.
func atender(enrutador *web.Enrutador, metodo, objetivo, cookie string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(metodo, objetivo, nil)
	if cookie != "" {
		req.Header.Set("Cookie", "gbsid="+cookie)
	}
	rec := httptest.NewRecorder()
	enrutador.Atender(rec, req)
	return rec
}

// jsonPlex responde 200 con un cuerpo JSON sin Content-Type, como Plex.
func jsonPlex(w http.ResponseWriter, cuerpo string) {
	w.Header()["Content-Type"] = nil
	w.WriteHeader(http.StatusOK)
	io.WriteString(w, cuerpo)
}

// comprobarError exige estado y cuerpo {"error": mensaje}.
func comprobarError(t *testing.T, rec *httptest.ResponseRecorder, estado int, mensaje string) {
	t.Helper()
	if rec.Code != estado {
		t.Errorf("estado = %d, se esperaba %d (cuerpo %q)", rec.Code, estado, rec.Body.String())
	}
	var cuerpo map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &cuerpo); err != nil {
		t.Fatalf("el cuerpo no es JSON: %v (%q)", err, rec.Body.String())
	}
	if cuerpo["error"] != mensaje {
		t.Errorf("error = %q, se esperaba %q", cuerpo["error"], mensaje)
	}
}

// TestRegistro comprueba qué rutas registra Registrar.
func TestRegistro(t *testing.T) {
	e := nuevoEntorno(t, func(w http.ResponseWriter, r *http.Request) { jsonPlex(w, "{}") })
	casos := []struct {
		metodo   string
		objetivo string
		esperado bool
	}{
		{"GET", "/api/tec/1", true},
		{"GET", "/api/img?p=/x", true},
		{"GET", "/api/audio?p=/x", true},
		{"GET", "/api/audio/1/2/f.flac", true},
		{"GET", "/api/track/1", true},
		{"HEAD", "/api/audio?p=/x", false},
		{"POST", "/api/img", false},
		{"GET", "/api/audio/1/2", false},
		{"GET", "/api/tec/", false},
		{"GET", "/api/track/1/2", false},
	}
	for _, caso := range casos {
		req := httptest.NewRequest(caso.metodo, caso.objetivo, nil)
		rec := httptest.NewRecorder()
		if obtenido := e.enrutador.Atender(rec, req); obtenido != caso.esperado {
			t.Errorf("Atender(%s %s) = %v, se esperaba %v", caso.metodo, caso.objetivo, obtenido, caso.esperado)
		}
	}
}

// TestSesionSinServidor comprueba el 401 de las cinco rutas, sin tocar Plex.
func TestSesionSinServidor(t *testing.T) {
	e := nuevoEntorno(t, func(w http.ResponseWriter, r *http.Request) { jsonPlex(w, "{}") })
	e.rutas.guardarTec("123", json.RawMessage("{}"))

	objetivos := []string{
		"/api/tec/123",
		"/api/img?p=//x",
		"/api/audio?p=/etc/passwd",
		"/api/audio/1/2/f.flac",
		"/api/track/123",
	}
	for _, cookie := range []string{"", "sin-servidor"} {
		for _, objetivo := range objetivos {
			rec := e.pedir("GET", objetivo, cookie)
			comprobarError(t, rec, 401, "Sesión sin servidor Plex configurado")
		}
	}
	if e.plex.contar() != 0 {
		t.Errorf("se hicieron %d peticiones a Plex, se esperaban 0", e.plex.contar())
	}
}

// TestParametro comprueba el analizador de query contra los casos de Node.
func TestParametro(t *testing.T) {
	casos := []struct {
		consulta string
		esperado string
	}{
		{"p=/a;b", "/a;b"},
		{"p=/a%zz", "/a%zz"},
		{"p=/a%", "/a%"},
		{"p=/a%2", "/a%2"},
		{"p=/a%%41", "/a%A"},
		{"p=/a+b", "/a b"},
		{"p=%2Fa%2fb", "/a/b"},
		{"p=/a=b", "/a=b"},
		{"p", ""},
		{"p=", ""},
		{"&&p=/x", "/x"},
		{"x=1&p=/a&p=/b", "/a"},
		{"%70=/x", "/x"},
		{"p%3D=/x", ""},
		{"p+=/x", ""},
		{"P=/x", ""},
		{"p=/x%C3%A9", "/x\u00e9"},
		{"p=/x%FFy", "/x\uFFFDy"},
		{"p=%EF%BB%BF/x", "\uFEFF/x"},
	}
	for _, caso := range casos {
		if obtenido := parametro(caso.consulta, "p"); obtenido != caso.esperado {
			t.Errorf("parametro(%q, \"p\") = %q, se esperaba %q", caso.consulta, obtenido, caso.esperado)
		}
	}
}

// TestImagenByteInvalido comprueba que un byte UTF-8 inválido crudo en la query
// (sin «+» ni «%») no llega tal cual a Plex: `descodificarFormulario` lo
// sustituye por U+FFFD, como en Node.
func TestImagenByteInvalido(t *testing.T) {
	e := nuevoEntorno(t, func(w http.ResponseWriter, r *http.Request) { jsonPlex(w, "{}") })
	rec := e.pedir("GET", "/api/img?p=/x\xff", "sesion-de-prueba")
	if rec.Code != 200 {
		t.Fatalf("estado = %d, se esperaba 200 (cuerpo %q)", rec.Code, rec.Body.String())
	}
	ultima := e.plex.ultima()
	if ultima == nil {
		t.Fatal("Plex no recibió ninguna petición")
	}
	if obtenido := ultima.URL.Query().Get("url"); obtenido != "/x\uFFFD" {
		t.Errorf("url = %q, se esperaba %q", obtenido, "/x\uFFFD")
	}
}
