package radio

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/disco"
	"lauds/modules/lauds/servidor/radio/catalogo"
	"lauds/modules/lauds/servidor/radio/emisoras"
	"lauds/modules/lauds/servidor/radio/listas"
)

// longitudTramaMP3 es el largo de una trama MPEG1 capa III 128 kbps 44,1 kHz.
const longitudTramaMP3 = 417

// tramaMP3Falsa arma una trama MP3 con la cabecera de sincronía.
func tramaMP3Falsa() []byte {
	t := make([]byte, longitudTramaMP3)
	copy(t, []byte{0xFF, 0xFB, 0x90, 0x00})
	return t
}

// audioMP3Falso genera al menos n bytes de tramas MP3.
func audioMP3Falso(n int) []byte {
	var b []byte
	for len(b) < n {
		b = append(b, tramaMP3Falsa()...)
	}
	return b[:n]
}

// servidorMP3Falso sirve un MP3 en /stream y un 404 en el resto.
func servidorMP3Falso(t *testing.T) *httptest.Server {
	t.Helper()
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/stream" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Write(audioMP3Falso(20 * longitudTramaMP3))
	}))
	t.Cleanup(servidor.Close)
	return servidor
}

// catalogoRadioFalso levanta un Radio Browser de mentira: byurl no encuentra
// nada, byuuid devuelve una emisora que apunta a su propio /stream MP3 y cada
// clic avisa por el canal.
func catalogoRadioFalso(t *testing.T) (*httptest.Server, <-chan string) {
	t.Helper()
	clics := make(chan string, 8)
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/stream":
			w.Header().Set("Content-Type", "audio/mpeg")
			w.Write(audioMP3Falso(20 * longitudTramaMP3))
		case r.URL.Path == "/json/stations/byurl":
			io.WriteString(w, `[]`)
		case strings.HasPrefix(r.URL.Path, "/json/stations/byuuid/"):
			uuid := strings.TrimPrefix(r.URL.Path, "/json/stations/byuuid/")
			fmt.Fprintf(w, `[{"stationuuid":%q,"name":"Radio Catálogo","url_resolved":%q,`+
				`"homepage":%q,"favicon":%q,"countrycode":"ES","codec":"MP3","bitrate":128,"hls":0,"votes":1}]`,
				uuid, "http://"+r.Host+"/stream", "http://"+r.Host+"/", "http://"+r.Host+"/favicon.png")
		case strings.HasPrefix(r.URL.Path, "/json/url/"):
			clics <- strings.TrimPrefix(r.URL.Path, "/json/url/")
			io.WriteString(w, `{}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(servidor.Close)
	return servidor, clics
}

// sinCatalogo deja el catálogo sin servidores para que ninguna prueba haga red.
func (ent *entorno) sinCatalogo() {
	ent.rutas.catalogo = &catalogo.Cliente{Servidores: func() []string { return nil }}
}

// pedirCon es como pedir, pero con cabeceras extra (Content-Type, If-None-Match).
func (ent *entorno) pedirCon(p peticion, cabeceras map[string]string) respuesta {
	ent.t.Helper()
	var cuerpo io.Reader
	if p.cuerpo != "" {
		cuerpo = strings.NewReader(p.cuerpo)
	}
	req := httptest.NewRequest(p.metodo, p.ruta, cuerpo)
	if p.xgb {
		req.Header.Set("X-GB", "1")
	}
	if p.cookie != "" {
		req.Header.Set("Cookie", "gbsid="+p.cookie)
	}
	for nombre, valor := range cabeceras {
		req.Header.Set(nombre, valor)
	}
	rr := httptest.NewRecorder()
	if !ent.router.Atender(rr, req) {
		ent.t.Fatalf("%s %s no fue atendida", p.metodo, p.ruta)
	}
	res := rr.Result()
	datos, err := io.ReadAll(res.Body)
	if err != nil {
		ent.t.Fatalf("no se pudo leer la respuesta: %v", err)
	}
	return respuesta{estado: res.StatusCode, cuerpo: datos, cabeceras: res.Header}
}

// imagenPNG genera un PNG pequeño para las pruebas de logo.
func imagenPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for i := 0; i+3 < len(img.Pix); i += 4 {
		img.Pix[i] = 200
		img.Pix[i+1] = 40
		img.Pix[i+2] = 40
		img.Pix[i+3] = 255
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("generando el PNG: %v", err)
	}
	return buf.Bytes()
}

// imagenJPEG genera un JPEG pequeño para la carrera de logos.
func imagenJPEG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for i := 0; i+3 < len(img.Pix); i += 4 {
		img.Pix[i] = 30
		img.Pix[i+1] = 120
		img.Pix[i+2] = 200
		img.Pix[i+3] = 255
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatalf("generando el JPEG: %v", err)
	}
	return buf.Bytes()
}

// TestAltaEmisora cubre el criterio 2: alta de una emisora falsa MP3 (201 con
// codec mp3), repetida (409) y URL que da 404 (422 que empieza por «No suena:»).
func TestAltaEmisora(t *testing.T) {
	ent := nuevoEntorno(t, true)
	ent.sinCatalogo()
	servidor := servidorMP3Falso(t)

	url := servidor.URL + "/stream"
	r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/radio/emisoras",
		cuerpo: `{"url":"` + url + `","nombre":"Radio Falsa"}`, cookie: ent.id, xgb: true})
	if r.estado != http.StatusCreated {
		t.Fatalf("alta: %d %q, quería 201", r.estado, r.cuerpo)
	}
	var emisora emisoras.Emisora
	if err := json.Unmarshal(r.cuerpo, &emisora); err != nil {
		t.Fatalf("la emisora no es JSON: %v (%q)", err, r.cuerpo)
	}
	if emisora.Codec != "mp3" {
		t.Errorf("codec = %q, quería mp3", emisora.Codec)
	}
	if emisora.ID == "" || emisora.Nombre != "Radio Falsa" {
		t.Errorf("emisora = %+v", emisora)
	}

	// La misma URL: 409 antes de volver a probar.
	r = ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/radio/emisoras",
		cuerpo: `{"url":"` + url + `"}`, cookie: ent.id, xgb: true})
	if r.estado != http.StatusConflict {
		t.Errorf("repetida: %d %q, quería 409", r.estado, r.cuerpo)
	}

	// Una URL que da 404: 422 con el mensaje «No suena:».
	r = ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/radio/emisoras",
		cuerpo: `{"url":"` + servidor.URL + `/noexiste"}`, cookie: ent.id, xgb: true})
	if r.estado != http.StatusUnprocessableEntity {
		t.Fatalf("404: %d %q, quería 422", r.estado, r.cuerpo)
	}
	var falloJSON struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(r.cuerpo, &falloJSON); err != nil {
		t.Fatalf("el error no es JSON: %v (%q)", err, r.cuerpo)
	}
	if !strings.HasPrefix(falloJSON.Error, "No suena:") {
		t.Errorf("error = %q, quería empezar por «No suena:»", falloJSON.Error)
	}
}

// TestAltaConUUID cubre el criterio 3: alta con uuid rellena los datos del
// catálogo falso y anota un clic en /json/url/<uuid>.
func TestAltaConUUID(t *testing.T) {
	ent := nuevoEntorno(t, true)
	servidor, clics := catalogoRadioFalso(t)
	ent.rutas.catalogo = &catalogo.Cliente{
		HTTP:       servidor.Client(),
		Servidores: func() []string { return []string{servidor.URL} },
	}

	const uuid = "11111111-1111-1111-1111-111111111111"
	r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/radio/emisoras",
		cuerpo: `{"uuid":"` + uuid + `"}`, cookie: ent.id, xgb: true})
	if r.estado != http.StatusCreated {
		t.Fatalf("alta con uuid: %d %q, quería 201", r.estado, r.cuerpo)
	}
	var emisora emisoras.Emisora
	if err := json.Unmarshal(r.cuerpo, &emisora); err != nil {
		t.Fatalf("la emisora no es JSON: %v (%q)", err, r.cuerpo)
	}
	if emisora.UUID != uuid || emisora.Nombre != "Radio Catálogo" {
		t.Errorf("emisora = %+v", emisora)
	}
	if emisora.Web == "" || emisora.Pais != "ES" || emisora.Favicon == "" {
		t.Errorf("faltan datos del catálogo: %+v", emisora)
	}

	select {
	case got := <-clics:
		if got != uuid {
			t.Errorf("clic de %q, quería %q", got, uuid)
		}
	case <-time.After(3 * time.Second):
		t.Error("no llegó la petición a /json/url/<uuid>")
	}
}

// TestOrdenYCarpetas cubre el criterio 4: una permutación en /orden cambia el
// orden y /carpetas renombra la carpeta.
func TestOrdenYCarpetas(t *testing.T) {
	ent := nuevoEntorno(t, true)
	a, err := ent.rutas.emisoras.Crear(emisoras.Nueva{URL: "http://a.example/stream", Nombre: "A"})
	if err != nil {
		t.Fatalf("creando A: %v", err)
	}
	b, err := ent.rutas.emisoras.Crear(emisoras.Nueva{URL: "http://b.example/stream", Nombre: "B"})
	if err != nil {
		t.Fatalf("creando B: %v", err)
	}

	r := ent.pedir(peticion{metodo: http.MethodPut, ruta: "/api/radio/orden",
		cuerpo: `{"ids":["` + b.ID + `","` + a.ID + `"],"carpetas":[]}`, cookie: ent.id, xgb: true})
	if r.estado != http.StatusOK {
		t.Fatalf("orden: %d %q, quería 200", r.estado, r.cuerpo)
	}
	var lista emisoras.Lista
	if err := json.Unmarshal(r.cuerpo, &lista); err != nil {
		t.Fatalf("la lista no es JSON: %v (%q)", err, r.cuerpo)
	}
	if len(lista.Emisoras) != 2 || lista.Emisoras[0].ID != b.ID || lista.Emisoras[1].ID != a.ID {
		t.Fatalf("orden = %+v", lista.Emisoras)
	}

	rock, err := ent.rutas.emisoras.Crear(emisoras.Nueva{
		URL: "http://rock.example/stream", Nombre: "Rock", Carpeta: "Rock"})
	if err != nil {
		t.Fatalf("creando la emisora con carpeta: %v", err)
	}

	r = ent.pedir(peticion{metodo: http.MethodPut, ruta: "/api/radio/carpetas",
		cuerpo: `{"vieja":"Rock","nueva":"Jazz"}`, cookie: ent.id, xgb: true})
	if r.estado != http.StatusOK {
		t.Fatalf("carpetas: %d %q, quería 200", r.estado, r.cuerpo)
	}
	if err := json.Unmarshal(r.cuerpo, &lista); err != nil {
		t.Fatalf("la lista no es JSON: %v (%q)", err, r.cuerpo)
	}
	if len(lista.Carpetas) != 1 || lista.Carpetas[0] != "Jazz" {
		t.Errorf("carpetas = %v, quería [Jazz]", lista.Carpetas)
	}
	encontrada := false
	for _, e := range lista.Emisoras {
		if e.ID == rock.ID {
			encontrada = true
			if e.Carpeta != "Jazz" {
				t.Errorf("carpeta de %s = %q, quería Jazz", e.ID, e.Carpeta)
			}
		}
	}
	if !encontrada {
		t.Error("no aparece la emisora de la carpeta")
	}
}

// TestImportar cubre el criterio 5. El .m3u trae tres entradas: dos con la
// misma URL http (una repetida dentro) y una ftp que `listas` descarta antes de
// llegar. El reparto exacto es 1 añadida, 1 repetida y 0 inválidas.
func TestImportar(t *testing.T) {
	ent := nuevoEntorno(t, true)
	m3u := "#EXTM3U\n" +
		"#EXTINF:-1,Una\nhttp://uno.example/stream\n" +
		"#EXTINF:-1,Repetida\nhttp://uno.example/stream\n" +
		"#EXTINF:-1,Ftp\nftp://dos.example/stream\n"
	r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/radio/importar",
		cuerpo: m3u, cookie: ent.id, xgb: true})
	if r.estado != http.StatusOK {
		t.Fatalf("importar: %d %q, quería 200", r.estado, r.cuerpo)
	}
	comprobarJSON(t, r, `{"anadidas":1,"repetidas":1,"invalidas":0}`)
}

// TestExportar cubre el criterio 6: OPML con cabeceras de descarga y válido al
// releerlo; un formato desconocido da 400.
func TestExportar(t *testing.T) {
	ent := nuevoEntorno(t, true)
	emisora := ent.emisoraDePrueba("Radio Falsa")

	r := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/radio/exportar?formato=opml", cookie: ent.id})
	if r.estado != http.StatusOK {
		t.Fatalf("exportar: %d %q, quería 200", r.estado, r.cuerpo)
	}
	if cd := r.cabeceras.Get("Content-Disposition"); cd != `attachment; filename="lauds-radios.opml"` {
		t.Errorf("Content-Disposition = %q", cd)
	}
	if ct := r.cabeceras.Get("Content-Type"); ct != "text/x-opml; charset=utf-8" {
		t.Errorf("Content-Type = %q", ct)
	}
	entradas, err := listas.Leer(r.cuerpo)
	if err != nil {
		t.Fatalf("el OPML exportado no se relee: %v (%q)", err, r.cuerpo)
	}
	if len(entradas) != 1 || entradas[0].URL != emisora.URL || entradas[0].Nombre != "Radio Falsa" {
		t.Errorf("entradas = %+v", entradas)
	}

	r = ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/radio/exportar?formato=xx", cookie: ent.id})
	comprobarError(t, r, http.StatusBadRequest, mensajeFormatoExportar)
}

// TestLogo cubre el criterio 8: PUT de un PNG (200 y logoManual), GET con ETag
// y CSP, segundo GET con If-None-Match (304) y DELETE (logo vacío).
func TestLogo(t *testing.T) {
	ent := nuevoEntorno(t, true)
	emisora := ent.emisoraDePrueba("Radio Falsa")
	ruta := "/api/radio/" + emisora.ID + "/logo"

	png := imagenPNG(t)
	r := ent.pedirCon(peticion{metodo: http.MethodPut, ruta: ruta, cuerpo: string(png),
		cookie: ent.id, xgb: true}, map[string]string{"Content-Type": "image/png"})
	if r.estado != http.StatusOK {
		t.Fatalf("PUT logo: %d %q, quería 200", r.estado, r.cuerpo)
	}
	var puesta emisoras.Emisora
	if err := json.Unmarshal(r.cuerpo, &puesta); err != nil {
		t.Fatalf("la emisora no es JSON: %v (%q)", err, r.cuerpo)
	}
	if !puesta.LogoManual || puesta.Logo == "" {
		t.Fatalf("tras PUT: %+v", puesta)
	}

	r = ent.pedir(peticion{metodo: http.MethodGet, ruta: ruta, cookie: ent.id})
	if r.estado != http.StatusOK {
		t.Fatalf("GET logo: %d %q, quería 200", r.estado, r.cuerpo)
	}
	if ct := r.cabeceras.Get("Content-Type"); ct != "image/png" {
		t.Errorf("Content-Type = %q, quería image/png", ct)
	}
	etag := r.cabeceras.Get("ETag")
	if etag == "" {
		t.Error("la respuesta no trae ETag")
	}
	if csp := r.cabeceras.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") {
		t.Errorf("Content-Security-Policy = %q", csp)
	}
	if len(r.cuerpo) != len(png) {
		t.Errorf("bytes = %d, quería %d", len(r.cuerpo), len(png))
	}

	r = ent.pedirCon(peticion{metodo: http.MethodGet, ruta: ruta, cookie: ent.id},
		map[string]string{"If-None-Match": etag})
	if r.estado != http.StatusNotModified {
		t.Fatalf("GET con If-None-Match: %d %q, quería 304", r.estado, r.cuerpo)
	}
	if len(r.cuerpo) != 0 {
		t.Errorf("304 con cuerpo: %q", r.cuerpo)
	}

	r = ent.pedir(peticion{metodo: http.MethodDelete, ruta: ruta, cookie: ent.id, xgb: true})
	if r.estado != http.StatusOK {
		t.Fatalf("DELETE logo: %d %q, quería 200", r.estado, r.cuerpo)
	}
	var borrada emisoras.Emisora
	if err := json.Unmarshal(r.cuerpo, &borrada); err != nil {
		t.Fatalf("la emisora no es JSON: %v (%q)", err, r.cuerpo)
	}
	if borrada.Logo != "" || borrada.LogoManual {
		t.Errorf("tras DELETE: %+v", borrada)
	}
}

// TestLogosNoSePisan cubre la carrera entre la búsqueda automática y la puesta
// a mano: si el usuario pone un logo mientras se busca, el manual se conserva.
func TestLogosNoSePisan(t *testing.T) {
	ent := nuevoEntorno(t, true)

	jpeg := imagenJPEG(t)
	llego := make(chan struct{}, 1)
	soltar := make(chan struct{})
	var una sync.Once
	liberar := func() { una.Do(func() { close(soltar) }) }
	lento := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case llego <- struct{}{}:
		default:
		}
		<-soltar
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write(jpeg)
	}))
	t.Cleanup(func() {
		liberar()
		lento.Close()
	})
	ent.rutas.busqueda.HTTP = lento.Client()

	emisora, err := ent.rutas.emisoras.Crear(emisoras.Nueva{
		URL: "http://emisora.example/stream", Nombre: "Radio Falsa",
		Favicon: lento.URL + "/favicon.jpg"})
	if err != nil {
		t.Fatalf("creando la emisora: %v", err)
	}

	hecho := make(chan struct{})
	go func() {
		defer close(hecho)
		ent.rutas.buscarLogo(context.Background(), emisora.ID)
	}()
	select {
	case <-llego:
	case <-time.After(3 * time.Second):
		t.Fatal("la búsqueda de logo no llegó a pedir el favicon")
	}

	// Con la búsqueda en vuelo, el usuario pone su logo a mano.
	manual := imagenPNG(t)
	r := ent.pedirCon(peticion{metodo: http.MethodPut, ruta: "/api/radio/" + emisora.ID + "/logo",
		cuerpo: string(manual), cookie: ent.id, xgb: true}, map[string]string{"Content-Type": "image/png"})
	if r.estado != http.StatusOK {
		t.Fatalf("PUT de logo manual: %d %q, quería 200", r.estado, r.cuerpo)
	}

	liberar()
	<-hecho

	r = ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/radio/" + emisora.ID + "/logo", cookie: ent.id})
	if r.estado != http.StatusOK {
		t.Fatalf("el logo manual se perdió: %d %q", r.estado, r.cuerpo)
	}
	if !bytes.Equal(r.cuerpo, manual) {
		t.Error("el logo servido no es el manual: la búsqueda lo pisó")
	}
	guardada, _ := ent.rutas.emisoras.Obtener(emisora.ID)
	if !guardada.LogoManual {
		t.Errorf("logoManual = %v, quería true", guardada.LogoManual)
	}
}

// TestEmisorasCambiarIdInvalido comprueba que un id mal formado da 404.
func TestEmisorasCambiarIdInvalido(t *testing.T) {
	ent := nuevoEntorno(t, true)
	r := ent.pedir(peticion{metodo: http.MethodPut, ruta: "/api/radio/emisoras/no-valido",
		cuerpo: `{"nombre":"X"}`, cookie: ent.id, xgb: true})
	comprobarError(t, r, http.StatusNotFound, mensajeEmisoraNoEsta)
}

// TestImportarTope cubre que llegar al tope responde 200 con los contadores y
// `tope:true`, en vez de un 409, y sin añadir la entrada que no cabe.
func TestImportarTope(t *testing.T) {
	ent := nuevoEntorno(t, true)

	// Se llena el almacén al tope escribiendo el fichero y recargándolo.
	lista := emisoras.Lista{Carpetas: []string{}, Emisoras: make([]emisoras.Emisora, emisoras.MaxEmisoras)}
	for i := range lista.Emisoras {
		lista.Emisoras[i] = emisoras.Emisora{
			ID:     fmt.Sprintf("%012x", i),
			URL:    fmt.Sprintf("http://e%d.example/stream", i),
			Nombre: fmt.Sprintf("Emisora %d", i),
		}
	}
	ruta := filepath.Join(ent.dir, "radio", "emisoras.json")
	if err := disco.GuardarJSON(ruta, lista); err != nil {
		t.Fatalf("llenando el almacén: %v", err)
	}
	almacen, aviso, err := emisoras.Cargar(ruta)
	if err != nil || aviso != "" {
		t.Fatalf("recargando el almacén: %s", aviso)
	}
	ent.rutas.emisoras = almacen

	m3u := "#EXTM3U\n#EXTINF:-1,Nueva\nhttp://nueva.example/stream\n"
	r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/radio/importar",
		cuerpo: m3u, cookie: ent.id, xgb: true})
	if r.estado != http.StatusOK {
		t.Fatalf("importar al tope: %d %q, quería 200", r.estado, r.cuerpo)
	}
	comprobarJSON(t, r, `{"anadidas":0,"repetidas":0,"invalidas":0,"tope":true}`)
}

// TestLogoServirConIfNoneMatch cubre que el 304 por If-None-Match sale antes de
// leer el fichero y que una URL versionada (?v=) se marca inmutable.
func TestLogoServirConIfNoneMatch(t *testing.T) {
	ent := nuevoEntorno(t, true)
	emisora := ent.emisoraDePrueba("Radio Falsa")
	ruta := "/api/radio/" + emisora.ID + "/logo"

	png := imagenPNG(t)
	r := ent.pedirCon(peticion{metodo: http.MethodPut, ruta: ruta, cuerpo: string(png),
		cookie: ent.id, xgb: true}, map[string]string{"Content-Type": "image/png"})
	if r.estado != http.StatusOK {
		t.Fatalf("PUT logo: %d %q, quería 200", r.estado, r.cuerpo)
	}

	r = ent.pedir(peticion{metodo: http.MethodGet, ruta: ruta, cookie: ent.id})
	if r.estado != http.StatusOK {
		t.Fatalf("GET logo: %d %q, quería 200", r.estado, r.cuerpo)
	}
	etag := r.cabeceras.Get("ETag")
	if etag == "" {
		t.Fatal("sin ETag")
	}
	if cc := r.cabeceras.Get("Cache-Control"); cc != fmt.Sprintf("private, max-age=%d", segundosCacheLogo) {
		t.Errorf("Cache-Control = %q", cc)
	}

	r = ent.pedirCon(peticion{metodo: http.MethodGet, ruta: ruta, cookie: ent.id},
		map[string]string{"If-None-Match": etag})
	if r.estado != http.StatusNotModified {
		t.Fatalf("GET con If-None-Match: %d %q, quería 304", r.estado, r.cuerpo)
	}
	if len(r.cuerpo) != 0 {
		t.Errorf("304 con cuerpo: %q", r.cuerpo)
	}

	// La URL con ?v= sí se cachea para siempre.
	r = ent.pedir(peticion{metodo: http.MethodGet, ruta: ruta + "?v=123", cookie: ent.id})
	if r.estado != http.StatusOK {
		t.Fatalf("GET logo ?v=: %d %q, quería 200", r.estado, r.cuerpo)
	}
	if cc := r.cabeceras.Get("Cache-Control"); cc != "public, max-age=31536000, immutable" {
		t.Errorf("Cache-Control con ?v= = %q", cc)
	}
}

// TestLogoVersionCambiaAlReemplazar cubre que al reemplazar el logo se sella un
// LogoVer nuevo: el navegador pide la imagen con otra URL (?v=) y no reusa la
// caché vieja.
func TestLogoVersionCambiaAlReemplazar(t *testing.T) {
	ent := nuevoEntorno(t, true)
	emisora := ent.emisoraDePrueba("Radio Falsa")
	ruta := "/api/radio/" + emisora.ID + "/logo"

	puesta := func(cuerpo []byte, tipo string) emisoras.Emisora {
		t.Helper()
		r := ent.pedirCon(peticion{metodo: http.MethodPut, ruta: ruta, cuerpo: string(cuerpo),
			cookie: ent.id, xgb: true}, map[string]string{"Content-Type": tipo})
		if r.estado != http.StatusOK {
			t.Fatalf("PUT logo: %d %q, quería 200", r.estado, r.cuerpo)
		}
		var e emisoras.Emisora
		if err := json.Unmarshal(r.cuerpo, &e); err != nil {
			t.Fatalf("la emisora no es JSON: %v (%q)", err, r.cuerpo)
		}
		return e
	}

	primera := puesta(imagenPNG(t), "image/png")
	// LogoVer es un unix en segundos: se espera a que cambie el reloj.
	time.Sleep(1100 * time.Millisecond)
	segunda := puesta(imagenJPEG(t), "image/jpeg")

	if segunda.LogoVer <= primera.LogoVer {
		t.Errorf("LogoVer no cambió al reemplazar: %d → %d", primera.LogoVer, segunda.LogoVer)
	}
	if primera.Logo == segunda.Logo {
		t.Errorf("el fichero del logo no cambió: %q", primera.Logo)
	}
}

// TestAltaCatalogoCaidoRapida cubre que un catálogo que no responde no retrasa
// el alta: la consulta tiene su propio plazo corto y su fallo no la impide.
func TestAltaCatalogoCaidoRapida(t *testing.T) {
	ent := nuevoEntorno(t, true)
	lento := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	t.Cleanup(lento.Close)
	ent.rutas.catalogo = &catalogo.Cliente{
		HTTP:       lento.Client(),
		Servidores: func() []string { return []string{lento.URL} },
	}

	const uuid = "22222222-2222-2222-2222-222222222222"
	inicio := time.Now()
	r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/radio/emisoras",
		cuerpo: `{"uuid":"` + uuid + `"}`, cookie: ent.id, xgb: true})
	if duracion := time.Since(inicio); duracion >= 6*time.Second {
		t.Errorf("el alta tardó %v con el catálogo caído", duracion)
	}
	// Sin url propia, el catálogo caído deja el alta sin URL: 400.
	comprobarError(t, r, http.StatusBadRequest, mensajeFaltaURL)
}
