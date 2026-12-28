// Configuración y valores por defecto del módulo de biblioteca.
package biblioteca

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"lauds/core/host"
)

// Duration es un time.Duration que en JSON se escribe como texto de
// time.ParseDuration ("6h", "30m").
type Duration time.Duration

func (d Duration) MarshalJSON() ([]byte, error) {
	return marshalJSONString(time.Duration(d).String())
}

func (d *Duration) UnmarshalJSON(b []byte) error {
	return unmarshalJSONDuration(b, (*time.Duration)(d))
}

// Config es la sección modules.biblioteca de lauds.json.
type Config struct {
	PlexDB          string       `json:"plex_db"`
	PlexCopy        string       `json:"plex_copy"`
	WorkDir         string       `json:"work_dir"`
	ExportDir       string       `json:"export_dir"`
	SQLite          string       `json:"sqlite"`
	RefreshInterval Duration     `json:"refresh_interval"`
	PlexDataDir     string       `json:"plex_data_dir"`
	ImagesDir       string       `json:"images_dir"`
	ImageWidths     []int        `json:"image_widths"`
	SyncChunkRows   int          `json:"sync_chunk_rows"`
	Health          HealthConfig `json:"health"`
}

// HealthConfig agrupa los umbrales de salud y las opciones de borrado.
type HealthConfig struct {
	LowResWidth    int64    `json:"low_res_width"`
	LowResHeight   int64    `json:"low_res_height"`
	YearTolerance  int64    `json:"year_tolerance"`
	Languages      []string `json:"languages"`
	VideoExts      []string `json:"video_exts"`
	CheckFiles     bool     `json:"check_files"`
	RemovalEnabled bool     `json:"removal_enabled"`
	RemovalLog     string   `json:"removal_log"`
}

// DefaultConfig devuelve los valores por defecto de biblioteca. Las carpetas
// propias vacías significan «la del módulo en datos/<id>/» (o tmp/<id>).
func DefaultConfig() Config {
	return Config{
		PlexDB:          "/volume1/PlexMediaServer/AppData/Plex Media Server/Plug-in Support/Databases/com.plexapp.plugins.library.db",
		PlexCopy:        "",
		WorkDir:         "",
		ExportDir:       "",
		SQLite:          "sqlite3",
		RefreshInterval: Duration(6 * time.Hour),
		PlexDataDir:     "/volume1/PlexMediaServer/AppData/Plex Media Server",
		ImagesDir:       "",
		ImageWidths:     []int{240, 480},
		SyncChunkRows:   4000,
		Health: HealthConfig{
			LowResWidth:    1200,
			LowResHeight:   700,
			YearTolerance:  1,
			Languages:      []string{"es", "spa", "esp", "es-es", "es-419", "es-mx", "spanish", "español", "espanol", "castellano"},
			VideoExts:      []string{".mkv", ".mp4", ".avi", ".m4v", ".mov", ".wmv", ".mpg", ".mpeg", ".ts", ".m2ts", ".webm", ".flv", ".divx", ".ogm", ".vob", ".iso"},
			CheckFiles:     true,
			RemovalEnabled: true,
			RemovalLog:     "",
		},
	}
}

// resolve aplica las carpetas por defecto del módulo y valida la sección.
func (c *Config) resolve(h *host.Host) error {
	dataDir := h.DataDir()
	if c.WorkDir == "" {
		c.WorkDir = h.TmpDir()
	}
	if c.ExportDir == "" {
		c.ExportDir = filepath.Join(dataDir, "exportacion", "plex")
	}
	if c.ImagesDir == "" {
		c.ImagesDir = filepath.Join(dataDir, "imagenes")
	}
	if c.Health.RemovalLog == "" {
		c.Health.RemovalLog = filepath.Join(dataDir, "borrados.jsonl")
	}
	if c.SQLite == "" {
		return fmt.Errorf("biblioteca: sqlite: valor vacío; indica el programa sqlite3 (por ejemplo \"sqlite3\")")
	}
	if c.RefreshInterval < 0 {
		return fmt.Errorf("biblioteca: refresh_interval: valor negativo %s; debe ser 0 o mayor", time.Duration(c.RefreshInterval))
	}
	if err := validateImageWidths(c.ImageWidths); err != nil {
		return err
	}
	if c.SyncChunkRows < minSyncChunkRows || c.SyncChunkRows > maxSyncChunkRows {
		return fmt.Errorf("biblioteca: sync_chunk_rows: valor %d fuera de %d..%d", c.SyncChunkRows, minSyncChunkRows, maxSyncChunkRows)
	}
	if c.Health.LowResWidth <= 0 {
		return fmt.Errorf("biblioteca: health.low_res_width: valor %d debe ser mayor que 0", c.Health.LowResWidth)
	}
	if c.Health.LowResHeight <= 0 {
		return fmt.Errorf("biblioteca: health.low_res_height: valor %d debe ser mayor que 0", c.Health.LowResHeight)
	}
	if c.Health.YearTolerance < 0 {
		return fmt.Errorf("biblioteca: health.year_tolerance: valor %d no puede ser negativo", c.Health.YearTolerance)
	}
	if len(c.Health.Languages) == 0 {
		return fmt.Errorf("biblioteca: health.languages: lista vacía; indica al menos un idioma (por ejemplo es)")
	}
	if len(c.Health.VideoExts) == 0 {
		return fmt.Errorf("biblioteca: health.video_exts: lista vacía; indica al menos una extensión (por ejemplo .mkv)")
	}
	for _, ext := range c.Health.VideoExts {
		if !strings.HasPrefix(ext, ".") || len(ext) < 2 {
			return fmt.Errorf("biblioteca: health.video_exts: extensión %q debe empezar por punto (por ejemplo .mkv)", ext)
		}
	}
	if c.Health.RemovalEnabled && c.Health.RemovalLog == "" {
		return fmt.Errorf("biblioteca: health.removal_log: valor vacío con removal_enabled activo; indica una ruta de registro")
	}
	return nil
}

const (
	minImageWidth    = 16
	maxImageWidth    = 2048
	minSyncChunkRows = 100
	maxSyncChunkRows = 100000
)

func validateImageWidths(widths []int) error {
	if len(widths) == 0 {
		return fmt.Errorf("biblioteca: image_widths: lista vacía; indica al menos un ancho (por ejemplo [240, 480])")
	}
	seen := make(map[int]bool, len(widths))
	for _, w := range widths {
		if w < minImageWidth || w > maxImageWidth {
			return fmt.Errorf("biblioteca: image_widths: ancho %d fuera de %d..%d", w, minImageWidth, maxImageWidth)
		}
		if seen[w] {
			return fmt.Errorf("biblioteca: image_widths: ancho %d repetido", w)
		}
		seen[w] = true
	}
	return nil
}
