package soulseek

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/ajustes"
	carpetasrutas "lauds/modules/lauds/servidor/carpetas"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/sesiones"
	"lauds/modules/lauds/servidor/soulseek/busqueda"
	"lauds/modules/lauds/servidor/soulseek/protocolo"
	"lauds/modules/lauds/servidor/web"
)

const (
	// intervaloPrueba es el sondeo de ajustes en las pruebas.
	intervaloPrueba = 10 * time.Millisecond
	// plazoPrueba es lo máximo que se espera a que algo ocurra.
	plazoPrueba = 3 * time.Second
	// clavePrueba es la contraseña de las pruebas: no debe salir en ninguna respuesta.
	clavePrueba = "Zx9-secreta-prueba"
)

// oyenteFalso es una escucha que no atiende a nadie y solo se cierra.
type oyenteFalso struct {
	hecho chan struct{}
	una   sync.Once
}

func (o *oyenteFalso) Accept() (net.Conn, error) {
	<-o.hecho
	return nil, net.ErrClosed
}
func (o *oyenteFalso) Close() error   { o.una.Do(func() { close(o.hecho) }); return nil }
func (o *oyenteFalso) Addr() net.Addr { return &net.TCPAddr{} }

// servidorFalso es el servidor de Soulseek de las pruebas: atiende cada
// marcado con net.Pipe, lee el Login y contesta.
type servidorFalso struct {
	t *testing.T

	mu          sync.Mutex
	marcados    int
	logins      [][]byte // carga de cada Login recibido
	busquedas   []string
	cerradas    int
	rechazar    bool
	demoraLogin time.Duration // retardo antes de contestar el Login
	puertos     []string      // direcciones pedidas a escuchar
	falloEscuch error
	// escuchaReal abre la escucha en 127.0.0.1 en vez del oyente que no
	// atiende; solo lo usan las pruebas de comprobar el puerto.
	escuchaReal bool
}

func (f *servidorFalso) marcar(_ context.Context, _ string) (net.Conn, error) {
	cliente, servidor := net.Pipe()
	f.mu.Lock()
	f.marcados++
	f.mu.Unlock()
	go f.atender(servidor)
	return cliente, nil
}

func (f *servidorFalso) escuchar(direccion string) (net.Listener, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.puertos = append(f.puertos, direccion)
	if f.falloEscuch != nil {
		return nil, f.falloEscuch
	}
	if f.escuchaReal {
		return net.Listen("tcp", "127.0.0.1"+direccion)
	}
	return &oyenteFalso{hecho: make(chan struct{})}, nil
}

// atender lee el Login, contesta y, si lo acepta, apunta las búsquedas.
func (f *servidorFalso) atender(c net.Conn) {
	defer func() {
		c.Close()
		f.mu.Lock()
		f.cerradas++
		f.mu.Unlock()
	}()
	codigo, carga, err := protocolo.LeerTrama(c, protocolo.DialectoServidor)
	if err != nil || codigo != protocolo.SrvLogin {
		return
	}
	f.mu.Lock()
	f.logins = append(f.logins, carga)
	rechazar := f.rechazar
	demora := f.demoraLogin
	f.mu.Unlock()
	if demora > 0 {
		time.Sleep(demora)
	}
	respuesta := protocolo.LoginRecibido{Ok: true, Saludo: "hola"}
	if rechazar {
		respuesta = protocolo.LoginRecibido{Motivo: "INVALIDPASS"}
	}
	c.SetWriteDeadline(time.Now().Add(plazoPrueba))
	if _, err := c.Write(respuesta.Trama()); err != nil {
		return
	}
	for {
		codigo, carga, err := protocolo.LeerTrama(c, protocolo.DialectoServidor)
		if err != nil {
			return
		}
		if codigo == protocolo.SrvFileSearch && len(carga) >= 8 {
			largo := binary.LittleEndian.Uint32(carga[4:8])
			f.mu.Lock()
			f.busquedas = append(f.busquedas, string(carga[8:8+largo]))
			f.mu.Unlock()
		}
	}
}

func (f *servidorFalso) numLogins() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.logins)
}

func (f *servidorFalso) numMarcados() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.marcados
}

func (f *servidorFalso) numCerradas() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cerradas
}

// ultimoLogin dice si el último Login recibido es el de esa cuenta.
func (f *servidorFalso) ultimoLoginEs(usuario, contrasena string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.logins) == 0 {
		return false
	}
	esperado := protocolo.Login{Usuario: usuario, Contrasena: contrasena}.Trama()[8:]
	return bytes.Equal(f.logins[len(f.logins)-1], esperado)
}

// entorno reúne las rutas, el enrutador real, el servidor falso y una sesión
// con servidor Plex, todo sobre carpetas temporales.
type entorno struct {
	t        *testing.T
	rutas    *Rutas
	router   *web.Enrutador
	ajustes  *ajustes.Almacen
	sesiones *sesiones.Almacen
	falso    *servidorFalso
	id       string
	dir      string
	musica   string
	cancelar context.CancelFunc
}

// nuevoEntorno monta las rutas con los ajustes dados (el puerto 2234 por
// defecto). No llama a Arrancar.
func nuevoEntorno(t *testing.T, activo bool) *entorno {
	t.Helper()
	anterior := log.Writer()
	log.SetOutput(io.Discard)
	t.Cleanup(func() { log.SetOutput(anterior) })
	dir := t.TempDir()
	musica := filepath.Join(dir, "musica")
	if err := os.MkdirAll(musica, 0o755); err != nil {
		t.Fatal(err)
	}

	almacenSesiones := sesiones.Cargar(filepath.Join(dir, "sessions.json"))
	almacenAjustes := ajustes.NuevoAlmacen(filepath.Join(dir, "ajustes.json"), ajustes.Ajustes{
		SoulseekActivo: activo, SoulseekPuerto: 2234, SoulseekCalidad: "flacPreferido",
		EdicionCarpetas: []carpetasrutas.Par{{Plex: musica, Local: musica}},
	})
	rutas, err := Nuevo(Dependencias{
		Sesiones: almacenSesiones, Ajustes: almacenAjustes.Leer, CarpetaDatos: filepath.Join(dir, "datos"),
	})
	if err != nil {
		t.Fatalf("Nuevo: %v", err)
	}
	falso := &servidorFalso{t: t}
	rutas.marcar = falso.marcar
	rutas.escuchar = falso.escuchar
	rutas.direccion = "falso"
	rutas.intervaloAjustes = intervaloPrueba
	rutas.intervaloHitRun = intervaloPrueba

	s := almacenSesiones.Asegurar(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	almacenSesiones.Actualizar(s.ID, func(x *sesiones.Sesion) {
		x.Server = &plex.Servidor{BaseURI: "http://plex.local", Token: "TOKEN", MachineID: "maquina"}
	})
	router := web.NuevoEnrutador()
	rutas.Registrar(router)
	return &entorno{
		t: t, rutas: rutas, router: router, ajustes: almacenAjustes, sesiones: almacenSesiones,
		falso: falso, id: s.ID, dir: dir, musica: musica,
	}
}

// arrancar llama a Arrancar y registra la parada al acabar la prueba.
func (e *entorno) arrancar() {
	e.t.Helper()
	ctx, cancelar := context.WithCancel(context.Background())
	e.cancelar = cancelar
	e.t.Cleanup(func() {
		cancelar()
		e.rutas.Esperar()
	})
	e.rutas.Arrancar(ctx)
}

// cambiarAjustes aplica un trozo de ajustes en JSON.
func (e *entorno) cambiarAjustes(json string) {
	e.t.Helper()
	if _, err := e.ajustes.Cambiar([]byte(json)); err != nil {
		e.t.Fatalf("Cambiar(%s): %v", json, err)
	}
}

// guardarCuenta pone la cuenta por la API.
func (e *entorno) guardarCuenta(usuario, contrasena string) {
	e.t.Helper()
	r := e.json(http.MethodPut, "/api/soulseek/cuenta", map[string]string{"usuario": usuario, "contrasena": contrasena})
	if r.estado != http.StatusOK {
		e.t.Fatalf("PUT cuenta = %d %s", r.estado, r.cuerpo)
	}
}

// peticion describe qué se pide en una prueba.
type peticion struct {
	metodo string
	ruta   string
	cuerpo string
	sinXGB bool
	sinSes bool
}

// respuesta es lo que se lee de una respuesta atendida.
type respuesta struct {
	estado    int
	cuerpo    []byte
	cabeceras http.Header
}

// pedir atiende una petición con el enrutador. Por defecto lleva sesión y X-GB.
func (e *entorno) pedir(p peticion) respuesta {
	e.t.Helper()
	var cuerpo io.Reader
	if p.cuerpo != "" {
		cuerpo = strings.NewReader(p.cuerpo)
	}
	req := httptest.NewRequest(p.metodo, p.ruta, cuerpo)
	if !p.sinXGB {
		req.Header.Set("X-GB", "1")
	}
	if !p.sinSes {
		req.Header.Set("Cookie", "gbsid="+e.id)
	}
	rr := httptest.NewRecorder()
	if !e.router.Atender(rr, req) {
		e.t.Fatalf("%s %s no fue atendida", p.metodo, p.ruta)
	}
	datos, err := io.ReadAll(rr.Result().Body)
	if err != nil {
		e.t.Fatalf("no se pudo leer la respuesta: %v", err)
	}
	if bytes.Contains(datos, []byte(clavePrueba)) {
		e.t.Fatalf("%s %s devolvió la contraseña: %s", p.metodo, p.ruta, datos)
	}
	return respuesta{estado: rr.Result().StatusCode, cuerpo: datos, cabeceras: rr.Result().Header}
}

// json pide con un cuerpo JSON.
func (e *entorno) json(metodo, ruta string, cuerpo any) respuesta {
	e.t.Helper()
	datos, err := json.Marshal(cuerpo)
	if err != nil {
		e.t.Fatal(err)
	}
	return e.pedir(peticion{metodo: metodo, ruta: ruta, cuerpo: string(datos)})
}

// mapa descodifica la respuesta como objeto JSON.
func (r respuesta) mapa(t *testing.T) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(r.cuerpo, &m); err != nil {
		t.Fatalf("la respuesta no es un objeto JSON: %q", r.cuerpo)
	}
	return m
}

// esperarError comprueba estado y mensaje exacto.
func (r respuesta) esperarError(t *testing.T, estado int, mensaje string) {
	t.Helper()
	if r.estado != estado {
		t.Fatalf("estado = %d (%s), se esperaba %d", r.estado, r.cuerpo, estado)
	}
	if got, _ := r.mapa(t)["error"].(string); got != mensaje {
		t.Fatalf("error = %q, se esperaba %q", got, mensaje)
	}
}

// estado lee GET estado.
func (e *entorno) estado() Estado {
	e.t.Helper()
	r := e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/soulseek/estado"})
	if r.estado != http.StatusOK {
		e.t.Fatalf("GET estado = %d %s", r.estado, r.cuerpo)
	}
	var s Estado
	if err := json.Unmarshal(r.cuerpo, &s); err != nil {
		e.t.Fatal(err)
	}
	return s
}

// esperarConexion espera a que el estado llegue a esa conexión.
func (e *entorno) esperarConexion(quiero string) Estado {
	e.t.Helper()
	fin := time.Now().Add(plazoPrueba)
	for time.Now().Before(fin) {
		if s := e.estado(); s.Conexion == quiero {
			return s
		}
		time.Sleep(time.Millisecond)
	}
	s := e.estado()
	e.t.Fatalf("conexion = %q (%s), se esperaba %q", s.Conexion, s.Error, quiero)
	return s
}

// esperar espera a que cond sea verdadera.
func esperar(t *testing.T, descripcion string, cond func() bool) {
	t.Helper()
	fin := time.Now().Add(plazoPrueba)
	for time.Now().Before(fin) {
		if cond() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("no ocurrió a tiempo: %s", descripcion)
}

// buscadorFalso devuelve una búsqueda fija y delega el resto en el real.
type buscadorFalso struct {
	buscador
	instantanea busqueda.Instantanea
}

func (b buscadorFalso) Ver(id string) (busqueda.Instantanea, error) {
	if id != b.instantanea.ID {
		return busqueda.Instantanea{}, busqueda.ErrNoExiste
	}
	return b.instantanea, nil
}

// inyectarBusqueda cambia el buscador del motor por uno que devuelve inst.
func (e *entorno) inyectarBusqueda(inst busqueda.Instantanea) {
	e.t.Helper()
	e.rutas.mu.Lock()
	defer e.rutas.mu.Unlock()
	if e.rutas.motor == nil {
		e.t.Fatal("no hay motor donde inyectar la búsqueda")
	}
	e.rutas.motor.buscador = buscadorFalso{buscador: e.rutas.motor.buscador, instantanea: inst}
}

// conectado deja el módulo encendido, con cuenta, arrancado y conectado.
func (e *entorno) conectado() {
	e.t.Helper()
	e.guardarCuenta("ana", clavePrueba)
	e.arrancar()
	e.esperarConexion("conectado")
}

var errEscuchaPrueba = errors.New("puerto ocupado de mentira")
