// Configuración y valores por defecto del módulo vigilia (cine y reproducción).
package vigilia

import (
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"time"

	"lauds/core/host"
)

// Duration es un time.Duration que en JSON se escribe como texto.
type Duration time.Duration

func (d Duration) MarshalJSON() ([]byte, error) {
	return json.Marshal(time.Duration(d).String())
}

func (d *Duration) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("duración debe ser texto (por ejemplo \"6h\"): %w", err)
	}
	parsed, err := time.ParseDuration(s)
	if err != nil {
		return fmt.Errorf("duración inválida %q: %w", s, err)
	}
	*d = Duration(parsed)
	return nil
}

// Config es la sección modules.vigilia de lauds.json.
type Config struct {
	Cine   CineConfig `json:"cine"`
	Play   PlayConfig `json:"play"`
	SQLite string     `json:"sqlite"`
}

type CineConfig struct {
	Enabled         bool       `json:"enabled"`
	Dir             string     `json:"dir"`
	BaseURL         string     `json:"base_url"`
	RefreshInterval Duration   `json:"refresh_interval"`
	MinInterval     Duration   `json:"min_interval"`
	MinRatio        float64    `json:"min_ratio"`
	Nice            int        `json:"nice"`
	TMDb            TMDbConfig `json:"tmdb"`
}

type TMDbConfig struct {
	Enabled   bool     `json:"enabled"`
	TokenPath string   `json:"token_path"`
	BaseURL   string   `json:"base_url"`
	ImageURL  string   `json:"image_url"`
	RPS       float64  `json:"rps"`
	Refresh   Duration `json:"refresh"`
}

type PlayConfig struct {
	Enabled         bool     `json:"enabled"`
	PlexURL         string   `json:"plex_url"`
	PlexPreferences string   `json:"plex_preferences"`
	ClientID        string   `json:"client_id"`
	RemuxURL        string   `json:"remux_url"`
	MaxSessions     int      `json:"max_sessions"`
	SessionTTL      Duration `json:"session_ttl"`
	WatchedRatio    float64  `json:"watched_ratio"`
	MaxBitrateKbps  int      `json:"max_bitrate_kbps"`
	Resolution      string   `json:"resolution"`
}

// PlayOptions es la configuración de reproducción ya traducida.
type PlayOptions struct {
	Enabled        bool
	RemuxURL       string
	MaxSessions    int
	SessionTTL     time.Duration
	WatchedRatio   float64
	MaxBitrateKbps int
	Resolution     string
}

// DefaultConfig devuelve los valores por defecto de vigilia.
func DefaultConfig() Config {
	return Config{
		SQLite: "sqlite3",
		Cine: CineConfig{
			Enabled:         true,
			Dir:             "",
			BaseURL:         "https://datasets.imdbws.com",
			RefreshInterval: Duration(720 * time.Hour),
			MinInterval:     Duration(24 * time.Hour),
			MinRatio:        0.9,
			Nice:            19,
			TMDb: TMDbConfig{
				Enabled:   true,
				TokenPath: "",
				BaseURL:   "https://api.themoviedb.org/3",
				ImageURL:  "https://image.tmdb.org/t/p/w185",
				RPS:       20,
				Refresh:   Duration(720 * time.Hour),
			},
		},
		Play: PlayConfig{
			Enabled:         true,
			PlexURL:         "http://127.0.0.1:32400",
			PlexPreferences: "/volume1/PlexMediaServer/AppData/Plex Media Server/Preferences.xml",
			ClientID:        "bibliotecario-nas",
			RemuxURL:        "http://127.0.0.1:8099",
			MaxSessions:     6,
			SessionTTL:      Duration(6 * time.Hour),
			WatchedRatio:    0.9,
			MaxBitrateKbps:  20000,
			Resolution:      "1920x1080",
		},
	}
}

// TMDbTokenPath devuelve la ruta del token de TMDb.
func (c CineConfig) TMDbTokenPath() string {
	if c.TMDb.TokenPath != "" {
		return c.TMDb.TokenPath
	}
	return filepath.Join(c.Dir, "tmdb.token")
}

func (c *Config) resolve(h *host.Host) error {
	if c.SQLite == "" {
		return fmt.Errorf("vigilia: sqlite: valor vacío; indica el programa sqlite3 (por ejemplo \"sqlite3\")")
	}
	if c.Cine.Dir == "" {
		c.Cine.Dir = filepath.Join(h.DataDir(), "cine")
	}
	if err := validateCine(c.Cine); err != nil {
		return err
	}
	if err := validatePlay(c.Play); err != nil {
		return err
	}
	return nil
}

const (
	maxTMDbRPS = 50
)

var resolutionPattern = regexp.MustCompile(`^[0-9]+x[0-9]+$`)

func validateURL(key, raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("vigilia: %s: URL inválida %q; debe ser http:// o https:// con host", key, raw)
	}
	return nil
}

func validateCine(c CineConfig) error {
	if !c.Enabled {
		return nil
	}
	if c.Dir == "" {
		return fmt.Errorf("vigilia: cine.dir: valor vacío con cine.enabled activo; indica una carpeta de datos")
	}
	if c.BaseURL == "" {
		return fmt.Errorf("vigilia: cine.base_url: valor vacío con cine.enabled activo; indica una URL http:// o https://")
	}
	if err := validateURL("cine.base_url", c.BaseURL); err != nil {
		return err
	}
	if c.RefreshInterval <= 0 {
		return fmt.Errorf("vigilia: cine.refresh_interval: valor %s debe ser mayor que 0", time.Duration(c.RefreshInterval))
	}
	if c.MinInterval <= 0 {
		return fmt.Errorf("vigilia: cine.min_interval: valor %s debe ser mayor que 0", time.Duration(c.MinInterval))
	}
	if c.MinRatio <= 0 || c.MinRatio > 1 {
		return fmt.Errorf("vigilia: cine.min_ratio debe estar entre 0 y 1: valor %g", c.MinRatio)
	}
	if c.Nice < 0 || c.Nice > 19 {
		return fmt.Errorf("vigilia: cine.nice fuera de 0..19: valor %d", c.Nice)
	}
	t := c.TMDb
	if !t.Enabled {
		return nil
	}
	if err := validateURL("cine.tmdb.base_url", t.BaseURL); err != nil {
		return err
	}
	if err := validateURL("cine.tmdb.image_url", t.ImageURL); err != nil {
		return err
	}
	if t.RPS <= 0 || t.RPS > maxTMDbRPS {
		return fmt.Errorf("vigilia: cine.tmdb.rps debe estar entre 0 y %d: valor %g", maxTMDbRPS, t.RPS)
	}
	if t.Refresh <= 0 {
		return fmt.Errorf("vigilia: cine.tmdb.refresh: valor %s debe ser mayor que 0", time.Duration(t.Refresh))
	}
	return nil
}

func validatePlay(p PlayConfig) error {
	if !p.Enabled {
		return nil
	}
	if err := validateURL("play.plex_url", p.PlexURL); err != nil {
		return err
	}
	if err := validateURL("play.remux_url", p.RemuxURL); err != nil {
		return err
	}
	if p.PlexPreferences == "" {
		return fmt.Errorf("vigilia: play.plex_preferences: valor vacío con play.enabled activo; indica la ruta del Preferences.xml de Plex")
	}
	if p.ClientID == "" {
		return fmt.Errorf("vigilia: play.client_id: valor vacío con play.enabled activo; indica un identificador de cliente")
	}
	if p.MaxSessions < 1 {
		return fmt.Errorf("vigilia: play.max_sessions: valor %d debe ser 1 o mayor", p.MaxSessions)
	}
	if p.SessionTTL <= 0 {
		return fmt.Errorf("vigilia: play.session_ttl: valor %s debe ser mayor que 0", time.Duration(p.SessionTTL))
	}
	if p.WatchedRatio <= 0 || p.WatchedRatio > 1 {
		return fmt.Errorf("vigilia: play.watched_ratio debe estar entre 0 y 1: valor %g", p.WatchedRatio)
	}
	if p.MaxBitrateKbps <= 0 {
		return fmt.Errorf("vigilia: play.max_bitrate_kbps: valor %d debe ser mayor que 0", p.MaxBitrateKbps)
	}
	if !resolutionPattern.MatchString(p.Resolution) {
		return fmt.Errorf("vigilia: play.resolution: valor %q no válido; debe tener la forma <ancho>x<alto>, p. ej. 1920x1080", p.Resolution)
	}
	return nil
}

func (p PlayConfig) options() PlayOptions {
	return PlayOptions{
		Enabled:        p.Enabled,
		RemuxURL:       p.RemuxURL,
		MaxSessions:    p.MaxSessions,
		SessionTTL:     time.Duration(p.SessionTTL),
		WatchedRatio:   p.WatchedRatio,
		MaxBitrateKbps: p.MaxBitrateKbps,
		Resolution:     p.Resolution,
	}
}
