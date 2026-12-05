package plex

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// servidorIdentidad levanta un /identity que responde con el estado y el cuerpo
// dados y comprueba que se pide la ruta correcta.
func servidorIdentidad(t *testing.T, estado int, cuerpo string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/identity" {
			t.Errorf("ruta = %q, se esperaba /identity", r.URL.Path)
		}
		w.WriteHeader(estado)
		io.WriteString(w, cuerpo)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestElegirConexionPrefiereLocal comprueba que la local gana aunque la remota
// responda antes y que el relay ni se prueba.
func TestElegirConexionPrefiereLocal(t *testing.T) {
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(50 * time.Millisecond)
		io.WriteString(w, `{"MediaContainer":{"machineIdentifier":"LOCAL"}}`)
	}))
	defer local.Close()
	remota := servidorIdentidad(t, http.StatusOK, `{"MediaContainer":{"machineIdentifier":"REMOTA"}}`)

	probadoRelay := make(chan struct{}, 1)
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		probadoRelay <- struct{}{}
		io.WriteString(w, `{"MediaContainer":{"machineIdentifier":"RELAY"}}`)
	}))
	defer relay.Close()

	registro := capturarRegistro(t)
	c := Nuevo("id-prueba")
	elegida, ok := c.ElegirConexion(context.Background(), []Conexion{
		{URI: local.URL, Local: true, Protocol: "http"},
		{URI: remota.URL, Local: false, Protocol: "https"},
		{URI: relay.URL, Local: false, Relay: true, Protocol: "http"},
	}, "TOKEN-SECRETO")
	if !ok {
		t.Fatal("no se eligió ninguna conexión")
	}
	if elegida.URI != local.URL || elegida.MachineID != "LOCAL" {
		t.Errorf("elegida = %#v, se esperaba la local", elegida)
	}
	select {
	case <-probadoRelay:
		t.Error("se probó el relay con una directa funcionando")
	default:
	}
	if registro.Len() != 0 {
		t.Errorf("registro = %q, no debería registrar nada", registro.String())
	}
}

// TestElegirConexionRemotaSiLocalFalla comprueba que la remota gana cuando la
// local responde con error.
func TestElegirConexionRemotaSiLocalFalla(t *testing.T) {
	local := servidorIdentidad(t, http.StatusInternalServerError, "no")
	remota := servidorIdentidad(t, http.StatusOK, `{"MediaContainer":{"machineIdentifier":"REMOTA"}}`)

	c := Nuevo("id-prueba")
	elegida, ok := c.ElegirConexion(context.Background(), []Conexion{
		{URI: local.URL, Local: true, Protocol: "http"},
		{URI: remota.URL, Local: false, Protocol: "https"},
	}, "TOKEN-SECRETO")
	if !ok || elegida.URI != remota.URL || elegida.MachineID != "REMOTA" {
		t.Fatalf("elegida = %#v, ok = %v, se esperaba la remota", elegida, ok)
	}
}

// TestElegirConexionRelaySiFallanDirectas comprueba que el relay solo se prueba
// cuando fallan todas las directas.
func TestElegirConexionRelaySiFallanDirectas(t *testing.T) {
	directa := servidorIdentidad(t, http.StatusInternalServerError, "no")

	probadoRelay := make(chan struct{}, 1)
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		probadoRelay <- struct{}{}
		io.WriteString(w, `{"MediaContainer":{"machineIdentifier":"RELAY"}}`)
	}))
	defer relay.Close()

	registro := capturarRegistro(t)
	c := Nuevo("id-prueba")
	elegida, ok := c.ElegirConexion(context.Background(), []Conexion{
		{URI: directa.URL, Local: true, Protocol: "http"},
		{URI: relay.URL, Local: false, Relay: true, Protocol: "http"},
	}, "TOKEN-SECRETO")
	if !ok || elegida.URI != relay.URL {
		t.Fatalf("elegida = %#v, ok = %v, se esperaba el relay", elegida, ok)
	}
	select {
	case <-probadoRelay:
	default:
		t.Error("no se probó el relay tras fallar las directas")
	}
	if registro.Len() != 0 {
		t.Errorf("registro = %q, no debería registrar nada", registro.String())
	}
}

// TestElegirConexionIdentidadNoJSON comprueba que un cuerpo que no es JSON
// cuenta como fallo.
func TestElegirConexionIdentidadNoJSON(t *testing.T) {
	srv := servidorIdentidad(t, http.StatusOK, `<html>`)

	c := Nuevo("id-prueba")
	if _, ok := c.ElegirConexion(context.Background(), []Conexion{{URI: srv.URL, Local: true}}, "TOKEN-SECRETO"); ok {
		t.Error("una identidad que no es JSON debería fallar")
	}
}

// TestElegirConexionIdentidadNull comprueba que un cuerpo null no vale como
// identidad.
func TestElegirConexionIdentidadNull(t *testing.T) {
	srv := servidorIdentidad(t, http.StatusOK, `null`)

	c := Nuevo("id-prueba")
	if _, ok := c.ElegirConexion(context.Background(), []Conexion{{URI: srv.URL, Local: true}}, "TOKEN-SECRETO"); ok {
		t.Error("una identidad null debería fallar")
	}
}

// TestElegirConexionSinMachineID comprueba que sin machineIdentifier la
// conexión vale igual y el identificador sale vacío.
func TestElegirConexionSinMachineID(t *testing.T) {
	srv := servidorIdentidad(t, http.StatusOK, `{"MediaContainer":{}}`)

	c := Nuevo("id-prueba")
	elegida, ok := c.ElegirConexion(context.Background(), []Conexion{{URI: srv.URL, Local: true}}, "TOKEN-SECRETO")
	if !ok {
		t.Fatal("se esperaba que la conexión valiera")
	}
	if elegida.MachineID != "" {
		t.Errorf("MachineID = %q, se esperaba vacío", elegida.MachineID)
	}
}

// TestElegirConexionPlazoIdentidad comprueba que una candidata que no responde
// dentro del plazo se descarta sin bloquear a las demás.
func TestElegirConexionPlazoIdentidad(t *testing.T) {
	noResponde := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer noResponde.Close()
	responde := servidorIdentidad(t, http.StatusOK, `{"MediaContainer":{"machineIdentifier":"OK"}}`)

	registro := capturarRegistro(t)
	c := Nuevo("id-prueba")
	c.plazoIdentidad = time.Second
	inicio := time.Now()
	elegida, ok := c.ElegirConexion(context.Background(), []Conexion{
		{URI: noResponde.URL, Local: true, Protocol: "http"},
		{URI: responde.URL, Local: false, Protocol: "https"},
	}, "TOKEN-SECRETO")
	if transcurrido := time.Since(inicio); transcurrido > 5*time.Second {
		t.Errorf("tardó %v, se esperaba menos de 5s", transcurrido)
	}
	if !ok || elegida.URI != responde.URL {
		t.Fatalf("elegida = %#v, ok = %v, se esperaba la que responde", elegida, ok)
	}
	if registro.Len() != 0 {
		t.Errorf("registro = %q, no debería registrar nada", registro.String())
	}
}

// TestElegirConexionSinExito comprueba la lista vacía, el fallo general y que
// ningún intento fallido registra nada.
func TestElegirConexionSinExito(t *testing.T) {
	c := Nuevo("id-prueba")
	if _, ok := c.ElegirConexion(context.Background(), nil, "TOKEN-SECRETO"); ok {
		t.Error("lista vacía: se esperaba false")
	}

	falla := servidorIdentidad(t, http.StatusInternalServerError, "no")
	registro := capturarRegistro(t)
	if _, ok := c.ElegirConexion(context.Background(), []Conexion{{URI: falla.URL, Local: true}}, "TOKEN-SECRETO"); ok {
		t.Error("todas fallidas: se esperaba false")
	}
	if registro.Len() != 0 {
		t.Errorf("registro = %q, no debería registrar nada", registro.String())
	}
}

// TestIdentidadSobrepasaTope comprueba que un /identity de más del tope no se
// lee entero: queda cortado y la conexión no vale.
func TestIdentidadSobrepasaTope(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"MediaContainer":{"machineIdentifier":"m"`+strings.Repeat(" ", topeIdentidad)+`}}`)
	}))
	defer srv.Close()

	intento := Nuevo("id-prueba").probarIdentidad(context.Background(), Conexion{URI: srv.URL}, "", time.Minute)
	if intento.vale {
		t.Errorf("intento = %+v, no debería valer", intento)
	}
}
