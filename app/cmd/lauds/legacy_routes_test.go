package main

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"lauds/common/model"
)

// TestLegacyRoutesRemoved comprueba que las rutas heredadas de bibliotecario
// ya no existen en la escucha principal y sus equivalentes nuevas responden.
func TestLegacyRoutesRemoved(t *testing.T) {
	configPath := writeServirTestConfig(t, "0s")
	opts := servirOptions{
		read: func(context.Context) (*model.Snapshot, error) {
			return &model.Snapshot{
				ReadAt: time.Now(),
				Libraries: []model.Library{
					{ID: "lib1", Name: "Películas", Kind: model.LibraryMovies},
				},
				Items: []model.Item{
					{ID: "plex:item:1", Kind: model.KindMovie, LibraryID: "lib1", Title: "Una"},
				},
				Report: model.Report{SchemaVersion: "1", Totals: map[string]int64{"items": 1}},
			}, nil
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var stdout, stderr lockedBuffer
	codes := startServirWith(ctx, opts, configPath, &stdout, &stderr)
	addr := waitAddress(t, &stdout, &stderr)
	base := "http://" + addr
	waitLoaded(t, base, 10*time.Second, &stdout, &stderr)

	cases := []struct {
		method  string
		oldPath string
		newPath string
		body    string
	}{
		{http.MethodGet, "/api/status", "/api/core/status", ""},
		{http.MethodGet, "/api/libraries", "/api/biblioteca/libraries", ""},
		{http.MethodGet, "/api/items", "/api/biblioteca/items", ""},
		{http.MethodGet, "/api/items/plex:item:1", "/api/biblioteca/items/plex:item:1", ""},
		{http.MethodGet, "/api/report", "/api/biblioteca/report", ""},
		{http.MethodGet, "/api/health", "/api/biblioteca/health", ""},
		{http.MethodGet, "/api/health/deletions", "/api/biblioteca/health/deletions", ""},
		{http.MethodPost, "/api/health/delete", "/api/biblioteca/health/delete", "{}"},
		{http.MethodPost, "/api/plex/refresh", "/api/biblioteca/refresh", ""},
		{http.MethodGet, "/api/sync/manifest", "/api/biblioteca/sync/manifest", ""},
		{http.MethodGet, "/api/sync/chunk/no-existe", "/api/biblioteca/sync/chunk/no-existe", ""},
		{http.MethodGet, "/api/sync/events", "/api/biblioteca/sync/events", ""},
		{http.MethodGet, "/img/240/noexiste.jpg", "/api/biblioteca/img/240/noexiste.jpg", ""},
		{http.MethodGet, "/api/cine/status", "/api/vigilia/cine/status", ""},
		{http.MethodGet, "/api/play/item/x", "/api/vigilia/play/item/x", ""},
		{http.MethodGet, "/api/compression/candidates", "/api/scriptorium/candidates", ""},
		{http.MethodPost, "/api/compression/probes", "/api/scriptorium/probes", "{}"},
		{http.MethodPost, "/api/compression/jobs", "/api/scriptorium/jobs", "{}"},
		{http.MethodGet, "/api/compression/status", "/api/scriptorium/engine/status", ""},
		{http.MethodGet, "/api/downloads/torrents", "/api/vespers/engine/torrents", ""},
	}
	client := &http.Client{Timeout: 5 * time.Second}
	do := func(method, target, body string) (*http.Response, string) {
		t.Helper()
		req, err := http.NewRequest(method, base+target, strings.NewReader(body))
		if err != nil {
			t.Fatalf("petición %s %s: %v", method, target, err)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, target, err)
		}
		if target == "/api/biblioteca/sync/events" {
			return resp, ""
		}
		data, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			t.Fatalf("leer %s %s: %v", method, target, err)
		}
		return resp, string(data)
	}

	for _, tc := range cases {
		oldResp, oldBody := do(tc.method, tc.oldPath, tc.body)
		if oldPath := tc.oldPath; oldResp.StatusCode != http.StatusNotFound || !strings.Contains(oldBody, "ruta no encontrada") {
			t.Errorf("%s %s: código %d, cuerpo %q; se esperaba 404 de ruta no encontrada", tc.method, oldPath, oldResp.StatusCode, oldBody)
		}
		newResp, newBody := do(tc.method, tc.newPath, tc.body)
		if tc.newPath == "/api/biblioteca/sync/events" {
			newResp.Body.Close()
			if newResp.StatusCode != http.StatusOK {
				t.Errorf("%s %s: código %d, se esperaba 200", tc.method, tc.newPath, newResp.StatusCode)
			}
			continue
		}
		if strings.Contains(newBody, "ruta no encontrada") {
			t.Errorf("%s %s: la ruta nueva no respondió (código %d, cuerpo %q)", tc.method, tc.newPath, newResp.StatusCode, newBody)
		}
	}

	cancel()
	if code := waitServeCode(t, codes, &stderr); code != 0 {
		t.Fatalf("código = %d; se esperaba 0; stderr: %s", code, stderr.String())
	}
}
