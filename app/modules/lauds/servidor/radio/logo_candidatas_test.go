package radio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/radio/catalogo"
	"lauds/modules/lauds/servidor/radio/emisoras"
	"lauds/modules/lauds/servidor/radio/logos"
)

// transporteCommons sirve los ficheros de commons.wikimedia.org desde memoria
// para que la prueba de las tres fuentes no salga a internet.
type transporteCommons struct {
	base       http.RoundTripper
	datos      []byte
	peticiones *int32
}

func (t *transporteCommons) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Host == "commons.wikimedia.org" {
		atomic.AddInt32(t.peticiones, 1)
		return &http.Response{
			StatusCode: http.StatusOK,
			Status:     "200 OK",
			Header:     http.Header{"Content-Type": []string{"image/png"}},
			Body:       io.NopCloser(bytes.NewReader(t.datos)),
			Request:    req,
		}, nil
	}
	return t.base.RoundTrip(req)
}

// contadoresCandidatas cuenta las peticiones que hacen las fuentes del
// catálogo y de Commons.
type contadoresCandidatas struct {
	catalogo int32
	commons  int32
}

// prepararCandidatas monta una emisora con web propia y un servidor que hace de
// web, de catálogo y de Wikidata. Devuelve el PNG que sirven las tres fuentes.
func prepararCandidatas(t *testing.T) (*entorno, emisoras.Emisora, []byte, *contadoresCandidatas) {
	t.Helper()
	ent := nuevoEntorno(t, true)
	png := pngDeLado(t, 64)
	contadores := &contadoresCandidatas{}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/web":
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, `<link rel="icon" href="/logo.png">`)
		case r.URL.Path == "/logo.png" || r.URL.Path == "/cat.png":
			if r.URL.Path == "/cat.png" {
				atomic.AddInt32(&contadores.catalogo, 1)
			}
			w.Header().Set("Content-Type", "image/png")
			w.Write(png)
		case r.URL.Path == "/json/stations/search":
			fmt.Fprintf(w, `[{"stationuuid":"x","name":"Radio Falsa","url":"http://radio.example/stream",`+
				`"homepage":"","favicon":"http://%s/cat.png","countrycode":"ES",`+
				`"codec":"MP3","bitrate":128,"hls":0,"votes":1}]`, r.Host)
		case r.URL.Path == "/es/w/api.php" || r.URL.Path == "/en/w/api.php":
			io.WriteString(w, `{"query":{"pages":{}}}`)
		case r.URL.Path == "/w/api.php":
			switch r.URL.Query().Get("action") {
			case "wbsearchentities":
				io.WriteString(w, `{"search":[{"id":"Q1"}]}`)
			case "wbgetentities":
				io.WriteString(w, `{"entities":{"Q1":{"claims":{"P154":[{"mainsnak":{"datavalue":{"value":"Logo.png"}}}]}}}}`)
			default:
				http.NotFound(w, r)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	base := srv.Client().Transport
	if base == nil {
		base = http.DefaultTransport
	}
	ent.rutas.busqueda.HTTP = &http.Client{Transport: &transporteCommons{
		base:       base,
		datos:      png,
		peticiones: &contadores.commons,
	}}
	ent.rutas.catalogo = &catalogo.Cliente{
		HTTP:       srv.Client(),
		Servidores: func() []string { return []string{srv.URL} },
	}
	ent.rutas.wikidata = &logos.Wikidata{HTTP: srv.Client(), Base: srv.URL}
	ent.rutas.wikipedia = &logos.Wikipedia{HTTP: srv.Client(), Base: srv.URL}

	emisora, err := ent.rutas.emisoras.Crear(emisoras.Nueva{
		Nombre:  "Radio Falsa",
		URL:     "http://radio.example/stream",
		Web:     srv.URL + "/web",
		Favicon: srv.URL + "/logo.png",
	})
	if err != nil {
		t.Fatalf("creando la emisora: %v", err)
	}
	return ent, emisora, png, contadores
}

// pngDeLado genera un PNG cuadrado de lado píxeles. El color cambia con el
// tamaño para que los bytes de dos candidatas nunca coincidan.
func pngDeLado(t *testing.T, lado int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, lado, lado))
	for i := 0; i+3 < len(img.Pix); i += 4 {
		img.Pix[i] = uint8(40 + lado)
		img.Pix[i+1] = uint8(200 - lado)
		img.Pix[i+2] = 100
		img.Pix[i+3] = 255
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("generando un PNG de %d px: %v", lado, err)
	}
	return buf.Bytes()
}

// pedirCandidatas lanza la búsqueda y descodifica la respuesta.
func pedirCandidatas(t *testing.T, ent *entorno, id string) respuestaCandidatas {
	t.Helper()
	r := ent.pedir(peticion{metodo: http.MethodGet,
		ruta: "/api/radio/" + id + "/logo/candidatas", cookie: ent.id})
	if r.estado != http.StatusOK {
		t.Fatalf("candidatas: %d %q, quería 200", r.estado, r.cuerpo)
	}
	var respuesta respuestaCandidatas
	if err := json.Unmarshal(r.cuerpo, &respuesta); err != nil {
		t.Fatalf("la respuesta no es JSON: %v (%q)", err, r.cuerpo)
	}
	return respuesta
}

// TestLogoCandidatasTresFuentesYDeduplicado cubre que las tres fuentes se
// reúnen, que un duplicado por contenido sale una vez (gana web), que la
// miniatura se sirve y que PUT con candidata deja logoManual.
func TestLogoCandidatasTresFuentesYDeduplicado(t *testing.T) {
	ent, emisora, png, contadores := prepararCandidatas(t)
	respuesta := pedirCandidatas(t, ent, emisora.ID)

	if len(respuesta.Candidatas) != 1 {
		t.Fatalf("candidatas = %+v, quería una sola tras quitar el duplicado", respuesta.Candidatas)
	}
	if atomic.LoadInt32(&contadores.catalogo) == 0 {
		t.Error("no se pidió la dirección del catálogo")
	}
	if atomic.LoadInt32(&contadores.commons) == 0 {
		t.Error("no se pidió la dirección de Commons de Wikidata")
	}
	candidata := respuesta.Candidatas[0]
	if candidata.Origen != "web" {
		t.Errorf("origen = %q, quería web (la primera fuente)", candidata.Origen)
	}
	if candidata.Ancho != 64 || candidata.Alto != 64 {
		t.Errorf("medidas = %dx%d, quería 64x64", candidata.Ancho, candidata.Alto)
	}
	if candidata.KiB != 1 {
		t.Errorf("kib = %d, quería 1 (redondeo hacia arriba)", candidata.KiB)
	}
	if respuesta.Busqueda == "" {
		t.Fatal("la respuesta no trae el campo raíz busqueda")
	}
	if len(respuesta.Avisos) != 0 {
		t.Errorf("avisos = %v, no debería fallar ninguna fuente", respuesta.Avisos)
	}

	// La miniatura sirve los bytes con su tipo, caché privada y la CSP del logo.
	r := ent.pedir(peticion{metodo: http.MethodGet, ruta: candidata.Miniatura, cookie: ent.id})
	if r.estado != http.StatusOK {
		t.Fatalf("miniatura: %d %q, quería 200", r.estado, r.cuerpo)
	}
	if !bytes.Equal(r.cuerpo, png) {
		t.Error("la miniatura no sirve los bytes de la candidata")
	}
	if ct := r.cabeceras.Get("Content-Type"); ct != "image/png" {
		t.Errorf("Content-Type = %q, quería image/png", ct)
	}
	if cc := r.cabeceras.Get("Cache-Control"); cc != "private, max-age=600" {
		t.Errorf("Cache-Control = %q, quería private, max-age=600", cc)
	}
	if csp := r.cabeceras.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") {
		t.Errorf("Content-Security-Policy = %q", csp)
	}

	// PUT con la candidata: se guarda sin volver a descargarla.
	cuerpo := fmt.Sprintf(`{"candidata":0,"busqueda":%q}`, respuesta.Busqueda)
	r = ent.pedir(peticion{metodo: http.MethodPut, ruta: "/api/radio/" + emisora.ID + "/logo",
		cuerpo: cuerpo, cookie: ent.id, xgb: true})
	if r.estado != http.StatusOK {
		t.Fatalf("PUT candidata: %d %q, quería 200", r.estado, r.cuerpo)
	}
	var puesta emisoras.Emisora
	if err := json.Unmarshal(r.cuerpo, &puesta); err != nil {
		t.Fatalf("la emisora no es JSON: %v (%q)", err, r.cuerpo)
	}
	if !puesta.LogoManual || puesta.Logo == "" {
		t.Fatalf("tras PUT: %+v", puesta)
	}

	r = ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/radio/" + emisora.ID + "/logo", cookie: ent.id})
	if r.estado != http.StatusOK || !bytes.Equal(r.cuerpo, png) {
		t.Fatalf("el logo puesto desde la candidata no se sirve: %d", r.estado)
	}
}

// TestLogoCandidatasFuenteCaidaDaAviso cubre que una fuente rota deja su aviso
// y no tumba la respuesta.
func TestLogoCandidatasFuenteCaidaDaAviso(t *testing.T) {
	ent, emisora, _, _ := prepararCandidatas(t)
	ent.rutas.catalogo = &catalogo.Cliente{Servidores: func() []string { return nil }}
	caido := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "caído", http.StatusInternalServerError)
	}))
	t.Cleanup(caido.Close)
	ent.rutas.wikidata = &logos.Wikidata{HTTP: caido.Client(), Base: caido.URL}

	respuesta := pedirCandidatas(t, ent, emisora.ID)
	if len(respuesta.Candidatas) == 0 {
		t.Fatal("las fuentes caídas tumbaron también a la web")
	}
	if !algúnAviso(respuesta.Avisos, "catalogo:") {
		t.Errorf("avisos = %v, falta el del catálogo", respuesta.Avisos)
	}
	if !algúnAviso(respuesta.Avisos, "wikidata:") {
		t.Errorf("avisos = %v, falta el de Wikidata", respuesta.Avisos)
	}
}

// algúnAviso dice si algún aviso empieza por el prefijo dado.
func algúnAviso(avisos []string, prefijo string) bool {
	for _, aviso := range avisos {
		if strings.HasPrefix(aviso, prefijo) {
			return true
		}
	}
	return false
}

// TestLogoCandidatasCaducadaUOtraBusqueda cubre los 404 de una búsqueda que no
// es la guardada o que ya caducó, tanto al servir como al poner.
func TestLogoCandidatasCaducadaUOtraBusqueda(t *testing.T) {
	ent, emisora, _, _ := prepararCandidatas(t)
	respuesta := pedirCandidatas(t, ent, emisora.ID)
	miniatura := respuesta.Candidatas[0].Miniatura

	r := ent.pedir(peticion{metodo: http.MethodGet,
		ruta: "/api/radio/" + emisora.ID + "/logo/candidata/0?b=otra", cookie: ent.id})
	comprobarError(t, r, http.StatusNotFound, mensajeBusquedaCaducada)

	ent.rutas.candidatasMu.Lock()
	guardada := ent.rutas.candidatas[emisora.ID]
	guardada.hasta = time.Now().Add(-time.Minute)
	ent.rutas.candidatas[emisora.ID] = guardada
	ent.rutas.candidatasMu.Unlock()

	r = ent.pedir(peticion{metodo: http.MethodGet, ruta: miniatura, cookie: ent.id})
	comprobarError(t, r, http.StatusNotFound, mensajeBusquedaCaducada)

	cuerpo := fmt.Sprintf(`{"candidata":0,"busqueda":%q}`, respuesta.Busqueda)
	r = ent.pedir(peticion{metodo: http.MethodPut, ruta: "/api/radio/" + emisora.ID + "/logo",
		cuerpo: cuerpo, cookie: ent.id, xgb: true})
	comprobarError(t, r, http.StatusNotFound, mensajeBusquedaCaducada)
}

// TestLogoCandidatasSinSesion cubre que las rutas nuevas exigen sesión.
func TestLogoCandidatasSinSesion(t *testing.T) {
	ent, emisora, _, _ := prepararCandidatas(t)
	casos := []peticion{
		{metodo: http.MethodGet, ruta: "/api/radio/" + emisora.ID + "/logo/candidatas"},
		{metodo: http.MethodGet, ruta: "/api/radio/" + emisora.ID + "/logo/candidata/0?b=x"},
		{metodo: http.MethodPut, ruta: "/api/radio/" + emisora.ID + "/logo",
			cuerpo: `{"candidata":0,"busqueda":"x"}`, xgb: true},
	}
	for _, p := range casos {
		r := ent.pedir(p)
		if r.estado != http.StatusUnauthorized {
			t.Errorf("%s %s sin sesión: %d, quería 401", p.metodo, p.ruta, r.estado)
		}
	}
}

// TestLogoCandidatasEmisoraNoEsta cubre el 404 de una emisora que no existe.
func TestLogoCandidatasEmisoraNoEsta(t *testing.T) {
	ent, _, _, _ := prepararCandidatas(t)
	r := ent.pedir(peticion{metodo: http.MethodGet,
		ruta: "/api/radio/000000000000/logo/candidatas", cookie: ent.id})
	comprobarError(t, r, http.StatusNotFound, mensajeEmisoraNoEsta)
}

// TestQuitarEmisoraOlvidaCandidatas cubre que quitar la emisora borra su
// búsqueda guardada.
func TestQuitarEmisoraOlvidaCandidatas(t *testing.T) {
	ent, emisora, _, _ := prepararCandidatas(t)
	pedirCandidatas(t, ent, emisora.ID)

	ent.rutas.candidatasMu.Lock()
	_, estaba := ent.rutas.candidatas[emisora.ID]
	ent.rutas.candidatasMu.Unlock()
	if !estaba {
		t.Fatal("la búsqueda no se guardó")
	}

	r := ent.pedir(peticion{metodo: http.MethodDelete,
		ruta: "/api/radio/emisoras/" + emisora.ID, cookie: ent.id, xgb: true})
	if r.estado != http.StatusNoContent {
		t.Fatalf("quitar emisora: %d %q, quería 204", r.estado, r.cuerpo)
	}

	ent.rutas.candidatasMu.Lock()
	_, sigue := ent.rutas.candidatas[emisora.ID]
	ent.rutas.candidatasMu.Unlock()
	if sigue {
		t.Error("la búsqueda de la emisora quitada no se borró")
	}
}

// TestGuardarBusquedaLimpiaCaducadasYNoDejaHuerfanas cubre que guardar barre
// las caducadas y que una búsqueda que termina tras quitar la emisora no deja
// su entrada huérfana.
func TestGuardarBusquedaLimpiaCaducadasYNoDejaHuerfanas(t *testing.T) {
	ent, emisora, _, _ := prepararCandidatas(t)
	otra, err := ent.rutas.emisoras.Crear(emisoras.Nueva{
		URL: "http://otra.example/stream", Nombre: "Otra"})
	if err != nil {
		t.Fatalf("creando la segunda emisora: %v", err)
	}

	ent.rutas.guardarBusqueda(emisora.ID, busquedaLogos{
		id: "caducada", hasta: time.Now().Add(-time.Minute)})
	ent.rutas.guardarBusqueda(otra.ID, busquedaLogos{
		id: "viva", hasta: time.Now().Add(time.Hour)})
	if _, ok := ent.rutas.busquedaDe(otra.ID, "viva"); !ok {
		t.Fatal("la búsqueda válida no se guardó")
	}

	// Se quita la emisora y la búsqueda en vuelo termina después: no debe
	// resucitar su entrada.
	if _, err := ent.rutas.emisoras.Quitar(otra.ID); err != nil {
		t.Fatalf("quitando la segunda emisora: %v", err)
	}
	ent.rutas.guardarBusqueda(otra.ID, busquedaLogos{
		id: "tarde", hasta: time.Now().Add(time.Hour)})

	ent.rutas.candidatasMu.Lock()
	_, caducada := ent.rutas.candidatas[emisora.ID]
	_, huerfana := ent.rutas.candidatas[otra.ID]
	ent.rutas.candidatasMu.Unlock()
	if caducada {
		t.Error("la búsqueda caducada no se barrió al guardar otra")
	}
	if huerfana {
		t.Error("la búsqueda de una emisora ya quitada dejó una entrada huérfana")
	}
}

// TestReunirDireccionesNoPierdeAvisosAlTope cubre que llegar a topeDirecciones
// no descarta los avisos de las fuentes que quedan por revisar.
func TestReunirDireccionesNoPierdeAvisosAlTope(t *testing.T) {
	urls := make([]string, 0, topeDirecciones+5)
	for i := 0; i < topeDirecciones+5; i++ {
		urls = append(urls, fmt.Sprintf("http://e.example/%d.png", i))
	}
	direcciones, avisos := reunirDirecciones(context.Background(), []fuenteDirecciones{
		{"web", func(context.Context) ([]string, error) { return urls, nil }},
		{"catalogo", func(context.Context) ([]string, error) { return nil, errors.New("caído") }},
		{"wikidata", func(context.Context) ([]string, error) { return nil, errors.New("sin respuesta") }},
	})
	if len(direcciones) != topeDirecciones {
		t.Errorf("direcciones = %d, quería %d", len(direcciones), topeDirecciones)
	}
	if !algúnAviso(avisos, "catalogo:") || !algúnAviso(avisos, "wikidata:") {
		t.Errorf("avisos = %v, se perdieron al llegar al tope", avisos)
	}
}

// TestDireccionesWikidataUsaEntidadesDeWikipedia cubre que los P154 de las
// entidades que encuentra Wikipedia se suman a la búsqueda de Wikidata.
func TestDireccionesWikidataUsaEntidadesDeWikipedia(t *testing.T) {
	ent := nuevoEntorno(t, true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("action") {
		case "wbgetentities":
			if got := r.URL.Query().Get("ids"); got != "Q10" {
				t.Errorf("ids = %q, quería Q10", got)
			}
			io.WriteString(w, `{"entities":{"Q10":{"claims":{"P154":[{"mainsnak":{"datavalue":{"value":"Desde Wikipedia.png"}}}]}}}}`)
		case "wbsearchentities":
			io.WriteString(w, `{"search":[]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	ent.rutas.wikidata = &logos.Wikidata{HTTP: srv.Client(), Base: srv.URL}

	wikipediaLista := make(chan resultadoWikipedia, 1)
	wikipediaLista <- resultadoWikipedia{entidades: []string{"Q10"}}
	direcciones, err := ent.rutas.direccionesWikidata(context.Background(), "Radio Falsa", wikipediaLista)
	if err != nil {
		t.Fatalf("direccionesWikidata: %v", err)
	}
	quiero := "https://commons.wikimedia.org/wiki/Special:FilePath/Desde_Wikipedia.png?width=512"
	if len(direcciones) != 1 || direcciones[0] != quiero {
		t.Fatalf("direcciones = %v, quería %q", direcciones, quiero)
	}
}

// TestReunirDireccionesRepartePorTurnos cubre que el tope se reparte una URL
// de cada fuente por vuelta.
func TestReunirDireccionesRepartePorTurnos(t *testing.T) {
	lista := func(nombre string) []string {
		urls := make([]string, 0, 30)
		for i := 0; i < 30; i++ {
			urls = append(urls, fmt.Sprintf("http://%s.example/%d.png", nombre, i))
		}
		return urls
	}
	fuentes := []fuenteDirecciones{
		{"web", func(context.Context) ([]string, error) { return lista("web"), nil }},
		{"catalogo", func(context.Context) ([]string, error) { return lista("cat"), nil }},
		{"wikipedia", func(context.Context) ([]string, error) { return lista("wiki"), nil }},
	}

	direcciones, _ := reunirDirecciones(context.Background(), fuentes)
	if len(direcciones) != topeDirecciones {
		t.Fatalf("direcciones = %d, quería %d", len(direcciones), topeDirecciones)
	}
	quiero := []struct {
		origen string
		indice int
	}{
		{"web", 0}, {"catalogo", 0}, {"wikipedia", 0},
		{"web", 1}, {"catalogo", 1}, {"wikipedia", 1},
		{"web", 2}, {"catalogo", 2}, {"wikipedia", 2},
	}
	for i, esperado := range quiero {
		got := direcciones[i]
		url := fmt.Sprintf("http://%s.example/%d.png", prefijoDeOrigen(esperado.origen), esperado.indice)
		if got.origen != esperado.origen || got.url != url {
			t.Errorf("dirección %d = %+v, quería %s %s", i, got, esperado.origen, url)
		}
	}
}

// prefijoDeOrigen traduce el nombre de la fuente a su host de prueba.
func prefijoDeOrigen(origen string) string {
	if origen == "catalogo" {
		return "cat"
	}
	if origen == "wikipedia" {
		return "wiki"
	}
	return origen
}

// TestLogoCandidatasDescartaMenoresDe32 cubre que se descartan las imágenes
// menores de 32x32 y se conservan los SVG.
func TestLogoCandidatasDescartaMenoresDe32(t *testing.T) {
	ent := nuevoEntorno(t, true)
	pequena := pngDeLado(t, 31)
	grande := pngDeLado(t, 32)
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="8" height="8"></svg>`)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/pequena.png":
			w.Write(pequena)
		case "/grande.png":
			w.Write(grande)
		case "/logo.svg":
			w.Header().Set("Content-Type", "image/svg+xml")
			w.Write(svg)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	ent.rutas.busqueda.HTTP = srv.Client()

	medidas := ent.rutas.medirCandidatas(context.Background(), []direccionLogo{
		{url: srv.URL + "/pequena.png", origen: "web"},
		{url: srv.URL + "/grande.png", origen: "web"},
		{url: srv.URL + "/logo.svg", origen: "web"},
	}, nil)
	if len(medidas) != 2 {
		t.Fatalf("medidas = %d, quería 2 (SVG y 32x32)", len(medidas))
	}
	if medidas[0].logo.Tipo != "image/svg+xml" {
		t.Errorf("la primera = %+v, quería el SVG por su nota máxima", medidas[0].logo)
	}
	if medidas[1].logo.Ancho != 32 || medidas[1].logo.Alto != 32 {
		t.Errorf("la segunda = %dx%d, quería 32x32", medidas[1].logo.Ancho, medidas[1].logo.Alto)
	}
}

// TestMedirCandidatasDescartaJPEGDeWikipedia cubre que las fotos JPEG de
// Wikipedia no llegan a la lista, pero las de otras fuentes sí.
func TestMedirCandidatasDescartaJPEGDeWikipedia(t *testing.T) {
	ent := nuevoEntorno(t, true)
	foto := imagenJPEG(t)
	logo := pngDeLado(t, 64)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/wiki/foto.jpg", "/web/foto.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			w.Write(foto)
		case "/wiki/logo.png":
			w.Header().Set("Content-Type", "image/png")
			w.Write(logo)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	ent.rutas.busqueda.HTTP = srv.Client()

	medidas := ent.rutas.medirCandidatas(context.Background(), []direccionLogo{
		{url: srv.URL + "/wiki/foto.jpg", origen: "wikipedia"},
		{url: srv.URL + "/wiki/logo.png", origen: "wikipedia"},
		{url: srv.URL + "/web/foto.jpg", origen: "web"},
	}, nil)
	if len(medidas) != 2 {
		t.Fatalf("medidas = %d, quería 2 (sin el JPEG de Wikipedia)", len(medidas))
	}
	for _, medida := range medidas {
		switch medida.origen {
		case "wikipedia":
			if medida.logo.Tipo != "image/png" {
				t.Errorf("de Wikipedia quedó un %s, quería solo el PNG", medida.logo.Tipo)
			}
		case "web":
			if medida.logo.Tipo != "image/jpeg" {
				t.Errorf("de web quedó un %s, quería el JPEG", medida.logo.Tipo)
			}
		}
	}
}

// TestMedirCandidatasPoneDelanteElNombre cubre que primero van las candidatas
// cuyo fichero contiene el nombre, ordenadas por nota, y después el resto.
func TestMedirCandidatasPoneDelanteElNombre(t *testing.T) {
	ent := nuevoEntorno(t, true)
	imagenes := map[string][]byte{
		"/Otra_64.png":       pngDeLado(t, 64),
		"/Cadena_SER_48.png": pngDeLado(t, 48),
		"/otra_60.png":       pngDeLado(t, 60),
		"/cadena_ser_32.png": pngDeLado(t, 32),
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		datos, ok := imagenes[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(datos)
	}))
	t.Cleanup(srv.Close)
	ent.rutas.busqueda.HTTP = srv.Client()

	medidas := ent.rutas.medirCandidatas(context.Background(), []direccionLogo{
		{url: srv.URL + "/Otra_64.png", origen: "web"},
		{url: srv.URL + "/Cadena_SER_48.png", origen: "web"},
		{url: srv.URL + "/otra_60.png", origen: "web"},
		{url: srv.URL + "/cadena_ser_32.png", origen: "web"},
	}, logos.VariantesNombre("Cadena SER"))

	quiero := []int{48, 32, 64, 60}
	if len(medidas) != len(quiero) {
		t.Fatalf("medidas = %d, quería %d", len(medidas), len(quiero))
	}
	for i, lado := range quiero {
		if medidas[i].logo.Ancho != lado {
			t.Errorf("candidata %d = %d px, quería %d (primero las del nombre y por nota)",
				i, medidas[i].logo.Ancho, lado)
		}
	}
}

// TestMedirCandidatasPriorizaCoincidenciaMasLarga cubre que manda la longitud
// de la coincidencia: Radio Clásica va antes que Logo RNE, que no llega al
// mínimo, e Internet radio no casa.
func TestMedirCandidatasPriorizaCoincidenciaMasLarga(t *testing.T) {
	ent := nuevoEntorno(t, true)
	svg := func(color string) []byte {
		return []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100">` +
			`<rect width="100" height="100" fill="` + color + `"/></svg>`)
	}
	imagenes := map[string][]byte{
		"/Radio_Clásica_2026.svg":      svg("red"),
		"/Radio_Cl%C3%A1sica_2026.svg": svg("red"),
		"/Logo_RNE.svg":                svg("blue"),
		"/Internet_radio.svg":          svg("green"),
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		datos, ok := imagenes[r.URL.Path]
		if !ok {
			datos, ok = imagenes[r.URL.EscapedPath()]
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Write(datos)
	}))
	t.Cleanup(srv.Close)
	ent.rutas.busqueda.HTTP = srv.Client()

	medidas := ent.rutas.medirCandidatas(context.Background(), []direccionLogo{
		{url: srv.URL + "/Logo_RNE.svg", origen: "wikipedia"},
		{url: srv.URL + "/Internet_radio.svg", origen: "wikipedia"},
		{url: srv.URL + "/Radio_Cl%C3%A1sica_2026.svg", origen: "wikipedia"},
	}, logos.VariantesNombre("RNE - Radio Clásica"))

	quiero := []string{"/Radio_Cl", "/Logo_RNE.svg", "/Internet_radio.svg"}
	if len(medidas) != len(quiero) {
		t.Fatalf("medidas = %d, quería %d", len(medidas), len(quiero))
	}
	for i, trozo := range quiero {
		if !strings.Contains(medidas[i].url, trozo) {
			t.Errorf("candidata %d = %q, quería que contuviera %q", i, medidas[i].url, trozo)
		}
	}
	if medidas[0].coincidencia != 12 {
		t.Errorf("coincidencia de Radio Clásica = %d, quería 12", medidas[0].coincidencia)
	}
	if medidas[1].coincidencia != 0 || medidas[2].coincidencia != 0 {
		t.Errorf("Logo RNE e Internet radio no deberían casar: %d, %d",
			medidas[1].coincidencia, medidas[2].coincidencia)
	}
}

// TestLogoCandidatasMejoresYRespetanTope cubre que con más imágenes distintas
// que el tope salen solo las mejores, ordenadas por nota, y que no se descargan
// más direcciones que topeDirecciones. Las de menos de 32 px se descartan.
func TestLogoCandidatasMejoresYRespetanTope(t *testing.T) {
	ent := nuevoEntorno(t, true)
	const total = 60
	imagenes := make(map[string][]byte, total)
	for lado := 1; lado <= total; lado++ {
		imagenes[fmt.Sprintf("/img/%d.png", lado)] = pngDeLado(t, lado)
	}

	var pedidas int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/web":
			w.Header().Set("Content-Type", "text/html")
			var html strings.Builder
			for lado := total; lado >= 1; lado-- {
				fmt.Fprintf(&html, `<link rel="icon" sizes="%dx%d" href="/img/%d.png">`, lado, lado, lado)
			}
			io.WriteString(w, html.String())
		case strings.HasPrefix(r.URL.Path, "/img/"):
			atomic.AddInt32(&pedidas, 1)
			datos, ok := imagenes[r.URL.Path]
			if !ok {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "image/png")
			w.Write(datos)
		case r.URL.Path == "/json/stations/search":
			io.WriteString(w, `[]`)
		case r.URL.Path == "/es/w/api.php" || r.URL.Path == "/en/w/api.php":
			io.WriteString(w, `{"query":{"pages":{}}}`)
		case r.URL.Path == "/w/api.php":
			io.WriteString(w, `{"search":[]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	ent.rutas.busqueda.HTTP = srv.Client()
	ent.rutas.catalogo = &catalogo.Cliente{
		HTTP:       srv.Client(),
		Servidores: func() []string { return []string{srv.URL} },
	}
	ent.rutas.wikidata = &logos.Wikidata{HTTP: srv.Client(), Base: srv.URL}
	ent.rutas.wikipedia = &logos.Wikipedia{HTTP: srv.Client(), Base: srv.URL}
	emisora, err := ent.rutas.emisoras.Crear(emisoras.Nueva{
		Nombre: "Radio Falsa", URL: "http://radio.example/stream", Web: srv.URL + "/web"})
	if err != nil {
		t.Fatalf("creando la emisora: %v", err)
	}

	respuesta := pedirCandidatas(t, ent, emisora.ID)
	if len(respuesta.Candidatas) != topeCandidatas {
		t.Fatalf("candidatas = %d, quería %d", len(respuesta.Candidatas), topeCandidatas)
	}
	if got := atomic.LoadInt32(&pedidas); got != topeDirecciones {
		t.Errorf("direcciones descargadas = %d, quería %d", got, topeDirecciones)
	}
	for i, candidata := range respuesta.Candidatas {
		quiero := total - i
		if candidata.Ancho != quiero || candidata.Alto != quiero {
			t.Errorf("candidata %d = %dx%d, quería %dx%d en orden de nota",
				i, candidata.Ancho, candidata.Alto, quiero, quiero)
		}
	}
}

// TestRaicesWeb cubre la raíz del host y la del dominio sin prefijos.
func TestRaicesWeb(t *testing.T) {
	casos := []struct {
		web    string
		quiero []string
	}{
		{
			"https://play.cadena.es/programa",
			[]string{"https://play.cadena.es/", "https://cadena.es/"},
		},
		{
			"https://www.cadena.es/",
			[]string{"https://cadena.es/"},
		},
		{
			"https://www.cadena.es",
			[]string{"https://cadena.es/"},
		},
		{
			"https://cadena.es/programa",
			[]string{"https://cadena.es/"},
		},
		{
			"https://www.play.cadena.es/x",
			[]string{"https://www.play.cadena.es/", "https://cadena.es/"},
		},
		{"https://cadena.es", nil},
		{"no es una url", nil},
	}
	for _, caso := range casos {
		got := raicesWeb(caso.web)
		if !reflect.DeepEqual(got, caso.quiero) {
			t.Errorf("raicesWeb(%q) = %v, quería %v", caso.web, got, caso.quiero)
		}
	}
}

// TestEsSubdominio cubre que las IP no cuentan como subdominio.
func TestEsSubdominio(t *testing.T) {
	casos := []struct {
		host   string
		quiero bool
	}{
		{"play.cadena.es", true},
		{"www.cadena.es", true},
		{"cadena.es", false},
		{"127.0.0.1", false},
		{"localhost", false},
	}
	for _, caso := range casos {
		if got := esSubdominio(caso.host); got != caso.quiero {
			t.Errorf("esSubdominio(%q) = %v, quería %v", caso.host, got, caso.quiero)
		}
	}
}

// TestDireccionesCatalogoVariantesYLimite cubre que se prueba cada variante con
// el límite de 30 y se juntan sus favicons no vacíos.
func TestDireccionesCatalogoVariantesYLimite(t *testing.T) {
	ent := nuevoEntorno(t, true)
	var nombres []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/json/stations/search" {
			http.NotFound(w, r)
			return
		}
		if got := r.URL.Query().Get("limit"); got != strconv.Itoa(limiteCatalogo) {
			t.Errorf("limit = %q, quería %d", got, limiteCatalogo)
		}
		nombre := r.URL.Query().Get("name")
		nombres = append(nombres, nombre)
		switch nombre {
		case "Cadena SER España":
			io.WriteString(w, `[{"stationuuid":"a","name":"A","url":"http://a","favicon":"http://x/a.png"}]`)
		case "Cadena SER":
			io.WriteString(w, `[{"stationuuid":"b","name":"B","url":"http://b","favicon":"http://x/b.png"},`+
				`{"stationuuid":"c","name":"C","url":"http://c","favicon":""}]`)
		default:
			io.WriteString(w, `[]`)
		}
	}))
	t.Cleanup(srv.Close)
	ent.rutas.catalogo = &catalogo.Cliente{
		HTTP:       srv.Client(),
		Servidores: func() []string { return []string{srv.URL} },
	}

	direcciones, err := ent.rutas.direccionesCatalogo(context.Background(), "Cadena SER España")
	if err != nil {
		t.Fatalf("direccionesCatalogo: %v", err)
	}
	quiero := []string{"http://x/a.png", "http://x/b.png"}
	if !reflect.DeepEqual(direcciones, quiero) {
		t.Errorf("direcciones = %v, quería %v", direcciones, quiero)
	}
	quieroNombres := []string{"Cadena SER España", "Cadena SER"}
	if !reflect.DeepEqual(nombres, quieroNombres) {
		t.Errorf("búsquedas = %v, quería %v", nombres, quieroNombres)
	}
}

// TestBuscarWikipediaVariantes cubre que se prueban las variantes y se juntan
// sus imágenes y entidades sin repetir.
func TestBuscarWikipediaVariantes(t *testing.T) {
	ent := nuevoEntorno(t, true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/es/w/api.php" && r.URL.Path != "/en/w/api.php" {
			http.NotFound(w, r)
			return
		}
		switch r.URL.Query().Get("gsrsearch") {
		case "Cadena SER España radio":
			io.WriteString(w, `{"query":{"pages":{"1":{"original":{"source":"https://x/cadena_ser_espana.png"},`+
				`"pageprops":{"wikibase_item":"Q1"}}}}}`)
		case "Cadena SER radio":
			io.WriteString(w, `{"query":{"pages":{"2":{"original":{"source":"https://x/cadena_ser.png"},`+
				`"pageprops":{"wikibase_item":"Q2"}}}}}`)
		default:
			t.Errorf("gsrsearch inesperado: %q", r.URL.Query().Get("gsrsearch"))
			io.WriteString(w, `{"query":{"pages":{}}}`)
		}
	}))
	t.Cleanup(srv.Close)
	ent.rutas.wikipedia = &logos.Wikipedia{HTTP: srv.Client(), Base: srv.URL}

	resultado := ent.rutas.buscarWikipedia(context.Background(), "Cadena SER España")
	if resultado.err != nil {
		t.Fatalf("buscarWikipedia: %v", resultado.err)
	}
	quieroDirecciones := []string{"https://x/cadena_ser_espana.png", "https://x/cadena_ser.png"}
	if !reflect.DeepEqual(resultado.direcciones, quieroDirecciones) {
		t.Errorf("direcciones = %v, quería %v", resultado.direcciones, quieroDirecciones)
	}
	quieroEntidades := []string{"Q1", "Q2"}
	if !reflect.DeepEqual(resultado.entidades, quieroEntidades) {
		t.Errorf("entidades = %v, quería %v", resultado.entidades, quieroEntidades)
	}
}

// TestWikidataNoEsperaAWikipedia cubre que una Wikipedia que no responde no
// deja sin resultados a Wikidata.
func TestWikidataNoEsperaAWikipedia(t *testing.T) {
	ent := nuevoEntorno(t, true)
	png := pngDeLado(t, 64)

	rapido := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("action") {
		case "wbsearchentities":
			io.WriteString(w, `{"search":[{"id":"Q1"}]}`)
		case "wbgetentities":
			io.WriteString(w, `{"entities":{"Q1":{"claims":{"P154":[{"mainsnak":{"datavalue":{"value":"Logo.png"}}}]}}}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(rapido.Close)

	lenta := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	t.Cleanup(lenta.Close)

	base := rapido.Client().Transport
	if base == nil {
		base = http.DefaultTransport
	}
	var peticiones int32
	ent.rutas.busqueda.HTTP = &http.Client{Transport: &transporteCommons{
		base:       base,
		datos:      png,
		peticiones: &peticiones,
	}}
	ent.rutas.catalogo = &catalogo.Cliente{Servidores: func() []string { return nil }}
	ent.rutas.wikidata = &logos.Wikidata{HTTP: rapido.Client(), Base: rapido.URL}
	ent.rutas.wikipedia = &logos.Wikipedia{
		HTTP: &http.Client{Timeout: 50 * time.Millisecond},
		Base: lenta.URL,
	}

	emisora, err := ent.rutas.emisoras.Crear(emisoras.Nueva{
		Nombre: "Radio Falsa", URL: "http://radio.example/stream"})
	if err != nil {
		t.Fatalf("creando la emisora: %v", err)
	}

	inicio := time.Now()
	respuesta := pedirCandidatas(t, ent, emisora.ID)
	if duracion := time.Since(inicio); duracion > 2*time.Second {
		t.Errorf("la búsqueda tardó %v: Wikidata esperó a Wikipedia", duracion)
	}
	if len(respuesta.Candidatas) == 0 {
		t.Fatal("Wikidata no dio ninguna candidata")
	}
	if respuesta.Candidatas[0].Origen != "wikidata" {
		t.Errorf("origen = %q, quería wikidata", respuesta.Candidatas[0].Origen)
	}
	if !strings.Contains(respuesta.Candidatas[0].URL, "commons.wikimedia.org") {
		t.Errorf("URL = %q, quería una de Commons", respuesta.Candidatas[0].URL)
	}
	if !algúnAviso(respuesta.Avisos, "wikipedia:") {
		t.Errorf("avisos = %v, falta el de Wikipedia", respuesta.Avisos)
	}
}
