package oidas

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"lauds/modules/lauds/servidor/ajustes"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/sesiones"
	"lauds/modules/lauds/servidor/web"
)

type entorno struct {
	t        *testing.T
	rutas    *Rutas
	router   *web.Enrutador
	sesiones *sesiones.Almacen
	almacen  *Almacen
	id       string
}

func nuevoEntorno(t *testing.T, cheatCodes bool) *entorno {
	t.Helper()
	dir := t.TempDir()
	almacenOidas, err := Cargar(filepath.Join(dir, "oidas.json"))
	if err != nil {
		t.Fatalf("Cargar falló: %v", err)
	}
	almacenSesiones := sesiones.Cargar(filepath.Join(dir, "sessions.json"))
	s := almacenSesiones.Asegurar(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	almacenSesiones.Actualizar(s.ID, func(x *sesiones.Sesion) {
		x.User = &sesiones.Usuario{Username: "ana", UUID: "uuid-ana"}
		x.Server = &plex.Servidor{MachineID: "maquina-1"}
	})
	rutas := &Rutas{
		Almacen:  almacenOidas,
		Sesiones: almacenSesiones,
		Ajustes: func() ajustes.Ajustes {
			return ajustes.Ajustes{CheatCodes: cheatCodes}
		},
	}
	router := web.NuevoEnrutador()
	rutas.Registrar(router)
	return &entorno{t: t, rutas: rutas, router: router, sesiones: almacenSesiones, almacen: almacenOidas, id: s.ID}
}

func (e *entorno) pedir(metodo, ruta, cuerpo, cookie string) *httptest.ResponseRecorder {
	e.t.Helper()
	req := httptest.NewRequest(metodo, ruta, strings.NewReader(cuerpo))
	if cookie != "" {
		req.Header.Set("Cookie", "gbsid="+cookie)
	}
	if metodo != http.MethodGet {
		req.Header.Set("X-GB", "1")
	}
	rec := httptest.NewRecorder()
	e.router.Atender(rec, req)
	return rec
}

func TestRutasBien(t *testing.T) {
	ent := nuevoEntorno(t, true)

	rec := ent.pedir(http.MethodPut, "/api/oidas/1234", `{"ajuste":-3}`, ent.id)
	if rec.Code != http.StatusOK || rec.Body.String() != `{"ok":true}` {
		t.Fatalf("PUT 1234: %d %q", rec.Code, rec.Body.String())
	}
	rec = ent.pedir(http.MethodPut, "/api/oidas/99", `{"ajuste":40}`, ent.id)
	if rec.Code != http.StatusOK || rec.Body.String() != `{"ok":true}` {
		t.Fatalf("PUT 99: %d %q", rec.Code, rec.Body.String())
	}
	rec = ent.pedir(http.MethodGet, "/api/oidas", "", ent.id)
	if rec.Code != http.StatusOK || rec.Body.String() != `{"ajustes":{"1234":-3,"99":40}}` {
		t.Fatalf("GET: %d %q", rec.Code, rec.Body.String())
	}

	// Límites admitidos y 0 borra.
	rec = ent.pedir(http.MethodPut, "/api/oidas/7", `{"ajuste":-999999}`, ent.id)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT mínimo: %d %q", rec.Code, rec.Body.String())
	}
	rec = ent.pedir(http.MethodPut, "/api/oidas/8", `{"ajuste":999999}`, ent.id)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT máximo: %d %q", rec.Code, rec.Body.String())
	}
	rec = ent.pedir(http.MethodPut, "/api/oidas/1234", `{"ajuste":0}`, ent.id)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT 0: %d %q", rec.Code, rec.Body.String())
	}
	rec = ent.pedir(http.MethodGet, "/api/oidas", "", ent.id)
	if rec.Code != http.StatusOK || rec.Body.String() != `{"ajustes":{"7":-999999,"8":999999,"99":40}}` {
		t.Fatalf("GET tras borrar: %d %q", rec.Code, rec.Body.String())
	}
}

func TestRutasSinSesion(t *testing.T) {
	ent := nuevoEntorno(t, true)
	for _, caso := range []struct {
		metodo string
		ruta   string
		cuerpo string
	}{
		{http.MethodGet, "/api/oidas", ""},
		{http.MethodPut, "/api/oidas/10", `{"ajuste":1}`},
	} {
		rec := ent.pedir(caso.metodo, caso.ruta, caso.cuerpo, "")
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s sin sesión: %d %q, se esperaba 401", caso.metodo, caso.ruta, rec.Code, rec.Body.String())
		}
	}
}

func TestRutasOpcionApagada(t *testing.T) {
	ent := nuevoEntorno(t, false)
	rec := ent.pedir(http.MethodGet, "/api/oidas", "", ent.id)
	if rec.Code != http.StatusOK {
		t.Errorf("GET con la opción apagada: %d %q, se esperaba 200", rec.Code, rec.Body.String())
	}
	rec = ent.pedir(http.MethodPut, "/api/oidas/10", `{"ajuste":1}`, ent.id)
	if rec.Code != http.StatusForbidden {
		t.Errorf("PUT con la opción apagada: %d %q, se esperaba 403", rec.Code, rec.Body.String())
	}
}

func TestRutasClaveOCuerpoInvalidos(t *testing.T) {
	ent := nuevoEntorno(t, true)
	for _, ruta := range []string{
		"/api/oidas/abc",
		"/api/oidas/0",
		"/api/oidas/-1",
		"/api/oidas/1.5",
		"/api/oidas/999999999999999999999999",
	} {
		rec := ent.pedir(http.MethodPut, ruta, `{"ajuste":1}`, ent.id)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("PUT %s: %d %q, se esperaba 400", ruta, rec.Code, rec.Body.String())
		}
	}
	for _, cuerpo := range []string{
		"",
		"{}",
		`{"ajuste":null}`,
		`{"ajuste":"3"}`,
		`{"ajuste":1.5}`,
		`{"ajuste":true}`,
		`{"ajuste":1000000}`,
		`{"ajuste":-1000000}`,
		`no es json`,
	} {
		rec := ent.pedir(http.MethodPut, "/api/oidas/10", cuerpo, ent.id)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("PUT cuerpo %q: %d %q, se esperaba 400", cuerpo, rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), `"error"`) {
			t.Errorf("PUT cuerpo %q sin mensaje de error: %q", cuerpo, rec.Body.String())
		}
	}
	// Nada de lo rechazado se guardó.
	rec := ent.pedir(http.MethodGet, "/api/oidas", "", ent.id)
	if rec.Code != http.StatusOK || rec.Body.String() != `{"ajustes":{}}` {
		t.Errorf("GET tras errores: %d %q, se esperaba objeto vacío", rec.Code, rec.Body.String())
	}
}
