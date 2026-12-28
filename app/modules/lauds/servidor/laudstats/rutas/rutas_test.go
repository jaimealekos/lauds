package rutas

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
	_ "time/tzdata"

	"lauds/modules/lauds/servidor/laudstats/almacen"
	"lauds/modules/lauds/servidor/laudstats/detalle"
	"lauds/modules/lauds/servidor/laudstats/inspiracion"
	"lauds/modules/lauds/servidor/laudstats/metricas"
	"lauds/modules/lauds/servidor/laudstats/periodos"
	"lauds/modules/lauds/servidor/laudstats/plexsql"
	"lauds/modules/lauds/servidor/laudstats/sincro"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/plexdb"
	"lauds/modules/lauds/servidor/sesiones"
	"lauds/modules/lauds/servidor/web"
)

// dia son 86400 segundos, para construir instantes relativos a ahora.
const dia = 86400

func p(v int64) *int64 { return &v }

// datosSinteticos arma un almacén pequeño pero suficiente para ejercer las
// rutas: tres escuchas recientes de la cuenta 1 (una fuera de los últimos 30
// días) y una escucha reciente de la cuenta 7, en otra sección.
func datosSinteticos() *almacen.Datos {
	ahora := time.Now().Unix()
	d := almacen.DatosVacios()
	d.Cuentas = []almacen.Cuenta{
		{ID: 1, Nombre: "dueño"},
		{ID: 7, Nombre: "invitado"},
		{ID: 9, Nombre: "sin uso"},
	}
	d.Secciones = []almacen.Seccion{{ID: 18, Nombre: "Otra"}, {ID: 10, Nombre: "Música"}}
	d.Artistas = []almacen.Artista{{ItemID: 100, GUID: "guid-art", Seccion: 10, Nombre: "Radiohead"}}
	d.Escuchas = []almacen.Escucha{
		{Cuenta: 1, Seccion: 10, GUID: "g1", Titulo: "T1", Album: "A1", Artista: "Radiohead", EscuchadoEn: ahora - 1*dia, DuracionMS: p(200000), ArtistaID: p(100)},
		{Cuenta: 1, Seccion: 10, GUID: "g2", Titulo: "T2", Album: "A1", Artista: "Radiohead", EscuchadoEn: ahora - 2*dia, DuracionMS: p(180000), ArtistaID: p(100)},
		{Cuenta: 1, Seccion: 10, GUID: "g3", Titulo: "T3", Album: "A2", Artista: "Radiohead", EscuchadoEn: ahora - 40*dia, DuracionMS: p(150000), ArtistaID: p(100)},
		{Cuenta: 7, Seccion: 18, GUID: "g4", Titulo: "T4", Album: "A3", Artista: "Otro Artista", EscuchadoEn: ahora - 3*dia, DuracionMS: p(100000)},
	}
	return d
}

// apiFalsa es una fuente HTTP falsa para el sincronizador.
type apiFalsa struct {
	cuentas      []almacen.Cuenta
	dispositivos []almacen.Dispositivo
	vistas       []almacen.Escucha
}

func (a *apiFalsa) Vistas(context.Context, []int64, int64) ([]almacen.Escucha, error) {
	return a.vistas, nil
}
func (a *apiFalsa) Cuentas(context.Context) ([]almacen.Cuenta, error) { return a.cuentas, nil }
func (a *apiFalsa) Dispositivos(context.Context) ([]almacen.Dispositivo, error) {
	return a.dispositivos, nil
}

// entorno junta todo lo necesario para levantar un servidor de pruebas.
type entorno struct {
	t       *testing.T
	almacen *almacen.Almacen
	sesion  *sesiones.Almacen
	rutas   *Rutas
	srv     *httptest.Server
}

func madrid(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		t.Fatalf("no se pudo cargar Europe/Madrid: %v", err)
	}
	return loc
}

// nuevoEntorno levanta las rutas con datos sintéticos y un sincronizador con
// la fuente API indicada (puede ser nil).
func nuevoEntorno(t *testing.T, api sincro.FuenteAPI, cliente *plex.Cliente) *entorno {
	t.Helper()
	loc := madrid(t)

	alm, err := almacen.Cargar(t.TempDir() + "/laudstats.json.gz")
	if err != nil {
		t.Fatalf("Cargar devolvió error: %v", err)
	}
	if err := alm.Publicar(datosSinteticos()); err != nil {
		t.Fatalf("Publicar devolvió error: %v", err)
	}

	sinc := sincro.Nuevo(alm, nil)
	if api != nil {
		sinc.FijarFuenteAPI(api)
	}

	sesion := sesiones.Cargar(t.TempDir() + "/sessions.json")

	m := metricas.Nueva(loc)
	rt := Nuevo(Dependencias{
		Almacen:     alm,
		Metricas:    m,
		Detalle:     detalle.Nueva(m, loc),
		Inspiracion: inspiracion.Nueva(loc),
		Periodos:    periodos.Nueva(loc),
		Sincro:      sinc,
		Sesiones:    sesion,
		Loc:         loc,
		Cliente:     cliente,
		Arranque:    time.Now().Add(-5 * time.Minute),
	})

	e := web.NuevoEnrutador()
	rt.Registrar(e)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !e.Atender(w, r) {
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	return &entorno{t: t, almacen: alm, sesion: sesion, rutas: rt, srv: srv}
}

// idSesion crea una sesión con la cuenta verificada y devuelve su
// identificador.
func (e *entorno) idSesion() string {
	e.t.Helper()
	s := e.sesion.Asegurar(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	e.sesion.Actualizar(s.ID, func(x *sesiones.Sesion) {
		x.User = &sesiones.Usuario{Username: "prueba", UUID: "uuid-prueba"}
	})
	return s.ID
}

// get hace un GET autenticado con la cookie de id y devuelve estado y cuerpo
// analizado como un mapa (o lista, con destino).
func (e *entorno) peticion(metodo, id, ruta string, cabeceras map[string]string) (*http.Response, []byte) {
	e.t.Helper()
	req, err := http.NewRequest(metodo, e.srv.URL+ruta, nil)
	if err != nil {
		e.t.Fatalf("NewRequest: %v", err)
	}
	if id != "" {
		req.AddCookie(&http.Cookie{Name: sesiones.NombreCookie, Value: id})
	}
	for k, v := range cabeceras {
		req.Header.Set(k, v)
	}
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Do(req)
	if err != nil {
		e.t.Fatalf("petición %s %s: %v", metodo, ruta, err)
	}
	defer resp.Body.Close()
	var buf bytes.Buffer
	buf.ReadFrom(resp.Body)
	return resp, buf.Bytes()
}

func decodificar(t *testing.T, cuerpo []byte, destino any) {
	t.Helper()
	if err := json.Unmarshal(cuerpo, destino); err != nil {
		t.Fatalf("cuerpo no es JSON válido (%q): %v", cuerpo, err)
	}
}

// --- pruebas ---

// TestSinCookieDanUnauthorized comprueba que todas las rutas exigen sesión,
// incluida la de cola.
func TestSinCookieDanUnauthorized(t *testing.T) {
	e := nuevoEntorno(t, nil, nil)
	rutas := []string{
		"/api/laudstats/resumen", "/api/laudstats/tops", "/api/laudstats/linea",
		"/api/laudstats/reloj", "/api/laudstats/calor", "/api/laudstats/dispositivos",
		"/api/laudstats/sesiones", "/api/laudstats/descubrimiento", "/api/laudstats/biblioteca",
		"/api/laudstats/inspiracion", "/api/laudstats/artista", "/api/laudstats/wrapped",
		"/api/laudstats/detalle", "/api/laudstats/escuchas", "/api/laudstats/estado",
		"/api/laudstats/inventada",
	}
	for _, ruta := range rutas {
		t.Run(ruta, func(t *testing.T) {
			resp, cuerpo := e.peticion(http.MethodGet, "", ruta, nil)
			if resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("estado = %d, se esperaba 401", resp.StatusCode)
			}
			var m map[string]any
			decodificar(t, cuerpo, &m)
			if m["error"] != "Sesión no iniciada" {
				t.Errorf("error = %v, se esperaba %q", m["error"], "Sesión no iniciada")
			}
			if ct := resp.Header.Get("Content-Type"); ct != "application/json; charset=utf-8" {
				t.Errorf("Content-Type = %q", ct)
			}
			if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
				t.Errorf("Cache-Control = %q", cc)
			}
		})
	}
	// El propio POST /sync sin cookie también exige sesión (antes de mirar X-GB).
	resp, _ := e.peticion(http.MethodPost, "", "/api/laudstats/sync", map[string]string{"X-GB": "1"})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("POST /sync sin cookie = %d, se esperaba 401", resp.StatusCode)
	}
}

// TestSesionAnonimaDaUnauthorized comprueba que una sesión sin cuenta
// verificada (sin User o con UUID vacío) no vale para laudstats.
func TestSesionAnonimaDaUnauthorized(t *testing.T) {
	e := nuevoEntorno(t, nil, nil)

	anonimas := []struct {
		nombre string
		user   *sesiones.Usuario
	}{
		{"sin usuario", nil},
		{"sin uuid", &sesiones.Usuario{Username: "u"}},
	}
	rutas := []struct {
		metodo    string
		ruta      string
		cabeceras map[string]string
	}{
		{http.MethodGet, "/api/laudstats/resumen", nil},
		{http.MethodGet, "/api/laudstats/escuchas", nil},
		{http.MethodPost, "/api/laudstats/sync", map[string]string{"X-GB": "1"}},
	}
	for _, anonima := range anonimas {
		id := e.sesion.Asegurar(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil)).ID
		if anonima.user != nil {
			e.sesion.Actualizar(id, func(x *sesiones.Sesion) { x.User = anonima.user })
		}
		for _, ruta := range rutas {
			t.Run(anonima.nombre+" "+ruta.metodo+" "+ruta.ruta, func(t *testing.T) {
				resp, cuerpo := e.peticion(ruta.metodo, id, ruta.ruta, ruta.cabeceras)
				if resp.StatusCode != http.StatusUnauthorized {
					t.Fatalf("estado = %d, cuerpo = %s; se esperaba 401", resp.StatusCode, cuerpo)
				}
				var m map[string]any
				decodificar(t, cuerpo, &m)
				if m["error"] != "Sesión no iniciada" {
					t.Errorf("error = %v, se esperaba %q", m["error"], "Sesión no iniciada")
				}
			})
		}
	}
}

// TestRecorridoCompleto comprueba que las rutas de lectura dan 200 sin clave
// "error" con una sesión válida.
func TestRecorridoCompleto(t *testing.T) {
	e := nuevoEntorno(t, nil, nil)
	id := e.idSesion()
	rutas := []string{
		"/api/laudstats/resumen", "/api/laudstats/tops?dim=artistas",
		"/api/laudstats/linea?gran=mes", "/api/laudstats/reloj", "/api/laudstats/calor",
		"/api/laudstats/dispositivos", "/api/laudstats/sesiones", "/api/laudstats/descubrimiento",
		"/api/laudstats/biblioteca", "/api/laudstats/inspiracion", "/api/laudstats/estado",
		"/api/laudstats/wrapped?anyo=2023",
	}
	for _, ruta := range rutas {
		t.Run(ruta, func(t *testing.T) {
			resp, cuerpo := e.peticion(http.MethodGet, id, ruta, nil)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("estado = %d, cuerpo = %s", resp.StatusCode, cuerpo)
			}
			var cualquiera any
			if err := json.Unmarshal(cuerpo, &cualquiera); err != nil {
				t.Fatalf("cuerpo no es JSON válido: %v", err)
			}
			// Las listas (reloj, calor...) no son objetos: solo miramos "error"
			// cuando la respuesta sí es un mapa.
			if m, esMapa := cualquiera.(map[string]any); esMapa {
				if _, hay := m["error"]; hay {
					t.Errorf("la respuesta trae error: %s", cuerpo)
				}
			}
		})
	}
}

// TestDimensionYGranularidadDesconocidas comprueba los 404 de tops, linea y la
// ruta de cola.
func TestDimensionYGranularidadDesconocidas(t *testing.T) {
	e := nuevoEntorno(t, nil, nil)
	id := e.idSesion()
	for _, ruta := range []string{
		"/api/laudstats/tops?dim=inventada",
		"/api/laudstats/linea?gran=inventada",
		"/api/laudstats/inventada",
	} {
		t.Run(ruta, func(t *testing.T) {
			resp, cuerpo := e.peticion(http.MethodGet, id, ruta, nil)
			if resp.StatusCode != http.StatusNotFound {
				t.Fatalf("estado = %d, se esperaba 404", resp.StatusCode)
			}
			var m map[string]any
			decodificar(t, cuerpo, &m)
			if m["error"] != "endpoint desconocido" {
				t.Errorf("error = %v", m["error"])
			}
		})
	}
}

// TestModoDesconocidoYTodosLosPeriodos comprueba detalle/escuchas con un modo
// que no existe y con los seis periodos válidos.
func TestModoDesconocidoYTodosLosPeriodos(t *testing.T) {
	e := nuevoEntorno(t, nil, nil)
	id := e.idSesion()

	for _, ruta := range []string{"/api/laudstats/detalle?modo=trimestre", "/api/laudstats/escuchas?modo=trimestre"} {
		t.Run(ruta, func(t *testing.T) {
			resp, cuerpo := e.peticion(http.MethodGet, id, ruta, nil)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("estado = %d, se esperaba 200", resp.StatusCode)
			}
			var m map[string]any
			decodificar(t, cuerpo, &m)
			if m["error"] != "periodo desconocido" {
				t.Errorf("error = %v", m["error"])
			}
		})
	}

	for _, modo := range periodos.Todos {
		t.Run(modo, func(t *testing.T) {
			resp, cuerpo := e.peticion(http.MethodGet, id, "/api/laudstats/detalle?modo="+modo, nil)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("estado = %d, cuerpo = %s", resp.StatusCode, cuerpo)
			}
			var m map[string]any
			decodificar(t, cuerpo, &m)
			if _, hay := m["etiqueta"]; !hay {
				t.Errorf("falta etiqueta: %s", cuerpo)
			}
			if _, hay := m["top_artistas"]; !hay {
				t.Errorf("falta top_artistas: %s", cuerpo)
			}
		})
	}
}

// TestEscuchasPaginaYRecorta comprueba el tope de filas y el recorte de n.
func TestEscuchasPaginaYRecorta(t *testing.T) {
	e := nuevoEntorno(t, nil, nil)
	id := e.idSesion()

	resp, cuerpo := e.peticion(http.MethodGet, id, "/api/laudstats/escuchas?modo=anyo_natural&n=2&off=0", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("estado = %d, cuerpo = %s", resp.StatusCode, cuerpo)
	}
	var esc detalle.Escuchas
	decodificar(t, cuerpo, &esc)
	if len(esc.Filas) > 2 {
		t.Errorf("filas = %d, se esperaban como mucho 2", len(esc.Filas))
	}

	_, cuerpo0 := e.peticion(http.MethodGet, id, "/api/laudstats/escuchas?modo=anyo_natural&n=0&off=0", nil)
	var esc0 detalle.Escuchas
	decodificar(t, cuerpo0, &esc0)
	if len(esc0.Filas) > 1 {
		t.Errorf("n=0 debería recortar a 1 fila como mucho, salieron %d", len(esc0.Filas))
	}

	// Con más de 1000 escuchas en el año en curso, n=99999 tiene que quedarse
	// exactamente en el tope de 1000: por debajo no probaría el recorte.
	muchas := *e.almacen.Datos()
	muchas.Escuchas = append([]almacen.Escucha{}, muchas.Escuchas...)
	ahora := time.Now().Unix()
	for i := 0; i < 1200; i++ {
		muchas.Escuchas = append(muchas.Escuchas, almacen.Escucha{
			Cuenta: 1, Seccion: 10, GUID: "relleno", Titulo: "R", Artista: "Radiohead",
			EscuchadoEn: ahora - int64(i),
		})
	}
	if err := e.almacen.Publicar(&muchas); err != nil {
		t.Fatalf("Publicar: %v", err)
	}

	_, cuerpoGrande := e.peticion(http.MethodGet, id, "/api/laudstats/escuchas?modo=anyo_natural&n=99999&off=0", nil)
	var escGrande detalle.Escuchas
	decodificar(t, cuerpoGrande, &escGrande)
	if len(escGrande.Filas) != 1000 {
		t.Errorf("n=99999 debería recortar exactamente a 1000, salieron %d", len(escGrande.Filas))
	}
}

// TestValoresPorDefecto comprueba que omitir dim, gran o modo da el mismo
// cuerpo que pasar su valor por defecto explícito, y que atras se recorta a
// 400 (server.py:86-134, contrato de rangos).
func TestValoresPorDefecto(t *testing.T) {
	e := nuevoEntorno(t, nil, nil)
	id := e.idSesion()

	casos := []struct {
		nombre       string
		sinParametro string
		conParametro string
	}{
		{"tops sin dim", "/api/laudstats/tops", "/api/laudstats/tops?dim=artistas"},
		{"linea sin gran", "/api/laudstats/linea", "/api/laudstats/linea?gran=mes"},
		{"detalle sin modo", "/api/laudstats/detalle", "/api/laudstats/detalle?modo=" + periodos.MesCurso},
		{"escuchas sin modo", "/api/laudstats/escuchas", "/api/laudstats/escuchas?modo=" + periodos.MesCurso},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			_, sinParam := e.peticion(http.MethodGet, id, c.sinParametro, nil)
			_, conParam := e.peticion(http.MethodGet, id, c.conParametro, nil)
			if !bytes.Equal(sinParam, conParam) {
				t.Errorf("sin parámetro = %s, con parámetro explícito = %s", sinParam, conParam)
			}
		})
	}

	// atras se recorta a 400: por encima del tope da el mismo rango.
	_, conTope := e.peticion(http.MethodGet, id, "/api/laudstats/detalle?modo="+periodos.MesCurso+"&atras=400", nil)
	_, porEncima := e.peticion(http.MethodGet, id, "/api/laudstats/detalle?modo="+periodos.MesCurso+"&atras=9999", nil)
	if !bytes.Equal(conTope, porEncima) {
		t.Errorf("atras=9999 debería recortar al mismo rango que atras=400:\n%s\n%s", conTope, porEncima)
	}
}

// TestArtistaSinDatos comprueba el 200 con error "sin datos".
func TestArtistaSinDatos(t *testing.T) {
	e := nuevoEntorno(t, nil, nil)
	id := e.idSesion()
	resp, cuerpo := e.peticion(http.MethodGet, id, "/api/laudstats/artista?nombre=Nadie", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("estado = %d, se esperaba 200", resp.StatusCode)
	}
	var m map[string]any
	decodificar(t, cuerpo, &m)
	if m["error"] != "sin datos" {
		t.Errorf("error = %v, se esperaba %q", m["error"], "sin datos")
	}
}

// TestFiltroPeriodoYCuentaSeccion comprueba que periodo, cuenta y sección
// llegan de verdad al Filtro.
func TestFiltroPeriodoYCuentaSeccion(t *testing.T) {
	e := nuevoEntorno(t, nil, nil)
	id := e.idSesion()

	_, cuerpoTodo := e.peticion(http.MethodGet, id, "/api/laudstats/resumen", nil)
	var todo metricas.Resumen
	decodificar(t, cuerpoTodo, &todo)
	if todo.Plays != 4 {
		t.Fatalf("plays sin filtro = %d, se esperaban 4", todo.Plays)
	}

	_, cuerpo30d := e.peticion(http.MethodGet, id, "/api/laudstats/resumen?periodo=30d", nil)
	var r30 metricas.Resumen
	decodificar(t, cuerpo30d, &r30)
	if r30.Plays != 3 {
		t.Errorf("plays con periodo=30d = %d, se esperaban 3 (fuera la escucha de hace 40 días)", r30.Plays)
	}

	_, cuerpoCuenta := e.peticion(http.MethodGet, id, "/api/laudstats/resumen?cuenta=7&seccion=18", nil)
	var rCuenta metricas.Resumen
	decodificar(t, cuerpoCuenta, &rCuenta)
	if rCuenta.Plays != 1 {
		t.Errorf("plays con cuenta=7&seccion=18 = %d, se esperaba 1", rCuenta.Plays)
	}
}

// TestEstado comprueba filas, cuentas ordenadas, uptime y que la fuente de
// sincronización se fija una sola vez.
func TestEstado(t *testing.T) {
	cliente := &plex.Cliente{}
	e := nuevoEntorno(t, nil, cliente)

	// La sesión lleva un servidor Plex configurado para que Sesiones.Servidor
	// tenga éxito y se intente fijar la fuente.
	rr := httptest.NewRecorder()
	s := e.sesion.Asegurar(rr, httptest.NewRequest(http.MethodGet, "/", nil))
	e.sesion.Actualizar(s.ID, func(x *sesiones.Sesion) {
		x.User = &sesiones.Usuario{Username: "prueba", UUID: "uuid-prueba"}
		x.Server = &plex.Servidor{BaseURI: "http://127.0.0.1:1", Token: "t", Nombre: "n", MachineID: "m"}
	})

	llamadas := 0
	original := fijarFuenteAPI
	fijarFuenteAPI = func(sc *sincro.Sincronizador, f sincro.FuenteAPI) {
		llamadas++
		original(sc, f)
	}
	t.Cleanup(func() { fijarFuenteAPI = original })

	resp, cuerpo := e.peticion(http.MethodGet, s.ID, "/api/laudstats/estado", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("estado = %d, cuerpo = %s", resp.StatusCode, cuerpo)
	}
	var est respuestaEstado
	decodificar(t, cuerpo, &est)
	if est.Filas["escuchas"] != 4 {
		t.Errorf("filas[escuchas] = %d, se esperaban 4", est.Filas["escuchas"])
	}
	if len(est.Cuentas) != 2 {
		t.Fatalf("cuentas = %+v, se esperaban 2 (id 1 y 7)", est.Cuentas)
	}
	if est.Cuentas[0].ID != 1 || est.Cuentas[0].Plays != 3 || est.Cuentas[1].ID != 7 || est.Cuentas[1].Plays != 1 {
		t.Errorf("cuentas = %+v, se esperaba [{1 dueño 3} {7 invitado 1}]", est.Cuentas)
	}
	if est.UptimeS < 0 {
		t.Errorf("uptime_s = %d, se esperaba >= 0", est.UptimeS)
	}

	// Segunda petición con sesión válida: no debe repetir el intento.
	e.peticion(http.MethodGet, s.ID, "/api/laudstats/reloj", nil)
	if llamadas != 1 {
		t.Errorf("FijarFuenteAPI se llamó %d veces, se esperaba 1", llamadas)
	}
}

// TestEstadoConBasePlexSinCache comprueba que /estado enseña base_plex y que
// no pasa por la caché: dos peticiones seguidas ven estados distintos.
func TestEstadoConBasePlexSinCache(t *testing.T) {
	e := nuevoEntorno(t, nil, nil)
	id := e.idSesion()
	pausado := true
	e.rutas.d.EstadoBasePlex = func() plexdb.Estado {
		if pausado {
			return plexdb.Estado{Pausa: true, Motivo: plexdb.MotivoPlexParado, Detalle: "falta -wal"}
		}
		return plexdb.Estado{}
	}

	_, cuerpo := e.peticion(http.MethodGet, id, "/api/laudstats/estado", nil)
	var primera respuestaEstado
	decodificar(t, cuerpo, &primera)
	if primera.BasePlex == nil {
		t.Fatal("base_plex no aparece en el estado")
	}
	if !primera.BasePlex.Pausa || primera.BasePlex.Motivo != plexdb.MotivoPlexParado {
		t.Errorf("base_plex = %+v; se esperaba en pausa por Plex parado", primera.BasePlex)
	}

	pausado = false
	_, cuerpo = e.peticion(http.MethodGet, id, "/api/laudstats/estado", nil)
	var segunda respuestaEstado
	decodificar(t, cuerpo, &segunda)
	if segunda.BasePlex == nil {
		t.Fatal("base_plex no aparece en el segundo estado")
	}
	if segunda.BasePlex.Pausa {
		t.Errorf("base_plex = %+v; se esperaba reanudado (la caché sirvió el estado viejo)", segunda.BasePlex)
	}
}

// TestSyncSinCabecera comprueba el 403 del enrutador y el flujo normal del
// sync: cabecera exigida, resumen devuelto y caché vaciada.
func TestSyncSinCabecera(t *testing.T) {
	api := &apiFalsa{cuentas: []almacen.Cuenta{{ID: 1, Nombre: "dueño"}}}
	e := nuevoEntorno(t, api, nil)
	id := e.idSesion()

	resp, _ := e.peticion(http.MethodPost, id, "/api/laudstats/sync", nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("sin X-GB = %d, se esperaba 403", resp.StatusCode)
	}

	// Primera lectura: se cachea el resumen con las 4 escuchas sintéticas.
	_, cuerpoAntes := e.peticion(http.MethodGet, id, "/api/laudstats/resumen", nil)
	var antes metricas.Resumen
	decodificar(t, cuerpoAntes, &antes)
	if antes.Plays != 4 {
		t.Fatalf("plays antes de sync = %d, se esperaban 4", antes.Plays)
	}

	resp, cuerpoSync := e.peticion(http.MethodPost, id, "/api/laudstats/sync", map[string]string{"X-GB": "1"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("sync = %d, cuerpo = %s", resp.StatusCode, cuerpoSync)
	}
	var resumenSync sincro.Resumen
	decodificar(t, cuerpoSync, &resumenSync)

	// Cambiamos los datos publicados a mano para comprobar que la caché de
	// /resumen quedó vacía: la misma GET tiene que ver lo nuevo.
	nuevo := *e.almacen.Datos()
	nuevo.Escuchas = append(append([]almacen.Escucha{}, nuevo.Escuchas...), almacen.Escucha{
		Cuenta: 1, Seccion: 10, GUID: "g5", Titulo: "T5", Artista: "Radiohead",
		EscuchadoEn: time.Now().Unix(),
	})
	if err := e.almacen.Publicar(&nuevo); err != nil {
		t.Fatalf("Publicar: %v", err)
	}

	_, cuerpoDespues := e.peticion(http.MethodGet, id, "/api/laudstats/resumen", nil)
	var despues metricas.Resumen
	decodificar(t, cuerpoDespues, &despues)
	if despues.Plays != 5 {
		t.Errorf("plays tras sync + republicar = %d, se esperaban 5 (la caché no se vació)", despues.Plays)
	}
}

// TestSyncSinSecciones y TestSyncErrorGenerico cubren los otros dos cuerpos de
// error de /sync.
func TestSyncSinSecciones(t *testing.T) {
	loc := madrid(t)
	alm, err := almacen.Cargar(t.TempDir() + "/laudstats.json.gz")
	if err != nil {
		t.Fatalf("Cargar: %v", err)
	}
	if err := alm.Publicar(datosSinteticos()); err != nil {
		t.Fatalf("Publicar: %v", err)
	}
	sinc := sincro.Nuevo(alm, bdSinSeccionesReal{})
	sesion := sesiones.Cargar(t.TempDir() + "/sessions.json")
	m := metricas.Nueva(loc)
	rt := Nuevo(Dependencias{
		Almacen: alm, Metricas: m, Detalle: detalle.Nueva(m, loc),
		Inspiracion: inspiracion.Nueva(loc), Periodos: periodos.Nueva(loc),
		Sincro: sinc, Sesiones: sesion, Loc: loc, Arranque: time.Now(),
	})
	e := web.NuevoEnrutador()
	rt.Registrar(e)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !e.Atender(w, r) {
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	id := sesion.Asegurar(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil)).ID
	sesion.Actualizar(id, func(x *sesiones.Sesion) {
		x.User = &sesiones.Usuario{Username: "prueba", UUID: "uuid-prueba"}
	})

	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/laudstats/sync", nil)
	req.AddCookie(&http.Cookie{Name: sesiones.NombreCookie, Value: id})
	req.Header.Set("X-GB", "1")
	c := &http.Client{}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatalf("POST /sync: %v", err)
	}
	defer resp.Body.Close()
	var buf bytes.Buffer
	buf.ReadFrom(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("estado = %d, cuerpo = %s", resp.StatusCode, buf.Bytes())
	}
	var m2 map[string]any
	decodificar(t, buf.Bytes(), &m2)
	if m2["error"] != "sin secciones musicales" {
		t.Errorf("error = %v, se esperaba %q", m2["error"], "sin secciones musicales")
	}
}

// bdSinSeccionesReal implementa sincro.FuenteBD devolviendo cero secciones.
type bdSinSeccionesReal struct{}

func (bdSinSeccionesReal) Secciones(context.Context) ([]almacen.Seccion, error) {
	return []almacen.Seccion{}, nil
}
func (bdSinSeccionesReal) Cuentas(context.Context) ([]almacen.Cuenta, error) { return nil, nil }
func (bdSinSeccionesReal) Dispositivos(context.Context) ([]almacen.Dispositivo, error) {
	return nil, nil
}
func (bdSinSeccionesReal) Catalogo(context.Context, []int64) (plexsql.Catalogo, error) {
	return plexsql.Catalogo{}, nil
}
func (bdSinSeccionesReal) Vistas(context.Context, []int64, int64) ([]almacen.Escucha, error) {
	return nil, nil
}
func (bdSinSeccionesReal) Estadisticas(context.Context) ([]almacen.Stat, error) { return nil, nil }
func (bdSinSeccionesReal) Etiquetas(context.Context, []int64) ([]almacen.Etiqueta, error) {
	return nil, nil
}
func (bdSinSeccionesReal) Similares(context.Context, []int64) ([]almacen.Similar, error) {
	return nil, nil
}
func (bdSinSeccionesReal) Ajustes(context.Context, []int64) ([]almacen.Ajuste, error) {
	return nil, nil
}

// TestSyncErrorGenerico comprueba el 500 con el mensaje del error.
func TestSyncErrorGenerico(t *testing.T) {
	e := nuevoEntorno(t, nil, nil) // sin base ni fuente API: "Plex no responde"
	id := e.idSesion()
	resp, cuerpo := e.peticion(http.MethodPost, id, "/api/laudstats/sync", map[string]string{"X-GB": "1"})
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("estado = %d, cuerpo = %s", resp.StatusCode, cuerpo)
	}
	var m map[string]any
	decodificar(t, cuerpo, &m)
	if m["error"] == nil || m["error"] == "" {
		t.Errorf("error vacío: %s", cuerpo)
	}
}

// TestCacheRepiteRespuesta comprueba que la segunda petición no recalcula:
// entre medias cambian los datos publicados y, si la caché sirviera, el
// segundo cuerpo seguiría siendo el viejo.
func TestCacheRepiteRespuesta(t *testing.T) {
	e := nuevoEntorno(t, nil, nil)
	id := e.idSesion()
	_, c1 := e.peticion(http.MethodGet, id, "/api/laudstats/resumen", nil)
	var antes metricas.Resumen
	decodificar(t, c1, &antes)
	if antes.Plays != 4 {
		t.Fatalf("plays antes = %d, se esperaban 4", antes.Plays)
	}

	nuevo := *e.almacen.Datos()
	nuevo.Escuchas = append(append([]almacen.Escucha{}, nuevo.Escuchas...), almacen.Escucha{
		Cuenta: 1, Seccion: 10, GUID: "g-cache", Titulo: "TC", Artista: "Radiohead",
		EscuchadoEn: time.Now().Unix(),
	})
	if err := e.almacen.Publicar(&nuevo); err != nil {
		t.Fatalf("Publicar: %v", err)
	}

	_, c2 := e.peticion(http.MethodGet, id, "/api/laudstats/resumen", nil)
	if !bytes.Equal(c1, c2) {
		t.Errorf("la caché no repitió el cuerpo tras cambiar los datos:\nantes: %s\nahora: %s", c1, c2)
	}
}
