package radio

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"lauds/modules/lauds/servidor/ajustes"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/sesiones"
	"lauds/modules/lauds/servidor/web"
)

// silenciarRegistro deja el registro en un búfer y lo restaura al acabar.
func silenciarRegistro(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	anterior := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(anterior) })
	return &buf
}

// entorno reúne las rutas de radio, el enrutador real y una sesión con
// servidor Plex, todo sobre una carpeta temporal.
type entorno struct {
	t        *testing.T
	rutas    *Rutas
	router   *web.Enrutador
	sesiones *sesiones.Almacen
	id       string
	dir      string
}

// nuevoEntorno monta la radio con el módulo encendido o apagado y prepara una
// sesión con servidor Plex.
func nuevoEntorno(t *testing.T, activo bool) *entorno {
	t.Helper()
	silenciarRegistro(t)
	dir := t.TempDir()

	almacenSesiones := sesiones.Cargar(filepath.Join(dir, "sessions.json"))
	almacenAjustes := ajustes.NuevoAlmacen(filepath.Join(dir, "ajustes.json"), ajustes.Ajustes{
		RadioActivo:         activo,
		RadioMinutosDirecto: 30,
		RadioDiasHistorial:  14,
	})
	rutas, err := Nuevo(almacenSesiones, almacenAjustes.Leer, dir)
	if err != nil {
		t.Fatalf("Nuevo: %v", err)
	}
	t.Cleanup(rutas.directo.Cerrar)

	s := almacenSesiones.Asegurar(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	almacenSesiones.Actualizar(s.ID, func(x *sesiones.Sesion) {
		x.Server = &plex.Servidor{BaseURI: "http://plex.local", Token: "TOKEN"}
	})

	router := web.NuevoEnrutador()
	rutas.Registrar(router)
	return &entorno{t: t, rutas: rutas, router: router, sesiones: almacenSesiones, id: s.ID, dir: dir}
}

// peticion describe qué se pide en una prueba.
type peticion struct {
	metodo string
	ruta   string
	cuerpo string
	cookie string
	xgb    bool
}

// respuesta es lo que se lee de una respuesta atendida.
type respuesta struct {
	estado    int
	cuerpo    []byte
	cabeceras http.Header
}

// pedir atiende una petición con el enrutador y devuelve su respuesta.
func (ent *entorno) pedir(p peticion) respuesta {
	ent.t.Helper()
	var cuerpo io.Reader
	if p.cuerpo != "" {
		cuerpo = strings.NewReader(p.cuerpo)
	}
	req := httptest.NewRequest(p.metodo, p.ruta, cuerpo)
	if p.xgb {
		req.Header.Set("X-GB", "1")
	}
	if p.cookie != "" {
		req.Header.Set("Cookie", "gbsid="+p.cookie)
	}
	rr := httptest.NewRecorder()
	if !ent.router.Atender(rr, req) {
		ent.t.Fatalf("%s %s no fue atendida", p.metodo, p.ruta)
	}
	res := rr.Result()
	datos, err := io.ReadAll(res.Body)
	if err != nil {
		ent.t.Fatalf("no se pudo leer la respuesta: %v", err)
	}
	return respuesta{estado: res.StatusCode, cuerpo: datos, cabeceras: res.Header}
}

// comprobarJSON compara la respuesta con el JSON esperado.
func comprobarJSON(t *testing.T, r respuesta, esperado string) {
	t.Helper()
	var obtenido, deseado any
	if err := json.Unmarshal(r.cuerpo, &obtenido); err != nil {
		t.Fatalf("la respuesta no es JSON: %q", r.cuerpo)
	}
	if err := json.Unmarshal([]byte(esperado), &deseado); err != nil {
		t.Fatalf("lo esperado no es JSON: %v", err)
	}
	if !reflect.DeepEqual(obtenido, deseado) {
		t.Errorf("respuesta = %s\nse esperaba = %s", r.cuerpo, esperado)
	}
}

// comprobarError comprueba estado y cuerpo {"error":"m"}.
func comprobarError(t *testing.T, r respuesta, estado int, mensaje string) {
	t.Helper()
	if r.estado != estado {
		t.Errorf("estado = %d, se esperaba %d (cuerpo %s)", r.estado, estado, r.cuerpo)
	}
	comprobarJSON(t, r, `{"error":`+jsonDeTexto(mensaje)+`}`)
}

// jsonDeTexto codifica un texto como cadena JSON.
func jsonDeTexto(s string) string {
	datos, _ := json.Marshal(s)
	return string(datos)
}

// TestSinSesion cubre la primera mitad del criterio 1: sin sesión, todas las
// rutas de la pieza 1 responden 401.
func TestSinSesion(t *testing.T) {
	ent := nuevoEntorno(t, true)
	casos := []peticion{
		{metodo: http.MethodGet, ruta: "/api/radio/catalogo"},
		{metodo: http.MethodGet, ruta: "/api/radio/catalogo/paises"},
		{metodo: http.MethodGet, ruta: "/api/radio/historial/dias"},
		{metodo: http.MethodGet, ruta: "/api/radio/historial?dia=2026-01-01"},
		{metodo: http.MethodGet, ruta: "/api/radio/deseos"},
		{metodo: http.MethodPost, ruta: "/api/radio/deseos", cuerpo: `{}`, xgb: true},
		{metodo: http.MethodDelete, ruta: "/api/radio/deseos/12345678", xgb: true},
		{metodo: http.MethodGet, ruta: "/api/radio/tiempo"},
	}
	for _, p := range casos {
		r := ent.pedir(p)
		if r.estado != http.StatusUnauthorized {
			t.Errorf("%s %s sin sesión: %d, quería 401", p.metodo, p.ruta, r.estado)
		}
	}
}

// TestModuloApagado cubre la segunda mitad del criterio 1: con sesión y
// radioActivo=false responden 409 salvo /tiempo.
func TestModuloApagado(t *testing.T) {
	ent := nuevoEntorno(t, false)
	casos := []peticion{
		{metodo: http.MethodGet, ruta: "/api/radio/catalogo"},
		{metodo: http.MethodGet, ruta: "/api/radio/catalogo/paises"},
		{metodo: http.MethodGet, ruta: "/api/radio/historial/dias"},
		{metodo: http.MethodGet, ruta: "/api/radio/historial?dia=2026-01-01"},
		{metodo: http.MethodGet, ruta: "/api/radio/deseos"},
		{metodo: http.MethodPost, ruta: "/api/radio/deseos", cuerpo: `{}`, xgb: true},
		{metodo: http.MethodDelete, ruta: "/api/radio/deseos/12345678", xgb: true},
	}
	for _, p := range casos {
		p.cookie = ent.id
		comprobarError(t, ent.pedir(p), http.StatusConflict, mensajeApagado)
	}

	r := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/radio/tiempo", cookie: ent.id})
	if r.estado != http.StatusOK {
		t.Fatalf("/tiempo con el módulo apagado: %d %q, quería 200", r.estado, r.cuerpo)
	}
	comprobarJSON(t, r, `[]`)
}

// TestFiltroTitulos cubre el «Filtro de títulos para el historial».
func TestFiltroTitulos(t *testing.T) {
	casos := []struct {
		titulo  string
		emisora string
		quiero  bool
	}{
		{"La Macarena", "Radio Fórmula", true},
		{"  Radio Fórmula ", "Radio Fórmula", false},
		{"radio fórmula", "Radio Fórmula", false},
		{"ab", "Radio Fórmula", false},
		{"123", "Radio Fórmula", false},
		{"  ¡¡  ", "Radio Fórmula", false},
		{"A1", "Radio Fórmula", false},
		{"A12", "Radio Fórmula", true},
	}
	for _, caso := range casos {
		if got := tituloAnotable(caso.titulo, caso.emisora); got != caso.quiero {
			t.Errorf("tituloAnotable(%q, %q) = %v, quería %v", caso.titulo, caso.emisora, got, caso.quiero)
		}
	}
}

// TestIdsValidos cubre la validación de ids de ruta.
func TestIdsValidos(t *testing.T) {
	if !idValido("a1b2c3d4e5f6", largoIDEmisora) {
		t.Error("un id de emisora válido se rechazó")
	}
	if idValido("A1B2C3D4E5F6", largoIDEmisora) {
		t.Error("una mayúscula debería rechazarse")
	}
	if idValido("g1b2c3d4e5f6", largoIDEmisora) {
		t.Error("una letra fuera de a-f debería rechazarse")
	}
	if idValido("a1b2c3d4e5f", largoIDEmisora) {
		t.Error("un largo distinto debería rechazarse")
	}
	if !idValido("a1b2c3d4", largoIDDeseo) {
		t.Error("un id de deseo válido se rechazó")
	}
	if idValido("a1b2c3d4e5", largoIDDeseo) {
		t.Error("un id de deseo con 10 cifras debería rechazarse")
	}
}
