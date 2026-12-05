package servidor

import (
	"bytes"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"lauds/servidor/fallo"
)

// atendedorFalso hace de *web.Enrutador: atender dice si la petición es suya y,
// cuando lo es, escribe estado y devuelve true.
type atendedorFalso struct {
	atender   func(camino string) bool // nil = no atiende nunca
	estado    int
	caminos   []string // r.URL.EscapedPath() de cada petición vista
	metodos   []string // r.Method de cada petición vista
	consultas []string // r.URL.RawQuery de cada petición vista
}

func (a *atendedorFalso) Atender(w http.ResponseWriter, r *http.Request) bool {
	camino := r.URL.EscapedPath()
	if a.atender == nil || !a.atender(camino) {
		return false
	}
	a.caminos = append(a.caminos, camino)
	a.metodos = append(a.metodos, r.Method)
	a.consultas = append(a.consultas, r.URL.RawQuery)
	w.WriteHeader(a.estado)
	return true
}

// ficherosFalsos hace de *estatico.Estaticos: si err no es nil lo devuelve sin
// escribir nada; si es nil, escribe estado y apunta lo que ha recibido.
type ficherosFalsos struct {
	estado    int
	err       error
	caminos   []string // el camino que le pasa el manejador
	consultas []string // r.URL.RawQuery de cada petición vista
}

func (f *ficherosFalsos) Servir(w http.ResponseWriter, r *http.Request, camino string) error {
	if f.err != nil {
		return f.err
	}
	f.caminos = append(f.caminos, camino)
	f.consultas = append(f.consultas, r.URL.RawQuery)
	w.WriteHeader(f.estado)
	return nil
}

// manejadorDePrueba arma el manejador con los dos dobles de siempre: api
// atiende todo con 298 y los estáticos con 297.
func manejadorDePrueba() (http.Handler, *atendedorFalso, *ficherosFalsos) {
	api := &atendedorFalso{
		atender: func(string) bool { return true },
		estado:  298,
	}
	ficheros := &ficherosFalsos{estado: 297}
	return NuevoManejador(Partes{API: api, Estaticos: ficheros}), api, ficheros
}

// TestReparto comprueba el criterio 7: cada destino acaba en su pieza y las
// otras no ven nada.
func TestReparto(t *testing.T) {
	casos := []struct {
		destino string
		metodo  string
		estado  int
		quien   string
	}{
		{"/api/playlists", "GET", 298, "api"},
		{"/api/", "DELETE", 298, "api"},
		{"/api/stars", "GET", 298, "api"},
		{"/api", "GET", 297, "estaticos"},
		{"/apix/y", "GET", 297, "estaticos"},
		{"/", "GET", 297, "estaticos"},
		{"/", "HEAD", 297, "estaticos"},
		{"/js/main.js?v=1", "GET", 297, "estaticos"},
		{"/", "POST", 405, "nadie"},
		{"/index.html", "PUT", 405, "nadie"},
	}
	for _, caso := range casos {
		manejador, api, ficheros := manejadorDePrueba()
		rec := httptest.NewRecorder()
		manejador.ServeHTTP(rec, httptest.NewRequest(caso.metodo, caso.destino, nil))
		if rec.Code != caso.estado {
			t.Errorf("%s %s: estado %d, quería %d", caso.metodo, caso.destino, rec.Code, caso.estado)
		}
		quien := "nadie"
		switch {
		case len(api.caminos) > 0:
			quien = "api"
		case len(ficheros.caminos) > 0:
			quien = "estaticos"
		}
		if quien != caso.quien {
			t.Errorf("%s %s: atendió %s, quería %s", caso.metodo, caso.destino, quien, caso.quien)
		}
	}
}

// TestCaminoNormalizado comprueba el criterio 8: cada pieza recibe el camino
// resuelto y el resto de la petición no cambia.
func TestCaminoNormalizado(t *testing.T) {
	manejador, _, ficheros := manejadorDePrueba()
	r := httptest.NewRequest("GET", "/js/../index.html", nil)
	manejador.ServeHTTP(httptest.NewRecorder(), r)
	if len(ficheros.caminos) != 1 || ficheros.caminos[0] != "/index.html" {
		t.Fatalf("estáticos vieron %v, quería [/index.html]", ficheros.caminos)
	}
	if r.URL.Path != "/js/../index.html" {
		t.Fatalf("la petición original cambió: %q", r.URL.Path)
	}

	for _, destino := range []string{"/a/../api/meta", "/%2e%2e/api/meta"} {
		manejador, api, _ := manejadorDePrueba()
		manejador.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", destino, nil))
		if len(api.caminos) != 1 || api.caminos[0] != "/api/meta" {
			t.Fatalf("%s: API vio %v, quería [/api/meta]", destino, api.caminos)
		}
	}

	manejador, api, _ := manejadorDePrueba()
	manejador.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/../api/x", nil))
	if len(api.caminos) != 1 || api.caminos[0] != "/api/x" {
		t.Fatalf("API vio %v, quería [/api/x]", api.caminos)
	}

	manejador, api, _ = manejadorDePrueba()
	manejador.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/x?a=1&b=2", nil))
	if len(api.metodos) != 1 || api.metodos[0] != "POST" || api.consultas[0] != "a=1&b=2" {
		t.Fatalf("API vio método %v y consulta %v", api.metodos, api.consultas)
	}

	manejador, _, ficheros = manejadorDePrueba()
	manejador.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/index.html?app=windows", nil))
	if len(ficheros.caminos) != 1 || ficheros.caminos[0] != "/index.html" || ficheros.consultas[0] != "app=windows" {
		t.Fatalf("estáticos vieron %v y %v", ficheros.caminos, ficheros.consultas)
	}
}

// TestAPI404 comprueba el criterio 9: /api/ sin ruta registrada da 404 JSON,
// sea cual sea el método.
func TestAPI404(t *testing.T) {
	for _, caso := range []struct{ metodo, destino string }{
		{"GET", "/api/lo-que-sea"},
		{"POST", "/api/lo-que-sea"},
		{"PUT", "/api/"},
	} {
		ficheros := &ficherosFalsos{estado: 297}
		api := &atendedorFalso{atender: func(string) bool { return false }}
		manejador := NuevoManejador(Partes{API: api, Estaticos: ficheros})
		rec := httptest.NewRecorder()
		manejador.ServeHTTP(rec, httptest.NewRequest(caso.metodo, caso.destino, nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s %s: estado %d, quería 404", caso.metodo, caso.destino, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
			t.Errorf("%s %s: Content-Type %q", caso.metodo, caso.destino, ct)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
			t.Errorf("%s %s: Cache-Control %q", caso.metodo, caso.destino, cc)
		}
		if cuerpo := rec.Body.String(); cuerpo != `{"error":"Ruta no encontrada"}` {
			t.Errorf("%s %s: cuerpo %q", caso.metodo, caso.destino, cuerpo)
		}
		if len(ficheros.caminos) != 0 {
			t.Errorf("%s %s: los estáticos vieron %v", caso.metodo, caso.destino, ficheros.caminos)
		}
	}
}

// TestMetodoNoPermitido comprueba el criterio 10: el 405 sale sin Content-Type
// y con el cuerpo exacto.
func TestMetodoNoPermitido(t *testing.T) {
	for _, caso := range []struct{ metodo, destino string }{
		{"POST", "/"},
		{"PUT", "/index.html"},
		{"DELETE", "/js/main.js"},
		{"OPTIONS", "/"},
		{"PATCH", "/x"},
	} {
		manejador, _, ficheros := manejadorDePrueba()
		rec := httptest.NewRecorder()
		manejador.ServeHTTP(rec, httptest.NewRequest(caso.metodo, caso.destino, nil))
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s %s: estado %d, quería 405", caso.metodo, caso.destino, rec.Code)
		}
		if cuerpo := rec.Body.String(); cuerpo != metodoNoPermitido || len(cuerpo) != 20 {
			t.Errorf("%s %s: cuerpo %q (%d bytes)", caso.metodo, caso.destino, cuerpo, len(cuerpo))
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
			t.Errorf("%s %s: Cache-Control %q", caso.metodo, caso.destino, cc)
		}
		if cl := rec.Header().Get("Content-Length"); cl != "20" {
			t.Errorf("%s %s: Content-Length %q", caso.metodo, caso.destino, cl)
		}
		if ct := rec.Header().Get("Content-Type"); ct != "" {
			t.Errorf("%s %s: Content-Type %q, quería vacío", caso.metodo, caso.destino, ct)
		}
		if len(ficheros.caminos) != 0 {
			t.Errorf("%s %s: los estáticos vieron %v", caso.metodo, caso.destino, ficheros.caminos)
		}
	}
	for _, metodo := range []string{"GET", "HEAD"} {
		manejador, _, _ := manejadorDePrueba()
		rec := httptest.NewRecorder()
		manejador.ServeHTTP(rec, httptest.NewRequest(metodo, "/", nil))
		if rec.Code == http.StatusMethodNotAllowed {
			t.Errorf("%s / dio 405", metodo)
		}
	}
}

// TestConCamino comprueba el criterio 11: la copia de la petición y el 400 de
// una ruta mal codificada.
func TestConCamino(t *testing.T) {
	original := httptest.NewRequest("GET", "/x?a=1", nil)
	copia, err := conCamino(original, "/a/b")
	if err != nil {
		t.Fatalf("conCamino: %v", err)
	}
	if copia.URL.EscapedPath() != "/a/b" || copia.URL.Path != "/a/b" {
		t.Errorf("copia con camino %q y Path %q", copia.URL.EscapedPath(), copia.URL.Path)
	}
	if copia.URL.RawQuery != "a=1" || copia.Method != "GET" {
		t.Errorf("copia con consulta %q y método %q", copia.URL.RawQuery, copia.Method)
	}
	if copia.Context() != original.Context() {
		t.Error("la copia no comparte el contexto")
	}
	if _, ok := copia.Header["X-Nada"]; ok {
		t.Error("cabecera inesperada")
	}
	if original.URL.Path != "/x" {
		t.Errorf("la original cambió: %q", original.URL.Path)
	}

	copia, err = conCamino(original, "/%C3%B1.txt")
	if err != nil {
		t.Fatalf("conCamino con ñ: %v", err)
	}
	if copia.URL.EscapedPath() != "/%C3%B1.txt" || copia.URL.Path != "/ñ.txt" {
		t.Errorf("conCamino con ñ: %q / %q", copia.URL.EscapedPath(), copia.URL.Path)
	}

	if _, err := conCamino(original, "/a%zz"); err == nil {
		t.Error("conCamino con /a%zz no falló")
	}

	manejador, api, ficheros := manejadorDePrueba()
	rara := &http.Request{Method: "GET", RequestURI: "/a%zz", URL: &url.URL{Path: "/a%zz"}, Header: http.Header{}}
	rec := httptest.NewRecorder()
	manejador.ServeHTTP(rec, rara)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("petición mal codificada: estado %d, quería 400", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Errorf("Content-Type %q", ct)
	}
	if cuerpo := rec.Body.String(); cuerpo != `{"error":"Ruta mal codificada"}` {
		t.Errorf("cuerpo %q", cuerpo)
	}
	if len(api.caminos)+len(ficheros.caminos) != 0 {
		t.Error("alguna pieza vio la petición mal codificada")
	}
}

// TestErroresDeLosEstaticos comprueba el criterio 12: web.Proteger convierte
// el error de Servir en su respuesta.
func TestErroresDeLosEstaticos(t *testing.T) {
	desvio := &bytes.Buffer{}
	log.SetOutput(desvio)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	estaticos := &ficherosFalsos{err: errors.New("vaya")}
	manejador := NuevoManejador(Partes{API: &atendedorFalso{}, Estaticos: estaticos})
	rec := httptest.NewRecorder()
	manejador.ServeHTTP(rec, httptest.NewRequest("GET", "/js/main.js", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("estado %d, quería 500", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Errorf("Content-Type %q", ct)
	}
	if cuerpo := rec.Body.String(); cuerpo != `{"error":"Error interno"}` {
		t.Errorf("cuerpo %q", cuerpo)
	}
	if !strings.Contains(desvio.String(), "vaya") {
		t.Errorf("el registro no menciona el error: %q", desvio.String())
	}

	estaticos = &ficherosFalsos{err: fallo.Nuevo(http.StatusNotFound, "No existe")}
	manejador = NuevoManejador(Partes{API: &atendedorFalso{}, Estaticos: estaticos})
	rec = httptest.NewRecorder()
	manejador.ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("estado %d, quería 404", rec.Code)
	}
	if cuerpo := rec.Body.String(); cuerpo != `{"error":"No existe"}` {
		t.Errorf("cuerpo %q", cuerpo)
	}
}

// atendedorConPolitica hace de ruta con CSP propia (los logos).
type atendedorConPolitica struct{}

func (atendedorConPolitica) Atender(w http.ResponseWriter, r *http.Request) bool {
	w.Header().Set("Content-Security-Policy", "default-src 'none'")
	w.WriteHeader(http.StatusOK)
	return true
}

// comprobarCabecerasDeSeguridad mira las tres cabeceras que nadie cambia.
func comprobarCabecerasDeSeguridad(t *testing.T, nombre string, h http.Header) {
	t.Helper()
	for cabecera, valor := range map[string]string{
		"X-Content-Type-Options": "nosniff",
		"X-Frame-Options":        "DENY",
		"Referrer-Policy":        "same-origin",
	} {
		if obtenido := h.Get(cabecera); obtenido != valor {
			t.Errorf("%s: %s = %q, quería %q", nombre, cabecera, obtenido, valor)
		}
	}
}

// TestCabecerasDeSeguridad comprueba que salen en todas las respuestas, también
// en las de error, y que una ruta con política propia conserva la suya.
func TestCabecerasDeSeguridad(t *testing.T) {
	casos := []struct {
		nombre, metodo, destino string
		partes                  func(Partes) Partes
	}{
		{"API", "GET", "/api/x", nil},
		{"estático", "GET", "/index.html", nil},
		{"405", "POST", "/", nil},
		{"400", "GET", "/%zz", nil},
		{"404 de API", "GET", "/api/x", func(p Partes) Partes {
			p.API = &atendedorFalso{}
			return p
		}},
		{"error de estático", "GET", "/", func(p Partes) Partes {
			p.Estaticos = &ficherosFalsos{err: fallo.Nuevo(http.StatusNotFound, "No")}
			return p
		}},
	}
	for _, caso := range casos {
		p := Partes{API: &atendedorFalso{atender: func(string) bool { return true }, estado: 200}, Estaticos: &ficherosFalsos{estado: 200}}
		if caso.partes != nil {
			p = caso.partes(p)
		}
		rec := httptest.NewRecorder()
		peticion := httptest.NewRequest(caso.metodo, "/", nil)
		peticion.URL.Path, peticion.URL.RawPath, peticion.RequestURI = "", "", caso.destino
		NuevoManejador(p).ServeHTTP(rec, peticion)
		comprobarCabecerasDeSeguridad(t, caso.nombre, rec.Header())
		if csp := rec.Header().Get("Content-Security-Policy"); csp != politicaContenido {
			t.Errorf("%s: CSP = %q", caso.nombre, csp)
		}
	}

	rec := httptest.NewRecorder()
	NuevoManejador(Partes{API: atendedorConPolitica{}, Estaticos: &ficherosFalsos{}}).
		ServeHTTP(rec, httptest.NewRequest("GET", "/api/logo", nil))
	if csp := rec.Header().Get("Content-Security-Policy"); csp != "default-src 'none'" {
		t.Errorf("la ruta con política propia quedó con CSP %q", csp)
	}
	comprobarCabecerasDeSeguridad(t, "ruta con política propia", rec.Header())
}

// TestPaginaSinScriptsEnLinea vigila lo que hace posible script-src 'self': si
// index.html gana un script en línea, la CSP lo bloquearía en silencio.
func TestPaginaSinScriptsEnLinea(t *testing.T) {
	datos, err := os.ReadFile(filepath.Join("..", "public", "index.html"))
	if err != nil {
		t.Fatalf("no se pudo leer index.html: %v", err)
	}
	etiquetas := regexp.MustCompile(`(?i)<script[^>]*>`).FindAllString(string(datos), -1)
	if len(etiquetas) == 0 {
		t.Fatal("index.html no tiene ningún script: la prueba ya no mira lo que debe")
	}
	for _, etiqueta := range etiquetas {
		if !strings.Contains(etiqueta, " src=") {
			t.Errorf("script en línea en index.html: %s", etiqueta)
		}
	}
	if regexp.MustCompile(`(?i)<[a-z][^>]*\son[a-z]+\s*=`).Match(datos) {
		t.Error("index.html tiene un manejador en línea (on…=)")
	}
}
