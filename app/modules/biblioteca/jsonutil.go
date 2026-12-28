package biblioteca

import (
	"encoding/json"
	"fmt"
	"time"
)

func marshalJSONString(s string) ([]byte, error) { return json.Marshal(s) }

func unmarshalJSONDuration(b []byte, dst *time.Duration) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("duración debe ser texto (por ejemplo \"6h\"): %w", err)
	}
	parsed, err := time.ParseDuration(s)
	if err != nil {
		return fmt.Errorf("duración inválida %q: %w", s, err)
	}
	*dst = parsed
	return nil
}
