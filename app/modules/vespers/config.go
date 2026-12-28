// Configuración y valores por defecto del módulo vespers (descargas).
package vespers

import (
	"fmt"
	"net/url"
)

// Config es la sección modules.vespers de lauds.json.
type Config struct {
	URL string `json:"url"`
}

// DefaultConfig devuelve los valores por defecto de vespers.
func DefaultConfig() Config {
	return Config{URL: "http://127.0.0.1:8096"}
}

func parseURL(raw string) (*url.URL, error) {
	if raw == "" {
		return nil, fmt.Errorf("vespers: url obligatoria")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("vespers: url: URL no válida %q: %v", raw, err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("vespers: url: URL no válida %q: debe ser http o https con host", raw)
	}
	return u, nil
}
