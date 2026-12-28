package web

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"lauds/modules/lauds/servidor/fallo"
)

func TestEnrutadorBasico(t *testing.T) {
	e := NuevoEnrutador()
	llamadas := 0
	var capturado Params
	e.Registrar(http.MethodGet, "/api/playlists/:key/items", func(w http.ResponseWriter, r *http.Request, p Params) error {
		llamadas++
		capturado = p
		Enviar(w, http.StatusOK, []byte("ok"), nil)
		return nil
	})

	rr := httptest.NewRecorder()
	if !e.Atender(rr, httptest.NewRequest(http.MethodGet, "/api/playlists/12/items", nil)) {
		t.Fatalf("la ruta registrada debía atenderse")
	}
	if llamadas != 1 {
		t.Fatalf("llamadas = %d, se esperaba 1", llamadas)
	}
	if capturado["key"] != "12" {
		t.Fatalf("key = %q, se esperaba %q", capturado["key"], "12")
	}

	sinCasar := []struct {
		metodo  string
		destino string
	}{
		{http.MethodGet, "/api/playlists/12/items/x"},
		{http.MethodHead, "/api/playlists/12/items"},
		{http.MethodGet, "/api/otra"},
	}
	for _, caso := range sinCasar {
		rr := httptest.NewRecorder()
		if e.Atender(rr, httptest.NewRequest(caso.metodo, caso.destino, nil)) {
			t.Fatalf("%s %s no debía casar", caso.metodo, caso.destino)
		}
		if rr.Body.Len() != 0 {
			t.Fatalf("%s %s escribió cuerpo sin casar", caso.metodo, caso.destino)
		}
		if len(rr.Header()) != 0 {
			t.Fatalf("%s %s escribió cabeceras sin casar: %v", caso.metodo, caso.destino, rr.Header())
		}
		if rr.Code != http.StatusOK {
			t.Fatalf("%s %s llamó a WriteHeader sin casar: %d", caso.metodo, caso.destino, rr.Code)
		}
	}
}

func TestEnrutadorParametros(t *testing.T) {
	e := NuevoEnrutador()
	llamadas := 0
	var capturado Params
	e.Registrar(http.MethodGet, "/api/x/:key", func(w http.ResponseWriter, r *http.Request, p Params) error {
		llamadas++
		capturado = p
		return nil
	})

	casos := []struct {
		destino string
		key     string
	}{
		{"/api/x/%C3%B1", "ñ"},
		{"/api/x/a%2Fb", "a/b"},
	}
	for _, caso := range casos {
		rr := httptest.NewRecorder()
		if !e.Atender(rr, httptest.NewRequest(http.MethodGet, caso.destino, nil)) {
			t.Fatalf("%s debía atenderse", caso.destino)
		}
		if capturado["key"] != caso.key {
			t.Fatalf("%s: key = %q, se esperaba %q", caso.destino, capturado["key"], caso.key)
		}
	}

	// %FF no es UTF-8 válido y %E0%A4 tampoco; Go no deja llegar por HTTP una
	// secuencia mal formada como %E0%A4%A (la rechaza antes de enrutar), así que
	// el 400 «Ruta mal codificada» se prueba con las que sí llegan.
	antes := llamadas
	for _, destino := range []string{"/api/x/%FF", "/api/x/%E0%A4"} {
		rr := httptest.NewRecorder()
		if !e.Atender(rr, httptest.NewRequest(http.MethodGet, destino, nil)) {
			t.Fatalf("%s debía atenderse con 400", destino)
		}
		if rr.Code != http.StatusBadRequest || rr.Body.String() != `{"error":"Ruta mal codificada"}` {
			t.Fatalf("%s: respuesta = %d %q", destino, rr.Code, rr.Body.String())
		}
	}
	if llamadas != antes {
		t.Fatalf("el manejador no debía llamarse con una ruta mal codificada")
	}
}

func TestEnrutadorCabeceraXGB(t *testing.T) {
	e := NuevoEnrutador()
	llamadas := 0
	e.Registrar(http.MethodPost, "/api/mutar", func(w http.ResponseWriter, r *http.Request, p Params) error {
		llamadas++
		return nil
	})
	e.Registrar(http.MethodGet, "/api/leer", func(w http.ResponseWriter, r *http.Request, p Params) error {
		llamadas++
		return nil
	})
	e.Registrar(http.MethodHead, "/api/cabeza", func(w http.ResponseWriter, r *http.Request, p Params) error {
		llamadas++
		return nil
	})

	rr := httptest.NewRecorder()
	if !e.Atender(rr, httptest.NewRequest(http.MethodPost, "/api/mutar", nil)) {
		t.Fatalf("la ruta POST debía atenderse con 403")
	}
	if rr.Code != http.StatusForbidden || rr.Body.String() != `{"error":"Falta cabecera X-GB"}` {
		t.Fatalf("respuesta = %d %q", rr.Code, rr.Body.String())
	}
	if llamadas != 0 {
		t.Fatalf("el manejador no debía llamarse sin X-GB")
	}

	peticion := httptest.NewRequest(http.MethodPost, "/api/mutar", nil)
	peticion.Header.Set("X-GB", "1")
	if !e.Atender(httptest.NewRecorder(), peticion) {
		t.Fatalf("con X-GB: 1 debía atenderse")
	}
	if llamadas != 1 {
		t.Fatalf("llamadas = %d, se esperaba 1", llamadas)
	}

	if !e.Atender(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/leer", nil)) {
		t.Fatalf("un GET sin X-GB debía atenderse")
	}
	if llamadas != 2 {
		t.Fatalf("llamadas = %d, se esperaba 2", llamadas)
	}

	if !e.Atender(httptest.NewRecorder(), httptest.NewRequest(http.MethodHead, "/api/cabeza", nil)) {
		t.Fatalf("un HEAD sin X-GB debía atenderse")
	}
	if llamadas != 3 {
		t.Fatalf("llamadas = %d, se esperaba 3", llamadas)
	}

	if e.Atender(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/otra", nil)) {
		t.Fatalf("un POST a una ruta no registrada debía devolver false")
	}
}

func TestEnrutadorPrimeraGanaYError(t *testing.T) {
	e := NuevoEnrutador()
	usadas := make([]string, 0, 2)
	e.Registrar(http.MethodGet, "/api/x", func(w http.ResponseWriter, r *http.Request, p Params) error {
		usadas = append(usadas, "primera")
		return nil
	})
	e.Registrar(http.MethodGet, "/api/x", func(w http.ResponseWriter, r *http.Request, p Params) error {
		usadas = append(usadas, "segunda")
		return nil
	})
	e.Registrar(http.MethodGet, "/api/error", func(w http.ResponseWriter, r *http.Request, p Params) error {
		return fallo.Nuevo(http.StatusTeapot, "t")
	})

	if !e.Atender(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/x", nil)) {
		t.Fatalf("/api/x debía atenderse")
	}
	if len(usadas) != 1 || usadas[0] != "primera" {
		t.Fatalf("usadas = %v, debía ganar la primera", usadas)
	}

	rr := httptest.NewRecorder()
	if !e.Atender(rr, httptest.NewRequest(http.MethodGet, "/api/error", nil)) {
		t.Fatalf("/api/error debía atenderse")
	}
	if rr.Code != http.StatusTeapot || rr.Body.String() != `{"error":"t"}` {
		t.Fatalf("respuesta = %d %q", rr.Code, rr.Body.String())
	}
}
