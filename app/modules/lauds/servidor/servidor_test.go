package servidor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/biblioteca"
	"lauds/modules/lauds/servidor/indice"
	"lauds/modules/lauds/servidor/laudstats/almacen"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/sesiones"
	"lauds/modules/lauds/servidor/version"
	"lauds/modules/lauds/servidor/web"
)

// peticion hace una petición HTTP y devuelve estado y cuerpo.
func peticion(t *testing.T, metodo, url string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(metodo, url, nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", metodo, url, err)
	}
	defer resp.Body.Close()
	cuerpo, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("leyendo la respuesta: %v", err)
	}
	return resp.StatusCode, string(cuerpo)
}

// leerClientId lee el clientId de config.json dentro de la carpeta de datos.
func leerClientId(t *testing.T, carpetaDatos string) string {
	t.Helper()
	texto, err := os.ReadFile(filepath.Join(carpetaDatos, "config.json"))
	if err != nil {
		t.Fatalf("leyendo config.json: %v", err)
	}
	var config map[string]any
	if err := json.Unmarshal(texto, &config); err != nil {
		t.Fatalf("config.json no es JSON: %v", err)
	}
	id, _ := config["clientId"].(string)
	return id
}

// TestMontarCreaLaCarpeta comprueba el criterio 13.
func TestMontarCreaLaCarpeta(t *testing.T) {
	datos := filepath.Join(t.TempDir(), "a", "b")
	publica := t.TempDir()
	app, err := Montar(Configuracion{CarpetaDatos: datos, CarpetaPublica: publica})
	if err != nil {
		t.Fatalf("Montar: %v", err)
	}
	if app.Manejador == nil || app.Sesiones == nil {
		t.Fatalf("aplicación incompleta: %+v", app)
	}
	info, err := os.Stat(datos)
	if err != nil || !info.IsDir() {
		t.Fatalf("no se creó la carpeta de datos con sus padres: %v", err)
	}
	id := leerClientId(t, datos)
	// El identificador es «lauds-» más los 24 hexadecimales de 12 bytes: 30
	// caracteres en total (el contrato decía 39 por error).
	if !strings.HasPrefix(id, "lauds-") || len(id) != 30 {
		t.Fatalf("clientId %q no empieza por lauds- o no mide 30", id)
	}
	for _, nombre := range []string{"ajustes.json", "sessions.json"} {
		if _, err := os.Stat(filepath.Join(datos, nombre)); !os.IsNotExist(err) {
			t.Errorf("%s existe y no debería: %v", nombre, err)
		}
	}
}

// TestMontarReutilizaIDCliente comprueba el criterio 14.
func TestMontarReutilizaIDCliente(t *testing.T) {
	datos := t.TempDir()
	publica := t.TempDir()
	app1, err := Montar(Configuracion{CarpetaDatos: datos, CarpetaPublica: publica})
	if err != nil {
		t.Fatalf("Montar 1: %v", err)
	}
	id1 := leerClientId(t, datos)
	app2, err := Montar(Configuracion{CarpetaDatos: datos, CarpetaPublica: publica})
	if err != nil {
		t.Fatalf("Montar 2: %v", err)
	}
	id2 := leerClientId(t, datos)
	if id1 != id2 {
		t.Fatalf("el clientId cambió: %q → %q", id1, id2)
	}
	if app1.Sesiones == app2.Sesiones {
		t.Fatal("los dos almacenes de sesiones son el mismo")
	}
}

// TestMontarCarpetaImposible comprueba el criterio 15.
func TestMontarCarpetaImposible(t *testing.T) {
	dir := t.TempDir()
	fichero := filepath.Join(dir, "fichero")
	if err := os.WriteFile(fichero, []byte("x"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	app, err := Montar(Configuracion{CarpetaDatos: filepath.Join(fichero, "datos"), CarpetaPublica: dir})
	if err == nil {
		t.Fatal("Montar con carpeta imposible no falló")
	}
	if !strings.HasPrefix(err.Error(), "no se pudo crear la carpeta de datos ") {
		t.Fatalf("mensaje inesperado: %q", err.Error())
	}
	if app != (Aplicacion{}) {
		t.Fatalf("la aplicación no es la cero: %+v", app)
	}
}

// TestMontarConPropietarioRoto comprueba que un propietario.json ilegible es un
// error de arranque y el fichero no se toca.
func TestMontarConPropietarioRoto(t *testing.T) {
	datos := t.TempDir()
	ruta := filepath.Join(datos, "propietario.json")
	const roto = `{"uuid":"uuid-1"`
	if err := os.WriteFile(ruta, []byte(roto), 0o600); err != nil {
		t.Fatalf("no se pudo preparar propietario.json: %v", err)
	}

	app, err := Montar(Configuracion{CarpetaDatos: datos, CarpetaPublica: t.TempDir()})
	if err == nil {
		t.Fatal("Montar con propietario.json roto no falló")
	}
	if !strings.HasPrefix(err.Error(), "no se pudo leer "+ruta) {
		t.Fatalf("mensaje inesperado: %q", err.Error())
	}
	if app != (Aplicacion{}) {
		t.Fatalf("la aplicación no es la cero: %+v", app)
	}
	guardado, err := os.ReadFile(ruta)
	if err != nil {
		t.Fatalf("no se pudo releer propietario.json: %v", err)
	}
	if string(guardado) != roto {
		t.Errorf("el fichero cambió: %q", guardado)
	}
}

// TestMontarDescartaSesionesSinCuenta comprueba que al arrancar se van las
// sesiones sin cuenta verificada y las de cuentas distintas del dueño.
func TestMontarDescartaSesionesSinCuenta(t *testing.T) {
	datos := t.TempDir()
	if err := os.WriteFile(filepath.Join(datos, "propietario.json"),
		[]byte(`{"uuid":"uuid-dueno","nombre":"ana","fijadoEn":1}`), 0o600); err != nil {
		t.Fatalf("no se pudo preparar propietario.json: %v", err)
	}
	ahora := strconv.FormatInt(time.Now().UnixMilli(), 10)
	sessions := `{` +
		`"dueno":{"id":"dueno","createdAt":1,"touchedAt":` + ahora + `,"user":{"username":"ana","uuid":"uuid-dueno"}},` +
		`"ajena":{"id":"ajena","createdAt":1,"touchedAt":` + ahora + `,"user":{"username":"bea","uuid":"uuid-otra"}},` +
		`"anonima":{"id":"anonima","createdAt":1,"touchedAt":` + ahora + `},` +
		`"sin-uuid":{"id":"sin-uuid","createdAt":1,"touchedAt":` + ahora + `,"user":{"username":"ce"}}` +
		`}`
	if err := os.WriteFile(filepath.Join(datos, "sessions.json"), []byte(sessions), 0o600); err != nil {
		t.Fatalf("no se pudo preparar sessions.json: %v", err)
	}

	app, err := Montar(Configuracion{CarpetaDatos: datos, CarpetaPublica: t.TempDir()})
	if err != nil {
		t.Fatalf("Montar: %v", err)
	}
	if err := app.Sesiones.Guardar(); err != nil {
		t.Fatalf("Guardar: %v", err)
	}
	guardadas, err := os.ReadFile(filepath.Join(datos, "sessions.json"))
	if err != nil {
		t.Fatalf("no se pudo leer sessions.json: %v", err)
	}
	var sesiones map[string]sesiones.Sesion
	if err := json.Unmarshal(guardadas, &sesiones); err != nil {
		t.Fatalf("sessions.json no es JSON: %v", err)
	}
	if len(sesiones) != 1 {
		t.Fatalf("quedaron %d sesiones, se esperaba solo la del dueño: %s", len(sesiones), guardadas)
	}
	if _, ok := sesiones["dueno"]; !ok {
		t.Errorf("no quedó la sesión del dueño: %s", guardadas)
	}
}

// TestManejadorMontado comprueba el criterio 16: el manejador que sale de
// Montar está bien cableado.
func TestManejadorMontado(t *testing.T) {
	datos := t.TempDir()
	publica := t.TempDir()
	if err := os.WriteFile(filepath.Join(publica, "index.html"), []byte("hola"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	app, err := Montar(Configuracion{CarpetaDatos: datos, CarpetaPublica: publica})
	if err != nil {
		t.Fatalf("Montar: %v", err)
	}
	srv := httptest.NewServer(app.Manejador)
	defer srv.Close()

	casos := []struct {
		metodo string
		ruta   string
		estado int
		cuerpo string
	}{
		{"GET", "/", 200, "hola"},
		{"GET", "/no-existe.txt", 404, "No existe"},
		{"GET", "/api/no-existe", 404, `{"error":"Ruta no encontrada"}`},
		{"GET", "/api/ajustes", 401, `{"error":"Sesión sin servidor Plex configurado"}`},
		{"GET", "/api/collections", 401, `{"error":"Sesión sin servidor Plex configurado"}`},
		{"GET", "/api/playlists", 401, `{"error":"Sesión sin servidor Plex configurado"}`},
		{"GET", "/api/library/status", 401, `{"error":"Sesión sin servidor Plex configurado"}`},
		{"GET", "/api/library/version", 401, `{"error":"Sesión sin servidor Plex configurado"}`},
		{"GET", "/api/lyrics/1", 401, `{"error":"Sesión sin servidor Plex configurado"}`},
		{"GET", "/api/track/1", 401, `{"error":"Sesión sin servidor Plex configurado"}`},
		{"PUT", "/api/ajustes", 403, `{"error":"Falta cabecera X-GB"}`},
		{"POST", "/", 405, "Método no permitido"},
	}
	for _, caso := range casos {
		estado, cuerpo := peticion(t, caso.metodo, srv.URL+caso.ruta)
		if estado != caso.estado || cuerpo != caso.cuerpo {
			t.Errorf("%s %s: %d %q, quería %d %q", caso.metodo, caso.ruta, estado, cuerpo, caso.estado, caso.cuerpo)
		}
	}
}

// peticionCon hace una petición con cabeceras y cuerpo y devuelve estado y
// cuerpo de la respuesta.
func peticionCon(t *testing.T, metodo, url, cuerpo string, cabeceras map[string]string) (int, string) {
	t.Helper()
	var lector io.Reader
	if cuerpo != "" {
		lector = strings.NewReader(cuerpo)
	}
	req, err := http.NewRequest(metodo, url, lector)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	for k, v := range cabeceras {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", metodo, url, err)
	}
	defer resp.Body.Close()
	respondido, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("leyendo la respuesta: %v", err)
	}
	return resp.StatusCode, string(respondido)
}

// peticionXGB es peticion con la cabecera X-GB que el enrutador exige en las
// mutaciones, para que un 403 no tape lo que se quiere mirar.
func peticionXGB(t *testing.T, metodo, url string) (int, string) {
	t.Helper()
	return peticionCon(t, metodo, url, "", map[string]string{"X-GB": "1"})
}

// montarYServir monta la aplicación y la sirve en un httptest.Server que se
// cierra al acabar la prueba. Las carpetas que falten son temporales.
func montarYServir(t *testing.T, c Configuracion) (Aplicacion, string) {
	t.Helper()
	if c.CarpetaDatos == "" {
		c.CarpetaDatos = t.TempDir()
	}
	if c.CarpetaPublica == "" {
		c.CarpetaPublica = t.TempDir()
	}
	app, err := Montar(c)
	if err != nil {
		t.Fatalf("Montar: %v", err)
	}
	srv := httptest.NewServer(app.Manejador)
	t.Cleanup(srv.Close)
	return app, srv.URL
}

// TestMontarRegistraLaudstats comprueba la costura de laudstats: sus rutas
// están en el enrutador que monta Montar. Sin sesión responden 401 «Sesión no
// iniciada», que es de las rutas; el 404 «Ruta no encontrada» del manejador
// significaría que nadie las registró.
func TestMontarRegistraLaudstats(t *testing.T) {
	app, base := montarYServir(t, Configuracion{})
	if app.Laudstats == nil {
		t.Fatal("Montar no devolvió el sincronizador de laudstats")
	}
	for _, ruta := range []string{
		"/api/laudstats/resumen",
		"/api/laudstats/tops?dim=artistas",
		"/api/laudstats/estado",
		"/api/laudstats/loquesea",
	} {
		estado, cuerpo := peticion(t, "GET", base+ruta)
		if estado != 401 || cuerpo != `{"error":"Sesión no iniciada"}` {
			t.Errorf("GET %s: %d %q, quería 401 sin sesión (¿falta registrarla en Montar?)", ruta, estado, cuerpo)
		}
	}
	estado, cuerpo := peticionXGB(t, "POST", base+"/api/laudstats/sync")
	if estado != 401 || cuerpo != `{"error":"Sesión no iniciada"}` {
		t.Errorf("POST /api/laudstats/sync: %d %q, quería 401 sin sesión", estado, cuerpo)
	}
}

// TestMontarRegistraEdicion comprueba la costura de edición y de MusicBrainz:
// sus rutas están en el enrutador que monta Montar (401 sin sesión, no 404) y
// la aplicación devuelve el cliente de MusicBrainz compartido.
func TestMontarRegistraEdicion(t *testing.T) {
	app, base := montarYServir(t, Configuracion{})
	if app.MusicBrainz == nil {
		t.Fatal("Montar no devolvió el cliente de MusicBrainz")
	}
	for _, ruta := range []string{"/api/edicion/carpetas", "/api/musicbrainz/artistas"} {
		estado, cuerpo := peticion(t, "GET", base+ruta)
		if estado != 401 {
			t.Errorf("GET %s: %d %q, quería 401 sin sesión (¿falta registrarla en Montar?)", ruta, estado, cuerpo)
		}
	}
}

// TestMontarRegistraSoulseek comprueba la costura de Soulseek: la aplicación
// devuelve sus rutas y, con el módulo apagado, /api/soulseek/estado responde
// con la sesión y el resto de rutas exigen sesión.
func TestMontarRegistraSoulseek(t *testing.T) {
	app, base := montarYServir(t, Configuracion{})
	if app.Soulseek == nil {
		t.Fatal("Montar no devolvió las rutas de Soulseek")
	}
	estado, cuerpo := peticion(t, "GET", base+"/api/soulseek/estado")
	if estado != 401 {
		t.Errorf("GET /api/soulseek/estado sin sesión: %d %q, quería 401 (¿falta registrarla en Montar?)", estado, cuerpo)
	}
	plexURL, _ := plexDePrueba(t)
	cabeceras := sesionCon(t, app, plexURL)
	estado, cuerpo = peticionCon(t, "GET", base+"/api/soulseek/estado", "", cabeceras)
	if estado != 200 || !strings.Contains(cuerpo, `"activo":false`) || !strings.Contains(cuerpo, `"conexion":"apagado"`) {
		t.Errorf("GET /api/soulseek/estado con sesión: %d %q, quería 200 apagado", estado, cuerpo)
	}
}

// TestMontarRegistraPodcasts comprueba la costura de podcasts: la aplicación
// devuelve sus rutas, con el módulo apagado (por defecto) las que dependen de él
// responden 404 y GET /api/podcasts/tiempo sigue respondiendo con la sesión.
func TestMontarRegistraPodcasts(t *testing.T) {
	app, base := montarYServir(t, Configuracion{})
	if app.Podcasts == nil {
		t.Fatal("Montar no devolvió las rutas de podcasts")
	}
	estado, cuerpo := peticion(t, "GET", base+"/api/podcasts/tiempo")
	if estado != 401 {
		t.Errorf("GET /api/podcasts/tiempo sin sesión: %d %q, quería 401 (¿falta registrarla en Montar?)", estado, cuerpo)
	}
	plexURL, _ := plexDePrueba(t)
	cabeceras := sesionCon(t, app, plexURL)
	estado, cuerpo = peticionCon(t, "GET", base+"/api/podcasts/tiempo", "", cabeceras)
	if estado != 200 || cuerpo != "[]" {
		t.Errorf("GET /api/podcasts/tiempo con sesión: %d %q, quería 200 []", estado, cuerpo)
	}
	estado, cuerpo = peticionCon(t, "GET", base+"/api/podcasts", "", cabeceras)
	if estado != 404 {
		t.Errorf("GET /api/podcasts con el módulo apagado: %d %q, quería 404", estado, cuerpo)
	}
}

// TestMontarRegistraApuntes comprueba la costura de apuntes: PUT
// /api/apuntes/:key está registrada (sin X-GB da el 403 del enrutador, que ya
// exige que la ruta case) y sin sesión llega al 401 de la ruta.
func TestMontarRegistraApuntes(t *testing.T) {
	_, base := montarYServir(t, Configuracion{})
	estado, cuerpo := peticion(t, "PUT", base+"/api/apuntes/123")
	if estado != 403 || cuerpo != `{"error":"Falta cabecera X-GB"}` {
		t.Errorf("PUT /api/apuntes/123 sin X-GB: %d %q, quería 403 (¿falta registrarla en Montar?)", estado, cuerpo)
	}
	estado, cuerpo = peticionXGB(t, "PUT", base+"/api/apuntes/123")
	if estado != 401 || cuerpo != `{"error":"Sesión sin servidor Plex configurado"}` {
		t.Errorf("PUT /api/apuntes/123 con X-GB: %d %q, quería 401 sin sesión", estado, cuerpo)
	}
}

// plexDePrueba levanta un Plex falso que apunta lo que recibe y responde lo
// justo: los metadatos de un álbum para apuntes y contenedores vacíos para el
// historial que lee la sincronización de laudstats.
func plexDePrueba(t *testing.T) (string, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var recibidas []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		recibidas = append(recibidas, r.Method+" "+r.URL.RequestURI())
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/library/metadata/") {
			io.WriteString(w, `{"MediaContainer":{"Metadata":[{"type":"album","summary":"reseña de Plex"}]}}`)
			return
		}
		io.WriteString(w, `{"MediaContainer":{}}`)
	}))
	t.Cleanup(srv.Close)
	return srv.URL, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), recibidas...)
	}
}

// sesionCon deja en el almacén de la aplicación una sesión con servidor Plex y
// devuelve las cabeceras que la identifican, con la X-GB de las mutaciones.
func sesionCon(t *testing.T, app Aplicacion, baseURI string) map[string]string {
	t.Helper()
	s := app.Sesiones.Asegurar(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	app.Sesiones.Actualizar(s.ID, func(x *sesiones.Sesion) {
		x.User = &sesiones.Usuario{Username: "prueba", UUID: "uuid-prueba"}
		x.Server = &plex.Servidor{BaseURI: baseURI, Token: "TOKEN", Nombre: "casa", MachineID: "maquina-1"}
	})
	return map[string]string{"Cookie": "gbsid=" + s.ID, "X-GB": "1"}
}

// zonaPrueba es la zona con la que se monta laudstats en las pruebas de
// cableado: fija y distinta de UTC, para que una zona equivocada se vea.
const zonaPrueba = "Europe/Madrid"

// almacenConEscuchas deja en la carpeta de datos un laudstats.json.gz con tres
// escuchas de 2024, para que las métricas tengan algo que calcular: con el
// almacén vacío ninguna recorre nada y una calculadora a nil pasaría
// inadvertida. La tercera es de madrugada del 1 de enero en Madrid, que en UTC
// cae el 31 de diciembre del año anterior: así el día que devuelve la línea y
// el filtro por año delatan una zona horaria mal cableada.
func almacenConEscuchas(t *testing.T, carpetaDatos string) {
	t.Helper()
	a, err := almacen.Cargar(filepath.Join(carpetaDatos, "laudstats.json.gz"))
	if err != nil {
		t.Fatalf("almacen.Cargar: %v", err)
	}
	madrid, err := time.LoadLocation(zonaPrueba)
	if err != nil {
		t.Fatalf("LoadLocation: %v", err)
	}
	en := time.Date(2024, time.June, 15, 12, 0, 0, 0, madrid).Unix()
	madrugada := time.Date(2024, time.January, 1, 0, 30, 0, 0, madrid).Unix()
	d := almacen.DatosVacios()
	d.Cuentas = []almacen.Cuenta{{ID: 1, Nombre: "ana"}}
	d.Escuchas = []almacen.Escucha{
		{Cuenta: 1, Seccion: 18, GUID: "g1", Titulo: "Tema", Album: "Disco", Artista: "Grupo", EscuchadoEn: en},
		{Cuenta: 1, Seccion: 18, GUID: "g2", Titulo: "Otro", Album: "Disco", Artista: "Grupo", EscuchadoEn: en + 3600},
		{Cuenta: 1, Seccion: 18, GUID: "g3", Titulo: "Uvas", Album: "Disco", Artista: "Grupo", EscuchadoEn: madrugada},
	}
	if err := a.Publicar(d); err != nil {
		t.Fatalf("Publicar: %v", err)
	}
}

// TestMontarLaudstatsResponde comprueba que las diez dependencias de laudstats
// están cableadas, no solo la ruta registrada: con sesión válida cada familia
// de rutas devuelve su cuerpo. Cualquiera de las diez a nil o al valor cero
// deja de responder 200 con lo que se espera.
func TestMontarLaudstatsResponde(t *testing.T) {
	urlPlex, _ := plexDePrueba(t)
	datos := t.TempDir()
	almacenConEscuchas(t, datos)
	app, base := montarYServir(t, Configuracion{CarpetaDatos: datos, LaudstatsZona: zonaPrueba})
	sesion := sesionCon(t, app, urlPlex)

	estado, cuerpo := peticionCon(t, "GET", base+"/api/laudstats/estado", "", sesion)
	if estado != 200 {
		t.Fatalf("GET /api/laudstats/estado: %d %q", estado, cuerpo)
	}
	var resp struct {
		Filas     map[string]int `json:"filas"`
		UptimeS   int64          `json:"uptime_s"`
		Secciones []any          `json:"secciones"`
		Cuentas   []any          `json:"cuentas"`
	}
	if err := json.Unmarshal([]byte(cuerpo), &resp); err != nil {
		t.Fatalf("estado no trae el JSON de laudstats: %v (%q)", err, cuerpo)
	}
	if len(resp.Filas) != 8 {
		t.Errorf("filas = %v, quería las ocho del almacén", resp.Filas)
	}
	if _, hay := resp.Filas["escuchas"]; !hay {
		t.Errorf("filas sin «escuchas»: %v", resp.Filas)
	}
	if resp.UptimeS < 0 || resp.UptimeS > 3600 {
		t.Errorf("uptime_s = %d: Arranque no es el de este arranque", resp.UptimeS)
	}

	// Cada caso obliga a una dependencia distinta: sin ella la ruta no puede
	// devolver este cuerpo.
	casos := []struct {
		ruta   string
		dentro string
		quien  string
	}{
		{"/api/laudstats/resumen", `"plays":3`, "Metricas"},
		// La de madrugada solo entra en 2024 si el filtro parte el año en
		// Madrid; en UTC se queda fuera y salen dos.
		{"/api/laudstats/resumen?periodo=2024", `"plays":3`, "Loc"},
		// Y solo cae el día 1 si la calculadora agrupa en Madrid; en UTC
		// sería 2023-12-31.
		{"/api/laudstats/linea?gran=dia", `"periodo":"2024-01-01"`, "Metricas con su zona"},
		{"/api/laudstats/wrapped?anyo=2024", `"anyo":2024`, "Detalle"},
		{"/api/laudstats/inspiracion", `[`, "Inspiracion"},
		{"/api/laudstats/detalle?modo=mes_curso", `"etiqueta":`, "Periodos"},
	}
	for _, caso := range casos {
		estado, cuerpo := peticionCon(t, "GET", base+caso.ruta, "", sesion)
		if estado != 200 || !strings.Contains(cuerpo, caso.dentro) {
			t.Errorf("GET %s: %d %q, quería 200 con %s (¿%s sin cablear?)", caso.ruta, estado, cuerpo, caso.dentro, caso.quien)
		}
	}

	// sync obliga al sincronizador y al cliente de Plex: sin cliente no hay
	// fuente que fijar y la pasada muere con «ni base ni historial».
	estado, cuerpo = peticionCon(t, "POST", base+"/api/laudstats/sync", "", sesion)
	if estado != 200 || !strings.Contains(cuerpo, `"fuente":"historial"`) {
		t.Fatalf("POST /api/laudstats/sync: %d %q, quería 200 con fuente historial (¿Sincro o Cliente sin cablear?)", estado, cuerpo)
	}
}

// TestMontarApuntesEscribeEnPlex comprueba la costura de apuntes de punta a
// punta: la sesión y el cliente de Plex que le pasa Montar son los buenos.
func TestMontarApuntesEscribeEnPlex(t *testing.T) {
	urlPlex, vistas := plexDePrueba(t)
	app, base := montarYServir(t, Configuracion{})
	sesion := sesionCon(t, app, urlPlex)

	estado, cuerpo := peticionCon(t, "PUT", base+"/api/apuntes/1234",
		`{"texto":"lo que recuerdo","section":5}`, sesion)
	if estado != 200 || cuerpo != `{"ok":true}` {
		t.Fatalf("PUT /api/apuntes/1234: %d %q", estado, cuerpo)
	}
	var leyo, escribio bool
	for _, p := range vistas() {
		if strings.HasPrefix(p, "GET /library/metadata/1234") {
			leyo = true
		}
		if strings.HasPrefix(p, "PUT /library/metadata/1234") && strings.Contains(p, "summary.value=lo+que+recuerdo") {
			escribio = true
		}
	}
	if !leyo || !escribio {
		t.Errorf("Plex no recibió la lectura y la escritura del apunte: %v", vistas())
	}
}

// TestRutasApuntesLlevanElReindexado comprueba la otra mitad de la costura: el
// aviso que recibe apuntes es el método público de biblioteca, no nil. Lo que
// hace ese método con el par (servidor, sección) lo comprueba
// TestReindexarPublico, en el paquete biblioteca.
func TestRutasApuntesLlevanElReindexado(t *testing.T) {
	cliente := plex.Nuevo("id-prueba")
	almacenSesiones := sesiones.Cargar(filepath.Join(t.TempDir(), "sessions.json"))
	biblio := &biblioteca.Rutas{
		Plex:     cliente,
		Sesiones: almacenSesiones,
		Indice:   indice.Nuevo(cliente, t.TempDir()),
	}
	biblio.Registrar(web.NuevoEnrutador())

	r := rutasApuntes(almacenSesiones, cliente, biblio)
	if r.Sesiones != almacenSesiones || r.Plex != cliente {
		t.Error("apuntes no recibió las sesiones y el cliente de Plex de Montar")
	}
	if r.Reindexar == nil {
		t.Fatal("apuntes se cableó sin el aviso de reindexado de biblioteca")
	}
	if reflect.ValueOf(r.Reindexar).Pointer() != reflect.ValueOf(biblio.Reindexar).Pointer() {
		t.Error("el aviso de reindexado no es el método Reindexar de biblioteca")
	}
}

// sincronizadorFalso anota que el bucle arrancó y se queda hasta que ctx
// termina, como el de laudstats.
type sincronizadorFalso struct {
	entrado chan struct{}
	cierre  time.Duration // lo que tarda en cerrar tras la señal de parada
	salido  atomic.Bool
}

func (s *sincronizadorFalso) Bucle(ctx context.Context) {
	close(s.entrado)
	<-ctx.Done()
	// Una sincronización real tarda en cerrar lo que tarde en terminar de
	// escribir su fichero: quien la lanzó tiene que esperarla.
	time.Sleep(s.cierre)
	s.salido.Store(true)
}

// TestArrancarPoneEnMarchaElBucle comprueba que arrancar lanza el bucle de
// laudstats y que no vuelve hasta que el bucle ha terminado: si no, una
// sincronización a medias se quedaría sin cerrar.
func TestArrancarPoneEnMarchaElBucle(t *testing.T) {
	libre, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("buscando un puerto libre: %v", err)
	}
	puerto := libre.Addr().(*net.TCPAddr).Port
	libre.Close()

	t.Setenv("GB_HOST", "127.0.0.1")
	t.Setenv("GB_PORT", strconv.Itoa(puerto))
	t.Setenv("GB_DATA_DIR", t.TempDir())
	t.Setenv("GB_PUBLIC_DIR", t.TempDir())

	falso := &sincronizadorFalso{entrado: make(chan struct{}), cierre: 100 * time.Millisecond}
	original := montar
	montar = func(c Configuracion) (Aplicacion, error) {
		app, err := original(c)
		app.Laudstats = falso
		return app, err
	}
	t.Cleanup(func() { montar = original })

	ctx, cancelar := context.WithCancel(context.Background())
	resultado := make(chan error, 1)
	go func() { resultado <- arrancar(ctx) }()

	select {
	case <-falso.entrado:
	case <-time.After(time.Second):
		t.Fatal("arrancar no puso en marcha el bucle de laudstats")
	}
	cancelar()
	select {
	case err := <-resultado:
		if err != nil {
			t.Fatalf("arrancar: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("arrancar no paró")
	}
	if !falso.salido.Load() {
		t.Error("arrancar volvió sin esperar a que el bucle terminara")
	}
}

// TestArrancarConOyenteMuerto comprueba el camino en que ServirHastaParar
// vuelve con ctx todavía vivo: el oyente muere y arrancar tiene que devolver
// el error: si esperase al bucle sin cortarlo, el proceso se quedaría colgado
// con el puerto cogido y systemd lo daría por vivo. La espera tiene plazo para
// que, si el arreglo se pierde, se cuelgue esta prueba y no la suite.
func TestArrancarConOyenteMuerto(t *testing.T) {
	libre, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("buscando un puerto libre: %v", err)
	}
	puerto := libre.Addr().(*net.TCPAddr).Port
	libre.Close()

	t.Setenv("GB_HOST", "127.0.0.1")
	t.Setenv("GB_PORT", strconv.Itoa(puerto))
	t.Setenv("GB_DATA_DIR", t.TempDir())
	t.Setenv("GB_PUBLIC_DIR", t.TempDir())

	falso := &sincronizadorFalso{entrado: make(chan struct{})}
	originalMontar := montar
	montar = func(c Configuracion) (Aplicacion, error) {
		app, err := originalMontar(c)
		app.Laudstats = falso
		return app, err
	}
	originalEscuchar := escuchar
	oyentes := make(chan net.Listener, 1)
	escuchar = func(host string, puerto int) (net.Listener, error) {
		oyente, err := originalEscuchar(host, puerto)
		oyentes <- oyente
		return oyente, err
	}
	t.Cleanup(func() { montar, escuchar = originalMontar, originalEscuchar })

	// ctx no se cancela nunca: el único que para el servicio es el oyente.
	resultado := make(chan error, 1)
	go func() { resultado <- arrancar(context.Background()) }()

	select {
	case <-falso.entrado:
	case <-time.After(10 * time.Second):
		t.Fatal("arrancar no puso en marcha el bucle de laudstats")
	}
	(<-oyentes).Close()

	select {
	case err := <-resultado:
		if err == nil {
			t.Error("arrancar volvió sin el error del oyente muerto")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("arrancar se colgó esperando al bucle con el oyente muerto")
	}
}

// TestArrancarSinBucle comprueba que GB_LAUDSTATS_SYNC=0 deja el bucle parado.
func TestArrancarSinBucle(t *testing.T) {
	libre, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("buscando un puerto libre: %v", err)
	}
	puerto := libre.Addr().(*net.TCPAddr).Port
	libre.Close()

	t.Setenv("GB_HOST", "127.0.0.1")
	t.Setenv("GB_PORT", strconv.Itoa(puerto))
	t.Setenv("GB_DATA_DIR", t.TempDir())
	t.Setenv("GB_PUBLIC_DIR", t.TempDir())
	t.Setenv("GB_LAUDSTATS_SYNC", "0")

	falso := &sincronizadorFalso{entrado: make(chan struct{})}
	original := montar
	montar = func(c Configuracion) (Aplicacion, error) {
		app, err := original(c)
		app.Laudstats = falso
		return app, err
	}
	t.Cleanup(func() { montar = original })

	ctx, cancelar := context.WithCancel(context.Background())
	resultado := make(chan error, 1)
	go func() { resultado <- arrancar(ctx) }()
	time.Sleep(50 * time.Millisecond)
	cancelar()
	if err := <-resultado; err != nil {
		t.Fatalf("arrancar: %v", err)
	}
	select {
	case <-falso.entrado:
		t.Error("con GB_LAUDSTATS_SYNC=0 el bucle no debería arrancar")
	default:
	}
}

// TestMontarConLaudstatsIlegible comprueba que un almacén de laudstats roto
// degrada y no tumba el reproductor: Montar avisa, deja /api/laudstats/
// respondiendo 503 en vez de montar el paquete, y el resto de lauds sigue en
// pie.
func TestMontarConLaudstatsIlegible(t *testing.T) {
	desvio := &bytes.Buffer{}
	log.SetOutput(desvio)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	datos := t.TempDir()
	if err := os.WriteFile(filepath.Join(datos, "laudstats.json.gz"), []byte("esto no es gzip"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	app, base := montarYServir(t, Configuracion{CarpetaDatos: datos})
	if app.Laudstats != nil {
		t.Error("con el almacén roto no debería haber sincronizador")
	}
	if !strings.Contains(desvio.String(), "[laudstats] no se pudo cargar el almacén: ") {
		t.Errorf("el registro no avisa del almacén ilegible: %q", desvio.String())
	}
	// 503 y no el 404 de una ruta inexistente: la pantalla tiene que poder
	// distinguir «laudstats está caído» de un fallo de programación.
	for _, caso := range []struct{ metodo, ruta string }{
		{"GET", "/api/laudstats/resumen"},
		{"GET", "/api/laudstats/loquesea"},
		{"POST", "/api/laudstats/sync"},
	} {
		estado, cuerpo := peticionXGB(t, caso.metodo, base+caso.ruta)
		if estado != 503 || cuerpo != `{"error":"laudstats no disponible"}` {
			t.Errorf("%s %s: %d %q, quería 503 laudstats no disponible", caso.metodo, caso.ruta, estado, cuerpo)
		}
	}
	if estado, cuerpo := peticion(t, "GET", base+"/api/library/status"); estado != 401 {
		t.Errorf("el resto de lauds no arrancó: %d %q", estado, cuerpo)
	}
}

// TestMontarConZonaDesconocida comprueba que una GB_LAUDSTATS_TZ inventada es
// un error de configuración explícito, no un arranque a medias.
func TestMontarConZonaDesconocida(t *testing.T) {
	app, err := Montar(Configuracion{
		CarpetaDatos:   t.TempDir(),
		CarpetaPublica: t.TempDir(),
		LaudstatsZona:  "Marte/Olympus",
	})
	if err == nil {
		t.Fatal("Montar con una zona horaria inventada no falló")
	}
	if !strings.Contains(err.Error(), "GB_LAUDSTATS_TZ") || !strings.Contains(err.Error(), "Europe/Madrid") {
		t.Fatalf("el mensaje no dice qué variable falla ni cómo corregirla: %q", err.Error())
	}
	if app != (Aplicacion{}) {
		t.Fatalf("la aplicación no es la cero: %+v", app)
	}
}

// TestNuevoServidor comprueba el criterio 17.
func TestNuevoServidor(t *testing.T) {
	manejador := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})
	servidor := NuevoServidor(manejador)
	if servidor.ReadHeaderTimeout != 60*time.Second {
		t.Errorf("ReadHeaderTimeout %v", servidor.ReadHeaderTimeout)
	}
	if servidor.IdleTimeout != 5*time.Second {
		t.Errorf("IdleTimeout %v", servidor.IdleTimeout)
	}
	if servidor.MaxHeaderBytes != 16384 {
		t.Errorf("MaxHeaderBytes %d", servidor.MaxHeaderBytes)
	}
	if servidor.ReadTimeout != 0 || servidor.WriteTimeout != 0 {
		t.Errorf("ReadTimeout %v, WriteTimeout %v", servidor.ReadTimeout, servidor.WriteTimeout)
	}
	if reflect.ValueOf(servidor.Handler).Pointer() != reflect.ValueOf(manejador).Pointer() {
		t.Error("Handler no es el que se pasó")
	}
}

// TestRedYEscucha comprueba el criterio 18.
func TestRedYEscucha(t *testing.T) {
	for _, host := range []string{"0.0.0.0", "127.0.0.1", "192.168.1.5"} {
		if red := redPara(host); red != "tcp4" {
			t.Errorf("redPara(%q) = %q, quería tcp4", host, red)
		}
	}
	for _, host := range []string{"::", "::1", "localhost", "", "no-es-una-ip"} {
		if red := redPara(host); red != "tcp" {
			t.Errorf("redPara(%q) = %q, quería tcp", host, red)
		}
	}

	oyente, err := Escuchar("127.0.0.1", 0)
	if err != nil {
		t.Fatalf("Escuchar: %v", err)
	}
	t.Cleanup(func() { oyente.Close() })
	direccion, ok := oyente.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("la dirección no es *net.TCPAddr: %T", oyente.Addr())
	}
	if direccion.IP.To4() == nil || direccion.Port == 0 {
		t.Fatalf("dirección inesperada: %v", direccion)
	}
	if _, err := Escuchar("127.0.0.1", direccion.Port); err == nil {
		t.Error("Escuchar sobre el mismo puerto no falló")
	}
}

// TestLineaDeArranque comprueba el criterio 19.
func TestLineaDeArranque(t *testing.T) {
	c := Configuracion{Host: "0.0.0.0", Puerto: 32500, CarpetaDatos: "/datos/lauds"}
	l := LineaDeArranque(c)
	esperada := version.Nombre + " v" + version.Numero + " escuchando en http://0.0.0.0:32500  (datos en /datos/lauds)"
	if l != esperada {
		t.Fatalf("línea %q, quería %q", l, esperada)
	}
	if !strings.Contains(l, ":32500  (datos en ") {
		t.Fatalf("faltan los dos espacios antes del paréntesis: %q", l)
	}
}

// TestServirAtiendeYPara comprueba el criterio 20.
func TestServirAtiendeYPara(t *testing.T) {
	oyente, err := Escuchar("127.0.0.1", 0)
	if err != nil {
		t.Fatalf("Escuchar: %v", err)
	}
	app := Aplicacion{
		Manejador: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }),
		Sesiones:  sesiones.Cargar(filepath.Join(t.TempDir(), "sessions.json")),
	}
	ctx, cancelar := context.WithCancel(context.Background())
	resultado := make(chan error, 1)
	go func() { resultado <- ServirHastaParar(ctx, oyente, app, time.Second) }()

	url := "http://" + oyente.Addr().String() + "/"
	if estado, cuerpo := peticion(t, "GET", url); estado != 200 || cuerpo != "ok" {
		t.Fatalf("GET: %d %q", estado, cuerpo)
	}
	cancelar()
	select {
	case err := <-resultado:
		if err != nil {
			t.Fatalf("ServirHastaParar: %v", err)
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("ServirHastaParar no paró en 100 ms")
	}
	if _, err := http.Get(url); err == nil {
		t.Error("un GET tras la parada no falló")
	}
}

// resultadoHTTP es lo que devuelve el GET lanzado en segundo plano.
type resultadoHTTP struct {
	estado int
	cuerpo string
}

// levantar arma un ServirHastaParar con un manejador que espera a que se
// cierre soltar, y devuelve lo necesario para manejarlo desde la prueba.
func levantar(t *testing.T, plazo time.Duration) (context.CancelFunc, chan struct{}, chan struct{}, chan error, string) {
	t.Helper()
	entrado := make(chan struct{})
	soltar := make(chan struct{})
	manejador := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entrado)
		<-soltar
		io.WriteString(w, "ok")
	})
	oyente, err := Escuchar("127.0.0.1", 0)
	if err != nil {
		t.Fatalf("Escuchar: %v", err)
	}
	app := Aplicacion{Manejador: manejador, Sesiones: sesiones.Cargar(filepath.Join(t.TempDir(), "sessions.json"))}
	ctx, cancelar := context.WithCancel(context.Background())
	resultado := make(chan error, 1)
	go func() { resultado <- ServirHastaParar(ctx, oyente, app, plazo) }()
	return cancelar, entrado, soltar, resultado, "http://" + oyente.Addr().String() + "/"
}

// lanzarPeticion hace un GET en segundo plano y manda el resultado al canal.
func lanzarPeticion(url string) chan resultadoHTTP {
	salida := make(chan resultadoHTTP, 1)
	go func() {
		resp, err := http.Get(url)
		if err != nil {
			salida <- resultadoHTTP{0, err.Error()}
			return
		}
		defer resp.Body.Close()
		cuerpo, _ := io.ReadAll(resp.Body)
		salida <- resultadoHTTP{resp.StatusCode, string(cuerpo)}
	}()
	return salida
}

// TestParadaConPeticionEnCurso comprueba el criterio 21.
func TestParadaConPeticionEnCurso(t *testing.T) {
	t.Run("termina a tiempo", func(t *testing.T) {
		cancelar, entrado, soltar, resultado, url := levantar(t, 100*time.Millisecond)
		respuesta := lanzarPeticion(url)
		<-entrado
		cancelar()
		close(soltar)
		select {
		case r := <-respuesta:
			if r.estado != 200 || r.cuerpo != "ok" {
				t.Fatalf("el GET en curso terminó en %d %q", r.estado, r.cuerpo)
			}
		case <-time.After(time.Second):
			t.Fatal("el GET en curso no terminó")
		}
		select {
		case err := <-resultado:
			if err != nil {
				t.Fatalf("ServirHastaParar: %v", err)
			}
		case <-time.After(time.Second):
			t.Fatal("ServirHastaParar no paró")
		}
	})

	t.Run("se corta a tiempo", func(t *testing.T) {
		desvio := &bytes.Buffer{}
		log.SetOutput(desvio)
		t.Cleanup(func() { log.SetOutput(os.Stderr) })

		cancelar, entrado, soltar, resultado, url := levantar(t, 10*time.Millisecond)
		fallado := make(chan error, 1)
		go func() {
			resp, err := http.Get(url)
			if err != nil {
				fallado <- err
				return
			}
			resp.Body.Close()
			fallado <- nil
		}()
		<-entrado
		cancelar()
		select {
		case err := <-resultado:
			if err != nil {
				t.Fatalf("ServirHastaParar: %v", err)
			}
		case <-time.After(100 * time.Millisecond):
			t.Fatal("ServirHastaParar no paró en 100 ms")
		}
		select {
		case err := <-fallado:
			if err == nil {
				t.Error("el GET cortado no falló")
			}
		case <-time.After(100 * time.Millisecond):
			t.Fatal("el GET cortado no volvió")
		}
		if !strings.Contains(desvio.String(), "parada: las peticiones en curso no terminaron en 10ms; se cortan") {
			t.Fatalf("el registro no avisa del corte: %q", desvio.String())
		}
		close(soltar)
	})
}

// TestServirAplicacionLocalCortaElAudio comprueba el cierre del modo local: el
// audio en streaming es una petición que no termina, así que servirAplicacion
// tiene que cortarla con PlazoParadaLocal y volver en menos de un segundo, no
// esperar los 5 s del servidor del NAS.
func TestServirAplicacionLocalCortaElAudio(t *testing.T) {
	entrado := make(chan struct{})
	soltar := make(chan struct{})
	defer close(soltar)

	oyente, err := Escuchar("127.0.0.1", 0)
	if err != nil {
		t.Fatalf("Escuchar: %v", err)
	}
	app := Aplicacion{
		Manejador: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			close(entrado)
			<-soltar
		}),
		Sesiones: sesiones.Cargar(filepath.Join(t.TempDir(), "sessions.json")),
	}
	ctx, cancelar := context.WithCancel(context.Background())
	resultado := make(chan error, 1)
	go func() { resultado <- servirAplicacion(ctx, Configuracion{ModoLocal: true}, app, oyente) }()

	fallado := make(chan error, 1)
	go func() {
		resp, err := http.Get("http://" + oyente.Addr().String() + "/")
		if err != nil {
			fallado <- err
			return
		}
		resp.Body.Close()
		fallado <- nil
	}()
	<-entrado
	cancelar()
	select {
	case err := <-resultado:
		if err != nil {
			t.Fatalf("servirAplicacion: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("servirAplicacion en local no paró en 1 s con una petición colgada")
	}
	select {
	case <-fallado:
	case <-time.After(time.Second):
		t.Fatal("el GET cortado no volvió")
	}
}

// TestServirAplicacionNASEsperaLaParada comprueba que el servidor del NAS no
// hereda el plazo corto del modo local: con una petición colgada sigue
// esperando PlazoParada, así que al doble de PlazoParadaLocal todavía no ha
// vuelto. Se suelta la petición después para no esperar los 5 s enteros.
func TestServirAplicacionNASEsperaLaParada(t *testing.T) {
	entrado := make(chan struct{})
	soltar := make(chan struct{})
	var unaVez sync.Once
	liberar := func() { unaVez.Do(func() { close(soltar) }) }
	defer liberar()

	oyente, err := Escuchar("127.0.0.1", 0)
	if err != nil {
		t.Fatalf("Escuchar: %v", err)
	}
	app := Aplicacion{
		Manejador: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			close(entrado)
			<-soltar
		}),
		Sesiones: sesiones.Cargar(filepath.Join(t.TempDir(), "sessions.json")),
	}
	ctx, cancelar := context.WithCancel(context.Background())
	resultado := make(chan error, 1)
	go func() { resultado <- servirAplicacion(ctx, Configuracion{ModoLocal: false}, app, oyente) }()

	go func() {
		resp, err := http.Get("http://" + oyente.Addr().String() + "/")
		if err == nil {
			resp.Body.Close()
		}
	}()
	<-entrado
	cancelar()
	select {
	case err := <-resultado:
		t.Fatalf("servirAplicacion en modo NAS paró antes de PlazoParada con una petición colgada: %v", err)
	case <-time.After(2 * PlazoParadaLocal):
	}
	liberar()
	select {
	case err := <-resultado:
		if err != nil {
			t.Fatalf("servirAplicacion: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("servirAplicacion en modo NAS no paró al soltar la petición")
	}
}

// TestGuardadoFinalSesiones comprueba el criterio 22 y, de paso, el orden de
// los pasos 5 y 6 de ServirHastaParar: la sesión que toca una petición todavía
// en curso cuando se cancela tiene que quedar en el guardado final.
func TestGuardadoFinalSesiones(t *testing.T) {
	datos := t.TempDir()
	almacen := sesiones.Cargar(filepath.Join(datos, "sessions.json"))
	entrado := make(chan struct{})
	soltar := make(chan struct{})
	oyente, err := Escuchar("127.0.0.1", 0)
	if err != nil {
		t.Fatalf("Escuchar: %v", err)
	}
	app := Aplicacion{
		Manejador: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			sesion := almacen.Asegurar(w, r)
			close(entrado)
			<-soltar
			almacen.Actualizar(sesion.ID, func(s *sesiones.Sesion) { s.PendingToken = "despues" })
		}),
		Sesiones: almacen,
	}
	ctx, cancelar := context.WithCancel(context.Background())
	resultado := make(chan error, 1)
	go func() { resultado <- ServirHastaParar(ctx, oyente, app, time.Second) }()

	respuesta := lanzarPeticion("http://" + oyente.Addr().String() + "/")
	<-entrado
	cancelar()

	// Con el orden aceptado, Shutdown espera a la petición en curso y el
	// guardado final no escribe hasta soltarla; con el invertido, escribe ya
	// la sesión sin la marca. Esperar un poco a que aparezca el fichero hace
	// que la mutación falle siempre en vez de depender del planificador.
	rutaSesiones := filepath.Join(datos, "sessions.json")
	for i := 0; i < 50; i++ {
		if _, err := os.Stat(rutaSesiones); err == nil {
			break
		}
		time.Sleep(time.Millisecond)
	}
	close(soltar)

	select {
	case r := <-respuesta:
		if r.estado != 200 {
			t.Fatalf("GET: %d %q", r.estado, r.cuerpo)
		}
	case <-time.After(time.Second):
		t.Fatal("la petición en curso no terminó")
	}
	select {
	case err := <-resultado:
		if err != nil {
			t.Fatalf("ServirHastaParar: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("ServirHastaParar no paró")
	}
	texto, err := os.ReadFile(rutaSesiones)
	if err != nil {
		t.Fatalf("no se guardaron las sesiones: %v", err)
	}
	var guardadas map[string]sesiones.Sesion
	if err := json.Unmarshal(texto, &guardadas); err != nil {
		t.Fatalf("sessions.json no es JSON: %v", err)
	}
	if len(guardadas) != 1 {
		t.Fatalf("sessions.json tiene %d claves, quería 1", len(guardadas))
	}
	for _, s := range guardadas {
		if s.PendingToken != "despues" {
			t.Fatalf("la sesión guardada no lleva el último cambio: %q", s.PendingToken)
		}
	}
}

// TestServirConOyenteCerrado comprueba el criterio 23.
func TestServirConOyenteCerrado(t *testing.T) {
	oyente, err := Escuchar("127.0.0.1", 0)
	if err != nil {
		t.Fatalf("Escuchar: %v", err)
	}
	oyente.Close()
	app := Aplicacion{
		Manejador: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}),
		Sesiones:  sesiones.Cargar(filepath.Join(t.TempDir(), "sessions.json")),
	}
	resultado := make(chan error, 1)
	go func() { resultado <- ServirHastaParar(context.Background(), oyente, app, time.Second) }()
	select {
	case err := <-resultado:
		if err == nil {
			t.Fatal("un oyente cerrado devolvió nil")
		}
		if errors.Is(err, http.ErrServerClosed) {
			t.Fatalf("devolvió http.ErrServerClosed: %v", err)
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("ServirHastaParar no volvió")
	}
}

// TestArrancarDePuntaAPunta comprueba el criterio 24.
func TestArrancarDePuntaAPunta(t *testing.T) {
	libre, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("buscando un puerto libre: %v", err)
	}
	puerto := libre.Addr().(*net.TCPAddr).Port
	libre.Close()

	datos := t.TempDir()
	publica := t.TempDir()
	if err := os.WriteFile(filepath.Join(publica, "index.html"), []byte("hola"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	t.Setenv("GB_HOST", "127.0.0.1")
	t.Setenv("GB_PORT", strconv.Itoa(puerto))
	t.Setenv("GB_DATA_DIR", datos)
	t.Setenv("GB_PUBLIC_DIR", publica)
	// Sin bucle de laudstats: la prueba no habla con Plex ni lanza sqlite3.
	t.Setenv("GB_LAUDSTATS_SYNC", "0")

	desvio := &bytes.Buffer{}
	log.SetOutput(desvio)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	ctx, cancelar := context.WithCancel(context.Background())
	resultado := make(chan error, 1)
	go func() { resultado <- arrancar(ctx) }()

	url := "http://127.0.0.1:" + strconv.Itoa(puerto) + "/"
	atendio := false
	for i := 0; i < 200 && !atendio; i++ {
		resp, err := http.Get(url)
		if err == nil {
			cuerpo, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			atendio = resp.StatusCode == 200 && string(cuerpo) == "hola"
		}
		if !atendio {
			time.Sleep(5 * time.Millisecond)
		}
	}
	if !atendio {
		t.Fatalf("el servidor no atendió: %s", desvio.String())
	}
	linea := LineaDeArranque(Configuracion{Host: "127.0.0.1", Puerto: puerto, CarpetaDatos: datos})
	if !strings.Contains(desvio.String(), linea) {
		t.Errorf("el registro no trae %q: %q", linea, desvio.String())
	}
	cancelar()
	select {
	case err := <-resultado:
		if err != nil {
			t.Fatalf("arrancar: %v", err)
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("arrancar no paró en 100 ms")
	}
	if _, err := os.Stat(filepath.Join(datos, "config.json")); err != nil {
		t.Errorf("no hay config.json en la carpeta de datos: %v", err)
	}
}

// TestArrancarConPuertoMalo comprueba el criterio 25.
func TestArrancarConPuertoMalo(t *testing.T) {
	datos := filepath.Join(t.TempDir(), "nueva")
	t.Setenv("GB_PORT", "abc")
	t.Setenv("GB_DATA_DIR", datos)
	t.Setenv("GB_HOST", "127.0.0.1")
	err := arrancar(context.Background())
	if err == nil {
		t.Fatal("arrancar con GB_PORT=abc no falló")
	}
	if err.Error() != `GB_PORT no es un puerto válido (entero de 1 a 65535): "abc"` {
		t.Fatalf("mensaje inesperado: %q", err.Error())
	}
	if _, err := os.Stat(datos); !os.IsNotExist(err) {
		t.Errorf("se creó la carpeta de datos con la configuración mal: %v", err)
	}
}

// TestConstruirPs1 comprueba el criterio 26 leyendo el script como texto.
func TestConstruirPs1(t *testing.T) {
	texto, err := os.ReadFile("construir.ps1")
	if err != nil {
		t.Fatalf("leyendo construir.ps1: %v", err)
	}
	contenido := string(texto)
	for _, fragmento := range []string{
		"$ErrorActionPreference = 'Stop'",
		"$PSScriptRoot",
		`$env:USERPROFILE 'sdk\go1.27.1\bin'`,
		"Test-Path -LiteralPath $SdkGo",
		"Get-Command go",
		"GOTOOLCHAIN",
		"CGO_ENABLED",
		"'linux'",
		"'amd64'",
		"-trimpath",
		"dist/lauds-linux-amd64",
		"$LASTEXITCODE",
		"exit 1",
	} {
		if !strings.Contains(contenido, fragmento) {
			t.Errorf("construir.ps1 no contiene %q", fragmento)
		}
	}
	for _, prohibido := range []string{"Lauds.exe", "-mod=vendor", `C:\Users`} {
		if strings.Contains(contenido, prohibido) {
			t.Errorf("construir.ps1 contiene %q y no debería", prohibido)
		}
	}
}
