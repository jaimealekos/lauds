package historial

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/fallo"
)

// zona es la zona fija de las pruebas; los relojes inyectados la llevan.
var zona = time.FixedZone("prueba", 2*60*60)

// relojFijo devuelve un reloj que siempre da el mismo momento.
func relojFijo(momento time.Time) func() time.Time {
	return func() time.Time { return momento }
}

// esFallo comprueba que el error es un *fallo.Error con el estado y el mensaje
// indicados.
func esFallo(t *testing.T, err error, estado int, mensaje string) {
	t.Helper()
	var f *fallo.Error
	if !errors.As(err, &f) {
		t.Fatalf("err = %v, se esperaba *fallo.Error", err)
	}
	if f.Estado != estado || f.Mensaje != mensaje {
		t.Fatalf("fallo = %d %q, se esperaba %d %q", f.Estado, f.Mensaje, estado, mensaje)
	}
}

// TestAnotarDeduplica cubre el criterio 1: dos títulos iguales seguidos dejan
// una línea; distintos dejan dos.
func TestAnotarDeduplica(t *testing.T) {
	carpeta := t.TempDir()
	momento := time.Date(2026, 10, 6, 10, 0, 0, 0, zona)
	h, err := NuevoHistorial(carpeta, relojFijo(momento))
	if err != nil {
		t.Fatalf("NuevoHistorial devolvió error: %v", err)
	}

	base := Entrada{Hora: momento.Unix(), Emisora: "e1", Nombre: "Radio", Titulo: "Canción A"}
	if err := h.Anotar(base); err != nil {
		t.Fatalf("Anotar devolvió error: %v", err)
	}
	repetida := base
	repetida.Titulo = "  canción a "
	if err := h.Anotar(repetida); err != nil {
		t.Fatalf("Anotar repetido devolvió error: %v", err)
	}
	entradas, err := h.Dia("2026-10-06")
	if err != nil {
		t.Fatalf("Dia devolvió error: %v", err)
	}
	if len(entradas) != 1 {
		t.Fatalf("entradas = %d, se esperaba 1", len(entradas))
	}

	otra := base
	otra.Titulo = "Canción B"
	if err := h.Anotar(otra); err != nil {
		t.Fatalf("Anotar distinta devolvió error: %v", err)
	}
	entradas, _ = h.Dia("2026-10-06")
	if len(entradas) != 2 {
		t.Fatalf("entradas = %d, se esperaba 2", len(entradas))
	}
}

// TestAnotarVacioNoAnota comprueba que un título en blanco no escribe nada.
func TestAnotarVacioNoAnota(t *testing.T) {
	carpeta := t.TempDir()
	momento := time.Date(2026, 10, 6, 10, 0, 0, 0, zona)
	h, _ := NuevoHistorial(carpeta, relojFijo(momento))
	if err := h.Anotar(Entrada{Hora: momento.Unix(), Emisora: "e", Titulo: "   "}); err != nil {
		t.Fatalf("Anotar devolvió error: %v", err)
	}
	entradas, _ := h.Dia("2026-10-06")
	if len(entradas) != 0 {
		t.Fatalf("entradas = %d, se esperaba 0", len(entradas))
	}
}

// TestAnotarCruzaMedianoche cubre el criterio 2: dos anotaciones a cada lado de
// la medianoche local van a ficheros distintos y Dias va de nuevo a viejo.
func TestAnotarCruzaMedianoche(t *testing.T) {
	carpeta := t.TempDir()
	antes := time.Date(2026, 10, 6, 23, 59, 59, 0, zona)
	despues := time.Date(2026, 10, 7, 0, 0, 1, 0, zona)
	h, err := NuevoHistorial(carpeta, relojFijo(despues))
	if err != nil {
		t.Fatalf("NuevoHistorial devolvió error: %v", err)
	}
	if err := h.Anotar(Entrada{Hora: antes.Unix(), Emisora: "e1", Titulo: "A"}); err != nil {
		t.Fatalf("Anotar A devolvió error: %v", err)
	}
	if err := h.Anotar(Entrada{Hora: despues.Unix(), Emisora: "e2", Titulo: "B"}); err != nil {
		t.Fatalf("Anotar B devolvió error: %v", err)
	}

	for _, dia := range []string{"2026-10-06", "2026-10-07"} {
		if _, err := os.Stat(filepath.Join(carpeta, dia+".jsonl")); err != nil {
			t.Fatalf("no existe el fichero de %s: %v", dia, err)
		}
	}
	dias, err := h.Dias()
	if err != nil {
		t.Fatalf("Dias devolvió error: %v", err)
	}
	if strings.Join(dias, ",") != "2026-10-07,2026-10-06" {
		t.Fatalf("Dias = %v, se esperaba [2026-10-07 2026-10-06]", dias)
	}
}

// TestDiasIgnoraNombresRaros comprueba que solo cuentan los ficheros con el
// nombre exacto AAAA-MM-DD.jsonl.
func TestDiasIgnoraNombresRaros(t *testing.T) {
	carpeta := t.TempDir()
	for _, nombre := range []string{"2026-10-06.jsonl", "notas.txt", "2026-13-40.jsonl", "2026-10-05.jsonl.bak"} {
		if err := os.WriteFile(filepath.Join(carpeta, nombre), []byte(""), 0o644); err != nil {
			t.Fatalf("no se pudo preparar %s: %v", nombre, err)
		}
	}
	h, _ := NuevoHistorial(carpeta, relojFijo(time.Date(2026, 10, 6, 12, 0, 0, 0, zona)))
	dias, err := h.Dias()
	if err != nil {
		t.Fatalf("Dias devolvió error: %v", err)
	}
	if strings.Join(dias, ",") != "2026-10-06" {
		t.Fatalf("Dias = %v, se esperaba [2026-10-06]", dias)
	}
}

// TestDiaOrdenaYSaltaCorruptas cubre el criterio 3: orden nuevo→viejo, línea
// corrupta saltada, formato inválido 400 y día sin fichero vacío.
func TestDiaOrdenaYSaltaCorruptas(t *testing.T) {
	carpeta := t.TempDir()
	contenido := `{"h":100,"e":"a","n":"N","t":"vieja"}` + "\n" +
		"{esto no es json}\n" +
		`{"h":300,"e":"a","n":"N","t":"nueva"}` + "\n"
	if err := os.WriteFile(filepath.Join(carpeta, "2026-10-06.jsonl"), []byte(contenido), 0o644); err != nil {
		t.Fatalf("no se pudo preparar el fichero: %v", err)
	}
	h, _ := NuevoHistorial(carpeta, relojFijo(time.Date(2026, 10, 6, 12, 0, 0, 0, zona)))

	entradas, err := h.Dia("2026-10-06")
	if err != nil {
		t.Fatalf("Dia devolvió error: %v", err)
	}
	if len(entradas) != 2 || entradas[0].Hora != 300 || entradas[1].Hora != 100 {
		t.Fatalf("entradas = %+v, se esperaban 2 ordenadas por hora desc", entradas)
	}

	if _, err := h.Dia("06/10/2026"); err == nil {
		t.Fatal("Dia con formato inválido: se esperaba error")
	} else {
		esFallo(t, err, 400, "El día tiene que ir como AAAA-MM-DD")
	}

	vacio, err := h.Dia("2020-01-01")
	if err != nil {
		t.Fatalf("Dia sin fichero devolvió error: %v", err)
	}
	if len(vacio) != 0 {
		t.Fatalf("Dia sin fichero = %v, se esperaba vacío", vacio)
	}
}

// TestUltimosTrasReiniciar cubre el criterio 4: un Historial nuevo recupera de
// disco las entradas de hoy y ayer para Ultimos.
func TestUltimosTrasReiniciar(t *testing.T) {
	carpeta := t.TempDir()
	loc := zona
	momento := time.Date(2026, 10, 7, 12, 0, 0, 0, loc)
	reloj := relojFijo(momento)
	h, _ := NuevoHistorial(carpeta, reloj)
	ayer := time.Date(2026, 10, 6, 23, 0, 0, 0, loc)
	hoy := time.Date(2026, 10, 7, 1, 0, 0, 0, loc)
	if err := h.Anotar(Entrada{Hora: ayer.Unix(), Emisora: "e", Titulo: "Ayer"}); err != nil {
		t.Fatalf("Anotar ayer devolvió error: %v", err)
	}
	if err := h.Anotar(Entrada{Hora: hoy.Unix(), Emisora: "e", Titulo: "Hoy"}); err != nil {
		t.Fatalf("Anotar hoy devolvió error: %v", err)
	}

	otro, err := NuevoHistorial(carpeta, reloj)
	if err != nil {
		t.Fatalf("NuevoHistorial devolvió error: %v", err)
	}
	ultimos := otro.Ultimos("e", 5)
	if len(ultimos) != 2 || ultimos[0].Titulo != "Hoy" || ultimos[1].Titulo != "Ayer" {
		t.Fatalf("Ultimos = %+v, se esperaba Hoy y luego Ayer", ultimos)
	}
}

// TestUltimosTopeYCopia comprueba el tope de 50 en memoria, que n se recorta y
// que la lista devuelta es una copia.
func TestUltimosTopeYCopia(t *testing.T) {
	carpeta := t.TempDir()
	momento := time.Date(2026, 10, 6, 12, 0, 0, 0, zona)
	h, _ := NuevoHistorial(carpeta, relojFijo(momento))
	for i := 0; i < 60; i++ {
		e := Entrada{Hora: momento.Unix() + int64(i), Emisora: "e", Titulo: fmt.Sprintf("T%d", i)}
		if err := h.Anotar(e); err != nil {
			t.Fatalf("Anotar %d devolvió error: %v", i, err)
		}
	}
	if n := len(h.Ultimos("e", 100)); n != 50 {
		t.Fatalf("Ultimos(e,100) = %d entradas, se esperaban 50", n)
	}
	if n := len(h.Ultimos("e", 0)); n != 0 {
		t.Fatalf("Ultimos(e,0) = %d entradas, se esperaban 0", n)
	}
	copia := h.Ultimos("e", 1)
	copia[0].Titulo = "mutado"
	if h.Ultimos("e", 1)[0].Titulo == "mutado" {
		t.Fatal("Ultimos devolvió la lista interna, no una copia")
	}
}

// TestPodar cubre el criterio 5: Podar(3) borra solo el día estrictamente
// anterior al límite.
func TestPodar(t *testing.T) {
	carpeta := t.TempDir()
	hoy := time.Date(2026, 10, 6, 12, 0, 0, 0, zona)
	h, _ := NuevoHistorial(carpeta, relojFijo(hoy))
	for _, atras := range []int{0, 2, 3} {
		dia := hoy.AddDate(0, 0, -atras).Format("2006-01-02")
		if err := os.WriteFile(filepath.Join(carpeta, dia+".jsonl"), []byte("{}\n"), 0o644); err != nil {
			t.Fatalf("no se pudo preparar %s: %v", dia, err)
		}
	}
	if err := os.WriteFile(filepath.Join(carpeta, "notas.txt"), []byte("x"), 0o644); err != nil {
		t.Fatalf("no se pudo preparar notas.txt: %v", err)
	}

	if err := h.Podar(3); err != nil {
		t.Fatalf("Podar devolvió error: %v", err)
	}
	for _, atras := range []int{0, 2} {
		dia := hoy.AddDate(0, 0, -atras).Format("2006-01-02")
		if _, err := os.Stat(filepath.Join(carpeta, dia+".jsonl")); err != nil {
			t.Errorf("no se encontró %s: %v", dia, err)
		}
	}
	borrado := hoy.AddDate(0, 0, -3).Format("2006-01-02")
	if _, err := os.Stat(filepath.Join(carpeta, borrado+".jsonl")); !errors.Is(err, os.ErrNotExist) {
		t.Error("el fichero de hace 3 días debería haberse borrado")
	}
	if _, err := os.Stat(filepath.Join(carpeta, "notas.txt")); err != nil {
		t.Errorf("notas.txt no debería borrarse: %v", err)
	}
	if err := h.Podar(0); err != nil {
		t.Errorf("Podar(0) devolvió error: %v", err)
	}
}

// TestHistorialConcurrencia lanza varias gorrutinas anotando y leyendo a la vez
// para comprobar que no hay carreras ni pánico.
func TestHistorialConcurrencia(t *testing.T) {
	carpeta := t.TempDir()
	momento := time.Date(2026, 10, 6, 12, 0, 0, 0, zona)
	h, _ := NuevoHistorial(carpeta, relojFijo(momento))

	var grupo sync.WaitGroup
	for i := 0; i < 10; i++ {
		grupo.Add(1)
		go func(i int) {
			defer grupo.Done()
			for j := 0; j < 10; j++ {
				e := Entrada{Hora: momento.Unix() + int64(j), Emisora: "e", Titulo: fmt.Sprintf("T%d-%d", i, j)}
				h.Anotar(e)
				h.Ultimos("e", 5)
			}
		}(i)
	}
	grupo.Wait()

	entradas, err := h.Dia("2026-10-06")
	if err != nil {
		t.Fatalf("Dia devolvió error: %v", err)
	}
	if len(entradas) == 0 {
		t.Fatal("no se anotó ninguna entrada")
	}
}

// D6: el fichero de un día deja de crecer al llegar al tope; el día siguiente se
// anota con normalidad.
func TestAnotarRespetaTopeDelDia(t *testing.T) {
	carpeta := t.TempDir()
	momento := time.Date(2026, 1, 2, 12, 0, 0, 0, zona)
	h, err := NuevoHistorial(carpeta, relojFijo(momento))
	if err != nil {
		t.Fatal(err)
	}
	ruta := filepath.Join(carpeta, "2026-01-02.jsonl")
	fichero, err := os.Create(ruta)
	if err != nil {
		t.Fatal(err)
	}
	if err := fichero.Truncate(topeDiaBytes); err != nil {
		t.Fatal(err)
	}
	fichero.Close()

	if err := h.Anotar(Entrada{Hora: momento.Unix(), Emisora: "e", Titulo: "x"}); err != nil {
		t.Fatalf("Anotar: %v", err)
	}
	if info, err := os.Stat(ruta); err != nil || info.Size() != topeDiaBytes {
		t.Fatalf("el fichero del día creció: %v %v", info.Size(), err)
	}
	if got := h.Ultimos("e", 1); len(got) != 0 {
		t.Errorf("Ultimos = %+v, quería vacío", got)
	}

	if err := h.Anotar(Entrada{Hora: momento.AddDate(0, 0, 1).Unix(), Emisora: "e", Titulo: "x"}); err != nil {
		t.Fatalf("Anotar: %v", err)
	}
	if _, err := os.Stat(filepath.Join(carpeta, "2026-01-03.jsonl")); err != nil {
		t.Errorf("el día siguiente no se anotó: %v", err)
	}
}
