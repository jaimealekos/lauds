package medios

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// imagenHandler responde con el tipo y el cuerpo dados; tipo "" deja la
// respuesta sin Content-Type, como Plex.
func imagenHandler(tipo, cuerpo string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		if tipo == "" {
			w.Header()["Content-Type"] = nil
		} else {
			w.Header().Set("Content-Type", tipo)
		}
		io.WriteString(w, cuerpo)
	}
}

// TestImagenEjemplo comprueba la petición de transcodificado y la respuesta.
func TestImagenEjemplo(t *testing.T) {
	e := nuevoEntorno(t, imagenHandler("image/png", "PNGDATOS"))
	rec := e.pedir("GET", "/api/img?p=%2Flibrary%2Fmetadata%2F1%2Fthumb%2F2%3Fx%3D1&w=70&h=70", "sesion-de-prueba")
	if rec.Code != 200 {
		t.Fatalf("estado = %d (%q)", rec.Code, rec.Body.String())
	}
	if rec.Body.String() != "PNGDATOS" {
		t.Errorf("cuerpo = %q", rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/png" {
		t.Errorf("Content-Type = %q", ct)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "private, max-age=604800, immutable" {
		t.Errorf("Cache-Control = %q", cc)
	}
	if v := rec.Header().Get("X-Content-Type-Options"); v != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q", v)
	}
	if cl := rec.Header().Get("Content-Length"); cl != "8" {
		t.Errorf("Content-Length = %q, se esperaba 8", cl)
	}

	req := e.plex.ultima()
	if req == nil {
		t.Fatal("Plex no recibió ninguna petición")
	}
	if req.Method != "GET" || req.URL.Path != "/photo/:/transcode" {
		t.Errorf("Plex recibió %s %s", req.Method, req.URL.Path)
	}
	if tok := req.Header.Get("X-Plex-Token"); tok != "TOKEN-SECRETO" {
		t.Errorf("X-Plex-Token = %q, se esperaba TOKEN-SECRETO", tok)
	}
	q := req.URL.Query()
	if len(q) != 5 {
		t.Errorf("la query a Plex tiene %d pares, se esperaban 5: %v", len(q), q)
	}
	if _, hay := q["X-Plex-Token"]; hay {
		t.Errorf("la query no debería llevar X-Plex-Token: %v", q)
	}
	esperadas := map[string]string{
		"url":     "/library/metadata/1/thumb/2?x=1",
		"width":   "70",
		"height":  "70",
		"minSize": "1",
		"upscale": "1",
	}
	for nombre, valor := range esperadas {
		if obtenido := q.Get(nombre); obtenido != valor {
			t.Errorf("query %s = %q, se esperaba %q", nombre, obtenido, valor)
		}
	}
	comprobarSinSecreto(t, e, rec)
}

// TestImagenCacheSoloEn200: solo la 200 lleva caché inmutable; los fallos de
// Plex (502 de red, 404 «no hay imagen», 500) van sin caché larga.
func TestImagenCacheSoloEn200(t *testing.T) {
	const inmutable = "private, max-age=604800, immutable"

	t.Run("200", func(t *testing.T) {
		e := nuevoEntorno(t, imagenHandler("image/png", "PNG"))
		rec := e.pedir("GET", "/api/img?p=/x", "sesion-de-prueba")
		if rec.Code != 200 {
			t.Fatalf("estado = %d", rec.Code)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != inmutable {
			t.Errorf("Cache-Control = %q, se esperaba %q", cc, inmutable)
		}
	})

	casos := []struct {
		nombre   string
		estado   int
		esperado int
	}{
		{"no hay imagen", http.StatusNotFound, 404},
		{"error de Plex", http.StatusInternalServerError, 500},
		{"sin cambios", http.StatusNotModified, 500},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			e := nuevoEntorno(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(caso.estado)
			})
			rec := e.pedir("GET", "/api/img?p=/x", "sesion-de-prueba")
			comprobarError(t, rec, caso.esperado, "Imagen no disponible")
			if cc := rec.Header().Get("Cache-Control"); strings.Contains(cc, "immutable") {
				t.Errorf("un fallo de Plex llevó caché inmutable: %q", cc)
			}
		})
	}

	t.Run("Plex no responde", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		base := srv.URL
		srv.Close()
		e := montarEntorno(t, base, nil)
		rec := e.pedir("GET", "/api/img?p=/x", "sesion-de-prueba")
		comprobarError(t, rec, 502, "No se pudo conectar con Plex")
		if cc := rec.Header().Get("Cache-Control"); strings.Contains(cc, "immutable") {
			t.Errorf("un fallo de Plex llevó caché inmutable: %q", cc)
		}
	})
}

// TestImagenSinContentType comprueba el image/jpeg por defecto.
func TestImagenSinContentType(t *testing.T) {
	e := nuevoEntorno(t, imagenHandler("", "X"))
	rec := e.pedir("GET", "/api/img?p=/x", "sesion-de-prueba")
	if rec.Code != 200 {
		t.Fatalf("estado = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/jpeg" {
		t.Errorf("Content-Type = %q, se esperaba image/jpeg", ct)
	}
	comprobarSinSecreto(t, e, rec)
}

// TestImagenDimensiones comprueba el ancho y el alto que recibe Plex.
func TestImagenDimensiones(t *testing.T) {
	e := nuevoEntorno(t, imagenHandler("", "X"))
	casos := []struct {
		resto string
		ancho string
		alto  string
	}{
		{"", "160", "160"},
		{"w=70&h=70", "70", "70"},
		{"w=5000&h=abc", "1200", "1200"},
		{"w=0", "160", "160"},
		{"w=-5", "-5", "-5"},
		{"w=12.9", "12", "12"},
		{"w=abc&h=300", "160", "300"},
		{"h=5000", "160", "1200"},
		{"w=%20%2B7", "7", "7"},
		{"w=&h=", "160", "160"},
		{"w=1200&h=1201", "1200", "1200"},
		{"w=0x10", "160", "160"},
		{"w=1e3", "1", "1"},
		{"h=-0", "160", "160"},
		{"w=99999999999999999999", "1200", "1200"},
		{"w=-3&h=0", "-3", "-3"},
		{"w=-99999999999999999999", "-100000000000000000000", "-100000000000000000000"},
		{"w=-1000000000000000000000", "-1e+21", "-1"},
		{"w=-1000000000000000000000&h=5", "-1e+21", "5"},
		{"w=-9007199254740993", "-9007199254740992", "-9007199254740992"},
		{"w=%E2%80%A87", "7", "7"},
		{"w=%C2%857", "160", "160"},
		{"w=%E3%80%808", "8", "8"},
		{"w=1_000", "1", "1"},
		{"w=+-5", "-5", "-5"},
	}
	for _, caso := range casos {
		rec := e.pedir("GET", "/api/img?p=/x&"+caso.resto, "sesion-de-prueba")
		if rec.Code != 200 {
			t.Errorf("%q: estado = %d (%q)", caso.resto, rec.Code, rec.Body.String())
			continue
		}
		q := e.plex.ultima().URL.Query()
		if q.Get("width") != caso.ancho || q.Get("height") != caso.alto {
			t.Errorf("%q: width = %q, height = %q; se esperaban %q y %q", caso.resto, q.Get("width"), q.Get("height"), caso.ancho, caso.alto)
		}
		comprobarSinSecreto(t, e, rec)
	}
}

// TestImagenRutaInvalida comprueba el 400 sin tocar Plex.
func TestImagenRutaInvalida(t *testing.T) {
	e := nuevoEntorno(t, func(w http.ResponseWriter, r *http.Request) { t.Errorf("Plex no debería recibir nada") })
	objetivos := []string{
		"/api/img",
		"/api/img?p=",
		"/api/img?p=a",
		"/api/img?p=//x",
		"/api/img?p=%2F%2Fx",
		"/api/img?p=/a/../b",
		"/api/img?p=/a%5Cb",
	}
	for _, objetivo := range objetivos {
		comprobarError(t, e.pedir("GET", objetivo, "sesion-de-prueba"), 400, "Ruta inválida")
	}
	if e.plex.contar() != 0 {
		t.Errorf("peticiones a Plex = %d, se esperaban 0", e.plex.contar())
	}
}

// TestImagenEstadosDePlex comprueba que se pasa el estado de Plex con su texto.
func TestImagenEstadosDePlex(t *testing.T) {
	casos := []struct {
		estadoPlex int
		esperado   int
	}{
		{http.StatusNotFound, 404},
		{http.StatusInternalServerError, 500},
		{http.StatusNotModified, 500},
	}
	for _, caso := range casos {
		e := nuevoEntorno(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(caso.estadoPlex)
		})
		comprobarError(t, e.pedir("GET", "/api/img?p=/x", "sesion-de-prueba"), caso.esperado, "Imagen no disponible")
	}
}

// TestImagenErroresDeRed comprueba el plazo y el puerto cerrado, sin secretos.
func TestImagenErroresDeRed(t *testing.T) {
	t.Run("plazo", func(t *testing.T) {
		e := nuevoEntorno(t, func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
		e.rutas.plazoImagen = 50 * time.Millisecond
		rec := e.pedir("GET", "/api/img?p=/x", "sesion-de-prueba")
		comprobarError(t, rec, 504, "Plex no respondió a tiempo")
		comprobarSinSecreto(t, e, rec)
		if strings.Contains(e.registro.String(), "X-Plex-Token") {
			t.Errorf("el registro lleva X-Plex-Token: %q", e.registro.String())
		}
	})
	t.Run("puerto cerrado", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		base := srv.URL
		srv.Close()
		e := montarEntorno(t, base, nil)
		rec := e.pedir("GET", "/api/img?p=/x", "sesion-de-prueba")
		comprobarError(t, rec, 502, "No se pudo conectar con Plex")
		comprobarSinSecreto(t, e, rec)
		if strings.Contains(e.registro.String(), "X-Plex-Token") {
			t.Errorf("el registro lleva X-Plex-Token: %q", e.registro.String())
		}
	})
}

// TestImagenCuerpoCortado comprueba el 502 y su registro cuando Plex corta.
func TestImagenCuerpoCortado(t *testing.T) {
	e := nuevoEntorno(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Content-Length", "100")
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, "0123456789")
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	})
	rec := e.pedir("GET", "/api/img?p=/x", "sesion-de-prueba")
	comprobarError(t, rec, 502, "No se pudo conectar con Plex")
	registro := e.registro.String()
	if !strings.Contains(registro, "[img] no se pudo leer la imagen de Plex: ") {
		t.Errorf("el registro no tiene la línea esperada: %q", registro)
	}
	if strings.Contains(registro, "TOKEN-SECRETO") || strings.Contains(registro, "transcode") {
		t.Errorf("el registro lleva un secreto: %q", registro)
	}
}

// TestImagenTiposNoAdmitidos comprueba que lo que el navegador podría ejecutar
// (HTML o SVG) no sale nunca desde el origen de lauds.
func TestImagenTiposNoAdmitidos(t *testing.T) {
	for _, tipo := range []string{"text/html", "text/html; charset=utf-8", "image/svg+xml", "IMAGE/SVG+XML", "application/json", "image/png, text/html", "imagen"} {
		e := nuevoEntorno(t, imagenHandler(tipo, "<script>alert(1)</script>"))
		rec := e.pedir("GET", "/api/img?p=/x", "sesion-de-prueba")
		comprobarError(t, rec, 502, "Imagen no disponible")
		if strings.Contains(rec.Body.String(), "alert") {
			t.Errorf("%q: el cuerpo llegó al navegador: %q", tipo, rec.Body.String())
		}
	}
	for _, tipo := range []string{"image/jpeg", "image/webp", "IMAGE/PNG"} {
		e := nuevoEntorno(t, imagenHandler(tipo, "DATOS"))
		if rec := e.pedir("GET", "/api/img?p=/x", "sesion-de-prueba"); rec.Code != 200 {
			t.Errorf("%q: estado %d, se esperaba 200", tipo, rec.Code)
		}
	}
}

// TestImagenTope comprueba el tamaño máximo de la carátula, con el justo dentro.
func TestImagenTope(t *testing.T) {
	e := nuevoEntorno(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		io.WriteString(w, strings.Repeat("x", 4+len(r.URL.Query().Get("url"))-len("/x")))
	})
	e.rutas.topeImagen = 4
	if rec := e.pedir("GET", "/api/img?p=/x", "sesion-de-prueba"); rec.Code != 200 || rec.Body.Len() != 4 {
		t.Errorf("en el tope: estado %d, %d bytes", rec.Code, rec.Body.Len())
	}
	comprobarError(t, e.pedir("GET", "/api/img?p=/xy", "sesion-de-prueba"), 502, "Imagen no disponible")
}

// TestImagenPlazoLectura comprueba que una imagen que no acaba de llegar se corta.
func TestImagenPlazoLectura(t *testing.T) {
	e := nuevoEntorno(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-time.After(3 * time.Second):
		}
	})
	e.rutas.plazoImagen = 50 * time.Millisecond
	comprobarError(t, e.pedir("GET", "/api/img?p=/x", "sesion-de-prueba"), 502, "No se pudo conectar con Plex")
}

// Sin tipo concreto manda lo que digan los bytes; un HTML no pasa por imagen.
func TestImagenBinariaSeDeduceDeLosBytes(t *testing.T) {
	e := nuevoEntorno(t, imagenHandler("application/octet-stream", "\xFF\xD8\xFF\xE0resto"))
	rec := e.pedir("GET", "/api/img?p=/x", "sesion-de-prueba")
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/jpeg" {
		t.Errorf("estado %d, tipo %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	e = nuevoEntorno(t, imagenHandler("application/octet-stream", "<html><script>alert(1)</script>"))
	comprobarError(t, e.pedir("GET", "/api/img?p=/x", "sesion-de-prueba"), 502, "Imagen no disponible")
}
