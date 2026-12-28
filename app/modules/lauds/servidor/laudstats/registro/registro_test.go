package registro

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/laudstats/tiempo"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/sesiones"
	"lauds/modules/lauds/servidor/web"
)

// tokenPrueba es el token de la sesión con la que se habla a Plex.
const tokenPrueba = "TOKEN-SECRETO"

// plazoPrueba es el plazo de los select de espera de las pruebas; solo cuenta
// cuando algo falla.
const plazoPrueba = 10 * time.Second

// plexFalso es un Plex de mentira que recuerda las peticiones recibidas.
type plexFalso struct {
	servidor  *httptest.Server
	manejador func(http.ResponseWriter, *http.Request)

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

// apunteEscucha es una llamada a ApuntarEscucha guardada por el índice falso.
type apunteEscucha struct {
	servidor plex.Servidor
	clave    int64
	en       int64
}

// indiceFalso apunta las escuchas que el registro le pasa, para comprobar
// cuándo se llama y con qué.
type indiceFalso struct {
	mu      sync.Mutex
	apuntes []apunteEscucha
}

func (i *indiceFalso) ApuntarEscucha(servidor plex.Servidor, clave int64, en int64) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.apuntes = append(i.apuntes, apunteEscucha{servidor, clave, en})
}

func (i *indiceFalso) cuantos() int {
	i.mu.Lock()
	defer i.mu.Unlock()
	return len(i.apuntes)
}

func (i *indiceFalso) ultimo() apunteEscucha {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.apuntes[len(i.apuntes)-1]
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
	indice    *indiceFalso
	registro  *registroSeguro
	dir       string
}

// nuevoEntorno monta el entorno común con un Plex falso cuyo manejador se da.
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
		"sesion-de-prueba": {BaseURI: baseURI, Token: tokenPrueba, Nombre: "Prueba", MachineID: "m1"},
		"sin-servidor":     nil,
	})
	rutas := Nuevo(plex.Nuevo("id-prueba"), almacen)
	indice := &indiceFalso{}
	rutas.Indice = indice
	e := web.NuevoEnrutador()
	rutas.Registrar(e)
	return &entorno{t: t, plex: pf, enrutador: e, rutas: rutas, indice: indice, registro: registro, dir: dir}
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

// pedirEscucha atiende un POST /api/escucha con la cookie y la cabecera X-GB
// indicadas.
func (e *entorno) pedirEscucha(cookie, cuerpo string, conXGB bool) *httptest.ResponseRecorder {
	e.t.Helper()
	req := httptest.NewRequest(http.MethodPost, Ruta, strings.NewReader(cuerpo))
	if conXGB {
		req.Header.Set("X-GB", "1")
	}
	if cookie != "" {
		req.Header.Set("Cookie", "gbsid="+cookie)
	}
	rec := httptest.NewRecorder()
	e.enrutador.Atender(rec, req)
	return rec
}

// responderOK es el manejador de un Plex que acepta la escucha.
func responderOK(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

// comprobarError exige estado y cuerpo {"error": mensaje}.
func comprobarError(t *testing.T, rec *httptest.ResponseRecorder, estado int, mensaje string) {
	t.Helper()
	if rec.Code != estado {
		t.Fatalf("estado = %d, se esperaba %d (cuerpo %q)", rec.Code, estado, rec.Body.String())
	}
	var cuerpo map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &cuerpo); err != nil {
		t.Fatalf("el cuerpo no es JSON: %v (%q)", err, rec.Body.String())
	}
	if cuerpo["error"] != mensaje {
		t.Errorf("error = %q, se esperaba %q", cuerpo["error"], mensaje)
	}
}

// comprobarJSON exige estado y un cuerpo JSON con exactamente esos campos.
func comprobarJSON(t *testing.T, rec *httptest.ResponseRecorder, estado int, esperado map[string]any) {
	t.Helper()
	if rec.Code != estado {
		t.Fatalf("estado = %d, se esperaba %d (cuerpo %q)", rec.Code, estado, rec.Body.String())
	}
	var cuerpo map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &cuerpo); err != nil {
		t.Fatalf("el cuerpo no es JSON: %v (%q)", err, rec.Body.String())
	}
	if len(cuerpo) != len(esperado) {
		t.Fatalf("cuerpo = %v, se esperaba %v", cuerpo, esperado)
	}
	for clave, valor := range esperado {
		if cuerpo[clave] != valor {
			t.Errorf("%s = %v, se esperaba %v", clave, cuerpo[clave], valor)
		}
	}
}

// TestSinSesion comprueba el 401 sin cookie y con una sesión sin servidor.
func TestSinSesion(t *testing.T) {
	e := nuevoEntorno(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("Plex no debería recibir ninguna petición")
	})
	for _, cookie := range []string{"", "sin-servidor"} {
		rec := e.pedirEscucha(cookie, `{"key":1234,"id":"pasada-1"}`, true)
		comprobarError(t, rec, 401, "Sesión sin servidor Plex configurado")
	}
	if e.plex.contar() != 0 {
		t.Errorf("peticiones a Plex = %d, se esperaban 0", e.plex.contar())
	}
}

// TestSinCabeceraXGB comprueba que el enrutador corta antes del manejador.
func TestSinCabeceraXGB(t *testing.T) {
	e := nuevoEntorno(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("Plex no debería recibir ninguna petición")
	})
	rec := e.pedirEscucha("sesion-de-prueba", `{"key":1234,"id":"pasada-1"}`, false)
	comprobarError(t, rec, 403, "Falta cabecera X-GB")
	if e.plex.contar() != 0 {
		t.Errorf("peticiones a Plex = %d, se esperaban 0", e.plex.contar())
	}
}

// TestEscuchaValida comprueba la petición que recibe Plex, con sus cabeceras.
func TestEscuchaValida(t *testing.T) {
	e := nuevoEntorno(t, responderOK)
	rec := e.pedirEscucha("sesion-de-prueba", `{"key":1234,"id":"pasada-1"}`, true)
	comprobarJSON(t, rec, 200, map[string]any{"ok": true})

	if e.plex.contar() != 1 {
		t.Fatalf("peticiones a Plex = %d, se esperaba 1", e.plex.contar())
	}
	req := e.plex.ultima()
	if req.Method != http.MethodGet {
		t.Errorf("método = %q, se esperaba GET", req.Method)
	}
	if req.RequestURI != "/:/scrobble?key=1234&identifier=com.plexapp.plugins.library" {
		t.Errorf("RequestURI = %q", req.RequestURI)
	}
	dispositivo := "Linux"
	if runtime.GOOS == "windows" {
		dispositivo = "Windows"
	}
	cabeceras := map[string]string{
		"X-Plex-Token":             tokenPrueba,
		"X-Plex-Client-Identifier": "id-prueba",
		"X-Plex-Product":           "lauds",
		"X-Plex-Platform":          "Web",
		"X-Plex-Device":            dispositivo,
		"X-Plex-Device-Name":       "lauds",
	}
	for nombre, valor := range cabeceras {
		if obtenido := req.Header.Get(nombre); obtenido != valor {
			t.Errorf("%s = %q, se esperaba %q", nombre, obtenido, valor)
		}
	}
}

// TestMismaPasada responde duplicada y no vuelve a llamar a Plex.
func TestMismaPasada(t *testing.T) {
	e := nuevoEntorno(t, responderOK)
	if rec := e.pedirEscucha("sesion-de-prueba", `{"key":1234,"id":"pasada-1"}`, true); rec.Code != 200 {
		t.Fatalf("la primera petición falló: %d %q", rec.Code, rec.Body.String())
	}
	rec := e.pedirEscucha("sesion-de-prueba", `{"key":1234,"id":"pasada-1"}`, true)
	comprobarJSON(t, rec, 200, map[string]any{"ok": true, "duplicada": true})
	if e.plex.contar() != 1 {
		t.Errorf("peticiones a Plex = %d, se esperaba 1", e.plex.contar())
	}
}

// TestDosPasadasMismaPista comprueba que repetir la pista cuenta dos veces.
func TestDosPasadasMismaPista(t *testing.T) {
	e := nuevoEntorno(t, responderOK)
	e.pedirEscucha("sesion-de-prueba", `{"key":1234,"id":"pasada-1"}`, true)
	e.pedirEscucha("sesion-de-prueba", `{"key":1234,"id":"pasada-2"}`, true)
	if e.plex.contar() != 2 {
		t.Errorf("peticiones a Plex = %d, se esperaban 2", e.plex.contar())
	}
}

// TestPasadasSimultaneas comprueba que dos peticiones a la vez con el mismo id
// solo llaman una vez a Plex.
func TestPasadasSimultaneas(t *testing.T) {
	listo := make(chan struct{})
	var una sync.Once
	soltar := make(chan struct{})
	e := nuevoEntorno(t, func(w http.ResponseWriter, r *http.Request) {
		una.Do(func() { close(listo) })
		select {
		case <-soltar:
		case <-time.After(2 * time.Second):
			t.Errorf("Plex recibió una segunda petición con el mismo id")
		}
		w.WriteHeader(http.StatusOK)
	})

	primera := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		primera <- e.pedirEscucha("sesion-de-prueba", `{"key":1234,"id":"pasada-1"}`, true)
	}()

	select {
	case <-listo:
	case <-time.After(plazoPrueba):
		t.Fatal("el Plex falso no recibió la primera petición")
	}

	segunda := e.pedirEscucha("sesion-de-prueba", `{"key":1234,"id":"pasada-1"}`, true)
	comprobarJSON(t, segunda, 200, map[string]any{"ok": true, "duplicada": true})

	close(soltar)
	select {
	case rec := <-primera:
		comprobarJSON(t, rec, 200, map[string]any{"ok": true})
	case <-time.After(plazoPrueba):
		t.Fatal("la primera petición no terminó")
	}
	if e.plex.contar() != 1 {
		t.Errorf("peticiones a Plex = %d, se esperaba 1", e.plex.contar())
	}
}

// TestClienteSeVa comprueba que si se va quien pidió, la marca no se borra: un
// reenvío con el mismo id responde duplicada en vez de volver a llamar a Plex.
func TestClienteSeVa(t *testing.T) {
	listo := make(chan struct{})
	e := nuevoEntorno(t, func(w http.ResponseWriter, r *http.Request) {
		close(listo)
		<-r.Context().Done()
	})

	ctx, cancelar := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodPost, Ruta, strings.NewReader(`{"key":1234,"id":"pasada-1"}`))
	req.Header.Set("X-GB", "1")
	req.Header.Set("Cookie", "gbsid=sesion-de-prueba")
	req = req.WithContext(ctx)
	rec := httptest.NewRecorder()
	hecho := make(chan struct{})
	go func() {
		_ = e.rutas.atender(rec, req, nil)
		close(hecho)
	}()

	select {
	case <-listo:
	case <-time.After(plazoPrueba):
		t.Fatal("el Plex falso no recibió la petición")
	}
	cancelar()
	select {
	case <-hecho:
	case <-time.After(plazoPrueba):
		t.Fatal("la petición no terminó al irse el cliente")
	}

	e.rutas.mu.Lock()
	_, hay := e.rutas.pasadas["pasada-1"]
	e.rutas.mu.Unlock()
	if !hay {
		t.Error("la marca se borró: un reenvío con el mismo id volvería a llamar a Plex")
	}
	if e.plex.contar() != 1 {
		t.Errorf("peticiones a Plex = %d, se esperaba 1", e.plex.contar())
	}
}

// TestValidacionKey comprueba los cuerpos sin ratingKey.
func TestValidacionKey(t *testing.T) {
	e := nuevoEntorno(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("Plex no debería recibir ninguna petición")
	})
	casos := []string{
		`{"key":0,"id":"pasada-1"}`,
		`{"key":-5,"id":"pasada-1"}`,
		`{}`,
		``,
	}
	for _, cuerpo := range casos {
		rec := e.pedirEscucha("sesion-de-prueba", cuerpo, true)
		comprobarError(t, rec, 400, "Falta el ratingKey de la pista")
	}
	if e.plex.contar() != 0 {
		t.Errorf("peticiones a Plex = %d, se esperaban 0", e.plex.contar())
	}
}

// TestValidacionID comprueba los identificadores de pasada inválidos.
func TestValidacionID(t *testing.T) {
	e := nuevoEntorno(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("Plex no debería recibir ninguna petición")
	})
	casos := []string{
		`{"key":1234,"id":""}`,
		fmt.Sprintf(`{"key":1234,"id":%q}`, strings.Repeat("a", 65)),
		`{"key":1234,"id":"pas ada"}`,
	}
	for _, cuerpo := range casos {
		rec := e.pedirEscucha("sesion-de-prueba", cuerpo, true)
		comprobarError(t, rec, 400, "El identificador de la pasada no es válido")
	}
	if e.plex.contar() != 0 {
		t.Errorf("peticiones a Plex = %d, se esperaban 0", e.plex.contar())
	}
}

// TestJSONInvalido comprueba el 400 de un cuerpo que no es JSON.
func TestJSONInvalido(t *testing.T) {
	e := nuevoEntorno(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("Plex no debería recibir ninguna petición")
	})
	rec := e.pedirEscucha("sesion-de-prueba", `<html>`, true)
	comprobarError(t, rec, 400, "JSON inválido")
}

// TestPlexFalla comprueba el 502 cuando Plex contesta fuera de 2xx, sin que el
// registro lleve el token ni una query.
func TestPlexFalla(t *testing.T) {
	e := nuevoEntorno(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	rec := e.pedirEscucha("sesion-de-prueba", `{"key":1234,"id":"pasada-1"}`, true)
	comprobarError(t, rec, 502, "Plex no anotó la escucha")

	registro := e.registro.String()
	if !strings.Contains(registro, "1234") {
		t.Errorf("el registro no menciona la pista: %q", registro)
	}
	if strings.Contains(registro, tokenPrueba) || strings.Contains(registro, "?") {
		t.Errorf("el registro lleva un dato que no debe: %q", registro)
	}
}

// TestPuertoCerrado comprueba el 502 de red sin token en el registro.
func TestPuertoCerrado(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	base := srv.URL
	srv.Close()
	e := montarEntorno(t, base, nil)

	rec := e.pedirEscucha("sesion-de-prueba", `{"key":1234,"id":"pasada-1"}`, true)
	comprobarError(t, rec, 502, "No se pudo conectar con Plex")

	if registro := e.registro.String(); strings.Contains(registro, tokenPrueba) {
		t.Errorf("el registro lleva el token: %q", registro)
	}
}

// TestIndiceApuntadoTrasExito: una escucha que Plex anota se apunta también al
// índice, con el momento tomado antes de llamar a Plex.
func TestIndiceApuntadoTrasExito(t *testing.T) {
	e := nuevoEntorno(t, responderOK)
	antes := time.Now().UnixMilli()
	rec := e.pedirEscucha("sesion-de-prueba", `{"key":1234,"id":"pasada-1"}`, true)
	comprobarJSON(t, rec, 200, map[string]any{"ok": true})

	if e.indice.cuantos() != 1 {
		t.Fatalf("apuntes al índice = %d, se esperaba 1", e.indice.cuantos())
	}
	ap := e.indice.ultimo()
	if ap.clave != 1234 {
		t.Errorf("clave apuntada = %d, se esperaba 1234", ap.clave)
	}
	if ap.servidor.MachineID != "m1" {
		t.Errorf("servidor apuntado = %q, se esperaba m1", ap.servidor.MachineID)
	}
	ahora := time.Now().UnixMilli()
	if ap.en < antes || ap.en > ahora {
		t.Errorf("en = %d, fuera de [%d, %d]", ap.en, antes, ahora)
	}
}

// TestIndiceNoApuntadoSiPlexFalla: sin scrobble no hay nada que parchear.
func TestIndiceNoApuntadoSiPlexFalla(t *testing.T) {
	e := nuevoEntorno(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	rec := e.pedirEscucha("sesion-de-prueba", `{"key":1234,"id":"pasada-1"}`, true)
	comprobarError(t, rec, 502, "Plex no anotó la escucha")
	if e.indice.cuantos() != 0 {
		t.Errorf("apuntes al índice = %d, se esperaban 0", e.indice.cuantos())
	}
}

// TestIndiceNoApuntadoSiDuplicada: la segunda pasada no se apunta otra vez.
func TestIndiceNoApuntadoSiDuplicada(t *testing.T) {
	e := nuevoEntorno(t, responderOK)
	e.pedirEscucha("sesion-de-prueba", `{"key":1234,"id":"pasada-1"}`, true)
	rec := e.pedirEscucha("sesion-de-prueba", `{"key":1234,"id":"pasada-1"}`, true)
	comprobarJSON(t, rec, 200, map[string]any{"ok": true, "duplicada": true})
	if e.indice.cuantos() != 1 {
		t.Errorf("apuntes al índice = %d, se esperaba 1", e.indice.cuantos())
	}
}

// TestMapaIdempotencia comprueba las marcas caducadas y la poda del mapa.
func TestMapaIdempotencia(t *testing.T) {
	t.Run("hecha responde duplicada", func(t *testing.T) {
		e := nuevoEntorno(t, responderOK)
		e.rutas.mu.Lock()
		e.rutas.pasadas["vieja"] = estadoPasada{estado: hecha, en: time.Now()}
		e.rutas.mu.Unlock()

		rec := e.pedirEscucha("sesion-de-prueba", `{"key":1234,"id":"vieja"}`, true)
		comprobarJSON(t, rec, 200, map[string]any{"ok": true, "duplicada": true})
		if e.plex.contar() != 0 {
			t.Errorf("peticiones a Plex = %d, se esperaban 0", e.plex.contar())
		}
	})

	t.Run("en curso caducada se deja repetir", func(t *testing.T) {
		e := nuevoEntorno(t, responderOK)
		e.rutas.mu.Lock()
		e.rutas.pasadas["vieja"] = estadoPasada{estado: enCurso, en: time.Now().Add(-vidaEnCurso - time.Second)}
		e.rutas.mu.Unlock()

		rec := e.pedirEscucha("sesion-de-prueba", `{"key":1234,"id":"vieja"}`, true)
		comprobarJSON(t, rec, 200, map[string]any{"ok": true})
		if e.plex.contar() != 1 {
			t.Errorf("peticiones a Plex = %d, se esperaba 1", e.plex.contar())
		}
	})

	t.Run("las caducadas se podan al pasar el tope", func(t *testing.T) {
		e := nuevoEntorno(t, responderOK)
		e.rutas.mu.Lock()
		for i := 0; i < maxPasadas; i++ {
			e.rutas.pasadas[fmt.Sprintf("p%d", i)] = estadoPasada{estado: enCurso, en: time.Now().Add(-time.Hour)}
		}
		e.rutas.mu.Unlock()

		rec := e.pedirEscucha("sesion-de-prueba", `{"key":1234,"id":"nueva"}`, true)
		comprobarJSON(t, rec, 200, map[string]any{"ok": true})

		e.rutas.mu.Lock()
		cuantas := len(e.rutas.pasadas)
		_, hayNueva := e.rutas.pasadas["nueva"]
		e.rutas.mu.Unlock()
		if cuantas > maxPasadas {
			t.Errorf("el mapa quedó en %d entradas, por encima de %d", cuantas, maxPasadas)
		}
		if !hayNueva {
			t.Error("la poda se llevó la pasada nueva")
		}
	})
}

// almacenTiempo crea el almacén del tiempo oído en un directorio temporal y lo
// deja puesto en las rutas.
func (e *entorno) almacenTiempo(t *testing.T) *tiempo.Almacen {
	t.Helper()
	a, err := tiempo.Cargar(filepath.Join(e.dir, "lauds-tiempo.json"))
	if err != nil {
		t.Fatalf("no se pudo crear el almacén del tiempo: %v", err)
	}
	e.rutas.Tiempo = a
	return a
}

// sesionConUsuario crea una sesión con cuenta y devuelve su identificador.
func (e *entorno) sesionConUsuario(t *testing.T, usuario string) string {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, RutaTiempo, nil)
	s := e.rutas.Sesiones.Asegurar(httptest.NewRecorder(), req)
	e.rutas.Sesiones.Actualizar(s.ID, func(x *sesiones.Sesion) {
		x.User = &sesiones.Usuario{Username: usuario}
	})
	return s.ID
}

// pedirTiempo atiende un POST /api/escucha/tiempo con la cookie dada.
func (e *entorno) pedirTiempo(cookie, cuerpo string) *httptest.ResponseRecorder {
	e.t.Helper()
	req := httptest.NewRequest(http.MethodPost, RutaTiempo, strings.NewReader(cuerpo))
	req.Header.Set("X-GB", "1")
	if cookie != "" {
		req.Header.Set("Cookie", "gbsid="+cookie)
	}
	rec := httptest.NewRecorder()
	e.enrutador.Atender(rec, req)
	return rec
}

// TestTiempoValido comprueba el 204 y que los segundos acaban en la fila del
// usuario de la sesión.
func TestTiempoValido(t *testing.T) {
	e := nuevoEntorno(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("Plex no debería recibir ninguna petición")
	})
	almacen := e.almacenTiempo(t)
	cookie := e.sesionConUsuario(t, "ana")

	rec := e.pedirTiempo(cookie, `{"segundos":90}`)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("estado = %d, se esperaba 204 (cuerpo %q)", rec.Code, rec.Body.String())
	}
	filas := almacen.Filas()
	if len(filas) != 1 {
		t.Fatalf("Filas = %+v, se esperaba una fila", filas)
	}
	if filas[0].Usuario != "ana" || filas[0].Segundos != 90 {
		t.Errorf("fila = %+v, se esperaba {ana 90}", filas[0])
	}
	if e.plex.contar() != 0 {
		t.Errorf("peticiones a Plex = %d, se esperaban 0", e.plex.contar())
	}
}

// TestTiempoFueraDeRango comprueba los 400 de 0, negativo y más de una hora.
func TestTiempoFueraDeRango(t *testing.T) {
	e := nuevoEntorno(t, responderOK)
	almacen := e.almacenTiempo(t)
	cookie := e.sesionConUsuario(t, "ana")

	for _, cuerpo := range []string{
		`{"segundos":0}`,
		`{"segundos":-5}`,
		`{"segundos":3601}`,
	} {
		rec := e.pedirTiempo(cookie, cuerpo)
		comprobarError(t, rec, http.StatusBadRequest, "Los segundos tienen que estar entre 1 y 3600")
	}
	if filas := almacen.Filas(); len(filas) != 0 {
		t.Errorf("Filas = %+v, no debía guardarse nada", filas)
	}
}

// TestTiempoSinSesion comprueba el 401 sin cookie y con una sesión sin cuenta.
func TestTiempoSinSesion(t *testing.T) {
	e := nuevoEntorno(t, responderOK)
	almacen := e.almacenTiempo(t)

	for _, cookie := range []string{"", "sesion-de-prueba"} {
		rec := e.pedirTiempo(cookie, `{"segundos":30}`)
		comprobarError(t, rec, http.StatusUnauthorized, "Sesión no iniciada")
	}
	if filas := almacen.Filas(); len(filas) != 0 {
		t.Errorf("Filas = %+v, no debía guardarse nada", filas)
	}
}

// TestTiempoNoDisponible comprueba el 503 sin almacén montado.
func TestTiempoNoDisponible(t *testing.T) {
	e := nuevoEntorno(t, responderOK)
	cookie := e.sesionConUsuario(t, "ana")

	rec := e.pedirTiempo(cookie, `{"segundos":30}`)
	comprobarError(t, rec, http.StatusServiceUnavailable, "El tiempo de escucha no está disponible")
}

// TestTiempoErrorEscritura comprueba el 500 y la línea [registro] cuando el
// almacén no puede escribir.
func TestTiempoErrorEscritura(t *testing.T) {
	e := nuevoEntorno(t, responderOK)
	almacen := e.almacenTiempo(t)
	cookie := e.sesionConUsuario(t, "ana")
	if err := os.RemoveAll(e.dir); err != nil {
		t.Fatalf("no se pudo borrar el directorio de datos: %v", err)
	}

	rec := e.pedirTiempo(cookie, `{"segundos":30}`)
	comprobarError(t, rec, http.StatusInternalServerError, "No se pudo guardar el tiempo de escucha")
	if registro := e.registro.String(); !strings.Contains(registro, "[registro]") {
		t.Errorf("el registro no lleva [registro]: %q", registro)
	}
	if filas := almacen.Filas(); len(filas) != 0 {
		t.Errorf("Filas = %+v, no debía guardarse nada", filas)
	}
}
