// Conversión del config.json plano de bibliotecario a lauds.json.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"lauds/cmd/lauds/internal/config"
	"lauds/core/configfile"
	"lauds/modules/biblioteca"
	"lauds/modules/scriptorium"
	"lauds/modules/scriptorium/compression"
	"lauds/modules/vespers"
	"lauds/modules/vigilia"
)

// laudsDocument es la forma JSON de lauds.json que se escribe al disco.
type laudsDocument struct {
	Core     configfile.Core            `json:"core"`
	Modules  map[string]json.RawMessage `json:"modules"`
	Disabled []string                   `json:"disabled,omitempty"`
}

// Convert arma un lauds.json a partir de la configuración plana vieja. Las
// rutas del config.json viejo se escriben absolutas para conservar el
// comportamiento de siempre.
func Convert(old *config.Config) (*configfile.File, error) {
	if old == nil {
		return nil, errors.New("legacyconfig: la configuración vieja es nil")
	}
	appDir := legacyAppDir(old)
	path := func(p string) string { return legacyPath(appDir, p) }

	bib := biblioteca.Config{
		PlexDB:          path(old.PlexDB),
		PlexCopy:        path(old.PlexCopy),
		WorkDir:         path(old.WorkDir),
		ExportDir:       path(old.ExportDir),
		SQLite:          old.SQLite,
		RefreshInterval: biblioteca.Duration(time.Duration(old.RefreshInterval)),
		PlexDataDir:     path(old.PlexDataDir),
		ImagesDir:       path(old.ImagesDir),
		ImageWidths:     append([]int(nil), old.ImageWidths...),
		SyncChunkRows:   old.SyncChunkRows,
		Health: biblioteca.HealthConfig{
			LowResWidth:    old.Health.LowResWidth,
			LowResHeight:   old.Health.LowResHeight,
			YearTolerance:  old.Health.YearTolerance,
			Languages:      append([]string(nil), old.Health.Languages...),
			VideoExts:      append([]string(nil), old.Health.VideoExts...),
			CheckFiles:     old.Health.CheckFiles,
			RemovalEnabled: old.Health.RemovalEnabled,
			RemovalLog:     path(old.Health.RemovalLog),
		},
	}
	vig := vigilia.Config{
		SQLite: old.SQLite,
		Cine: vigilia.CineConfig{
			Enabled:         old.Cine.Enabled,
			Dir:             path(old.Cine.Dir),
			BaseURL:         old.Cine.BaseURL,
			RefreshInterval: vigilia.Duration(time.Duration(old.Cine.RefreshInterval)),
			MinInterval:     vigilia.Duration(time.Duration(old.Cine.MinInterval)),
			MinRatio:        old.Cine.MinRatio,
			Nice:            old.Cine.Nice,
			TMDb: vigilia.TMDbConfig{
				Enabled:   old.Cine.TMDb.Enabled,
				TokenPath: path(old.Cine.TMDb.TokenPath),
				BaseURL:   old.Cine.TMDb.BaseURL,
				ImageURL:  old.Cine.TMDb.ImageURL,
				RPS:       old.Cine.TMDb.RPS,
				Refresh:   vigilia.Duration(time.Duration(old.Cine.TMDb.Refresh)),
			},
		},
		Play: vigilia.PlayConfig{
			Enabled:         old.Play.Enabled,
			PlexURL:         old.Play.PlexURL,
			PlexPreferences: path(old.Play.PlexPreferences),
			ClientID:        old.Play.ClientID,
			RemuxURL:        old.Play.RemuxURL,
			MaxSessions:     old.Play.MaxSessions,
			SessionTTL:      vigilia.Duration(time.Duration(old.Play.SessionTTL)),
			WatchedRatio:    old.Play.WatchedRatio,
			MaxBitrateKbps:  old.Play.MaxBitrateKbps,
			Resolution:      old.Play.Resolution,
		},
	}
	scr := scriptorium.Config{
		URL:    old.CompressionURL,
		Params: compressionParamsFromOld(old.Compression),
	}
	ves := vespers.Config{URL: old.DownloadsURL}

	modules := map[string]json.RawMessage{}
	for name, section := range map[string]any{
		"biblioteca":  bib,
		"vigilia":     vig,
		"scriptorium": scr,
		"vespers":     ves,
	} {
		raw, err := json.Marshal(section)
		if err != nil {
			return nil, fmt.Errorf("legacyconfig: sección %s: %w", name, err)
		}
		modules[name] = raw
	}
	file := &configfile.File{
		Core: configfile.Core{
			Listen:          old.Listen,
			TrustedNetworks: append([]string(nil), old.TrustedNetworks...),
			DataDir:         filepath.Join(appDir, "datos"),
			TmpDir:          filepath.Join(appDir, "tmp"),
			WebDir:          path(old.WebDir),
			LegacyListeners: []configfile.LegacyListener{},
		},
		Modules:  modules,
		Disabled: nil,
	}
	return file, nil
}

func compressionParamsFromOld(c config.Compression) compression.Params {
	return compression.Params{
		EfficientCodecs:  append([]string(nil), c.EfficientCodecs...),
		TargetBPP:        cloneFloatMap(c.TargetBPP),
		MinSizeBytes:     c.MinSizeBytes,
		MinSavingBytes:   c.MinSavingBytes,
		AudioBitsPerChan: c.AudioBitsPerChan,
		FPSPerMegapixel:  c.FPSPerMegapixel,
	}
}

func cloneFloatMap(src map[string]float64) map[string]float64 {
	if src == nil {
		return nil
	}
	dst := make(map[string]float64, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

// legacyAppDir deduce la carpeta de la aplicación de las rutas absolutas del
// config.json viejo.
func legacyAppDir(old *config.Config) string {
	for _, p := range []string{old.ImagesDir, old.WebDir, old.Cine.Dir} {
		if p != "" && filepath.IsAbs(p) {
			return filepath.Dir(filepath.Clean(p))
		}
	}
	if old.Health.RemovalLog != "" && filepath.IsAbs(old.Health.RemovalLog) {
		dir := filepath.Dir(filepath.Clean(old.Health.RemovalLog))
		if filepath.Base(dir) == "datos" {
			return filepath.Dir(dir)
		}
		return dir
	}
	if abs, err := filepath.Abs("."); err == nil {
		return abs
	}
	return "."
}

func legacyPath(appDir, p string) string {
	if p == "" {
		return ""
	}
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(appDir, p)
}

func fileToDocument(file *configfile.File) laudsDocument {
	modules := file.Modules
	if modules == nil {
		modules = map[string]json.RawMessage{}
	}
	return laudsDocument{Core: file.Core, Modules: modules, Disabled: file.Disabled}
}

func marshalLauds(file *configfile.File) ([]byte, error) {
	data, err := json.MarshalIndent(fileToDocument(file), "", "  ")
	if err != nil {
		return nil, fmt.Errorf("lauds.json: no se pudo serializar: %w", err)
	}
	return append(data, '\n'), nil
}

// migrateConfig hace la conversión de migrar-configuracion: vacía las rutas
// de módulo dentro de la carpeta vieja y deriva las del núcleo de la carpeta
// del lauds.json nuevo.
func migrateConfig(old *config.Config, oldConfigPath, hasta string) (*configfile.File, error) {
	file, err := Convert(old)
	if err != nil {
		return nil, err
	}
	oldDir, err := filepath.Abs(filepath.Dir(oldConfigPath))
	if err != nil {
		return nil, fmt.Errorf("migrar-configuracion: no se pudo resolver la carpeta de %s: %w", oldConfigPath, err)
	}
	for name, raw := range file.Modules {
		cleaned, err := clearPathsUnder(raw, oldDir)
		if err != nil {
			return nil, fmt.Errorf("migrar-configuracion: sección %s: %w", name, err)
		}
		file.Modules[name] = cleaned
	}
	newDir, err := filepath.Abs(filepath.Dir(hasta))
	if err != nil {
		return nil, fmt.Errorf("migrar-configuracion: no se pudo resolver la carpeta de %s: %w", hasta, err)
	}
	file.Core.DataDir = filepath.Join(newDir, "datos")
	file.Core.TmpDir = filepath.Join(newDir, "tmp")
	file.Core.WebDir = filepath.Join(newDir, "web")
	return file, nil
}

var modulePathKeys = map[string]bool{
	"work_dir":         true,
	"export_dir":       true,
	"images_dir":       true,
	"removal_log":      true,
	"plex_db":          true,
	"plex_copy":        true,
	"plex_data_dir":    true,
	"dir":              true,
	"token_path":       true,
	"plex_preferences": true,
}

func clearPathsUnder(raw json.RawMessage, dir string) (json.RawMessage, error) {
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	var doc any
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("JSON de la sección no válido: %w", err)
	}
	clearPathsValue(doc, dir)
	out, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func clearPathsValue(value any, dir string) {
	switch node := value.(type) {
	case map[string]any:
		for key, child := range node {
			if text, ok := child.(string); ok && modulePathKeys[key] && pathInside(text, dir) {
				node[key] = ""
				continue
			}
			clearPathsValue(child, dir)
		}
	case []any:
		for _, child := range node {
			clearPathsValue(child, dir)
		}
	}
}

func pathInside(path, dir string) bool {
	if path == "" || !filepath.IsAbs(path) {
		return false
	}
	rel, err := filepath.Rel(dir, filepath.Clean(path))
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// writeLaudsFile escribe file en hasta de forma atómica y falla si ya existe.
func writeLaudsFile(file *configfile.File, hasta string) error {
	if _, err := os.Stat(hasta); err == nil {
		return fmt.Errorf("%s ya existe; no se pisa", hasta)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("no se pudo comprobar %s: %w", hasta, err)
	}
	data, err := marshalLauds(file)
	if err != nil {
		return err
	}
	dir := filepath.Dir(hasta)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("no se pudo crear la carpeta %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".lauds-*.tmp")
	if err != nil {
		return fmt.Errorf("no se pudo crear el temporal en %s: %w", dir, err)
	}
	tmpName := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("no se pudo escribir %s: %w", tmpName, err)
	}
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("no se pudo dar permisos a %s: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("no se pudo cerrar %s: %w", tmpName, err)
	}
	if err := os.Rename(tmpName, hasta); err != nil {
		return fmt.Errorf("no se pudo guardar %s: %w", hasta, err)
	}
	ok = true
	return nil
}

// loadConfigCompat lee un config.json viejo o un lauds.json y devuelve la
// configuración plana que esperan las órdenes heredadas como cine-actualizar.
func loadConfigCompat(path string) (config.Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return config.Load(path)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil {
		// Deja que config.Load dé el error con el formato de siempre.
		return config.Load(path)
	}
	if _, ok := top["core"]; !ok {
		return config.Load(path)
	}
	file, err := configfile.Parse(data)
	if err != nil {
		return config.Config{}, err
	}
	bib := biblioteca.DefaultConfig()
	if err := configfile.DecodeSection("biblioteca", file.Modules["biblioteca"], &bib); err != nil {
		return config.Config{}, err
	}
	vig := vigilia.DefaultConfig()
	if err := configfile.DecodeSection("vigilia", file.Modules["vigilia"], &vig); err != nil {
		return config.Config{}, err
	}
	exportDir := bib.ExportDir
	if exportDir == "" {
		exportDir = filepath.Join(file.Core.DataDir, "biblioteca", "exportacion", "plex")
	}
	cineDir := vig.Cine.Dir
	if cineDir == "" {
		cineDir = filepath.Join(file.Core.DataDir, "vigilia", "cine")
	}
	sqlite := vig.SQLite
	if sqlite == "" {
		sqlite = bib.SQLite
	}
	cfg := config.Default()
	cfg.SQLite = sqlite
	cfg.ExportDir = exportDir
	cfg.Cine = config.Cine{
		Enabled:         vig.Cine.Enabled,
		Dir:             cineDir,
		BaseURL:         vig.Cine.BaseURL,
		RefreshInterval: config.Duration(time.Duration(vig.Cine.RefreshInterval)),
		MinInterval:     config.Duration(time.Duration(vig.Cine.MinInterval)),
		MinRatio:        vig.Cine.MinRatio,
		Nice:            vig.Cine.Nice,
		TMDb: config.CineTMDb{
			Enabled:   vig.Cine.TMDb.Enabled,
			TokenPath: vig.Cine.TMDb.TokenPath,
			BaseURL:   vig.Cine.TMDb.BaseURL,
			ImageURL:  vig.Cine.TMDb.ImageURL,
			RPS:       vig.Cine.TMDb.RPS,
			Refresh:   config.Duration(time.Duration(vig.Cine.TMDb.Refresh)),
		},
	}
	return cfg, nil
}
