package caratulas

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	pngpkg "image/png"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/ajustes"
	"lauds/modules/lauds/servidor/musicbrainz"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/sesiones"
	"lauds/modules/lauds/servidor/web"
)

// catalogoCaratulas es un MusicBrainz falso para la búsqueda de carátulas.
// errEdiciones fuerza el fallo de la búsqueda; porMBID permite una portada
// distinta por edición (si falta, vale `portada`).
type catalogoCaratulas struct {
	ediciones    []musicbrainz.EdicionMB
	portada      []byte
	porMBID      map[string][]byte
	errEdiciones error
	// bloquea deja BuscarEdiciones colgado hasta que se agote el contexto.
	bloquea bool
}

func (c *catalogoCaratulas) BuscarEdiciones(ctx context.Context, _, _ string) ([]musicbrainz.EdicionMB, error) {
	if c.bloquea {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return c.ediciones, c.errEdiciones
}

func (c *catalogoCaratulas) Portada(_ context.Context, rgmbid string, _ int) ([]byte, string, error) {
	if datos, hay := c.porMBID[rgmbid]; hay {
		return datos, "image/png", nil
	}
	if c.portada == nil {
		return nil, "", musicbrainz.ErrSinPortada
	}
	return c.portada, "image/png", nil
}

// sinRed es un transporte que falla al momento: las pruebas no tocan la red.
type sinRed struct{}

func (sinRed) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("sin red")
}

// transporteRedirigido manda cualquier petición al host del servidor falso.
type transporteRedirigido struct{ host string }

func (t transporteRedirigido) RoundTrip(req *http.Request) (*http.Response, error) {
	copia := req.Clone(req.Context())
	copia.URL.Scheme = "http"
	copia.URL.Host = t.host
	copia.Host = t.host
	return http.DefaultTransport.RoundTrip(copia)
}

func imagenPNG(t *testing.T, lado int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := pngpkg.Encode(&b, image.NewRGBA(image.Rect(0, 0, lado, lado))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// clienteFalso dirige todas las peticiones al servidor de pruebas.
func clienteFalso(srv *httptest.Server) *http.Client {
	return &http.Client{Transport: transporteRedirigido{host: strings.TrimPrefix(srv.URL, "http://")}, Timeout: time.Second}
}

// entorno reúne las rutas, el enrutador real y una sesión con servidor Plex,
// todo sobre carpetas temporales.
type entorno struct {
	t        *testing.T
	rutas    *Rutas
	router   *web.Enrutador
	ajustes  *ajustes.Almacen
	sesiones *sesiones.Almacen
	id       string
}

func nuevoEntorno(t *testing.T, soulseekActivo, edicionActivo bool) *entorno {
	t.Helper()
	anterior := log.Writer()
	log.SetOutput(io.Discard)
	t.Cleanup(func() { log.SetOutput(anterior) })
	dir := t.TempDir()

	almacenSesiones := sesiones.Cargar(filepath.Join(dir, "sessions.json"))
	almacenAjustes := ajustes.NuevoAlmacen(filepath.Join(dir, "ajustes.json"), ajustes.Ajustes{
		SoulseekActivo: soulseekActivo, EdicionActivo: edicionActivo,
	})
	rutas := Nuevo(Dependencias{
		CarpetaDatos: filepath.Join(dir, "datos"),
		Sesiones:     almacenSesiones,
		Ajustes:      almacenAjustes.Leer,
	})
	rutas.httpCliente = &http.Client{Transport: sinRed{}, Timeout: time.Second}

	s := almacenSesiones.Asegurar(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	almacenSesiones.Actualizar(s.ID, func(x *sesiones.Sesion) {
		x.Server = &plex.Servidor{BaseURI: "http://plex.local", Token: "TOKEN", MachineID: "maquina"}
	})
	router := web.NuevoEnrutador()
	rutas.Registrar(router)
	return &entorno{t: t, rutas: rutas, router: router, ajustes: almacenAjustes, sesiones: almacenSesiones, id: s.ID}
}

// peticion describe qué se pide en una prueba.
type peticion struct {
	metodo string
	ruta   string
	sinSes bool
}

// respuesta es lo que se lee de una respuesta atendida.
type respuesta struct {
	estado int
	cuerpo []byte
}

func (e *entorno) pedir(p peticion) respuesta {
	e.t.Helper()
	req := httptest.NewRequest(p.metodo, p.ruta, nil)
	req.Header.Set("X-GB", "1")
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
	return respuesta{estado: rr.Code, cuerpo: datos}
}

func (r respuesta) esperarError(t *testing.T, estado int, mensaje string) {
	t.Helper()
	if r.estado != estado {
		t.Fatalf("estado = %d (%s), se esperaba %d", r.estado, r.cuerpo, estado)
	}
	var m map[string]any
	if err := json.Unmarshal(r.cuerpo, &m); err != nil {
		t.Fatalf("la respuesta no es un objeto: %v (%s)", err, r.cuerpo)
	}
	if got, _ := m["error"].(string); got != mensaje {
		t.Fatalf("error = %q, se esperaba %q", got, mensaje)
	}
}

// leerCaratulas descodifica la respuesta de la búsqueda multifuente.
func leerCaratulas(t *testing.T, r respuesta) RespuestaCaratulas {
	t.Helper()
	var resp RespuestaCaratulas
	if err := json.Unmarshal(r.cuerpo, &resp); err != nil {
		t.Fatalf("la respuesta no es un objeto: %v (%s)", err, r.cuerpo)
	}
	return resp
}

// servidorVacio deja iTunes y Deezer respondiendo sin resultados.
func servidorVacio(t *testing.T, e *entorno) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/search", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, `{"results":[]}`) })
	mux.HandleFunc("/deezer", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, `{"data":[]}`) })
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	e.rutas.itunesBase = "https://itunes.apple.com/search"
	e.rutas.deezerBase = "https://api.deezer.com/deezer"
	e.rutas.httpCliente = clienteFalso(srv)
}

func TestURLItunesValida(t *testing.T) {
	buenas := []string{
		"https://is1-ssl.mzstatic.com/image/thumb/x/1400x1400bb.jpg",
		"https://a.b.mzstatic.com/x.png",
	}
	for _, texto := range buenas {
		if !URLItunesValida(texto) {
			t.Errorf("%q debía valer", texto)
		}
	}
	malas := []string{
		"http://is1-ssl.mzstatic.com/x.jpg",
		"https://mzstatic.com/x.jpg",
		"https://mzstatic.com.evil.com/x.jpg",
		"https://evil.com/?u=mzstatic.com",
		"file:///etc/passwd",
		"",
	}
	for _, texto := range malas {
		if URLItunesValida(texto) {
			t.Errorf("%q no debía valer", texto)
		}
	}
	if got := reescribirItunes("https://is1-ssl.mzstatic.com/x/100x100bb.jpg"); got != "https://is1-ssl.mzstatic.com/x/1400x1400bb.jpg" {
		t.Errorf("reescribirItunes = %q", got)
	}
}

func TestURLDeezerValida(t *testing.T) {
	buenas := []string{
		"https://cdns-images.dzcdn.net/images/cover/ab/1000x1000-000000-80-0-0.jpg",
		"https://e-cdns-images.dzcdn.net/images/cover/ab/500x500-000000-80-0-0.jpg",
	}
	for _, texto := range buenas {
		if !URLDeezerValida(texto) {
			t.Errorf("%q debía valer", texto)
		}
	}
	malas := []string{
		"http://cdns-images.dzcdn.net/x.jpg",
		"https://dzcdn.net.evil.com/x.jpg",
		"https://evil.com/?u=dzcdn.net",
		"https://cdns-images.dzcdn.net.evil.com/x.jpg",
		"file:///etc/passwd",
		"",
	}
	for _, texto := range malas {
		if URLDeezerValida(texto) {
			t.Errorf("%q no debía valer", texto)
		}
	}
}

func TestCaratulasGuarda(t *testing.T) {
	apagado := nuevoEntorno(t, false, false)
	apagado.pedir(peticion{metodo: http.MethodGet, ruta: "/api/caratulas?artista=Pixies&disco=Doolittle"}).
		esperarError(t, http.StatusConflict, mensajeApagado)

	for _, caso := range []struct {
		nombre            string
		soulseek, edicion bool
	}{
		{"soulseek", true, false},
		{"edicion", false, true},
	} {
		e := nuevoEntorno(t, caso.soulseek, caso.edicion)
		e.rutas.catalogo = &catalogoCaratulas{}
		servidorVacio(t, e)
		r := e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/caratulas?artista=Pixies&disco=Doolittle"})
		if r.estado != http.StatusOK {
			t.Fatalf("%s: GET caratulas = %d %s", caso.nombre, r.estado, r.cuerpo)
		}
	}
}

func TestBajar(t *testing.T) {
	e := nuevoEntorno(t, true, false)
	png := imagenPNG(t, 32)
	e.rutas.catalogo = &catalogoCaratulas{portada: png}

	datos, tipo, err := e.rutas.Bajar(context.Background(), Eleccion{Origen: "musicbrainz", RGMBID: "11111111-1111-1111-1111-111111111111"})
	if err != nil || !bytes.Equal(datos, png) || tipo != "image/png" {
		t.Fatalf("musicbrainz: %v, %d bytes", err, len(datos))
	}
	for _, c := range []Eleccion{
		{Origen: "musicbrainz", RGMBID: "nope"},
		{Origen: "itunes", URL: "https://evil.com/x.jpg"},
		{Origen: "deezer", URL: "https://evil.com/x.jpg"},
		{Origen: "nope", URL: "https://is1-ssl.mzstatic.com/x.jpg"},
	} {
		if _, _, err := e.rutas.Bajar(context.Background(), c); err == nil {
			t.Errorf("%+v debía fallar", c)
		}
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/imagen", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write(bytes.Repeat([]byte("x"), 2048))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	e.rutas.httpCliente = clienteFalso(srv)
	for _, caso := range []struct {
		origen, url string
	}{
		{"itunes", "https://is1-ssl.mzstatic.com/imagen"},
		{"deezer", "https://cdns-images.dzcdn.net/imagen"},
	} {
		datos, tipo, err := e.rutas.Bajar(context.Background(), Eleccion{Origen: caso.origen, URL: caso.url})
		if err != nil || len(datos) != 2048 || tipo != "image/jpeg" {
			t.Fatalf("%s: %v, %d bytes", caso.origen, err, len(datos))
		}
	}
}

func TestCaratulasCandidatasDeMusicBrainz(t *testing.T) {
	e := nuevoEntorno(t, true, false)
	e.rutas.httpCliente = &http.Client{Transport: sinRed{}}
	png := imagenPNG(t, 64)
	e.rutas.catalogo = &catalogoCaratulas{
		ediciones: []musicbrainz.EdicionMB{{MBID: "aaaaaaaa-1111-1111-1111-111111111111", RGMBID: "11111111-1111-1111-1111-111111111111"}},
		portada:   png,
	}

	r := e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/caratulas?artista=Pixies&disco=Doolittle"})
	if r.estado != http.StatusOK {
		t.Fatalf("GET caratulas = %d %s", r.estado, r.cuerpo)
	}
	resp := leerCaratulas(t, r)
	if len(resp.Candidatas) != 1 {
		t.Fatalf("candidatas = %d, se esperaba 1", len(resp.Candidatas))
	}
	c := resp.Candidatas[0]
	if c.Origen != "musicbrainz" || c.RGMBID != "11111111-1111-1111-1111-111111111111" ||
		c.Ancho != 64 || c.Alto != 64 || !strings.Contains(c.Miniatura, "11111111-1111-1111-1111-111111111111") {
		t.Errorf("candidata = %+v", c)
	}

	e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/caratulas"}).
		esperarError(t, http.StatusBadRequest, mensajeBusquedaVacia)
}

func TestCaratulasCandidatasYProxyDeItunes(t *testing.T) {
	e := nuevoEntorno(t, true, false)
	png := imagenPNG(t, 80)
	imagen := "https://is1-ssl.mzstatic.com/imagen/thumb/1400x1400bb.jpg"
	mux := http.NewServeMux()
	mux.HandleFunc("/search", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"results":[{"artworkUrl100":"https://is1-ssl.mzstatic.com/imagen/thumb/100x100bb.jpg","artistName":"Pixies","collectionName":"Doolittle"}]}`)
	})
	mux.HandleFunc("/deezer", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"data":[]}`)
	})
	mux.HandleFunc("/imagen/thumb/1400x1400bb.jpg", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write(png)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	e.rutas.itunesBase = "https://itunes.apple.com/search"
	e.rutas.deezerBase = "https://api.deezer.com/deezer"
	e.rutas.httpCliente = clienteFalso(srv)

	r := e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/caratulas?artista=Pixies&disco=Doolittle"})
	if r.estado != http.StatusOK {
		t.Fatalf("GET caratulas = %d %s", r.estado, r.cuerpo)
	}
	resp := leerCaratulas(t, r)
	if len(resp.Candidatas) != 1 || resp.Candidatas[0].Origen != "itunes" || resp.Candidatas[0].URL != imagen || resp.Candidatas[0].Ancho != 80 {
		t.Fatalf("candidatas = %+v", resp.Candidatas)
	}
	if len(resp.Avisos) != 0 {
		t.Errorf("avisos = %v, no se esperaba ninguno", resp.Avisos)
	}
	if resp.Candidatas[0].Miniatura != "/api/caratulas/itunes?url="+url.QueryEscape(imagen) {
		t.Errorf("miniatura = %q", resp.Candidatas[0].Miniatura)
	}

	proxy := e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/caratulas/itunes?url=" + url.QueryEscape(imagen)})
	if proxy.estado != http.StatusOK || !bytes.Equal(proxy.cuerpo, png) {
		t.Fatalf("proxy = %d, %d bytes", proxy.estado, len(proxy.cuerpo))
	}
	e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/caratulas/itunes?url=" + url.QueryEscape("https://evil.com/x.jpg")}).
		esperarError(t, http.StatusBadRequest, mensajeCaratulaInvalida)
}

func TestCaratulasDeezer(t *testing.T) {
	e := nuevoEntorno(t, true, false)
	e.rutas.catalogo = &catalogoCaratulas{}
	png := imagenPNG(t, 96)
	imagen := "https://cdns-images.dzcdn.net/images/cover/ab/1000x1000-000000-80-0-0.jpg"
	mux := http.NewServeMux()
	mux.HandleFunc("/search", func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `{"results":[]}`)
	})
	mux.HandleFunc("/deezer", func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if !strings.Contains(req.URL.Query().Get("q"), "album:") {
			io.WriteString(w, `{"data":[]}`)
			return
		}
		io.WriteString(w, `{"data":[{"title":"Doolittle","cover_xl":"`+imagen+`","artist":{"name":"Pixies"}}],"total":1}`)
	})
	mux.HandleFunc("/images/cover/ab/1000x1000-000000-80-0-0.jpg", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write(png)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	e.rutas.itunesBase = "https://itunes.apple.com/search"
	e.rutas.deezerBase = "https://api.deezer.com/deezer"
	e.rutas.httpCliente = clienteFalso(srv)

	r := e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/caratulas?artista=Pixies&disco=Doolittle"})
	if r.estado != http.StatusOK {
		t.Fatalf("GET caratulas = %d %s", r.estado, r.cuerpo)
	}
	resp := leerCaratulas(t, r)
	if len(resp.Candidatas) != 1 || resp.Candidatas[0].Origen != "deezer" || resp.Candidatas[0].URL != imagen || resp.Candidatas[0].Ancho != 96 {
		t.Fatalf("candidatas = %+v", resp.Candidatas)
	}
	if resp.Candidatas[0].Miniatura != "/api/caratulas/deezer?url="+url.QueryEscape(imagen) {
		t.Errorf("miniatura = %q", resp.Candidatas[0].Miniatura)
	}
	if len(resp.Avisos) != 0 {
		t.Errorf("avisos = %v, no se esperaba ninguno (iTunes vacío no es fallo)", resp.Avisos)
	}

	proxy := e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/caratulas/deezer?url=" + url.QueryEscape(imagen)})
	if proxy.estado != http.StatusOK || !bytes.Equal(proxy.cuerpo, png) {
		t.Fatalf("proxy = %d, %d bytes", proxy.estado, len(proxy.cuerpo))
	}
	e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/caratulas/deezer?url=" + url.QueryEscape("https://evil.com/x.jpg")}).
		esperarError(t, http.StatusBadRequest, mensajeCaratulaInvalida)
}

func TestCaratulasDeezerRespaldo(t *testing.T) {
	e := nuevoEntorno(t, true, false)
	e.rutas.catalogo = &catalogoCaratulas{}
	png := imagenPNG(t, 32)
	imagen := "https://cdns-images.dzcdn.net/images/cover/ab/1000x1000-000000-80-0-0.jpg"
	mux := http.NewServeMux()
	mux.HandleFunc("/search", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, `{"results":[]}`) })
	mux.HandleFunc("/deezer", func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(req.URL.Query().Get("q"), "album:") {
			io.WriteString(w, `{"data":[]}`)
			return
		}
		io.WriteString(w, `{"data":[{"title":"Congo","cover_xl":"`+imagen+`","artist":{"name":"The Boss"}}],"total":1}`)
	})
	mux.HandleFunc("/images/cover/ab/1000x1000-000000-80-0-0.jpg", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write(png)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	e.rutas.itunesBase = "https://itunes.apple.com/search"
	e.rutas.deezerBase = "https://api.deezer.com/deezer"
	e.rutas.httpCliente = clienteFalso(srv)

	resp := leerCaratulas(t, e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/caratulas?artista=The+Boss&disco=Congo"}))
	if len(resp.Candidatas) != 1 || resp.Candidatas[0].Origen != "deezer" {
		t.Fatalf("candidatas = %+v, se esperaba el respaldo de Deezer", resp.Candidatas)
	}
}

func TestCaratulasSinPortadaNoEsFallo(t *testing.T) {
	e := nuevoEntorno(t, true, false)
	e.rutas.catalogo = &catalogoCaratulas{
		ediciones: []musicbrainz.EdicionMB{{MBID: "aaaaaaaa-1111-1111-1111-111111111111",
			RGMBID: "11111111-1111-1111-1111-111111111111"}},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/search", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, `{"results":[]}`) })
	mux.HandleFunc("/deezer", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, `{"data":[]}`) })
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	e.rutas.itunesBase = "https://itunes.apple.com/search"
	e.rutas.deezerBase = "https://api.deezer.com/deezer"
	e.rutas.httpCliente = clienteFalso(srv)

	resp := leerCaratulas(t, e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/caratulas?artista=Pixies&disco=Doolittle"}))
	if len(resp.Candidatas) != 0 || len(resp.Avisos) != 0 {
		t.Fatalf("candidatas = %d, avisos = %v; un disco sin portada no es un fallo", len(resp.Candidatas), resp.Avisos)
	}
}

func TestCaratulasReintentoDeImagen(t *testing.T) {
	e := nuevoEntorno(t, true, false)
	e.rutas.catalogo = &catalogoCaratulas{}
	png := imagenPNG(t, 32)
	imagen := "https://cdns-images.dzcdn.net/images/cover/ab/1000x1000-000000-80-0-0.jpg"
	var mu sync.Mutex
	fallos := 0
	mux := http.NewServeMux()
	mux.HandleFunc("/search", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, `{"results":[]}`) })
	mux.HandleFunc("/deezer", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"data":[{"title":"Doolittle","cover_xl":"`+imagen+`","artist":{"name":"Pixies"}}],"total":1}`)
	})
	mux.HandleFunc("/images/cover/ab/1000x1000-000000-80-0-0.jpg", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		fallos++
		n := fallos
		mu.Unlock()
		if n == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Write(png)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	e.rutas.itunesBase = "https://itunes.apple.com/search"
	e.rutas.deezerBase = "https://api.deezer.com/deezer"
	e.rutas.httpCliente = clienteFalso(srv)

	resp := leerCaratulas(t, e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/caratulas?artista=Pixies&disco=Doolittle"}))
	if len(resp.Candidatas) != 1 || resp.Candidatas[0].Origen != "deezer" {
		t.Fatalf("candidatas = %+v; el reintento debía salvarla", resp.Candidatas)
	}
	if len(resp.Avisos) != 0 {
		t.Errorf("avisos = %v, no se esperaba ninguno", resp.Avisos)
	}
}

func TestCaratulasPortadaQueNoBajaDaAviso(t *testing.T) {
	e := nuevoEntorno(t, true, false)
	e.rutas.catalogo = &catalogoCaratulas{}
	png := imagenPNG(t, 40)
	imagenDeezer := "https://cdns-images.dzcdn.net/dz/1000x1000-000000-80-0-0.jpg"
	mux := http.NewServeMux()
	mux.HandleFunc("/search", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"results":[{"artworkUrl100":"https://is1-ssl.mzstatic.com/it/100x100bb.jpg"}]}`)
	})
	mux.HandleFunc("/deezer", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"data":[{"title":"Doolittle","cover_xl":"`+imagenDeezer+`","artist":{"name":"Pixies"}}],"total":1}`)
	})
	mux.HandleFunc("/it/1400x1400bb.jpg", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write(png)
	})
	mux.HandleFunc("/dz/1000x1000-000000-80-0-0.jpg", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	e.rutas.itunesBase = "https://itunes.apple.com/search"
	e.rutas.deezerBase = "https://api.deezer.com/deezer"
	e.rutas.httpCliente = clienteFalso(srv)

	resp := leerCaratulas(t, e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/caratulas?artista=Pixies&disco=Doolittle"}))
	if len(resp.Candidatas) != 1 || resp.Candidatas[0].Origen != "itunes" {
		t.Fatalf("candidatas = %+v", resp.Candidatas)
	}
	if len(resp.Avisos) != 1 || resp.Avisos[0] != "Deezer: no se pudo bajar la portada" {
		t.Fatalf("avisos = %v", resp.Avisos)
	}
}

func TestCaratulasPlazoAgotado(t *testing.T) {
	e := nuevoEntorno(t, true, false)
	e.rutas.plazoCaratulas = 3 * time.Second
	e.rutas.catalogo = &catalogoCaratulas{bloquea: true}
	png := imagenPNG(t, 32)
	mux := http.NewServeMux()
	mux.HandleFunc("/search", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"results":[{"artworkUrl100":"https://is1-ssl.mzstatic.com/it/100x100bb.jpg"}]}`)
	})
	mux.HandleFunc("/it/1400x1400bb.jpg", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write(png)
	})
	mux.HandleFunc("/deezer", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, `{"data":[]}`) })
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	e.rutas.itunesBase = "https://itunes.apple.com/search"
	e.rutas.deezerBase = "https://api.deezer.com/deezer"
	e.rutas.httpCliente = clienteFalso(srv)

	resp := leerCaratulas(t, e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/caratulas?artista=Pixies&disco=Doolittle"}))
	if len(resp.Candidatas) != 1 || resp.Candidatas[0].Origen != "itunes" {
		t.Fatalf("candidatas = %+v, se esperaba la de iTunes", resp.Candidatas)
	}
	if len(resp.Avisos) != 1 || resp.Avisos[0] != "MusicBrainz: se agotó el plazo" {
		t.Fatalf("avisos = %v", resp.Avisos)
	}
}

func TestCaratulasPortadaSinPlazoDaAvisoDePlazo(t *testing.T) {
	e := nuevoEntorno(t, true, false)
	e.rutas.plazoCaratulas = 300 * time.Millisecond
	e.rutas.catalogo = &catalogoCaratulas{}
	imagen := "https://cdns-images.dzcdn.net/images/cover/ab/1000x1000-000000-80-0-0.jpg"
	mux := http.NewServeMux()
	mux.HandleFunc("/search", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, `{"results":[]}`) })
	mux.HandleFunc("/deezer", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"data":[{"title":"Doolittle","cover_xl":"`+imagen+`","artist":{"name":"Pixies"}}],"total":1}`)
	})
	mux.HandleFunc("/images/cover/ab/1000x1000-000000-80-0-0.jpg", func(w http.ResponseWriter, req *http.Request) {
		<-req.Context().Done()
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	e.rutas.itunesBase = "https://itunes.apple.com/search"
	e.rutas.deezerBase = "https://api.deezer.com/deezer"
	e.rutas.httpCliente = clienteFalso(srv)

	e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/caratulas?artista=Pixies&disco=Doolittle"}).
		esperarError(t, http.StatusBadGateway, "Deezer: se agotó el plazo")
}

func TestCaratulasTopeTresCandidatas(t *testing.T) {
	e := nuevoEntorno(t, true, false)
	porMBID := map[string][]byte{}
	ediciones := make([]musicbrainz.EdicionMB, 0, 4)
	for i, id := range []string{"11111111-1111-1111-1111-111111111111", "22222222-2222-2222-2222-222222222222",
		"33333333-3333-3333-3333-333333333333", "44444444-4444-4444-4444-444444444444"} {
		porMBID[id] = imagenPNG(t, 16*(i+1))
		ediciones = append(ediciones, musicbrainz.EdicionMB{MBID: id, RGMBID: id})
	}
	e.rutas.catalogo = &catalogoCaratulas{ediciones: ediciones, porMBID: porMBID}

	r := e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/caratulas?artista=Pixies&disco=Doolittle"})
	if r.estado != http.StatusOK {
		t.Fatalf("GET caratulas = %d %s", r.estado, r.cuerpo)
	}
	resp := leerCaratulas(t, r)
	if len(resp.Candidatas) != maxCandidatasMB {
		t.Fatalf("candidatas = %d, se esperaban %d", len(resp.Candidatas), maxCandidatasMB)
	}
}

func TestCaratulasVacioNoSeCachea(t *testing.T) {
	e := nuevoEntorno(t, true, false)
	e.rutas.catalogo = &catalogoCaratulas{}
	png := imagenPNG(t, 48)
	var mu sync.Mutex
	hay := false
	mux := http.NewServeMux()
	mux.HandleFunc("/search", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		existe := hay
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if !existe {
			io.WriteString(w, `{"results":[]}`)
			return
		}
		io.WriteString(w, `{"results":[{"artworkUrl100":"https://is1-ssl.mzstatic.com/imagen/100x100bb.jpg"}]}`)
	})
	mux.HandleFunc("/deezer", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, `{"data":[]}`) })
	mux.HandleFunc("/imagen/1400x1400bb.jpg", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write(png)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	e.rutas.itunesBase = "https://itunes.apple.com/search"
	e.rutas.deezerBase = "https://api.deezer.com/deezer"
	e.rutas.httpCliente = clienteFalso(srv)

	resp := leerCaratulas(t, e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/caratulas?artista=Pixies&disco=Doolittle"}))
	if len(resp.Candidatas) != 0 {
		t.Fatalf("primera búsqueda = %+v, se esperaba vacía", resp.Candidatas)
	}
	mu.Lock()
	hay = true
	mu.Unlock()
	resp = leerCaratulas(t, e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/caratulas?artista=Pixies&disco=Doolittle"}))
	if len(resp.Candidatas) != 1 || resp.Candidatas[0].Origen != "itunes" {
		t.Fatalf("segunda búsqueda = %+v, se esperaba la candidata de iTunes", resp.Candidatas)
	}
}

func TestCaratulasFuenteCaidaConOtraQueResponde(t *testing.T) {
	e := nuevoEntorno(t, true, false)
	e.rutas.catalogo = &catalogoCaratulas{errEdiciones: errors.New("MusicBrainz caído")}
	png := imagenPNG(t, 40)
	imagen := "https://cdns-images.dzcdn.net/images/cover/ab/1000x1000-000000-80-0-0.jpg"
	mux := http.NewServeMux()
	mux.HandleFunc("/search", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, `{"results":[]}`) })
	mux.HandleFunc("/deezer", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"data":[{"title":"Doolittle","cover_xl":"`+imagen+`","artist":{"name":"Pixies"}}],"total":1}`)
	})
	mux.HandleFunc("/images/cover/ab/1000x1000-000000-80-0-0.jpg", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write(png)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	e.rutas.itunesBase = "https://itunes.apple.com/search"
	e.rutas.deezerBase = "https://api.deezer.com/deezer"
	e.rutas.httpCliente = clienteFalso(srv)

	resp := leerCaratulas(t, e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/caratulas?artista=Pixies&disco=Doolittle"}))
	if len(resp.Candidatas) != 1 || resp.Candidatas[0].Origen != "deezer" {
		t.Fatalf("candidatas = %+v, se esperaba la de Deezer", resp.Candidatas)
	}
	if len(resp.Avisos) != 1 || resp.Avisos[0] != "MusicBrainz: no respondió" {
		t.Fatalf("avisos = %v", resp.Avisos)
	}
}

func TestCaratulasFalloDa502YNoListaVacia(t *testing.T) {
	e := nuevoEntorno(t, true, false)
	e.rutas.catalogo = &catalogoCaratulas{errEdiciones: errors.New("MusicBrainz caído")}
	mux := http.NewServeMux()
	mux.HandleFunc("/search", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"results":[]}`)
	})
	mux.HandleFunc("/deezer", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	e.rutas.itunesBase = "https://itunes.apple.com/search"
	e.rutas.deezerBase = "https://api.deezer.com/deezer"
	e.rutas.httpCliente = clienteFalso(srv)
	e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/caratulas?artista=Pixies&disco=Doolittle"}).
		esperarError(t, http.StatusBadGateway, "MusicBrainz: no respondió; Deezer: no respondió")

	caidos := nuevoEntorno(t, true, false)
	caidos.rutas.catalogo = &catalogoCaratulas{errEdiciones: errors.New("MusicBrainz caído")}
	caidos.rutas.httpCliente = &http.Client{Transport: sinRed{}}
	caidos.pedir(peticion{metodo: http.MethodGet, ruta: "/api/caratulas?artista=Pixies&disco=Doolittle"}).
		esperarError(t, http.StatusBadGateway, "MusicBrainz: no respondió; iTunes: no respondió; Deezer: no respondió")
}

func TestPermitirRedireccion(t *testing.T) {
	pide := func(host string) *http.Request {
		req, _ := http.NewRequest(http.MethodGet, "https://"+host+"/x.jpg", nil)
		return req
	}
	for _, host := range []string{"is1-ssl.mzstatic.com", "coverartarchive.org", "archive.org", "ia601504.us.archive.org"} {
		if err := permitirRedireccion(pide(host), nil); err != nil {
			t.Errorf("%q debía permitirse: %v", host, err)
		}
	}
	for _, host := range []string{"evil.com", "mzstatic.com.evil.com", "coverartarchive.org.evil.com"} {
		if err := permitirRedireccion(pide(host), nil); err == nil {
			t.Errorf("%q no debía permitirse", host)
		}
	}
	via := make([]*http.Request, maxSaltosCaratulas)
	if err := permitirRedireccion(pide("is1-ssl.mzstatic.com"), via); err == nil {
		t.Error("debía cortar al pasar de los saltos permitidos")
	}
}
