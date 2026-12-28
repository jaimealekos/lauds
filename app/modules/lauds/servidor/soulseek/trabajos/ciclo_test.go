package trabajos

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/ajustes"
	"lauds/modules/lauds/servidor/carpetas"
	"lauds/modules/lauds/servidor/soulseek/busqueda"
	"lauds/modules/lauds/servidor/soulseek/descargas"
	"lauds/modules/lauds/servidor/soulseek/protocolo"
)

// primeraEncolada espera a la primera descarga encolada y la devuelve.
func (e *entorno) primeraViva(usuario string) *fakeDescarga {
	e.t.Helper()
	esperar(e.t, "descarga de "+usuario, func() bool { return len(e.desc.deUsuario(usuario)) > 0 })
	return e.desc.deUsuario(usuario)[0]
}

func TestListaDeLaCarpetaFiltraYTraduceRutas(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.desc.carpetas["u"] = []protocolo.Carpeta{
		{Nombre: `@@u\Disco`, Ficheros: []protocolo.Fichero{
			{Ruta: "01.flac", Tamano: 100}, {Ruta: "cover.jpg", Tamano: 10}, {Ruta: "x.exe", Tamano: 10},
			{Ruta: "y.url", Tamano: 10}, {Ruta: "vacio.flac", Tamano: 0}, {Ruta: "info.db", Tamano: 10},
		}},
		{Nombre: `@@u\Disco\CD2`, Ficheros: []protocolo.Fichero{{Ruta: "01.flac", Tamano: 100}}},
		{Nombre: `@@u\OtroDisco`, Ficheros: []protocolo.Fichero{{Ruta: "02.flac", Tamano: 100}}},
	}
	tr := e.crear(e.peticion(fuente("u", `@@u\Disco`, 100, "01.flac")))
	e.arrancar()
	e.esperarEncoladas(3)
	time.Sleep(10 * time.Millisecond)

	base := filepath.Join(e.descargas, tr.ID)
	quiero := []encolada{
		{"u", `@@u\Disco\01.flac`, filepath.Join(base, "01.flac"), 100},
		{"u", `@@u\Disco\cover.jpg`, filepath.Join(base, "cover.jpg"), 10},
		{"u", `@@u\Disco\CD2\01.flac`, filepath.Join(base, "CD2", "01.flac"), 100},
	}
	e.desc.mu.Lock()
	defer e.desc.mu.Unlock()
	if len(e.desc.encoladas) != 3 {
		t.Fatalf("encoladas = %+v", e.desc.encoladas)
	}
	for i, q := range quiero {
		if e.desc.encoladas[i] != q {
			t.Errorf("encolada %d = %+v, quiero %+v", i, e.desc.encoladas[i], q)
		}
	}
}

func TestSinRespuestaDeCarpetaUsaLosFicherosDeLaFuente(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.crear(e.peticion(fuente("u", `u\Disco`, 100, "01.flac", "02.flac")))
	e.arrancar()
	e.esperarEncoladas(2)
	e.desc.mu.Lock()
	defer e.desc.mu.Unlock()
	if e.desc.encoladas[0].rutaRed != `u\Disco\01.flac` || e.desc.encoladas[1].rutaRed != `u\Disco\02.flac` {
		t.Fatalf("encoladas = %+v", e.desc.encoladas)
	}
}

func TestCarpetaSinAudioAbandonaLaFuente(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.desc.carpetas["u"] = []protocolo.Carpeta{{Nombre: `u\Disco`, Ficheros: []protocolo.Fichero{{Ruta: "cover.jpg", Tamano: 10}}}}
	tr := e.crear(e.peticion(fuente("u", `u\Disco`, 100, "01.flac")))
	e.arrancar()
	fin := e.esperarEstado(tr.ID, Fallido)
	if !strings.Contains(fin.Error, "no tiene audio") || e.g.Historial()["u"].Fallos != 1 {
		t.Fatalf("fin = %+v, historial = %+v", fin, e.g.Historial())
	}
}

func TestRutaLocalQuedaDentroDeLaCarpeta(t *testing.T) {
	base := filepath.Join(t.TempDir(), "id")
	casos := map[string]string{
		`u\Disco\..\..\evil.flac`: filepath.Join(base, "evil.flac"),
		`u\Disco\a/b.flac`:        filepath.Join(base, "a_b.flac"),
		`u\Disco\CD1\.\\01.flac`:  filepath.Join(base, "CD1", "01.flac"),
		"u\\Disco\\x\x00y.flac":   filepath.Join(base, "x_y.flac"),
	}
	for red, quiero := range casos {
		got, ok := rutaLocal(red, `u\Disco`, base)
		if !ok || got != quiero {
			t.Errorf("rutaLocal(%q) = %q, %v; quiero %q", red, got, ok, quiero)
		}
		rel, err := filepath.Rel(base, got)
		if err != nil || strings.HasPrefix(rel, "..") {
			t.Errorf("%q se sale de la carpeta del trabajo: %s", red, got)
		}
	}
	if _, ok := rutaLocal(`u\Disco\..`, `u\Disco`, base); ok {
		t.Error("una ruta sin tramos útiles no debe dar ruta local")
	}
}

func TestProgresoYPosicionEnCola(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.crear(e.peticion(fuente("u", `u\Disco`, 1000, "01.flac", "02.flac")))
	e.arrancar()
	e.esperarEncoladas(2)
	vivas := e.desc.copiaVivas()
	vivas[1].fijar(func(i *descargas.Instantanea) { i.Puesto = 7 })
	esperar(t, "esperando con puesto 7", func() bool {
		x := e.trabajo(tr.ID)
		return x.Estado == Esperando && x.PosicionCola != nil && *x.PosicionCola == 7
	})

	vivas[0].fijar(func(i *descargas.Instantanea) {
		i.Fase, i.Bytes, i.PrimerByte, i.Velocidad = descargas.Descargando, 500, e.reloj.Ahora(), 50
	})
	esperar(t, "descargando al 25 %", func() bool {
		x := e.trabajo(tr.ID)
		return x.Estado == Descargando && x.Progreso == 0.25 && x.Bytes == 500 && x.Total == 2000 && x.Velocidad == 50
	})
}

func TestAbandonoPorRechazoCambiaDeFuente(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.crear(e.peticion(fuente("a", `a\Disco`, 100, "01.flac", "02.flac"),
		fuente("b", `b\Disco`, 100, "01.flac", "02.flac"), fuente("c", `c\Disco`, 100, "01.flac", "02.flac")))
	e.arrancar()
	e.esperarEncoladas(2)
	vivas := e.desc.copiaVivas()
	vivas[0].fijar(func(i *descargas.Instantanea) { i.Fase, i.Error = descargas.Rechazada, "a no comparte eso" })
	e.esperarEncoladas(4)
	fin := e.trabajo(tr.ID)
	if fin.Intento != 2 || fin.Fuente.Usuario != "b" {
		t.Fatalf("trabajo = %+v", fin)
	}
	if e.g.Historial()["a"].Fallos != 1 {
		t.Fatalf("historial = %+v", e.g.Historial())
	}
	for _, d := range vivas {
		if d.fase() != descargas.Cancelada && d.fase() != descargas.Rechazada {
			t.Errorf("descarga sin cancelar: %v", d.fase())
		}
	}
	if vivas[1].fase() != descargas.Cancelada {
		t.Error("la otra descarga del usuario abandonado debía cancelarse")
	}
	esperar(t, "consulta al nuevo usuario", func() bool {
		e.desc.mu.Lock()
		defer e.desc.mu.Unlock()
		return e.desc.consultas[len(e.desc.consultas)-1] == "b"
	})
	entradas, _ := os.ReadDir(filepath.Join(e.descargas, tr.ID))
	if len(entradas) != 0 {
		t.Fatalf("la carpeta del trabajo debía estar vacía: %v", entradas)
	}
}

func TestAbandonoPorSinConexion(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.crear(e.peticion(fuente("a", `a\D`, 100, "01.flac"), fuente("b", `b\D`, 100, "01.flac")))
	e.arrancar()
	d := e.primeraViva("a")
	d.fijar(func(i *descargas.Instantanea) {
		i.SinConexionDesde = e.reloj.Ahora().Add(-TopeDesconexion + time.Second)
	})
	time.Sleep(30 * time.Millisecond)
	if e.trabajo(tr.ID).Intento != 1 {
		t.Fatal("a 9 min 59 s no se abandona")
	}
	e.reloj.Avanzar(time.Second)
	esperar(t, "abandono a los 10 min", func() bool { return e.trabajo(tr.ID).Intento == 2 })
}

func TestAbandonoPorAtasco(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.crear(e.peticion(fuente("a", `a\D`, 100, "01.flac"), fuente("b", `b\D`, 100, "01.flac")))
	e.arrancar()
	e.primeraViva("a").fijar(func(i *descargas.Instantanea) {
		i.Fase, i.Causa, i.Error = descargas.Reintentando, descargas.Atasco, "Sin datos de a durante 90 s"
	})
	esperar(t, "cambio de fuente por atasco", func() bool { return e.trabajo(tr.ID).Fuente.Usuario == "b" })
}

func TestAbandonoPorNoEmpezar(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.crear(e.peticion(fuente("a", `a\D`, 100, "01.flac"), fuente("b", `b\D`, 100, "01.flac")))
	e.arrancar()
	e.primeraViva("a")
	e.reloj.Avanzar(TopeSinEmpezar)
	esperar(t, "abandono a los 30 min", func() bool { return e.trabajo(tr.ID).Intento == 2 })
}

func TestConPrimerByteNoSeAbandonaPorLentitud(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.crear(e.peticion(fuente("a", `a\D`, 100, "01.flac"), fuente("b", `b\D`, 100, "01.flac")))
	e.arrancar()
	e.primeraViva("a").fijar(func(i *descargas.Instantanea) {
		i.Fase, i.PrimerByte = descargas.Descargando, e.reloj.Ahora()
	})
	e.reloj.Avanzar(31 * time.Minute)
	time.Sleep(30 * time.Millisecond)
	if x := e.trabajo(tr.ID); x.Intento != 1 || x.Estado != Descargando {
		t.Fatalf("trabajo = %+v", x)
	}
}

func TestFallidaEsFalloLocalSinCambiarDeFuente(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.crear(e.peticion(fuente("a", `a\D`, 100, "01.flac"), fuente("b", `b\D`, 100, "01.flac")))
	e.arrancar()
	e.primeraViva("a").fijar(func(i *descargas.Instantanea) {
		i.Fase, i.Causa, i.Error = descargas.Fallida, descargas.Disco, "No se pudo escribir: disco lleno"
	})
	fin := e.esperarEstado(tr.ID, Fallido)
	if fin.Error != "No se pudo escribir: disco lleno" || fin.Intento != 1 || fin.Terminado == 0 {
		t.Fatalf("trabajo = %+v", fin)
	}
	if h := e.g.Historial()["a"]; h.Fallos != 0 {
		t.Fatalf("un fallo local no se apunta al usuario: %+v", h)
	}
}

func TestAlternativasConBusquedaViva(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.busc.errVer = nil
	e.busc.ver = busqueda.Instantanea{Resultados: []protocolo.Resultado{{
		Usuario: "nuevo", SlotLibre: true, Velocidad: 1 << 20,
		Ficheros: []protocolo.Fichero{
			{Ruta: `nuevo\Disco\01 a.flac`, Tamano: 30 << 20, Extension: "flac"},
			{Ruta: `nuevo\Disco\02 b.flac`, Tamano: 30 << 20, Extension: "flac"},
		},
	}}}
	tr := e.crear(e.peticion(fuente("a", `a\Disco`, 100, "01 a.flac", "02 b.flac")))
	e.arrancar()
	e.primeraViva("a").fijar(func(i *descargas.Instantanea) { i.Fase, i.Error = descargas.Rechazada, "no" })
	esperar(t, "fuente nueva de la búsqueda", func() bool { return e.trabajo(tr.ID).Fuente.Usuario == "nuevo" })
}

func TestAlternativasGuardadasSiLaBusquedaCaduco(t *testing.T) {
	e := nuevoEntorno(t, nil) // Ver da error
	tr := e.crear(e.peticion(fuente("a", `a\D`, 100, "01.flac"), fuente("b", `b\D`, 100, "01.flac")))
	e.arrancar()
	e.primeraViva("a").fijar(func(i *descargas.Instantanea) { i.Fase, i.Error = descargas.Rechazada, "no" })
	esperar(t, "fuente guardada", func() bool { return e.trabajo(tr.ID).Fuente.Usuario == "b" })
}

func TestTresIntentosAgotanLasFuentes(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.crear(e.peticion(fuente("a", `a\D`, 100, "01.flac"),
		fuente("b", `b\D`, 100, "01.flac"), fuente("c", `c\D`, 100, "01.flac"), fuente("d", `d\D`, 100, "01.flac")))
	e.arrancar()
	for i, u := range []string{"a", "b", "c"} {
		e.primeraViva(u).fijar(func(x *descargas.Instantanea) { x.Fase, x.Error = descargas.Rechazada, "rechazo de "+u })
		if i < 2 {
			esperar(t, "siguiente intento", func() bool { return e.trabajo(tr.ID).Intento == i+2 })
		}
	}
	fin := e.esperarEstado(tr.ID, Fallido)
	if fin.Error != "rechazo de c" || fin.Intento != 3 {
		t.Fatalf("trabajo = %+v", fin)
	}
	if _, err := os.Stat(filepath.Join(e.descargas, tr.ID)); !os.IsNotExist(err) {
		t.Fatalf("la carpeta del trabajo debía borrarse: %v", err)
	}
	if e.g.Historial()["c"].Fallos != 1 {
		t.Fatalf("historial = %+v", e.g.Historial())
	}
}

func TestVerificacionRechazaCabeceraErroneaYCambiaDeFuente(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.desc.autocompletar = true
	e.desc.cuerpo = func(ruta string, tamano int64) []byte {
		if strings.Contains(ruta, "01.flac") {
			return append([]byte("RIFF"), make([]byte, 20)...)
		}
		return cuerpoPorDefecto(ruta, tamano)
	}
	tr := e.crear(e.peticion(fuente("a", `a\D`, 24, "01.flac"), fuente("b", `b\D`, 24, "01.flac")))
	e.arrancar()
	esperar(t, "abandono por cabecera", func() bool { return e.g.Historial()["a"].Fallos == 1 })
	e.esperarEstado(tr.ID, Fallido) // b también recibe RIFF y no quedan más fuentes
	if fin := e.trabajo(tr.ID); !strings.Contains(fin.Error, "01.flac no es un FLAC válido") {
		t.Fatalf("error = %q", fin.Error)
	}
}

func TestReanudaDescargandoSinPedirLaCarpeta(t *testing.T) {
	e := nuevoEntorno(t, nil)
	f := fuente("u", `u\Disco`, 100, "01.flac")
	reg := &registro{
		Trabajo: Trabajo{
			ID: "abc123abc123", Destino: e.biblioteca, NombreCarpeta: "Disco", Estado: Descargando,
			Fuente: FuenteBreve{Usuario: "u", Carpeta: `u\Disco`}, Intento: 1, Creado: 1,
		},
		Fuente: f, Original: f, CarpetaDescargas: e.descargas, Servidor: servidorPrueba,
		Ficheros: []ficheroLista{{RutaRed: `u\Disco\01.flac`, RutaLocal: filepath.Join(e.descargas, "abc123abc123", "01.flac"), Tamano: 100}},
	}
	guardarRegistros(t, e.datos, reg)
	e2 := reabrir(t, e)
	e2.arrancar()
	e2.esperarEncoladas(1)
	if e2.desc.numConsultas() != 0 {
		t.Fatal("un trabajo reanudado con lista no pide la carpeta otra vez")
	}
}

func TestReanudaEscaneandoRepiteElEscaneo(t *testing.T) {
	e := nuevoEntorno(t, nil)
	final := filepath.Join(e.biblioteca, "Disco")
	if err := os.Mkdir(final, 0o755); err != nil {
		t.Fatal(err)
	}
	f := fuente("u", `u\Disco`, 100, "01.flac")
	reg := &registro{
		Trabajo: Trabajo{
			ID: "abc123abc123", Destino: e.biblioteca, NombreCarpeta: "Disco", RutaFinal: final, Estado: Escaneando,
			Fuente: FuenteBreve{Usuario: "u", Carpeta: `u\Disco`}, Intento: 1, Creado: 1,
		},
		Fuente: f, Original: f, CarpetaDescargas: e.descargas, Servidor: servidorPrueba,
	}
	guardarRegistros(t, e.datos, reg)
	e2 := reabrir(t, e)
	e2.arrancar()
	fin := e2.esperarEstado("abc123abc123", Listo)
	if e2.px.numEscaneos() != 1 || e2.desc.numEncoladas() != 0 || fin.ClaveDisco == 0 {
		t.Fatalf("escaneos=%d encoladas=%d fin=%+v", e2.px.numEscaneos(), e2.desc.numEncoladas(), fin)
	}
}

func TestDetenerADescargaCancelaYConservaElEstado(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.crear(e.peticion(fuente("u", `u\D`, 100, "01.flac", "02.flac")))
	e.arrancar()
	e.esperarEncoladas(2)
	for _, d := range e.desc.copiaVivas() {
		d.fijar(func(i *descargas.Instantanea) {
			i.Fase, i.PrimerByte, i.Bytes = descargas.Descargando, e.reloj.Ahora(), 10
		})
	}
	e.esperarEstado(tr.ID, Descargando)
	e.g.Detener()
	e.g.Detener() // idempotente
	for _, d := range e.desc.copiaVivas() {
		if d.fase() != descargas.Cancelada {
			t.Fatalf("descarga sin cancelar: %v", d.fase())
		}
	}
	if e.trabajo(tr.ID).Estado != Descargando {
		t.Fatalf("el estado cambió al detener: %+v", e.trabajo(tr.ID))
	}
	if r := leerRegistros(t, e.datos); r[0].Trabajo.Estado != Descargando {
		t.Fatalf("en disco: %+v", r[0].Trabajo)
	}
}

func TestCancelarActivoBorraLaCarpetaDeDescargas(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.crear(e.peticion(fuente("u", `u\D`, 100, "01.flac")))
	e.arrancar()
	e.esperarEncoladas(1)
	if err := e.g.Cancelar(tr.ID); err != nil {
		t.Fatal(err)
	}
	if x := e.trabajo(tr.ID); x.Estado != Cancelado || x.Terminado == 0 {
		t.Fatalf("trabajo = %+v", x)
	}
	if _, err := os.Stat(filepath.Join(e.descargas, tr.ID)); !os.IsNotExist(err) {
		t.Fatalf("la carpeta del trabajo debía borrarse: %v", err)
	}
	if e.desc.copiaVivas()[0].fase() != descargas.Cancelada {
		t.Fatal("la descarga debía cancelarse")
	}
}

func TestCancelarTrasMoverNoTocaLaBiblioteca(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.desc.autocompletar = true
	bloqueo := make(chan struct{})
	e.px.bloquear = bloqueo
	tr := e.crear(e.peticion(fuente("u", `u\D`, 100, "01.flac")))
	e.arrancar()
	fin := e.esperarEstado(tr.ID, Escaneando)
	esperar(t, "RutaFinal", func() bool { return e.trabajo(tr.ID).RutaFinal != "" })
	fin = e.trabajo(tr.ID)
	if err := e.g.Cancelar(tr.ID); err != nil {
		t.Fatal(err)
	}
	if x := e.trabajo(tr.ID); x.Estado != Cancelado {
		t.Fatalf("trabajo = %+v", x)
	}
	if _, err := os.Stat(filepath.Join(fin.RutaFinal, "01.flac")); err != nil {
		t.Fatalf("la biblioteca no debe tocarse: %v", err)
	}
}

func TestCancelarTerminadoYLimpiar(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.desc.autocompletar = true
	hecho := e.crear(e.peticion(fuente("u", `u\D`, 100, "01.flac")))
	e.arrancar()
	e.esperarEstado(hecho.ID, Listo)
	p := e.peticion(fuente("v", `v\D`, 100, "01.flac"))
	p.NombreCarpeta = "Otro"
	e.px.fijarError(os.ErrPermission)
	otro := e.crear(p)
	e.esperarEstado(otro.ID, Fallido)
	activo := e.peticion(fuente("w", `w\D`, 100, "01.flac"))
	activo.NombreCarpeta = "Tercero"
	e.desc.mu.Lock()
	e.desc.autocompletar = false
	e.desc.mu.Unlock()
	vivo := e.crear(activo)

	if err := e.g.Cancelar(hecho.ID); err != nil {
		t.Fatal(err)
	}
	for _, x := range e.g.Listar() {
		if x.ID == hecho.ID {
			t.Fatal("un terminado cancelado debía desaparecer")
		}
	}
	if err := e.g.LimpiarTerminados(); err != nil {
		t.Fatal(err)
	}
	lista := e.g.Listar()
	if len(lista) != 1 || lista[0].ID != vivo.ID {
		t.Fatalf("tras limpiar solo queda el activo: %+v", lista)
	}
	if err := e.g.Cancelar("nada"); err == nil {
		t.Fatal("cancelar un id inexistente debe dar ErrNoExiste")
	}
}

func TestReintentarDesdeEscaneoNoVuelveADescargar(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.desc.autocompletar = true
	e.px.fijarError(os.ErrPermission)
	tr := e.crear(e.peticion(fuente("u", `u\D`, 100, "01.flac")))
	e.arrancar()
	e.esperarEstado(tr.ID, Fallido)
	encoladas := e.desc.numEncoladas()
	e.px.fijarError(nil)
	if _, err := e.g.Reintentar(tr.ID); err != nil {
		t.Fatal(err)
	}
	e.esperarEstado(tr.ID, Listo)
	if e.desc.numEncoladas() != encoladas {
		t.Fatal("reintentar desde el escaneo no debe descargar otra vez")
	}
}

func TestReintentarDeCeroRestauraLaFuenteOriginal(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.crear(e.peticion(fuente("a", `a\D`, 100, "01.flac"), fuente("b", `b\D`, 100, "01.flac")))
	e.arrancar()
	e.primeraViva("a").fijar(func(i *descargas.Instantanea) { i.Fase, i.Error = descargas.Rechazada, "no" })
	esperar(t, "segundo intento", func() bool { return e.trabajo(tr.ID).Fuente.Usuario == "b" })
	e.primeraViva("b").fijar(func(i *descargas.Instantanea) { i.Fase, i.Error = descargas.Fallida, "disco lleno" })
	e.esperarEstado(tr.ID, Fallido)
	re, err := e.g.Reintentar(tr.ID)
	if err != nil {
		t.Fatal(err)
	}
	if re.Intento != 1 || re.Fuente.Usuario != "a" || re.Estado != EnCola || re.Error != "" || re.Terminado != 0 {
		t.Fatalf("reintentado = %+v", re)
	}
}

// TestReintentarRechazaDestinoFueraDeLasCarpetas cubre que reintentar no
// reanuda un trabajo cuyo destino guardado ya no está en las carpetas de
// música del momento.
func TestReintentarRechazaDestinoFueraDeLasCarpetas(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.crear(e.peticion(fuente("u", `u\D`, 100, "01.flac")))
	if err := e.g.Cancelar(tr.ID); err != nil {
		t.Fatal(err)
	}
	otra := filepath.Join(e.datos, "otra")
	e.ajustes(func(a *ajustes.Ajustes) {
		a.EdicionCarpetas = []carpetas.Par{{Plex: otra, Local: otra}}
	})
	if _, err := e.g.Reintentar(tr.ID); err == nil || !strings.Contains(err.Error(), "fuera de la biblioteca") {
		t.Fatalf("reintentar con el destino fuera = %v", err)
	}
}

func TestReintentarRechazosYErrores(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.desc.autocompletar = true
	tr := e.crear(e.peticion(fuente("u", `u\D`, 100, "01.flac")))
	e.arrancar()
	e.esperarEstado(tr.ID, Listo)
	if _, err := e.g.Reintentar(tr.ID); err == nil || !strings.Contains(err.Error(), "fallido o cancelado") {
		t.Fatalf("un listo no se reintenta: %v", err)
	}
	if _, err := e.g.Reintentar("nada"); err == nil {
		t.Fatal("un id inexistente debe dar ErrNoExiste")
	}
}

func TestVelocidadYPosicionSeLimpianAlFallar(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.crear(e.peticion(fuente("u", `u\D`, 100, "01.flac")))
	e.arrancar()
	d := e.primeraViva("u")
	d.fijar(func(i *descargas.Instantanea) { i.Velocidad, i.Puesto = 99, 3 })
	esperar(t, "posición", func() bool { return e.trabajo(tr.ID).PosicionCola != nil })
	d.fijar(func(i *descargas.Instantanea) { i.Fase, i.Error = descargas.Fallida, "fallo" })
	fin := e.esperarEstado(tr.ID, Fallido)
	if fin.Velocidad != 0 || fin.PosicionCola != nil {
		t.Fatalf("fin = %+v", fin)
	}
}

func TestReintentandoPorOtraCausaNoCambiaDeFuente(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.crear(e.peticion(fuente("a", `a\D`, 100, "01.flac"), fuente("b", `b\D`, 100, "01.flac")))
	e.arrancar()
	e.primeraViva("a").fijar(func(i *descargas.Instantanea) {
		i.Fase, i.Causa, i.Error = descargas.Reintentando, descargas.Inalcanzable, "a no responde"
	})
	time.Sleep(30 * time.Millisecond)
	if x := e.trabajo(tr.ID); x.Intento != 1 || x.Fuente.Usuario != "a" {
		t.Fatalf("un reintento que no es atasco no cambia de fuente: %+v", x)
	}
	if e.g.Historial()["a"].Fallos != 0 {
		t.Fatalf("historial = %+v", e.g.Historial())
	}
}

func TestRepetidaNoDesalineaLosTamanos(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.desc.repetidas = map[string]bool{`u\D\01.flac`: true}
	f := fuente("u", `u\D`, 100, "01.flac", "02.flac")
	f.Ficheros[1].Tamano = 300
	tr := e.crear(e.peticion(f))
	e.arrancar()
	e.esperarEncoladas(1)
	e.primeraViva("u").fijar(func(i *descargas.Instantanea) { i.Total = -1 })
	esperar(t, "total del fichero que sí se encoló", func() bool { return e.trabajo(tr.ID).Total == 300 })
}

func TestTodasRepetidasEsperaYSeEngancha(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.desc.repetidas = map[string]bool{`u\D\01.flac`: true}
	tr := e.crear(e.peticion(fuente("u", `u\D`, 100, "01.flac")))
	e.arrancar()
	// Mientras el fichero lo baja otro trabajo, no falla: espera a que se libere.
	time.Sleep(30 * time.Millisecond)
	if x := e.trabajo(tr.ID); x.Estado == Fallido {
		t.Fatalf("no debía fallar mientras espera a la descarga viva: %+v", x)
	}
	e.desc.mu.Lock()
	e.desc.repetidas = nil
	e.desc.mu.Unlock()
	e.esperarEncoladas(1)
}

func TestUnFicheroNoPideLaCarpeta(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.desc.carpetaProhib = true
	p := e.peticion(fuente("u", `u\Disco`, 100, "01.flac", "02.flac"))
	p.Suelto, p.UnFichero = true, true
	p.Fuente.Ficheros = p.Fuente.Ficheros[:1] // la pista pedida expresamente
	tr := e.crear(p)
	e.arrancar()
	e.esperarEncoladas(1)
	time.Sleep(20 * time.Millisecond)
	if e.desc.numConsultas() != 0 {
		t.Fatal("una pista sola no debe pedir la carpeta entera al par")
	}
	e.desc.mu.Lock()
	defer e.desc.mu.Unlock()
	if len(e.desc.encoladas) != 1 || e.desc.encoladas[0].rutaRed != `u\Disco\01.flac` {
		t.Fatalf("encoladas = %+v", e.desc.encoladas)
	}
	if x := e.trabajo(tr.ID); x.Estado == Fallido {
		t.Fatalf("la pista sola no debía fallar: %+v", x)
	}
}

func TestUnFicheroNoAudioSeBaja(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.desc.carpetaProhib = true
	p := e.peticion(fuente("u", `u\Disco`, 100, "notas.nfo"))
	p.Suelto, p.UnFichero = true, true
	tr := e.crear(p)
	e.arrancar()
	e.esperarEncoladas(1)
	if x := e.trabajo(tr.ID); x.Estado == Fallido {
		t.Fatalf("una pista pedida a mano no debe exigir audio: %+v", x)
	}
	e.desc.mu.Lock()
	defer e.desc.mu.Unlock()
	if len(e.desc.encoladas) != 1 || e.desc.encoladas[0].rutaRed != `u\Disco\notas.nfo` {
		t.Fatalf("encoladas = %+v", e.desc.encoladas)
	}
}

// TestCarpetaEsperaALaPistaSolaQueYaBaja (orden 1): una carpeta que pide un
// fichero que ya baja una pista sola del mismo usuario no lo omite; espera a
// que la descarga viva termine y se engancha a ella.
func TestCarpetaEsperaALaPistaSolaQueYaBaja(t *testing.T) {
	e := nuevoEntorno(t, nil)
	p := e.peticion(fuente("u", `u\Disco`, 100, "01.flac"))
	p.Suelto, p.UnFichero, p.NombreCarpeta = true, true, ""
	e.crear(p)
	e.arrancar()
	e.esperarEncoladas(1)

	folder := e.crear(e.peticion(fuente("u", `u\Disco`, 100, "01.flac", "02.flac")))
	e.esperarEncoladas(2) // la carpeta baja el 02; el 01 lo tiene la pista sola
	time.Sleep(20 * time.Millisecond)
	if x := e.trabajo(folder.ID); x.Estado == Fallido {
		t.Fatalf("la carpeta no debía fallar: %+v", x)
	}
	// Termina la pista sola: la carpeta se engancha y encola el 01 que le faltaba.
	e.desc.deUsuario("u")[0].completar(t)
	e.esperarEncoladas(3)
}

// TestPistaSolaEsperaALaCarpetaQueYaBaja (orden 2): una pista sola cuyo fichero
// ya baja la carpeta del mismo usuario se engancha cuando la carpeta libera la
// clave, en vez de fallar con «todos se estaban descargando ya».
func TestPistaSolaEsperaALaCarpetaQueYaBaja(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.crear(e.peticion(fuente("u", `u\Disco`, 100, "01.flac", "02.flac")))
	e.arrancar()
	e.esperarEncoladas(2) // la carpeta encoló el 01 y el 02

	p := e.peticion(fuente("u", `u\Disco`, 100, "01.flac"))
	p.Suelto, p.UnFichero, p.NombreCarpeta = true, true, ""
	single := e.crear(p)
	time.Sleep(30 * time.Millisecond)
	if x := e.trabajo(single.ID); x.Estado == Fallido {
		t.Fatalf("la pista sola no debía fallar: %+v", x)
	}
	// Termina el 01 de la carpeta: la pista sola se engancha y encola el suyo.
	e.desc.deUsuario("u")[0].completar(t)
	e.esperarEncoladas(3)
}

func TestUnCambioDeUnaDescargaDespiertaLaRevision(t *testing.T) {
	e := nuevoEntorno(t, func(o *Opciones) { o.Revision = time.Hour })
	tr := e.crear(e.peticion(fuente("u", `u\D`, 100, "01.flac", "02.flac")))
	e.arrancar()
	e.esperarEncoladas(2)
	d := e.desc.copiaVivas()[1]
	d.fijar(func(i *descargas.Instantanea) { i.Puesto = 7 })
	d.cambios <- struct{}{}
	esperar(t, "posición 7 sin esperar a la revisión", func() bool {
		x := e.trabajo(tr.ID)
		return x.PosicionCola != nil && *x.PosicionCola == 7
	})
}

func TestCarpetaDeDescargasRelativaSeRechaza(t *testing.T) {
	e := nuevoEntorno(t, nil)
	p := e.peticion(fuente("u", `u\D`, 100, "01.flac"))
	p.CarpetaDescargas = "descargas"
	if _, err := e.g.Crear(p); err == nil || !strings.Contains(err.Error(), "ruta absoluta") {
		t.Fatalf("Crear con ruta relativa: %v", err)
	}
	f := fuente("u", `u\D`, 100, "01.flac")
	reg := &registro{
		Trabajo: Trabajo{ID: "abc123abc123", Destino: e.biblioteca, NombreCarpeta: "Disco", Estado: Descargando, Intento: 1, Creado: 1},
		Fuente:  f, Original: f, CarpetaDescargas: "", Servidor: servidorPrueba,
	}
	guardarRegistros(t, e.datos, reg)
	e2 := reabrir(t, e)
	if x := e2.trabajo("abc123abc123"); x.Estado != Fallido || !strings.Contains(x.Error, "ruta absoluta") {
		t.Fatalf("al cargar: %+v", x)
	}
}

// TestProgresoPorFicheroEnLaAPI (T67): el trabajo trae la lista de ficheros con
// su estado, bytes y puesto, y el JSON la publica.
func TestProgresoPorFicheroEnLaAPI(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.crear(e.peticion(fuente("u", `u\Disco`, 1000, "01.flac", "02.flac")))
	e.arrancar()
	e.esperarEncoladas(2)
	esperar(t, "los dos ficheros en el trabajo", func() bool { return len(e.trabajo(tr.ID).Ficheros) == 2 })
	vivas := e.desc.copiaVivas()
	vivas[0].fijar(func(i *descargas.Instantanea) { i.Fase, i.Bytes = descargas.Descargando, 250 })
	vivas[1].fijar(func(i *descargas.Instantanea) { i.Puesto = 4 })
	esperar(t, "progreso por fichero", func() bool {
		x := e.trabajo(tr.ID)
		return len(x.Ficheros) == 2 &&
			x.Ficheros[0].Ruta == `u\Disco\01.flac` && x.Ficheros[0].Estado == "descargando" &&
			x.Ficheros[0].Bytes == 250 && x.Ficheros[0].Total == 1000 &&
			x.Ficheros[1].Ruta == `u\Disco\02.flac` && x.Ficheros[1].Estado == "en-cola" && x.Ficheros[1].Posicion == 4
	})
	api, err := json.Marshal(e.trabajo(tr.ID))
	if err != nil || !strings.Contains(string(api), `"ficheros"`) {
		t.Fatalf("la API no trae ficheros: %v %s", err, api)
	}
}

func TestCancelarMarcaLosFicherosNoCompletos(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.crear(e.peticion(fuente("u", `u\Disco`, 100, "01.flac", "02.flac")))
	e.arrancar()
	e.esperarEncoladas(2)
	esperar(t, "los dos ficheros en el trabajo", func() bool { return len(e.trabajo(tr.ID).Ficheros) == 2 })
	if err := e.g.Cancelar(tr.ID); err != nil {
		t.Fatal(err)
	}
	x := e.trabajo(tr.ID)
	if x.Estado != Cancelado {
		t.Fatalf("estado = %s, quiero %s", x.Estado, Cancelado)
	}
	for _, f := range x.Ficheros {
		if f.Estado != string(descargas.Cancelada) {
			t.Fatalf("el fichero %s quedó en %s", f.Ruta, f.Estado)
		}
	}
}

func TestFallarMarcaLosFicherosNoCompletos(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.crear(e.peticion(fuente("u", `u\Disco`, 100, "01.flac", "02.flac")))
	e.arrancar()
	e.esperarEncoladas(2)
	esperar(t, "los dos ficheros en el trabajo", func() bool { return len(e.trabajo(tr.ID).Ficheros) == 2 })
	e.desc.copiaVivas()[0].fijar(func(i *descargas.Instantanea) {
		i.Fase, i.Causa, i.Error = descargas.Fallida, descargas.Disco, "disco lleno"
	})
	fin := e.esperarEstado(tr.ID, Fallido)
	for _, f := range fin.Ficheros {
		if f.Estado != string(descargas.Fallida) {
			t.Fatalf("el fichero %s quedó en %s", f.Ruta, f.Estado)
		}
	}
}

func traeFicheroConEstado(lista []Fichero, ruta, estado string) bool {
	for _, f := range lista {
		if f.Ruta == ruta && f.Estado == estado {
			return true
		}
	}
	return false
}

// TestCambiarFuenteConservaLosFicherosDelParAbandonado (T67/T72): al cambiar de
// fuente no se vacía la lista de ficheros; los del par abandonado se quedan
// marcados como fallidos (la celda los pinta en rojo).
func TestCambiarFuenteConservaLosFicherosDelParAbandonado(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.crear(e.peticion(fuente("a", `a\D`, 100, "01.flac"), fuente("b", `b\D`, 100, "01.flac")))
	e.arrancar()
	e.esperarEncoladas(1)
	esperar(t, "el fichero de a", func() bool { return len(e.trabajo(tr.ID).Ficheros) == 1 })
	e.primeraViva("a").fijar(func(i *descargas.Instantanea) {
		i.Fase, i.Causa, i.Error = descargas.Reintentando, descargas.Atasco, "Sin datos de a durante 90 s"
	})
	esperar(t, "b arranca y el fichero de a queda fallido", func() bool {
		x := e.trabajo(tr.ID)
		return x.Fuente.Usuario == "b" && traeFicheroConEstado(x.Ficheros, `a\D\01.flac`, "fallida")
	})
}
