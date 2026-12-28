package biblioteca

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"lauds/common/catalog"
	"lauds/common/model"
)

func TestItemsQueriesAndDetail(t *testing.T) {
	cat := catalog.New()
	snap := basicSnapshot(time.Now())
	srv := newTestServer(t, testOptions(cat, func(context.Context) (*model.Snapshot, error) {
		return snap, nil
	}))
	if err := srv.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	for _, target := range []string{
		"/api/biblioteca/items?q=pelicula&limit=x",
		"/api/biblioteca/items?offset=mal",
		"/api/biblioteca/items?sort=nope",
	} {
		rec := doRequest(t, srv.Handler(), http.MethodGet, target, "", testRemoteLocal)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: código %d, se esperaba 400", target, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); ct != jsonContentType {
			t.Errorf("%s: Content-Type = %q", target, ct)
		}
		decodeError(t, rec)
	}

	rec := doRequest(t, srv.Handler(), http.MethodGet, "/api/biblioteca/items?library=lib1&sort=title&limit=10", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("items correcto: código %d: %s", rec.Code, rec.Body.String())
	}
	var page catalog.Page
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatalf("página JSON: %v", err)
	}
	if page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != "plex:item:1" {
		t.Errorf("página inesperada: %+v", page)
	}

	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/biblioteca/items/plex:item:1", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("detalle: código %d", rec.Code)
	}
	var detail catalog.ItemDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatalf("detalle JSON: %v", err)
	}
	if detail.Item.ID != "plex:item:1" {
		t.Errorf("detalle id = %q", detail.Item.ID)
	}

	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/biblioteca/items/plex:item:999", "", testRemoteLocal)
	if rec.Code != http.StatusNotFound {
		t.Errorf("inexistente: código %d, se esperaba 404", rec.Code)
	}
	decodeError(t, rec)

	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/biblioteca/libraries", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Errorf("libraries: código %d", rec.Code)
	}
	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/biblioteca/report", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Errorf("report: código %d", rec.Code)
	}

}
