// Pruebas de la migración de nombres de horae a lauds y de los datos
// de %LOCALAPPDATA% a la carpeta del ejecutable. Usan carpetas temporales y no
// necesitan Windows ni tocan la red.
package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func escribirFicheroPrueba(t *testing.T, ruta, contenido string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(ruta), 0o755); err != nil {
		t.Fatalf("no se pudo crear la carpeta de %s: %v", ruta, err)
	}
	if err := os.WriteFile(ruta, []byte(contenido), 0o600); err != nil {
		t.Fatalf("no se pudo escribir %s: %v", ruta, err)
	}
}

func leerFicheroPrueba(t *testing.T, ruta string) string {
	t.Helper()
	datos, err := os.ReadFile(ruta)
	if err != nil {
		t.Fatalf("no se pudo leer %s: %v", ruta, err)
	}
	return string(datos)
}

func TestMigrarDatosUsuarioMueveLaCarpeta(t *testing.T) {
	raiz := t.TempDir()
	vieja := filepath.Join(raiz, "lauds")
	nueva := filepath.Join(raiz, "datos")
	escribirFicheroPrueba(t, filepath.Join(vieja, "espejo", "marca"), "contenido")
	escribirFicheroPrueba(t, filepath.Join(vieja, "webview2", "perfil"), "webview")

	if err := migrarDatosUsuario(vieja, nueva); err != nil {
		t.Fatalf("migrarDatosUsuario: %v", err)
	}
	if obtenido := leerFicheroPrueba(t, filepath.Join(nueva, "espejo", "marca")); obtenido != "contenido" {
		t.Errorf("fichero movido %q, se esperaba %q", obtenido, "contenido")
	}
	if obtenido := leerFicheroPrueba(t, filepath.Join(nueva, "webview2", "perfil")); obtenido != "webview" {
		t.Errorf("fichero movido %q, se esperaba %q", obtenido, "webview")
	}
	if _, err := os.Stat(vieja); !os.IsNotExist(err) {
		t.Errorf("la carpeta vieja debería desaparecer tras moverla (err=%v)", err)
	}
}

func TestMigrarDatosUsuarioNoTocaNadaSiLaNuevaExiste(t *testing.T) {
	raiz := t.TempDir()
	vieja := filepath.Join(raiz, "lauds")
	nueva := filepath.Join(raiz, "datos")
	escribirFicheroPrueba(t, filepath.Join(vieja, "espejo", "marca"), "vieja")
	escribirFicheroPrueba(t, filepath.Join(nueva, "espejo", "marca"), "nueva")

	anterior := renombrarCarpeta
	renombrarCarpeta = func(string, string) error {
		t.Fatal("no debería intentar renombrar si la carpeta nueva ya existe")
		return nil
	}
	t.Cleanup(func() { renombrarCarpeta = anterior })

	if err := migrarDatosUsuario(vieja, nueva); err != nil {
		t.Fatalf("migrarDatosUsuario: %v", err)
	}
	if obtenido := leerFicheroPrueba(t, filepath.Join(nueva, "espejo", "marca")); obtenido != "nueva" {
		t.Errorf("la carpeta nueva no debería cambiar y quedó %q", obtenido)
	}
	if obtenido := leerFicheroPrueba(t, filepath.Join(vieja, "espejo", "marca")); obtenido != "vieja" {
		t.Errorf("la carpeta vieja no debería tocarse y quedó %q", obtenido)
	}
}

func TestMigrarDatosUsuarioNoCreaNuevaSiFaltaLaVieja(t *testing.T) {
	raiz := t.TempDir()
	vieja := filepath.Join(raiz, "lauds")
	nueva := filepath.Join(raiz, "datos")

	if err := migrarDatosUsuario(vieja, nueva); err != nil {
		t.Fatalf("migrarDatosUsuario: %v", err)
	}
	if _, err := os.Stat(nueva); !os.IsNotExist(err) {
		t.Errorf("sin carpeta vieja no debería crearse la nueva (err=%v)", err)
	}
}

func TestMigrarDatosUsuarioReintentaHastaMover(t *testing.T) {
	raiz := t.TempDir()
	vieja := filepath.Join(raiz, "lauds")
	nueva := filepath.Join(raiz, "datos")
	escribirFicheroPrueba(t, filepath.Join(vieja, "espejo", "marca"), "contenido")

	anteriorRenombrar := renombrarCarpeta
	anteriorEsperar := esperarReintento
	anteriorVolumen := mismoVolumen
	t.Cleanup(func() {
		renombrarCarpeta = anteriorRenombrar
		esperarReintento = anteriorEsperar
		mismoVolumen = anteriorVolumen
	})
	mismoVolumen = func(string, string) bool { return true }
	var esperas []time.Duration
	esperarReintento = func(d time.Duration) { esperas = append(esperas, d) }
	intentos := 0
	renombrarCarpeta = func(origen, destino string) error {
		intentos++
		if intentos <= 2 {
			return errors.New("ocupado por WebView2")
		}
		return os.Rename(origen, destino)
	}

	if err := migrarDatosUsuario(vieja, nueva); err != nil {
		t.Fatalf("debería acabar bien tras dos fallos y falló: %v", err)
	}
	if intentos != 3 {
		t.Errorf("debería intentar renombrar 3 veces y lo hizo %d", intentos)
	}
	if len(esperas) != 2 {
		t.Errorf("debería esperar 2 veces entre intentos y esperó %d", len(esperas))
	}
	for _, d := range esperas {
		if d != esperaReintentoMigracion {
			t.Errorf("la espera entre intentos debería ser %v y fue %v", esperaReintentoMigracion, d)
		}
	}
	if obtenido := leerFicheroPrueba(t, filepath.Join(nueva, "espejo", "marca")); obtenido != "contenido" {
		t.Errorf("fichero movido %q, se esperaba %q", obtenido, "contenido")
	}
	if _, err := os.Stat(vieja); !os.IsNotExist(err) {
		t.Errorf("la carpeta vieja debería desaparecer (err=%v)", err)
	}
}

func TestMigrarDatosUsuarioFallaSiNoPuedeMover(t *testing.T) {
	raiz := t.TempDir()
	vieja := filepath.Join(raiz, "lauds")
	nueva := filepath.Join(raiz, "datos")
	escribirFicheroPrueba(t, filepath.Join(vieja, "espejo", "marca"), "contenido")

	anteriorRenombrar := renombrarCarpeta
	anteriorEsperar := esperarReintento
	anteriorVolumen := mismoVolumen
	t.Cleanup(func() {
		renombrarCarpeta = anteriorRenombrar
		esperarReintento = anteriorEsperar
		mismoVolumen = anteriorVolumen
	})
	mismoVolumen = func(string, string) bool { return true }
	esperarReintento = func(time.Duration) {}
	causa := errors.New("ocupado por WebView2")
	renombrarCarpeta = func(string, string) error { return causa }

	err := migrarDatosUsuario(vieja, nueva)
	if err == nil {
		t.Fatal("si el renombrado falla siempre debería devolver error")
	}
	if !errors.Is(err, causa) {
		t.Errorf("el error debería envolver la causa y fue: %v", err)
	}
	if !strings.Contains(err.Error(), vieja) || !strings.Contains(err.Error(), nueva) {
		t.Errorf("el error debería nombrar las dos carpetas y fue: %v", err)
	}
	if !strings.Contains(err.Error(), "bandeja") {
		t.Errorf("el error debería decir que se cierre lauds desde la bandeja y fue: %v", err)
	}
	if obtenido := leerFicheroPrueba(t, filepath.Join(vieja, "espejo", "marca")); obtenido != "contenido" {
		t.Errorf("la carpeta vieja debería quedar intacta y quedó %q", obtenido)
	}
	if _, err := os.Stat(nueva); !os.IsNotExist(err) {
		t.Errorf("si falla la migración no debería existir la carpeta nueva (err=%v)", err)
	}
}

func TestMigrarDatosUsuarioCopiaEntreVolumenes(t *testing.T) {
	raiz := t.TempDir()
	vieja := filepath.Join(raiz, "lauds")
	nueva := filepath.Join(raiz, "datos")
	escribirFicheroPrueba(t, filepath.Join(vieja, "espejo", "marca"), "contenido")
	escribirFicheroPrueba(t, filepath.Join(vieja, "webview2", "perfil"), "webview")
	escribirFicheroPrueba(t, filepath.Join(nueva+".nuevo", "resto", "viejo"), "sobra")

	anteriorVolumen := mismoVolumen
	t.Cleanup(func() { mismoVolumen = anteriorVolumen })
	mismoVolumen = func(string, string) bool { return false }

	if err := migrarDatosUsuario(vieja, nueva); err != nil {
		t.Fatalf("migrarDatosUsuario: %v", err)
	}
	if obtenido := leerFicheroPrueba(t, filepath.Join(nueva, "espejo", "marca")); obtenido != "contenido" {
		t.Errorf("fichero copiado %q, se esperaba %q", obtenido, "contenido")
	}
	if obtenido := leerFicheroPrueba(t, filepath.Join(nueva, "webview2", "perfil")); obtenido != "webview" {
		t.Errorf("fichero copiado %q, se esperaba %q", obtenido, "webview")
	}
	if _, err := os.Stat(filepath.Join(nueva, "resto")); !os.IsNotExist(err) {
		t.Errorf("no debería quedar un resto de la copia anterior (err=%v)", err)
	}
	if _, err := os.Stat(nueva + ".nuevo"); !os.IsNotExist(err) {
		t.Errorf("la carpeta temporal de copia no debería quedar (err=%v)", err)
	}
	if _, err := os.Stat(vieja); !os.IsNotExist(err) {
		t.Errorf("tras copiar se debería borrar la carpeta vieja (err=%v)", err)
	}
}

func TestMigrarConfigJuntoAlExeCopiaSinPisar(t *testing.T) {
	carpeta := t.TempDir()
	if err := migrarConfigJuntoAlExe(carpeta); err != nil {
		t.Fatalf("sin ini viejo no debería fallar: %v", err)
	}
	if _, err := os.Stat(filepath.Join(carpeta, nombreFicheroConfig)); !os.IsNotExist(err) {
		t.Fatalf("sin ini viejo no debería crearse lauds.ini (err=%v)", err)
	}

	contenido := "nas = https://viejo:9443\n"
	escribirFicheroPrueba(t, filepath.Join(carpeta, nombreFicheroConfigAnterior), contenido)
	if err := migrarConfigJuntoAlExe(carpeta); err != nil {
		t.Fatalf("migrarConfigJuntoAlExe: %v", err)
	}
	if obtenido := leerFicheroPrueba(t, filepath.Join(carpeta, nombreFicheroConfig)); obtenido != contenido {
		t.Errorf("lauds.ini copiado %q, se esperaba %q", obtenido, contenido)
	}
	if _, err := os.Stat(filepath.Join(carpeta, nombreFicheroConfigAnterior)); err != nil {
		t.Errorf("horae.ini no debería borrarse al copiarlo: %v", err)
	}

	escribirFicheroPrueba(t, filepath.Join(carpeta, nombreFicheroConfigAnterior), "otra")
	escribirFicheroPrueba(t, filepath.Join(carpeta, nombreFicheroConfig), "nueva")
	if err := migrarConfigJuntoAlExe(carpeta); err != nil {
		t.Fatalf("migrarConfigJuntoAlExe con lauds.ini existente: %v", err)
	}
	if obtenido := leerFicheroPrueba(t, filepath.Join(carpeta, nombreFicheroConfig)); obtenido != "nueva" {
		t.Errorf("lauds.ini existente no debería pisarse y quedó %q", obtenido)
	}
}

func TestMigrarEstadoJuntoAlExeCopiaSinPisar(t *testing.T) {
	carpeta := t.TempDir()
	contenido := "ancho = 900\r\nalto = 600\r\n"
	escribirFicheroPrueba(t, filepath.Join(carpeta, nombreFicheroEstadoAnterior), contenido)
	if err := migrarEstadoJuntoAlExe(carpeta); err != nil {
		t.Fatalf("migrarEstadoJuntoAlExe: %v", err)
	}
	if obtenido := leerFicheroPrueba(t, filepath.Join(carpeta, nombreFicheroEstado)); obtenido != contenido {
		t.Errorf("lauds-estado.ini copiado %q, se esperaba %q", obtenido, contenido)
	}

	escribirFicheroPrueba(t, filepath.Join(carpeta, nombreFicheroEstado), "nuevo")
	if err := migrarEstadoJuntoAlExe(carpeta); err != nil {
		t.Fatalf("migrarEstadoJuntoAlExe con lauds-estado.ini existente: %v", err)
	}
	if obtenido := leerFicheroPrueba(t, filepath.Join(carpeta, nombreFicheroEstado)); obtenido != "nuevo" {
		t.Errorf("lauds-estado.ini existente no debería pisarse y quedó %q", obtenido)
	}
}

func TestMigrarInstalacionAnteriorTraeDatosConfigYEstado(t *testing.T) {
	apps := t.TempDir()
	vieja := filepath.Join(apps, carpetaAnterior)
	nueva := filepath.Join(apps, "lauds")
	escribirFicheroPrueba(t, filepath.Join(vieja, carpetaDatos, "webview2", "perfil"), "sesión")
	escribirFicheroPrueba(t, filepath.Join(vieja, nombreFicheroConfigAnterior), "puerto = 34000\n")
	escribirFicheroPrueba(t, filepath.Join(vieja, nombreFicheroEstadoAnterior), "ancho = 1100\n")
	if err := os.MkdirAll(nueva, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := migrarInstalacionAnterior(nueva); err != nil {
		t.Fatalf("migrarInstalacionAnterior: %v", err)
	}
	for ruta, esperado := range map[string]string{
		filepath.Join(nueva, carpetaDatos, "webview2", "perfil"): "sesión",
		filepath.Join(nueva, nombreFicheroConfig):                "puerto = 34000\n",
		filepath.Join(nueva, nombreFicheroEstado):                "ancho = 1100\n",
	} {
		datos, err := os.ReadFile(ruta)
		if err != nil || string(datos) != esperado {
			t.Errorf("%s = %q, %v; se esperaba %q", ruta, datos, err, esperado)
		}
	}
}

func TestMigrarInstalacionAnteriorSinHoraeNoHaceNada(t *testing.T) {
	nueva := t.TempDir()
	if err := migrarInstalacionAnterior(nueva); err != nil {
		t.Fatalf("migrarInstalacionAnterior: %v", err)
	}
	entradas, err := os.ReadDir(nueva)
	if err != nil || len(entradas) != 0 {
		t.Errorf("la carpeta debería seguir vacía: %v, %v", entradas, err)
	}
}
