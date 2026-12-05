// Pruebas de la versión única: Numero es la única fuente, y ni el código del
// servidor ni la app de iOS anuncian otra.
package version

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestAgenteLlevaElNumero(t *testing.T) {
	if Agente != "lauds/"+Numero {
		t.Errorf("Agente = %q, se esperaba lauds/%s", Agente, Numero)
	}
}

// Ningún fichero del servidor escribe un «lauds/<número>» a mano. Las pruebas
// quedan fuera: comprobar el resultado literal es justo lo suyo.
func TestServidorSinVersionesEscritasAMano(t *testing.T) {
	literal := regexp.MustCompile(`lauds/\d`)
	err := filepath.WalkDir("..", func(ruta string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == "dist" {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(ruta, ".go") || strings.HasSuffix(ruta, "_test.go") {
			return nil
		}
		datos, err := os.ReadFile(ruta)
		if err != nil {
			return err
		}
		if literal.Match(datos) {
			t.Errorf("%s escribe la versión a mano; usa version.Agente", ruta)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("recorriendo el servidor: %v", err)
	}
}

