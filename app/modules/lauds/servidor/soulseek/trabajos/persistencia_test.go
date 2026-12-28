package trabajos

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/disco"
	"lauds/modules/lauds/servidor/soulseek/descargas"
	"lauds/modules/lauds/servidor/soulseek/puntuacion"
)

// guardarRegistros escribe trabajos.json como lo haría un gestor anterior.
func guardarRegistros(t *testing.T, datos string, regs ...*registro) {
	t.Helper()
	if err := os.MkdirAll(datos, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, r := range regs {
		normalizar(r)
	}
	if err := disco.GuardarJSON(filepath.Join(datos, "trabajos.json"), regs); err != nil {
		t.Fatal(err)
	}
}

func leerRegistros(t *testing.T, datos string) []registro {
	t.Helper()
	var regs []registro
	var err error
	for i := 0; i < 20; i++ { // en Windows, leer durante el renombrado atómico puede fallar un instante
		if err = disco.LeerJSON(filepath.Join(datos, "trabajos.json"), &regs); err == nil {
			return regs
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal(err)
	return nil
}

// reabrir monta un entorno nuevo sobre las mismas carpetas, como tras reiniciar.
func reabrir(t *testing.T, antes *entorno) *entorno {
	t.Helper()
	e := nuevoEntorno(t, func(o *Opciones) { o.Carpeta = antes.datos })
	e.datos, e.descargas, e.biblioteca = antes.datos, antes.descargas, antes.biblioteca
	e.px.secciones = antes.px.secciones
	e.ix.biblioteca = antes.biblioteca
	return e
}

func TestFicheroRotoSeApartaYSeEmpiezaVacio(t *testing.T) {
	datos := filepath.Join(t.TempDir(), "datos")
	if err := os.MkdirAll(datos, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(datos, "trabajos.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	g, err := Nuevo(Opciones{Carpeta: datos})
	if err != nil {
		t.Fatalf("un fichero roto no debe impedir arrancar: %v", err)
	}
	if len(g.Listar()) != 0 {
		t.Fatal("la lista debía quedar vacía")
	}
	rotos, _ := filepath.Glob(filepath.Join(datos, "trabajos.json.roto-*"))
	if len(rotos) != 1 {
		t.Fatalf("ficheros apartados: %v", rotos)
	}
	if _, err := os.Stat(filepath.Join(datos, "trabajos.json")); !os.IsNotExist(err) {
		t.Fatal("el fichero roto debía apartarse")
	}
}

func TestNuevoCreaLaCarpetaYExigeRuta(t *testing.T) {
	if _, err := Nuevo(Opciones{}); err == nil {
		t.Fatal("sin carpeta debe dar error")
	}
	datos := filepath.Join(t.TempDir(), "a", "b")
	if _, err := Nuevo(Opciones{Carpeta: datos}); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(datos); err != nil || !info.IsDir() {
		t.Fatalf("la carpeta de datos debía crearse: %v", err)
	}
}

func TestLosTrabajosSobrevivenAUnReinicio(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.crear(e.peticion(fuente("u", `u\D`, 100, "01.flac")))
	e2 := reabrir(t, e)
	lista := e2.g.Listar()
	if len(lista) != 1 || lista[0].ID != tr.ID || lista[0].Estado != EnCola {
		t.Fatalf("tras reabrir: %+v", lista)
	}
}

func TestHistorialEsUnaCopiaYSePersiste(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.g.mu.Lock()
	e.g.apuntarOk("ana")
	e.g.apuntarFallo("ana")
	e.g.mu.Unlock()
	h := e.g.Historial()
	h["ana"] = puntuacion.Historial{Ok: 99}
	if e.g.Historial()["ana"] != (puntuacion.Historial{Ok: 1, Fallos: 1}) {
		t.Fatal("Historial debe devolver una copia")
	}
	e2 := reabrir(t, e)
	if e2.g.Historial()["ana"] != (puntuacion.Historial{Ok: 1, Fallos: 1}) {
		t.Fatalf("historial reabierto = %+v", e2.g.Historial())
	}
}

func TestProgresoSeGuardaComoMuchoCadaIntervalo(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.crear(e.peticion(fuente("u", `u\D`, 1000, "01.flac")))
	e.arrancar()
	d := e.primeraViva("u")
	d.fijar(func(i *descargas.Instantanea) {
		i.Fase, i.PrimerByte, i.Bytes = descargas.Descargando, e.reloj.Ahora(), 100
	})
	esperar(t, "descargando", func() bool { return e.trabajo(tr.ID).Estado == Descargando })
	d.fijar(func(i *descargas.Instantanea) { i.Bytes = 400 })
	esperar(t, "bytes en memoria", func() bool { return e.trabajo(tr.ID).Bytes == 400 })
	if b := leerRegistros(t, e.datos)[0].Trabajo.Bytes; b == 400 {
		t.Fatalf("el progreso no debe guardarse antes de %v", GuardadoProgreso)
	}
	d.fijar(func(i *descargas.Instantanea) { i.Bytes = 500 })
	// En Windows el renombrado atómico falla si la prueba tiene abierto el
	// fichero justo entonces; ese guardado se pierde, así que se vuelve a
	// vencer el intervalo en cada sondeo hasta que uno llegue a disco.
	esperar(t, "progreso guardado", func() bool {
		e.reloj.Avanzar(GuardadoProgreso)
		return leerRegistros(t, e.datos)[0].Trabajo.Bytes == 500
	})
}

func TestCambioDeEstadoSeGuardaAlMomento(t *testing.T) {
	e := nuevoEntorno(t, func(o *Opciones) { o.GuardadoProgreso = time.Hour })
	tr := e.crear(e.peticion(fuente("u", `u\D`, 1000, "01.flac")))
	e.arrancar()
	e.primeraViva("u").fijar(func(i *descargas.Instantanea) { i.Fase, i.PrimerByte = descargas.Descargando, e.reloj.Ahora() })
	e.esperarEstado(tr.ID, Descargando)
	esperar(t, "estado guardado", func() bool { return leerRegistros(t, e.datos)[0].Trabajo.Estado == Descargando })
}
