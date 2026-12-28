package trabajos

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"lauds/modules/lauds/servidor/soulseek/procesado"
)

func TestPropuestaSeCalculaGuardaYReutiliza(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.desc.autocompletar = true
	var mu sync.Mutex
	llamadas := 0
	e.g.Arrancar(context.Background(), Red{
		Descargas: e.desc, Buscador: e.busc,
		Proponer: func(_ context.Context, _, _, nombre string) (procesado.Propuesta, error) {
			mu.Lock()
			llamadas++
			mu.Unlock()
			return procesado.Propuesta{Artista: "Artista", Disco: nombre, Pistas: []procesado.Pista{}}, nil
		},
	})
	t.Cleanup(e.g.Detener)
	tr := e.crear(e.peticionSuelta(fuente("ana", `@@ana\Carpeta`, 100, "01 - Uno.flac")))
	e.esperarEstado(tr.ID, PorProcesar)
	esperar(t, "propuesta guardada", func() bool {
		_, ok := e.g.PropuestaGuardada(tr.ID)
		return ok
	})
	if p, ok := e.g.PropuestaGuardada(tr.ID); !ok || p.Artista != "Artista" || p.Disco != "Carpeta" {
		t.Fatalf("propuesta = %+v, %v", p, ok)
	}
	// Reutilizar la propuesta no vuelve a proponer.
	if _, ok := e.g.PropuestaGuardada(tr.ID); !ok {
		t.Fatal("la propuesta guardada debe seguir valiendo")
	}
	if err := os.WriteFile(filepath.Join(e.carpetaDe(tr), "02 - Dos.flac"), []byte("audio"), 0o644); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	n := llamadas
	mu.Unlock()
	if n != 1 {
		t.Fatalf("llamadas = %d, se esperaba una sola propuesta", n)
	}
	// Con la carpeta cambiada, la propuesta guardada ya no vale.
	if _, ok := e.g.PropuestaGuardada(tr.ID); ok {
		t.Fatal("un fichero nuevo debe invalidar la propuesta guardada")
	}
	// Se recalcula y se vuelve a guardar.
	e.g.GuardarPropuesta(tr.ID, procesado.Propuesta{Artista: "Otro", Disco: tr.Disco, Pistas: []procesado.Pista{}}, e.g.FirmaDe(tr.ID))
	if got, ok := e.g.PropuestaGuardada(tr.ID); !ok || got.Artista != "Otro" {
		t.Fatalf("propuesta recalculada = %+v, %v", got, ok)
	}
	// Persiste como el resto del trabajo.
	crudo, err := os.ReadFile(filepath.Join(e.datos, "trabajos.json"))
	if err != nil || !strings.Contains(string(crudo), `"propuesta"`) || !strings.Contains(string(crudo), `"firmaPropuesta"`) {
		t.Fatalf("trabajos.json no lleva la propuesta: %v %s", err, crudo)
	}
	g2, err := Nuevo(Opciones{Carpeta: e.datos, Ahora: e.reloj.Ahora})
	if err != nil {
		t.Fatal(err)
	}
	if p, ok := g2.PropuestaGuardada(tr.ID); !ok || p.Artista != "Otro" {
		t.Fatalf("tras recargar, propuesta = %+v, %v", p, ok)
	}
}

func TestPonerCaratulaSoloSiFalta(t *testing.T) {
	e := nuevoEntorno(t, nil)
	p := e.peticionSuelta(fuente("ana", `@@ana\Carpeta`, 100, "01.flac"))
	p.Caratula = "/api/musicbrainz/caratula/r1"
	tr := e.crear(p)
	e.g.PonerCaratula(tr.ID, "r2", "/otra")
	if x := e.trabajo(tr.ID); x.Caratula != "/api/musicbrainz/caratula/r1" || x.RGMBID != "" {
		t.Fatalf("no debía cambiar una carátula que ya existe: %+v", x)
	}
	p2 := e.peticionSuelta(fuente("bob", `@@bob\Carpeta`, 100, "01.flac"))
	tr2 := e.crear(p2)
	e.g.PonerCaratula(tr2.ID, "r3", "/nueva")
	if x := e.trabajo(tr2.ID); x.RGMBID != "r3" || x.Caratula != "/nueva" {
		t.Fatalf("debía completar la carátula que falta: %+v", x)
	}
}

// TestFirmaDePropuestaSeTomaAntesDeProponer: si la carpeta cambia mientras se
// calcula la propuesta, la firma (tomada antes) ya no la valida y hay que
// recalcularla.
func TestFirmaDePropuestaSeTomaAntesDeProponer(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.porProcesar("01 - Uno.flac")
	entro := make(chan struct{})
	soltar := make(chan struct{})
	var una sync.Once
	red := Red{Proponer: func(context.Context, string, string, string) (procesado.Propuesta, error) {
		una.Do(func() { close(entro) })
		<-soltar
		return procesado.Propuesta{Artista: "Artista", Pistas: []procesado.Pista{}}, nil
	}}
	hecho := make(chan struct{})
	go func() { e.g.calcularPropuesta(context.Background(), red, tr.ID); close(hecho) }()
	<-entro
	if err := os.WriteFile(filepath.Join(e.carpetaDe(tr), "02 - Dos.flac"), []byte("audio"), 0o644); err != nil {
		t.Fatal(err)
	}
	close(soltar)
	<-hecho
	if _, ok := e.g.PropuestaGuardada(tr.ID); ok {
		t.Fatal("la propuesta calculada antes del cambio no debe quedar validada por la firma")
	}
}

// TestPropuestaDeTrabajoCanceladoNoSeGuarda: si el trabajo desaparece mientras
// se calcula la propuesta, al liberarse no se guarda nada.
func TestPropuestaDeTrabajoCanceladoNoSeGuarda(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.porProcesar("01 - Uno.flac")
	entro := make(chan struct{})
	soltar := make(chan struct{})
	var una sync.Once
	red := Red{Proponer: func(context.Context, string, string, string) (procesado.Propuesta, error) {
		una.Do(func() { close(entro) })
		<-soltar
		return procesado.Propuesta{Artista: "Artista", Pistas: []procesado.Pista{}}, nil
	}}
	hecho := make(chan struct{})
	go func() { e.g.calcularPropuesta(context.Background(), red, tr.ID); close(hecho) }()
	<-entro
	if err := e.g.Cancelar(tr.ID); err != nil {
		t.Fatal(err)
	}
	close(soltar)
	<-hecho
	crudo, err := os.ReadFile(filepath.Join(e.datos, "trabajos.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(crudo), `"propuesta"`) {
		t.Fatalf("se guardó la propuesta de un trabajo cancelado: %s", crudo)
	}
}
