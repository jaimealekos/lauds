package tmdb

import (
	"os"
	"testing"
	"time"
)

// TestMain baja la espera de reintento para que las pruebas de 5xx y de red
// no esperen segundos reales. El límite de ritmo sigue con reloj real.
func TestMain(m *testing.M) {
	retryBackoff = time.Millisecond
	os.Exit(m.Run())
}
