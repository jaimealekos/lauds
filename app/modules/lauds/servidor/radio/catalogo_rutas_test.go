package radio

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"lauds/modules/lauds/servidor/radio/catalogo"
)

// catalogoFalso levanta un Radio Browser de mentira que responde a las dos
// rutas que usan las rutas de catálogo.
func catalogoFalso(t *testing.T) *httptest.Server {
	t.Helper()
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/json/stations/search"):
			io.WriteString(w, `[{"stationuuid":"11111111-1111-1111-1111-111111111111",`+
				`"name":"Fórmula","url_resolved":"http://a.example/stream","favicon":"",`+
				`"homepage":"","tags":"","countrycode":"ES","codec":"MP3","bitrate":128,"hls":0,"votes":5}]`)
		case r.URL.Path == "/json/countries":
			io.WriteString(w, `[{"iso_3166_1":"ES","name":"España","stationcount":12}]`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(servidor.Close)
	return servidor
}

// TestCatalogoRutas comprueba que GET /api/radio/catalogo y
// /api/radio/catalogo/paises llegan al cliente inyectado y devuelven su JSON.
func TestCatalogoRutas(t *testing.T) {
	ent := nuevoEntorno(t, true)
	servidor := catalogoFalso(t)
	ent.rutas.catalogo = &catalogo.Cliente{
		HTTP:       servidor.Client(),
		Servidores: func() []string { return []string{servidor.URL} },
	}

	r := ent.pedir(peticion{metodo: http.MethodGet,
		ruta: "/api/radio/catalogo?nombre=formula&limite=10", cookie: ent.id})
	if r.estado != http.StatusOK {
		t.Fatalf("GET catalogo: %d %q", r.estado, r.cuerpo)
	}
	var emisoras []catalogo.Emisora
	if err := json.Unmarshal(r.cuerpo, &emisoras); err != nil {
		t.Fatalf("catálogo no es JSON: %v (%q)", err, r.cuerpo)
	}
	if len(emisoras) != 1 || emisoras[0].Nombre != "Fórmula" || emisoras[0].UUID == "" {
		t.Fatalf("emisoras = %+v", emisoras)
	}

	r = ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/radio/catalogo/paises", cookie: ent.id})
	if r.estado != http.StatusOK {
		t.Fatalf("GET catalogo/paises: %d %q", r.estado, r.cuerpo)
	}
	comprobarJSON(t, r, `[{"codigo":"ES","nombre":"España","emisoras":12}]`)
}

// Un «limite» mal formado da 400 con mensaje claro y sin llamar al catálogo.
func TestCatalogoLimiteInvalido(t *testing.T) {
	ent := nuevoEntorno(t, true)
	var llamadas int32
	ent.rutas.catalogo = &catalogo.Cliente{
		Servidores: func() []string {
			atomic.AddInt32(&llamadas, 1)
			return nil
		},
	}

	r := ent.pedir(peticion{metodo: http.MethodGet,
		ruta: "/api/radio/catalogo?nombre=x&limite=abc", cookie: ent.id})
	comprobarError(t, r, http.StatusBadRequest, "El límite tiene que ser un número entero")
	if got := atomic.LoadInt32(&llamadas); got != 0 {
		t.Errorf("se llamó al catálogo %d veces, se esperaban 0", got)
	}
}
