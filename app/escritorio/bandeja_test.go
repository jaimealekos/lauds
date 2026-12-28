// Pruebas de las decisiones puras de bandeja.go. No crean ningún icono ni
// tocan Win32: comprueban cuándo se oculta al cerrar, cómo alterna la
// visibilidad el clic izquierdo, los textos del menú y el escondido tras un
// arranque minimizado.
package main

import "testing"

func TestDebeOcultarAlCerrar(t *testing.T) {
	casos := []struct {
		bandejaPuesta bool
		origen        origenCierre
		esperado      bool
	}{
		{false, cierreVentana, false},
		{false, cierreAplicacion, false},
		{true, cierreVentana, true},
		{true, cierreAplicacion, false},
	}
	for _, caso := range casos {
		if obtenido := debeOcultarAlCerrar(caso.bandejaPuesta, caso.origen); obtenido != caso.esperado {
			t.Errorf("debeOcultarAlCerrar(%v, %v) debería dar %v y dio %v",
				caso.bandejaPuesta, caso.origen, caso.esperado, obtenido)
		}
	}
}

func TestSiguienteVisibleInvierte(t *testing.T) {
	if siguienteVisible(true) {
		t.Error("siguienteVisible(true) debería ocultar (false)")
	}
	if !siguienteVisible(false) {
		t.Error("siguienteVisible(false) debería mostrar (true)")
	}
	if !siguienteVisible(siguienteVisible(true)) {
		t.Error("dos conmutaciones deberían devolver la visibilidad original")
	}
}

func TestEtiquetasMenuBandeja(t *testing.T) {
	abrir, salir := etiquetasMenuBandeja()
	if abrir != "Abrir" || salir != "Salir" {
		t.Errorf("etiquetasMenuBandeja() = (%q, %q), se esperaba (\"Abrir\", \"Salir\")", abrir, salir)
	}
}

func TestDebeEsconderTrasArrancar(t *testing.T) {
	casos := []struct {
		deArranque, bandeja, iconica, esperado bool
	}{
		{true, true, true, true},
		{true, false, true, false},
		{true, true, false, false},
		{false, true, true, false},
	}
	for _, c := range casos {
		if obtenido := debeEsconderTrasArrancar(c.deArranque, c.bandeja, c.iconica); obtenido != c.esperado {
			t.Errorf("debeEsconderTrasArrancar(%v, %v, %v) = %v, se esperaba %v",
				c.deArranque, c.bandeja, c.iconica, obtenido, c.esperado)
		}
	}
}
