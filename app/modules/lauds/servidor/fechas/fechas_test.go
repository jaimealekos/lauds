package fechas

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"lauds/modules/lauds/servidor/laudstats/sqlite"
	"lauds/modules/lauds/servidor/plexdb"
)

// consultadorFalso sustituye a plexdb: guarda las consultas y devuelve las
// filas o el error que le digan.
type consultadorFalso struct {
	mu          sync.Mutex
	filas       []sqlite.Fila
	err         error
	llamadas    int
	sqls        []string
	alConsultar func(ctx context.Context) error
}

func (c *consultadorFalso) Filas(ctx context.Context, sql string) ([]sqlite.Fila, error) {
	c.mu.Lock()
	c.llamadas++
	c.sqls = append(c.sqls, sql)
	c.mu.Unlock()
	if c.alConsultar != nil {
		if err := c.alConsultar(ctx); err != nil {
			return nil, err
		}
	}
	return c.filas, c.err
}

// capturarRegistro redirige el registro a un buffer y quita las banderas para
// poder comparar líneas exactas; lo restaura al terminar la prueba.
func capturarRegistro(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	log.SetOutput(&buf)
	log.SetFlags(0)
	t.Cleanup(func() {
		log.SetOutput(os.Stderr)
		log.SetFlags(log.LstdFlags)
	})
	return &buf
}

// vacio comprueba que el mapa no es nil y no trae nada.
func vacio(t *testing.T, m map[int64]int64) {
	t.Helper()
	if m == nil {
		t.Fatal("el mapa es nil; se esperaba uno vacío")
	}
	if len(m) != 0 {
		t.Fatalf("el mapa = %v; se esperaba vacío", m)
	}
}

func TestClaveSeNormaliza(t *testing.T) {
	capturarRegistro(t)
	f := &consultadorFalso{}
	l := Nuevo(f)
	l.DeAlta(context.Background(), "007")
	if len(f.sqls) != 1 || !strings.HasSuffix(f.sqls[0], "WHERE playlist_id = 7") {
		t.Fatalf("SQL = %q; se esperaba que acabara en «= 7»", f.sqls)
	}
}

func TestAnalizaFilas(t *testing.T) {
	capturarRegistro(t)
	f := &consultadorFalso{filas: []sqlite.Fila{
		{"id": json.Number("9009"), "created_at": json.Number("1788131911")},
		{"id": json.Number("9010"), "created_at": json.Number("1788131999")},
	}}
	l := Nuevo(f)
	got := l.DeAlta(context.Background(), "1")
	esperado := map[int64]int64{9009: 1788131911, 9010: 1788131999}
	if !reflect.DeepEqual(got, esperado) {
		t.Fatalf("mapa = %v; se esperaba %v", got, esperado)
	}
}

func TestFilasVaciasSeSaltan(t *testing.T) {
	capturarRegistro(t)
	f := &consultadorFalso{filas: []sqlite.Fila{
		{"id": json.Number("1"), "created_at": json.Number("100")},
		{"id": json.Number("2"), "created_at": nil},
		{"id": json.Number("3"), "created_at": json.Number("0")},
		{"id": json.Number("4")},
		{"id": nil, "created_at": json.Number("50")},
		{"id": json.Number("0"), "created_at": json.Number("70")},
		{"id": json.Number("6"), "created_at": json.Number("60")},
	}}
	l := Nuevo(f)
	got := l.DeAlta(context.Background(), "1")
	esperado := map[int64]int64{1: 100, 6: 60}
	if !reflect.DeepEqual(got, esperado) {
		t.Fatalf("mapa = %v; se esperaba %v", got, esperado)
	}
}

func TestSinFilasNoEsFallo(t *testing.T) {
	registro := capturarRegistro(t)
	f := &consultadorFalso{}
	l := Nuevo(f)
	vacio(t, l.DeAlta(context.Background(), "1"))
	if f.llamadas != 1 {
		t.Fatalf("llamadas = %d; se esperaba 1", f.llamadas)
	}
	if registro.Len() != 0 {
		t.Fatalf("registro = %q; se esperaba vacío", registro.String())
	}
	if l.roto.Load() {
		t.Fatal("el lector quedó roto sin filas")
	}
}

func TestClavesInvalidas(t *testing.T) {
	registro := capturarRegistro(t)
	f := &consultadorFalso{}
	l := Nuevo(f)
	claves := []string{"", "abc", "12a", "-1", "1.5", " 12", "１２", "1234567890123456789"}
	for _, clave := range claves {
		vacio(t, l.DeAlta(context.Background(), clave))
	}
	if f.llamadas != 0 {
		t.Fatalf("se consultó %d veces con claves inválidas; se esperaba 0", f.llamadas)
	}
	if l.roto.Load() {
		t.Fatal("el lector quedó roto con claves inválidas")
	}
	if registro.Len() != 0 {
		t.Fatalf("registro = %q; se esperaba vacío", registro.String())
	}
}

func TestFalloRegistraUnaVez(t *testing.T) {
	registro := capturarRegistro(t)
	f := &consultadorFalso{err: errors.New("Error: in prepare, no such table: play_queue_generators")}
	l := Nuevo(f)
	vacio(t, l.DeAlta(context.Background(), "1"))

	esperado := "[fechas] sin fechas de alta en playlists: " +
		"Error: in prepare, no such table: play_queue_generators\n"
	if registro.String() != esperado {
		t.Fatalf("registro = %q; se esperaba %q", registro.String(), esperado)
	}
	for i := 0; i < 3; i++ {
		vacio(t, l.DeAlta(context.Background(), "1"))
	}
	if f.llamadas != 1 {
		t.Fatalf("llamadas = %d; se esperaba una sola", f.llamadas)
	}
	if registro.String() != esperado {
		t.Fatalf("registro = %q; se esperaba %q", registro.String(), esperado)
	}
}

// ErrSinLectura no marca el lector como roto: la segunda llamada vuelve a
// consultar y no deja ningún aviso (plexdb ya lo dijo).
func TestErrSinLecturaNoRompe(t *testing.T) {
	registro := capturarRegistro(t)
	f := &consultadorFalso{err: fmt.Errorf("%w: falta el -wal", plexdb.ErrSinLectura)}
	l := Nuevo(f)
	vacio(t, l.DeAlta(context.Background(), "1"))
	if l.roto.Load() {
		t.Fatal("el lector quedó roto con ErrSinLectura")
	}
	if registro.Len() != 0 {
		t.Fatalf("registro = %q; se esperaba vacío", registro.String())
	}

	vacio(t, l.DeAlta(context.Background(), "1"))
	if f.llamadas != 2 {
		t.Fatalf("llamadas = %d; se esperaba que la segunda vez volviera a consultar", f.llamadas)
	}
}

func TestContextoDeFueraCanceladoNoEsFallo(t *testing.T) {
	registro := capturarRegistro(t)
	f := &consultadorFalso{}
	f.alConsultar = func(ctx context.Context) error {
		return ctx.Err()
	}
	l := Nuevo(f)
	ctx, cancelar := context.WithCancel(context.Background())
	cancelar()

	vacio(t, l.DeAlta(ctx, "1"))
	if l.roto.Load() {
		t.Fatal("el lector quedó roto al cancelarse el contexto de fuera")
	}
	if registro.Len() != 0 {
		t.Fatalf("registro = %q; se esperaba vacío", registro.String())
	}
}

func TestFalloConcurrenteRegistraUnaVez(t *testing.T) {
	registro := capturarRegistro(t)
	f := &consultadorFalso{err: errors.New("base rota")}
	var entrados atomic.Int32
	soltar := make(chan struct{})
	f.alConsultar = func(ctx context.Context) error {
		if entrados.Add(1) == 20 {
			close(soltar)
		}
		select {
		case <-soltar:
		case <-ctx.Done():
			return ctx.Err()
		}
		return nil
	}
	l := Nuevo(f)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			l.DeAlta(context.Background(), "7")
		}()
	}
	wg.Wait()

	lineas := strings.Split(strings.TrimSuffix(registro.String(), "\n"), "\n")
	if len(lineas) != 1 {
		t.Fatalf("líneas de registro = %d (%q); se esperaba una sola", len(lineas), registro.String())
	}
}
