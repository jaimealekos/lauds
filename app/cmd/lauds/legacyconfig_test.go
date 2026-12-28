package main

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lauds/cmd/lauds/internal/config"
	"lauds/common/model"
	"lauds/core/configfile"
	"lauds/modules/biblioteca"
	"lauds/modules/scriptorium"
	"lauds/modules/vespers"
	"lauds/modules/vigilia"
)

func decodeModule(t *testing.T, file *configfile.File, name string, dst any) {
	t.Helper()
	if err := configfile.DecodeSection(name, file.Modules[name], dst); err != nil {
		t.Fatalf("sección %s: %v", name, err)
	}
}

func TestConvertDefaultConfig(t *testing.T) {
	old := config.Default()
	file, err := Convert(&old)
	if err != nil {
		t.Fatalf("Convert: %v", err)
	}
	if file.Core.Listen != old.Listen {
		t.Errorf("listen = %q", file.Core.Listen)
	}
	if file.Core.DataDir != "/volume1/apps/bibliotecario/datos" {
		t.Errorf("data_dir = %q", file.Core.DataDir)
	}
	if file.Core.TmpDir != "/volume1/apps/bibliotecario/tmp" {
		t.Errorf("tmp_dir = %q", file.Core.TmpDir)
	}
	if file.Core.WebDir != old.WebDir {
		t.Errorf("web_dir = %q", file.Core.WebDir)
	}
	bib := biblioteca.DefaultConfig()
	decodeModule(t, file, "biblioteca", &bib)
	if bib.ImagesDir != old.ImagesDir || bib.WorkDir != "/volume1/apps/bibliotecario/tmp" ||
		bib.ExportDir != "/volume1/apps/bibliotecario/exportacion/plex" {
		t.Errorf("rutas de biblioteca = work %q export %q images %q", bib.WorkDir, bib.ExportDir, bib.ImagesDir)
	}
	if bib.Health.RemovalLog != old.Health.RemovalLog || bib.SyncChunkRows != old.SyncChunkRows {
		t.Errorf("biblioteca health/sync inesperados: %q %d", bib.Health.RemovalLog, bib.SyncChunkRows)
	}
	vig := vigilia.DefaultConfig()
	decodeModule(t, file, "vigilia", &vig)
	if vig.Cine.Dir != "/volume1/apps/bibliotecario/cine" || !vig.Cine.Enabled {
		t.Errorf("cine = %+v", vig.Cine)
	}
	if vig.Play.PlexPreferences != old.Play.PlexPreferences || !vig.Play.Enabled {
		t.Errorf("play = %+v", vig.Play)
	}
	if vig.SQLite != old.SQLite {
		t.Errorf("sqlite = %q", vig.SQLite)
	}
	scr := scriptorium.DefaultConfig()
	decodeModule(t, file, "scriptorium", &scr)
	if scr.URL != old.CompressionURL || scr.Params.FPSPerMegapixel != old.Compression.FPSPerMegapixel {
		t.Errorf("scriptorium = %+v", scr)
	}
	ves := vespers.DefaultConfig()
	decodeModule(t, file, "vespers", &ves)
	if ves.URL != old.DownloadsURL {
		t.Errorf("vespers url = %q", ves.URL)
	}
}

func writeOldConfig(t *testing.T, path string, fields map[string]any) {
	t.Helper()
	data, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestMigrarConfiguracionRutasDentroYFuera(t *testing.T) {
	oldDir := t.TempDir()
	oldPath := filepath.Join(oldDir, "config.json")
	outside := t.TempDir()
	writeOldConfig(t, oldPath, map[string]any{
		"listen":        "127.0.0.1:18097",
		"images_dir":    filepath.Join(oldDir, "imagenes"),
		"export_dir":    filepath.Join(oldDir, "exportacion", "plex"),
		"work_dir":      filepath.Join(oldDir, "tmp"),
		"plex_data_dir": filepath.Join(outside, "plex"),
		"health":        map[string]any{"removal_log": filepath.Join(oldDir, "datos", "borrados.jsonl")},
		"cine":          map[string]any{"enabled": false, "dir": filepath.Join(oldDir, "cine")},
		"play":          map[string]any{"enabled": false},
	})
	newDir := t.TempDir()
	hasta := filepath.Join(newDir, "lauds", "lauds.json")
	var stdout, stderr lockedBuffer
	code := runMigrarConfiguracion(context.Background(), []string{"-desde", oldPath, "-hasta", hasta}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("código %d: %s", code, stderr.String())
	}
	data, err := os.ReadFile(hasta)
	if err != nil {
		t.Fatal(err)
	}
	file, err := configfile.Parse(data)
	if err != nil {
		t.Fatalf("configfile.Parse: %v", err)
	}
	wantCoreDir := filepath.Join(newDir, "lauds")
	if file.Core.DataDir != filepath.Join(wantCoreDir, "datos") ||
		file.Core.TmpDir != filepath.Join(wantCoreDir, "tmp") ||
		file.Core.WebDir != filepath.Join(wantCoreDir, "web") {
		t.Errorf("core dirs = %q %q %q", file.Core.DataDir, file.Core.TmpDir, file.Core.WebDir)
	}
	bib := biblioteca.DefaultConfig()
	decodeModule(t, file, "biblioteca", &bib)
	if bib.ImagesDir != "" || bib.ExportDir != "" || bib.WorkDir != "" || bib.Health.RemovalLog != "" {
		t.Errorf("rutas dentro de la carpeta vieja no se vaciaron: %+v", bib)
	}
	if bib.PlexDataDir != filepath.Join(outside, "plex") {
		t.Errorf("plex_data_dir de fuera = %q", bib.PlexDataDir)
	}
	if !strings.HasPrefix(bib.PlexDB, "/volume1/PlexMediaServer/") {
		t.Errorf("plex_db de fuera = %q", bib.PlexDB)
	}
	vig := vigilia.DefaultConfig()
	decodeModule(t, file, "vigilia", &vig)
	if vig.Cine.Dir != "" {
		t.Errorf("cine.dir dentro = %q", vig.Cine.Dir)
	}
}

func TestMigrarConfiguracionDestinoExistente(t *testing.T) {
	oldDir := t.TempDir()
	oldPath := filepath.Join(oldDir, "config.json")
	writeOldConfig(t, oldPath, map[string]any{"cine": map[string]any{"enabled": false}, "play": map[string]any{"enabled": false}})
	hasta := filepath.Join(t.TempDir(), "lauds.json")
	if err := os.WriteFile(hasta, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr lockedBuffer
	code := runMigrarConfiguracion(context.Background(), []string{"-desde", oldPath, "-hasta", hasta}, &stdout, &stderr)
	if code == 0 {
		t.Fatal("debía fallar con destino existente")
	}
	if !strings.Contains(stderr.String(), "ya existe; no se pisa") {
		t.Errorf("stderr = %q", stderr.String())
	}
	data, _ := os.ReadFile(hasta)
	if string(data) != "original" {
		t.Errorf("el destino se pisó: %q", data)
	}
}

func TestServirAceptaLaudsJSONDeMigrar(t *testing.T) {
	oldDir := t.TempDir()
	oldPath := filepath.Join(oldDir, "config.json")
	writeOldConfig(t, oldPath, map[string]any{
		"listen":           "127.0.0.1:0",
		"refresh_interval": "0s",
		"export_dir":       filepath.Join(oldDir, "exportacion"),
		"images_dir":       filepath.Join(oldDir, "imagenes"),
		"work_dir":         filepath.Join(oldDir, "tmp"),
		"plex_data_dir":    t.TempDir(),
		"web_dir":          "",
		"health":           map[string]any{"removal_log": filepath.Join(oldDir, "datos", "borrados.jsonl")},
		"cine":             map[string]any{"enabled": false},
		"play":             map[string]any{"enabled": false},
	})
	// El listen 127.0.0.1:0 no es válido para lauds.json; se usa un puerto libre.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	writeOldConfig(t, oldPath, map[string]any{
		"listen":           addr,
		"refresh_interval": "0s",
		"export_dir":       filepath.Join(oldDir, "exportacion"),
		"images_dir":       filepath.Join(oldDir, "imagenes"),
		"work_dir":         filepath.Join(oldDir, "tmp"),
		"plex_data_dir":    t.TempDir(),
		"web_dir":          "",
		"health":           map[string]any{"removal_log": filepath.Join(oldDir, "datos", "borrados.jsonl")},
		"cine":             map[string]any{"enabled": false},
		"play":             map[string]any{"enabled": false},
	})
	newDir := t.TempDir()
	hasta := filepath.Join(newDir, "lauds.json")
	if err := os.MkdirAll(filepath.Join(newDir, "web"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(newDir, "web", "index.html"), []byte("<html>ok</html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errOut lockedBuffer
	if code := runMigrarConfiguracion(context.Background(), []string{"-desde", oldPath, "-hasta", hasta}, &out, &errOut); code != 0 {
		t.Fatalf("migrar: %d: %s", code, errOut.String())
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	opts := servirOptions{
		read: func(context.Context) (*model.Snapshot, error) {
			return &model.Snapshot{ReadAt: time.Now()}, nil
		},
	}
	var stdout, stderr lockedBuffer
	codes := make(chan int, 1)
	go func() {
		codes <- runServirWith(ctx, []string{"-config", hasta}, &stdout, &stderr, opts)
	}()
	gotAddr := waitAddress(t, &stdout, &stderr)
	waitLoaded(t, "http://"+gotAddr, 10*time.Second, &stdout, &stderr)
	cancel()
	if code := waitServeCode(t, codes, &stderr); code != 0 {
		t.Fatalf("servir con lauds.json: código %d: %s", code, stderr.String())
	}
}

func TestServirModuloFallidoDejaLosDemasSirviendo(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	blocker := filepath.Join(t.TempDir(), "cine-bloqueado")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(map[string]any{
		"core": map[string]any{
			"listen":           addr,
			"trusted_networks": []string{"127.0.0.0/8"},
			"data_dir":         t.TempDir(),
			"tmp_dir":          t.TempDir(),
			"web_dir":          "",
		},
		"modules": map[string]any{
			"vigilia": map[string]any{
				"cine": map[string]any{"enabled": true, "dir": blocker},
				"play": map[string]any{"enabled": false},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(t.TempDir(), "lauds.json")
	if err := os.WriteFile(configPath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	opts := servirOptions{
		read: func(context.Context) (*model.Snapshot, error) {
			return &model.Snapshot{ReadAt: time.Now()}, nil
		},
	}
	var stdout, stderr lockedBuffer
	codes := make(chan int, 1)
	go func() {
		codes <- runServirWith(ctx, []string{"-config", configPath}, &stdout, &stderr, opts)
	}()
	base := "http://" + waitAddress(t, &stdout, &stderr)
	waitLoaded(t, base, 10*time.Second, &stdout, &stderr)
	resp, err := http.Get(base + "/api/core/modules")
	if err != nil {
		t.Fatalf("GET /api/core/modules: %v", err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Modules []struct {
			Info struct {
				ID string `json:"id"`
			} `json:"info"`
			Status struct {
				Module string `json:"module"`
				Phase  string `json:"phase"`
				Reason string `json:"reason"`
			} `json:"status"`
		} `json:"modules"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("módulos JSON: %v: %s", err, body)
	}
	phases := map[string]string{}
	reasons := map[string]string{}
	for _, item := range payload.Modules {
		phases[item.Status.Module] = item.Status.Phase
		reasons[item.Status.Module] = item.Status.Reason
	}
	if phases["biblioteca"] != "active" {
		t.Errorf("biblioteca = %q; se esperaba active", phases["biblioteca"])
	}
	if phases["vigilia"] != "failed" || reasons["vigilia"] == "" {
		t.Errorf("vigilia = %q (%q); se esperaba failed con motivo", phases["vigilia"], reasons["vigilia"])
	}
	resp, err = http.Get(base + "/api/biblioteca/libraries")
	if err != nil {
		t.Fatalf("GET libraries: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("biblioteca sirve con vigilia fallida: código %d", resp.StatusCode)
	}
	cancel()
	if code := waitServeCode(t, codes, &stderr); code != 0 {
		t.Fatalf("código %d: %s", code, stderr.String())
	}
}
