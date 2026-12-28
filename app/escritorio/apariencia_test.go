package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestEsDeDia(t *testing.T) {
	casos := []struct {
		apariencia string
		sistema    bool
		quiero     bool
	}{
		{aparienciaDia, false, true},
		{aparienciaNoche, true, false},
		{aparienciaSistema, true, true},
		{aparienciaSistema, false, false},
		{"", true, true},
	}
	for _, c := range casos {
		if hay := esDeDia(c.apariencia, c.sistema); hay != c.quiero {
			t.Errorf("esDeDia(%q, %v) = %v y debía ser %v", c.apariencia, c.sistema, hay, c.quiero)
		}
	}
}

func TestAparienciaJSNoDejaMarcadores(t *testing.T) {
	js := AparienciaJS("http://127.0.0.1:8123")
	if strings.Contains(js, "{{") || !strings.Contains(js, `"http://127.0.0.1:8123"`) || !strings.Contains(js, nombrePuenteApariencia) {
		t.Errorf("el JavaScript de la apariencia no lleva sus datos: %s", js)
	}
}

func TestEstadoGuardaLaApariencia(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "lauds-estado.ini")
	if err := EscribirEstado(ruta, EstadoVentana{Ancho: 900, Alto: 600, Apariencia: aparienciaDia}); err != nil {
		t.Fatal(err)
	}
	leido, _, err := LeerEstado(ruta)
	if err != nil {
		t.Fatal(err)
	}
	if leido.Apariencia != aparienciaDia {
		t.Errorf("la apariencia guardada era %q y se leyó %q", aparienciaDia, leido.Apariencia)
	}
	if _, err := AnalizarEstado("apariencia = malva"); err == nil {
		t.Error("una apariencia desconocida debería dar error")
	}
}

func TestPaginaCaidaSigueElModo(t *testing.T) {
	for _, dia := range []bool{true, false} {
		quiero := `data-mode="night"`
		if dia {
			quiero = `data-mode="day"`
		}
		if !strings.Contains(PaginaCaida("x", dia), "<html lang=\"es\" "+quiero) {
			t.Errorf("con dia=%v la página debería llevar %s", dia, quiero)
		}
	}
}
