package servidor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// entorno hace de os.Getenv con un mapa: lo que no esté da "".
func entorno(vars map[string]string) func(string) string {
	return func(nombre string) string { return vars[nombre] }
}

// TestLeerConfiguracionPorDefecto comprueba el criterio 1: sin variables todo
// sale de los valores por defecto, con las carpetas junto al ejecutable.
func TestLeerConfiguracionPorDefecto(t *testing.T) {
	c, err := LeerConfiguracion(entorno(nil), "/app")
	if err != nil {
		t.Fatalf("LeerConfiguracion: %v", err)
	}
	esperada := Configuracion{
		Puerto:         32500,
		Host:           "127.0.0.1",
		CarpetaDatos:   filepath.Join("/app", "data"),
		CarpetaPublica: filepath.Join("/app", "public"),
		BasePlex:       "",
		Sqlite:         "",
		LetrasFuera:    true,
		LaudstatsZona:  "",
		LaudstatsSync:  true,
	}
	if c != esperada {
		t.Fatalf("configuración por defecto:\n  got  %+v\n  want %+v", c, esperada)
	}
}

// TestLeerConfiguracionTodoPuesto comprueba el criterio 2: cada variable puesta
// se guarda tal cual, sin unir carpetas al ejecutable.
func TestLeerConfiguracionTodoPuesto(t *testing.T) {
	c, err := LeerConfiguracion(entorno(map[string]string{
		"GB_PORT":                   "1",
		"GB_HOST":                   "::1",
		"GB_DATA_DIR":               "/d",
		"GB_PUBLIC_DIR":             "/p",
		"GB_PLEX_DB":                "/b.db",
		"GB_SQLITE":                 "/usr/bin/sqlite3",
		"GB_LETRAS_FUERA":           "0",
		"GB_LAUDSTATS_TZ":           "Europe/Madrid",
		"GB_LAUDSTATS_SYNC":         "0",
		"GB_SOULSEEK_PRUEBA_PUERTO": "https://ejemplo.test/check",
		"GB_COOKIE_SEGURA":          "1",
	}), "/app")
	if err != nil {
		t.Fatalf("LeerConfiguracion: %v", err)
	}
	esperada := Configuracion{
		Puerto:          1,
		Host:            "::1",
		CarpetaDatos:    "/d",
		CarpetaPublica:  "/p",
		BasePlex:        "/b.db",
		Sqlite:          "/usr/bin/sqlite3",
		LetrasFuera:     false,
		LaudstatsZona:   "Europe/Madrid",
		LaudstatsSync:   false,
		URLPruebaPuerto: "https://ejemplo.test/check",
		CookieSegura:    true,
	}
	if c != esperada {
		t.Fatalf("configuración puesta:\n  got  %+v\n  want %+v", c, esperada)
	}
}

// TestLetrasFuera comprueba el criterio 3: solo "0" exacto apaga LRCLIB.
func TestLetrasFuera(t *testing.T) {
	apagados := []string{"0"}
	encendidos := []string{"", "1", "00", " 0", "0 ", "false", "null"}
	for _, v := range apagados {
		c, err := LeerConfiguracion(entorno(map[string]string{"GB_LETRAS_FUERA": v}), "/app")
		if err != nil {
			t.Fatalf("GB_LETRAS_FUERA=%q: %v", v, err)
		}
		if c.LetrasFuera {
			t.Errorf("GB_LETRAS_FUERA=%q dejó LRCLIB encendido", v)
		}
	}
	for _, v := range encendidos {
		c, err := LeerConfiguracion(entorno(map[string]string{"GB_LETRAS_FUERA": v}), "/app")
		if err != nil {
			t.Fatalf("GB_LETRAS_FUERA=%q: %v", v, err)
		}
		if !c.LetrasFuera {
			t.Errorf("GB_LETRAS_FUERA=%q apagó LRCLIB", v)
		}
	}
}

// TestLeerPuertoValidos comprueba el criterio 4 por el lado que da número, con
// GB_PORT, que usa leerPuerto.
func TestLeerPuertoValidos(t *testing.T) {
	casos := map[string]int{
		"8080":     8080,
		" 8080abc": 8080,
		"+8080":    8080,
		"1e3":      1,
		"\t42":     42,
		"65535":    65535,
		"1":        1,
	}
	for valor, puerto := range casos {
		c, err := LeerConfiguracion(entorno(map[string]string{"GB_PORT": valor}), "/app")
		if err != nil {
			t.Fatalf("GB_PORT=%q: %v", valor, err)
		}
		if c.Puerto != puerto {
			t.Errorf("GB_PORT=%q dio %d, quería %d", valor, c.Puerto, puerto)
		}
	}
}

// TestLeerPuertoInvalidos comprueba el criterio 4 por el lado que falla: los
// puertos fuera de rango y los mensajes exactos.
func TestLeerPuertoInvalidos(t *testing.T) {
	for _, valor := range []string{"abc", " ", "0", "0x50", "-1", "65536", "99999999999999999999"} {
		if _, err := LeerConfiguracion(entorno(map[string]string{"GB_PORT": valor}), "/app"); err == nil {
			t.Errorf("GB_PORT=%q no falló", valor)
		}
	}
	c, err := LeerConfiguracion(entorno(map[string]string{"GB_PORT": "abc"}), "/app")
	if err == nil {
		t.Fatal("GB_PORT=abc no falló")
	}
	if err.Error() != `GB_PORT no es un puerto válido (entero de 1 a 65535): "abc"` {
		t.Fatalf("mensaje de GB_PORT: %q", err.Error())
	}
	if c != (Configuracion{}) {
		t.Fatalf("con error la configuración no es la cero: %+v", c)
	}
}

// TestLeerConfiguracionSinRecortar comprueba el criterio 5: un valor puesto se
// guarda tal cual, aunque sea un espacio o una ruta relativa.
func TestLeerConfiguracionSinRecortar(t *testing.T) {
	c, err := LeerConfiguracion(entorno(map[string]string{
		"GB_HOST":       " ",
		"GB_DATA_DIR":   "datos",
		"GB_PUBLIC_DIR": " ",
		"GB_SQLITE":     " ",
	}), "/app")
	if err != nil {
		t.Fatalf("LeerConfiguracion: %v", err)
	}
	if c.Host != " " {
		t.Errorf("Host=%q, quería un espacio", c.Host)
	}
	if c.CarpetaDatos != "datos" {
		t.Errorf("CarpetaDatos=%q, quería datos relativo", c.CarpetaDatos)
	}
	if c.CarpetaPublica != " " {
		t.Errorf("CarpetaPublica=%q, quería un espacio", c.CarpetaPublica)
	}
	if c.Sqlite != " " {
		t.Errorf("Sqlite=%q, quería un espacio", c.Sqlite)
	}
}

// TestLeerConfiguracionNoTocaDisco comprueba el criterio 6: la carpeta del
// ejecutable se queda como estaba.
func TestLeerConfiguracionNoTocaDisco(t *testing.T) {
	dir := t.TempDir()
	if _, err := LeerConfiguracion(entorno(nil), dir); err != nil {
		t.Fatalf("LeerConfiguracion: %v", err)
	}
	entradas, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entradas) != 0 {
		t.Fatalf("la carpeta del ejecutable tiene %d entradas, quería 0", len(entradas))
	}
}

// TestAvisoBasePlex comprueba que sin GB_PLEX_DB se avisa, nombrando la variable,
// y que con ella no.
func TestAvisoBasePlex(t *testing.T) {
	if aviso := avisoBasePlex(Configuracion{}); !strings.Contains(aviso, "GB_PLEX_DB") {
		t.Errorf("sin GB_PLEX_DB: aviso = %q", aviso)
	}
	if aviso := avisoBasePlex(Configuracion{BasePlex: "/b.db"}); aviso != "" {
		t.Errorf("con GB_PLEX_DB: aviso = %q", aviso)
	}
}

// TestCookieSegura comprueba el criterio 13: solo "1" exacto enciende Secure.
func TestCookieSegura(t *testing.T) {
	c, err := LeerConfiguracion(entorno(map[string]string{"GB_COOKIE_SEGURA": "1"}), "/app")
	if err != nil {
		t.Fatalf("LeerConfiguracion: %v", err)
	}
	if !c.CookieSegura {
		t.Error(`GB_COOKIE_SEGURA="1" no encendió Secure`)
	}
	for _, v := range []string{"", "0", "true", " 1", "1 "} {
		c, err := LeerConfiguracion(entorno(map[string]string{"GB_COOKIE_SEGURA": v}), "/app")
		if err != nil {
			t.Fatalf("GB_COOKIE_SEGURA=%q: %v", v, err)
		}
		if c.CookieSegura {
			t.Errorf("GB_COOKIE_SEGURA=%q encendió Secure", v)
		}
	}
}
