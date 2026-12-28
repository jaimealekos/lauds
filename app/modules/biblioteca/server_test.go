package biblioteca

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"lauds/common/catalog"
	"lauds/common/model"
)

func TestAccessControl(t *testing.T) {
	srv := newTestServer(t, testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return basicSnapshot(time.Now()), nil
	}))

	rec := doRequest(t, srv.Handler(), http.MethodGet, "/api/core/status", "", testRemotePublic)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("pública: código %d, se esperaba 403", rec.Code)
	}
	if got := decodeError(t, rec); got != "acceso solo desde la red local o la tailnet" {
		t.Errorf("mensaje = %q", got)
	}
	if ct := rec.Header().Get("Content-Type"); ct != jsonContentType {
		t.Errorf("Content-Type = %q", ct)
	}

	for _, remote := range []string{testRemoteLocal, testRemoteTailnet} {
		rec := doRequest(t, srv.Handler(), http.MethodGet, "/api/core/status", "", remote)
		if rec.Code != http.StatusOK {
			t.Errorf("remota %s: código %d, se esperaba 200", remote, rec.Code)
		}
	}
}

func TestRequestOriginPolicy(t *testing.T) {
	srv := newTestServer(t, testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return basicSnapshot(time.Now()), nil
	}))
	defer srv.Close()

	send := func(method, host string, headers map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/api/nada", nil)
		req.RemoteAddr = testRemoteLocal
		if host != "" {
			req.Host = host
		}
		for key, value := range headers {
			req.Header.Set(key, value)
		}
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		return rec
	}

	modifying := []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}
	for _, method := range modifying {
		rec := send(method, "", map[string]string{"Sec-Fetch-Site": "cross-site"})
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s con Sec-Fetch-Site cross-site: código %d, se esperaba 403", method, rec.Code)
		}
		rec = send(method, "bibliotecario.local:8097", map[string]string{"Origin": "http://evil.example"})
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s con Origin ajeno: código %d, se esperaba 403", method, rec.Code)
		}
		rec = send(method, "bibliotecario.local", map[string]string{"Origin": "http://bibliotecario.local:8097"})
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s con Origin de otro puerto: código %d, se esperaba 403", method, rec.Code)
		}
		rec = send(method, "", nil)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s sin Origin: código %d, se esperaba 404", method, rec.Code)
		}
		rec = send(method, "bibliotecario.local:8097", map[string]string{"Origin": "http://bibliotecario.local:8097"})
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s con Origin coincidente: código %d, se esperaba 404", method, rec.Code)
		}
		rec = send(method, "nas:8097", map[string]string{"Origin": "http://127.0.0.1:51234"})
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s con Origin de loopback (pasarela de escritorio): código %d, se esperaba 404", method, rec.Code)
		}
		rec = send(method, "127.0.0.1:8097", map[string]string{"Origin": "https://nas.example.ts.net:9443", "Sec-Fetch-Site": "same-origin"})
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s same-origin tras un proxy que cambia Host: código %d, se esperaba 404", method, rec.Code)
		}
		rec = send(method, "", map[string]string{"Sec-Fetch-Site": "same-origin"})
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s con Sec-Fetch-Site same-origin: código %d, se esperaba 404", method, rec.Code)
		}
	}
	rec := send(http.MethodGet, "", map[string]string{"Sec-Fetch-Site": "cross-site"})
	if rec.Code != http.StatusNotFound {
		t.Errorf("GET con Sec-Fetch-Site cross-site: código %d, se esperaba 404", rec.Code)
	}
}

func TestStatusBeforeAndAfterRefresh(t *testing.T) {
	readAt := time.Date(2026, 12, 15, 10, 30, 0, 0, time.UTC)
	cat := catalog.New()
	srv := newTestServer(t, testOptions(cat, func(context.Context) (*model.Snapshot, error) {
		return basicSnapshot(readAt), nil
	}))

	var status struct {
		Catalog struct {
			Loaded         bool       `json:"loaded"`
			ReadAt         *time.Time `json:"read_at"`
			Refreshing     bool       `json:"refreshing"`
			LastStarted    *time.Time `json:"last_started"`
			LastFinished   *time.Time `json:"last_finished"`
			LastDurationMs int64      `json:"last_duration_ms"`
			LastError      string     `json:"last_error"`
		} `json:"catalog"`
	}

	rec := doRequest(t, srv.Handler(), http.MethodGet, "/api/core/status", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("status antes: código %d", rec.Code)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
		t.Fatalf("status antes JSON: %v", err)
	}
	if status.Catalog.Loaded || status.Catalog.ReadAt != nil {
		t.Errorf("antes de leer: loaded=%v read_at=%v", status.Catalog.Loaded, status.Catalog.ReadAt)
	}
	if status.Catalog.Refreshing || status.Catalog.LastStarted != nil || status.Catalog.LastFinished != nil {
		t.Errorf("estado inicial inesperado: %+v", status.Catalog)
	}

	if err := srv.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/core/status", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("status después: código %d", rec.Code)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
		t.Fatalf("status después JSON: %v", err)
	}
	if !status.Catalog.Loaded {
		t.Error("loaded debería ser true tras Refresh")
	}
	if status.Catalog.ReadAt == nil || !status.Catalog.ReadAt.Equal(readAt) {
		t.Errorf("read_at = %v, se esperaba %v", status.Catalog.ReadAt, readAt)
	}
	if status.Catalog.LastStarted == nil || status.Catalog.LastFinished == nil {
		t.Errorf("last_started/last_finished deberían estar rellenos: %+v", status.Catalog)
	}
	if status.Catalog.LastError != "" {
		t.Errorf("last_error = %q", status.Catalog.LastError)
	}
}

func TestRefreshErrorKeepsCatalog(t *testing.T) {
	readAt := time.Date(2026, 12, 15, 11, 0, 0, 0, time.UTC)
	first := basicSnapshot(readAt)
	var mu sync.Mutex
	var readErr error
	cat := catalog.New()
	srv := newTestServer(t, testOptions(cat, func(context.Context) (*model.Snapshot, error) {
		mu.Lock()
		defer mu.Unlock()
		if readErr != nil {
			return nil, readErr
		}
		return first, nil
	}))
	if err := srv.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh inicial: %v", err)
	}

	mu.Lock()
	readErr = errors.New("plex no responde")
	mu.Unlock()
	err := srv.Refresh(context.Background())
	if err == nil || !strings.Contains(err.Error(), "plex no responde") {
		t.Fatalf("Refresh con error = %v", err)
	}
	if cat.Snapshot() != first {
		t.Error("el catálogo anterior debería seguir intacto")
	}
	if _, ok := cat.Item("plex:item:1"); !ok {
		t.Error("el elemento anterior debería seguir disponible")
	}
	if !cat.ReadAt().Equal(readAt) {
		t.Errorf("ReadAt = %v, se esperaba %v", cat.ReadAt(), readAt)
	}

	rec := doRequest(t, srv.Handler(), http.MethodGet, "/api/core/status", "", testRemoteLocal)
	var status struct {
		Catalog struct {
			Loaded    bool   `json:"loaded"`
			LastError string `json:"last_error"`
		} `json:"catalog"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
		t.Fatalf("status JSON: %v", err)
	}
	if !status.Catalog.Loaded {
		t.Error("loaded debería seguir true")
	}
	if !strings.Contains(status.Catalog.LastError, "plex no responde") {
		t.Errorf("last_error = %q", status.Catalog.LastError)
	}
}

func TestRefreshBusy(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	srv := newTestServer(t, testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		close(entered)
		<-release
		return basicSnapshot(time.Now()), nil
	}))

	go func() {
		done <- srv.Refresh(context.Background())
	}()
	<-entered

	if err := srv.Refresh(context.Background()); !errors.Is(err, ErrBusy) {
		t.Errorf("segundo Refresh = %v, se esperaba ErrBusy", err)
	}
	rec := doRequest(t, srv.Handler(), http.MethodPost, "/api/biblioteca/refresh", "", testRemoteLocal)
	if rec.Code != http.StatusConflict {
		t.Errorf("POST refresh durante lectura: código %d, se esperaba 409", rec.Code)
	}
	if got := decodeError(t, rec); got != ErrBusy.Error() {
		t.Errorf("error = %q, se esperaba %q", got, ErrBusy.Error())
	}

	close(release)
	if err := <-done; err != nil {
		t.Errorf("primer Refresh = %v", err)
	}
}
