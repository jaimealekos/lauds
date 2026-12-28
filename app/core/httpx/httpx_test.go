package httpx_test

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"lauds/core/httpx"
)

func TestWriteJSON(t *testing.T) {
	rec := httptest.NewRecorder()
	httpx.WriteJSON(rec, http.StatusCreated, map[string]string{"nombre": "valor"})

	if rec.Code != http.StatusCreated {
		t.Fatalf("estado = %d; se esperaba %d", rec.Code, http.StatusCreated)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Fatalf("Content-Type = %q", ct)
	}
	if !strings.HasSuffix(rec.Body.String(), "\n") {
		t.Fatalf("el cuerpo debe terminar en salto de línea: %q", rec.Body.String())
	}
	var got map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("JSON no válido: %v", err)
	}
	if got["nombre"] != "valor" {
		t.Fatalf("cuerpo = %v", got)
	}
}

func TestWriteJSONMarshalError(t *testing.T) {
	rec := httptest.NewRecorder()
	httpx.WriteJSON(rec, http.StatusOK, make(chan int))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("estado = %d; se esperaba 500", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Fatalf("Content-Type = %q", ct)
	}
	var got map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("JSON no válido: %v", err)
	}
	if !strings.Contains(got["error"], "error interno") {
		t.Fatalf("error = %q", got["error"])
	}
}

func TestWriteErrorWithCode(t *testing.T) {
	rec := httptest.NewRecorder()
	httpx.WriteError(rec, http.StatusBadRequest, "core.missing", "falta algo")

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("estado = %d", rec.Code)
	}
	var got map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("JSON no válido: %v", err)
	}
	if got["error"] != "falta algo" || got["code"] != "core.missing" {
		t.Fatalf("cuerpo = %v", got)
	}
}

func TestWriteErrorWithoutCode(t *testing.T) {
	rec := httptest.NewRecorder()
	httpx.WriteError(rec, http.StatusNotFound, "", "no existe")

	if rec.Code != http.StatusNotFound {
		t.Fatalf("estado = %d", rec.Code)
	}
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("JSON no válido: %v", err)
	}
	if got["error"] != "no existe" {
		t.Fatalf("error = %v", got["error"])
	}
	if _, exists := got["code"]; exists {
		t.Fatalf("no debe emitirse la clave code cuando está vacío: %v", got)
	}
}

func TestGzipJSONCompressesLargeBodyWhenAccepted(t *testing.T) {
	payload := map[string]string{"texto": strings.Repeat("abc", 1024)}
	handler := httpx.GzipJSON(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, payload)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Accept-Encoding", "gzip, deflate")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("Content-Encoding = %q", rec.Header().Get("Content-Encoding"))
	}
	if !strings.Contains(rec.Header().Get("Vary"), "Accept-Encoding") {
		t.Fatalf("falta Vary: %q", rec.Header().Get("Vary"))
	}
	zr, err := gzip.NewReader(bytes.NewReader(rec.Body.Bytes()))
	if err != nil {
		t.Fatalf("no es gzip: %v", err)
	}
	defer zr.Close()
	raw, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("error descomprimiendo: %v", err)
	}
	var got map[string]string
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("JSON no válido: %v", err)
	}
	if got["texto"] != payload["texto"] {
		t.Fatalf("cuerpo descomprimido no coincide")
	}
}

func TestGzipJSONLeavesSmallOrUnacceptedBodiesAlone(t *testing.T) {
	cases := []struct {
		name   string
		header string
		body   string
		ct     string
	}{
		{name: "sin gzip", header: "", body: strings.Repeat("x", 2048), ct: "application/json"},
		{name: "cuerpo pequeño", header: "gzip", body: `{"a":1}`, ct: "application/json"},
		{name: "no json", header: "gzip", body: strings.Repeat("x", 2048), ct: "text/plain"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			handler := httpx.GzipJSON(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", tc.ct)
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(tc.body))
			}))
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tc.header != "" {
				req.Header.Set("Accept-Encoding", tc.header)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Header().Get("Content-Encoding") != "" {
				t.Fatalf("no debía comprimirse: %q", rec.Header().Get("Content-Encoding"))
			}
			if rec.Body.String() != tc.body {
				t.Fatalf("cuerpo alterado")
			}
			if !strings.Contains(rec.Header().Get("Vary"), "Accept-Encoding") {
				t.Fatalf("falta Vary: %q", rec.Header().Get("Vary"))
			}
		})
	}
}

func TestRequireMethod(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	if !httpx.RequireMethod(rec, req, http.MethodGet, http.MethodHead) {
		t.Fatalf("GET debería estar permitido")
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("no debía escribir nada: %q", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/", nil)
	if httpx.RequireMethod(rec, req, http.MethodGet, http.MethodHead) {
		t.Fatalf("POST no debería estar permitido")
	}
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("estado = %d", rec.Code)
	}
	if allow := rec.Header().Get("Allow"); allow != "GET, HEAD" {
		t.Fatalf("Allow = %q", allow)
	}
	var got map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("JSON no válido: %v", err)
	}
	if !strings.Contains(got["error"], "POST") {
		t.Fatalf("error = %q", got["error"])
	}
}
