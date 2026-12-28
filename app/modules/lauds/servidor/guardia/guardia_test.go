package guardia

import (
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const (
	puertoPrueba    = 9123
	hostPrueba      = "127.0.0.1:9123"
	origenPrueba    = "http://127.0.0.1:9123"
	secretoPrueba   = "s3cr3t0-de-prueba"
	mensajeEsperado = "Acceso no autorizado: abre lauds desde su ventana"
	textoEsperado   = "Esta dirección solo se abre desde la ventana de lauds."
)

// espia hace de siguiente: apunta la petición que le llega y responde 200.
type espia struct {
	vistas []*http.Request
}

func (e *espia) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	e.vistas = append(e.vistas, r)
	w.WriteHeader(http.StatusOK)
}

// montar arma la guardia con el espía detrás.
func montar() (http.Handler, *espia) {
	e := &espia{}
	return Nuevo(puertoPrueba, secretoPrueba, e), e
}

// peticion crea una petición con el Host propio ya puesto.
func peticion(metodo, destino string) *http.Request {
	r := httptest.NewRequest(metodo, destino, nil)
	r.Host = hostPrueba
	return r
}

// conCookie añade la cookie de la guardia con el valor indicado.
func conCookie(r *http.Request, valor string) *http.Request {
	r.AddCookie(&http.Cookie{Name: NombreCookie, Value: valor})
	return r
}

// TestHostExacto comprueba el criterio 1: solo vale 127.0.0.1 con el puerto
// del arranque, aunque la cookie sea buena.
func TestHostExacto(t *testing.T) {
	for _, host := range []string{"localhost:9123", "127.0.0.1:9999", "ejemplo.com"} {
		manejador, espia := montar()
		r := conCookie(peticion("GET", "/"), secretoPrueba)
		r.Host = host
		rec := httptest.NewRecorder()
		manejador.ServeHTTP(rec, r)
		if rec.Code != http.StatusForbidden {
			t.Errorf("Host %q: estado %d, quería 403", host, rec.Code)
		}
		if len(espia.vistas) != 0 {
			t.Errorf("Host %q: llegó a siguiente", host)
		}
	}
}

// TestOrigin comprueba el criterio 2: un Origin ajeno corta; sin Origin o con
// el propio se pasa.
func TestOrigin(t *testing.T) {
	casos := []struct {
		nombre string
		origen string
		estado int
	}{
		{"ajeno", "http://evil.example", http.StatusForbidden},
		{"sin cabecera", "", http.StatusOK},
		{"propio", origenPrueba, http.StatusOK},
	}
	for _, caso := range casos {
		manejador, espia := montar()
		r := conCookie(peticion("GET", "/js/main.js"), secretoPrueba)
		if caso.origen != "" {
			r.Header.Set("Origin", caso.origen)
		}
		rec := httptest.NewRecorder()
		manejador.ServeHTTP(rec, r)
		if rec.Code != caso.estado {
			t.Errorf("%s: estado %d, quería %d", caso.nombre, rec.Code, caso.estado)
		}
		llego := len(espia.vistas) == 1
		if llego != (caso.estado == http.StatusOK) {
			t.Errorf("%s: llegó a siguiente = %v", caso.nombre, llego)
		}
	}
}

// TestSecretoEnLaQuery comprueba el criterio 3: el secreto bueno por GET deja
// una cookie y redirige con el resto de la consulta.
func TestSecretoEnLaQuery(t *testing.T) {
	for _, metodo := range []string{http.MethodGet, http.MethodHead} {
		manejador, espia := montar()
		rec := httptest.NewRecorder()
		manejador.ServeHTTP(rec, peticion(metodo, "/?app=windows&lauds_secreto="+secretoPrueba+"&idioma=es"))
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("%s: estado %d, quería 303", metodo, rec.Code)
		}
		if loc := rec.Header().Get("Location"); loc != "/?app=windows&idioma=es" {
			t.Errorf("%s: Location %q", metodo, loc)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
			t.Errorf("%s: Cache-Control %q", metodo, cc)
		}
		if crudo := rec.Header().Get("Set-Cookie"); strings.Contains(crudo, "Max-Age") {
			t.Errorf("%s: la cookie lleva Max-Age: %q", metodo, crudo)
		}
		cookies := rec.Result().Cookies()
		if len(cookies) != 1 {
			t.Fatalf("%s: cookies %v, quería una", metodo, cookies)
		}
		c := cookies[0]
		if c.Name != NombreCookie || c.Value != secretoPrueba {
			t.Errorf("%s: cookie %s=%q", metodo, c.Name, c.Value)
		}
		if !c.HttpOnly || c.Path != "/" || c.SameSite != http.SameSiteStrictMode {
			t.Errorf("%s: cookie %+v", metodo, c)
		}
		if c.MaxAge != 0 {
			t.Errorf("%s: MaxAge %d", metodo, c.MaxAge)
		}
		if len(espia.vistas) != 0 {
			t.Errorf("%s: llegó a siguiente", metodo)
		}
	}

	manejador, espia := montar()
	rec := httptest.NewRecorder()
	manejador.ServeHTTP(rec, peticion("GET", "/?lauds_secreto="+secretoPrueba))
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
		t.Errorf("sin más query: estado %d y Location %q", rec.Code, rec.Header().Get("Location"))
	}
	if len(espia.vistas) != 0 {
		t.Error("sin más query: llegó a siguiente")
	}
}

// TestSecretoVacio comprueba que un secreto vacío no deja pasar ni una cookie
// ni una query vacías.
func TestSecretoVacio(t *testing.T) {
	e := &espia{}
	manejador := Nuevo(puertoPrueba, "", e)

	for _, r := range []*http.Request{
		conCookie(peticion("GET", "/api/meta"), ""),
		peticion("GET", "/?lauds_secreto="),
	} {
		rec := httptest.NewRecorder()
		manejador.ServeHTTP(rec, r)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s: estado %d, quería 403", r.URL, rec.Code)
		}
	}
	if len(e.vistas) != 0 {
		t.Error("llegó a siguiente")
	}
}

// TestRutaDobleBarra comprueba que el 303 no se convierte en un Location
// protocolo-relativo que saque del origen.
func TestRutaDobleBarra(t *testing.T) {
	manejador, _ := montar()
	r := peticion("GET", "/?lauds_secreto="+secretoPrueba)
	r.URL.Path = "//evil.example/"
	r.URL.RawPath = ""
	rec := httptest.NewRecorder()
	manejador.ServeHTTP(rec, r)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("estado %d, quería 303", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "/evil.example/" {
		t.Errorf("Location = %q, se esperaba /evil.example/", loc)
	}
}

// TestSecretoInvalido comprueba el criterio 4: valor malo o método que no es
// GET ni HEAD dan 403 sin cookie.
func TestSecretoInvalido(t *testing.T) {
	casos := []struct{ nombre, metodo, destino string }{
		{"valor malo", http.MethodGet, "/?lauds_secreto=MALO"},
		{"POST", http.MethodPost, "/api/x?lauds_secreto=" + secretoPrueba},
	}
	for _, caso := range casos {
		manejador, espia := montar()
		rec := httptest.NewRecorder()
		manejador.ServeHTTP(rec, peticion(caso.metodo, caso.destino))
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s: estado %d, quería 403", caso.nombre, rec.Code)
		}
		if crudo := rec.Header().Get("Set-Cookie"); crudo != "" {
			t.Errorf("%s: Set-Cookie %q", caso.nombre, crudo)
		}
		if len(espia.vistas) != 0 {
			t.Errorf("%s: llegó a siguiente", caso.nombre)
		}
	}
}

// Test403SinCookie comprueba el criterio 5: el 403 es texto en la web y JSON
// con el mensaje literal en /api/.
func Test403SinCookie(t *testing.T) {
	manejador, espia := montar()
	rec := httptest.NewRecorder()
	manejador.ServeHTTP(rec, peticion("GET", "/"))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("estado %d, quería 403", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/plain; charset=utf-8" {
		t.Errorf("Content-Type %q", ct)
	}
	if cuerpo := rec.Body.String(); cuerpo != textoEsperado {
		t.Errorf("cuerpo %q", cuerpo)
	}

	rec = httptest.NewRecorder()
	manejador.ServeHTTP(rec, peticion("GET", "/api/meta"))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("/api/: estado %d, quería 403", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Errorf("/api/: Content-Type %q", ct)
	}
	if cuerpo := rec.Body.String(); cuerpo != `{"error":"`+mensajeEsperado+`"}` {
		t.Errorf("/api/: cuerpo %q", cuerpo)
	}
	if len(espia.vistas) != 0 {
		t.Error("llegó a siguiente")
	}
}

// TestConCookiePasa comprueba el criterio 6: con la cookie buena, API, web y
// audio llegan a siguiente con la petición intacta.
func TestConCookiePasa(t *testing.T) {
	casos := []struct{ metodo, destino string }{
		{"GET", "/api/meta"},
		{"GET", "/js/main.js"},
		{"GET", "/api/audio/x"},
		{"POST", "/api/x?a=1&b=2"},
	}
	for _, caso := range casos {
		manejador, espia := montar()
		r := conCookie(peticion(caso.metodo, caso.destino), secretoPrueba)
		rec := httptest.NewRecorder()
		manejador.ServeHTTP(rec, r)
		if rec.Code != http.StatusOK {
			t.Errorf("%s %s: estado %d", caso.metodo, caso.destino, rec.Code)
		}
		if len(espia.vistas) != 1 || espia.vistas[0] != r {
			t.Errorf("%s %s: siguiente vio %v", caso.metodo, caso.destino, espia.vistas)
		}
	}
}

// TestCookieAntigua comprueba el criterio 7: un valor que no es el del
// arranque da 403.
func TestCookieAntigua(t *testing.T) {
	manejador, espia := montar()
	rec := httptest.NewRecorder()
	manejador.ServeHTTP(rec, conCookie(peticion("GET", "/api/meta"), "secreto-de-otro-arranque"))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("estado %d, quería 403", rec.Code)
	}
	if len(espia.vistas) != 0 {
		t.Error("llegó a siguiente")
	}
}

// TestNuevoSecreto comprueba el criterio 8: 32 bytes en hexadecimal y distinto
// en cada llamada.
func TestNuevoSecreto(t *testing.T) {
	primero, err := NuevoSecreto()
	if err != nil {
		t.Fatalf("NuevoSecreto: %v", err)
	}
	if len(primero) != 64 {
		t.Fatalf("longitud %d, quería 64", len(primero))
	}
	if _, err := hex.DecodeString(primero); err != nil {
		t.Errorf("no es hexadecimal: %v", err)
	}
	segundo, err := NuevoSecreto()
	if err != nil {
		t.Fatalf("NuevoSecreto: %v", err)
	}
	if primero == segundo {
		t.Error("las dos llamadas dieron el mismo secreto")
	}
}
