package historial

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"
)

// TestSumarReparteMedianoche cubre el criterio 8: el intervalo se corta a
// medianoche y cada tramo se redondea hacia abajo. Además guarda el nombre.
func TestSumarReparteMedianoche(t *testing.T) {
	carpeta := t.TempDir()
	ruta := filepath.Join(carpeta, "tiempo.json")
	tiempos, aviso, err := CargarTiempo(ruta)
	if err != nil {
		t.Fatalf("CargarTiempo: %v", err)
	}
	if aviso != "" {
		t.Fatalf("aviso = %q, se esperaba vacío", aviso)
	}

	desde := time.Date(2026, 10, 6, 23, 59, 30, 0, zona)
	hasta := time.Date(2026, 10, 7, 0, 0, 45, 0, zona)
	if err := tiempos.Sumar("e", "Emisora E", desde, hasta); err != nil {
		t.Fatalf("Sumar devolvió error: %v", err)
	}

	filas, err := tiempos.Periodo("", "")
	if err != nil {
		t.Fatalf("Periodo devolvió error: %v", err)
	}
	esperado := []Fila{
		{Dia: "2026-10-06", Emisora: "e", Nombre: "Emisora E", Segundos: 30},
		{Dia: "2026-10-07", Emisora: "e", Nombre: "Emisora E", Segundos: 45},
	}
	if !reflect.DeepEqual(filas, esperado) {
		t.Fatalf("filas = %+v, se esperaba %+v", filas, esperado)
	}

	otro, aviso, err := CargarTiempo(ruta)
	if err != nil {
		t.Fatalf("CargarTiempo: %v", err)
	}
	if aviso != "" {
		t.Fatalf("aviso al recargar = %q", aviso)
	}
	if recargadas, _ := otro.Periodo("", ""); !reflect.DeepEqual(recargadas, esperado) {
		t.Fatalf("tras recargar = %+v, se esperaba %+v", recargadas, esperado)
	}
}

// TestSumarVacioOAlReves comprueba que los intervalos vacíos o invertidos no
// escriben nada.
func TestSumarVacioOAlReves(t *testing.T) {
	carpeta := t.TempDir()
	ruta := filepath.Join(carpeta, "tiempo.json")
	tiempos, _, _ := CargarTiempo(ruta)

	desde := time.Date(2026, 10, 6, 10, 0, 0, 0, zona)
	hasta := time.Date(2026, 10, 6, 11, 0, 0, 0, zona)
	if err := tiempos.Sumar("e", "E", hasta, desde); err != nil {
		t.Fatalf("Sumar al revés devolvió error: %v", err)
	}
	if err := tiempos.Sumar("e", "E", desde, desde); err != nil {
		t.Fatalf("Sumar vacío devolvió error: %v", err)
	}
	if _, err := os.Stat(ruta); !errors.Is(err, os.ErrNotExist) {
		t.Error("no debería haberse escrito el fichero")
	}
}

// TestSumarAcumula comprueba que dos tramos del mismo día se suman.
func TestSumarAcumula(t *testing.T) {
	carpeta := t.TempDir()
	tiempos, _, _ := CargarTiempo(filepath.Join(carpeta, "tiempo.json"))
	dia := time.Date(2026, 10, 6, 10, 0, 0, 0, zona)
	if err := tiempos.Sumar("e", "E", dia, dia.Add(time.Minute)); err != nil {
		t.Fatalf("Sumar devolvió error: %v", err)
	}
	if err := tiempos.Sumar("e", "E", dia, dia.Add(2*time.Minute)); err != nil {
		t.Fatalf("Sumar devolvió error: %v", err)
	}
	filas, _ := tiempos.Periodo("", "")
	if len(filas) != 1 || filas[0].Segundos != 180 {
		t.Fatalf("filas = %+v, se esperaba 180 s", filas)
	}
}

// TestSumarNoCambiaMemoriaSiFallaGuardado: si la escritura falla, el mapa en
// memoria se queda como estaba.
func TestSumarNoCambiaMemoriaSiFallaGuardado(t *testing.T) {
	carpeta := t.TempDir()
	ruta := filepath.Join(carpeta, "tiempo.json")
	tiempos, _, _ := CargarTiempo(ruta)
	dia := time.Date(2026, 10, 6, 10, 0, 0, 0, zona)
	if err := tiempos.Sumar("e", "E", dia, dia.Add(time.Minute)); err != nil {
		t.Fatalf("Sumar: %v", err)
	}
	antes, _ := tiempos.Periodo("", "")

	// Un directorio justo donde debería ir el fichero hace fallar el renombrado.
	bloqueada := filepath.Join(t.TempDir(), "bloqueada")
	if err := os.Mkdir(bloqueada, 0700); err != nil {
		t.Fatalf("no se pudo crear el directorio: %v", err)
	}
	tiempos.ruta = bloqueada

	otra := dia.Add(time.Hour)
	if err := tiempos.Sumar("e", "E", otra, otra.Add(time.Minute)); err == nil {
		t.Fatal("Sumar debía fallar con la ruta bloqueada")
	}
	despues, _ := tiempos.Periodo("", "")
	if !reflect.DeepEqual(antes, despues) {
		t.Fatalf("la memoria cambió tras un fallo de Sumar: %+v", despues)
	}
}

// TestSumarIntervaloDemasiadoLargo: más de 24 h devuelve error y no escribe
// nada; justo 24 h sí se admite.
func TestSumarIntervaloDemasiadoLargo(t *testing.T) {
	carpeta := t.TempDir()
	ruta := filepath.Join(carpeta, "tiempo.json")
	tiempos, _, _ := CargarTiempo(ruta)

	desde := time.Date(2026, 10, 6, 0, 0, 0, 0, zona)
	if err := tiempos.Sumar("e", "E", desde, desde.Add(maxIntervalo+time.Second)); err == nil {
		t.Fatal("Sumar con más de 24 h no devolvió error")
	}
	if filas, _ := tiempos.Periodo("", ""); len(filas) != 0 {
		t.Fatalf("filas = %+v, se esperaba vacío", filas)
	}
	if _, err := os.Stat(ruta); !errors.Is(err, os.ErrNotExist) {
		t.Error("no debería haberse escrito el fichero")
	}

	if err := tiempos.Sumar("e", "E", desde, desde.Add(maxIntervalo)); err != nil {
		t.Fatalf("Sumar con 24 h devolvió error: %v", err)
	}
}

// TestPeriodoDesempatePorEmisora: a igual día y segundos, orden por emisora.
func TestPeriodoDesempatePorEmisora(t *testing.T) {
	carpeta := t.TempDir()
	ruta := filepath.Join(carpeta, "tiempo.json")
	if err := os.WriteFile(ruta, []byte(`{"2026-10-01":{"c":10,"a":10,"b":10}}`), 0o600); err != nil {
		t.Fatalf("no se pudo preparar el fichero: %v", err)
	}
	tiempos, aviso, err := CargarTiempo(ruta)
	if err != nil {
		t.Fatalf("CargarTiempo: %v", err)
	}
	if aviso != "" {
		t.Fatalf("aviso = %q, se esperaba vacío", aviso)
	}

	filas, err := tiempos.Periodo("", "")
	if err != nil {
		t.Fatalf("Periodo devolvió error: %v", err)
	}
	emisoras := make([]string, 0, len(filas))
	for _, fila := range filas {
		emisoras = append(emisoras, fila.Emisora)
	}
	if !reflect.DeepEqual(emisoras, []string{"a", "b", "c"}) {
		t.Fatalf("emisoras = %v, se esperaba [a b c]", emisoras)
	}
}

// TestPeriodoFiltraYOrdena cubre el criterio 9: rango inclusivo y orden por día
// y luego segundos desc.
func TestPeriodoFiltraYOrdena(t *testing.T) {
	carpeta := t.TempDir()
	ruta := filepath.Join(carpeta, "tiempo.json")
	contenido := `{"2026-09-30":{"c":5},"2026-10-01":{"a":10,"b":30},"2026-10-02":{"a":20}}`
	if err := os.WriteFile(ruta, []byte(contenido), 0o600); err != nil {
		t.Fatalf("no se pudo preparar el fichero: %v", err)
	}
	tiempos, aviso, err := CargarTiempo(ruta)
	if err != nil {
		t.Fatalf("CargarTiempo: %v", err)
	}
	if aviso != "" {
		t.Fatalf("aviso = %q, se esperaba vacío", aviso)
	}

	filas, err := tiempos.Periodo("2026-10-01", "2026-10-02")
	if err != nil {
		t.Fatalf("Periodo devolvió error: %v", err)
	}
	esperado := []Fila{
		{Dia: "2026-10-01", Emisora: "b", Segundos: 30},
		{Dia: "2026-10-01", Emisora: "a", Segundos: 10},
		{Dia: "2026-10-02", Emisora: "a", Segundos: 20},
	}
	if !reflect.DeepEqual(filas, esperado) {
		t.Fatalf("filas = %+v, se esperaba %+v", filas, esperado)
	}

	todas, _ := tiempos.Periodo("", "")
	if len(todas) != 4 {
		t.Fatalf("Periodo sin límites = %d filas, se esperaban 4", len(todas))
	}
}

// TestPodarBorraAntiguos quita los días anteriores al límite y conserva los
// recientes; con dias < 1 no toca nada.
func TestPodarBorraAntiguos(t *testing.T) {
	carpeta := t.TempDir()
	ruta := filepath.Join(carpeta, "tiempo.json")
	contenido := `{"2026-10-06":{"a":10},"2026-10-04":{"a":10},"2026-10-03":{"a":10},"2026-10-01":{"a":10}}`
	if err := os.WriteFile(ruta, []byte(contenido), 0o600); err != nil {
		t.Fatalf("no se pudo preparar el fichero: %v", err)
	}
	tiempos, _, err := CargarTiempo(ruta)
	if err != nil {
		t.Fatalf("CargarTiempo: %v", err)
	}
	tiempos.ahora = relojFijo(time.Date(2026, 10, 6, 12, 0, 0, 0, zona))

	if err := tiempos.Podar(3); err != nil {
		t.Fatalf("Podar: %v", err)
	}
	quedan, _ := tiempos.Periodo("", "")
	dias := make([]string, 0, len(quedan))
	for _, fila := range quedan {
		dias = append(dias, fila.Dia)
	}
	if !reflect.DeepEqual(dias, []string{"2026-10-04", "2026-10-06"}) {
		t.Fatalf("días tras Podar(3) = %v", dias)
	}

	// Persistido.
	otro, _, _ := CargarTiempo(ruta)
	persistidos, _ := otro.Periodo("", "")
	if len(persistidos) != 2 {
		t.Fatalf("días persistidos = %+v, se esperaban 2", persistidos)
	}

	if err := tiempos.Podar(0); err != nil {
		t.Fatalf("Podar(0): %v", err)
	}
}

// TestCargarTiempoFormatoAntiguo admite el fichero viejo (número suelto) sin
// perder los segundos.
func TestCargarTiempoFormatoAntiguo(t *testing.T) {
	carpeta := t.TempDir()
	ruta := filepath.Join(carpeta, "tiempo.json")
	if err := os.WriteFile(ruta, []byte(`{"2026-10-01":{"a":10}}`), 0o600); err != nil {
		t.Fatalf("no se pudo preparar el fichero: %v", err)
	}
	tiempos, aviso, err := CargarTiempo(ruta)
	if err != nil {
		t.Fatalf("CargarTiempo: %v", err)
	}
	if aviso != "" {
		t.Fatalf("aviso = %q, se esperaba vacío", aviso)
	}
	filas, _ := tiempos.Periodo("", "")
	if len(filas) != 1 || filas[0].Segundos != 10 || filas[0].Nombre != "" {
		t.Fatalf("filas = %+v, se esperaba 10 s sin nombre", filas)
	}
}

// TestCargarTiempoCorrupto cubre el criterio 10: aviso, vacío y fichero
// apartado.
func TestCargarTiempoCorrupto(t *testing.T) {
	carpeta := t.TempDir()
	ruta := filepath.Join(carpeta, "tiempo.json")
	if err := os.WriteFile(ruta, []byte("[]"), 0o600); err != nil {
		t.Fatalf("no se pudo preparar el fichero: %v", err)
	}
	tiempos, aviso, err := CargarTiempo(ruta)
	if err != nil {
		t.Fatalf("CargarTiempo: %v", err)
	}
	if aviso == "" {
		t.Fatal("se esperaba un aviso")
	}
	if filas, _ := tiempos.Periodo("", ""); len(filas) != 0 {
		t.Fatalf("filas = %+v, se esperaba vacío", filas)
	}
	if _, err := os.Stat(ruta); !errors.Is(err, os.ErrNotExist) {
		t.Error("el fichero roto debería haberse apartado")
	}
	apartados, _ := filepath.Glob(filepath.Join(carpeta, "tiempo.json.roto-*"))
	if len(apartados) != 1 {
		t.Fatalf("apartados = %v, se esperaba 1", apartados)
	}
}

// TestCargarTiempoErrorLecturaNoAparta: un error de E/S del disco no aparta el
// fichero ni arranca vacío.
func TestCargarTiempoErrorLecturaNoAparta(t *testing.T) {
	carpeta := t.TempDir()
	ruta := filepath.Join(carpeta, "tiempo.json")
	if err := os.Mkdir(ruta, 0700); err != nil {
		t.Fatalf("no se pudo crear el directorio: %v", err)
	}
	tiempos, _, err := CargarTiempo(ruta)
	if err == nil {
		t.Fatal("CargarTiempo con error de E/S no devolvió error")
	}
	if tiempos != nil {
		t.Fatalf("CargarTiempo con error de E/S devolvió un objeto: %+v", tiempos)
	}
	if _, errStat := os.Stat(ruta); errStat != nil {
		t.Fatalf("el directorio original desapareció: %v", errStat)
	}
	apartados, _ := filepath.Glob(ruta + ".roto-*")
	if len(apartados) != 0 {
		t.Fatalf("no debería apartarse por un error de E/S: %v", apartados)
	}
}

// TestTiempoConcurrencia comprueba que Sumar y Periodo aguantan varias
// gorrutinas sin carreras.
func TestTiempoConcurrencia(t *testing.T) {
	carpeta := t.TempDir()
	tiempos, _, _ := CargarTiempo(filepath.Join(carpeta, "tiempo.json"))
	base := time.Date(2026, 10, 6, 0, 0, 0, 0, zona)

	var grupo sync.WaitGroup
	for i := 0; i < 10; i++ {
		grupo.Add(1)
		go func(i int) {
			defer grupo.Done()
			for j := 0; j < 10; j++ {
				desde := base.Add(time.Duration(i*100+j) * time.Minute)
				tiempos.Sumar(fmt.Sprintf("e%d", i), "E", desde, desde.Add(30*time.Second))
				tiempos.Periodo("", "")
			}
		}(i)
	}
	grupo.Wait()

	filas, _ := tiempos.Periodo("", "")
	if len(filas) == 0 {
		t.Fatal("no se sumó ningún tiempo")
	}
}
