package scriptorium

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type computeRespPrueba struct {
	Mode       string `json:"mode"`
	URL        string `json:"url"`
	HasToken   bool   `json:"has_token"`
	StationURL string `json:"station_url"`
}

type computeTestRespPrueba struct {
	OK          bool            `json:"ok"`
	Paused      bool            `json:"paused"`
	Reason      string          `json:"reason"`
	GPU         string          `json:"gpu"`
	Error       string          `json:"error"`
	Issue       string          `json:"issue"`
	IssueDetail string          `json:"issue_detail"`
	Folders     []stationFolder `json:"folders"`
}

func decodeComputeResp(t *testing.T, rec *httptest.ResponseRecorder) computeRespPrueba {
	t.Helper()
	var resp computeRespPrueba
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("respuesta compute no JSON: %q: %v", rec.Body.String(), err)
	}
	return resp
}

func decodeComputeTestResp(t *testing.T, rec *httptest.ResponseRecorder) computeTestRespPrueba {
	t.Helper()
	var resp computeTestRespPrueba
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("respuesta compute/test no JSON: %q: %v", rec.Body.String(), err)
	}
	return resp
}

func rutaCompute(base, nombre string) string {
	return filepath.Join(base, "scriptorium", nombre)
}

func leerComputeArchivo(t *testing.T, ruta string) []byte {
	t.Helper()
	data, err := os.ReadFile(ruta)
	if err != nil {
		t.Fatalf("ReadFile(%s): %v", ruta, err)
	}
	return data
}

func TestComputeGetDefaultsYFicheroSinEnabled(t *testing.T) {
	base := t.TempDir()
	srv := servidorConCarpeta(t, base, compressionSnapshot(time.Now()))
	defer srv.Close()

	rec := doRequest(t, srv.Handler(), http.MethodGet, "/api/scriptorium/compute", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET sin ficheros: código %d: %s", rec.Code, rec.Body.String())
	}
	resp := decodeComputeResp(t, rec)
	if resp.Mode != "server" || resp.URL != "" || resp.HasToken {
		t.Fatalf("GET sin ficheros = %+v, se esperaba server/vacía/sin token", resp)
	}

	estacionPath := rutaCompute(base, computeFileName)
	if err := os.MkdirAll(filepath.Dir(estacionPath), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(estacionPath, []byte(`{"url":"http://x:1"}`), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/scriptorium/compute", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET con url sin enabled: código %d: %s", rec.Code, rec.Body.String())
	}
	resp = decodeComputeResp(t, rec)
	if resp.Mode != "station" || resp.URL != "http://x:1" || resp.HasToken {
		t.Fatalf("GET con url sin enabled = %+v, se esperaba station", resp)
	}
}

func TestComputePutStationYServerConservan(t *testing.T) {
	base := t.TempDir()
	srv := servidorConCarpeta(t, base, compressionSnapshot(time.Now()))
	defer srv.Close()

	estacionPath := rutaCompute(base, computeFileName)
	tokenPath := rutaCompute(base, computeTokenFileName)
	if err := os.MkdirAll(filepath.Dir(estacionPath), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(estacionPath, []byte(`{"url":"http://viejo:1","enabled":false,"nota":"conservar","extra":{"a":1}}`), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	const urlEstacion = "http://192.168.1.20:8099"
	const token = "tok-secreto-123"
	rec := doRequest(t, srv.Handler(), http.MethodPut, "/api/scriptorium/compute",
		fmt.Sprintf(`{"mode":"station","url":%q,"token":%q}`, urlEstacion, token), testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT station: código %d: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), token) {
		t.Fatalf("la respuesta de PUT station contiene el token: %s", rec.Body.String())
	}
	resp := decodeComputeResp(t, rec)
	if resp.Mode != "station" || resp.URL != urlEstacion || !resp.HasToken {
		t.Fatalf("PUT station = %+v", resp)
	}

	tokenData := leerComputeArchivo(t, tokenPath)
	if string(tokenData) != token {
		t.Fatalf("estacion.token = %q, se esperaba %q", tokenData, token)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(tokenPath)
		if err != nil {
			t.Fatalf("Stat token: %v", err)
		}
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("permisos de estacion.token = %o, se esperaba 600", perm)
		}
	}
	var guardado map[string]json.RawMessage
	if err := json.Unmarshal(leerComputeArchivo(t, estacionPath), &guardado); err != nil {
		t.Fatalf("estacion.json JSON: %v", err)
	}
	var urlGuardada string
	_ = json.Unmarshal(guardado["url"], &urlGuardada)
	var enabled bool
	_ = json.Unmarshal(guardado["enabled"], &enabled)
	if urlGuardada != urlEstacion || !enabled {
		t.Fatalf("estacion.json = url %q enabled %v", urlGuardada, enabled)
	}
	for _, clave := range []string{"nota", "extra"} {
		if _, ok := guardado[clave]; !ok {
			t.Fatalf("estacion.json perdió la clave desconocida %q", clave)
		}
	}

	rec = doRequest(t, srv.Handler(), http.MethodPut, "/api/scriptorium/compute",
		`{"mode":"server","url":"http://ignorada:2","token":"otro-token"}`, testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT server: código %d: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "tok-secreto-123") || strings.Contains(rec.Body.String(), "otro-token") {
		t.Fatalf("la respuesta de PUT server contiene un token: %s", rec.Body.String())
	}
	resp = decodeComputeResp(t, rec)
	if resp.Mode != "server" || resp.URL != urlEstacion || !resp.HasToken {
		t.Fatalf("PUT server = %+v, se esperaba server con URL y token conservados", resp)
	}
	if err := json.Unmarshal(leerComputeArchivo(t, estacionPath), &guardado); err != nil {
		t.Fatalf("estacion.json tras server JSON: %v", err)
	}
	_ = json.Unmarshal(guardado["url"], &urlGuardada)
	_ = json.Unmarshal(guardado["enabled"], &enabled)
	if urlGuardada != urlEstacion || enabled {
		t.Fatalf("estacion.json tras server = url %q enabled %v", urlGuardada, enabled)
	}
	if string(leerComputeArchivo(t, tokenPath)) != token {
		t.Fatalf("PUT server cambió estacion.token")
	}

	rec = doRequest(t, srv.Handler(), http.MethodPut, "/api/scriptorium/compute",
		fmt.Sprintf(`{"mode":"station","url":%q}`, urlEstacion), testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT station sin token misma URL: código %d: %s", rec.Code, rec.Body.String())
	}
	resp = decodeComputeResp(t, rec)
	if resp.Mode != "station" || resp.URL != urlEstacion || !resp.HasToken {
		t.Fatalf("PUT station sin token = %+v", resp)
	}
	if string(leerComputeArchivo(t, tokenPath)) != token {
		t.Fatalf("volver a station sin token cambió el token guardado")
	}
}

func TestComputePutErrores400SinTocarFicheros(t *testing.T) {
	base := t.TempDir()
	srv := servidorConCarpeta(t, base, compressionSnapshot(time.Now()))
	defer srv.Close()

	const urlGuardada = "http://192.168.1.20:8099"
	const tokenGuardado = "tok-123"
	rec := doRequest(t, srv.Handler(), http.MethodPut, "/api/scriptorium/compute",
		fmt.Sprintf(`{"mode":"station","url":%q,"token":%q}`, urlGuardada, tokenGuardado), testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT inicial: código %d: %s", rec.Code, rec.Body.String())
	}
	estacionPath := rutaCompute(base, computeFileName)
	tokenPath := rutaCompute(base, computeTokenFileName)
	estacionAntes := leerComputeArchivo(t, estacionPath)
	tokenAntes := leerComputeArchivo(t, tokenPath)

	casos := []struct {
		nombre string
		cuerpo string
	}{
		{"mode desconocido", `{"mode":"otro","url":"http://x:1","token":"x"}`},
		{"mode vacío", `{"mode":"","url":"http://x:1","token":"x"}`},
		{"url sin host", `{"mode":"station","url":"http://","token":"x"}`},
		{"url con puerto y sin host", `{"mode":"station","url":"http://:8099","token":"x"}`},
		{"url ftp", `{"mode":"station","url":"ftp://x:1","token":"x"}`},
		{"url con usuario", `{"mode":"station","url":"http://u:p@x:1","token":"x"}`},
		{"url con consulta", `{"mode":"station","url":"http://x:1/?a=1","token":"x"}`},
		{"url con fragmento", `{"mode":"station","url":"http://x:1/#a","token":"x"}`},
		{"url cambiada sin token", `{"mode":"station","url":"http://otra:1","token":""}`},
		{"url cambiada token ausente", `{"mode":"station","url":"http://otra:1"}`},
		{"clave desconocida", `{"mode":"server","raro":1}`},
		{"json roto", `{`},
	}
	for _, tc := range casos {
		t.Run(tc.nombre, func(t *testing.T) {
			rec := doRequest(t, srv.Handler(), http.MethodPut, "/api/scriptorium/compute", tc.cuerpo, testRemoteLocal)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("código %d, se esperaba 400: %s", rec.Code, rec.Body.String())
			}
			decodeError(t, rec)
			if got := leerComputeArchivo(t, estacionPath); string(got) != string(estacionAntes) {
				t.Fatalf("estacion.json cambió tras 400: %s", got)
			}
			if got := leerComputeArchivo(t, tokenPath); string(got) != string(tokenAntes) {
				t.Fatalf("estacion.token cambió tras 400: %s", got)
			}
		})
	}

	// Sin token guardado y sin token recibido: 400 y sin crear ficheros.
	baseVacia := t.TempDir()
	srvVacio := servidorConCarpeta(t, baseVacia, compressionSnapshot(time.Now()))
	defer srvVacio.Close()
	rec = doRequest(t, srvVacio.Handler(), http.MethodPut, "/api/scriptorium/compute",
		`{"mode":"station","url":"http://x:1"}`, testRemoteLocal)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("station sin token guardado: código %d, se esperaba 400", rec.Code)
	}
	for _, nombre := range []string{computeFileName, computeTokenFileName} {
		if _, err := os.Stat(rutaCompute(baseVacia, nombre)); !os.IsNotExist(err) {
			t.Fatalf("%s no debería existir tras un 400 (err=%v)", nombre, err)
		}
	}

	// Cuerpo mayor de 64 KiB.
	rec = doRequest(t, srv.Handler(), http.MethodPut, "/api/scriptorium/compute",
		`{"mode":"server","url":"`+strings.Repeat("a", maxComputeBody+10)+`"}`, testRemoteLocal)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("cuerpo grande: código %d, se esperaba 413: %s", rec.Code, rec.Body.String())
	}
	if got := leerComputeArchivo(t, estacionPath); string(got) != string(estacionAntes) {
		t.Fatalf("estacion.json cambió tras cuerpo grande")
	}
}

func estacionJSON(extra string) string {
	return `{"protocol":1,"version":"1.0.0","state":"running","profile":{"name":"normal","reason":"","paused":false},"executors":{"ffmpeg":{"available":true,"info":{"nvenc":true}}},"gpu":{"name":"NVIDIA GeForce RTX 3070"}` + extra + `}`
}

func TestComputeTestContraEstacionFalsa(t *testing.T) {
	base := t.TempDir()
	srv := servidorConCarpeta(t, base, compressionSnapshot(time.Now()))
	defer srv.Close()

	const urlGuardada = "http://192.168.1.20:8099"
	const tokenGuardado = "tok-guardado"
	rec := doRequest(t, srv.Handler(), http.MethodPut, "/api/scriptorium/compute",
		fmt.Sprintf(`{"mode":"station","url":%q,"token":%q}`, urlGuardada, tokenGuardado), testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT inicial: código %d: %s", rec.Code, rec.Body.String())
	}
	estacionPath := rutaCompute(base, computeFileName)
	tokenPath := rutaCompute(base, computeTokenFileName)
	estacionAntes := leerComputeArchivo(t, estacionPath)
	tokenAntes := leerComputeArchivo(t, tokenPath)

	const tokenPrueba = "tok-prueba"
	hacerPeticion := func(t *testing.T, urlFalsa string) *httptest.ResponseRecorder {
		t.Helper()
		return doRequest(t, srv.Handler(), http.MethodPost, "/api/scriptorium/compute/test",
			fmt.Sprintf(`{"url":%q,"token":%q}`, urlFalsa, tokenPrueba), testRemoteLocal)
	}

	casos := []struct {
		nombre     string
		handler    http.HandlerFunc
		quieroOK   bool
		quieroPaus bool
		motivo     string
		gpu        string
		errorTexto string
	}{
		{
			nombre: "bien",
			handler: func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/v1/station" ||
					r.Header.Get("Authorization") != "Bearer "+tokenPrueba {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				_, _ = io.WriteString(w, estacionJSON(""))
			},
			quieroOK: true,
			gpu:      "NVIDIA GeForce RTX 3070",
		},
		{
			nombre: "en pausa",
			handler: func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, `{"protocol":1,"version":"1.0.0","state":"paused","profile":{"name":"pausa","reason":"Adobe Premiere Pro abierto","paused":true},"executors":{"ffmpeg":{"available":true,"info":{"nvenc":true}}},"gpu":{"name":"NVIDIA GeForce RTX 3070"}}`)
			},
			quieroOK:   true,
			quieroPaus: true,
			motivo:     "Adobe Premiere Pro abierto",
			gpu:        "NVIDIA GeForce RTX 3070",
		},
		{
			nombre: "401",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = io.WriteString(w, `{"error":{"code":"unauthorized","message":"token malo"}}`)
			},
			errorTexto: "token rechazado",
		},
		{
			nombre: "404",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusNotFound)
			},
			errorTexto: "no es una estación",
		},
		{
			nombre: "json ajeno",
			handler: func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, `{"hola":"mundo"}`)
			},
			errorTexto: "no es una estación",
		},
		{
			nombre: "protocolo 2",
			handler: func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, `{"protocol":2,"version":"1.0.0","state":"running","gpu":{"name":"X"}}`)
			},
			errorTexto: "protocolo distinto de 1",
		},
	}
	for _, tc := range casos {
		t.Run(tc.nombre, func(t *testing.T) {
			falsa := httptest.NewServer(tc.handler)
			defer falsa.Close()
			rec := hacerPeticion(t, falsa.URL)
			if rec.Code != http.StatusOK {
				t.Fatalf("código %d, se esperaba 200: %s", rec.Code, rec.Body.String())
			}
			if strings.Contains(rec.Body.String(), tokenPrueba) {
				t.Fatalf("la respuesta contiene el token: %s", rec.Body.String())
			}
			resp := decodeComputeTestResp(t, rec)
			if resp.OK != tc.quieroOK {
				t.Fatalf("ok = %v, se esperaba %v: %s", resp.OK, tc.quieroOK, rec.Body.String())
			}
			if tc.quieroOK {
				if resp.Paused != tc.quieroPaus || resp.Reason != tc.motivo || resp.GPU != tc.gpu {
					t.Fatalf("respuesta = %+v, se esperaba paused=%v motivo=%q gpu=%q", resp, tc.quieroPaus, tc.motivo, tc.gpu)
				}
			} else if !strings.Contains(resp.Error, tc.errorTexto) {
				t.Fatalf("error = %q, se esperaba que contenga %q", resp.Error, tc.errorTexto)
			}
		})
	}

	// Redirección: no se sigue.
	t.Run("redirección", func(t *testing.T) {
		var destinoHits int32
		mux := http.NewServeMux()
		mux.HandleFunc("/v1/station", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/otra", http.StatusFound)
		})
		mux.HandleFunc("/otra", func(w http.ResponseWriter, r *http.Request) {
			atomic.AddInt32(&destinoHits, 1)
			_, _ = io.WriteString(w, estacionJSON(""))
		})
		falsa := httptest.NewServer(mux)
		defer falsa.Close()
		rec := hacerPeticion(t, falsa.URL)
		if rec.Code != http.StatusOK {
			t.Fatalf("código %d: %s", rec.Code, rec.Body.String())
		}
		resp := decodeComputeTestResp(t, rec)
		if resp.OK || !strings.Contains(resp.Error, "no es una estación") {
			t.Fatalf("redirección = %+v, se esperaba error de no estación", resp)
		}
		if atomic.LoadInt32(&destinoHits) != 0 {
			t.Fatalf("siguió la redirección %d veces", destinoHits)
		}
	})

	// Servidor cerrado.
	t.Run("servidor cerrado", func(t *testing.T) {
		falsa := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		url := falsa.URL
		falsa.Close()
		rec := hacerPeticion(t, url)
		if rec.Code != http.StatusOK {
			t.Fatalf("código %d: %s", rec.Code, rec.Body.String())
		}
		resp := decodeComputeTestResp(t, rec)
		if resp.OK || !strings.Contains(resp.Error, "no responde") {
			t.Fatalf("servidor cerrado = %+v, se esperaba no responde", resp)
		}
	})

	// Respuesta de más de 64 KiB.
	t.Run("respuesta grande", func(t *testing.T) {
		falsa := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, `{"protocol":1,"relleno":"`+strings.Repeat("a", maxStationResponse)+`"}`)
		}))
		defer falsa.Close()
		rec := hacerPeticion(t, falsa.URL)
		resp := decodeComputeTestResp(t, rec)
		if resp.OK || !strings.Contains(resp.Error, "no es una estación") {
			t.Fatalf("respuesta grande = %+v", resp)
		}
	})

	// No se guarda nada y los ficheros siguen igual.
	if got := leerComputeArchivo(t, estacionPath); string(got) != string(estacionAntes) {
		t.Fatalf("estacion.json cambió con las pruebas")
	}
	if got := leerComputeArchivo(t, tokenPath); string(got) != string(tokenAntes) {
		t.Fatalf("estacion.token cambió con las pruebas")
	}

	// Token vacío usa el guardado solo si la URL es la guardada.
	var peticiones int32
	var autorizacion atomic.Value
	falsaGuardada := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&peticiones, 1)
		autorizacion.Store(r.Header.Get("Authorization"))
		_, _ = io.WriteString(w, estacionJSON(""))
	}))
	defer falsaGuardada.Close()
	rec = doRequest(t, srv.Handler(), http.MethodPut, "/api/scriptorium/compute",
		fmt.Sprintf(`{"mode":"station","url":%q,"token":%q}`, falsaGuardada.URL, tokenGuardado), testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT estación guardada: código %d: %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(t, srv.Handler(), http.MethodPost, "/api/scriptorium/compute/test",
		fmt.Sprintf(`{"url":%q,"token":""}`, falsaGuardada.URL), testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("test token guardado: código %d: %s", rec.Code, rec.Body.String())
	}
	if resp := decodeComputeTestResp(t, rec); !resp.OK {
		t.Fatalf("test con token guardado falló: %+v", resp)
	}
	gotAuth, _ := autorizacion.Load().(string)
	if atomic.LoadInt32(&peticiones) != 1 || gotAuth != "Bearer "+tokenGuardado {
		t.Fatalf("peticiones=%d autorizacion=%q", peticiones, gotAuth)
	}

	// Otra URL con token vacío: 400 y el servidor falso no recibe ninguna petición.
	var peticionesOtra int32
	falsaOtra := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&peticionesOtra, 1)
		_, _ = io.WriteString(w, estacionJSON(""))
	}))
	defer falsaOtra.Close()
	rec = doRequest(t, srv.Handler(), http.MethodPost, "/api/scriptorium/compute/test",
		fmt.Sprintf(`{"url":%q,"token":""}`, falsaOtra.URL), testRemoteLocal)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("test otra URL sin token: código %d, se esperaba 400: %s", rec.Code, rec.Body.String())
	}
	if atomic.LoadInt32(&peticionesOtra) != 0 {
		t.Fatalf("el servidor falso de otra URL recibió %d peticiones", peticionesOtra)
	}
	// URL inválida y clave desconocida en test: 400.
	for _, cuerpo := range []string{
		fmt.Sprintf(`{"url":%q,"token":"x"}`, "ftp://x:1"),
		fmt.Sprintf(`{"url":%q,"token":"x","extra":1}`, falsaOtra.URL),
	} {
		rec = doRequest(t, srv.Handler(), http.MethodPost, "/api/scriptorium/compute/test", cuerpo, testRemoteLocal)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("test inválido: código %d, se esperaba 400: %s", rec.Code, rec.Body.String())
		}
	}
}

func TestComputeFicheroIlegibleDa500Nombrándolo(t *testing.T) {
	base := t.TempDir()
	srv := servidorConCarpeta(t, base, compressionSnapshot(time.Now()))
	defer srv.Close()

	estacionPath := rutaCompute(base, computeFileName)
	if err := os.MkdirAll(filepath.Dir(estacionPath), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(estacionPath, []byte("{no es json"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	rec := doRequest(t, srv.Handler(), http.MethodGet, "/api/scriptorium/compute", "", testRemoteLocal)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("GET con fichero roto: código %d, se esperaba 500: %s", rec.Code, rec.Body.String())
	}
	msg := decodeError(t, rec)
	if !strings.Contains(msg, estacionPath) {
		t.Fatalf("mensaje %q no nombra %s", msg, estacionPath)
	}
}

func TestComputeStateNullEnabledCountsAsMissing(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, computeFileName), []byte(`{"url":"http://x:1","enabled":null}`), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	state, err := readComputeState(dir)
	if err != nil || !state.enabled {
		t.Fatalf("enabled = %v, err = %v; se esperaba true, como en el motor", state.enabled, err)
	}
}

func estacionDetalle(estado, motivo, ejecutores, cliente string) string {
	parteCliente := ""
	if cliente != "" {
		parteCliente = `,"client":` + cliente
	}
	pausado := estado == "paused"
	return fmt.Sprintf(
		`{"protocol":1,"version":"1.0.0","state":%q,"profile":{"name":"normal","reason":%q,"paused":%v},"executors":%s,"gpu":{"name":"NVIDIA GeForce RTX 3070"}%s}`,
		estado, motivo, pausado, ejecutores, parteCliente)
}

func motorFalso(t *testing.T, cuerpo string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/status" {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, cuerpo)
	}))
}

func TestComputeConfigStationURL(t *testing.T) {
	cfg := DefaultConfig()
	cfg.StationURL = "ftp://estacion.example/descarga"
	if err := cfg.validate(); err == nil || !strings.Contains(err.Error(), "station_url") {
		t.Fatalf("station_url inválida: err = %v, se esperaba error que nombre station_url", err)
	}
	cfg.StationURL = "http://:8080"
	if err := cfg.validate(); err == nil {
		t.Fatal("station_url sin host aceptada")
	}
	cfg.StationURL = "https://estacion.example/descarga"
	if err := cfg.validate(); err != nil {
		t.Fatalf("station_url válida rechazada: %v", err)
	}

	base := t.TempDir()
	srv := servidorConCarpeta(t, base, compressionSnapshot(time.Now()))
	defer srv.Close()
	srv.Module.cfg.StationURL = cfg.StationURL
	rec := doRequest(t, srv.Handler(), http.MethodGet, "/api/scriptorium/compute", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET con station_url: código %d: %s", rec.Code, rec.Body.String())
	}
	resp := decodeComputeResp(t, rec)
	if resp.StationURL != cfg.StationURL {
		t.Fatalf("GET station_url = %q, se esperaba %q", resp.StationURL, cfg.StationURL)
	}
}

func TestComputeTestIssuesYPausa(t *testing.T) {
	base := t.TempDir()
	srv := servidorConCarpeta(t, base, compressionSnapshot(time.Now()))
	defer srv.Close()

	limpio := `{"ffmpeg":{"available":true,"info":{"nvenc":true}}}`
	casos := []struct {
		nombre      string
		cuerpo      string
		issue       string
		detalle     string
		quieroPausa bool
		motivo      string
	}{
		{
			nombre: "limpio",
			cuerpo: estacionDetalle("running", "", limpio, ""),
		},
		{
			nombre: "sin ffmpeg disponible con motivo",
			cuerpo: estacionDetalle("running", "",
				`{"ffmpeg":{"available":false,"reason":"ffmpeg no está instalado"}}`, ""),
			issue:   "no_ffmpeg",
			detalle: "ffmpeg no está instalado",
		},
		{
			nombre: "falta ejecutor ffmpeg",
			cuerpo: estacionDetalle("running", "", `{}`, ""),
			issue:  "no_ffmpeg",
		},
		{
			nombre: "sin nvenc",
			cuerpo: estacionDetalle("running", "",
				`{"ffmpeg":{"available":true,"info":{"nvenc":false}}}`, ""),
			issue: "no_nvenc",
		},
		{
			nombre: "pausa con aviso",
			cuerpo: estacionDetalle("paused", "Adobe Premiere Pro abierto",
				`{"ffmpeg":{"available":false,"reason":"falta ffmpeg"}}`, ""),
			issue:       "no_ffmpeg",
			detalle:     "falta ffmpeg",
			quieroPausa: true,
			motivo:      "Adobe Premiere Pro abierto",
		},
	}
	for _, tc := range casos {
		t.Run(tc.nombre, func(t *testing.T) {
			station := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, tc.cuerpo)
			}))
			defer station.Close()
			rec := doRequest(t, srv.Handler(), http.MethodPost, "/api/scriptorium/compute/test",
				fmt.Sprintf(`{"url":%q,"token":"tok"}`, station.URL), testRemoteLocal)
			if rec.Code != http.StatusOK {
				t.Fatalf("código %d: %s", rec.Code, rec.Body.String())
			}
			resp := decodeComputeTestResp(t, rec)
			if !resp.OK || resp.Paused != tc.quieroPausa || resp.Reason != tc.motivo {
				t.Fatalf("respuesta = %+v, se esperaba ok pausa=%v motivo=%q", resp, tc.quieroPausa, tc.motivo)
			}
			if resp.Issue != tc.issue || resp.IssueDetail != tc.detalle {
				t.Fatalf("issue = %q detalle = %q, se esperaba %q / %q",
					resp.Issue, resp.IssueDetail, tc.issue, tc.detalle)
			}
		})
	}
}

func TestComputeTestCarpetasEstacionYMotor(t *testing.T) {
	base := t.TempDir()
	srv := servidorConCarpeta(t, base, compressionSnapshot(time.Now()))
	defer srv.Close()
	limpio := `{"ffmpeg":{"available":true,"info":{"nvenc":true}}}`

	probar := func(t *testing.T, estacionCuerpo, motorCuerpo string, motorCerrado bool) computeTestRespPrueba {
		t.Helper()
		station := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, estacionCuerpo)
		}))
		defer station.Close()
		if motorCerrado {
			cerrado := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
			u, err := url.Parse(cerrado.URL)
			if err != nil {
				t.Fatalf("url motor: %v", err)
			}
			cerrado.Close()
			srv.Module.compressionBase = u
		} else {
			motor := motorFalso(t, motorCuerpo)
			defer motor.Close()
			u, err := url.Parse(motor.URL)
			if err != nil {
				t.Fatalf("url motor: %v", err)
			}
			srv.Module.compressionBase = u
		}
		rec := doRequest(t, srv.Handler(), http.MethodPost, "/api/scriptorium/compute/test",
			fmt.Sprintf(`{"url":%q,"token":"tok"}`, station.URL), testRemoteLocal)
		if rec.Code != http.StatusOK {
			t.Fatalf("código %d: %s", rec.Code, rec.Body.String())
		}
		return decodeComputeTestResp(t, rec)
	}

	t.Run("carpeta cubierta por prefijo", func(t *testing.T) {
		resp := probar(t,
			estacionDetalle("running", "", limpio, `{"folders":[{"path":"/x","ok":true,"reason":""}]}`),
			`{"folders":["/x/a/peli"]}`, false)
		if !resp.OK || resp.Issue != "" {
			t.Fatalf("respuesta = %+v, se esperaba ok sin issue", resp)
		}
		if len(resp.Folders) != 1 || resp.Folders[0].Path != "/x/a/peli" || resp.Folders[0].State != "ok" {
			t.Fatalf("folders = %+v, se esperaba /x/a/peli ok", resp.Folders)
		}
	})

	t.Run("ffmpeg y nvenc mandan sobre las carpetas", func(t *testing.T) {
		for issue, ejecutores := range map[string]string{
			"no_ffmpeg": `{}`,
			"no_nvenc":  `{"ffmpeg":{"available":true,"info":{"nvenc":false}}}`,
		} {
			resp := probar(t, estacionDetalle("running", "", ejecutores, `{"folders":[]}`),
				`{"folders":["/x/a"]}`, false)
			if resp.Issue != issue {
				t.Fatalf("issue = %q, se esperaba %q", resp.Issue, issue)
			}
			if len(resp.Folders) != 1 || resp.Folders[0].State != "missing" {
				t.Fatalf("folders = %+v, se esperaba /x/a missing", resp.Folders)
			}
		}
	})

	t.Run("prefijo más largo manda", func(t *testing.T) {
		resp := probar(t,
			estacionDetalle("running", "", limpio,
				`{"folders":[{"path":"/x","ok":true,"reason":""},{"path":"/x/a","ok":false,"reason":"sin permiso"}]}`),
			`{"folders":["/x/a/peli"]}`, false)
		if resp.OK != true || resp.Issue != "folders" {
			t.Fatalf("respuesta = %+v, se esperaba issue folders", resp)
		}
		if len(resp.Folders) != 1 || resp.Folders[0].State != "unreachable" ||
			resp.Folders[0].Reason != "sin permiso" {
			t.Fatalf("folders = %+v, se esperaba unreachable con motivo", resp.Folders)
		}
	})

	t.Run("/ab no está cubierta por /a", func(t *testing.T) {
		resp := probar(t,
			estacionDetalle("running", "", limpio, `{"folders":[{"path":"/a","ok":true,"reason":""}]}`),
			`{"folders":["/ab/peli"]}`, false)
		if resp.Issue != "folders" {
			t.Fatalf("issue = %q, se esperaba folders", resp.Issue)
		}
		if len(resp.Folders) != 1 || resp.Folders[0].State != "missing" {
			t.Fatalf("folders = %+v, se esperaba missing", resp.Folders)
		}
	})

	t.Run("ok unreachable missing", func(t *testing.T) {
		resp := probar(t,
			estacionDetalle("running", "", limpio,
				`{"folders":[{"path":"/a","ok":true,"reason":""},{"path":"/b","ok":false,"reason":"permiso denegado"}]}`),
			`{"folders":["/a/peli","/b/peli","/c/peli"]}`, false)
		if resp.Issue != "folders" || len(resp.Folders) != 3 {
			t.Fatalf("respuesta = %+v, se esperaban tres carpetas e issue folders", resp)
		}
		if resp.Folders[0].State != "ok" ||
			resp.Folders[1].State != "unreachable" || resp.Folders[1].Reason != "permiso denegado" ||
			resp.Folders[2].State != "missing" || resp.Folders[2].Reason != "" {
			t.Fatalf("folders = %+v", resp.Folders)
		}
	})

	t.Run("estación que no manda folders es unknown", func(t *testing.T) {
		resp := probar(t,
			estacionDetalle("running", "", limpio, ""),
			`{"folders":["/a/peli"]}`, false)
		if resp.Issue != "" || len(resp.Folders) != 1 || resp.Folders[0].State != "unknown" {
			t.Fatalf("respuesta = %+v, se esperaba unknown sin issue", resp)
		}
	})

	t.Run("lista de folders vacía es missing", func(t *testing.T) {
		resp := probar(t,
			estacionDetalle("running", "", limpio, `{"folders":[]}`),
			`{"folders":["/a/peli"]}`, false)
		if resp.Issue != "folders" || len(resp.Folders) != 1 || resp.Folders[0].State != "missing" {
			t.Fatalf("respuesta = %+v, se esperaba missing", resp)
		}
	})

	t.Run("motor caído da lista vacía y prueba buena", func(t *testing.T) {
		resp := probar(t,
			estacionDetalle("running", "", limpio, `{"folders":[]}`),
			"", true)
		if !resp.OK || resp.Issue != "" || resp.Folders == nil || len(resp.Folders) != 0 {
			t.Fatalf("respuesta = %+v, se esperaba ok con folders []", resp)
		}
	})

	t.Run("motor sin folders da lista vacía", func(t *testing.T) {
		resp := probar(t,
			estacionDetalle("running", "", limpio, `{"folders":[{"path":"/a","ok":false,"reason":"x"}]}`),
			`{"paused":false}`, false)
		if !resp.OK || resp.Issue != "" || resp.Folders == nil || len(resp.Folders) != 0 {
			t.Fatalf("respuesta = %+v, se esperaba ok con folders []", resp)
		}
	})
}
