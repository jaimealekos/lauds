package sesiones

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/plex"
)

// silenciarRegistro deja el registro en un búfer para que las pruebas puedan
// comprobar qué se avisó y qué no, y lo restaura al terminar.
func silenciarRegistro(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	anterior := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(anterior) })
	return &buf
}

// peticion crea una petición GET con las cabeceras Cookie indicadas, que es lo
// único que miran las funciones de este paquete.
func peticion(cookies ...string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	for _, c := range cookies {
		r.Header.Add("Cookie", c)
	}
	return r
}

// comprobar401 admite el error del servidor de Plex cuando no hay ninguno.
func comprobar401(t *testing.T, err error) {
	t.Helper()
	var fe *fallo.Error
	if !errors.As(err, &fe) {
		t.Fatalf("err = %v, se esperaba *fallo.Error", err)
	}
	if fe.Estado != 401 || fe.Mensaje != "Sesión sin servidor Plex configurado" {
		t.Errorf("fallo = {%d, %q}, se esperaba {401, %q}", fe.Estado, fe.Mensaje, "Sesión sin servidor Plex configurado")
	}
}

// TestCargarFicheroAusente: un fichero que no existe no es un fallo ni deja
// rastro en el registro.
func TestCargarFicheroAusente(t *testing.T) {
	buf := silenciarRegistro(t)
	a := Cargar(filepath.Join(t.TempDir(), "sessions.json"))
	if len(a.sesiones) != 0 {
		t.Errorf("sesiones = %d, se esperaba un almacén vacío", len(a.sesiones))
	}
	if buf.Len() != 0 {
		t.Errorf("hubo registro: %q", buf.String())
	}
}

// TestCargarSesionesDeNode carga un sessions.json como lo deja Node, con las
// claves en otro orden y una conexión con la clave extra IPv6, y comprueba que
// todos los campos llegan.
func TestCargarSesionesDeNode(t *testing.T) {
	buf := silenciarRegistro(t)
	carpeta := t.TempDir()
	ruta := filepath.Join(carpeta, "sessions.json")
	ahora := time.Now().UnixMilli()
	contenido := fmt.Sprintf(`{"s1":{"id":"s1","createdAt":1,"touchedAt":%d,"user":{"username":"u","email":"e","thumb":"t","uuid":"uuid-1"},"server":{"baseUri":"http://p:32400","token":"TOKEN-SECRETO","name":"n","machineId":"m"},"accountToken":"a"},"s2":{"id":"s2","createdAt":1,"touchedAt":%d,"pendingToken":"p","pendingPin":{"id":7,"code":"c"},"pendingServers":[{"name":"n","clientIdentifier":"c","accessToken":"x","connections":[{"uri":"https://u","local":true,"relay":false,"protocol":"https","address":"1.2.3.4","port":32400,"IPv6":false}]}]}}`, ahora, ahora)
	if err := os.WriteFile(ruta, []byte(contenido), 0600); err != nil {
		t.Fatalf("no se pudo preparar sessions.json: %v", err)
	}

	a := Cargar(ruta)
	if len(a.sesiones) != 2 {
		t.Fatalf("sesiones = %d, se esperaban 2", len(a.sesiones))
	}
	s1 := a.sesiones["s1"]
	if s1 == nil {
		t.Fatal("falta la sesión s1")
	}
	if s1.ID != "s1" || s1.CreatedAt != 1 || s1.TouchedAt != ahora {
		t.Errorf("s1 = %+v, se esperaban id s1, createdAt 1 y touchedAt %d", s1, ahora)
	}
	if s1.User == nil || s1.User.Username != "u" || s1.User.Email != "e" || s1.User.Thumb != "t" ||
		s1.User.UUID != "uuid-1" {
		t.Errorf("s1.User = %+v", s1.User)
	}
	if s1.Server == nil || s1.Server.BaseURI != "http://p:32400" || s1.Server.Token != "TOKEN-SECRETO" ||
		s1.Server.Nombre != "n" || s1.Server.MachineID != "m" {
		t.Errorf("s1.Server = %+v", s1.Server)
	}
	if s1.AccountToken != "a" {
		t.Errorf("s1.AccountToken = %q", s1.AccountToken)
	}

	s2 := a.sesiones["s2"]
	if s2 == nil {
		t.Fatal("falta la sesión s2")
	}
	if s2.PendingToken != "p" || len(s2.PendingServers) != 1 {
		t.Fatalf("s2.PendingToken = %q, pendingServers = %d", s2.PendingToken, len(s2.PendingServers))
	}
	if s2.PendingPIN == nil || s2.PendingPIN.ID != 7 || s2.PendingPIN.Code != "c" {
		t.Fatalf("s2.PendingPIN = %+v", s2.PendingPIN)
	}
	p := s2.PendingServers[0]
	if p.Name != "n" || p.ClientIdentifier != "c" || p.AccessToken != "x" || len(p.Connections) != 1 {
		t.Fatalf("pendiente = %+v", p)
	}
	conexion := p.Connections[0]
	esperada := plex.Conexion{URI: "https://u", Local: true, Relay: false, Protocol: "https", Address: "1.2.3.4", Port: 32400}
	if conexion != esperada {
		t.Errorf("conexión = %+v, se esperaba %+v", conexion, esperada)
	}
	if buf.Len() != 0 {
		t.Errorf("hubo registro: %q", buf.String())
	}
}

// TestCargarEntradasIlegibles separa la entrada que no casa con Sesion (se
// descarta sin más) del contenido que no es un objeto JSON (no se puede leer),
// incluidos los null, que Node trataba como ausentes.
func TestCargarEntradasIlegibles(t *testing.T) {
	t.Run("entrada que no casa", func(t *testing.T) {
		buf := silenciarRegistro(t)
		ruta := filepath.Join(t.TempDir(), "sessions.json")
		contenido := `{"s1":{"id":"s1","createdAt":1,"touchedAt":1},"s2":{"id":"s2","createdAt":1,"touchedAt":1},"s3":5,"s4":null}`
		if err := os.WriteFile(ruta, []byte(contenido), 0600); err != nil {
			t.Fatalf("no se pudo preparar sessions.json: %v", err)
		}
		a := Cargar(ruta)
		if len(a.sesiones) != 2 {
			t.Errorf("sesiones = %d, se esperaban 2", len(a.sesiones))
		}
		if _, existe := a.sesiones["s4"]; existe {
			t.Error("una entrada null no debería cargarse como sesión")
		}
		if n := strings.Count(buf.String(), "descartadas 2 sesiones ilegibles"); n != 1 {
			t.Errorf("registro = %q, se esperaba una sola línea de dos descartadas", buf.String())
		}
		if strings.Contains(buf.String(), "TOKEN-SECRETO") || strings.Contains(buf.String(), "s1") || strings.Contains(buf.String(), "s2") {
			t.Errorf("el registro nombra secretos o sesiones: %q", buf.String())
		}
	})

	for _, caso := range []struct{ nombre, contenido string }{
		{"json mal formado", "{mal"},
		{"array", "[]"},
		{"null", "null"},
	} {
		t.Run(caso.nombre, func(t *testing.T) {
			buf := silenciarRegistro(t)
			ruta := filepath.Join(t.TempDir(), "sessions.json")
			if err := os.WriteFile(ruta, []byte(caso.contenido), 0600); err != nil {
				t.Fatalf("no se pudo preparar sessions.json: %v", err)
			}
			a := Cargar(ruta)
			if len(a.sesiones) != 0 {
				t.Errorf("sesiones = %d, se esperaba un almacén vacío", len(a.sesiones))
			}
			if !strings.Contains(buf.String(), "[sesiones] no se pudo leer "+ruta) {
				t.Errorf("registro = %q, se esperaba el aviso de lectura", buf.String())
			}
		})
	}
}

// TestAsegurarSinCookie comprueba la cookie nueva: su cabecera literal, la
// forma del identificador, dos identificadores distintos y que con cookie
// válida no se vuelve a poner Set-Cookie.
func TestAsegurarSinCookie(t *testing.T) {
	a := Cargar(filepath.Join(t.TempDir(), "sessions.json"))
	a.ahora = func() int64 { return 1000 }

	rr := httptest.NewRecorder()
	s := a.Asegurar(rr, peticion())
	if !regexp.MustCompile(`^[A-Za-z0-9_-]{32}$`).MatchString(s.ID) {
		t.Errorf("ID = %q, se esperaba 32 caracteres de [A-Za-z0-9_-]", s.ID)
	}
	if s.CreatedAt != 1000 || s.TouchedAt != 1000 {
		t.Errorf("createdAt = %d, touchedAt = %d, se esperaban 1000", s.CreatedAt, s.TouchedAt)
	}
	esperada := "gbsid=" + s.ID + "; Path=/; HttpOnly; SameSite=Lax; Max-Age=15552000"
	if got := rr.Header().Get("Set-Cookie"); got != esperada {
		t.Errorf("Set-Cookie = %q, se esperaba %q", got, esperada)
	}

	s2 := a.Asegurar(httptest.NewRecorder(), peticion())
	if s2.ID == s.ID {
		t.Errorf("dos Asegurar dieron el mismo ID %q", s.ID)
	}

	rr3 := httptest.NewRecorder()
	s3 := a.Asegurar(rr3, peticion("gbsid="+s.ID))
	if s3.ID != s.ID {
		t.Errorf("con cookie válida ID = %q, se esperaba %q", s3.ID, s.ID)
	}
	if got := rr3.Header().Get("Set-Cookie"); got != "" {
		t.Errorf("con cookie válida Set-Cookie = %q, no debería ponerse", got)
	}
}

// TestObtenerCookie repasa las formas de cabecera que Node aceptaba y las que
// no, incluida la clase de espacio de JavaScript (U+00A0) y dos cabeceras.
func TestObtenerCookie(t *testing.T) {
	a := Cargar(filepath.Join(t.TempDir(), "sessions.json"))
	a.ahora = func() int64 { return 1000 }
	s := a.Asegurar(httptest.NewRecorder(), peticion())
	id := s.ID

	casos := []struct {
		nombre    string
		cabeceras []string
		esperado  bool
	}{
		{"simple", []string{"gbsid=" + id}, true},
		{"precedida", []string{"a=1; gbsid=" + id}, true},
		{"sin espacio", []string{"a=1;gbsid=" + id}, true},
		{"espacio duro", []string{"a=1;\u00A0gbsid=" + id}, true},
		{"sufijo", []string{"gbsid=" + id + "!resto"}, true},
		{"dos cabeceras", []string{"a=1", "gbsid=" + id}, true},
		{"prefijo pegado", []string{"xgbsid=" + id}, false},
		{"vacía", []string{"gbsid="}, false},
		{"sin cabecera", nil, false},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			_, ok := a.Obtener(peticion(caso.cabeceras...))
			if ok != caso.esperado {
				t.Errorf("encontrada = %v, se esperaba %v", ok, caso.esperado)
			}
		})
	}
}

// TestCaducidad comprueba el límite estricto de los 180 días, que justo en el
// límite sigue valiendo sin marcar cambios y un milisegundo más caduca.
func TestCaducidad(t *testing.T) {
	const base = int64(1_000_000_000_000)
	contenido := fmt.Sprintf(`{"s1":{"id":"s1","createdAt":1,"touchedAt":%d}}`, base)

	t.Run("justo en el límite sigue", func(t *testing.T) {
		ruta := filepath.Join(t.TempDir(), "sessions.json")
		if err := os.WriteFile(ruta, []byte(contenido), 0600); err != nil {
			t.Fatalf("no se pudo preparar sessions.json: %v", err)
		}
		a := Cargar(ruta)
		a.ahora = func() int64 { return base + EdadMaxima.Milliseconds() }
		antes, _ := os.ReadFile(ruta)

		s, ok := a.Obtener(peticion("gbsid=s1"))
		if !ok {
			t.Fatal("a 180 días justos debería seguir valiendo")
		}
		if s.TouchedAt != a.ahora() {
			t.Errorf("touchedAt = %d, se esperaba %d", s.TouchedAt, a.ahora())
		}
		if err := a.Guardar(); err != nil {
			t.Fatalf("Guardar devolvió error: %v", err)
		}
		despues, _ := os.ReadFile(ruta)
		if !bytes.Equal(antes, despues) {
			t.Error("Guardar reescribió sin cambios pendientes")
		}
	})

	t.Run("un ms más caduca", func(t *testing.T) {
		ruta := filepath.Join(t.TempDir(), "sessions.json")
		if err := os.WriteFile(ruta, []byte(contenido), 0600); err != nil {
			t.Fatalf("no se pudo preparar sessions.json: %v", err)
		}
		a := Cargar(ruta)
		a.ahora = func() int64 { return base + EdadMaxima.Milliseconds() + 1 }
		antes, _ := os.ReadFile(ruta)

		if _, ok := a.Obtener(peticion("gbsid=s1")); ok {
			t.Fatal("a 180 días y 1 ms no debería valer")
		}
		if _, existe := a.sesiones["s1"]; existe {
			t.Error("la sesión caducada no se borró")
		}
		if err := a.Guardar(); err != nil {
			t.Fatalf("Guardar devolvió error: %v", err)
		}
		despues, _ := os.ReadFile(ruta)
		if bytes.Equal(antes, despues) {
			t.Error("Guardar debería haber escrito el borrado")
		}
		var vuelto map[string]json.RawMessage
		if err := json.Unmarshal(despues, &vuelto); err != nil {
			t.Fatalf("el fichero no es JSON: %v", err)
		}
		if len(vuelto) != 0 {
			t.Errorf("quedaron %d sesiones escritas", len(vuelto))
		}
	})
}

// TestObtenerCopiaProfunda cambia los datos anidados de lo devuelto y comprueba
// que lo guardado no se entera.
func TestObtenerCopiaProfunda(t *testing.T) {
	a := Cargar(filepath.Join(t.TempDir(), "sessions.json"))
	a.ahora = func() int64 { return 1000 }
	s := a.Asegurar(httptest.NewRecorder(), peticion())
	a.Actualizar(s.ID, func(x *Sesion) {
		x.User = &Usuario{Username: "u", Email: "e", Thumb: "t"}
		x.Server = &plex.Servidor{BaseURI: "http://p", Token: "token", Nombre: "n", MachineID: "m"}
		x.PendingServers = []Pendiente{{
			Name:        "n",
			Connections: []plex.Conexion{{URI: "https://u"}},
		}}
	})

	obtenida, ok := a.Obtener(peticion("gbsid=" + s.ID))
	if !ok {
		t.Fatal("no se encontró la sesión")
	}
	obtenida.Server.Token = "CAMBIADO"
	obtenida.User.Email = "CAMBIADO"
	obtenida.PendingServers[0].Connections[0].URI = "CAMBIADO"

	otra, ok := a.Obtener(peticion("gbsid=" + s.ID))
	if !ok {
		t.Fatal("la segunda llamada no encontró la sesión")
	}
	if otra.Server.Token != "token" || otra.User.Email != "e" || otra.PendingServers[0].Connections[0].URI != "https://u" {
		t.Errorf("lo guardado cambió: server.token = %q, user.email = %q, connection.uri = %q",
			otra.Server.Token, otra.User.Email, otra.PendingServers[0].Connections[0].URI)
	}
}

// TestActualizar comprueba que cambia la sesión guardada, que marca cambios y
// que con una sesión inexistente devuelve false sin llamar a cambiar.
func TestActualizar(t *testing.T) {
	a := Cargar(filepath.Join(t.TempDir(), "sessions.json"))
	a.ahora = func() int64 { return 1000 }
	s := a.Asegurar(httptest.NewRecorder(), peticion())

	if !a.Actualizar(s.ID, func(x *Sesion) { x.AccountToken = "a" }) {
		t.Fatal("Actualizar de una sesión existente devolvió false")
	}
	if a.sesiones[s.ID].AccountToken != "a" {
		t.Errorf("accountToken = %q, se esperaba %q", a.sesiones[s.ID].AccountToken, "a")
	}
	if !a.sucio {
		t.Error("Actualizar no marcó cambios")
	}

	llamada := false
	if a.Actualizar("no-existe", func(*Sesion) { llamada = true }) {
		t.Error("Actualizar de una sesión inexistente devolvió true")
	}
	if llamada {
		t.Error("Actualizar llamó a cambiar con una sesión inexistente")
	}
}

// TestServidor recorre los tres casos que dan 401 y el caso correcto.
func TestServidor(t *testing.T) {
	a := Cargar(filepath.Join(t.TempDir(), "sessions.json"))
	a.ahora = func() int64 { return 1000 }

	if _, err := a.Servidor(peticion()); err == nil {
		t.Error("sin cookie se esperaba error")
	} else {
		comprobar401(t, err)
	}

	s := a.Asegurar(httptest.NewRecorder(), peticion())
	if _, err := a.Servidor(peticion("gbsid=" + s.ID)); err == nil {
		t.Error("sin servidor se esperaba error")
	} else {
		comprobar401(t, err)
	}

	a.Actualizar(s.ID, func(x *Sesion) { x.Server = &plex.Servidor{} })
	if _, err := a.Servidor(peticion("gbsid=" + s.ID)); err == nil {
		t.Error("con baseUri vacío se esperaba error")
	} else {
		comprobar401(t, err)
	}

	esperado := plex.Servidor{BaseURI: "http://p:32400", Token: "t", Nombre: "n", MachineID: "m"}
	a.Actualizar(s.ID, func(x *Sesion) { x.Server = &esperado })
	got, err := a.Servidor(peticion("gbsid=" + s.ID))
	if err != nil {
		t.Fatalf("con servidor devolvió error: %v", err)
	}
	if got != esperado {
		t.Errorf("servidor = %+v, se esperaba %+v", got, esperado)
	}
}

// TestGuardar cubre la ida y vuelta, las claves omitidas, que sin cambios no
// reescribe y que una carpeta inexistente da error hasta que se crea.
func TestGuardar(t *testing.T) {
	t.Run("ida y vuelta y claves omitidas", func(t *testing.T) {
		ruta := filepath.Join(t.TempDir(), "sessions.json")
		a := Cargar(ruta)
		a.ahora = func() int64 { return 1000 }
		s := a.Asegurar(httptest.NewRecorder(), peticion())

		if err := a.Guardar(); err != nil {
			t.Fatalf("Guardar devolvió error: %v", err)
		}
		datos, err := os.ReadFile(ruta)
		if err != nil {
			t.Fatalf("no se pudo leer lo guardado: %v", err)
		}
		for _, clave := range []string{`"user"`, `"server"`, `"pendingToken"`, `"pendingServers"`, `"accountToken"`} {
			if bytes.Contains(datos, []byte(clave)) {
				t.Errorf("el JSON no debería llevar %s: %s", clave, datos)
			}
		}
		b := Cargar(ruta)
		vuelta := b.sesiones[s.ID]
		if vuelta == nil {
			t.Fatalf("Cargar no devolvió la sesión %q", s.ID)
		}
		if !reflect.DeepEqual(*vuelta, s) {
			t.Errorf("vuelta = %+v, se esperaba %+v", *vuelta, s)
		}
	})

	t.Run("sin cambios no reescribe", func(t *testing.T) {
		ruta := filepath.Join(t.TempDir(), "sessions.json")
		a := Cargar(ruta)
		a.ahora = func() int64 { return 1000 }
		a.Asegurar(httptest.NewRecorder(), peticion())
		if err := a.Guardar(); err != nil {
			t.Fatalf("primer Guardar: %v", err)
		}
		antes, _ := os.ReadFile(ruta)
		infoAntes, err := os.Stat(ruta)
		if err != nil {
			t.Fatalf("no se pudo consultar el fichero: %v", err)
		}

		if err := a.Guardar(); err != nil {
			t.Fatalf("segundo Guardar: %v", err)
		}
		despues, _ := os.ReadFile(ruta)
		infoDespues, err := os.Stat(ruta)
		if err != nil {
			t.Fatalf("no se pudo consultar el fichero: %v", err)
		}
		if !bytes.Equal(antes, despues) || !infoAntes.ModTime().Equal(infoDespues.ModTime()) {
			t.Error("Guardar reescribió sin cambios pendientes")
		}
	})

	t.Run("carpeta inexistente", func(t *testing.T) {
		silenciarRegistro(t)
		ruta := filepath.Join(t.TempDir(), "no-existe", "sessions.json")
		a := Cargar(ruta)
		a.ahora = func() int64 { return 1000 }
		a.Asegurar(httptest.NewRecorder(), peticion())

		if err := a.Guardar(); err == nil {
			t.Fatal("con la carpeta inexistente se esperaba error")
		}
		if err := os.MkdirAll(filepath.Dir(ruta), 0700); err != nil {
			t.Fatalf("no se pudo crear la carpeta: %v", err)
		}
		if err := a.Guardar(); err != nil {
			t.Fatalf("el segundo Guardar falló: %v", err)
		}
		if _, err := os.Stat(ruta); err != nil {
			t.Errorf("el fichero no se escribió: %v", err)
		}
	})
}

// esperarFichero espera a que aparezca la ruta, con esperas cortas.
func esperarFichero(t *testing.T, ruta string, limite time.Duration) {
	t.Helper()
	fin := time.Now().Add(limite)
	for time.Now().Before(fin) {
		if _, err := os.Stat(ruta); err == nil {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("el fichero %s no apareció en %s", ruta, limite)
}

// TestVigilar comprueba el guardado periódico y que al cancelar el contexto se
// vuelca el último cambio antes de volver.
func TestVigilar(t *testing.T) {
	t.Run("guardado periódico", func(t *testing.T) {
		ruta := filepath.Join(t.TempDir(), "sessions.json")
		a := Cargar(ruta)
		a.ahora = func() int64 { return 1000 }
		a.intervalo = 10 * time.Millisecond
		a.Asegurar(httptest.NewRecorder(), peticion())

		ctx, cancel := context.WithCancel(context.Background())
		hecho := make(chan struct{})
		go func() {
			defer close(hecho)
			a.Vigilar(ctx)
		}()

		esperarFichero(t, ruta, time.Second)
		cancel()
		select {
		case <-hecho:
		case <-time.After(time.Second):
			t.Fatal("Vigilar no volvió tras cancelar")
		}
	})

	// El intervalo de una hora garantiza que ningún tic escriba: el único
	// guardado posible es el final del contexto, así que la prueba es determinista.
	t.Run("último cambio al cancelar", func(t *testing.T) {
		ruta := filepath.Join(t.TempDir(), "sessions.json")
		a := Cargar(ruta)
		a.ahora = func() int64 { return 1000 }
		a.intervalo = time.Hour
		s := a.Asegurar(httptest.NewRecorder(), peticion())

		ctx, cancel := context.WithCancel(context.Background())
		hecho := make(chan struct{})
		go func() {
			defer close(hecho)
			a.Vigilar(ctx)
		}()

		a.Actualizar(s.ID, func(x *Sesion) { x.AccountToken = "final" })
		cancel()
		select {
		case <-hecho:
		case <-time.After(time.Second):
			t.Fatal("Vigilar no volvió tras cancelar")
		}

		datos, err := os.ReadFile(ruta)
		if err != nil {
			t.Fatalf("no se pudo leer el fichero: %v", err)
		}
		if !bytes.Contains(datos, []byte(`"accountToken":"final"`)) {
			t.Errorf("el último cambio no quedó escrito: %s", datos)
		}
	})
}

// TestRegistroSinSecretos comprueba que ni el Guardar fallido ni el guardado de
// Vigilar escriben en el registro un identificador de sesión o un token.
func TestRegistroSinSecretos(t *testing.T) {
	buf := silenciarRegistro(t)
	ruta := filepath.Join(t.TempDir(), "no-existe", "sessions.json")
	a := Cargar(ruta)
	a.ahora = func() int64 { return 1000 }
	s := a.Asegurar(httptest.NewRecorder(), peticion())
	a.Actualizar(s.ID, func(x *Sesion) {
		x.User = &Usuario{Username: "u"}
		x.Server = &plex.Servidor{BaseURI: "http://p", Token: "TOKEN-SECRETO"}
		x.PendingToken = "TOKEN-SECRETO"
		x.AccountToken = "TOKEN-SECRETO"
	})

	if err := a.Guardar(); err == nil {
		t.Fatal("con la carpeta inexistente se esperaba error")
	}
	if buf.Len() != 0 {
		t.Errorf("un Guardar fallido no debería registrar nada: %q", buf.String())
	}

	ctx, cancel := context.WithCancel(context.Background())
	a.intervalo = 5 * time.Millisecond
	hecho := make(chan struct{})
	go func() {
		defer close(hecho)
		a.Vigilar(ctx)
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case <-hecho:
	case <-time.After(time.Second):
		t.Fatal("Vigilar no volvió tras cancelar")
	}

	registro := buf.String()
	if !strings.Contains(registro, "[sesiones] no se pudo guardar") {
		t.Fatalf("se esperaba el aviso de guardado fallido: %q", registro)
	}
	if strings.Contains(registro, s.ID) || strings.Contains(registro, "TOKEN-SECRETO") {
		t.Errorf("el registro nombra una sesión o un token: %q", registro)
	}
}

// TestGuardarNoPierdeCambios es la prueba del cruce de Guardar: veinte
// gorrutinas cambian la misma sesión y guardan, y sin ninguna llamada más el
// fichero tiene que reflejar exactamente lo que quedó en memoria.
func TestGuardarNoPierdeCambios(t *testing.T) {
	buf := silenciarRegistro(t)
	ruta := filepath.Join(t.TempDir(), "sessions.json")
	a := Cargar(ruta)
	a.ahora = func() int64 { return 1000 }
	compartida := a.Asegurar(httptest.NewRecorder(), peticion()).ID

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			a.Actualizar(compartida, func(s *Sesion) {
				s.AccountToken = fmt.Sprintf("t%d", i)
			})
			if err := a.Guardar(); err != nil {
				t.Errorf("Guardar en gorutina: %v", err)
			}
		}(i)
	}
	wg.Wait()

	if buf.Len() != 0 {
		t.Errorf("hubo registro: %q", buf.String())
	}
	b := Cargar(ruta)
	if !reflect.DeepEqual(b.sesiones, a.sesiones) {
		t.Errorf("el fichero no refleja la memoria: fichero = %+v, memoria = %+v", b.sesiones, a.sesiones)
	}
}

// TestConcurrencia lanza 50 gorrutinas con todas las operaciones sobre sesiones
// propias y una compartida, y comprueba que no se registra nada y que el
// fichero final coincide con el mapa escrito.
func TestConcurrencia(t *testing.T) {
	buf := silenciarRegistro(t)
	ruta := filepath.Join(t.TempDir(), "sessions.json")
	a := Cargar(ruta)
	// Reloj fijo: Obtener toca TouchedAt sin marcar cambios (a propósito), así
	// que con un reloj real el fichero y la memoria diferirían en esa hora en
	// cuanto pasa un milisegundo entre operaciones (pasa con -race).
	ahora := time.Now().UnixMilli()
	a.ahora = func() int64 { return ahora }
	compartida := a.Asegurar(httptest.NewRecorder(), peticion()).ID

	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			propia := a.Asegurar(httptest.NewRecorder(), peticion()).ID
			switch i % 5 {
			case 0:
				a.Obtener(peticion("gbsid=" + propia))
			case 1:
				a.Actualizar(propia, func(s *Sesion) { s.AccountToken = fmt.Sprintf("t%d", i) })
			case 2:
				a.Borrar(propia)
			case 3:
				a.Obtener(peticion("gbsid=" + compartida))
			case 4:
				a.Guardar()
			}
		}(i)
	}
	wg.Wait()
	if err := a.Guardar(); err != nil {
		t.Fatalf("Guardar final devolvió error: %v", err)
	}
	if buf.Len() != 0 {
		t.Errorf("hubo registro: %q", buf.String())
	}
	b := Cargar(ruta)
	if !reflect.DeepEqual(b.sesiones, a.sesiones) {
		t.Errorf("el fichero no refleja la memoria: fichero = %+v, memoria = %+v", b.sesiones, a.sesiones)
	}
}

// TestBorrarCookie comprueba la cabecera literal del signout.
func TestBorrarCookie(t *testing.T) {
	a := Cargar(filepath.Join(t.TempDir(), "sessions.json"))
	rr := httptest.NewRecorder()
	a.BorrarCookie(rr)
	esperada := "gbsid=; Path=/; HttpOnly; SameSite=Lax; Max-Age=0"
	if got := rr.Header().Get("Set-Cookie"); got != esperada {
		t.Errorf("Set-Cookie = %q, se esperaba %q", got, esperada)
	}

	a.CookieSegura = true
	rr = httptest.NewRecorder()
	a.BorrarCookie(rr)
	esperada += "; Secure"
	if got := rr.Header().Get("Set-Cookie"); got != esperada {
		t.Errorf("Set-Cookie segura = %q, se esperaba %q", got, esperada)
	}
}

// TestCookieSegura comprueba el criterio 12: al crear y al borrar, Secure solo
// con CookieSegura.
func TestCookieSegura(t *testing.T) {
	a := Cargar(filepath.Join(t.TempDir(), "sessions.json"))
	a.CookieSegura = true

	rr := httptest.NewRecorder()
	a.Asegurar(rr, peticion())
	if got := rr.Header().Get("Set-Cookie"); !strings.HasSuffix(got, "; Secure") {
		t.Errorf("Set-Cookie de Asegurar = %q, se esperaba terminada en «; Secure»", got)
	}

	a.CookieSegura = false
	rr = httptest.NewRecorder()
	a.Asegurar(rr, peticion())
	if got := rr.Header().Get("Set-Cookie"); strings.Contains(got, "Secure") {
		t.Errorf("Set-Cookie sin CookieSegura = %q, no debía llevar Secure", got)
	}
}

// TestDescartarSinCuenta comprueba el criterio 5: se van las sesiones sin User
// y las que lo tienen sin UUID, y se queda la de la cuenta verificada.
func TestDescartarSinCuenta(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "sessions.json")
	contenido := `{` +
		`"sin-usuario":{"id":"sin-usuario","createdAt":1,"touchedAt":1},` +
		`"sin-uuid":{"id":"sin-uuid","createdAt":1,"touchedAt":1,"user":{"username":"u"}},` +
		`"con-uuid":{"id":"con-uuid","createdAt":1,"touchedAt":1,"user":{"username":"u","uuid":"uuid-1"}}` +
		`}`
	if err := os.WriteFile(ruta, []byte(contenido), 0600); err != nil {
		t.Fatalf("no se pudo preparar sessions.json: %v", err)
	}
	a := Cargar(ruta)
	if n := a.DescartarSinCuenta(); n != 2 {
		t.Errorf("descartadas = %d, se esperaban 2", n)
	}
	if _, ok := a.sesiones["con-uuid"]; !ok {
		t.Error("se borró la sesión con cuenta verificada")
	}
	if _, ok := a.sesiones["sin-usuario"]; ok {
		t.Error("sigue la sesión sin usuario")
	}
	if _, ok := a.sesiones["sin-uuid"]; ok {
		t.Error("sigue la sesión sin UUID")
	}
	a.ahora = func() int64 { return 2 }
	if err := a.Guardar(); err != nil {
		t.Fatalf("Guardar: %v", err)
	}
	b := Cargar(ruta)
	if len(b.sesiones) != 1 {
		t.Errorf("sessions.json tiene %d sesiones, se esperaba 1", len(b.sesiones))
	}
}

// TestDescartarAjenas comprueba que, con dueño, se van las sesiones de otras
// cuentas y las que no tienen cuenta verificada, y que sin dueño no toca nada.
func TestDescartarAjenas(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "sessions.json")
	contenido := `{` +
		`"dueno":{"id":"dueno","createdAt":1,"touchedAt":1,"user":{"username":"u","uuid":"uuid-dueno"}},` +
		`"ajena":{"id":"ajena","createdAt":1,"touchedAt":1,"user":{"username":"o","uuid":"uuid-otra"}},` +
		`"sin-usuario":{"id":"sin-usuario","createdAt":1,"touchedAt":1},` +
		`"sin-uuid":{"id":"sin-uuid","createdAt":1,"touchedAt":1,"user":{"username":"u"}}` +
		`}`
	if err := os.WriteFile(ruta, []byte(contenido), 0600); err != nil {
		t.Fatalf("no se pudo preparar sessions.json: %v", err)
	}

	a := Cargar(ruta)
	if n := a.DescartarAjenas(""); n != 0 {
		t.Errorf("sin dueño descartadas = %d, se esperaba 0", n)
	}
	if len(a.sesiones) != 4 {
		t.Fatalf("sin dueño quedan %d sesiones, se esperaban 4", len(a.sesiones))
	}

	if n := a.DescartarAjenas("uuid-dueno"); n != 3 {
		t.Errorf("descartadas = %d, se esperaban 3", n)
	}
	if _, ok := a.sesiones["dueno"]; !ok {
		t.Error("se borró la sesión del dueño")
	}
	for _, id := range []string{"ajena", "sin-usuario", "sin-uuid"} {
		if _, ok := a.sesiones[id]; ok {
			t.Errorf("sigue la sesión %q", id)
		}
	}
}

// TestGuardarPurgaCaducadas comprueba que Guardar borra las sesiones caducadas
// aunque su cookie no vuelva y no hubiera otros cambios, con su PendingToken.
func TestGuardarPurgaCaducadas(t *testing.T) {
	const base = int64(1_000_000_000_000)
	ruta := filepath.Join(t.TempDir(), "sessions.json")
	contenido := fmt.Sprintf(`{"vieja":{"id":"vieja","createdAt":1,"touchedAt":%d,"pendingToken":"TOKEN-VIEJO"},`+
		`"viva":{"id":"viva","createdAt":1,"touchedAt":%d}}`, base, base+1)
	if err := os.WriteFile(ruta, []byte(contenido), 0600); err != nil {
		t.Fatalf("no se pudo preparar sessions.json: %v", err)
	}
	a := Cargar(ruta)
	a.ahora = func() int64 { return base + EdadMaxima.Milliseconds() + 1 }

	if err := a.Guardar(); err != nil {
		t.Fatalf("Guardar devolvió error: %v", err)
	}
	datos, err := os.ReadFile(ruta)
	if err != nil {
		t.Fatalf("no se pudo leer lo guardado: %v", err)
	}
	if bytes.Contains(datos, []byte("TOKEN-VIEJO")) || bytes.Contains(datos, []byte(`"vieja"`)) {
		t.Errorf("la caducada sigue en el fichero: %s", datos)
	}
	if !bytes.Contains(datos, []byte(`"viva"`)) {
		t.Errorf("la sesión viva se perdió: %s", datos)
	}
}
