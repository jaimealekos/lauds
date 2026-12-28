// Pruebas de barra.go: la barra de título propia, las decisiones del área de
// cliente, el despacho de acciones y el JavaScript inyectado. No abren ninguna
// ventana ni tocan la red.
package main

import (
	"strings"
	"testing"
)

func TestQuitarBarraTituloQuitaSoloWSCaption(t *testing.T) {
	const (
		wsMinimizeBox = 0x00020000
		wsMaximizeBox = 0x00010000
		wsSysMenu     = 0x00080000
		wsVisible     = 0x10000000
	)
	original := uintptr(wsOverlappedWindow | wsVisible)
	obtenido := quitarBarraTitulo(original)

	if obtenido&wsCaption != 0 {
		t.Errorf("quitarBarraTitulo no quitó WS_CAPTION: %#x", obtenido)
	}
	if obtenido != original&^uintptr(wsCaption) {
		t.Errorf("quitarBarraTitulo(%#x) = %#x, se esperaba %#x", original, obtenido, original&^uintptr(wsCaption))
	}
	for _, bit := range []struct {
		nombre string
		valor  uintptr
	}{
		{"WS_THICKFRAME", wsThickFrame},
		{"WS_MINIMIZEBOX", wsMinimizeBox},
		{"WS_MAXIMIZEBOX", wsMaximizeBox},
		{"WS_SYSMENU", wsSysMenu},
		{"WS_VISIBLE", wsVisible},
	} {
		if obtenido&bit.valor == 0 {
			t.Errorf("quitarBarraTitulo no conservó %s: %#x", bit.nombre, obtenido)
		}
	}
}

func TestArribaAreaClienteEnLosCuatroCasos(t *testing.T) {
	const (
		arribaVentana    = int32(3)
		arribaPorDefecto = int32(31)
		marcoNormal      = uintptr(wsThickFrame | 0x00020000 | 0x00010000 | 0x00080000)
	)
	casos := []struct {
		nombre   string
		estilo   uintptr
		esperado int32
	}{
		{"normal sin barra de título", marcoNormal, arribaVentana},
		{"maximizada", marcoNormal | wsMaximize, arribaPorDefecto},
		{"sin marco", uintptr(0x00020000 | 0x00010000 | 0x00080000), arribaPorDefecto},
		{"con barra de título", marcoNormal | wsCaption, arribaPorDefecto},
	}
	for _, caso := range casos {
		if obtenido := arribaAreaCliente(arribaVentana, arribaPorDefecto, caso.estilo); obtenido != caso.esperado {
			t.Errorf("%s: arribaAreaCliente(%d, %d, %#x) = %d, se esperaba %d",
				caso.nombre, arribaVentana, arribaPorDefecto, caso.estilo, obtenido, caso.esperado)
		}
	}
}

// ventanaBarraFalsa implementa ventanaBarra y apunta cada llamada.
type ventanaBarraFalsa struct {
	llamadas   []string
	borde      uintptr
	maximizada bool
}

func (f *ventanaBarraFalsa) Minimizar() {
	f.llamadas = append(f.llamadas, accionMinimizar)
}

func (f *ventanaBarraFalsa) AlternarMaximizada() {
	f.llamadas = append(f.llamadas, accionMaximizar)
}

func (f *ventanaBarraFalsa) Cerrar() {
	f.llamadas = append(f.llamadas, accionCerrar)
}

func (f *ventanaBarraFalsa) MoverConElRaton() {
	f.llamadas = append(f.llamadas, accionMover)
}

func (f *ventanaBarraFalsa) RedimensionarConElRaton(borde uintptr) {
	f.llamadas = append(f.llamadas, "redimensionar")
	f.borde = borde
}

func (f *ventanaBarraFalsa) EstaMaximizada() bool {
	return f.maximizada
}

func TestEjecutarAccionVentanaDespachaCadaAccionValida(t *testing.T) {
	casos := []struct {
		accion      string
		llamada     string
		borde       uintptr
		esperaBorde bool
	}{
		{accionMinimizar, accionMinimizar, 0, false},
		{accionMaximizar, accionMaximizar, 0, false},
		{accionCerrar, accionCerrar, 0, false},
		{accionMover, accionMover, 0, false},
		{accionRedimensionarArriba, "redimensionar", htTop, true},
		{accionRedimensionarArribaIzquierda, "redimensionar", htTopLeft, true},
		{accionRedimensionarArribaDerecha, "redimensionar", htTopRight, true},
	}
	for _, caso := range casos {
		falsa := &ventanaBarraFalsa{maximizada: true}
		maximizada, err := ejecutarAccionVentana(caso.accion, falsa)
		if err != nil {
			t.Errorf("%s no debería fallar: %v", caso.accion, err)
			continue
		}
		if len(falsa.llamadas) != 1 || falsa.llamadas[0] != caso.llamada {
			t.Errorf("%s debería llamar a %s y llamó a %v", caso.accion, caso.llamada, falsa.llamadas)
		}
		if caso.esperaBorde && falsa.borde != caso.borde {
			t.Errorf("%s debería redimensionar en el borde %d y lo hizo en %d", caso.accion, caso.borde, falsa.borde)
		}
		if !maximizada {
			t.Errorf("%s debería devolver que la ventana está maximizada", caso.accion)
		}
	}
}

func TestEjecutarAccionVentanaEstadoNoTocaLaVentana(t *testing.T) {
	for _, maximizada := range []bool{false, true} {
		falsa := &ventanaBarraFalsa{maximizada: maximizada}
		obtenida, err := ejecutarAccionVentana(accionEstado, falsa)
		if err != nil {
			t.Fatalf("estado no debería fallar: %v", err)
		}
		if obtenida != maximizada {
			t.Errorf("estado debería devolver %v y devolvió %v", maximizada, obtenida)
		}
		if len(falsa.llamadas) != 0 {
			t.Errorf("estado no debería llamar a ninguna acción y llamó a %v", falsa.llamadas)
		}
	}
}

func TestEjecutarAccionVentanaDesconocidaListaLasValidas(t *testing.T) {
	falsa := &ventanaBarraFalsa{maximizada: true}
	maximizada, err := ejecutarAccionVentana("inventada", falsa)
	if err == nil {
		t.Fatal("una acción desconocida debería dar error")
	}
	if maximizada {
		t.Error("una acción desconocida no debería devolver la ventana maximizada")
	}
	if len(falsa.llamadas) != 0 {
		t.Errorf("una acción desconocida no debería tocar la ventana y llamó a %v", falsa.llamadas)
	}
	for _, fragmento := range []string{
		"inventada", accionMinimizar, accionMaximizar, accionCerrar, accionMover,
		accionRedimensionarArriba, accionRedimensionarArribaIzquierda,
		accionRedimensionarArribaDerecha, accionEstado,
	} {
		if !strings.Contains(err.Error(), fragmento) {
			t.Errorf("el error debería nombrar %q y fue: %v", fragmento, err)
		}
	}
}

func TestPuenteVentanaEstaEnGuardaYSeBorraFueraDelOrigen(t *testing.T) {
	if nombrePuenteVentana != "laudsVentana" {
		t.Errorf("el puente debería llamarse laudsVentana y se llama %q", nombrePuenteVentana)
	}
	encontrado := false
	for _, nombre := range nombresPuente {
		if nombre == nombrePuenteVentana {
			encontrado = true
		}
	}
	if !encontrado {
		t.Error("nombresPuente debería incluir el puente de la barra de ventana")
	}
	js := GuardaJS("http://127.0.0.1:32519")
	if !strings.Contains(js, "delete window."+nombrePuenteVentana+";") {
		t.Errorf("GuardaJS debería borrar el puente de la barra de ventana:\n%s", js)
	}
}

func TestBarraVentanaJSContienePuenteClaseBotonesYSinMarcadores(t *testing.T) {
	js := BarraVentanaJS()
	for _, fragmento := range []string{
		nombrePuenteVentana,
		"ventana-propia",
		"ventana-botones",
		"createElement('button')",
		"ventana-cerrar",
		"MutationObserver",
		"console.error",
		"document.fullscreenElement",
		accionMinimizar, accionMaximizar, accionCerrar, accionMover,
		accionRedimensionarArriba, accionRedimensionarArribaIzquierda,
		accionRedimensionarArribaDerecha, accionEstado,
	} {
		if !strings.Contains(js, fragmento) {
			t.Errorf("BarraVentanaJS debería contener %q", fragmento)
		}
	}
	if creados := strings.Count(js, "= crearBoton("); creados != 3 {
		t.Errorf("BarraVentanaJS debería crear tres botones y crea %d", creados)
	}
	if strings.Contains(js, "%") {
		t.Error("BarraVentanaJS no debería llevar marcadores % sin sustituir")
	}
	if strings.Contains(js, "`") {
		t.Error("BarraVentanaJS no debería llevar comillas invertidas")
	}
}
