package trabajos

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/ajustes"
	"lauds/modules/lauds/servidor/carpetas"
	"lauds/modules/lauds/servidor/edicion/etiquetas"
	"lauds/modules/lauds/servidor/edicion/plexed"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/indice"
	"lauds/modules/lauds/servidor/modelo"
	"lauds/modules/lauds/servidor/musicbrainz"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/soulseek/busqueda"
	"lauds/modules/lauds/servidor/soulseek/descargas"
	"lauds/modules/lauds/servidor/soulseek/protocolo"
	"lauds/modules/lauds/servidor/soulseek/puntuacion"
)

// ---- reloj ----

type reloj struct {
	mu sync.Mutex
	t  time.Time
}

func (r *reloj) Ahora() time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.t
}

func (r *reloj) Avanzar(d time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.t = r.t.Add(d)
}

// ---- descargas falsas ----

type encolada struct {
	usuario, rutaRed, rutaLocal string
	tamano                      int64
}

type fakeDescarga struct {
	mu      sync.Mutex
	g       *fakeDescargas
	usuario string
	rutaRed string
	est     descargas.Instantanea
	cambios chan struct{}
	hecho   chan struct{}
	cerrada bool
	cuerpo  []byte
}

func (d *fakeDescarga) Estado() descargas.Instantanea {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.est
}
func (d *fakeDescarga) Cambios() <-chan struct{} { return d.cambios }
func (d *fakeDescarga) Hecho() <-chan struct{}   { return d.hecho }

func (d *fakeDescarga) cerrar(fase descargas.Fase) {
	d.mu.Lock()
	if d.cerrada {
		d.mu.Unlock()
		return
	}
	d.cerrada = true
	d.est.Fase = fase
	close(d.hecho)
	g := d.g
	d.mu.Unlock()
	// Como el gestor real: al llegar a un estado final deja de ocupar la clave.
	if g != nil {
		g.liberar(d)
	}
}

func (d *fakeDescarga) Cancelar() { d.cerrar(descargas.Cancelada) }

func (d *fakeDescarga) fijar(f func(*descargas.Instantanea)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	f(&d.est)
}

func (d *fakeDescarga) fase() descargas.Fase { return d.Estado().Fase }

// completar escribe el fichero en rutaLocal y marca la descarga completa.
func (d *fakeDescarga) completar(t *testing.T) {
	t.Helper()
	est := d.Estado()
	if err := os.MkdirAll(filepath.Dir(est.RutaLocal), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(est.RutaLocal, d.cuerpo, 0o644); err != nil {
		t.Fatal(err)
	}
	d.fijar(func(e *descargas.Instantanea) {
		e.Bytes = int64(len(d.cuerpo))
		e.Total = int64(len(d.cuerpo))
		e.PrimerByte = time.Unix(1, 0)
	})
	d.cerrar(descargas.Completa)
}

type fakeDescargas struct {
	mu            sync.Mutex
	carpetas      map[string][]protocolo.Carpeta // por usuario
	errCarpeta    error
	carpetaProhib bool     // si es true, FolderContents falla la prueba (no debe llamarse)
	consultas     []string // usuario de cada FolderContents
	encoladas     []encolada
	vivas         []*fakeDescarga
	porClave      map[string]*fakeDescarga // clave usuario+ruta → descarga viva
	autocompletar bool
	repetidas     map[string]bool // rutaRed que Encolar rechaza con ErrRepetida
	cuerpo        func(rutaLocal string, tamano int64) []byte
	t             *testing.T
}

func (f *fakeDescargas) FolderContents(_ context.Context, usuario, _ string) ([]protocolo.Carpeta, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.carpetaProhib {
		f.t.Errorf("no se debía pedir la carpeta al par (usuario %s)", usuario)
	}
	f.consultas = append(f.consultas, usuario)
	if c, ok := f.carpetas[usuario]; ok {
		return c, nil
	}
	if f.errCarpeta != nil {
		return nil, f.errCarpeta
	}
	return nil, errors.New("sin respuesta")
}

const claveCarpeta = "\x00"

func clave(usuario, rutaRed string) string { return usuario + claveCarpeta + rutaRed }

func (f *fakeDescargas) Encolar(_ context.Context, usuario, rutaRed, rutaLocal string, tamano int64) (Descarga, error) {
	f.mu.Lock()
	if f.repetidas[rutaRed] {
		f.mu.Unlock()
		return nil, descargas.ErrRepetida
	}
	if f.porClave[clave(usuario, rutaRed)] != nil {
		f.mu.Unlock()
		return nil, descargas.ErrRepetida
	}
	cuerpo := cuerpoPorDefecto(rutaLocal, tamano)
	if f.cuerpo != nil {
		cuerpo = f.cuerpo(rutaLocal, tamano)
	}
	d := &fakeDescarga{
		g: f, usuario: usuario, rutaRed: rutaRed,
		cambios: make(chan struct{}, 1), hecho: make(chan struct{}), cuerpo: cuerpo,
		est: descargas.Instantanea{
			Usuario: usuario, RutaRed: rutaRed, RutaLocal: rutaLocal, Fase: descargas.EnCola,
			Total: tamano, Puesto: -1,
		},
	}
	f.encoladas = append(f.encoladas, encolada{usuario, rutaRed, rutaLocal, tamano})
	f.vivas = append(f.vivas, d)
	f.porClave[clave(usuario, rutaRed)] = d
	auto := f.autocompletar
	f.mu.Unlock()
	if auto {
		d.completar(f.t)
	}
	return d, nil
}

// liberar quita una descarga de la clave (usuario, rutaRed), como el gestor real
// al llegar a un estado final.
func (f *fakeDescargas) liberar(d *fakeDescarga) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.porClave[clave(d.usuario, d.rutaRed)] == d {
		delete(f.porClave, clave(d.usuario, d.rutaRed))
	}
}

func (f *fakeDescargas) copiaVivas() []*fakeDescarga {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*fakeDescarga{}, f.vivas...)
}

func (f *fakeDescargas) numEncoladas() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.encoladas)
}

func (f *fakeDescargas) numConsultas() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.consultas)
}

func (f *fakeDescargas) deUsuario(usuario string) []*fakeDescarga {
	var salida []*fakeDescarga
	for _, d := range f.copiaVivas() {
		if d.Estado().Usuario == usuario {
			salida = append(salida, d)
		}
	}
	return salida
}

// cuerpoPorDefecto da bytes con la cabecera correcta para la extensión.
func cuerpoPorDefecto(ruta string, tamano int64) []byte {
	cab := map[string]string{"flac": "fLaC", "mp3": "ID3", "ogg": "OggS", "wav": "RIFF"}[puntuacion.Extension(ruta)]
	n := tamano
	if n < 16 {
		n = 16
	}
	b := make([]byte, n)
	copy(b, cab)
	return b
}

// ---- resto de falsos ----

type fakeBuscador struct {
	mu      sync.Mutex
	ver     busqueda.Instantanea
	errVer  error
	lanzar  []string
	errLanz error
}

func (b *fakeBuscador) Lanzar(consulta string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.lanzar = append(b.lanzar, consulta)
	if b.errLanz != nil {
		return "", b.errLanz
	}
	return "busqueda-1", nil
}

func (b *fakeBuscador) Ver(string) (busqueda.Instantanea, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.ver, b.errVer
}

func (b *fakeBuscador) Esperar(context.Context, string) (busqueda.Instantanea, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.ver, nil
}

func (b *fakeBuscador) numLanzadas() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.lanzar)
}

type fakeMB struct {
	mu          sync.Mutex
	disco       musicbrainz.DiscoMB
	errDisco    error
	portada     []byte
	mime        string
	errPortada  error
	pedidasPort []int
}

func (m *fakeMB) Disco(context.Context, string) (musicbrainz.DiscoMB, error) {
	return m.disco, m.errDisco
}

func (m *fakeMB) Portada(_ context.Context, _ string, tamano int) ([]byte, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pedidasPort = append(m.pedidasPort, tamano)
	return m.portada, m.mime, m.errPortada
}

func (m *fakeMB) numPortadas() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.pedidasPort)
}

type escritura struct {
	nombre string
	c      etiquetas.Cambios
}

type fakeEtiquetas struct {
	mu          sync.Mutex
	leidas      map[string]etiquetas.Etiquetas // por nombre de fichero
	escrituras  []escritura
	errEscribir error
}

func (f *fakeEtiquetas) Leer(ruta string) (etiquetas.Etiquetas, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.leidas[filepath.Base(ruta)], nil
}

func (f *fakeEtiquetas) Escribir(ruta string, c etiquetas.Cambios) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.errEscribir != nil {
		return f.errEscribir
	}
	f.escrituras = append(f.escrituras, escritura{filepath.Base(ruta), c})
	return nil
}

type escaneo struct {
	seccion int64
	carpeta string
}

type fakePlex struct {
	mu         sync.Mutex
	secciones  []plexed.Seccion
	errSecc    error
	errEscaneo error
	escaneos   []escaneo
	bloquear   chan struct{} // si no es nil, Secciones espera a que se cierre o ctx acabe
}

func (p *fakePlex) Secciones(ctx context.Context, _ plex.Servidor) ([]plexed.Seccion, error) {
	p.mu.Lock()
	bloquear, err, secc := p.bloquear, p.errSecc, p.secciones
	p.mu.Unlock()
	if bloquear != nil {
		select {
		case <-bloquear:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return secc, err
}

func (p *fakePlex) EscanearCarpeta(_ context.Context, _ plex.Servidor, seccion int64, carpeta string) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.escaneos = append(p.escaneos, escaneo{seccion, carpeta})
	return true, p.errEscaneo
}

func (p *fakePlex) numEscaneos() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.escaneos)
}

func (p *fakePlex) fijarError(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.errSecc = err
}

type fakeIndice struct {
	mu             sync.Mutex
	reconstruidas  int
	pistas         func(llamada int) []modelo.Pista // nil = una pista por carpeta de biblioteca
	alReconstruir  func()
	biblioteca     string
	errReconstruir error
}

func (f *fakeIndice) Reconstruir(context.Context, plex.Servidor, indice.Seccion) error {
	f.mu.Lock()
	f.reconstruidas++
	hook, err := f.alReconstruir, f.errReconstruir
	f.mu.Unlock()
	if hook != nil {
		hook()
	}
	return err
}

func (f *fakeIndice) PistasDe(context.Context, plex.Servidor, indice.Seccion) ([]modelo.Pista, error) {
	f.mu.Lock()
	n, pistas := f.reconstruidas, f.pistas
	f.mu.Unlock()
	if pistas != nil {
		return pistas(n), nil
	}
	var salida []modelo.Pista
	entradas, _ := os.ReadDir(f.biblioteca)
	for i, e := range entradas {
		if e.IsDir() {
			salida = append(salida, modelo.Pista{
				Fichero:    filepath.ToSlash(filepath.Join(f.biblioteca, e.Name())) + "/01.flac",
				ClaveAlbum: int64(100 + i),
			})
		}
	}
	return salida, nil
}

func (f *fakeIndice) numReconstruidas() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reconstruidas
}

// ---- entorno ----

type entorno struct {
	t          *testing.T
	g          *Gestor
	reloj      *reloj
	datos      string
	descargas  string
	biblioteca string
	desc       *fakeDescargas
	busc       *fakeBuscador
	mb         *fakeMB
	et         *fakeEtiquetas
	px         *fakePlex
	ix         *fakeIndice
	aj         ajustes.Ajustes
	mu         sync.Mutex
}

var servidorPrueba = plex.Servidor{BaseURI: "http://plex.test", Token: "secreto", Nombre: "Plex"}

// nuevoEntorno monta un Gestor con falsos y tiempos de milisegundos. No arranca.
func nuevoEntorno(t *testing.T, ajustar func(*Opciones)) *entorno {
	t.Helper()
	raiz := t.TempDir()
	e := &entorno{
		t:          t,
		reloj:      &reloj{t: time.Date(2026, 10, 9, 12, 0, 0, 0, time.UTC)},
		datos:      filepath.Join(raiz, "datos"),
		descargas:  filepath.Join(raiz, "descargas"),
		biblioteca: filepath.Join(raiz, "biblioteca"),
		desc:       &fakeDescargas{carpetas: map[string][]protocolo.Carpeta{}, porClave: map[string]*fakeDescarga{}, t: t},
		busc:       &fakeBuscador{errVer: errors.New("caducada")},
		mb:         &fakeMB{},
		et:         &fakeEtiquetas{leidas: map[string]etiquetas.Etiquetas{}},
		aj:         ajustes.PorDefecto(),
	}
	e.aj.SoulseekCalidad = "cualquiera"
	e.aj.EdicionCarpetas = []carpetas.Par{{Plex: e.biblioteca, Local: e.biblioteca}}
	if err := os.MkdirAll(e.biblioteca, 0o755); err != nil {
		t.Fatal(err)
	}
	e.px = &fakePlex{secciones: []plexed.Seccion{{ID: 7, Titulo: "Música", Ubicaciones: []string{e.biblioteca}}}}
	e.ix = &fakeIndice{biblioteca: e.biblioteca}
	o := Opciones{
		Carpeta: e.datos,
		Ajustes: func() ajustes.Ajustes {
			e.mu.Lock()
			defer e.mu.Unlock()
			return e.aj
		},
		MusicBrainz: e.mb, Etiquetas: e.et, Plex: e.px, Indice: e.ix,
		Ahora:         e.reloj.Ahora,
		EsperaCarpeta: 200 * time.Millisecond, Revision: 2 * time.Millisecond,
		EsperaIndice: time.Millisecond,
	}
	if ajustar != nil {
		ajustar(&o)
	}
	g, err := Nuevo(o)
	if err != nil {
		t.Fatal(err)
	}
	e.g = g
	return e
}

func (e *entorno) ajustes(f func(*ajustes.Ajustes)) {
	e.mu.Lock()
	defer e.mu.Unlock()
	f(&e.aj)
}

func (e *entorno) arrancar() {
	e.t.Helper()
	e.g.Arrancar(context.Background(), Red{
		Descargas: e.desc, Buscador: e.busc,
	})
	e.t.Cleanup(e.g.Detener)
}

// fuente arma una Fuente con un fichero por nombre, de tamano bytes cada uno.
func fuente(usuario, carpeta string, tamano int64, nombres ...string) puntuacion.Fuente {
	f := puntuacion.Fuente{
		ID: usuario + "|" + carpeta, Usuario: usuario, Carpeta: carpeta, Pistas: len(nombres),
		Ficheros: []puntuacion.Fichero{}, Faltan: []string{}, Avisos: []string{},
	}
	for _, n := range nombres {
		f.Ficheros = append(f.Ficheros, puntuacion.Fichero{Nombre: n, Ruta: carpeta + `\` + n, Tamano: tamano})
	}
	return f
}

// peticion crea una Peticion con la fuente dada y la carpeta final «Disco».
func (e *entorno) peticion(f puntuacion.Fuente, alternativas ...puntuacion.Fuente) Peticion {
	return Peticion{
		Busqueda: "busqueda-1", Fuente: f, Alternativas: alternativas,
		Artista: "Artista", Disco: "Disco", Destino: e.biblioteca, NombreCarpeta: "Disco",
		CarpetaDescargas: e.descargas, Servidor: servidorPrueba,
	}
}

func (e *entorno) crear(p Peticion) Trabajo {
	e.t.Helper()
	tr, err := e.g.Crear(p)
	if err != nil {
		e.t.Fatalf("Crear: %v", err)
	}
	return tr
}

func (e *entorno) trabajo(id string) Trabajo {
	for _, tr := range e.g.Listar() {
		if tr.ID == id {
			return tr
		}
	}
	e.t.Fatalf("el trabajo %s no está en Listar", id)
	return Trabajo{}
}

// esperar sondea cond hasta 3 s.
func esperar(t *testing.T, mensaje string, cond func() bool) {
	t.Helper()
	limite := time.Now().Add(3 * time.Second)
	for !cond() {
		if time.Now().After(limite) {
			t.Fatalf("no llegó a cumplirse: %s", mensaje)
		}
		time.Sleep(time.Millisecond)
	}
}

func (e *entorno) esperarEstado(id, estado string) Trabajo {
	e.t.Helper()
	esperar(e.t, "estado "+estado+" del trabajo", func() bool { return e.trabajo(id).Estado == estado })
	return e.trabajo(id)
}

func (e *entorno) esperarEncoladas(n int) {
	e.t.Helper()
	esperar(e.t, "descargas encoladas", func() bool { return e.desc.numEncoladas() >= n })
}

func (e *entorno) completarTodas() {
	for _, d := range e.desc.copiaVivas() {
		if d.fase() == descargas.EnCola {
			d.completar(e.t)
		}
	}
}

// ---- pruebas del gestor ----

func TestCrearYListar(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.crear(e.peticion(fuente("ana", `ana\Disco`, 100, "01.flac")))
	lista := e.g.Listar()
	if len(lista) != 1 || lista[0].ID != tr.ID {
		t.Fatalf("Listar = %+v", lista)
	}
	if len(tr.ID) != 12 || tr.Estado != EnCola || tr.Intento != 1 || tr.Creado != e.reloj.Ahora().Unix() {
		t.Fatalf("trabajo recién creado mal formado: %+v", tr)
	}
	if tr.Fuente.Usuario != "ana" || tr.Fuente.Carpeta != `ana\Disco` {
		t.Fatalf("fuente = %+v", tr.Fuente)
	}
	crudo, err := os.ReadFile(filepath.Join(e.datos, "trabajos.json"))
	if err != nil || !strings.Contains(string(crudo), `"servidor"`) || !strings.Contains(string(crudo), "secreto") {
		t.Fatalf("trabajos.json no lleva el servidor: %v %s", err, crudo)
	}
	api, _ := json.Marshal(lista)
	if strings.Contains(string(api), "servidor") || strings.Contains(string(api), "token") || strings.Contains(string(api), "secreto") {
		t.Fatalf("la API filtra datos de Plex: %s", api)
	}
}

func TestListarNuncaNilYOrden(t *testing.T) {
	e := nuevoEntorno(t, nil)
	if e.g.Listar() == nil {
		t.Fatal("Listar no debe devolver nil")
	}
	a := e.crear(e.peticion(fuente("a", `a\D`, 100, "01.flac")))
	e.reloj.Avanzar(time.Second)
	p := e.peticion(fuente("b", `b\D`, 100, "01.flac"))
	p.NombreCarpeta = "Otro"
	b := e.crear(p)
	lista := e.g.Listar()
	if lista[0].ID != a.ID || lista[1].ID != b.ID {
		t.Fatalf("los activos van por creado ascendente: %+v", lista)
	}
	activos, progreso := e.g.Resumen()
	if activos != 2 || progreso != 0 {
		t.Fatalf("Resumen = %d, %v", activos, progreso)
	}
}

func TestResumenProgreso(t *testing.T) {
	e := nuevoEntorno(t, nil)
	a := e.crear(e.peticion(fuente("a", `a\D`, 100, "01.flac")))
	e.g.mu.Lock()
	e.g.regs[0].Trabajo.Bytes, e.g.regs[0].Trabajo.Total = 50, 200
	e.g.mu.Unlock()
	if activos, p := e.g.Resumen(); activos != 1 || p != 0.25 {
		t.Fatalf("Resumen = %d, %v (trabajo %s)", activos, p, a.ID)
	}
}

func TestMaxActivosDos(t *testing.T) {
	e := nuevoEntorno(t, nil)
	nombres := []string{"u1", "u2", "u3"}
	for i, u := range nombres {
		p := e.peticion(fuente(u, u+`\Disco`, 100, "01.flac"))
		p.NombreCarpeta = "Disco" + u
		e.crear(p)
		e.reloj.Avanzar(time.Second * time.Duration(i+1))
	}
	e.arrancar()
	esperar(t, "dos consultas", func() bool { return e.desc.numConsultas() == 2 })
	time.Sleep(30 * time.Millisecond)
	if n := e.desc.numConsultas(); n != 2 {
		t.Fatalf("con MaxActivos 2 solo debe haber 2 consultas, hay %d", n)
	}
	esperar(t, "descargas de u1", func() bool { return len(e.desc.deUsuario("u1")) == 1 })
	e.desc.deUsuario("u1")[0].completar(t)
	esperar(t, "entra el tercero", func() bool { return e.desc.numConsultas() == 3 })
}

func TestCicloCompletoHastaListo(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.desc.autocompletar = true
	tr := e.crear(e.peticion(fuente("ana", `ana\Disco`, 100, "01.flac", "02.flac")))
	e.arrancar()
	fin := e.esperarEstado(tr.ID, Listo)
	if fin.Progreso != 1 || fin.Terminado == 0 || fin.Error != "" || fin.ClaveDisco == 0 {
		t.Fatalf("trabajo listo mal cerrado: %+v", fin)
	}
	if fin.RutaFinal != filepath.Join(e.biblioteca, "Disco") {
		t.Fatalf("RutaFinal = %q", fin.RutaFinal)
	}
	if _, err := os.Stat(filepath.Join(fin.RutaFinal, "01.flac")); err != nil {
		t.Fatalf("el fichero no llegó a la biblioteca: %v", err)
	}
	if h := e.g.Historial()["ana"]; h.Ok != 1 || h.Fallos != 0 {
		t.Fatalf("historial = %+v", h)
	}
	if e.px.numEscaneos() != 1 {
		t.Fatalf("escaneos = %d", e.px.numEscaneos())
	}
}

func TestCrearRechazos(t *testing.T) {
	e := nuevoEntorno(t, nil)
	p := e.peticion(fuente("ana", `ana\Disco`, 100, "01.flac"))
	p.RGMBID = "rg-1"
	e.crear(p)
	p2 := p
	p2.NombreCarpeta = "Otro"
	if _, err := e.g.Crear(p2); !errors.Is(err, ErrYaActivo) {
		t.Fatalf("mismo RGMBID: %v", err)
	}
	p3 := e.peticion(fuente("bob", `bob\Disco`, 100, "01.flac"))
	if err := os.Mkdir(filepath.Join(e.biblioteca, "Disco"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := e.g.Crear(p3); !errors.Is(err, ErrYaExiste) {
		t.Fatalf("carpeta existente: %v", err)
	}
}

func TestAlternativasGuardadasSeRecortan(t *testing.T) {
	e := nuevoEntorno(t, nil)
	var alts []puntuacion.Fuente
	for _, u := range []string{"a", "b", "c", "d", "e"} {
		alts = append(alts, fuente(u, u+`\D`, 100, "01.flac"))
	}
	e.crear(e.peticion(fuente("x", `x\D`, 100, "01.flac"), alts...))
	e.g.mu.Lock()
	n := len(e.g.regs[0].Alternativas)
	e.g.mu.Unlock()
	if n != MaxAlternativas {
		t.Fatalf("alternativas guardadas = %d, quiero %d", n, MaxAlternativas)
	}
}

func TestCarpetaDescargas(t *testing.T) {
	r := filepath.Join(t.TempDir(), "Rock")
	got, err := CarpetaDescargas("", []string{r})
	if want := filepath.Join(filepath.Dir(r), ".lauds-descargas"); err != nil || got != want {
		t.Fatalf("automática = %q, %v; quiero %q", got, err, want)
	}
	if _, err := CarpetaDescargas("rel", []string{r}); err == nil {
		t.Fatal("un ajuste relativo debe dar error")
	}
	if _, err := CarpetaDescargas("", nil); err == nil {
		t.Fatal("sin raíces debe dar error")
	}
	abs := filepath.Join(t.TempDir(), "x", "..", "descargas")
	got, err = CarpetaDescargas(abs, nil)
	if err != nil || got != filepath.Clean(abs) {
		t.Fatalf("ajuste absoluto = %q, %v", got, err)
	}
}

func TestListarConcurrenteADosCiclos(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.desc.autocompletar = true
	var ids []string
	for _, u := range []string{"u1", "u2"} {
		p := e.peticion(fuente(u, u+`\D`, 100, "01.flac"))
		p.NombreCarpeta = "Disco" + u
		ids = append(ids, e.crear(p).ID)
	}
	parar := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-parar:
				return
			default:
				e.g.Listar()
				e.g.Resumen()
			}
		}
	}()
	e.arrancar()
	for _, id := range ids {
		e.esperarEstado(id, Listo)
	}
	close(parar)
	wg.Wait()
}

// TestTrabajoNoPersisteLosFicheros (T67): trabajos.json guarda la lista del
// registro (registro.Ficheros) pero no la copia de Trabajo.Ficheros.
func TestTrabajoNoPersisteLosFicheros(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.crear(e.peticion(fuente("u", `u\D`, 100, "01.flac", "02.flac")))
	e.arrancar()
	e.esperarEncoladas(2)
	esperar(t, "los dos ficheros en el trabajo", func() bool { return len(e.trabajo(tr.ID).Ficheros) == 2 })
	e.g.mu.Lock()
	e.g.guardarTrabajos()
	e.g.mu.Unlock()

	datos, err := os.ReadFile(filepath.Join(e.datos, "trabajos.json"))
	if err != nil {
		t.Fatal(err)
	}
	var registros []map[string]json.RawMessage
	if err := json.Unmarshal(datos, &registros); err != nil {
		t.Fatal(err)
	}
	if _, ok := registros[0]["ficheros"]; !ok {
		t.Fatal("el registro debe seguir guardando su lista de ficheros")
	}
	var trabajo map[string]json.RawMessage
	if err := json.Unmarshal(registros[0]["trabajo"], &trabajo); err != nil {
		t.Fatal(err)
	}
	if _, ok := trabajo["ficheros"]; ok {
		t.Fatalf("Trabajo.Ficheros no debe persistirse: %s", trabajo["ficheros"])
	}
}

// TestTerminadoDaDeCadaFicheroSoloRutaYEstado (T67): un trabajo terminado no
// manda bytes ni totales, solo la ruta y el estado de cada fichero.
func TestTerminadoDaDeCadaFicheroSoloRutaYEstado(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.desc.autocompletar = true
	tr := e.crear(e.peticion(fuente("ana", `ana\Disco`, 100, "01.flac", "02.flac")))
	e.arrancar()
	fin := e.esperarEstado(tr.ID, Listo)
	if len(fin.Ficheros) != 2 {
		t.Fatalf("ficheros = %+v", fin.Ficheros)
	}
	for _, f := range fin.Ficheros {
		if f.Ruta == "" || f.Estado != "completa" || f.Total != 0 || f.Bytes != 0 || f.Posicion != 0 {
			t.Fatalf("un terminado debe mandar solo ruta y estado: %+v", f)
		}
	}
	api, err := json.Marshal(fin)
	if err != nil {
		t.Fatal(err)
	}
	var obj struct {
		Ficheros []map[string]json.RawMessage `json:"ficheros"`
	}
	if err := json.Unmarshal(api, &obj); err != nil {
		t.Fatal(err)
	}
	if len(obj.Ficheros) != 2 {
		t.Fatalf("el JSON de un terminado no trae los dos ficheros: %s", api)
	}
	for _, f := range obj.Ficheros {
		if _, ok := f["total"]; ok {
			t.Fatalf("un terminado no debe mandar total: %v", f)
		}
		if _, ok := f["bytes"]; ok {
			t.Fatalf("un terminado no debe mandar bytes: %v", f)
		}
		if _, ok := f["estado"]; !ok {
			t.Fatalf("falta el estado del fichero: %v", f)
		}
	}
}

// El aviso de la carpeta relativa le dice al usuario qué corregir: no puede
// acabar en «Error interno».
func TestCarpetaRelativaEsErrorParaElUsuario(t *testing.T) {
	var f *fallo.Error
	if !errors.As(errCarpetaRelativa("musica"), &f) || f.Estado != http.StatusBadRequest {
		t.Fatalf("error %v", errCarpetaRelativa("musica"))
	}
}
