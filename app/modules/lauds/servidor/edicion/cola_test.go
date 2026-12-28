package edicion

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/edicion/identidad"
	"lauds/modules/lauds/servidor/edicion/plexed"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/indice"
	"lauds/modules/lauds/servidor/plex"
)

// capaFalsa apunta lo que la cola pide a la capa de rutas.
type capaFalsa struct {
	mu          sync.Mutex
	apuntados   []indice.CambioRuta
	enCapa      []indice.CambioRuta
	confirmados [][]string
	descartados [][]string
	errApuntar  error
	errConfirm  error
	errDescarte error
	alApuntar   func()
}

func (c *capaFalsa) ApuntarRutas(_ plex.Servidor, _ int64, cambios []indice.CambioRuta) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.errApuntar != nil {
		return c.errApuntar
	}
	if c.alApuntar != nil {
		c.alApuntar()
	}
	for _, cambio := range cambios {
		if !slices.Contains(c.enCapa, cambio) {
			c.enCapa = append(c.enCapa, cambio)
			c.apuntados = append(c.apuntados, cambio)
		}
	}
	return nil
}

func (c *capaFalsa) ConfirmarRutas(_ plex.Servidor, _ int64, operaciones []string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.errConfirm != nil {
		return c.errConfirm
	}
	c.confirmados = append(c.confirmados, append([]string(nil), operaciones...))
	return nil
}

func (c *capaFalsa) DescartarRutas(_ plex.Servidor, _ int64, operaciones []string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.errDescarte != nil {
		return c.errDescarte
	}
	c.descartados = append(c.descartados, append([]string(nil), operaciones...))
	c.enCapa = slices.DeleteFunc(c.enCapa, func(cambio indice.CambioRuta) bool {
		return slices.Contains(operaciones, cambio.Operacion)
	})
	return nil
}

// identidadCola devuelve la foto que le ponga la prueba y apunta las
// reasignaciones.
type identidadCola struct {
	mu             sync.Mutex
	foto           *identidad.Foto
	errFoto        error
	claves         map[int64]int64
	avisos         []string
	reasignaciones []map[string]string
	fotosReasignar []identidad.Foto
}

func (i *identidadCola) Fotografiar(_ context.Context, _ plex.Servidor, _ indice.Seccion, _ []string) (identidad.Foto, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.errFoto != nil {
		return identidad.Foto{}, i.errFoto
	}
	if i.foto == nil {
		return identidad.Foto{}, nil
	}
	return *i.foto, nil
}

func (i *identidadCola) Reasignar(_ context.Context, _ plex.Servidor, foto identidad.Foto, mapa map[string]string) (identidad.Informe, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.fotosReasignar = append(i.fotosReasignar, foto)
	copia := make(map[string]string, len(mapa))
	for de, a := range mapa {
		copia[de] = a
	}
	i.reasignaciones = append(i.reasignaciones, copia)
	claves := make(map[int64]int64, len(i.claves))
	for vieja, nueva := range i.claves {
		claves[vieja] = nueva
	}
	return identidad.Informe{ClavesNuevas: claves, Avisos: i.avisos}, nil
}

// plexCola envuelve el Plex falso para poder caer y volver.
type plexCola struct {
	*plexFalso
	mu        sync.Mutex
	errPistas error
	bloqueo   chan struct{}
	llamadas  int
	alPedir   func(int)
}

func (p *plexCola) PistasDeDisco(ctx context.Context, srv plex.Servidor, clave int64) ([]plexed.Pista, error) {
	p.mu.Lock()
	bloqueo, err, alPedir := p.bloqueo, p.errPistas, p.alPedir
	p.llamadas++
	llamada := p.llamadas
	p.mu.Unlock()
	if alPedir != nil {
		alPedir(llamada)
	}
	if bloqueo != nil {
		<-bloqueo
	}
	if err != nil {
		return nil, err
	}
	return p.plexFalso.PistasDeDisco(ctx, srv, clave)
}

func (p *plexCola) bloquear(canal chan struct{}) {
	p.mu.Lock()
	p.bloqueo = canal
	p.mu.Unlock()
}

func (p *plexCola) alPedirPistas(f func(int)) {
	p.mu.Lock()
	p.alPedir = f
	p.mu.Unlock()
}

func (p *plexCola) caer(err error) {
	p.mu.Lock()
	p.errPistas = err
	p.mu.Unlock()
}

// entornoCola monta el entorno con la capa, la identidad y el Plex de pruebas
// conectados y los plazos cortos.
func entornoCola(t *testing.T) (*entorno, *capaFalsa, *identidadCola, *plexCola) {
	t.Helper()
	ent := nuevoEntorno(t, true)
	capa := &capaFalsa{}
	ident := &identidadCola{}
	pc := &plexCola{plexFalso: ent.plex}
	ent.rutas.capa = capa
	ent.rutas.identidad = ident
	ent.rutas.plex = pc
	ent.rutas.intervaloConfirmar = time.Millisecond
	ent.rutas.plazoConfirmar = 100 * time.Millisecond
	ent.rutas.esperaReindexarRetraso = time.Millisecond
	ent.rutas.reintentosPlex = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
	t.Cleanup(func() { ent.rutas.Cerrar() })
	return ent, capa, ident, pc
}

// discoDeUnaPista crea un fichero de audio en la carpeta y prepara la foto y
// la pista de Plex.
func discoDeUnaPista(t *testing.T, ent *entorno, ident *identidadCola, carpeta string) (viejo, nuevo string) {
	t.Helper()
	viejo = filepath.Join(carpeta, "01.flac")
	if err := os.WriteFile(viejo, flacMinimo(), 0o644); err != nil {
		t.Fatal(err)
	}
	nuevo = filepath.Join(filepath.Dir(carpeta), "A2", "01.flac")
	ident.foto = &identidad.Foto{
		Seccion: 1, Carpetas: []string{carpeta},
		Pistas: []identidad.FotoPista{{Clave: 101, ClaveDisco: 100, Fichero: viejo}},
		Discos: []identidad.FotoDisco{{Clave: 100}},
	}
	ent.plex.mu.Lock()
	ent.plex.discos[100] = plexed.Disco{Clave: 100, Seccion: 1, Titulo: "Titulo"}
	ent.plex.pistas[100] = []plexed.Pista{{Clave: 101, Fichero: viejo, Titulo: "Uno"}}
	ent.plex.mu.Unlock()
	return viejo, nuevo
}

func TestCaminoRapidoConfirmaPorDatosSinReconstruir(t *testing.T) {
	ent, capa, ident, _ := entornoCola(t)
	a, _, _ := ent.carpetasDePrueba()
	viejo, nuevo := discoDeUnaPista(t, ent, ident, a)
	ent.plex.alEscanear = func(string) {
		ent.plex.mu.Lock()
		ent.plex.pistas[100] = []plexed.Pista{{Clave: 101, Fichero: nuevo, Titulo: "Uno"}}
		ent.plex.mu.Unlock()
	}

	op := ent.terminada(ent.json("PUT", "/api/edicion/carpetas/renombrar", map[string]any{"ruta": a, "nombre": "A2"}), http.StatusAccepted)
	if op.Estado != estadoListo || op.Reconstruido {
		t.Fatalf("operación %+v", op)
	}
	if !existe(nuevo) || existe(viejo) {
		t.Fatal("la carpeta no se movió")
	}
	if op.Mapa[a] != filepath.Dir(nuevo) {
		t.Errorf("mapa %v", op.Mapa)
	}
	if len(ent.reindexadas) != 0 {
		t.Errorf("el camino rápido no reconstruye: %v", ent.reindexadas)
	}
	if len(ent.plex.vaciadas) != 0 {
		t.Errorf("el camino rápido no vacía la papelera: %v", ent.plex.vaciadas)
	}
	if len(ident.reasignaciones) != 0 {
		t.Errorf("no había nada que reasignar: %v", ident.reasignaciones)
	}
	capa.mu.Lock()
	defer capa.mu.Unlock()
	if len(capa.apuntados) != 1 || capa.apuntados[0].De != a || capa.apuntados[0].A != filepath.Dir(nuevo) {
		t.Errorf("capa apuntada %+v", capa.apuntados)
	}
	if len(capa.confirmados) != 1 || len(capa.confirmados[0]) != 1 || capa.confirmados[0][0] != op.ID {
		t.Errorf("confirmados %+v", capa.confirmados)
	}
	// El registro guarda un asiento «asentando» y su cierre con el mismo ID.
	asientos := ent.asientos()
	if len(asientos) < 2 {
		t.Fatalf("asientos %+v", asientos)
	}
	if asientos[len(asientos)-2].Estado != estadoAsentando || asientos[len(asientos)-1].Estado != estadoListo {
		t.Errorf("asientos %+v", asientos)
	}
	if !strings.Contains(string(asientos[len(asientos)-1].Detalle), "foto_ms") {
		t.Errorf("no se anotó la duración de la foto: %s", asientos[len(asientos)-1].Detalle)
	}
	if asiento, ok := ent.rutas.registro.buscar(op.ID); !ok || asiento.Estado != estadoListo {
		t.Errorf("buscar devuelve %+v", asiento)
	}
}

func TestCaminoLentoCuandoDesapareceUnaClave(t *testing.T) {
	ent, capa, ident, _ := entornoCola(t)
	a, _, _ := ent.carpetasDePrueba()
	_, nuevo := discoDeUnaPista(t, ent, ident, a)
	ident.claves = map[int64]int64{101: 102}
	ent.plex.alEscanear = func(string) {
		ent.plex.mu.Lock()
		ent.plex.pistas[100] = []plexed.Pista{{Clave: 102, Fichero: nuevo, Titulo: "Uno"}}
		ent.plex.mu.Unlock()
	}

	op := ent.terminada(ent.json("PUT", "/api/edicion/carpetas/renombrar", map[string]any{"ruta": a, "nombre": "A2"}), http.StatusAccepted)
	if op.Estado != estadoListo || !op.Reconstruido {
		t.Fatalf("operación %+v", op)
	}
	if len(ent.reindexadas) != 1 || ent.reindexadas[0] != 1 {
		t.Errorf("reindexadas %v", ent.reindexadas)
	}
	if len(ent.plex.vaciadas) != 1 {
		t.Errorf("papeleras %v", ent.plex.vaciadas)
	}
	if len(ident.reasignaciones) != 1 || ident.reasignaciones[0][a] != filepath.Dir(nuevo) {
		t.Errorf("reasignaciones %v", ident.reasignaciones)
	}
	capa.mu.Lock()
	defer capa.mu.Unlock()
	if len(capa.confirmados) != 1 || capa.confirmados[0][0] != op.ID {
		t.Errorf("confirmados %+v", capa.confirmados)
	}
}

func TestLoteConfirmaEnOrdenYDeUnaVez(t *testing.T) {
	ent, capa, _, _ := entornoCola(t)
	ent.rutas.cola.arrancar(plex.Servidor{MachineID: "m1"})
	p1 := &pendiente{ID: "aaaaaaaaaaaa", Tipo: tipoRenombrar, Seccion: 1, Maquina: "m1", Mapa: map[string]string{filepath.Join("m", "A"): filepath.Join("m", "B")}}
	p2 := &pendiente{ID: "bbbbbbbbbbbb", Tipo: tipoMover, Seccion: 1, Maquina: "m1", Mapa: map[string]string{filepath.Join("m", "B"): filepath.Join("m", "C")}}

	ent.rutas.procesarLote([]*pendiente{p1, p2})

	capa.mu.Lock()
	defer capa.mu.Unlock()
	if len(capa.confirmados) != 1 {
		t.Fatalf("tenía que confirmar el lote como un todo: %+v", capa.confirmados)
	}
	if len(capa.confirmados[0]) != 2 || capa.confirmados[0][0] != p1.ID || capa.confirmados[0][1] != p2.ID {
		t.Errorf("orden de confirmación %+v", capa.confirmados[0])
	}
}

func TestPlexCaidoAntesDelDiscoNoTocaNada(t *testing.T) {
	ent, capa, ident, _ := entornoCola(t)
	a, _, _ := ent.carpetasDePrueba()
	nuevo := filepath.Join(filepath.Dir(a), "A2")
	ident.errFoto = errors.New("Plex no contesta")

	op := ent.terminada(ent.json("PUT", "/api/edicion/carpetas/renombrar", map[string]any{"ruta": a, "nombre": "A2"}), http.StatusAccepted)
	if op.Estado != estadoFallo || op.Deshacible || !strings.Contains(op.Error, "Plex no contesta") {
		t.Fatalf("operación %+v", op)
	}
	if !existe(a) || existe(nuevo) {
		t.Error("sin foto no se toca el disco")
	}
	capa.mu.Lock()
	defer capa.mu.Unlock()
	if len(capa.apuntados) != 0 || len(capa.descartados) != 0 {
		t.Errorf("capa %+v %+v", capa.apuntados, capa.descartados)
	}
}

func TestPlexCaidoDespuesDelDiscoSeConfirmaAlVolver(t *testing.T) {
	ent, capa, ident, pc := entornoCola(t)
	a, _, _ := ent.carpetasDePrueba()
	_, nuevo := discoDeUnaPista(t, ent, ident, a)
	pc.caer(fallo.Nuevo(http.StatusBadGateway, "No se pudo conectar con Plex"))

	m := ent.json("PUT", "/api/edicion/carpetas/renombrar", map[string]any{"ruta": a, "nombre": "A2"}).esperarEstado(t, http.StatusAccepted)
	id := m["operacion"].(string)
	esperarHasta(t, "el disco movido y la operación asentando", func() bool {
		op := ent.operacion(id)
		return existe(nuevo) && op.Estado == estadoAsentando && strings.Contains(strings.Join(op.Avisos, "|"), "Plex no responde")
	})
	if !existe(filepath.Join(ent.datos, carpetaEdicion, ficheroPendientes)) {
		t.Error("la operación sin confirmar tenía que estar guardada")
	}
	capa.mu.Lock()
	apuntados := len(capa.apuntados)
	capa.mu.Unlock()
	if apuntados != 1 {
		t.Error("con Plex caído el índice tiene que seguir con la capa")
	}

	pc.caer(nil)
	ent.plex.mu.Lock()
	ent.plex.pistas[100] = []plexed.Pista{{Clave: 101, Fichero: nuevo, Titulo: "Uno"}}
	ent.plex.mu.Unlock()
	esperarHasta(t, "la confirmación al volver Plex", func() bool { return ent.operacion(id).Estado == estadoListo })
	if existe(filepath.Join(ent.datos, carpetaEdicion, ficheroPendientes)) {
		t.Error("al confirmar se retira de la cola persistida")
	}
	capa.mu.Lock()
	defer capa.mu.Unlock()
	if len(capa.confirmados) != 1 || capa.confirmados[0][0] != id {
		t.Errorf("confirmados %+v", capa.confirmados)
	}
}

func TestReinicioEntreDiscoYConfirmacionVuelveALaCola(t *testing.T) {
	ent, capa, ident, pc := entornoCola(t)
	a, _, _ := ent.carpetasDePrueba()
	_, nuevo := discoDeUnaPista(t, ent, ident, a)
	pc.caer(errors.New("Plex no contesta"))

	m := ent.json("PUT", "/api/edicion/carpetas/renombrar", map[string]any{"ruta": a, "nombre": "A2"}).esperarEstado(t, http.StatusAccepted)
	id := m["operacion"].(string)
	esperarHasta(t, "la operación asentando", func() bool { return ent.operacion(id).Estado == estadoAsentando })

	ent.rutas.Cerrar() // el «reinicio»: se para el trabajador y se vuelve a montar
	ent.montar()
	ent.rutas.capa = capa
	ent.rutas.identidad = ident
	ent.rutas.plex = pc
	ent.rutas.intervaloConfirmar = time.Millisecond
	ent.rutas.plazoConfirmar = 100 * time.Millisecond
	ent.rutas.esperaReindexarRetraso = time.Millisecond
	ent.rutas.reintentosPlex = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
	pc.caer(nil)
	ent.plex.mu.Lock()
	ent.plex.pistas[100] = []plexed.Pista{{Clave: 101, Fichero: nuevo, Titulo: "Uno"}}
	ent.plex.mu.Unlock()

	// La primera petición le da a la cola el servidor Plex.
	esperarHasta(t, "la operación retomada", func() bool { return ent.operacion(id).Estado == estadoListo })
	capa.mu.Lock()
	defer capa.mu.Unlock()
	if len(capa.confirmados) != 1 || capa.confirmados[0][0] != id {
		t.Errorf("confirmados tras reiniciar %+v", capa.confirmados)
	}
}

func TestReinicioEntreCapaYDiscoDescartaLaCapa(t *testing.T) {
	ent, capa, _, _ := entornoCola(t)
	a, _, _ := ent.carpetasDePrueba()
	a2 := filepath.Join(filepath.Dir(a), "A2")
	p := &pendiente{
		ID: "cccccccccccc", Tipo: tipoRenombrar, Seccion: 1, Maquina: "m1",
		Mapa: map[string]string{a: a2},
	}
	if err := ent.rutas.cola.anotar(p); err != nil {
		t.Fatal(err)
	}
	ent.rutas.cola.cargarPendientes()
	capa.mu.Lock()
	defer capa.mu.Unlock()
	if len(capa.descartados) != 1 || capa.descartados[0][0] != p.ID {
		t.Errorf("descartados %+v", capa.descartados)
	}
	if !existe(a) || existe(a2) {
		t.Error("el disco no se toca")
	}
	if op, ok := ent.rutas.ops.obtener(p.ID); ok && op.Estado == estadoFallo {
		t.Errorf("un descarte no es un fallo: %+v", op)
	}
	if existe(filepath.Join(ent.datos, carpetaEdicion, ficheroPendientes)) {
		t.Error("la operación descartada debe salir del fichero")
	}
}

func TestPendientesCorruptosSeApartan(t *testing.T) {
	ent, _, _, _ := entornoCola(t)
	ruta := filepath.Join(ent.datos, carpetaEdicion, ficheroPendientes)
	if err := os.WriteFile(ruta, []byte("esto no es json"), 0o644); err != nil {
		t.Fatal(err)
	}
	ent.rutas.cola.cargarPendientes()
	if existe(ruta) {
		t.Error("el fichero ilegible tenía que apartarse")
	}
	coincidencias, err := filepath.Glob(ruta + ".roto-*")
	if err != nil || len(coincidencias) != 1 {
		t.Errorf("apartados %v (%v)", coincidencias, err)
	}
}

func TestRegistroBuscaElUltimoAsientoYReescribe(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), ficheroRegistro)
	g := &registro{ruta: ruta}
	ahora := time.Now().Unix()
	g.agregar(Asiento{ID: "aaaaaaaaaaaa", H: ahora, Tipo: tipoRenombrar, Estado: estadoAsentando})
	g.agregar(Asiento{ID: "aaaaaaaaaaaa", H: ahora, Tipo: tipoRenombrar, Estado: estadoListo})
	if a, ok := g.buscar("aaaaaaaaaaaa"); !ok || a.Estado != estadoListo {
		t.Fatalf("buscar devuelve %+v", a)
	}
	g.mu.Lock()
	g.reescribir()
	g.mu.Unlock()
	recargado, err := cargarRegistro(ruta, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(recargado.asientos) != 2 {
		t.Fatalf("tras reescribir quedan %d", len(recargado.asientos))
	}
	if a, ok := recargado.buscar("aaaaaaaaaaaa"); !ok || a.Estado != estadoListo {
		t.Errorf("buscar tras recargar devuelve %+v", a)
	}
}

func TestEsperarVaciaSeCortaConElContexto(t *testing.T) {
	ent, _, _, _ := entornoCola(t)
	ent.rutas.cola.mu.Lock()
	ent.rutas.cola.procesando = true
	ent.rutas.cola.mu.Unlock()

	ctx, cancelar := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancelar()
	if err := ent.rutas.cola.esperarVacia(ctx); err == nil {
		t.Fatal("tenía que esperar a que la cola quedara vacía")
	}

	ent.rutas.cola.mu.Lock()
	ent.rutas.cola.procesando = false
	ent.rutas.cola.mu.Unlock()
	ent.rutas.cola.avisar()
	ctx2, cancelar2 := context.WithTimeout(context.Background(), time.Second)
	defer cancelar2()
	if err := ent.rutas.cola.esperarVacia(ctx2); err != nil {
		t.Fatalf("con la cola vacía no espera: %v", err)
	}
}
