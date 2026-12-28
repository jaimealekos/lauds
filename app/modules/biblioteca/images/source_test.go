package images

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAddSourceRoutesPrefixedImages(t *testing.T) {
	st := newTestStore(t, t.TempDir(), t.TempDir(), []int{240})
	var seen []string
	source := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.Path)
		w.WriteHeader(299)
		_, _ = w.Write([]byte("propia"))
	})
	if err := st.AddSource("tmdb-", source); err != nil {
		t.Fatalf("AddSource: %v", err)
	}
	handler := st.Handler()

	for _, tc := range []struct {
		method string
		target string
	}{
		{http.MethodGet, "/img/240/tmdb-retrato.jpg"},
		{http.MethodHead, "/img/abc/tmdb-retrato.jpg"},
		{http.MethodGet, "/img/185/tmdb-../x.jpg"},
	} {
		req := httptest.NewRequest(tc.method, tc.target, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != 299 {
			t.Fatalf("%s %s: código %d, se esperaba el manejador propio", tc.method, tc.target, rec.Code)
		}
		if tc.method == http.MethodGet && rec.Body.String() != "propia" {
			t.Fatalf("%s: cuerpo %q", tc.target, rec.Body.String())
		}
	}
	if len(seen) != 3 {
		t.Fatalf("el manejador propio recibió %d peticiones, se esperaban 3", len(seen))
	}
	if seen[1] != "HEAD /img/abc/tmdb-retrato.jpg" {
		t.Errorf("segunda petición = %q", seen[1])
	}

	rec := getImage(handler, "/img/240/otra.jpg", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("ruta sin prefijo: código %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"error"`) {
		t.Errorf("ruta sin prefijo no respondió JSON de error: %q", rec.Body.String())
	}

}

func TestAddSourceRejectsEmptyPrefix(t *testing.T) {
	st := newTestStore(t, t.TempDir(), t.TempDir(), []int{240})
	err := st.AddSource("", http.NotFoundHandler())
	if err == nil {
		t.Fatal("AddSource con prefijo vacío debía dar error")
	}
	if !strings.Contains(err.Error(), "prefijo") {
		t.Errorf("error = %v; debería nombrar el prefijo", err)
	}
}

func TestAddSourceWithNilRemovesPrefix(t *testing.T) {
	st := newTestStore(t, t.TempDir(), t.TempDir(), []int{240})
	if err := st.AddSource("tmdb-", http.NotFoundHandler()); err != nil {
		t.Fatalf("AddSource: %v", err)
	}
	if err := st.AddSource("tmdb-", nil); err != nil {
		t.Fatalf("AddSource(nil): %v", err)
	}
	if _, ok := st.sourceHandler("/img/240/tmdb-x.jpg"); ok {
		t.Fatal("el prefijo debía quedar quitado")
	}
}
