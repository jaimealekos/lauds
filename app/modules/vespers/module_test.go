package vespers

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"lauds/common/catalog"
	"lauds/common/model"
)

func TestVespersEngineRoute(t *testing.T) {
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, r.URL.Path)
	}))
	defer worker.Close()
	opts := testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return basicSnapshot(time.Now()), nil
	})
	opts.DownloadsURL = worker.URL
	srv := newTestServer(t, opts)
	defer srv.Close()
	rec := doRequest(t, srv.Handler(), http.MethodGet, "/api/vespers/engine/torrents?x=1", "", testRemoteLocal)
	if rec.Code != http.StatusOK || rec.Body.String() != "/api/torrents" {
		t.Errorf("GET /api/vespers/engine/torrents?x=1 = %d %q", rec.Code, rec.Body.String())
	}
	for path, want := range map[string]string{
		"/api/vespers/web/":                 "/",
		"/api/vespers/web/static/js/app.js": "/static/js/app.js",
		"/api/vespers/web/api/state":        "/api/state",
	} {
		rec := doRequest(t, srv.Handler(), http.MethodGet, path, "", testRemoteLocal)
		if rec.Code != http.StatusOK || rec.Body.String() != want {
			t.Errorf("GET %s = %d %q, se esperaba %q", path, rec.Code, rec.Body.String(), want)
		}
	}
}
