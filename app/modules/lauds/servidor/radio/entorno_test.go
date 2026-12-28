package radio

import (
	"os"
	"testing"

	"lauds/modules/lauds/servidor/podcasts/red"
)

// TestMain deja pasar los httptest.Server, que escuchan en 127.0.0.1; el resto
// de la red local sigue cerrado.
func TestMain(m *testing.M) {
	red.PermitirLoopback = true
	os.Exit(m.Run())
}
