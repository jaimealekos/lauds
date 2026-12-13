// Pruebas del parser del atajo global y de la decisión de alternar la ventana.
// No tocan Win32 ni abren nada: analizarAtajo y decisionAtajo son puras.
package main

import "testing"

// analizarAtajo traduce los textos válidos a los modificadores de Win32 y al
// código virtual de la tecla, y rechaza los formatos que no valen.
func TestAnalizarAtajo(t *testing.T) {
	casos := []struct {
		nombre string
		texto  string
		mods   uintptr
		tecla  uintptr
		error  bool
	}{
		{"Ctrl+Alt+L", "Ctrl+Alt+L", modControl | modAlt, 'L', false},
		{"Ctrl+Shift+F9", "Ctrl+Shift+F9", modControl | modShift, 0x70 + 8, false},
		{"Minúsculas y alias", "control+windows+7", modControl | modWin, '7', false},
		{"F1", "Shift+F1", modShift, 0x70, false},
		{"F24", "Alt+F24", modAlt, 0x70 + 23, false},
		{"vacío", "", 0, 0, false},
		{"sin modificador", "L", 0, 0, true},
		{"modificador sin tecla", "Ctrl+", 0, 0, true},
		{"modificador repetido", "Ctrl+Ctrl+L", 0, 0, true},
		{"alias repetido", "Ctrl+Control+L", 0, 0, true},
		{"dos teclas", "Ctrl+L+M", 0, 0, true},
		{"F25", "Ctrl+F25", 0, 0, true},
		{"F0", "Ctrl+F0", 0, 0, true},
		{"modificador desconocido", "Ctrl+Meta+L", 0, 0, true},
		{"tecla desconocida", "Ctrl+Ñ", 0, 0, true},
	}
	for _, caso := range casos {
		mods, tecla, err := analizarAtajo(caso.texto)
		if caso.error {
			if err == nil {
				t.Errorf("%s: analizarAtajo(%q) debía devolver error y no lo hizo", caso.nombre, caso.texto)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: analizarAtajo(%q) devolvió error: %v", caso.nombre, caso.texto, err)
			continue
		}
		if mods != caso.mods || tecla != caso.tecla {
			t.Errorf("%s: analizarAtajo(%q) = (%#x, %#x), se esperaba (%#x, %#x)",
				caso.nombre, caso.texto, mods, tecla, caso.mods, caso.tecla)
		}
	}
}

// decisionAtajo decide sin pantalla si toca mostrar, esconder o minimizar.
func TestDecisionAtajo(t *testing.T) {
	casos := []struct {
		nombre        string
		enPrimerPlano bool
		bandeja       bool
		esperado      accionAtajo
	}{
		{"ventana detrás", false, false, atajoMostrar},
		{"ventana detrás con bandeja", false, true, atajoMostrar},
		{"ventana delante", true, false, atajoMinimizar},
		{"ventana delante con bandeja", true, true, atajoOcultar},
	}
	for _, caso := range casos {
		if obtenido := decisionAtajo(caso.enPrimerPlano, caso.bandeja); obtenido != caso.esperado {
			t.Errorf("%s: decisionAtajo(%v, %v) = %v, se esperaba %v",
				caso.nombre, caso.enPrimerPlano, caso.bandeja, obtenido, caso.esperado)
		}
	}
}
