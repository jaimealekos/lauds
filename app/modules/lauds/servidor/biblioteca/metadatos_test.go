package biblioteca

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"

	"lauds/modules/lauds/servidor/indice"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/sesiones"
)

// consultaDe analiza el RawQuery guardado de una petición a Plex.
func consultaDe(t *testing.T, p peticion) url.Values {
	t.Helper()
	v, err := url.ParseQuery(p.raw)
	if err != nil {
		t.Fatalf("query ilegible %q: %v", p.raw, err)
	}
	return v
}

// comprobarConsulta compara la query de la última petición con la esperada.
func comprobarConsulta(t *testing.T, f *plexFalso, esperada url.Values) peticion {
	t.Helper()
	vistas := f.vistas()
	if len(vistas) == 0 {
		t.Fatal("Plex no recibió nada")
	}
	ultima := vistas[len(vistas)-1]
	if got := consultaDe(t, ultima); !reflect.DeepEqual(got, esperada) {
		t.Errorf("query = %#v; se esperaba %#v", got, esperada)
	}
	return ultima
}

func TestTextoJS(t *testing.T) {
	casos := []struct {
		crudo    string
		esperado string
	}{
		{"", ""},
		{"null", ""},
		{`"x"`, "x"},
		{`"5"`, "5"},
		{"5", "5"},
		{"true", "true"},
		{"false", "false"},
		{"[1,2]", "1,2"},
		{"[]", ""},
		{`["a",null,1]`, "a,,1"},
		{"[[1,2],[3]]", "1,2,3"},
		{"{}", "[object Object]"},
		{`{"a":1}`, "[object Object]"},
		{"-3.5", "-3.5"},
	}
	for _, caso := range casos {
		if got := textoJS(json.RawMessage(caso.crudo)); got != caso.esperado {
			t.Errorf("textoJS(%q) = %q; se esperaba %q", caso.crudo, got, caso.esperado)
		}
	}
}

func TestValorar(t *testing.T) {
	reg := capturarRegistro(t)

	casos := []struct {
		nombre string
		cuerpo string
		rating string
	}{
		{"ocho", `{"rating":8}`, "8"},
		{"null", `{"rating":null}`, "-1"},
		{"negativo", `{"rating":-3}`, "-3"},
		{"decimal", `{"rating":7.5}`, "7.5"},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			f := nuevoPlexFalso(t, porCamino(respuestas{}))
			e, _, id := montar(t, f)
			_, rec := pedir(e, http.MethodPut, "/api/rate/1234", caso.cuerpo, id, xgb())
			if rec.Code != http.StatusOK {
				t.Fatalf("estado = %d (%s)", rec.Code, rec.Body.String())
			}
			comprobarJSON(t, rec, `{"ok":true}`)
			ultima := comprobarConsulta(t, f, url.Values{
				"key":        {"1234"},
				"identifier": {"com.plexapp.plugins.library"},
				"rating":     {caso.rating},
			})
			if ultima.metodo != http.MethodPut || ultima.uri != "/:/rate" {
				t.Errorf("petición = %#v", ultima)
			}
		})
	}

	t.Run("rating texto", func(t *testing.T) {
		f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) {
			t.Errorf("Plex recibió %s %s con un rating inválido", r.Method, r.URL.RequestURI())
		})
		e, _, id := montar(t, f)
		_, rec := pedir(e, http.MethodPut, "/api/rate/1234", `{"rating":"8"}`, id, xgb())
		comprobarError(t, rec, http.StatusBadRequest, "JSON inválido")
		if len(f.vistas()) != 0 {
			t.Errorf("Plex recibió %d peticiones", len(f.vistas()))
		}
	})
	sinSecreto(t, reg)
}

// pistaDe devuelve la primera pista del índice comprimido, o nil.
func pistaDe(t *testing.T, gz []byte) map[string]any {
	t.Helper()
	var v struct {
		Pistas []map[string]any `json:"tracks"`
	}
	if err := json.Unmarshal(descomprimir(t, gz), &v); err != nil {
		t.Fatalf("el índice no es JSON: %v", err)
	}
	if len(v.Pistas) == 0 {
		return nil
	}
	return v.Pistas[0]
}

// indiceConPista monta un Plex falso cuya sección 5 trae una sola pista con el
// JSON dado.
func indiceConPista(t *testing.T, pista string) *plexFalso {
	t.Helper()
	return nuevoPlexFalso(t, porCamino(respuestas{
		all: func(seccion int64, tipo string) (int, string) {
			if seccion == 5 && tipo == "10" {
				return 200, `{"MediaContainer":{"totalSize":1,"Metadata":[` + pista + `]}}`
			}
			return 200, `{"MediaContainer":{"size":0}}`
		},
	}))
}

func TestValorarIndice(t *testing.T) {
	reg := capturarRegistro(t)
	f := indiceConPista(t, `{"ratingKey":"1234","title":"p"}`)
	e, _, id := montar(t, f)

	obtener := func() map[string]any {
		_, rec := pedir(e, http.MethodGet, "/api/library/index?section=5", "", id, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("índice: estado = %d (%s)", rec.Code, rec.Body.String())
		}
		return pistaDe(t, rec.Body.Bytes())
	}
	if pista := obtener(); pista == nil {
		t.Fatal("el índice no trae la pista")
	}

	_, rec := pedir(e, http.MethodPut, "/api/rate/1234", `{"rating":8}`, id, xgb())
	if rec.Code != http.StatusOK {
		t.Fatalf("rate: estado = %d (%s)", rec.Code, rec.Body.String())
	}
	esperarA(t, func() bool {
		pista := obtener()
		return pista != nil && pista["r"] == float64(8)
	})

	_, rec = pedir(e, http.MethodPut, "/api/rate/1234", `{"rating":null}`, id, xgb())
	if rec.Code != http.StatusOK {
		t.Fatalf("rate null: estado = %d (%s)", rec.Code, rec.Body.String())
	}
	esperarA(t, func() bool {
		pista := obtener()
		if pista == nil {
			return false
		}
		_, hay := pista["r"]
		return !hay
	})
	sinSecreto(t, reg)
}

func TestValorarErrores(t *testing.T) {
	reg := capturarRegistro(t)

	comprobarNota := func(t *testing.T, rutas *Rutas, base string) {
		t.Helper()
		publicado, err := rutas.Indice.Obtener(context.Background(),
			plex.Servidor{BaseURI: base, Token: tokenSecreto, MachineID: "maquina-1"},
			indice.Seccion{ID: 5, Titulo: "Música"}, false)
		if err != nil {
			t.Fatalf("Obtener devolvió error: %v", err)
		}
		pista := pistaDe(t, publicado.GZ)
		if pista == nil || pista["r"] != float64(5) {
			t.Errorf("la nota del índice = %#v; se esperaba 5", pista)
		}
	}

	t.Run("Plex rechaza", func(t *testing.T) {
		f := nuevoPlexFalso(t, porCamino(respuestas{
			rate: func() (int, string) { return 403, "" },
			all: func(seccion int64, tipo string) (int, string) {
				if seccion == 5 && tipo == "10" {
					return 200, `{"MediaContainer":{"totalSize":1,"Metadata":[{"ratingKey":"1234","title":"p","userRating":5}]}}`
				}
				return 200, `{"MediaContainer":{"size":0}}`
			},
		}))
		e, rutas, id := montar(t, f)
		if _, rec := pedir(e, http.MethodGet, "/api/library/index?section=5", "", id, nil); rec.Code != http.StatusOK {
			t.Fatalf("no se construyó el índice: %d", rec.Code)
		}
		_, rec := pedir(e, http.MethodPut, "/api/rate/1234", `{"rating":8}`, id, xgb())
		comprobarError(t, rec, 403, "No se pudo valorar")
		comprobarNota(t, rutas, f.srv.URL)
	})

	t.Run("puerto cerrado", func(t *testing.T) {
		f := indiceConPista(t, `{"ratingKey":"1234","title":"p","userRating":5}`)
		e, rutas, id := montar(t, f)
		if _, rec := pedir(e, http.MethodGet, "/api/library/index?section=5", "", id, nil); rec.Code != http.StatusOK {
			t.Fatalf("no se construyó el índice: %d", rec.Code)
		}
		cerrado := puertoCerrado(t)
		if !rutas.Sesiones.Actualizar(id, func(s *sesiones.Sesion) { s.Server.BaseURI = cerrado }) {
			t.Fatal("no se pudo cambiar el servidor")
		}
		_, rec := pedir(e, http.MethodPut, "/api/rate/1234", `{"rating":8}`, id, xgb())
		comprobarError(t, rec, http.StatusBadGateway, "No se pudo conectar con Plex")
		comprobarNota(t, rutas, f.srv.URL)
	})
	sinSecreto(t, reg)
}

func TestEditar(t *testing.T) {
	reg := capturarRegistro(t)
	f := nuevoPlexFalso(t, porCamino(respuestas{}))
	e, _, id := montar(t, f)

	_, rec := pedir(e, http.MethodPut, "/api/meta/1234",
		`{"fields":{"year":1999,"title":"Sí «x»"}}`, id, xgb())
	if rec.Code != http.StatusOK {
		t.Fatalf("estado = %d (%s)", rec.Code, rec.Body.String())
	}
	comprobarJSON(t, rec, `{"ok":true}`)

	ultima := comprobarConsulta(t, f, url.Values{
		"title.value":  {"Sí «x»"},
		"title.locked": {"1"},
		"year.value":   {"1999"},
		"year.locked":  {"1"},
	})
	if ultima.metodo != http.MethodPut || ultima.uri != "/library/metadata/1234" {
		t.Errorf("petición = %#v", ultima)
	}
	sinSecreto(t, reg)
}

func TestEditarFormaBloqueada(t *testing.T) {
	reg := capturarRegistro(t)
	casos := []struct {
		nombre   string
		cuerpo   string
		esperada url.Values
	}{
		{
			"desbloqueado",
			`{"fields":{"title":{"value":"x","locked":false}}}`,
			url.Values{"title.value": {"x"}, "title.locked": {"0"}},
		},
		{
			"bloqueado",
			`{"fields":{"title":{"value":"x","locked":true}}}`,
			url.Values{"title.value": {"x"}, "title.locked": {"1"}},
		},
		{
			"value null",
			`{"fields":{"title":{"value":null,"locked":true}}}`,
			url.Values{"title.value": {""}, "title.locked": {"1"}},
		},
		{
			"sin locked",
			`{"fields":{"title":{"value":"x"}}}`,
			url.Values{"title.value": {"[object Object]"}, "title.locked": {"1"}},
		},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			f := nuevoPlexFalso(t, porCamino(respuestas{}))
			e, _, id := montar(t, f)
			_, rec := pedir(e, http.MethodPut, "/api/meta/1234", caso.cuerpo, id, xgb())
			if rec.Code != http.StatusOK {
				t.Fatalf("estado = %d (%s)", rec.Code, rec.Body.String())
			}
			comprobarConsulta(t, f, caso.esperada)
		})
	}
	sinSecreto(t, reg)
}

func TestEditarFiltro(t *testing.T) {
	reg := capturarRegistro(t)

	sinNada := []string{
		`{"fields":{"rating":5,"Title":"x","seccion":1}}`,
		`{"fields":{}}`,
		`{}`,
		``,
	}
	for _, cuerpo := range sinNada {
		f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) {
			t.Errorf("Plex recibió %s %s sin campos", r.Method, r.URL.RequestURI())
		})
		e, _, id := montar(t, f)
		_, rec := pedir(e, http.MethodPut, "/api/meta/1234", cuerpo, id, xgb())
		comprobarError(t, rec, http.StatusBadRequest, "Nada que cambiar")
		if len(f.vistas()) != 0 {
			t.Errorf("Plex recibió %d peticiones con %q", len(f.vistas()), cuerpo)
		}
	}

	t.Run("solo los campos conocidos", func(t *testing.T) {
		f := nuevoPlexFalso(t, porCamino(respuestas{}))
		e, _, id := montar(t, f)
		_, rec := pedir(e, http.MethodPut, "/api/meta/1234",
			`{"fields":{"title":"x","rating":5}}`, id, xgb())
		if rec.Code != http.StatusOK {
			t.Fatalf("estado = %d (%s)", rec.Code, rec.Body.String())
		}
		comprobarConsulta(t, f, url.Values{"title.value": {"x"}, "title.locked": {"1"}})
	})

	t.Run("los seis campos", func(t *testing.T) {
		f := nuevoPlexFalso(t, porCamino(respuestas{}))
		e, _, id := montar(t, f)
		cuerpo := `{"fields":{"title":"a","titleSort":"b","originalTitle":"c",` +
			`"index":1,"year":2000,"summary":"s"}}`
		_, rec := pedir(e, http.MethodPut, "/api/meta/1234", cuerpo, id, xgb())
		if rec.Code != http.StatusOK {
			t.Fatalf("estado = %d (%s)", rec.Code, rec.Body.String())
		}
		consulta := consultaDe(t, f.vistas()[len(f.vistas())-1])
		if len(consulta) != 12 {
			t.Errorf("query con %d claves; se esperaban 12: %#v", len(consulta), consulta)
		}
	})
	sinSecreto(t, reg)
}

func TestEditarValores(t *testing.T) {
	reg := capturarRegistro(t)
	casos := []struct {
		valor    string
		esperado string
	}{
		{`"x"`, "x"},
		{"5", "5"},
		{"true", "true"},
		{"null", ""},
		{"[1,2]", "1,2"},
		{"[]", ""},
		{"{}", "[object Object]"},
		{`"5"`, "5"},
	}
	for _, caso := range casos {
		f := nuevoPlexFalso(t, porCamino(respuestas{}))
		e, _, id := montar(t, f)
		cuerpo := `{"fields":{"title":` + caso.valor + `}}`
		_, rec := pedir(e, http.MethodPut, "/api/meta/1234", cuerpo, id, xgb())
		if rec.Code != http.StatusOK {
			t.Fatalf("valor %s: estado = %d (%s)", caso.valor, rec.Code, rec.Body.String())
		}
		comprobarConsulta(t, f, url.Values{"title.value": {caso.esperado}, "title.locked": {"1"}})
	}

	t.Run("clave codificada", func(t *testing.T) {
		f := nuevoPlexFalso(t, porCamino(respuestas{}))
		e, _, id := montar(t, f)
		_, rec := pedir(e, http.MethodPut, "/api/meta/a%2Fb%20%C3%B1",
			`{"fields":{"title":"x"}}`, id, xgb())
		if rec.Code != http.StatusOK {
			t.Fatalf("estado = %d (%s)", rec.Code, rec.Body.String())
		}
		vistas := f.vistas()
		if vistas[len(vistas)-1].uri != "/library/metadata/a%2Fb%20%C3%B1" {
			t.Errorf("uri = %q", vistas[len(vistas)-1].uri)
		}
	})
	sinSecreto(t, reg)
}

func TestEditarErrores(t *testing.T) {
	reg := capturarRegistro(t)
	cuerpo := `{"fields":{"title":"x"}}`

	casos := []struct {
		nombre  string
		estado  int
		mensaje string
	}{
		{"Plex 400", 400, "Plex rechazó el cambio (400)"},
		{"Plex 502", 502, "Plex rechazó el cambio (502)"},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			f := nuevoPlexFalso(t, porCamino(respuestas{
				metadata: func(clave string) (int, string) { return caso.estado, "" },
			}))
			e, _, id := montar(t, f)
			_, rec := pedir(e, http.MethodPut, "/api/meta/1234", cuerpo, id, xgb())
			comprobarError(t, rec, caso.estado, caso.mensaje)
		})
	}

	t.Run("puerto cerrado", func(t *testing.T) {
		e, _, id := montarBase(t, puertoCerrado(t))
		_, rec := pedir(e, http.MethodPut, "/api/meta/1234", cuerpo, id, xgb())
		comprobarError(t, rec, http.StatusBadGateway, "No se pudo conectar con Plex")
	})

	t.Run("cuerpo null", func(t *testing.T) {
		f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) {
			t.Errorf("Plex recibió %s %s con null", r.Method, r.URL.RequestURI())
		})
		e, _, id := montar(t, f)
		_, rec := pedir(e, http.MethodPut, "/api/meta/1234", "null", id, xgb())
		comprobarError(t, rec, http.StatusBadRequest, "JSON inválido")
	})

	t.Run("cuerpo demasiado grande", func(t *testing.T) {
		f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) {
			t.Errorf("Plex recibió %s %s con el cuerpo pasado", r.Method, r.URL.RequestURI())
		})
		e, _, id := montar(t, f)
		grande := `{"fields":{"title":"` + strings.Repeat("x", 5*1024*1024) + `"}}`
		_, rec := pedir(e, http.MethodPut, "/api/meta/1234", grande, id, xgb())
		comprobarError(t, rec, http.StatusRequestEntityTooLarge, "Cuerpo demasiado grande")
	})
	sinSecreto(t, reg)
}

func TestEditarTanda(t *testing.T) {
	reg := capturarRegistro(t)
	var mu sync.Mutex
	llamadas := 0
	f := nuevoPlexFalso(t, porCamino(respuestas{
		metadata: func(clave string) (int, string) {
			mu.Lock()
			llamadas++
			n := llamadas
			mu.Unlock()
			if n == 2 {
				return 400, ""
			}
			return 200, ""
		},
	}))
	e, _, id := montar(t, f)

	cuerpo := `{"edits":[` +
		`{"key":1,"fields":{"title":"a"}},` +
		`{"key":2,"fields":{"title":"b"}},` +
		`{"key":3,"fields":{"title":"c"}}]}`
	_, rec := pedir(e, http.MethodPost, "/api/meta/batch", cuerpo, id, xgb())
	if rec.Code != http.StatusOK {
		t.Fatalf("estado = %d (%s)", rec.Code, rec.Body.String())
	}
	comprobarJSON(t, rec,
		`{"ok":true,"hechos":2,"errores":[{"key":2,"error":"Plex rechazó el cambio (400)"}]}`)

	var uriPedidas []string
	for _, v := range f.vistas() {
		if strings.HasPrefix(v.uri, "/library/metadata/") {
			uriPedidas = append(uriPedidas, v.uri)
		}
	}
	esperadas := []string{"/library/metadata/1", "/library/metadata/2", "/library/metadata/3"}
	if !reflect.DeepEqual(uriPedidas, esperadas) {
		t.Errorf("PUT = %#v; se esperaban %#v", uriPedidas, esperadas)
	}
	sinSecreto(t, reg)
}

// cuerpoTandaN arma un cuerpo con n ediciones.
func cuerpoTandaN(n int) string {
	var b strings.Builder
	b.WriteString(`{"edits":[`)
	for i := 0; i < n; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `{"key":%d,"fields":{"title":"x"}}`, i)
	}
	b.WriteString(`]}`)
	return b.String()
}

func TestTandaTopes(t *testing.T) {
	reg := capturarRegistro(t)

	sinNada := []string{`{}`, `{"edits":null}`, `{"edits":[]}`}
	for _, cuerpo := range sinNada {
		f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) {
			t.Errorf("Plex recibió %s %s sin ediciones", r.Method, r.URL.RequestURI())
		})
		e, _, id := montar(t, f)
		_, rec := pedir(e, http.MethodPost, "/api/meta/batch", cuerpo, id, xgb())
		comprobarError(t, rec, http.StatusBadRequest, "Nada que cambiar")
		if len(f.vistas()) != 0 {
			t.Errorf("Plex recibió %d peticiones con %q", len(f.vistas()), cuerpo)
		}
	}

	t.Run("edits no es lista", func(t *testing.T) {
		f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) {
			t.Errorf("Plex recibió %s %s con edits inválido", r.Method, r.URL.RequestURI())
		})
		e, _, id := montar(t, f)
		_, rec := pedir(e, http.MethodPost, "/api/meta/batch", `{"edits":"x"}`, id, xgb())
		comprobarError(t, rec, http.StatusBadRequest, "JSON inválido")
	})

	t.Run("más de 2000", func(t *testing.T) {
		f := nuevoPlexFalso(t, func(w http.ResponseWriter, r *http.Request) {
			t.Errorf("Plex recibió %s %s con demasiadas ediciones", r.Method, r.URL.RequestURI())
		})
		e, _, id := montar(t, f)
		_, rec := pedir(e, http.MethodPost, "/api/meta/batch", cuerpoTandaN(2001), id, xgb())
		comprobarError(t, rec, http.StatusBadRequest, "Demasiados cambios de una vez")
		if len(f.vistas()) != 0 {
			t.Errorf("Plex recibió %d peticiones", len(f.vistas()))
		}
	})

	t.Run("2000 exactas", func(t *testing.T) {
		f := nuevoPlexFalso(t, porCamino(respuestas{}))
		e, _, id := montar(t, f)
		_, rec := pedir(e, http.MethodPost, "/api/meta/batch", cuerpoTandaN(2000), id, xgb())
		if rec.Code != http.StatusOK {
			t.Fatalf("estado = %d (%s)", rec.Code, rec.Body.String())
		}
		var respuesta map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &respuesta); err != nil {
			t.Fatalf("respuesta no es JSON: %v", err)
		}
		if respuesta["hechos"] != float64(2000) {
			t.Errorf("hechos = %#v", respuesta["hechos"])
		}
		errores, ok := respuesta["errores"].([]any)
		if !ok || len(errores) != 0 {
			t.Errorf("errores = %#v; se esperaba [] y no null", respuesta["errores"])
		}
	})
	sinSecreto(t, reg)
}
