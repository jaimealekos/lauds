package historial

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

// momentoDeseo es el instante fijo que usan las pruebas de deseos.
func momentoDeseo() time.Time {
	return time.Date(2026, 10, 6, 10, 0, 0, 0, zona)
}

// TestCargarDeseosSinFichero comprueba que un fichero ausente da lista vacía y
// ningún aviso.
func TestCargarDeseosSinFichero(t *testing.T) {
	carpeta := t.TempDir()
	d, aviso, _ := CargarDeseos(filepath.Join(carpeta, "deseos.json"), relojFijo(momentoDeseo()))
	if d == nil {
		t.Fatal("CargarDeseos devolvió nil")
	}
	if aviso != "" {
		t.Fatalf("aviso = %q, se esperaba vacío", aviso)
	}
	if len(d.Lista()) != 0 {
		t.Fatalf("lista = %v, se esperaba vacía", d.Lista())
	}
}

// TestDeseosAnadirYRepetido cubre el criterio 6: mismo título con otra caja →
// Repetido=true, sin tocar el fichero y con un solo elemento.
func TestDeseosAnadirYRepetido(t *testing.T) {
	carpeta := t.TempDir()
	ruta := filepath.Join(carpeta, "deseos.json")
	d, _, _ := CargarDeseos(ruta, relojFijo(momentoDeseo()))

	primero, err := d.Anadir("e", "Radio", "  Canción  ")
	if err != nil {
		t.Fatalf("Anadir devolvió error: %v", err)
	}
	if primero.Titulo != "Canción" {
		t.Errorf("título = %q, se esperaba recortado", primero.Titulo)
	}
	if len(primero.ID) != 8 {
		t.Errorf("id = %q, se esperaban 8 cifras hex", primero.ID)
	}
	if primero.Repetido {
		t.Error("el primero no debería llevar Repetido")
	}

	antes, err := os.ReadFile(ruta)
	if err != nil {
		t.Fatalf("no se pudo leer el fichero: %v", err)
	}

	segundo, err := d.Anadir("e2", "Otra", "canción")
	if err != nil {
		t.Fatalf("Anadir repetido devolvió error: %v", err)
	}
	if !segundo.Repetido {
		t.Error("el repetido debería llevar Repetido=true")
	}
	if segundo.ID != primero.ID {
		t.Errorf("id del repetido = %q, se esperaba %q", segundo.ID, primero.ID)
	}
	if lista := d.Lista(); len(lista) != 1 {
		t.Fatalf("lista = %v, se esperaba 1", lista)
	}

	despues, err := os.ReadFile(ruta)
	if err != nil {
		t.Fatalf("no se pudo leer el fichero: %v", err)
	}
	if string(antes) != string(despues) {
		t.Error("un repetido no debería tocar el fichero")
	}
	if strings.Contains(string(despues), "repetido") {
		t.Error("el campo repetido no debería guardarse")
	}
}

// TestDeseosAnadirTituloVacio cubre el 400 del título en blanco.
func TestDeseosAnadirTituloVacio(t *testing.T) {
	carpeta := t.TempDir()
	d, _, _ := CargarDeseos(filepath.Join(carpeta, "deseos.json"), relojFijo(momentoDeseo()))
	_, err := d.Anadir("e", "Radio", "   ")
	esFallo(t, err, 400, "Falta el título de la canción")
}

// TestDeseosAnadirTrunca recorta título, nombre y emisora a sus topes de runas,
// sin partir caracteres multibyte.
func TestDeseosAnadirTrunca(t *testing.T) {
	carpeta := t.TempDir()
	d, _, _ := CargarDeseos(filepath.Join(carpeta, "deseos.json"), relojFijo(momentoDeseo()))

	titulo := strings.Repeat("á", maxTituloDeseo+50)
	nombre := strings.Repeat("ñ", maxNombreDeseo+30)
	emisora := strings.Repeat("e", maxEmisoraDeseo+10)

	deseo, err := d.Anadir(emisora, nombre, titulo)
	if err != nil {
		t.Fatalf("Anadir devolvió error: %v", err)
	}
	if n := utf8.RuneCountInString(deseo.Titulo); n != maxTituloDeseo {
		t.Errorf("título = %d runas, se esperaban %d", n, maxTituloDeseo)
	}
	if n := utf8.RuneCountInString(deseo.Nombre); n != maxNombreDeseo {
		t.Errorf("nombre = %d runas, se esperaban %d", n, maxNombreDeseo)
	}
	if n := utf8.RuneCountInString(deseo.Emisora); n != maxEmisoraDeseo {
		t.Errorf("emisora = %d runas, se esperaban %d", n, maxEmisoraDeseo)
	}
	if !utf8.ValidString(deseo.Titulo) || !utf8.ValidString(deseo.Nombre) {
		t.Error("algún campo truncado no es UTF-8 válido")
	}
}

// TestDeseosTope cubre el 409 al llegar a 2000 deseos.
func TestDeseosTope(t *testing.T) {
	carpeta := t.TempDir()
	ruta := filepath.Join(carpeta, "deseos.json")
	lista := make([]Deseo, maxDeseos)
	for i := range lista {
		lista[i] = Deseo{ID: fmt.Sprintf("%08x", i), Hora: int64(i), Titulo: fmt.Sprintf("T%d", i)}
	}
	datos, err := json.Marshal(lista)
	if err != nil {
		t.Fatalf("no se pudo preparar la lista: %v", err)
	}
	if err := os.WriteFile(ruta, datos, 0o600); err != nil {
		t.Fatalf("no se pudo escribir la lista: %v", err)
	}

	d, aviso, _ := CargarDeseos(ruta, relojFijo(momentoDeseo()))
	if aviso != "" {
		t.Fatalf("aviso = %q, se esperaba vacío", aviso)
	}
	_, err = d.Anadir("e", "Radio", "nueva")
	esFallo(t, err, 409, "La lista de deseos está llena (2000): quita alguna")
}

// TestDeseosQuitar cubre el 404 (criterio 7), el borrado correcto y su
// persistencia.
func TestDeseosQuitar(t *testing.T) {
	carpeta := t.TempDir()
	ruta := filepath.Join(carpeta, "deseos.json")
	d, _, _ := CargarDeseos(ruta, relojFijo(momentoDeseo()))
	primero, _ := d.Anadir("e", "Radio", "uno")
	segundo, _ := d.Anadir("e", "Radio", "dos")

	if err := d.Quitar(primero.ID); err != nil {
		t.Fatalf("Quitar devolvió error: %v", err)
	}
	resto := d.Lista()
	if len(resto) != 1 || resto[0].ID != segundo.ID {
		t.Fatalf("lista = %+v, se esperaba solo el segundo", resto)
	}
	esFallo(t, d.Quitar("noexiste"), 404, "Esa canción ya no está en la lista de deseos")

	otro, aviso, _ := CargarDeseos(ruta, relojFijo(momentoDeseo()))
	if aviso != "" {
		t.Fatalf("aviso al recargar = %q", aviso)
	}
	if lista := otro.Lista(); len(lista) != 1 || lista[0].ID != segundo.ID {
		t.Fatalf("tras recargar = %+v, se esperaba solo el segundo", lista)
	}
}

// TestDeseosListaNuevoPrimero comprueba el orden de Lista.
func TestDeseosListaNuevoPrimero(t *testing.T) {
	carpeta := t.TempDir()
	d, _, _ := CargarDeseos(filepath.Join(carpeta, "deseos.json"), relojFijo(momentoDeseo()))
	primero, _ := d.Anadir("e", "Radio", "uno")
	segundo, _ := d.Anadir("e", "Radio", "dos")

	lista := d.Lista()
	if len(lista) != 2 || lista[0].ID != segundo.ID || lista[1].ID != primero.ID {
		t.Fatalf("lista = %+v, se esperaba el segundo y luego el primero", lista)
	}
}

// TestCargarDeseosCorrupto cubre el criterio 10: aviso, lista vacía y fichero
// apartado, sin pánico.
func TestCargarDeseosCorrupto(t *testing.T) {
	carpeta := t.TempDir()
	ruta := filepath.Join(carpeta, "deseos.json")
	if err := os.WriteFile(ruta, []byte("{mal"), 0o600); err != nil {
		t.Fatalf("no se pudo preparar el fichero: %v", err)
	}

	d, aviso, _ := CargarDeseos(ruta, relojFijo(momentoDeseo()))
	if aviso == "" {
		t.Fatal("se esperaba un aviso")
	}
	if !strings.HasPrefix(aviso, "deseos.json:") {
		t.Errorf("aviso = %q, se esperaba que empezara por deseos.json:", aviso)
	}
	if len(d.Lista()) != 0 {
		t.Fatalf("lista = %+v, se esperaba vacía", d.Lista())
	}
	if _, err := os.Stat(ruta); !errors.Is(err, os.ErrNotExist) {
		t.Error("el fichero roto debería haberse apartado")
	}
	apartados, _ := filepath.Glob(filepath.Join(carpeta, "deseos.json.roto-*"))
	if len(apartados) != 1 {
		t.Fatalf("apartados = %v, se esperaba 1", apartados)
	}
}

// TestCargarDeseosFormaInvalida comprueba que un JSON válido que no es una
// lista también se aparta con aviso.
func TestCargarDeseosFormaInvalida(t *testing.T) {
	carpeta := t.TempDir()
	ruta := filepath.Join(carpeta, "deseos.json")
	if err := os.WriteFile(ruta, []byte(`{"no":"es lista"}`), 0o600); err != nil {
		t.Fatalf("no se pudo preparar el fichero: %v", err)
	}
	d, aviso, _ := CargarDeseos(ruta, relojFijo(momentoDeseo()))
	if aviso == "" {
		t.Fatal("se esperaba un aviso")
	}
	if len(d.Lista()) != 0 {
		t.Fatalf("lista = %+v, se esperaba vacía", d.Lista())
	}
}

// TestDeseosConcurrencia comprueba que Anadir y Lista aguantan varias
// gorrutinas sin carreras.
func TestDeseosConcurrencia(t *testing.T) {
	carpeta := t.TempDir()
	ruta := filepath.Join(carpeta, "deseos.json")
	d, _, _ := CargarDeseos(ruta, relojFijo(momentoDeseo()))

	var grupo sync.WaitGroup
	for i := 0; i < 10; i++ {
		grupo.Add(1)
		go func(i int) {
			defer grupo.Done()
			for j := 0; j < 10; j++ {
				d.Anadir("e", "Radio", fmt.Sprintf("T%d-%d", i, j))
				d.Lista()
			}
		}(i)
	}
	grupo.Wait()

	if lista := d.Lista(); len(lista) != 100 {
		t.Fatalf("lista = %d, se esperaban 100", len(lista))
	}
}

// TestCargarDeseosErrorLecturaNoAparta: un error de E/S no aparta el fichero ni
// arranca en vacío.
func TestCargarDeseosErrorLecturaNoAparta(t *testing.T) {
	carpeta := t.TempDir()
	ruta := filepath.Join(carpeta, "deseos.json")
	if err := os.Mkdir(ruta, 0700); err != nil {
		t.Fatalf("no se pudo crear el directorio: %v", err)
	}
	d, _, err := CargarDeseos(ruta, relojFijo(momentoDeseo()))
	if err == nil {
		t.Fatal("CargarDeseos con error de E/S no devolvió error")
	}
	if d != nil {
		t.Fatalf("CargarDeseos con error de E/S devolvió un objeto: %+v", d)
	}
	if _, errStat := os.Stat(ruta); errStat != nil {
		t.Fatalf("el directorio original desapareció: %v", errStat)
	}
	apartados, _ := filepath.Glob(ruta + ".roto-*")
	if len(apartados) != 0 {
		t.Fatalf("no debería apartarse por un error de E/S: %v", apartados)
	}
}
