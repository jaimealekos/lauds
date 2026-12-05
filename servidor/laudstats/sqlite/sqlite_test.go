package sqlite

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

// varAyudante activa el programa auxiliar que ejecutarSqlite lanza en las
// pruebas del proceso real.
const varAyudante = "LAUDS_SQLITE_AYUDANTE"

// procesoDe devuelve una función de arranque falsa sobre la salida dada; el
// proceso no falla y no escribe en stderr.
func procesoDe(salida string) func(context.Context, string, ...string) (*Proceso, error) {
	return func(context.Context, string, ...string) (*Proceso, error) {
		return &Proceso{
			Salida:  io.NopCloser(strings.NewReader(salida)),
			Esperar: func() error { return nil },
			Error:   func() string { return "" },
		}, nil
	}
}

func TestNuevoUsaSqlite3PorDefecto(t *testing.T) {
	var recibido []string
	e := Nuevo("")
	e.ejecutar = func(_ context.Context, ejecutable string, args ...string) (*Proceso, error) {
		recibido = append([]string{ejecutable}, args...)
		return procesoDe("[]")(context.Background(), ejecutable)
	}
	if _, err := e.Filas(context.Background(), "b.db", "SELECT 1"); err != nil {
		t.Fatalf("error = %v; se esperaba nil", err)
	}
	esperado := []string{"sqlite3", "-readonly", "-json", "b.db", "SELECT 1"}
	if !reflect.DeepEqual(recibido, esperado) {
		t.Fatalf("argumentos = %q; se esperaba %q", recibido, esperado)
	}
}

func TestNuevoRespetaElEjecutable(t *testing.T) {
	var recibido string
	e := Nuevo("/usr/bin/sqlite3")
	e.ejecutar = func(_ context.Context, ejecutable string, _ ...string) (*Proceso, error) {
		recibido = ejecutable
		return procesoDe("[]")(context.Background(), ejecutable)
	}
	if _, err := e.Filas(context.Background(), "b.db", "SELECT 1"); err != nil {
		t.Fatalf("error = %v; se esperaba nil", err)
	}
	if recibido != "/usr/bin/sqlite3" {
		t.Fatalf("ejecutable = %q; se esperaba «/usr/bin/sqlite3»", recibido)
	}
}

func TestAnalizaFilas(t *testing.T) {
	e := Nuevo("")
	e.ejecutar = procesoDe(`[{"a":1,"b":"x","c":null},{"a":-2,"b":"","c":2.5}]`)
	filas, err := e.Filas(context.Background(), "b.db", "SELECT 1")
	if err != nil {
		t.Fatalf("error = %v; se esperaba nil", err)
	}
	if len(filas) != 2 {
		t.Fatalf("filas = %d; se esperaban 2", len(filas))
	}
	if v, ok := Entero(filas[0], "a"); !ok || v != 1 {
		t.Fatalf("Entero(f0,a) = (%d,%v); se esperaba (1,true)", v, ok)
	}
	if v, ok := Texto(filas[0], "b"); !ok || v != "x" {
		t.Fatalf("Texto(f0,b) = (%q,%v); se esperaba (\"x\",true)", v, ok)
	}
	if _, ok := Entero(filas[0], "c"); ok {
		t.Fatal("Entero(f0,c) debía ser false con un nulo")
	}
	if v, ok := Entero(filas[1], "a"); !ok || v != -2 {
		t.Fatalf("Entero(f1,a) = (%d,%v); se esperaba (-2,true)", v, ok)
	}
	if v, ok := Texto(filas[1], "b"); !ok || v != "" {
		t.Fatalf("Texto(f1,b) = (%q,%v); se esperaba (\"\",true)", v, ok)
	}
	if v, ok := Real(filas[1], "c"); !ok || v != 2.5 {
		t.Fatalf("Real(f1,c) = (%v,%v); se esperaba (2.5,true)", v, ok)
	}
}

func TestEnteroCasos(t *testing.T) {
	casos := []struct {
		nombre   string
		fila     Fila
		esperado int64
		ok       bool
	}{
		{"entero", Fila{"n": json.Number("2")}, 2, true},
		{"decimal exacto", Fila{"n": json.Number("2.0")}, 2, true},
		{"fraccionario", Fila{"n": json.Number("2.5")}, 0, false},
		{"texto no numérico", Fila{"n": json.Number("abc")}, 0, false},
		{"vacío", Fila{"n": json.Number("")}, 0, false},
		{"fuera de rango", Fila{"n": json.Number("99999999999999999999")}, 0, false},
		{"clave ausente", Fila{}, 0, false},
		{"nulo", Fila{"n": nil}, 0, false},
		{"float64 entero", Fila{"n": float64(2)}, 2, true},
		{"float64 fraccionario", Fila{"n": float64(2.5)}, 0, false},
		{"texto string", Fila{"n": "2"}, 0, false},
		{"booleano", Fila{"n": true}, 0, false},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			v, ok := Entero(caso.fila, "n")
			if v != caso.esperado || ok != caso.ok {
				t.Fatalf("Entero = (%d,%v); se esperaba (%d,%v)", v, ok, caso.esperado, caso.ok)
			}
		})
	}
}

func TestTextoCasos(t *testing.T) {
	fila := Fila{"b": "x", "vacio": "", "nulo": nil, "num": json.Number("1")}
	casos := []struct {
		clave    string
		esperado string
		ok       bool
	}{
		{"b", "x", true},
		{"vacio", "", true},
		{"nulo", "", false},
		{"num", "", false},
		{"ausente", "", false},
	}
	for _, caso := range casos {
		v, ok := Texto(fila, caso.clave)
		if v != caso.esperado || ok != caso.ok {
			t.Fatalf("Texto(%q) = (%q,%v); se esperaba (%q,%v)", caso.clave, v, ok, caso.esperado, caso.ok)
		}
	}
}

func TestRealCasos(t *testing.T) {
	fila := Fila{"num": json.Number("2.5"), "f": float64(1.25), "texto": "2.5", "nulo": nil}
	casos := []struct {
		clave    string
		esperado float64
		ok       bool
	}{
		{"num", 2.5, true},
		{"f", 1.25, true},
		{"texto", 0, false},
		{"nulo", 0, false},
		{"ausente", 0, false},
	}
	for _, caso := range casos {
		v, ok := Real(fila, caso.clave)
		if v != caso.esperado || ok != caso.ok {
			t.Fatalf("Real(%q) = (%v,%v); se esperaba (%v,%v)", caso.clave, v, ok, caso.esperado, caso.ok)
		}
	}
}

func TestSalidaVaciaNoEsNil(t *testing.T) {
	for _, salida := range []string{"", "\n  \t"} {
		e := Nuevo("")
		e.ejecutar = procesoDe(salida)
		filas, err := e.Filas(context.Background(), "b.db", "SELECT 1")
		if err != nil {
			t.Fatalf("salida %q: error = %v; se esperaba nil", salida, err)
		}
		if filas == nil {
			t.Fatalf("salida %q: filas = nil; se esperaba una lista vacía", salida)
		}
		if len(filas) != 0 {
			t.Fatalf("salida %q: filas = %d; se esperaban 0", salida, len(filas))
		}
	}
}

func TestListaVacia(t *testing.T) {
	e := Nuevo("")
	e.ejecutar = procesoDe("[]")
	filas, err := e.Filas(context.Background(), "b.db", "SELECT 1")
	if err != nil {
		t.Fatalf("error = %v; se esperaba nil", err)
	}
	if filas == nil || len(filas) != 0 {
		t.Fatalf("filas = %v; se esperaba una lista vacía", filas)
	}
}

func TestSalidaInesperada(t *testing.T) {
	for _, salida := range []string{"no es json", `{"a":1}`, `[1,2]`} {
		e := Nuevo("")
		e.ejecutar = procesoDe(salida)
		filas, err := e.Filas(context.Background(), "b.db", "SELECT 1")
		if err == nil || !strings.Contains(err.Error(), "salida de sqlite3 inesperada") {
			t.Fatalf("salida %q: error = %v; se esperaba «salida de sqlite3 inesperada»", salida, err)
		}
		if filas != nil {
			t.Fatalf("salida %q: filas = %v; se esperaba nil", salida, filas)
		}
	}
}

func TestPlazoAgotado(t *testing.T) {
	e := NuevoConPlazo("sqlite3", 50*time.Millisecond)
	e.ejecutar = func(ctx context.Context, _ string, _ ...string) (*Proceso, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	_, err := e.Filas(context.Background(), "b.db", "SELECT 1")
	if err == nil || err.Error() != "sqlite3 no respondió en 50ms" {
		t.Fatalf("error = %v; se esperaba «sqlite3 no respondió en 50ms»", err)
	}
}

func TestContextoDeFueraCancelado(t *testing.T) {
	e := NuevoConPlazo("sqlite3", 10*time.Second)
	e.ejecutar = func(ctx context.Context, _ string, _ ...string) (*Proceso, error) {
		<-ctx.Done()
		// Un error distinto de context.Canceled: si Filas no lo traduce,
		// la prueba se pone roja aunque el error venga de la cancelación.
		return nil, errors.New("signal: killed")
	}
	ctx, cancelar := context.WithCancel(context.Background())
	defer cancelar()
	time.AfterFunc(20*time.Millisecond, cancelar)
	_, err := e.Filas(ctx, "b.db", "SELECT 1")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v; se esperaba context.Canceled", err)
	}
}

func TestProgramaInexistente(t *testing.T) {
	e := Nuevo("sqlite3-que-no-existe")
	filas, err := e.Filas(context.Background(), "b.db", "SELECT 1")
	if err == nil || !strings.Contains(err.Error(), "sqlite3-que-no-existe") {
		t.Fatalf("error = %v; se esperaba que nombrara el programa", err)
	}
	if filas != nil {
		t.Fatalf("filas = %v; se esperaba nil", filas)
	}
}

func TestLecturaEnStreaming(t *testing.T) {
	pr, pw := io.Pipe()
	primerTrozo := make(chan struct{})
	permiso := make(chan struct{})

	go func() {
		// io.Pipe no tiene búfer: esta escritura no vuelve hasta que Filas la
		// lee, así que close(primerTrozo) prueba que ya está consumiendo.
		if _, err := pw.Write([]byte(`[{"a":1},`)); err != nil {
			return
		}
		close(primerTrozo)
		<-permiso
		pw.Write([]byte(`{"a":2}]`))
		pw.Close()
	}()

	e := Nuevo("")
	e.ejecutar = func(context.Context, string, ...string) (*Proceso, error) {
		return &Proceso{
			Salida:  pr,
			Esperar: func() error { return nil },
			Error:   func() string { return "" },
		}, nil
	}

	listo := make(chan struct{})
	var filas []Fila
	var err error
	go func() {
		filas, err = e.Filas(context.Background(), "b.db", "SELECT 1")
		close(listo)
	}()

	select {
	case <-primerTrozo:
	case <-time.After(2 * time.Second):
		t.Fatal("Filas no empezó a leer antes de que el productor escribiera el resto")
	}
	close(permiso)
	select {
	case <-listo:
	case <-time.After(2 * time.Second):
		t.Fatal("Filas no terminó con la salida en trozos")
	}
	if err != nil {
		t.Fatalf("error = %v; se esperaba nil", err)
	}
	if len(filas) != 2 {
		t.Fatalf("filas = %d; se esperaban 2", len(filas))
	}
	if v, ok := Entero(filas[0], "a"); !ok || v != 1 {
		t.Fatalf("Entero(f0,a) = (%d,%v); se esperaba (1,true)", v, ok)
	}
	if v, ok := Entero(filas[1], "a"); !ok || v != 2 {
		t.Fatalf("Entero(f1,a) = (%d,%v); se esperaba (2,true)", v, ok)
	}
}

// TestAyudanteSqlite es el programa auxiliar de las pruebas del proceso real:
// escribe en stderr y sale con código 1 cuando la variable lo pide.
func TestAyudanteSqlite(t *testing.T) {
	if os.Getenv(varAyudante) != "error" {
		t.Skip("programa auxiliar de las pruebas de ejecutarSqlite")
	}
	fmt.Fprint(os.Stderr, "\n  Error: prueba  \nsegunda\n")
	os.Exit(1)
}

func TestErrorRealDeStderr(t *testing.T) {
	t.Setenv(varAyudante, "error")
	e := Nuevo("")
	// El proceso real se arranca una vez y Filas lo consume con un ejecutar
	// falso: se comprueba el error de stderr tal como sale de sqlite3.
	e.ejecutar = func(context.Context, string, ...string) (*Proceso, error) {
		return ejecutarSqlite(context.Background(), os.Args[0], "-test.run=^TestAyudanteSqlite$")
	}
	_, err := e.Filas(context.Background(), "b.db", "SELECT 1")
	if err == nil || err.Error() != "Error: prueba" {
		t.Fatalf("error = %v; se esperaba «Error: prueba»", err)
	}
}
