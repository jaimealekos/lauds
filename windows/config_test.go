// Pruebas de config.go. Cada caso es independiente y no toca la red: la
// configuración solo se analiza a partir de texto o de ficheros locales.
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// compararConfiguracion comprueba los campos de golpe y, cuando falla, dice
// cuál y qué se esperaba.
func compararConfiguracion(t *testing.T, obtenida, esperada Configuracion) {
	t.Helper()
	if obtenida.URL != esperada.URL {
		t.Errorf("URL: se esperaba %q y llegó %q", esperada.URL, obtenida.URL)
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
	if obtenida.BasePlex != esperada.BasePlex {
		t.Errorf("BasePlex: se esperaba %q y llegó %q", esperada.BasePlex, obtenida.BasePlex)
	}
	if obtenida.Sqlite != esperada.Sqlite {
		t.Errorf("Sqlite: se esperaba %q y llegó %q", esperada.Sqlite, obtenida.Sqlite)
	}
}

// Texto vacío: todo por defecto y sin error.
func TestAnalizarVacioDevuelvePorDefecto(t *testing.T) {
	cfg, err := Analizar("")
	if err != nil {
		t.Fatalf("no se esperaba error y llegó: %v", err)
	}
	compararConfiguracion(t, cfg, PorDefecto())
}

// Solo la URL cambia; el resto se queda por defecto.
func TestAnalizarSoloUrl(t *testing.T) {
	cfg, err := Analizar("url = http://127.0.0.1:32500")
	if err != nil {
		t.Fatalf("no se esperaba error y llegó: %v", err)
	}
	esperada := PorDefecto()
	esperada.URL = "http://127.0.0.1:32500"
	compararConfiguracion(t, cfg, esperada)
}

// Un fichero guardado con BOM UTF-8 (lo normal en el Bloc de notas) no debe
// convertir la primera clave en desconocida.
func TestAnalizarRecortaBomAlPrincipio(t *testing.T) {
	cfg, err := Analizar("\uFEFFurl = http://127.0.0.1:32500")
	if err != nil {
		t.Fatalf("no se esperaba error y llegó: %v", err)
	}
	esperada := PorDefecto()
	esperada.URL = "http://127.0.0.1:32500"
	compararConfiguracion(t, cfg, esperada)
}

// El BOM solo se recorta al principio del texto: en mitad de una línea se
// conserva, para no mutilar el valor de nadie.
func TestAnalizarNoRecortaBomEnMedioDeLinea(t *testing.T) {
	cfg, err := Analizar("url = http://a\uFEFFb")
	if err != nil {
		t.Fatalf("no se esperaba error y llegó: %v", err)
	}
	if cfg.URL != "http://a\uFEFFb" {
		t.Errorf("la URL debería conservar el BOM interior y llegó %q", cfg.URL)
	}
}

// Blancos, comentarios, espacios de sobra y clave en mayúsculas.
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

// Ancho no numérico: el error nombra la clave.
func TestAnalizarAnchoNoNumerico(t *testing.T) {
	_, err := Analizar("ancho = mucho")
	if err == nil {
		t.Fatal("se esperaba error y no hubo ninguno")
	}
	if !strings.Contains(err.Error(), "ancho") {
		t.Errorf("el error debería nombrar «ancho», y fue: %v", err)
	}
	if !strings.Contains(err.Error(), "200") {
		t.Errorf("el error debería mencionar el mínimo 200, y fue: %v", err)
	}
}

// Ancho por debajo del mínimo: error que menciona el mínimo.
func TestAnalizarAnchoPorDebajoDelMinimo(t *testing.T) {
	_, err := Analizar("ancho = 100")
	if err == nil {
		t.Fatal("se esperaba error y no hubo ninguno")
	}
	if !strings.Contains(err.Error(), "200") {
		t.Errorf("el error debería mencionar el mínimo 200, y fue: %v", err)
	}
}

// El mínimo exacto (200) sí es válido.
func TestAnalizarAnchoEnElMinimo(t *testing.T) {
	cfg, err := Analizar("ancho = 200")
	if err != nil {
		t.Fatalf("200 debería ser un ancho válido y llegó error: %v", err)
	}
	if cfg.Ancho != 200 {
		t.Errorf("Ancho: se esperaba 200 y llegó %d", cfg.Ancho)
	}
}

// Clave desconocida: el error nombra la clave recibida.
func TestAnalizarClaveDesconocida(t *testing.T) {
	_, err := Analizar("color = rojo")
	if err == nil {
		t.Fatal("se esperaba error y no hubo ninguno")
	}
	if !strings.Contains(err.Error(), "color") {
		t.Errorf("el error debería nombrar «color», y fue: %v", err)
	}
	for _, valida := range []string{"url", "ancho", "alto", "puerto", "baseplex", "sqlite"} {
		if !strings.Contains(err.Error(), valida) {
			t.Errorf("el error debería listar «%s» entre las claves válidas, y fue: %v", valida, err)
		}
	}
}

// Un lauds.ini viejo con «arranque = …» se acepta y se ignora, sea cual sea el
// valor, para que no impida abrir.
func TestAnalizarArranqueViejoSeIgnora(t *testing.T) {
	for _, texto := range []string{"arranque = si", "arranque = no", "arranque = quizas"} {
		cfg, err := Analizar(texto)
		if err != nil {
			t.Fatalf("Analizar(%q) no debería fallar y llegó: %v", texto, err)
		}
		compararConfiguracion(t, cfg, PorDefecto())
	}
}

// Línea sin «=»: el error lleva el número de línea.
func TestAnalizarLineaSinIgual(t *testing.T) {
	_, err := Analizar("url")
	if err == nil {
		t.Fatal("se esperaba error y no hubo ninguno")
	}
	if !strings.Contains(err.Error(), "línea 1") {
		t.Errorf("el error debería mencionar «línea 1», y fue: %v", err)
	}
}

// Ruta inexistente: por defecto y sin error.
func TestLeerRutaInexistente(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "no-existe.ini")
	cfg, err := Leer(ruta)
	if err != nil {
		t.Fatalf("no se esperaba error y llegó: %v", err)
	}
	compararConfiguracion(t, cfg, PorDefecto())
}

// Ruta válida pero no legible (un directorio): error real, no por defecto.
func TestLeerRutaNoLegible(t *testing.T) {
	_, err := Leer(t.TempDir())
	if err == nil {
		t.Fatal("se esperaba error al leer un directorio y no hubo ninguno")
	}
}

// Fichero real escrito por la propia prueba.
func TestLeerFicheroExistente(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "lauds.ini")
	contenido := "# configuración de prueba\nurl = http://192.168.1.10:8080\nalto = 900\narranque = si\n"
	if err := os.WriteFile(ruta, []byte(contenido), 0o600); err != nil {
		t.Fatalf("no se pudo preparar el fichero de prueba: %v", err)
	}
	cfg, err := Leer(ruta)
	if err != nil {
		t.Fatalf("no se esperaba error y llegó: %v", err)
	}
	esperada := PorDefecto()
	esperada.URL = "http://192.168.1.10:8080"
	esperada.Alto = 900
	compararConfiguracion(t, cfg, esperada)
}

// La URL no tiene valor por defecto: nadie abre por accidente el servidor de otro.
func TestPorDefectoNoTraeUrl(t *testing.T) {
	if url := PorDefecto().URL; url != "" {
		t.Errorf("PorDefecto no debería traer URL y trae %q", url)
	}
}

// Criterio 9: puerto, baseplex y sqlite se leen; el puerto por defecto es el
// del servidor local.
func TestAnalizarLeePuertoBasePlexYSqlite(t *testing.T) {
	cfg, err := Analizar("puerto = 40000\nbaseplex = C:\\Plex\\db\nsqlite = C:\\sqlite3.exe")
	if err != nil {
		t.Fatalf("no se esperaba error y llegó: %v", err)
	}
	if cfg.Puerto != 40000 {
		t.Errorf("Puerto: se esperaba 40000 y llegó %d", cfg.Puerto)
	}
	if cfg.BasePlex != `C:\Plex\db` {
		t.Errorf("BasePlex: se esperaba %q y llegó %q", `C:\Plex\db`, cfg.BasePlex)
	}
	if cfg.Sqlite != `C:\sqlite3.exe` {
		t.Errorf("Sqlite: se esperaba %q y llegó %q", `C:\sqlite3.exe`, cfg.Sqlite)
	}
}

// Criterio 9: un puerto fuera de 1-65535 da el error con la línea.
func TestAnalizarPuertoFueraDeRango(t *testing.T) {
	const esperado = "línea 1: «puerto» debe ser un entero de 1 a 65535 y llegó «70000»"
	_, err := Analizar("puerto = 70000")
	if err == nil {
		t.Fatal("se esperaba error con el puerto 70000")
	}
	if err.Error() != esperado {
		t.Errorf("el error debería ser %q y fue %q", esperado, err.Error())
	}
	for _, valor := range []string{"0", "65536", "-1", "abc"} {
		if _, err := Analizar("puerto = " + valor); err == nil {
			t.Errorf("el puerto %q no debería valer", valor)
		}
	}
}

// Criterio 9: los dos extremos del rango sí valen.
func TestAnalizarPuertoEnLosLimites(t *testing.T) {
	for _, valor := range []string{"1", "65535"} {
		if _, err := Analizar("puerto = " + valor); err != nil {
			t.Errorf("el puerto %q debería valer y llegó: %v", valor, err)
		}
	}
}

// Con «url» la instalación es remota y el puerto local se ignora: un valor
// inválido no puede impedir abrir la ventana, esté antes o después de la URL.
func TestAnalizarPuertoInvalidoConUrlNoImpideAbrir(t *testing.T) {
	for _, texto := range []string{
		"url = http://192.168.1.10:32500\npuerto = 70000",
		"puerto = 70000\nurl = http://192.168.1.10:32500",
	} {
		cfg, err := Analizar(texto)
		if err != nil {
			t.Errorf("Analizar(%q) no debería validar el puerto y llegó: %v", texto, err)
			continue
		}
		if cfg.URL != "http://192.168.1.10:32500" {
			t.Errorf("URL: se esperaba la remota y llegó %q", cfg.URL)
		}
		if cfg.Puerto != puertoLocalPorDefecto {
			t.Errorf("el puerto debería quedarse por defecto (%d) y llegó %d", puertoLocalPorDefecto, cfg.Puerto)
		}
	}
}

// Criterio 10: sin lauds.ini, la carcasa arranca en local con el puerto por
// defecto y sin URL remota.
func TestSinIniArrancaEnLocal(t *testing.T) {
	cfg, err := Leer(filepath.Join(t.TempDir(), "lauds.ini"))
	if err != nil {
		t.Fatalf("un lauds.ini que no existe no debería ser un error y llegó: %v", err)
	}
	if cfg.URL != "" {
		t.Errorf("sin lauds.ini la URL debería estar vacía y llegó %q", cfg.URL)
	}
	if cfg.Puerto != puertoLocalPorDefecto {
		t.Errorf("sin lauds.ini el puerto debería ser %d y llegó %d", puertoLocalPorDefecto, cfg.Puerto)
	}
}
