// Pruebas de guarda.go. GuardaJS y OrigenDe son puras y no tocan la red.
package main

import (
	"strconv"
	"strings"
	"testing"
)

func TestGuardaJSBorraCadaPuenteYVuelveAlOrigen(t *testing.T) {
	const origen = "http://127.0.0.1:1"
	js := GuardaJS(origen)

	if !strings.Contains(js, `var ok = "http://127.0.0.1:1";`) {
		t.Errorf("GuardaJS debería llevar el origen entrecomillado y fue:\n%s", js)
	}

	vistos := make(map[string]bool)
	for _, nombre := range nombresPuente {
		if vistos[nombre] {
			t.Errorf("el puente «%s» aparece dos veces en nombresPuente", nombre)
		}
		vistos[nombre] = true
		if !strings.Contains(js, "delete window."+nombre+";") {
			t.Errorf("GuardaJS debería borrar el puente «%s» y no lo hace:\n%s", nombre, js)
		}
	}
	if n := strings.Count(js, "\n  delete window."); n != len(nombresPuente) {
		t.Errorf("GuardaJS debería borrar %d puentes y borra %d:\n%s", len(nombresPuente), n, js)
	}

	for _, fragmento := range []string{
		"location.origin === ok",
		"location.href === 'about:blank'",
		"delete window.external.invoke",
		"Object.defineProperty(window.chrome, 'webview'",
		"location.replace(" + strconv.Quote(origen) + ")",
	} {
		if !strings.Contains(js, fragmento) {
			t.Errorf("falta %q en GuardaJS:\n%s", fragmento, js)
		}
	}
}

func TestOrigenDe(t *testing.T) {
	casos := []struct {
		entrada  string
		esperado string
	}{
		{"http://h:1/a?b=c", "http://h:1"},
		{"https://servidor:32500/ruta?x=1#/inicio", "https://servidor:32500"},
		{"http://SERVIDOR:32500", "http://servidor:32500"},
		{"https://H:443", "https://h"},
		{"http://H:80/ruta", "http://h"},
		{"HTTP://Servidor:8080", "http://servidor:8080"},
		{"%%", ""},
		{"", ""},
		{"mailto:x@y", ""},
		{"/solo/ruta", ""},
	}
	for _, caso := range casos {
		if obtenido := OrigenDe(caso.entrada); obtenido != caso.esperado {
			t.Errorf("OrigenDe(%q) debería dar %q y dio %q", caso.entrada, caso.esperado, obtenido)
		}
	}
}
