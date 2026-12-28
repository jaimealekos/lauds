package cinephotos

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func serve(h http.Handler, method, target string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func errorMessage(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("respuesta no JSON: %v: %q", err, rec.Body.String())
	}
	return body["error"]
}

func TestHandlerServesPortraitAndConditional(t *testing.T) {
	dir := t.TempDir()
	photo := []byte{0xff, 0xd8, 0xff, 0xd9}
	if err := os.WriteFile(filepath.Join(dir, "retrato1.jpg"), photo, 0o644); err != nil {
		t.Fatal(err)
	}
	h := New(dir)

	rec := serve(h, http.MethodGet, "/img/185/tmdb-retrato1.jpg", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET retrato = %d: %s", rec.Code, rec.Body.String())
	}
	if !bytes.Equal(rec.Body.Bytes(), photo) {
		t.Fatal("el retrato no se sirvió tal cual")
	}
	if got := rec.Header().Get("Content-Type"); got != "image/jpeg" {
		t.Errorf("Content-Type = %q", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Errorf("Cache-Control = %q", got)
	}
	etag := rec.Header().Get("ETag")
	if etag == "" {
		t.Fatal("sin ETag")
	}

	head := serve(h, http.MethodHead, "/img/185/tmdb-retrato1.jpg", nil)
	if head.Code != http.StatusOK || head.Body.Len() != 0 {
		t.Errorf("HEAD = %d con %d bytes", head.Code, head.Body.Len())
	}
	if got := head.Header().Get("ETag"); got != etag {
		t.Errorf("ETag HEAD = %q, se esperaba %q", got, etag)
	}

	notModified := serve(h, http.MethodGet, "/img/185/tmdb-retrato1.jpg", map[string]string{"If-None-Match": etag})
	if notModified.Code != http.StatusNotModified {
		t.Errorf("If-None-Match = %d, se esperaba 304", notModified.Code)
	}

	method := serve(h, http.MethodPost, "/img/185/tmdb-retrato1.jpg", nil)
	if method.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST = %d, se esperaba 405", method.Code)
	}
	if msg := errorMessage(t, method); msg != "método no permitido: POST" {
		t.Errorf("mensaje POST = %q", msg)
	}
}

func TestHandlerMalformedAndMissingPortrait(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "retrato1.jpg"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := New(dir)
	for _, target := range []string{
		"/img/185/tmdb-../x.jpg",
		"/img/185/tmdb-a.b.jpg",
		"/img/185/tmdb-.jpg",
		"/img/185/tmdb-retrato1.png",
		"/img/0/tmdb-retrato1.jpg",
		"/img/-1/tmdb-retrato1.jpg",
		"/img/abc/tmdb-retrato1.jpg",
		"/img/185/tmdb-noexiste.jpg",
	} {
		rec := serve(h, http.MethodGet, target, nil)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: código %d, se esperaba 404", target, rec.Code)
			continue
		}
		if msg := errorMessage(t, rec); msg != "no hay retrato" {
			t.Errorf("%s: mensaje = %q", target, msg)
		}
		if !IsPortraitPath(target) {
			t.Errorf("%s: IsPortraitPath = false", target)
		}
	}

	noDir := serve(New(""), http.MethodGet, "/img/185/tmdb-retrato1.jpg", nil)
	if noDir.Code != http.StatusNotFound || errorMessage(t, noDir) != "no hay retrato" {
		t.Errorf("sin carpeta = %d: %s", noDir.Code, noDir.Body.String())
	}
	if IsPortraitPath("/img/185/otra.jpg") {
		t.Error("IsPortraitPath reconoció una ruta sin prefijo tmdb-")
	}
}
