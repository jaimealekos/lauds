package main

import (
	"strings"
	"testing"
)

func TestCajaCentradaEnElDestino(t *testing.T) {
	caja := cajaCentrada(rectangulo{Izquierda: 1000, Arriba: 200, Derecha: 2960, Abajo: 1440})
	if caja != (rectangulo{Izquierda: 1500, Arriba: 600, Derecha: 2460, Abajo: 1040}) {
		t.Errorf("caja mal centrada: %+v", caja)
	}
	pequeno := rectangulo{Izquierda: -500, Arriba: 10, Derecha: 200, Abajo: 310}
	if caja := cajaCentrada(pequeno); caja != pequeno {
		t.Errorf("la caja no debe pasar de un destino menor que ella: %+v", caja)
	}
}

func TestCargaJSLlevaSusDatosYNingunMarcador(t *testing.T) {
	js := CargaJS("http://127.0.0.1:8123", "abc")
	for _, texto := range []string{
		`"origen":"http://127.0.0.1:8123"`, `"clave":"lauds-carga-abc"`, `"limite":20000`,
		"window." + nombrePuenteCarga, "am-sol", eventoVentanaEntera,
	} {
		if !strings.Contains(js, texto) {
			t.Errorf("falta %q en el JavaScript de la carga", texto)
		}
	}
	if strings.Contains(js, "{{") {
		t.Error("queda un marcador sin sustituir")
	}
	if limiteCarga >= esperaCarga {
		t.Error("la página tiene que rendirse antes que la ventana")
	}
}
