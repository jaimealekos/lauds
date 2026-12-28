// Lectura del fichero de configuración JSON del núcleo, completando con
// valores por defecto lo que falte y validando el resultado.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

type Config struct {
	Listen          string      `json:"listen"`           // dirección de escucha de la API
	TrustedNetworks []string    `json:"trusted_networks"` // CIDR que pueden usar la API
	PlexDB          string      `json:"plex_db"`          // base viva de Plex
	PlexCopy        string      `json:"plex_copy"`        // si no está vacío, se lee esta copia y no la base viva
	WorkDir         string      `json:"work_dir"`         // directorio de la copia temporal
	ExportDir       string      `json:"export_dir"`       // directorio de exportación tras cada lectura; "" = no exportar
	SQLite          string      `json:"sqlite"`           // programa sqlite3
	RefreshInterval Duration    `json:"refresh_interval"` // cada cuánto se relee Plex; 0 = nunca (solo a petición)
	DownloadsURL    string      `json:"downloads_url"`    // servicio descargas del trabajador
	CompressionURL  string      `json:"compression_url"`  // servicio compresion del trabajador
	Compression     Compression `json:"compression"`
	PlexDataDir     string      `json:"plex_data_dir"`   // carpeta de datos de Plex (portadas), solo lectura
	ImagesDir       string      `json:"images_dir"`      // caché de miniaturas
	ImageWidths     []int       `json:"image_widths"`    // anchos de miniatura; el primero se pregenera
	WebDir          string      `json:"web_dir"`         // carpeta de la web; "" = no servir web
	SyncChunkRows   int         `json:"sync_chunk_rows"` // filas objetivo por paquete de sincronización
	Health          Health      `json:"health"`
	Cine            Cine        `json:"cine"`
	Play            Play        `json:"play"`
}

// Límites de validación de las claves de la tercera entrega.
const (
	minImageWidth    = 16
	maxImageWidth    = 2048
	minSyncChunkRows = 100
	maxSyncChunkRows = 100000
)

type Cine struct {
	Enabled         bool     `json:"enabled"`          // el núcleo mantiene la base de cine y la publica
	Dir             string   `json:"dir"`              // imdb/, trabajo/ y cine.db
	BaseURL         string   `json:"base_url"`         // origen de los conjuntos de IMDb
	RefreshInterval Duration `json:"refresh_interval"` // construcción completa si la base es más vieja
	MinInterval     Duration `json:"min_interval"`     // tiempo mínimo entre dos intentos de actualizar
	MinRatio        float64  `json:"min_ratio"`        // la base nueva no puede tener menos de esta fracción de títulos, personas o créditos de la actual
	Nice            int      `json:"nice"`             // prioridad del proceso hijo cine-actualizar (0..19)
	TMDb            CineTMDb `json:"tmdb"`
}

type CineTMDb struct {
	Enabled   bool     `json:"enabled"`    // cine-actualizar baja TMDb si hay token
	TokenPath string   `json:"token_path"` // "" = <cine.dir>/tmdb.token
	BaseURL   string   `json:"base_url"`   // origen de la API de TMDb
	ImageURL  string   `json:"image_url"`  // origen de las imágenes de TMDb
	RPS       float64  `json:"rps"`        // peticiones por segundo como máximo
	Refresh   Duration `json:"refresh"`    // se vuelve a pedir el reparto de las películas con caché más vieja
}

// TMDbTokenPath devuelve la ruta del token de TMDb: la configurada o, si
// está vacía, tmdb.token dentro de cine.dir.
func (c Cine) TMDbTokenPath() string {
	if c.TMDb.TokenPath != "" {
		return c.TMDb.TokenPath
	}
	return filepath.Join(c.Dir, "tmdb.token")
}

const maxTMDbRPS = 50

type Play struct {
	Enabled         bool     `json:"enabled"`          // rutas /api/vigilia/play/*
	PlexURL         string   `json:"plex_url"`         // servidor HTTP de Plex del NAS
	PlexPreferences string   `json:"plex_preferences"` // Preferences.xml de Plex: de ahí sale el token, que no se copia
	ClientID        string   `json:"client_id"`        // X-Plex-Client-Identifier de bibliotecario
	RemuxURL        string   `json:"remux_url"`        // servicio reproduccion del trabajador
	MaxSessions     int      `json:"max_sessions"`     // sesiones de reproducción abiertas a la vez
	SessionTTL      Duration `json:"session_ttl"`      // una sesión sin usar más tiempo caduca
	WatchedRatio    float64  `json:"watched_ratio"`    // fracción vista a partir de la que se marca como visto
	MaxBitrateKbps  int      `json:"max_bitrate_kbps"` // tope de la conversión de Plex
	Resolution      string   `json:"resolution"`       // resolución máxima de la conversión de Plex, <ancho>x<alto>
}

type Compression struct {
	EfficientCodecs  []string           `json:"efficient_codecs"`       // códecs que ya no se recomprimen
	TargetBPP        map[string]float64 `json:"target_bpp"`             // clase → bits por píxel objetivo
	MinSizeBytes     int64              `json:"min_size_bytes"`         // ficheros más pequeños no se analizan
	MinSavingBytes   int64              `json:"min_saving_bytes"`       // ahorro estimado mínimo para ser candidato
	AudioBitsPerChan int64              `json:"audio_bits_per_channel"` // bits/s por canal si el audio no trae bitrate
	FPSPerMegapixel  float64            `json:"fps_per_megapixel"`      // velocidad de x265 en el NAS para estimar el coste
}

type Health struct {
	LowResWidth    int64    `json:"low_res_width"`   // ancho mínimo para baja resolución
	LowResHeight   int64    `json:"low_res_height"`  // alto mínimo para baja resolución
	YearTolerance  int64    `json:"year_tolerance"`  // diferencia de años permitida
	Languages      []string `json:"languages"`       // códigos que cuentan como español
	VideoExts      []string `json:"video_exts"`      // extensiones de vídeo para huérfanos
	CheckFiles     bool     `json:"check_files"`     // mirar el disco tras cada lectura
	RemovalEnabled bool     `json:"removal_enabled"` // permitir borrar la copia que sobra
	RemovalLog     string   `json:"removal_log"`     // registro de borrados
}

// Duration es un time.Duration que en JSON se escribe como texto de time.ParseDuration ("6h", "30m").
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

// Default devuelve la configuración por defecto documentada en el contrato.
func Default() Config {
	return Config{
		Listen:          "0.0.0.0:8097",
		TrustedNetworks: []string{"127.0.0.0/8", "::1/128", "100.64.0.0/10", "fd7a:115c:a1e0::/48"},
		PlexDB:          "/volume1/PlexMediaServer/AppData/Plex Media Server/Plug-in Support/Databases/com.plexapp.plugins.library.db",
		PlexCopy:        "",
		WorkDir:         "tmp",
		ExportDir:       "exportacion/plex",
		SQLite:          "sqlite3",
		RefreshInterval: Duration(6 * time.Hour),
		DownloadsURL:    "http://127.0.0.1:8096",
		CompressionURL:  "http://127.0.0.1:8098",
		Compression: Compression{
			EfficientCodecs:  []string{"hevc", "h265", "av1", "vp9"},
			TargetBPP:        map[string]float64{"2160p": 0.0479, "1080p": 0.0479, "720p": 0.0532, "sd": 0.0484},
			MinSizeBytes:     20971520,
			MinSavingBytes:   0,
			AudioBitsPerChan: 128000,
			FPSPerMegapixel:  70,
		},
		PlexDataDir:   "/volume1/PlexMediaServer/AppData/Plex Media Server",
		ImagesDir:     "/volume1/apps/bibliotecario/imagenes",
		ImageWidths:   []int{240, 480},
		WebDir:        "/volume1/apps/bibliotecario/web",
		SyncChunkRows: 4000,
		Health: Health{
			LowResWidth:    1200,
			LowResHeight:   700,
			YearTolerance:  1,
			Languages:      []string{"es", "spa", "esp", "es-es", "es-419", "es-mx", "spanish", "español", "espanol", "castellano"},
			VideoExts:      []string{".mkv", ".mp4", ".avi", ".m4v", ".mov", ".wmv", ".mpg", ".mpeg", ".ts", ".m2ts", ".webm", ".flv", ".divx", ".ogm", ".vob", ".iso"},
			CheckFiles:     true,
			RemovalEnabled: true,
			RemovalLog:     "/volume1/apps/bibliotecario/datos/borrados.jsonl",
		},
		Cine: Cine{
			Enabled:         true,
			Dir:             "/volume1/apps/bibliotecario/cine",
			BaseURL:         "https://datasets.imdbws.com",
			RefreshInterval: Duration(720 * time.Hour),
			MinInterval:     Duration(24 * time.Hour),
			MinRatio:        0.9,
			Nice:            19,
			TMDb: CineTMDb{
				Enabled:   true,
				TokenPath: "",
				BaseURL:   "https://api.themoviedb.org/3",
				ImageURL:  "https://image.tmdb.org/t/p/w185",
				RPS:       20,
				Refresh:   Duration(720 * time.Hour),
			},
		},
		Play: Play{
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

// compressionPatch distingue las claves presentes de las ausentes para que un
// objeto anidado sustituya campo a campo y target_bpp reemplace el mapa entero.
type compressionPatch struct {
	EfficientCodecs  *[]string           `json:"efficient_codecs"`
	TargetBPP        *map[string]float64 `json:"target_bpp"`
	MinSizeBytes     *int64              `json:"min_size_bytes"`
	MinSavingBytes   *int64              `json:"min_saving_bytes"`
	AudioBitsPerChan *int64              `json:"audio_bits_per_channel"`
	FPSPerMegapixel  *float64            `json:"fps_per_megapixel"`
}

type healthPatch struct {
	LowResWidth    *int64    `json:"low_res_width"`
	LowResHeight   *int64    `json:"low_res_height"`
	YearTolerance  *int64    `json:"year_tolerance"`
	Languages      *[]string `json:"languages"`
	VideoExts      *[]string `json:"video_exts"`
	CheckFiles     *bool     `json:"check_files"`
	RemovalEnabled *bool     `json:"removal_enabled"`
	RemovalLog     *string   `json:"removal_log"`
}

type cinePatch struct {
	Enabled         *bool      `json:"enabled"`
	Dir             *string    `json:"dir"`
	BaseURL         *string    `json:"base_url"`
	RefreshInterval *Duration  `json:"refresh_interval"`
	MinInterval     *Duration  `json:"min_interval"`
	MinRatio        *float64   `json:"min_ratio"`
	Nice            *int       `json:"nice"`
	TMDb            *tmdbPatch `json:"tmdb"`
}

type tmdbPatch struct {
	Enabled   *bool     `json:"enabled"`
	TokenPath *string   `json:"token_path"`
	BaseURL   *string   `json:"base_url"`
	ImageURL  *string   `json:"image_url"`
	RPS       *float64  `json:"rps"`
	Refresh   *Duration `json:"refresh"`
}

type playPatch struct {
	Enabled         *bool     `json:"enabled"`
	PlexURL         *string   `json:"plex_url"`
	PlexPreferences *string   `json:"plex_preferences"`
	ClientID        *string   `json:"client_id"`
	RemuxURL        *string   `json:"remux_url"`
	MaxSessions     *int      `json:"max_sessions"`
	SessionTTL      *Duration `json:"session_ttl"`
	WatchedRatio    *float64  `json:"watched_ratio"`
	MaxBitrateKbps  *int      `json:"max_bitrate_kbps"`
	Resolution      *string   `json:"resolution"`
}

type configPatch struct {
	Listen          *string           `json:"listen"`
	TrustedNetworks *[]string         `json:"trusted_networks"`
	PlexDB          *string           `json:"plex_db"`
	PlexCopy        *string           `json:"plex_copy"`
	WorkDir         *string           `json:"work_dir"`
	ExportDir       *string           `json:"export_dir"`
	SQLite          *string           `json:"sqlite"`
	RefreshInterval *Duration         `json:"refresh_interval"`
	DownloadsURL    *string           `json:"downloads_url"`
	CompressionURL  *string           `json:"compression_url"`
	Compression     *compressionPatch `json:"compression"`
	PlexDataDir     *string           `json:"plex_data_dir"`
	ImagesDir       *string           `json:"images_dir"`
	ImageWidths     *[]int            `json:"image_widths"`
	WebDir          *string           `json:"web_dir"`
	SyncChunkRows   *int              `json:"sync_chunk_rows"`
	Health          *healthPatch      `json:"health"`
	Cine            *cinePatch        `json:"cine"`
	Play            *playPatch        `json:"play"`
}

// Load lee path sobre Default() y valida el resultado. Si path no existe,
// devuelve Default() sin error. null en una clave equivale a ausente: se
// conserva el valor por defecto.
func Load(path string) (Config, error) {
	cfg := Default()
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, nil
		}
		return Config{}, fileError(path, err)
	}

	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var patch configPatch
	if err := dec.Decode(&patch); err != nil {
		return Config{}, fileError(path, err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			err = errors.New("datos sobrantes tras el objeto JSON")
		}
		return Config{}, fileError(path, err)
	}

	applyPatch(&cfg, &patch)
	if err := validate(cfg); err != nil {
		return Config{}, fmt.Errorf("config: %s: %w", path, err)
	}
	return cfg, nil
}

func applyPatch(cfg *Config, p *configPatch) {
	if p.Listen != nil {
		cfg.Listen = *p.Listen
	}
	if p.TrustedNetworks != nil {
		cfg.TrustedNetworks = *p.TrustedNetworks
	}
	if p.PlexDB != nil {
		cfg.PlexDB = *p.PlexDB
	}
	if p.PlexCopy != nil {
		cfg.PlexCopy = *p.PlexCopy
	}
	if p.WorkDir != nil {
		cfg.WorkDir = *p.WorkDir
	}
	if p.ExportDir != nil {
		cfg.ExportDir = *p.ExportDir
	}
	if p.SQLite != nil {
		cfg.SQLite = *p.SQLite
	}
	if p.RefreshInterval != nil {
		cfg.RefreshInterval = *p.RefreshInterval
	}
	if p.DownloadsURL != nil {
		cfg.DownloadsURL = *p.DownloadsURL
	}
	if p.CompressionURL != nil {
		cfg.CompressionURL = *p.CompressionURL
	}
	if p.PlexDataDir != nil {
		cfg.PlexDataDir = *p.PlexDataDir
	}
	if p.ImagesDir != nil {
		cfg.ImagesDir = *p.ImagesDir
	}
	if p.ImageWidths != nil {
		cfg.ImageWidths = *p.ImageWidths
	}
	if p.WebDir != nil {
		cfg.WebDir = *p.WebDir
	}
	if p.SyncChunkRows != nil {
		cfg.SyncChunkRows = *p.SyncChunkRows
	}
	if p.Health != nil {
		h := p.Health
		if h.LowResWidth != nil {
			cfg.Health.LowResWidth = *h.LowResWidth
		}
		if h.LowResHeight != nil {
			cfg.Health.LowResHeight = *h.LowResHeight
		}
		if h.YearTolerance != nil {
			cfg.Health.YearTolerance = *h.YearTolerance
		}
		if h.Languages != nil {
			cfg.Health.Languages = *h.Languages
		}
		if h.VideoExts != nil {
			cfg.Health.VideoExts = *h.VideoExts
		}
		if h.CheckFiles != nil {
			cfg.Health.CheckFiles = *h.CheckFiles
		}
		if h.RemovalEnabled != nil {
			cfg.Health.RemovalEnabled = *h.RemovalEnabled
		}
		if h.RemovalLog != nil {
			cfg.Health.RemovalLog = *h.RemovalLog
		}
	}
	if p.Cine != nil {
		c := p.Cine
		if c.Enabled != nil {
			cfg.Cine.Enabled = *c.Enabled
		}
		if c.Dir != nil {
			cfg.Cine.Dir = *c.Dir
		}
		if c.BaseURL != nil {
			cfg.Cine.BaseURL = *c.BaseURL
		}
		if c.RefreshInterval != nil {
			cfg.Cine.RefreshInterval = *c.RefreshInterval
		}
		if c.MinInterval != nil {
			cfg.Cine.MinInterval = *c.MinInterval
		}
		if c.MinRatio != nil {
			cfg.Cine.MinRatio = *c.MinRatio
		}
		if c.Nice != nil {
			cfg.Cine.Nice = *c.Nice
		}
		applyTMDb(&cfg.Cine.TMDb, c.TMDb)
	}
	applyPlay(&cfg.Play, p.Play)
	if p.Compression == nil {
		return
	}
	c := p.Compression
	if c.EfficientCodecs != nil {
		cfg.Compression.EfficientCodecs = *c.EfficientCodecs
	}
	if c.TargetBPP != nil {
		cfg.Compression.TargetBPP = *c.TargetBPP
	}
	if c.MinSizeBytes != nil {
		cfg.Compression.MinSizeBytes = *c.MinSizeBytes
	}
	if c.MinSavingBytes != nil {
		cfg.Compression.MinSavingBytes = *c.MinSavingBytes
	}
	if c.AudioBitsPerChan != nil {
		cfg.Compression.AudioBitsPerChan = *c.AudioBitsPerChan
	}
	if c.FPSPerMegapixel != nil {
		cfg.Compression.FPSPerMegapixel = *c.FPSPerMegapixel
	}
}

func fileError(path string, err error) error {
	return fmt.Errorf("config: %s: %w; corrige el JSON o borra el fichero para usar los valores por defecto", path, err)
}

func validate(cfg Config) error {
	if cfg.Listen == "" {
		return errors.New("listen: valor vacío; indica una dirección de escucha (por ejemplo \"0.0.0.0:8097\")")
	}
	for _, cidr := range cfg.TrustedNetworks {
		if _, _, err := net.ParseCIDR(cidr); err != nil {
			return fmt.Errorf("trusted_networks: CIDR inválido %q: %v", cidr, err)
		}
	}
	if cfg.RefreshInterval < 0 {
		return fmt.Errorf("refresh_interval: valor negativo %s; debe ser 0 o mayor", time.Duration(cfg.RefreshInterval))
	}
	if err := validateURL("downloads_url", cfg.DownloadsURL); err != nil {
		return err
	}
	if err := validateURL("compression_url", cfg.CompressionURL); err != nil {
		return err
	}

	allowed := map[string]bool{"2160p": true, "1080p": true, "720p": true, "sd": true}
	classes := make([]string, 0, len(cfg.Compression.TargetBPP))
	for class := range cfg.Compression.TargetBPP {
		classes = append(classes, class)
	}
	sort.Strings(classes)
	for _, class := range classes {
		if !allowed[class] {
			return fmt.Errorf("compression.target_bpp: clase desconocida %q (admitidas: 2160p, 1080p, 720p, sd)", class)
		}
		if v := cfg.Compression.TargetBPP[class]; v <= 0 {
			return fmt.Errorf("compression.target_bpp[%q]: valor %g debe ser mayor que 0", class, v)
		}
	}
	if cfg.Compression.FPSPerMegapixel <= 0 {
		return fmt.Errorf("compression.fps_per_megapixel: valor %g debe ser mayor que 0", cfg.Compression.FPSPerMegapixel)
	}
	if cfg.Compression.MinSizeBytes < 0 {
		return fmt.Errorf("compression.min_size_bytes: valor %d debe ser 0 o mayor", cfg.Compression.MinSizeBytes)
	}
	if cfg.Compression.MinSavingBytes < 0 {
		return fmt.Errorf("compression.min_saving_bytes: valor %d debe ser 0 o mayor", cfg.Compression.MinSavingBytes)
	}
	if err := validateSync(cfg); err != nil {
		return err
	}
	if err := validateHealth(cfg.Health); err != nil {
		return err
	}
	if err := validateCine(cfg.Cine); err != nil {
		return err
	}
	return validatePlay(cfg.Play)
}

func applyTMDb(dst *CineTMDb, p *tmdbPatch) {
	if p == nil {
		return
	}
	if p.Enabled != nil {
		dst.Enabled = *p.Enabled
	}
	if p.TokenPath != nil {
		dst.TokenPath = *p.TokenPath
	}
	if p.BaseURL != nil {
		dst.BaseURL = *p.BaseURL
	}
	if p.ImageURL != nil {
		dst.ImageURL = *p.ImageURL
	}
	if p.RPS != nil {
		dst.RPS = *p.RPS
	}
	if p.Refresh != nil {
		dst.Refresh = *p.Refresh
	}
}

func applyPlay(dst *Play, p *playPatch) {
	if p == nil {
		return
	}
	if p.Enabled != nil {
		dst.Enabled = *p.Enabled
	}
	if p.PlexURL != nil {
		dst.PlexURL = *p.PlexURL
	}
	if p.PlexPreferences != nil {
		dst.PlexPreferences = *p.PlexPreferences
	}
	if p.ClientID != nil {
		dst.ClientID = *p.ClientID
	}
	if p.RemuxURL != nil {
		dst.RemuxURL = *p.RemuxURL
	}
	if p.MaxSessions != nil {
		dst.MaxSessions = *p.MaxSessions
	}
	if p.SessionTTL != nil {
		dst.SessionTTL = *p.SessionTTL
	}
	if p.WatchedRatio != nil {
		dst.WatchedRatio = *p.WatchedRatio
	}
	if p.MaxBitrateKbps != nil {
		dst.MaxBitrateKbps = *p.MaxBitrateKbps
	}
	if p.Resolution != nil {
		dst.Resolution = *p.Resolution
	}
}

var resolutionPattern = regexp.MustCompile(`^[0-9]+x[0-9]+$`)

func validatePlay(p Play) error {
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
		return errors.New("play.plex_preferences: valor vacío con play.enabled activo; indica la ruta del Preferences.xml de Plex")
	}
	if p.ClientID == "" {
		return errors.New("play.client_id: valor vacío con play.enabled activo; indica un identificador de cliente")
	}
	if p.MaxSessions < 1 {
		return fmt.Errorf("play.max_sessions: valor %d debe ser 1 o mayor", p.MaxSessions)
	}
	if p.SessionTTL <= 0 {
		return fmt.Errorf("play.session_ttl: valor %s debe ser mayor que 0", time.Duration(p.SessionTTL))
	}
	if p.WatchedRatio <= 0 || p.WatchedRatio > 1 {
		return fmt.Errorf("play.watched_ratio debe estar entre 0 y 1: valor %g", p.WatchedRatio)
	}
	if p.MaxBitrateKbps <= 0 {
		return fmt.Errorf("play.max_bitrate_kbps: valor %d debe ser mayor que 0", p.MaxBitrateKbps)
	}
	if !resolutionPattern.MatchString(p.Resolution) {
		return fmt.Errorf("play.resolution: valor %q no válido; debe tener la forma <ancho>x<alto>, p. ej. 1920x1080", p.Resolution)
	}
	return nil
}

func validateCine(c Cine) error {
	if !c.Enabled {
		return nil
	}
	if c.Dir == "" {
		return errors.New("cine.dir: valor vacío con cine.enabled activo; indica una carpeta de datos")
	}
	if c.BaseURL == "" {
		return errors.New("cine.base_url: valor vacío con cine.enabled activo; indica una URL http:// o https://")
	}
	if err := validateURL("cine.base_url", c.BaseURL); err != nil {
		return err
	}
	if c.RefreshInterval <= 0 {
		return fmt.Errorf("cine.refresh_interval: valor %s debe ser mayor que 0", time.Duration(c.RefreshInterval))
	}
	if c.MinInterval <= 0 {
		return fmt.Errorf("cine.min_interval: valor %s debe ser mayor que 0", time.Duration(c.MinInterval))
	}
	if c.MinRatio <= 0 || c.MinRatio > 1 {
		return fmt.Errorf("cine.min_ratio debe estar entre 0 y 1: valor %g", c.MinRatio)
	}
	if c.Nice < 0 || c.Nice > 19 {
		return fmt.Errorf("cine.nice fuera de 0..19: valor %d", c.Nice)
	}
	return validateCineTMDb(c.TMDb)
}

func validateCineTMDb(t CineTMDb) error {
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
		return fmt.Errorf("cine.tmdb.rps debe estar entre 0 y %d: valor %g", maxTMDbRPS, t.RPS)
	}
	if t.Refresh <= 0 {
		return fmt.Errorf("cine.tmdb.refresh: valor %s debe ser mayor que 0", time.Duration(t.Refresh))
	}
	return nil
}

func validateHealth(h Health) error {
	if h.LowResWidth <= 0 {
		return fmt.Errorf("health.low_res_width: valor %d debe ser mayor que 0", h.LowResWidth)
	}
	if h.LowResHeight <= 0 {
		return fmt.Errorf("health.low_res_height: valor %d debe ser mayor que 0", h.LowResHeight)
	}
	if h.YearTolerance < 0 {
		return fmt.Errorf("health.year_tolerance: valor %d no puede ser negativo (0 equivale a 1)", h.YearTolerance)
	}
	if len(h.Languages) == 0 {
		return errors.New("health.languages: lista vacía; indica al menos un idioma (por ejemplo es)")
	}
	if len(h.VideoExts) == 0 {
		return errors.New("health.video_exts: lista vacía; indica al menos una extensión (por ejemplo .mkv)")
	}
	for _, ext := range h.VideoExts {
		if !strings.HasPrefix(ext, ".") || len(ext) < 2 {
			return fmt.Errorf("health.video_exts: extensión %q debe empezar por punto (por ejemplo .mkv)", ext)
		}
	}
	if h.RemovalEnabled && h.RemovalLog == "" {
		return errors.New("health.removal_log: valor vacío con removal_enabled activo; indica una ruta de registro")
	}
	return nil
}

func validateSync(cfg Config) error {
	if len(cfg.ImageWidths) == 0 {
		return errors.New("image_widths: lista vacía; indica al menos un ancho (por ejemplo [240, 480])")
	}
	seen := make(map[int]bool, len(cfg.ImageWidths))
	for _, w := range cfg.ImageWidths {
		if w < minImageWidth || w > maxImageWidth {
			return fmt.Errorf("image_widths: ancho %d fuera de %d..%d", w, minImageWidth, maxImageWidth)
		}
		if seen[w] {
			return fmt.Errorf("image_widths: ancho %d repetido", w)
		}
		seen[w] = true
	}
	if cfg.SyncChunkRows < minSyncChunkRows || cfg.SyncChunkRows > maxSyncChunkRows {
		return fmt.Errorf("sync_chunk_rows: valor %d fuera de %d..%d", cfg.SyncChunkRows, minSyncChunkRows, maxSyncChunkRows)
	}
	return nil
}

func validateURL(key, raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("%s: URL inválida %q; debe ser http:// o https:// con host", key, raw)
	}
	return nil
}
