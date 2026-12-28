package trabajos

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/soulseek/descargas"
	"lauds/modules/lauds/servidor/soulseek/procesado"
	"lauds/modules/lauds/servidor/soulseek/puntuacion"
)

// peticionSuelta arma la petición de una carpeta de la búsqueda libre: sin
// destino ni disco.
func (e *entorno) peticionSuelta(f puntuacion.Fuente) Peticion {
	return Peticion{
		Busqueda: "busqueda-1", Fuente: f, Suelto: true, Artista: "ana", Disco: "Carpeta",
		CarpetaDescargas: e.descargas, Servidor: servidorPrueba,
	}
}

// porProcesar baja una carpeta suelta hasta «por-procesar».
func (e *entorno) porProcesar(nombres ...string) Trabajo {
	e.t.Helper()
	e.desc.autocompletar = true
	tr := e.crear(e.peticionSuelta(fuente("ana", `@@ana\Carpeta`, 100, nombres...)))
	e.arrancar()
	return e.esperarEstado(tr.ID, PorProcesar)
}

func (e *entorno) carpetaDe(tr Trabajo) string { return filepath.Join(e.descargas, tr.ID) }

// peticionProcesar es la petición típica de un disco de dos pistas.
func (e *entorno) peticionProcesar() PeticionProcesar {
	return PeticionProcesar{
		Artista: "Pixies", Disco: "Doolittle", Anio: 1989, RGMBID: "11111111-1111-1111-1111-111111111111",
		Pistas: []PistaProceso{
			{Ruta: "01 - Uno.flac", Disco: 1, Numero: 1, Titulo: "Debaser", Artista: "Pixies"},
			{Ruta: "02 - Dos.flac", Disco: 1, Numero: 2, Titulo: "Tame", Artista: "Pixies"},
		},
		Destino: e.biblioteca, NombreCarpeta: "Pixies - 1989 - Doolittle", Servidor: servidorPrueba,
	}
}

func pngDe(t *testing.T, lado int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, lado, lado))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func nombresEn(t *testing.T, carpeta string) []string {
	t.Helper()
	var nombres []string
	err := filepath.WalkDir(carpeta, func(ruta string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(carpeta, ruta)
			nombres = append(nombres, filepath.ToSlash(rel))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(nombres)
	return nombres
}

func TestSueltoQuedaPorProcesarSinMoverNiEscanear(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.porProcesar("01 - Uno.flac", "02 - Dos.flac")
	if !tr.Suelto || tr.Artista != "ana" || tr.Disco != "Carpeta" || tr.Progreso != 1 || tr.Error != "" {
		t.Errorf("trabajo = %+v", tr)
	}
	if got := nombresEn(t, e.carpetaDe(tr)); !reflect.DeepEqual(got, []string{"01 - Uno.flac", "02 - Dos.flac"}) {
		t.Errorf("la carpeta de trabajo tiene %v", got)
	}
	if got := nombresEn(t, e.biblioteca); len(got) != 0 {
		t.Errorf("no debe moverse nada a la biblioteca: %v", got)
	}
	if e.px.numEscaneos() != 0 {
		t.Errorf("escaneos = %d", e.px.numEscaneos())
	}
	if activos, _ := e.g.Resumen(); activos != 0 {
		t.Errorf("activos = %d, por-procesar no cuenta", activos)
	}
}

func TestSueltoNoTieneFuentesAlternativas(t *testing.T) {
	e := nuevoEntorno(t, nil)
	v := registro{Alternativas: []puntuacion.Fuente{fuente("otro", `@@o\X`, 1, "01.flac")}}
	v.Trabajo.Suelto = true
	if c := e.g.candidatas(v, Red{}, nil); len(c) != 0 {
		t.Errorf("candidatas = %v", c)
	}
}

func TestPorProcesarNoCuentaParaElLimiteDeActivos(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.desc.autocompletar = true
	var ids []string
	for i, u := range []string{"u1", "u2", "u3"} {
		ids = append(ids, e.crear(e.peticionSuelta(fuente(u, `@@`+u+`\C`, 100, "01.flac"))).ID)
		e.reloj.Avanzar(time.Second * time.Duration(i+1))
	}
	e.arrancar()
	for _, id := range ids {
		e.esperarEstado(id, PorProcesar)
	}
}

func TestPorProcesarSobreviveAlReinicioSinLanzarse(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.porProcesar("01.flac")
	e.g.Detener()
	otro, err := Nuevo(Opciones{Carpeta: e.datos})
	if err != nil {
		t.Fatal(err)
	}
	lista := otro.Listar()
	if len(lista) != 1 || lista[0].ID != tr.ID || lista[0].Estado != PorProcesar || !lista[0].Suelto {
		t.Fatalf("lista = %+v", lista)
	}
	otro.Arrancar(ctxPrueba, Red{Descargas: e.desc, Buscador: e.busc})
	defer otro.Detener()
	// Un trabajo normal sirve de señal de que el arranque ya recorrió la lista.
	normal, err := otro.Crear(e.peticion(fuente("ana", `ana\Disco`, 100, "01.flac")))
	if err != nil {
		t.Fatal(err)
	}
	esperar(t, "el trabajo normal sale de la cola", func() bool {
		for _, x := range otro.Listar() {
			if x.ID == normal.ID {
				return x.Estado != EnCola
			}
		}
		return false
	})
	for _, x := range otro.Listar() {
		if x.ID == tr.ID && x.Estado != PorProcesar {
			t.Fatalf("un por-procesar no se lanza al arrancar y está %s", x.Estado)
		}
	}
}

func TestProcesarEtiquetaRenombraBorraBasuraYMueve(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.porProcesar("01 - Uno.flac", "02 - Dos.flac")
	carpeta := e.carpetaDe(tr)
	escribir(t, filepath.Join(carpeta, "Thumbs.db"), "x")
	escribir(t, filepath.Join(carpeta, "Pixies.url"), "x")
	escribir(t, filepath.Join(carpeta, "album.cue"), "x")
	escribir(t, filepath.Join(carpeta, "rip.log"), "x")
	if err := os.WriteFile(filepath.Join(carpeta, "folder.png"), pngDe(t, 600), 0o644); err != nil {
		t.Fatal(err)
	}

	tp, err := e.g.Procesar(tr.ID, e.peticionProcesar())
	if err != nil {
		t.Fatalf("Procesar: %v", err)
	}
	if tp.Estado == PorProcesar || tp.Artista != "Pixies" || tp.Anio != 1989 || tp.NombreCarpeta != "Pixies - 1989 - Doolittle" {
		t.Errorf("trabajo devuelto = %+v", tp)
	}
	fin := e.esperarEstado(tr.ID, Listo)

	final := filepath.Join(e.biblioteca, "Pixies - 1989 - Doolittle")
	if fin.RutaFinal != final {
		t.Errorf("RutaFinal = %q", fin.RutaFinal)
	}
	quiero := []string{"01 - Pixies - Debaser.flac", "02 - Pixies - Tame.flac", "album.cue", "cover.png", "rip.log"}
	if got := nombresEn(t, final); !reflect.DeepEqual(got, quiero) {
		t.Errorf("ficheros finales = %v, quiero %v", got, quiero)
	}
	if e.px.numEscaneos() != 1 {
		t.Errorf("escaneos = %d", e.px.numEscaneos())
	}
	if len(e.et.escrituras) != 2 {
		t.Fatalf("escrituras = %d", len(e.et.escrituras))
	}
	c := e.et.escrituras[0].c
	if *c.ArtistaDisco != "Pixies" || *c.Disco != "Doolittle" || *c.Anio != 1989 || *c.NumeroPista != 1 ||
		*c.NumeroDisco != 1 || *c.Titulo != "Debaser" || *c.Artista != "Pixies" ||
		*c.MBIDGrupo != "11111111-1111-1111-1111-111111111111" || *c.Compilacion {
		t.Errorf("cambios de la primera pista = %+v", c)
	}
	if _, err := os.Stat(carpeta); !os.IsNotExist(err) {
		t.Errorf("la carpeta de trabajo debía irse con el movimiento: %v", err)
	}
}

// Un disco suelto de varios artistas lleva «Various Artists» y la marca (tarea 42).
func TestProcesarRecopilatorio(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.porProcesar("01 - Uno - Canción Uno.flac", "02 - Dos - Canción Dos.flac")
	p := e.peticionProcesar()
	p.Artista = "Varios"
	p.NombreCarpeta = "Various Artists - 2001 - Recopilatorio"
	p.Pistas = []PistaProceso{
		{Ruta: "01 - Uno - Canción Uno.flac", Disco: 1, Numero: 1, Titulo: "Canción Uno", Artista: "Uno"},
		{Ruta: "02 - Dos - Canción Dos.flac", Disco: 1, Numero: 2, Titulo: "Canción Dos", Artista: "Dos"},
	}
	if _, err := e.g.Procesar(tr.ID, p); err != nil {
		t.Fatal(err)
	}
	fin := e.esperarEstado(tr.ID, Listo)
	if len(e.et.escrituras) != 2 {
		t.Fatalf("escrituras = %d", len(e.et.escrituras))
	}
	for _, w := range e.et.escrituras {
		if *w.c.ArtistaDisco != procesado.ArtistaVarios || !*w.c.Compilacion {
			t.Errorf("escritura %s = %+v", w.nombre, w.c)
		}
	}
	// La carpeta final usa «Various Artists - Año - Disco».
	final := filepath.Join(e.biblioteca, p.NombreCarpeta)
	if fin.RutaFinal != final {
		t.Errorf("RutaFinal = %q, quiero %q", fin.RutaFinal, final)
	}
	if got := nombresEn(t, final); !reflect.DeepEqual(got, []string{"01 - Uno - Canción Uno.flac", "02 - Dos - Canción Dos.flac"}) {
		t.Errorf("ficheros finales = %v", got)
	}
}

// En un recopilatorio, una pista sin artista se escribe sin ARTIST, no con
// «Various Artists» (tarea 42, revisión).
func TestProcesarRecopilatorioDejaVacioElArtistaQueFalta(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.porProcesar("01 - Uno - Canción Uno.flac", "02 - Tema.flac")
	p := e.peticionProcesar()
	p.Artista = "Varios"
	p.NombreCarpeta = "Various Artists - 2001 - Recopilatorio"
	p.Pistas = []PistaProceso{
		{Ruta: "01 - Uno - Canción Uno.flac", Disco: 1, Numero: 1, Titulo: "Canción Uno", Artista: "Uno"},
		{Ruta: "02 - Tema.flac", Disco: 1, Numero: 2, Titulo: "Tema", Artista: ""},
	}
	if _, err := e.g.Procesar(tr.ID, p); err != nil {
		t.Fatal(err)
	}
	e.esperarEstado(tr.ID, Listo)
	if len(e.et.escrituras) != 2 {
		t.Fatalf("escrituras = %d", len(e.et.escrituras))
	}
	for _, w := range e.et.escrituras {
		if !*w.c.Compilacion || *w.c.ArtistaDisco != procesado.ArtistaVarios {
			t.Errorf("escritura %s = %+v", w.nombre, w.c)
		}
		if w.nombre == "02 - Tema.flac" && *w.c.Artista != "" {
			t.Errorf("la pista sin artista quedó con %q", *w.c.Artista)
		}
	}
}

func TestProcesarNoReescribeUnCoverYaBueno(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.porProcesar("01 - Uno.flac", "02 - Dos.flac")
	original := pngDe(t, 600)
	if err := os.WriteFile(filepath.Join(e.carpetaDe(tr), "cover.png"), original, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := e.g.Procesar(tr.ID, e.peticionProcesar()); err != nil {
		t.Fatal(err)
	}
	e.esperarEstado(tr.ID, Listo)
	final := filepath.Join(e.biblioteca, "Pixies - 1989 - Doolittle")
	if datos, _ := os.ReadFile(filepath.Join(final, "cover.png")); !bytes.Equal(datos, original) {
		t.Error("el cover.png que ya valía no debe reescribirse")
	}
	if got := nombresEn(t, final); len(got) != 3 {
		t.Errorf("ficheros finales = %v", got)
	}
}

func TestProcesarCoverDeCoverArtSiLaLocalEsPequena(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.mb.portada, e.mb.mime = pngDe(t, 800), "image/png"
	tr := e.porProcesar("01 - Uno.flac", "02 - Dos.flac")
	if err := os.WriteFile(filepath.Join(e.carpetaDe(tr), "folder.png"), pngDe(t, 200), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := e.g.Procesar(tr.ID, e.peticionProcesar()); err != nil {
		t.Fatal(err)
	}
	e.esperarEstado(tr.ID, Listo)
	datos, err := os.ReadFile(filepath.Join(e.biblioteca, "Pixies - 1989 - Doolittle", "cover.png"))
	if err != nil || !bytes.Equal(datos, e.mb.portada) {
		t.Errorf("cover.png = %d bytes (%v), se esperaba la de Cover Art Archive", len(datos), err)
	}
}

func TestProcesarDiscosMultiplesVanEnCDn(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.porProcesar(`CD1\01 - Uno.flac`, `CD2\01 - Tres.flac`)
	p := e.peticionProcesar()
	p.Pistas = []PistaProceso{
		{Ruta: "CD1/01 - Uno.flac", Disco: 1, Numero: 1, Titulo: "Uno", Artista: "Pixies"},
		{Ruta: "CD2/01 - Tres.flac", Disco: 2, Numero: 1, Titulo: "Tres", Artista: "Pixies"},
	}
	if _, err := e.g.Procesar(tr.ID, p); err != nil {
		t.Fatal(err)
	}
	e.esperarEstado(tr.ID, Listo)
	got := nombresEn(t, filepath.Join(e.biblioteca, p.NombreCarpeta))
	if !reflect.DeepEqual(got, []string{"CD1/01 - Pixies - Uno.flac", "CD2/01 - Pixies - Tres.flac"}) {
		t.Errorf("ficheros finales = %v", got)
	}
}

func TestProcesarDiscoUnicoSacaLasPistasDeSusSubcarpetas(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.porProcesar(`CD1\01 - Uno.flac`)
	p := e.peticionProcesar()
	p.Pistas = []PistaProceso{{Ruta: "CD1/01 - Uno.flac", Disco: 1, Numero: 1, Titulo: "Uno", Artista: "Pixies"}}
	if _, err := e.g.Procesar(tr.ID, p); err != nil {
		t.Fatal(err)
	}
	e.esperarEstado(tr.ID, Listo)
	got := nombresEn(t, filepath.Join(e.biblioteca, p.NombreCarpeta))
	if !reflect.DeepEqual(got, []string{"01 - Pixies - Uno.flac"}) {
		t.Errorf("ficheros finales = %v (la carpeta CD1 vacía debía irse)", got)
	}
}

func TestProcesarRechazos(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.porProcesar("01 - Uno.flac", "02 - Dos.flac")
	casos := []struct {
		nombre  string
		cambiar func(*PeticionProcesar)
		quiero  error
	}{
		{"sin pistas", func(p *PeticionProcesar) { p.Pistas = nil }, ErrProcesoInvalido},
		{"ruta fuera", func(p *PeticionProcesar) { p.Pistas[0].Ruta = "../x.flac" }, ErrProcesoInvalido},
		{"ruta absoluta", func(p *PeticionProcesar) { p.Pistas[0].Ruta = "/etc/x.flac" }, ErrProcesoInvalido},
		{"no existe", func(p *PeticionProcesar) { p.Pistas[0].Ruta = "99.flac" }, ErrProcesoInvalido},
		{"no es audio", func(p *PeticionProcesar) { p.Pistas[0].Ruta = "nota.txt" }, ErrProcesoInvalido},
		{"número 0", func(p *PeticionProcesar) { p.Pistas[0].Numero = 0 }, ErrProcesoInvalido},
		{"ruta repetida", func(p *PeticionProcesar) { p.Pistas[1].Ruta = p.Pistas[0].Ruta }, ErrProcesoInvalido},
		{"mismo nombre final", func(p *PeticionProcesar) { p.Pistas[1].Numero, p.Pistas[1].Titulo = 1, "Debaser" }, ErrProcesoInvalido},
		{"destino ocupado", func(p *PeticionProcesar) { p.NombreCarpeta = "ocupada" }, ErrYaExiste},
	}
	escribir(t, filepath.Join(e.carpetaDe(tr), "nota.txt"), "x")
	// Un audio real fuera de la carpeta del trabajo: solo la comprobación de
	// rutas locales lo rechaza, no su ausencia.
	fuera := filepath.Join(e.descargas, "fuera.flac")
	escribir(t, fuera, "ajeno")
	casos[1].cambiar = func(p *PeticionProcesar) { p.Pistas[0].Ruta = "../fuera.flac" }
	casos[2].cambiar = func(p *PeticionProcesar) { p.Pistas[0].Ruta = filepath.ToSlash(fuera) }
	if err := os.Mkdir(filepath.Join(e.biblioteca, "ocupada"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, c := range casos {
		p := e.peticionProcesar()
		c.cambiar(&p)
		if _, err := e.g.Procesar(tr.ID, p); !errors.Is(err, c.quiero) {
			t.Errorf("%s: error = %v, quiero %v", c.nombre, err, c.quiero)
		}
	}
	if x := e.trabajo(tr.ID); x.Estado != PorProcesar {
		t.Errorf("tras los rechazos el trabajo sigue por procesar y está %s", x.Estado)
	}
	if b, err := os.ReadFile(fuera); err != nil || string(b) != "ajeno" {
		t.Errorf("el fichero de fuera no debía tocarse: %q, %v", b, err)
	}
	if _, err := e.g.Procesar("noexiste", e.peticionProcesar()); !errors.Is(err, ErrNoExiste) {
		t.Errorf("trabajo inexistente: %v", err)
	}
}

func TestProcesarSoloUnPorProcesar(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.crear(e.peticion(fuente("ana", `ana\Disco`, 100, "01.flac")))
	if _, err := e.g.Procesar(tr.ID, e.peticionProcesar()); !errors.Is(err, ErrNoProcesable) {
		t.Errorf("error = %v", err)
	}
}

func TestDescartarPorProcesarBorraSuCarpeta(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.porProcesar("01.flac")
	if err := e.g.Cancelar(tr.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(e.carpetaDe(tr)); !os.IsNotExist(err) {
		t.Errorf("la carpeta de trabajo debía borrarse: %v", err)
	}
	if lista := e.g.Listar(); len(lista) != 0 {
		t.Errorf("el trabajo debía quitarse de la lista: %+v", lista)
	}
}

func TestLimpiarTerminadosDejaLosPorProcesar(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.porProcesar("01.flac")
	if err := e.g.LimpiarTerminados(); err != nil {
		t.Fatal(err)
	}
	if x := e.trabajo(tr.ID); x.Estado != PorProcesar {
		t.Errorf("estado = %s", x.Estado)
	}
}

func TestFalloAlEtiquetarYReintentarVuelveAPorProcesar(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.porProcesar("01 - Uno.flac", "02 - Dos.flac")
	e.et.errEscribir = errors.New("disco lleno")
	if _, err := e.g.Procesar(tr.ID, e.peticionProcesar()); err != nil {
		t.Fatal(err)
	}
	fallido := e.esperarEstado(tr.ID, Fallido)
	if !strings.Contains(fallido.Error, "No se pudo etiquetar 01 - Uno.flac") {
		t.Errorf("error = %q", fallido.Error)
	}
	re, err := e.g.Reintentar(tr.ID)
	if err != nil || re.Estado != PorProcesar || re.Error != "" {
		t.Fatalf("Reintentar = %+v, %v", re, err)
	}
	e.et.errEscribir = nil
	if _, err := e.g.Procesar(tr.ID, e.peticionProcesar()); err != nil {
		t.Fatal(err)
	}
	e.esperarEstado(tr.ID, Listo)
}

// Un suelto que falla al bajar no tiene destino todavía: reintentarlo vuelve a
// ponerlo en cola en vez de exigir una ruta absoluta.
func TestReintentarSueltoSinDestinoVuelveACola(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.crear(e.peticionSuelta(fuente("a", `a\D`, 100, "01.flac")))
	e.arrancar()
	e.primeraViva("a").fijar(func(i *descargas.Instantanea) { i.Fase, i.Error = descargas.Fallida, "disco lleno" })
	e.esperarEstado(tr.ID, Fallido)
	re, err := e.g.Reintentar(tr.ID)
	if err != nil || re.Estado != EnCola || re.Error != "" {
		t.Fatalf("Reintentar = %+v, %v", re, err)
	}
}

func TestReintentarSinCarpetaDeTrabajoDaError(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.porProcesar("01 - Uno.flac", "02 - Dos.flac")
	e.et.errEscribir = errors.New("disco lleno")
	if _, err := e.g.Procesar(tr.ID, e.peticionProcesar()); err != nil {
		t.Fatal(err)
	}
	e.esperarEstado(tr.ID, Fallido)
	if err := os.RemoveAll(e.carpetaDe(tr)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.g.Reintentar(tr.ID); err == nil || !strings.Contains(err.Error(), "ya no existe") {
		t.Errorf("error = %v", err)
	}
}

func TestRenombrarPermiteIntercambiarNombres(t *testing.T) {
	dir := t.TempDir()
	escribir(t, filepath.Join(dir, "01 - A - Dos.flac"), "dos")
	escribir(t, filepath.Join(dir, "02 - A - Uno.flac"), "uno")
	pistas := []PistaProceso{
		{Ruta: "01 - A - Dos.flac", Disco: 1, Numero: 2, Titulo: "Dos", Artista: "A"},
		{Ruta: "02 - A - Uno.flac", Disco: 1, Numero: 1, Titulo: "Uno", Artista: "A"},
	}
	if err := renombrarPistas(dir, pistas); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "01 - A - Uno.flac")); string(b) != "uno" {
		t.Errorf("01 = %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "02 - A - Dos.flac")); string(b) != "dos" {
		t.Errorf("02 = %q", b)
	}
}

func TestRenombrarNoPisaUnFicheroAjeno(t *testing.T) {
	dir := t.TempDir()
	escribir(t, filepath.Join(dir, "a.flac"), "a")
	escribir(t, filepath.Join(dir, "01 - A - Uno.flac"), "ajeno")
	pistas := []PistaProceso{{Ruta: "a.flac", Disco: 1, Numero: 1, Titulo: "Uno", Artista: "A"}}
	if err := renombrarPistas(dir, pistas); err == nil || !strings.Contains(err.Error(), "ya hay un fichero") {
		t.Errorf("error = %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "01 - A - Uno.flac")); string(b) != "ajeno" {
		t.Error("el fichero ajeno no debe tocarse")
	}
	if b, err := os.ReadFile(filepath.Join(dir, "a.flac")); err != nil || string(b) != "a" {
		t.Errorf("la pista debía seguir en su sitio, sin quedarse con un temporal: %q, %v", b, err)
	}
}

func TestBorrarBasuraConservaCueLogEImagenes(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"Thumbs.db", "x.url", "y.lnk", "setup.exe", "desktop.ini", "sub/Album.db", "a.cue", "b.log", "c.jpg", "d.flac"} {
		escribir(t, filepath.Join(dir, filepath.FromSlash(n)), "x")
	}
	if err := borrarBasura(dir); err != nil {
		t.Fatal(err)
	}
	if got := nombresEn(t, dir); !reflect.DeepEqual(got, []string{"a.cue", "b.log", "c.jpg", "d.flac"}) {
		t.Errorf("quedan %v", got)
	}
}

// renombrarPistas trabaja sobre una carpeta de disco: sin gestor.
func carpetaConPistas(t *testing.T, nombres ...string) string {
	t.Helper()
	carpeta := t.TempDir()
	for _, n := range nombres {
		escribir(t, filepath.Join(carpeta, n), "contenido "+n)
	}
	return carpeta
}
func TestRenombrarReanudaDesdeElTemporalDeUnCorte(t *testing.T) {
	carpeta := carpetaConPistas(t, "02.flac", nombreTemporal+"0.flac")
	pistas := []PistaProceso{
		{Ruta: "01.flac", Disco: 1, Numero: 1, Titulo: "Uno", Artista: "Pixies"},
		{Ruta: "02.flac", Disco: 1, Numero: 2, Titulo: "Dos", Artista: "Pixies"},
	}
	if err := renombrarPistas(carpeta, pistas); err != nil {
		t.Fatal(err)
	}
	quiero := []string{"01 - Pixies - Uno.flac", "02 - Pixies - Dos.flac"}
	if got := nombresEn(t, carpeta); !reflect.DeepEqual(got, quiero) {
		t.Errorf("ficheros = %v, quiero %v", got, quiero)
	}
	b, _ := os.ReadFile(filepath.Join(carpeta, quiero[0]))
	if string(b) != "contenido "+nombreTemporal+"0.flac" {
		t.Errorf("la pista 1 debía salir del temporal: %q", b)
	}
}

// caratulasFijas es un resolver de carátulas elegidas a mano (T41): devuelve
// siempre los mismos bytes y apunta lo que se le pidió.
type caratulasFijas struct {
	datos  []byte
	mime   string
	pedido CaratulaForzada
}

func (c *caratulasFijas) ResolverCaratula(_ context.Context, f CaratulaForzada) (procesado.Elegida, error) {
	c.pedido = f
	return procesado.Elegida{
		Caratula: procesado.Caratula{Origen: f.Origen, Ancho: 800, Alto: 800},
		Datos:    c.datos, Mime: c.mime, Ext: "png",
	}, nil
}

// caratulasRotas falla siempre al resolver la carátula elegida (T41).
type caratulasRotas struct{}

func (caratulasRotas) ResolverCaratula(context.Context, CaratulaForzada) (procesado.Elegida, error) {
	return procesado.Elegida{}, errors.New("Cover Art Archive no responde")
}

// La carátula elegida a mano gana al arte local aunque la carpeta traiga una
// imagen, y las otras portadas de la descarga se borran (T41).
func TestProcesarCaratulaElegidaGanaAlArteLocal(t *testing.T) {
	elegida := pngDe(t, 700)
	local := pngDe(t, 600)
	fijas := &caratulasFijas{datos: elegida, mime: "image/png"}
	e := nuevoEntorno(t, func(o *Opciones) { o.Caratulas = fijas })
	tr := e.porProcesar("01 - Uno.flac", "02 - Dos.flac")
	carpeta := e.carpetaDe(tr)
	for nombre, datos := range map[string][]byte{"folder.png": local, "front.jpg": local, "albumart1.jpg": local} {
		if err := os.WriteFile(filepath.Join(carpeta, nombre), datos, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p := e.peticionProcesar()
	p.Caratula = &CaratulaForzada{Origen: "musicbrainz", RGMBID: "11111111-1111-1111-1111-111111111111"}
	if _, err := e.g.Procesar(tr.ID, p); err != nil {
		t.Fatalf("Procesar: %v", err)
	}
	e.esperarEstado(tr.ID, Listo)
	final := filepath.Join(e.biblioteca, p.NombreCarpeta)
	datos, err := os.ReadFile(filepath.Join(final, "cover.png"))
	if err != nil || !bytes.Equal(datos, elegida) {
		t.Errorf("cover.png = %d bytes (%v), se esperaba la carátula elegida", len(datos), err)
	}
	for _, nombre := range []string{"folder.png", "front.jpg", "albumart1.jpg"} {
		if _, err := os.Stat(filepath.Join(final, nombre)); !os.IsNotExist(err) {
			t.Errorf("%s debía borrarse al escribir la elegida: %v", nombre, err)
		}
	}
	if fijas.pedido.Origen != "musicbrainz" || fijas.pedido.RGMBID == "" {
		t.Errorf("el resolver recibió %+v", fijas.pedido)
	}
}

// La carátula propia que el usuario subió gana al arte de la carpeta al
// procesar, aunque la de la carpeta sea mayor, y no viaja a la biblioteca (T65).
func TestProcesarUsaLaCaratulaPropia(t *testing.T) {
	propia := pngDe(t, 700)
	local := pngDe(t, 900)
	e := nuevoEntorno(t, nil)
	tr := e.porProcesar("01 - Uno.flac", "02 - Dos.flac")
	carpeta := e.carpetaDe(tr)
	if err := os.WriteFile(filepath.Join(carpeta, "cover.png"), local, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := e.g.GuardarCaratulaPropia(tr.ID, "png", propia); err != nil {
		t.Fatalf("GuardarCaratulaPropia: %v", err)
	}
	p := e.peticionProcesar()
	if _, err := e.g.Procesar(tr.ID, p); err != nil {
		t.Fatalf("Procesar: %v", err)
	}
	e.esperarEstado(tr.ID, Listo)
	final := filepath.Join(e.biblioteca, p.NombreCarpeta)
	datos, err := os.ReadFile(filepath.Join(final, "cover.png"))
	if err != nil || !bytes.Equal(datos, propia) {
		t.Errorf("cover.png = %d bytes (%v), se esperaba la carátula propia", len(datos), err)
	}
	if _, err := os.Stat(filepath.Join(final, procesado.NombreCaratulaPropia+".png")); !os.IsNotExist(err) {
		t.Errorf("la carátula propia no debe viajar a la biblioteca: %v", err)
	}
}

// Con una carátula forzada y una propia, gana la forzada (T65): elegir después
// otra candidata la sustituye.
func TestProcesarCaratulaForzadaGanaALaPropia(t *testing.T) {
	forzada := pngDe(t, 600)
	propia := pngDe(t, 700)
	fijas := &caratulasFijas{datos: forzada, mime: "image/png"}
	e := nuevoEntorno(t, func(o *Opciones) { o.Caratulas = fijas })
	tr := e.porProcesar("01 - Uno.flac", "02 - Dos.flac")
	if err := e.g.GuardarCaratulaPropia(tr.ID, "png", propia); err != nil {
		t.Fatalf("GuardarCaratulaPropia: %v", err)
	}
	p := e.peticionProcesar()
	p.Caratula = &CaratulaForzada{Origen: "musicbrainz", RGMBID: "11111111-1111-1111-1111-111111111111"}
	if _, err := e.g.Procesar(tr.ID, p); err != nil {
		t.Fatalf("Procesar: %v", err)
	}
	e.esperarEstado(tr.ID, Listo)
	final := filepath.Join(e.biblioteca, p.NombreCarpeta)
	datos, err := os.ReadFile(filepath.Join(final, "cover.png"))
	if err != nil || !bytes.Equal(datos, forzada) {
		t.Errorf("cover.png = %d bytes (%v), se esperaba la forzada", len(datos), err)
	}
}

// Guardar la propia solo vale para un trabajo que espera en «Procesar» (T65).
func TestGuardarCaratulaPropiaFueraDePorProcesarDa409(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.crear(e.peticionSuelta(fuente("ana", `@@ana\Carpeta`, 100, "01.flac")))
	if err := e.g.GuardarCaratulaPropia(tr.ID, "png", pngDe(t, 8)); !errors.Is(err, ErrNoProcesable) {
		t.Fatalf("GuardarCaratulaPropia = %v, se esperaba ErrNoProcesable", err)
	}
}

// procesadoEnCola inyecta un trabajo ya procesado y en cola, con su carpeta y
// una pista de verdad, para probar el carril de procesados sin bajarlo (T85).
func (e *entorno) procesadoEnCola(id string) Trabajo {
	e.t.Helper()
	escribir(e.t, filepath.Join(e.descargas, id, "01 - Uno.flac"), "fLaC\x00\x00")
	tr := Trabajo{
		ID: id, Artista: "P", Disco: id, Estado: EnCola,
		Destino: e.biblioteca, NombreCarpeta: "Procesado " + id,
		Fuente: FuenteBreve{Usuario: "ana"}, Creado: e.reloj.Ahora().Unix(), Progreso: 1,
	}
	e.g.mu.Lock()
	e.g.regs = append(e.g.regs, &registro{
		Trabajo:          tr,
		Proceso:          &Proceso{Pistas: []PistaProceso{{Ruta: "01 - Uno.flac", Disco: 1, Numero: 1, Titulo: "Uno", Artista: "P"}}},
		CarpetaDescargas: e.descargas,
		Servidor:         servidorPrueba,
	})
	e.g.mu.Unlock()
	return tr
}

// Un procesado no ocupa ni espera huecos de descarga: con sus dos descargas
// activas, arranca igual (T85).
func TestProcesadoNoEsperaADosDescargasActivas(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.px.bloquear = make(chan struct{})
	var descargas []string
	for i, u := range []string{"u1", "u2", "u3"} {
		p := e.peticion(fuente(u, u+`\D`, 100, "01.flac"))
		p.NombreCarpeta = "Disco" + u
		descargas = append(descargas, e.crear(p).ID)
		e.reloj.Avanzar(time.Second * time.Duration(i+1))
	}
	p := e.procesadoEnCola("p1")
	e.arrancar()
	esperar(t, "dos descargas activas", func() bool { return e.desc.numConsultas() == 2 })
	esperar(t, "el procesado arranca con las descargas llenas", func() bool { return e.trabajo(p.ID).Estado == Escaneando })
	if n := e.desc.numConsultas(); n != 2 {
		t.Fatalf("las descargas siguen en dos: hay %d consultas", n)
	}
	if e.trabajo(descargas[2]).Estado != EnCola {
		t.Fatalf("la tercera descarga debe seguir en cola: %+v", e.trabajo(descargas[2]))
	}
}

// Un procesado no gasta hueco de descarga aunque esté por delante: con él ya
// escaneando, las dos descargas que llegan después arrancan igual (T85).
func TestProcesadoEscaneandoNoGastaHuecosDeDescarga(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.px.bloquear = make(chan struct{})
	p := e.procesadoEnCola("p1")
	e.arrancar()
	esperar(t, "el procesado escanea", func() bool { return e.trabajo(p.ID).Estado == Escaneando })
	if v := e.trabajo(p.ID); v.Progreso != 1 {
		t.Fatalf("el progreso de un procesado sigue en 1 durante todo el proceso: %+v", v)
	}
	for i, u := range []string{"u1", "u2"} {
		d := e.peticion(fuente(u, u+`\D`, 100, "01.flac"))
		d.NombreCarpeta = "Disco" + u
		e.crear(d)
		e.reloj.Avanzar(time.Second * time.Duration(i+1))
	}
	esperar(t, "las dos descargas arrancan con el procesado fuera", func() bool { return e.desc.numConsultas() == 2 })
}

// Los procesados tienen su propio límite (MaxProcesados 1 por defecto): el
// segundo espera a que acabe el primero (T85).
func TestDosProcesadosRespetanSuLimite(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.px.bloquear = make(chan struct{})
	p1 := e.procesadoEnCola("p1")
	e.reloj.Avanzar(time.Second)
	p2 := e.procesadoEnCola("p2")
	e.arrancar()
	esperar(t, "el primero procesa", func() bool { return e.trabajo(p1.ID).Estado == Escaneando })
	time.Sleep(30 * time.Millisecond)
	if got := e.trabajo(p2.ID).Estado; got != EnCola {
		t.Fatalf("con MaxProcesados 1 el segundo debe esperar en cola y está %s", got)
	}
}

// El JSON de un procesado en cola lo dice (`procesando`) y mantiene el progreso
// de bajado (1) durante todo el procesado (T85).
func TestProcesadoEnColaEnElJSONConProgresoBajado(t *testing.T) {
	e := nuevoEntorno(t, nil)
	p := e.procesadoEnCola("p1")
	descarga := e.crear(e.peticion(fuente("ana", `ana\Disco`, 100, "01.flac")))
	procesado := e.trabajo(p.ID)
	if !procesado.Procesando || procesado.Estado != EnCola || procesado.Progreso != 1 {
		t.Fatalf("un procesado en cola mal marcado: %+v", procesado)
	}
	if e.trabajo(descarga.ID).Procesando {
		t.Fatalf("una descarga no es un procesado: %+v", e.trabajo(descarga.ID))
	}
}

// Si la carátula elegida no baja, el trabajo guarda un aviso y se sigue con el
// arte local (T41).
func TestProcesarAvisaSiLaCaratulaElegidaNoBaja(t *testing.T) {
	local := pngDe(t, 600)
	e := nuevoEntorno(t, func(o *Opciones) { o.Caratulas = caratulasRotas{} })
	tr := e.porProcesar("01 - Uno.flac", "02 - Dos.flac")
	if err := os.WriteFile(filepath.Join(e.carpetaDe(tr), "cover.png"), local, 0o644); err != nil {
		t.Fatal(err)
	}
	p := e.peticionProcesar()
	p.Caratula = &CaratulaForzada{Origen: "musicbrainz", RGMBID: "11111111-1111-1111-1111-111111111111"}
	if _, err := e.g.Procesar(tr.ID, p); err != nil {
		t.Fatalf("Procesar: %v", err)
	}
	fin := e.esperarEstado(tr.ID, Listo)
	if !strings.Contains(fin.AvisoCaratula, "carátula elegida") {
		t.Errorf("AvisoCaratula = %q", fin.AvisoCaratula)
	}
	final := filepath.Join(e.biblioteca, p.NombreCarpeta)
	if datos, err := os.ReadFile(filepath.Join(final, "cover.png")); err != nil || !bytes.Equal(datos, local) {
		t.Errorf("debía seguir con el arte local: %d bytes (%v)", len(datos), err)
	}
}
