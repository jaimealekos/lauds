package biblioteca

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"lauds/common/catalog"
	"lauds/common/model"
	"lauds/common/services"
	"lauds/core/configfile"
	"lauds/core/host"
)

func TestModuleProvidesServices(t *testing.T) {
	var _ services.Catalog = (*Module)(nil)
	var _ services.Sync = (*Module)(nil)
	var _ services.Images = (*Module)(nil)
	var _ services.Refresher = (*Module)(nil)
}

func TestPrepareResolvesOwnFoldersAndKeepsAbsolute(t *testing.T) {
	dataDir := t.TempDir()
	tmpDir := t.TempDir()
	absoluteImages := filepath.Join(t.TempDir(), "imagenes-ajenas")
	file := &configfile.File{
		Core: configfile.Core{
			Listen:          ":8097",
			TrustedNetworks: []string{"127.0.0.1/32"},
			DataDir:         dataDir,
			TmpDir:          tmpDir,
		},
		Modules: map[string]json.RawMessage{
			"biblioteca": json.RawMessage(`{"images_dir":"` + absoluteImages + `"}`),
		},
	}
	h := host.New(host.Deps{Info: New().Info(), Config: file})
	mod := New()
	if err := mod.Prepare(context.Background(), h); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	if mod.cfg.WorkDir != filepath.Join(tmpDir, "biblioteca") {
		t.Errorf("work_dir = %q", mod.cfg.WorkDir)
	}
	if mod.cfg.ExportDir != filepath.Join(dataDir, "biblioteca", "exportacion", "plex") {
		t.Errorf("export_dir = %q", mod.cfg.ExportDir)
	}
	if mod.cfg.Health.RemovalLog != filepath.Join(dataDir, "biblioteca", "borrados.jsonl") {
		t.Errorf("removal_log = %q", mod.cfg.Health.RemovalLog)
	}
	if mod.cfg.ImagesDir != absoluteImages {
		t.Errorf("images_dir absoluta = %q; se esperaba %q", mod.cfg.ImagesDir, absoluteImages)
	}
}

func TestRefreshPublishesCatalogEventAndIncrementsGeneration(t *testing.T) {
	cat := catalog.New()
	readAt := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	snap := &model.Snapshot{ReadAt: readAt, Libraries: []model.Library{{ID: "l", Name: "Pelis", Kind: model.LibraryMovies}}}
	srv := newTestServer(t, testOptions(cat, func(context.Context) (*model.Snapshot, error) {
		return snap, nil
	}))
	defer srv.Close()
	ch, cancel := srv.bus.Subscribe("biblioteca.catalog.published", 4)
	defer cancel()
	before := srv.Generation()
	if err := srv.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if srv.Generation() <= before {
		t.Fatalf("Generation no subió: %d -> %d", before, srv.Generation())
	}
	select {
	case ev := <-ch:
		var data struct {
			ReadAt time.Time `json:"read_at"`
		}
		if err := json.Unmarshal(ev.Data, &data); err != nil {
			t.Fatalf("evento JSON: %v", err)
		}
		if !data.ReadAt.Equal(readAt) {
			t.Errorf("read_at = %v; se esperaba %v", data.ReadAt, readAt)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no llegó el evento biblioteca.catalog.published")
	}
}

func TestHealthAndImagesRoutes(t *testing.T) {
	snap := &model.Snapshot{
		ReadAt:    time.Now(),
		Libraries: []model.Library{{ID: "lib1", Name: "Pelis", Kind: model.LibraryMovies}},
	}
	cat := catalog.New()
	srv := newTestServer(t, testOptions(cat, func(context.Context) (*model.Snapshot, error) { return snap, nil }))
	defer srv.Close()
	if err := srv.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	for _, tc := range []struct {
		path string
		code int
	}{
		{"/api/biblioteca/health", http.StatusOK},
		{"/api/biblioteca/health/deletions", http.StatusOK},
		{"/api/biblioteca/img/240/noexiste.jpg", http.StatusNotFound},
	} {
		rec := doRequest(t, srv.Handler(), "GET", tc.path, "", testRemoteLocal)
		if rec.Code != tc.code {
			t.Errorf("%s: código %d, se esperaba %d", tc.path, rec.Code, tc.code)
		}
	}
}
