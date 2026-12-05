package js

import (
	"encoding/json"
	"os"
	"testing"
)

// TestVectoresJS recorre ../testdata/js.json y comprueba cada sección contra la
// salida que dio Node. Si algo falla, el fallo está en js.go, no aquí.
func TestVectoresJS(t *testing.T) {
	datos, err := os.ReadFile("../testdata/js.json")
	if err != nil {
		t.Fatalf("no se pudo leer js.json: %v", err)
	}
	var v struct {
		Espacios []int `json:"espacios"`
		ParseInt []struct {
			Texto string `json:"texto"`
			Valor *int64 `json:"valor"`
		} `json:"parseInt"`
		ToFixed []struct {
			X         float64 `json:"x"`
			Decimales int     `json:"decimales"`
			Salida    string  `json:"salida"`
		} `json:"toFixed"`
		Round []struct {
			X      float64 `json:"x"`
			Salida float64 `json:"salida"`
		} `json:"round"`
		Trim []struct {
			Texto  string `json:"texto"`
			Salida string `json:"salida"`
		} `json:"trim"`
		EncodeURIComponent []struct {
			Texto  string `json:"texto"`
			Salida string `json:"salida"`
		} `json:"encodeURIComponent"`
	}
	if err := json.Unmarshal(datos, &v); err != nil {
		t.Fatalf("no se pudo descodificar js.json: %v", err)
	}
	if len(v.Espacios) == 0 || len(v.ParseInt) == 0 || len(v.ToFixed) == 0 ||
		len(v.Round) == 0 || len(v.Trim) == 0 || len(v.EncodeURIComponent) == 0 {
		t.Fatal("js.json: alguna sección está vacía")
	}

	t.Run("espacios", func(t *testing.T) {
		enLista := make(map[rune]bool, len(v.Espacios))
		for _, c := range v.Espacios {
			enLista[rune(c)] = true
		}
		for r := rune(0); r <= 0x10FFFF; r++ {
			if r >= 0xD800 && r <= 0xDFFF {
				continue
			}
			if EsEspacio(r) != enLista[r] {
				t.Errorf("EsEspacio(%U) = %v, se esperaba %v", r, EsEspacio(r), enLista[r])
			}
		}
	})

	t.Run("parseInt", func(t *testing.T) {
		for _, caso := range v.ParseInt {
			obtenido, valido := Entero(caso.Texto)
			if caso.Valor == nil {
				if valido || obtenido != 0 {
					t.Errorf("Entero(%q) = (%d, %v), se esperaba (0, false)", caso.Texto, obtenido, valido)
				}
				continue
			}
			if !valido || obtenido != *caso.Valor {
				t.Errorf("Entero(%q) = (%d, %v), se esperaba (%d, true)",
					caso.Texto, obtenido, valido, *caso.Valor)
			}
		}
	})

	t.Run("toFixed", func(t *testing.T) {
		for _, caso := range v.ToFixed {
			if obtenido := FijarDecimales(caso.X, caso.Decimales); obtenido != caso.Salida {
				t.Errorf("FijarDecimales(%v, %d) = %q, se esperaba %q",
					caso.X, caso.Decimales, obtenido, caso.Salida)
			}
		}
	})

	t.Run("round", func(t *testing.T) {
		for _, caso := range v.Round {
			if obtenido := Redondear(caso.X); obtenido != caso.Salida {
				t.Errorf("Redondear(%v) = %v, se esperaba %v", caso.X, obtenido, caso.Salida)
			}
		}
	})

	t.Run("trim", func(t *testing.T) {
		for _, caso := range v.Trim {
			if obtenido := Recortar(caso.Texto); obtenido != caso.Salida {
				t.Errorf("Recortar(%q) = %q, se esperaba %q", caso.Texto, obtenido, caso.Salida)
			}
		}
	})

	t.Run("encodeURIComponent", func(t *testing.T) {
		for _, caso := range v.EncodeURIComponent {
			if obtenido := CodificarComponente(caso.Texto); obtenido != caso.Salida {
				t.Errorf("CodificarComponente(%q) = %q, se esperaba %q",
					caso.Texto, obtenido, caso.Salida)
			}
		}
	})
}
