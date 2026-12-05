package tiempo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// nueva crea un almacén vacío en un directorio temporal.
func nueva(t *testing.T) *Almacen {
	t.Helper()
	a, err := Cargar(filepath.Join(t.TempDir(), "lauds-tiempo.json"))
	if err != nil {
		t.Fatalf("Cargar de un fichero ausente falló: %v", err)
	}
	return a
}

// instante devuelve un momento dentro de la hora indicada.
func instante(hora int64, minuto int64) time.Time {
	return time.Unix(hora+minuto*60, 0).UTC()
}

func TestSumarMismaHora(t *testing.T) {
	a := nueva(t)
	hora := int64(1700000000 - 1700000000%3600)
	if err := a.Sumar("ana", instante(hora, 5), 10); err != nil {
		t.Fatalf("Sumar falló: %v", err)
	}
	if err := a.Sumar("ana", instante(hora, 40), 25); err != nil {
		t.Fatalf("Sumar falló: %v", err)
	}
	filas := a.Filas()
	if len(filas) != 1 {
		t.Fatalf("Filas = %+v, se esperaba una sola fila", filas)
	}
	if filas[0].Usuario != "ana" || filas[0].Hora != hora || filas[0].Segundos != 35 {
		t.Errorf("fila = %+v, se esperaba {ana %d 35}", filas[0], hora)
	}
}

func TestSumarHorasYUsuarios(t *testing.T) {
	a := nueva(t)
	hora := int64(1700000000 - 1700000000%3600)
	if err := a.Sumar("ana", instante(hora, 1), 10); err != nil {
		t.Fatalf("Sumar falló: %v", err)
	}
	if err := a.Sumar("ana", instante(hora+3600, 1), 20); err != nil {
		t.Fatalf("Sumar falló: %v", err)
	}
	if err := a.Sumar("bea", instante(hora, 1), 30); err != nil {
		t.Fatalf("Sumar falló: %v", err)
	}

	filas := a.Filas()
	if len(filas) != 3 {
		t.Fatalf("Filas = %+v, se esperaban tres filas", filas)
	}
	// Orden por (hora, usuario).
	esperado := []Fila{
		{Usuario: "ana", Hora: hora, Segundos: 10},
		{Usuario: "bea", Hora: hora, Segundos: 30},
		{Usuario: "ana", Hora: hora + 3600, Segundos: 20},
	}
	for i := range esperado {
		if filas[i] != esperado[i] {
			t.Errorf("fila %d = %+v, se esperaba %+v", i, filas[i], esperado[i])
		}
	}
}

func TestRecargarDesdeDisco(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "lauds-tiempo.json")
	a, err := Cargar(ruta)
	if err != nil {
		t.Fatalf("Cargar falló: %v", err)
	}
	hora := int64(1700000000 - 1700000000%3600)
	if err := a.Sumar("ana", instante(hora, 0), 90); err != nil {
		t.Fatalf("Sumar falló: %v", err)
	}

	otra, err := Cargar(ruta)
	if err != nil {
		t.Fatalf("Cargar de lo guardado falló: %v", err)
	}
	filas := otra.Filas()
	if len(filas) != 1 || filas[0].Usuario != "ana" || filas[0].Hora != hora || filas[0].Segundos != 90 {
		t.Errorf("Filas tras recargar = %+v, se esperaba la fila de ana con 90 s", filas)
	}
}

func TestFicheroAusente(t *testing.T) {
	a, err := Cargar(filepath.Join(t.TempDir(), "no-existe.json"))
	if err != nil {
		t.Fatalf("un fichero ausente no es un error: %v", err)
	}
	if filas := a.Filas(); len(filas) != 0 {
		t.Errorf("Filas = %+v, se esperaba un almacén vacío", filas)
	}
}

func TestFicheroCorrupto(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "lauds-tiempo.json")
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
}

func TestFilasDevuelveCopia(t *testing.T) {
	a := nueva(t)
	if err := a.Sumar("ana", time.Unix(1700000000, 0), 10); err != nil {
		t.Fatalf("Sumar falló: %v", err)
	}
	filas := a.Filas()
	filas[0].Segundos = 999
	if otra := a.Filas(); otra[0].Segundos != 10 {
		t.Errorf("Filas devolvió la fila de dentro: %+v", otra)
	}
}

func TestErrorEscrituraNoCambiaMemoria(t *testing.T) {
	dir := t.TempDir()
	ruta := filepath.Join(dir, "lauds-tiempo.json")
	a, err := Cargar(ruta)
	if err != nil {
		t.Fatalf("Cargar falló: %v", err)
	}
	if err := a.Sumar("ana", time.Unix(1700000000, 0), 10); err != nil {
		t.Fatalf("Sumar falló: %v", err)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatalf("no se pudo borrar el directorio: %v", err)
	}
	if err := a.Sumar("ana", time.Unix(1700000000, 0), 20); err == nil {
		t.Fatal("con el directorio borrado, Sumar debería fallar")
	}
	filas := a.Filas()
	if len(filas) != 1 || filas[0].Segundos != 10 {
		t.Errorf("Filas = %+v, la memoria no debía cambiar", filas)
	}
}
