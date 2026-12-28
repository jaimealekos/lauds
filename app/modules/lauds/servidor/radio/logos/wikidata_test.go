package logos

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

// TestWikidataLogos busca dos entidades y saca el P154 de una de ellas.
func TestWikidataLogos(t *testing.T) {
	var pedidos []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/w/api.php" {
			http.NotFound(w, r)
			return
		}
		accion := r.URL.Query().Get("action")
		pedidos = append(pedidos, accion)
		switch accion {
		case "wbsearchentities":
			if got := r.URL.Query().Get("search"); got != "Radio Falsa" {
				t.Errorf("search = %q, quería «Radio Falsa»", got)
			}
			io.WriteString(w, `{"search":[{"id":"Q1"},{"id":"Q2"}]}`)
		case "wbgetentities":
			if got := r.URL.Query().Get("ids"); got != "Q1|Q2" {
				t.Errorf("ids = %q, quería Q1|Q2", got)
			}
			io.WriteString(w, `{"entities":{
				"Q1":{"claims":{}},
				"Q2":{"claims":{"P154":[{"mainsnak":{"datavalue":{"value":"Logo de Radio.png"}}}]}}}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	w := &Wikidata{HTTP: srv.Client(), Base: srv.URL, Agente: "pruebas"}
	got, err := w.Logos(context.Background(), "Radio Falsa")
	if err != nil {
		t.Fatalf("Logos: %v", err)
	}
	quiero := []string{
		"https://commons.wikimedia.org/wiki/Special:FilePath/Logo_de_Radio.png?width=512",
	}
	if !reflect.DeepEqual(got, quiero) {
		t.Fatalf("Logos = %v, quiero %v", got, quiero)
	}
	if !reflect.DeepEqual(pedidos, []string{"wbsearchentities", "wbgetentities"}) {
		t.Errorf("peticiones = %v", pedidos)
	}
}

// TestWikidataSinResultados devuelve una lista vacía sin pedir entidades.
func TestWikidataSinResultados(t *testing.T) {
	pedidos := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pedidos++
		io.WriteString(w, `{"search":[]}`)
	}))
	defer srv.Close()

	w := &Wikidata{HTTP: srv.Client(), Base: srv.URL}
	got, err := w.Logos(context.Background(), "No Existe")
	if err != nil {
		t.Fatalf("Logos: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("Logos = %v, quería lista vacía", got)
	}
	if pedidos != 1 {
		t.Errorf("peticiones = %d, quería solo la búsqueda", pedidos)
	}
}

// TestWikidataRespuestaNoJSON devuelve un error que lo dice con claridad.
func TestWikidataRespuestaNoJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `<html>no es json</html>`)
	}))
	defer srv.Close()

	w := &Wikidata{HTTP: srv.Client(), Base: srv.URL}
	_, err := w.Logos(context.Background(), "Radio Falsa")
	if err == nil {
		t.Fatal("Logos no devolvió error con una respuesta que no es JSON")
	}
	if !strings.Contains(err.Error(), "Wikidata") || !strings.Contains(err.Error(), "JSON") {
		t.Fatalf("error = %q, quería mencionar Wikidata y JSON", err)
	}
}

// TestWikidataPruebaVariantesHastaCinco cubre que usa las variantes del
// nombre y se queda con cinco entidades.
func TestWikidataPruebaVariantesHastaCinco(t *testing.T) {
	var busquedas []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("action") {
		case "wbsearchentities":
			busqueda := r.URL.Query().Get("search")
			busquedas = append(busquedas, busqueda)
			if busqueda == "Cadena SER" {
				io.WriteString(w, `{"search":[{"id":"Q1"},{"id":"Q2"},{"id":"Q3"},{"id":"Q4"},{"id":"Q5"},{"id":"Q6"}]}`)
				return
			}
			io.WriteString(w, `{"search":[]}`)
		case "wbgetentities":
			if got := r.URL.Query().Get("ids"); got != "Q1|Q2|Q3|Q4|Q5" {
				t.Errorf("ids = %q, quería las cinco primeras", got)
			}
			io.WriteString(w, `{"entities":{}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	w := &Wikidata{HTTP: srv.Client(), Base: srv.URL}
	if _, err := w.Logos(context.Background(), "Cadena SER España"); err != nil {
		t.Fatalf("Logos: %v", err)
	}
	quiero := []string{"Cadena SER España", "Cadena SER"}
	if !reflect.DeepEqual(busquedas, quiero) {
		t.Errorf("búsquedas = %v, quería %v", busquedas, quiero)
	}
}

// TestWikidataUsaAgenteWikimedia cubre el User-Agent descriptivo por defecto.
func TestWikidataUsaAgenteWikimedia(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if agente := r.Header.Get("User-Agent"); agente != AgenteWikimedia {
			t.Errorf("User-Agent = %q, quería %q", agente, AgenteWikimedia)
		}
		io.WriteString(w, `{"search":[]}`)
	}))
	defer srv.Close()

	w := &Wikidata{HTTP: srv.Client(), Base: srv.URL}
	if _, err := w.Logos(context.Background(), "Radio Falsa"); err != nil {
		t.Fatalf("Logos: %v", err)
	}
}

// TestClientesWikimediaTienenPlazo cubre que las peticiones a Wikidata y
// Wikipedia llevan un plazo por petición.
func TestClientesWikimediaTienenPlazo(t *testing.T) {
	if got := (&Wikidata{}).cliente().Timeout; got != plazoPeticionWikimedia {
		t.Errorf("plazo de Wikidata = %v, quería %v", got, plazoPeticionWikimedia)
	}
	if got := (&Wikipedia{}).cliente().Timeout; got != plazoPeticionWikimedia {
		t.Errorf("plazo de Wikipedia = %v, quería %v", got, plazoPeticionWikimedia)
	}
}
