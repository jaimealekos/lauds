// Pruebas de la pantalla completa sin Windows: el JavaScript que se inyecta y
// las decisiones de estado con una ventana nativa falsa.
package main

import (
	"errors"
	"strings"
	"testing"
)

// ventanaFalsa implementa ventanaNativa y apunta cada llamada.
type ventanaFalsa struct {
	estilo     uintptr
	geometria  rectangulo
	maximizada bool
	monitor    rectangulo
	errEstilo  error

	vecesEstilo          int
	vecesGeometria       int
	vecesMaximizada      int
	vecesMonitor         int
	vecesFijarEstilo     int
	vecesPonerRect       int
	vecesRestaurar       int
	ultimoEstiloFijado   uintptr
	ultimoRectPuesto     rectangulo
	estiloRestaurado     uintptr
	geometriaRestaurada  rectangulo
	maximizadaRestaurada bool
}

func (f *ventanaFalsa) obtenerEstilo() (uintptr, error) {
	f.vecesEstilo++
	if f.errEstilo != nil {
		return 0, f.errEstilo
	}
	return f.estilo, nil
}

func (f *ventanaFalsa) fijarEstilo(estilo uintptr) error {
	f.vecesFijarEstilo++
	f.ultimoEstiloFijado = estilo
	return nil
}

func (f *ventanaFalsa) obtenerGeometria() (rectangulo, error) {
	f.vecesGeometria++
	return f.geometria, nil
}

func (f *ventanaFalsa) estaMaximizada() bool {
	f.vecesMaximizada++
	return f.maximizada
}

func (f *ventanaFalsa) rectanguloMonitor() (rectangulo, error) {
	f.vecesMonitor++
	return f.monitor, nil
}

func (f *ventanaFalsa) ponerEnRectangulo(r rectangulo) error {
	f.vecesPonerRect++
	f.ultimoRectPuesto = r
	return nil
}

func (f *ventanaFalsa) restaurarVentana(estilo uintptr, r rectangulo, maximizada bool) error {
	f.vecesRestaurar++
	f.estiloRestaurado = estilo
	f.geometriaRestaurada = r
	f.maximizadaRestaurada = maximizada
	return nil
}

func TestPantallaCompletaJSContieneFullscreenchangeYPuente(t *testing.T) {
	js := PantallaCompletaJS()
	for _, fragmento := range []string{"fullscreenchange", nombrePuentePantallaCompleta, "document.fullscreenElement", "window." + nombrePuentePantallaCompleta + "(false)"} {
		if !strings.Contains(js, fragmento) {
			t.Errorf("PantallaCompletaJS debería contener %q:\n%s", fragmento, js)
		}
	}
	if nombrePuentePantallaCompleta != "bibliotecarioPantallaCompleta" {
		t.Errorf("nombre del puente inesperado: %q", nombrePuentePantallaCompleta)
	}
	encontrado := false
	for _, nombre := range nombresPuente {
		if nombre == nombrePuentePantallaCompleta {
			encontrado = true
		}
	}
	if !encontrado {
		t.Error("la guarda debería incluir el puente de pantalla completa en nombresPuente")
	}
}

func TestEntrarDosVecesGuardaUnaSolaVez(t *testing.T) {
	falsa := &ventanaFalsa{
		estilo:     wsOverlappedWindow | 0x10000000,
		geometria:  rectangulo{Izquierda: 10, Arriba: 20, Derecha: 810, Abajo: 620},
		maximizada: false,
		monitor:    rectangulo{Izquierda: 0, Arriba: 0, Derecha: 1920, Abajo: 1080},
	}
	estado := &estadoPantallaCompleta{ventana: falsa}

	if err := estado.entrar(); err != nil {
		t.Fatalf("entrar falló: %v", err)
	}
	if err := estado.entrar(); err != nil {
		t.Fatalf("segundo entrar falló: %v", err)
	}

	if falsa.vecesEstilo != 1 || falsa.vecesGeometria != 1 || falsa.vecesMaximizada != 1 || falsa.vecesMonitor != 1 {
		t.Errorf("entrar dos veces debería guardar una sola vez: estilo=%d geometría=%d maximizada=%d monitor=%d",
			falsa.vecesEstilo, falsa.vecesGeometria, falsa.vecesMaximizada, falsa.vecesMonitor)
	}
	if falsa.vecesFijarEstilo != 1 || falsa.vecesPonerRect != 1 {
		t.Errorf("entrar dos veces debería tocar la ventana una sola vez: estilo=%d rect=%d",
			falsa.vecesFijarEstilo, falsa.vecesPonerRect)
	}
	if falsa.ultimoEstiloFijado != 0x10000000 {
		t.Errorf("el estilo sin WS_OVERLAPPEDWINDOW debería ser 0x10000000 y fue %#x", falsa.ultimoEstiloFijado)
	}
	if falsa.ultimoRectPuesto != falsa.monitor {
		t.Errorf("la ventana debería ocupar el monitor %+v y se puso en %+v", falsa.monitor, falsa.ultimoRectPuesto)
	}
	if !estado.estaActiva() {
		t.Error("después de entrar el estado debería estar activo")
	}
}

func TestSalirSinEntrarNoHaceNada(t *testing.T) {
	falsa := &ventanaFalsa{estilo: wsOverlappedWindow}
	estado := &estadoPantallaCompleta{ventana: falsa}

	if err := estado.salir(); err != nil {
		t.Fatalf("salir sin entrar falló: %v", err)
	}
	if falsa.vecesEstilo != 0 || falsa.vecesGeometria != 0 || falsa.vecesFijarEstilo != 0 ||
		falsa.vecesPonerRect != 0 || falsa.vecesRestaurar != 0 {
		t.Errorf("salir sin entrar no debería llamar a la ventana: %+v", falsa)
	}
	if estado.estaActiva() {
		t.Error("salir sin entrar no debería dejar el estado activo")
	}
}

func TestSalirRestauraEstiloGeometriaYMaximizado(t *testing.T) {
	for _, maximizada := range []bool{false, true} {
		falsa := &ventanaFalsa{
			estilo:     wsOverlappedWindow | 0x10000000,
			geometria:  rectangulo{Izquierda: 30, Arriba: 40, Derecha: 930, Abajo: 640},
			maximizada: maximizada,
			monitor:    rectangulo{Izquierda: 0, Arriba: 0, Derecha: 1920, Abajo: 1080},
		}
		estado := &estadoPantallaCompleta{ventana: falsa}
		if err := estado.entrar(); err != nil {
			t.Fatalf("entrar falló: %v", err)
		}
		if err := estado.salir(); err != nil {
			t.Fatalf("salir falló: %v", err)
		}
		if estado.estaActiva() {
			t.Error("después de salir el estado no debería estar activo")
		}
		if falsa.vecesRestaurar != 1 {
			t.Errorf("salir debería restaurar una vez y restauró %d", falsa.vecesRestaurar)
		}
		if falsa.estiloRestaurado != falsa.estilo {
			t.Errorf("se debería restaurar el estilo %#x y se restauró %#x", falsa.estilo, falsa.estiloRestaurado)
		}
		if falsa.geometriaRestaurada != falsa.geometria {
			t.Errorf("se debería restaurar la geometría %+v y se restauró %+v", falsa.geometria, falsa.geometriaRestaurada)
		}
		if falsa.maximizadaRestaurada != maximizada {
			t.Errorf("maximizada al restaurar debería ser %v y fue %v", maximizada, falsa.maximizadaRestaurada)
		}
	}
}

func TestEntrarFallaSiNoSePuedeLeerElEstilo(t *testing.T) {
	falsa := &ventanaFalsa{errEstilo: errors.New("sin HWND")}
	estado := &estadoPantallaCompleta{ventana: falsa}
	if err := estado.entrar(); err == nil {
		t.Fatal("entrar debería fallar si no se puede leer el estilo")
	}
	if estado.estaActiva() {
		t.Error("con error al leer el estilo no debería quedar activa")
	}
	if falsa.vecesFijarEstilo != 0 || falsa.vecesPonerRect != 0 {
		t.Error("con error al leer el estilo no debería tocar la ventana")
	}
}
