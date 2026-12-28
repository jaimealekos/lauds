package server

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lauds/core/configfile"
	"lauds/core/events"
	"lauds/core/host"
	"lauds/core/i18n"
	"lauds/core/registry"
)

const (
	testRemoteLocal  = "127.0.0.1:12345"
	testRemotePublic = "203.0.113.5:12345"
	jsonContentType  = "application/json; charset=utf-8"
)

type testModule struct {
	info    host.Info
	prepare func(ctx context.Context, h *host.Host) error
	mount   func(r *host.Router)
	start   func(ctx context.Context) error
	stop    func(ctx context.Context) error
}

func (m *testModule) Info() host.Info { return m.info }
func (m *testModule) Prepare(ctx context.Context, h *host.Host) error {
	if m.prepare != nil {
		return m.prepare(ctx, h)
	}
	return nil
}
func (m *testModule) Mount(r *host.Router) {
	if m.mount != nil {
		m.mount(r)
	}
}
func (m *testModule) Start(ctx context.Context) error {
	if m.start != nil {
		return m.start(ctx)
	}
	return nil
}
func (m *testModule) Stop(ctx context.Context) error {
	if m.stop != nil {
		return m.stop(ctx)
	}
	return nil
}

func newModule(id string, provides, requires []string) *testModule {
	return &testModule{info: host.Info{ID: id, Name: id, Provides: provides, Requires: requires}}
}

func testConfig(t *testing.T, disabled ...string) *configfile.File {
	t.Helper()
	return &configfile.File{
		Core: configfile.Core{
			Listen:          ":8097",
			TrustedNetworks: []string{"127.0.0.0/8", "100.64.0.0/10"},
			DataDir:         t.TempDir(),
			TmpDir:          t.TempDir(),
			WebDir:          t.TempDir(),
		},
		Modules:  map[string]json.RawMessage{},
		Disabled: disabled,
	}
}

func newRegistry(t *testing.T, cfg *configfile.File, bus *events.Bus, logBuf *bytes.Buffer) *registry.Registry {
	t.Helper()
	logger := log.New(io.Discard, "", 0)
	if logBuf != nil {
		logger = log.New(logBuf, "", 0)
	}
	opts := registry.Options{Config: cfg, Bus: bus, Logger: logger}
	return registry.New(opts)
}

func newServer(t *testing.T, cfg *configfile.File, r *registry.Registry, bus *events.Bus, catalog *i18n.Catalog) *Server {
	t.Helper()
	srv, err := New(Options{
		Config:   cfg,
		Registry: r,
		Bus:      bus,
		I18n:     catalog,
		Logger:   log.New(io.Discard, "", 0),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return srv
}

func doRequest(handler http.Handler, method, target, body, remote string) *httptest.ResponseRecorder {
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, reader)
	req.RemoteAddr = remote
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func decodeCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("respuesta no JSON: %q: %v", rec.Body.String(), err)
	}
	if body.Error == "" {
		t.Fatalf("respuesta sin campo error: %q", rec.Body.String())
	}
	return body.Code
}

func statusesByModule(r *registry.Registry) map[string]host.Status {
	out := make(map[string]host.Status)
	for _, status := range r.Statuses() {
		out[status.Module] = status
	}
	return out
}

func TestFailedModulesServe503AndHealthyModuleServes(t *testing.T) {
	cfg := testConfig(t)
	bus := events.NewBus(log.New(io.Discard, "", 0))
	r := newRegistry(t, cfg, bus, nil)

	a := newModule("a", []string{"a.x"}, nil)
	a.prepare = func(context.Context, *host.Host) error { return errors.New("fallo de prueba") }
	a.mount = func(router *host.Router) {
		router.Handle("GET /ping", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))
	}
	b := newModule("b", nil, []string{"a.x"})
	b.mount = func(router *host.Router) {
		router.Handle("GET /ping", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))
	}
	c := newModule("c", nil, nil)
	c.mount = func(router *host.Router) {
		router.Handle("GET /ping", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("c"))
		}))
	}
	for _, m := range []host.Module{a, b, c} {
		if err := r.Register(m); err != nil {
			t.Fatalf("Register: %v", err)
		}
	}
	if err := r.Prepare(context.Background()); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	srv := newServer(t, cfg, r, bus, nil)
	if err := r.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	statuses := statusesByModule(r)
	if statuses["a"].Phase != host.PhaseFailed || statuses["b"].Phase != host.PhaseFailed {
		t.Errorf("a=%s b=%s; se esperaban failed", statuses["a"].Phase, statuses["b"].Phase)
	}
	if !strings.Contains(statuses["b"].Reason, "falta el servicio a.x") {
		t.Errorf("motivo de b = %q", statuses["b"].Reason)
	}
	if statuses["c"].Phase != host.PhaseActive {
		t.Errorf("c=%s; se esperaba active", statuses["c"].Phase)
	}

	for _, tc := range []struct {
		path string
		code int
	}{
		{"/api/a/ping", http.StatusServiceUnavailable},
		{"/api/b/ping", http.StatusServiceUnavailable},
		{"/api/c/ping", http.StatusOK},
	} {
		rec := doRequest(srv.Handler(), http.MethodGet, tc.path, "", testRemoteLocal)
		if rec.Code != tc.code {
			t.Errorf("%s: código %d, se esperaba %d (%s)", tc.path, rec.Code, tc.code, rec.Body.String())
		}
		if tc.code == http.StatusServiceUnavailable {
			if code := decodeCode(t, rec); code != "core.module_unavailable" {
				t.Errorf("%s: code = %q, se esperaba core.module_unavailable", tc.path, code)
			}
		}
	}
	if body := doRequest(srv.Handler(), http.MethodGet, "/api/c/ping", "", testRemoteLocal).Body.String(); body != "c" {
		t.Errorf("respuesta de c = %q", body)
	}
}

func TestPanicInModuleHandlerDegradesModuleAndServerKeepsServing(t *testing.T) {
	cfg := testConfig(t)
	bus := events.NewBus(log.New(io.Discard, "", 0))
	r := newRegistry(t, cfg, bus, nil)
	c := newModule("c", nil, nil)
	c.mount = func(router *host.Router) {
		router.Handle("GET /boom", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			panic("explosión de prueba")
		}))
		router.Handle("GET /ok", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("ok"))
		}))
	}
	if err := r.Register(c); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := r.Prepare(context.Background()); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	srv := newServer(t, cfg, r, bus, nil)
	if err := r.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}

	rec := doRequest(srv.Handler(), http.MethodGet, "/api/c/boom", "", testRemoteLocal)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("pánico: código %d, se esperaba 500", rec.Code)
	}
	if code := decodeCode(t, rec); code != "core.internal_error" {
		t.Errorf("pánico: code = %q, se esperaba core.internal_error", code)
	}
	statuses := statusesByModule(r)
	if statuses["c"].Phase != host.PhaseDegraded {
		t.Errorf("c=%s tras pánico; se esperaba degraded", statuses["c"].Phase)
	}
	rec = doRequest(srv.Handler(), http.MethodGet, "/api/c/ok", "", testRemoteLocal)
	if rec.Code != http.StatusOK || rec.Body.String() != "ok" {
		t.Errorf("tras el pánico el servidor no sigue sirviendo: %d %q", rec.Code, rec.Body.String())
	}
}

func TestDisabledModuleRouteServes503(t *testing.T) {
	cfg := testConfig(t, "c")
	bus := events.NewBus(log.New(io.Discard, "", 0))
	r := newRegistry(t, cfg, bus, nil)
	c := newModule("c", nil, nil)
	c.mount = func(router *host.Router) {
		router.Handle("GET /ping", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))
	}
	if err := r.Register(c); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := r.Prepare(context.Background()); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	srv := newServer(t, cfg, r, bus, nil)
	rec := doRequest(srv.Handler(), http.MethodGet, "/api/c/ping", "", testRemoteLocal)
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("ruta de módulo apagado: código %d, se esperaba 503", rec.Code)
	}
	if code := decodeCode(t, rec); code != "core.module_unavailable" {
		t.Errorf("code = %q, se esperaba core.module_unavailable", code)
	}
}

func TestAccessControlAndOriginPolicy(t *testing.T) {
	cfg := testConfig(t)
	bus := events.NewBus(log.New(io.Discard, "", 0))
	r := newRegistry(t, cfg, bus, nil)
	srv := newServer(t, cfg, r, bus, nil)

	rec := doRequest(srv.Handler(), http.MethodGet, "/api/core/status", "", testRemotePublic)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("IP fuera de las redes: código %d, se esperaba 403", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "acceso solo desde la red local o la tailnet") {
		t.Errorf("mensaje = %q", rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != jsonContentType {
		t.Errorf("Content-Type = %q", ct)
	}
	if rec := doRequest(srv.Handler(), http.MethodGet, "/api/core/status", "", testRemoteLocal); rec.Code != http.StatusOK {
		t.Errorf("IP local: código %d, se esperaba 200", rec.Code)
	}

	send := func(method, host string, headers map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/api/nada", nil)
		req.RemoteAddr = testRemoteLocal
		if host != "" {
			req.Host = host
		}
		for key, value := range headers {
			req.Header.Set(key, value)
		}
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		return rec
	}
	modifying := []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}
	for _, method := range modifying {
		rec := send(method, "", map[string]string{"Sec-Fetch-Site": "cross-site"})
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s con Sec-Fetch-Site cross-site: código %d, se esperaba 403", method, rec.Code)
		}
		rec = send(method, "bibliotecario.local:8097", map[string]string{"Origin": "http://evil.example"})
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s con Origin ajeno: código %d, se esperaba 403", method, rec.Code)
		}
		rec = send(method, "bibliotecario.local", map[string]string{"Origin": "http://bibliotecario.local:8097"})
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s con Origin de otro puerto: código %d, se esperaba 403", method, rec.Code)
		}
		rec = send(method, "", nil)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s sin Origin: código %d, se esperaba 404", method, rec.Code)
		}
		rec = send(method, "bibliotecario.local:8097", map[string]string{"Origin": "http://bibliotecario.local:8097"})
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s con Origin coincidente: código %d, se esperaba 404", method, rec.Code)
		}
		rec = send(method, "nas:8097", map[string]string{"Origin": "http://127.0.0.1:51234"})
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s con Origin de loopback (pasarela de escritorio): código %d, se esperaba 404", method, rec.Code)
		}
		rec = send(method, "127.0.0.1:8097", map[string]string{"Origin": "https://nas.example.ts.net:9443", "Sec-Fetch-Site": "same-origin"})
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s same-origin tras un proxy que cambia Host: código %d, se esperaba 404", method, rec.Code)
		}
		rec = send(method, "", map[string]string{"Sec-Fetch-Site": "same-origin"})
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s con Sec-Fetch-Site same-origin: código %d, se esperaba 404", method, rec.Code)
		}
	}
	rec = send(http.MethodGet, "", map[string]string{"Sec-Fetch-Site": "cross-site"})
	if rec.Code != http.StatusNotFound {
		t.Errorf("GET con Sec-Fetch-Site cross-site: código %d, se esperaba 404", rec.Code)
	}
}

func TestOwnListener(t *testing.T) {
	cfg := testConfig(t)
	cfg.Core.LegacyListeners = []configfile.LegacyListener{{Listen: ":32500", Module: "lauds"}}
	bus := events.NewBus(log.New(io.Discard, "", 0))
	r := newRegistry(t, cfg, bus, nil)
	lauds := newModule("lauds", nil, nil)
	lauds.mount = func(router *host.Router) {
		router.HandleOwnListener("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("app propia"))
		}))
	}
	if err := r.Register(lauds); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := r.Prepare(context.Background()); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	srv := newServer(t, cfg, r, bus, nil)
	if err := r.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}

	legacy, err := srv.LegacyHandler("lauds")
	if err != nil {
		t.Fatalf("LegacyHandler: %v", err)
	}
	rec := doRequest(legacy, http.MethodGet, "/", "", testRemoteLocal)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/lauds/" {
		t.Errorf("escucha heredada /: %d Location=%q; se esperaba 302 a /lauds/", rec.Code, rec.Header().Get("Location"))
	}
	rec = doRequest(legacy, http.MethodGet, "/?x=1", "", testRemoteLocal)
	if rec.Header().Get("Location") != "/lauds/?x=1" {
		t.Errorf("escucha heredada /?x=1: Location=%q", rec.Header().Get("Location"))
	}
	rec = doRequest(legacy, http.MethodGet, "/api/viejo", "", testRemoteLocal)
	if rec.Code != http.StatusOK || rec.Body.String() != "app propia" {
		t.Errorf("escucha heredada, API antigua por la ruta propia: %d %q", rec.Code, rec.Body.String())
	}
	if rec := doRequest(srv.Handler(), http.MethodGet, "/", "", testRemoteLocal); rec.Code != http.StatusNotFound {
		t.Errorf("la ruta propia no debe servirse en la escucha principal: código %d", rec.Code)
	}
}

func TestOwnListenerWithoutLegacyListenerIsNotServed(t *testing.T) {
	cfg := testConfig(t)
	bus := events.NewBus(log.New(io.Discard, "", 0))
	var logBuf bytes.Buffer
	r := newRegistry(t, cfg, bus, &logBuf)
	m := newModule("m", nil, nil)
	m.mount = func(router *host.Router) {
		router.HandleOwnListener("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("no debe verse"))
		}))
	}
	if err := r.Register(m); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := r.Prepare(context.Background()); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	srv := newServer(t, cfg, r, bus, nil)
	if err := r.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	rec := doRequest(srv.Handler(), http.MethodGet, "/", "", testRemoteLocal)
	if rec.Code != http.StatusNotFound {
		t.Errorf("ruta sin escucha heredada: código %d, se esperaba 404", rec.Code)
	}
	if !strings.Contains(logBuf.String(), "HandleOwnListener") {
		t.Errorf("no se registró el aviso: %q", logBuf.String())
	}
}

func createI18nCatalog(t *testing.T) *i18n.Catalog {
	t.Helper()
	web := t.TempDir()
	dir := filepath.Join(web, "core", "i18n")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	languages := `[{"code":"es","name":"Español","dir":"ltr","version":"1.0.0"},{"code":"en","name":"English","dir":"ltr","version":"1.0.0"}]`
	if err := os.WriteFile(filepath.Join(dir, "languages.json"), []byte(languages), 0o644); err != nil {
		t.Fatalf("languages.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "es.json"), []byte(`{"core.title":"Hola"}`), 0o644); err != nil {
		t.Fatalf("es.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "en.json"), []byte(`{"core.title":"Hello"}`), 0o644); err != nil {
		t.Fatalf("en.json: %v", err)
	}
	cat, err := i18n.Load(web, "", []string{"core"})
	if err != nil {
		t.Fatalf("i18n.Load: %v", err)
	}
	return cat
}

func TestSettingsPersistAndValidateLanguage(t *testing.T) {
	cfg := testConfig(t)
	bus := events.NewBus(log.New(io.Discard, "", 0))
	cat := createI18nCatalog(t)
	r := newRegistry(t, cfg, bus, nil)
	srv := newServer(t, cfg, r, bus, cat)

	rec := doRequest(srv.Handler(), http.MethodPut, "/api/core/settings", `{"language":"es"}`, testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT settings: código %d (%s)", rec.Code, rec.Body.String())
	}
	var saved settings
	if err := json.Unmarshal(rec.Body.Bytes(), &saved); err != nil {
		t.Fatalf("respuesta JSON: %v", err)
	}
	if saved.Language != "es" {
		t.Errorf("guardaado = %+v", saved)
	}
	path := filepath.Join(cfg.Core.DataDir, "core", "settings.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("no se guardó %s: %v", path, err)
	}
	if !strings.Contains(string(data), `"language": "es"`) {
		t.Errorf("contenido de %s = %q", path, data)
	}
	rec = doRequest(srv.Handler(), http.MethodGet, "/api/core/settings", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET settings: código %d", rec.Code)
	}
	var loaded settings
	if err := json.Unmarshal(rec.Body.Bytes(), &loaded); err != nil {
		t.Fatalf("GET JSON: %v", err)
	}
	if loaded.Language != "es" {
		t.Errorf("GET settings = %+v, se esperaba es", loaded)
	}
	rec = doRequest(srv.Handler(), http.MethodPut, "/api/core/settings", `{"language":"xx"}`, testRemoteLocal)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("idioma inexistente: código %d, se esperaba 400", rec.Code)
	}
	if code := decodeCode(t, rec); code != "core.settings.unknown_language" {
		t.Errorf("idioma inexistente: code = %q", code)
	}
}

func TestI18nRoutes(t *testing.T) {
	cfg := testConfig(t)
	bus := events.NewBus(log.New(io.Discard, "", 0))
	cat := createI18nCatalog(t)
	r := newRegistry(t, cfg, bus, nil)
	srv := newServer(t, cfg, r, bus, cat)

	rec := doRequest(srv.Handler(), http.MethodGet, "/api/core/i18n", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET i18n: código %d", rec.Code)
	}
	var langs []i18n.Language
	if err := json.Unmarshal(rec.Body.Bytes(), &langs); err != nil {
		t.Fatalf("idiomas JSON: %v", err)
	}
	if len(langs) != 2 {
		t.Errorf("idiomas = %v; se esperaban es y en", langs)
	}
	rec = doRequest(srv.Handler(), http.MethodGet, "/api/core/i18n/es/core", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET textos: código %d", rec.Code)
	}
	etag := rec.Header().Get("ETag")
	if etag == "" {
		t.Error("falta ETag en los textos")
	}
	req := httptest.NewRequest(http.MethodGet, "/api/core/i18n/es/core", nil)
	req.RemoteAddr = testRemoteLocal
	req.Header.Set("If-None-Match", etag)
	rec2 := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec2, req)
	if rec2.Code != http.StatusNotModified {
		t.Errorf("with If-None-Match: código %d, se esperaba 304", rec2.Code)
	}
	rec = doRequest(srv.Handler(), http.MethodGet, "/api/core/i18n/zz/core", "", testRemoteLocal)
	if rec.Code != http.StatusNotFound || decodeCode(t, rec) != "core.i18n.unknown_language" {
		t.Errorf("idioma desconocido: código %d", rec.Code)
	}
	rec = doRequest(srv.Handler(), http.MethodPost, "/api/core/i18n/reload", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Errorf("reload: código %d (%s)", rec.Code, rec.Body.String())
	}
}

func TestStatusFragmentsMergeInCoreStatus(t *testing.T) {
	cfg := testConfig(t)
	bus := events.NewBus(log.New(io.Discard, "", 0))
	r := newRegistry(t, cfg, bus, nil)
	a := newModule("a", nil, nil)
	a.prepare = func(_ context.Context, h *host.Host) error {
		h.StatusFragment("catalog", func(context.Context) any { return map[string]any{"loaded": true} })
		return nil
	}
	b := newModule("b", nil, nil)
	b.prepare = func(_ context.Context, h *host.Host) error {
		h.StatusFragment("workers.compression", func(context.Context) any { return "ok" })
		return nil
	}
	for _, m := range []host.Module{a, b} {
		if err := r.Register(m); err != nil {
			t.Fatalf("Register: %v", err)
		}
	}
	if err := r.Prepare(context.Background()); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	srv := newServer(t, cfg, r, bus, nil)
	if err := r.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	rec := doRequest(srv.Handler(), http.MethodGet, "/api/core/status", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("/api/core/status: código %d", rec.Code)
	}
	legacy := doRequest(srv.Handler(), http.MethodGet, "/api/status", "", testRemoteLocal)
	if legacy.Code != http.StatusNotFound {
		t.Errorf("/api/status retirado: código %d, se esperaba 404", legacy.Code)
	}
	var body struct {
		Catalog map[string]any `json:"catalog"`
		Workers map[string]any `json:"workers"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("status JSON: %v", err)
	}
	if body.Catalog["loaded"] != true || body.Workers["compression"] != "ok" {
		t.Errorf("trozos unidos = %s", rec.Body.String())
	}
}

func freeListenAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("no se pudo reservar un puerto libre: %v", err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatalf("no se pudo liberar el puerto %s: %v", addr, err)
	}
	return addr
}

func TestListenAndServeServesOnOpenedListeners(t *testing.T) {
	cfg := testConfig(t)
	addr := freeListenAddr(t)
	cfg.Core.Listen = addr
	bus := events.NewBus(log.New(io.Discard, "", 0))
	r := newRegistry(t, cfg, bus, nil)
	srv := newServer(t, cfg, r, bus, nil)
	if err := srv.Listen(); err != nil {
		t.Fatalf("Listen: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ctx) }()

	deadline := time.Now().Add(5 * time.Second)
	var resp *http.Response
	var err error
	for {
		resp, err = http.Get("http://" + addr + "/api/core/status")
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("la escucha no atendió a tiempo: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/core/status = %d", resp.StatusCode)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Serve: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve no volvió tras cancelar el contexto")
	}
}

func TestListenFailsWhenPortOccupied(t *testing.T) {
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("no se pudo ocupar un puerto: %v", err)
	}
	defer occupied.Close()
	cfg := testConfig(t)
	cfg.Core.Listen = occupied.Addr().String()
	bus := events.NewBus(log.New(io.Discard, "", 0))
	r := newRegistry(t, cfg, bus, nil)
	srv := newServer(t, cfg, r, bus, nil)
	err = srv.Listen()
	if err == nil {
		t.Fatal("Listen debía fallar con el puerto ocupado")
	}
	if !strings.Contains(err.Error(), occupied.Addr().String()) {
		t.Fatalf("error sin la dirección %q: %v", occupied.Addr().String(), err)
	}
}

func TestListenClosesMainListenerWhenLegacyFails(t *testing.T) {
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("no se pudo ocupar un puerto heredado: %v", err)
	}
	defer occupied.Close()
	mainAddr := freeListenAddr(t)
	cfg := testConfig(t)
	cfg.Core.Listen = mainAddr
	cfg.Core.LegacyListeners = []configfile.LegacyListener{{Listen: occupied.Addr().String(), Module: "lauds"}}
	bus := events.NewBus(log.New(io.Discard, "", 0))
	r := newRegistry(t, cfg, bus, nil)
	lauds := newModule("lauds", nil, nil)
	if err := r.Register(lauds); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := r.Prepare(context.Background()); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	srv := newServer(t, cfg, r, bus, nil)
	if err := srv.Listen(); err == nil {
		t.Fatal("Listen debía fallar con la escucha heredada ocupada")
	}
	ln, err := net.Listen("tcp", mainAddr)
	if err != nil {
		t.Fatalf("la escucha principal %s quedó abierta tras fallar Listen: %v", mainAddr, err)
	}
	_ = ln.Close()
}

func TestStatusRoutesUseGzipJSON(t *testing.T) {
	cfg := testConfig(t)
	bus := events.NewBus(log.New(io.Discard, "", 0))
	r := newRegistry(t, cfg, bus, nil)
	m := newModule("a", nil, nil)
	m.prepare = func(_ context.Context, h *host.Host) error {
		h.StatusFragment("big", func(context.Context) any {
			return map[string]string{"text": strings.Repeat("x", 2048)}
		})
		return nil
	}
	if err := r.Register(m); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := r.Prepare(context.Background()); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	srv := newServer(t, cfg, r, bus, nil)
	for _, path := range []string{"/api/core/status"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.RemoteAddr = testRemoteLocal
		req.Header.Set("Accept-Encoding", "gzip")
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: código %d", path, rec.Code)
		}
		if enc := rec.Header().Get("Content-Encoding"); enc != "gzip" {
			t.Fatalf("%s: Content-Encoding = %q; se esperaba gzip", path, enc)
		}
		if vary := strings.Join(rec.Header().Values("Vary"), ","); !strings.Contains(vary, "Accept-Encoding") {
			t.Fatalf("%s: Vary = %q; falta Accept-Encoding", path, vary)
		}
		zr, err := gzip.NewReader(rec.Body)
		if err != nil {
			t.Fatalf("%s: cuerpo no es gzip válido: %v", path, err)
		}
		plain, err := io.ReadAll(zr)
		zr.Close()
		if err != nil {
			t.Fatalf("%s: no se pudo descomprimir: %v", path, err)
		}
		if !strings.Contains(string(plain), strings.Repeat("x", 2048)) {
			t.Fatalf("%s: falta el trozo grande en la respuesta: %s", path, plain)
		}
	}
}

func createLaudsI18nCatalog(t *testing.T) *i18n.Catalog {
	t.Helper()
	web := t.TempDir()
	coreDir := filepath.Join(web, "core", "i18n")
	laudsDir := filepath.Join(web, "lauds", "i18n")
	for _, dir := range []string{coreDir, laudsDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("MkdirAll %s: %v", dir, err)
		}
	}
	languages := `[{"code":"es","name":"Español","dir":"ltr","version":"1.0.0"},{"code":"en","name":"English","dir":"ltr","version":"1.0.0"}]`
	if err := os.WriteFile(filepath.Join(coreDir, "languages.json"), []byte(languages), 0o644); err != nil {
		t.Fatalf("languages.json: %v", err)
	}
	files := map[string]string{
		filepath.Join(coreDir, "es.json"):  `{"core.title":"Hola"}`,
		filepath.Join(coreDir, "en.json"):  `{"core.title":"Hello"}`,
		filepath.Join(laudsDir, "es.json"): `{"lauds.shell.atras":"Atrás"}`,
		filepath.Join(laudsDir, "en.json"): `{"lauds.shell.atras":"Back"}`,
	}
	for path, content := range files {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
	}
	cat, err := i18n.Load(web, "", []string{"lauds"})
	if err != nil {
		t.Fatalf("i18n.Load: %v", err)
	}
	return cat
}

func TestLegacyHandlerServesCoreI18nAndSettings(t *testing.T) {
	cfg := testConfig(t)
	cfg.Core.LegacyListeners = []configfile.LegacyListener{{Listen: ":32500", Module: "lauds"}}
	bus := events.NewBus(log.New(io.Discard, "", 0))
	r := newRegistry(t, cfg, bus, nil)
	lauds := newModule("lauds", nil, nil)
	lauds.mount = func(router *host.Router) {
		router.HandleOwnListener("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("lauds"))
		}))
	}
	if err := r.Register(lauds); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := r.Prepare(context.Background()); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	srv := newServer(t, cfg, r, bus, createLaudsI18nCatalog(t))
	if err := r.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	legacy, err := srv.LegacyHandler("lauds")
	if err != nil {
		t.Fatalf("LegacyHandler: %v", err)
	}

	rec := doRequest(legacy, http.MethodGet, "/api/core/i18n", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/core/i18n: código %d (%s)", rec.Code, rec.Body.String())
	}
	var langs []i18n.Language
	if err := json.Unmarshal(rec.Body.Bytes(), &langs); err != nil || len(langs) != 2 {
		t.Fatalf("GET /api/core/i18n: %v (%s)", err, rec.Body.String())
	}

	rec = doRequest(legacy, http.MethodGet, "/api/core/i18n/es/lauds", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/core/i18n/es/lauds: código %d (%s)", rec.Code, rec.Body.String())
	}
	var texts map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &texts); err != nil {
		t.Fatalf("textos JSON: %v", err)
	}
	if texts["lauds.shell.atras"] != "Atrás" {
		t.Errorf("textos = %v; falta la clave de lauds", texts)
	}

	rec = doRequest(legacy, http.MethodGet, "/api/core/settings", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/core/settings: código %d (%s)", rec.Code, rec.Body.String())
	}
	rec = doRequest(legacy, http.MethodPut, "/api/core/settings", `{"language":"es"}`, testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/core/settings: código %d (%s)", rec.Code, rec.Body.String())
	}
	rec = doRequest(legacy, http.MethodGet, "/api/core/settings", "", testRemoteLocal)
	var loaded settings
	if err := json.Unmarshal(rec.Body.Bytes(), &loaded); err != nil {
		t.Fatalf("settings JSON: %v", err)
	}
	if loaded.Language != "es" {
		t.Errorf("settings = %+v; se esperaba language es", loaded)
	}

	if rec := doRequest(legacy, http.MethodGet, "/api/core/i18n/es/lauds", "", testRemotePublic); rec.Code != http.StatusForbidden {
		t.Errorf("IP fuera de confianza en la escucha heredada: código %d, se esperaba 403", rec.Code)
	}
}

func TestLegacyHandlerServesMainListener(t *testing.T) {
	cfg := testConfig(t)
	cfg.Core.LegacyListeners = []configfile.LegacyListener{{Listen: ":32500", Module: "lauds"}}
	bus := events.NewBus(log.New(io.Discard, "", 0))
	r := newRegistry(t, cfg, bus, nil)
	lauds := newModule("lauds", nil, nil)
	lauds.mount = func(router *host.Router) {
		router.HandleOwnListener("GET /api/core/status", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("estado propio"))
		}))
	}
	if err := r.Register(lauds); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := r.Prepare(context.Background()); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	shell := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("armazón " + r.URL.Path))
	})
	srv, err := New(Options{Config: cfg, Registry: r, Bus: bus, Shell: shell, Logger: log.New(io.Discard, "", 0)})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := r.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	legacy, err := srv.LegacyHandler("lauds")
	if err != nil {
		t.Fatalf("LegacyHandler: %v", err)
	}

	main := doRequest(srv.Handler(), http.MethodGet, "/api/core/modules", "", testRemoteLocal)
	rec := doRequest(legacy, http.MethodGet, "/api/core/modules", "", testRemoteLocal)
	if rec.Code != http.StatusOK || rec.Body.String() != main.Body.String() {
		t.Errorf("/api/core/modules en la heredada: %d %q; en la principal %q", rec.Code, rec.Body.String(), main.Body.String())
	}
	rec = doRequest(legacy, http.MethodGet, "/api/core/status", "", testRemoteLocal)
	if rec.Body.String() == "estado propio" {
		t.Errorf("una ruta de la principal debe ganar a la propia del módulo")
	}
	rec = doRequest(legacy, http.MethodGet, "/lauds/album/7", "", testRemoteLocal)
	if rec.Code != http.StatusOK || rec.Body.String() != "armazón /lauds/album/7" {
		t.Errorf("/lauds/album/7 en la heredada: %d %q; debe servirlo el armazón", rec.Code, rec.Body.String())
	}
	rec = doRequest(legacy, http.MethodPost, "/", "", testRemoteLocal)
	if rec.Code == http.StatusFound {
		t.Errorf("POST / no debe redirigir")
	}
	if rec := doRequest(legacy, http.MethodGet, "/", "", testRemotePublic); rec.Code != http.StatusForbidden {
		t.Errorf("red no confiable en la heredada: código %d; se esperaba 403", rec.Code)
	}
	if _, err := srv.LegacyHandler("no-existe"); err == nil {
		t.Errorf("LegacyHandler de un módulo inexistente debe fallar")
	}
}
