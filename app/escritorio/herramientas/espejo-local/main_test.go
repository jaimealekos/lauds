package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type avisoLinea chan string

func (a avisoLinea) Write(p []byte) (int, error) {
	select {
	case a <- string(p):
	default:
	}
	return len(p), nil
}

func TestRunValidaFlags(t *testing.T) {
	casos := []struct {
		nombre string
		args   []string
		espera string
		codigo int
	}{
		{"sin nas", []string{"-datos", t.TempDir()}, "-nas", 2},
		{"sin datos", []string{"-nas", "http://127.0.0.1:1"}, "-datos", 2},
		{"argumento sobrante", []string{"-nas", "http://127.0.0.1:1", "-datos", t.TempDir(), "x"}, "sobrante", 2},
		{"flag desconocida", []string{"-otra"}, "flag provided but not defined", 2},
		{"nas inválida", []string{"-nas", "ftp://x", "-datos", t.TempDir()}, "NASURL", 1},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			var errBuf bytes.Buffer
			code := run(context.Background(), caso.args, io.Discard, &errBuf)
			if code != caso.codigo {
				t.Fatalf("código = %d; se esperaba %d (%q)", code, caso.codigo, errBuf.String())
			}
			if !strings.Contains(errBuf.String(), caso.espera) {
				t.Fatalf("stderr %q no contiene %q", errBuf.String(), caso.espera)
			}
		})
	}
}

func TestRunArrancaYCierra(t *testing.T) {
	nas := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer nas.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	avisos := make(avisoLinea, 1)
	done := make(chan int, 1)
	go func() {
		done <- run(ctx, []string{
			"-nas", nas.URL,
			"-datos", t.TempDir(),
			"-escuchar", "127.0.0.1:0",
			"-sondeo", "100ms",
		}, avisos, io.Discard)
	}()

	var linea string
	select {
	case linea = <-avisos:
	case <-time.After(3 * time.Second):
		t.Fatal("espejo-local no anunció la dirección a tiempo")
	}
	const prefijo = "espejo-local: escuchando en "
	if !strings.HasPrefix(linea, prefijo) {
		t.Fatalf("anuncio inesperado: %q", linea)
	}
	direccion := strings.TrimSpace(strings.TrimPrefix(linea, prefijo))
	resp, err := http.Get(direccion + "/api/local/status")
	if err != nil {
		t.Fatalf("GET %s/api/local/status: %v", direccion, err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/local/status = %d", resp.StatusCode)
	}

	cancel()
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("código al cerrar = %d; se esperaba 0", code)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("espejo-local no terminó al cancelar el contexto")
	}
}
