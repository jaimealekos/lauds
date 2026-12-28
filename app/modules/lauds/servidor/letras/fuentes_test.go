package letras

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/plex"
)

// tokenSecreto es el token que ninguna prueba puede dejar escapar a un
// registro, un cuerpo de respuesta ni una petición a LRCLIB.
const tokenSecreto = "TOKEN-SECRETO"

// clientePlexPrueba es el cliente de Plex de las pruebas: sin reutilización de
// conexiones, para que un Hijack+Close de verdad corte la petición.
func clientePlexPrueba() *plex.Cliente {
	c := plex.Nuevo("id-prueba")
	c.HTTP = &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	return c
}

// capturarRegistro redirige el registro a un buffer; lo restaura al terminar.
func capturarRegistro(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	banderas := log.Flags()
	log.SetOutput(&buf)
	log.SetFlags(0)
	t.Cleanup(func() {
		log.SetOutput(os.Stderr)
		log.SetFlags(banderas)
	})
	return &buf
}

// plexPruebas es un Plex de pruebas que apunta las peticiones en orden.
type plexPruebas struct {
	t       *testing.T
	token   string
	atender func(w http.ResponseWriter, r *http.Request)

	mu      sync.Mutex
	pedidas []string
}

// nuevoPlexPruebas levanta el Plex de pruebas; token vacío no lo comprueba.
func nuevoPlexPruebas(t *testing.T, token string, atender func(w http.ResponseWriter, r *http.Request)) (*plexPruebas, *httptest.Server) {
	t.Helper()
	p := &plexPruebas{t: t, token: token, atender: atender}
	srv := httptest.NewServer(http.HandlerFunc(p.servir))
	t.Cleanup(srv.Close)
	return p, srv
}

func (p *plexPruebas) servir(w http.ResponseWriter, r *http.Request) {
	if p.token != "" && r.Header.Get("X-Plex-Token") != p.token {
		p.t.Errorf("X-Plex-Token = %q; se esperaba %q", r.Header.Get("X-Plex-Token"), p.token)
	}
	p.mu.Lock()
	p.pedidas = append(p.pedidas, r.RequestURI)
	p.mu.Unlock()
	p.atender(w, r)
}

func (p *plexPruebas) vistas() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	salida := make([]string, len(p.pedidas))
	copy(salida, p.pedidas)
	return salida
}

// peticionLRCLIB es una petición recibida por el LRCLIB de pruebas.
type peticionLRCLIB struct {
	url       string
	consulta  map[string]string
	userAgent string
}

// lrclibPruebas es un LRCLIB de pruebas que apunta las peticiones.
type lrclibPruebas struct {
	t       *testing.T
	atender func(w http.ResponseWriter, r *http.Request)

	mu         sync.Mutex
	peticiones []peticionLRCLIB
}

// nuevoLRCLIB levanta el LRCLIB de pruebas.
func nuevoLRCLIB(t *testing.T, atender func(w http.ResponseWriter, r *http.Request)) (*lrclibPruebas, *httptest.Server) {
	t.Helper()
	l := &lrclibPruebas{t: t, atender: atender}
	srv := httptest.NewServer(http.HandlerFunc(l.servir))
	t.Cleanup(srv.Close)
	return l, srv
}

func (l *lrclibPruebas) servir(w http.ResponseWriter, r *http.Request) {
	consulta := make(map[string]string)
	for clave, valores := range r.URL.Query() {
		if len(valores) > 0 {
			consulta[clave] = valores[0]
		}
	}
	for nombre, valores := range r.Header {
		if strings.HasPrefix(nombre, "X-Plex-") {
			l.t.Errorf("LRCLIB recibió la cabecera %q", nombre)
		}
		for _, valor := range valores {
			if strings.Contains(valor, tokenSecreto) {
				l.t.Errorf("LRCLIB recibió el token en la cabecera %q", nombre)
			}
		}
	}
	if strings.Contains(r.RequestURI, tokenSecreto) {
		l.t.Errorf("LRCLIB recibió el token en la URL: %q", r.RequestURI)
	}
	l.mu.Lock()
	l.peticiones = append(l.peticiones, peticionLRCLIB{
		url:       "https://lrclib.net" + r.RequestURI,
		consulta:  consulta,
		userAgent: r.Header.Get("User-Agent"),
	})
	l.mu.Unlock()
	l.atender(w, r)
}

func (l *lrclibPruebas) vistas() []peticionLRCLIB {
	l.mu.Lock()
	defer l.mu.Unlock()
	salida := make([]peticionLRCLIB, len(l.peticiones))
	copy(salida, l.peticiones)
	return salida
}

// cortarConexion simula un fallo de red con Hijack y Close.
func cortarConexion(w http.ResponseWriter) {
	if h, _, err := w.(http.Hijacker).Hijack(); err == nil {
		h.Close()
	}
}

// TestLetraDePlexVectores recorre los vectores de letraDePlex.
func TestLetraDePlexVectores(t *testing.T) {
	for i, v := range leerVectores(t).LetraDePlex {
		t.Run("caso "+strconv.Itoa(i), func(t *testing.T) {
			var flujos []flujoPlex
			if err := json.Unmarshal(v.Streams, &flujos); err != nil {
				t.Fatalf("no se pudieron analizar los streams: %v", err)
			}
			p, srv := nuevoPlexPruebas(t, "t", func(w http.ResponseWriter, r *http.Request) {
				respuesta, ok := v.Respuestas[r.URL.Path]
				if !ok {
					cortarConexion(w)
					return
				}
				if !respuesta.Ok {
					w.WriteHeader(http.StatusNotFound)
					io.WriteString(w, respuesta.Cuerpo)
					return
				}
				io.WriteString(w, respuesta.Cuerpo)
			})
			l := &Letras{Plex: clientePlexPrueba(), plazoFlujo: PlazoFlujo}
			resultado, _ := l.letraDePlex(context.Background(), plex.Servidor{BaseURI: srv.URL, Token: "t"}, flujos)
			igualQueElVector(t, resultado, v.Salida)
			if got := p.vistas(); !reflect.DeepEqual(got, v.Pedidas) {
				t.Fatalf("pedidas = %q; se esperaban %q", got, v.Pedidas)
			}
		})
	}
}

// TestLetraDeFueraVectores recorre los vectores de letraDeFuera.
func TestLetraDeFueraVectores(t *testing.T) {
	for i, v := range leerVectores(t).LetraDeFuera {
		t.Run("caso "+strconv.Itoa(i), func(t *testing.T) {
			lr, srv := nuevoLRCLIB(t, func(w http.ResponseWriter, r *http.Request) {
				if v.Respuesta.Falla {
					cortarConexion(w)
					return
				}
				if !v.Respuesta.Ok {
					w.WriteHeader(http.StatusNotFound)
					io.WriteString(w, v.Respuesta.Cuerpo)
					return
				}
				io.WriteString(w, v.Respuesta.Cuerpo)
			})
			l := &Letras{
				LetrasFuera: true,
				BaseLRCLIB:  srv.URL,
				HTTP:        &http.Client{Transport: &http.Transport{DisableKeepAlives: true}},
				plazoLRCLIB: PlazoLRCLIB,
			}
			resultado, _ := l.letraDeFuera(context.Background(), v.Artista, v.Tema, v.Album, v.Segundos)
			igualQueElVector(t, resultado, v.Salida)

			vistas := lr.vistas()
			if v.Peticion == nil {
				if len(vistas) != 0 {
					t.Fatalf("LRCLIB recibió %d peticiones; se esperaba ninguna", len(vistas))
				}
				return
			}
			if len(vistas) != 1 {
				t.Fatalf("LRCLIB recibió %d peticiones; se esperaba una", len(vistas))
			}
			got := vistas[0]
			if got.url != v.Peticion.URL {
				t.Errorf("url = %q; se esperaba %q", got.url, v.Peticion.URL)
			}
			if !reflect.DeepEqual(got.consulta, v.Peticion.Consulta) {
				t.Errorf("consulta = %v; se esperaba %v", got.consulta, v.Peticion.Consulta)
			}
			if got.userAgent != v.Peticion.UserAgent {
				t.Errorf("User-Agent = %q; se esperaba %q", got.userAgent, v.Peticion.UserAgent)
			}
		})
	}
}

func TestAyudantes(t *testing.T) {
	if got := textoDe("a"); got != "a" {
		t.Errorf("textoDe(\"a\") = %q", got)
	}
	for _, v := range []any{nil, 5.0, true, []any{}, map[string]any{}} {
		if got := textoDe(v); got != "" {
			t.Errorf("textoDe(%v) = %q; se esperaba \"\"", v, got)
		}
	}

	if n, ok := numeroDe(5.0); !ok || n != 5 {
		t.Errorf("numeroDe(5.0) = (%v, %v)", n, ok)
	}
	for _, v := range []any{"5", nil, true} {
		if n, ok := numeroDe(v); ok || n != 0 {
			t.Errorf("numeroDe(%v) = (%v, %v); se esperaba (0, false)", v, n, ok)
		}
	}

	for _, v := range []any{nil, false, 0.0, ""} {
		if esVerdadero(v) {
			t.Errorf("esVerdadero(%v) = true", v)
		}
	}
	for _, v := range []any{true, -1.0, "no", []any{}, map[string]any{}} {
		if !esVerdadero(v) {
			t.Errorf("esVerdadero(%v) = false", v)
		}
	}

	if got := textoEntero(0); got != "0" {
		t.Errorf("textoEntero(0) = %q", got)
	}
	if got := textoEntero(math.Copysign(0, -1)); got != "0" {
		t.Errorf("textoEntero(-0) = %q", got)
	}
	if got := textoEntero(-150); got != "-150" {
		t.Errorf("textoEntero(-150) = %q", got)
	}
	if got := textoEntero(1e20); got != "100000000000000000000" {
		t.Errorf("textoEntero(1e20) = %q", got)
	}
	if got := textoEntero(1e21); got != "1e+21" {
		t.Errorf("textoEntero(1e21) = %q", got)
	}
	if got := textoEntero(-1e21); got != "-1e+21" {
		t.Errorf("textoEntero(-1e21) = %q", got)
	}

	if got := codificarFormulario("a~b*c x!'()-._ñ"); got != "a%7Eb*c+x%21%27%28%29-._%C3%B1" {
		t.Errorf("codificarFormulario = %q", got)
	}
}

func TestLetraDeDisco(t *testing.T) {
	d := filepath.ToSlash(t.TempDir())
	escribir := func(ruta string, datos []byte) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(ruta), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(ruta, datos, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	casos := []struct {
		nombre   string
		ruta     string
		esperado json.RawMessage
	}{
		{"vacía", "", json.RawMessage(`null`)},
		{"inexistente", d + "/nada/tema.flac", json.RawMessage(`null`)},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			igualQueElVector(t, letraDeDisco(caso.ruta), caso.esperado)
		})
	}

	escribir(d+"/a/tema.lrc", []byte("[00:12.34]Hola"))
	escribir(d+"/b/tema.txt", []byte("[00:01]Hola"))
	escribir(d+"/c/tema.lrc", []byte("Instrumental"))
	escribir(d+"/c/tema.txt", []byte("Hola"))
	escribir(d+"/e/disco.v2/tema.lrc", []byte("[00:01]a"))
	if err := os.MkdirAll(d+"/f/tema.lrc", 0o755); err != nil {
		t.Fatal(err)
	}
	escribir(d+"/f/tema.txt", []byte("Hola"))
	escribir(d+"/g/tema.lrc", append([]byte{0xEF, 0xBB, 0xBF}, []byte("[00:01]Hola")...))
	escribir(d+"/h/tema.txt", []byte{'a', 0xFF, 'b'})
	for _, carpeta := range []string{"a", "b", "c", "e/disco.v2", "f", "g", "h"} {
		escribir(d+"/"+carpeta+"/tema.flac", []byte("audio"))
	}

	mas := []struct {
		nombre   string
		ruta     string
		esperado json.RawMessage
	}{
		{"lrc sincronizada", d + "/a/tema.flac",
			json.RawMessage(`{"hay":true,"sincronizada":true,"fuente":"fichero","lineas":[{"t":12.34,"x":"Hola"}]}`)},
		{"txt plana", d + "/b/tema.flac",
			json.RawMessage(`{"hay":true,"sincronizada":false,"fuente":"fichero","lineas":[{"x":"[00:01]Hola"}]}`)},
		{"lrc instrumental y txt", d + "/c/tema.flac",
			json.RawMessage(`{"hay":true,"sincronizada":false,"fuente":"fichero","lineas":[{"x":"Hola"}]}`)},
		{"punto en la carpeta sin extensión", d + "/e/disco.v2/tema", json.RawMessage(`null`)},
		{"punto en la carpeta con extensión", d + "/e/disco.v2/tema.flac",
			json.RawMessage(`{"hay":true,"sincronizada":true,"fuente":"fichero","lineas":[{"t":1,"x":"a"}]}`)},
		{"lrc es carpeta", d + "/f/tema.flac",
			json.RawMessage(`{"hay":true,"sincronizada":false,"fuente":"fichero","lineas":[{"x":"Hola"}]}`)},
		{"bom doble", d + "/g/tema.flac",
			json.RawMessage(`{"hay":true,"sincronizada":true,"fuente":"fichero","lineas":[{"t":1,"x":"Hola"}]}`)},
		{"byte inválido", d + "/h/tema.flac",
			json.RawMessage(`{"hay":true,"sincronizada":false,"fuente":"fichero","lineas":[{"x":"a\uFFFDb"}]}`)},
	}
	for _, caso := range mas {
		t.Run(caso.nombre, func(t *testing.T) {
			igualQueElVector(t, letraDeDisco(caso.ruta), caso.esperado)
		})
	}
}

// TestLetraDePlexCasos cubre los casos límite del flujo de Plex.
func TestLetraDePlexCasos(t *testing.T) {
	jsonPlex := func(interior string) string {
		return `{"MediaContainer":{"Lyrics":[` + interior + `]}}`
	}
	linea := func(interior string) string {
		return `{"Line":[` + interior + `]}`
	}

	l := &Letras{Plex: clientePlexPrueba(), plazoFlujo: PlazoFlujo}
	llamar := func(t *testing.T, cuerpo []byte, streams []flujoPlex) (*conLetra, *plexPruebas) {
		t.Helper()
		p, srv := nuevoPlexPruebas(t, tokenSecreto, func(w http.ResponseWriter, r *http.Request) {
			w.Write(cuerpo)
		})
		resultado, _ := l.letraDePlex(context.Background(), plex.Servidor{BaseURI: srv.URL, Token: tokenSecreto}, streams)
		return resultado, p
	}

	t.Run("bom y offset", func(t *testing.T) {
		datos := append([]byte{0xEF, 0xBB, 0xBF},
			[]byte(jsonPlex(linea(`{"startOffset":1000,"Span":[{"text":"Hola"}]}`)))...)
		resultado, _ := llamar(t, datos, []flujoPlex{{Key: "/p/a", Format: "txt"}})
		igualQueElVector(t, resultado,
			json.RawMessage(`{"hay":true,"sincronizada":true,"fuente":"plex","lineas":[{"t":1,"x":"Hola"}]}`))
	})

	t.Run("offset menos cero", func(t *testing.T) {
		resultado, _ := llamar(t,
			[]byte(jsonPlex(linea(`{"startOffset":-0,"Span":[{"text":"a"}]}`))),
			[]flujoPlex{{Key: "/p/a", Format: "txt"}})
		daLosBytes(t, resultado, `{"hay":true,"sincronizada":true,"fuente":"plex","lineas":[{"t":0,"x":"a"}]}`)
	})

	for _, caso := range []struct {
		nombre   string
		offset   string
		esperado string
	}{
		{"offset negativo", `-500`, `[{"x":"[-1:-0.50]x"}]`},
		{"offset enorme", `6e25`, `[{"x":"[1e+21:00.00]x"}]`},
		{"offset en texto", `"1000"`, `[{"x":"a"}]`},
	} {
		t.Run(caso.nombre, func(t *testing.T) {
			texto := `"x"`
			if caso.offset == `"1000"` {
				texto = `"a"`
			}
			resultado, _ := llamar(t,
				[]byte(jsonPlex(linea(`{"startOffset":`+caso.offset+`,"text":`+texto+`}`))),
				[]flujoPlex{{Key: "/p/a", Format: "txt"}})
			daLosBytes(t, resultado, `{"hay":true,"sincronizada":false,"fuente":"plex","lineas":`+caso.esperado+`}`)
		})
	}

	t.Run("spans concatenados", func(t *testing.T) {
		resultado, _ := llamar(t,
			[]byte(jsonPlex(linea(`{"Span":[{"text":"Ho"},{"text":"la"}]},{"Span":[],"text":"Adiós"},{"Span":[{"text":""}],"text":"Tres"},{}`))),
			[]flujoPlex{{Key: "/p/a", Format: "txt"}})
		daLosBytes(t, resultado, `{"hay":true,"sincronizada":false,"fuente":"plex","lineas":[{"x":"Hola"},{"x":"Adiós"},{"x":"Tres"}]}`)
	})

	t.Run("espacio duro antes del json", func(t *testing.T) {
		resultado, p := llamar(t,
			append([]byte{0xC2, 0xA0}, []byte(jsonPlex(linea(`{"text":"a"}`)))...),
			[]flujoPlex{{Key: "/p/a", Format: "txt"}})
		if resultado != nil {
			t.Fatalf("resultado = %+v; se esperaba nil", resultado)
		}
		if len(p.vistas()) != 1 {
			t.Fatalf("peticiones = %d; se esperaba una", len(p.vistas()))
		}
	})

	for _, caso := range []struct {
		nombre string
		cuerpo string
	}{
		{"linea nula", `{"MediaContainer":{"Lyrics":[{"Line":[null]}]}}`},
		{"span nulo", `{"MediaContainer":{"Lyrics":[{"Line":[{"Span":[null]}]}]}}`},
		{"linea vacía", `{"MediaContainer":{"Lyrics":[{"Line":[]}]}}`},
		{"lyrics no es objeto", `{"MediaContainer":{"Lyrics":[5]}}`},
	} {
		t.Run("flujo roto: "+caso.nombre, func(t *testing.T) {
			p, srv := nuevoPlexPruebas(t, tokenSecreto, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/p/a":
					io.WriteString(w, caso.cuerpo)
				case "/p/b":
					io.WriteString(w, "Hola")
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			})
			resultado, _ := l.letraDePlex(context.Background(), plex.Servidor{BaseURI: srv.URL, Token: tokenSecreto},
				[]flujoPlex{{Key: "/p/a", Format: "txt"}, {Key: "/p/b", Format: "txt"}})
			daLosBytes(t, resultado, `{"hay":true,"sincronizada":false,"fuente":"plex","lineas":[{"x":"Hola"}]}`)
			if got := p.vistas(); !reflect.DeepEqual(got, []string{"/p/a", "/p/b"}) {
				t.Fatalf("pedidas = %q", got)
			}
		})
	}

	t.Run("flujo roto: 500", func(t *testing.T) {
		p, srv := nuevoPlexPruebas(t, tokenSecreto, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/p/a":
				w.WriteHeader(http.StatusInternalServerError)
			case "/p/b":
				io.WriteString(w, "Hola")
			}
		})
		resultado, _ := l.letraDePlex(context.Background(), plex.Servidor{BaseURI: srv.URL, Token: tokenSecreto},
			[]flujoPlex{{Key: "/p/a", Format: "txt"}, {Key: "/p/b", Format: "txt"}})
		daLosBytes(t, resultado, `{"hay":true,"sincronizada":false,"fuente":"plex","lineas":[{"x":"Hola"}]}`)
		if got := p.vistas(); !reflect.DeepEqual(got, []string{"/p/a", "/p/b"}) {
			t.Fatalf("pedidas = %q", got)
		}
	})

	t.Run("plazo del flujo", func(t *testing.T) {
		_, srv := nuevoPlexPruebas(t, tokenSecreto, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/p/lento":
				<-r.Context().Done()
			case "/p/b":
				io.WriteString(w, "Hola")
			}
		})
		corto := &Letras{Plex: clientePlexPrueba(), plazoFlujo: 50 * time.Millisecond}
		inicio := time.Now()
		resultado, _ := corto.letraDePlex(context.Background(), plex.Servidor{BaseURI: srv.URL, Token: tokenSecreto},
			[]flujoPlex{{Key: "/p/lento", Format: "txt"}, {Key: "/p/b", Format: "txt"}})
		if transcurrido := time.Since(inicio); transcurrido > time.Second {
			t.Fatalf("tardó %v", transcurrido)
		}
		daLosBytes(t, resultado, `{"hay":true,"sincronizada":false,"fuente":"plex","lineas":[{"x":"Hola"}]}`)
	})

	t.Run("lrc primero y slice intacto", func(t *testing.T) {
		p, srv := nuevoPlexPruebas(t, tokenSecreto, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/p/b":
				w.WriteHeader(http.StatusNotFound)
			case "/p/a":
				io.WriteString(w, "Hola")
			}
		})
		flujos := []flujoPlex{{Key: "/p/a", Format: "txt"}, {Key: "/p/b", Format: "lrc"}}
		copia := append([]flujoPlex(nil), flujos...)
		resultado, _ := l.letraDePlex(context.Background(), plex.Servidor{BaseURI: srv.URL, Token: tokenSecreto}, flujos)
		daLosBytes(t, resultado, `{"hay":true,"sincronizada":false,"fuente":"plex","lineas":[{"x":"Hola"}]}`)
		if got := p.vistas(); !reflect.DeepEqual(got, []string{"/p/b", "/p/a"}) {
			t.Fatalf("pedidas = %q", got)
		}
		if !reflect.DeepEqual(flujos, copia) {
			t.Fatalf("el slice de quien llama cambió: %v", flujos)
		}
	})
}

// TestLetraDeFueraCasos cubre los casos límite de LRCLIB.
func TestLetraDeFueraCasos(t *testing.T) {
	registro := capturarRegistro(t)
	lr, srv := nuevoLRCLIB(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"instrumental":false,"syncedLyrics":"[00:01]x","plainLyrics":"x"}`)
	})
	l := &Letras{
		LetrasFuera: true,
		BaseLRCLIB:  srv.URL,
		HTTP:        &http.Client{Transport: &http.Transport{DisableKeepAlives: true}},
		plazoLRCLIB: PlazoLRCLIB,
	}

	resultado, _ := l.letraDeFuera(context.Background(), "a~b*c", "x y!'()", "ñ", 1)
	daLosBytes(t, resultado, `{"hay":true,"sincronizada":true,"fuente":"lrclib","lineas":[{"t":1,"x":"x"}]}`)
	vistas := lr.vistas()
	if len(vistas) != 1 {
		t.Fatalf("peticiones = %d; se esperaba una", len(vistas))
	}
	if vistas[0].url != "https://lrclib.net/api/get?artist_name=a%7Eb*c&track_name=x+y%21%27%28%29&album_name=%C3%B1&duration=1" {
		t.Fatalf("url = %q", vistas[0].url)
	}
	if vistas[0].userAgent != "lauds/0.2.0 (reproductor personal de Plex)" {
		t.Fatalf("User-Agent = %q", vistas[0].userAgent)
	}

	for _, caso := range []struct {
		nombre   string
		segundos float64
		duration string
	}{
		{"negativo redondeado", -150.5, "-150"},
		{"enorme", 1e21, "1e%2B21"},
	} {
		t.Run(caso.nombre, func(t *testing.T) {
			lr2, srv2 := nuevoLRCLIB(t, func(w http.ResponseWriter, r *http.Request) {
				io.WriteString(w, `{"syncedLyrics":"[00:01]x"}`)
			})
			l2 := &Letras{LetrasFuera: true, BaseLRCLIB: srv2.URL,
				HTTP: &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}, plazoLRCLIB: PlazoLRCLIB}
			l2.letraDeFuera(context.Background(), "A", "T", "D", caso.segundos)
			if len(lr2.vistas()) != 1 || !strings.Contains(lr2.vistas()[0].url, "duration="+caso.duration) {
				t.Fatalf("no se pidió duration=%s: %v", caso.duration, lr2.vistas())
			}
		})
	}

	t.Run("sin letras fuera", func(t *testing.T) {
		lr2, srv2 := nuevoLRCLIB(t, func(w http.ResponseWriter, r *http.Request) {})
		l2 := &Letras{LetrasFuera: false, BaseLRCLIB: srv2.URL,
			HTTP: &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}, plazoLRCLIB: PlazoLRCLIB}
		if got, _ := l2.letraDeFuera(context.Background(), "A", "T", "D", 1); got != nil {
			t.Fatalf("resultado = %+v", got)
		}
		if len(lr2.vistas()) != 0 {
			t.Fatalf("LRCLIB recibió %d peticiones", len(lr2.vistas()))
		}
	})

	t.Run("sin tema", func(t *testing.T) {
		lr2, srv2 := nuevoLRCLIB(t, func(w http.ResponseWriter, r *http.Request) {})
		l2 := &Letras{LetrasFuera: true, BaseLRCLIB: srv2.URL,
			HTTP: &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}, plazoLRCLIB: PlazoLRCLIB}
		if got, _ := l2.letraDeFuera(context.Background(), "A", "", "D", 1); got != nil {
			t.Fatalf("resultado = %+v", got)
		}
		if len(lr2.vistas()) != 0 {
			t.Fatalf("LRCLIB recibió %d peticiones", len(lr2.vistas()))
		}
	})

	t.Run("cuerpo bom", func(t *testing.T) {
		_, srv2 := nuevoLRCLIB(t, func(w http.ResponseWriter, r *http.Request) {
			w.Write(append([]byte{0xEF, 0xBB, 0xBF}, []byte(`{"syncedLyrics":"[00:01]x"}`)...))
		})
		l2 := &Letras{LetrasFuera: true, BaseLRCLIB: srv2.URL,
			HTTP: &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}, plazoLRCLIB: PlazoLRCLIB}
		daLosBytes(t, soloLetra(l2.letraDeFuera(context.Background(), "A", "T", "D", 1)),
			`{"hay":true,"sincronizada":true,"fuente":"lrclib","lineas":[{"t":1,"x":"x"}]}`)
	})

	for _, caso := range []struct {
		nombre   string
		cuerpo   string
		esperado string
	}{
		{"instrumental no", `{"instrumental":"no","syncedLyrics":"[00:01]x"}`, `null`},
		{"instrumental objeto", `{"instrumental":{},"syncedLyrics":"[00:01]x"}`, `null`},
		{"instrumental lista", `{"instrumental":[],"syncedLyrics":"[00:01]x"}`, `null`},
		{"objeto vacío", `{}`, `null`},
		{"lista", `[]`, `null`},
		{"instrumental cero", `{"instrumental":0,"syncedLyrics":"[00:01]x"}`, `{"hay":true,"sincronizada":true,"fuente":"lrclib","lineas":[{"t":1,"x":"x"}]}`},
		{"instrumental vacío", `{"instrumental":"","syncedLyrics":"[00:01]x"}`, `{"hay":true,"sincronizada":true,"fuente":"lrclib","lineas":[{"t":1,"x":"x"}]}`},
		{"cuerpo nulo", `null`, `null`},
	} {
		t.Run("cuerpo: "+caso.nombre, func(t *testing.T) {
			_, srv2 := nuevoLRCLIB(t, func(w http.ResponseWriter, r *http.Request) {
				io.WriteString(w, caso.cuerpo)
			})
			l2 := &Letras{LetrasFuera: true, BaseLRCLIB: srv2.URL,
				HTTP: &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}, plazoLRCLIB: PlazoLRCLIB}
			igualQueElVector(t, soloLetra(l2.letraDeFuera(context.Background(), "A", "T", "D", 1)), json.RawMessage(caso.esperado))
		})
	}

	t.Run("plana con byte inválido", func(t *testing.T) {
		_, srv2 := nuevoLRCLIB(t, func(w http.ResponseWriter, r *http.Request) {
			w.Write(append([]byte(`{"plainLyrics":"a`), append([]byte{0xFF}, []byte(`b"}`)...)...))
		})
		l2 := &Letras{LetrasFuera: true, BaseLRCLIB: srv2.URL,
			HTTP: &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}, plazoLRCLIB: PlazoLRCLIB}
		daLosBytes(t, soloLetra(l2.letraDeFuera(context.Background(), "A", "T", "D", 1)),
			"{\"hay\":true,\"sincronizada\":false,\"fuente\":\"lrclib\",\"lineas\":[{\"x\":\"a\uFFFDb\"}]}")
	})

	t.Run("plazo sin respuesta", func(t *testing.T) {
		_, srv2 := nuevoLRCLIB(t, func(w http.ResponseWriter, r *http.Request) {
			<-r.Context().Done()
		})
		l2 := &Letras{LetrasFuera: true, BaseLRCLIB: srv2.URL,
			HTTP: &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}, plazoLRCLIB: 50 * time.Millisecond}
		inicio := time.Now()
		if got, _ := l2.letraDeFuera(context.Background(), "A", "T", "D", 1); got != nil {
			t.Fatalf("resultado = %+v", got)
		}
		if transcurrido := time.Since(inicio); transcurrido > time.Second {
			t.Fatalf("tardó %v", transcurrido)
		}
	})

	t.Run("plazo a mitad de cuerpo", func(t *testing.T) {
		_, srv2 := nuevoLRCLIB(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			io.WriteString(w, `{"syncedLyrics":`)
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			<-r.Context().Done()
		})
		l2 := &Letras{LetrasFuera: true, BaseLRCLIB: srv2.URL,
			HTTP: &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}, plazoLRCLIB: 50 * time.Millisecond}
		inicio := time.Now()
		if got, _ := l2.letraDeFuera(context.Background(), "A", "T", "D", 1); got != nil {
			t.Fatalf("resultado = %+v", got)
		}
		if transcurrido := time.Since(inicio); transcurrido > time.Second {
			t.Fatalf("tardó %v", transcurrido)
		}
	})

	if registro.Len() != 0 {
		t.Fatalf("registro = %q; se esperaba vacío", registro.String())
	}
}
