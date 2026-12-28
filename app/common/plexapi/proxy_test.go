package plexapi

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestProxyForwardsAndSanitizes(t *testing.T) {
	const token = "TOKEN-SECRETO-123"
	rec := &recorder{}
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.add(r)
		w.Header().Set("Set-Cookie", "sesion=abc")
		w.Header().Set("X-Custom", "valor")
		w.Header().Set("X-Echo-Malicioso", "pre-"+token+"-post")
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, "segmentos")
	}))
	defer fake.Close()
	prefs := filepath.Join(t.TempDir(), "Preferences.xml")
	writePrefsFile(t, prefs, token)
	c, err := New(Options{
		BaseURL:   fake.URL,
		PrefsPath: prefs,
		ClientID:  "bibliotecario-nas",
		Logger:    log.New(io.Discard, "", 0),
	})
	if err != nil {
		t.Fatalf("New falló: %v", err)
	}
	handler := c.Proxy("/api/play/plex/")

	req := httptest.NewRequest(http.MethodGet, "/api/play/plex/s1/session/s1/base/index.m3u8?x=1", nil)
	req.Header.Set("Cookie", "a=b")
	req.Header.Set("Authorization", "Bearer x")
	req.Header.Set("Origin", "http://origen")
	req.Header.Set("Referer", "http://referencia")
	req.Header.Set("X-Forwarded-For", "1.2.3.4")
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("estado = %d; se esperaba 200: %s", rr.Code, rr.Body.String())
	}
	if rr.Body.String() != "segmentos" {
		t.Fatalf("cuerpo = %q; se esperaba %q", rr.Body.String(), "segmentos")
	}
	if got := rr.Header().Get("X-Custom"); got != "valor" {
		t.Fatalf("X-Custom = %q; se esperaba %q", got, "valor")
	}
	if got := rr.Header().Get("Set-Cookie"); got != "" {
		t.Fatalf("Set-Cookie = %q; no debía llegar al cliente", got)
	}
	if got := rr.Header().Get("X-Echo-Malicioso"); got != "" {
		t.Fatalf("X-Echo-Malicioso = %q; contenía el token y no debía llegar", got)
	}
	for key, values := range rr.Header() {
		if strings.Contains(key, token) || strings.Contains(strings.Join(values, " "), token) {
			t.Fatalf("cabecera de respuesta %q contiene el token: %v", key, values)
		}
	}
	if strings.Contains(rr.Body.String(), token) {
		t.Fatalf("cuerpo de respuesta contiene el token: %q", rr.Body.String())
	}

	reqs := rec.all()
	if len(reqs) != 1 {
		t.Fatalf("peticiones a Plex = %d; se esperaba 1", len(reqs))
	}
	got := reqs[0]
	if got.Method != http.MethodGet {
		t.Fatalf("método hacia Plex = %q; se esperaba GET", got.Method)
	}
	if got.Path != "/video/:/transcode/universal/session/s1/base/index.m3u8" {
		t.Fatalf("camino hacia Plex = %q", got.Path)
	}
	if got.RawQuery != "x=1" {
		t.Fatalf("consulta hacia Plex = %q; se esperaba %q", got.RawQuery, "x=1")
	}
	assertPlexHeaders(t, got.Header, token)
	for _, banned := range []string{"Cookie", "Authorization", "Origin", "Referer", "X-Forwarded-For"} {
		if value := got.Header.Get(banned); value != "" {
			t.Fatalf("cabecera %s hacia Plex = %q; no debía enviarse", banned, value)
		}
	}
}

func TestProxyRejectsMethodAndBadPaths(t *testing.T) {
	rec := &recorder{}
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.add(r)
		w.WriteHeader(http.StatusOK)
	}))
	defer fake.Close()
	prefs := filepath.Join(t.TempDir(), "Preferences.xml")
	writePrefsFile(t, prefs, "token")
	c, err := New(Options{
		BaseURL:   fake.URL,
		PrefsPath: prefs,
		ClientID:  "bibliotecario-nas",
		Logger:    log.New(io.Discard, "", 0),
	})
	if err != nil {
		t.Fatalf("New falló: %v", err)
	}
	handler := c.Proxy("/api/play/plex/")

	t.Run("POST devuelve 405", func(t *testing.T) {
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/api/play/plex/s1/session/s1/base/index.m3u8", nil))
		if rr.Code != http.StatusMethodNotAllowed {
			t.Fatalf("estado = %d; se esperaba 405", rr.Code)
		}
		if ct := rr.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
			t.Fatalf("Content-Type = %q; se esperaba JSON", ct)
		}
		var payload map[string]string
		if err := json.Unmarshal(rr.Body.Bytes(), &payload); err != nil {
			t.Fatalf("cuerpo no es JSON: %q: %v", rr.Body.String(), err)
		}
		if payload["error"] != "método no permitido" {
			t.Fatalf("error = %q; se esperaba %q", payload["error"], "método no permitido")
		}
	})

	badTargets := []string{
		"/api/play/plex/s1/session/../base/index.m3u8",
		"/api/play/plex//resto",
		"/api/play/plex/s1/",
		"/api/play/plex/s1",
	}
	for _, target := range badTargets {
		t.Run("404 "+target, func(t *testing.T) {
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, target, nil))
			if rr.Code != http.StatusNotFound {
				t.Fatalf("estado para %q = %d; se esperaba 404", target, rr.Code)
			}
			if ct := rr.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
				t.Fatalf("Content-Type = %q; se esperaba JSON", ct)
			}
			var payload map[string]string
			if err := json.Unmarshal(rr.Body.Bytes(), &payload); err != nil {
				t.Fatalf("cuerpo no es JSON: %q: %v", rr.Body.String(), err)
			}
			if payload["error"] == "" {
				t.Fatalf("respuesta 404 sin mensaje de error")
			}
		})
	}
	if got := rec.count(); got != 0 {
		t.Fatalf("peticiones a Plex = %d; se esperaba ninguna", got)
	}

	t.Run("HEAD permitido", func(t *testing.T) {
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, httptest.NewRequest(http.MethodHead, "/api/play/plex/s1/session/s1/base/index.m3u8", nil))
		if rr.Code != http.StatusOK {
			t.Fatalf("estado HEAD = %d; se esperaba 200", rr.Code)
		}
		reqs := rec.all()
		if len(reqs) != 1 || reqs[0].Method != http.MethodHead {
			t.Fatalf("peticiones tras HEAD = %+v; se esperaba un HEAD", reqs)
		}
	})
}

func TestProxyUnreachableReturns502WithoutToken(t *testing.T) {
	const token = "TOKEN-SECRETO-502"
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	baseURL := fake.URL
	fake.Close()
	prefs := filepath.Join(t.TempDir(), "Preferences.xml")
	writePrefsFile(t, prefs, token)
	var logBuf bytes.Buffer
	c, err := New(Options{
		BaseURL:   baseURL,
		PrefsPath: prefs,
		ClientID:  "bibliotecario-nas",
		Logger:    log.New(&logBuf, "", 0),
	})
	if err != nil {
		t.Fatalf("New falló: %v", err)
	}
	handler := c.Proxy("/api/play/plex/")

	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/play/plex/s1/base/index.m3u8", nil))
	if rr.Code != http.StatusBadGateway {
		t.Fatalf("estado = %d; se esperaba 502", rr.Code)
	}
	if ct := rr.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Fatalf("Content-Type = %q; se esperaba JSON", ct)
	}
	var payload map[string]string
	if err := json.Unmarshal(rr.Body.Bytes(), &payload); err != nil {
		t.Fatalf("cuerpo no es JSON: %q: %v", rr.Body.String(), err)
	}
	if !strings.Contains(payload["error"], "Plex no responde") {
		t.Fatalf("error = %q; se esperaba que empiece por «Plex no responde»", payload["error"])
	}
	if strings.Contains(rr.Body.String(), token) {
		t.Fatalf("la respuesta contiene el token: %q", rr.Body.String())
	}
	if strings.Contains(logBuf.String(), token) {
		t.Fatalf("el registro contiene el token: %q", logBuf.String())
	}
}

func TestProxy401InvalidatesToken(t *testing.T) {
	rec := &recorder{}
	prefs := filepath.Join(t.TempDir(), "Preferences.xml")
	writePrefsFile(t, prefs, "viejo")
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rec.add(r) == 1 {
			writePrefsFile(t, prefs, "nuevo")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer fake.Close()
	c, err := New(Options{BaseURL: fake.URL, PrefsPath: prefs, ClientID: "bibliotecario-nas", Logger: log.New(io.Discard, "", 0)})
	if err != nil {
		t.Fatalf("New falló: %v", err)
	}
	handler := c.Proxy("/api/play/plex/")
	for i, want := range []int{http.StatusUnauthorized, http.StatusOK} {
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/play/plex/s1/start.m3u8", nil))
		if rr.Code != want {
			t.Fatalf("petición %d: estado = %d; se esperaba %d", i+1, rr.Code, want)
		}
	}
	reqs := rec.all()
	if len(reqs) != 2 {
		t.Fatalf("peticiones a Plex = %d; se esperaban 2", len(reqs))
	}
	if got := reqs[1].Header.Get("X-Plex-Token"); got != "nuevo" {
		t.Fatalf("token tras el 401 = %q; se esperaba %q", got, "nuevo")
	}
}

func TestProxyRejectsOthersSessionTargets(t *testing.T) {
	rec := &recorder{}
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.add(r)
		w.WriteHeader(http.StatusOK)
	}))
	defer fake.Close()
	prefs := filepath.Join(t.TempDir(), "Preferences.xml")
	writePrefsFile(t, prefs, "token")
	c, err := New(Options{
		BaseURL:   fake.URL,
		PrefsPath: prefs,
		ClientID:  "bibliotecario-nas",
		Logger:    log.New(io.Discard, "", 0),
	})
	if err != nil {
		t.Fatalf("New falló: %v", err)
	}
	handler := c.Proxy("/api/play/plex/")

	forbidden := []string{
		"/api/play/plex/s1/stop?session=s1",
		"/api/play/plex/s1/session/s2/base/index.m3u8",
		"/api/play/plex/s1/start.m3u8?session=s2",
		"/api/play/plex/s1/start.m3u8?X-Plex-Session-Identifier=s2",
	}
	for _, target := range forbidden {
		t.Run("404 "+target, func(t *testing.T) {
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, target, nil))
			if rr.Code != http.StatusNotFound {
				t.Fatalf("estado para %q = %d; se esperaba 404", target, rr.Code)
			}
		})
	}
	t.Run("404 cabecera de otra sesión", func(t *testing.T) {
		rr := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/play/plex/s1/start.m3u8", nil)
		req.Header.Set("X-Plex-Session-Identifier", "s2")
		handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusNotFound {
			t.Fatalf("estado = %d; se esperaba 404", rr.Code)
		}
	})
	if got := rec.count(); got != 0 {
		t.Fatalf("peticiones a Plex = %d; se esperaba ninguna", got)
	}

	allowed := []string{
		"/api/play/plex/s1/start.m3u8?session=s1&X-Plex-Session-Identifier=s1",
		"/api/play/plex/s1/session/s1/base/index.m3u8",
	}
	for _, target := range allowed {
		t.Run("200 "+target, func(t *testing.T) {
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, target, nil))
			if rr.Code != http.StatusOK {
				t.Fatalf("estado para %q = %d; se esperaba 200", target, rr.Code)
			}
		})
	}
	if got := rec.count(); got != len(allowed) {
		t.Fatalf("peticiones a Plex = %d; se esperaban %d", got, len(allowed))
	}
}
