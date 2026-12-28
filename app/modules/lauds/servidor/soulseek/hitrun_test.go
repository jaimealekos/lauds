package soulseek

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/soulseek/descargas"
	"lauds/modules/lauds/servidor/soulseek/protocolo"
	"lauds/modules/lauds/servidor/soulseek/sesion"
	"lauds/modules/lauds/servidor/soulseek/trabajos"
)

// relojHitRun es un reloj manual para simular minutos sin esperarlos.
type relojHitRun struct {
	mu    sync.Mutex
	ahora time.Time
}

func nuevoRelojHitRun() *relojHitRun {
	return &relojHitRun{ahora: time.Now()}
}

func (r *relojHitRun) Ahora() time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.ahora
}

func (r *relojHitRun) avanzar(d time.Duration) {
	r.mu.Lock()
	r.ahora = r.ahora.Add(d)
	r.mu.Unlock()
}

// entornoHitRun deja el módulo con cuenta y modo hitrun, con un reloj manual.
func entornoHitRun(t *testing.T, minutos int) (*entorno, *relojHitRun) {
	t.Helper()
	e := nuevoEntorno(t, true)
	e.cambiarAjustes(`{"soulseekModo":"hitrun","soulseekMinutosInactividad":` + strconv.Itoa(minutos) + `}`)
	e.guardarCuenta("ana", clavePrueba)
	reloj := nuevoRelojHitRun()
	e.rutas.ahora = reloj.Ahora
	return e, reloj
}

func TestHitRunArrancaDesconectado(t *testing.T) {
	e, _ := entornoHitRun(t, 5)
	e.arrancar()
	s := e.esperarConexion("desconectado")
	if s.Modo != "hitrun" || s.MinutosInactividad != 5 {
		t.Errorf("estado = %+v, se esperaba modo hitrun con 5 min", s)
	}
	time.Sleep(5 * intervaloPrueba)
	if n := e.falso.numMarcados(); n != 0 {
		t.Errorf("Marcar se llamó %d veces: hitrun arranca desconectado", n)
	}
}

func TestHitRunBusquedaConectaYLanza(t *testing.T) {
	e, _ := entornoHitRun(t, 5)
	e.arrancar()
	e.esperarConexion("desconectado")

	r := e.pedir(peticion{metodo: http.MethodPost, ruta: "/api/soulseek/busquedas",
		cuerpo: `{"artista":"Pixies","disco":"Doolittle"}`})
	if r.estado != http.StatusCreated {
		t.Fatalf("POST busquedas = %d %s", r.estado, r.cuerpo)
	}
	e.esperarConexion("conectado")
	esperar(t, "el FileSearch llega", func() bool {
		e.falso.mu.Lock()
		defer e.falso.mu.Unlock()
		return len(e.falso.busquedas) == 1
	})
}

// TestHitRunArrancaConRedParada: al montar en Hit&Run no hay sesión, así que
// los trabajos guardados esperan y no se lanzan hasta conectar.
func TestHitRunArrancaConRedParada(t *testing.T) {
	e, _ := entornoHitRun(t, 5)
	e.sembrarTrabajo(t, trabajos.EnCola, nil, 0)
	e.arrancar()
	e.esperarConexion("desconectado")
	if lista := e.rutas.trabajos.Listar(); len(lista) != 1 || !lista[0].EsperaRed {
		t.Fatalf("en Hit&Run la red debe arrancar parada: %+v", lista)
	}
	if err := e.rutas.asegurar(context.Background(), "POST", "/prueba"); err != nil {
		t.Fatalf("asegurar: %v", err)
	}
	e.esperarConexion("conectado")
	if lista := e.rutas.trabajos.Listar(); len(lista) != 1 || lista[0].EsperaRed {
		t.Fatalf("al conectar debe reanudarse: %+v", lista)
	}
}

// TestDesconectarManualPausaYConectarReanuda: cualquier desconexión deja la red
// parada, no solo la de Hit&Run.
func TestDesconectarManualPausaYConectarReanuda(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.cambiarAjustes(`{"soulseekModo":"siempre"}`)
	e.guardarCuenta("ana", clavePrueba)
	e.arrancar()
	e.esperarConexion("conectado")
	e.sembrarTrabajo(t, trabajos.EnCola, nil, 0)

	if r := e.pedir(peticion{metodo: http.MethodPost, ruta: "/api/soulseek/desconectar"}); r.estado != http.StatusOK {
		t.Fatalf("POST desconectar = %d %s", r.estado, r.cuerpo)
	}
	e.esperarConexion("desconectado")
	if lista := e.rutas.trabajos.Listar(); len(lista) != 1 || !lista[0].EsperaRed {
		t.Fatalf("tras desconectar a mano la red debe quedar parada: %+v", lista)
	}

	if r := e.pedir(peticion{metodo: http.MethodPost, ruta: "/api/soulseek/conectar"}); r.estado != http.StatusOK {
		t.Fatalf("POST conectar = %d %s", r.estado, r.cuerpo)
	}
	e.esperarConexion("conectado")
	if lista := e.rutas.trabajos.Listar(); len(lista) != 1 || lista[0].EsperaRed {
		t.Fatalf("al conectar debe reanudarse: %+v", lista)
	}
}

func TestHitRunDesconectaPorInactividad(t *testing.T) {
	e, reloj := entornoHitRun(t, 5)
	e.arrancar()
	e.esperarConexion("desconectado")
	if err := e.rutas.asegurar(context.Background(), "POST", "/prueba"); err != nil {
		t.Fatalf("asegurar: %v", err)
	}
	e.esperarConexion("conectado")

	reloj.avanzar(6 * time.Minute)
	e.esperarConexion("desconectado")
}

// TestSiempreNoDesconectaPorInactividad: el modo «siempre» no aplica el plazo
// de Hit&Run.
func TestSiempreNoDesconectaPorInactividad(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.cambiarAjustes(`{"soulseekModo":"siempre"}`)
	e.guardarCuenta("ana", clavePrueba)
	reloj := nuevoRelojHitRun()
	e.rutas.ahora = reloj.Ahora
	e.arrancar()
	e.esperarConexion("conectado")

	reloj.avanzar(30 * time.Minute)
	e.rutas.revisarHitRun()
	if s := e.estado(); s.Conexion != "conectado" {
		t.Fatalf("«siempre» no debe desconectar por inactividad: %+v", s)
	}
}

// sembrarTrabajo cambia el gestor por uno recién cargado de trabajos.json con
// un único trabajo en el estado dado y sin planificador. Sirve para probar la
// decisión de Hit&Run sin montar un par real.
// descargaEnMarchaFalsa está siempre en Fase Descargando.
type descargaEnMarchaFalsa struct {
	cambios chan struct{}
	hecho   chan struct{}
	una     sync.Once
	est     descargas.Instantanea
}

func (d *descargaEnMarchaFalsa) Estado() descargas.Instantanea { return d.est }
func (d *descargaEnMarchaFalsa) Cambios() <-chan struct{}      { return d.cambios }
func (d *descargaEnMarchaFalsa) Hecho() <-chan struct{}        { return d.hecho }
func (d *descargaEnMarchaFalsa) Cancelar()                     { d.una.Do(func() { close(d.hecho) }) }

// descargasEnMarcha da una descarga que baja bytes sin esperar cola. La lista
// de la carpeta falla a propósito para que se usen los ficheros de la fuente.
type descargasEnMarcha struct{}

func (descargasEnMarcha) Encolar(_ context.Context, usuario, rutaRed, rutaLocal string, tamano int64) (trabajos.Descarga, error) {
	return &descargaEnMarchaFalsa{
		cambios: make(chan struct{}, 1),
		hecho:   make(chan struct{}),
		est: descargas.Instantanea{
			Usuario: usuario, RutaRed: rutaRed, RutaLocal: rutaLocal,
			Fase: descargas.Descargando, Bytes: 1, Total: tamano,
			PrimerByte: time.Now(), Puesto: -1,
		},
	}, nil
}

func (descargasEnMarcha) FolderContents(context.Context, string, string) ([]protocolo.Carpeta, error) {
	return nil, errors.New("sin respuesta")
}

func (e *entorno) sembrarTrabajo(t *testing.T, estado string, posicion *int, bytes int64) string {
	t.Helper()
	e.rutas.trabajos.Detener()
	id := "0123456789ab"
	carpeta := filepath.Join(e.dir, "descargas")
	if err := os.MkdirAll(carpeta, 0o755); err != nil {
		t.Fatal(err)
	}
	cola := "null"
	if posicion != nil {
		cola = strconv.Itoa(*posicion)
	}
	cuerpo := fmt.Sprintf(`[{"trabajo":{"id":%q,"artista":"A","disco":"D","estado":%q,"bytes":%d,"total":100,"posicionCola":%s,"creado":1},"fuente":{"usuario":"a","carpeta":"a\\D","ficheros":[{"nombre":"01.flac","ruta":"a\\D\\01.flac","tamano":100}]},"carpetaDescargas":%q}]`,
		id, estado, bytes, cola, carpeta)
	if err := os.WriteFile(filepath.Join(e.rutas.carpeta, "trabajos.json"), []byte(cuerpo), 0o644); err != nil {
		t.Fatal(err)
	}
	g, err := trabajos.Nuevo(trabajos.Opciones{Carpeta: e.rutas.carpeta, Revision: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	e.rutas.trabajos = g
	t.Cleanup(g.Detener)
	return id
}

// TestHitRunDesconectaConColaAjenaSinTrafico: un trabajo con el estado
// «descargando» pegado (fichero 1 completo, fichero 2 en la cola de otro
// usuario) y sin bytes recientes no mantiene la conexión.
func TestHitRunDesconectaConColaAjenaSinTrafico(t *testing.T) {
	e, reloj := entornoHitRun(t, 5)
	e.arrancar()
	e.esperarConexion("desconectado")
	if err := e.rutas.asegurar(context.Background(), "POST", "/prueba"); err != nil {
		t.Fatalf("asegurar: %v", err)
	}
	e.esperarConexion("conectado")

	puesto := 1043
	e.sembrarTrabajo(t, trabajos.Descargando, &puesto, 29)
	reloj.avanzar(6 * time.Minute)
	e.rutas.revisarHitRun()
	if s := e.estado(); s.Conexion != "desconectado" {
		t.Fatalf("una cola ajena sin tráfico no debe impedir desconectar: %+v", s)
	}
}

// TestHitRunDesconectaConDescargandoSinPuestoNiBytes: sin puesto de cola pero
// sin ninguna descarga real en marcha ni bytes recientes, tampoco mantiene la
// conexión.
func TestHitRunDesconectaConDescargandoSinPuestoNiBytes(t *testing.T) {
	e, reloj := entornoHitRun(t, 5)
	e.arrancar()
	e.esperarConexion("desconectado")
	if err := e.rutas.asegurar(context.Background(), "POST", "/prueba"); err != nil {
		t.Fatalf("asegurar: %v", err)
	}
	e.esperarConexion("conectado")

	e.sembrarTrabajo(t, trabajos.Descargando, nil, 29)
	reloj.avanzar(6 * time.Minute)
	e.rutas.revisarHitRun()
	if s := e.estado(); s.Conexion != "desconectado" {
		t.Fatalf("«descargando» sin bytes recientes no debe impedir desconectar: %+v", s)
	}
}

// TestHitRunNoDesconectaConDescargaEnMarcha: un trabajo que baja sin puesto de
// cola sí mantiene la conexión.
func TestHitRunNoDesconectaConDescargaEnMarcha(t *testing.T) {
	e, reloj := entornoHitRun(t, 5)
	e.arrancar()
	e.esperarConexion("desconectado")
	if err := e.rutas.asegurar(context.Background(), "POST", "/prueba"); err != nil {
		t.Fatalf("asegurar: %v", err)
	}
	e.esperarConexion("conectado")

	e.sembrarTrabajo(t, trabajos.Descargando, nil, 29)
	e.rutas.trabajos.Arrancar(context.Background(), trabajos.Red{Descargas: descargasEnMarcha{}})
	esperar(t, "tráfico real de la descarga", func() bool {
		return e.rutas.trabajos.HayTrafico(ventanaTraficoHitRun)
	})
	reloj.avanzar(6 * time.Minute)
	e.rutas.revisarHitRun()
	if s := e.estado(); s.Conexion != "conectado" {
		t.Fatalf("una descarga en marcha no debe cortarse: %+v", s)
	}
}

func TestHitRunNoDesconectaConBusquedaViva(t *testing.T) {
	e, reloj := entornoHitRun(t, 5)
	e.arrancar()
	e.esperarConexion("desconectado")
	r := e.pedir(peticion{metodo: http.MethodPost, ruta: "/api/soulseek/busquedas",
		cuerpo: `{"artista":"Pixies","disco":"Doolittle"}`})
	if r.estado != http.StatusCreated {
		t.Fatalf("POST busquedas = %d %s", r.estado, r.cuerpo)
	}
	e.esperarConexion("conectado")

	reloj.avanzar(6 * time.Minute)
	time.Sleep(5 * intervaloPrueba)
	if s := e.estado(); s.Conexion != "conectado" {
		t.Fatalf("con una búsqueda viva no debe desconectar: %+v", s)
	}
}

func TestSiempreBusquedaSinMotorDa409(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.cambiarAjustes(`{"soulseekModo":"siempre"}`)
	e.arrancar()
	e.pedir(peticion{metodo: http.MethodPost, ruta: "/api/soulseek/busquedas",
		cuerpo: `{"artista":"Pixies","disco":"Doolittle"}`}).
		esperarError(t, http.StatusConflict, mensajeNoConectado)
}

// TestHitRunAsegurarRenuevaActividad: asegurar marca actividad, así que dos
// asegurar seguidos (a +4 y +8 min con umbral 5) mantienen la conexión. Si se
// quitara la marca de asegurar, el vigilante desconectaría a los +8.
func TestHitRunAsegurarRenuevaActividad(t *testing.T) {
	e, reloj := entornoHitRun(t, 5)
	e.arrancar()
	e.esperarConexion("desconectado")
	if err := e.rutas.asegurar(context.Background(), "POST", "/prueba"); err != nil {
		t.Fatalf("asegurar: %v", err)
	}
	e.esperarConexion("conectado")

	reloj.avanzar(4 * time.Minute)
	if err := e.rutas.asegurar(context.Background(), "POST", "/prueba"); err != nil {
		t.Fatalf("segundo asegurar: %v", err)
	}
	reloj.avanzar(4 * time.Minute)
	time.Sleep(5 * intervaloPrueba)
	if s := e.estado(); s.Conexion != "conectado" {
		t.Fatalf("asegurar debía renovar la actividad: %+v", s)
	}
}

// TestHitRunAsegurarEnSiempreNoReconecta: en «siempre» asegurar sin conexión
// falla y no reconecta solo.
func TestHitRunAsegurarEnSiempreNoReconecta(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.cambiarAjustes(`{"soulseekModo":"siempre"}`)
	e.guardarCuenta("ana", clavePrueba)
	e.arrancar()
	e.esperarConexion("conectado")
	e.pedir(peticion{metodo: http.MethodPost, ruta: "/api/soulseek/desconectar"})
	e.esperarConexion("desconectado")

	if err := e.rutas.asegurar(context.Background(), "POST", "/prueba"); err == nil {
		t.Fatal("asegurar en «siempre» sin conexión debía fallar")
	}
	time.Sleep(5 * intervaloPrueba)
	if s := e.estado(); s.Conexion != "desconectado" {
		t.Fatalf("asegurar en «siempre» no debe reconectar: %+v", s)
	}
}

// TestHitRunAsegurarFallaDesconecta: si tras el plazo no conecta, asegurar deja
// la sesión desconectada (sin reintentos en segundo plano).
func TestHitRunAsegurarFallaDesconecta(t *testing.T) {
	e, _ := entornoHitRun(t, 5)
	e.rutas.plazoHitRun = 50 * time.Millisecond
	e.falso.mu.Lock()
	e.falso.rechazar = true
	e.falso.mu.Unlock()
	e.arrancar()
	e.esperarConexion("desconectado")

	err := e.rutas.asegurar(context.Background(), "POST", "/prueba")
	if err == nil {
		t.Fatal("se esperaba error al no poder conectar")
	}
	// El motivo del rechazo debe llegar al usuario (se lee antes de desconectar).
	if !strings.Contains(err.Error(), "Contraseña incorrecta") {
		t.Fatalf("error = %q, se esperaba el motivo del rechazo", err)
	}
	time.Sleep(5 * intervaloPrueba)
	if s := e.estado(); s.Conexion != "desconectado" {
		t.Fatalf("tras fallar asegurar debe quedar desconectado: %+v", s)
	}
}

// TestHitRunAsegurarNoCortaLoginLento: si el login tarda más que el plazo de
// asegurar, la sesión se deja terminar y acaba Conectada.
func TestHitRunAsegurarNoCortaLoginLento(t *testing.T) {
	e, _ := entornoHitRun(t, 5)
	e.rutas.plazoHitRun = 100 * time.Millisecond
	e.falso.mu.Lock()
	e.falso.demoraLogin = 600 * time.Millisecond
	e.falso.mu.Unlock()
	e.arrancar()
	e.esperarConexion("desconectado")

	err := e.rutas.asegurar(context.Background(), "POST", "/prueba")
	if err == nil {
		t.Fatal("asegurar debía rendirse al vencer el plazo sin conectar")
	}
	if !strings.Contains(err.Error(), "sigue conectando") {
		t.Fatalf("error = %q, se esperaba «sigue conectando»", err)
	}
	e.esperarConexion("conectado")
}

// TestHitRunConectarRespondeSinEsperar: POST conectar en Hit&Run no bloquea la
// petición: contesta al momento aunque el login siga en marcha.
// Tarea 58: la conexión abierta con «Conectar» no la corta la inactividad;
// «Desconectar» sí la cierra.
func TestHitRunNoCortaLaConexionAbiertaAMano(t *testing.T) {
	e, reloj := entornoHitRun(t, 5)
	e.arrancar()
	e.esperarConexion("desconectado")
	r := e.pedir(peticion{metodo: http.MethodPost, ruta: "/api/soulseek/conectar"})
	if r.estado != http.StatusOK {
		t.Fatalf("POST conectar = %d %s", r.estado, r.cuerpo)
	}
	e.esperarConexion("conectado")

	reloj.avanzar(30 * time.Minute)
	e.rutas.revisarHitRun()
	if s := e.estado(); s.Conexion != "conectado" {
		t.Fatalf("conexión = %q tras 30 min: Hit&Run no debe cortar la abierta a mano", s.Conexion)
	}

	r = e.pedir(peticion{metodo: http.MethodPost, ruta: "/api/soulseek/desconectar"})
	if r.estado != http.StatusOK {
		t.Fatalf("POST desconectar = %d %s", r.estado, r.cuerpo)
	}
	e.esperarConexion("desconectado")
}

func TestHitRunConectarRespondeSinEsperar(t *testing.T) {
	e, _ := entornoHitRun(t, 5)
	e.falso.mu.Lock()
	e.falso.demoraLogin = time.Second
	e.falso.mu.Unlock()
	e.arrancar()
	e.esperarConexion("desconectado")

	inicio := time.Now()
	r := e.pedir(peticion{metodo: http.MethodPost, ruta: "/api/soulseek/conectar"})
	if r.estado != http.StatusOK {
		t.Fatalf("POST conectar = %d %s", r.estado, r.cuerpo)
	}
	if tardanza := time.Since(inicio); tardanza >= 500*time.Millisecond {
		t.Fatalf("POST conectar tardó %v: en Hit&Run debe responder al momento", tardanza)
	}
	e.esperarConexion("conectando")
}

func TestCambioDeHitRunASiempreReconecta(t *testing.T) {
	e, _ := entornoHitRun(t, 5)
	e.arrancar()
	e.esperarConexion("desconectado")

	// Sin desconexión a mano, pasar a «siempre» reconecta solo.
	e.cambiarAjustes(`{"soulseekModo":"siempre"}`)
	s := e.esperarConexion("conectado")
	if s.Modo != "siempre" {
		t.Errorf("modo = %q, se esperaba siempre", s.Modo)
	}
}

func TestCambioDeHitRunASiempreNoReconectaSiEsAMano(t *testing.T) {
	e, _ := entornoHitRun(t, 5)
	e.arrancar()
	e.esperarConexion("desconectado")

	// Desconectar a mano: el cambio de modo no debe reconectar.
	if r := e.pedir(peticion{metodo: http.MethodPost, ruta: "/api/soulseek/desconectar"}); r.estado != http.StatusOK {
		t.Fatalf("POST desconectar = %d %s", r.estado, r.cuerpo)
	}
	e.cambiarAjustes(`{"soulseekModo":"siempre"}`)
	time.Sleep(5 * intervaloPrueba)
	if s := e.estado(); s.Conexion != "desconectado" {
		t.Fatalf("tras desconectar a mano no debe reconectar: %+v", s)
	}

	// Y pulsar Conectar sí reconecta.
	e.pedir(peticion{metodo: http.MethodPost, ruta: "/api/soulseek/conectar"})
	e.esperarConexion("conectado")
}

// TestHitRunAsegurarCanceladaNoCorta: si la petición se cancela con el login a
// medias, asegurar responde «sigue conectando» y la sesión acaba Conectada.
func TestHitRunAsegurarCanceladaNoCorta(t *testing.T) {
	e, _ := entornoHitRun(t, 5)
	e.falso.mu.Lock()
	e.falso.demoraLogin = 600 * time.Millisecond
	e.falso.mu.Unlock()
	e.arrancar()
	e.esperarConexion("desconectado")

	ctx, cancelar := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancelar()
	err := e.rutas.asegurar(ctx, "POST", "/prueba")
	if err == nil || !strings.Contains(err.Error(), "sigue conectando") {
		t.Fatalf("error = %v, se esperaba «sigue conectando»", err)
	}
	e.esperarConexion("conectado")
}

// TestHitRunPlazoSuperaLogin: el plazo por defecto de asegurar debe ser mayor
// que el del login, o un login lento se cortaría justo al entrar (tarea 37).
func TestHitRunPlazoSuperaLogin(t *testing.T) {
	if plazoConectarHitRun <= sesion.TiempoLoginPorDefecto {
		t.Fatalf("plazoConectarHitRun (%v) debe superar sesion.TiempoLoginPorDefecto (%v)",
			plazoConectarHitRun, sesion.TiempoLoginPorDefecto)
	}
}
