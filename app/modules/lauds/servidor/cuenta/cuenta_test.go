package cuenta

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"

	"lauds/modules/lauds/servidor/ajustes"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/sesiones"
	"lauds/modules/lauds/servidor/version"
	"lauds/modules/lauds/servidor/web"
)

// reSetCookie es la expresión del criterio 9: la cookie de una sesión nueva.
var reSetCookie = regexp.MustCompile(`^gbsid=[A-Za-z0-9_-]{32}; Path=/; HttpOnly; SameSite=Lax; Max-Age=15552000$`)

// silenciarRegistro deja el registro en un búfer para que las pruebas puedan
// comprobar qué se avisó y qué no, y lo restaura al terminar.
func silenciarRegistro(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	anterior := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(anterior) })
	return &buf
}

// plexTVFalso es el plex.tv de las pruebas: atiende el signin y los recursos,
// cuenta las llamadas a cada uno y guarda el formulario y el token recibidos.
type plexTVFalso struct {
	servidor *httptest.Server

	mu               sync.Mutex
	signinEstado     int
	signinCuerpo     string
	recursosEstado   int
	recursosCuerpo   string
	pinEstado        int
	pinCuerpo        string
	consultaEstado   int
	consultaCuerpo   string
	usuarioEstado    int
	usuarioCuerpo    string
	signinLlamadas   int
	recursosLlamadas int
	pinLlamadas      int
	consultaLlamadas int
	usuarioLlamadas  int
	formulario       url.Values
	token            string
	tokenUsuario     string
}

// nuevoPlexTVFalso arranca el plex.tv falso con un signin 201 y unos recursos
// 200 vacíos, que es lo que casi todas las pruebas ajustan después.
func nuevoPlexTVFalso() *plexTVFalso {
	f := &plexTVFalso{
		signinEstado:   http.StatusCreated,
		recursosEstado: http.StatusOK,
		recursosCuerpo: "[]",
		pinEstado:      http.StatusCreated,
		pinCuerpo:      `{"id":7,"code":"CODIGO-PIN"}`,
		consultaEstado: http.StatusOK,
		consultaCuerpo: `{}`,
		usuarioEstado:  http.StatusOK,
		usuarioCuerpo:  `{"username":"ana","title":"Ana","email":"j@e.es","thumb":"t","uuid":"uuid-ana"}`,
	}
	f.servidor = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v2/users/signin":
			_ = r.ParseForm()
			f.mu.Lock()
			f.signinLlamadas++
			f.formulario = r.PostForm
			estado, cuerpo := f.signinEstado, f.signinCuerpo
			f.mu.Unlock()
			w.WriteHeader(estado)
			io.WriteString(w, cuerpo)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/resources":
			f.mu.Lock()
			f.recursosLlamadas++
			f.token = r.Header.Get("X-Plex-Token")
			estado, cuerpo := f.recursosEstado, f.recursosCuerpo
			f.mu.Unlock()
			w.WriteHeader(estado)
			io.WriteString(w, cuerpo)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v2/pins":
			f.mu.Lock()
			f.pinLlamadas++
			estado, cuerpo := f.pinEstado, f.pinCuerpo
			f.mu.Unlock()
			w.WriteHeader(estado)
			io.WriteString(w, cuerpo)
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/v2/pins/"):
			f.mu.Lock()
			f.consultaLlamadas++
			estado, cuerpo := f.consultaEstado, f.consultaCuerpo
			f.mu.Unlock()
			w.WriteHeader(estado)
			io.WriteString(w, cuerpo)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/user":
			f.mu.Lock()
			f.usuarioLlamadas++
			f.tokenUsuario = r.Header.Get("X-Plex-Token")
			estado, cuerpo := f.usuarioEstado, f.usuarioCuerpo
			f.mu.Unlock()
			w.WriteHeader(estado)
			io.WriteString(w, cuerpo)
		default:
			http.NotFound(w, r)
		}
	}))
	return f
}

func (f *plexTVFalso) configurarSignin(estado int, cuerpo string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.signinEstado, f.signinCuerpo = estado, cuerpo
}

func (f *plexTVFalso) configurarRecursos(estado int, cuerpo string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.recursosEstado, f.recursosCuerpo = estado, cuerpo
}

func (f *plexTVFalso) configurarPIN(estado int, cuerpo string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pinEstado, f.pinCuerpo = estado, cuerpo
}

func (f *plexTVFalso) configurarConsultaPIN(estado int, cuerpo string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.consultaEstado, f.consultaCuerpo = estado, cuerpo
}

func (f *plexTVFalso) configurarUsuario(estado int, cuerpo string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.usuarioEstado, f.usuarioCuerpo = estado, cuerpo
}

func (f *plexTVFalso) llamadas() (signin, recursos int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.signinLlamadas, f.recursosLlamadas
}

func (f *plexTVFalso) form() url.Values {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.formulario
}

func (f *plexTVFalso) tokenRecibido() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.token
}

func (f *plexTVFalso) llamadasPIN() (crear, consultar, usuario int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.pinLlamadas, f.consultaLlamadas, f.usuarioLlamadas
}

func (f *plexTVFalso) tokenDeUsuario() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.tokenUsuario
}

// plexFalso es el Plex de la casa. Guarda los caminos y los tokens recibidos y
// responde con la función que cada prueba le ponga.
type plexFalso struct {
	servidor *httptest.Server

	mu        sync.Mutex
	caminos   []string
	tokens    []string
	responder func(w http.ResponseWriter, r *http.Request)
}

func nuevoPlexFalso() *plexFalso {
	f := &plexFalso{}
	f.servidor = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.caminos = append(f.caminos, r.URL.Path)
		f.tokens = append(f.tokens, r.Header.Get("X-Plex-Token"))
		responder := f.responder
		f.mu.Unlock()
		if responder == nil {
			http.NotFound(w, r)
			return
		}
		responder(w, r)
	}))
	return f
}

func (f *plexFalso) responderCon(responder func(w http.ResponseWriter, r *http.Request)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.responder = responder
}

func (f *plexFalso) recibido() (caminos, tokens []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.caminos...), append([]string(nil), f.tokens...)
}

// entorno reúne el Plex falso, el plex.tv falso, el almacén de sesiones, el de
// ajustes y el enrutador con las rutas ya registradas.
type entorno struct {
	t *testing.T

	plexTV  *plexTVFalso
	plex    *plexFalso
	cliente *plex.Cliente

	almacen     *sesiones.Almacen
	ajustes     *ajustes.Almacen
	propietario *Propietario
	rutas       *Rutas
	router      *web.Enrutador

	dir         string
	rutaAjustes string
	registro    *bytes.Buffer
}

func nuevoEntorno(t *testing.T) *entorno {
	t.Helper()
	dir := t.TempDir()
	ent := &entorno{
		t:        t,
		plexTV:   nuevoPlexTVFalso(),
		plex:     nuevoPlexFalso(),
		dir:      dir,
		registro: silenciarRegistro(t),
	}
	ent.cliente = plex.Nuevo("id-prueba")
	ent.cliente.PlexTV = ent.plexTV.servidor.URL
	ent.almacen = sesiones.Cargar(filepath.Join(dir, "sessions.json"))
	ent.rutaAjustes = filepath.Join(dir, "ajustes.json")
	ent.ajustes = ajustes.NuevoAlmacen(ent.rutaAjustes, ajustes.PorDefecto())
	propietario, err := CargarPropietario(filepath.Join(dir, FicheroPropietario))
	if err != nil {
		t.Fatalf("CargarPropietario: %v", err)
	}
	ent.propietario = propietario
	ent.rutas = &Rutas{
		Plex:        ent.cliente,
		Sesiones:    ent.almacen,
		Ajustes:     ent.ajustes,
		Propietario: ent.propietario,
	}
	ent.router = web.NuevoEnrutador()
	ent.rutas.Registrar(ent.router)

	t.Cleanup(func() {
		ent.plex.servidor.Close()
		ent.plexTV.servidor.Close()
		if strings.Contains(ent.registro.String(), "SECRET") {
			t.Errorf("el registro nombra un secreto: %q", ent.registro.String())
		}
	})
	return ent
}

// peticion describe qué se pide en una prueba.
type peticion struct {
	metodo string
	ruta   string
	cuerpo string
	cookie string
	sinXGB bool
}

// respuesta es lo que se lee de una respuesta atendida.
type respuesta struct {
	estado int
	cuerpo []byte
	cookie string
}

// pedir atiende una petición con el enrutador y devuelve su respuesta. Exige
// que la ruta haya casado y que el cuerpo no lleve ningún secreto.
func (ent *entorno) pedir(p peticion) respuesta {
	ent.t.Helper()
	var cuerpo io.Reader
	if p.cuerpo != "" {
		cuerpo = strings.NewReader(p.cuerpo)
	}
	r := httptest.NewRequest(p.metodo, p.ruta, cuerpo)
	if !p.sinXGB && p.metodo != http.MethodGet && p.metodo != http.MethodHead {
		r.Header.Set("X-GB", "1")
	}
	if p.cookie != "" {
		r.Header.Set("Cookie", "gbsid="+p.cookie)
	}
	rr := httptest.NewRecorder()
	if !ent.router.Atender(rr, r) {
		ent.t.Fatalf("%s %s no fue atendida", p.metodo, p.ruta)
	}
	res := rr.Result()
	datos, err := io.ReadAll(res.Body)
	if err != nil {
		ent.t.Fatalf("no se pudo leer la respuesta: %v", err)
	}
	if bytes.Contains(datos, []byte("SECRET")) {
		ent.t.Errorf("la respuesta lleva un secreto: %s", datos)
	}
	return respuesta{estado: res.StatusCode, cuerpo: datos, cookie: res.Header.Get("Set-Cookie")}
}

// noAtendida comprueba que el enrutador no casa la petición y no escribe nada.
func (ent *entorno) noAtendida(metodo, ruta string) {
	ent.t.Helper()
	r := httptest.NewRequest(metodo, ruta, nil)
	rr := httptest.NewRecorder()
	if ent.router.Atender(rr, r) {
		ent.t.Errorf("%s %s fue atendida; no debería", metodo, ruta)
	}
	if rr.Body.Len() != 0 || len(rr.Header()) != 0 {
		ent.t.Errorf("%s %s escribió algo: cuerpo %q, cabeceras %v", metodo, ruta, rr.Body.String(), rr.Header())
	}
}

// nuevaSesion prepara una sesión y devuelve su identificador.
func (ent *entorno) nuevaSesion(campos func(*sesiones.Sesion)) string {
	ent.t.Helper()
	s := ent.almacen.Asegurar(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	if campos != nil && !ent.almacen.Actualizar(s.ID, campos) {
		ent.t.Fatal("no se pudo actualizar la sesión preparada")
	}
	return s.ID
}

// sesionDueno prepara una sesión con la cuenta propietaria de las pruebas y le
// aplica campos después. Es la sesión que exige manualUri desde que la
// instalación se ata a una cuenta.
func (ent *entorno) sesionDueno(campos func(*sesiones.Sesion)) string {
	ent.t.Helper()
	if err := ent.propietario.Admitir(uuidDePrueba, "ana"); err != nil {
		ent.t.Fatalf("Admitir la cuenta de prueba: %v", err)
	}
	return ent.nuevaSesion(func(s *sesiones.Sesion) {
		s.User = &sesiones.Usuario{Username: "ana", Email: "j@e.es", Thumb: "t", UUID: uuidDePrueba}
		if campos != nil {
			campos(s)
		}
	})
}

// guardada devuelve la sesión tal y como está en el almacén.
func (ent *entorno) guardada(id string) (sesiones.Sesion, bool) {
	ent.t.Helper()
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Cookie", "gbsid="+id)
	return ent.almacen.Obtener(r)
}

// comprobarJSON compara la respuesta con el JSON esperado, ya analizados.
func comprobarJSON(t *testing.T, r respuesta, esperado string) {
	t.Helper()
	var obtenido, deseado any
	if err := json.Unmarshal(r.cuerpo, &obtenido); err != nil {
		t.Fatalf("la respuesta no es JSON: %q", r.cuerpo)
	}
	if err := json.Unmarshal([]byte(esperado), &deseado); err != nil {
		t.Fatalf("lo esperado no es JSON: %v", err)
	}
	if !reflect.DeepEqual(obtenido, deseado) {
		t.Errorf("respuesta = %s\nse esperaba = %s", r.cuerpo, esperado)
	}
}

// comprobarError comprueba estado y cuerpo {"error":"m"}.
func comprobarError(t *testing.T, r respuesta, estado int, mensaje string) {
	t.Helper()
	if r.estado != estado {
		t.Errorf("estado = %d, se esperaba %d (cuerpo %s)", r.estado, estado, r.cuerpo)
	}
	comprobarJSON(t, r, `{"error":`+jsonDeTexto(mensaje)+`}`)
}

// jsonDeTexto codifica un texto como cadena JSON.
func jsonDeTexto(s string) string {
	datos, _ := json.Marshal(s)
	return string(datos)
}

// idDeCookie saca el identificador de una Set-Cookie de sesión.
func idDeCookie(t *testing.T, cookie string) string {
	t.Helper()
	if !strings.HasPrefix(cookie, "gbsid=") {
		t.Fatalf("Set-Cookie inesperada: %q", cookie)
	}
	resto := cookie[len("gbsid="):]
	if i := strings.IndexByte(resto, ';'); i >= 0 {
		resto = resto[:i]
	}
	return resto
}

// cookiesDeNode es el signin del criterio 2 y los recursos con el servidor NAS,
// el Móvil (que no ofrece server) y el Amigo.
const (
	uuidDePrueba      = "uuid-ana"
	signinCriterio2   = `{"authToken":"TOKEN-SECRETO","username":"ana","title":"Ana","email":"j@e.es","thumb":"https://plex.tv/t.png","uuid":"uuid-ana"}`
	recursosCriterio2 = `[` +
		`{"name":"NAS","clientIdentifier":"maquina-1","provides":"server","owned":true,` +
		`"product":"Plex Media Server","platform":"Linux","publicAddress":"1.2.3.4","accessToken":"ACCESO-SECRETO",` +
		`"connections":[{"protocol":"http","address":"192.168.1.10","port":32400,"uri":"http://192.168.1.10:32400","local":true,"relay":false,"IPv6":false}]},` +
		`{"name":"Móvil","clientIdentifier":"movil-1","provides":"client,player","owned":true,` +
		`"product":"Plex for Android","platform":"Android","publicAddress":"1.2.3.4","accessToken":"MOVIL-SECRETO","connections":[]},` +
		`{"name":"Amigo","clientIdentifier":"amigo-1","provides":"server,player","owned":false,` +
		`"product":"Plex Media Server","platform":"Windows","publicAddress":"5.6.7.8","accessToken":"AMIGO-SECRETO"}]`
)

// TestRutasRegistradas cubre el criterio 1.
func TestRutasRegistradas(t *testing.T) {
	ent := nuevoEntorno(t)
	aceptadas := []peticion{
		{metodo: http.MethodPost, ruta: "/api/auth/signin"},
		{metodo: http.MethodPost, ruta: "/api/auth/server"},
		{metodo: http.MethodPost, ruta: "/api/auth/signout"},
		{metodo: http.MethodPost, ruta: "/api/auth/pin"},
		{metodo: http.MethodGet, ruta: "/api/auth/pin"},
		{metodo: http.MethodGet, ruta: "/api/meta"},
		{metodo: http.MethodGet, ruta: "/api/ajustes"},
		{metodo: http.MethodPut, ruta: "/api/ajustes"},
	}
	for _, p := range aceptadas {
		ent.pedir(p)
	}
	ent.noAtendida(http.MethodGet, "/api/auth/signin")
	ent.noAtendida(http.MethodHead, "/api/meta")
	ent.noAtendida(http.MethodDelete, "/api/ajustes")
}

// TestSigninCorrecto cubre el criterio 2.
func TestSigninCorrecto(t *testing.T) {
	ent := nuevoEntorno(t)
	ent.plexTV.configurarSignin(http.StatusCreated, signinCriterio2)
	ent.plexTV.configurarRecursos(http.StatusOK, recursosCriterio2)
	id := ent.nuevaSesion(nil)

	r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/signin",
		cookie: id, cuerpo: `{"login":"ana","password":"clave"}`})
	if r.estado != http.StatusOK {
		t.Fatalf("estado = %d, se esperaba 200 (cuerpo %s)", r.estado, r.cuerpo)
	}
	comprobarJSON(t, r, `{"ok":true,`+
		`"user":{"username":"ana","email":"j@e.es","thumb":"https://plex.tv/t.png","uuid":"uuid-ana"},`+
		`"servers":[`+
		`{"name":"NAS","clientIdentifier":"maquina-1","owned":true,"product":"Plex Media Server",`+
		`"platform":"Linux","publicAddress":"1.2.3.4","connections":[{"uri":"http://192.168.1.10:32400",`+
		`"local":true,"relay":false,"address":"192.168.1.10","port":32400}]},`+
		`{"name":"Amigo","clientIdentifier":"amigo-1","owned":false,"product":"Plex Media Server",`+
		`"platform":"Windows","publicAddress":"5.6.7.8","connections":[]}]}`)

	if ent.plexTV.tokenRecibido() != "TOKEN-SECRETO" {
		t.Errorf("X-Plex-Token = %q, se esperaba TOKEN-SECRETO", ent.plexTV.tokenRecibido())
	}

	s, ok := ent.guardada(id)
	if !ok {
		t.Fatal("no se encontró la sesión")
	}
	if s.Server != nil {
		t.Errorf("Server = %+v, se esperaba nil", s.Server)
	}
	if s.AccountToken != "" {
		t.Errorf("AccountToken = %q, se esperaba vacío", s.AccountToken)
	}
	if s.PendingToken != "TOKEN-SECRETO" {
		t.Errorf("PendingToken = %q", s.PendingToken)
	}
	usuarioEsperado := &sesiones.Usuario{Username: "ana", Email: "j@e.es", Thumb: "https://plex.tv/t.png", UUID: "uuid-ana"}
	if !reflect.DeepEqual(s.User, usuarioEsperado) {
		t.Errorf("User = %+v, se esperaba %+v", s.User, usuarioEsperado)
	}
	pendientesEsperados := []sesiones.Pendiente{
		{Name: "NAS", ClientIdentifier: "maquina-1", AccessToken: "ACCESO-SECRETO",
			Connections: []plex.Conexion{{URI: "http://192.168.1.10:32400", Local: true,
				Protocol: "http", Address: "192.168.1.10", Port: 32400}}},
		{Name: "Amigo", ClientIdentifier: "amigo-1", AccessToken: "AMIGO-SECRETO",
			Connections: []plex.Conexion{}},
	}
	if !reflect.DeepEqual(s.PendingServers, pendientesEsperados) {
		t.Errorf("PendingServers = %+v\nse esperaba    = %+v", s.PendingServers, pendientesEsperados)
	}

	if err := ent.almacen.Guardar(); err != nil {
		t.Fatalf("Guardar devolvió error: %v", err)
	}
	datos, err := os.ReadFile(filepath.Join(ent.dir, "sessions.json"))
	if err != nil {
		t.Fatalf("no se pudo leer sessions.json: %v", err)
	}
	if !bytes.Contains(datos, []byte(`"connections":[]`)) {
		t.Errorf("sessions.json no contiene \"connections\":[]: %s", datos)
	}
	if bytes.Contains(datos, []byte(`"connections":null`)) {
		t.Errorf("sessions.json contiene \"connections\":null: %s", datos)
	}
}

// TestPropietarioPorRutas cubre los criterios 1, 2 y 3: la primera cuenta fija
// el dueño, la misma vuelve a entrar y otra recibe 403 por las dos vías.
func TestPropietarioPorRutas(t *testing.T) {
	t.Run("la primera cuenta escribe el fichero", func(t *testing.T) {
		ent := nuevoEntorno(t)
		ent.plexTV.configurarSignin(http.StatusCreated, signinCriterio2)
		ent.plexTV.configurarRecursos(http.StatusOK, `[]`)

		r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/signin",
			cuerpo: `{"login":"ana","password":"clave"}`})
		if r.estado != http.StatusOK {
			t.Fatalf("signin: estado %d (cuerpo %s)", r.estado, r.cuerpo)
		}
		var guardado struct {
			UUID string `json:"uuid"`
		}
		datos, err := os.ReadFile(filepath.Join(ent.dir, FicheroPropietario))
		if err != nil {
			t.Fatalf("no se creó propietario.json: %v", err)
		}
		if err := json.Unmarshal(datos, &guardado); err != nil {
			t.Fatalf("propietario.json no es JSON: %v", err)
		}
		if guardado.UUID != uuidDePrueba {
			t.Errorf("uuid = %q, se esperaba %q", guardado.UUID, uuidDePrueba)
		}

		r = ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/signin",
			cuerpo: `{"login":"ana","password":"clave"}`})
		if r.estado != http.StatusOK {
			t.Errorf("la misma cuenta no volvió a entrar: estado %d (cuerpo %s)", r.estado, r.cuerpo)
		}
	})

	t.Run("otra cuenta por contraseña", func(t *testing.T) {
		ent := nuevoEntorno(t)
		ent.plexTV.configurarSignin(http.StatusCreated, signinCriterio2)
		ent.plexTV.configurarRecursos(http.StatusOK, `[]`)
		ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/signin",
			cuerpo: `{"login":"ana","password":"clave"}`})

		ent.plexTV.configurarSignin(http.StatusCreated,
			`{"authToken":"OTRO-SECRETO","username":"bea","uuid":"uuid-otra"}`)
		id := ent.nuevaSesion(nil)
		r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/signin",
			cookie: id, cuerpo: `{"login":"bea","password":"clave"}`})
		comprobarError(t, r, http.StatusForbidden, mensajeOtraCuenta)

		s, _ := ent.guardada(id)
		if s.PendingToken != "" || s.User != nil {
			t.Errorf("la cuenta ajena dejó sesión: PendingToken = %q, User = %+v", s.PendingToken, s.User)
		}
	})

	t.Run("otra cuenta por PIN", func(t *testing.T) {
		ent := nuevoEntorno(t)
		ent.plexTV.configurarSignin(http.StatusCreated, signinCriterio2)
		ent.plexTV.configurarRecursos(http.StatusOK, `[]`)
		ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/signin",
			cuerpo: `{"login":"ana","password":"clave"}`})

		ent.plexTV.configurarUsuario(http.StatusOK,
			`{"username":"bea","email":"b@e.es","thumb":"tb","uuid":"uuid-otra"}`)
		ent.plexTV.configurarConsultaPIN(http.StatusOK, `{"authToken":"OTRO-PIN"}`)
		id := ent.nuevaSesion(nil)
		ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/pin", cookie: id})
		r := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/auth/pin", cookie: id})
		comprobarError(t, r, http.StatusForbidden, mensajeOtraCuenta)

		s, _ := ent.guardada(id)
		if s.PendingToken != "" || s.User != nil || s.PendingPIN != nil {
			t.Errorf("la cuenta ajena dejó sesión: PendingToken = %q, User = %+v, PendingPIN = %+v",
				s.PendingToken, s.User, s.PendingPIN)
		}
	})
}

// TestSigninSinServidores cubre el criterio 3.
func TestSigninSinServidores(t *testing.T) {
	ent := nuevoEntorno(t)
	ent.plexTV.configurarSignin(http.StatusOK, `{"authToken":"TOKEN-SECRETO","username":"","title":"Ana","uuid":"uuid-ana"}`)
	ent.plexTV.configurarRecursos(http.StatusOK, `[]`)
	id := ent.nuevaSesion(nil)

	r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/signin",
		cookie: id, cuerpo: `{"login":"ana","password":"clave"}`})
	comprobarJSON(t, r, `{"ok":true,"user":{"username":"Ana","email":"","thumb":"","uuid":"uuid-ana"},"servers":[]}`)

	s, ok := ent.guardada(id)
	if !ok {
		t.Fatal("no se encontró la sesión")
	}
	if s.PendingServers == nil || len(s.PendingServers) != 0 {
		t.Fatalf("PendingServers = %#v, se esperaba una lista vacía no nil", s.PendingServers)
	}

	r2 := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/server",
		cookie: id, cuerpo: `{"clientIdentifier":"maquina-1"}`})
	comprobarError(t, r2, http.StatusNotFound, "Servidor no encontrado")
}

// TestSigninFormulario cubre el criterio 4.
func TestSigninFormulario(t *testing.T) {
	ent := nuevoEntorno(t)
	ent.plexTV.configurarSignin(http.StatusCreated, signinCriterio2)
	ent.plexTV.configurarRecursos(http.StatusOK, `[]`)
	id := ent.nuevaSesion(nil)

	ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/signin",
		cookie: id, cuerpo: `{"login":"ana","password":"clave","code":"123456"}`})
	form := ent.plexTV.form()
	if form.Get("login") != "ana" || form.Get("password") != "clave" || form.Get("rememberMe") != "true" {
		t.Errorf("formulario = %v", form)
	}
	if form.Get("verificationCode") != "123456" {
		t.Errorf("verificationCode = %q, se esperaba 123456", form.Get("verificationCode"))
	}

	ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/signin",
		cookie: id, cuerpo: `{"login":"ana","password":"clave","code":""}`})
	if _, hay := ent.plexTV.form()["verificationCode"]; hay {
		t.Errorf("con code vacío, verificationCode = %q", ent.plexTV.form().Get("verificationCode"))
	}

	ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/signin",
		cookie: id, cuerpo: `{"login":"ana","password":"clave"}`})
	if _, hay := ent.plexTV.form()["verificationCode"]; hay {
		t.Errorf("sin code, verificationCode = %q", ent.plexTV.form().Get("verificationCode"))
	}
}

// TestSigninNecesita2FA cubre el criterio 5.
func TestSigninNecesita2FA(t *testing.T) {
	ent := nuevoEntorno(t)
	ent.plexTV.configurarSignin(http.StatusUnauthorized,
		`{"errors":[{"code":1029,"message":"Please enter the verification code"}]}`)
	id := ent.nuevaSesion(nil)

	r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/signin",
		cookie: id, cuerpo: `{"login":"ana","password":"clave"}`})
	comprobarJSON(t, r, `{"error":"Introduce el código de verificación (2FA)","needs2fa":true}`)

	if _, recursos := ent.plexTV.llamadas(); recursos != 0 {
		t.Errorf("recursos llamados %d veces, se esperaba 0", recursos)
	}
	s, _ := ent.guardada(id)
	if s.PendingToken != "" || s.User != nil {
		t.Errorf("la sesión cambió: PendingToken = %q, User = %+v", s.PendingToken, s.User)
	}
}

// TestSigninCredenciales cubre el criterio 6.
func TestSigninCredenciales(t *testing.T) {
	t.Run("401 de plex.tv", func(t *testing.T) {
		ent := nuevoEntorno(t)
		ent.plexTV.configurarSignin(http.StatusUnauthorized,
			`{"errors":[{"message":"Invalid email, username, or password."}]}`)
		id := ent.nuevaSesion(nil)

		r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/signin",
			cookie: id, cuerpo: `{"login":"ana","password":"clave"}`})
		comprobarJSON(t, r, `{"error":"Invalid email, username, or password."}`)

		if _, recursos := ent.plexTV.llamadas(); recursos != 0 {
			t.Errorf("recursos llamados %d veces, se esperaba 0", recursos)
		}
		s, _ := ent.guardada(id)
		if s.PendingToken != "" || s.User != nil {
			t.Errorf("la sesión cambió: PendingToken = %q, User = %+v", s.PendingToken, s.User)
		}
	})

	t.Run("puerto cerrado", func(t *testing.T) {
		ent := nuevoEntorno(t)
		caido := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		base := caido.URL
		caido.Close()
		ent.cliente.PlexTV = base
		id := ent.nuevaSesion(nil)

		r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/signin",
			cookie: id, cuerpo: `{"login":"ana","password":"clave"}`})
		comprobarError(t, r, http.StatusBadGateway, "No se pudo conectar con plex.tv")

		s, _ := ent.guardada(id)
		if s.PendingToken != "" || s.User != nil {
			t.Errorf("la sesión cambió: PendingToken = %q, User = %+v", s.PendingToken, s.User)
		}
	})
}

// TestSigninRecursosFallan cubre el criterio 7.
func TestSigninRecursosFallan(t *testing.T) {
	casos := []struct {
		nombre string
		estado int
		cuerpo string
		salida int
		texto  string
	}{
		{"500", http.StatusInternalServerError, ``, http.StatusInternalServerError, "No se pudo obtener la lista de servidores"},
		{"no es JSON", http.StatusOK, `{mal`, http.StatusBadGateway, "Respuesta de plex.tv no es JSON"},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			ent := nuevoEntorno(t)
			ent.plexTV.configurarSignin(http.StatusCreated, signinCriterio2)
			ent.plexTV.configurarRecursos(caso.estado, caso.cuerpo)
			id := ent.nuevaSesion(func(s *sesiones.Sesion) {
				s.PendingServers = []sesiones.Pendiente{{Name: "Viejo", ClientIdentifier: "viejo-1"}}
			})

			r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/signin",
				cookie: id, cuerpo: `{"login":"ana","password":"clave"}`})
			comprobarError(t, r, caso.salida, caso.texto)

			s, _ := ent.guardada(id)
			usuarioEsperado := &sesiones.Usuario{Username: "ana", Email: "j@e.es", Thumb: "https://plex.tv/t.png", UUID: "uuid-ana"}
			if s.PendingToken != "TOKEN-SECRETO" || !reflect.DeepEqual(s.User, usuarioEsperado) {
				t.Errorf("la sesión cambió: PendingToken = %q, User = %+v", s.PendingToken, s.User)
			}
			viejo := []sesiones.Pendiente{{Name: "Viejo", ClientIdentifier: "viejo-1"}}
			if !reflect.DeepEqual(s.PendingServers, viejo) {
				t.Errorf("PendingServers = %+v, se esperaba %+v", s.PendingServers, viejo)
			}
		})
	}
}

// TestSigninCuerpos cubre el criterio 8.
func TestSigninCuerpos(t *testing.T) {
	invalidos := []string{`null`, `[]`, `5`, `"x"`, `true`, `{"login":5,"password":"p"}`, `{mal`}
	faltan := []string{``, `{}`, `{"login":"u"}`, `{"login":"u","password":""}`, `{"login":null,"password":"p"}`}

	ent := nuevoEntorno(t)
	id := ent.nuevaSesion(nil)
	for _, cuerpo := range invalidos {
		r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/signin", cookie: id, cuerpo: cuerpo})
		comprobarError(t, r, http.StatusBadRequest, "JSON inválido")
	}
	for _, cuerpo := range faltan {
		r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/signin", cookie: id, cuerpo: cuerpo})
		comprobarError(t, r, http.StatusBadRequest, "Faltan usuario o contraseña")
	}

	for _, cuerpo := range []string{`null`, `{"manualUri":5}`} {
		r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/server", cookie: id, cuerpo: cuerpo})
		comprobarError(t, r, http.StatusBadRequest, "JSON inválido")
	}

	if s, recursos := ent.plexTV.llamadas(); s != 0 || recursos != 0 {
		t.Errorf("plex.tv recibió signin=%d recursos=%d, se esperaba ninguno", s, recursos)
	}
}

// TestCookies cubre el criterio 9.
func TestCookies(t *testing.T) {
	t.Run("sin cookie se crea sesión", func(t *testing.T) {
		ent := nuevoEntorno(t)
		r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/signin", cuerpo: `{}`})
		comprobarError(t, r, http.StatusBadRequest, "Faltan usuario o contraseña")
		if !reSetCookie.MatchString(r.cookie) {
			t.Errorf("Set-Cookie = %q, no casa con la expresión", r.cookie)
		}
		if _, ok := ent.guardada(idDeCookie(t, r.cookie)); !ok {
			t.Error("la sesión de la cookie nueva no está en el almacén")
		}

		r = ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/server", cuerpo: `{}`})
		comprobarError(t, r, http.StatusUnauthorized, "Primero inicia sesión")
		if !reSetCookie.MatchString(r.cookie) {
			t.Errorf("Set-Cookie = %q, no casa con la expresión", r.cookie)
		}

		r = ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/meta"})
		if r.estado != http.StatusOK || r.cookie != "" {
			t.Errorf("meta = estado %d, Set-Cookie %q: no debe crear sesión", r.estado, r.cookie)
		}
	})

	t.Run("con cookie no se repite", func(t *testing.T) {
		ent := nuevoEntorno(t)
		id := ent.nuevaSesion(nil)

		r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/signin", cookie: id, cuerpo: `{}`})
		if r.cookie != "" {
			t.Errorf("signin puso Set-Cookie: %q", r.cookie)
		}
		r = ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/server", cookie: id, cuerpo: `{}`})
		if r.cookie != "" {
			t.Errorf("server puso Set-Cookie: %q", r.cookie)
		}
		r = ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/meta", cookie: id})
		if r.cookie != "" {
			t.Errorf("meta puso Set-Cookie: %q", r.cookie)
		}
	})

	t.Run("sin X-GB no se crea sesión", func(t *testing.T) {
		ent := nuevoEntorno(t)
		r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/signin", cuerpo: `{}`, sinXGB: true})
		comprobarError(t, r, http.StatusForbidden, "Falta cabecera X-GB")
		if r.cookie != "" {
			t.Errorf("Set-Cookie = %q, no debería ponerse", r.cookie)
		}
		if s, _ := ent.plexTV.llamadas(); s != 0 {
			t.Errorf("plex.tv recibió %d signins, se esperaba ninguno", s)
		}
	})
}

// respuestaFija responde siempre el mismo estado y cuerpo.
func respuestaFija(estado int, cuerpo string) func(w http.ResponseWriter, r *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(estado)
		io.WriteString(w, cuerpo)
	}
}

// responderPorSufijo responde con la primera entrada cuya clave sea sufijo del
// camino; sin ninguna, 404. Es un http.HandlerFunc, no un ServeMux: con //identity
// un ServeMux respondería una redirección.
func responderPorSufijo(respuestas map[string]func(w http.ResponseWriter, r *http.Request)) func(w http.ResponseWriter, r *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		for sufijo, responder := range respuestas {
			if strings.HasSuffix(r.URL.Path, sufijo) {
				responder(w, r)
				return
			}
		}
		http.NotFound(w, r)
	}
}

// hostDe saca host:puerto de la URL de un httptest.Server.
func hostDe(t *testing.T, servidor *httptest.Server) string {
	t.Helper()
	u, err := url.Parse(servidor.URL)
	if err != nil {
		t.Fatalf("URL del falso no válida: %v", err)
	}
	return u.Host
}

// pendientesDeViejo es el PendingServers con el que arrancan varias pruebas.
func pendientesDeViejo() []sesiones.Pendiente {
	return []sesiones.Pendiente{{Name: "Viejo", ClientIdentifier: "viejo-1"}}
}

// comprobarIntacta exige que la sesión siga sin servidor elegido y con el
// PendingToken y el PendingServers indicados, sin AccountToken.
func comprobarIntacta(t *testing.T, ent *entorno, id, pendingToken string, pendingServers []sesiones.Pendiente) {
	t.Helper()
	s, ok := ent.guardada(id)
	if !ok {
		t.Fatalf("no se encontró la sesión %q", id)
	}
	if s.Server != nil {
		t.Errorf("Server = %+v, se esperaba nil", s.Server)
	}
	if s.AccountToken != "" || s.PendingToken != pendingToken ||
		!reflect.DeepEqual(s.PendingServers, pendingServers) {
		t.Errorf("sesión = AccountToken %q, PendingToken %q, PendingServers %+v",
			s.AccountToken, s.PendingToken, s.PendingServers)
	}
}

// TestManualAntesDePlex cubre el criterio 10.
func TestManualAntesDePlex(t *testing.T) {
	ent := nuevoEntorno(t)
	ent.plex.responderCon(responderPorSufijo(map[string]func(http.ResponseWriter, *http.Request){
		"/library/sections": respuestaFija(http.StatusOK, `{"MediaContainer":{"size":0}}`),
		"/identity":         respuestaFija(http.StatusOK, `{"MediaContainer":{"size":0,"machineIdentifier":"m"}}`),
	}))

	idSinToken := ent.nuevaSesion(nil)
	r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/server",
		cookie: idSinToken, cuerpo: `{"manualUri":"http://127.0.0.1:1"}`})
	comprobarError(t, r, http.StatusUnauthorized, "Primero inicia sesión")
	comprobarIntacta(t, ent, idSinToken, "", nil)

	// Con token pero sin cuenta verificada tampoco: el token solo existe tras
	// Admitir, así que una sesión antigua no puede saltarse la guarda.
	idConTokenSinCuenta := ent.nuevaSesion(func(s *sesiones.Sesion) { s.PendingToken = "TOKEN-SECRETO" })
	r = ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/server",
		cookie: idConTokenSinCuenta, cuerpo: `{"manualUri":"http://127.0.0.1:1"}`})
	comprobarError(t, r, http.StatusUnauthorized, "Primero inicia sesión")
	comprobarIntacta(t, ent, idConTokenSinCuenta, "TOKEN-SECRETO", nil)

	idConOtraCuenta := ent.nuevaSesion(func(s *sesiones.Sesion) {
		s.PendingToken = "TOKEN-SECRETO"
		s.User = &sesiones.Usuario{Username: "bea", UUID: "uuid-otra"}
	})
	r = ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/server",
		cookie: idConOtraCuenta, cuerpo: `{"manualUri":"http://127.0.0.1:1"}`})
	comprobarError(t, r, http.StatusUnauthorized, "Primero inicia sesión")
	comprobarIntacta(t, ent, idConOtraCuenta, "TOKEN-SECRETO", nil)

	idConToken := ent.sesionDueno(func(s *sesiones.Sesion) { s.PendingToken = "TOKEN-SECRETO" })
	for _, cuerpo := range []string{
		`{"manualUri":"ftp://x"}`,
		`{"manualUri":" http://x"}`,
		`{"manualUri":"http\u017f://x"}`,
	} {
		r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/server", cookie: idConToken, cuerpo: cuerpo})
		comprobarError(t, r, http.StatusBadRequest, "La URL debe empezar por http:// o https://")
		comprobarIntacta(t, ent, idConToken, "TOKEN-SECRETO", nil)
	}

	if caminos, _ := ent.plex.recibido(); len(caminos) != 0 {
		t.Errorf("se habló con Plex: %v", caminos)
	}
}

// TestManualCorrecto cubre el criterio 11.
func TestManualCorrecto(t *testing.T) {
	ent := nuevoEntorno(t)
	ent.plex.responderCon(responderPorSufijo(map[string]func(http.ResponseWriter, *http.Request){
		"/library/sections": respuestaFija(http.StatusOK, `{"MediaContainer":{"size":0}}`),
		"/identity":         respuestaFija(http.StatusOK, `{"MediaContainer":{"size":0,"machineIdentifier":"maquina-manual"}}`),
	}))
	host := hostDe(t, ent.plex.servidor)
	cuerpo := `{"manualUri":"HTTP://` + host + `//"}`

	id := ent.sesionDueno(func(s *sesiones.Sesion) {
		s.PendingToken = "TOKEN-SECRETO"
		s.PendingServers = pendientesDeViejo()
	})
	r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/server", cookie: id, cuerpo: cuerpo})
	comprobarJSON(t, r, `{"ok":true,"server":{"name":"Servidor manual","machineId":"maquina-manual"}}`)

	caminos, tokens := ent.plex.recibido()
	if !reflect.DeepEqual(caminos, []string{"/library/sections", "/identity"}) {
		t.Errorf("caminos = %v", caminos)
	}
	if !reflect.DeepEqual(tokens, []string{"TOKEN-SECRETO", "TOKEN-SECRETO"}) {
		t.Errorf("tokens = %v", tokens)
	}

	s, _ := ent.guardada(id)
	esperado := &plex.Servidor{BaseURI: "HTTP://" + host, Token: "TOKEN-SECRETO",
		Nombre: "Servidor manual", MachineID: "maquina-manual"}
	if s.AccountToken != "TOKEN-SECRETO" || s.PendingToken != "TOKEN-SECRETO" || s.PendingServers != nil {
		t.Errorf("sesión = AccountToken %q, PendingToken %q, PendingServers %+v",
			s.AccountToken, s.PendingToken, s.PendingServers)
	}
	if !reflect.DeepEqual(s.Server, esperado) {
		t.Errorf("Server = %+v, se esperaba %+v", s.Server, esperado)
	}

	t.Run("manualToken manda", func(t *testing.T) {
		id := ent.sesionDueno(func(s *sesiones.Sesion) { s.PendingToken = "TOKEN-SECRETO" })
		r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/server", cookie: id,
			cuerpo: `{"manualUri":"HTTP://` + host + `//","manualToken":"MANUAL-SECRETO"}`})
		comprobarJSON(t, r, `{"ok":true,"server":{"name":"Servidor manual","machineId":"maquina-manual"}}`)
		_, tokens := ent.plex.recibido()
		if tokens[len(tokens)-1] != "MANUAL-SECRETO" {
			t.Errorf("token = %q, se esperaba MANUAL-SECRETO", tokens[len(tokens)-1])
		}
		s, _ := ent.guardada(id)
		if s.Server == nil || s.Server.Token != "MANUAL-SECRETO" || s.AccountToken != "TOKEN-SECRETO" {
			t.Errorf("sesión = Server %+v, AccountToken %q", s.Server, s.AccountToken)
		}
	})

	t.Run("manualToken sin sesión verificada", func(t *testing.T) {
		id := ent.nuevaSesion(nil)
		r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/server", cookie: id,
			cuerpo: `{"manualUri":"HTTP://` + host + `//","manualToken":"MANUAL-SECRETO"}`})
		comprobarError(t, r, http.StatusUnauthorized, "Primero inicia sesión")
		comprobarIntacta(t, ent, id, "", nil)
	})
}

// TestManualFallos cubre el criterio 12.
func TestManualFallos(t *testing.T) {
	casos := []struct {
		nombre   string
		responde map[string]func(http.ResponseWriter, *http.Request)
		salida   int
		texto    string
	}{
		{"401", map[string]func(http.ResponseWriter, *http.Request){
			"/library/sections": respuestaFija(http.StatusUnauthorized, ``),
		}, http.StatusUnauthorized, "Ese servidor no acepta tu cuenta"},
		{"500", map[string]func(http.ResponseWriter, *http.Request){
			"/library/sections": respuestaFija(http.StatusInternalServerError, ``),
		}, http.StatusBadGateway, "No se pudo conectar con esa URL"},
		{"identity size 0", map[string]func(http.ResponseWriter, *http.Request){
			"/library/sections": respuestaFija(http.StatusOK, `{"MediaContainer":{"size":0}}`),
			"/identity":         respuestaFija(http.StatusOK, `{"MediaContainer":{"size":0}}`),
		}, http.StatusBadGateway, "El servidor no se identificó correctamente"},
		{"identity 404", map[string]func(http.ResponseWriter, *http.Request){
			"/library/sections": respuestaFija(http.StatusOK, `{"MediaContainer":{"size":0}}`),
			"/identity":         respuestaFija(http.StatusNotFound, ``),
		}, http.StatusBadGateway, "El servidor no se identificó correctamente"},
		{"identity html", map[string]func(http.ResponseWriter, *http.Request){
			"/library/sections": respuestaFija(http.StatusOK, `{"MediaContainer":{"size":0}}`),
			"/identity":         respuestaFija(http.StatusOK, `<html>`),
		}, http.StatusBadGateway, "El servidor no se identificó correctamente"},
		{"identity vacío", map[string]func(http.ResponseWriter, *http.Request){
			"/library/sections": respuestaFija(http.StatusOK, `{"MediaContainer":{"size":0}}`),
			"/identity":         respuestaFija(http.StatusOK, ``),
		}, http.StatusBadGateway, "El servidor no se identificó correctamente"},
		{"identity número", map[string]func(http.ResponseWriter, *http.Request){
			"/library/sections": respuestaFija(http.StatusOK, `{"MediaContainer":{"size":0}}`),
			"/identity":         respuestaFija(http.StatusOK, `{"MediaContainer":{"machineIdentifier":5}}`),
		}, http.StatusBadGateway, "El servidor no se identificó correctamente"},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			ent := nuevoEntorno(t)
			ent.plex.responderCon(responderPorSufijo(caso.responde))
			id := ent.sesionDueno(func(s *sesiones.Sesion) {
				s.PendingToken = "TOKEN-SECRETO"
				s.PendingServers = pendientesDeViejo()
			})

			r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/server", cookie: id,
				cuerpo: `{"manualUri":"` + ent.plex.servidor.URL + `"}`})
			comprobarError(t, r, caso.salida, caso.texto)

			s, _ := ent.guardada(id)
			if s.Server != nil || !reflect.DeepEqual(s.PendingServers, pendientesDeViejo()) {
				t.Errorf("sesión cambió: Server %+v, PendingServers %+v", s.Server, s.PendingServers)
			}
			if caso.nombre == "401" {
				if caminos, _ := ent.plex.recibido(); !reflect.DeepEqual(caminos, []string{"/library/sections"}) {
					t.Errorf("caminos = %v, no debería pedirse /identity", caminos)
				}
			}
		})
	}

	t.Run("puerto cerrado", func(t *testing.T) {
		ent := nuevoEntorno(t)
		caido := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		base := caido.URL
		caido.Close()
		id := ent.sesionDueno(func(s *sesiones.Sesion) {
			s.PendingToken = "TOKEN-SECRETO"
			s.PendingServers = pendientesDeViejo()
		})
		r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/server", cookie: id,
			cuerpo: `{"manualUri":"` + base + `"}`})
		comprobarError(t, r, http.StatusBadGateway, "No se pudo conectar con Plex")
		s, _ := ent.guardada(id)
		if s.Server != nil || !reflect.DeepEqual(s.PendingServers, pendientesDeViejo()) {
			t.Errorf("sesión cambió: Server %+v, PendingServers %+v", s.Server, s.PendingServers)
		}
	})
}

// pendientesCriterio14 es el PendingServers del criterio 14.
func pendientesCriterio14(uri string) []sesiones.Pendiente {
	return []sesiones.Pendiente{{
		Name: "NAS", ClientIdentifier: "maquina-1", AccessToken: "ACCESO-SECRETO",
		Connections: []plex.Conexion{{URI: uri, Local: true, Protocol: "http"}},
	}}
}

// TestListaSinPlex cubre el criterio 13.
func TestListaSinPlex(t *testing.T) {
	ent := nuevoEntorno(t)
	ent.plex.responderCon(responderPorSufijo(map[string]func(http.ResponseWriter, *http.Request){
		"/identity": respuestaFija(http.StatusOK, `{"MediaContainer":{"machineIdentifier":"id-real"}}`),
	}))
	uri := ent.plex.servidor.URL + "/"

	t.Run("elegida y PendingServers nil", func(t *testing.T) {
		id := ent.sesionDueno(func(s *sesiones.Sesion) { s.PendingToken = "TOKEN-SECRETO" })
		r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/server", cookie: id, cuerpo: `{}`})
		comprobarError(t, r, http.StatusUnauthorized, "Primero inicia sesión")
	})

	t.Run("lista sin PendingToken", func(t *testing.T) {
		id := ent.nuevaSesion(func(s *sesiones.Sesion) { s.PendingServers = pendientesCriterio14(uri) })
		r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/server", cookie: id,
			cuerpo: `{"clientIdentifier":"maquina-1"}`})
		comprobarError(t, r, http.StatusUnauthorized, "Primero inicia sesión")
	})

	t.Run("lista vacía", func(t *testing.T) {
		id := ent.nuevaSesion(func(s *sesiones.Sesion) {
			s.PendingToken = "TOKEN-SECRETO"
			s.PendingServers = []sesiones.Pendiente{}
		})
		r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/server", cookie: id,
			cuerpo: `{"clientIdentifier":"maquina-1"}`})
		comprobarError(t, r, http.StatusNotFound, "Servidor no encontrado")
	})

	t.Run("otro identificador", func(t *testing.T) {
		id := ent.nuevaSesion(func(s *sesiones.Sesion) {
			s.PendingToken = "TOKEN-SECRETO"
			s.PendingServers = pendientesCriterio14(uri)
		})
		r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/server", cookie: id,
			cuerpo: `{"clientIdentifier":"otro"}`})
		comprobarError(t, r, http.StatusNotFound, "Servidor no encontrado")
	})

	if caminos, _ := ent.plex.recibido(); len(caminos) != 0 {
		t.Errorf("se habló con Plex: %v", caminos)
	}
}

// TestListaCorrecta cubre el criterio 14.
func TestListaCorrecta(t *testing.T) {
	ent := nuevoEntorno(t)
	ent.plex.responderCon(responderPorSufijo(map[string]func(http.ResponseWriter, *http.Request){
		"/identity": respuestaFija(http.StatusOK, `{"MediaContainer":{"machineIdentifier":"id-real"}}`),
	}))
	uri := ent.plex.servidor.URL + "/"
	preparar := func() string {
		return ent.nuevaSesion(func(s *sesiones.Sesion) {
			s.PendingToken = "TOKEN-SECRETO"
			s.PendingServers = pendientesCriterio14(uri)
		})
	}

	id := preparar()
	r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/server", cookie: id,
		cuerpo: `{"clientIdentifier":"maquina-1"}`})
	comprobarJSON(t, r, `{"ok":true,"server":{"name":"NAS","machineId":"id-real"}}`)

	_, tokens := ent.plex.recibido()
	if !reflect.DeepEqual(tokens, []string{"ACCESO-SECRETO"}) {
		t.Errorf("tokens = %v", tokens)
	}
	s, _ := ent.guardada(id)
	esperado := &plex.Servidor{BaseURI: ent.plex.servidor.URL, Token: "ACCESO-SECRETO",
		Nombre: "NAS", MachineID: "id-real"}
	if s.AccountToken != "TOKEN-SECRETO" || s.PendingToken != "TOKEN-SECRETO" || s.PendingServers != nil {
		t.Errorf("sesión = AccountToken %q, PendingToken %q, PendingServers %+v",
			s.AccountToken, s.PendingToken, s.PendingServers)
	}
	if !reflect.DeepEqual(s.Server, esperado) {
		t.Errorf("Server = %+v, se esperaba %+v", s.Server, esperado)
	}

	t.Run("sin machineId usa el clientIdentifier", func(t *testing.T) {
		ent := nuevoEntorno(t)
		ent.plex.responderCon(responderPorSufijo(map[string]func(http.ResponseWriter, *http.Request){
			"/identity": respuestaFija(http.StatusOK, `{"MediaContainer":{}}`),
		}))
		uri := ent.plex.servidor.URL + "/"
		id := ent.nuevaSesion(func(s *sesiones.Sesion) {
			s.PendingToken = "TOKEN-SECRETO"
			s.PendingServers = pendientesCriterio14(uri)
		})
		r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/server", cookie: id,
			cuerpo: `{"clientIdentifier":"maquina-1"}`})
		comprobarJSON(t, r, `{"ok":true,"server":{"name":"NAS","machineId":"maquina-1"}}`)
	})

	t.Run("sin accessToken usa el pendingToken", func(t *testing.T) {
		ent := nuevoEntorno(t)
		ent.plex.responderCon(responderPorSufijo(map[string]func(http.ResponseWriter, *http.Request){
			"/identity": respuestaFija(http.StatusOK, `{"MediaContainer":{"machineIdentifier":"id-real"}}`),
		}))
		uri := ent.plex.servidor.URL + "/"
		id := ent.nuevaSesion(func(s *sesiones.Sesion) {
			s.PendingToken = "TOKEN-SECRETO"
			s.PendingServers = []sesiones.Pendiente{{
				Name: "NAS", ClientIdentifier: "maquina-1",
				Connections: []plex.Conexion{{URI: uri, Local: true, Protocol: "http"}},
			}}
		})
		r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/server", cookie: id,
			cuerpo: `{"clientIdentifier":"maquina-1"}`})
		if r.estado != http.StatusOK {
			t.Fatalf("estado = %d (cuerpo %s)", r.estado, r.cuerpo)
		}
		if _, tokens := ent.plex.recibido(); !reflect.DeepEqual(tokens, []string{"TOKEN-SECRETO"}) {
			t.Errorf("tokens = %v, se esperaba TOKEN-SECRETO", tokens)
		}
		s, _ := ent.guardada(id)
		if s.Server == nil || s.Server.Token != "TOKEN-SECRETO" {
			t.Errorf("Server = %+v", s.Server)
		}
	})

	t.Run("manualUri vacío sigue la lista", func(t *testing.T) {
		ent := nuevoEntorno(t)
		ent.plex.responderCon(responderPorSufijo(map[string]func(http.ResponseWriter, *http.Request){
			"/identity": respuestaFija(http.StatusOK, `{"MediaContainer":{"machineIdentifier":"id-real"}}`),
		}))
		uri := ent.plex.servidor.URL + "/"
		id := ent.nuevaSesion(func(s *sesiones.Sesion) {
			s.PendingToken = "TOKEN-SECRETO"
			s.PendingServers = pendientesCriterio14(uri)
		})
		r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/server", cookie: id,
			cuerpo: `{"manualUri":"","clientIdentifier":"maquina-1"}`})
		comprobarJSON(t, r, `{"ok":true,"server":{"name":"NAS","machineId":"id-real"}}`)
	})
}

// TestListaFallos cubre el criterio 15.
func TestListaFallos(t *testing.T) {
	t.Run("identity 500", func(t *testing.T) {
		ent := nuevoEntorno(t)
		ent.plex.responderCon(responderPorSufijo(map[string]func(http.ResponseWriter, *http.Request){
			"/identity": respuestaFija(http.StatusInternalServerError, ``),
		}))
		uri := ent.plex.servidor.URL + "/"
		id := ent.nuevaSesion(func(s *sesiones.Sesion) {
			s.PendingToken = "TOKEN-SECRETO"
			s.PendingServers = pendientesCriterio14(uri)
		})
		r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/server", cookie: id,
			cuerpo: `{"clientIdentifier":"maquina-1"}`})
		comprobarError(t, r, http.StatusBadGateway, "Ninguna conexión al servidor de Plex funciona desde lauds")
		s, _ := ent.guardada(id)
		if s.Server != nil || !reflect.DeepEqual(s.PendingServers, pendientesCriterio14(uri)) {
			t.Errorf("sesión cambió: Server %+v, PendingServers %+v", s.Server, s.PendingServers)
		}
	})

	t.Run("puerto cerrado", func(t *testing.T) {
		ent := nuevoEntorno(t)
		caido := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		base := caido.URL
		caido.Close()
		id := ent.nuevaSesion(func(s *sesiones.Sesion) {
			s.PendingToken = "TOKEN-SECRETO"
			s.PendingServers = pendientesCriterio14(base + "/")
		})
		r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/server", cookie: id,
			cuerpo: `{"clientIdentifier":"maquina-1"}`})
		comprobarError(t, r, http.StatusBadGateway, "Ninguna conexión al servidor de Plex funciona desde lauds")
		s, _ := ent.guardada(id)
		if s.Server != nil || !reflect.DeepEqual(s.PendingServers, pendientesCriterio14(base+"/")) {
			t.Errorf("sesión cambió: Server %+v, PendingServers %+v", s.Server, s.PendingServers)
		}
	})

	t.Run("sin conexiones", func(t *testing.T) {
		ent := nuevoEntorno(t)
		id := ent.nuevaSesion(func(s *sesiones.Sesion) {
			s.PendingToken = "TOKEN-SECRETO"
			s.PendingServers = []sesiones.Pendiente{{Name: "NAS", ClientIdentifier: "maquina-1"}}
		})
		r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/server", cookie: id,
			cuerpo: `{"clientIdentifier":"maquina-1"}`})
		comprobarError(t, r, http.StatusBadGateway, "Ninguna conexión al servidor de Plex funciona desde lauds")
	})
}

// TestSalir cubre el criterio 16.
func TestSalir(t *testing.T) {
	t.Run("con sesión", func(t *testing.T) {
		ent := nuevoEntorno(t)
		id := ent.nuevaSesion(nil)
		r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/signout", cookie: id, cuerpo: `{mal`})
		comprobarJSON(t, r, `{"ok":true}`)
		if r.cookie != "gbsid=; Path=/; HttpOnly; SameSite=Lax; Max-Age=0" {
			t.Errorf("Set-Cookie = %q", r.cookie)
		}
		if _, ok := ent.guardada(id); ok {
			t.Error("la sesión sigue en el almacén")
		}
	})

	t.Run("sin cookie", func(t *testing.T) {
		ent := nuevoEntorno(t)
		r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/signout"})
		comprobarJSON(t, r, `{"ok":true}`)
		if r.cookie != "gbsid=; Path=/; HttpOnly; SameSite=Lax; Max-Age=0" {
			t.Errorf("Set-Cookie = %q", r.cookie)
		}
		if err := ent.almacen.Guardar(); err != nil {
			t.Fatalf("Guardar devolvió error: %v", err)
		}
		if _, err := os.Stat(filepath.Join(ent.dir, "sessions.json")); !os.IsNotExist(err) {
			t.Errorf("sessions.json existe o dio error inesperado: %v", err)
		}
	})

	t.Run("sin X-GB", func(t *testing.T) {
		ent := nuevoEntorno(t)
		id := ent.nuevaSesion(nil)
		r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/signout", cookie: id, sinXGB: true})
		comprobarError(t, r, http.StatusForbidden, "Falta cabecera X-GB")
		if _, ok := ent.guardada(id); !ok {
			t.Error("la sesión debería seguir")
		}
	})
}

// metaBase es el principio de toda respuesta de /api/meta, con el nombre y la
// versión reales.
func metaBase(signedIn bool) string {
	return `{"app":` + jsonDeTexto(version.Nombre) + `,"version":` + jsonDeTexto(version.Numero) +
		`,"signedIn":` + strconv.FormatBool(signedIn) + capacidadesMeta
}

// capacidadesMeta son las capacidades de una instalación sin pub-modo-local:
// todas apagadas, pero la clave siempre va en /api/meta.
const capacidadesMeta = `,"capacidades":{"laudstats":false,"fechasAlta":false,"contrasena":false,"local":false}`

// TestMetaSinServidor cubre el criterio 17.
func TestMetaSinServidor(t *testing.T) {
	ent := nuevoEntorno(t)
	ent.plex.responderCon(responderPorSufijo(map[string]func(http.ResponseWriter, *http.Request){
		"/library/sections": respuestaFija(http.StatusOK, `{"MediaContainer":{"size":0}}`),
	}))

	r := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/meta"})
	if r.estado != http.StatusOK {
		t.Fatalf("estado = %d", r.estado)
	}
	if r.cookie != "" {
		t.Errorf("Set-Cookie = %q: meta no debe crear sesión", r.cookie)
	}
	comprobarJSON(t, r, metaBase(false)+`,"user":null}`)

	id := ent.nuevaSesion(func(s *sesiones.Sesion) {
		s.User = &sesiones.Usuario{Username: "ana", Email: "j@e.es", Thumb: "t"}
	})
	r = ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/meta", cookie: id})
	comprobarJSON(t, r, metaBase(false)+`,"user":{"username":"ana","email":"j@e.es","thumb":"t"}}`)

	id = ent.nuevaSesion(func(s *sesiones.Sesion) {
		s.User = &sesiones.Usuario{Username: "ana", Email: "j@e.es", Thumb: "t"}
		s.Server = &plex.Servidor{BaseURI: "", Token: "SERVIDOR-SECRETO"}
	})
	r = ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/meta", cookie: id})
	comprobarJSON(t, r, metaBase(false)+`,"user":{"username":"ana","email":"j@e.es","thumb":"t"}}`)

	if caminos, _ := ent.plex.recibido(); len(caminos) != 0 {
		t.Errorf("se habló con Plex: %v", caminos)
	}
}

// seccionesCriterio18 es la respuesta de /library/sections del criterio 18.
const seccionesCriterio18 = `{"MediaContainer":{"size":4,"allowSync":false,"Directory":[` +
	`{"key":"1","type":"artist","title":"Música","agent":"tv.plex.agents.music",` +
	`"Location":[{"id":1,"path":"/datos/musica"},{"id":2,"path":"/datos/mas"}]},` +
	`{"key":"2","type":"movie","title":"Pelis","Location":[{"id":3,"path":"/v/p"}]},` +
	`{"key":7,"type":"artist","title":"Sin carpetas"},` +
	`{"key":"x","type":"artist","title":null,"Location":[{"id":4}]}]}}`

// TestMetaConSecciones cubre el criterio 18.
func TestMetaConSecciones(t *testing.T) {
	ent := nuevoEntorno(t)
	ent.plex.responderCon(responderPorSufijo(map[string]func(http.ResponseWriter, *http.Request){
		"/library/sections": respuestaFija(http.StatusOK, seccionesCriterio18),
	}))
	id := ent.nuevaSesion(func(s *sesiones.Sesion) {
		s.User = &sesiones.Usuario{Username: "ana", Email: "j@e.es", Thumb: "t"}
		s.Server = &plex.Servidor{BaseURI: ent.plex.servidor.URL, Token: "SERVIDOR-SECRETO",
			Nombre: "NAS", MachineID: "maquina-1"}
	})

	r := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/meta", cookie: id})
	esperado := metaBase(true) +
		`,"user":{"username":"ana","email":"j@e.es","thumb":"t"},` +
		`"server":{"name":"NAS","machineId":"maquina-1"},` +
		`"sections":[` +
		`{"id":1,"title":"Música","locations":["/datos/musica","/datos/mas"]},` +
		`{"id":7,"title":"Sin carpetas","locations":[]},` +
		`{"id":0,"title":"","locations":[""]}]}`
	comprobarJSON(t, r, esperado)

	caminos, tokens := ent.plex.recibido()
	if !reflect.DeepEqual(caminos, []string{"/library/sections"}) || !reflect.DeepEqual(tokens, []string{"SERVIDOR-SECRETO"}) {
		t.Errorf("Plex recibió caminos %v, tokens %v", caminos, tokens)
	}
}

// TestMetaSeccionesVacias cubre el criterio 19.
func TestMetaSeccionesVacias(t *testing.T) {
	ent := nuevoEntorno(t)

	id := ent.nuevaSesion(func(s *sesiones.Sesion) {
		s.Server = &plex.Servidor{BaseURI: ent.plex.servidor.URL, Token: "SERVIDOR-SECRETO"}
	})
	ent.plex.responderCon(responderPorSufijo(map[string]func(http.ResponseWriter, *http.Request){
		"/library/sections": respuestaFija(http.StatusOK, `{"MediaContainer":{"size":0}}`),
	}))
	r := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/meta", cookie: id})
	comprobarJSON(t, r, metaBase(true)+`,"user":null,"server":{"name":"","machineId":""},"sections":[]}`)

	id = ent.nuevaSesion(func(s *sesiones.Sesion) {
		s.Server = &plex.Servidor{BaseURI: ent.plex.servidor.URL, Token: "SERVIDOR-SECRETO"}
	})
	ent.plex.responderCon(responderPorSufijo(map[string]func(http.ResponseWriter, *http.Request){
		"/library/sections": respuestaFija(http.StatusOK,
			`{"MediaContainer":{"Directory":[null,{"key":"3","type":"artist","title":"A","Location":[null]}]}}`),
	}))
	r = ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/meta", cookie: id})
	comprobarJSON(t, r, metaBase(true)+`,"user":null,"server":{"name":"","machineId":""},`+
		`"sections":[{"id":3,"title":"A","locations":[""]}]}`)
}

// TestMetaFallos cubre el criterio 20.
func TestMetaFallos(t *testing.T) {
	casos := []struct {
		nombre  string
		cuerpo  string
		estado  int
		mensaje string
	}{
		{"401", ``, http.StatusUnauthorized, "Plex 401 en /library/sections"},
		{"{}", `{}`, http.StatusOK, "Respuesta de Plex no es JSON"},
		{"vacío", ``, http.StatusOK, "Respuesta de Plex no es JSON"},
		{"null", `null`, http.StatusOK, "Respuesta de Plex no es JSON"},
		{"MediaContainer null", `{"MediaContainer":null}`, http.StatusOK, "Respuesta de Plex no es JSON"},
		{"Directory texto", `{"MediaContainer":{"Directory":"x"}}`, http.StatusOK, "Respuesta de Plex no es JSON"},
		{"html", `<html>`, http.StatusOK, "Respuesta de Plex no es JSON"},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			ent := nuevoEntorno(t)
			ent.plex.responderCon(responderPorSufijo(map[string]func(http.ResponseWriter, *http.Request){
				"/library/sections": respuestaFija(caso.estado, caso.cuerpo),
			}))
			id := ent.nuevaSesion(func(s *sesiones.Sesion) {
				s.User = &sesiones.Usuario{Username: "ana"}
				s.Server = &plex.Servidor{BaseURI: ent.plex.servidor.URL, Token: "SERVIDOR-SECRETO",
					Nombre: "NAS", MachineID: "maquina-1"}
			})
			r := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/meta", cookie: id})
			comprobarMetaError(t, r, caso.mensaje)
		})
	}

	t.Run("puerto cerrado", func(t *testing.T) {
		ent := nuevoEntorno(t)
		caido := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		base := caido.URL
		caido.Close()
		id := ent.nuevaSesion(func(s *sesiones.Sesion) {
			s.Server = &plex.Servidor{BaseURI: base, Token: "SERVIDOR-SECRETO", Nombre: "NAS", MachineID: "maquina-1"}
		})
		r := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/meta", cookie: id})
		comprobarMetaError(t, r, "No se pudo conectar con Plex")
	})
}

// comprobarMetaError exige 200, signedIn true y server, sin sections y con
// sectionsError igual al mensaje.
func comprobarMetaError(t *testing.T, r respuesta, mensaje string) {
	t.Helper()
	if r.estado != http.StatusOK {
		t.Fatalf("estado = %d (cuerpo %s)", r.estado, r.cuerpo)
	}
	var salida map[string]any
	if err := json.Unmarshal(r.cuerpo, &salida); err != nil {
		t.Fatalf("la respuesta no es JSON: %q", r.cuerpo)
	}
	if salida["signedIn"] != true {
		t.Errorf("signedIn = %v, se esperaba true", salida["signedIn"])
	}
	if _, ok := salida["server"]; !ok {
		t.Errorf("falta la clave server: %s", r.cuerpo)
	}
	if _, ok := salida["sections"]; ok {
		t.Errorf("no debería salir sections: %s", r.cuerpo)
	}
	if salida["sectionsError"] != mensaje {
		t.Errorf("sectionsError = %v, se esperaba %q", salida["sectionsError"], mensaje)
	}
}

// TestConversionCrudos cubre el criterio 21.
func TestConversionCrudos(t *testing.T) {
	numeros := []struct {
		crudo json.RawMessage
		valor int64
	}{
		{json.RawMessage(`"1"`), 1},
		{json.RawMessage(`" 12 "`), 12},
		{json.RawMessage(`"\u00a012"`), 12},
		{json.RawMessage(`"+3"`), 3},
		{json.RawMessage(`"-4"`), -4},
		{json.RawMessage(`7`), 7},
		{json.RawMessage(`""`), 0},
		{json.RawMessage(`"1.5"`), 0},
		{json.RawMessage(`"12abc"`), 0},
		{json.RawMessage(`"0x10"`), 0},
		{json.RawMessage(`null`), 0},
		{json.RawMessage(`true`), 0},
		{json.RawMessage(`{}`), 0},
		{nil, 0},
	}
	for _, caso := range numeros {
		if got := numeroDe(caso.crudo); got != caso.valor {
			t.Errorf("numeroDe(%s) = %d, se esperaba %d", caso.crudo, got, caso.valor)
		}
	}

	textos := []struct {
		crudo json.RawMessage
		valor string
	}{
		{json.RawMessage(`"a"`), "a"},
		{json.RawMessage(`"\u00e9"`), "é"},
		{json.RawMessage(`5`), ""},
		{json.RawMessage(`null`), ""},
		{json.RawMessage(`["a"]`), ""},
		{nil, ""},
	}
	for _, caso := range textos {
		if got := textoDe(caso.crudo); got != caso.valor {
			t.Errorf("textoDe(%s) = %q, se esperaba %q", caso.crudo, got, caso.valor)
		}
	}
}

// servidorDePrueba deja en la sesión un servidor con baseUri no vacía.
func servidorDePrueba(s *sesiones.Sesion) {
	s.Server = &plex.Servidor{BaseURI: "http://127.0.0.1:1", Token: "SERVIDOR-SECRETO"}
}

// TestLeerAjustes cubre el criterio 22.
func TestLeerAjustes(t *testing.T) {
	ent := nuevoEntorno(t)

	r := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/ajustes"})
	comprobarError(t, r, http.StatusUnauthorized, "Sesión sin servidor Plex configurado")
	if r.cookie != "" {
		t.Errorf("Set-Cookie = %q, no debería ponerse", r.cookie)
	}

	id := ent.nuevaSesion(nil)
	r = ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/ajustes", cookie: id})
	comprobarError(t, r, http.StatusUnauthorized, "Sesión sin servidor Plex configurado")
	if r.cookie != "" {
		t.Errorf("Set-Cookie = %q, no debería ponerse", r.cookie)
	}

	id = ent.nuevaSesion(func(s *sesiones.Sesion) { s.Server = &plex.Servidor{} })
	r = ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/ajustes", cookie: id})
	comprobarError(t, r, http.StatusUnauthorized, "Sesión sin servidor Plex configurado")

	id = ent.nuevaSesion(servidorDePrueba)
	r = ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/ajustes", cookie: id})
	comprobarJSON(t, r, `{"siempreEncima":false,"buscarMusicaNuevaAlArrancar":false,"bandejaSistema":false,"radioActivo":false,"radioMinutosDirecto":30,"radioDiasHistorial":14,"radioEnInicio":true,"radioTiempoEnLaudstats":true,"edicionActivo":false,"soulseekActivo":false,"soulseekPuerto":2234,"soulseekCalidad":"flacPreferido","soulseekModo":"siempre","soulseekMinutosInactividad":5,"soulseekEtiquetar":true,"soulseekCarpetaDescargas":"","soulseekSegundosBusqueda":20,"apuntesActivo":false,"apuntesClaves":[],"podcastsActivo":false,"podcastsMinutosRefresco":60,"podcastsCarpetaDescargas":"","podcastsEnInicio":true,"podcastsCuentaEnMenu":true,"podcastsTiempoEnLaudstats":true,"mostrarReproducciones":false,"cheatCodes":false,"edicionCarpetas":[],"ordenInicio":[],"atajoVentana":""}`)
}

// TestCambiarAjustes cubre el criterio 23.
func TestCambiarAjustes(t *testing.T) {
	ent := nuevoEntorno(t)
	rutaFichero := filepath.Join(ent.dir, "ajustes.json")

	r := ent.pedir(peticion{metodo: http.MethodPut, ruta: "/api/ajustes", cuerpo: `{mal`})
	comprobarError(t, r, http.StatusUnauthorized, "Sesión sin servidor Plex configurado")

	id := ent.nuevaSesion(servidorDePrueba)
	r = ent.pedir(peticion{metodo: http.MethodPut, ruta: "/api/ajustes", cookie: id, cuerpo: `{}`, sinXGB: true})
	comprobarError(t, r, http.StatusForbidden, "Falta cabecera X-GB")

	sinClave := "No llega ninguna clave; las válidas son: siempreEncima, buscarMusicaNuevaAlArrancar, bandejaSistema, atajoVentana, radioActivo, radioMinutosDirecto, radioDiasHistorial, radioEnInicio, radioTiempoEnLaudstats, edicionActivo, soulseekActivo, soulseekPuerto, soulseekCalidad, soulseekModo, soulseekMinutosInactividad, soulseekEtiquetar, soulseekCarpetaDescargas, soulseekSegundosBusqueda, apuntesActivo, apuntesClaves, podcastsActivo, podcastsMinutosRefresco, podcastsCarpetaDescargas, podcastsEnInicio, podcastsCuentaEnMenu, podcastsTiempoEnLaudstats, mostrarReproducciones, cheatCodes, edicionCarpetas, ordenInicio"
	r = ent.pedir(peticion{metodo: http.MethodPut, ruta: "/api/ajustes", cookie: id, cuerpo: ``})
	comprobarError(t, r, http.StatusBadRequest, sinClave)
	r = ent.pedir(peticion{metodo: http.MethodPut, ruta: "/api/ajustes", cookie: id, cuerpo: `{}`})
	comprobarError(t, r, http.StatusBadRequest, sinClave)
	r = ent.pedir(peticion{metodo: http.MethodPut, ruta: "/api/ajustes", cookie: id, cuerpo: `{"x":1}`})
	comprobarError(t, r, http.StatusBadRequest,
		"La clave «x» no existe; las válidas son: siempreEncima, buscarMusicaNuevaAlArrancar, bandejaSistema, atajoVentana, radioActivo, radioMinutosDirecto, radioDiasHistorial, radioEnInicio, radioTiempoEnLaudstats, edicionActivo, soulseekActivo, soulseekPuerto, soulseekCalidad, soulseekModo, soulseekMinutosInactividad, soulseekEtiquetar, soulseekCarpetaDescargas, soulseekSegundosBusqueda, apuntesActivo, apuntesClaves, podcastsActivo, podcastsMinutosRefresco, podcastsCarpetaDescargas, podcastsEnInicio, podcastsCuentaEnMenu, podcastsTiempoEnLaudstats, mostrarReproducciones, cheatCodes, edicionCarpetas, ordenInicio")
	r = ent.pedir(peticion{metodo: http.MethodPut, ruta: "/api/ajustes", cookie: id, cuerpo: `null`})
	comprobarError(t, r, http.StatusBadRequest, "Los ajustes tienen que ser un objeto JSON")
	r = ent.pedir(peticion{metodo: http.MethodPut, ruta: "/api/ajustes", cookie: id, cuerpo: `[]`})
	comprobarError(t, r, http.StatusBadRequest, "Los ajustes tienen que ser un objeto JSON")
	r = ent.pedir(peticion{metodo: http.MethodPut, ruta: "/api/ajustes", cookie: id, cuerpo: `{mal`})
	comprobarError(t, r, http.StatusBadRequest, "JSON inválido")

	if _, err := os.Stat(rutaFichero); !os.IsNotExist(err) {
		t.Errorf("ajustes.json existe o dio error inesperado: %v", err)
	}

	r = ent.pedir(peticion{metodo: http.MethodPut, ruta: "/api/ajustes", cookie: id,
		cuerpo: `{"siempreEncima":true}`})
	comprobarJSON(t, r, `{"siempreEncima":true,"buscarMusicaNuevaAlArrancar":false,"bandejaSistema":false,"radioActivo":false,"radioMinutosDirecto":30,"radioDiasHistorial":14,"radioEnInicio":true,"radioTiempoEnLaudstats":true,"edicionActivo":false,"soulseekActivo":false,"soulseekPuerto":2234,"soulseekCalidad":"flacPreferido","soulseekModo":"siempre","soulseekMinutosInactividad":5,"soulseekEtiquetar":true,"soulseekCarpetaDescargas":"","soulseekSegundosBusqueda":20,"apuntesActivo":false,"apuntesClaves":[],"podcastsActivo":false,"podcastsMinutosRefresco":60,"podcastsCarpetaDescargas":"","podcastsEnInicio":true,"podcastsCuentaEnMenu":true,"podcastsTiempoEnLaudstats":true,"mostrarReproducciones":false,"cheatCodes":false,"edicionCarpetas":[],"ordenInicio":[],"atajoVentana":""}`)
	datos, err := os.ReadFile(rutaFichero)
	if err != nil {
		t.Fatalf("no se pudo leer ajustes.json: %v", err)
	}
	if string(datos) != `{"siempreEncima":true,"buscarMusicaNuevaAlArrancar":false,"bandejaSistema":false,"radioActivo":false,"radioMinutosDirecto":30,"radioDiasHistorial":14,"radioEnInicio":true,"radioTiempoEnLaudstats":true,"edicionActivo":false,"soulseekActivo":false,"soulseekPuerto":2234,"soulseekCalidad":"flacPreferido","soulseekModo":"siempre","soulseekMinutosInactividad":5,"soulseekEtiquetar":true,"soulseekCarpetaDescargas":"","soulseekSegundosBusqueda":20,"apuntesActivo":false,"apuntesClaves":[],"podcastsActivo":false,"podcastsMinutosRefresco":60,"podcastsCarpetaDescargas":"","podcastsEnInicio":true,"podcastsCuentaEnMenu":true,"podcastsTiempoEnLaudstats":true,"mostrarReproducciones":false,"cheatCodes":false,"edicionCarpetas":[],"ordenInicio":[],"atajoVentana":""}` {
		t.Errorf("ajustes.json = %s", datos)
	}
	r = ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/ajustes", cookie: id})
	comprobarJSON(t, r, `{"siempreEncima":true,"buscarMusicaNuevaAlArrancar":false,"bandejaSistema":false,"radioActivo":false,"radioMinutosDirecto":30,"radioDiasHistorial":14,"radioEnInicio":true,"radioTiempoEnLaudstats":true,"edicionActivo":false,"soulseekActivo":false,"soulseekPuerto":2234,"soulseekCalidad":"flacPreferido","soulseekModo":"siempre","soulseekMinutosInactividad":5,"soulseekEtiquetar":true,"soulseekCarpetaDescargas":"","soulseekSegundosBusqueda":20,"apuntesActivo":false,"apuntesClaves":[],"podcastsActivo":false,"podcastsMinutosRefresco":60,"podcastsCarpetaDescargas":"","podcastsEnInicio":true,"podcastsCuentaEnMenu":true,"podcastsTiempoEnLaudstats":true,"mostrarReproducciones":false,"cheatCodes":false,"edicionCarpetas":[],"ordenInicio":[],"atajoVentana":""}`)

	r = ent.pedir(peticion{metodo: http.MethodPut, ruta: "/api/ajustes", cookie: id,
		cuerpo: `{"mostrarReproducciones":true}`})
	if !strings.Contains(string(r.cuerpo), `"mostrarReproducciones":true`) {
		t.Errorf("PUT mostrarReproducciones = %s", r.cuerpo)
	}
	r = ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/ajustes", cookie: id})
	if !strings.Contains(string(r.cuerpo), `"mostrarReproducciones":true`) {
		t.Errorf("GET tras PUT mostrarReproducciones = %s", r.cuerpo)
	}

	t.Run("escritura falla", func(t *testing.T) {
		ent := nuevoEntorno(t)
		ent.ajustes = ajustes.NuevoAlmacen(filepath.Join(ent.dir, "no-existe", "ajustes.json"), ajustes.PorDefecto())
		ent.rutas = &Rutas{Plex: ent.cliente, Sesiones: ent.almacen, Ajustes: ent.ajustes}
		ent.router = web.NuevoEnrutador()
		ent.rutas.Registrar(ent.router)
		id := ent.nuevaSesion(servidorDePrueba)
		r := ent.pedir(peticion{metodo: http.MethodPut, ruta: "/api/ajustes", cookie: id,
			cuerpo: `{"siempreEncima":true}`})
		if r.estado != http.StatusInternalServerError {
			t.Errorf("estado = %d, se esperaba 500 (cuerpo %s)", r.estado, r.cuerpo)
		}
	})
}

// TestManualSoloOrigen comprueba que manualUri no admite más que esquema, host
// y puerto: con una query, un fragmento o un camino, las rutas de Plex que se le
// pegan detrás pedirían una URL arbitraria con el token.
func TestManualSoloOrigen(t *testing.T) {
	ent := nuevoEntorno(t)
	ent.plex.responderCon(responderPorSufijo(map[string]func(http.ResponseWriter, *http.Request){
		"/library/sections": respuestaFija(http.StatusOK, `{"MediaContainer":{"size":0}}`),
		"/identity":         respuestaFija(http.StatusOK, `{"MediaContainer":{"machineIdentifier":"id-real"}}`),
	}))
	base := ent.plex.servidor.URL

	for _, uri := range []string{
		base + "/?",
		base + "?x=1",
		base + "/#",
		base + "#x",
		base + "/otra",
		base + "/%2e%2e",
		"http://usuario:clave@" + hostDe(t, ent.plex.servidor),
		"http://",
		"http://:32400",
	} {
		id := ent.sesionDueno(func(s *sesiones.Sesion) { s.PendingToken = "TOKEN-SECRETO" })
		r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/server", cookie: id,
			cuerpo: `{"manualUri":` + jsonDeTexto(uri) + `}`})
		comprobarError(t, r, http.StatusBadRequest, "La URL solo puede llevar esquema, host y puerto")
		comprobarIntacta(t, ent, id, "TOKEN-SECRETO", nil)
	}
	if caminos, _ := ent.plex.recibido(); len(caminos) != 0 {
		t.Errorf("se habló con Plex: %v", caminos)
	}

	for _, uri := range []string{base, base + "/"} {
		id := ent.sesionDueno(func(s *sesiones.Sesion) { s.PendingToken = "TOKEN-SECRETO" })
		r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/server", cookie: id,
			cuerpo: `{"manualUri":` + jsonDeTexto(uri) + `}`})
		if r.estado != http.StatusOK {
			t.Errorf("%q: estado %d, se esperaba 200", uri, r.estado)
		}
	}
}

// TestMaquinaNoValida comprueba que un machineIdentifier que saldría de DATA_DIR
// al componer la ruta del índice no llega a la sesión, por las dos ramas.
func TestMaquinaNoValida(t *testing.T) {
	for _, maquina := range []string{"x/../../../dir/a", `x\\..\\a`, "..%2fa", "a b", strings.Repeat("a", 129)} {
		identidad := respuestaFija(http.StatusOK, `{"MediaContainer":{"machineIdentifier":"`+maquina+`"}}`)

		ent := nuevoEntorno(t)
		ent.plex.responderCon(responderPorSufijo(map[string]func(http.ResponseWriter, *http.Request){
			"/library/sections": respuestaFija(http.StatusOK, `{"MediaContainer":{"size":0}}`),
			"/identity":         identidad,
		}))
		uri := ent.plex.servidor.URL
		id := ent.sesionDueno(func(s *sesiones.Sesion) { s.PendingToken = "TOKEN-SECRETO" })
		r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/server", cookie: id,
			cuerpo: `{"manualUri":` + jsonDeTexto(uri) + `}`})
		comprobarError(t, r, http.StatusBadGateway, "El servidor no se identificó correctamente")
		if s, _ := ent.guardada(id); s.Server != nil {
			t.Errorf("manual %q: la sesión guardó el servidor %+v", maquina, s.Server)
		}

		id = ent.nuevaSesion(func(s *sesiones.Sesion) {
			s.PendingToken = "TOKEN-SECRETO"
			s.PendingServers = pendientesCriterio14(uri)
		})
		r = ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/auth/server", cookie: id,
			cuerpo: `{"clientIdentifier":"maquina-1"}`})
		comprobarError(t, r, http.StatusBadGateway, "El servidor no se identificó correctamente")
		if s, _ := ent.guardada(id); s.Server != nil {
			t.Errorf("lista %q: la sesión guardó el servidor %+v", maquina, s.Server)
		}
	}
}
