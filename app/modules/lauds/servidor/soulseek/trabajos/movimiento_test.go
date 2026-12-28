package trabajos

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// errCruzaVolumen es lo que da os.Rename entre volúmenes.
func errCruzaVolumen(de, a string) error {
	return &os.LinkError{Op: "rename", Old: de, New: a, Err: errCruce}
}

// bloquearRenombrar hace que el rename espere a que se cierre libera; entra
// se cierra cuando el rename ya está dentro.
func (e *entorno) bloquearRenombrar() (entra <-chan struct{}, libera chan struct{}) {
	dentro := make(chan struct{})
	libera = make(chan struct{})
	var una sync.Once
	e.g.renombrar = func(de, a string) error {
		una.Do(func() { close(dentro) })
		<-libera
		return os.Rename(de, a)
	}
	return dentro, libera
}

func esperarCanal(t *testing.T, c <-chan struct{}, que string) {
	t.Helper()
	select {
	case <-c:
	case <-time.After(3 * time.Second):
		t.Fatalf("no llegó: %s", que)
	}
}

func TestCopiaConFinalExistenteNoTocaLaCarpeta(t *testing.T) {
	e := nuevoEntorno(t, nil)
	r := e.trabajoSinMover()
	final := filepath.Join(e.biblioteca, "Disco")
	e.g.renombrar = func(de, a string) error {
		escribir(t, filepath.Join(final, "keep.txt"), "mío") // alguien la crea justo antes
		return errCruzaVolumen(de, a)
	}
	err := e.g.mover(ctxPrueba, r)
	if err == nil || !strings.Contains(err.Error(), "No se pudo mover el disco a") {
		t.Fatalf("debía fallar: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(final, "keep.txt")); string(b) != "mío" {
		t.Fatal("la carpeta existente no debe tocarse")
	}
	if _, err := os.Stat(filepath.Join(final, "01.flac")); err == nil {
		t.Fatal("no debe copiarse nada dentro de la carpeta existente")
	}
	if _, err := os.Stat(filepath.Join(e.descargas, "id1", "01.flac")); err != nil {
		t.Fatalf("el origen debe seguir intacto: %v", err)
	}
	if existe(final + sufijoTemporal) {
		t.Fatal("no debe quedar temporal")
	}
	if r.Trabajo.RutaFinal != "" {
		t.Fatalf("RutaFinal no debe apuntar a una carpeta ajena: %q", r.Trabajo.RutaFinal)
	}
}

func TestSoloElCruceDeVolumenCopia(t *testing.T) {
	e := nuevoEntorno(t, nil)
	r := e.trabajoSinMover()
	e.g.renombrar = func(de, a string) error {
		return &os.LinkError{Op: "rename", Old: de, New: a, Err: os.ErrPermission}
	}
	if err := e.g.mover(ctxPrueba, r); err == nil {
		t.Fatal("un LinkError que no es cruce de volumen no debe copiar")
	}
	if existe(filepath.Join(e.biblioteca, "Disco")) || existe(filepath.Join(e.biblioteca, "Disco"+sufijoTemporal)) {
		t.Fatal("no debe aparecer nada en la biblioteca")
	}
	if _, err := os.Stat(filepath.Join(e.descargas, "id1", "01.flac")); err != nil {
		t.Fatalf("el origen debe seguir intacto: %v", err)
	}
}

func TestCopiaFallidaBorraSoloElTemporal(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.trabajoSinMover()
	origen := filepath.Join(e.descargas, "id1")
	final := filepath.Join(e.biblioteca, "Disco")
	cancelado, cancelar := context.WithCancel(ctxPrueba)
	cancelar()
	creado, err := copiarYBorrar(cancelado, origen, final)
	if err == nil || creado {
		t.Fatalf("la copia cancelada debe fallar: creado=%v err=%v", creado, err)
	}
	if existe(final) || existe(final+sufijoTemporal) {
		t.Fatal("no debe quedar ni la final ni el temporal")
	}
	if _, err := os.Stat(filepath.Join(origen, "CD2", "02.flac")); err != nil {
		t.Fatalf("el origen debe seguir intacto: %v", err)
	}
}

func TestDetenerDuranteMoverYReanudar(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.desc.autocompletar = true
	entra, libera := e.bloquearRenombrar()
	tr := e.crear(e.peticion(fuente("u", `u\D`, 100, "01.flac")))
	e.arrancar()
	esperarCanal(t, entra, "el rename")
	hecho := make(chan struct{})
	go func() { e.g.Detener(); close(hecho) }()
	time.Sleep(10 * time.Millisecond)
	close(libera)
	esperarCanal(t, hecho, "Detener")

	final := filepath.Join(e.biblioteca, "Disco")
	if x := e.trabajo(tr.ID); x.Estado != Moviendo || x.RutaFinal != final {
		t.Fatalf("trabajo tras Detener = %+v", x)
	}
	if r := leerRegistros(t, e.datos); r[0].Trabajo.RutaFinal != final {
		t.Fatalf("RutaFinal en disco = %q", r[0].Trabajo.RutaFinal)
	}
	if _, err := os.Stat(filepath.Join(final, "01.flac")); err != nil {
		t.Fatalf("el movimiento debía quedar hecho: %v", err)
	}
	e.arrancar()
	fin := e.esperarEstado(tr.ID, Listo)
	if fin.RutaFinal != final || existe(final+" (2)") {
		t.Fatalf("al reanudar no debe repetirse el movimiento: %+v", fin)
	}
}

func TestCancelarDuranteMoverRegistraLaRutaFinal(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.desc.autocompletar = true
	entra, libera := e.bloquearRenombrar()
	tr := e.crear(e.peticion(fuente("u", `u\D`, 100, "01.flac")))
	e.arrancar()
	esperarCanal(t, entra, "el rename")
	hecho := make(chan error, 1)
	go func() { hecho <- e.g.Cancelar(tr.ID) }()
	time.Sleep(10 * time.Millisecond)
	close(libera)
	select {
	case err := <-hecho:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Cancelar no volvió")
	}
	final := filepath.Join(e.biblioteca, "Disco")
	if x := e.trabajo(tr.ID); x.Estado != Cancelado || x.RutaFinal != final {
		t.Fatalf("trabajo = %+v", x)
	}
	if _, err := os.Stat(filepath.Join(final, "01.flac")); err != nil {
		t.Fatalf("la biblioteca no debe tocarse: %v", err)
	}
	if existe(filepath.Join(e.descargas, tr.ID)) {
		t.Fatal("la carpeta del trabajo debía borrarse")
	}
}

func TestReanudaTrasMovimientoHecho(t *testing.T) {
	e := nuevoEntorno(t, nil)
	final := filepath.Join(e.biblioteca, "Disco")
	escribir(t, filepath.Join(final, "01.flac"), "fLaC uno")
	escribir(t, final+sufijoTemporal+"/medio.flac", "huérfano")
	f := fuente("u", `u\Disco`, 100, "01.flac")
	reg := &registro{
		Trabajo: Trabajo{
			ID: "abc123abc123", Destino: e.biblioteca, NombreCarpeta: "Disco", RutaFinal: final, Estado: Moviendo,
			Fuente: FuenteBreve{Usuario: "u", Carpeta: `u\Disco`}, Intento: 1, Creado: 1,
		},
		Fuente: f, Original: f, CarpetaDescargas: e.descargas, Servidor: servidorPrueba,
	}
	guardarRegistros(t, e.datos, reg)
	e2 := reabrir(t, e)
	e2.arrancar()
	fin := e2.esperarEstado("abc123abc123", Listo)
	if fin.RutaFinal != final || existe(final+" (2)") {
		t.Fatalf("no debe elegirse otro nombre: %+v", fin)
	}
	if existe(final + sufijoTemporal) {
		t.Fatal("el temporal huérfano debía borrarse")
	}
	if b, _ := os.ReadFile(filepath.Join(final, "01.flac")); string(b) != "fLaC uno" {
		t.Fatal("la carpeta final no debe tocarse")
	}
}

func TestReanudaConRutaFinalFijadaYOrigenIntacto(t *testing.T) {
	e := nuevoEntorno(t, nil)
	r := e.trabajoSinMover()
	os.Mkdir(filepath.Join(e.biblioteca, "Disco"), 0o755) // la libre habría sido «Disco (2)» para otro
	r.Trabajo.RutaFinal = filepath.Join(e.biblioteca, "Disco (2)")
	if err := e.g.mover(ctxPrueba, r); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(r.Trabajo.RutaFinal, "01.flac")); err != nil {
		t.Fatalf("debe terminar en la ruta ya fijada: %v", err)
	}
}

func TestDosTrabajosNoEligenElMismoNombre(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.g.renombrar = func(de, a string) error {
		time.Sleep(20 * time.Millisecond) // da tiempo a que el otro elija
		return os.Rename(de, a)
	}
	var rs [2]*registro
	for i, id := range []string{"idA", "idB"} {
		origen := filepath.Join(e.descargas, id)
		escribir(t, filepath.Join(origen, "01.flac"), "fLaC "+id)
		rs[i] = &registro{
			Trabajo:          Trabajo{ID: id, Destino: e.biblioteca, NombreCarpeta: "Disco"},
			CarpetaDescargas: e.descargas,
		}
	}
	var wg sync.WaitGroup
	for _, r := range rs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := e.g.mover(ctxPrueba, r); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if rs[0].Trabajo.RutaFinal == rs[1].Trabajo.RutaFinal {
		t.Fatalf("mismo nombre para los dos: %q", rs[0].Trabajo.RutaFinal)
	}
	for _, r := range rs {
		if b, _ := os.ReadFile(filepath.Join(r.Trabajo.RutaFinal, "01.flac")); string(b) != "fLaC "+r.Trabajo.ID {
			t.Errorf("%s: contenido %q", r.Trabajo.ID, b)
		}
	}
}
