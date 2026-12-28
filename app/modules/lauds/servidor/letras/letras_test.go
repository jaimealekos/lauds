package letras

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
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

	"lauds/modules/lauds/servidor/carpetas"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/sesiones"
	"lauds/modules/lauds/servidor/web"
)

// sesionNueva crea un almacén con una sesión; con servidor no nil, le pone uno.
func sesionNueva(t *testing.T, servidor *plex.Servidor) (*sesiones.Almacen, string) {
	t.Helper()
	almacen := sesiones.Cargar(filepath.Join(t.TempDir(), "sessions.json"))
	rec := httptest.NewRecorder()
	s := almacen.Asegurar(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if servidor != nil {
		almacen.Actualizar(s.ID, func(g *sesiones.Sesion) { g.Server = servidor })
	}
	return almacen, s.ID
}

// letrasPrueba es un Letras listo para atender, con la caché vacía.
func letrasPrueba(almacen *sesiones.Almacen) *Letras {
	return &Letras{
		Sesiones:       almacen,
		Plex:           clientePlexPrueba(),
		HTTP:           &http.Client{Transport: &http.Transport{DisableKeepAlives: true}},
		plazoMetadatos: PlazoMetadatos,
		plazoFlujo:     PlazoFlujo,
		plazoLRCLIB:    PlazoLRCLIB,
		cache:          make(map[string]any),
	}
}

// pedirLetra registra las rutas y atiende una petición con la cookie si la hay.
func pedirLetra(t *testing.T, l *Letras, id, ruta string) *httptest.ResponseRecorder {
	t.Helper()
	enrutador := web.NuevoEnrutador()
	l.Registrar(enrutador)
	req := httptest.NewRequest(http.MethodGet, ruta, nil)
	if id != "" {
		req.Header.Set("Cookie", "gbsid="+id)
	}
	rec := httptest.NewRecorder()
	enrutador.Atender(rec, req)
	return rec
}

// pistaJSON es la respuesta de /library/metadata con esa pista. Usa t.Errorf
// porque se llama desde manejadores, que corren en otra gorrutina.
func pistaJSON(t *testing.T, pista any) string {
	t.Helper()
	datos, err := json.Marshal(map[string]any{
		"MediaContainer": map[string]any{"Metadata": []any{pista}},
	})
	if err != nil {
		t.Errorf("no se pudo codificar la pista: %v", err)
		return ""
	}
	return string(datos)
}

// comprobarSinToken falla si el registro o algún cuerpo lleva el token.
func comprobarSinToken(t *testing.T, registro *bytes.Buffer, cuerpos ...string) {
	t.Helper()
	if strings.Contains(registro.String(), tokenSecreto) {
		t.Errorf("el registro contiene el token: %q", registro.String())
	}
	for _, cuerpo := range cuerpos {
		if strings.Contains(cuerpo, tokenSecreto) {
			t.Errorf("un cuerpo contiene el token: %q", cuerpo)
		}
	}
}

func TestNuevoYRegistrar(t *testing.T) {
	almacen, _ := sesionNueva(t, nil)
	cliente := clientePlexPrueba()
	l := Nuevo(almacen, cliente, true)
	if l.BaseLRCLIB != "https://lrclib.net" {
		t.Errorf("BaseLRCLIB = %q", l.BaseLRCLIB)
	}
	if l.HTTP == nil || l.HTTP == cliente.HTTP {
		t.Errorf("HTTP = %p; se esperaba uno propio", l.HTTP)
	}
	if l.plazoMetadatos != 15*time.Second || l.plazoFlujo != 8*time.Second || l.plazoLRCLIB != 8*time.Second {
		t.Errorf("plazos = %v, %v, %v", l.plazoMetadatos, l.plazoFlujo, l.plazoLRCLIB)
	}
	if l.cache == nil || len(l.cache) != 0 {
		t.Errorf("cache = %v; se esperaba vacía y no nil", l.cache)
	}
	if !l.LetrasFuera {
		t.Error("LetrasFuera = false; se esperaba true")
	}
	if Nuevo(almacen, cliente, false).LetrasFuera {
		t.Error("con false, LetrasFuera debería ser false")
	}

	enrutador := web.NuevoEnrutador()
	l.Registrar(enrutador)
	casos := []struct {
		metodo string
		ruta   string
		xgb    bool
	}{
		{http.MethodPost, "/api/lyrics/1", true},
		{http.MethodGet, "/api/lyrics/", false},
		{http.MethodGet, "/api/lyrics/1/2", false},
	}
	for _, caso := range casos {
		req := httptest.NewRequest(caso.metodo, caso.ruta, nil)
		if caso.xgb {
			req.Header.Set("X-GB", "1")
		}
		if enrutador.Atender(httptest.NewRecorder(), req) {
			t.Errorf("%s %s casó con una ruta", caso.metodo, caso.ruta)
		}
	}
}

func TestSinSesion(t *testing.T) {
	registro := capturarRegistro(t)
	p, srv := nuevoPlexPruebas(t, tokenSecreto, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, pistaJSON(t, map[string]any{"title": "T"}))
	})
	almacen, _ := sesionNueva(t, &plex.Servidor{BaseURI: srv.URL, Token: tokenSecreto})
	l := letrasPrueba(almacen)

	rec := pedirLetra(t, l, "", "/api/lyrics/1")
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("estado = %d; se esperaba 401", rec.Code)
	}
	if rec.Body.String() != `{"error":"Sesión sin servidor Plex configurado"}` {
		t.Errorf("cuerpo = %q", rec.Body.String())
	}

	almacen2, id2 := sesionNueva(t, nil)
	rec2 := pedirLetra(t, letrasPrueba(almacen2), id2, "/api/lyrics/1")
	if rec2.Code != http.StatusUnauthorized || rec2.Body.String() != `{"error":"Sesión sin servidor Plex configurado"}` {
		t.Errorf("sin Server: estado %d, cuerpo %q", rec2.Code, rec2.Body.String())
	}
	if len(p.vistas()) != 0 {
		t.Errorf("Plex recibió %d peticiones; se esperaba ninguna", len(p.vistas()))
	}
	comprobarSinToken(t, registro, rec.Body.String(), rec2.Body.String())
}

func TestClaveDeRuta(t *testing.T) {
	registro := capturarRegistro(t)
	p, srv := nuevoPlexPruebas(t, tokenSecreto, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, pistaJSON(t, map[string]any{"title": "T"}))
	})
	almacen, id := sesionNueva(t, &plex.Servidor{BaseURI: srv.URL, Token: tokenSecreto})
	l := letrasPrueba(almacen)

	rec := pedirLetra(t, l, id, "/api/lyrics/12%203%2F%C3%A1")
	if rec.Code != http.StatusOK {
		t.Fatalf("estado = %d", rec.Code)
	}
	if rec.Body.String() != `{"hay":false,"buscadoFuera":false}` {
		t.Errorf("cuerpo = %q", rec.Body.String())
	}
	if got := p.vistas(); !reflect.DeepEqual(got, []string{"/library/metadata/12%203%2F%C3%A1"}) {
		t.Errorf("pedidas = %q", got)
	}
	if _, ok := l.leer(claveCache(plex.Servidor{BaseURI: srv.URL}, "12 3/á")); !ok {
		t.Error("la clave descodificada no quedó en la caché")
	}
	comprobarSinToken(t, registro, rec.Body.String())
}

func TestConsultaDePistaFalla(t *testing.T) {
	registro := capturarRegistro(t)
	casos := []struct {
		nombre  string
		atender func(w http.ResponseWriter, r *http.Request)
		plazo   time.Duration
		cerrado bool
	}{
		{"500", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) }, 0, false},
		{"cuerpo malo", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{mal`) }, 0, false},
		{"lista", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `[]`) }, 0, false},
		{"nulo", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `null`) }, 0, false},
		{"objeto vacío", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{}`) }, 0, false},
		{"media container nulo", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{"MediaContainer":null}`) }, 0, false},
		{"sin cuerpo", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }, 0, false},
		{"sin respuesta", func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }, 50 * time.Millisecond, false},
		{"servidor cerrado", func(w http.ResponseWriter, r *http.Request) {}, 0, true},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			_, srv := nuevoPlexPruebas(t, tokenSecreto, caso.atender)
			if caso.cerrado {
				srv.Close()
			}
			almacen, id := sesionNueva(t, &plex.Servidor{BaseURI: srv.URL, Token: tokenSecreto})
			l := letrasPrueba(almacen)
			if caso.plazo != 0 {
				l.plazoMetadatos = caso.plazo
			}
			rec := pedirLetra(t, l, id, "/api/lyrics/1")
			if rec.Code != http.StatusBadGateway || rec.Body.String() != `{"error":"No se pudo consultar la pista"}` {
				t.Fatalf("estado %d, cuerpo %q", rec.Code, rec.Body.String())
			}
			if _, ok := l.leer(claveCache(plex.Servidor{BaseURI: srv.URL}, "1")); ok {
				t.Error("el 502 quedó guardado en la caché")
			}
		})
	}

	t.Run("no se guarda", func(t *testing.T) {
		_, srvMalo := nuevoPlexPruebas(t, tokenSecreto, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(500)
		})
		almacen, id := sesionNueva(t, &plex.Servidor{BaseURI: srvMalo.URL, Token: tokenSecreto})
		l := letrasPrueba(almacen)
		if rec := pedirLetra(t, l, id, "/api/lyrics/1"); rec.Code != http.StatusBadGateway {
			t.Fatalf("estado = %d", rec.Code)
		}
		pBueno, srvBueno := nuevoPlexPruebas(t, tokenSecreto, func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, pistaJSON(t, map[string]any{"title": "T"}))
		})
		almacen.Actualizar(id, func(s *sesiones.Sesion) {
			s.Server = &plex.Servidor{BaseURI: srvBueno.URL, Token: tokenSecreto}
		})
		rec := pedirLetra(t, l, id, "/api/lyrics/1")
		if rec.Code != http.StatusOK {
			t.Fatalf("segunda vez: estado = %d", rec.Code)
		}
		if len(pBueno.vistas()) == 0 {
			t.Fatal("no se volvió a pedir la pista tras el 502")
		}
	})
	comprobarSinToken(t, registro)
}

func TestPistaNoEncontrada(t *testing.T) {
	registro := capturarRegistro(t)
	cuerpos := []string{
		`{"MediaContainer":{}}`,
		`{"MediaContainer":{"Metadata":[]}}`,
		`{"MediaContainer":{"Metadata":null}}`,
		`{"MediaContainer":{"Metadata":[null]}}`,
	}
	for i, cuerpo := range cuerpos {
		t.Run("caso "+strconv.Itoa(i), func(t *testing.T) {
			_, srv := nuevoPlexPruebas(t, tokenSecreto, func(w http.ResponseWriter, r *http.Request) {
				io.WriteString(w, cuerpo)
			})
			almacen, id := sesionNueva(t, &plex.Servidor{BaseURI: srv.URL, Token: tokenSecreto})
			l := letrasPrueba(almacen)
			rec := pedirLetra(t, l, id, "/api/lyrics/1")
			if rec.Code != http.StatusNotFound || rec.Body.String() != `{"error":"Pista no encontrada"}` {
				t.Fatalf("estado %d, cuerpo %q", rec.Code, rec.Body.String())
			}
			if _, ok := l.leer(claveCache(plex.Servidor{BaseURI: srv.URL}, "1")); ok {
				t.Error("el 404 quedó guardado")
			}
		})
	}
	comprobarSinToken(t, registro)
}

func TestLetraDeFichero(t *testing.T) {
	registro := capturarRegistro(t)
	d := filepath.ToSlash(t.TempDir())
	if err := os.WriteFile(d+"/tema.lrc", []byte("[00:12.34]Hola"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(d+"/tema.flac", []byte("audio"), 0o644); err != nil {
		t.Fatal(err)
	}
	lr, srvLR := nuevoLRCLIB(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("LRCLIB no debía recibir petición")
	})
	p, srv := nuevoPlexPruebas(t, tokenSecreto, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/s/a" {
			t.Error("el flujo /s/a no debía pedirse")
		}
		io.WriteString(w, pistaJSON(t, map[string]any{
			"title":            "Tema",
			"grandparentTitle": "Artista",
			"Media": []any{map[string]any{"Part": []any{map[string]any{
				"file":   d + "/tema.flac",
				"Stream": []any{map[string]any{"streamType": 4, "key": "/s/a", "format": "lrc"}},
			}}}},
		}))
	})
	almacen, id := sesionNueva(t, &plex.Servidor{BaseURI: srv.URL, Token: tokenSecreto})
	l := letrasPrueba(almacen)
	l.LetrasFuera = true
	l.BaseLRCLIB = srvLR.URL
	l.Traductor = carpetas.Fuente(func() carpetas.Traductor {
		return carpetas.Nuevo([]carpetas.Par{{Plex: d, Local: d}})
	})

	rec := pedirLetra(t, l, id, "/api/lyrics/1")
	if rec.Code != http.StatusOK {
		t.Fatalf("estado = %d", rec.Code)
	}
	if rec.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Errorf("Content-Type = %q", rec.Header().Get("Content-Type"))
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q", rec.Header().Get("Cache-Control"))
	}
	esperado := `{"hay":true,"sincronizada":true,"fuente":"fichero","lineas":[{"t":12.34,"x":"Hola"}]}`
	if rec.Body.String() != esperado {
		t.Errorf("cuerpo = %q; se esperaba %q", rec.Body.String(), esperado)
	}
	if len(lr.vistas()) != 0 {
		t.Errorf("LRCLIB recibió %d peticiones", len(lr.vistas()))
	}
	if got := p.vistas(); !reflect.DeepEqual(got, []string{"/library/metadata/1"}) {
		t.Errorf("pedidas = %q", got)
	}
	comprobarSinToken(t, registro, rec.Body.String())
}

func TestCascadaDeFuentes(t *testing.T) {
	registro := capturarRegistro(t)
	d := filepath.ToSlash(t.TempDir())
	if err := os.WriteFile(d+"/uno.lrc", []byte("[00:01]Uno"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(d+"/uno.flac", []byte("audio"), 0o644); err != nil {
		t.Fatal(err)
	}
	lr, srvLR := nuevoLRCLIB(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("LRCLIB no debía recibir petición")
	})
	p, srv := nuevoPlexPruebas(t, tokenSecreto, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/s/d":
			w.WriteHeader(http.StatusNotFound)
		case "/s/a":
			io.WriteString(w, "Hola")
		default:
			io.WriteString(w, pistaJSON(t, map[string]any{
				"title":            "Tema",
				"grandparentTitle": "Artista",
				"Media": []any{
					map[string]any{"Part": []any{map[string]any{
						"file": d + "/uno.flac",
						"Stream": []any{
							map[string]any{"streamType": 4, "key": "/s/a", "format": "txt"},
							map[string]any{"streamType": "4", "key": "/s/b", "format": "lrc"},
							map[string]any{"streamType": 4, "key": "", "format": "lrc"},
							map[string]any{"streamType": 4, "format": "lrc"},
							map[string]any{"streamType": 3, "key": "/s/c", "format": "lrc"},
						},
					}}},
					map[string]any{"Part": []any{
						map[string]any{"file": "", "Stream": []any{}},
						map[string]any{"file": d + "/dos.flac", "Stream": []any{
							map[string]any{"streamType": 4, "key": "/s/d", "codec": "lrc"},
						}},
					}},
				},
			}))
		}
	})
	almacen, id := sesionNueva(t, &plex.Servidor{BaseURI: srv.URL, Token: tokenSecreto})
	l := letrasPrueba(almacen)
	l.LetrasFuera = true
	l.BaseLRCLIB = srvLR.URL

	rec := pedirLetra(t, l, id, "/api/lyrics/1")
	if rec.Code != http.StatusOK {
		t.Fatalf("estado = %d", rec.Code)
	}
	esperado := `{"hay":true,"sincronizada":false,"fuente":"plex","lineas":[{"x":"Hola"}]}`
	if rec.Body.String() != esperado {
		t.Errorf("cuerpo = %q; se esperaba %q", rec.Body.String(), esperado)
	}
	vistas := p.vistas()
	if len(vistas) != 3 || vistas[0] != "/library/metadata/1" ||
		!reflect.DeepEqual(vistas[1:], []string{"/s/d", "/s/a"}) {
		t.Errorf("pedidas = %q; se esperaba la pista, /s/d y /s/a", vistas)
	}
	if len(lr.vistas()) != 0 {
		t.Errorf("LRCLIB recibió %d peticiones", len(lr.vistas()))
	}
	comprobarSinToken(t, registro, rec.Body.String())
}

func TestLetraDeLRCLIB(t *testing.T) {
	registro := capturarRegistro(t)
	casos := []struct {
		clave     string
		pista     map[string]any
		requestUI string
	}{
		{"c1", map[string]any{"title": "Tema", "grandparentTitle": "Artista", "parentTitle": "Disco", "duration": 150500},
			"/api/get?artist_name=Artista&track_name=Tema&album_name=Disco&duration=151"},
		{"c2", map[string]any{"title": "Tema", "originalTitle": "Otro", "grandparentTitle": "Artista", "parentTitle": "Disco", "duration": 150500},
			"/api/get?artist_name=Otro&track_name=Tema&album_name=Disco&duration=151"},
		{"c3", map[string]any{"title": "Tema", "grandparentTitle": "Artista", "duration": "150500"},
			"/api/get?artist_name=Artista&track_name=Tema&album_name=&duration=0"},
	}
	for _, caso := range casos {
		t.Run(caso.clave, func(t *testing.T) {
			lr, srvLR := nuevoLRCLIB(t, func(w http.ResponseWriter, r *http.Request) {
				io.WriteString(w, `{"syncedLyrics":"[00:01]x"}`)
			})
			_, srv := nuevoPlexPruebas(t, tokenSecreto, func(w http.ResponseWriter, r *http.Request) {
				io.WriteString(w, pistaJSON(t, caso.pista))
			})
			almacen, id := sesionNueva(t, &plex.Servidor{BaseURI: srv.URL, Token: tokenSecreto})
			l := letrasPrueba(almacen)
			l.LetrasFuera = true
			l.BaseLRCLIB = srvLR.URL

			rec := pedirLetra(t, l, id, "/api/lyrics/"+caso.clave)
			esperado := `{"hay":true,"sincronizada":true,"fuente":"lrclib","lineas":[{"t":1,"x":"x"}]}`
			if rec.Body.String() != esperado {
				t.Errorf("cuerpo = %q; se esperaba %q", rec.Body.String(), esperado)
			}
			vistas := lr.vistas()
			if len(vistas) != 1 || vistas[0].url != "https://lrclib.net"+caso.requestUI {
				t.Errorf("LRCLIB = %v; se esperaba %s", vistas, caso.requestUI)
			}
		})
	}
	comprobarSinToken(t, registro)
}

func TestSinLetra(t *testing.T) {
	registro := capturarRegistro(t)
	casos := []struct {
		nombre      string
		clave       string
		pista       map[string]any
		letrasFuera bool
		llega       bool
		esperado    string
	}{
		{"404", "s1", map[string]any{"title": "Tema", "grandparentTitle": "Artista"}, true, true, `{"hay":false,"buscadoFuera":true}`},
		{"apagado", "s2", map[string]any{"title": "Tema", "grandparentTitle": "Artista"}, false, false, `{"hay":false,"buscadoFuera":false}`},
		{"sin título", "s3", map[string]any{"grandparentTitle": "Artista"}, true, false, `{"hay":false,"buscadoFuera":true}`},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			lr, srvLR := nuevoLRCLIB(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusNotFound)
			})
			_, srv := nuevoPlexPruebas(t, tokenSecreto, func(w http.ResponseWriter, r *http.Request) {
				io.WriteString(w, pistaJSON(t, caso.pista))
			})
			almacen, id := sesionNueva(t, &plex.Servidor{BaseURI: srv.URL, Token: tokenSecreto})
			l := letrasPrueba(almacen)
			l.LetrasFuera = caso.letrasFuera
			l.BaseLRCLIB = srvLR.URL

			rec := pedirLetra(t, l, id, "/api/lyrics/"+caso.clave)
			if rec.Body.String() != caso.esperado {
				t.Errorf("cuerpo = %q; se esperaba %q", rec.Body.String(), caso.esperado)
			}
			if caso.llega {
				if len(lr.vistas()) != 1 {
					t.Errorf("LRCLIB recibió %d peticiones; se esperaba una", len(lr.vistas()))
				}
			} else if len(lr.vistas()) != 0 {
				t.Errorf("LRCLIB recibió %d peticiones; se esperaba ninguna", len(lr.vistas()))
			}
		})
	}
	comprobarSinToken(t, registro)
}

func TestCache(t *testing.T) {
	registro := capturarRegistro(t)
	p1, srv1 := nuevoPlexPruebas(t, tokenSecreto, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, pistaJSON(t, map[string]any{"title": "T"}))
	})
	almacen, id := sesionNueva(t, &plex.Servidor{BaseURI: srv1.URL, Token: tokenSecreto, MachineID: "m"})
	l := letrasPrueba(almacen)

	rec := pedirLetra(t, l, id, "/api/lyrics/1")
	esperado := `{"hay":false,"buscadoFuera":false}`
	if rec.Body.String() != esperado {
		t.Fatalf("cuerpo = %q", rec.Body.String())
	}
	rec2 := pedirLetra(t, l, id, "/api/lyrics/1")
	if rec2.Body.String() != esperado {
		t.Errorf("segunda vez: cuerpo = %q", rec2.Body.String())
	}
	if got := p1.vistas(); len(got) != 1 {
		t.Errorf("Plex recibió %d consultas de la pista; se esperaba una", len(got))
	}

	srv1.Close()
	if rec3 := pedirLetra(t, l, id, "/api/lyrics/1"); rec3.Code != http.StatusOK || rec3.Body.String() != esperado {
		t.Errorf("con el Plex cerrado: estado %d, cuerpo %q", rec3.Code, rec3.Body.String())
	}

	p2, srv2 := nuevoPlexPruebas(t, tokenSecreto, func(w http.ResponseWriter, r *http.Request) {
		t.Error("el segundo Plex no debía recibir petición")
	})
	almacen.Actualizar(id, func(s *sesiones.Sesion) {
		s.Server = &plex.Servidor{BaseURI: srv2.URL, Token: tokenSecreto, MachineID: "m"}
	})
	if rec4 := pedirLetra(t, l, id, "/api/lyrics/1"); rec4.Code != http.StatusOK || rec4.Body.String() != esperado {
		t.Errorf("con otro BaseURI: estado %d, cuerpo %q", rec4.Code, rec4.Body.String())
	}
	if len(p2.vistas()) != 0 {
		t.Errorf("el segundo Plex recibió %d peticiones", len(p2.vistas()))
	}

	if rec5 := pedirLetra(t, l, "", "/api/lyrics/1"); rec5.Code != http.StatusUnauthorized {
		t.Errorf("sin cookie: estado = %d; se esperaba 401", rec5.Code)
	}
	comprobarSinToken(t, registro, rec.Body.String(), rec2.Body.String())
}

func TestGuardarYLeer(t *testing.T) {
	l := &Letras{cache: make(map[string]any)}
	for i := 0; i < TopeCache; i++ {
		l.guardar("k"+strconv.Itoa(i), i)
	}
	if len(l.cache) != TopeCache || len(l.orden) != TopeCache {
		t.Fatalf("cache = %d, orden = %d; se esperaban %d", len(l.cache), len(l.orden), TopeCache)
	}
	l.guardar("k500", 500)
	if _, ok := l.leer("k0"); ok {
		t.Error("k0 no se echó al llegar a k500")
	}
	if len(l.cache) != TopeCache {
		t.Errorf("cache = %d; se esperaba %d", len(l.cache), TopeCache)
	}

	l2 := &Letras{cache: make(map[string]any)}
	for i := 0; i < TopeCache; i++ {
		l2.guardar("k"+strconv.Itoa(i), i)
	}
	l2.guardar("k1", 111)
	if _, ok := l2.leer("k0"); ok {
		t.Error("k0 no se echó al reguardar k1")
	}
	if v, ok := l2.leer("k1"); !ok || v != 111 {
		t.Errorf("k1 = %v, %v", v, ok)
	}
	if len(l2.cache) != TopeCache-1 {
		t.Errorf("cache = %d; se esperaba %d", len(l2.cache), TopeCache-1)
	}
	l2.guardar("k500", 500)
	if len(l2.cache) != TopeCache {
		t.Errorf("cache = %d; se esperaba %d", len(l2.cache), TopeCache)
	}
	l2.guardar("k501", 501)
	if _, ok := l2.leer("k1"); ok {
		t.Error("k1 no se echó al llegar a k501")
	}
	if _, ok := l2.leer("k2"); !ok {
		t.Error("k2 no debería haberse echado")
	}
}

func TestCacheConcurrente(t *testing.T) {
	l := &Letras{cache: make(map[string]any)}
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 1000; i++ {
				clave := "g" + strconv.Itoa(g) + "-" + strconv.Itoa(i)
				l.guardar(clave, i)
				l.leer(clave)
			}
		}(g)
	}
	wg.Wait()

	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.cache) != TopeCache || len(l.orden) != TopeCache {
		t.Fatalf("cache = %d, orden = %d; se esperaban %d", len(l.cache), len(l.orden), TopeCache)
	}
	for _, clave := range l.orden {
		if _, ok := l.cache[clave]; !ok {
			t.Fatalf("la clave %q está en orden y no en cache", clave)
		}
	}
}

func TestClienteQueSeVa(t *testing.T) {
	registro := capturarRegistro(t)
	ctx, cancelar := context.WithCancel(context.Background())
	defer cancelar()

	_, srvLR := nuevoLRCLIB(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	var llamadas int32
	p, srv := nuevoPlexPruebas(t, tokenSecreto, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/library/metadata/1":
			io.WriteString(w, pistaJSON(t, map[string]any{
				"title":            "Tema",
				"grandparentTitle": "Artista",
				"Media": []any{map[string]any{"Part": []any{map[string]any{
					"file":   "",
					"Stream": []any{map[string]any{"streamType": 4, "key": "/s/a", "format": "txt"}},
				}}}},
			}))
		case "/s/a":
			if atomic.AddInt32(&llamadas, 1) == 1 {
				cancelar()
				<-r.Context().Done()
				return
			}
			w.WriteHeader(http.StatusNotFound)
		}
	})
	almacen, id := sesionNueva(t, &plex.Servidor{BaseURI: srv.URL, Token: tokenSecreto})
	l := letrasPrueba(almacen)
	l.LetrasFuera = true
	l.BaseLRCLIB = srvLR.URL

	enrutador := web.NuevoEnrutador()
	l.Registrar(enrutador)
	req := httptest.NewRequest(http.MethodGet, "/api/lyrics/1", nil).WithContext(ctx)
	req.Header.Set("Cookie", "gbsid="+id)
	rec := httptest.NewRecorder()
	enrutador.Atender(rec, req)
	if rec.Body.Len() != 0 || rec.Header().Get("Content-Type") != "" {
		t.Errorf("se escribió algo: cuerpo %q, Content-Type %q", rec.Body.String(), rec.Header().Get("Content-Type"))
	}
	if _, ok := l.leer("1"); ok {
		t.Error("la respuesta se guardó con el cliente ido")
	}

	rec2 := pedirLetra(t, l, id, "/api/lyrics/1")
	if rec2.Code != http.StatusOK || rec2.Body.String() != `{"hay":false,"buscadoFuera":true}` {
		t.Errorf("segunda petición: estado %d, cuerpo %q", rec2.Code, rec2.Body.String())
	}
	metadatos := 0
	for _, vista := range p.vistas() {
		if vista == "/library/metadata/1" {
			metadatos++
		}
	}
	if metadatos != 2 {
		t.Errorf("consultas de la pista = %d; se esperaban dos", metadatos)
	}
	comprobarSinToken(t, registro, rec.Body.String(), rec2.Body.String())
}
