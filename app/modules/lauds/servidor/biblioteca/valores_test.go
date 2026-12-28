package biblioteca

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/indice"
	"lauds/modules/lauds/servidor/plex"
)

// errorDe devuelve el *fallo.Error de err, o falla.
func errorDe(t *testing.T, err error) *fallo.Error {
	t.Helper()
	var f *fallo.Error
	if !errors.As(err, &f) {
		t.Fatalf("error = %v; se esperaba *fallo.Error", err)
	}
	return f
}

func TestParametro(t *testing.T) {
	casos := []struct {
		nombre   string
		consulta string
		param    string
		esperado string
	}{
		{"primero", "a=1&b=2", "a", "1"},
		{"segundo", "a=1&b=2", "b", "2"},
		{"ausente", "a=1", "c", ""},
		{"sin igual", "solo", "solo", ""},
		{"igual vacío", "solo=", "solo", ""},
		{"distingue mayúsculas", "A=1", "a", ""},
		{"nombre codificado", "%6E=1", "n", "1"},
		{"más es espacio", "a=1+2", "a", "1 2"},
		{"por ciento más más", "a=%2B5", "a", "+5"},
		{"escape roto", "a=5%ZZ", "a", "5%ZZ"},
		{"utf-8 inválido", "a=%E0%A4", "a", "\uFFFD"},
		{"ñ", "a=%C3%B1", "a", "ñ"},
		{"trozo vacío", "&&a=1&&", "a", "1"},
		{"valor con igual", "a=x=y", "a", "x=y"},
		{"punto y coma en valor", "a=1;b=2", "a", "1;b=2"},
		{"punto y coma no separa", "a=1;b=2", "b", ""},
		{"gana el primero", "a=1&a=2", "a", "1"},
		{"vacío", "", "a", ""},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			if got := parametro(caso.consulta, caso.param); got != caso.esperado {
				t.Errorf("parametro(%q, %q) = %q; se esperaba %q",
					caso.consulta, caso.param, got, caso.esperado)
			}
		})
	}
}

func TestDescodificarFormulario(t *testing.T) {
	casos := []struct{ entrada, esperado string }{
		{"abc", "abc"},
		{"a+b", "a b"},
		{"a%20b", "a b"},
		{"%C3%B1", "ñ"},
		{"%2f", "/"},
		{"%ZZ", "%ZZ"},
		{"100%", "100%"},
		{"%2", "%2"},
		{"a%FFb", "a\uFFFDb"},
		{"a\xffb", "a\uFFFDb"},
	}
	for _, caso := range casos {
		if got := descodificarFormulario(caso.entrada); got != caso.esperado {
			t.Errorf("descodificarFormulario(%q) = %q; se esperaba %q",
				caso.entrada, got, caso.esperado)
		}
	}
}

func TestSeccionDe(t *testing.T) {
	validos := []struct {
		consulta string
		esperado int64
	}{
		{"section=5", 5},
		{"section=%205", 5},
		{"section=+5", 5},
		{"section=%2B5", 5},
		{"section=5abc", 5},
		{"section=5.9", 5},
		{"section=5%ZZ", 5},
		{"section=1e3", 1},
		{"section=-3", -3},
		{"x=1&section=5", 5},
	}
	for _, caso := range validos {
		n, err := seccionDe(caso.consulta)
		if err != nil {
			t.Errorf("seccionDe(%q) devolvió error: %v", caso.consulta, err)
			continue
		}
		if n != caso.esperado {
			t.Errorf("seccionDe(%q) = %d; se esperaba %d", caso.consulta, n, caso.esperado)
		}
	}

	invalidos := []string{
		"",
		"section=",
		"section=0",
		"section=-0",
		"section=00",
		"section=abc",
		"section=0x10",
		"section=%ZZ5",
		"section=abc&section=5",
	}
	for _, consulta := range invalidos {
		_, err := seccionDe(consulta)
		if err == nil {
			t.Errorf("seccionDe(%q) no devolvió error", consulta)
			continue
		}
		f := errorDe(t, err)
		if f.Estado != 400 || f.Mensaje != "Falta ?section=" {
			t.Errorf("seccionDe(%q) = (%d, %q); se esperaba (400, %q)",
				consulta, f.Estado, f.Mensaje, "Falta ?section=")
		}
	}
}

func TestVeraz(t *testing.T) {
	casos := []struct {
		crudo    string
		esperado bool
	}{
		{"", false},
		{"null", false},
		{"false", false},
		{`""`, false},
		{"0", false},
		{"-0", false},
		{"0.0", false},
		{"0e9", false},
		{`"0"`, true},
		{`"false"`, true},
		{"[]", true},
		{"{}", true},
		{"true", true},
		{"1", true},
		{"-1", true},
		{"0.5", true},
		{`"x"`, true},
	}
	for _, caso := range casos {
		if got := veraz(json.RawMessage(caso.crudo)); got != caso.esperado {
			t.Errorf("veraz(%q) = %v; se esperaba %v", caso.crudo, got, caso.esperado)
		}
	}
}

func TestLeerObjeto(t *testing.T) {
	nuevo := func(cuerpo string) *http.Request {
		return httptest.NewRequest(http.MethodPut, "/", strings.NewReader(cuerpo))
	}

	t.Run("vacío no toca", func(t *testing.T) {
		d := objetoPrueba{}
		if err := leerObjeto(nuevo(""), &d); err != nil {
			t.Fatalf("error = %v", err)
		}
		if d.Title != nil || d.N != 0 {
			t.Errorf("destino = %+v; se esperaba a cero", d)
		}
	})

	t.Run("objeto vacío", func(t *testing.T) {
		var d objetoPrueba
		if err := leerObjeto(nuevo("{}"), &d); err != nil {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("objeto bueno", func(t *testing.T) {
		var d objetoPrueba
		if err := leerObjeto(nuevo(`{"title":"x","n":3}`), &d); err != nil {
			t.Fatalf("error = %v", err)
		}
		if d.Title == nil || *d.Title != "x" || d.N != 3 {
			t.Errorf("destino = %+v", d)
		}
	})

	for _, cuerpo := range []string{"null", "{mal", "[]", "5", `"x"`, "true"} {
		var d objetoPrueba
		err := leerObjeto(nuevo(cuerpo), &d)
		if err == nil {
			t.Errorf("leerObjeto(%q) no devolvió error", cuerpo)
			continue
		}
		f := errorDe(t, err)
		if f.Estado != 400 || f.Mensaje != "JSON inválido" {
			t.Errorf("leerObjeto(%q) = (%d, %q)", cuerpo, f.Estado, f.Mensaje)
		}
	}
}

// objetoPrueba es el destino de TestLeerObjeto.
type objetoPrueba struct {
	Title *string `json:"title"`
	N     int     `json:"n"`
}

func TestRespuestaSeccionesTolerante(t *testing.T) {
	var r respuestaSecciones
	if err := json.Unmarshal([]byte(`{"MediaContainer":{"Directory":[{"key":"5","title":"Música"},null]}}`), &r); err != nil {
		t.Fatalf("error = %v", err)
	}
	if len(r.MediaContainer.Directory) != 2 {
		t.Fatalf("Directory = %#v", r.MediaContainer.Directory)
	}
	if r.MediaContainer.Directory[0].Title != "Música" {
		t.Errorf("título = %q", r.MediaContainer.Directory[0].Title)
	}

	// Una forma equivocada en otro campo no debe tumbar el resto.
	var r2 respuestaSecciones
	if err := json.Unmarshal([]byte(`{"MediaContainer":{"Directory":"no"}}`), &r2); err != nil {
		t.Fatalf("error con forma equivocada = %v", err)
	}
	if r2.MediaContainer.Directory != nil {
		t.Errorf("Directory = %#v; se esperaba nil", r2.MediaContainer.Directory)
	}
}

func TestBuscarSeccion(t *testing.T) {
	var secciones []seccionCruda
	if err := json.Unmarshal([]byte(`[{"key":"5"},{"key":"1"},{"key":"abc"}]`), &secciones); err != nil {
		t.Fatalf("json.Unmarshal falló: %v", err)
	}
	if d, hay := buscarSeccion(secciones, 5); !hay || d.Key.Entero() != 5 {
		t.Errorf("buscarSeccion(5) = (%+v, %v)", d, hay)
	}
	if d, hay := buscarSeccion(secciones, 1); !hay || d.Key.Entero() != 1 {
		t.Errorf("buscarSeccion(1) = (%+v, %v)", d, hay)
	}
	if _, hay := buscarSeccion(secciones, 7); hay {
		t.Error("buscarSeccion(7) encontró algo")
	}
}

const seccionesValores = `{"MediaContainer":{"Directory":[` +
	`{"key":"5","title":"Música","Location":[{"path":"/m"}]},` +
	`{"key":"1","title":"Otra"}]}}`

func TestPedirSeccionesYSeccionEntera(t *testing.T) {
	var token string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token = r.Header.Get("X-Plex-Token")
		if r.URL.Path != "/library/sections" {
			t.Errorf("camino = %q", r.URL.Path)
		}
		w.WriteHeader(200)
		_, _ = w.Write([]byte(seccionesValores))
	}))
	t.Cleanup(srv.Close)

	cliente := plex.Nuevo("id-prueba")
	servidor := plex.Servidor{BaseURI: srv.URL, Token: "SECRETO", MachineID: "m1"}

	secciones, err := pedirSecciones(context.Background(), cliente, servidor)
	if err != nil {
		t.Fatalf("pedirSecciones devolvió error: %v", err)
	}
	if len(secciones) != 2 {
		t.Fatalf("secciones = %d; se esperaban 2", len(secciones))
	}
	if token != "SECRETO" {
		t.Errorf("token = %q", token)
	}

	seccion, err := seccionEntera(context.Background(), cliente, servidor, 5)
	if err != nil {
		t.Fatalf("seccionEntera devolvió error: %v", err)
	}
	esperada := indice.Seccion{ID: 5, Titulo: "Música", Ubicaciones: []string{"/m"}}
	if seccion.ID != esperada.ID || seccion.Titulo != esperada.Titulo ||
		len(seccion.Ubicaciones) != 1 || seccion.Ubicaciones[0] != "/m" {
		t.Errorf("seccionEntera = %+v; se esperaba %+v", seccion, esperada)
	}

	_, err = seccionEntera(context.Background(), cliente, servidor, 9)
	f := errorDe(t, err)
	if f.Estado != 404 || f.Mensaje != "Sección no encontrada" {
		t.Errorf("seccionEntera(9) = (%d, %q)", f.Estado, f.Mensaje)
	}
}

func TestPedirSeccionesSinDirectorio(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"MediaContainer":{}}`))
	}))
	t.Cleanup(srv.Close)

	cliente := plex.Nuevo("id-prueba")
	servidor := plex.Servidor{BaseURI: srv.URL, Token: "SECRETO", MachineID: "m1"}
	secciones, err := pedirSecciones(context.Background(), cliente, servidor)
	if err != nil {
		t.Fatalf("pedirSecciones devolvió error: %v", err)
	}
	if secciones != nil {
		t.Errorf("secciones = %#v; se esperaba nil", secciones)
	}
	_, err = seccionEntera(context.Background(), cliente, servidor, 5)
	f := errorDe(t, err)
	if f.Estado != 404 || f.Mensaje != "Sección no encontrada" {
		t.Errorf("seccionEntera = (%d, %q)", f.Estado, f.Mensaje)
	}
}

func TestPedirSeccionesPropagaEstado(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(503)
	}))
	t.Cleanup(srv.Close)

	cliente := plex.Nuevo("id-prueba")
	servidor := plex.Servidor{BaseURI: srv.URL, Token: "SECRETO", MachineID: "m1"}
	_, err := pedirSecciones(context.Background(), cliente, servidor)
	f := errorDe(t, err)
	if f.Estado != 503 || f.Mensaje != "Plex 503 en /library/sections" {
		t.Errorf("error = (%d, %q)", f.Estado, f.Mensaje)
	}
}

func TestSeccionCrudaDescodificaEscaneo(t *testing.T) {
	var r respuestaSecciones
	err := json.Unmarshal([]byte(`{"MediaContainer":{"Directory":[`+
		`{"key":"7","refreshing":"1","scannedAt":1716000000}]}}`), &r)
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	d := r.MediaContainer.Directory[0]
	if string(d.Refreshing) != `"1"` {
		t.Errorf("Refreshing = %q", d.Refreshing)
	}
	if string(d.ScannedAt) != "1716000000" {
		t.Errorf("ScannedAt = %q", d.ScannedAt)
	}
}
