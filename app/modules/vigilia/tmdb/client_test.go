package tmdb

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestReadToken(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "no-existe")
	if _, err := readToken(missing); !errors.Is(err, ErrNoToken) {
		t.Fatalf("fichero ausente: quiero ErrNoToken, tuve %v", err)
	} else if !strings.Contains(err.Error(), "falta el token de TMDb en "+missing) {
		t.Fatalf("mensaje sin la ruta: %v", err)
	}
	empty := filepath.Join(dir, "vacio")
	if err := os.WriteFile(empty, []byte("  \n\t"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readToken(empty); !errors.Is(err, ErrNoToken) {
		t.Fatalf("fichero vacío: quiero ErrNoToken, tuve %v", err)
	}
	good := filepath.Join(dir, "token")
	if err := os.WriteFile(good, []byte("  secreto-123 \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := readToken(good)
	if err != nil {
		t.Fatal(err)
	}
	if got != "secreto-123" {
		t.Fatalf("token recortado = %q", got)
	}
}

func TestClientRetryAfter(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	c := newClient(Options{BaseURL: srv.URL, RPS: 1000}, "token")
	c.limiter = newLimiter(1000)
	start := time.Now()
	resp, err := c.get(context.Background(), srv.URL+"/x", true)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 || string(resp.Body) != "ok" {
		t.Fatalf("respuesta = %d %q", resp.StatusCode, resp.Body)
	}
	if calls.Load() != 2 {
		t.Fatalf("llamadas = %d, quiero 2", calls.Load())
	}
	if elapsed := time.Since(start); elapsed < 900*time.Millisecond {
		t.Fatalf("no esperó Retry-After: %v", elapsed)
	}
}

func TestClientRetries5xx(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) <= 3 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("bien"))
	}))
	defer srv.Close()
	c := newClient(Options{BaseURL: srv.URL, RPS: 1000}, "token")
	start := time.Now()
	resp, err := c.get(context.Background(), srv.URL+"/x", true)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 || string(resp.Body) != "bien" {
		t.Fatalf("respuesta = %d %q", resp.StatusCode, resp.Body)
	}
	if calls.Load() != 4 {
		t.Fatalf("llamadas = %d, quiero 4", calls.Load())
	}
	if elapsed := time.Since(start); elapsed < 7*retryBackoff { // 1 + 2 + 4 esperas
		t.Fatalf("esperas demasiado cortas: %v", elapsed)
	}
}

func TestClientGivesUpAfter5xx(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	c := newClient(Options{BaseURL: srv.URL, RPS: 1000}, "token")
	if _, err := c.get(context.Background(), srv.URL+"/x", true); err == nil {
		t.Fatal("quería error tras reintentos")
	}
	if calls.Load() != 4 {
		t.Fatalf("llamadas = %d, quiero 4", calls.Load())
	}
}

func TestClientRateLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	c := newClient(Options{BaseURL: srv.URL, RPS: 5}, "token")
	start := time.Now()
	for i := 0; i < 20; i++ {
		if _, err := c.get(context.Background(), srv.URL+"/x", true); err != nil {
			t.Fatal(err)
		}
	}
	if elapsed := time.Since(start); elapsed < 3800*time.Millisecond {
		t.Fatalf("20 peticiones a 5 RPS tardaron %v (< 3,8 s)", elapsed)
	}
}

func TestClientTokenOnlyToBaseURL(t *testing.T) {
	var authAPI, authImage atomic.Bool
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer secreto" {
			authAPI.Store(true)
		}
		w.WriteHeader(200)
	}))
	defer api.Close()
	img := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			authImage.Store(true)
		}
		w.WriteHeader(200)
	}))
	defer img.Close()
	c := newClient(Options{BaseURL: api.URL, ImageURL: img.URL, RPS: 1000}, "secreto")
	if _, err := c.get(context.Background(), api.URL+"/movie/1/credits", true); err != nil {
		t.Fatal(err)
	}
	if _, err := c.get(context.Background(), img.URL+"/x.jpg", false); err != nil {
		t.Fatal(err)
	}
	if !authAPI.Load() {
		t.Fatal("la petición a BaseURL no llevó el token")
	}
	if authImage.Load() {
		t.Fatal("la petición a ImageURL llevó el token")
	}
}
