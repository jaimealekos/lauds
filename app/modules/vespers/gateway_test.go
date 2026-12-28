package vespers

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"lauds/common/catalog"
	"lauds/common/model"
)

func TestDownloadsProxy(t *testing.T) {
	type seen struct {
		method    string
		path      string
		query     string
		cookie    []string
		origin    []string
		refer     []string
		auth      []string
		forwarded []string
		realIP    []string
	}
	var got seen
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = seen{
			method:    r.Method,
			path:      r.URL.Path,
			query:     r.URL.RawQuery,
			cookie:    r.Header.Values("Cookie"),
			origin:    r.Header.Values("Origin"),
			refer:     r.Header.Values("Referer"),
			auth:      r.Header.Values("Authorization"),
			forwarded: r.Header.Values("X-Forwarded-For"),
			realIP:    r.Header.Values("X-Real-IP"),
		}
		w.Header().Set("Set-Cookie", "session=secreto; Path=/")
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "hola")
	}))
	defer worker.Close()

	opts := testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return basicSnapshot(time.Now()), nil
	})
	opts.DownloadsURL = worker.URL
	srv := newTestServer(t, opts)

	req := httptest.NewRequest(http.MethodGet, "/api/vespers/engine/torrents?x=1", nil)
	req.RemoteAddr = testRemoteLocal
	req.Header.Set("Cookie", "a=b")
	req.Header.Set("Origin", "http://origen")
	req.Header.Set("Referer", "http://origen/pagina")
	req.Header.Set("Authorization", "Bearer token")
	req.Header.Set("X-Forwarded-For", "203.0.113.5")
	req.Header.Set("X-Real-IP", "203.0.113.5")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("código %d: %s", rec.Code, rec.Body.String())
	}
	if rec.Body.String() != "hola" {
		t.Errorf("cuerpo = %q", rec.Body.String())
	}
	if got.method != http.MethodGet || got.path != "/api/torrents" || got.query != "x=1" {
		t.Errorf("trabajador recibió %s %s?%s", got.method, got.path, got.query)
	}
	if len(got.cookie) != 0 || len(got.origin) != 0 || len(got.refer) != 0 || len(got.auth) != 0 {
		t.Errorf("cabeceras no eliminadas: cookie=%v origin=%v referer=%v authorization=%v",
			got.cookie, got.origin, got.refer, got.auth)
	}
	if len(got.forwarded) != 0 || len(got.realIP) != 0 {
		t.Errorf("cabeceras de proxy del cliente no eliminadas: x-forwarded-for=%v x-real-ip=%v",
			got.forwarded, got.realIP)
	}
	if values := rec.Header().Values("Set-Cookie"); len(values) != 0 {
		t.Errorf("Set-Cookie de la respuesta no debería salir: %v", values)
	}
}

func TestDownloadsProxyDown(t *testing.T) {
	closed := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	closedURL := closed.URL
	closed.Close()

	opts := testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return basicSnapshot(time.Now()), nil
	})
	opts.DownloadsURL = closedURL
	srv := newTestServer(t, opts)

	rec := doRequest(t, srv.Handler(), http.MethodGet, "/api/vespers/engine/torrents", "", testRemoteLocal)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("código %d, se esperaba 502", rec.Code)
	}
	msg := decodeError(t, rec)
	for _, want := range []string{"descargas", closedURL, "contenedor bibliotecario-trabajador"} {
		if !strings.Contains(msg, want) {
			t.Errorf("mensaje %q no contiene %q", msg, want)
		}
	}
}
