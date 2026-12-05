// Pruebas de local.go. Trabajan en carpetas temporales y con fstest.MapFS: no
// tocan la red ni los datos reales del usuario.
package main

import (
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// mapaDePrueba es una web mínima con un fichero en la raíz y otro en una
// subcarpeta, para comprobar que se recrea el árbol.
func mapaDePrueba() fstest.MapFS {
	return fstest.MapFS{
		"index.html": &fstest.MapFile{Data: []byte("<html>lauds</html>")},
		"js/app.js":  &fstest.MapFile{Data: []byte("console.log(1)")},
	}
}

// Criterio 1: extraer crea los ficheros y la marca .completa.
func TestExtraerPublicaCreaFicherosYMarca(t *testing.T) {
	base := t.TempDir()
	destino, err := extraerPublica(mapaDePrueba(), base)
	if err != nil {
		t.Fatalf("extraerPublica: %v", err)
	}
	if filepath.Dir(destino) != base {
		t.Errorf("la carpeta debería estar dentro de %q y está en %q", base, destino)
	}
	if !strings.HasPrefix(filepath.Base(destino), prefijoPublica) {
		t.Errorf("la carpeta debería empezar por %q y se llama %q", prefijoPublica, filepath.Base(destino))
	}
	datos, err := os.ReadFile(filepath.Join(destino, "index.html"))
	if err != nil {
		t.Fatalf("no se extrajo index.html: %v", err)
	}
	if string(datos) != "<html>lauds</html>" {
		t.Errorf("index.html llegó como %q", datos)
	}
	if _, err := os.Stat(filepath.Join(destino, "js", "app.js")); err != nil {
		t.Errorf("no se extrajo js/app.js: %v", err)
	}
	if _, err := os.Stat(filepath.Join(destino, marcaCompleta)); err != nil {
		t.Errorf("no se escribió %s: %v", marcaCompleta, err)
	}
}

// Criterio 2: si ya está completa, la segunda llamada no reescribe nada.
func TestExtraerPublicaNoReescribeSiEstaCompleta(t *testing.T) {
	base := t.TempDir()
	destino, err := extraerPublica(mapaDePrueba(), base)
	if err != nil {
		t.Fatalf("primera extracción: %v", err)
	}
	fichero := filepath.Join(destino, "index.html")
	antiguo := time.Now().Add(-2 * time.Hour).Truncate(time.Second)
	if err := os.Chtimes(fichero, antiguo, antiguo); err != nil {
		t.Fatalf("no se pudo envejecer el fichero: %v", err)
	}
	otra, err := extraerPublica(mapaDePrueba(), base)
	if err != nil {
		t.Fatalf("segunda extracción: %v", err)
	}
	if otra != destino {
		t.Errorf("la segunda llamada debería devolver %q y devolvió %q", destino, otra)
	}
	info, err := os.Stat(fichero)
	if err != nil {
		t.Fatalf("no se pudo leer el fichero: %v", err)
	}
	if !info.ModTime().Equal(antiguo) {
		t.Errorf("el fichero se reescribió: la fecha pasó de %v a %v", antiguo, info.ModTime())
	}
}

// Criterio 3: un .tmp a medias de un arranque anterior no impide terminar.
func TestExtraerPublicaBorraTemporalAMedias(t *testing.T) {
	base := t.TempDir()
	destino, err := extraerPublica(mapaDePrueba(), base)
	if err != nil {
		t.Fatalf("primera extracción: %v", err)
	}
	if err := os.Remove(filepath.Join(destino, marcaCompleta)); err != nil {
		t.Fatalf("no se pudo quitar la marca: %v", err)
	}
	temporal := destino + ".tmp"
	if err := os.MkdirAll(temporal, 0o755); err != nil {
		t.Fatalf("no se pudo preparar el temporal: %v", err)
	}
	if err := os.WriteFile(filepath.Join(temporal, "basura"), []byte("x"), 0o644); err != nil {
		t.Fatalf("no se pudo escribir la basura: %v", err)
	}

	nuevo, err := extraerPublica(mapaDePrueba(), base)
	if err != nil {
		t.Fatalf("extraerPublica con un temporal a medias: %v", err)
	}
	if nuevo != destino {
		t.Errorf("debería rehacer %q y devolvió %q", destino, nuevo)
	}
	if _, err := os.Stat(filepath.Join(temporal, "basura")); !os.IsNotExist(err) {
		t.Errorf("el temporal debería haberse borrado y sigue ahí (err=%v)", err)
	}
	if _, err := os.Stat(filepath.Join(destino, marcaCompleta)); err != nil {
		t.Errorf("falta la marca tras rehacer: %v", err)
	}
}

// Criterio 4: cambiar un fichero cambia el hash y da otra carpeta.
func TestExtraerPublicaCambiaDeCarpetaSiCambiaUnFichero(t *testing.T) {
	base := t.TempDir()
	primero, err := extraerPublica(mapaDePrueba(), base)
	if err != nil {
		t.Fatalf("primera extracción: %v", err)
	}
	otro := mapaDePrueba()
	otro["index.html"] = &fstest.MapFile{Data: []byte("<html>otra versión</html>")}
	segundo, err := extraerPublica(otro, base)
	if err != nil {
		t.Fatalf("segunda extracción: %v", err)
	}
	if primero == segundo {
		t.Errorf("al cambiar el contenido debería cambiar la carpeta y las dos son %q", primero)
	}
}

// Criterio 5: las public-* viejas se borran; una carpeta llamada «otra» no.
func TestExtraerPublicaBorraPublicasViejasYRespetaOtras(t *testing.T) {
	base := t.TempDir()
	vieja := filepath.Join(base, prefijoPublica+"vieja")
	if err := os.MkdirAll(vieja, 0o755); err != nil {
		t.Fatalf("no se pudo preparar la carpeta vieja: %v", err)
	}
	otra := filepath.Join(base, "otra")
	if err := os.MkdirAll(otra, 0o755); err != nil {
		t.Fatalf("no se pudo preparar la carpeta ajena: %v", err)
	}
	if _, err := extraerPublica(mapaDePrueba(), base); err != nil {
		t.Fatalf("extraerPublica: %v", err)
	}
	if _, err := os.Stat(vieja); !os.IsNotExist(err) {
		t.Errorf("la carpeta vieja debería haberse borrado y sigue ahí (err=%v)", err)
	}
	if _, err := os.Stat(otra); err != nil {
		t.Errorf("la carpeta «otra» no debería tocarse: %v", err)
	}

	// El segundo arranque encuentra el destino completo y no extrae, pero
	// también debe borrar las public-* que hayan quedado.
	vieja2 := filepath.Join(base, prefijoPublica+"vieja2")
	if err := os.MkdirAll(vieja2, 0o755); err != nil {
		t.Fatalf("no se pudo preparar la segunda carpeta vieja: %v", err)
	}
	if _, err := extraerPublica(mapaDePrueba(), base); err != nil {
		t.Fatalf("segunda extracción con el destino completo: %v", err)
	}
	if _, err := os.Stat(vieja2); !os.IsNotExist(err) {
		t.Errorf("la carpeta vieja debería borrarse también con el destino completo y sigue ahí (err=%v)", err)
	}
	if _, err := os.Stat(otra); err != nil {
		t.Errorf("la carpeta «otra» no debería tocarse en el segundo arranque: %v", err)
	}
}

// Criterio 6: un destino sin .completa se rehace, no se da por bueno.
func TestExtraerPublicaRehaceDestinoSinMarca(t *testing.T) {
	base := t.TempDir()
	destino, err := extraerPublica(mapaDePrueba(), base)
	if err != nil {
		t.Fatalf("primera extracción: %v", err)
	}
	if err := os.Remove(filepath.Join(destino, marcaCompleta)); err != nil {
		t.Fatalf("no se pudo quitar la marca: %v", err)
	}
	if err := os.WriteFile(filepath.Join(destino, "basura"), []byte("x"), 0o644); err != nil {
		t.Fatalf("no se pudo escribir la basura: %v", err)
	}

	nuevo, err := extraerPublica(mapaDePrueba(), base)
	if err != nil {
		t.Fatalf("extraerPublica: %v", err)
	}
	if nuevo != destino {
		t.Errorf("debería rehacer %q y devolvió %q", destino, nuevo)
	}
	if _, err := os.Stat(filepath.Join(destino, "basura")); !os.IsNotExist(err) {
		t.Errorf("el destino debería haberse rehecho sin la basura (err=%v)", err)
	}
	if _, err := os.Stat(filepath.Join(destino, marcaCompleta)); err != nil {
		t.Errorf("falta la marca tras rehacer: %v", err)
	}
}

// Criterio 7: por encima del tope gira a .1 y el nuevo registro empieza limpio.
func TestAbrirRegistroRotaPorEncimaDelTope(t *testing.T) {
	carpeta := t.TempDir()
	ruta := filepath.Join(carpeta, ficheroRegistro)
	if err := os.WriteFile(ruta, nil, 0o644); err != nil {
		t.Fatalf("no se pudo preparar el registro: %v", err)
	}
	if err := os.Truncate(ruta, topeRegistroBytes+1); err != nil {
		t.Fatalf("no se pudo engordar el registro: %v", err)
	}

	w, err := abrirRegistro(carpeta)
	if err != nil {
		t.Fatalf("abrirRegistro: %v", err)
	}
	if _, err := w.Write([]byte("nuevo")); err != nil {
		t.Fatalf("no se pudo escribir: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("no se pudo cerrar: %v", err)
	}

	info, err := os.Stat(ruta + ".1")
	if err != nil {
		t.Fatalf("debería existir el registro rotado: %v", err)
	}
	if info.Size() != topeRegistroBytes+1 {
		t.Errorf("el rotado debería conservar %d bytes y tiene %d", topeRegistroBytes+1, info.Size())
	}
	datos, err := os.ReadFile(ruta)
	if err != nil {
		t.Fatalf("no se pudo leer el registro nuevo: %v", err)
	}
	if string(datos) != "nuevo" {
		t.Errorf("el registro nuevo debería tener solo lo escrito y tiene %q", datos)
	}
}

// Criterio 7: por debajo del tope, añade al final sin girar.
func TestAbrirRegistroAnadePorDebajoDelTope(t *testing.T) {
	carpeta := t.TempDir()
	ruta := filepath.Join(carpeta, ficheroRegistro)
	if err := os.WriteFile(ruta, []byte("viejo"), 0o644); err != nil {
		t.Fatalf("no se pudo preparar el registro: %v", err)
	}

	w, err := abrirRegistro(carpeta)
	if err != nil {
		t.Fatalf("abrirRegistro: %v", err)
	}
	if _, err := w.Write([]byte("nuevo")); err != nil {
		t.Fatalf("no se pudo escribir: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("no se pudo cerrar: %v", err)
	}

	datos, err := os.ReadFile(ruta)
	if err != nil {
		t.Fatalf("no se pudo leer el registro: %v", err)
	}
	if string(datos) != "viejonuevo" {
		t.Errorf("el registro debería conservar lo viejo y añadir lo nuevo, y tiene %q", datos)
	}
	if _, err := os.Stat(ruta + ".1"); !os.IsNotExist(err) {
		t.Errorf("no debería haber rotado y existe %s.1 (err=%v)", ruta, err)
	}
}

// puertoLibre busca un puerto libre para arrancar el servidor local de prueba.
func puertoLibre(t *testing.T) int {
	t.Helper()
	oyente, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("buscando un puerto libre: %v", err)
	}
	defer oyente.Close()
	return oyente.Addr().(*net.TCPAddr).Port
}

// arrancarLocal deja una URL con secreto que responde de verdad: no basta con
// que tenga la forma correcta.
func TestArrancarLocalRespondeAlSecreto(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	t.Cleanup(func() {
		log.SetOutput(os.Stderr)
		log.SetFlags(log.LstdFlags)
	})

	cfg := PorDefecto()
	cfg.Puerto = puertoLibre(t)
	url, parar, err := arrancarLocal(cfg)
	if err != nil {
		t.Fatalf("arrancarLocal: %v", err)
	}
	defer parar()

	if !strings.Contains(url, "lauds_secreto=") {
		t.Fatalf("la URL local no lleva el secreto: %q", url)
	}
	cliente := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := cliente.Get(url)
	if err != nil {
		t.Fatalf("GET con el secreto: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Errorf("GET con el secreto: %d, quería 303", resp.StatusCode)
	}
}

// Criterio 8: sin LOCALAPPDATA, el error es literal.
func TestCalcularRutasLocalesSinLocalAppData(t *testing.T) {
	_, err := calcularRutasLocales(func(string) string { return "" })
	if err == nil {
		t.Fatal("se esperaba error sin LOCALAPPDATA")
	}
	const esperado = "No se encuentra la carpeta de datos del usuario (LOCALAPPDATA). lauds no puede guardar nada sin ella"
	if err.Error() != esperado {
		t.Errorf("el error debería ser %q y fue %q", esperado, err.Error())
	}
}

// Criterio 8: con LOCALAPPDATA, calcula las dos rutas y crea las carpetas.
func TestCalcularRutasLocalesCreaCarpetas(t *testing.T) {
	raiz := t.TempDir()
	rutas, err := calcularRutasLocales(func(clave string) string {
		if clave == "LOCALAPPDATA" {
			return raiz
		}
		return ""
	})
	if err != nil {
		t.Fatalf("calcularRutasLocales: %v", err)
	}
	if rutas.Base != filepath.Join(raiz, carpetaAplicacion) {
		t.Errorf("Base: se esperaba %q y llegó %q", filepath.Join(raiz, carpetaAplicacion), rutas.Base)
	}
	if rutas.Datos != filepath.Join(rutas.Base, "data") {
		t.Errorf("Datos: se esperaba %q y llegó %q", filepath.Join(rutas.Base, "data"), rutas.Datos)
	}
	for _, carpeta := range []string{rutas.Base, rutas.Datos} {
		info, err := os.Stat(carpeta)
		if err != nil || !info.IsDir() {
			t.Errorf("debería existir la carpeta %q (err=%v)", carpeta, err)
		}
	}
}
