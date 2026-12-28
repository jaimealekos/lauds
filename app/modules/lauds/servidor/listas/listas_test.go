package listas

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/carpetas"
	"lauds/modules/lauds/servidor/exportar"
	"lauds/modules/lauds/servidor/modelo"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/sesiones"
	"lauds/modules/lauds/servidor/web"
)

// fechasFijas es la FechasDeAlta de las pruebas: guarda la clave que le piden y
// devuelve un mapa fijo.
type fechasFijas struct {
	mapa  map[int64]int64
	clave string
}

func (f *fechasFijas) DeAlta(_ context.Context, playlistKey string) map[int64]int64 {
	f.clave = playlistKey
	if f.mapa == nil {
		return map[int64]int64{}
	}
	return f.mapa
}

// registroPlex es una petición recibida por el Plex falso.
type registroPlex struct {
	metodo      string
	camino      string
	consulta    string
	token       string
	contentType string
	cuerpo      []byte
}

// plexFalso es un Plex de mentira que apunta lo que recibe.
type plexFalso struct {
	servidor  *httptest.Server
	mu        sync.Mutex
	recibidas []registroPlex
}

func nuevoPlexFalso(t *testing.T, responder func(http.ResponseWriter, *http.Request)) *plexFalso {
	t.Helper()
	pf := &plexFalso{}
	pf.servidor = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cuerpo, _ := io.ReadAll(r.Body)
		pf.mu.Lock()
		pf.recibidas = append(pf.recibidas, registroPlex{
			metodo:      r.Method,
			camino:      r.URL.EscapedPath(),
			consulta:    r.URL.RawQuery,
			token:       r.Header.Get("X-Plex-Token"),
			contentType: r.Header.Get("Content-Type"),
			cuerpo:      cuerpo,
		})
		pf.mu.Unlock()
		responder(w, r)
	}))
	t.Cleanup(pf.servidor.Close)
	return pf
}

func (p *plexFalso) registros() []registroPlex {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]registroPlex(nil), p.recibidas...)
}

// entorno es un módulo listas montado con un Plex falso y una sesión.
type entorno struct {
	t             *testing.T
	plexFalso     *plexFalso
	almacen       *sesiones.Almacen
	fechas        *fechasFijas
	rutas         *Rutas
	enrutador     *web.Enrutador
	id            string // sesión con servidor Plex
	idSinServidor string
	registro      *bytes.Buffer
}

func montar(t *testing.T, responder func(http.ResponseWriter, *http.Request)) *entorno {
	t.Helper()
	e := &entorno{t: t, fechas: &fechasFijas{}, registro: capturarRegistro(t)}
	e.plexFalso = nuevoPlexFalso(t, responder)
	cliente := plex.Nuevo("id-prueba")
	e.almacen = sesiones.Cargar(filepath.Join(t.TempDir(), "sessions.json"))
	e.rutas = &Rutas{Plex: cliente, Sesiones: e.almacen, Fechas: e.fechas}
	e.enrutador = web.NuevoEnrutador()
	e.rutas.Registrar(e.enrutador)
	e.id = e.nuevaSesion(true)
	e.idSinServidor = e.nuevaSesion(false)
	return e
}

func (e *entorno) nuevaSesion(conServidor bool) string {
	w := httptest.NewRecorder()
	s := e.almacen.Asegurar(w, httptest.NewRequest("GET", "/", nil))
	if conServidor {
		e.almacen.Actualizar(s.ID, func(x *sesiones.Sesion) {
			x.Server = &plex.Servidor{
				BaseURI:   e.plexFalso.servidor.URL,
				Token:     "SERVIDOR-SECRETO",
				Nombre:    "NAS",
				MachineID: "maquina-1",
			}
		})
	}
	return s.ID
}

func (e *entorno) fijarBase(uri string) {
	e.almacen.Actualizar(e.id, func(x *sesiones.Sesion) { x.Server.BaseURI = uri })
}

func capturarRegistro(t *testing.T) *bytes.Buffer {
	t.Helper()
	buf := &bytes.Buffer{}
	anterior := log.Writer()
	banderas := log.Flags()
	log.SetOutput(buf)
	log.SetFlags(0)
	t.Cleanup(func() {
		if strings.Contains(buf.String(), "SECRETO") || strings.Contains(buf.String(), "X-Plex-Token") {
			t.Error("el registro lleva el token")
		}
		log.SetOutput(anterior)
		log.SetFlags(banderas)
	})
	return buf
}

func (e *entorno) pedir(metodo, camino, cuerpo, id string, ajustes ...func(*http.Request)) (*httptest.ResponseRecorder, any) {
	e.t.Helper()
	var lector io.Reader
	if cuerpo != "" {
		lector = strings.NewReader(cuerpo)
	}
	r := httptest.NewRequest(metodo, camino, lector)
	if id != "" {
		r.Header.Set("Cookie", "gbsid="+id)
	}
	if metodo != http.MethodGet && metodo != http.MethodHead {
		r.Header.Set("X-GB", "1")
	}
	for _, ajuste := range ajustes {
		ajuste(r)
	}
	return e.atender(r)
}

func (e *entorno) atender(r *http.Request) (*httptest.ResponseRecorder, any) {
	e.t.Helper()
	w := httptest.NewRecorder()
	var pánico any
	func() {
		defer func() { pánico = recover() }()
		e.enrutador.Atender(w, r)
	}()
	comprobarSinSecretos(e.t, w)
	return w, pánico
}

func comprobarSinSecretos(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	if bytes.Contains(w.Body.Bytes(), []byte("SECRETO")) {
		t.Error("la respuesta lleva el token")
	}
	for nombre, valores := range w.Header() {
		if strings.Contains(nombre, "X-Plex-Token") {
			t.Errorf("la respuesta lleva la cabecera %s", nombre)
		}
		for _, valor := range valores {
			if strings.Contains(valor, "SECRETO") {
				t.Errorf("la cabecera %s lleva el token", nombre)
			}
		}
	}
}

func responderEstado(estado int, cuerpo string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(estado)
		io.WriteString(w, cuerpo)
	}
}

func responderJSON(cuerpo string) func(http.ResponseWriter, *http.Request) {
	return responderEstado(200, cuerpo)
}

func comprobarJSON(t *testing.T, cuerpo []byte, esperado string) {
	t.Helper()
	var obtenido, quiero any
	if err := json.Unmarshal(cuerpo, &obtenido); err != nil {
		t.Errorf("el cuerpo no es JSON: %s (%v)", cuerpo, err)
		return
	}
	if err := json.Unmarshal([]byte(esperado), &quiero); err != nil {
		t.Fatalf("lo esperado no es JSON: %v", err)
	}
	if !reflect.DeepEqual(obtenido, quiero) {
		t.Errorf("cuerpo = %s; se esperaba %s", cuerpo, esperado)
	}
}

func comprobarError(t *testing.T, estado int, cuerpo []byte, estadoEsperado int, mensaje string) {
	t.Helper()
	if estado != estadoEsperado {
		t.Errorf("estado = %d; se esperaba %d (cuerpo %s)", estado, estadoEsperado, cuerpo)
	}
	comprobarJSON(t, cuerpo, fmt.Sprintf(`{"error":%q}`, mensaje))
}

func comprobarPeticion(t *testing.T, got registroPlex, metodo, camino, consulta, token string) {
	t.Helper()
	if got.metodo != metodo || got.camino != camino || got.consulta != consulta || got.token != token {
		t.Errorf("Plex recibió %+v; se esperaba %s %s?%s token %s", got, metodo, camino, consulta, token)
	}
}

func datos(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i % 251)
	}
	return b
}

// --- Criterio 1 ------------------------------------------------------------

func TestAtenderRutas(t *testing.T) {
	e := montar(t, func(http.ResponseWriter, *http.Request) {})
	casos := []struct {
		metodo string
		camino string
		casa   bool
	}{
		{"GET", "/api/playlists", true},
		{"GET", "/api/playlists/5/items", true},
		{"GET", "/api/playlists/5/zip", true},
		{"POST", "/api/playlists", true},
		{"PUT", "/api/playlists/5", true},
		{"DELETE", "/api/playlists/5", true},
		{"PUT", "/api/playlists/5/items", true},
		{"DELETE", "/api/playlists/5/items/7", true},
		{"PUT", "/api/playlists/5/items/7/move", true},
		{"POST", "/api/playlists/5/poster", true},
		{"GET", "/api/playlists/5", false},
		{"HEAD", "/api/playlists", false},
		{"POST", "/api/playlists/5/items", false},
		{"DELETE", "/api/playlists/5/items/7/move", false},
		{"GET", "/api/playlists/5/items/7", false},
	}
	for _, caso := range casos {
		r := httptest.NewRequest(caso.metodo, caso.camino, nil)
		w := httptest.NewRecorder()
		if got := e.enrutador.Atender(w, r); got != caso.casa {
			t.Errorf("Atender(%s %s) = %v; se esperaba %v", caso.metodo, caso.camino, got, caso.casa)
		}
		if !caso.casa && w.Body.Len() != 0 {
			t.Errorf("Atender(%s %s) escribió %q", caso.metodo, caso.camino, w.Body.Bytes())
		}
	}
}

// --- Criterio 2 ------------------------------------------------------------

func TestSinSesion(t *testing.T) {
	e := montar(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("Plex recibió %s %s sin sesión", r.Method, r.URL.Path)
	})
	rutas := []struct{ metodo, camino, cuerpo string }{
		{"GET", "/api/playlists", ""},
		{"GET", "/api/playlists/5/items", ""},
		{"GET", "/api/playlists/5/zip", ""},
		{"POST", "/api/playlists", `{"title":"x"}`},
		{"PUT", "/api/playlists/5", `{"title":"x"}`},
		{"DELETE", "/api/playlists/5", ""},
		{"PUT", "/api/playlists/5/items", `{"keys":[1]}`},
		{"DELETE", "/api/playlists/5/items/7", ""},
		{"PUT", "/api/playlists/5/items/7/move", `{"after":1}`},
		{"POST", "/api/playlists/5/poster", ""},
	}
	for _, caso := range rutas {
		for _, id := range []string{"", e.idSinServidor} {
			w, _ := e.pedir(caso.metodo, caso.camino, caso.cuerpo, id)
			comprobarError(t, w.Code, w.Body.Bytes(), 401, "Sesión sin servidor Plex configurado")
		}
	}
	if e.fechas.clave != "" {
		t.Errorf("fechas se consultó sin sesión: %q", e.fechas.clave)
	}
	if regs := e.plexFalso.registros(); len(regs) != 0 {
		t.Errorf("Plex recibió %+v sin sesión", regs)
	}
}

// --- Criterio 3 ------------------------------------------------------------

func TestSinCabeceraXGB(t *testing.T) {
	e := montar(t, responderJSON(`{"MediaContainer":{}}`))
	sinXGB := func(r *http.Request) { r.Header.Del("X-GB") }
	escrituras := []struct{ metodo, camino, cuerpo string }{
		{"POST", "/api/playlists", `{"title":"x"}`},
		{"PUT", "/api/playlists/5", `{"title":"x"}`},
		{"DELETE", "/api/playlists/5", ""},
		{"PUT", "/api/playlists/5/items", `{"keys":[1]}`},
		{"DELETE", "/api/playlists/5/items/7", ""},
		{"PUT", "/api/playlists/5/items/7/move", `{"after":1}`},
		{"POST", "/api/playlists/5/poster", ""},
	}
	for _, caso := range escrituras {
		w, _ := e.pedir(caso.metodo, caso.camino, caso.cuerpo, e.id, sinXGB)
		comprobarError(t, w.Code, w.Body.Bytes(), 403, "Falta cabecera X-GB")
	}
	if regs := e.plexFalso.registros(); len(regs) != 0 {
		t.Errorf("Plex recibió %+v sin X-GB", regs)
	}
	lecturas := []struct{ metodo, camino string }{
		{"GET", "/api/playlists"},
		{"GET", "/api/playlists/5/items"},
		{"GET", "/api/playlists/5/zip"},
	}
	for _, caso := range lecturas {
		w, _ := e.pedir(caso.metodo, caso.camino, "", e.id, sinXGB)
		if w.Code == 403 {
			t.Errorf("%s %s respondió 403 sin X-GB", caso.metodo, caso.camino)
		}
	}
}

// --- Criterio 4 ------------------------------------------------------------

func TestListar(t *testing.T) {
	e := montar(t, responderJSON(`{"MediaContainer":{"size":2,"Metadata":[{"ratingKey":"10","title":"Mi lista","smart":false,"leafCount":"3","duration":900000,"thumb":"/t.png","summary":"Resumen","updatedAt":1700000000,"addedAt":1600000000},{"ratingKey":11,"title":"Otra","smart":true,"composite":"/c.png"}]}}`))
	w, p := e.pedir("GET", "/api/playlists", "", e.id)
	if p != nil {
		t.Fatalf("panic: %v", p)
	}
	if w.Code != 200 {
		t.Fatalf("estado = %d; se esperaba 200", w.Code)
	}
	comprobarJSON(t, w.Body.Bytes(), `{"playlists":[{"key":10,"title":"Mi lista","smart":false,"leafCount":3,"duration":900000,"thumb":"/t.png","summary":"Resumen","updatedAt":1700000000,"addedAt":1600000000},{"key":11,"title":"Otra","smart":true,"leafCount":0,"duration":0,"thumb":"/c.png","summary":"","updatedAt":0,"addedAt":0}]}`)
	regs := e.plexFalso.registros()
	if len(regs) != 1 {
		t.Fatalf("Plex recibió %d peticiones; se esperaba 1", len(regs))
	}
	comprobarPeticion(t, regs[0], "GET", "/playlists", "playlistType=audio", "SERVIDOR-SECRETO")
}

// --- Criterio 5 ------------------------------------------------------------

func TestListarRaro(t *testing.T) {
	for _, cuerpo := range []string{
		"", "{}", "null", `{"MediaContainer":null}`,
		`{"MediaContainer":{}}`, `{"MediaContainer":{"Metadata":null}}`,
	} {
		e := montar(t, responderJSON(cuerpo))
		w, _ := e.pedir("GET", "/api/playlists", "", e.id)
		if w.Code != 200 {
			t.Errorf("cuerpo %q: estado = %d; se esperaba 200", cuerpo, w.Code)
		}
		comprobarJSON(t, w.Body.Bytes(), `{"playlists":[]}`)
	}

	e := montar(t, responderEstado(404, "<html>no</html>"))
	w, _ := e.pedir("GET", "/api/playlists", "", e.id)
	comprobarError(t, w.Code, w.Body.Bytes(), 404, "Plex 404 en /playlists")

	e = montar(t, responderEstado(200, "<html>"))
	w, _ = e.pedir("GET", "/api/playlists", "", e.id)
	comprobarError(t, w.Code, w.Body.Bytes(), 502, "Respuesta de Plex no es JSON")

	cerrada := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	uri := cerrada.URL
	cerrada.Close()
	e = montar(t, responderJSON("{}"))
	e.fijarBase(uri)
	w, _ = e.pedir("GET", "/api/playlists", "", e.id)
	comprobarError(t, w.Code, w.Body.Bytes(), 502, "No se pudo conectar con Plex")
}

// --- Criterio 6 ------------------------------------------------------------

func TestElementos(t *testing.T) {
	cuerpo := `{"MediaContainer":{"duration":900000,"Metadata":[{"ratingKey":"10","title":"Pista uno","playlistItemID":880,"Media":[{"Part":[{"key":"/library/parts/1/2/a.flac"}]}]},{"ratingKey":11,"title":"Pista dos","playlistItemID":"881"}]}}`
	e := montar(t, responderJSON(cuerpo))
	e.fechas.mapa = map[int64]int64{880: 1600000000, 999: 1}
	w, p := e.pedir("GET", "/api/playlists/5/items", "", e.id)
	if p != nil {
		t.Fatalf("panic: %v", p)
	}
	if w.Code != 200 {
		t.Fatalf("estado = %d; se esperaba 200", w.Code)
	}
	var got respuestaElementos
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("cuerpo no es JSON: %v", err)
	}
	if got.Duration != 900000 || len(got.Items) != 2 {
		t.Fatalf("respuesta = %+v", got)
	}
	if got.Items[0].Clave != 10 || got.Items[0].ClaveElemento != 880 || got.Items[0].AltaEnLista != 1600000000 {
		t.Errorf("primer elemento = %+v", got.Items[0])
	}
	if got.Items[1].Clave != 11 || got.Items[1].ClaveElemento != 881 || got.Items[1].AltaEnLista != 0 {
		t.Errorf("segundo elemento = %+v", got.Items[1])
	}
	var crudo struct {
		Items []map[string]any `json:"items"`
	}
	json.Unmarshal(w.Body.Bytes(), &crudo)
	if _, ok := crudo.Items[1]["pa"]; ok {
		t.Error("el segundo elemento lleva pa")
	}
	regs := e.plexFalso.registros()
	if len(regs) != 1 {
		t.Fatalf("Plex recibió %d peticiones", len(regs))
	}
	comprobarPeticion(t, regs[0], "GET", "/playlists/5/items", "", "SERVIDOR-SECRETO")
	if e.fechas.clave != "5" {
		t.Errorf("fechas.clave = %q; se esperaba 5", e.fechas.clave)
	}
}

// --- Criterio 7 ------------------------------------------------------------

func TestElementosClaveCodificada(t *testing.T) {
	e := montar(t, responderJSON(`{"MediaContainer":{}}`))
	w, _ := e.pedir("GET", "/api/playlists/a%20b/items", "", e.id)
	if w.Code != 200 {
		t.Fatalf("estado = %d; se esperaba 200", w.Code)
	}
	regs := e.plexFalso.registros()
	if len(regs) != 1 {
		t.Fatalf("Plex recibió %d peticiones", len(regs))
	}
	comprobarPeticion(t, regs[0], "GET", "/playlists/a%20b/items", "", "SERVIDOR-SECRETO")
	if e.fechas.clave != "a b" {
		t.Errorf("fechas.clave = %q; se esperaba «a b»", e.fechas.clave)
	}
}

// --- Criterio 8 ------------------------------------------------------------

func TestElementosRaro(t *testing.T) {
	t.Run("sin MediaContainer", func(t *testing.T) {
		e := montar(t, responderJSON(`{}`))
		e.fechas.mapa = map[int64]int64{880: 0}
		w, _ := e.pedir("GET", "/api/playlists/5/items", "", e.id)
		if w.Code != 200 {
			t.Fatalf("estado = %d; se esperaba 200", w.Code)
		}
		comprobarJSON(t, w.Body.Bytes(), `{"items":[],"duration":0}`)
	})

	t.Run("playlistItemID ausente y fecha cero", func(t *testing.T) {
		e := montar(t, responderJSON(`{"MediaContainer":{"Metadata":[{"ratingKey":7,"title":"Sin id"},{"ratingKey":8,"title":"Con id","playlistItemID":880}]}}`))
		e.fechas.mapa = map[int64]int64{880: 0}
		w, _ := e.pedir("GET", "/api/playlists/5/items", "", e.id)
		var crudo struct {
			Items []map[string]any `json:"items"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &crudo); err != nil {
			t.Fatalf("cuerpo no es JSON: %v", err)
		}
		if len(crudo.Items) != 2 {
			t.Fatalf("items = %d; se esperaban 2", len(crudo.Items))
		}
		if crudo.Items[0]["ii"] != float64(0) {
			t.Errorf("primer ii = %v; se esperaba 0", crudo.Items[0]["ii"])
		}
		if _, ok := crudo.Items[0]["pa"]; ok {
			t.Error("el elemento sin id lleva pa")
		}
		if _, ok := crudo.Items[1]["pa"]; ok {
			t.Error("el elemento con fecha 0 lleva pa")
		}
	})

	t.Run("duplicados por posición", func(t *testing.T) {
		e := montar(t, responderJSON(`{"MediaContainer":{"Metadata":[{"ratingKey":11,"title":"A","playlistItemID":1},{"ratingKey":11,"title":"B","playlistItemID":2}]}}`))
		w, _ := e.pedir("GET", "/api/playlists/5/items", "", e.id)
		var got respuestaElementos
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatalf("cuerpo no es JSON: %v", err)
		}
		if len(got.Items) != 2 || got.Items[0].ClaveElemento != 1 || got.Items[1].ClaveElemento != 2 {
			t.Errorf("items = %+v", got.Items)
		}
	})

	t.Run("estado 404", func(t *testing.T) {
		e := montar(t, responderEstado(404, ""))
		w, _ := e.pedir("GET", "/api/playlists/5/items", "", e.id)
		comprobarError(t, w.Code, w.Body.Bytes(), 404, "Plex 404 en /playlists/5/items")
	})
}

// --- Criterio 9 ------------------------------------------------------------

func TestZip(t *testing.T) {
	const cuerpoItems = `{"MediaContainer":{"title":"Mi lista","duration":9000,"Metadata":[{"ratingKey":"10","title":"Canción","duration":1000,"grandparentTitle":"A","Media":[{"Part":[{"key":"/library/parts/1/2/a.flac","file":"/m/a.flac"}]}]},{"ratingKey":11,"title":"Otra","Media":[{"Part":[{"key":"/library/parts/3/4/b.mp3"}]}]}]}}`
	responder := func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/playlists/5/items":
			io.WriteString(w, cuerpoItems)
		case "/library/parts/1/2/a.flac":
			w.Write(datos(100000))
		case "/library/parts/3/4/b.mp3":
			// cero bytes
		default:
			http.NotFound(w, r)
		}
	}
	e := montar(t, responder)
	antes := time.Now()
	w, p := e.pedir("GET", "/api/playlists/5/zip", "", e.id)
	despues := time.Now()
	if p != nil {
		t.Fatalf("panic: %v", p)
	}
	if w.Code != 200 {
		t.Fatalf("estado = %d; se esperaba 200", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/zip" {
		t.Errorf("Content-Type = %q", ct)
	}
	if cc := w.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control = %q", cc)
	}
	if cl := w.Header().Get("Content-Length"); cl != "" {
		t.Errorf("Content-Length = %q; no debía estar", cl)
	}
	esperadoDisposicion := exportar.DisposicionAdjunto(exportar.NombreSeguro("Mi lista") + ".zip")
	if cd := w.Header().Get("Content-Disposition"); cd != esperadoDisposicion {
		t.Errorf("Content-Disposition = %q; se esperaba %q", cd, esperadoDisposicion)
	}

	pistas := []exportar.Pista{
		{Titulo: "Canción", Artista: "A", Duracion: 1000, Fichero: "/m/a.flac", Parte: "/library/parts/1/2/a.flac"},
		{Titulo: "Otra", Parte: "/library/parts/3/4/b.mp3"},
	}
	nombres := exportar.NombresDePistas(pistas)
	if !reflect.DeepEqual(nombres, []string{"01 - A - Canción.flac", "02 - Otra.mp3"}) {
		t.Fatalf("nombres = %q", nombres)
	}
	lector, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil {
		t.Fatalf("zip ilegible: %v", err)
	}
	if len(lector.File) != 3 {
		t.Fatalf("ficheros = %d; se esperaban 3", len(lector.File))
	}
	contenidos := [][]byte{
		[]byte(exportar.ListaM3u8(pistas, nombres)),
		datos(100000),
		{},
	}
	nombresZip := []string{"Mi lista.m3u8", "01 - A - Canción.flac", "02 - Otra.mp3"}
	for i, f := range lector.File {
		if f.Name != nombresZip[i] {
			t.Errorf("fichero %d: nombre = %q; se esperaba %q", i, f.Name, nombresZip[i])
		}
		if f.Method != zip.Store {
			t.Errorf("fichero %d: método = %d; se esperaba Store", i, f.Method)
		}
		if f.Modified.Before(antes.Add(-2*time.Second)) || f.Modified.After(despues.Add(2*time.Second)) {
			t.Errorf("fichero %d: Modified = %v, fuera de [%v, %v]", i, f.Modified, antes, despues)
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("no se pudo abrir %q: %v", f.Name, err)
		}
		got, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatalf("no se pudo leer %q: %v", f.Name, err)
		}
		if !bytes.Equal(got, contenidos[i]) {
			t.Errorf("fichero %d: %d bytes; se esperaban %d", i, len(got), len(contenidos[i]))
		}
	}

	regs := e.plexFalso.registros()
	if len(regs) != 3 {
		t.Fatalf("Plex recibió %d peticiones; se esperaban 3", len(regs))
	}
	comprobarPeticion(t, regs[0], "GET", "/playlists/5/items", "", "SERVIDOR-SECRETO")
	comprobarPeticion(t, regs[1], "GET", "/library/parts/1/2/a.flac", "", "SERVIDOR-SECRETO")
	comprobarPeticion(t, regs[2], "GET", "/library/parts/3/4/b.mp3", "", "SERVIDOR-SECRETO")
}

// --- Criterio 10 -----------------------------------------------------------

func TestZipVacia(t *testing.T) {
	e := montar(t, responderJSON(`{"MediaContainer":{"title":"Vacía"}}`))
	w, p := e.pedir("GET", "/api/playlists/5/zip", "", e.id)
	if p != nil {
		t.Fatalf("panic: %v", p)
	}
	comprobarError(t, w.Code, w.Body.Bytes(), 404, "La playlist está vacía: no hay nada que exportar")
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q; se esperaba JSON", ct)
	}
	regs := e.plexFalso.registros()
	if len(regs) != 1 || regs[0].camino != "/playlists/5/items" {
		t.Errorf("Plex recibió %+v; solo se esperaba la petición de elementos", regs)
	}
}

// --- Criterio 11 -----------------------------------------------------------

func TestZipPistaSinFichero(t *testing.T) {
	e := montar(t, responderJSON(`{"MediaContainer":{"title":"T","Metadata":[{"ratingKey":1,"title":"Uno","Media":[{"Part":[{"key":"/library/parts/1/2/a.flac"}]}]},{"ratingKey":2,"title":"Dos","Media":[{"Part":[{"key":"/library/parts/1/2/fi le.mp3"}]}]},{"ratingKey":3,"title":"Tres","Media":[{"Part":[{"key":""}]}]}]}}`))
	w, _ := e.pedir("GET", "/api/playlists/5/zip", "", e.id)
	comprobarError(t, w.Code, w.Body.Bytes(), 422, "La pista «Dos» no tiene fichero en Plex: no se puede exportar la playlist")
	if regs := e.plexFalso.registros(); len(regs) != 1 {
		t.Errorf("Plex recibió %d peticiones; se esperaba solo la de elementos", len(regs))
	}

	for _, clave := range []string{
		"/library/parts/1/2/../x",
		"/library/parts/1/a.flac",
		"/library/parts/1/2/a b.flac",
		"http://x/library/parts/1/2/a.flac",
	} {
		cuerpo := fmt.Sprintf(`{"MediaContainer":{"Metadata":[{"ratingKey":1,"title":"X","Media":[{"Part":[{"key":%q}]}]}]}}`, clave)
		e := montar(t, responderJSON(cuerpo))
		w, _ := e.pedir("GET", "/api/playlists/5/zip", "", e.id)
		comprobarError(t, w.Code, w.Body.Bytes(), 422, "La pista «X» no tiene fichero en Plex: no se puede exportar la playlist")
	}
}

// --- Criterio 12 -----------------------------------------------------------

func TestZipSinTitulo(t *testing.T) {
	cuerpoItems := `{"MediaContainer":{"Metadata":[{"ratingKey":1,"title":"U","Media":[{"Part":[{"key":"/library/parts/1/2/a.flac"}]}]}]}}`
	responder := func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/playlists/5/items" {
			io.WriteString(w, cuerpoItems)
			return
		}
		w.Write(datos(10))
	}
	e := montar(t, responder)
	w, _ := e.pedir("GET", "/api/playlists/5/zip", "", e.id)
	if w.Code != 200 {
		t.Fatalf("estado = %d; se esperaba 200", w.Code)
	}
	esperado := exportar.DisposicionAdjunto(exportar.NombreSeguro("Playlist 5") + ".zip")
	if cd := w.Header().Get("Content-Disposition"); cd != esperado {
		t.Errorf("Content-Disposition = %q; se esperaba %q", cd, esperado)
	}
	lector, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil {
		t.Fatalf("zip ilegible: %v", err)
	}
	if lector.File[0].Name != "Playlist 5.m3u8" {
		t.Errorf("primera entrada = %q; se esperaba Playlist 5.m3u8", lector.File[0].Name)
	}
}

// --- Criterio 13 -----------------------------------------------------------

func TestZipParteRechazada(t *testing.T) {
	cuerpoItems := `{"MediaContainer":{"title":"T","Metadata":[{"ratingKey":1,"title":"Canción","Media":[{"Part":[{"key":"/library/parts/1/2/a.flac"}]}]},{"ratingKey":2,"title":"Otra","Media":[{"Part":[{"key":"/library/parts/3/4/b.mp3"}]}]}]}}`
	responder := func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/playlists/5/items" {
			io.WriteString(w, cuerpoItems)
			return
		}
		if r.URL.Path == "/library/parts/1/2/a.flac" {
			w.Write(datos(1000))
			return
		}
		http.NotFound(w, r)
	}
	e := montar(t, responder)
	w, p := e.pedir("GET", "/api/playlists/5/zip", "", e.id)
	if p != http.ErrAbortHandler {
		t.Fatalf("panic = %v; se esperaba http.ErrAbortHandler", p)
	}
	if linea := strings.TrimSpace(e.registro.String()); linea != "[zip] playlist 5: No se pudo leer «Otra»: Plex respondió 404" {
		t.Errorf("registro = %q", linea)
	}
	if _, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len())); err == nil {
		t.Error("el zip cortado se leyó sin error")
	}
}

// --- Criterio 14 -----------------------------------------------------------

func TestZipClienteSeVa(t *testing.T) {
	ctx, cancelar := context.WithCancel(context.Background())
	defer cancelar()
	cuerpoItems := `{"MediaContainer":{"title":"T","Metadata":[{"ratingKey":1,"title":"Canción","Media":[{"Part":[{"key":"/library/parts/1/2/a.flac"}]}]}]}}`
	responder := func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/playlists/5/items" {
			io.WriteString(w, cuerpoItems)
			return
		}
		cancelar()
		w.Write(datos(1000))
	}
	e := montar(t, responder)
	r := httptest.NewRequest("GET", "/api/playlists/5/zip", nil)
	r.Header.Set("Cookie", "gbsid="+e.id)
	r = r.WithContext(ctx)
	w, p := e.atender(r)
	if p != nil {
		t.Fatalf("panic: %v", p)
	}
	if strings.Contains(e.registro.String(), "[zip]") {
		t.Errorf("el registro tiene una línea de zip: %q", e.registro.String())
	}
	if _, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len())); err == nil {
		t.Error("el zip cortado se leyó sin error")
	}
}

// --- Criterio 15 -----------------------------------------------------------

func TestCrear(t *testing.T) {
	e := montar(t, responderJSON(`{"MediaContainer":{"Metadata":[{"ratingKey":30,"title":"Nueva","leafCount":2}]}}`))
	w, p := e.pedir("POST", "/api/playlists", `{"title":"Nueva","keys":[10,20]}`, e.id)
	if p != nil {
		t.Fatalf("panic: %v", p)
	}
	if w.Code != 200 {
		t.Fatalf("estado = %d; se esperaba 200", w.Code)
	}
	comprobarJSON(t, w.Body.Bytes(), `{"playlist":{"key":30,"title":"Nueva","smart":false,"leafCount":2,"duration":0,"thumb":"","summary":"","updatedAt":0,"addedAt":0}}`)
	regs := e.plexFalso.registros()
	if len(regs) != 1 {
		t.Fatalf("Plex recibió %d peticiones", len(regs))
	}
	comprobarPeticion(t, regs[0], "POST", "/playlists", regs[0].consulta, "SERVIDOR-SECRETO")
	q, err := url.ParseQuery(regs[0].consulta)
	if err != nil {
		t.Fatalf("query no analizable: %v", err)
	}
	if q.Get("type") != "audio" || q.Get("smart") != "0" || q.Get("title") != "Nueva" ||
		q.Get("uri") != "server://maquina-1/com.plexapp.plugins.library/library/metadata/10,20" {
		t.Errorf("query = %v", q)
	}
}

// --- Criterio 16 -----------------------------------------------------------

func TestCrearRaro(t *testing.T) {
	e := montar(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("Plex recibió %s %s con un cuerpo inválido", r.Method, r.URL.Path)
	})
	for _, cuerpo := range []string{"{}", `{"title":""}`, `{"title":null}`, `{"keys":[10]}`, ""} {
		w, _ := e.pedir("POST", "/api/playlists", cuerpo, e.id)
		comprobarError(t, w.Code, w.Body.Bytes(), 400, "Falta el título")
	}
	for _, cuerpo := range []string{"null", "[]", `{"title":5}`, `{"keys":"10"}`} {
		w, _ := e.pedir("POST", "/api/playlists", cuerpo, e.id)
		comprobarError(t, w.Code, w.Body.Bytes(), 400, "JSON inválido")
	}
	w, _ := e.pedir("POST", "/api/playlists", strings.Repeat("a", 5*1024*1024+1), e.id)
	comprobarError(t, w.Code, w.Body.Bytes(), 413, "Cuerpo demasiado grande")
	if regs := e.plexFalso.registros(); len(regs) != 0 {
		t.Errorf("Plex recibió %+v", regs)
	}

	uris := []struct {
		cuerpo string
		sufijo string
	}{
		{`{"title":"N"}`, "/library/metadata/"},
		{`{"title":"N","keys":[]}`, "/library/metadata/"},
		{`{"title":"N","keys":[10,null,20]}`, "/library/metadata/10,,20"},
	}
	for _, caso := range uris {
		e := montar(t, responderJSON(`{}`))
		w, _ := e.pedir("POST", "/api/playlists", caso.cuerpo, e.id)
		if w.Code != 200 {
			t.Fatalf("estado = %d; se esperaba 200", w.Code)
		}
		regs := e.plexFalso.registros()
		q, _ := url.ParseQuery(regs[0].consulta)
		if !strings.HasSuffix(q.Get("uri"), caso.sufijo) {
			t.Errorf("uri = %q; se esperaba acabar en %q", q.Get("uri"), caso.sufijo)
		}
	}

	for _, cuerpo := range []string{`{}`, `{"MediaContainer":{}}`, `{"MediaContainer":{"Metadata":[]}}`} {
		e := montar(t, responderJSON(cuerpo))
		w, _ := e.pedir("POST", "/api/playlists", `{"title":"N"}`, e.id)
		if w.Code != 200 {
			t.Fatalf("estado = %d; se esperaba 200", w.Code)
		}
		comprobarJSON(t, w.Body.Bytes(), `{"playlist":null}`)
	}
}

// --- Criterio 17 -----------------------------------------------------------

func TestCambiar(t *testing.T) {
	e := montar(t, responderEstado(200, ""))
	w, _ := e.pedir("PUT", "/api/playlists/5", `{"title":"A","summary":"B"}`, e.id)
	if w.Code != 200 {
		t.Fatalf("estado = %d; se esperaba 200", w.Code)
	}
	comprobarJSON(t, w.Body.Bytes(), `{"ok":true}`)
	regs := e.plexFalso.registros()
	if len(regs) != 1 {
		t.Fatalf("Plex recibió %d peticiones", len(regs))
	}
	comprobarPeticion(t, regs[0], "PUT", "/playlists/5", regs[0].consulta, "SERVIDOR-SECRETO")
	q, _ := url.ParseQuery(regs[0].consulta)
	if q.Get("title") != "A" || q.Get("summary") != "B" {
		t.Errorf("query = %v", q)
	}

	e = montar(t, responderEstado(200, ""))
	e.pedir("PUT", "/api/playlists/5", `{"summary":""}`, e.id)
	if got := e.plexFalso.registros()[0].consulta; got != "summary=" {
		t.Errorf("query = %q; se esperaba summary=", got)
	}

	e = montar(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("Plex recibió %s %s sin nada que cambiar", r.Method, r.URL.Path)
	})
	for _, cuerpo := range []string{"{}", `{"title":null}`, ""} {
		w, _ := e.pedir("PUT", "/api/playlists/5", cuerpo, e.id)
		comprobarError(t, w.Code, w.Body.Bytes(), 400, "Nada que cambiar")
	}

	for _, estado := range []int{403, 304} {
		e := montar(t, responderEstado(estado, ""))
		w, _ := e.pedir("PUT", "/api/playlists/5", `{"title":"A"}`, e.id)
		esperado := estado
		if estado == 304 {
			esperado = 500
		}
		comprobarError(t, w.Code, w.Body.Bytes(), esperado, "Plex rechazó el cambio")
	}

	cerrada := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	uri := cerrada.URL
	cerrada.Close()
	e = montar(t, responderEstado(200, ""))
	e.fijarBase(uri)
	w, _ = e.pedir("PUT", "/api/playlists/5", `{"title":"A"}`, e.id)
	comprobarError(t, w.Code, w.Body.Bytes(), 502, "No se pudo conectar con Plex")
}

// --- Criterio 18 -----------------------------------------------------------

func TestBorrar(t *testing.T) {
	e := montar(t, responderEstado(204, ""))
	w, _ := e.pedir("DELETE", "/api/playlists/5", `{"title":"x"}`, e.id)
	if w.Code != 200 {
		t.Fatalf("estado = %d; se esperaba 200", w.Code)
	}
	comprobarJSON(t, w.Body.Bytes(), `{"ok":true}`)
	regs := e.plexFalso.registros()
	if len(regs) != 1 {
		t.Fatalf("Plex recibió %d peticiones", len(regs))
	}
	comprobarPeticion(t, regs[0], "DELETE", "/playlists/5", "", "SERVIDOR-SECRETO")

	e = montar(t, responderEstado(500, ""))
	w, _ = e.pedir("DELETE", "/api/playlists/5", "", e.id)
	comprobarError(t, w.Code, w.Body.Bytes(), 500, "No se pudo borrar")
}

// --- Criterio 19 -----------------------------------------------------------

func TestAnadir(t *testing.T) {
	e := montar(t, responderJSON(`{"MediaContainer":{"leafCountAdded":2,"leafCount":"7"}}`))
	w, _ := e.pedir("PUT", "/api/playlists/5/items", `{"keys":[10,20]}`, e.id)
	if w.Code != 200 {
		t.Fatalf("estado = %d; se esperaba 200", w.Code)
	}
	comprobarJSON(t, w.Body.Bytes(), `{"ok":true,"added":2,"leafCount":7}`)
	regs := e.plexFalso.registros()
	if len(regs) != 1 {
		t.Fatalf("Plex recibió %d peticiones", len(regs))
	}
	comprobarPeticion(t, regs[0], "PUT", "/playlists/5/items", regs[0].consulta, "SERVIDOR-SECRETO")
	q, _ := url.ParseQuery(regs[0].consulta)
	if q.Get("uri") != "server://maquina-1/com.plexapp.plugins.library/library/metadata/10,20" {
		t.Errorf("uri = %q", q.Get("uri"))
	}

	e = montar(t, responderJSON(`{"MediaContainer":{}}`))
	w, _ = e.pedir("PUT", "/api/playlists/5/items", `{"keys":[10]}`, e.id)
	comprobarJSON(t, w.Body.Bytes(), `{"ok":true,"added":0,"leafCount":0}`)

	e = montar(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("Plex recibió %s %s sin pistas", r.Method, r.URL.Path)
	})
	for _, cuerpo := range []string{"{}", `{"keys":[]}`, `{"keys":null}`, ""} {
		w, _ := e.pedir("PUT", "/api/playlists/5/items", cuerpo, e.id)
		comprobarError(t, w.Code, w.Body.Bytes(), 400, "Faltan pistas")
	}

	e = montar(t, responderEstado(500, ""))
	w, _ = e.pedir("PUT", "/api/playlists/5/items", `{"keys":[10]}`, e.id)
	comprobarError(t, w.Code, w.Body.Bytes(), 500, "Plex 500 en /playlists/5/items")
}

// --- Criterio 20 -----------------------------------------------------------

func TestQuitarYMover(t *testing.T) {
	e := montar(t, responderEstado(404, ""))
	w, _ := e.pedir("DELETE", "/api/playlists/5/items/880", "", e.id)
	comprobarError(t, w.Code, w.Body.Bytes(), 404, "No se pudo quitar la pista")
	regs := e.plexFalso.registros()
	if len(regs) != 1 {
		t.Fatalf("Plex recibió %d peticiones", len(regs))
	}
	comprobarPeticion(t, regs[0], "DELETE", "/playlists/5/items/880", "", "SERVIDOR-SECRETO")

	e = montar(t, responderEstado(200, ""))
	w, _ = e.pedir("PUT", "/api/playlists/5/items/880/move", `{"after":881}`, e.id)
	if w.Code != 200 {
		t.Fatalf("estado = %d; se esperaba 200", w.Code)
	}
	regs = e.plexFalso.registros()
	if len(regs) != 1 {
		t.Fatalf("Plex recibió %d peticiones", len(regs))
	}
	comprobarPeticion(t, regs[0], "PUT", "/playlists/5/items/880/move", "after=881", "SERVIDOR-SECRETO")

	for _, cuerpo := range []string{`{"after":0}`, `{"after":null}`, `{}`, ""} {
		e := montar(t, responderEstado(200, ""))
		w, _ := e.pedir("PUT", "/api/playlists/5/items/880/move", cuerpo, e.id)
		if w.Code != 200 {
			t.Fatalf("estado = %d; se esperaba 200", w.Code)
		}
		if got := e.plexFalso.registros()[0].consulta; got != "" {
			t.Errorf("query = %q; se esperaba sin query", got)
		}
	}

	e = montar(t, responderEstado(400, ""))
	w, _ = e.pedir("PUT", "/api/playlists/5/items/880/move", `{"after":1}`, e.id)
	comprobarError(t, w.Code, w.Body.Bytes(), 400, "No se pudo mover la pista")

	e = montar(t, responderEstado(200, ""))
	w, _ = e.pedir("PUT", "/api/playlists/a%20b/items/c%2Bd/move", `{"after":1}`, e.id)
	if w.Code != 200 {
		t.Fatalf("estado = %d; se esperaba 200", w.Code)
	}
	if got := e.plexFalso.registros()[0].camino; got != "/playlists/a%20b/items/c%2Bd/move" {
		t.Errorf("camino = %q; se esperaba /playlists/a%%20b/items/c%%2Bd/move", got)
	}
}

// --- Criterio 21 -----------------------------------------------------------

func TestCaratula(t *testing.T) {
	e := montar(t, responderEstado(200, ""))
	w, _ := e.pedir("POST", "/api/playlists/5/poster?url=https://x/y%20z.jpg", "algo", e.id)
	if w.Code != 200 {
		t.Fatalf("estado = %d; se esperaba 200", w.Code)
	}
	comprobarJSON(t, w.Body.Bytes(), `{"ok":true}`)
	regs := e.plexFalso.registros()
	if len(regs) != 1 {
		t.Fatalf("Plex recibió %d peticiones", len(regs))
	}
	comprobarPeticion(t, regs[0], "POST", "/library/metadata/5/posters", "url=https%3A%2F%2Fx%2Fy%20z.jpg", "SERVIDOR-SECRETO")
	if len(regs[0].cuerpo) != 0 {
		t.Errorf("Plex recibió %q en el cuerpo; se esperaba vacío", regs[0].cuerpo)
	}

	conTipo := func(r *http.Request) { r.Header.Set("Content-Type", "image/png") }
	e = montar(t, responderEstado(200, ""))
	w, _ = e.pedir("POST", "/api/playlists/5/poster", "\x89PNG", e.id, conTipo)
	regs = e.plexFalso.registros()
	if w.Code != 200 {
		t.Fatalf("estado = %d; se esperaba 200", w.Code)
	}
	if !bytes.Equal(regs[0].cuerpo, []byte("\x89PNG")) || regs[0].contentType != "image/png" {
		t.Errorf("Plex recibió %q con Content-Type %q", regs[0].cuerpo, regs[0].contentType)
	}

	e = montar(t, responderEstado(200, ""))
	w, _ = e.pedir("POST", "/api/playlists/5/poster", "PNG", e.id)
	regs = e.plexFalso.registros()
	if regs[0].contentType != "image/jpeg" {
		t.Errorf("Content-Type = %q; se esperaba image/jpeg", regs[0].contentType)
	}

	e = montar(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("Plex recibió %s %s sin imagen", r.Method, r.URL.Path)
	})
	w, _ = e.pedir("POST", "/api/playlists/5/poster", "", e.id)
	comprobarError(t, w.Code, w.Body.Bytes(), 400, "Falta la imagen")
	w, _ = e.pedir("POST", "/api/playlists/5/poster", strings.Repeat("a", 15*1024*1024+1), e.id)
	comprobarError(t, w.Code, w.Body.Bytes(), 413, "Cuerpo demasiado grande")

	e = montar(t, responderEstado(415, ""))
	w, _ = e.pedir("POST", "/api/playlists/5/poster", "PNG", e.id)
	comprobarError(t, w.Code, w.Body.Bytes(), 415, "Plex rechazó la carátula")
}

// Un byte UTF-8 inválido crudo en la query (sin «+» ni «%») no debe llegar tal
// cual a Plex: `descodificarFormulario` lo sustituye por U+FFFD, como en Node.
func TestCaratulaByteInvalido(t *testing.T) {
	e := montar(t, responderEstado(200, ""))
	w, _ := e.pedir("POST", "/api/playlists/5/poster?url=/x\xff", "", e.id)
	if w.Code != 200 {
		t.Fatalf("estado = %d; se esperaba 200", w.Code)
	}
	regs := e.plexFalso.registros()
	if len(regs) != 1 {
		t.Fatalf("Plex recibió %d peticiones; se esperaba 1", len(regs))
	}
	comprobarPeticion(t, regs[0], "POST", "/library/metadata/5/posters", "url=%2Fx%EF%BF%BD", "SERVIDOR-SECRETO")
}

// TestElementosTraduceFichero: los elementos de la playlist salen con la ruta
// de este equipo (listas.go:193).
func TestElementosTraduceFichero(t *testing.T) {
	e := montar(t, responderJSON(`{"MediaContainer":{"Metadata":[{"ratingKey":"10","title":"Pista","Media":[{"Part":[{"file":"/plex/m/a/01.flac"}]}]}]}}`))
	local := t.TempDir()
	e.rutas.Traductor = carpetas.Fuente(func() carpetas.Traductor {
		return carpetas.Nuevo([]carpetas.Par{{Plex: "/plex/m", Local: local}})
	})

	w, _ := e.pedir("GET", "/api/playlists/5/items", "", e.id)
	if w.Code != 200 {
		t.Fatalf("estado = %d; se esperaba 200", w.Code)
	}
	var got respuestaElementos
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("cuerpo no es JSON: %v", err)
	}
	if len(got.Items) != 1 {
		t.Fatalf("items = %d; se esperaba 1", len(got.Items))
	}
	if f := got.Items[0].Pista.Fichero; f != filepath.Join(local, "a", "01.flac") {
		t.Errorf("f = %q; se esperaba la ruta local", f)
	}
}

// TestZipTraduceFichero: el zip arma sus pistas con la ruta local (listas.go:507)
// y conserva la clave de la parte para pedir el audio a Plex.
func TestZipTraduceFichero(t *testing.T) {
	e := montar(t, responderJSON(`{}`))
	local := t.TempDir()
	e.rutas.Traductor = carpetas.Fuente(func() carpetas.Traductor {
		return carpetas.Nuevo([]carpetas.Par{{Plex: "/plex/m", Local: local}})
	})

	md := []modelo.Metadatos{{
		Title: "Pista",
		Media: []modelo.Medio{{Part: []modelo.Parte{{
			Key:  "/library/parts/1/2/a.flac",
			File: "/plex/m/a/01.flac",
		}}}},
	}}
	pistas := e.rutas.pistasDe(md, 2026)
	if len(pistas) != 1 {
		t.Fatalf("pistas = %d; se esperaba 1", len(pistas))
	}
	if f := pistas[0].Fichero; f != filepath.Join(local, "a", "01.flac") {
		t.Errorf("fichero = %q; se esperaba la ruta local", f)
	}
	if p := pistas[0].Parte; p != "/library/parts/1/2/a.flac" {
		t.Errorf("parte = %q; se esperaba la clave original de Plex", p)
	}
}

// --- Criterio 22 y 23: en valores_test.go ----------------------------------
