package medios

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/web"
)

// pistaHandler responde siempre 200 con el cuerpo dado, sin Content-Type.
func pistaHandler(cuerpo string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) { jsonPlex(w, cuerpo) }
}

// comprobarSinSecreto exige que ni la respuesta ni el registro lleven el token.
func comprobarSinSecreto(t *testing.T, e *entorno, rec *httptest.ResponseRecorder) {
	t.Helper()
	if strings.Contains(rec.Body.String(), "TOKEN-SECRETO") {
		t.Errorf("el cuerpo lleva TOKEN-SECRETO: %q", rec.Body.String())
	}
	for nombre, valores := range rec.Header() {
		for _, valor := range valores {
			if strings.Contains(nombre, "TOKEN-SECRETO") || strings.Contains(valor, "TOKEN-SECRETO") {
				t.Errorf("la cabecera %s lleva TOKEN-SECRETO", nombre)
			}
		}
	}
	if strings.Contains(e.registro.String(), "TOKEN-SECRETO") {
		t.Errorf("el registro lleva TOKEN-SECRETO: %q", e.registro.String())
	}
}

// jsonIgual compara dos cuerpos como JSON ya analizado.
func jsonIgual(a, b []byte) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

// primerMetadata saca el primer elemento de MediaContainer.Metadata.
func primerMetadata(t *testing.T, cuerpo string) string {
	t.Helper()
	var raiz struct {
		MediaContainer struct {
			Metadata []json.RawMessage `json:"Metadata"`
		} `json:"MediaContainer"`
	}
	if err := json.Unmarshal([]byte(cuerpo), &raiz); err != nil {
		t.Fatalf("no se pudo extraer Metadata de %q: %v", cuerpo, err)
	}
	if len(raiz.MediaContainer.Metadata) == 0 {
		t.Fatalf("sin Metadata en %q", cuerpo)
	}
	return string(raiz.MediaContainer.Metadata[0])
}

// comprobarForma exige estado y cuerpo (bytes o JSON igual) o mensaje de error.
func comprobarForma(t *testing.T, cual string, rec *httptest.ResponseRecorder, estado int, cuerpo, mensaje string, comoBytes bool) {
	t.Helper()
	if estado == 0 {
		return
	}
	if rec.Code != estado {
		t.Errorf("%s: estado = %d, se esperaba %d (cuerpo %q)", cual, rec.Code, estado, rec.Body.String())
		return
	}
	if estado == http.StatusInternalServerError {
		// El texto del fallo interno se queda en el registro.
		mensaje = "Error interno"
	}
	if mensaje != "" {
		var m map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil || m["error"] != mensaje {
			t.Errorf("%s: error = %q, se esperaba %q", cual, rec.Body.String(), mensaje)
		}
		return
	}
	if comoBytes {
		if rec.Body.String() != cuerpo {
			t.Errorf("%s: cuerpo = %q, se esperaba %q", cual, rec.Body.String(), cuerpo)
		}
		return
	}
	if !jsonIgual(rec.Body.Bytes(), []byte(cuerpo)) {
		t.Errorf("%s: cuerpo = %q, se esperaba JSON igual a %q", cual, rec.Body.String(), cuerpo)
	}
}

// TestTecEjemplo comprueba /api/tec/:key con la pista de ejemplo.
func TestTecEjemplo(t *testing.T) {
	e := nuevoEntorno(t, pistaHandler(pistaEjemplo))
	rec := e.pedir("GET", "/api/tec/123", "sesion-de-prueba")
	if rec.Code != 200 {
		t.Fatalf("estado = %d, se esperaba 200 (%q)", rec.Code, rec.Body.String())
	}
	if esperado := `{"codec":"flac","br":1015,"hz":96000,"bd":24,"ch":2}`; rec.Body.String() != esperado {
		t.Errorf("cuerpo = %q, se esperaba %q", rec.Body.String(), esperado)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Errorf("Content-Type = %q", ct)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control = %q, se esperaba no-store", cc)
	}
	req := e.plex.ultima()
	if req == nil || req.Method != "GET" || req.RequestURI != "/library/metadata/123" {
		t.Errorf("Plex recibió %+v", req)
	}
	if req != nil && req.Header.Get("X-Plex-Token") != "TOKEN-SECRETO" {
		t.Errorf("X-Plex-Token = %q", req.Header.Get("X-Plex-Token"))
	}
	comprobarSinSecreto(t, e, rec)
}

// TestCacheTec comprueba que dos peticiones seguidas a la misma clave solo
// piden una vez a Plex.
func TestCacheTec(t *testing.T) {
	e := nuevoEntorno(t, pistaHandler(pistaEjemplo))
	r1 := e.pedir("GET", "/api/tec/123", "sesion-de-prueba")
	r2 := e.pedir("GET", "/api/tec/123", "sesion-de-prueba")
	if r1.Code != 200 || r2.Code != 200 {
		t.Fatalf("estados = %d y %d, se esperaban 200", r1.Code, r2.Code)
	}
	if r1.Body.String() != r2.Body.String() {
		t.Errorf("cuerpos distintos: %q y %q", r1.Body.String(), r2.Body.String())
	}
	if e.plex.contar() != 1 {
		t.Errorf("peticiones a Plex = %d, se esperaba 1", e.plex.contar())
	}
	comprobarSinSecreto(t, e, r2)
}

// TestCacheTecPorServidor comprueba que la caché va por servidor: el mismo
// ratingKey en otro Plex es otra pista, y dos sesiones del mismo Plex la comparten.
func TestCacheTecPorServidor(t *testing.T) {
	pf1 := &plexFalso{manejador: pistaHandler(pistaEjemplo)}
	pf1.servidor = httptest.NewServer(pf1)
	t.Cleanup(pf1.servidor.Close)
	pf2 := &plexFalso{manejador: pistaHandler(strings.ReplaceAll(pistaEjemplo, `"codec":"flac"`, `"codec":"mp3"`))}
	pf2.servidor = httptest.NewServer(pf2)
	t.Cleanup(pf2.servidor.Close)

	dir := t.TempDir()
	almacen := cargarAlmacen(t, dir, map[string]*plex.Servidor{
		"sesion-de-prueba": {BaseURI: pf1.servidor.URL, Token: "TOKEN-SECRETO", Nombre: "Prueba", MachineID: "m1"},
		"sesion-dos":       {BaseURI: pf2.servidor.URL, Token: "OTRO", Nombre: "Otra", MachineID: "m2"},
		"sesion-tres":      {BaseURI: pf1.servidor.URL, Token: "TOKEN-SECRETO", Nombre: "Prueba", MachineID: "m1"},
	})
	rutas := &Rutas{Plex: plex.Nuevo("id-prueba"), Sesiones: almacen}
	enrutador := web.NuevoEnrutador()
	rutas.Registrar(enrutador)

	r1 := atender(enrutador, "GET", "/api/tec/123", "sesion-de-prueba")
	r2 := atender(enrutador, "GET", "/api/tec/123", "sesion-dos")
	r3 := atender(enrutador, "GET", "/api/tec/123", "sesion-tres")
	if r1.Code != 200 || r2.Code != 200 || r3.Code != 200 {
		t.Fatalf("estados = %d, %d y %d, se esperaban 200", r1.Code, r2.Code, r3.Code)
	}
	if r1.Body.String() == r2.Body.String() {
		t.Errorf("el segundo servidor recibió la ficha del primero: %q", r2.Body.String())
	}
	if r1.Body.String() != r3.Body.String() {
		t.Errorf("cuerpos distintos en el mismo servidor: %q y %q", r1.Body.String(), r3.Body.String())
	}
	if pf1.contar() != 1 || pf2.contar() != 1 {
		t.Errorf("peticiones = %d y %d, se esperaban 1 y 1", pf1.contar(), pf2.contar())
	}
}

// TestExpulsionTec comprueba la expulsión de la clave más antigua.
func TestExpulsionTec(t *testing.T) {
	e := nuevoEntorno(t, pistaHandler(pistaEjemplo))
	e.rutas.topeTec = 2
	var rec *httptest.ResponseRecorder
	for _, clave := range []string{"a", "b", "c", "a", "c", "b"} {
		rec = e.pedir("GET", "/api/tec/"+clave, "sesion-de-prueba")
		if rec.Code != 200 {
			t.Fatalf("estado para %q = %d (%q)", clave, rec.Code, rec.Body.String())
		}
	}
	if e.plex.contar() != 5 {
		t.Errorf("peticiones a Plex = %d, se esperaban 5", e.plex.contar())
	}
	e.rutas.mu.Lock()
	orden := append([]string(nil), e.rutas.ordenTec...)
	_, tieneA := e.rutas.cacheTec[claveTec("m1", "a")]
	_, tieneB := e.rutas.cacheTec[claveTec("m1", "b")]
	tam := len(e.rutas.cacheTec)
	e.rutas.mu.Unlock()
	if tam != 2 || !tieneA || !tieneB {
		t.Errorf("cacheTec = %d entradas (a=%v b=%v), se esperaban a y b", tam, tieneA, tieneB)
	}
	if !reflect.DeepEqual(orden, []string{claveTec("m1", "a"), claveTec("m1", "b")}) {
		t.Errorf("ordenTec = %v, se esperaba [a b]", orden)
	}
	comprobarSinSecreto(t, e, rec)
}

// TestTecCodificada comprueba que la clave se codifica y luego sale de la caché.
func TestTecCodificada(t *testing.T) {
	e := nuevoEntorno(t, pistaHandler(pistaEjemplo))
	r1 := e.pedir("GET", "/api/tec/a%20b%2Fc", "sesion-de-prueba")
	if r1.Code != 200 {
		t.Fatalf("estado = %d (%q)", r1.Code, r1.Body.String())
	}
	req := e.plex.ultima()
	if req == nil || req.RequestURI != "/library/metadata/a%20b%2Fc" {
		t.Errorf("RequestURI = %q, se esperaba /library/metadata/a%%20b%%2Fc", req.RequestURI)
	}
	r2 := e.pedir("GET", "/api/tec/a%20b%2Fc", "sesion-de-prueba")
	if r2.Code != 200 || e.plex.contar() != 1 {
		t.Errorf("repetir la petición hizo %d peticiones a Plex", e.plex.contar())
	}
}

// TestTecErrores comprueba los cuatro fallos que dan 502 sin guardar caché.
func TestTecErrores(t *testing.T) {
	t.Run("Plex 500", func(t *testing.T) {
		e := nuevoEntorno(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header()["Content-Type"] = nil
			w.WriteHeader(http.StatusInternalServerError)
		})
		comprobarError(t, e.pedir("GET", "/api/tec/123", "sesion-de-prueba"), 502, "No se pudo consultar la pista")
		comprobarCacheVacia(t, e)
	})
	t.Run("cuerpo no JSON", func(t *testing.T) {
		e := nuevoEntorno(t, pistaHandler("{mal"))
		comprobarError(t, e.pedir("GET", "/api/tec/123", "sesion-de-prueba"), 502, "No se pudo consultar la pista")
		comprobarCacheVacia(t, e)
	})
	t.Run("puerto cerrado", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		base := srv.URL
		srv.Close()
		e := montarEntorno(t, base, nil)
		comprobarError(t, e.pedir("GET", "/api/tec/123", "sesion-de-prueba"), 502, "No se pudo consultar la pista")
		comprobarCacheVacia(t, e)
		comprobarSinSecreto(t, e, httptest.NewRecorder())
	})
	t.Run("plazo", func(t *testing.T) {
		e := nuevoEntorno(t, func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
		e.rutas.plazoTec = 50 * time.Millisecond
		comprobarError(t, e.pedir("GET", "/api/tec/123", "sesion-de-prueba"), 502, "No se pudo consultar la pista")
		comprobarCacheVacia(t, e)
	})
}

// comprobarCacheVacia exige que la caché de fichas no tenga nada.
func comprobarCacheVacia(t *testing.T, e *entorno) {
	t.Helper()
	e.rutas.mu.Lock()
	tam := len(e.rutas.cacheTec)
	e.rutas.mu.Unlock()
	if tam != 0 {
		t.Errorf("cacheTec = %d entradas, se esperaba vacía", tam)
	}
}

// TestFormasRespuesta recorre las formas de la respuesta de Plex para la ficha
// y la pista.
func TestFormasRespuesta(t *testing.T) {
	C := func(x string) string { return `{"MediaContainer":` + x + `}` }
	M := func(x string) string { return C(`{"Metadata":` + x + `}`) }
	ME := func(x string) string { return M(`[{"Media":` + x + `}]`) }
	P := func(x string) string { return ME(`[{"Part":` + x + `}]`) }
	S := func(x string) string { return P(`[{"Stream":` + x + `}]`) }

	const NI = " is not iterable (cannot read property Symbol(Symbol.iterator))"
	const TL = `(st.codec || m.audioCodec || "").toLowerCase is not a function`
	const noPista = "No se pudo consultar la pista"

	type forma struct {
		nombre      string
		cuerpo      string
		tecEstado   int
		tecCuerpo   string
		tecError    string
		tecBytes    bool
		trackEstado int
		trackCuerpo string
		trackError  string
		trackT      bool
	}
	casos := []forma{
		{"vacío", "", 502, "", noPista, false, 500, "", "Cannot read properties of undefined (reading 'Metadata')", false},
		{"null", "null", 502, "", noPista, false, 500, "", "Cannot read properties of null (reading 'MediaContainer')", false},
		{"5", "5", 502, "", noPista, false, 500, "", "Cannot read properties of undefined (reading 'Metadata')", false},
		{"[]", "[]", 502, "", noPista, false, 500, "", "Cannot read properties of undefined (reading 'Metadata')", false},
		{"{}", "{}", 502, "", noPista, false, 500, "", "Cannot read properties of undefined (reading 'Metadata')", false},
		{"C(null)", C("null"), 502, "", noPista, false, 500, "", "Cannot read properties of null (reading 'Metadata')", false},
		{"C(5)", C("5"), 404, "", "Pista no encontrada", false, 404, "", "Pista no encontrada", false},
		{"C([])", C("[]"), 404, "", "Pista no encontrada", false, 404, "", "Pista no encontrada", false},
		{"M(null)", M("null"), 404, "", "Pista no encontrada", false, 404, "", "Pista no encontrada", false},
		{"M([])", M("[]"), 404, "", "Pista no encontrada", false, 404, "", "Pista no encontrada", false},
		{`M("")`, M(`""`), 404, "", "Pista no encontrada", false, 404, "", "Pista no encontrada", false},
		{"M([null])", M("[null]"), 404, "", "Pista no encontrada", false, 404, "", "Pista no encontrada", false},
		{"M([0])", M("[0]"), 404, "", "Pista no encontrada", false, 404, "", "Pista no encontrada", false},
		{"M(true)", M("true"), 404, "", "Pista no encontrada", false, 404, "", "Pista no encontrada", false},
		{`M({"0":null})`, M(`{"0":null}`), 404, "", "Pista no encontrada", false, 404, "", "Pista no encontrada", false},
		{"M([5])", M("[5]"), 200, `{}`, "", true, 200, `{"track":5}`, "", false},
		{`M("abc")`, M(`"abc"`), 200, `{}`, "", true, 200, `{"track":"a"}`, "", false},
		{"M(astral)", M(`"\ud83d\ude00x"`), 200, `{}`, "", true, 200, `{"track":"\ud83d"}`, "", false},
		{`M({"0":{"a":1}})`, M(`{"0":{"a":1}}`), 200, `{}`, "", true, 200, `{"track":{"a":1}}`, "", false},
		{"M([{}])", M("[{}]"), 200, `{}`, "", true, 200, `{"track":{}}`, "", false},
		{"ME(ab)", ME(`"ab"`), 200, `{}`, "", true, 0, "", "", true},
		{"ME(false)", ME("false"), 200, `{}`, "", true, 0, "", "", true},
		{"ME([5])", ME("[5]"), 200, `{}`, "", true, 0, "", "", true},
		{`S("abc")`, S(`"abc"`), 200, `{}`, "", true, 0, "", "", true},
		{`S([{"streamType":"2"}])`, S(`[{"streamType":"2"}]`), 200, `{}`, "", true, 0, "", "", true},
		{"ME(5)", ME("5"), 500, "", "number 5" + NI, false, 0, "", "", true},
		{"P(5)", P("5"), 500, "", "number 5" + NI, false, 0, "", "", true},
		{"ME(1e21)", ME("1e21"), 500, "", "number 1e+21" + NI, false, 0, "", "", true},
		{"ME(1e400)", ME("1e400"), 500, "", "number Infinity" + NI, false, 0, "", "", false},
		{"ME(true)", ME("true"), 500, "", "boolean true" + NI, false, 0, "", "", true},
		{"ME({})", ME("{}"), 500, "", "object" + NI, false, 0, "", "", true},
		{"S({})", S("{}"), 500, "", "object" + NI, false, 0, "", "", true},
		{"ME([null])", ME("[null]"), 500, "", "Cannot read properties of null (reading 'Part')", false, 0, "", "", true},
		{"P([null])", P("[null]"), 500, "", "Cannot read properties of null (reading 'Stream')", false, 0, "", "", true},
		{"S([null])", S("[null]"), 500, "", "Cannot read properties of null (reading 'streamType')", false, 0, "", "", true},
		{"S(streamType 2)", S(`[{"streamType":2}]`), 200, `{"codec":"","br":0,"hz":0,"bd":0,"ch":0}`, "", true, 0, "", "", true},
		{"S(codec 5)", S(`[{"streamType":2.0,"codec":5}]`), 500, "", TL, false, 0, "", "", true},
		{"S(codec [])", S(`[{"streamType":2,"codec":[]}]`), 500, "", TL, false, 0, "", "", true},
		{"F1", ME(`[{"audioCodec":"FLAC","bitrate":1000,"audioChannels":2,"Part":[{"Stream":[{"streamType":1,"codec":"h264"},{"streamType":2,"codec":"","bitrate":0,"samplingRate":44100,"bitDepth":16,"channels":0}]}]}]`), 200, `{"codec":"flac","br":1000,"hz":44100,"bd":16,"ch":2}`, "", true, 0, "", "", true},
		{"F2", ME(`[{"audioCodec":{},"Part":[{"Stream":[{"streamType":2,"codec":""}]}]}]`), 500, "", TL, false, 0, "", "", true},
		{"F3", S(`[{"streamType":2,"codec":"MP3","bitrate":"320","samplingRate":{"a":1},"bitDepth":[],"channels":true}]`), 200, `{"codec":"mp3","br":"320","hz":{"a":1},"bd":[],"ch":true}`, "", true, 0, "", "", true},
		{"F4", ME(`[{"Part":[{"Stream":[{"streamType":2,"codec":"flac","bitrate":900}]},{"Stream":[{"streamType":2,"codec":"AAC","bitrate":256}]}]}]`), 200, `{"codec":"aac","br":256,"hz":0,"bd":0,"ch":0}`, "", true, 0, "", "", true},
		{"F5", ME(`[{"bitrate":320,"audioChannels":"2","Part":[{"Stream":[{"streamType":2e0,"bitrate":-0,"samplingRate":1e-400,"channels":0}]}]}]`), 200, `{"codec":"","br":320,"hz":0,"bd":0,"ch":"2"}`, "", true, 0, "", "", true},
		{"F6", ME(`[{"Part":[{"Stream":[{"streamType":2,"codec":"FLAC"}]},{"Stream":5}]}]`), 500, "", "number 5" + NI, false, 0, "", "", true},
		{"F7", S(`[{"streamType":2,"codec":"FLAC","bitrate":44100.0}]`), 200, `{"codec":"flac","br":44100,"hz":0,"bd":0,"ch":0}`, "", false, 0, "", "", true},
	}

	for _, caso := range casos {
		caso := caso
		t.Run(caso.nombre, func(t *testing.T) {
			e := nuevoEntorno(t, pistaHandler(caso.cuerpo))
			rec := e.pedir("GET", "/api/tec/1", "sesion-de-prueba")
			comprobarForma(t, "tec", rec, caso.tecEstado, caso.tecCuerpo, caso.tecError, caso.tecBytes)

			e.rutas.mu.Lock()
			_, tiene := e.rutas.cacheTec[claveTec("m1", "1")]
			tam := len(e.rutas.cacheTec)
			e.rutas.mu.Unlock()
			if caso.tecEstado == 200 {
				if !tiene {
					t.Errorf("cacheTec no tiene la clave 1")
				}
			} else if tam != 0 {
				t.Errorf("cacheTec = %d entradas, se esperaba vacía", tam)
			}

			rec = e.pedir("GET", "/api/track/1", "sesion-de-prueba")
			if caso.trackT {
				caso.trackEstado = 200
				caso.trackCuerpo = `{"track":` + primerMetadata(t, caso.cuerpo) + `}`
				caso.trackError = ""
			}
			comprobarForma(t, "track", rec, caso.trackEstado, caso.trackCuerpo, caso.trackError, false)
			comprobarSinSecreto(t, e, rec)
		})
	}
}

// TestTrackEjemplo comprueba /api/track/:key con la pista de ejemplo.
func TestTrackEjemplo(t *testing.T) {
	e := nuevoEntorno(t, pistaHandler(pistaEjemplo))
	rec := e.pedir("GET", "/api/track/123", "sesion-de-prueba")
	if rec.Code != 200 {
		t.Fatalf("estado = %d (%q)", rec.Code, rec.Body.String())
	}
	if esperado := `{"track":` + primerMetadata(t, pistaEjemplo) + `}`; rec.Body.String() != esperado {
		t.Errorf("cuerpo = %q, se esperaba %q", rec.Body.String(), esperado)
	}
	req := e.plex.ultima()
	if req == nil || req.RequestURI != "/library/metadata/123" || req.Header.Get("X-Plex-Token") != "TOKEN-SECRETO" {
		t.Errorf("Plex recibió %+v", req)
	}
	comprobarSinSecreto(t, e, rec)
}

// TestTrackErrores comprueba los errores propios de /api/track/:key.
func TestTrackErrores(t *testing.T) {
	t.Run("Plex 404", func(t *testing.T) {
		e := nuevoEntorno(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header()["Content-Type"] = nil
			w.WriteHeader(http.StatusNotFound)
		})
		comprobarError(t, e.pedir("GET", "/api/track/999999999", "sesion-de-prueba"), 404, "Plex 404 en /library/metadata/999999999")
	})
	t.Run("clave codificada", func(t *testing.T) {
		e := nuevoEntorno(t, pistaHandler(pistaEjemplo))
		e.pedir("GET", "/api/track/a%3Fb", "sesion-de-prueba")
		if req := e.plex.ultima(); req == nil || req.RequestURI != "/library/metadata/a%3Fb" {
			t.Errorf("RequestURI = %q", req.RequestURI)
		}
	})
	t.Run("cuerpo no JSON", func(t *testing.T) {
		e := nuevoEntorno(t, pistaHandler("{mal"))
		comprobarError(t, e.pedir("GET", "/api/track/1", "sesion-de-prueba"), 502, "Respuesta de Plex no es JSON")
	})
	t.Run("puerto cerrado", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		base := srv.URL
		srv.Close()
		e := montarEntorno(t, base, nil)
		comprobarError(t, e.pedir("GET", "/api/track/1", "sesion-de-prueba"), 502, "No se pudo conectar con Plex")
	})
}

// TestConcurrenciaTec comprueba que la caché aguanta peticiones a la vez.
func TestConcurrenciaTec(t *testing.T) {
	e := nuevoEntorno(t, pistaHandler(pistaEjemplo))
	e.rutas.topeTec = 5
	const gorutinas = 20
	var wg sync.WaitGroup
	for i := 0; i < gorutinas; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			clave := strconv.Itoa(i % 10)
			rec := atender(e.enrutador, "GET", "/api/tec/"+clave, "sesion-de-prueba")
			if rec.Code != 200 {
				t.Errorf("clave %s: estado = %d (%q)", clave, rec.Code, rec.Body.String())
				return
			}
			if esperado := `{"codec":"flac","br":1015,"hz":96000,"bd":24,"ch":2}`; rec.Body.String() != esperado {
				t.Errorf("clave %s: cuerpo = %q", clave, rec.Body.String())
			}
		}(i)
	}
	wg.Wait()

	e.rutas.mu.Lock()
	orden := append([]string(nil), e.rutas.ordenTec...)
	tamCache := len(e.rutas.cacheTec)
	vistos := make(map[string]bool)
	for _, clave := range orden {
		if vistos[clave] {
			t.Errorf("clave repetida en ordenTec: %q", clave)
		}
		vistos[clave] = true
		if _, hay := e.rutas.cacheTec[clave]; !hay {
			t.Errorf("ordenTec tiene %q, que no está en cacheTec", clave)
		}
	}
	e.rutas.mu.Unlock()
	if tamCache != len(orden) || tamCache > 5 {
		t.Errorf("cacheTec = %d y ordenTec = %d, se esperaban iguales y como mucho 5", tamCache, len(orden))
	}
}
