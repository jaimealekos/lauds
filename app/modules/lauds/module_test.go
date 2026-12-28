package lauds

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lauds/core/configfile"
	"lauds/core/host"
	"lauds/core/registry"
	"lauds/core/server"
)

const testRemoteLocal = "127.0.0.1:12345"

func TestInfo(t *testing.T) {
	info := New().Info()
	if info.ID != "lauds" || info.Name != "lauds" {
		t.Fatalf("Info = %+v; quería ID y Name «lauds»", info)
	}
	if !info.HasWeb {
		t.Error("Info.HasWeb = false; quería true")
	}
	if len(info.Provides) != 0 || len(info.Requires) != 0 {
		t.Errorf("Info con servicios: Provides=%v Requires=%v; quería ninguno", info.Provides, info.Requires)
	}
}

func ficheroPrueba(t *testing.T, seccion string) *configfile.File {
	t.Helper()
	return &configfile.File{
		Core: configfile.Core{
			Listen:          ":8097",
			TrustedNetworks: []string{"127.0.0.0/8"},
			DataDir:         t.TempDir(),
			TmpDir:          t.TempDir(),
			WebDir:          t.TempDir(),
		},
		Modules: map[string]json.RawMessage{"lauds": json.RawMessage(seccion)},
	}
}

func TestPrepareConDefectosYFragmentoDeEstado(t *testing.T) {
	cfg := ficheroPrueba(t, `{}`)
	fragmentos := host.NewFragmentStore()
	h := host.New(host.Deps{
		Info:      New().Info(),
		Config:    cfg,
		Logger:    log.New(io.Discard, "", 0),
		Fragments: fragmentos,
	})
	m := New()
	if err := m.Prepare(context.Background(), h); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	defer func() {
		if err := m.Stop(context.Background()); err != nil {
			t.Errorf("Stop: %v", err)
		}
	}()
	if !m.conf.LetrasFuera {
		t.Error("LetrasFuera = false por defecto; quería true")
	}
	if !m.conf.LaudstatsSync {
		t.Error("LaudstatsSync = false por defecto; quería true")
	}
	if m.conf.CarpetaDatos != filepath.Join(cfg.Core.DataDir, "lauds") {
		t.Errorf("CarpetaDatos = %q", m.conf.CarpetaDatos)
	}
	if m.conf.CarpetaPublica != filepath.Join(cfg.Core.WebDir, "lauds") {
		t.Errorf("CarpetaPublica = %q", m.conf.CarpetaPublica)
	}
	raiz := fragmentos.Collect(context.Background(), nil, nil)
	valor, ok := raiz["lauds"]
	if !ok {
		t.Fatalf("estado sin trozo «lauds»: %v", raiz)
	}
	got, ok := valor.(estado)
	if !ok {
		t.Fatalf("trozo «lauds» = %T; quería estado", valor)
	}
	esperado := estado{PlexDB: false, Laudstats: true, Soulseek: true}
	if got != esperado {
		t.Errorf("estado = %+v; quería %+v", got, esperado)
	}
}

func TestPrepareConfigDesconocida(t *testing.T) {
	cfg := ficheroPrueba(t, `{"no_existe":true}`)
	h := host.New(host.Deps{
		Info:   New().Info(),
		Config: cfg,
		Logger: log.New(io.Discard, "", 0),
	})
	if err := New().Prepare(context.Background(), h); err == nil {
		t.Fatal("Prepare con clave desconocida no dio error")
	} else if !strings.Contains(err.Error(), "modules.lauds") {
		t.Errorf("error = %v; falta la ruta modules.lauds", err)
	}
}

func TestModuloPuntaAPunta(t *testing.T) {
	cfg := ficheroPrueba(t, `{}`)
	cfg.Core.LegacyListeners = []configfile.LegacyListener{{Listen: ":32500", Module: "lauds"}}
	web := filepath.Join(cfg.Core.WebDir, "lauds")
	if err := os.MkdirAll(web, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(filepath.Join(web, "index.html"), []byte("hola lauds"), 0o644); err != nil {
		t.Fatalf("index.html: %v", err)
	}

	reg := registry.New(registry.Options{
		Config: cfg,
		Logger: log.New(io.Discard, "", 0),
	})
	if err := reg.Register(New()); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := reg.Prepare(context.Background()); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	srv, err := server.New(server.Options{
		Config:   cfg,
		Registry: reg,
		Logger:   log.New(io.Discard, "", 0),
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	if err := reg.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}

	legacy, err := srv.LegacyHandler("lauds")
	if err != nil {
		t.Fatalf("LegacyHandler: %v", err)
	}
	for _, caso := range []struct {
		nombre   string
		handler  http.Handler
		destino  string
		contener string
	}{
		{"escucha propia, API", legacy, "/api/meta", `"app":"lauds"`},
		{"escucha principal, /api/lauds", srv.Handler(), "/api/lauds/meta", `"app":"lauds"`},
	} {
		rec := pedir(caso.handler, caso.destino)
		if rec.Code != http.StatusOK {
			t.Errorf("%s: código %d %q; quería 200", caso.nombre, rec.Code, rec.Body.String())
			continue
		}
		if !strings.Contains(rec.Body.String(), caso.contener) {
			t.Errorf("%s: cuerpo %q; quería que contuviera %q", caso.nombre, rec.Body.String(), caso.contener)
		}
	}

	if rec := pedir(legacy, "/"); rec.Code != http.StatusFound || rec.Header().Get("Location") != "/lauds/" {
		t.Errorf("escucha propia, /: código %d Location=%q; quería 302 a /lauds/", rec.Code, rec.Header().Get("Location"))
	}

	parada, cancelar := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelar()
	hecho := make(chan struct{})
	go func() {
		reg.Stop(parada)
		close(hecho)
	}()
	select {
	case <-hecho:
	case <-time.After(3 * time.Second):
		t.Fatal("el módulo no paró en 3 s")
	}
	_, h, ok := reg.Module("lauds")
	if !ok {
		t.Fatal("el módulo lauds no está registrado")
	}
	if fase := h.Status().Phase; fase != host.PhaseStopped {
		t.Errorf("fase tras parar = %q; quería %q", fase, host.PhaseStopped)
	}
}

func pedir(handler http.Handler, destino string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, destino, nil)
	req.RemoteAddr = testRemoteLocal
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}
