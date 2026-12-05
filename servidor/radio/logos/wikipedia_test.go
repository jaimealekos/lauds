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

// TestWikipediaDosIdiomas cubre que se piden las dos Wikipedias, que se
// devuelven sus imágenes y sus entidades, y que va el User-Agent de Wikimedia.
func TestWikipediaDosIdiomas(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if agente := r.Header.Get("User-Agent"); agente != AgenteWikimedia {
			t.Errorf("User-Agent = %q, quería %q", agente, AgenteWikimedia)
		}
		if got := r.URL.Query().Get("gsrsearch"); got != "Radio Falsa radio" {
			t.Errorf("gsrsearch = %q", got)
		}
		if got := r.URL.Query().Get("gsrlimit"); got != "3" {
			t.Errorf("gsrlimit = %q", got)
		}
		if got := r.URL.Query().Get("prop"); got != "pageimages|pageprops" {
			t.Errorf("prop = %q", got)
		}
		switch r.URL.Path {
		case "/es/w/api.php":
			io.WriteString(w, `{"query":{"pages":{"1":{"original":{"source":"https://es.example/logo.png"},`+
				`"pageprops":{"wikibase_item":"Q10"}}}}}`)
		case "/en/w/api.php":
			io.WriteString(w, `{"query":{"pages":{"2":{"original":{"source":"https://en.example/logo.png"},`+
				`"pageprops":{"wikibase_item":"Q20"}}}}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	w := &Wikipedia{HTTP: srv.Client(), Base: srv.URL}
	direcciones, entidades, err := w.Logos(context.Background(), "Radio Falsa")
	if err != nil {
		t.Fatalf("Logos: %v", err)
	}
	quieroDirecciones := []string{"https://es.example/logo.png", "https://en.example/logo.png"}
	if !reflect.DeepEqual(direcciones, quieroDirecciones) {
		t.Errorf("direcciones = %v, quería %v", direcciones, quieroDirecciones)
	}
	quieroEntidades := []string{"Q10", "Q20"}
	if !reflect.DeepEqual(entidades, quieroEntidades) {
		t.Errorf("entidades = %v, quería %v", entidades, quieroEntidades)
	}
}

// TestWikipediaUnIdiomaFalla cubre que si una Wikipedia falla, la otra sigue.
func TestWikipediaUnIdiomaFalla(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/en/w/api.php" {
			http.Error(w, "caída", http.StatusInternalServerError)
			return
		}
		io.WriteString(w, `{"query":{"pages":{"1":{"original":{"source":"https://es.example/logo.png"}}}}}`)
	}))
	defer srv.Close()

	w := &Wikipedia{HTTP: srv.Client(), Base: srv.URL}
	direcciones, _, err := w.Logos(context.Background(), "Radio Falsa")
	if err != nil {
		t.Fatalf("Logos con una Wikipedia caída: %v", err)
	}
	if len(direcciones) != 1 || direcciones[0] != "https://es.example/logo.png" {
		t.Fatalf("direcciones = %v, quería la de la Wikipedia que funciona", direcciones)
	}
}

// TestWikipediaDosIdiomasFallan devuelve error si no queda ninguna.
func TestWikipediaDosIdiomasFallan(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "caída", http.StatusInternalServerError)
	}))
	defer srv.Close()

	w := &Wikipedia{HTTP: srv.Client(), Base: srv.URL}
	_, _, err := w.Logos(context.Background(), "Radio Falsa")
	if err == nil {
		t.Fatal("Logos no devolvió error con las dos Wikipedias caídas")
	}
	if !strings.Contains(err.Error(), "Wikipedia") {
		t.Errorf("error = %q, quería mencionar Wikipedia", err)
	}
}
