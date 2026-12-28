// Configuración y valores por defecto del módulo scriptorium (compresión).
package scriptorium

import (
	"fmt"
	"net/url"
	"sort"

	"lauds/modules/scriptorium/compression"
)

// Config es la sección modules.scriptorium de lauds.json.
type Config struct {
	URL        string             `json:"url"`
	StationURL string             `json:"station_url"`
	Params     compression.Params `json:"params"`
}

// DefaultConfig devuelve los valores por defecto de scriptorium.
func DefaultConfig() Config {
	return Config{
		URL: "http://127.0.0.1:8098",
		Params: compression.Params{
			EfficientCodecs:  []string{"hevc", "h265", "av1", "vp9"},
			TargetBPP:        map[string]float64{"2160p": 0.0479, "1080p": 0.0479, "720p": 0.0532, "sd": 0.0484},
			MinSizeBytes:     20971520,
			MinSavingBytes:   0,
			AudioBitsPerChan: 128000,
			FPSPerMegapixel:  70,
		},
	}
}

func (c *Config) validate() error {
	if _, err := parseURL("url", c.URL); err != nil {
		return err
	}
	if c.StationURL != "" {
		if _, err := parseURL("station_url", c.StationURL); err != nil {
			return err
		}
	}
	allowed := map[string]bool{"2160p": true, "1080p": true, "720p": true, "sd": true}
	classes := make([]string, 0, len(c.Params.TargetBPP))
	for class := range c.Params.TargetBPP {
		classes = append(classes, class)
	}
	sort.Strings(classes)
	for _, class := range classes {
		if !allowed[class] {
			return fmt.Errorf("scriptorium: params.target_bpp: clase desconocida %q (admitidas: 2160p, 1080p, 720p, sd)", class)
		}
		if v := c.Params.TargetBPP[class]; v <= 0 {
			return fmt.Errorf("scriptorium: params.target_bpp[%q]: valor %g debe ser mayor que 0", class, v)
		}
	}
	if c.Params.FPSPerMegapixel <= 0 {
		return fmt.Errorf("scriptorium: params.fps_per_megapixel: valor %g debe ser mayor que 0", c.Params.FPSPerMegapixel)
	}
	if c.Params.MinSizeBytes < 0 {
		return fmt.Errorf("scriptorium: params.min_size_bytes: valor %d debe ser 0 o mayor", c.Params.MinSizeBytes)
	}
	if c.Params.MinSavingBytes < 0 {
		return fmt.Errorf("scriptorium: params.min_saving_bytes: valor %d debe ser 0 o mayor", c.Params.MinSavingBytes)
	}
	return nil
}

func parseURL(name, raw string) (*url.URL, error) {
	if raw == "" {
		return nil, fmt.Errorf("scriptorium: %s obligatoria", name)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("scriptorium: %s: URL no válida %q: %v", name, raw, err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return nil, fmt.Errorf("scriptorium: %s: URL no válida %q: debe ser http o https con host", name, raw)
	}
	return u, nil
}
