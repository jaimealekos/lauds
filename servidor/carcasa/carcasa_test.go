package carcasa

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// vectorEsAppWindows es un caso de `esAppWindows` del fichero de vectores.
type vectorEsAppWindows struct {
	Consulta string `json:"query"`
	Salida   bool   `json:"salida"`
}

// vectorMarcarHtml es un caso de `marcarHtml`: lleva `error` o `salida`.
type vectorMarcarHtml struct {
	Html   string `json:"html"`
	Salida string `json:"salida"`
	Error  string `json:"error"`
}

// vectoresCarcasa es el contenido de servidor/testdata/carcasa.json.
type vectoresCarcasa struct {
	EsAppWindows []vectorEsAppWindows `json:"esAppWindows"`
	MarcarHtml   []vectorMarcarHtml   `json:"marcarHtml"`
}

// leerVectores carga los vectores generados por herramientas/vectores.js.
func leerVectores(t *testing.T) vectoresCarcasa {
	t.Helper()
	datos, err := os.ReadFile(filepath.Join("..", "testdata", "carcasa.json"))
	if err != nil {
		t.Fatalf("no se pudieron leer los vectores: %v", err)
	}
	var v vectoresCarcasa
	if err := json.Unmarshal(datos, &v); err != nil {
		t.Fatalf("los vectores no son JSON válido: %v", err)
	}
	return v
}

// TestVectoresEsAppWindows comprueba todos los casos de `esAppWindows`.
func TestVectoresEsAppWindows(t *testing.T) {
	for _, caso := range leerVectores(t).EsAppWindows {
		if obtenido := EsAppWindows(caso.Consulta); obtenido != caso.Salida {
			t.Errorf("EsAppWindows(%q) = %v, se esperaba %v", caso.Consulta, obtenido, caso.Salida)
		}
	}
}

// TestVectoresMarcarHtml comprueba todos los casos de `marcarHtml`, incluidos
// los que lanzan.
func TestVectoresMarcarHtml(t *testing.T) {
	for _, caso := range leerVectores(t).MarcarHtml {
		obtenido, err := MarcarHtml(caso.Html)
		if caso.Error != "" {
			if err == nil {
				t.Errorf("MarcarHtml(%q): se esperaba error %q", caso.Html, caso.Error)
				continue
			}
			if err.Error() != caso.Error {
				t.Errorf("MarcarHtml(%q): error = %q, se esperaba %q", caso.Html, err.Error(), caso.Error)
			}
			if obtenido != "" {
				t.Errorf("MarcarHtml(%q): con error se esperaba \"\", no %q", caso.Html, obtenido)
			}
			continue
		}
		if err != nil {
			t.Errorf("MarcarHtml(%q) devolvió error: %v", caso.Html, err)
			continue
		}
		if obtenido != caso.Salida {
			t.Errorf("MarcarHtml(%q) = %q, se esperaba %q", caso.Html, obtenido, caso.Salida)
		}
	}
}

// TestEsAppWindowsCasos cubre el analizador más allá de los vectores: escapes
// inválidos, trozos vacíos y el primer `app` que decide.
func TestEsAppWindowsCasos(t *testing.T) {
	casos := []struct {
		consulta string
		salida   bool
	}{
		{"app=%zz&app=windows", false},
		{"&&app=windows", true},
		{"app=%77%69ndows", true},
		{"app=windows=1", false},
	}
	for _, caso := range casos {
		if obtenido := EsAppWindows(caso.consulta); obtenido != caso.salida {
			t.Errorf("EsAppWindows(%q) = %v, se esperaba %v", caso.consulta, obtenido, caso.salida)
		}
	}
}

// TestMarcarHtmlCasos cubre el espacio U+3000 (que sí es espacio) y U+200B
// (que no lo es) más allá de los vectores.
func TestMarcarHtmlCasos(t *testing.T) {
	obtenido, err := MarcarHtml("<BoDy\u3000x>")
	if err != nil {
		t.Fatalf("MarcarHtml(<BoDy\\u3000x>) devolvió error: %v", err)
	}
	if esperado := "<body data-app=\"windows\"\u3000x>"; obtenido != esperado {
		t.Errorf("MarcarHtml = %q, se esperaba %q", obtenido, esperado)
	}

	obtenido, err = MarcarHtml("<body\u200B>")
	if err == nil {
		t.Errorf("MarcarHtml(<body\\u200B>) = %q, se esperaba error", obtenido)
	} else if err.Error() != MensajeSinBody {
		t.Errorf("error = %q, se esperaba %q", err.Error(), MensajeSinBody)
	}
}
