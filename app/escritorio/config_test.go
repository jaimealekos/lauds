// Pruebas de config.go. Cada caso es independiente y no toca la red: la
// configuración solo se analiza a partir de texto o de ficheros locales.
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func compararConfiguracion(t *testing.T, obtenida, esperada Configuracion) {
	t.Helper()
	if obtenida.NAS != esperada.NAS {
		t.Errorf("NAS: se esperaba %q y llegó %q", esperada.NAS, obtenida.NAS)
	}
	if obtenida.Ancho != esperada.Ancho {
		t.Errorf("Ancho: se esperaba %d y llegó %d", esperada.Ancho, obtenida.Ancho)
	}
	if obtenida.Alto != esperada.Alto {
		t.Errorf("Alto: se esperaba %d y llegó %d", esperada.Alto, obtenida.Alto)
	}
	if obtenida.Puerto != esperada.Puerto {
		t.Errorf("Puerto: se esperaba %d y llegó %d", esperada.Puerto, obtenida.Puerto)
	}
}

func TestPorDefectoLauds(t *testing.T) {
	esperada := Configuracion{
		NAS:    "https://lauds.local:9443",
		Ancho:  1440,
		Alto:   900,
		Puerto: 32519,
	}
	compararConfiguracion(t, PorDefecto(), esperada)
}

func TestAnalizarVacioDevuelvePorDefecto(t *testing.T) {
	cfg, err := Analizar("")
	if err != nil {
		t.Fatalf("no se esperaba error y llegó: %v", err)
	}
	compararConfiguracion(t, cfg, PorDefecto())
}

func TestAnalizarCambiaTodasLasClaves(t *testing.T) {
	texto := "nas = https://nas.local:9443\nancho = 1200\nalto = 800\npuerto = 40000\n"
	cfg, err := Analizar(texto)
	if err != nil {
		t.Fatalf("no se esperaba error y llegó: %v", err)
	}
	compararConfiguracion(t, cfg, Configuracion{
		NAS:    "https://nas.local:9443",
		Ancho:  1200,
		Alto:   800,
		Puerto: 40000,
	})
}

func TestAnalizarRecortaBomAlPrincipio(t *testing.T) {
	cfg, err := Analizar("\uFEFFnas = https://nas.local:9443")
	if err != nil {
		t.Fatalf("no se esperaba error y llegó: %v", err)
	}
	if cfg.NAS != "https://nas.local:9443" {
		t.Errorf("NAS: se esperaba la URL y llegó %q", cfg.NAS)
	}
}

func TestAnalizarIgnoraBlancosComentariosYMayusculas(t *testing.T) {
	texto := "\n   # esto es un comentario\n\nANCHO = 1600\n   \n"
	cfg, err := Analizar(texto)
	if err != nil {
		t.Fatalf("no se esperaba error y llegó: %v", err)
	}
	esperada := PorDefecto()
	esperada.Ancho = 1600
	compararConfiguracion(t, cfg, esperada)
}

func TestAnalizarAnchoNoNumerico(t *testing.T) {
	_, err := Analizar("ancho = mucho")
	if err == nil {
		t.Fatal("se esperaba error y no hubo ninguno")
	}
	for _, fragmento := range []string{"ancho", "900"} {
		if !strings.Contains(err.Error(), fragmento) {
			t.Errorf("el error debería contener %q y fue: %v", fragmento, err)
		}
	}
}

func TestAnalizarAnchoPorDebajoDelMinimo(t *testing.T) {
	_, err := Analizar("ancho = 899")
	if err == nil {
		t.Fatal("se esperaba error y no hubo ninguno")
	}
	if !strings.Contains(err.Error(), "900") {
		t.Errorf("el error debería mencionar el mínimo 900, y fue: %v", err)
	}
}

func TestAnalizarAnchoEnElMinimo(t *testing.T) {
	cfg, err := Analizar("ancho = 900")
	if err != nil {
		t.Fatalf("900 debería ser un ancho válido y llegó error: %v", err)
	}
	if cfg.Ancho != 900 {
		t.Errorf("Ancho: se esperaba 900 y llegó %d", cfg.Ancho)
	}
}

func TestAnalizarAltoMinimo(t *testing.T) {
	if _, err := Analizar("alto = 599"); err == nil {
		t.Fatal("599 de alto no debería valer")
	} else if !strings.Contains(err.Error(), "600") {
		t.Errorf("el error debería mencionar el mínimo 600 y fue: %v", err)
	}
	if cfg, err := Analizar("alto = 600"); err != nil || cfg.Alto != 600 {
		t.Fatalf("600 de alto debería valer y llegó cfg=%+v err=%v", cfg, err)
	}
}

func TestAnalizarClaveDesconocida(t *testing.T) {
	_, err := Analizar("color = rojo")
	if err == nil {
		t.Fatal("se esperaba error y no hubo ninguno")
	}
	if !strings.Contains(err.Error(), "color") {
		t.Errorf("el error debería nombrar «color», y fue: %v", err)
	}
	for _, valida := range []string{"nas", "ancho", "alto", "puerto"} {
		if !strings.Contains(err.Error(), valida) {
			t.Errorf("el error debería listar «%s» entre las claves válidas, y fue: %v", valida, err)
		}
	}
}

func TestAnalizarLineaSinIgual(t *testing.T) {
	_, err := Analizar("luego\nancho = 1000")
	if err == nil {
		t.Fatal("se esperaba error y no hubo ninguno")
	}
	if !strings.Contains(err.Error(), "línea 1") {
		t.Errorf("el error debería mencionar «línea 1», y fue: %v", err)
	}
}

func TestLeerRutaInexistente(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "no-existe.ini")
	cfg, err := Leer(ruta)
	if err != nil {
		t.Fatalf("no se esperaba error y llegó: %v", err)
	}
	compararConfiguracion(t, cfg, PorDefecto())
}

func TestLeerRutaNoLegible(t *testing.T) {
	_, err := Leer(t.TempDir())
	if err == nil {
		t.Fatal("se esperaba error al leer un directorio y no hubo ninguno")
	}
}

func TestLeerFicheroExistente(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "lauds.ini")
	contenido := "# configuración de prueba\nnas = https://nas.local:9443\npuerto = 33000\nalto = 700\n"
	if err := os.WriteFile(ruta, []byte(contenido), 0o600); err != nil {
		t.Fatalf("no se pudo preparar el fichero de prueba: %v", err)
	}
	cfg, err := Leer(ruta)
	if err != nil {
		t.Fatalf("no se esperaba error y llegó: %v", err)
	}
	esperada := PorDefecto()
	esperada.NAS = "https://nas.local:9443"
	esperada.Puerto = 33000
	esperada.Alto = 700
	compararConfiguracion(t, cfg, esperada)
}

func TestAnalizarPuertoFueraDeRango(t *testing.T) {
	_, err := Analizar("puerto = 70000")
	if err == nil {
		t.Fatal("se esperaba error con el puerto 70000")
	}
	if !strings.Contains(err.Error(), "línea 1") || !strings.Contains(err.Error(), "puerto") {
		t.Errorf("el error debería nombrar la línea y la clave, y fue: %v", err)
	}
	for _, valor := range []string{"0", "65536", "-1", "abc"} {
		if _, err := Analizar("puerto = " + valor); err == nil {
			t.Errorf("el puerto %q no debería valer", valor)
		}
	}
}

func TestAnalizarPuertoEnLosLimites(t *testing.T) {
	for _, valor := range []string{"1", "65535"} {
		if _, err := Analizar("puerto = " + valor); err != nil {
			t.Errorf("el puerto %q debería valer y llegó: %v", valor, err)
		}
	}
}

func TestAnalizarValorConIgual(t *testing.T) {
	cfg, err := Analizar("nas = https://nas.local:9443/ruta?a=b")
	if err != nil {
		t.Fatalf("no se esperaba error y llegó: %v", err)
	}
	if cfg.NAS != "https://nas.local:9443/ruta?a=b" {
		t.Errorf("NAS: se esperaba el valor entero y llegó %q", cfg.NAS)
	}
}
