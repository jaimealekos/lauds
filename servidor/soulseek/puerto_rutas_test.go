package soulseek

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// servicioPuertoFalso es un doble del servicio externo de comprobación de
// puerto: apunta la consulta que recibe y contesta lo que se le diga, con la
// demora que se le ponga (para probar el plazo agotado). Con conectar, antes de
// contestar abre y cierra una conexión al puerto pedido, como haría el servicio
// real al comprobar que está abierto.
type servicioPuertoFalso struct {
	consultas []string
	respuesta string
	estado    int
	demora    time.Duration
	conectar  bool
	fallos    []error
}

func (s *servicioPuertoFalso) atender(w http.ResponseWriter, req *http.Request) {
	s.consultas = append(s.consultas, req.URL.RawQuery)
	if s.conectar {
		c, err := net.Dial("tcp", "127.0.0.1:"+req.URL.Query().Get("port"))
		if err != nil {
			s.fallos = append(s.fallos, err)
		} else {
			c.Close()
		}
	}
	if s.demora > 0 {
		select {
		case <-time.After(s.demora):
		case <-req.Context().Done():
			return
		}
	}
	estado := s.estado
	if estado == 0 {
		estado = http.StatusOK
	}
	w.WriteHeader(estado)
	_, _ = w.Write([]byte(s.respuesta))
}

// montarServicioPuerto levanta el servicio falso y deja las rutas apuntándole.
func montarServicioPuerto(t *testing.T, e *entorno, respuesta string) *servicioPuertoFalso {
	t.Helper()
	return montarServicioPuertoCon(t, e, &servicioPuertoFalso{respuesta: respuesta})
}

// montarServicioPuertoCon es montarServicioPuerto con el doble ya configurado.
func montarServicioPuertoCon(t *testing.T, e *entorno, falso *servicioPuertoFalso) *servicioPuertoFalso {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(falso.atender))
	t.Cleanup(srv.Close)
	e.rutas.urlPruebaPuerto = srv.URL
	return falso
}

// puertoLibrePrueba reserva y libera un puerto local para la escucha real.
func puertoLibrePrueba(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("puerto libre: %v", err)
	}
	p := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	return p
}

// entornoPuertoReal monta el entorno con la escucha en un puerto local real,
// para que el servicio falso pueda conectar con este proceso, y acorta la
// espera de llegada para que las pruebas no tarden el segundo entero.
func entornoPuertoReal(t *testing.T) (*entorno, int) {
	t.Helper()
	e := nuevoEntorno(t, true)
	e.falso.mu.Lock()
	e.falso.escuchaReal = true
	e.falso.mu.Unlock()
	p := puertoLibrePrueba(t)
	e.cambiarAjustes(fmt.Sprintf(`{"soulseekPuerto":%d}`, p))
	e.rutas.margenComprobarPuerto = 100 * time.Millisecond
	e.rutas.pasoComprobarPuerto = 5 * time.Millisecond
	e.conectado()
	return e, p
}

// comprobarPuerto pide la ruta y descodifica el resultado si salió bien.
func comprobarPuerto(t *testing.T, e *entorno) (respuesta, resultadoPuerto) {
	t.Helper()
	r := e.pedir(peticion{metodo: http.MethodPost, ruta: "/api/soulseek/puerto/comprobar"})
	var res resultadoPuerto
	if r.estado == http.StatusOK {
		if err := json.Unmarshal(r.cuerpo, &res); err != nil {
			t.Fatalf("la respuesta no es un resultado de puerto: %v (%s)", err, r.cuerpo)
		}
	}
	return r, res
}

func TestComprobarPuertoAbierto(t *testing.T) {
	e, p := entornoPuertoReal(t)
	falso := montarServicioPuertoCon(t, e, &servicioPuertoFalso{
		respuesta: fmt.Sprintf(`<html><body><b>IP:</b> 203.0.113.7 <b>Port:</b> %d/tcp open. La comprobación se hizo desde fuera.</body></html>`, p),
		conectar:  true,
	})
	r, res := comprobarPuerto(t, e)
	if r.estado != http.StatusOK {
		t.Fatalf("comprobar puerto = %d %s", r.estado, r.cuerpo)
	}
	if !res.Abierto || res.Ajeno || res.Puerto != p || res.IP != "203.0.113.7" {
		t.Errorf("resultado = %+v", res)
	}
	if len(falso.fallos) != 0 {
		t.Errorf("el servicio falso no pudo conectar: %v", falso.fallos)
	}
}

func TestComprobarPuertoAbiertoAjeno(t *testing.T) {
	e, p := entornoPuertoReal(t)
	montarServicioPuerto(t, e, fmt.Sprintf(`IP: 203.0.113.7 Port: %d/tcp open.`, p))
	r, res := comprobarPuerto(t, e)
	if r.estado != http.StatusOK {
		t.Fatalf("comprobar puerto = %d %s", r.estado, r.cuerpo)
	}
	if !res.Abierto || !res.Ajeno || res.Puerto != p || res.IP != "203.0.113.7" {
		t.Errorf("resultado = %+v", res)
	}
}

func TestComprobarPuertoCerrado(t *testing.T) {
	e, p := entornoPuertoReal(t)
	montarServicioPuerto(t, e, fmt.Sprintf(`IP: 203.0.113.7 Port: %d/tcp CLOSED. Nadie escucha.`, p))
	r, res := comprobarPuerto(t, e)
	if r.estado != http.StatusOK {
		t.Fatalf("comprobar puerto = %d %s", r.estado, r.cuerpo)
	}
	if res.Abierto || res.Ajeno || res.Puerto != p || res.IP != "203.0.113.7" {
		t.Errorf("resultado = %+v", res)
	}
}

func TestComprobarPuertoPideElPuertoDeEscucha(t *testing.T) {
	e, p := entornoPuertoReal(t)
	falso := montarServicioPuerto(t, e, fmt.Sprintf(`IP: 1.2.3.4 Port: %d/tcp closed.`, p))
	comprobarPuerto(t, e)
	esperado := fmt.Sprintf("port=%d", p)
	if len(falso.consultas) != 1 || falso.consultas[0] != esperado {
		t.Errorf("consultas = %v, se esperaba %s", falso.consultas, esperado)
	}
}

func TestEsperarLlegadaRespetaElContexto(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.rutas.margenComprobarPuerto = time.Second
	e.rutas.pasoComprobarPuerto = 5 * time.Millisecond
	ctx, cancelar := context.WithCancel(context.Background())
	cancelar()
	if e.rutas.esperarLlegada(ctx, 0, func() uint64 { return 0 }) {
		t.Fatal("con el contexto agotado no debía llegar ninguna conexión")
	}
}

func TestComprobarPuertoFormatoRaro(t *testing.T) {
	respuestas := []string{
		`<html><body>sin nada que valga</body></html>`,
		`Port: 2234/tcp open.`,
		`IP: 1.2.3.4 Port: 9999/tcp open.`,
	}
	for _, respuesta := range respuestas {
		e := nuevoEntorno(t, true)
		e.conectado()
		montarServicioPuerto(t, e, respuesta)
		r, _ := comprobarPuerto(t, e)
		if r.estado != http.StatusBadGateway {
			t.Errorf("respuesta %q = %d %s, se esperaba 502", respuesta, r.estado, r.cuerpo)
		}
	}
}

func TestComprobarPuertoServicioCaido(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.conectado()
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	url := srv.URL
	srv.Close()
	e.rutas.urlPruebaPuerto = url
	r, _ := comprobarPuerto(t, e)
	if r.estado != http.StatusBadGateway {
		t.Errorf("servicio caído = %d %s, se esperaba 502", r.estado, r.cuerpo)
	}
}

func TestComprobarPuertoServicioConError(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.conectado()
	falso := &servicioPuertoFalso{estado: http.StatusInternalServerError, respuesta: `IP: 1.2.3.4 Port: 2234/tcp open.`}
	srv := httptest.NewServer(http.HandlerFunc(falso.atender))
	t.Cleanup(srv.Close)
	e.rutas.urlPruebaPuerto = srv.URL
	r, _ := comprobarPuerto(t, e)
	if r.estado != http.StatusBadGateway {
		t.Errorf("servicio con error = %d %s, se esperaba 502", r.estado, r.cuerpo)
	}
}

func TestComprobarPuertoPlazoAgotado(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.conectado()
	e.rutas.plazoComprobarPuerto = 20 * time.Millisecond
	falso := &servicioPuertoFalso{respuesta: `IP: 1.2.3.4 Port: 2234/tcp open.`, demora: time.Second}
	srv := httptest.NewServer(http.HandlerFunc(falso.atender))
	t.Cleanup(srv.Close)
	e.rutas.urlPruebaPuerto = srv.URL
	r, _ := comprobarPuerto(t, e)
	if r.estado != http.StatusBadGateway {
		t.Fatalf("plazo agotado = %d %s, se esperaba 502", r.estado, r.cuerpo)
	}
	if mensaje, _ := r.mapa(t)["error"].(string); !strings.Contains(mensaje, "no respondió") {
		t.Errorf("mensaje = %q, se esperaba el de plazo agotado", mensaje)
	}
}

func TestComprobarPuertoSinMotor(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.pedir(peticion{metodo: http.MethodPost, ruta: "/api/soulseek/puerto/comprobar"}).
		esperarError(t, http.StatusConflict, "Soulseek no está escuchando en ningún puerto: activa el módulo y guarda la cuenta")
}

func TestComprobarPuertoSinMotorConErrorDeMontaje(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.falso.falloEscuch = errEscuchaPrueba
	e.guardarCuenta("ana", clavePrueba)
	e.arrancar()
	mensaje := e.esperarConexion("caido").Error
	if mensaje == "" {
		t.Fatal("sin error de montaje que comprobar")
	}
	e.pedir(peticion{metodo: http.MethodPost, ruta: "/api/soulseek/puerto/comprobar"}).
		esperarError(t, http.StatusConflict, mensaje)
}
