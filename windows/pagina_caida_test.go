// Pruebas de pagina_caida.go. La página es pura: no abre ventana ni pide nada.
package main

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// 4. La URL va escapada en los dos idiomas y la página no nombra ningún
// http:// ni https:// que no sea la URL dada; tampoco carga recursos externos.
func TestPaginaCaidaEscapaLaURLYSoloNombraLaDada(t *testing.T) {
	const url = `http://servidor:32500/<script>alert(1)</script>`

	for _, idioma := range []string{IdiomaEspanol, IdiomaIngles} {
		pagina := PaginaCaida(url, idioma, nil)

		if strings.Contains(pagina, "<script>alert(1)</script>") {
			t.Errorf("[%s] la URL debería ir escapada y aparece el <script> crudo", idioma)
		}
		if !strings.Contains(pagina, "&lt;script&gt;") {
			t.Errorf("[%s] la URL debería ir escapada con html.EscapeString", idioma)
		}
		if n := strings.Count(pagina, "http://"); n != 1 {
			t.Errorf("[%s] debería haber un solo http:// (el de la URL) y hay %d", idioma, n)
		}
		if strings.Contains(pagina, "https://") {
			t.Errorf("[%s] no debería nombrar ningún https://", idioma)
		}
		if strings.Contains(pagina, "xmlns") {
			t.Errorf("[%s] el icono no debería llevar xmlns", idioma)
		}
		if strings.Contains(pagina, "src=") || strings.Contains(pagina, "href=") {
			t.Errorf("[%s] la página no debería cargar recursos externos", idioma)
		}
	}
}

// Los dos botones llaman al puente de la ventana con las acciones de reintentar
// y salir, y el aviso de fallo es el que llama la carcasa.
func TestPaginaCaidaEnganchaLosDosBotones(t *testing.T) {
	pagina := PaginaCaida("http://x", IdiomaEspanol, nil)

	for _, fragmento := range []string{
		"window['" + nombrePuente + "'](accion)",
		"puente('reintentar')",
		"puente('salir')",
		"laudsFalloReintento",
	} {
		if !strings.Contains(pagina, fragmento) {
			t.Errorf("falta %q en la página de caída", fragmento)
		}
	}
}

// Los textos son los literales del contrato en es y en; cualquier otro idioma
// cae en español.
func TestPaginaCaidaUsaLosTextosDelIdioma(t *testing.T) {
	espanol := PaginaCaida("http://x", IdiomaEspanol, nil)
	for _, texto := range []string{
		"No se puede conectar con lauds",
		"El servidor",
		"no responde. Comprueba que está encendido y que tienes red.",
		"Reintentar",
		"Cerrar",
		"Sigue sin responder.",
	} {
		if !strings.Contains(espanol, texto) {
			t.Errorf("falta el texto español %q", texto)
		}
	}

	ingles := PaginaCaida("http://x", IdiomaIngles, nil)
	for _, texto := range []string{
		"Can't connect to lauds",
		"The server",
		"isn't responding. Check that it's on and that you're online.",
		"Try again",
		"Close",
		"Still not responding.",
	} {
		if !strings.Contains(ingles, texto) {
			t.Errorf("falta el texto inglés %q", texto)
		}
	}

	otro := PaginaCaida("http://x", "fr", nil)
	if !strings.Contains(otro, "No se puede conectar con lauds") {
		t.Error("un idioma que no sea «en» debería caer en español")
	}
}

// Con esperas, la página lleva los plazos en segundos, los textos de la cuenta
// atrás y los dos puentes que llama la carcasa en los reintentos automáticos.
func TestPaginaCaidaLlevaLaCuentaAtras(t *testing.T) {
	esperas := []time.Duration{60 * time.Second, 180 * time.Second}
	espanol := PaginaCaida("http://x", IdiomaEspanol, esperas)
	for _, fragmento := range []string{
		"var pendientes = [60,180]",
		"Vuelve a probar solo en",
		"Probando de nuevo…",
		"window.laudsProbando",
		"window.laudsFalloAutomatico",
		`id="rollo-i"`, `id="rollo-d"`, `id="cinta"`, `id="cubo-i"`, `id="cubo-d"`,
	} {
		if !strings.Contains(espanol, fragmento) {
			t.Errorf("falta %q en la página de caída con cuenta atrás", fragmento)
		}
	}
	ingles := PaginaCaida("http://x", IdiomaIngles, esperas)
	for _, texto := range []string{"Trying again by itself in", "Trying again…"} {
		if !strings.Contains(ingles, texto) {
			t.Errorf("falta el texto inglés %q", texto)
		}
	}
	if sin := PaginaCaida("http://x", IdiomaEspanol, nil); !strings.Contains(sin, "var pendientes = []") {
		t.Error("sin esperas la página debería llevar un arreglo vacío y no contar nada")
	}
}

// Los textos que van dentro de cadenas de JavaScript no pueden llevar comillas
// simples: romperían el guion de la página.
func TestPaginaCaidaTextosSinComillasSimples(t *testing.T) {
	for _, idioma := range []string{IdiomaEspanol, IdiomaIngles} {
		tx := textosPaginaCaida(idioma)
		for _, texto := range []string{tx.aviso, tx.cuenta, tx.probando} {
			if strings.Contains(texto, "'") {
				t.Errorf("[%s] %q lleva una comilla simple", idioma, texto)
			}
		}
	}
}

// Los reintentos de arranque son al minuto y a los tres minutos.
func TestEsperasArranque(t *testing.T) {
	if len(esperasArranque) != 2 || esperasArranque[0] != time.Minute || esperasArranque[1] != 3*time.Minute {
		t.Errorf("esperasArranque = %v; se esperaba [1m0s 3m0s]", esperasArranque)
	}
}

// programarReintentos llama una vez por espera y pararReintentos desarma los
// que no han saltado.
func TestProgramarYPararReintentos(t *testing.T) {
	var llamadas atomic.Int32
	hecho := make(chan struct{}, 2)
	programarReintentos([]time.Duration{time.Millisecond, 2 * time.Millisecond}, func() {
		llamadas.Add(1)
		hecho <- struct{}{}
	})
	for i := 0; i < 2; i++ {
		select {
		case <-hecho:
		case <-time.After(2 * time.Second):
			t.Fatal("un reintento no saltó")
		}
	}
	if n := llamadas.Load(); n != 2 {
		t.Errorf("se esperaban 2 reintentos y hubo %d", n)
	}

	var tarde atomic.Bool
	pararReintentos(programarReintentos([]time.Duration{50 * time.Millisecond}, func() { tarde.Store(true) }))
	time.Sleep(100 * time.Millisecond)
	if tarde.Load() {
		t.Error("un reintento parado no debería saltar")
	}
}
