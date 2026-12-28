// Pruebas de pagina_caida.go. El HTML es una cadena pura: no abre ventana ni
// toca la red.
package main

import (
	"strings"
	"testing"
)

func TestPaginaCaidaMuestraElMotivoEscapado(t *testing.T) {
	motivo := `no se puede escuchar: <puerto> & "ocupado"`
	pagina := PaginaCaida(motivo, false)

	if !strings.Contains(pagina, "no se puede escuchar: &lt;puerto&gt; &amp; &#34;ocupado&#34;") {
		t.Errorf("la página debería incluir el motivo escapado y fue:\n%s", pagina)
	}
	if strings.Contains(pagina, "<puerto>") {
		t.Error("el motivo no debería inyectarse como HTML")
	}
}

func TestPaginaCaidaNombraLaudsYNoHorae(t *testing.T) {
	pagina := PaginaCaida("sin sitio", false)
	if !strings.Contains(strings.ToLower(pagina), "lauds") {
		t.Error("la página debería nombrar a lauds")
	}
	if strings.Contains(strings.ToLower(pagina), "bibliotecario") {
		t.Error("la página no debería referirse a bibliotecario")
	}
	if strings.Contains(strings.ToLower(pagina), "horae") {
		t.Error("la página no debería referirse a horae")
	}
}

func TestPaginaCaidaNoUsaPuentesDeBarra(t *testing.T) {
	pagina := PaginaCaida("sin sitio", false)
	for _, fragmento := range []string{"<html", "No se puede abrir el espejo", "sin sitio"} {
		if !strings.Contains(pagina, fragmento) {
			t.Errorf("la página debería contener %q", fragmento)
		}
	}
	for _, prohibido := range []string{"{{PUENTE}}", "laudsVentana", "bibliotecarioVentana", "<script", "arrastre", "Cerrar"} {
		if strings.Contains(pagina, prohibido) {
			t.Errorf("la página no debería contener %q", prohibido)
		}
	}
}
