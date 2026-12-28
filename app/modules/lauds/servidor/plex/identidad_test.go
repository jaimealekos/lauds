package plex

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"
)

// patronIDCliente es la forma del identificador que genera lauds: «lauds-» y 24
// cifras hexadecimales en minúscula.
var patronIDCliente = regexp.MustCompile(`^lauds-[0-9a-f]{24}$`)

// TestCargarIDClienteCrea comprueba que sin config.json se crea el fichero, que
// se devuelve el identificador y que una segunda llamada no lo reescribe.
func TestCargarIDClienteCrea(t *testing.T) {
	carpeta := t.TempDir()
	ruta := filepath.Join(carpeta, "config.json")

	id, err := CargarIDCliente(carpeta)
	if err != nil {
		t.Fatalf("CargarIDCliente devolvió error: %v", err)
	}
	if !patronIDCliente.MatchString(id) {
		t.Errorf("id = %q, no encaja con el patrón", id)
	}
	datos, err := os.ReadFile(ruta)
	if err != nil {
		t.Fatalf("no se pudo leer el config.json creado: %v", err)
	}
	if esperado := `{"clientId":"` + id + `"}`; string(datos) != esperado {
		t.Errorf("config.json = %s, se esperaba %s", datos, esperado)
	}

	// Para saber si la segunda llamada reescribe el fichero se envejece su
	// fecha de modificación: si se guardara otra vez, volvería a la actual.
	viejo := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(ruta, viejo, viejo); err != nil {
		t.Fatalf("no se pudo envejecer el fichero: %v", err)
	}
	id2, err := CargarIDCliente(carpeta)
	if err != nil {
		t.Fatalf("segunda CargarIDCliente devolvió error: %v", err)
	}
	if id2 != id {
		t.Errorf("segunda llamada = %q, se esperaba %q", id2, id)
	}
	info, err := os.Stat(ruta)
	if err != nil {
		t.Fatalf("no se pudo consultar el fichero: %v", err)
	}
	if !info.ModTime().Equal(viejo) {
		t.Errorf("el fichero se reescribió: mtime = %v", info.ModTime())
	}
}

// TestCargarIDClienteExistente comprueba el respeto por un clientId de texto y
// la conservación de las demás claves.
func TestCargarIDClienteExistente(t *testing.T) {
	t.Run("texto no vacío", func(t *testing.T) {
		carpeta := t.TempDir()
		ruta := escribirConfig(t, carpeta, `{"clientId":"x","otra":1}`)
		id, err := CargarIDCliente(carpeta)
		if err != nil {
			t.Fatalf("CargarIDCliente devolvió error: %v", err)
		}
		if id != "x" {
			t.Errorf("id = %q, se esperaba x", id)
		}
		datos, err := os.ReadFile(ruta)
		if err != nil {
			t.Fatalf("no se pudo releer el fichero: %v", err)
		}
		if string(datos) != `{"clientId":"x","otra":1}` {
			t.Errorf("el fichero cambió: %s", datos)
		}
	})

	t.Run("sin clientId conserva lo demás", func(t *testing.T) {
		carpeta := t.TempDir()
		ruta := escribirConfig(t, carpeta, `{"otra":1}`)
		id, err := CargarIDCliente(carpeta)
		if err != nil {
			t.Fatalf("CargarIDCliente devolvió error: %v", err)
		}
		if !patronIDCliente.MatchString(id) {
			t.Errorf("id = %q, no encaja con el patrón", id)
		}
		var guardado map[string]any
		datos, err := os.ReadFile(ruta)
		if err != nil {
			t.Fatalf("no se pudo releer el fichero: %v", err)
		}
		if err := json.Unmarshal(datos, &guardado); err != nil {
			t.Fatalf("el fichero no es JSON: %v", err)
		}
		if guardado["otra"] != float64(1) {
			t.Errorf("se perdió la clave otra: %#v", guardado)
		}
		if guardado["clientId"] != id {
			t.Errorf("clientId guardado = %v, se esperaba %q", guardado["clientId"], id)
		}
	})
}

// TestCargarIDClienteRegenera comprueba que un clientId que no es texto o un
// JSON roto dan un identificador nuevo.
func TestCargarIDClienteRegenera(t *testing.T) {
	casos := map[string]string{
		"número": `{"clientId":5}`,
		"roto":   `{mal`,
		"vacío":  `{"clientId":""}`,
		"null":   `null`,
	}
	for nombre, contenido := range casos {
		t.Run(nombre, func(t *testing.T) {
			carpeta := t.TempDir()
			escribirConfig(t, carpeta, contenido)
			id, err := CargarIDCliente(carpeta)
			if err != nil {
				t.Fatalf("CargarIDCliente devolvió error: %v", err)
			}
			if !patronIDCliente.MatchString(id) {
				t.Errorf("id = %q, no encaja con el patrón", id)
			}
		})
	}
}

// TestCargarIDClienteCarpetaAusente comprueba que no se puede guardar donde no
// hay carpeta y que el error dice la ruta.
func TestCargarIDClienteCarpetaAusente(t *testing.T) {
	carpeta := filepath.Join(t.TempDir(), "no-existe")
	_, err := CargarIDCliente(carpeta)
	if err == nil {
		t.Fatal("se esperaba error con una carpeta que no existe")
	}
	if !regexp.MustCompile(`^no se pudo guardar `).MatchString(err.Error()) {
		t.Errorf("err = %v, se esperaba el prefijo «no se pudo guardar »", err)
	}
}

// escribirConfig deja un config.json con el contenido dado y devuelve su ruta.
func escribirConfig(t *testing.T, carpeta, contenido string) string {
	t.Helper()
	ruta := filepath.Join(carpeta, "config.json")
	if err := os.WriteFile(ruta, []byte(contenido), 0600); err != nil {
		t.Fatalf("no se pudo preparar el config.json: %v", err)
	}
	return ruta
}
