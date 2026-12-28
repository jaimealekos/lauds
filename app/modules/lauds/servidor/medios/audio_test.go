package medios

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// rutaAudio es la ruta válida que se usa en casi todas las pruebas.
const rutaAudio = "/library/parts/12/1700000000/file.flac"
const queryAudio = "/api/audio?p=%2Flibrary%2Fparts%2F12%2F1700000000%2Ffile.flac"

// pedirConCabeceras atiende una petición con las cabeceras dadas.
func pedirConCabeceras(e *entorno, objetivo string, cabeceras map[string][]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", objetivo, nil)
	req.Header.Set("Cookie", "gbsid=sesion-de-prueba")
	for nombre, valores := range cabeceras {
		for _, valor := range valores {
			req.Header.Add(nombre, valor)
		}
	}
	rec := httptest.NewRecorder()
	e.enrutador.Atender(rec, req)
	return rec
}

// servidorLauds sirve el enrutador por HTTP de verdad, para los cortes.
func servidorLauds(t *testing.T, e *entorno) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e.enrutador.Atender(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestAudioConRango comprueba la reescucha por query con Range.
func TestAudioConRango(t *testing.T) {
	e := nuevoEntorno(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/flac")
		w.Header().Set("Content-Range", "bytes 0-3/100")
		w.Header().Set("ETag", `"e"`)
		w.Header().Set("Content-Length", "4")
		w.WriteHeader(http.StatusPartialContent)
		io.WriteString(w, "abcd")
	})
	rec := pedirConCabeceras(e, queryAudio, map[string][]string{"Range": {"bytes=0-3"}})
	if rec.Code != http.StatusPartialContent {
		t.Fatalf("estado = %d (%q)", rec.Code, rec.Body.String())
	}
	if rec.Body.String() != "abcd" {
		t.Errorf("cuerpo = %q", rec.Body.String())
	}
	esperadas := map[string]string{
		"Content-Type":   "audio/flac",
		"Accept-Ranges":  "bytes",
		"Cache-Control":  "no-store",
		"Content-Length": "4",
		"Content-Range":  "bytes 0-3/100",
	}
	for nombre, valor := range esperadas {
		if obtenido := rec.Header().Get(nombre); obtenido != valor {
			t.Errorf("%s = %q, se esperaba %q", nombre, obtenido, valor)
		}
	}
	if etag := rec.Header().Get("ETag"); etag != "" {
		t.Errorf("ETag = %q, no debería copiarse", etag)
	}
	req := e.plex.ultima()
	if req == nil || req.Method != "GET" || req.RequestURI != rutaAudio || req.URL.RawQuery != "" {
		t.Errorf("Plex recibió %+v", req)
	}
	if req != nil {
		if tok := req.Header.Get("X-Plex-Token"); tok != "TOKEN-SECRETO" {
			t.Errorf("X-Plex-Token = %q", tok)
		}
		if id := req.Header.Get("X-Plex-Client-Identifier"); id != "id-prueba" {
			t.Errorf("X-Plex-Client-Identifier = %q", id)
		}
		if rango := req.Header.Get("Range"); rango != "bytes=0-3" {
			t.Errorf("Range = %q", rango)
		}
	}
	comprobarSinSecreto(t, e, rec)
}

// TestAudioRangoMultiple comprueba cómo se juntan varias cabeceras Range.
func TestAudioRangoMultiple(t *testing.T) {
	e := nuevoEntorno(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header()["Content-Type"] = nil
		io.WriteString(w, "x")
	})
	rec := pedirConCabeceras(e, queryAudio, map[string][]string{"Range": {"bytes=0-1", "bytes=5-6"}})
	if rec.Code != 200 {
		t.Fatalf("estado = %d", rec.Code)
	}
	req := e.plex.ultima()
	if valores := req.Header.Values("Range"); len(valores) != 1 || valores[0] != "bytes=0-1, bytes=5-6" {
		t.Errorf("Range = %q, se esperaba una sola cabecera juntada", valores)
	}

	rec = pedirConCabeceras(e, queryAudio, map[string][]string{"Range": {""}})
	if rec.Code != 200 {
		t.Fatalf("estado = %d", rec.Code)
	}
	if rango := e.plex.ultima().Header.Get("Range"); rango != "" {
		t.Errorf("Range = %q, no debería llegar", rango)
	}
}

// TestAudioTramos comprueba la forma por segmentos sin Range.
func TestAudioTramos(t *testing.T) {
	e := nuevoEntorno(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header()["Content-Type"] = nil
		io.WriteString(w, "hola")
	})
	rec := e.pedir("GET", "/api/audio/12/1700000000/file.flac", "sesion-de-prueba")
	if rec.Code != 200 || rec.Body.String() != "hola" {
		t.Fatalf("estado = %d, cuerpo = %q", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "audio/mpeg" {
		t.Errorf("Content-Type = %q, se esperaba audio/mpeg", ct)
	}
	if cl := rec.Header().Get("Content-Length"); cl != "4" {
		t.Errorf("Content-Length = %q, se esperaba 4", cl)
	}
	if cr := rec.Header().Get("Content-Range"); cr != "" {
		t.Errorf("Content-Range = %q, no debería ir", cr)
	}
	req := e.plex.ultima()
	if req == nil || req.RequestURI != rutaAudio {
		t.Errorf("RequestURI = %q", req.RequestURI)
	}
	if req != nil && req.Header.Get("Range") != "" {
		t.Errorf("Range = %q, no debería ir", req.Header.Get("Range"))
	}
	comprobarSinSecreto(t, e, rec)
}

// TestAudioRutaInvalida comprueba el 400 sin tocar Plex.
func TestAudioRutaInvalida(t *testing.T) {
	e := nuevoEntorno(t, func(w http.ResponseWriter, r *http.Request) { t.Errorf("Plex no debería recibir nada") })
	objetivos := []string{
		"/api/audio",
		"/api/audio?p=/etc/passwd",
		"/api/audio?p=/library/parts/1/2/file.flac%3Fx%3D1",
		"/api/audio?p=/library/parts/a/2/file.flac",
		"/api/audio?p=/library/parts/1/2/mi%20fichero.flac",
		"/api/audio?p=/library/parts/1/2/file.flac/",
		"/api/audio?p=/library/parts/1/2/",
		"/api/audio?p=/library/parts/%D9%A1/2/file.flac",
		"/api/audio?p=/library/parts/1/2/file.flac%0A",
		"/api/audio/a/2/file.flac",
		"/api/audio/1/2/fi%20le.flac",
		"/api/audio/1/2/file%2Fx.flac",
	}
	for _, objetivo := range objetivos {
		comprobarError(t, e.pedir("GET", objetivo, "sesion-de-prueba"), 400, "Ruta inválida")
	}
	if e.plex.contar() != 0 {
		t.Errorf("peticiones a Plex = %d, se esperaban 0", e.plex.contar())
	}
}

// TestAudioEstadosDePlex comprueba que se pasa el estado, sin Accept-Ranges, y
// que solo el 416 se da sin reintentar.
func TestAudioEstadosDePlex(t *testing.T) {
	casos := []struct{ estado, peticiones int }{
		{http.StatusRequestedRangeNotSatisfiable, 1},
		{http.StatusInternalServerError, 4},
		{http.StatusForbidden, 4},
	}
	for _, c := range casos {
		e := nuevoEntorno(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(c.estado) })
		e.rutas.esperasAudio = []time.Duration{0, 0, 0}
		rec := e.pedir("GET", queryAudio, "sesion-de-prueba")
		comprobarError(t, rec, c.estado, "Audio no disponible")
		if ar := rec.Header().Get("Accept-Ranges"); ar != "" {
			t.Errorf("Accept-Ranges = %q, no debería ir", ar)
		}
		if n := e.plex.contar(); n != c.peticiones {
			t.Errorf("estado %d: peticiones a Plex = %d, se esperaban %d", c.estado, n, c.peticiones)
		}
	}
}

// TestAudioReintentaSesionTerminada comprueba la tarea 120: Plex niega la parte
// dos veces (sesión terminada al reescanear) y a la tercera la da; el navegador
// recibe el audio, no el error.
func TestAudioReintentaSesionTerminada(t *testing.T) {
	var intentos atomic.Int32
	e := nuevoEntorno(t, func(w http.ResponseWriter, r *http.Request) {
		if intentos.Add(1) <= 2 {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "audio/flac")
		io.WriteString(w, "audio")
	})
	e.rutas.esperasAudio = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
	rec := e.pedir("GET", queryAudio, "sesion-de-prueba")
	if rec.Code != http.StatusOK || rec.Body.String() != "audio" {
		t.Fatalf("estado = %d, cuerpo = %q; se esperaba 200 y el audio", rec.Code, rec.Body.String())
	}
	if n := e.plex.contar(); n != 3 {
		t.Errorf("peticiones a Plex = %d, se esperaban 3", n)
	}
}

// TestAudioClienteSeVaEnLaPausa comprueba que, si el navegador se va mientras
// se espera para reintentar, no se pide más a Plex ni se responde nada.
func TestAudioClienteSeVaEnLaPausa(t *testing.T) {
	e := nuevoEntorno(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) })
	e.rutas.esperasAudio = []time.Duration{time.Hour}
	ctx, cancelar := context.WithCancel(context.Background())
	req := httptest.NewRequest("GET", queryAudio, nil).WithContext(ctx)
	req.Header.Set("Cookie", "gbsid=sesion-de-prueba")
	rec := httptest.NewRecorder()
	hecho := make(chan struct{})
	go func() { e.enrutador.Atender(rec, req); close(hecho) }()
	limite := time.Now().Add(5 * time.Second)
	for e.plex.contar() == 0 {
		if time.Now().After(limite) {
			t.Fatal("Plex no recibió la petición de audio")
		}
		time.Sleep(time.Millisecond)
	}
	cancelar()
	select {
	case <-hecho:
	case <-time.After(5 * time.Second):
		t.Fatal("la pausa no se cortó al irse el navegador")
	}
	if n := e.plex.contar(); n != 1 {
		t.Errorf("peticiones a Plex = %d, se esperaba 1", n)
	}
}

// TestAudioErroresDeRed comprueba el puerto cerrado y el plazo.
func TestAudioErroresDeRed(t *testing.T) {
	t.Run("puerto cerrado", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		base := srv.URL
		srv.Close()
		e := montarEntorno(t, base, nil)
		rec := e.pedir("GET", queryAudio, "sesion-de-prueba")
		comprobarError(t, rec, 502, "Audio no disponible")
		comprobarSinSecreto(t, e, rec)
	})
	t.Run("plazo", func(t *testing.T) {
		e := nuevoEntorno(t, func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
		e.rutas.plazoAudio = 50 * time.Millisecond
		rec := e.pedir("GET", queryAudio, "sesion-de-prueba")
		comprobarError(t, rec, 502, "Audio no disponible")
		comprobarSinSecreto(t, e, rec)
	})
}

// TestAudioDescargaSinPlazo comprueba que el plazo solo cubre las cabeceras.
func TestAudioDescargaSinPlazo(t *testing.T) {
	e := nuevoEntorno(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header()["Content-Type"] = nil
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, "0123")
		w.(http.Flusher).Flush()
		time.Sleep(80 * time.Millisecond)
		io.WriteString(w, "4567")
	})
	e.rutas.plazoAudio = 50 * time.Millisecond
	rec := e.pedir("GET", queryAudio, "sesion-de-prueba")
	if rec.Code != 200 || rec.Body.String() != "01234567" {
		t.Errorf("estado = %d, cuerpo = %q; se esperaban 200 y 01234567", rec.Code, rec.Body.String())
	}
}

// TestAudioClienteSeVaAntes comprueba que sin cabeceras no se registra nada.
func TestAudioClienteSeVaAntes(t *testing.T) {
	senal := make(chan struct{})
	listo := make(chan struct{})
	e := nuevoEntorno(t, func(w http.ResponseWriter, r *http.Request) {
		close(senal)
		<-r.Context().Done()
		close(listo)
	})
	srv := servidorLauds(t, e)

	ctx, cancelar := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, "GET", srv.URL+queryAudio, nil)
	if err != nil {
		t.Fatalf("no se pudo crear la petición: %v", err)
	}
	req.Header.Set("Cookie", "gbsid=sesion-de-prueba")
	go func() {
		resp, err := srv.Client().Do(req)
		if resp != nil {
			resp.Body.Close()
		}
		_ = err
	}()

	select {
	case <-senal:
	case <-time.After(time.Second):
		t.Fatal("el Plex falso no recibió la petición")
	}
	cancelar()
	select {
	case <-listo:
	case <-time.After(time.Second):
		t.Fatal("el r.Context() del Plex falso no terminó")
	}
	srv.Close()
	registro := e.registro.String()
	if strings.Contains(registro, "[audio]") || strings.Contains(registro, "[plex]") {
		t.Errorf("el registro no debería tener nada: %q", registro)
	}
}

// TestAudioClienteSeVaAMitad comprueba que un corte del cliente no se registra.
func TestAudioClienteSeVaAMitad(t *testing.T) {
	listo := make(chan struct{})
	e := nuevoEntorno(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Header().Set("Content-Length", "100000")
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, string(make([]byte, 1024)))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		close(listo)
	})
	srv := servidorLauds(t, e)

	ctx, cancelar := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, "GET", srv.URL+queryAudio, nil)
	if err != nil {
		t.Fatalf("no se pudo crear la petición: %v", err)
	}
	req.Header.Set("Cookie", "gbsid=sesion-de-prueba")
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("la petición falló: %v", err)
	}
	defer resp.Body.Close()
	if _, err := io.ReadFull(resp.Body, make([]byte, 1024)); err != nil {
		t.Fatalf("no se pudieron leer los 1024 bytes: %v", err)
	}
	cancelar()
	select {
	case <-listo:
	case <-time.After(time.Second):
		t.Fatal("el r.Context() del Plex falso no terminó")
	}
	srv.Close()
	if registro := e.registro.String(); strings.Contains(registro, "[audio]") {
		t.Errorf("el registro no debería tener [audio]: %q", registro)
	}
}

// TestAudioPlexCorta comprueba el 200 con cuerpo incompleto y su registro.
func TestAudioPlexCorta(t *testing.T) {
	e := nuevoEntorno(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Header().Set("Content-Length", "100")
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, "0123456789")
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	})
	srv := servidorLauds(t, e)

	resp, err := srv.Client().Do(func() *http.Request {
		req, _ := http.NewRequest("GET", srv.URL+queryAudio, nil)
		req.Header.Set("Cookie", "gbsid=sesion-de-prueba")
		return req
	}())
	if err != nil {
		t.Fatalf("la petición falló: %v", err)
	}
	if resp.StatusCode != 200 {
		t.Errorf("estado = %d, se esperaba 200", resp.StatusCode)
	}
	defer resp.Body.Close()
	if _, err := io.ReadAll(resp.Body); err == nil {
		t.Errorf("leer el cuerpo entero debería dar error")
	}
	srv.Close()

	registro := e.registro.String()
	if lineas := strings.Count(registro, "[audio] stream cortado: "); lineas != 1 {
		t.Errorf("líneas de corte = %d, se esperaba 1: %q", lineas, registro)
	}
	if strings.Contains(registro, "TOKEN-SECRETO") || strings.Contains(registro, rutaAudio) {
		t.Errorf("el registro lleva un dato que no debe: %q", registro)
	}
}

// escritorQueFalla es un http.ResponseWriter cuyo Write siempre falla. No
// implementa Flush ni ReadFrom.
type escritorQueFalla struct {
	cabeceras http.Header
}

func (e *escritorQueFalla) Header() http.Header { return e.cabeceras }
func (e *escritorQueFalla) WriteHeader(int)     {}
func (e *escritorQueFalla) Write([]byte) (int, error) {
	return 0, io.ErrClosedPipe
}

// TestAudioFalloDeEscritura comprueba que un fallo de escritura con el contexto
// vivo y sin error de lectura es el cliente, no Plex: no se registra nada. Es
// el caso que justifica `lector.err == nil` en servirAudio.
func TestAudioFalloDeEscritura(t *testing.T) {
	e := nuevoEntorno(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		io.WriteString(w, "abcd")
	})
	req := httptest.NewRequest("GET", queryAudio, nil)
	req.Header.Set("Cookie", "gbsid=sesion-de-prueba")
	escritor := &escritorQueFalla{cabeceras: make(http.Header)}
	if err := e.rutas.servirAudio(escritor, req, rutaAudio); err != nil {
		t.Errorf("servirAudio devolvió error: %v", err)
	}
	if registro := e.registro.String(); registro != "" {
		t.Errorf("el registro debería quedar vacío, y tiene: %q", registro)
	}
}

// TestAudioTipoSeguro comprueba que los tipos de medios pasan tal cual y que
// otro tipo cambia por uno que el navegador no ejecuta, sin cortar el audio.
func TestAudioTipoSeguro(t *testing.T) {
	casos := []struct{ recibido, esperado string }{
		{"audio/flac", "audio/flac"},
		{"audio/mp4; codecs=alac", "audio/mp4; codecs=alac"},
		{"video/x-matroska", "video/x-matroska"},
		{"application/ogg", "application/ogg"},
		{"application/octet-stream", "application/octet-stream"},
		{"text/html", "application/octet-stream"},
		{"image/svg+xml", "application/octet-stream"},
		{"audio/flac, text/html", "application/octet-stream"},
	}
	for _, caso := range casos {
		e := nuevoEntorno(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", caso.recibido)
			io.WriteString(w, "abcd")
		})
		rec := pedirConCabeceras(e, queryAudio, nil)
		if rec.Code != http.StatusOK || rec.Body.String() != "abcd" {
			t.Errorf("%q: estado %d, cuerpo %q", caso.recibido, rec.Code, rec.Body.String())
		}
		if ct := rec.Header().Get("Content-Type"); ct != caso.esperado {
			t.Errorf("%q: Content-Type = %q, se esperaba %q", caso.recibido, ct, caso.esperado)
		}
		if v := rec.Header().Get("X-Content-Type-Options"); v != "nosniff" {
			t.Errorf("%q: X-Content-Type-Options = %q", caso.recibido, v)
		}
	}
}
