package soulseek

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/soulseek/busqueda"
	"lauds/modules/lauds/servidor/soulseek/protocolo"
)

func TestSinSesionTodasDan401(t *testing.T) {
	e := nuevoEntorno(t, true)
	rutas := []peticion{
		{metodo: http.MethodGet, ruta: "/api/soulseek/estado"},
		{metodo: http.MethodGet, ruta: "/api/soulseek/cuenta"},
		{metodo: http.MethodPut, ruta: "/api/soulseek/cuenta", cuerpo: `{"usuario":"a"}`},
		{metodo: http.MethodPost, ruta: "/api/soulseek/probar"},
		{metodo: http.MethodPost, ruta: "/api/soulseek/conectar"},
		{metodo: http.MethodPost, ruta: "/api/soulseek/desconectar"},
		{metodo: http.MethodPost, ruta: "/api/soulseek/busquedas", cuerpo: `{"artista":"a"}`},
		{metodo: http.MethodGet, ruta: "/api/soulseek/busquedas/0123456789abcdef"},
		{metodo: http.MethodDelete, ruta: "/api/soulseek/busquedas/0123456789abcdef"},
		{metodo: http.MethodGet, ruta: "/api/soulseek/carpetas?usuario=ana&carpeta=x"},
		{metodo: http.MethodGet, ruta: "/api/soulseek/trabajos"},
		{metodo: http.MethodPost, ruta: "/api/soulseek/trabajos", cuerpo: `{}`},
		{metodo: http.MethodPost, ruta: "/api/soulseek/trabajos/0123456789ab/reintentar"},
		{metodo: http.MethodDelete, ruta: "/api/soulseek/trabajos/0123456789ab"},
		{metodo: http.MethodDelete, ruta: "/api/soulseek/trabajos?terminados=1"},
	}
	for _, p := range rutas {
		p.sinSes = true
		if r := e.pedir(p); r.estado != http.StatusUnauthorized {
			t.Errorf("%s %s sin sesión = %d, se esperaba 401", p.metodo, p.ruta, r.estado)
		}
	}
}

func TestModuloApagado(t *testing.T) {
	e := nuevoEntorno(t, false)
	s := e.estado()
	if s.Activo || s.Conexion != "apagado" {
		t.Errorf("estado = %+v, se esperaba apagado", s)
	}
	const mensaje = "El módulo Soulseek está apagado: actívalo en Ajustes › Sonido › Módulos"
	rutas := []peticion{
		{metodo: http.MethodGet, ruta: "/api/soulseek/cuenta"},
		{metodo: http.MethodPut, ruta: "/api/soulseek/cuenta", cuerpo: `{"usuario":"a"}`},
		{metodo: http.MethodPost, ruta: "/api/soulseek/probar"},
		{metodo: http.MethodPost, ruta: "/api/soulseek/conectar"},
		{metodo: http.MethodPost, ruta: "/api/soulseek/desconectar"},
		{metodo: http.MethodPost, ruta: "/api/soulseek/busquedas", cuerpo: `{"artista":"a"}`},
		{metodo: http.MethodGet, ruta: "/api/soulseek/busquedas/0123456789abcdef"},
		{metodo: http.MethodGet, ruta: "/api/soulseek/carpetas?usuario=ana&carpeta=x"},
		{metodo: http.MethodGet, ruta: "/api/soulseek/trabajos"},
		{metodo: http.MethodPost, ruta: "/api/soulseek/trabajos", cuerpo: `{}`},
		{metodo: http.MethodDelete, ruta: "/api/soulseek/trabajos?terminados=1"},
	}
	for _, p := range rutas {
		e.pedir(p).esperarError(t, http.StatusConflict, mensaje)
	}
}

func TestPostSinXGBDa403(t *testing.T) {
	e := nuevoEntorno(t, true)
	r := e.pedir(peticion{metodo: http.MethodPost, ruta: "/api/soulseek/conectar", sinXGB: true})
	if r.estado != http.StatusForbidden {
		t.Errorf("POST sin X-GB = %d, se esperaba 403", r.estado)
	}
}

func TestEncendidoSinCuenta(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.arrancar()
	s := e.estado()
	if s.Conexion != "sin-cuenta" || s.Usuario != "" || s.Puerto != 2234 || !s.Activo {
		t.Errorf("estado = %+v", s)
	}
	time.Sleep(5 * intervaloPrueba)
	if n := e.falso.numMarcados(); n != 0 {
		t.Errorf("Marcar se llamó %d veces sin cuenta", n)
	}
}

func TestCuentaGuardarLeerYValidar(t *testing.T) {
	e := nuevoEntorno(t, true)
	// Primer guardado sin contraseña: falta la contraseña, no «cambió de usuario».
	e.json(http.MethodPut, "/api/soulseek/cuenta", map[string]string{"usuario": "ana"}).
		esperarError(t, http.StatusBadRequest, "La contraseña de Soulseek no puede estar vacía")
	r := e.json(http.MethodPut, "/api/soulseek/cuenta", map[string]string{"usuario": "ana", "contrasena": clavePrueba})
	if r.estado != http.StatusOK {
		t.Fatalf("PUT cuenta = %d %s", r.estado, r.cuerpo)
	}
	m := r.mapa(t)
	if m["usuario"] != "ana" || m["hayContrasena"] != true || len(m) != 2 {
		t.Errorf("respuesta = %v", m)
	}
	ruta := filepath.Join(e.dir, "datos", "soulseek", "cuenta.json")
	info, err := os.Stat(ruta)
	if err != nil {
		t.Fatalf("cuenta.json no existe: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("permisos de cuenta.json = %v, se esperaba 0600", info.Mode().Perm())
	}
	g := e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/soulseek/cuenta"})
	if got := g.mapa(t); got["usuario"] != "ana" || got["hayContrasena"] != true || len(got) != 2 {
		t.Errorf("GET cuenta = %v", got)
	}

	// Sin contraseña conserva la guardada (mismo usuario).
	r = e.json(http.MethodPut, "/api/soulseek/cuenta", map[string]string{"usuario": "ana"})
	if m := r.mapa(t); m["usuario"] != "ana" || m["hayContrasena"] != true {
		t.Errorf("PUT sin contraseña = %v", m)
	}
	if e.rutas.cuentaActual().Contrasena != clavePrueba {
		t.Error("PUT sin contrasena no conservó la guardada")
	}

	// Cambiar de usuario exige contraseña.
	e.json(http.MethodPut, "/api/soulseek/cuenta", map[string]string{"usuario": "pepe"}).
		esperarError(t, http.StatusBadRequest, "Has cambiado de usuario: escribe también su contraseña.")
	if e.rutas.cuentaActual().Usuario != "ana" {
		t.Error("el cambio de usuario sin contraseña no debía guardarse")
	}
	e.guardarCuenta("pepe", clavePrueba+"2")
	if e.rutas.cuentaActual().Usuario != "pepe" || e.rutas.cuentaActual().Contrasena != clavePrueba+"2" {
		t.Error("cambiar de usuario con contraseña no guardó la cuenta nueva")
	}

	e.json(http.MethodPut, "/api/soulseek/cuenta", map[string]string{"usuario": " "}).
		esperarError(t, http.StatusBadRequest, "Falta el usuario de Soulseek")
	e.json(http.MethodPut, "/api/soulseek/cuenta", map[string]string{"usuario": strings.Repeat("a", 31)}).
		esperarError(t, http.StatusBadRequest, "El usuario de Soulseek no puede pasar de 30 caracteres")
	e.json(http.MethodPut, "/api/soulseek/cuenta", map[string]string{"usuario": "a", "contrasena": ""}).
		esperarError(t, http.StatusBadRequest, "La contraseña de Soulseek no puede estar vacía")
}

func TestCuentaSeLeeAlCrear(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.guardarCuenta("ana", clavePrueba)
	otra, err := Nuevo(Dependencias{
		Sesiones: e.sesiones, Ajustes: e.ajustes.Leer, CarpetaDatos: filepath.Join(e.dir, "datos"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if c := otra.cuentaActual(); c.Usuario != "ana" || c.Contrasena != clavePrueba {
		t.Errorf("cuenta leída = %+v", c)
	}
}

func TestCuentaIlegibleSeIgnora(t *testing.T) {
	e := nuevoEntorno(t, true)
	if err := os.WriteFile(filepath.Join(e.dir, "datos", "soulseek", "cuenta.json"), []byte("{no es json"), 0o600); err != nil {
		t.Fatal(err)
	}
	otra, err := Nuevo(Dependencias{
		Sesiones: e.sesiones, Ajustes: e.ajustes.Leer, CarpetaDatos: filepath.Join(e.dir, "datos"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if c := otra.cuentaActual(); c.completa() {
		t.Errorf("cuenta = %+v, se esperaba vacía", c)
	}
}

func TestConectaYSigueLosAjustes(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.conectado()
	if n := e.falso.numLogins(); n != 1 || !e.falso.ultimoLoginEs("ana", clavePrueba) {
		t.Fatalf("logins = %d, se esperaba 1 con la cuenta guardada", n)
	}
	if s := e.estado(); s.Usuario != "ana" || s.Puerto != 2234 {
		t.Errorf("estado = %+v", s)
	}

	e.cambiarAjustes(`{"soulseekActivo":false}`)
	e.esperarConexion("apagado")
	esperar(t, "la conexión falsa se cierra", func() bool { return e.falso.numCerradas() >= 1 })

	e.cambiarAjustes(`{"soulseekActivo":true}`)
	e.esperarConexion("conectado")
	if n := e.falso.numLogins(); n != 2 {
		t.Errorf("logins = %d, se esperaba 2", n)
	}
}

func TestCambiarPuertoRemonta(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.conectado()
	e.cambiarAjustes(`{"soulseekPuerto":3000}`)
	esperar(t, "escuchar con el puerto nuevo", func() bool {
		e.falso.mu.Lock()
		defer e.falso.mu.Unlock()
		for _, p := range e.falso.puertos {
			if p == ":3000" {
				return true
			}
		}
		return false
	})
	esperar(t, "login nuevo", func() bool { return e.falso.numLogins() == 2 })
	s := e.esperarConexion("conectado")
	if s.Puerto != 3000 {
		t.Errorf("puerto = %d, se esperaba 3000", s.Puerto)
	}
}

func TestPutCuentaConMotorReconecta(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.conectado()
	e.guardarCuenta("otro", clavePrueba+"2")
	esperar(t, "login con la cuenta nueva", func() bool {
		return e.falso.numLogins() == 2 && e.falso.ultimoLoginEs("otro", clavePrueba+"2")
	})
	e.esperarConexion("conectado")
}

func TestDesconectarYConectar(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.conectado()
	r := e.pedir(peticion{metodo: http.MethodPost, ruta: "/api/soulseek/desconectar"})
	if r.estado != http.StatusOK {
		t.Fatalf("POST desconectar = %d %s", r.estado, r.cuerpo)
	}
	if m := r.mapa(t); m["conexion"] != "desconectado" {
		t.Fatalf("conexion = %v, se esperaba desconectado", m["conexion"])
	}
	antes := e.falso.numLogins()
	time.Sleep(5 * intervaloPrueba)
	if n := e.falso.numLogins(); n != antes {
		t.Errorf("logins = %d: estando desconectado no debe reintentar", n)
	}
	e.pedir(peticion{metodo: http.MethodPost, ruta: "/api/soulseek/conectar"})
	e.esperarConexion("conectado")
	esperar(t, "login tras pulsar conectar", func() bool { return e.falso.numLogins() > antes })
}

func TestCuentaEstandoDesconectado(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.conectado()
	e.pedir(peticion{metodo: http.MethodPost, ruta: "/api/soulseek/desconectar"})
	e.esperarConexion("desconectado")
	e.guardarCuenta("otro", clavePrueba+"2")
	esperar(t, "login con la cuenta nueva", func() bool {
		return e.falso.numLogins() == 2 && e.falso.ultimoLoginEs("otro", clavePrueba+"2")
	})
	e.esperarConexion("conectado")
}

func TestCambioDeCuentaRechazado(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.conectado()
	e.falso.mu.Lock()
	e.falso.rechazar = true
	e.falso.mu.Unlock()
	e.guardarCuenta("otro", clavePrueba+"2")
	esperar(t, "login nuevo rechazado", func() bool {
		return e.falso.numLogins() == 2 && e.falso.ultimoLoginEs("otro", clavePrueba+"2")
	})
	s := e.esperarConexion("credenciales")
	if !strings.Contains(s.Error, "Contraseña incorrecta") {
		t.Errorf("error = %q, se esperaba el motivo del rechazo", s.Error)
	}
	if s.Usuario != "otro" {
		t.Errorf("usuario = %q, se esperaba otro", s.Usuario)
	}
}

func TestPutCuentaSinMotorLoMonta(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.arrancar()
	e.esperarConexion("sin-cuenta")
	e.guardarCuenta("ana", clavePrueba)
	e.esperarConexion("conectado")
}

func TestAplicarPasaLaCuentaNuevaAlMotor(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.conectado()
	e.rutas.mu.Lock()
	e.rutas.cuenta = cuentaSoulseek{Usuario: "otro", Contrasena: clavePrueba + "2"}
	e.rutas.mu.Unlock()
	e.rutas.aplicar()
	esperar(t, "login con la cuenta nueva", func() bool {
		return e.falso.numLogins() == 2 && e.falso.ultimoLoginEs("otro", clavePrueba+"2")
	})
}

func TestPutCuentaConcurrenteConElMontaje(t *testing.T) {
	for i := 0; i < 5; i++ {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			e := nuevoEntorno(t, true)
			e.rutas.cuenta = cuentaSoulseek{Usuario: "ana", Contrasena: clavePrueba}
			hecho := make(chan respuesta, 1)
			go func() {
				hecho <- e.json(http.MethodPut, "/api/soulseek/cuenta", map[string]string{"usuario": "otro", "contrasena": clavePrueba + "2"})
			}()
			e.arrancar()
			if r := <-hecho; r.estado != http.StatusOK {
				t.Fatalf("PUT cuenta = %d %s", r.estado, r.cuerpo)
			}
			esperar(t, "la última cuenta llega a la sesión", func() bool {
				return e.falso.ultimoLoginEs("otro", clavePrueba+"2")
			})
			e.esperarConexion("conectado")
		})
	}
}

func TestCredencialesYConectar(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.falso.mu.Lock()
	e.falso.rechazar = true
	e.falso.mu.Unlock()
	e.guardarCuenta("ana", clavePrueba)
	e.arrancar()
	s := e.esperarConexion("credenciales")
	if s.Error == "" {
		t.Error("credenciales sin mensaje de la sesión")
	}
	antes := e.falso.numLogins()
	r := e.pedir(peticion{metodo: http.MethodPost, ruta: "/api/soulseek/conectar"})
	if r.estado != http.StatusOK {
		t.Fatalf("POST conectar = %d %s", r.estado, r.cuerpo)
	}
	esperar(t, "vuelve a marcar", func() bool { return e.falso.numLogins() > antes })
}

func TestPuertoNoSeAbre(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.falso.falloEscuch = errEscuchaPrueba
	e.guardarCuenta("ana", clavePrueba)
	e.arrancar()
	s := e.estado()
	if s.Conexion != "caido" || !strings.HasPrefix(s.Error, "No se pudo abrir el puerto de Soulseek (2234–2239): ") {
		t.Fatalf("estado = %+v", s)
	}
	if n := e.falso.numMarcados(); n != 0 {
		t.Errorf("se marcó %d veces sin puerto", n)
	}

	e.falso.mu.Lock()
	e.falso.falloEscuch = nil
	e.falso.mu.Unlock()
	e.pedir(peticion{metodo: http.MethodPost, ruta: "/api/soulseek/conectar"})
	e.esperarConexion("conectado")
}

func TestProbarSinMotor(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.guardarCuenta("ana", clavePrueba)
	r := e.pedir(peticion{metodo: http.MethodPost, ruta: "/api/soulseek/probar", cuerpo: `{}`})
	if r.estado != http.StatusOK || r.mapa(t)["ok"] != true {
		t.Fatalf("probar aceptado = %d %s", r.estado, r.cuerpo)
	}
	e.falso.mu.Lock()
	e.falso.rechazar = true
	e.falso.mu.Unlock()
	r = e.pedir(peticion{metodo: http.MethodPost, ruta: "/api/soulseek/probar", cuerpo: `{}`})
	m := r.mapa(t)
	if r.estado != http.StatusOK || m["ok"] != false || !strings.HasPrefix(m["error"].(string), "Contraseña incorrecta para ") {
		t.Fatalf("probar rechazado = %d %s", r.estado, r.cuerpo)
	}
}

func TestProbarSinCuentaDa400(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.pedir(peticion{metodo: http.MethodPost, ruta: "/api/soulseek/probar", cuerpo: `{}`}).
		esperarError(t, http.StatusBadRequest, "Falta la cuenta de Soulseek: escribe usuario y contraseña")
	e.pedir(peticion{metodo: http.MethodPost, ruta: "/api/soulseek/probar", cuerpo: `{"usuario":"a"}`}).
		esperarError(t, http.StatusBadRequest, "Falta la cuenta de Soulseek: escribe usuario y contraseña")
}

func TestProbarConMotorMismaCuentaNoAbreOtra(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.conectado()
	r := e.pedir(peticion{metodo: http.MethodPost, ruta: "/api/soulseek/probar", cuerpo: `{}`})
	if r.mapa(t)["ok"] != true {
		t.Fatalf("probar = %s", r.cuerpo)
	}
	if n := e.falso.numLogins(); n != 1 {
		t.Errorf("logins = %d: probar la misma cuenta abrió otra conexión", n)
	}
}

func TestBusquedaSinMotor(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.pedir(peticion{metodo: http.MethodPost, ruta: "/api/soulseek/busquedas", cuerpo: `{"artista":"Pixies","disco":"Doolittle"}`}).
		esperarError(t, http.StatusConflict, "Soulseek no está conectado: pulsa «Conectar» o revisa la cuenta en Ajustes › Sonido › Módulos")
	e.pedir(peticion{metodo: http.MethodPost, ruta: "/api/soulseek/busquedas", cuerpo: `{"artista":"","disco":""}`}).
		esperarError(t, http.StatusBadRequest, "La búsqueda está vacía: escribe artista o disco")
}

func TestLanzarBusqueda(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.conectado()
	r := e.pedir(peticion{metodo: http.MethodPost, ruta: "/api/soulseek/busquedas",
		cuerpo: `{"artista":" Pixies ","disco":"Doolittle","anio":1989}`})
	if r.estado != http.StatusCreated {
		t.Fatalf("POST busquedas = %d %s", r.estado, r.cuerpo)
	}
	id, _ := r.mapa(t)["id"].(string)
	if !reIDBusqueda.MatchString(id) {
		t.Errorf("id = %q, se esperaban 16 hex", id)
	}
	esperar(t, "FileSearch en el servidor", func() bool {
		e.falso.mu.Lock()
		defer e.falso.mu.Unlock()
		return len(e.falso.busquedas) == 1 && strings.EqualFold(e.falso.busquedas[0], "Pixies Doolittle")
	})
	if pistas := e.rutas.pistasDe(id); pistas == nil {
		t.Error("las pistas de la búsqueda no se guardaron (nunca nil)")
	}
}

func TestVerBusqueda(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.conectado()
	const id = "0123456789abcdef"
	e.inyectarBusqueda(busqueda.Instantanea{ID: id, Consulta: "Pixies Doolittle", Respuestas: 2, Terminada: true,
		Resultados: []protocolo.Resultado{
			resultadoDe("ana", "@@a\\Pixies\\Doolittle", "flac", 5),
			resultadoDe("bob", "@@b\\Pixies\\Doolittle", "mp3", 5),
		}})

	// Con «flac» solo queda la fuente FLAC y una oculta.
	e.cambiarAjustes(`{"soulseekCalidad":"flac"}`)
	m := e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/soulseek/busquedas/" + id}).mapa(t)
	if m["estado"] != "terminada" || m["consulta"] != "Pixies Doolittle" || m["respuestas"] != float64(2) {
		t.Errorf("busqueda = %v", m)
	}
	if f, _ := m["fuentes"].([]any); len(f) != 1 || m["ocultas"] != float64(1) {
		t.Errorf("fuentes = %v, ocultas = %v", m["fuentes"], m["ocultas"])
	}

	// Sin resultados, fuentes es [] y no null.
	e.inyectarBusqueda(busqueda.Instantanea{ID: id})
	r := e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/soulseek/busquedas/" + id})
	if m := r.mapa(t); m["estado"] != "buscando" || !strings.Contains(string(r.cuerpo), `"fuentes":[]`) {
		t.Errorf("sin resultados = %s", r.cuerpo)
	}
}

func TestVerBusquedaDesconocida(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.conectado()
	const mensaje = "Esa búsqueda ya caducó: vuelve a buscar"
	for _, id := range []string{"0123456789abcdef", "0123456789ABCDEF", "0123456789abcde", "xyz"} {
		e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/soulseek/busquedas/" + id}).
			esperarError(t, http.StatusNotFound, mensaje)
	}
}

func TestBorrarBusquedaSiempre204(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.conectado()
	for _, id := range []string{"0123456789abcdef", "no-es-un-id"} {
		if r := e.pedir(peticion{metodo: http.MethodDelete, ruta: "/api/soulseek/busquedas/" + id}); r.estado != http.StatusNoContent {
			t.Errorf("DELETE busquedas/%s = %d", id, r.estado)
		}
	}
}

func TestTrabajosValidacionYCreacion(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.conectado()
	const id = "0123456789abcdef"
	e.inyectarBusqueda(busqueda.Instantanea{ID: id, Consulta: "x", Terminada: true,
		Resultados: []protocolo.Resultado{resultadoDe("ana", "@@a\\Pixies\\Doolittle", "flac", 5)}})
	lista := e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/soulseek/busquedas/" + id}).mapa(t)["fuentes"].([]any)
	fuente := lista[0].(map[string]any)["id"].(string)

	destino := filepath.Join(e.musica, "Rock")
	if err := os.MkdirAll(destino, 0o755); err != nil {
		t.Fatal(err)
	}
	cuerpo := func(cambios map[string]any) map[string]any {
		base := map[string]any{
			"busqueda": id, "fuente": fuente, "artista": "Pixies", "disco": "Doolittle", "anio": 1989,
			"rgmbid": "11111111-1111-1111-1111-111111111111", "destino": destino, "nombreCarpeta": "Pixies - 1989 - Doolittle [FLAC]",
		}
		for k, v := range cambios {
			base[k] = v
		}
		return base
	}
	pedir := func(c map[string]any) respuesta { return e.json(http.MethodPost, "/api/soulseek/trabajos", c) }

	e.json(http.MethodPost, "/api/soulseek/trabajos", cuerpo(map[string]any{"artista": " "})).
		esperarError(t, http.StatusBadRequest, "Faltan el artista o el disco")
	pedir(cuerpo(map[string]any{"anio": 10000})).
		esperarError(t, http.StatusBadRequest, "Año no válido: tiene que estar entre 0 y 9999")
	pedir(cuerpo(map[string]any{"caratula": "http://otro/x.jpg"})).
		esperarError(t, http.StatusBadRequest, "Carátula no válida")
	fuera := filepath.Join(e.dir, "fuera")
	mkdirTodo(t, fuera)
	pedir(cuerpo(map[string]any{"destino": fuera})).
		esperarError(t, http.StatusBadRequest, "Esa carpeta está fuera de la biblioteca de música")
	inexistente := filepath.Join(e.musica, "NoHay")
	pedir(cuerpo(map[string]any{"destino": inexistente})).
		esperarError(t, http.StatusBadRequest, "La carpeta de destino no existe: "+inexistente)
	if r := pedir(cuerpo(map[string]any{"nombreCarpeta": "a/b"})); r.estado != http.StatusBadRequest {
		t.Errorf("nombre con barra = %d %s", r.estado, r.cuerpo)
	}
	pedir(cuerpo(map[string]any{"busqueda": "ffffffffffffffff"})).
		esperarError(t, http.StatusNotFound, "Esa búsqueda ya caducó: vuelve a buscar")
	pedir(cuerpo(map[string]any{"fuente": "0000000000000000"})).
		esperarError(t, http.StatusNotFound, "Esa fuente ya no está en la búsqueda: elige otra")

	existente := "Ya esta"
	if err := os.Mkdir(filepath.Join(destino, existente), 0o755); err != nil {
		t.Fatal(err)
	}
	pedir(cuerpo(map[string]any{"nombreCarpeta": existente})).
		esperarError(t, http.StatusConflict, "Ya existe «"+existente+"» en "+destino+": cambia el nombre de la carpeta")

	r := pedir(cuerpo(nil))
	if r.estado != http.StatusCreated {
		t.Fatalf("POST trabajos válido = %d %s", r.estado, r.cuerpo)
	}
	if m := r.mapa(t); m["estado"] != "en-cola" || m["artista"] != "Pixies" {
		t.Errorf("trabajo = %v", m)
	}
	datos, err := os.ReadFile(filepath.Join(e.dir, "datos", "soulseek", "trabajos.json"))
	if err != nil || !strings.Contains(string(datos), "http://plex.local") {
		t.Errorf("trabajos.json sin el servidor de la sesión (%v): %s", err, datos)
	}
	pedir(cuerpo(nil)).esperarError(t, http.StatusConflict,
		"Ya hay una descarga en marcha de ese disco: mírala en Descargas")
	if trabajo := e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/soulseek/trabajos"}); !strings.Contains(string(trabajo.cuerpo), `"Doolittle"`) {
		t.Errorf("GET trabajos = %s", trabajo.cuerpo)
	}
}

func TestTrabajosLimpiarCancelarReintentar(t *testing.T) {
	e := nuevoEntorno(t, true)
	if r := e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/soulseek/trabajos"}); string(r.cuerpo) != "[]" {
		t.Errorf("GET trabajos vacío = %s, se esperaba []", r.cuerpo)
	}
	if r := e.pedir(peticion{metodo: http.MethodDelete, ruta: "/api/soulseek/trabajos?terminados=1"}); r.estado != http.StatusNoContent {
		t.Errorf("DELETE ?terminados=1 = %d", r.estado)
	}
	e.pedir(peticion{metodo: http.MethodDelete, ruta: "/api/soulseek/trabajos"}).
		esperarError(t, http.StatusBadRequest, "Para limpiar la lista hace falta ?terminados=1")
	e.pedir(peticion{metodo: http.MethodDelete, ruta: "/api/soulseek/trabajos/0123456789ab"}).
		esperarError(t, http.StatusNotFound, "Ese trabajo no existe")
	e.pedir(peticion{metodo: http.MethodDelete, ruta: "/api/soulseek/trabajos/NOESID"}).
		esperarError(t, http.StatusNotFound, "Ese trabajo no existe")
	e.pedir(peticion{metodo: http.MethodPost, ruta: "/api/soulseek/trabajos/0123456789ab/reintentar"}).
		esperarError(t, http.StatusNotFound, "Ese trabajo no existe")
}

func TestReintentarUnTrabajoEnColaDa409(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.conectado()
	const id = "0123456789abcdef"
	e.inyectarBusqueda(busqueda.Instantanea{ID: id, Terminada: true,
		Resultados: []protocolo.Resultado{resultadoDe("ana", "@@a\\Pixies\\Doolittle", "flac", 5)}})
	fuente := e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/soulseek/busquedas/" + id}).
		mapa(t)["fuentes"].([]any)[0].(map[string]any)["id"].(string)
	destino := filepath.Join(e.musica, "Rock")
	if err := os.MkdirAll(destino, 0o755); err != nil {
		t.Fatal(err)
	}
	r := e.json(http.MethodPost, "/api/soulseek/trabajos", map[string]any{
		"busqueda": id, "fuente": fuente, "artista": "Pixies", "disco": "Doolittle",
		"destino": destino, "nombreCarpeta": "Doolittle",
	})
	if r.estado != http.StatusCreated {
		t.Fatalf("POST trabajos = %d %s", r.estado, r.cuerpo)
	}
	trabajo := r.mapa(t)["id"].(string)
	e.pedir(peticion{metodo: http.MethodPost, ruta: "/api/soulseek/trabajos/" + trabajo + "/reintentar"}).
		esperarError(t, http.StatusConflict, "Solo se puede reintentar un trabajo fallido o cancelado")
	if r := e.pedir(peticion{metodo: http.MethodDelete, ruta: "/api/soulseek/trabajos/" + trabajo}); r.estado != http.StatusNoContent {
		t.Errorf("DELETE trabajo = %d %s", r.estado, r.cuerpo)
	}
}

func TestCancelarContextoParaElMotor(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.conectado()
	e.cancelar()
	e.rutas.Esperar()
	if e.rutas.motorActual() != nil {
		t.Error("el motor sigue montado tras cancelar el contexto")
	}
	esperar(t, "la conexión falsa se cierra", func() bool { return e.falso.numCerradas() >= 1 })
	// Tras la parada, aplicar no vuelve a montar.
	e.rutas.aplicar()
	if e.rutas.motorActual() != nil {
		t.Error("aplicar montó el motor tras acabar el contexto")
	}
}

// resultadoDe arma la respuesta de un usuario con pistas en una carpeta.
func resultadoDe(usuario, carpeta, formato string, pistas int) protocolo.Resultado {
	r := protocolo.Resultado{Usuario: usuario, SlotLibre: true, Velocidad: 1 << 20}
	for i := 1; i <= pistas; i++ {
		nombre := "0" + string(rune('0'+i)) + " pista." + formato
		r.Ficheros = append(r.Ficheros, protocolo.Fichero{Ruta: carpeta + "\\" + nombre, Tamano: 30 << 20})
	}
	return r
}

// TestSinParesNoSeCreanTrabajos cubre el criterio 9: sin pares de música, el
// 409 literal antes de armar la guarda.
func TestSinParesNoSeCreanTrabajos(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.cambiarAjustes(`{"edicionCarpetas":[]}`)
	e.json(http.MethodPost, "/api/soulseek/trabajos", map[string]any{
		"artista": "Pixies", "disco": "Doolittle",
	}).esperarError(t, http.StatusConflict, mensajeSinCarpetasMusica)
}
