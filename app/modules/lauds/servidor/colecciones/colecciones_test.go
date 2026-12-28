package colecciones

import (
	"bytes"
	"context"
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

	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/sesiones"
	"lauds/modules/lauds/servidor/web"
)

const (
	tokenSecreto = "TOKEN-SECRETO"

	respuestaColecciones = `{"MediaContainer":{"size":3,"Metadata":[` +
		`{"ratingKey":"10","title":"Rock","smart":false,"subtype":"album","childCount":4,"thumb":"/t/10","summary":"Lo mejor","minYear":1970,"maxYear":1979,"updatedAt":1700000000,"addedAt":1690000000},` +
		`{"ratingKey":"11","title":"Artistas","subtype":"artist"},` +
		`{"ratingKey":"12","title":"Sin subtipo","composite":"/c/12"}]}}`

	respuestaAlbumes = `{"MediaContainer":{"size":2,"Metadata":[` +
		`{"ratingKey":"21","title":"Álbum","parentTitle":"Artista","parentRatingKey":"5","year":1975,"duration":2400000,"thumb":"/t/21","addedAt":1690000000,"studio":"Sello","Genre":[{"tag":"Rock"},{"tag":"Prog"}]},` +
		`{"ratingKey":"22","parentThumb":"/t/p"}]}}`

	listarEsperado = `{"collections":[` +
		`{"key":10,"title":"Rock","smart":false,"subtype":"album","leafCount":4,"thumb":"/t/10","summary":"Lo mejor","minYear":1970,"maxYear":1979,"updatedAt":1700000000,"addedAt":1690000000},` +
		`{"key":12,"title":"Sin subtipo","smart":false,"subtype":"","leafCount":0,"thumb":"/c/12","summary":"","minYear":0,"maxYear":0,"updatedAt":0,"addedAt":0}]}`

	elementosEsperado = `{"items":[` +
		`{"k":21,"t":"Álbum","a":"Artista","ak":5,"y":1975,"d":2400000,"th":"/t/21","ad":1690000000,"g":["Rock","Prog"],"st":"Sello","ii":21},` +
		`{"k":22,"t":"","a":"","ak":0,"y":0,"d":0,"th":"","ad":0,"g":[],"st":"","ii":22}]}`

	coleccionCeros = `{"key":0,"title":"","smart":false,"subtype":"","leafCount":0,"thumb":"","summary":"","minYear":0,"maxYear":0,"updatedAt":0,"addedAt":0}`

	listarVacio    = `{"collections":[]}`
	elementosVacio = `{"items":[]}`

	// respuestaCrearPlex es la colección que devuelve el Plex falso al crearla.
	respuestaCrearPlex = `{"MediaContainer":{"size":1,"Metadata":[{"ratingKey":"10","title":"Mi colección","subtype":"album"}]}}`
)

// peticion es una petición recibida por el Plex falso.
type peticion struct {
	metodo string
	uri    string
	token  string
	tipo   string
	cuerpo []byte
}

// plexFalso es un servidor de Plex de prueba que guarda lo que recibe.
type plexFalso struct {
	srv       *httptest.Server
	mu        sync.Mutex
	recibidas []peticion
}

// nuevoPlexFalso levanta el servidor en 127.0.0.1 y lo cierra en el Cleanup.
func nuevoPlexFalso(t *testing.T, responder func(w http.ResponseWriter, r *http.Request)) *plexFalso {
	t.Helper()
	f := &plexFalso{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cuerpo, _ := io.ReadAll(r.Body)
		if len(cuerpo) == 0 {
			cuerpo = nil
		}
		f.mu.Lock()
		f.recibidas = append(f.recibidas, peticion{
			metodo: r.Method,
			uri:    r.URL.RequestURI(),
			token:  r.Header.Get("X-Plex-Token"),
			tipo:   r.Header.Get("Content-Type"),
			cuerpo: cuerpo,
		})
		f.mu.Unlock()
		responder(w, r)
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

// pet arma la petición que se espera recibir, siempre con el token de prueba.
func pet(metodo, uri, tipo string, cuerpo []byte) peticion {
	return peticion{metodo: metodo, uri: uri, token: tokenSecreto, tipo: tipo, cuerpo: cuerpo}
}

// p devuelve el puntero de un int64. Ayudante común de las pruebas.
func p(n int64) *int64 { return &n }

// almacenNuevo crea un almacén con una sesión nueva, sin servidor.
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
			Nombre:    "Prueba",
			MachineID: "maquina-1",
		}
	})
}

// montarServidor deja una sesión apuntando al Plex falso.
func montarServidor(t *testing.T, f *plexFalso) (*sesiones.Almacen, string) {
	t.Helper()
	almacen, id := almacenNuevo(t)
	ponerServidor(almacen, id, f.srv.URL)
	return almacen, id
}

// rutasDe registra las nueve rutas en un enrutador nuevo.
func rutasDe(almacen *sesiones.Almacen) (*web.Enrutador, *Rutas) {
	rutas := &Rutas{Plex: plex.Nuevo("id-prueba"), Sesiones: almacen}
	e := web.NuevoEnrutador()
	rutas.Registrar(e)
	return e, rutas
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

// probar atiende una petición con la sesión del Plex falso.
func probar(t *testing.T, f *plexFalso, metodo, ruta, cuerpo string) (*httptest.ResponseRecorder, []peticion) {
	t.Helper()
	almacen, id := montarServidor(t, f)
	e, _ := rutasDe(almacen)
	var cabeceras map[string]string
	if metodo != http.MethodGet && metodo != http.MethodHead {
		cabeceras = xgb()
	}
	_, rec := pedir(e, metodo, ruta, cuerpo, id, cabeceras)
	return rec, f.vistas()
}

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

// comprobarPeticiones compara las peticiones recibidas, en orden.
func comprobarPeticiones(t *testing.T, got []peticion, esperadas ...peticion) {
	t.Helper()
	if len(got) != len(esperadas) {
		t.Errorf("Plex recibió %d peticiones; se esperaban %d: %#v", len(got), len(esperadas), got)
		return
	}
	for i, esperada := range esperadas {
		if !reflect.DeepEqual(got[i], esperada) {
			t.Errorf("petición %d = %#v; se esperaba %#v", i, got[i], esperada)
		}
	}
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

// conPrefs responde a POST /library/collections y a las llamadas de prefs.
func conPrefs(crear func(w http.ResponseWriter)) func(w http.ResponseWriter, r *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/prefs") {
			w.WriteHeader(200)
			return
		}
		crear(w)
	}
}

func TestRutasRegistradas(t *testing.T) {
	reg := capturarRegistro(t)
	almacen, _ := almacenNuevo(t)
	e, _ := rutasDe(almacen)

	casos := []struct {
		metodo string
		ruta   string
		casa   bool
	}{
		{http.MethodGet, "/api/collections", true},
		{http.MethodGet, "/api/collections/7/items", true},
		{http.MethodPost, "/api/collections", true},
		{http.MethodPut, "/api/collections/7", true},
		{http.MethodDelete, "/api/collections/7", true},
		{http.MethodPut, "/api/collections/7/items", true},
		{http.MethodDelete, "/api/collections/7/items/21", true},
		{http.MethodPut, "/api/collections/7/items/21/move", true},
		{http.MethodPost, "/api/collections/7/poster", true},
		{http.MethodHead, "/api/collections", false},
		{http.MethodPut, "/api/collections", false},
		{http.MethodGet, "/api/collections/", false},
		{http.MethodGet, "/api/collections/7", false},
		{http.MethodPost, "/api/collections/7/items", false},
		{http.MethodDelete, "/api/collections/7/items", false},
		{http.MethodGet, "/api/collections/7/items/21", false},
		{http.MethodPut, "/api/collections/7/items/21/mover", false},
		{http.MethodGet, "/api/collections/7/poster", false},
	}
	for _, caso := range casos {
		var cabeceras map[string]string
		if caso.metodo != http.MethodGet && caso.metodo != http.MethodHead {
			cabeceras = xgb()
		}
		casada, rec := pedir(e, caso.metodo, caso.ruta, "", "", cabeceras)
		if casada != caso.casa {
			t.Errorf("%s %s: Atender = %v; se esperaba %v", caso.metodo, caso.ruta, casada, caso.casa)
		}
		if !caso.casa && (rec.Code != http.StatusOK || rec.Body.Len() != 0) {
			t.Errorf("%s %s: escribió estado %d, cuerpo %q", caso.metodo, caso.ruta, rec.Code, rec.Body.String())
		}
	}
	sinSecreto(t, reg)
}

func TestSesion(t *testing.T) {
	reg := capturarRegistro(t)
	f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("Plex recibió %s %s sin sesión", r.Method, r.URL.RequestURI())
	})
	almacenVacio, idVacio := almacenNuevo(t)
	ponerServidor(almacenVacio, idVacio, "")
	almacenSin, idSin := almacenNuevo(t)

	rutas := []struct {
		metodo string
		ruta   string
		cuerpo string
	}{
		{http.MethodGet, "/api/collections?section=5", ""},
		{http.MethodGet, "/api/collections/7/items", ""},
		{http.MethodPost, "/api/collections", `{"title":"T","section":5,"keys":[1]}`},
		{http.MethodPut, "/api/collections/7", `{"section":5}`},
		{http.MethodDelete, "/api/collections/7", `{}`},
		{http.MethodPut, "/api/collections/7/items", `{"keys":[1]}`},
		{http.MethodDelete, "/api/collections/7/items/21", `{}`},
		{http.MethodPut, "/api/collections/7/items/21/move", `{"after":5}`},
		{http.MethodPost, "/api/collections/7/poster", "xxx"},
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
		e, _ := rutasDe(sp.almacen)
		for _, r := range rutas {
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

	fSesion := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	almacen, id := montarServidor(t, fSesion)
	e, _ := rutasDe(almacen)
	for _, r := range rutas {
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
	f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("Plex recibió %s %s con X-GB inválido", r.Method, r.URL.RequestURI())
	})
	almacen, id := montarServidor(t, f)
	e, _ := rutasDe(almacen)

	rutas := []struct {
		metodo string
		ruta   string
		cuerpo string
	}{
		{http.MethodPost, "/api/collections", `{"title":"T","section":5,"keys":[1]}`},
		{http.MethodPut, "/api/collections/7", `{"section":5}`},
		{http.MethodDelete, "/api/collections/7", `{}`},
		{http.MethodPut, "/api/collections/7/items", `{"keys":[1]}`},
		{http.MethodDelete, "/api/collections/7/items/21", `{}`},
		{http.MethodPut, "/api/collections/7/items/21/move", `{"after":5}`},
		{http.MethodPost, "/api/collections/7/poster", "xxx"},
	}
	cabeceras := []map[string]string{{}, {"X-GB": "2"}, {"X-GB": "1 "}}
	for _, r := range rutas {
		for i, cab := range cabeceras {
			_, rec := pedir(e, r.metodo, r.ruta, r.cuerpo, id, cab)
			if rec.Code != http.StatusForbidden {
				t.Errorf("%s %s con la cabecera %d: estado = %d", r.metodo, r.ruta, i, rec.Code)
			}
			comprobarJSON(t, rec, `{"error":"Falta cabecera X-GB"}`)
		}
		_, rec := pedir(e, r.metodo, r.ruta, "{mal", "", map[string]string{"X-GB": "1 "})
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s %s sin cookie: estado = %d", r.metodo, r.ruta, rec.Code)
		}
		_, rec = pedir(e, r.metodo, r.ruta, "{mal", id, nil)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s %s sin cabecera: estado = %d", r.metodo, r.ruta, rec.Code)
		}
	}
	if len(f.vistas()) != 0 {
		t.Errorf("Plex recibió %d peticiones con X-GB inválido", len(f.vistas()))
	}
	sinSecreto(t, reg)
}

func TestConstantes(t *testing.T) {
	if plazoElementos != 60*time.Second {
		t.Errorf("plazoElementos = %v", plazoElementos)
	}
	if plazoOrdenManual != 8*time.Second {
		t.Errorf("plazoOrdenManual = %v", plazoOrdenManual)
	}
	if tipoColeccion != "9" || coleccionNormal != "0" || tipoEdicionColeccion != "18" {
		t.Errorf("tipos = %q, %q, %q", tipoColeccion, coleccionNormal, tipoEdicionColeccion)
	}
	if campoBloqueado != "1" || ordenPersonalizado != "2" {
		t.Errorf("campos = %q, %q", campoBloqueado, ordenPersonalizado)
	}
	if subtipoAlbum != "album" || tipoImagenPorDefecto != "image/jpeg" {
		t.Errorf("subtipos = %q, %q", subtipoAlbum, tipoImagenPorDefecto)
	}
}

func TestListarCorrecto(t *testing.T) {
	reg := capturarRegistro(t)
	f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, respuestaColecciones)
	})

	rec, vistas := probar(t, f, http.MethodGet, "/api/collections?section=5", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("estado = %d (%s)", rec.Code, rec.Body.String())
	}
	comprobarJSON(t, rec, listarEsperado)
	comprobarPeticiones(t, vistas, pet("GET", "/library/sections/5/collections", "", nil))

	rec, vistas = probar(t, f, http.MethodGet, "/api/collections", "")
	comprobarError(t, rec, http.StatusBadRequest, "Falta la sección")
	comprobarPeticiones(t, vistas, pet("GET", "/library/sections/5/collections", "", nil))

	rec, vistas = probar(t, f, http.MethodGet, "/api/collections?section=-3&x=1", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("estado = %d (%s)", rec.Code, rec.Body.String())
	}
	comprobarPeticiones(t, vistas,
		pet("GET", "/library/sections/5/collections", "", nil),
		pet("GET", "/library/sections/-3/collections", "", nil))
	sinSecreto(t, reg, rec.Body.String())
}

func TestListarLimites(t *testing.T) {
	reg := capturarRegistro(t)
	casos := []struct {
		nombre   string
		cuerpo   string
		esperado string
	}{
		{"size 0", `{"MediaContainer":{"size":0}}`, listarVacio},
		{"Metadata null", `{"MediaContainer":{"Metadata":null}}`, listarVacio},
		{"Metadata vacía", `{"MediaContainer":{"Metadata":[]}}`, listarVacio},
		{"objeto vacío", `{}`, listarVacio},
		{"null", `null`, listarVacio},
		{"MediaContainer null", `{"MediaContainer":null}`, listarVacio},
		{"cuerpo vacío", ``, listarVacio},
		{"subtype número", `{"MediaContainer":{"Metadata":[{"ratingKey":"10","subtype":5}]}}`,
			`{"collections":[{"key":10,"title":"","smart":false,"subtype":"","leafCount":0,"thumb":"","summary":"","minYear":0,"maxYear":0,"updatedAt":0,"addedAt":0}]}`},
		{"elemento null", `{"MediaContainer":{"Metadata":[null]}}`,
			`{"collections":[` + coleccionCeros + `]}`},
		{"subtype Album", `{"MediaContainer":{"Metadata":[{"ratingKey":"10","subtype":"Album"}]}}`, listarVacio},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			cuerpo := caso.cuerpo
			f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) {
				if cuerpo != "" {
					io.WriteString(w, cuerpo)
				}
			})
			rec, _ := probar(t, f, http.MethodGet, "/api/collections?section=5", "")
			if rec.Code != http.StatusOK {
				t.Fatalf("estado = %d (%s)", rec.Code, rec.Body.String())
			}
			comprobarJSON(t, rec, caso.esperado)
		})
	}
	sinSecreto(t, reg)
}

func TestListarErrores(t *testing.T) {
	reg := capturarRegistro(t)

	t.Run("Plex responde 404", func(t *testing.T) {
		f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) })
		rec, _ := probar(t, f, http.MethodGet, "/api/collections?section=5", "")
		comprobarError(t, rec, http.StatusNotFound, "Plex 404 en /library/sections/5/collections")
	})
	t.Run("Plex no responde JSON", func(t *testing.T) {
		f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "<html>") })
		rec, _ := probar(t, f, http.MethodGet, "/api/collections?section=5", "")
		comprobarError(t, rec, http.StatusBadGateway, "Respuesta de Plex no es JSON")
	})
	t.Run("puerto cerrado", func(t *testing.T) {
		almacen, id := almacenNuevo(t)
		ponerServidor(almacen, id, puertoCerrado(t))
		e, _ := rutasDe(almacen)
		_, rec := pedir(e, http.MethodGet, "/api/collections?section=5", "", id, nil)
		comprobarError(t, rec, http.StatusBadGateway, "No se pudo conectar con Plex")
	})
	sinSecreto(t, reg)
}

func TestElementosCorrecto(t *testing.T) {
	reg := capturarRegistro(t)
	f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, respuestaAlbumes)
	})

	rec, vistas := probar(t, f, http.MethodGet, "/api/collections/7/items", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("estado = %d (%s)", rec.Code, rec.Body.String())
	}
	comprobarJSON(t, rec, elementosEsperado)
	comprobarPeticiones(t, vistas, pet("GET", "/library/collections/7/children", "", nil))
	sinSecreto(t, reg, rec.Body.String())
}

func TestElementosLimites(t *testing.T) {
	reg := capturarRegistro(t)

	t.Run("cuerpos vacíos", func(t *testing.T) {
		for _, cuerpo := range []string{
			`{"MediaContainer":{"size":0}}`,
			`{"MediaContainer":{"Metadata":null}}`,
			`{}`,
			`null`,
			`{"MediaContainer":null}`,
			``,
		} {
			c := cuerpo
			f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) {
				if c != "" {
					io.WriteString(w, c)
				}
			})
			rec, _ := probar(t, f, http.MethodGet, "/api/collections/7/items", "")
			if rec.Code != http.StatusOK {
				t.Fatalf("cuerpo %q: estado = %d (%s)", c, rec.Code, rec.Body.String())
			}
			comprobarJSON(t, rec, elementosVacio)
		}
	})

	t.Run("elemento null", func(t *testing.T) {
		f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, `{"MediaContainer":{"Metadata":[null]}}`)
		})
		rec, _ := probar(t, f, http.MethodGet, "/api/collections/7/items", "")
		comprobarJSON(t, rec, `{"items":[{"k":0,"t":"","a":"","ak":0,"y":0,"d":0,"th":"","ad":0,"g":[],"st":"","ii":0}]}`)
	})

	t.Run("clave codificada", func(t *testing.T) {
		casos := []struct {
			ruta string
			uri  string
		}{
			{"/api/collections/abc/items", "/library/collections/abc/children"},
			{"/api/collections/a%20b%2Fc/items", "/library/collections/a%20b%2Fc/children"},
			{"/api/collections/%C3%B1/items", "/library/collections/%C3%B1/children"},
		}
		for _, caso := range casos {
			f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{}`) })
			rec, vistas := probar(t, f, http.MethodGet, caso.ruta, "")
			if rec.Code != http.StatusOK {
				t.Fatalf("%s: estado = %d (%s)", caso.ruta, rec.Code, rec.Body.String())
			}
			comprobarPeticiones(t, vistas, pet("GET", caso.uri, "", nil))
		}
		f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{}`) })
		rec, vistas := probar(t, f, http.MethodGet, "/api/collections/%FF/items", "")
		comprobarError(t, rec, http.StatusBadRequest, "Ruta mal codificada")
		if len(vistas) != 0 {
			t.Errorf("Plex recibió %d peticiones con la ruta mal codificada", len(vistas))
		}
	})

	t.Run("Plex responde 404", func(t *testing.T) {
		f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) })
		rec, _ := probar(t, f, http.MethodGet, "/api/collections/7/items", "")
		comprobarError(t, rec, http.StatusNotFound, "Plex 404 en /library/collections/7/children")
	})
	t.Run("Plex no responde JSON", func(t *testing.T) {
		f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "<html>") })
		rec, _ := probar(t, f, http.MethodGet, "/api/collections/7/items", "")
		comprobarError(t, rec, http.StatusBadGateway, "Respuesta de Plex no es JSON")
	})
	t.Run("puerto cerrado", func(t *testing.T) {
		almacen, id := almacenNuevo(t)
		ponerServidor(almacen, id, puertoCerrado(t))
		e, _ := rutasDe(almacen)
		_, rec := pedir(e, http.MethodGet, "/api/collections/7/items", "", id, nil)
		comprobarError(t, rec, http.StatusBadGateway, "No se pudo conectar con Plex")
	})
	sinSecreto(t, reg)
}

func TestCrearValidaciones(t *testing.T) {
	reg := capturarRegistro(t)
	casos := []struct {
		nombre  string
		cuerpo  string
		mensaje string
	}{
		{"llave", `{mal`, "JSON inválido"},
		{"null", `null`, "JSON inválido"},
		{"lista", `[]`, "JSON inválido"},
		{"número", `5`, "JSON inválido"},
		{"texto", `"x"`, "JSON inválido"},
		{"booleano", `true`, "JSON inválido"},
		{"title número", `{"title":5,"section":1,"keys":[1]}`, "JSON inválido"},
		{"section texto", `{"title":"T","section":"1","keys":[1]}`, "JSON inválido"},
		{"section decimal", `{"title":"T","section":1.5,"keys":[1]}`, "JSON inválido"},
		{"section exponente", `{"title":"T","section":1e3,"keys":[1]}`, "JSON inválido"},
		{"keys texto", `{"title":"T","section":1,"keys":"12"}`, "JSON inválido"},
		{"keys decimal", `{"title":"T","section":1,"keys":[1.5]}`, "JSON inválido"},
		{"cuerpo vacío", ``, "Falta el título"},
		{"objeto vacío", `{}`, "Falta el título"},
		{"title vacío", `{"title":""}`, "Falta el título"},
		{"title null", `{"title":null,"section":5,"keys":[1]}`, "Falta el título"},
		{"sin sección", `{"title":"T"}`, "Falta la sección"},
		{"sección 0", `{"title":"T","section":0}`, "Falta la sección"},
		{"sección null", `{"title":"T","section":null,"keys":[1]}`, "Falta la sección"},
		{"sin keys 1", `{"title":"T","section":5}`, "Una colección nueva necesita al menos un álbum"},
		{"sin keys 2", `{"title":"T","section":5,"keys":null}`, "Una colección nueva necesita al menos un álbum"},
		{"sin keys 3", `{"title":"T","section":5,"keys":[]}`, "Una colección nueva necesita al menos un álbum"},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) {
				t.Errorf("Plex recibió %s %s en una validación", r.Method, r.URL.RequestURI())
			})
			rec, vistas := probar(t, f, http.MethodPost, "/api/collections", caso.cuerpo)
			comprobarError(t, rec, http.StatusBadRequest, caso.mensaje)
			if len(vistas) != 0 {
				t.Errorf("Plex recibió %d peticiones", len(vistas))
			}
		})
	}
	sinSecreto(t, reg)
}

func TestCrearCorrecto(t *testing.T) {
	reg := capturarRegistro(t)
	f := nuevoPlexFalso(t, conPrefs(func(w http.ResponseWriter) { io.WriteString(w, respuestaCrearPlex) }))

	rec, vistas := probar(t, f, http.MethodPost, "/api/collections",
		`{"title":"Mi colección","section":5,"keys":[10,20]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("estado = %d (%s)", rec.Code, rec.Body.String())
	}
	comprobarJSON(t, rec, `{"collection":{"key":10,"title":"Mi colección","smart":false,"subtype":"album","leafCount":0,"thumb":"","summary":"","minYear":0,"maxYear":0,"updatedAt":0,"addedAt":0}}`)
	comprobarPeticiones(t, vistas,
		pet("POST", "/library/collections?sectionId=5&smart=0&title=Mi+colecci%C3%B3n&type=9&uri=server%3A%2F%2Fmaquina-1%2Fcom.plexapp.plugins.library%2Flibrary%2Fmetadata%2F10%2C20", "", nil),
		pet("PUT", "/library/metadata/10/prefs?collectionSort=2", "", nil))
	sinSecreto(t, reg, rec.Body.String())

	f2 := nuevoPlexFalso(t, conPrefs(func(w http.ResponseWriter) { io.WriteString(w, respuestaCrearPlex) }))
	rec2, vistas2 := probar(t, f2, http.MethodPost, "/api/collections",
		`{"title":"Mi colección","section":5,"keys":[10,null,20]}`)
	if rec2.Code != http.StatusOK {
		t.Fatalf("estado = %d (%s)", rec2.Code, rec2.Body.String())
	}
	if len(vistas2) != 2 || !strings.HasSuffix(vistas2[0].uri, "%2F10%2C%2C20") {
		t.Errorf("el uri con el null = %#v", vistas2)
	}
	sinSecreto(t, reg, rec2.Body.String())
}

func TestCrearLimites(t *testing.T) {
	reg := capturarRegistro(t)

	t.Run("sin colección", func(t *testing.T) {
		cuerpos := []string{
			`{"MediaContainer":{"size":0}}`,
			`{"MediaContainer":{"Metadata":[]}}`,
			`{}`,
			`null`,
			`{"MediaContainer":null}`,
			``,
		}
		for _, cuerpo := range cuerpos {
			c := cuerpo
			f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) {
				if c != "" {
					io.WriteString(w, c)
				}
			})
			rec, vistas := probar(t, f, http.MethodPost, "/api/collections",
				`{"title":"Mi colección","section":5,"keys":[10,20]}`)
			if rec.Code != http.StatusOK {
				t.Fatalf("cuerpo %q: estado = %d (%s)", c, rec.Code, rec.Body.String())
			}
			comprobarJSON(t, rec, `{"collection":null}`)
			comprobarPeticiones(t, vistas,
				pet("POST", "/library/collections?sectionId=5&smart=0&title=Mi+colecci%C3%B3n&type=9&uri=server%3A%2F%2Fmaquina-1%2Fcom.plexapp.plugins.library%2Flibrary%2Fmetadata%2F10%2C20", "", nil))
		}
	})

	t.Run("elemento sin clave", func(t *testing.T) {
		casos := []struct {
			nombre   string
			cuerpo   string
			esperado string
		}{
			{"null", `{"MediaContainer":{"Metadata":[null]}}`, `{"collection":` + coleccionCeros + `}`},
			{"sin ratingKey", `{"MediaContainer":{"Metadata":[{"title":"Sin clave"}]}}`,
				`{"collection":{"key":0,"title":"Sin clave","smart":false,"subtype":"","leafCount":0,"thumb":"","summary":"","minYear":0,"maxYear":0,"updatedAt":0,"addedAt":0}}`},
		}
		for _, caso := range casos {
			c := caso.cuerpo
			f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/prefs") {
					w.WriteHeader(200)
					return
				}
				io.WriteString(w, c)
			})
			rec, vistas := probar(t, f, http.MethodPost, "/api/collections",
				`{"title":"Mi colección","section":5,"keys":[10,20]}`)
			if rec.Code != http.StatusOK {
				t.Fatalf("%s: estado = %d (%s)", caso.nombre, rec.Code, rec.Body.String())
			}
			comprobarJSON(t, rec, caso.esperado)
			comprobarPeticiones(t, vistas,
				pet("POST", "/library/collections?sectionId=5&smart=0&title=Mi+colecci%C3%B3n&type=9&uri=server%3A%2F%2Fmaquina-1%2Fcom.plexapp.plugins.library%2Flibrary%2Fmetadata%2F10%2C20", "", nil),
				pet("PUT", "/library/metadata/0/prefs?collectionSort=2", "", nil))
		}
	})

	t.Run("Plex rechaza la creación", func(t *testing.T) {
		f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(400) })
		rec, vistas := probar(t, f, http.MethodPost, "/api/collections",
			`{"title":"Mi colección","section":5,"keys":[10,20]}`)
		comprobarError(t, rec, http.StatusBadRequest, "Plex 400 en /library/collections")
		if len(vistas) != 1 {
			t.Errorf("Plex recibió %d peticiones", len(vistas))
		}
	})

	t.Run("Plex no responde JSON", func(t *testing.T) {
		f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "<html>") })
		rec, vistas := probar(t, f, http.MethodPost, "/api/collections",
			`{"title":"Mi colección","section":5,"keys":[10,20]}`)
		comprobarError(t, rec, http.StatusBadGateway, "Respuesta de Plex no es JSON")
		if len(vistas) != 1 {
			t.Errorf("Plex recibió %d peticiones", len(vistas))
		}
	})

	t.Run("falla el orden manual", func(t *testing.T) {
		f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/prefs") {
				w.WriteHeader(500)
				return
			}
			io.WriteString(w, respuestaCrearPlex)
		})
		rec, _ := probar(t, f, http.MethodPost, "/api/collections",
			`{"title":"Mi colección","section":5,"keys":[10,20]}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("estado = %d (%s)", rec.Code, rec.Body.String())
		}
		if strings.Contains(reg.String(), "[colecciones]") {
			t.Errorf("se registró un fallo del orden manual: %q", reg.String())
		}
	})

	t.Run("claves en mayúsculas", func(t *testing.T) {
		f := nuevoPlexFalso(t, conPrefs(func(w http.ResponseWriter) { io.WriteString(w, respuestaCrearPlex) }))
		_, vistas := probar(t, f, http.MethodPost, "/api/collections",
			`{"TITLE":"Mi colección","SECTION":5,"KEYS":[10,20]}`)
		comprobarPeticiones(t, vistas,
			pet("POST", "/library/collections?sectionId=5&smart=0&title=Mi+colecci%C3%B3n&type=9&uri=server%3A%2F%2Fmaquina-1%2Fcom.plexapp.plugins.library%2Flibrary%2Fmetadata%2F10%2C20", "", nil),
			pet("PUT", "/library/metadata/10/prefs?collectionSort=2", "", nil))
	})
	sinSecreto(t, reg)
}

func TestCambiar(t *testing.T) {
	reg := capturarRegistro(t)
	// El cuerpo de Plex no se lee: da igual que sea HTML.
	nuevo := func() *plexFalso {
		return nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "<html>") })
	}

	t.Run("título y descripción", func(t *testing.T) {
		f := nuevo()
		rec, vistas := probar(t, f, http.MethodPut, "/api/collections/7",
			`{"title":"Nuevo","summary":"Texto","section":5}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("estado = %d (%s)", rec.Code, rec.Body.String())
		}
		comprobarJSON(t, rec, `{"ok":true}`)
		comprobarPeticiones(t, vistas, pet("PUT",
			"/library/sections/5/all?id=7&summary.locked=1&summary.value=Texto&title.locked=1&title.value=Nuevo&type=18", "", nil))
	})

	for _, cuerpo := range []string{`{"section":5}`, `{"title":null,"summary":null,"section":5}`} {
		f := nuevo()
		_, vistas := probar(t, f, http.MethodPut, "/api/collections/7", cuerpo)
		comprobarPeticiones(t, vistas, pet("PUT", "/library/sections/5/all?id=7&type=18", "", nil))
	}

	f := nuevo()
	_, vistas := probar(t, f, http.MethodPut, "/api/collections/7",
		`{"title":"","summary":"","section":5}`)
	comprobarPeticiones(t, vistas, pet("PUT",
		"/library/sections/5/all?id=7&summary.locked=1&summary.value=&title.locked=1&title.value=&type=18", "", nil))

	f = nuevo()
	_, vistas = probar(t, f, http.MethodPut, "/api/collections/a%20b", `{"section":5}`)
	comprobarPeticiones(t, vistas, pet("PUT", "/library/sections/5/all?id=a+b&type=18", "", nil))

	t.Run("validaciones", func(t *testing.T) {
		casos := []struct {
			cuerpo  string
			mensaje string
		}{
			{``, "Falta la sección"},
			{`{}`, "Falta la sección"},
			{`{"title":"T"}`, "Falta la sección"},
			{`{"section":0}`, "Falta la sección"},
			{`{"section":null}`, "Falta la sección"},
			{`{mal`, "JSON inválido"},
			{`null`, "JSON inválido"},
		}
		for _, caso := range casos {
			f := nuevo()
			rec, vistas := probar(t, f, http.MethodPut, "/api/collections/7", caso.cuerpo)
			comprobarError(t, rec, http.StatusBadRequest, caso.mensaje)
			if len(vistas) != 0 {
				t.Errorf("Plex recibió %d peticiones en una validación", len(vistas))
			}
		}
	})

	t.Run("estado de Plex", func(t *testing.T) {
		f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(409) })
		rec, _ := probar(t, f, http.MethodPut, "/api/collections/7", `{"section":5}`)
		comprobarError(t, rec, 409, "Plex rechazó el cambio")

		f = nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(304) })
		rec, _ = probar(t, f, http.MethodPut, "/api/collections/7", `{"section":5}`)
		comprobarError(t, rec, http.StatusInternalServerError, "Plex rechazó el cambio")

		almacen, id := almacenNuevo(t)
		ponerServidor(almacen, id, puertoCerrado(t))
		e, _ := rutasDe(almacen)
		_, rec = pedir(e, http.MethodPut, "/api/collections/7", `{"section":5}`, id, xgb())
		comprobarError(t, rec, http.StatusBadGateway, "No se pudo conectar con Plex")
	})
	sinSecreto(t, reg)
}

func TestBorrar(t *testing.T) {
	reg := capturarRegistro(t)
	f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })

	rec, vistas := probar(t, f, http.MethodDelete, "/api/collections/7", `{mal`)
	if rec.Code != http.StatusOK {
		t.Fatalf("estado = %d (%s)", rec.Code, rec.Body.String())
	}
	comprobarJSON(t, rec, `{"ok":true}`)
	comprobarPeticiones(t, vistas, pet("DELETE", "/library/collections/7", "", nil))

	rec, vistas = probar(t, f, http.MethodDelete, "/api/collections/a%20b%2Fc", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("estado = %d (%s)", rec.Code, rec.Body.String())
	}
	comprobarPeticiones(t, vistas,
		pet("DELETE", "/library/collections/7", "", nil),
		pet("DELETE", "/library/collections/a%20b%2Fc", "", nil))

	f = nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) })
	rec, _ = probar(t, f, http.MethodDelete, "/api/collections/7", "")
	comprobarError(t, rec, http.StatusNotFound, "No se pudo borrar")

	almacen, id := almacenNuevo(t)
	ponerServidor(almacen, id, puertoCerrado(t))
	e, _ := rutasDe(almacen)
	_, rec = pedir(e, http.MethodDelete, "/api/collections/7", "", id, xgb())
	comprobarError(t, rec, http.StatusBadGateway, "No se pudo conectar con Plex")
	sinSecreto(t, reg, rec.Body.String())
}

func TestAnadir(t *testing.T) {
	reg := capturarRegistro(t)
	uri10y20 := "server%3A%2F%2Fmaquina-1%2Fcom.plexapp.plugins.library%2Flibrary%2Fmetadata%2F10%2C20"

	t.Run("correcto", func(t *testing.T) {
		f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
		rec, vistas := probar(t, f, http.MethodPut, "/api/collections/7/items", `{"keys":[10,20]}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("estado = %d (%s)", rec.Code, rec.Body.String())
		}
		comprobarJSON(t, rec, `{"ok":true,"added":2}`)
		comprobarPeticiones(t, vistas,
			pet("PUT", "/library/collections/7/items?uri="+uri10y20, "", nil),
			pet("PUT", "/library/metadata/7/prefs?collectionSort=2", "", nil))
	})

	t.Run("null cuenta", func(t *testing.T) {
		f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
		rec, vistas := probar(t, f, http.MethodPut, "/api/collections/7/items", `{"keys":[10,null,20]}`)
		comprobarJSON(t, rec, `{"ok":true,"added":3}`)
		if len(vistas) != 2 || !strings.HasSuffix(vistas[0].uri, "%2F10%2C%2C20") {
			t.Errorf("peticiones = %#v", vistas)
		}
	})

	t.Run("validaciones", func(t *testing.T) {
		casos := []struct {
			cuerpo  string
			mensaje string
		}{
			{``, "Faltan álbumes"},
			{`{}`, "Faltan álbumes"},
			{`{"keys":null}`, "Faltan álbumes"},
			{`{"keys":[]}`, "Faltan álbumes"},
			{`{"keys":5}`, "JSON inválido"},
			{`{mal`, "JSON inválido"},
		}
		for _, caso := range casos {
			f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) {
				t.Errorf("Plex recibió %s %s en una validación", r.Method, r.URL.RequestURI())
			})
			rec, vistas := probar(t, f, http.MethodPut, "/api/collections/7/items", caso.cuerpo)
			comprobarError(t, rec, http.StatusBadRequest, caso.mensaje)
			if len(vistas) != 0 {
				t.Errorf("Plex recibió %d peticiones", len(vistas))
			}
		}
	})

	t.Run("Plex rechaza los álbumes", func(t *testing.T) {
		f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) })
		rec, vistas := probar(t, f, http.MethodPut, "/api/collections/7/items", `{"keys":[10,20]}`)
		comprobarError(t, rec, http.StatusNotFound, "Plex rechazó los álbumes")
		if len(vistas) != 1 {
			t.Errorf("Plex recibió %d peticiones", len(vistas))
		}
		if strings.Contains(reg.String(), "[colecciones]") {
			t.Errorf("se registró el orden manual: %q", reg.String())
		}
	})

	t.Run("falla el orden manual", func(t *testing.T) {
		f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/prefs") {
				w.WriteHeader(500)
				return
			}
			w.WriteHeader(200)
		})
		rec, _ := probar(t, f, http.MethodPut, "/api/collections/7/items", `{"keys":[10,20]}`)
		comprobarJSON(t, rec, `{"ok":true,"added":2}`)
		if strings.Contains(reg.String(), "[colecciones]") {
			t.Errorf("se registró el orden manual: %q", reg.String())
		}
	})
	sinSecreto(t, reg)
}

func TestQuitar(t *testing.T) {
	reg := capturarRegistro(t)
	f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })

	rec, vistas := probar(t, f, http.MethodDelete, "/api/collections/7/items/21", `{mal`)
	if rec.Code != http.StatusOK {
		t.Fatalf("estado = %d (%s)", rec.Code, rec.Body.String())
	}
	comprobarJSON(t, rec, `{"ok":true}`)
	comprobarPeticiones(t, vistas, pet("DELETE", "/library/collections/7/children/21", "", nil))

	rec, vistas = probar(t, f, http.MethodDelete, "/api/collections/a%2Fb/items/c%20d", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("estado = %d (%s)", rec.Code, rec.Body.String())
	}
	comprobarPeticiones(t, vistas,
		pet("DELETE", "/library/collections/7/children/21", "", nil),
		pet("DELETE", "/library/collections/a%2Fb/children/c%20d", "", nil))

	f = nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) })
	rec, _ = probar(t, f, http.MethodDelete, "/api/collections/7/items/21", "")
	comprobarError(t, rec, http.StatusInternalServerError, "No se pudo quitar el álbum")

	almacen, id := almacenNuevo(t)
	ponerServidor(almacen, id, puertoCerrado(t))
	e, _ := rutasDe(almacen)
	_, rec = pedir(e, http.MethodDelete, "/api/collections/7/items/21", "", id, xgb())
	comprobarError(t, rec, http.StatusBadGateway, "No se pudo conectar con Plex")
	sinSecreto(t, reg, rec.Body.String())
}

func TestMover(t *testing.T) {
	reg := capturarRegistro(t)
	nuevo := func() *plexFalso {
		return nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	}

	casos := []struct {
		cuerpo string
		uri    string
	}{
		{`{"after":5}`, "/library/collections/7/items/21/move?after=5"},
		{`{"after":-3}`, "/library/collections/7/items/21/move?after=-3"},
		{`{"after":0}`, "/library/collections/7/items/21/move"},
		{`{"after":null}`, "/library/collections/7/items/21/move"},
		{`{}`, "/library/collections/7/items/21/move"},
		{``, "/library/collections/7/items/21/move"},
		{"\n {\"after\":5} \n", "/library/collections/7/items/21/move?after=5"},
	}
	for _, caso := range casos {
		f := nuevo()
		rec, vistas := probar(t, f, http.MethodPut, "/api/collections/7/items/21/move", caso.cuerpo)
		if rec.Code != http.StatusOK {
			t.Fatalf("cuerpo %q: estado = %d (%s)", caso.cuerpo, rec.Code, rec.Body.String())
		}
		comprobarPeticiones(t, vistas, pet("PUT", caso.uri, "", nil))
	}

	for _, cuerpo := range []string{`{"after":"5"}`, `{"after":1.5}`, `{mal`} {
		f := nuevo()
		rec, vistas := probar(t, f, http.MethodPut, "/api/collections/7/items/21/move", cuerpo)
		comprobarError(t, rec, http.StatusBadRequest, "JSON inválido")
		if len(vistas) != 0 {
			t.Errorf("Plex recibió %d peticiones con el cuerpo %q", len(vistas), cuerpo)
		}
	}

	f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(400) })
	rec, _ := probar(t, f, http.MethodPut, "/api/collections/7/items/21/move", `{"after":5}`)
	comprobarError(t, rec, http.StatusBadRequest, "No se pudo mover el álbum")
	sinSecreto(t, reg)
}

func TestCaratula(t *testing.T) {
	reg := capturarRegistro(t)
	nuevo := func() *plexFalso {
		return nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	}

	t.Run("URL remota", func(t *testing.T) {
		f := nuevo()
		rec, vistas := probar(t, f, http.MethodPost, "/api/collections/7/poster?url=https%3A%2F%2Fejemplo%2Fa+b.jpg", "xxx")
		if rec.Code != http.StatusOK {
			t.Fatalf("estado = %d (%s)", rec.Code, rec.Body.String())
		}
		comprobarJSON(t, rec, `{"ok":true}`)
		comprobarPeticiones(t, vistas, pet("POST",
			"/library/collections/7/posters?url=https%3A%2F%2Fejemplo%2Fa%20b.jpg", "", nil))
	})

	t.Run("URL remota con UTF-8 inválido", func(t *testing.T) {
		f := nuevo()
		rec, vistas := probar(t, f, http.MethodPost, "/api/collections/7/poster?url=\xff", "xxx")
		if rec.Code != http.StatusOK {
			t.Fatalf("estado = %d (%s)", rec.Code, rec.Body.String())
		}
		comprobarPeticiones(t, vistas, pet("POST",
			"/library/collections/7/posters?url=%EF%BF%BD", "", nil))
	})

	t.Run("cuerpo binario", func(t *testing.T) {
		f := nuevo()
		almacen, id := montarServidor(t, f)
		e, _ := rutasDe(almacen)
		_, rec := pedir(e, http.MethodPost, "/api/collections/7/poster", "\xff\xd8\xff", id,
			map[string]string{"X-GB": "1", "Content-Type": "image/png"})
		if rec.Code != http.StatusOK {
			t.Fatalf("estado = %d (%s)", rec.Code, rec.Body.String())
		}
		comprobarPeticiones(t, f.vistas(),
			pet("POST", "/library/collections/7/posters", "image/png", []byte{0xff, 0xd8, 0xff}))

		f = nuevo()
		almacen, id = montarServidor(t, f)
		e, _ = rutasDe(almacen)
		_, rec = pedir(e, http.MethodPost, "/api/collections/7/poster", "\xff\xd8\xff", id, xgb())
		if rec.Code != http.StatusOK {
			t.Fatalf("estado = %d (%s)", rec.Code, rec.Body.String())
		}
		comprobarPeticiones(t, f.vistas(),
			pet("POST", "/library/collections/7/posters", "image/jpeg", []byte{0xff, 0xd8, 0xff}))
	})

	t.Run("query no url", func(t *testing.T) {
		for _, query := range []string{"url=", "otro=x"} {
			f := nuevo()
			_, vistas := probar(t, f, http.MethodPost, "/api/collections/7/poster?"+query, "\xff\xd8\xff")
			comprobarPeticiones(t, vistas,
				pet("POST", "/library/collections/7/posters", "image/jpeg", []byte{0xff, 0xd8, 0xff}))
		}
	})

	t.Run("sin imagen", func(t *testing.T) {
		f := nuevo()
		rec, vistas := probar(t, f, http.MethodPost, "/api/collections/7/poster", "")
		comprobarError(t, rec, http.StatusBadRequest, "Falta la imagen")
		if len(vistas) != 0 {
			t.Errorf("Plex recibió %d peticiones sin imagen", len(vistas))
		}
	})

	t.Run("tope", func(t *testing.T) {
		f := nuevo()
		rec, vistas := probar(t, f, http.MethodPost, "/api/collections/7/poster",
			strings.Repeat("x", 15*1024*1024+1))
		comprobarError(t, rec, http.StatusRequestEntityTooLarge, "Cuerpo demasiado grande")
		if len(vistas) != 0 {
			t.Errorf("Plex recibió %d peticiones con el cuerpo demasiado grande", len(vistas))
		}

		f = nuevo()
		datos := strings.Repeat("x", 15*1024*1024)
		rec, vistas = probar(t, f, http.MethodPost, "/api/collections/7/poster", datos)
		if rec.Code != http.StatusOK {
			t.Fatalf("estado = %d (%s)", rec.Code, rec.Body.String())
		}
		if len(vistas) != 1 || len(vistas[0].cuerpo) != 15*1024*1024 {
			t.Errorf("Plex recibió %#v", vistas)
		}
	})

	t.Run("Plex rechaza la imagen", func(t *testing.T) {
		for _, ruta := range []string{
			"/api/collections/7/poster?url=https%3A%2F%2Fejemplo%2Fa.jpg",
			"/api/collections/7/poster",
		} {
			f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(415) })
			cuerpo := "xxx"
			if strings.Contains(ruta, "?") {
				cuerpo = ""
			}
			rec, _ := probar(t, f, http.MethodPost, ruta, cuerpo)
			comprobarError(t, rec, 415, "Plex rechazó la imagen")
		}
	})
	sinSecreto(t, reg)
}

func TestForzarOrdenManual(t *testing.T) {
	reg := capturarRegistro(t)

	t.Run("correcto", func(t *testing.T) {
		f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
		almacen, _ := montarServidor(t, f)
		_, rutas := rutasDe(almacen)
		rutas.forzarOrdenManual(context.Background(),
			plex.Servidor{BaseURI: f.srv.URL, Token: tokenSecreto, MachineID: "maquina-1"}, "7")
		comprobarPeticiones(t, f.vistas(), pet("PUT", "/library/metadata/7/prefs?collectionSort=2", "", nil))
		if strings.Contains(reg.String(), "[colecciones]") {
			t.Errorf("se registró algo: %q", reg.String())
		}
	})

	for _, estado := range []int{404, 500} {
		f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(estado) })
		almacen, _ := montarServidor(t, f)
		_, rutas := rutasDe(almacen)
		rutas.forzarOrdenManual(context.Background(),
			plex.Servidor{BaseURI: f.srv.URL, Token: tokenSecreto}, "7")
		if strings.Contains(reg.String(), "[colecciones]") {
			t.Errorf("con estado %d se registró algo: %q", estado, reg.String())
		}
	}

	t.Run("puerto cerrado", func(t *testing.T) {
		almacen, _ := almacenNuevo(t)
		_, rutas := rutasDe(almacen)
		rutas.forzarOrdenManual(context.Background(),
			plex.Servidor{BaseURI: puertoCerrado(t), Token: tokenSecreto}, "7")
		if strings.Count(reg.String(), "[colecciones]") != 1 {
			t.Errorf("líneas [colecciones] = %d; se esperaba una: %q",
				strings.Count(reg.String(), "[colecciones]"), reg.String())
		}
		if !strings.Contains(reg.String(),
			"[colecciones] no se pudo fijar el orden manual: No se pudo conectar con Plex") {
			t.Errorf("registro = %q", reg.String())
		}
	})

	t.Run("cliente que se va", func(t *testing.T) {
		f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) {
			t.Error("Plex no debía recibir nada con el contexto cancelado")
		})
		almacen, _ := montarServidor(t, f)
		_, rutas := rutasDe(almacen)
		ctx, cancelar := context.WithCancel(context.Background())
		cancelar()
		antes := reg.String()
		rutas.forzarOrdenManual(ctx, plex.Servidor{BaseURI: f.srv.URL, Token: tokenSecreto}, "7")
		nuevo := reg.String()[len(antes):]
		if strings.Contains(nuevo, "[colecciones]") {
			t.Errorf("se registró algo: %q", nuevo)
		}
		if len(f.vistas()) != 0 {
			t.Errorf("Plex recibió %d peticiones", len(f.vistas()))
		}
	})

	t.Run("clave codificada", func(t *testing.T) {
		f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
		almacen, _ := montarServidor(t, f)
		_, rutas := rutasDe(almacen)
		rutas.forzarOrdenManual(context.Background(),
			plex.Servidor{BaseURI: f.srv.URL, Token: tokenSecreto}, "a b/c")
		comprobarPeticiones(t, f.vistas(),
			pet("PUT", "/library/metadata/a%20b%2Fc/prefs?collectionSort=2", "", nil))
	})
	sinSecreto(t, reg)
}

func TestTopeCuerpo(t *testing.T) {
	reg := capturarRegistro(t)
	cuerpo := `{"title":"` + strings.Repeat("x", 5*1024*1024) + `"}`
	rutas := []struct {
		metodo string
		ruta   string
	}{
		{http.MethodPost, "/api/collections"},
		{http.MethodPut, "/api/collections/7"},
		{http.MethodPut, "/api/collections/7/items"},
		{http.MethodPut, "/api/collections/7/items/21/move"},
	}
	for _, r := range rutas {
		f := nuevoPlexFalso(t, func(w http.ResponseWriter, req *http.Request) {
			t.Errorf("Plex recibió %s %s con el cuerpo pasado", req.Method, req.URL.RequestURI())
		})
		rec, vistas := probar(t, f, r.metodo, r.ruta, cuerpo)
		comprobarError(t, rec, http.StatusRequestEntityTooLarge, "Cuerpo demasiado grande")
		if len(vistas) != 0 {
			t.Errorf("%s %s: Plex recibió %d peticiones", r.metodo, r.ruta, len(vistas))
		}
	}
	sinSecreto(t, reg)
}

func TestCancelacion(t *testing.T) {
	reg := capturarRegistro(t)
	f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	almacen, id := montarServidor(t, f)
	e, _ := rutasDe(almacen)

	ctx, cancelar := context.WithCancel(context.Background())
	cancelar()

	casos := []struct {
		metodo string
		ruta   string
		cuerpo string
	}{
		{http.MethodGet, "/api/collections?section=5", ""},
		{http.MethodPost, "/api/collections", `{"title":"Mi colección","section":5,"keys":[10,20]}`},
		{http.MethodPut, "/api/collections/7", `{"section":5}`},
		{http.MethodPost, "/api/collections/7/poster", "xxx"},
	}
	for _, caso := range casos {
		req := httptest.NewRequest(caso.metodo, caso.ruta, strings.NewReader(caso.cuerpo))
		req.Header.Set("Cookie", "gbsid="+id)
		if caso.metodo != http.MethodGet {
			req.Header.Set("X-GB", "1")
		}
		req = req.WithContext(ctx)
		rec := httptest.NewRecorder()
		e.Atender(rec, req)
		if rec.Body.Len() != 0 {
			t.Errorf("%s %s: escribió %q", caso.metodo, caso.ruta, rec.Body.String())
		}
		if rec.Header().Get("Content-Type") != "" {
			t.Errorf("%s %s: puso Content-Type %q", caso.metodo, caso.ruta, rec.Header().Get("Content-Type"))
		}
	}
	if strings.Contains(reg.String(), "[plex]") || strings.Contains(reg.String(), "[colecciones]") {
		t.Errorf("registro = %q", reg.String())
	}
	sinSecreto(t, reg)
}

func TestHigiene(t *testing.T) {
	reg := capturarRegistro(t)
	f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, respuestaColecciones) })
	rec, _ := probar(t, f, http.MethodGet, "/api/collections?section=5", "")
	sinSecreto(t, reg, rec.Body.String(), rec.Header().Get("Set-Cookie"))
}
