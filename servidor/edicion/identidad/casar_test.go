// Pruebas de RutaNueva: sustitución de prefijos por componentes.
package identidad

import "testing"

// TestRutaNueva cubre el criterio 1.
func TestRutaNueva(t *testing.T) {
	casos := []struct {
		nombre   string
		fichero  string
		mapa     map[string]string
		esperada string
		ok       bool
	}{
		{"bajo la carpeta", "/m/R/A/01.flac", map[string]string{"/m/R/A": "/m/R/B"}, "/m/R/B/01.flac", true},
		{"no es la carpeta (AB)", "/m/R/AB/01.flac", map[string]string{"/m/R/A": "/m/R/B"}, "", false},
		{"gana la más larga", "/m/R/A/01.flac", map[string]string{"/m/R": "/m/S", "/m/R/A": "/m/T"}, "/m/T/01.flac", true},
		{"la ruta exacta", "/m/R/A", map[string]string{"/m/R/A": "/m/R/B"}, "/m/R/B", true},
		{"sin coincidencia", "/otra/01.flac", map[string]string{"/m/R/A": "/m/R/B"}, "", false},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			obtenida, ok := RutaNueva(caso.fichero, caso.mapa)
			if ok != caso.ok || obtenida != caso.esperada {
				t.Errorf("RutaNueva(%q) = (%q, %v), se esperaba (%q, %v)",
					caso.fichero, obtenida, ok, caso.esperada, caso.ok)
			}
		})
	}
}
