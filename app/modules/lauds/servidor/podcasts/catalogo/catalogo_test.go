package catalogo_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/podcasts/catalogo"
	"lauds/modules/lauds/servidor/version"
)

// leerTestdata carga una respuesta JSON de ejemplo.
func leerTestdata(t *testing.T, nombre string) []byte {
	t.Helper()
	datos, err := os.ReadFile(filepath.Join("testdata", nombre))
	if err != nil {
		t.Fatalf("no se pudo leer testdata/%s: %v", nombre, err)
	}
	return datos
}

// captura guarda lo que llegó al servidor de prueba.
type captura struct {
	camino string
	query  url.Values
	agente string
}

// servidorDePrueba arranca un servidor local que anota la petición y responde
// lo que haga atender. Nunca hay red real.
func servidorDePrueba(t *testing.T, atender func(w http.ResponseWriter, r *http.Request)) (*httptest.Server, *captura) {
	t.Helper()
	c := &captura{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.camino = r.URL.Path
		c.query = r.URL.Query()
		c.agente = r.Header.Get("User-Agent")
		atender(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv, c
}

// clientePara apunta un cliente al servidor local.
func clientePara(srv *httptest.Server) *catalogo.Cliente {
	return &catalogo.Cliente{BaseURL: srv.URL, HTTP: srv.Client()}
}

// comprobarFallo exige un *fallo.Error con ese estado y un texto contenido.
func comprobarFallo(t *testing.T, err error, estado int, contiene string) {
	t.Helper()
	var f *fallo.Error
	if !errors.As(err, &f) {
		t.Fatalf("error = %v, se esperaba *fallo.Error", err)
	}
	if f.Estado != estado {
		t.Errorf("estado = %d, se esperaba %d", f.Estado, estado)
	}
	if contiene != "" && !strings.Contains(f.Mensaje, contiene) {
		t.Errorf("mensaje = %q, se esperaba que contuviera %q", f.Mensaje, contiene)
	}
}

// TestBuscar cubre los parámetros exactos, la traducción de campos y que los
// resultados sin feedUrl se descartan.
func TestBuscar(t *testing.T) {
	srv, cap := servidorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(leerTestdata(t, "buscar.json"))
	})
	cliente := clientePara(srv)

	resultados, err := cliente.Buscar(context.Background(), "  ciencia  ", 10)
	if err != nil {
		t.Fatalf("Buscar devolvió error: %v", err)
	}
	if cap.camino != "/search" {
		t.Errorf("camino = %q, se esperaba /search", cap.camino)
	}
	esperados := map[string]string{
		"media": "podcast", "entity": "podcast", "term": "ciencia",
		"limit": "10", "country": "ES",
	}
	if len(cap.query) != len(esperados) {
		t.Errorf("parámetros = %v, se esperaban %d", cap.query, len(esperados))
	}
	for clave, valor := range esperados {
		if got := cap.query.Get(clave); got != valor {
			t.Errorf("%s = %q, se esperaba %q", clave, got, valor)
		}
	}
	if cap.agente != "lauds/"+version.Numero+" (podcasts)" {
		t.Errorf("User-Agent = %q, se esperaba el de por defecto", cap.agente)
	}

	if len(resultados) != 2 {
		t.Fatalf("resultados = %d, se esperaban 2 (uno sin feed se descarta)", len(resultados))
	}
	primero := resultados[0]
	if primero.AppleID != 111 || primero.Titulo != "Radio Futura" || primero.Autor != "Marta Ruiz" {
		t.Errorf("primero = %+v", primero)
	}
	if primero.Portada != "https://radio.example.com/600.jpg" || primero.Feed != "https://radio.example.com/feed.xml" {
		t.Errorf("portada/feed = %q/%q", primero.Portada, primero.Feed)
	}
	if !reflect.DeepEqual(primero.Generos, []string{"Tecnología", "Ciencia"}) {
		t.Errorf("géneros = %v", primero.Generos)
	}
	if resultados[1].AppleID != 333 {
		t.Errorf("segundo = %+v", resultados[1])
	}
}

// TestBuscarLimite cubre el valor por defecto y el tope.
func TestBuscarLimite(t *testing.T) {
	casos := []struct {
		limite   int
		esperado string
	}{{0, "50"}, {-3, "50"}, {5, "5"}, {500, "200"}}

	for _, caso := range casos {
		srv, cap := servidorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(`{"results":[]}`))
		})
		cliente := clientePara(srv)
		if _, err := cliente.Buscar(context.Background(), "x", caso.limite); err != nil {
			t.Fatalf("limite %d: %v", caso.limite, err)
		}
		if got := cap.query.Get("limit"); got != caso.esperado {
			t.Errorf("limite %d: limit = %q, se esperaba %q", caso.limite, got, caso.esperado)
		}
	}
}

// TestBuscarVacio cubre un término vacío: 400 sin llamar a Apple.
func TestBuscarVacio(t *testing.T) {
	llamadas := 0
	srv, _ := servidorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		llamadas++
		w.Write([]byte(`{"results":[]}`))
	})
	cliente := clientePara(srv)

	for _, termino := range []string{"", "   ", "\t"} {
		_, err := cliente.Buscar(context.Background(), termino, 0)
		comprobarFallo(t, err, 400, "Escribe qué podcast buscas")
	}
	if llamadas != 0 {
		t.Errorf("se hicieron %d peticiones, se esperaban 0", llamadas)
	}
}

// TestPorAppleID cubre lookup y la traducción a un solo resultado.
func TestPorAppleID(t *testing.T) {
	srv, cap := servidorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write(leerTestdata(t, "lookup.json"))
	})
	cliente := clientePara(srv)

	resultado, err := cliente.PorAppleID(context.Background(), 111)
	if err != nil {
		t.Fatalf("PorAppleID devolvió error: %v", err)
	}
	if cap.camino != "/lookup" || cap.query.Get("id") != "111" {
		t.Errorf("camino/id = %q/%q", cap.camino, cap.query.Get("id"))
	}
	if resultado.AppleID != 111 || resultado.Feed != "https://radio.example.com/feed.xml" {
		t.Errorf("resultado = %+v", resultado)
	}
}

// TestPorAppleIDNoEsta cubre que sin resultados (o sin feed) es un 404.
func TestPorAppleIDNoEsta(t *testing.T) {
	srv, _ := servidorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"results":[]}`))
	})
	cliente := clientePara(srv)

	_, err := cliente.PorAppleID(context.Background(), 999)
	comprobarFallo(t, err, 404, "Ese podcast no está en Apple Podcasts")
}

// TestPorAppleIDInvalido cubre un id que no es válido sin llamar a Apple.
func TestPorAppleIDInvalido(t *testing.T) {
	llamadas := 0
	srv, _ := servidorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		llamadas++
		w.Write([]byte(`{"results":[]}`))
	})
	cliente := clientePara(srv)

	for _, id := range []int64{0, -1} {
		_, err := cliente.PorAppleID(context.Background(), id)
		comprobarFallo(t, err, 400, "El id de Apple no es válido")
	}
	if llamadas != 0 {
		t.Errorf("se hicieron %d peticiones, se esperaban 0", llamadas)
	}
}

// TestCatalogoCaido cubre un 5xx y un JSON roto: 502 en castellano.
func TestCatalogoCaido(t *testing.T) {
	caido, _ := servidorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	cliente := clientePara(caido)
	_, err := cliente.Buscar(context.Background(), "x", 0)
	comprobarFallo(t, err, 502, "Apple Podcasts respondió 500")

	roto, _ := servidorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("no es json["))
	})
	cliente = clientePara(roto)
	_, err = cliente.Buscar(context.Background(), "x", 0)
	comprobarFallo(t, err, 502, "no es JSON")
}

// transporteCaptura anota la URL de la petición y devuelve un sobre vacío.
type transporteCaptura struct{ url *url.URL }

func (t *transporteCaptura) RoundTrip(peticion *http.Request) (*http.Response, error) {
	t.url = peticion.URL
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(`{"results":[]}`)),
	}, nil
}

// TestBasePorDefecto cubre que sin BaseURL el cliente apunta a Apple, sin red
// real (el transporte intercepta la petición).
func TestBasePorDefecto(t *testing.T) {
	transporte := &transporteCaptura{}
	cliente := &catalogo.Cliente{HTTP: &http.Client{Transport: transporte}}

	if _, err := cliente.Buscar(context.Background(), "ciencia", 0); err != nil {
		t.Fatalf("Buscar devolvió error: %v", err)
	}
	if transporte.url == nil {
		t.Fatal("no se hizo ninguna petición")
	}
	if transporte.url.Scheme != "https" || transporte.url.Host != "itunes.apple.com" || transporte.url.Path != "/search" {
		t.Errorf("URL = %s, se esperaba https://itunes.apple.com/search", transporte.url)
	}
}
