package biblioteca

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/indice"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/sesiones"
	"lauds/modules/lauds/servidor/web"
)

const tokenSecreto = "SECRETO"

// seccionesJSON es la respuesta de /library/sections que usan casi todas las
// pruebas: las secciones 5, 1 y 7.
const seccionesJSON = `{"MediaContainer":{"Directory":[` +
	`{"key":"5","title":"Música","Location":[{"path":"/m1"},{"path":"/m2"}]},` +
	`{"key":"1","title":"Otra","Location":[{"path":"/o"}]},` +
	`{"key":"7","title":"Siete","Location":[{"path":"/s"}]}]}}`

// peticion es una petición recibida por el Plex falso.
type peticion struct {
	metodo string
	uri    string // r.URL.EscapedPath()
	raw    string // r.URL.RawQuery
	token  string
}

// plexFalso es un servidor de Plex de prueba que guarda lo que recibe.
type plexFalso struct {
	srv       *httptest.Server
	mu        sync.Mutex
	recibidas []peticion
}

// nuevoPlexFalso levanta el servidor en 127.0.0.1 y lo cierra en el Cleanup.
func nuevoPlexFalso(t *testing.T, manejar func(http.ResponseWriter, *http.Request)) *plexFalso {
	t.Helper()
	f := &plexFalso{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.recibidas = append(f.recibidas, peticion{
			metodo: r.Method,
			uri:    r.URL.EscapedPath(),
			raw:    r.URL.RawQuery,
			token:  r.Header.Get("X-Plex-Token"),
		})
		f.mu.Unlock()
		manejar(w, r)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

// vistas devuelve una copia de las peticiones recibidas, en orden.
func (f *plexFalso) vistas() []peticion {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]peticion(nil), f.recibidas...)
}

// respuestas es lo que responde el Plex falso en cada camino. Un campo nil usa
// la respuesta por defecto.
type respuestas struct {
	secciones func() (int, string)
	refresh   func(seccion int64) (int, string)
	all       func(seccion int64, tipo string) (int, string)
	rate      func() (int, string)
	metadata  func(clave string) (int, string)
}

// escribir manda estado y cuerpo.
func escribir(w http.ResponseWriter, estado int, cuerpo string) {
	w.WriteHeader(estado)
	_, _ = io.WriteString(w, cuerpo)
}

// porCamino reparte la petición según el final del camino, como pide el
// contrato, sin http.ServeMux (que redirigiría //identity).
func porCamino(rs respuestas) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/library/sections"):
			estado, cuerpo := 200, seccionesJSON
			if rs.secciones != nil {
				estado, cuerpo = rs.secciones()
			}
			escribir(w, estado, cuerpo)
		case strings.HasSuffix(r.URL.Path, "/refresh"):
			estado, cuerpo := 200, ""
			if rs.refresh != nil {
				estado, cuerpo = rs.refresh(seccionDeCamino(r.URL.Path))
			}
			escribir(w, estado, cuerpo)
		case strings.HasSuffix(r.URL.Path, "/all"):
			estado, cuerpo := 200, `{"MediaContainer":{"size":0}}`
			if rs.all != nil {
				estado, cuerpo = rs.all(seccionDeCamino(r.URL.Path), r.URL.Query().Get("type"))
			}
			escribir(w, estado, cuerpo)
		case strings.HasSuffix(r.URL.Path, "/:/rate"):
			estado, cuerpo := 200, ""
			if rs.rate != nil {
				estado, cuerpo = rs.rate()
			}
			escribir(w, estado, cuerpo)
		case strings.HasPrefix(r.URL.Path, "/library/metadata/"):
			estado, cuerpo := 200, ""
			if rs.metadata != nil {
				estado, cuerpo = rs.metadata(strings.TrimPrefix(r.URL.Path, "/library/metadata/"))
			}
			escribir(w, estado, cuerpo)
		default:
			escribir(w, 200, "")
		}
	}
}

// seccionDeCamino saca el id de /library/sections/<id>/...
func seccionDeCamino(camino string) int64 {
	partes := strings.Split(strings.Trim(camino, "/"), "/")
	if len(partes) >= 3 && partes[0] == "library" && partes[1] == "sections" {
		n, _ := strconv.ParseInt(partes[2], 10, 64)
		return n
	}
	return 0
}

// almacenNuevo crea un almacén de sesiones con una sesión nueva, sin servidor.
func almacenNuevo(t *testing.T) (*sesiones.Almacen, string) {
	t.Helper()
	almacen := sesiones.Cargar(filepath.Join(t.TempDir(), "sessions.json"))
	s := almacen.Asegurar(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	return almacen, s.ID
}

// ponerServidor le pone a la sesión un servidor Plex con esa base.
func ponerServidor(almacen *sesiones.Almacen, id, baseURI string) {
	almacen.Actualizar(id, func(x *sesiones.Sesion) {
		x.Server = &plex.Servidor{
			BaseURI:   baseURI,
			Token:     tokenSecreto,
			Nombre:    "casa",
			MachineID: "maquina-1",
		}
	})
}

// montarBase deja una sesión apuntando a base y registra las rutas.
func montarBase(t *testing.T, base string) (*web.Enrutador, *Rutas, string) {
	t.Helper()
	almacen, id := almacenNuevo(t)
	ponerServidor(almacen, id, base)
	cliente := plex.Nuevo("id-prueba")
	rutas := &Rutas{
		Plex:     cliente,
		Sesiones: almacen,
		Indice:   indice.Nuevo(cliente, t.TempDir()),
	}
	e := web.NuevoEnrutador()
	rutas.Registrar(e)
	return e, rutas, id
}

// montar deja una sesión apuntando al Plex falso.
func montar(t *testing.T, f *plexFalso) (*web.Enrutador, *Rutas, string) {
	t.Helper()
	return montarBase(t, f.srv.URL)
}

// pedir atiende una petición y devuelve si casó con alguna ruta.
func pedir(e *web.Enrutador, metodo, ruta, cuerpo, id string, cabeceras map[string]string) (bool, *httptest.ResponseRecorder) {
	var lector io.Reader
	if cuerpo != "" {
		lector = strings.NewReader(cuerpo)
	}
	req := httptest.NewRequest(metodo, ruta, lector)
	if id != "" {
		req.Header.Set("Cookie", "gbsid="+id)
	}
	for k, v := range cabeceras {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	casada := e.Atender(rec, req)
	return casada, rec
}

// xgb es la cabecera que exigen las escrituras.
func xgb() map[string]string { return map[string]string{"X-GB": "1"} }

// puertoCerrado devuelve la URL de un servidor ya cerrado.
func puertoCerrado(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := srv.URL
	srv.Close()
	return url
}

// comprobarJSON compara el cuerpo de la respuesta como JSON analizado.
func comprobarJSON(t *testing.T, rec *httptest.ResponseRecorder, esperado string) {
	t.Helper()
	var got, want any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("la respuesta no es JSON: %q (%v)", rec.Body.String(), err)
	}
	if err := json.Unmarshal([]byte(esperado), &want); err != nil {
		t.Fatalf("el esperado no es JSON: %q (%v)", esperado, err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("cuerpo = %s; se esperaba %s", rec.Body.String(), esperado)
	}
}

// comprobarError exige el estado y el mensaje de {"error":"m"}.
func comprobarError(t *testing.T, rec *httptest.ResponseRecorder, estado int, mensaje string) {
	t.Helper()
	if rec.Code != estado {
		t.Errorf("estado = %d; se esperaba %d (%s)", rec.Code, estado, rec.Body.String())
	}
	comprobarJSON(t, rec, `{"error":`+strconv.Quote(mensaje)+`}`)
}

// descomprimir abre el cuerpo gzip de un índice.
func descomprimir(t *testing.T, gz []byte) []byte {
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
	return datos
}

// registro es un búfer de log con cerrojo: el Plex falso escribe desde otra
// gorrutina.
type registro struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (r *registro) Write(datos []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.buf.Write(datos)
}

func (r *registro) String() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.buf.String()
}

// capturarRegistro redirige el log a un búfer y lo restaura en el Cleanup.
func capturarRegistro(t *testing.T) *registro {
	t.Helper()
	r := &registro{}
	anterior := log.Writer()
	log.SetOutput(r)
	t.Cleanup(func() { log.SetOutput(anterior) })
	return r
}

// sinSecreto falla si el registro o alguno de los cuerpos lleva el token.
func sinSecreto(t *testing.T, reg *registro, cuerpos ...string) {
	t.Helper()
	if strings.Contains(reg.String(), "SECRET") {
		t.Errorf("el registro contiene el token: %q", reg.String())
	}
	for _, cuerpo := range cuerpos {
		if strings.Contains(cuerpo, "SECRET") {
			t.Errorf("un cuerpo contiene el token: %q", cuerpo)
		}
	}
}

// tieneCamino dice si Plex recibió alguna petición a ese camino exacto.
func tieneCamino(f *plexFalso, camino string) bool {
	for _, v := range f.vistas() {
		if v.uri == camino {
			return true
		}
	}
	return false
}

// esperarA mira cond cada 5 ms y falla a los 100 ms.
func esperarA(t *testing.T, cond func() bool) {
	t.Helper()
	limite := time.Now().Add(100 * time.Millisecond)
	for time.Now().Before(limite) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("la condición no se cumplió en 100 ms")
}

func TestRutasRegistradas(t *testing.T) {
	reg := capturarRegistro(t)
	f := nuevoPlexFalso(t, porCamino(respuestas{}))
	e, _, id := montar(t, f)

	casos := []struct {
		metodo string
		ruta   string
		casa   bool
	}{
		{http.MethodGet, "/api/library/index", true},
		{http.MethodGet, "/api/library/status", true},
		{http.MethodGet, "/api/library/version", true},
		{http.MethodPost, "/api/library/scan", true},
		{http.MethodGet, "/api/library/scan", true},
		{http.MethodPut, "/api/rate/7", true},
		{http.MethodPut, "/api/meta/7", true},
		{http.MethodPost, "/api/meta/batch", true},
		{http.MethodPost, "/api/meta/7/refresh", true},
		{http.MethodDelete, "/api/rate/7", false},
		{http.MethodPost, "/api/library/index", false},
		{http.MethodGet, "/api/meta/batch", false},
	}
	for _, caso := range casos {
		var cabeceras map[string]string
		if caso.metodo != http.MethodGet && caso.metodo != http.MethodHead {
			cabeceras = xgb()
		}
		casada, rec := pedir(e, caso.metodo, caso.ruta, "", id, cabeceras)
		if casada != caso.casa {
			t.Errorf("%s %s: Atender = %v; se esperaba %v", caso.metodo, caso.ruta, casada, caso.casa)
		}
		if !caso.casa && (rec.Code != http.StatusOK || rec.Body.Len() != 0) {
			t.Errorf("%s %s: escribió estado %d, cuerpo %q", caso.metodo, caso.ruta, rec.Code, rec.Body.String())
		}
	}

	// POST y GET sobre /api/library/scan acaban en manejadores distintos: el
	// POST dispara el escaneo (refresh) y el GET consulta las secciones.
	antes := len(f.vistas())
	_, _ = pedir(e, http.MethodPost, "/api/library/scan?section=7", "", id, xgb())
	vistas := f.vistas()[antes:]
	if len(vistas) != 1 || vistas[0].metodo != http.MethodGet ||
		vistas[0].uri != "/library/sections/7/refresh" {
		t.Errorf("POST scan = %#v", vistas)
	}
	antes = len(f.vistas())
	_, _ = pedir(e, http.MethodGet, "/api/library/scan?section=7", "", id, nil)
	vistas = f.vistas()[antes:]
	if len(vistas) == 0 || vistas[0].uri != "/library/sections" {
		t.Errorf("GET scan = %#v", vistas)
	}
	sinSecreto(t, reg)
}

func TestSesion(t *testing.T) {
	reg := capturarRegistro(t)
	f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("Plex recibió %s %s sin sesión", r.Method, r.URL.RequestURI())
	})

	// Las tres formas de quedarse sin servidor.
	almacenVacio, idVacio := almacenNuevo(t)
	ponerServidor(almacenVacio, idVacio, "")
	almacenSin, idSin := almacenNuevo(t)

	rutasPrueba := []struct {
		metodo string
		ruta   string
		cuerpo string
	}{
		{http.MethodGet, "/api/library/index?section=5", ""},
		{http.MethodGet, "/api/library/status?section=5", ""},
		{http.MethodGet, "/api/library/version?section=5", ""},
		{http.MethodPost, "/api/library/scan?section=7", ""},
		{http.MethodGet, "/api/library/scan?section=7", ""},
		{http.MethodPut, "/api/rate/7", `{"rating":8}`},
		{http.MethodPut, "/api/meta/7", `{"fields":{"title":"x"}}`},
		{http.MethodPost, "/api/meta/batch", `{"edits":[{"key":7,"fields":{"title":"x"}}]}`},
		{http.MethodPost, "/api/meta/7/refresh", ""},
	}
	sesionesPrueba := []struct {
		nombre  string
		almacen *sesiones.Almacen
		id      string
	}{
		{"sin cookie", almacenVacio, ""},
		{"sesión sin servidor", almacenSin, idSin},
		{"servidor con BaseURI vacío", almacenVacio, idVacio},
	}
	for _, sp := range sesionesPrueba {
		almacen := sp.almacen
		cliente := plex.Nuevo("id-prueba")
		rutas := &Rutas{Plex: cliente, Sesiones: almacen, Indice: indice.Nuevo(cliente, t.TempDir())}
		e := web.NuevoEnrutador()
		rutas.Registrar(e)
		for _, r := range rutasPrueba {
			var cabeceras map[string]string
			if r.metodo != http.MethodGet {
				cabeceras = xgb()
			}
			_, rec := pedir(e, r.metodo, r.ruta, r.cuerpo, sp.id, cabeceras)
			if rec.Code != http.StatusUnauthorized {
				t.Errorf("%s %s %s: estado = %d; se esperaba 401", sp.nombre, r.metodo, r.ruta, rec.Code)
			}
			comprobarJSON(t, rec, `{"error":"Sesión sin servidor Plex configurado"}`)
			if rec.Header().Get("Set-Cookie") != "" {
				t.Errorf("%s %s: puso Set-Cookie %q", sp.nombre, r.ruta, rec.Header().Get("Set-Cookie"))
			}
		}
	}
	if len(f.vistas()) != 0 {
		t.Errorf("Plex recibió %d peticiones sin sesión", len(f.vistas()))
	}

	// Con servidor, ninguna de las siete responde un Set-Cookie.
	fSesion := nuevoPlexFalso(t, porCamino(respuestas{}))
	e, _, id := montar(t, fSesion)
	for _, r := range rutasPrueba {
		var cabeceras map[string]string
		if r.metodo != http.MethodGet {
			cabeceras = xgb()
		}
		_, rec := pedir(e, r.metodo, r.ruta, r.cuerpo, id, cabeceras)
		if rec.Header().Get("Set-Cookie") != "" {
			t.Errorf("con sesión de prueba, %s %s puso Set-Cookie", r.metodo, r.ruta)
		}
	}
	sinSecreto(t, reg)
}

func TestCabeceraXGB(t *testing.T) {
	reg := capturarRegistro(t)

	// Las mutaciones sin X-GB no llegan a Plex.
	f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("Plex recibió %s %s con X-GB inválido", r.Method, r.URL.RequestURI())
	})
	e, _, id := montar(t, f)
	mutaciones := []struct {
		metodo string
		ruta   string
		cuerpo string
	}{
		{http.MethodPut, "/api/rate/7", `{"rating":8}`},
		{http.MethodPut, "/api/meta/7", `{"fields":{"title":"x"}}`},
		{http.MethodPost, "/api/meta/batch", `{"edits":[{"key":7,"fields":{"title":"x"}}]}`},
		{http.MethodPost, "/api/meta/7/refresh", ""},
	}
	for _, r := range mutaciones {
		for i, cab := range []map[string]string{{}, {"X-GB": "2"}, {"X-GB": "1 "}} {
			_, rec := pedir(e, r.metodo, r.ruta, r.cuerpo, id, cab)
			if rec.Code != http.StatusForbidden {
				t.Errorf("%s %s con la cabecera %d: estado = %d", r.metodo, r.ruta, i, rec.Code)
			}
			comprobarJSON(t, rec, `{"error":"Falta cabecera X-GB"}`)
		}
	}
	if len(f.vistas()) != 0 {
		t.Errorf("Plex recibió %d peticiones con X-GB inválido", len(f.vistas()))
	}

	// Las rutas GET no necesitan la cabecera.
	fGet := nuevoPlexFalso(t, porCamino(respuestas{}))
	eGet, _, idGet := montar(t, fGet)
	for _, ruta := range []string{
		"/api/library/index?section=5",
		"/api/library/status?section=5",
		"/api/library/scan?section=7",
	} {
		_, rec := pedir(eGet, http.MethodGet, ruta, "", idGet, nil)
		if rec.Code == http.StatusForbidden {
			t.Errorf("GET %s pidió X-GB: %d", ruta, rec.Code)
		}
	}
	sinSecreto(t, reg)
}

func TestSeccionQuery(t *testing.T) {
	reg := capturarRegistro(t)

	validos := []struct {
		nombre   string
		consulta string
		seccion  int64
	}{
		{"5", "section=5", 5},
		{"%205", "section=%205", 5},
		{"+5", "section=+5", 5},
		{"%2B5", "section=%2B5", 5},
		{"5abc", "section=5abc", 5},
		{"5.9", "section=5.9", 5},
		{"5%ZZ", "section=5%ZZ", 5},
		{"1e3", "section=1e3", 1},
	}
	for _, caso := range validos {
		t.Run("index "+caso.nombre, func(t *testing.T) {
			f := nuevoPlexFalso(t, porCamino(respuestas{}))
			e, _, id := montar(t, f)
			_, rec := pedir(e, http.MethodGet, "/api/library/index?"+caso.consulta, "", id, nil)
			if rec.Code != http.StatusOK {
				t.Fatalf("estado = %d (%s)", rec.Code, rec.Body.String())
			}
			camino := "/library/sections/" + strconv.FormatInt(caso.seccion, 10) + "/all"
			if !tieneCamino(f, camino) {
				t.Errorf("Plex no recibió %s: %#v", camino, f.vistas())
			}
		})
	}

	// La misma lectura de la sección vale para el POST y el GET del escaneo.
	f := nuevoPlexFalso(t, porCamino(respuestas{}))
	e, _, id := montar(t, f)
	_, rec := pedir(e, http.MethodPost, "/api/library/scan?section=%205", "", id, xgb())
	if rec.Code != http.StatusOK {
		t.Fatalf("POST scan: estado = %d (%s)", rec.Code, rec.Body.String())
	}
	if !tieneCamino(f, "/library/sections/5/refresh") {
		t.Errorf("POST scan no pidió el refresh de la 5: %#v", f.vistas())
	}
	_, rec = pedir(e, http.MethodGet, "/api/library/scan?section=+5", "", id, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET scan: estado = %d (%s)", rec.Code, rec.Body.String())
	}
	if !tieneCamino(f, "/library/sections/5/all") {
		t.Errorf("GET scan no pidió el conteo de la 5: %#v", f.vistas())
	}

	invalidos := []string{
		"",
		"section=",
		"section=0",
		"section=-0",
		"section=00",
		"section=abc",
		"section=0x10",
		"section=%ZZ5",
		"section=abc&section=5",
	}
	for _, consulta := range invalidos {
		t.Run("inválido "+consulta, func(t *testing.T) {
			f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) {
				t.Errorf("Plex recibió %s %s con una sección ilegible", r.Method, r.URL.RequestURI())
			})
			e, _, id := montar(t, f)
			for _, ruta := range []string{
				"/api/library/index?" + consulta,
				"/api/library/scan?" + consulta,
			} {
				_, rec := pedir(e, http.MethodGet, ruta, "", id, nil)
				comprobarError(t, rec, http.StatusBadRequest, "Falta ?section=")
			}
			_, rec := pedir(e, http.MethodPost, "/api/library/scan?"+consulta, "", id, xgb())
			comprobarError(t, rec, http.StatusBadRequest, "Falta ?section=")
			if len(f.vistas()) != 0 {
				t.Errorf("Plex recibió %d peticiones con una sección ilegible", len(f.vistas()))
			}
		})
	}

	t.Run("negativa da 404", func(t *testing.T) {
		f := nuevoPlexFalso(t, porCamino(respuestas{}))
		e, _, id := montar(t, f)
		_, rec := pedir(e, http.MethodGet, "/api/library/index?section=-3", "", id, nil)
		comprobarError(t, rec, http.StatusNotFound, "Sección no encontrada")
		if len(f.vistas()) == 0 || f.vistas()[0].uri != "/library/sections" {
			t.Errorf("no se preguntó a Plex: %#v", f.vistas())
		}
	})
	sinSecreto(t, reg)
}

func TestIndice(t *testing.T) {
	reg := capturarRegistro(t)
	f := nuevoPlexFalso(t, porCamino(respuestas{}))
	e, _, id := montar(t, f)

	_, rec := pedir(e, http.MethodGet, "/api/library/index?section=5", "", id, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("estado = %d (%s)", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
		t.Errorf("Content-Encoding = %q", got)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
		t.Errorf("Content-Type = %q", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
		t.Errorf("Cache-Control = %q", got)
	}
	etag := rec.Header().Get("ETag")
	if etag == "" {
		t.Fatal("ETag vacío")
	}

	var v map[string]any
	if err := json.Unmarshal(descomprimir(t, rec.Body.Bytes()), &v); err != nil {
		t.Fatalf("el índice no es JSON: %v", err)
	}
	seccion, ok := v["section"].(map[string]any)
	if !ok {
		t.Fatalf("section = %#v", v["section"])
	}
	esperada := map[string]any{"id": float64(5), "title": "Música", "locations": []any{"/m1", "/m2"}}
	if !reflect.DeepEqual(seccion, esperada) {
		t.Errorf("section = %#v; se esperaba %#v", seccion, esperada)
	}
	sinSecreto(t, reg, rec.Body.String(), rec.Header().Get("ETag"))
}

func TestVersionDelIndice(t *testing.T) {
	reg := capturarRegistro(t)
	f := nuevoPlexFalso(t, porCamino(respuestas{}))
	e, _, id := montar(t, f)

	leer := func() map[string]any {
		t.Helper()
		_, rec := pedir(e, http.MethodGet, "/api/library/version?section=5", "", id, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("estado = %d (%s)", rec.Code, rec.Body.String())
		}
		var v map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
			t.Fatalf("la versión no es JSON: %q (%v)", rec.Body.String(), err)
		}
		return v
	}

	// Antes de construir nada: sin builtAt y sin hablar con Plex.
	inicial := leer()
	if inicial["builtAt"] != nil {
		t.Errorf("versión inicial = %#v; se esperaba {builtAt:null}", inicial)
	}
	if _, hay := inicial["version"]; hay {
		t.Error("la versión no debe llevar generación: el navegador solo usa builtAt")
	}
	if n := len(f.vistas()); n != 0 {
		t.Errorf("la versión inicial habló con Plex: %d peticiones", n)
	}

	// Construir el índice publica su marca de reconstrucción.
	if _, rec := pedir(e, http.MethodGet, "/api/library/index?section=5", "", id, nil); rec.Code != http.StatusOK {
		t.Fatalf("índice: estado = %d (%s)", rec.Code, rec.Body.String())
	}
	antes := len(f.vistas())
	primera := leer()
	if primera["builtAt"] == nil {
		t.Errorf("versión tras construir = %#v; se esperaba builtAt no nulo", primera)
	}
	if n := len(f.vistas()); n != antes {
		t.Errorf("pedir la versión habló con Plex: %d peticiones nuevas", n-antes)
	}

	// Una reconstrucción forzada publica una marca de tiempo nueva.
	time.Sleep(2 * time.Millisecond)
	if _, rec := pedir(e, http.MethodGet, "/api/library/index?section=5&refresh=1", "", id, nil); rec.Code != http.StatusOK {
		t.Fatalf("refresco: estado = %d (%s)", rec.Code, rec.Body.String())
	}
	segunda := leer()
	if segunda["builtAt"] == nil || segunda["builtAt"] == primera["builtAt"] {
		t.Errorf("builtAt tras refrescar = %#v; se esperaba distinto de %#v", segunda["builtAt"], primera["builtAt"])
	}
	sinSecreto(t, reg)
}

func TestIndiceCondicional(t *testing.T) {
	reg := capturarRegistro(t)
	f := nuevoPlexFalso(t, porCamino(respuestas{}))
	e, _, id := montar(t, f)

	_, rec := pedir(e, http.MethodGet, "/api/library/index?section=5", "", id, nil)
	etag := rec.Header().Get("ETag")
	if rec.Code != http.StatusOK || etag == "" {
		t.Fatalf("primera petición: estado = %d, ETag = %q", rec.Code, etag)
	}

	_, rec = pedir(e, http.MethodGet, "/api/library/index?section=5", "", id,
		map[string]string{"If-None-Match": etag})
	if rec.Code != http.StatusNotModified {
		t.Fatalf("estado = %d; se esperaba 304 (%s)", rec.Code, rec.Body.String())
	}
	if rec.Body.Len() != 0 {
		t.Errorf("el 304 trae cuerpo %q", rec.Body.String())
	}
	if got := rec.Header().Get("Content-Length"); got != "" {
		t.Errorf("Content-Length = %q; se esperaba ninguno", got)
	}
	if got := rec.Header().Get("ETag"); got != etag {
		t.Errorf("ETag = %q; se esperaba %q", got, etag)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q", got)
	}

	_, rec = pedir(e, http.MethodGet, "/api/library/index?section=5", "", id,
		map[string]string{"If-None-Match": `"otro"`})
	if rec.Code != http.StatusOK {
		t.Fatalf("estado = %d; se esperaba 200", rec.Code)
	}
	if rec.Header().Get("Content-Encoding") != "gzip" || rec.Body.Len() == 0 {
		t.Errorf("el 200 no trae el cuerpo comprimido")
	}
	sinSecreto(t, reg)
}

func TestIndiceRefrescar(t *testing.T) {
	reg := capturarRegistro(t)
	f := nuevoPlexFalso(t, porCamino(respuestas{}))
	e, _, id := montar(t, f)

	contar := func() int {
		n := 0
		for _, v := range f.vistas() {
			if v.uri == "/library/sections/5/all" {
				n++
			}
		}
		return n
	}

	if _, rec := pedir(e, http.MethodGet, "/api/library/index?section=5", "", id, nil); rec.Code != http.StatusOK {
		t.Fatalf("primera: estado = %d (%s)", rec.Code, rec.Body.String())
	}
	inicial := contar()
	if inicial != 3 {
		t.Fatalf("páginas iniciales = %d; se esperaban 3", inicial)
	}

	for _, consulta := range []string{"refresh=0", "refresh=true", ""} {
		_, rec := pedir(e, http.MethodGet, "/api/library/index?section=5&"+consulta, "", id, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("%q: estado = %d", consulta, rec.Code)
		}
	}
	if n := contar(); n != inicial {
		t.Errorf("sin refresh se pidieron %d páginas; se esperaban %d", n, inicial)
	}

	_, rec := pedir(e, http.MethodGet, "/api/library/index?section=5&refresh=1", "", id, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("refresh=1: estado = %d", rec.Code)
	}
	if n := contar(); n != inicial+3 {
		t.Errorf("refresh=1 pidió %d páginas; se esperaban %d", n, inicial+3)
	}
	sinSecreto(t, reg)
}

func TestIndiceErrores(t *testing.T) {
	reg := capturarRegistro(t)

	t.Run("sección que no está", func(t *testing.T) {
		f := nuevoPlexFalso(t, porCamino(respuestas{}))
		e, _, id := montar(t, f)
		_, rec := pedir(e, http.MethodGet, "/api/library/index?section=9", "", id, nil)
		comprobarError(t, rec, http.StatusNotFound, "Sección no encontrada")
		if tieneCamino(f, "/library/sections/9/all") {
			t.Errorf("se pidió /all de una sección inexistente: %#v", f.vistas())
		}
	})

	t.Run("Plex 503", func(t *testing.T) {
		f := nuevoPlexFalso(t, porCamino(respuestas{
			secciones: func() (int, string) { return 503, "" },
		}))
		e, _, id := montar(t, f)
		_, rec := pedir(e, http.MethodGet, "/api/library/index?section=5", "", id, nil)
		comprobarError(t, rec, 503, "Plex 503 en /library/sections")
	})

	t.Run("no es JSON", func(t *testing.T) {
		f := nuevoPlexFalso(t, porCamino(respuestas{
			secciones: func() (int, string) { return 200, "<html>" },
		}))
		e, _, id := montar(t, f)
		_, rec := pedir(e, http.MethodGet, "/api/library/index?section=5", "", id, nil)
		comprobarError(t, rec, http.StatusBadGateway, "Respuesta de Plex no es JSON")
	})

	t.Run("puerto cerrado", func(t *testing.T) {
		e, _, id := montarBase(t, puertoCerrado(t))
		_, rec := pedir(e, http.MethodGet, "/api/library/index?section=5", "", id, nil)
		comprobarError(t, rec, http.StatusBadGateway, "No se pudo conectar con Plex")
	})
	sinSecreto(t, reg)
}

func TestEstadoIndice(t *testing.T) {
	reg := capturarRegistro(t)
	f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("Plex recibió %s %s en el estado", r.Method, r.URL.RequestURI())
	})
	e, _, id := montar(t, f)

	for _, consulta := range []string{"?section=5", "", "?section=abc", "?section=0"} {
		_, rec := pedir(e, http.MethodGet, "/api/library/status"+consulta, "", id, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("%q: estado = %d (%s)", consulta, rec.Code, rec.Body.String())
		}
		comprobarJSON(t, rec, `{"building":false,"progress":null,"builtAt":null}`)
	}
	if len(f.vistas()) != 0 {
		t.Errorf("Plex recibió %d peticiones en el estado", len(f.vistas()))
	}
	sinSecreto(t, reg)
}

func TestEstadoConstruyendo(t *testing.T) {
	reg := capturarRegistro(t)
	listo := make(chan struct{})
	suelta := make(chan struct{})
	var una sync.Once
	f := nuevoPlexFalso(t, porCamino(respuestas{
		all: func(seccion int64, tipo string) (int, string) {
			if seccion == 5 && tipo == "10" {
				una.Do(func() {
					close(listo)
					<-suelta
				})
			}
			return 200, `{"MediaContainer":{"size":0}}`
		},
	}))
	e, _, id := montar(t, f)

	recibido := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		_, rec := pedir(e, http.MethodGet, "/api/library/index?section=5", "", id, nil)
		recibido <- rec
	}()
	<-listo

	_, rec := pedir(e, http.MethodGet, "/api/library/status?section=5", "", id, nil)
	var estado map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &estado); err != nil {
		t.Fatalf("estado no es JSON: %v (%s)", err, rec.Body.String())
	}
	if estado["building"] != true {
		t.Errorf("building = %v; se esperaba true", estado["building"])
	}
	progreso, ok := estado["progress"].(map[string]any)
	if !ok {
		t.Fatalf("progress = %#v", estado["progress"])
	}
	for _, clave := range []string{"done", "total", "phase"} {
		if _, hay := progreso[clave]; !hay {
			t.Errorf("progress no trae %q: %#v", clave, progreso)
		}
	}

	close(suelta)
	if rec := <-recibido; rec.Code != http.StatusOK {
		t.Fatalf("índice: estado = %d (%s)", rec.Code, rec.Body.String())
	}

	_, rec = pedir(e, http.MethodGet, "/api/library/status?section=5", "", id, nil)
	if err := json.Unmarshal(rec.Body.Bytes(), &estado); err != nil {
		t.Fatalf("estado no es JSON: %v", err)
	}
	if estado["building"] != false {
		t.Errorf("building = %v; se esperaba false", estado["building"])
	}
	builtAt, ok := estado["builtAt"].(float64)
	if !ok || builtAt <= 0 {
		t.Errorf("builtAt = %#v; se esperaba un entero mayor que cero", estado["builtAt"])
	}
	sinSecreto(t, reg)
}

func TestEscaneoPOST(t *testing.T) {
	reg := capturarRegistro(t)

	t.Run("correcto", func(t *testing.T) {
		f := nuevoPlexFalso(t, porCamino(respuestas{}))
		e, _, id := montar(t, f)
		_, rec := pedir(e, http.MethodPost, "/api/library/scan?section=7", "", id, xgb())
		if rec.Code != http.StatusOK {
			t.Fatalf("estado = %d (%s)", rec.Code, rec.Body.String())
		}
		comprobarJSON(t, rec, `{"ok":true}`)
		vistas := f.vistas()
		if len(vistas) != 1 {
			t.Fatalf("Plex recibió %#v", vistas)
		}
		if vistas[0].metodo != http.MethodGet || vistas[0].uri != "/library/sections/7/refresh" ||
			vistas[0].token != tokenSecreto {
			t.Errorf("petición = %#v", vistas[0])
		}
	})

	t.Run("Plex 500", func(t *testing.T) {
		f := nuevoPlexFalso(t, porCamino(respuestas{
			refresh: func(seccion int64) (int, string) { return 500, "" },
		}))
		e, _, id := montar(t, f)
		_, rec := pedir(e, http.MethodPost, "/api/library/scan?section=7", "", id, xgb())
		comprobarError(t, rec, 500, "Plex 500 en /library/sections/7/refresh")
	})

	t.Run("cuerpo vacío", func(t *testing.T) {
		f := nuevoPlexFalso(t, porCamino(respuestas{}))
		e, _, id := montar(t, f)
		_, rec := pedir(e, http.MethodPost, "/api/library/scan?section=7", "", id, xgb())
		comprobarJSON(t, rec, `{"ok":true}`)
	})

	t.Run("cuerpo no JSON", func(t *testing.T) {
		f := nuevoPlexFalso(t, porCamino(respuestas{
			refresh: func(seccion int64) (int, string) { return 200, "<html>" },
		}))
		e, _, id := montar(t, f)
		_, rec := pedir(e, http.MethodPost, "/api/library/scan?section=7", "", id, xgb())
		comprobarError(t, rec, http.StatusBadGateway, "Respuesta de Plex no es JSON")
	})
	sinSecreto(t, reg)
}

// respuestaEscaneoPrueba es el cuerpo de GET /api/library/scan.
type respuestaEscaneoPrueba struct {
	Escaneando  bool   `json:"escaneando"`
	EscaneadoEn *int64 `json:"escaneadoEn"`
	Pistas      *int64 `json:"pistas"`
}

// seccionesCon7 arma /library/sections con una sola sección 7 a la que se le
// añaden los campos de escaneo dados.
func seccionesCon7(campos string) string {
	return `{"MediaContainer":{"Directory":[{"key":"7","title":"Siete"` + campos + `}]}}`
}

// escanear7 pide GET /api/library/scan?section=7 con ese Plex falso.
func escanear7(t *testing.T, f *plexFalso) (int, respuestaEscaneoPrueba, string) {
	t.Helper()
	e, _, id := montar(t, f)
	_, rec := pedir(e, http.MethodGet, "/api/library/scan?section=7", "", id, nil)
	var respuesta respuestaEscaneoPrueba
	if err := json.Unmarshal(rec.Body.Bytes(), &respuesta); err != nil {
		t.Fatalf("respuesta no es JSON: %v (%s)", err, rec.Body.String())
	}
	return rec.Code, respuesta, rec.Body.String()
}

func TestEscaneoEscaneando(t *testing.T) {
	reg := capturarRegistro(t)
	verdaderos := []string{"true", "1", `"1"`, `"true"`}
	falsos := []string{"", `,"refreshing":false`, `,"refreshing":0`, `,"refreshing":"0"`,
		`,"refreshing":"yes"`, `,"refreshing":null`}
	for _, campos := range verdaderos {
		f := nuevoPlexFalso(t, porCamino(respuestas{
			secciones: func() (int, string) { return 200, seccionesCon7(`,"refreshing":` + campos) },
		}))
		_, respuesta, cuerpo := escanear7(t, f)
		if !respuesta.Escaneando {
			t.Errorf("refreshing=%s: escaneando = false (%s)", campos, cuerpo)
		}
	}
	for _, campos := range falsos {
		f := nuevoPlexFalso(t, porCamino(respuestas{
			secciones: func() (int, string) { return 200, seccionesCon7(campos) },
		}))
		_, respuesta, cuerpo := escanear7(t, f)
		if respuesta.Escaneando {
			t.Errorf("%q: escaneando = true (%s)", campos, cuerpo)
		}
	}
	sinSecreto(t, reg)
}

func TestEscaneoEscaneadoEn(t *testing.T) {
	reg := capturarRegistro(t)
	casos := []struct {
		campos   string
		esperado *int64
	}{
		{`,"scannedAt":1716000000`, p(1716000000)},
		{`,"scannedAt":"1716000000"`, p(1716000000)},
		{`,"scannedAt":"0"`, p(0)},
		{`,"scannedAt":0`, nil},
		{`,"scannedAt":null`, nil},
		{`,"scannedAt":false`, nil},
		{`,"scannedAt":""`, nil},
		{`,"scannedAt":true`, nil},
		{`,"scannedAt":"abc"`, nil},
		{`,"scannedAt":[]`, nil},
		{`,"scannedAt":{}`, nil},
		{``, nil},
	}
	for _, caso := range casos {
		f := nuevoPlexFalso(t, porCamino(respuestas{
			secciones: func() (int, string) { return 200, seccionesCon7(caso.campos) },
		}))
		_, respuesta, cuerpo := escanear7(t, f)
		switch {
		case caso.esperado == nil && respuesta.EscaneadoEn != nil:
			t.Errorf("%q: escaneadoEn = %d; se esperaba null (%s)", caso.campos, *respuesta.EscaneadoEn, cuerpo)
		case caso.esperado != nil && respuesta.EscaneadoEn == nil:
			t.Errorf("%q: escaneadoEn = null; se esperaba %d (%s)", caso.campos, *caso.esperado, cuerpo)
		case caso.esperado != nil && *respuesta.EscaneadoEn != *caso.esperado:
			t.Errorf("%q: escaneadoEn = %d; se esperaba %d", caso.campos, *respuesta.EscaneadoEn, *caso.esperado)
		}
	}
	sinSecreto(t, reg)
}

// p devuelve el puntero de un int64.
func p(n int64) *int64 { return &n }

func TestEscaneoPistas(t *testing.T) {
	reg := capturarRegistro(t)

	casos := []struct {
		nombre   string
		cuerpo   string
		estado   int
		esperado *int64
	}{
		{"totalSize gana", `{"MediaContainer":{"totalSize":1200,"size":50}}`, 200, p(1200)},
		{"solo size", `{"MediaContainer":{"size":50}}`, 200, p(50)},
		{"ninguno", `{}`, 200, nil},
		{"totalSize null", `{"MediaContainer":{"totalSize":null,"size":50}}`, 200, p(50)},
		{"conteo 500", "", 500, nil},
		{"conteo no JSON", "<html>", 200, nil},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			usado := false
			f := nuevoPlexFalso(t, porCamino(respuestas{
				secciones: func() (int, string) { return 200, seccionesCon7(`,"scannedAt":1716000000`) },
				all: func(seccion int64, tipo string) (int, string) {
					usado = true
					return caso.estado, caso.cuerpo
				},
			}))
			_, respuesta, cuerpo := escanear7(t, f)
			if caso.esperado == nil && respuesta.Pistas != nil {
				t.Errorf("pistas = %d; se esperaba null (%s)", *respuesta.Pistas, cuerpo)
			}
			if caso.esperado != nil {
				if respuesta.Pistas == nil || *respuesta.Pistas != *caso.esperado {
					t.Errorf("pistas = %#v; se esperaba %d", respuesta.Pistas, *caso.esperado)
				}
			}
			if !respuesta.Escaneando && respuesta.EscaneadoEn == nil {
				t.Errorf("se perdió escaneando/escaneadoEn: %s", cuerpo)
			}
			if usado {
				vistas := f.vistas()
				encontrada := false
				for _, v := range vistas {
					if v.uri == "/library/sections/7/all" {
						encontrada = true
						esperada := "type=10&X-Plex-Container-Start=0&X-Plex-Container-Size=0"
						if v.raw != esperada {
							t.Errorf("query = %q; se esperaba %q", v.raw, esperada)
						}
					}
				}
				if !encontrada {
					t.Errorf("no se pidió el conteo: %#v", vistas)
				}
			}
		})
	}
	sinSecreto(t, reg)
}

func TestEscaneoSeccionInexistente(t *testing.T) {
	reg := capturarRegistro(t)
	f := nuevoPlexFalso(t, porCamino(respuestas{}))
	e, _, id := montar(t, f)
	_, rec := pedir(e, http.MethodGet, "/api/library/scan?section=9", "", id, nil)
	comprobarError(t, rec, http.StatusNotFound, "Sección no encontrada")
	if tieneCamino(f, "/library/sections/9/all") {
		t.Errorf("se pidió el conteo de una sección inexistente: %#v", f.vistas())
	}
	sinSecreto(t, reg)
}

func TestHigiene(t *testing.T) {
	reg := capturarRegistro(t)
	f := nuevoPlexFalso(t, porCamino(respuestas{}))
	e, _, id := montar(t, f)
	_, rec := pedir(e, http.MethodGet, "/api/library/index?section=5", "", id, nil)
	sinSecreto(t, reg, rec.Body.String(), rec.Header().Get("ETag"))
}
