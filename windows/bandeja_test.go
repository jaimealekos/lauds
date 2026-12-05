// Pruebas de bandeja.go. No crean ningún icono ni tocan Win32: comprueban las
// decisiones puras (ocultar o cerrar, alternar visibilidad y los textos del
// menú) y que el puente BandejaSistema llama a la ventana de mentira con el
// valor que le llega. La ventana de mentira vive en ventana_test.go.
package main

import (
	"strings"
	"testing"
)

// La decisión de cerrar u ocultar: solo se ocultan los cierres de ventana (X,
// Alt+F4, WM_CLOSE) y solo con el icono puesto. Sin icono se cierra, para no
// dejar la ventana oculta sin forma de recuperarla. Ctrl+Q es cierre de
// aplicación y nunca oculta.
func TestDebeOcultarAlCerrar(t *testing.T) {
	casos := []struct {
		bandejaPuesta bool
		origen        origenCierre
		esperado      bool
	}{
		{false, cierreVentana, false},    // sin icono, cerrar cierra
		{false, cierreAplicacion, false}, // sin icono y Ctrl+Q: también cierra
		{true, cierreVentana, true},      // con icono, el cierre de ventana oculta
		{true, cierreAplicacion, false},  // Ctrl+Q cierra de verdad
	}
	for _, caso := range casos {
		if obtenido := debeOcultarAlCerrar(caso.bandejaPuesta, caso.origen); obtenido != caso.esperado {
			t.Errorf("debeOcultarAlCerrar(%v, %v) debería dar %v y dio %v",
				caso.bandejaPuesta, caso.origen, caso.esperado, obtenido)
		}
	}
}

// El clic izquierdo del icono invierte la visibilidad: con la ventana a la
// vista la oculta, y con la oculta la muestra.
func TestSiguienteVisibleInvierte(t *testing.T) {
	if siguienteVisible(true) {
		t.Error("siguienteVisible(true) debería ocultar (false)")
	}
	if !siguienteVisible(false) {
		t.Error("siguienteVisible(false) debería mostrar (true)")
	}
	// Dos conmutaciones vuelven al punto de partida.
	if !siguienteVisible(siguienteVisible(true)) {
		t.Error("dos conmutaciones deberían devolver la visibilidad original")
	}
}

// Los textos del menú del icono salen del idioma de la carcasa: castellano
// con «es» y el resto en inglés, como IdiomaDeWindows.
func TestEtiquetasMenuBandejaSegunIdioma(t *testing.T) {
	casos := []struct {
		idioma string
		abrir  string
		salir  string
	}{
		{IdiomaEspanol, "Abrir", "Salir"},
		{IdiomaIngles, "Open", "Exit"},
		{"fr", "Open", "Exit"},
	}
	for _, caso := range casos {
		abrir, salir := etiquetasMenuBandeja(caso.idioma)
		if abrir != caso.abrir || salir != caso.salir {
			t.Errorf("etiquetasMenuBandeja(%q) = (%q, %q), se esperaba (%q, %q)",
				caso.idioma, abrir, salir, caso.abrir, caso.salir)
		}
	}
}

// El puente lee la opción que manda la página y la aplica: activarla pide
// PonerBandeja(true) y desactivarla PonerBandeja(false), una vez cada una.
func TestBandejaSistemaAplicaLaOpcion(t *testing.T) {
	falsa, restaurar := montarVentanaFalsa()
	defer restaurar()

	if err := BandejaSistema(true); err != nil {
		t.Fatalf("BandejaSistema(true) no debería devolver error y llegó: %v", err)
	}
	if len(falsa.bandejas) != 1 || falsa.bandejas[0] != true {
		t.Errorf("se esperaba una llamada a PonerBandeja(true) y hubo %v", falsa.bandejas)
	}

	if err := BandejaSistema(false); err != nil {
		t.Fatalf("BandejaSistema(false) no debería devolver error y llegó: %v", err)
	}
	if len(falsa.bandejas) != 2 || falsa.bandejas[1] != false {
		t.Errorf("se esperaba una llamada a PonerBandeja(false) después y hubo %v", falsa.bandejas)
	}
}

// Sin ventana montada se devuelve error en vez de reventar, como SiempreEncima.
func TestBandejaSistemaSinVentanaDevuelveError(t *testing.T) {
	anterior := ventanaActiva
	ventanaActiva = nil
	defer func() { ventanaActiva = anterior }()

	if err := BandejaSistema(true); err == nil {
		t.Fatal("con ventanaActiva a nil se esperaba error y no hubo ninguno")
	} else if !strings.Contains(err.Error(), "ventana") {
		t.Errorf("el error debería decir que todavía no hay ventana y fue: %v", err)
	}
}

// Tras un arranque minimizado, la bandeja esconde la ventana solo si el icono
// está puesto y la ventana sigue minimizada.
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
