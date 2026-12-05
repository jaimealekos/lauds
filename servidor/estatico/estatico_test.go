package estatico

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"lauds/servidor/carcasa"
	"lauds/servidor/web"
)

// Marcas de tiempo fijas de la carpeta pública falsa.
var (
	T0 = time.Unix(1_700_000_000, 0)
	T1 = time.Unix(1_700_000_100, 0)
	T2 = time.Unix(1_700_000_200, 0)
)

// ficherosFalsos es la carpeta pública que montan las pruebas en t.TempDir().
var ficherosFalsos = map[string]string{
	"index.html":           `<!doctype html><html><head><title>lauds</title></head><body class="app"><p>hola</p></body></html>`,
	"js/main.js":           `console.log("hola");`,
	"js/VIEJO.JS":          `var viejo = 1;`,
	"css/app.css":          `body { margin: 0; }`,
	"manifest.webmanifest": `{"name":"lauds"}`,
	"datos.json":           `{"a":1}`,
	"datos.tar.json":       `{"b":2}`,
	"img/logo.svg":         `<svg xmlns="http://www.w3.org/2000/svg"></svg>`,
	"img/icono.png":        "\x89PNG\r\n\x1a\n",
	"favicon.ico":          "\x00\x00\x01\x00",
	"fuentes/letra.woff2":  "wOF2",
	"notas.txt":            "notas",
	".htaccess":            "deny",
	"sin-extension":        "x",
}

// indiceMarcado es index.html con data-app="windows" en <body>.
const indiceMarcado = `<!doctype html><html><head><title>lauds</title></head><body data-app="windows" class="app"><p>hola</p></body></html>`

// etagIndice es el ETag esperado de index.html, con la fecha T0 y 97 bytes.
const etagIndice = `"cwyvpelgpse8-2p"`

// escribir crea la carpeta necesaria, escribe el fichero y le pone la fecha.
func escribir(t *testing.T, ruta, contenido string, fecha time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(ruta), 0o755); err != nil {
		t.Fatalf("no se pudo crear la carpeta de %q: %v", ruta, err)
	}
	if err := os.WriteFile(ruta, []byte(contenido), 0o644); err != nil {
		t.Fatalf("no se pudo escribir %q: %v", ruta, err)
	}
	if err := os.Chtimes(ruta, fecha, fecha); err != nil {
		t.Fatalf("no se pudo fijar la fecha de %q: %v", ruta, err)
	}
}

// montarCarpeta crea la carpeta pública falsa con sus ficheros y un
// secreto.txt junto a ella, fuera de la carpeta.
func montarCarpeta(t *testing.T) string {
	t.Helper()
	raiz := t.TempDir()
	public := filepath.Join(raiz, "public")
	for ruta, contenido := range ficherosFalsos {
		escribir(t, filepath.Join(public, filepath.FromSlash(ruta)), contenido, T0)
	}
	escribir(t, filepath.Join(raiz, "secreto.txt"), "SECRETO", T0)
	return public
}

// cambiarDirectorio cambia el directorio de trabajo y lo restaura al acabar.
// No se usa t.Chdir: guarda el directorio original con un descriptor y lo
// restaura con Fchdir, que en Windows falla al volver a una ruta de red (aquí
// el proceso corre con el directorio de trabajo en una unidad de red);
// os.Chdir, que guarda la ruta, sí vuelve.
func cambiarDirectorio(t *testing.T, dir string) {
	t.Helper()
	anterior, err := os.Getwd()
	if err != nil {
		t.Fatalf("no se pudo leer el directorio de trabajo: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("no se pudo cambiar a %q: %v", dir, err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(anterior); err != nil {
			t.Errorf("no se pudo volver a %q: %v", anterior, err)
		}
	})
}

// manejadorPrueba envuelve Servir como lo hace main, con web.Proteger.
func manejadorPrueba(e *Estaticos) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		web.Proteger(w, r, func(w http.ResponseWriter, r *http.Request) error {
			return e.Servir(w, r, Camino(r))
		})
	})
}

// ejecutar llama a Servir con el camino de Camino sobre un recorder.
func ejecutar(e *Estaticos, req *http.Request) (*httptest.ResponseRecorder, error) {
	rec := httptest.NewRecorder()
	err := e.Servir(rec, req, Camino(req))
	return rec, err
}

// pedir hace una petición al servidor de prueba y devuelve la respuesta y su
// cuerpo ya descomprimido.
func pedir(t *testing.T, cliente *http.Client, metodo, destino string, cabeceras map[string]string) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest(metodo, destino, nil)
	if err != nil {
		t.Fatalf("no se pudo construir la petición %s %s: %v", metodo, destino, err)
	}
	for nombre, valor := range cabeceras {
		req.Header.Set(nombre, valor)
	}
	resp, err := cliente.Do(req)
	if err != nil {
		t.Fatalf("falló la petición %s %s: %v", metodo, destino, err)
	}
	defer resp.Body.Close()
	var lector io.Reader = resp.Body
	if metodo != http.MethodHead && resp.Header.Get("Content-Encoding") == "gzip" {
		gz, err := gzip.NewReader(resp.Body)
		if err != nil {
			t.Fatalf("el cuerpo debería ser gzip: %v", err)
		}
		defer gz.Close()
		lector = gz
	}
	datos, err := io.ReadAll(lector)
	if err != nil {
		t.Fatalf("no se pudo leer el cuerpo: %v", err)
	}
	return resp, datos
}

// TestParidadServidor cubre el criterio 3 con un servidor real y un cliente que
// no añade Accept-Encoding ni descomprime.
func TestParidadServidor(t *testing.T) {
	public := montarCarpeta(t)
	e := Nuevo(public)
	servidor := httptest.NewServer(manejadorPrueba(e))
	defer servidor.Close()
	cliente := &http.Client{Transport: &http.Transport{DisableCompression: true}}
	gzipH := map[string]string{"Accept-Encoding": "gzip"}

	resp, cuerpo := pedir(t, cliente, "GET", servidor.URL+"/", gzipH)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET / con gzip = %d, se esperaba 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Errorf("GET / Content-Type = %q", ct)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("GET / Cache-Control = %q", cc)
	}
	if ce := resp.Header.Get("Content-Encoding"); ce != "gzip" {
		t.Errorf("GET / Content-Encoding = %q", ce)
	}
	if etag := resp.Header.Get("ETag"); etag == "" {
		t.Error("GET / sin ETag")
	}
	if string(cuerpo) != ficherosFalsos["index.html"] {
		t.Errorf("GET / con gzip = %q", cuerpo)
	}
	etagSinMarca := resp.Header.Get("ETag")
	largoComprimido := resp.ContentLength

	respMarca, cuerpoMarca := pedir(t, cliente, "GET", servidor.URL+"/?app=windows", gzipH)
	if respMarca.StatusCode != http.StatusOK {
		t.Fatalf("GET /?app=windows con gzip = %d", respMarca.StatusCode)
	}
	if ct := respMarca.Header.Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Errorf("GET /?app=windows Content-Type = %q", ct)
	}
	if cc := respMarca.Header.Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("GET /?app=windows Cache-Control = %q", cc)
	}
	if ce := respMarca.Header.Get("Content-Encoding"); ce != "gzip" {
		t.Errorf("GET /?app=windows Content-Encoding = %q", ce)
	}
	if string(cuerpoMarca) != indiceMarcado {
		t.Errorf("GET /?app=windows = %q", cuerpoMarca)
	}
	if etag := respMarca.Header.Get("ETag"); etag == etagSinMarca || etag == "" {
		t.Errorf("ETag marcado = %q, distinto de %q", etag, etagSinMarca)
	}

	respIndex, cuerpoIndex := pedir(t, cliente, "GET", servidor.URL+"/index.html", gzipH)
	if respIndex.StatusCode != http.StatusOK || string(cuerpoIndex) != ficherosFalsos["index.html"] {
		t.Errorf("GET /index.html = %d %q", respIndex.StatusCode, cuerpoIndex)
	}
	if etag := respIndex.Header.Get("ETag"); etag != etagSinMarca {
		t.Errorf("GET /index.html ETag = %q, se esperaba %q", etag, etagSinMarca)
	}

	tipos := []struct {
		ruta string
		tipo string
	}{
		{"/js/main.js", "text/javascript; charset=utf-8"},
		{"/css/app.css", "text/css; charset=utf-8"},
		{"/manifest.webmanifest", "application/manifest+json"},
	}
	for _, caso := range tipos {
		resp, cuerpo := pedir(t, cliente, "GET", servidor.URL+caso.ruta, gzipH)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("GET %s = %d", caso.ruta, resp.StatusCode)
			continue
		}
		if cc := resp.Header.Get("Cache-Control"); cc != "no-cache" {
			t.Errorf("GET %s Cache-Control = %q", caso.ruta, cc)
		}
		if ce := resp.Header.Get("Content-Encoding"); ce != "gzip" {
			t.Errorf("GET %s Content-Encoding = %q", caso.ruta, ce)
		}
		if ct := resp.Header.Get("Content-Type"); ct != caso.tipo {
			t.Errorf("GET %s Content-Type = %q, se esperaba %q", caso.ruta, ct, caso.tipo)
		}
		if string(cuerpo) != ficherosFalsos[strings.TrimPrefix(caso.ruta, "/")] {
			t.Errorf("GET %s = %q", caso.ruta, cuerpo)
		}
	}

	respNo, cuerpoNo := pedir(t, cliente, "GET", servidor.URL+"/no-existe.txt", gzipH)
	if respNo.StatusCode != http.StatusNotFound || string(cuerpoNo) != textoNoExiste {
		t.Errorf("GET /no-existe.txt = %d %q", respNo.StatusCode, cuerpoNo)
	}
	if cc := respNo.Header.Get("Cache-Control"); cc != "no-store" {
		t.Errorf("404 Cache-Control = %q", cc)
	}
	for _, cabecera := range []string{"Content-Type", "Content-Encoding", "ETag"} {
		if valor := respNo.Header.Get(cabecera); valor != "" {
			t.Errorf("404 con %s = %q", cabecera, valor)
		}
	}

	respCrudo, cuerpoCrudo := pedir(t, cliente, "GET", servidor.URL+"/", nil)
	if respCrudo.StatusCode != http.StatusOK || string(cuerpoCrudo) != ficherosFalsos["index.html"] {
		t.Errorf("GET / sin gzip = %d %q", respCrudo.StatusCode, cuerpoCrudo)
	}
	if ce := respCrudo.Header.Get("Content-Encoding"); ce != "" {
		t.Errorf("GET / sin gzip Content-Encoding = %q", ce)
	}
	if respCrudo.ContentLength != int64(len(ficherosFalsos["index.html"])) {
		t.Errorf("GET / sin gzip ContentLength = %d", respCrudo.ContentLength)
	}

	respHead, cuerpoHead := pedir(t, cliente, "HEAD", servidor.URL+"/", gzipH)
	if respHead.StatusCode != http.StatusOK {
		t.Fatalf("HEAD / con gzip = %d", respHead.StatusCode)
	}
	for _, cabecera := range []string{"Content-Type", "Cache-Control", "Content-Encoding", "ETag"} {
		if a, b := respHead.Header.Get(cabecera), resp.Header.Get(cabecera); a != b {
			t.Errorf("HEAD / %s = %q, GET / da %q", cabecera, a, b)
		}
	}
	if respHead.ContentLength != largoComprimido {
		t.Errorf("HEAD / ContentLength = %d, se esperaba %d", respHead.ContentLength, largoComprimido)
	}
	if len(cuerpoHead) != 0 {
		t.Errorf("HEAD / trajo cuerpo %q", cuerpoHead)
	}

	resp304, cuerpo304 := pedir(t, cliente, "GET", servidor.URL+"/", map[string]string{
		"Accept-Encoding": "gzip",
		"If-None-Match":   etagSinMarca,
	})
	if resp304.StatusCode != http.StatusNotModified {
		t.Fatalf("GET / con If-None-Match = %d, se esperaba 304", resp304.StatusCode)
	}
	if etag := resp304.Header.Get("ETag"); etag != etagSinMarca {
		t.Errorf("304 ETag = %q", etag)
	}
	if cc := resp304.Header.Get("Cache-Control"); cc != "" {
		t.Errorf("304 Cache-Control = %q", cc)
	}
	if ct := resp304.Header.Get("Content-Type"); ct != "" {
		t.Errorf("304 Content-Type = %q", ct)
	}
	if len(cuerpo304) != 0 {
		t.Errorf("304 trajo cuerpo %q", cuerpo304)
	}
}

// TestCabecerasExactas cubre el criterio 4: las claves exactas de un 200.
func TestCabecerasExactas(t *testing.T) {
	public := montarCarpeta(t)

	e := Nuevo(public)
	rec, err := ejecutar(e, httptest.NewRequest("GET", "/js/main.js", nil))
	if err != nil {
		t.Fatalf("Servir devolvió error: %v", err)
	}
	if rec.Code != http.StatusOK || rec.Body.String() != ficherosFalsos["js/main.js"] {
		t.Fatalf("GET /js/main.js = %d %q", rec.Code, rec.Body.String())
	}
	claves := clavesDe(rec.Header())
	esperadas := []string{"Cache-Control", "Content-Length", "Content-Type", "Etag"}
	if fmt.Sprint(claves) != fmt.Sprint(esperadas) {
		t.Errorf("claves = %v, se esperaban %v", claves, esperadas)
	}
	if cl := rec.Header().Get("Content-Length"); cl != strconv.Itoa(len(ficherosFalsos["js/main.js"])) {
		t.Errorf("Content-Length = %q", cl)
	}

	reqGzip := httptest.NewRequest("GET", "/js/main.js", nil)
	reqGzip.Header.Set("Accept-Encoding", "gzip")
	recGzip, err := ejecutar(e, reqGzip)
	if err != nil {
		t.Fatalf("Servir con gzip devolvió error: %v", err)
	}
	if recGzip.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("sin Content-Encoding gzip")
	}
	if cl := recGzip.Header().Get("Content-Length"); cl != strconv.Itoa(recGzip.Body.Len()) {
		t.Errorf("Content-Length = %q, cuerpo = %d", cl, recGzip.Body.Len())
	}
	cuerpo, err := descomprimir(recGzip)
	if err != nil {
		t.Fatalf("no se pudo descomprimir el cuerpo: %v", err)
	}
	if string(cuerpo) != ficherosFalsos["js/main.js"] {
		t.Errorf("el cuerpo con gzip no descomprime al fichero")
	}
}

// clavesDe devuelve las claves de un mapa de cabeceras ordenadas.
func clavesDe(h http.Header) []string {
	claves := make([]string, 0, len(h))
	for clave := range h {
		claves = append(claves, clave)
	}
	slices.Sort(claves)
	return claves
}

// TestTiposMIME cubre el criterio 5.
func TestTiposMIME(t *testing.T) {
	public := montarCarpeta(t)
	e := Nuevo(public)
	casos := []struct {
		ruta string
		tipo string
	}{
		{"/index.html", "text/html; charset=utf-8"},
		{"/css/app.css", "text/css; charset=utf-8"},
		{"/js/main.js", "text/javascript; charset=utf-8"},
		{"/js/VIEJO.JS", "text/javascript; charset=utf-8"},
		{"/datos.json", "application/json; charset=utf-8"},
		{"/datos.tar.json", "application/json; charset=utf-8"},
		{"/img/logo.svg", "image/svg+xml"},
		{"/img/icono.png", "image/png"},
		{"/favicon.ico", "image/x-icon"},
		{"/manifest.webmanifest", "application/manifest+json"},
		{"/fuentes/letra.woff2", "font/woff2"},
		{"/notas.txt", "application/octet-stream"},
		{"/.htaccess", "application/octet-stream"},
		{"/sin-extension", "application/octet-stream"},
	}
	for _, caso := range casos {
		rec, err := ejecutar(e, httptest.NewRequest("GET", caso.ruta, nil))
		if err != nil {
			t.Errorf("GET %s devolvió error: %v", caso.ruta, err)
			continue
		}
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s = %d", caso.ruta, rec.Code)
			continue
		}
		if ct := rec.Header().Get("Content-Type"); ct != caso.tipo {
			t.Errorf("GET %s Content-Type = %q, se esperaba %q", caso.ruta, ct, caso.tipo)
		}
	}
}

// TestNegociacionGzip cubre el criterio 6.
func TestNegociacionGzip(t *testing.T) {
	public := montarCarpeta(t)
	e := Nuevo(public)
	comprimen := []string{"gzip", "gzip, deflate, br", "br;q=1.0, gzip;q=0", "x-gzip"}
	noComprimen := []string{"", "GZIP", "identity", "deflate, br", "gzipx", "_gzip"}

	for _, valor := range comprimen {
		req := httptest.NewRequest("GET", "/css/app.css", nil)
		if valor != "" {
			req.Header.Set("Accept-Encoding", valor)
		}
		rec, err := ejecutar(e, req)
		if err != nil {
			t.Errorf("Accept-Encoding %q devolvió error: %v", valor, err)
			continue
		}
		if rec.Header().Get("Content-Encoding") != "gzip" {
			t.Errorf("Accept-Encoding %q no comprimió", valor)
		}
		cuerpo, err := descomprimir(rec)
		if err != nil {
			t.Errorf("Accept-Encoding %q no descomprime: %v", valor, err)
			continue
		}
		if string(cuerpo) != ficherosFalsos["css/app.css"] {
			t.Errorf("Accept-Encoding %q no descomprime al fichero", valor)
		}
	}

	for _, valor := range noComprimen {
		req := httptest.NewRequest("GET", "/css/app.css", nil)
		if valor != "" {
			req.Header.Set("Accept-Encoding", valor)
		}
		rec, err := ejecutar(e, req)
		if err != nil {
			t.Errorf("Accept-Encoding %q devolvió error: %v", valor, err)
			continue
		}
		if ce := rec.Header().Get("Content-Encoding"); ce != "" {
			t.Errorf("Accept-Encoding %q comprimió (Content-Encoding %q)", valor, ce)
		}
		if rec.Body.String() != ficherosFalsos["css/app.css"] {
			t.Errorf("Accept-Encoding %q cuerpo = %q", valor, rec.Body.String())
		}
	}

	reqDoble := httptest.NewRequest("GET", "/css/app.css", nil)
	reqDoble.Header.Add("Accept-Encoding", "br")
	reqDoble.Header.Add("Accept-Encoding", "gzip")
	rec, err := ejecutar(e, reqDoble)
	if err != nil {
		t.Fatalf("dos cabeceras devolvieron error: %v", err)
	}
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Errorf("con dos cabeceras no comprimió")
	}
}

// TestETag cubre el criterio 7.
func TestETag(t *testing.T) {
	public := montarCarpeta(t)
	e := Nuevo(public)

	rec, err := ejecutar(e, httptest.NewRequest("GET", "/index.html", nil))
	if err != nil {
		t.Fatalf("Servir devolvió error: %v", err)
	}
	if etag := rec.Header().Get("ETag"); etag != etagIndice {
		t.Fatalf("ETag = %q, se esperaba %q", etag, etagIndice)
	}
	calculado := "\"" + strconv.FormatInt(T0.UnixNano(), 36) + "-" + strconv.FormatInt(97, 36) + "\""
	if etagIndice != calculado {
		t.Fatalf("la constante etagIndice ya no vale %q", calculado)
	}

	for _, metodo := range []string{"GET", "HEAD"} {
		req := httptest.NewRequest(metodo, "/index.html", nil)
		req.Header.Set("If-None-Match", etagIndice)
		rec, err := ejecutar(e, req)
		if err != nil {
			t.Fatalf("%s con If-None-Match devolvió error: %v", metodo, err)
		}
		if rec.Code != http.StatusNotModified {
			t.Errorf("%s = %d, se esperaba 304", metodo, rec.Code)
		}
		if claves := clavesDe(rec.Header()); fmt.Sprint(claves) != "[Etag]" {
			t.Errorf("%s claves = %v, se esperaba [Etag]", metodo, claves)
		}
		if rec.Header().Get("ETag") != etagIndice {
			t.Errorf("%s ETag = %q", metodo, rec.Header().Get("ETag"))
		}
		if rec.Body.Len() != 0 {
			t.Errorf("%s trajo cuerpo", metodo)
		}
	}

	sinComillas := strings.Trim(etagIndice, "\"")
	ifNoneMatch := []string{
		"W/" + etagIndice,
		`"otro", ` + etagIndice,
		"*",
		sinComillas,
		"",
	}
	for _, valor := range ifNoneMatch {
		req := httptest.NewRequest("GET", "/index.html", nil)
		req.Header.Set("If-None-Match", valor)
		rec, err := ejecutar(e, req)
		if err != nil {
			t.Errorf("If-None-Match %q devolvió error: %v", valor, err)
			continue
		}
		if rec.Code != http.StatusOK || rec.Body.String() != ficherosFalsos["index.html"] {
			t.Errorf("If-None-Match %q = %d", valor, rec.Code)
		}
	}

	reqDoble := httptest.NewRequest("GET", "/index.html", nil)
	reqDoble.Header.Add("If-None-Match", etagIndice)
	reqDoble.Header.Add("If-None-Match", `"otro"`)
	rec, err = ejecutar(e, reqDoble)
	if err != nil {
		t.Fatalf("dos If-None-Match devolvieron error: %v", err)
	}
	if rec.Code != http.StatusOK {
		t.Errorf("dos If-None-Match = %d, se esperaba 200", rec.Code)
	}
}

// TestHeadYMetodo cubre el criterio 8.
func TestHeadYMetodo(t *testing.T) {
	public := montarCarpeta(t)
	e := Nuevo(public)

	for _, conGzip := range []bool{false, true} {
		reqGet := httptest.NewRequest("GET", "/js/main.js", nil)
		reqHead := httptest.NewRequest("HEAD", "/js/main.js", nil)
		if conGzip {
			reqGet.Header.Set("Accept-Encoding", "gzip")
			reqHead.Header.Set("Accept-Encoding", "gzip")
		}
		recGet, err := ejecutar(e, reqGet)
		if err != nil {
			t.Fatalf("GET devolvió error: %v", err)
		}
		recHead, err := ejecutar(e, reqHead)
		if err != nil {
			t.Fatalf("HEAD devolvió error: %v", err)
		}
		if recHead.Code != recGet.Code {
			t.Errorf("HEAD = %d, GET = %d", recHead.Code, recGet.Code)
		}
		for _, cabecera := range []string{"Content-Type", "Cache-Control", "ETag", "Content-Length"} {
			if a, b := recHead.Header().Get(cabecera), recGet.Header().Get(cabecera); a != b {
				t.Errorf("HEAD %s = %q, GET da %q", cabecera, a, b)
			}
		}
		if conGzip && recGet.Header().Get("Content-Encoding") != "gzip" {
			t.Errorf("GET con gzip no comprimió")
		}
		if recHead.Body.Len() != 0 {
			t.Errorf("HEAD trajo cuerpo")
		}
	}

	rec, err := ejecutar(e, httptest.NewRequest("POST", "/js/main.js", nil))
	if err != nil {
		t.Fatalf("POST devolvió error: %v", err)
	}
	if rec.Code != http.StatusOK || rec.Body.String() != ficherosFalsos["js/main.js"] {
		t.Errorf("POST = %d %q", rec.Code, rec.Body.String())
	}
}

// etagIndiceMarcado es el ETag de la variante marcada de index.html.
const etagIndiceMarcado = `"cwyvpelgpse8-2p-appwindows"`

// TestMarcaCarcasa cubre el criterio 9.
func TestMarcaCarcasa(t *testing.T) {
	public := montarCarpeta(t)
	e := Nuevo(public)

	conMarca := []string{"/?app=windows", "/index.html?app=windows", "/?app=windows#f", "/?x=1&app=windows&app=web"}
	for _, destino := range conMarca {
		rec, err := ejecutar(e, httptest.NewRequest("GET", destino, nil))
		if err != nil {
			t.Errorf("GET %s devolvió error: %v", destino, err)
			continue
		}
		if rec.Body.String() != indiceMarcado {
			t.Errorf("GET %s = %q", destino, rec.Body.String())
		}
		if etag := rec.Header().Get("ETag"); etag != etagIndiceMarcado {
			t.Errorf("GET %s ETag = %q, se esperaba %q", destino, etag, etagIndiceMarcado)
		}
	}

	sinMarca := []string{"/", "/?app=web", "/?APP=windows", "/?app=Windows", "/#x?app=windows", "/.//index.html?app=windows"}
	for _, destino := range sinMarca {
		rec, err := ejecutar(e, httptest.NewRequest("GET", destino, nil))
		if err != nil {
			t.Errorf("GET %s devolvió error: %v", destino, err)
			continue
		}
		if rec.Body.String() != ficherosFalsos["index.html"] {
			t.Errorf("GET %s = %q, no debería llevar marca", destino, rec.Body.String())
		}
		if etag := rec.Header().Get("ETag"); etag != etagIndice {
			t.Errorf("GET %s ETag = %q, se esperaba %q", destino, etag, etagIndice)
		}
	}

	rec, err := ejecutar(e, httptest.NewRequest("GET", "/js/main.js?app=windows", nil))
	if err != nil {
		t.Fatalf("GET /js/main.js?app=windows devolvió error: %v", err)
	}
	if rec.Body.String() != ficherosFalsos["js/main.js"] {
		t.Errorf("GET /js/main.js?app=windows = %q", rec.Body.String())
	}

	// If-None-Match cruzado: cada ETag solo vale para su variante.
	req := httptest.NewRequest("GET", "/?app=windows", nil)
	req.Header.Set("If-None-Match", etagIndice)
	rec, err = ejecutar(e, req)
	if err != nil {
		t.Fatalf("cruzado devolvió error: %v", err)
	}
	if rec.Code != http.StatusOK || rec.Body.String() != indiceMarcado {
		t.Errorf("ETag sin marca en /?app=windows = %d %q", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest("GET", "/", nil)
	req.Header.Set("If-None-Match", etagIndiceMarcado)
	rec, err = ejecutar(e, req)
	if err != nil {
		t.Fatalf("cruzado devolvió error: %v", err)
	}
	if rec.Code != http.StatusOK || rec.Body.String() != ficherosFalsos["index.html"] {
		t.Errorf("ETag con marca en / = %d %q", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest("GET", "/?app=windows", nil)
	req.Header.Set("If-None-Match", etagIndiceMarcado)
	rec, err = ejecutar(e, req)
	if err != nil {
		t.Fatalf("cruzado devolvió error: %v", err)
	}
	if rec.Code != http.StatusNotModified {
		t.Errorf("ETag con marca en su variante = %d, se esperaba 304", rec.Code)
	}

	req = httptest.NewRequest("GET", "/", nil)
	req.Header.Set("If-None-Match", etagIndice)
	rec, err = ejecutar(e, req)
	if err != nil {
		t.Fatalf("cruzado devolvió error: %v", err)
	}
	if rec.Code != http.StatusNotModified {
		t.Errorf("ETag sin marca en su variante = %d, se esperaba 304", rec.Code)
	}
}

// TestMarcaIndiceReal sirve el public/index.html del repositorio, no el falso:
// es la única prueba que ata la marca de la carcasa al marcado de verdad, que es
// donde se rompe el día que alguien toque la etiqueta <body del índice.
func TestMarcaIndiceReal(t *testing.T) {
	public := filepath.Join("..", "..", "public")
	indice, err := os.ReadFile(filepath.Join(public, "index.html"))
	if err != nil {
		t.Fatalf("no se pudo leer el index.html del repositorio: %v", err)
	}
	marcado, err := carcasa.MarcarHtml(string(indice))
	if err != nil {
		t.Fatalf("MarcarHtml no marca el index.html del repositorio: %v", err)
	}
	e := Nuevo(public)

	rec, err := ejecutar(e, httptest.NewRequest("GET", "/?app=windows", nil))
	if err != nil {
		t.Fatalf("GET /?app=windows devolvió error: %v", err)
	}
	if !strings.Contains(rec.Body.String(), `data-app="windows"`) {
		t.Error("el index.html de verdad se sirve sin data-app=\"windows\" a la app de Windows")
	}
	if rec.Body.String() != marcado {
		t.Error("el index.html de verdad servido con marca no es el que da MarcarHtml")
	}

	rec, err = ejecutar(e, httptest.NewRequest("GET", "/", nil))
	if err != nil {
		t.Fatalf("GET / devolvió error: %v", err)
	}
	if rec.Body.String() != string(indice) {
		t.Error("el index.html de verdad servido sin marca no es el del repositorio")
	}
}

// TestSinBody cubre el criterio 10: la marca falla si index.html no tiene
// <body, y el fallo no queda en la caché.
func TestSinBody(t *testing.T) {
	public := montarCarpeta(t)
	escribir(t, filepath.Join(public, "index.html"), "<html><p>sin cuerpo</p></html>", T0)
	e := Nuevo(public)

	rec, err := ejecutar(e, httptest.NewRequest("GET", "/?app=windows", nil))
	if err == nil || err.Error() != carcasa.MensajeSinBody {
		t.Fatalf("Servir devolvió %v, se esperaba %q", err, carcasa.MensajeSinBody)
	}
	if len(rec.Header()) != 0 || rec.Body.Len() != 0 {
		t.Errorf("con error, cabeceras %v y cuerpo %q", rec.Header(), rec.Body.String())
	}

	log.SetOutput(io.Discard)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	rec = httptest.NewRecorder()
	manejadorPrueba(e).ServeHTTP(rec, httptest.NewRequest("GET", "/?app=windows", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("el manejador de prueba = %d, se esperaba 500", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Errorf("500 Content-Type = %q", ct)
	}
	esperado := `{"error":"Error interno"}`
	if rec.Body.String() != esperado {
		t.Errorf("500 cuerpo = %q", rec.Body.String())
	}

	rec, err = ejecutar(e, httptest.NewRequest("GET", "/", nil))
	if err != nil || rec.Code != http.StatusOK || rec.Body.String() != "<html><p>sin cuerpo</p></html>" {
		t.Errorf("GET / sin marca = %d %q (error %v)", rec.Code, rec.Body.String(), err)
	}

	escribir(t, filepath.Join(public, "index.html"), ficherosFalsos["index.html"], T0)
	rec, err = ejecutar(e, httptest.NewRequest("GET", "/?app=windows", nil))
	if err != nil || rec.Code != http.StatusOK || rec.Body.String() != indiceMarcado {
		t.Errorf("tras restaurar, /?app=windows = %d %q (error %v)", rec.Code, rec.Body.String(), err)
	}
}

// TestCambiosEnDisco cubre el criterio 11: la caché se renueva con la fecha.
func TestCambiosEnDisco(t *testing.T) {
	public := montarCarpeta(t)
	e := Nuevo(public)
	main := filepath.Join(public, "js", "main.js")
	indice := filepath.Join(public, "index.html")

	rec, err := ejecutar(e, httptest.NewRequest("GET", "/js/main.js", nil))
	if err != nil || rec.Body.String() != `console.log("hola");` {
		t.Fatalf("GET /js/main.js = %q (error %v)", rec.Body.String(), err)
	}
	e0 := rec.Header().Get("ETag")

	escribir(t, main, `console.log("adiós");`, T1)
	rec, err = ejecutar(e, httptest.NewRequest("GET", "/js/main.js", nil))
	if err != nil || rec.Body.String() != `console.log("adiós");` {
		t.Errorf("tras reescribir = %q (error %v)", rec.Body.String(), err)
	}
	e1 := rec.Header().Get("ETag")
	if e1 == e0 {
		t.Errorf("el ETag no cambió: %q", e0)
	}
	req := httptest.NewRequest("GET", "/js/main.js", nil)
	req.Header.Set("If-None-Match", e0)
	rec, err = ejecutar(e, req)
	if err != nil || rec.Code != http.StatusOK || rec.Body.String() != `console.log("adiós");` {
		t.Errorf("con ETag viejo = %d %q (error %v)", rec.Code, rec.Body.String(), err)
	}
	req = httptest.NewRequest("GET", "/js/main.js", nil)
	req.Header.Set("If-None-Match", e1)
	rec, err = ejecutar(e, req)
	if err != nil || rec.Code != http.StatusNotModified {
		t.Errorf("con ETag nuevo = %d, se esperaba 304 (error %v)", rec.Code, err)
	}

	escribir(t, main, `console.log("ADIÓS");`, T1)
	rec, err = ejecutar(e, httptest.NewRequest("GET", "/js/main.js", nil))
	if err != nil || rec.Body.String() != `console.log("adiós");` || rec.Header().Get("ETag") != e1 {
		t.Errorf("sin cambiar la fecha = %q %q (error %v)", rec.Body.String(), rec.Header().Get("ETag"), err)
	}

	if err := os.Remove(main); err != nil {
		t.Fatalf("no se pudo borrar main.js: %v", err)
	}
	rec, err = ejecutar(e, httptest.NewRequest("GET", "/js/main.js", nil))
	if err != nil || rec.Code != http.StatusNotFound || rec.Body.String() != textoNoExiste {
		t.Errorf("tras borrar = %d %q (error %v)", rec.Code, rec.Body.String(), err)
	}
	req = httptest.NewRequest("GET", "/js/main.js", nil)
	req.Header.Set("If-None-Match", e1)
	rec, err = ejecutar(e, req)
	if err != nil || rec.Code != http.StatusNotFound {
		t.Errorf("tras borrar con ETag = %d (error %v)", rec.Code, err)
	}

	escribir(t, main, `console.log("otra vez");`, T2)
	rec, err = ejecutar(e, httptest.NewRequest("GET", "/js/main.js", nil))
	if err != nil || rec.Code != http.StatusOK || rec.Body.String() != `console.log("otra vez");` {
		t.Errorf("tras recrear = %d %q (error %v)", rec.Code, rec.Body.String(), err)
	}

	recRaiz, err := ejecutar(e, httptest.NewRequest("GET", "/", nil))
	if err != nil {
		t.Fatalf("GET / devolvió error: %v", err)
	}
	recMarca, err := ejecutar(e, httptest.NewRequest("GET", "/?app=windows", nil))
	if err != nil {
		t.Fatalf("GET /?app=windows devolvió error: %v", err)
	}
	etagRaiz := recRaiz.Header().Get("ETag")
	etagMarca := recMarca.Header().Get("ETag")

	escribir(t, indice, `<!doctype html><body>nuevo</body>`, T1)
	recRaiz, err = ejecutar(e, httptest.NewRequest("GET", "/", nil))
	if err != nil || recRaiz.Body.String() != `<!doctype html><body>nuevo</body>` {
		t.Errorf("index nuevo = %q (error %v)", recRaiz.Body.String(), err)
	}
	recMarca, err = ejecutar(e, httptest.NewRequest("GET", "/?app=windows", nil))
	if err != nil || recMarca.Body.String() != `<!doctype html><body data-app="windows">nuevo</body>` {
		t.Errorf("index nuevo marcado = %q (error %v)", recMarca.Body.String(), err)
	}
	if recRaiz.Header().Get("ETag") == etagRaiz || recMarca.Header().Get("ETag") == etagMarca {
		t.Errorf("los ETag de index no cambiaron: %q %q", etagRaiz, etagMarca)
	}
}

// comprobar404 comprueba la respuesta 404 de siempre.
func comprobar404(t *testing.T, etiqueta string, rec *httptest.ResponseRecorder) {
	t.Helper()
	if rec.Code != http.StatusNotFound {
		t.Errorf("%s = %d, se esperaba 404", etiqueta, rec.Code)
	}
	if rec.Body.String() != textoNoExiste {
		t.Errorf("%s cuerpo = %q", etiqueta, rec.Body.String())
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("%s Cache-Control = %q", etiqueta, cc)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "" {
		t.Errorf("%s Content-Type = %q", etiqueta, ct)
	}
	if etag := rec.Header().Get("ETag"); etag != "" {
		t.Errorf("%s ETag = %q", etiqueta, etag)
	}
}

// Test404 cubre el criterio 12.
func Test404(t *testing.T) {
	public := montarCarpeta(t)
	e := Nuevo(public)
	casos := []struct {
		metodo  string
		destino string
	}{
		{"GET", "/no-existe.txt"},
		{"GET", "/js"},
		{"GET", "/js/"},
		{"GET", "/img/"},
		{"GET", "/index.html/"},
		{"GET", "/js/main.js/"},
		{"GET", "/.//"},
		{"HEAD", "/no-existe.txt"},
	}
	for _, caso := range casos {
		rec, err := ejecutar(e, httptest.NewRequest(caso.metodo, caso.destino, nil))
		if err != nil {
			t.Errorf("%s %s devolvió error: %v", caso.metodo, caso.destino, err)
			continue
		}
		comprobar404(t, caso.metodo+" "+caso.destino, rec)
	}

	rec := httptest.NewRecorder()
	if err := e.Servir(rec, httptest.NewRequest("GET", "/", nil), ""); err != nil {
		t.Fatalf("Servir con camino vacío devolvió error: %v", err)
	}
	comprobar404(t, "camino vacío", rec)
}

// Test403 cubre el criterio 13.
func Test403(t *testing.T) {
	public := montarCarpeta(t)
	raiz := filepath.Dir(public)
	escribir(t, filepath.Join(raiz, "public-x", "a.txt"), "SECRETO", T0)
	e := Nuevo(public)
	caminos := []string{"/..", "/../", "/../secreto.txt", "/js/../../secreto.txt", "../secreto.txt", "/../public-x/a.txt"}
	for _, camino := range caminos {
		rec := httptest.NewRecorder()
		if err := e.Servir(rec, httptest.NewRequest("GET", "/", nil), camino); err != nil {
			t.Errorf("Servir(%q) devolvió error: %v", camino, err)
			continue
		}
		if rec.Code != http.StatusForbidden || rec.Body.String() != textoProhibido {
			t.Errorf("Servir(%q) = %d %q", camino, rec.Code, rec.Body.String())
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
			t.Errorf("Servir(%q) Cache-Control = %q", camino, cc)
		}
		if ct := rec.Header().Get("Content-Type"); ct != "" {
			t.Errorf("Servir(%q) Content-Type = %q", camino, ct)
		}
	}
}

// TestNadaSaleDeLaCarpeta cubre el criterio 14.
func TestNadaSaleDeLaCarpeta(t *testing.T) {
	public := montarCarpeta(t)
	raiz := filepath.Dir(public)
	secreto := filepath.Join(raiz, "secreto.txt")
	escribir(t, filepath.Join(raiz, "public-x", "a.txt"), "SECRETO", T0)
	e := Nuevo(public)

	destinos := []string{
		"/../secreto.txt",
		"/%2e%2e/secreto.txt",
		"/.%2E/secreto.txt",
		`/..\secreto.txt`,
		`/js/..\..\secreto.txt`,
		"//x/../secreto.txt",
		"/..%2fsecreto.txt",
		"/..%5Csecreto.txt",
		"http://h/../secreto.txt",
		"/C:/Windows/win.ini",
		"file:///../secreto.txt",
		"file://C:/../../secreto.txt",
		"foo://h/%2e%2e/secreto.txt",
	}
	for _, destino := range destinos {
		rec, err := ejecutar(e, httptest.NewRequest("GET", destino, nil))
		if err != nil {
			t.Errorf("GET %s devolvió error: %v", destino, err)
			continue
		}
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d, se esperaba 404", destino, rec.Code)
		}
		if strings.Contains(rec.Body.String(), "SECRETO") {
			t.Errorf("GET %s sirvió el secreto: %q", destino, rec.Body.String())
		}
	}

	for _, camino := range []string{"/" + filepath.ToSlash(secreto), "/" + secreto} {
		rec := httptest.NewRecorder()
		if err := e.Servir(rec, httptest.NewRequest("GET", "/", nil), camino); err != nil {
			t.Errorf("Servir(%q) devolvió error: %v", camino, err)
			continue
		}
		if rec.Code != http.StatusNotFound {
			t.Errorf("Servir(%q) = %d, se esperaba 404", camino, rec.Code)
		}
		if strings.Contains(rec.Body.String(), "SECRETO") {
			t.Errorf("Servir(%q) sirvió el secreto: %q", camino, rec.Body.String())
		}
	}

	esperadoWindows := http.StatusNotFound
	if filepath.Separator == '\\' {
		esperadoWindows = http.StatusForbidden
	}
	for _, destino := range []string{`foo://h/..\secreto.txt`, `foo://h/..\public-x\a.txt`} {
		rec, err := ejecutar(e, httptest.NewRequest("GET", destino, nil))
		if err != nil {
			t.Errorf("GET %s devolvió error: %v", destino, err)
			continue
		}
		if rec.Code != esperadoWindows {
			t.Errorf("GET %s = %d, se esperaba %d", destino, rec.Code, esperadoWindows)
		}
	}
	for _, camino := range []string{`/..\secreto.txt`, `/..\public-x\a.txt`} {
		rec := httptest.NewRecorder()
		if err := e.Servir(rec, httptest.NewRequest("GET", "/", nil), camino); err != nil {
			t.Errorf("Servir(%q) devolvió error: %v", camino, err)
			continue
		}
		if rec.Code != esperadoWindows {
			t.Errorf("Servir(%q) = %d, se esperaba %d", camino, rec.Code, esperadoWindows)
		}
	}
}

// TestEnlacesSimbolicos cubre el criterio 15.
func TestEnlacesSimbolicos(t *testing.T) {
	public := montarCarpeta(t)
	raiz := filepath.Dir(public)
	secreto := filepath.Join(raiz, "secreto.txt")
	if err := os.Symlink(secreto, filepath.Join(public, "fuera.txt")); err != nil {
		t.Skipf("no se pudieron crear enlaces simbólicos: %v", err)
	}
	if err := os.Symlink("notas.txt", filepath.Join(public, "dentro.txt")); err != nil {
		t.Skipf("no se pudieron crear enlaces simbólicos: %v", err)
	}
	e := Nuevo(public)

	rec, err := ejecutar(e, httptest.NewRequest("GET", "/fuera.txt", nil))
	if err != nil || rec.Code != http.StatusOK || rec.Body.String() != "SECRETO" {
		t.Errorf("GET /fuera.txt = %d %q (error %v)", rec.Code, rec.Body.String(), err)
	}
	rec, err = ejecutar(e, httptest.NewRequest("GET", "/dentro.txt", nil))
	if err != nil || rec.Code != http.StatusOK || rec.Body.String() != "notas" {
		t.Errorf("GET /dentro.txt = %d %q (error %v)", rec.Code, rec.Body.String(), err)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/octet-stream" {
		t.Errorf("GET /dentro.txt Content-Type = %q", ct)
	}
}

// TestCarpetaRelativa cubre el criterio 16, con el fallo portado de Node.
func TestCarpetaRelativa(t *testing.T) {
	public := montarCarpeta(t)

	cambiarDirectorio(t, public)
	e := Nuevo(".")
	for _, destino := range []string{"/", "/js/main.js", "/no-existe.txt"} {
		rec, err := ejecutar(e, httptest.NewRequest("GET", destino, nil))
		if err != nil {
			t.Errorf("Nuevo(\".\") GET %s devolvió error: %v", destino, err)
			continue
		}
		if rec.Code != http.StatusForbidden || rec.Body.String() != textoProhibido {
			t.Errorf("Nuevo(\".\") GET %s = %d %q", destino, rec.Code, rec.Body.String())
		}
	}
	rec, err := ejecutar(e, httptest.NewRequest("GET", "/.htaccess", nil))
	if err != nil || rec.Code != http.StatusOK || rec.Body.String() != "deny" {
		t.Errorf("Nuevo(\".\") GET /.htaccess = %d %q (error %v)", rec.Code, rec.Body.String(), err)
	}

	ePunto := Nuevo("./")
	for _, destino := range []string{"/", "/.htaccess"} {
		rec, err := ejecutar(ePunto, httptest.NewRequest("GET", destino, nil))
		if err != nil {
			t.Errorf("Nuevo(\"./\") GET %s devolvió error: %v", destino, err)
			continue
		}
		if rec.Code != http.StatusForbidden || rec.Body.String() != textoProhibido {
			t.Errorf("Nuevo(\"./\") GET %s = %d %q", destino, rec.Code, rec.Body.String())
		}
	}

	cambiarDirectorio(t, filepath.Dir(public))
	for _, carpeta := range []string{"public", "public/", public + string(filepath.Separator)} {
		e := Nuevo(carpeta)
		rec, err := ejecutar(e, httptest.NewRequest("GET", "/", nil))
		if err != nil || rec.Code != http.StatusOK || rec.Body.String() != ficherosFalsos["index.html"] {
			t.Errorf("Nuevo(%q) GET / = %d %q (error %v)", carpeta, rec.Code, rec.Body.String(), err)
		}
		rec, err = ejecutar(e, httptest.NewRequest("GET", "/no-existe.txt", nil))
		if err != nil || rec.Code != http.StatusNotFound || rec.Body.String() != textoNoExiste {
			t.Errorf("Nuevo(%q) GET /no-existe.txt = %d %q (error %v)", carpeta, rec.Code, rec.Body.String(), err)
		}
		rec = httptest.NewRecorder()
		if err := e.Servir(rec, httptest.NewRequest("GET", "/", nil), ""); err != nil || rec.Code != http.StatusNotFound {
			t.Errorf("Nuevo(%q) camino vacío = %d (error %v)", carpeta, rec.Code, err)
		}
	}
}

// TestCarpetaAusente cubre el criterio 17.
func TestCarpetaAusente(t *testing.T) {
	public := filepath.Join(t.TempDir(), "public")
	e := Nuevo(public)

	rec, err := ejecutar(e, httptest.NewRequest("GET", "/", nil))
	if err != nil || rec.Code != http.StatusNotFound || rec.Body.String() != textoNoExiste {
		t.Errorf("sin carpeta = %d %q (error %v)", rec.Code, rec.Body.String(), err)
	}

	escribir(t, filepath.Join(public, "index.html"), "hola", T0)
	rec, err = ejecutar(e, httptest.NewRequest("GET", "/", nil))
	if err != nil || rec.Code != http.StatusOK || rec.Body.String() != "hola" {
		t.Errorf("tras crear la carpeta = %d %q (error %v)", rec.Code, rec.Body.String(), err)
	}
}

// TestConcurrencia cubre el criterio 18: el mismo *Estaticos recibe peticiones
// a la vez, con gzip y sin él, y todas salen bien.
func TestConcurrencia(t *testing.T) {
	public := montarCarpeta(t)
	e := Nuevo(public)
	esperado := map[string]string{
		"/":             ficherosFalsos["index.html"],
		"/?app=windows": indiceMarcado,
		"/js/main.js":   ficherosFalsos["js/main.js"],
	}
	rutas := []string{"/", "/?app=windows", "/js/main.js"}
	errores := make(chan error, 16*50)
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				ruta := rutas[(i+j)%len(rutas)]
				req := httptest.NewRequest("GET", ruta, nil)
				if (i+j)%2 == 0 {
					req.Header.Set("Accept-Encoding", "gzip")
				}
				rec := httptest.NewRecorder()
				if err := e.Servir(rec, req, Camino(req)); err != nil {
					errores <- fmt.Errorf("%s devolvió error: %w", ruta, err)
					continue
				}
				if rec.Code != http.StatusOK {
					errores <- fmt.Errorf("%s = %d", ruta, rec.Code)
					continue
				}
				cuerpo, err := descomprimir(rec)
				if err != nil {
					errores <- fmt.Errorf("%s: %w", ruta, err)
					continue
				}
				if string(cuerpo) != esperado[ruta] {
					errores <- fmt.Errorf("%s = %q", ruta, cuerpo)
				}
			}
		}(i)
	}
	wg.Wait()
	close(errores)
	for err := range errores {
		t.Error(err)
	}
}

// descomprimir devuelve el cuerpo del recorder, con gzip o sin él.
func descomprimir(rec *httptest.ResponseRecorder) ([]byte, error) {
	if rec.Header().Get("Content-Encoding") != "gzip" {
		return rec.Body.Bytes(), nil
	}
	gz, err := gzip.NewReader(bytes.NewReader(rec.Body.Bytes()))
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	return io.ReadAll(gz)
}
