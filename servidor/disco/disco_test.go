package disco

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// TestGuardarYLeerJSON comprueba el ciclo completo: el fichero que queda, que
// no sobren temporales, los permisos en Linux, la vuelta a leer y que guardar
// dos veces sobrescribe.
func TestGuardarYLeerJSON(t *testing.T) {
	carpeta := t.TempDir()
	ruta := filepath.Join(carpeta, "datos.json")
	original := map[string]any{"a": "<b>", "n": 1}

	if err := GuardarJSON(ruta, original); err != nil {
		t.Fatalf("GuardarJSON devolvió error: %v", err)
	}
	datos, err := os.ReadFile(ruta)
	if err != nil {
		t.Fatalf("no se pudo leer el fichero guardado: %v", err)
	}
	if string(datos) != `{"a":"<b>","n":1}` {
		t.Errorf("contenido = %q, se esperaba %q", datos, `{"a":"<b>","n":1}`)
	}

	entradas, err := os.ReadDir(carpeta)
	if err != nil {
		t.Fatalf("no se pudo listar la carpeta: %v", err)
	}
	for _, entrada := range entradas {
		if strings.HasSuffix(entrada.Name(), ".tmp") {
			t.Errorf("quedó un temporal sin borrar: %s", entrada.Name())
		}
	}

	if runtime.GOOS != "windows" {
		info, err := os.Stat(ruta)
		if err != nil {
			t.Fatalf("no se pudo consultar el fichero: %v", err)
		}
		if permisos := info.Mode().Perm(); permisos != 0600 {
			t.Errorf("permisos = %o, se esperaban 0600", permisos)
		}
	}

	var vuelto map[string]any
	if err := LeerJSON(ruta, &vuelto); err != nil {
		t.Fatalf("LeerJSON devolvió error: %v", err)
	}
	esperado := map[string]any{"a": "<b>", "n": float64(1)}
	if !reflect.DeepEqual(vuelto, esperado) {
		t.Errorf("leído = %#v, se esperaba %#v", vuelto, esperado)
	}

	if err := GuardarJSON(ruta, map[string]any{"a": "otro", "n": 2}); err != nil {
		t.Fatalf("segundo GuardarJSON devolvió error: %v", err)
	}
	var sobrescrito map[string]any
	if err := LeerJSON(ruta, &sobrescrito); err != nil {
		t.Fatalf("LeerJSON del segundo guardado devolvió error: %v", err)
	}
	esperadoSobrescrito := map[string]any{"a": "otro", "n": float64(2)}
	if !reflect.DeepEqual(sobrescrito, esperadoSobrescrito) {
		t.Errorf("tras sobrescribir, leído = %#v, se esperaba %#v", sobrescrito, esperadoSobrescrito)
	}
}

// TestLeerJSONErrores distingue el fichero ausente del JSON mal formado, que es
// justo la diferencia que necesita quien llama.
func TestLeerJSONErrores(t *testing.T) {
	carpeta := t.TempDir()

	var destino map[string]any
	err := LeerJSON(filepath.Join(carpeta, "no-existe.json"), &destino)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("fichero ausente: err = %v, se esperaba que cumpliera fs.ErrNotExist", err)
	}

	ruta := filepath.Join(carpeta, "mal.json")
	if err := os.WriteFile(ruta, []byte("{mal"), 0600); err != nil {
		t.Fatalf("no se pudo preparar el fichero mal formado: %v", err)
	}
	err = LeerJSON(ruta, &destino)
	if err == nil {
		t.Fatal("JSON mal formado: se esperaba error")
	}
	if errors.Is(err, fs.ErrNotExist) {
		t.Errorf("JSON mal formado: err = %v, no debería cumplir fs.ErrNotExist", err)
	}
}

// TestEscribirAtomico prueba la función suelta: escribe el contenido pedido y
// no deja temporales.
func TestEscribirAtomico(t *testing.T) {
	carpeta := t.TempDir()
	ruta := filepath.Join(carpeta, "crudo.bin")
	if err := EscribirAtomico(ruta, []byte("hola")); err != nil {
		t.Fatalf("EscribirAtomico devolvió error: %v", err)
	}
	datos, err := os.ReadFile(ruta)
	if err != nil {
		t.Fatalf("no se pudo leer: %v", err)
	}
	if string(datos) != "hola" {
		t.Errorf("contenido = %q, se esperaba %q", datos, "hola")
	}
	entradas, err := os.ReadDir(carpeta)
	if err != nil {
		t.Fatalf("no se pudo listar la carpeta: %v", err)
	}
	if len(entradas) != 1 || entradas[0].Name() != "crudo.bin" {
		t.Errorf("carpeta = %v, se esperaba solo crudo.bin", entradas)
	}
}

// TestEscribirAtomicoConcurrente comprueba que veinte escrituras a la vez a
// ficheros distintos no comparten el temporal ni dejan restos.
func TestEscribirAtomicoConcurrente(t *testing.T) {
	carpeta := t.TempDir()
	const total = 20
	contenidos := make([]string, total)
	var grupo sync.WaitGroup
	for i := 0; i < total; i++ {
		contenidos[i] = fmt.Sprintf("contenido-%d", i)
		grupo.Add(1)
		go func(i int) {
			defer grupo.Done()
			ruta := filepath.Join(carpeta, fmt.Sprintf("a%d.json", i))
			if err := EscribirAtomico(ruta, []byte(contenidos[i])); err != nil {
				t.Errorf("EscribirAtomico(%d) devolvió error: %v", i, err)
			}
		}(i)
	}
	grupo.Wait()

	for i := 0; i < total; i++ {
		ruta := filepath.Join(carpeta, fmt.Sprintf("a%d.json", i))
		datos, err := os.ReadFile(ruta)
		if err != nil {
			t.Fatalf("no se pudo leer a%d.json: %v", i, err)
		}
		if string(datos) != contenidos[i] {
			t.Errorf("a%d.json = %q, se esperaba %q", i, datos, contenidos[i])
		}
	}
	entradas, err := os.ReadDir(carpeta)
	if err != nil {
		t.Fatalf("no se pudo listar la carpeta: %v", err)
	}
	for _, entrada := range entradas {
		if strings.HasSuffix(entrada.Name(), ".tmp") {
			t.Errorf("quedó un temporal sin borrar: %s", entrada.Name())
		}
	}
}

// Las carátulas de la biblioteca las lee Plex con otro usuario: tienen que
// quedar legibles para todos, también al sobrescribir una que ya era privada.
func TestEscribirAtomicoLegibleDejaPermisosDeLectura(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "cover.jpg")
	if err := EscribirAtomico(ruta, []byte("vieja")); err != nil {
		t.Fatalf("EscribirAtomico devolvió error: %v", err)
	}
	if err := EscribirAtomicoLegible(ruta, []byte("nueva")); err != nil {
		t.Fatalf("EscribirAtomicoLegible devolvió error: %v", err)
	}
	datos, err := os.ReadFile(ruta)
	if err != nil {
		t.Fatalf("no se pudo leer el fichero: %v", err)
	}
	if string(datos) != "nueva" {
		t.Errorf("contenido = %q, se esperaba %q", datos, "nueva")
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(ruta)
		if err != nil {
			t.Fatalf("no se pudo consultar el fichero: %v", err)
		}
		if permisos := info.Mode().Perm(); permisos != 0644 {
			t.Errorf("permisos = %o, se esperaban 0644", permisos)
		}
	}
}
