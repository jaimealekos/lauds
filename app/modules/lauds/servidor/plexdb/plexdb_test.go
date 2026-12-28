package plexdb

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/laudstats/sqlite"
)

const (
	uidBase  = 50
	uidLauds = 1000
)

// consultadorFalso sustituye a sqlite.Ejecutor y cuenta llamadas. alLeer se
// ejecuta justo al ser llamado, para simular la carrera de Plex.
type consultadorFalso struct {
	filas    []sqlite.Fila
	err      error
	llamadas int
	alLeer   func()
}

func (c *consultadorFalso) Filas(_ context.Context, _, _ string) ([]sqlite.Fila, error) {
	c.llamadas++
	if c.alLeer != nil {
		c.alLeer()
	}
	return c.filas, c.err
}

// entorno es una base de Plex de mentira en un directorio temporal, con los
// dueños simulados por un mapa ruta -> uid.
type entorno struct {
	t           *testing.T
	dir         string
	base        string
	wal         string
	shm         string
	uids        map[string]int
	consultador *consultadorFalso
	registro    bytes.Buffer
	b           *Base
}

func nuevoEntorno(t *testing.T) *entorno {
	t.Helper()
	dir := t.TempDir()
	base := filepath.Join(dir, "plex.db")
	if err := os.WriteFile(base, []byte("base"), 0o600); err != nil {
		t.Fatalf("no se pudo crear la base: %v", err)
	}
	e := &entorno{
		t:           t,
		dir:         dir,
		base:        base,
		wal:         base + "-wal",
		shm:         base + "-shm",
		uids:        map[string]int{base: uidBase},
		consultador: &consultadorFalso{},
	}
	e.b = Nueva(e.consultador, base)
	e.b.dueno = e.dueno
	e.b.uidPropio = uidLauds
	e.b.ahora = func() time.Time { return time.Unix(1700000000, 0) }
	e.b.registrar = func(formato string, args ...any) {
		fmt.Fprintf(&e.registro, formato+"\n", args...)
	}
	return e
}

// dueno simula el uid: comprueba la existencia real del fichero y devuelve el
// uid del mapa (o el de la base si no se ha dicho otro).
func (e *entorno) dueno(ruta string) (int, error) {
	if _, err := os.Stat(ruta); err != nil {
		return 0, err
	}
	return e.uids[ruta], nil
}

// crear crea los ficheros indicados con el uid de la base.
func (e *entorno) crear(ficheros ...string) {
	e.t.Helper()
	for _, fichero := range ficheros {
		if err := os.WriteFile(fichero, []byte("x"), 0o600); err != nil {
			e.t.Fatalf("no se pudo crear %s: %v", fichero, err)
		}
		if _, ok := e.uids[fichero]; !ok {
			e.uids[fichero] = uidBase
		}
	}
}

// listar devuelve los nombres del directorio temporal.
func (e *entorno) listar() []string {
	e.t.Helper()
	entradas, err := os.ReadDir(e.dir)
	if err != nil {
		e.t.Fatalf("ReadDir: %v", err)
	}
	nombres := make([]string, 0, len(entradas))
	for _, entrada := range entradas {
		nombres = append(nombres, entrada.Name())
	}
	return nombres
}

// lineas cuenta las líneas no vacías del registro.
func (e *entorno) lineas() int {
	texto := strings.TrimSpace(e.registro.String())
	if texto == "" {
		return 0
	}
	return len(strings.Split(texto, "\n"))
}

// Criterio 1: sin -wal ni -shm no se lee, no se crea nada y el motivo es
// Plex parado.
func TestCerradaLimpiaNoLeeNiCreaFicheros(t *testing.T) {
	e := nuevoEntorno(t)
	antes := e.listar()

	_, err := e.b.Filas(context.Background(), "SELECT 1")
	if !errors.Is(err, ErrSinLectura) {
		t.Fatalf("error = %v; se esperaba ErrSinLectura", err)
	}
	if e.consultador.llamadas != 0 {
		t.Errorf("el consultador se llamó %d veces; se esperaba 0", e.consultador.llamadas)
	}
	if despues := e.listar(); !reflect.DeepEqual(antes, despues) {
		t.Errorf("el directorio pasó de %v a %v; no debía aparecer ningún fichero", antes, despues)
	}
	if est := e.b.Estado(); est.Motivo != MotivoPlexParado {
		t.Errorf("motivo = %q; se esperaba %q", est.Motivo, MotivoPlexParado)
	}
}

// Criterio 2: falta solo uno de los dos, igual que 1.
func TestFaltaUnFicheroNoLee(t *testing.T) {
	casos := []struct {
		nombre string
		crear  string
		falta  string
	}{
		{"falta-wal", "shm", "wal"},
		{"falta-shm", "wal", "shm"},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			e := nuevoEntorno(t)
			if caso.crear == "wal" {
				e.crear(e.wal)
			} else {
				e.crear(e.shm)
			}

			_, err := e.b.Filas(context.Background(), "SELECT 1")
			if !errors.Is(err, ErrSinLectura) {
				t.Fatalf("error = %v; se esperaba ErrSinLectura", err)
			}
			if e.consultador.llamadas != 0 {
				t.Errorf("el consultador se llamó %d veces; se esperaba 0", e.consultador.llamadas)
			}
			est := e.b.Estado()
			if est.Motivo != MotivoPlexParado {
				t.Errorf("motivo = %q; se esperaba %q", est.Motivo, MotivoPlexParado)
			}
			if !strings.Contains(est.Detalle, caso.falta) {
				t.Errorf("detalle = %q; se esperaba que nombrara %q", est.Detalle, caso.falta)
			}
		})
	}
}

// Criterio 3: con los dos ficheros y el mismo uid que la base, se lee.
func TestMismoDuenoLee(t *testing.T) {
	e := nuevoEntorno(t)
	e.crear(e.wal, e.shm)
	filas := []sqlite.Fila{{"x": "fila"}}
	e.consultador.filas = filas

	got, err := e.b.Filas(context.Background(), "SELECT x")
	if err != nil {
		t.Fatalf("error = %v; se esperaba nil", err)
	}
	if !reflect.DeepEqual(got, filas) {
		t.Errorf("filas = %v; se esperaban %v", got, filas)
	}
	if e.consultador.llamadas != 1 {
		t.Errorf("llamadas = %d; se esperaba 1", e.consultador.llamadas)
	}
	if est := e.b.Estado(); est.Pausa {
		t.Errorf("pausa = true con motivo %q; se esperaba leer", est.Motivo)
	}
}

// Criterio 4: un -wal o un -shm de otro uid no se lee y deja el aviso con el
// arreglo.
func TestDuenoAjenoNoLee(t *testing.T) {
	for _, nombre := range []string{"wal", "shm"} {
		t.Run(nombre, func(t *testing.T) {
			e := nuevoEntorno(t)
			e.crear(e.wal, e.shm)
			fichero := e.wal
			if nombre == "shm" {
				fichero = e.shm
			}
			e.uids[fichero] = uidBase + 1

			_, err := e.b.Filas(context.Background(), "SELECT 1")
			if !errors.Is(err, ErrSinLectura) {
				t.Fatalf("error = %v; se esperaba ErrSinLectura", err)
			}
			if e.consultador.llamadas != 0 {
				t.Errorf("el consultador se llamó %d veces; se esperaba 0", e.consultador.llamadas)
			}
			if est := e.b.Estado(); est.Motivo != MotivoDuenoAjeno {
				t.Errorf("motivo = %q; se esperaba %q", est.Motivo, MotivoDuenoAjeno)
			}
			registro := e.registro.String()
			for _, texto := range []string{"ERROR", "chown PlexMediaServer", "NO lo borres"} {
				if !strings.Contains(registro, texto) {
					t.Errorf("registro = %q; le falta %q", registro, texto)
				}
			}
		})
	}
}

// Criterio 5: la carrera (Plex se cierra entre la comprobación y la lectura)
// descarta las filas y no borra los ficheros.
func TestCarreraDescartaYNoBorra(t *testing.T) {
	e := nuevoEntorno(t)
	e.crear(e.wal, e.shm)
	e.consultador.filas = []sqlite.Fila{{"x": "fila"}}
	e.consultador.alLeer = func() {
		e.uids[e.wal] = uidLauds
	}

	_, err := e.b.Filas(context.Background(), "SELECT x")
	if !errors.Is(err, ErrSinLectura) {
		t.Fatalf("error = %v; se esperaba ErrSinLectura", err)
	}
	if est := e.b.Estado(); est.Motivo != MotivoCarrera {
		t.Errorf("motivo = %q; se esperaba %q", est.Motivo, MotivoCarrera)
	}
	if !strings.Contains(e.registro.String(), "ERROR") {
		t.Errorf("registro = %q; se esperaba un ERROR de carrera", e.registro.String())
	}
	for _, fichero := range []string{e.wal, e.shm} {
		if _, err := os.Stat(fichero); err != nil {
			t.Errorf("%s desapareció: %v", filepath.Base(fichero), err)
		}
	}
}

// Criterio 6: tras la carrera, la siguiente llamada ve dueño ajeno y no
// escribe otra línea de registro.
func TestTrasCarreraNoRepiteElError(t *testing.T) {
	e := nuevoEntorno(t)
	e.crear(e.wal, e.shm)
	e.consultador.alLeer = func() {
		e.uids[e.wal] = uidLauds
	}

	if _, err := e.b.Filas(context.Background(), "SELECT 1"); !errors.Is(err, ErrSinLectura) {
		t.Fatalf("primera llamada: error = %v; se esperaba ErrSinLectura", err)
	}
	lineas := e.lineas()

	_, err := e.b.Filas(context.Background(), "SELECT 1")
	if !errors.Is(err, ErrSinLectura) {
		t.Fatalf("segunda llamada: error = %v; se esperaba ErrSinLectura", err)
	}
	if est := e.b.Estado(); est.Motivo != MotivoDuenoAjeno {
		t.Errorf("motivo = %q; se esperaba %q", est.Motivo, MotivoDuenoAjeno)
	}
	if e.consultador.llamadas != 1 {
		t.Errorf("llamadas = %d; se esperaba 1", e.consultador.llamadas)
	}
	if ahora := e.lineas(); ahora != lineas {
		t.Errorf("líneas de registro = %d; se esperaban las %d de la carrera", ahora, lineas)
	}
}

// Criterio 7: una línea por cambio, no por ciclo.
func TestUnaLineaPorCambio(t *testing.T) {
	e := nuevoEntorno(t)
	for i := 0; i < 3; i++ {
		if _, err := e.b.Filas(context.Background(), "SELECT 1"); !errors.Is(err, ErrSinLectura) {
			t.Fatalf("llamada %d: error = %v; se esperaba ErrSinLectura", i, err)
		}
	}
	if lineas := e.lineas(); lineas != 1 {
		t.Fatalf("líneas con Plex parado = %d; se esperaba 1", lineas)
	}

	e.crear(e.wal, e.shm)
	if _, err := e.b.Filas(context.Background(), "SELECT 1"); err != nil {
		t.Fatalf("tras crear el WAL: %v", err)
	}
	if lineas := e.lineas(); lineas != 2 {
		t.Fatalf("líneas tras reanudar = %d; se esperaban 2", lineas)
	}
	if !strings.Contains(e.registro.String(), "reanudadas") {
		t.Errorf("registro = %q; se esperaba el aviso de reanudadas", e.registro.String())
	}

	if _, err := e.b.Filas(context.Background(), "SELECT 1"); err != nil {
		t.Fatalf("segunda lectura buena: %v", err)
	}
	if lineas := e.lineas(); lineas != 2 {
		t.Errorf("líneas tras otra lectura buena = %d; se esperaban 2", lineas)
	}
}

// Criterio 7: la primera lectura buena tras arrancar no escribe nada.
func TestPrimeraLecturaBuenaNoRegistra(t *testing.T) {
	e := nuevoEntorno(t)
	e.crear(e.wal, e.shm)

	if _, err := e.b.Filas(context.Background(), "SELECT 1"); err != nil {
		t.Fatalf("error = %v; se esperaba nil", err)
	}
	if lineas := e.lineas(); lineas != 0 {
		t.Errorf("líneas = %d; se esperaba ninguna", lineas)
	}
}

// Criterio 8: sin ruta no se consulta y el motivo es sin base.
func TestRutaVacia(t *testing.T) {
	e := nuevoEntorno(t)
	e.b.ruta = ""

	_, err := e.b.Filas(context.Background(), "SELECT 1")
	if !errors.Is(err, ErrSinLectura) {
		t.Fatalf("error = %v; se esperaba ErrSinLectura", err)
	}
	if e.consultador.llamadas != 0 {
		t.Errorf("el consultador se llamó %d veces; se esperaba 0", e.consultador.llamadas)
	}
	if est := e.b.Estado(); est.Motivo != MotivoSinBase {
		t.Errorf("motivo = %q; se esperaba %q", est.Motivo, MotivoSinBase)
	}
}

// Criterio 9: un error del consultador sin carrera se devuelve tal cual.
func TestErrorDelConsultadorSeDevuelve(t *testing.T) {
	e := nuevoEntorno(t)
	e.crear(e.wal, e.shm)
	fallo := errors.New("la base no responde")
	e.consultador.err = fallo

	_, err := e.b.Filas(context.Background(), "SELECT 1")
	if err != fallo {
		t.Fatalf("error = %v; se esperaba el mismo del consultador", err)
	}
	if errors.Is(err, ErrSinLectura) {
		t.Error("el error del consultador se envolvió con ErrSinLectura")
	}
	if est := e.b.Estado(); est.Pausa {
		t.Errorf("pausa = true con motivo %q; se esperaba leer", est.Motivo)
	}
}

// Criterio 10: integración con sqlite3 real, solo si está en el PATH.
func TestIntegracionSqlite3NoCreaWal(t *testing.T) {
	if _, err := exec.LookPath("sqlite3"); err != nil {
		t.Skip("no hay sqlite3 en el PATH")
	}
	dir := t.TempDir()
	db := filepath.Join(dir, "plex.db")
	cmd := exec.Command("sqlite3", db, "PRAGMA journal_mode=WAL; CREATE TABLE t(x); INSERT INTO t VALUES(1);")
	if salida, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sqlite3 falló: %v (%s)", err, salida)
	}
	for _, fichero := range []string{db + "-wal", db + "-shm"} {
		if _, err := os.Stat(fichero); !os.IsNotExist(err) {
			t.Fatalf("tras cerrar limpiamente quedó %s: %v", filepath.Base(fichero), err)
		}
	}

	b := Nueva(sqlite.Nuevo(""), db)
	_, err := b.Filas(context.Background(), "SELECT x FROM t")
	if !errors.Is(err, ErrSinLectura) {
		t.Fatalf("error = %v; se esperaba ErrSinLectura", err)
	}
	for _, fichero := range []string{db + "-wal", db + "-shm"} {
		if _, err := os.Stat(fichero); !os.IsNotExist(err) {
			t.Errorf("lauds creó %s: %v", filepath.Base(fichero), err)
		}
	}
}

func TestErrorAlComprobarPausaSinLeer(t *testing.T) {
	e := nuevoEntorno(t)
	e.crear(e.wal, e.shm)
	e.b.dueno = func(ruta string) (int, error) {
		if ruta == e.shm {
			return 0, fs.ErrPermission
		}
		return e.dueno(ruta)
	}

	for i := 0; i < 3; i++ {
		_, err := e.b.Filas(context.Background(), "SELECT 1")
		if !errors.Is(err, ErrSinLectura) {
			t.Fatalf("error = %v; se esperaba ErrSinLectura", err)
		}
	}
	if e.consultador.llamadas != 0 {
		t.Errorf("el consultador se llamó %d veces; se esperaba 0", e.consultador.llamadas)
	}
	if est := e.b.Estado(); est.Motivo != MotivoSinComprobar {
		t.Errorf("motivo = %q; se esperaba %q", est.Motivo, MotivoSinComprobar)
	}
	if n := e.lineas(); n != 1 {
		t.Errorf("líneas de registro = %d; se esperaba 1", n)
	}
}

func TestFaltaUnoYOtroAjenoEsPlexParado(t *testing.T) {
	e := nuevoEntorno(t)
	e.crear(e.wal)
	e.uids[e.wal] = uidBase + 1

	if _, err := e.b.Filas(context.Background(), "SELECT 1"); !errors.Is(err, ErrSinLectura) {
		t.Fatalf("error = %v; se esperaba ErrSinLectura", err)
	}
	if est := e.b.Estado(); est.Motivo != MotivoPlexParado {
		t.Errorf("motivo = %q; se esperaba %q", est.Motivo, MotivoPlexParado)
	}
}
