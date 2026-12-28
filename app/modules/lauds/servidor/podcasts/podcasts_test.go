package podcasts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/ajustes"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/podcasts/almacen"
	"lauds/modules/lauds/servidor/podcasts/feed"
	"lauds/modules/lauds/servidor/podcasts/red"
	"lauds/modules/lauds/servidor/sesiones"
	"lauds/modules/lauds/servidor/web"
)

// audioPrueba son los bytes que sirve el servidor falso como audio.
const audioPrueba = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

// capitulosJSON es el JSON de capítulos del servidor falso.
const capitulosJSON = `{"chapters":[{"startTime":0,"title":"Intro"},{"startTime":300,"title":"Nudo"}]}`

// transcripcionVTT es la transcripción en WebVTT del servidor falso.
const transcripcionVTT = "WEBVTT\n\n00:00:00.000 --> 00:00:02.000\nHola\n"

// silenciarRegistro deja el registro en un búfer y lo restaura al acabar.
func silenciarRegistro(t *testing.T) {
	t.Helper()
	anterior := log.Writer()
	log.SetOutput(io.Discard)
	t.Cleanup(func() { log.SetOutput(anterior) })
}

// entorno reúne las rutas de podcasts, el enrutador real y una sesión con Plex.
type entorno struct {
	t        *testing.T
	rutas    *Rutas
	router   *web.Enrutador
	sesiones *sesiones.Almacen
	id       string
	dir      string
	cancelar context.CancelFunc
}

// nuevoEntorno monta el módulo con el módulo encendido o apagado.
func nuevoEntorno(t *testing.T, activo bool) *entorno {
	t.Helper()
	silenciarRegistro(t)
	// Los servidores de prueba escuchan en 127.0.0.1: el guardián SSRF tiene
	// que dejarlos pasar o ninguna prueba de red pasaría.
	red.PermitirLoopback = true
	dir := t.TempDir()

	almacenSesiones := sesiones.Cargar(filepath.Join(dir, "sessions.json"))
	almacenAjustes := ajustes.NuevoAlmacen(filepath.Join(dir, "ajustes.json"), ajustes.Ajustes{
		PodcastsActivo:            activo,
		PodcastsMinutosRefresco:   60,
		PodcastsEnInicio:          true,
		PodcastsTiempoEnLaudstats: true,
	})
	rutas, err := Nuevo(Dependencias{Sesiones: almacenSesiones, Ajustes: almacenAjustes.Leer, CarpetaDatos: dir})
	if err != nil {
		t.Fatalf("Nuevo: %v", err)
	}
	ctx, cancelar := context.WithCancel(context.Background())
	rutas.Arrancar(ctx)
	t.Cleanup(cancelar)

	s := almacenSesiones.Asegurar(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	almacenSesiones.Actualizar(s.ID, func(x *sesiones.Sesion) {
		x.Server = &plex.Servidor{BaseURI: "http://plex.local", Token: "TOKEN"}
	})

	router := web.NuevoEnrutador()
	rutas.Registrar(router)
	return &entorno{t: t, rutas: rutas, router: router, sesiones: almacenSesiones, id: s.ID, dir: dir, cancelar: cancelar}
}

// servidorRecursos levanta un servidor falso con feed, audio, portada, capítulos
// y transcripción.
func servidorRecursos(t *testing.T) *httptest.Server {
	t.Helper()
	audio := []byte(audioPrueba)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		base := "http://" + r.Host
		switch r.URL.Path {
		case "/feed.xml":
			w.Header().Set("Content-Type", "application/rss+xml")
			io.WriteString(w, feedXML(base, len(audio)))
		case "/audio.mp3":
			http.ServeContent(w, r, "audio.mp3", time.Now(), bytes.NewReader(audio))
		case "/portada.png":
			w.Header().Set("Content-Type", "image/png")
			w.Write([]byte("\x89PNG\r\n\x1a\nportada"))
		case "/capitulos.json":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, capitulosJSON)
		case "/transcripcion.vtt":
			w.Header().Set("Content-Type", "text/vtt")
			io.WriteString(w, transcripcionVTT)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// feedXML arma el RSS de prueba con un episodio futuro (nuevo) y otro viejo.
func feedXML(base string, bytesAudio int) string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:podcast="https://podcastindex.org/namespace/1.0">
<channel>
<title>Podcast de Prueba</title>
<itunes:author>Autora</itunes:author>
<description>Una descripción</description>
<link>%s/web</link>
<itunes:image href="%s/portada.png"/>
<item>
<title>Episodio futuro</title>
<guid>g-futuro</guid>
<pubDate>Mon, 01 Jan 2030 10:00:00 GMT</pubDate>
<enclosure url="%s/audio.mp3" type="audio/mpeg" length="%d"/>
<itunes:duration>1:00</itunes:duration>
<podcast:chapters url="%s/capitulos.json" type="application/json"/>
<podcast:transcript url="%s/transcripcion.vtt" type="text/vtt"/>
</item>
<item>
<title>Episodio viejo</title>
<guid>g-viejo</guid>
<pubDate>Mon, 01 Jan 2001 10:00:00 GMT</pubDate>
<enclosure url="%s/audio.mp3" type="audio/mpeg" length="%d"/>
</item>
</channel>
</rss>`, base, base, base, bytesAudio, base, base, base, bytesAudio)
}

// peticion describe qué se pide en una prueba.
type peticion struct {
	metodo   string
	ruta     string
	cuerpo   string
	cookie   string
	xgb      bool
	cabecera map[string]string
}

// respuesta es lo que se lee de una respuesta atendida.
type respuesta struct {
	estado    int
	cuerpo    []byte
	cabeceras http.Header
}

// pedir atiende una petición con el enrutador.
func (ent *entorno) pedir(p peticion) respuesta {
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
	for nombre, valor := range p.cabecera {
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

// comprobarJSON compara la respuesta con el JSON esperado.
func comprobarJSON(t *testing.T, r respuesta, esperado string) {
	t.Helper()
	var obtenido, deseado any
	if err := json.Unmarshal(r.cuerpo, &obtenido); err != nil {
		t.Fatalf("la respuesta no es JSON: %q", r.cuerpo)
	}
	if err := json.Unmarshal([]byte(esperado), &deseado); err != nil {
		t.Fatalf("lo esperado no es JSON: %v", err)
	}
	if !reflect.DeepEqual(obtenido, deseado) {
		t.Errorf("respuesta = %s\nse esperaba = %s", r.cuerpo, esperado)
	}
}

// suscribir añade el podcast del servidor falso y devuelve su id.
func (ent *entorno) suscribir(srv *httptest.Server) string {
	ent.t.Helper()
	r := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/podcasts", cuerpo: fmt.Sprintf(`{"feed":%q}`, srv.URL+"/feed.xml"), cookie: ent.id, xgb: true})
	if r.estado != http.StatusCreated {
		ent.t.Fatalf("POST /api/podcasts: %d %s", r.estado, r.cuerpo)
	}
	var podcast almacen.Podcast
	if err := json.Unmarshal(r.cuerpo, &podcast); err != nil {
		ent.t.Fatalf("el podcast no es JSON: %v", err)
	}
	return podcast.ID
}

// esperarDescarga espera a que la descarga de un episodio termine.
func (ent *entorno) esperarDescarga(eid string) almacen.Descarga {
	ent.t.Helper()
	for i := 0; i < 300; i++ {
		if d, ok := ent.rutas.almacen.Descarga(eid); ok && d.Estado == almacen.DescargaLista {
			return d
		}
		time.Sleep(10 * time.Millisecond)
	}
	ent.t.Fatalf("la descarga de %s no terminó", eid)
	return almacen.Descarga{}
}

// TestSinSesion: sin sesión, todas las rutas responden 401.
func TestSinSesion(t *testing.T) {
	ent := nuevoEntorno(t, true)
	casos := []peticion{
		{metodo: http.MethodGet, ruta: "/api/podcasts"},
		{metodo: http.MethodGet, ruta: "/api/podcasts/buscar?q=x"},
		{metodo: http.MethodGet, ruta: "/api/podcasts/novedades"},
		{metodo: http.MethodGet, ruta: "/api/podcasts/seguir"},
		{metodo: http.MethodGet, ruta: "/api/podcasts/cola"},
		{metodo: http.MethodGet, ruta: "/api/podcasts/descargas"},
		{metodo: http.MethodGet, ruta: "/api/podcasts/tiempo"},
		{metodo: http.MethodPost, ruta: "/api/podcasts/tiempo", cuerpo: `{}`, xgb: true},
	}
	for _, p := range casos {
		if r := ent.pedir(p); r.estado != http.StatusUnauthorized {
			t.Errorf("%s %s sin sesión: %d, quería 401", p.metodo, p.ruta, r.estado)
		}
	}
}

// TestModuloApagado: con el módulo apagado todo es 404 salvo GET /tiempo.
func TestModuloApagado(t *testing.T) {
	ent := nuevoEntorno(t, false)
	casos := []peticion{
		{metodo: http.MethodGet, ruta: "/api/podcasts", cookie: ent.id},
		{metodo: http.MethodGet, ruta: "/api/podcasts/novedades", cookie: ent.id},
		{metodo: http.MethodGet, ruta: "/api/podcasts/descargas", cookie: ent.id},
	}
	for _, p := range casos {
		if r := ent.pedir(p); r.estado != http.StatusNotFound {
			t.Errorf("%s %s apagado: %d, quería 404", p.metodo, p.ruta, r.estado)
		}
	}
	r := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/podcasts/tiempo", cookie: ent.id})
	if r.estado != http.StatusOK {
		t.Fatalf("GET /tiempo apagado: %d %s, quería 200", r.estado, r.cuerpo)
	}
	comprobarJSON(t, r, `[]`)
}

// TestSuscripcionYDuplicado cubre el alta, la lista con nuevos y el 409.
func TestSuscripcionYDuplicado(t *testing.T) {
	ent := nuevoEntorno(t, true)
	srv := servidorRecursos(t)
	id := ent.suscribir(srv)

	r := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/podcasts", cookie: ent.id})
	if r.estado != http.StatusOK {
		t.Fatalf("GET /api/podcasts: %d %s", r.estado, r.cuerpo)
	}
	var lista struct {
		Podcasts []podcastRespuesta `json:"podcasts"`
	}
	if err := json.Unmarshal(r.cuerpo, &lista); err != nil {
		t.Fatalf("lista no es JSON: %v", err)
	}
	if len(lista.Podcasts) != 1 || lista.Podcasts[0].Nuevos != 1 || lista.Podcasts[0].Ultimo == 0 {
		t.Fatalf("lista = %+v, quería 1 podcast, 1 nuevo", lista.Podcasts)
	}

	repetido := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/podcasts", cuerpo: fmt.Sprintf(`{"feed":%q}`, srv.URL+"/feed.xml"), cookie: ent.id, xgb: true})
	if repetido.estado != http.StatusConflict {
		t.Fatalf("alta repetida: %d %s, quería 409", repetido.estado, repetido.cuerpo)
	}

	// Feed inválido → 422.
	invalido := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/podcasts", cuerpo: `{"feed":"http://127.0.0.1:1/no-existe"}`, cookie: ent.id, xgb: true})
	if invalido.estado != http.StatusUnprocessableEntity {
		t.Fatalf("feed inválido: %d %s, quería 422", invalido.estado, invalido.cuerpo)
	}
	_ = id
}

// TestEpisodiosNovedadesSeguir cubre el orden, novedades y seguir.
func TestEpisodiosNovedadesSeguir(t *testing.T) {
	ent := nuevoEntorno(t, true)
	srv := servidorRecursos(t)
	id := ent.suscribir(srv)

	r := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/podcasts/" + id + "/episodios", cookie: ent.id})
	if r.estado != http.StatusOK {
		t.Fatalf("episodios: %d %s", r.estado, r.cuerpo)
	}
	var episodios []episodioRespuesta
	if err := json.Unmarshal(r.cuerpo, &episodios); err != nil {
		t.Fatalf("episodios no es JSON: %v", err)
	}
	if len(episodios) != 2 {
		t.Fatalf("episodios = %d, quería 2", len(episodios))
	}
	if episodios[0].Titulo != "Episodio futuro" || episodios[0].Estado.Estado != almacen.EstadoNuevo {
		t.Fatalf("el orden por defecto no pone el futuro primero: %+v", episodios[0])
	}
	if episodios[1].Estado.Estado != almacen.EstadoVisto {
		t.Fatalf("el episodio viejo no es visto: %+v", episodios[1].Estado)
	}

	// Orden antiguos.
	cambio := ent.pedir(peticion{metodo: http.MethodPut, ruta: "/api/podcasts/" + id, cuerpo: `{"ajustes":{"orden":"antiguos"}}`, cookie: ent.id, xgb: true})
	if cambio.estado != http.StatusOK {
		t.Fatalf("PUT ajustes: %d %s", cambio.estado, cambio.cuerpo)
	}
	r = ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/podcasts/" + id + "/episodios", cookie: ent.id})
	json.Unmarshal(r.cuerpo, &episodios)
	if episodios[0].Titulo != "Episodio viejo" {
		t.Fatalf("el orden antiguos no puso el viejo primero: %s", r.cuerpo)
	}

	novedades := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/podcasts/novedades", cookie: ent.id})
	var nuevos []almacen.EpisodioEstado
	json.Unmarshal(novedades.cuerpo, &nuevos)
	if len(nuevos) != 1 || nuevos[0].Titulo != "Episodio futuro" {
		t.Fatalf("novedades = %s", novedades.cuerpo)
	}

	seguir := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/podcasts/seguir", cookie: ent.id})
	var seg struct {
		Empezados []almacen.EpisodioEstado `json:"empezados"`
		Novedades []almacen.EpisodioEstado `json:"novedades"`
	}
	if err := json.Unmarshal(seguir.cuerpo, &seg); err != nil {
		t.Fatalf("seguir no es JSON: %v", err)
	}
	if len(seg.Empezados) != 0 || len(seg.Novedades) != 1 {
		t.Fatalf("seguir = %s", seguir.cuerpo)
	}
}

// TestEmpezados cubre GET /api/podcasts/empezados: los empezados, sin el
// recorte de /seguir y sin envoltorio (lista directa, como /novedades).
func TestEmpezados(t *testing.T) {
	ent := nuevoEntorno(t, true)
	srv := servidorRecursos(t)
	id := ent.suscribir(srv)

	r := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/podcasts/" + id + "/episodios", cookie: ent.id})
	var episodios []episodioRespuesta
	json.Unmarshal(r.cuerpo, &episodios)

	// Sin nada empezado, una lista vacía (no null).
	vacio := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/podcasts/empezados", cookie: ent.id})
	if vacio.estado != http.StatusOK || strings.TrimSpace(string(vacio.cuerpo)) != "[]" {
		t.Fatalf("empezados vacío = %d %s, quería 200 []", vacio.estado, vacio.cuerpo)
	}

	// Se marca empezado el episodio viejo (el nuevo se queda en Novedades).
	eid := episodios[1].ID
	estado := ent.pedir(peticion{metodo: http.MethodPut, ruta: "/api/podcasts/estado", cuerpo: fmt.Sprintf(`{"ids":[%q],"pos":42}`, eid), cookie: ent.id, xgb: true})
	if estado.estado != http.StatusOK {
		t.Fatalf("PUT estado: %d %s", estado.estado, estado.cuerpo)
	}

	r = ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/podcasts/empezados", cookie: ent.id})
	if r.estado != http.StatusOK {
		t.Fatalf("empezados: %d %s", r.estado, r.cuerpo)
	}
	var empezados []almacen.EpisodioEstado
	if err := json.Unmarshal(r.cuerpo, &empezados); err != nil {
		t.Fatalf("empezados no es JSON: %v", err)
	}
	if len(empezados) != 1 || empezados[0].ID != eid ||
		empezados[0].Estado.Estado != almacen.EstadoEmpezado || empezados[0].Estado.Pos != 42 {
		t.Fatalf("empezados = %s", r.cuerpo)
	}

	// Con el módulo apagado la ruta responde 404, como el resto.
	apagado := nuevoEntorno(t, false)
	sin := apagado.pedir(peticion{metodo: http.MethodGet, ruta: "/api/podcasts/empezados", cookie: apagado.id})
	if sin.estado != http.StatusNotFound {
		t.Fatalf("empezados con el módulo apagado: %d %s, quería 404", sin.estado, sin.cuerpo)
	}
}

// TestEstadoYCola cubre PUT /estado, GET/PUT /cola y GET /episodio/:eid.
func TestEstadoYCola(t *testing.T) {
	ent := nuevoEntorno(t, true)
	srv := servidorRecursos(t)
	id := ent.suscribir(srv)

	r := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/podcasts/" + id + "/episodios", cookie: ent.id})
	var episodios []episodioRespuesta
	json.Unmarshal(r.cuerpo, &episodios)
	eid := episodios[0].ID

	estado := ent.pedir(peticion{metodo: http.MethodPut, ruta: "/api/podcasts/estado", cuerpo: fmt.Sprintf(`{"ids":[%q],"pos":42}`, eid), cookie: ent.id, xgb: true})
	if estado.estado != http.StatusOK {
		t.Fatalf("PUT estado: %d %s", estado.estado, estado.cuerpo)
	}
	var resultado map[string]almacen.EstadoEpisodio
	json.Unmarshal(estado.cuerpo, &resultado)
	if resultado[eid].Pos != 42 || resultado[eid].Estado != almacen.EstadoEmpezado {
		t.Fatalf("estado guardado = %+v", resultado[eid])
	}

	detalle := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/podcasts/episodio/" + eid, cookie: ent.id})
	if detalle.estado != http.StatusOK || !strings.Contains(string(detalle.cuerpo), `"podcastTitulo":"Podcast de Prueba"`) {
		t.Fatalf("detalle = %d %s", detalle.estado, detalle.cuerpo)
	}

	cola := ent.pedir(peticion{metodo: http.MethodPut, ruta: "/api/podcasts/cola", cuerpo: fmt.Sprintf(`{"cola":[%q],"sonando":%q}`, eid, eid), cookie: ent.id, xgb: true})
	if cola.estado != http.StatusOK {
		t.Fatalf("PUT cola: %d %s", cola.estado, cola.cuerpo)
	}
	comprobarJSON(t, cola, fmt.Sprintf(`{"cola":[%q],"sonando":%q}`, eid, eid))
}

// TestAudioProxyRange comprueba que el proxy reenvía el Range.
func TestAudioProxyRange(t *testing.T) {
	ent := nuevoEntorno(t, true)
	srv := servidorRecursos(t)
	id := ent.suscribir(srv)

	r := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/podcasts/" + id + "/episodios", cookie: ent.id})
	var episodios []episodioRespuesta
	json.Unmarshal(r.cuerpo, &episodios)
	eid := episodios[0].ID

	audio := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/podcasts/episodio/" + eid + "/audio", cookie: ent.id, cabecera: map[string]string{"Range": "bytes=0-3"}})
	if audio.estado != http.StatusPartialContent {
		t.Fatalf("audio con Range: %d %s, quería 206", audio.estado, audio.cuerpo)
	}
	if string(audio.cuerpo) != audioPrueba[:4] {
		t.Fatalf("cuerpo del Range = %q, quería %q", audio.cuerpo, audioPrueba[:4])
	}
	if !strings.Contains(audio.cabeceras.Get("Content-Range"), "bytes 0-3/") {
		t.Fatalf("Content-Range = %q", audio.cabeceras.Get("Content-Range"))
	}
}

// TestAudioDescargado comprueba que, con el fichero bajado, se sirve del disco.
func TestAudioDescargado(t *testing.T) {
	ent := nuevoEntorno(t, true)
	srv := servidorRecursos(t)
	id := ent.suscribir(srv)

	r := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/podcasts/" + id + "/episodios", cookie: ent.id})
	var episodios []episodioRespuesta
	json.Unmarshal(r.cuerpo, &episodios)
	eid := episodios[0].ID

	descarga := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/podcasts/descargas", cuerpo: fmt.Sprintf(`{"ids":[%q]}`, eid), cookie: ent.id, xgb: true})
	if descarga.estado != http.StatusAccepted {
		t.Fatalf("POST descargas: %d %s", descarga.estado, descarga.cuerpo)
	}
	ent.esperarDescarga(eid)

	audio := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/podcasts/episodio/" + eid + "/audio", cookie: ent.id})
	if audio.estado != http.StatusOK {
		t.Fatalf("audio descargado: %d %s", audio.estado, audio.cuerpo)
	}
	if string(audio.cuerpo) != audioPrueba {
		t.Fatalf("el audio del disco no cuadra: %q", audio.cuerpo)
	}
	if audio.cabeceras.Get("Accept-Ranges") != "bytes" {
		t.Errorf("Accept-Ranges = %q", audio.cabeceras.Get("Accept-Ranges"))
	}
}

// TestCapitulosYTranscripcion cubre las dos rutas y sus 404.
func TestCapitulosYTranscripcion(t *testing.T) {
	ent := nuevoEntorno(t, true)
	srv := servidorRecursos(t)
	id := ent.suscribir(srv)

	r := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/podcasts/" + id + "/episodios", cookie: ent.id})
	var episodios []episodioRespuesta
	json.Unmarshal(r.cuerpo, &episodios)
	futuro, viejo := "", ""
	for _, e := range episodios {
		if e.Titulo == "Episodio futuro" {
			futuro = e.ID
		} else {
			viejo = e.ID
		}
	}

	capitulos := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/podcasts/episodio/" + futuro + "/capitulos", cookie: ent.id})
	if capitulos.estado != http.StatusOK || !strings.Contains(string(capitulos.cuerpo), `"titulo":"Intro"`) {
		t.Fatalf("capítulos = %d %s", capitulos.estado, capitulos.cuerpo)
	}
	transcripcion := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/podcasts/episodio/" + futuro + "/transcripcion", cookie: ent.id})
	if transcripcion.estado != http.StatusOK || !strings.Contains(string(transcripcion.cuerpo), `"texto":"Hola"`) {
		t.Fatalf("transcripción = %d %s", transcripcion.estado, transcripcion.cuerpo)
	}

	sinTranscripcion := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/podcasts/episodio/" + viejo + "/transcripcion", cookie: ent.id})
	if sinTranscripcion.estado != http.StatusNotFound {
		t.Fatalf("transcripción inexistente: %d, quería 404", sinTranscripcion.estado)
	}
	sinCapitulos := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/podcasts/episodio/" + viejo + "/capitulos", cookie: ent.id})
	if sinCapitulos.estado != http.StatusOK || string(sinCapitulos.cuerpo) != "[]" {
		t.Fatalf("capítulos inexistentes = %d %s, quería []", sinCapitulos.estado, sinCapitulos.cuerpo)
	}
}

// TestPortada cubre la descarga y la caché de la portada.
func TestPortada(t *testing.T) {
	ent := nuevoEntorno(t, true)
	srv := servidorRecursos(t)
	id := ent.suscribir(srv)

	primera := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/podcasts/" + id + "/portada", cookie: ent.id})
	if primera.estado != http.StatusOK || primera.cabeceras.Get("Content-Type") != "image/png" {
		t.Fatalf("portada = %d %q", primera.estado, primera.cabeceras.Get("Content-Type"))
	}
	if !strings.Contains(primera.cabeceras.Get("Cache-Control"), "max-age=86400") {
		t.Errorf("Cache-Control = %q", primera.cabeceras.Get("Cache-Control"))
	}
	segunda := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/podcasts/" + id + "/portada", cookie: ent.id})
	if segunda.estado != http.StatusOK || !bytes.Equal(segunda.cuerpo, primera.cuerpo) {
		t.Fatalf("segunda portada = %d", segunda.estado)
	}
}

// TestDescargasRutas cubre listar (con orden), borrar y el 400 de orden malo.
func TestDescargasRutas(t *testing.T) {
	ent := nuevoEntorno(t, true)
	srv := servidorRecursos(t)
	id := ent.suscribir(srv)

	r := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/podcasts/" + id + "/episodios", cookie: ent.id})
	var episodios []episodioRespuesta
	json.Unmarshal(r.cuerpo, &episodios)
	eid := episodios[0].ID

	ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/podcasts/descargas", cuerpo: fmt.Sprintf(`{"ids":[%q]}`, eid), cookie: ent.id, xgb: true})
	ent.esperarDescarga(eid)

	lista := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/podcasts/descargas?orden=podcast", cookie: ent.id})
	if lista.estado != http.StatusOK || !strings.Contains(string(lista.cuerpo), `"estado":"lista"`) {
		t.Fatalf("lista de descargas = %d %s", lista.estado, lista.cuerpo)
	}
	malo := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/podcasts/descargas?orden=inventado", cookie: ent.id})
	if malo.estado != http.StatusBadRequest {
		t.Fatalf("orden malo = %d, quería 400", malo.estado)
	}

	borrar := ent.pedir(peticion{metodo: http.MethodDelete, ruta: "/api/podcasts/descargas/" + eid, cookie: ent.id, xgb: true})
	if borrar.estado != http.StatusNoContent {
		t.Fatalf("DELETE descarga = %d %s", borrar.estado, borrar.cuerpo)
	}
}

// TestTiempoRutas cubre POST y GET /tiempo.
func TestTiempoRutas(t *testing.T) {
	ent := nuevoEntorno(t, true)
	srv := servidorRecursos(t)
	id := ent.suscribir(srv)

	sumar := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/podcasts/tiempo", cuerpo: fmt.Sprintf(`{"podcast":%q,"segundos":90}`, id), cookie: ent.id, xgb: true})
	if sumar.estado != http.StatusNoContent {
		t.Fatalf("POST tiempo: %d %s", sumar.estado, sumar.cuerpo)
	}
	ver := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/podcasts/tiempo", cookie: ent.id})
	if ver.estado != http.StatusOK || !strings.Contains(string(ver.cuerpo), `"segundos":90`) {
		t.Fatalf("GET tiempo = %d %s", ver.estado, ver.cuerpo)
	}
}

// TestOrdenarDescargas cubre los criterios de orden como unidad.
func TestOrdenarDescargas(t *testing.T) {
	items := []descargaItem{
		{estado: almacen.EpisodioEstado{Episodio: feed.Episodio{ID: "a", Fecha: 100}}, descarga: almacen.Descarga{Fecha: 10}, podcastTitulo: "Zeta"},
		{estado: almacen.EpisodioEstado{Episodio: feed.Episodio{ID: "b", Fecha: 300}}, descarga: almacen.Descarga{Fecha: 30}, podcastTitulo: "Alfa"},
	}
	if err := ordenarDescargas(items, "inventado"); err == nil {
		t.Fatal("un orden inventado debería fallar")
	}
	ordenarDescargas(items, "descarga")
	if items[0].descarga.Fecha != 30 {
		t.Errorf("orden descarga = %+v", items)
	}
	ordenarDescargas(items, "podcast")
	if items[0].podcastTitulo != "Alfa" {
		t.Errorf("orden podcast = %+v", items)
	}
	ordenarDescargas(items, "fecha")
	if items[0].estado.Fecha != 300 {
		t.Errorf("orden fecha = %+v", items)
	}
}

// feedSimple arma un RSS mínimo con los items dados.
func feedSimple(base, items string) string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd">
<channel><title>Pod</title><itunes:author>A</itunes:author><link>%s/w</link>
<itunes:image href="%s/p.png"/>%s</channel></rss>`, base, base, items)
}

// itemXML arma un episodio con ese guid, ese año y ese título.
func itemXML(base, guid, year, titulo string) string {
	return fmt.Sprintf(`<item><title>%s</title><guid>%s</guid>
<pubDate>Mon, 01 Jan %s 10:00:00 GMT</pubDate>
<enclosure url="%s/audio.mp3" type="audio/mpeg" length="62"/></item>`, titulo, guid, year, base)
}

// TestRefrescarTodos cubre el actualizador: refresco condicional, episodio
// nuevo con auto-descarga y el 304 que no cambia nada.
func TestRefrescarTodos(t *testing.T) {
	ent := nuevoEntorno(t, true)
	var mu sync.Mutex
	extra := false
	etag := "v1"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/feed.xml" {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", etag)
		items := itemXML("http://"+r.Host, "g-base", "2030", "base")
		if extra {
			items += itemXML("http://"+r.Host, "g-extra", "2031", "extra")
		}
		io.WriteString(w, feedSimple("http://"+r.Host, items))
	}))
	t.Cleanup(srv.Close)

	id := ent.suscribir(srv)
	ctx := context.Background()
	ent.rutas.refrescarTodos(ctx)

	dos := 1
	if _, err := ent.rutas.almacen.CambiarAjustes(id, almacen.CambiosAjustes{AutoDescargar: &dos}); err != nil {
		t.Fatalf("CambiarAjustes: %v", err)
	}
	mu.Lock()
	extra = true
	etag = "v2"
	mu.Unlock()
	ent.rutas.refrescarTodos(ctx)

	if got := len(ent.rutas.almacen.EpisodiosDe(id)); got != 2 {
		t.Fatalf("episodios tras refrescar = %d, quería 2", got)
	}
	extraID := feed.IDDeEpisodio(id, "g-extra", srv.URL+"/audio.mp3")
	if _, ok := ent.rutas.almacen.Descarga(extraID); !ok {
		t.Error("la auto-descarga no encoló el episodio nuevo")
	}

	ent.rutas.refrescarTodos(ctx)
	if got := len(ent.rutas.almacen.EpisodiosDe(id)); got != 2 {
		t.Errorf("episodios tras el 304 = %d, quería 2", got)
	}

	// La auto-descarga sigue escribiendo en la carpeta de datos: hay que esperarla
	// antes de que la prueba acabe y se borre esa carpeta.
	limite := time.Now().Add(3 * time.Second)
	for {
		d, _ := ent.rutas.almacen.Descarga(extraID)
		if d.Estado == almacen.DescargaLista || d.Estado == almacen.DescargaFallo {
			return
		}
		if time.Now().After(limite) {
			t.Fatalf("la auto-descarga no acabó: %+v", d)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestProxyAudioTipo comprueba que el proxy deja pasar solo audio y vídeo, y
// que cualquier otro tipo se sirve como binario con nosniff.
func TestProxyAudioTipo(t *testing.T) {
	casos := []struct {
		nombre string
		tipo   string
		quiero string
	}{
		{"audio", "audio/mpeg", "audio/mpeg"},
		{"vídeo", "video/mp4", "video/mp4"},
		{"html", "text/html", "application/octet-stream"},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", caso.tipo)
				w.Write([]byte("datos"))
			}))
			defer srv.Close()

			ent := nuevoEntorno(t, true)
			req := httptest.NewRequest(http.MethodGet, "/audios/x", nil)
			rr := httptest.NewRecorder()
			if err := ent.rutas.proxyAudio(rr, req, srv.URL+"/x"); err != nil {
				t.Fatalf("proxyAudio: %v", err)
			}
			res := rr.Result()
			if got := res.Header.Get("Content-Type"); got != caso.quiero {
				t.Errorf("Content-Type = %q, quería %q", got, caso.quiero)
			}
			if got := res.Header.Get("X-Content-Type-Options"); got != "nosniff" {
				t.Errorf("X-Content-Type-Options = %q, quería nosniff", got)
			}
		})
	}
}

// TestLeerFeedRechazaRedLocal comprueba el guardián SSRF: una URL a 127.0.0.1
// con el guardián activo da el error de red local.
func TestLeerFeedRechazaRedLocal(t *testing.T) {
	ent := nuevoEntorno(t, true)
	anterior := red.PermitirLoopback
	red.PermitirLoopback = false
	defer func() { red.PermitirLoopback = anterior }()

	if _, _, _, err := ent.rutas.leerFeed(context.Background(), "http://127.0.0.1:1/feed.xml", "", ""); !errors.Is(err, red.ErrLocal) {
		t.Fatalf("error = %v, quería %v", err, red.ErrLocal)
	}
}

// TestTiempoTope rechaza sumar más de un día de golpe.
func TestTiempoTope(t *testing.T) {
	ent := nuevoEntorno(t, true)
	srv := servidorRecursos(t)
	id := ent.suscribir(srv)

	sumar := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/podcasts/tiempo", cuerpo: fmt.Sprintf(`{"podcast":%q,"segundos":%d}`, id, segundosMaximos+1), cookie: ent.id, xgb: true})
	if sumar.estado != http.StatusBadRequest {
		t.Fatalf("POST tiempo = %d %s, quería 400", sumar.estado, sumar.cuerpo)
	}
}

// itemLargo arma un episodio con el enclosure al audio grande.
func itemLargo(base string, bytesAudio int) string {
	return fmt.Sprintf(`<item><title>Episodio largo</title><guid>g-largo</guid>
<pubDate>Mon, 01 Jan 2030 10:00:00 GMT</pubDate>
<enclosure url="%s/audio.mp3" type="audio/mpeg" length="%d"/></item>`, base, bytesAudio)
}

// TestProgresoDescarga comprueba que el JSON del episodio lleva el avance de la
// descarga en curso mientras baja, sin escribir la entrada a disco.
func TestProgresoDescarga(t *testing.T) {
	ent := nuevoEntorno(t, true)
	audio := make([]byte, 1<<20)
	soltar := make(chan struct{})
	var liberar sync.Once
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/feed.xml":
			w.Header().Set("Content-Type", "application/rss+xml")
			io.WriteString(w, feedSimple("http://"+r.Host, itemLargo("http://"+r.Host, len(audio))))
		case "/audio.mp3":
			w.Header().Set("Content-Type", "audio/mpeg")
			w.Header().Set("Content-Length", strconv.Itoa(len(audio)))
			w.Write(audio[:len(audio)/2])
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			// Se queda esperando a que la prueba lea el avance: así no hay
			// carreras con la descarga entera.
			<-soltar
			w.Write(audio[len(audio)/2:])
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	id := ent.suscribir(srv)
	r := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/podcasts/" + id + "/episodios", cookie: ent.id})
	var episodios []episodioRespuesta
	if err := json.Unmarshal(r.cuerpo, &episodios); err != nil || len(episodios) == 0 {
		t.Fatalf("episodios: %v %s", err, r.cuerpo)
	}
	eid := episodios[0].ID

	// Cualquier t.Fatal de aquí en adelante dejaría la descarga a medias: se
	// libera y se espera en t.Cleanup para que no siga escribiendo al fallar.
	t.Cleanup(func() {
		liberar.Do(func() { close(soltar) })
		ent.esperarDescarga(eid)
	})

	arranque := ent.pedir(peticion{metodo: http.MethodPost, ruta: "/api/podcasts/descargas", cuerpo: fmt.Sprintf(`{"ids":[%q]}`, eid), cookie: ent.id, xgb: true})
	if arranque.estado != http.StatusAccepted {
		t.Fatalf("POST descargas: %d %s", arranque.estado, arranque.cuerpo)
	}

	var pct *int
	for i := 0; i < 500; i++ {
		detalle := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/podcasts/episodio/" + eid, cookie: ent.id})
		var det episodioDetalle
		// Recién arrancada, la descarga puede dar 0 % antes de escribir nada:
		// se sigue esperando hasta que avance.
		if err := json.Unmarshal(detalle.cuerpo, &det); err == nil && det.Descarga != nil && det.Descarga.Pct != nil && *det.Descarga.Pct > 0 {
			pct = det.Descarga.Pct
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if pct == nil {
		t.Fatal("el JSON del episodio no trajo el progreso de la descarga")
	}
	if *pct <= 0 || *pct > 100 {
		t.Fatalf("pct = %d, quería entre 1 y 100", *pct)
	}

	// La lista de descargas también tiene que traer el avance (misma consulta que
	// usa el sondeo de la vista).
	lista := ent.pedir(peticion{metodo: http.MethodGet, ruta: "/api/podcasts/descargas", cookie: ent.id})
	var descargas []episodioRespuesta
	if err := json.Unmarshal(lista.cuerpo, &descargas); err != nil {
		t.Fatalf("descargas: %v %s", err, lista.cuerpo)
	}
	var pctLista *int
	for i := range descargas {
		if descargas[i].ID == eid && descargas[i].Descarga != nil {
			pctLista = descargas[i].Descarga.Pct
		}
	}
	if pctLista == nil {
		t.Fatalf("GET /api/podcasts/descargas no trajo el progreso: %s", lista.cuerpo)
	}
	if *pctLista <= 0 || *pctLista > 100 {
		t.Fatalf("pct en descargas = %d, quería entre 1 y 100", *pctLista)
	}
}
