package web

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"lauds/modules/lauds/servidor/fallo"
)

func TestEnviarBasica(t *testing.T) {
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		Enviar(w, http.StatusOK, []byte("hola"), nil)
	}))
	defer servidor.Close()

	resp, err := http.Get(servidor.URL)
	if err != nil {
		t.Fatalf("http.Get: %v", err)
	}
	defer resp.Body.Close()
	cuerpo, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("leer cuerpo: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("estado = %d, se esperaba 200", resp.StatusCode)
	}
	if string(cuerpo) != "hola" {
		t.Fatalf("cuerpo = %q, se esperaba %q", cuerpo, "hola")
	}
	if valor := resp.Header.Get("Cache-Control"); valor != "no-store" {
		t.Fatalf("Cache-Control = %q, se esperaba %q", valor, "no-store")
	}
	if valor := resp.Header.Get("Content-Length"); valor != "4" {
		t.Fatalf("Content-Length = %q, se esperaba %q", valor, "4")
	}
	if _, hay := resp.Header["Content-Type"]; hay {
		t.Fatalf("no debía haber Content-Type, y llegó %q", resp.Header.Get("Content-Type"))
	}
}

func TestEnviarCabeceras(t *testing.T) {
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		Enviar(w, http.StatusOK, []byte("x"), map[string]string{
			"Cache-Control": "public, max-age=1",
			"Content-Type":  "image/png",
		})
	}))
	defer servidor.Close()

	resp, err := http.Get(servidor.URL)
	if err != nil {
		t.Fatalf("http.Get: %v", err)
	}
	defer resp.Body.Close()
	if _, err := io.ReadAll(resp.Body); err != nil {
		t.Fatalf("leer cuerpo: %v", err)
	}
	if valor := resp.Header.Get("Cache-Control"); valor != "public, max-age=1" {
		t.Fatalf("Cache-Control = %q", valor)
	}
	if valor := resp.Header.Get("Content-Type"); valor != "image/png" {
		t.Fatalf("Content-Type = %q", valor)
	}
}

func TestEnviarSinCuerpo(t *testing.T) {
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		Enviar(w, http.StatusNotModified, nil, map[string]string{"ETag": `"x"`})
	}))
	defer servidor.Close()

	resp, err := http.Get(servidor.URL)
	if err != nil {
		t.Fatalf("http.Get: %v", err)
	}
	defer resp.Body.Close()
	cuerpo, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("leer cuerpo: %v", err)
	}
	if resp.StatusCode != http.StatusNotModified {
		t.Fatalf("estado = %d, se esperaba 304", resp.StatusCode)
	}
	if valor := resp.Header.Get("ETag"); valor != `"x"` {
		t.Fatalf("ETag = %q", valor)
	}
	if valor := resp.Header.Get("Content-Length"); valor != "" {
		t.Fatalf("Content-Length = %q, no debía estar", valor)
	}
	if len(cuerpo) != 0 {
		t.Fatalf("cuerpo = %q, se esperaba vacío", cuerpo)
	}
}

func TestEnviarJSON(t *testing.T) {
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		EnviarJSON(w, http.StatusCreated, map[string]any{"a": "<b>&"}, nil)
	}))
	defer servidor.Close()

	resp, err := http.Get(servidor.URL)
	if err != nil {
		t.Fatalf("http.Get: %v", err)
	}
	defer resp.Body.Close()
	cuerpo, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("leer cuerpo: %v", err)
	}
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("estado = %d, se esperaba 201", resp.StatusCode)
	}
	if string(cuerpo) != `{"a":"<b>&"}` {
		t.Fatalf("cuerpo = %q, se esperaba %q", cuerpo, `{"a":"<b>&"}`)
	}
	if valor := resp.Header.Get("Content-Type"); valor != "application/json; charset=utf-8" {
		t.Fatalf("Content-Type = %q", valor)
	}
	if valor := resp.Header.Get("Content-Length"); valor != "12" {
		t.Fatalf("Content-Length = %q, se esperaba 12", valor)
	}
}

func TestEnviarJSONContentTypeManda(t *testing.T) {
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		EnviarJSON(w, http.StatusOK, map[string]any{"a": 1}, map[string]string{"Content-Type": "text/plain"})
	}))
	defer servidor.Close()

	resp, err := http.Get(servidor.URL)
	if err != nil {
		t.Fatalf("http.Get: %v", err)
	}
	defer resp.Body.Close()
	if _, err := io.ReadAll(resp.Body); err != nil {
		t.Fatalf("leer cuerpo: %v", err)
	}
	if valor := resp.Header.Get("Content-Type"); valor != "application/json; charset=utf-8" {
		t.Fatalf("Content-Type = %q, debía mandar el de JSON", valor)
	}
}

func TestEnviarError(t *testing.T) {
	con2FA := fallo.Nuevo(403, "sin")
	con2FA.Necesita2FA = true
	casos := []struct {
		nombre string
		err    error
		estado int
		cuerpo string
	}{
		{"no encontrado", fallo.Nuevo(404, "No existe"), 404, `{"error":"No existe"}`},
		{"con dos factores", con2FA, 403, `{"error":"sin","needs2fa":true}`},
		{"error normal", errors.New("boom /ruta/interna"), 500, `{"error":"Error interno"}`},
		{"estado fuera de rango", fallo.Nuevo(302, "x"), 500, `{"error":"x"}`},
		{"mensaje vacío", fallo.Nuevo(401, ""), 401, `{"error":"Error interno"}`},
		{"envuelto", fmt.Errorf("envuelto: %w", fallo.Nuevo(409, "y")), 409, `{"error":"y"}`},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			rr := httptest.NewRecorder()
			EnviarError(rr, caso.err)
			if rr.Code != caso.estado {
				t.Fatalf("estado = %d, se esperaba %d", rr.Code, caso.estado)
			}
			if rr.Body.String() != caso.cuerpo {
				t.Fatalf("cuerpo = %q, se esperaba %q", rr.Body.String(), caso.cuerpo)
			}
		})
	}
}

func TestProtegerConservaCabeceras(t *testing.T) {
	rr := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	Proteger(rr, r, func(w http.ResponseWriter, r *http.Request) error {
		w.Header().Set("Set-Cookie", "gbsid=x")
		return fallo.Nuevo(http.StatusBadRequest, "mal")
	})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("estado = %d, se esperaba 400", rr.Code)
	}
	if rr.Body.String() != `{"error":"mal"}` {
		t.Fatalf("cuerpo = %q", rr.Body.String())
	}
	if valor := rr.Header().Get("Set-Cookie"); !strings.Contains(valor, "gbsid=x") {
		t.Fatalf("Set-Cookie = %q, debía conservarse", valor)
	}
}

func TestProtegerCortaConexion(t *testing.T) {
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ok" {
			Enviar(w, http.StatusOK, []byte("ok"), nil)
			return
		}
		Proteger(w, r, func(w http.ResponseWriter, r *http.Request) error {
			w.WriteHeader(http.StatusOK)
			w.Write([]byte("abc"))
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			return fallo.Nuevo(500, "tarde")
		})
	}))
	defer servidor.Close()

	resp, err := http.Get(servidor.URL + "/")
	if err != nil {
		t.Fatalf("http.Get: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("estado = %d, se esperaba 200", resp.StatusCode)
	}
	if _, err := io.ReadAll(resp.Body); err == nil {
		t.Fatalf("se esperaba error de lectura tras cortar la conexión")
	}
	resp.Body.Close()

	resp2, err := http.Get(servidor.URL + "/ok")
	if err != nil {
		t.Fatalf("el servidor dejó de atender: %v", err)
	}
	defer resp2.Body.Close()
	cuerpo, err := io.ReadAll(resp2.Body)
	if err != nil {
		t.Fatalf("leer segunda respuesta: %v", err)
	}
	if resp2.StatusCode != http.StatusOK || string(cuerpo) != "ok" {
		t.Fatalf("segunda respuesta = %d %q", resp2.StatusCode, cuerpo)
	}
}

func TestProtegerFlushSinEscribir(t *testing.T) {
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ok" {
			Enviar(w, http.StatusOK, []byte("ok"), nil)
			return
		}
		Proteger(w, r, func(w http.ResponseWriter, r *http.Request) error {
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			return fallo.Nuevo(500, "tarde")
		})
	}))
	defer servidor.Close()

	resp, err := http.Get(servidor.URL + "/")
	if err != nil {
		t.Fatalf("http.Get: %v", err)
	}
	cuerpo, err := io.ReadAll(resp.Body)
	if err == nil {
		t.Fatalf("se esperaba error de lectura tras cortar la conexión")
	}
	if strings.Contains(string(cuerpo), `"error"`) {
		t.Fatalf("no debía llegar cuerpo de error, llegó %q", cuerpo)
	}
	resp.Body.Close()

	resp2, err := http.Get(servidor.URL + "/ok")
	if err != nil {
		t.Fatalf("el servidor dejó de atender: %v", err)
	}
	defer resp2.Body.Close()
	if cuerpo, err := io.ReadAll(resp2.Body); err != nil || string(cuerpo) != "ok" {
		t.Fatalf("segunda respuesta = %d %q (%v)", resp2.StatusCode, cuerpo, err)
	}
}

// escritorConLectorFrom es un escritor que sí ofrece la vía rápida, para
// comprobar que el envoltorio la delega.
type escritorConLectorFrom struct {
	http.ResponseWriter
	llamadas int
}

func (e *escritorConLectorFrom) ReadFrom(origen io.Reader) (int64, error) {
	e.llamadas++
	return io.Copy(e.ResponseWriter, origen)
}

func TestEscritorConMemoriaReadFrom(t *testing.T) {
	t.Run("delega y marca escrito", func(t *testing.T) {
		falso := &escritorConLectorFrom{ResponseWriter: httptest.NewRecorder()}
		memoria := &escritorConMemoria{ResponseWriter: falso}
		n, err := memoria.ReadFrom(strings.NewReader("abc"))
		if err != nil || n != 3 {
			t.Fatalf("ReadFrom = (%d, %v), se esperaba (3, nil)", n, err)
		}
		if !memoria.escrito {
			t.Fatalf("escrito = false, se esperaba true")
		}
		if falso.llamadas != 1 {
			t.Fatalf("llamadas a la vía rápida = %d, se esperaba 1", falso.llamadas)
		}
		if cuerpo := falso.ResponseWriter.(*httptest.ResponseRecorder).Body.String(); cuerpo != "abc" {
			t.Fatalf("cuerpo = %q", cuerpo)
		}
	})

	t.Run("sin vía rápida copia igual", func(t *testing.T) {
		rr := httptest.NewRecorder()
		memoria := &escritorConMemoria{ResponseWriter: rr}
		n, err := memoria.ReadFrom(strings.NewReader("abc"))
		if err != nil || n != 3 {
			t.Fatalf("ReadFrom = (%d, %v), se esperaba (3, nil)", n, err)
		}
		if !memoria.escrito {
			t.Fatalf("escrito = false, se esperaba true")
		}
		if rr.Body.String() != "abc" {
			t.Fatalf("cuerpo = %q", rr.Body.String())
		}
	})

	t.Run("origen vacío no marca escrito", func(t *testing.T) {
		falso := &escritorConLectorFrom{ResponseWriter: httptest.NewRecorder()}
		memoria := &escritorConMemoria{ResponseWriter: falso}
		n, err := memoria.ReadFrom(strings.NewReader(""))
		if err != nil || n != 0 {
			t.Fatalf("ReadFrom = (%d, %v), se esperaba (0, nil)", n, err)
		}
		if memoria.escrito {
			t.Fatalf("escrito = true con origen vacío")
		}
	})
}

func TestEnviarJSONNoCodificable(t *testing.T) {
	rr := httptest.NewRecorder()
	EnviarJSON(rr, http.StatusOK, map[string]any{"x": make(chan int)}, nil)
	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("estado = %d, se esperaba 500", rr.Code)
	}
	if rr.Body.String() != `{"error":"Error interno"}` {
		t.Fatalf("cuerpo = %q", rr.Body.String())
	}
}

func TestProtegerContextoCancelado(t *testing.T) {
	rr := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	ctx, cancelar := context.WithCancel(r.Context())
	cancelar()
	r = r.WithContext(ctx)
	Proteger(rr, r, func(w http.ResponseWriter, r *http.Request) error {
		return errors.New("tarde")
	})
	if rr.Body.Len() != 0 {
		t.Fatalf("cuerpo = %q, debía quedar vacío", rr.Body.String())
	}
	if len(rr.Header()) != 0 {
		t.Fatalf("cabeceras = %v, debían quedar vacías", rr.Header())
	}
}
