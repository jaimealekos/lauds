package oidas

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// nueva crea un almacén vacío en un directorio temporal.
func nueva(t *testing.T) (*Almacen, string) {
	t.Helper()
	ruta := filepath.Join(t.TempDir(), "oidas.json")
	a, err := Cargar(ruta)
	if err != nil {
		t.Fatalf("Cargar de un fichero ausente falló: %v", err)
	}
	return a, ruta
}

func TestFicheroAusente(t *testing.T) {
	a, _ := nueva(t)
	if ajustes := a.De("ana", "maquina-1"); len(ajustes) != 0 {
		t.Errorf("De = %+v, se esperaba un almacén vacío", ajustes)
	}
}

func TestFijarYRecargar(t *testing.T) {
	a, ruta := nueva(t)
	if err := a.Fijar("ana", "maquina-1", "1234", -3); err != nil {
		t.Fatalf("Fijar falló: %v", err)
	}
	if err := a.Fijar("ana", "maquina-1", "99", 40); err != nil {
		t.Fatalf("Fijar falló: %v", err)
	}
	ajustes := a.De("ana", "maquina-1")
	if len(ajustes) != 2 || ajustes["1234"] != -3 || ajustes["99"] != 40 {
		t.Errorf("De = %+v, se esperaba {1234:-3, 99:40}", ajustes)
	}

	otra, err := Cargar(ruta)
	if err != nil {
		t.Fatalf("Cargar de lo guardado falló: %v", err)
	}
	ajustes = otra.De("ana", "maquina-1")
	if len(ajustes) != 2 || ajustes["1234"] != -3 || ajustes["99"] != 40 {
		t.Errorf("De tras recargar = %+v, se esperaba {1234:-3, 99:40}", ajustes)
	}
}

func TestPorUsuarioYServidor(t *testing.T) {
	a, _ := nueva(t)
	if err := a.Fijar("ana", "maquina-1", "10", 5); err != nil {
		t.Fatalf("Fijar falló: %v", err)
	}
	if err := a.Fijar("bea", "maquina-1", "10", 7); err != nil {
		t.Fatalf("Fijar falló: %v", err)
	}
	if err := a.Fijar("ana", "maquina-2", "10", 9); err != nil {
		t.Fatalf("Fijar falló: %v", err)
	}
	if got := a.De("ana", "maquina-1")["10"]; got != 5 {
		t.Errorf("ana/maquina-1 = %d, se esperaba 5", got)
	}
	if got := a.De("bea", "maquina-1")["10"]; got != 7 {
		t.Errorf("bea/maquina-1 = %d, se esperaba 7", got)
	}
	if got := a.De("ana", "maquina-2")["10"]; got != 9 {
		t.Errorf("ana/maquina-2 = %d, se esperaba 9", got)
	}
	if got := a.De("ana", "maquina-3"); len(got) != 0 {
		t.Errorf("ana/maquina-3 = %+v, se esperaba vacío", got)
	}
}

func TestBorrarConCero(t *testing.T) {
	a, ruta := nueva(t)
	if err := a.Fijar("ana", "maquina-1", "10", 5); err != nil {
		t.Fatalf("Fijar falló: %v", err)
	}
	if err := a.Fijar("ana", "maquina-1", "10", 0); err != nil {
		t.Fatalf("Fijar con 0 falló: %v", err)
	}
	if ajustes := a.De("ana", "maquina-1"); len(ajustes) != 0 {
		t.Errorf("De = %+v, el ajuste no se borró", ajustes)
	}
	otra, err := Cargar(ruta)
	if err != nil {
		t.Fatalf("Cargar falló: %v", err)
	}
	if ajustes := otra.De("ana", "maquina-1"); len(ajustes) != 0 {
		t.Errorf("De tras recargar = %+v, el ajuste no se borró en disco", ajustes)
	}
}

func TestFicheroCorrupto(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "oidas.json")
	if err := os.WriteFile(ruta, []byte("{esto no es json"), 0600); err != nil {
		t.Fatalf("no se pudo escribir el fichero corrupto: %v", err)
	}
	a, err := Cargar(ruta)
	if err == nil {
		t.Fatalf("un fichero corrupto debería dar error (almacén %+v)", a)
	}
	if !strings.Contains(err.Error(), ruta) {
		t.Errorf("el error %q no dice la ruta %q", err, ruta)
	}
	if !strings.Contains(err.Error(), "borra el fichero") {
		t.Errorf("el error %q no dice qué hacer", err)
	}

	if err := os.WriteFile(ruta, []byte("null"), 0600); err != nil {
		t.Fatalf("no se pudo escribir el fichero corrupto: %v", err)
	}
	if _, err := Cargar(ruta); err == nil {
		t.Errorf("un fichero con null debería dar error")
	}
}

func TestDeDevuelveCopia(t *testing.T) {
	a, _ := nueva(t)
	if err := a.Fijar("ana", "maquina-1", "10", 5); err != nil {
		t.Fatalf("Fijar falló: %v", err)
	}
	ajustes := a.De("ana", "maquina-1")
	ajustes["10"] = 999
	if otra := a.De("ana", "maquina-1"); otra["10"] != 5 {
		t.Errorf("De devolvió el mapa de dentro: %+v", otra)
	}
}

func TestErrorEscrituraNoCambiaMemoria(t *testing.T) {
	dir := t.TempDir()
	ruta := filepath.Join(dir, "oidas.json")
	a, err := Cargar(ruta)
	if err != nil {
		t.Fatalf("Cargar falló: %v", err)
	}
	if err := a.Fijar("ana", "maquina-1", "10", 5); err != nil {
		t.Fatalf("Fijar falló: %v", err)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatalf("no se pudo borrar el directorio: %v", err)
	}
	if err := a.Fijar("ana", "maquina-1", "20", 7); err == nil {
		t.Fatal("con el directorio borrado, Fijar debería fallar")
	}
	ajustes := a.De("ana", "maquina-1")
	if len(ajustes) != 1 || ajustes["10"] != 5 || ajustes["20"] != 0 {
		t.Errorf("De = %+v, la memoria no debía cambiar", ajustes)
	}
}
