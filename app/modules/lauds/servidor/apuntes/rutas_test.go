package apuntes

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/sesiones"
	"lauds/modules/lauds/servidor/web"
)

// tokenSecreto es el token que ninguna prueba puede dejar escapar a un
// registro ni a un cuerpo de respuesta.
const tokenSecreto = "TOKEN-SECRETO"

// peticionPlex es una petición recibida por el Plex de pruebas, con la query ya
// analizada (desvío 5: las comparaciones son por r.URL.Query(), nunca por la
// ruta entera).
type peticionPlex struct {
	metodo string
	camino string
	query  url.Values
}

// plexFalso es un Plex de pruebas que apunta las peticiones en orden.
type plexFalso struct {
	t       *testing.T
	token   string
	atender func(w http.ResponseWriter, r *http.Request)

	mu      sync.Mutex
	pedidas []peticionPlex
}

// nuevoPlexFalso levanta el Plex de pruebas; token vacío no lo comprueba.
func nuevoPlexFalso(t *testing.T, token string, atender func(w http.ResponseWriter, r *http.Request)) (*plexFalso, *httptest.Server) {
	t.Helper()
	p := &plexFalso{t: t, token: token, atender: atender}
	srv := httptest.NewServer(http.HandlerFunc(p.servir))
	t.Cleanup(srv.Close)
	return p, srv
}

func (p *plexFalso) servir(w http.ResponseWriter, r *http.Request) {
	if p.token != "" && r.Header.Get("X-Plex-Token") != p.token {
		p.t.Errorf("X-Plex-Token = %q; se esperaba %q", r.Header.Get("X-Plex-Token"), p.token)
	}
	p.mu.Lock()
	p.pedidas = append(p.pedidas, peticionPlex{metodo: r.Method, camino: r.URL.Path, query: r.URL.Query()})
	p.mu.Unlock()
	p.atender(w, r)
}

func (p *plexFalso) vistas() []peticionPlex {
	p.mu.Lock()
	defer p.mu.Unlock()
	salida := make([]peticionPlex, len(p.pedidas))
	copy(salida, p.pedidas)
	return salida
}

// clientePlexPrueba es el cliente de Plex de las pruebas: sin reutilización de
// conexiones.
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

// rutasPrueba es un Rutas listo para atender con el Plex de pruebas.
func rutasPrueba(almacen *sesiones.Almacen) *Rutas {
	return &Rutas{Sesiones: almacen, Plex: clientePlexPrueba()}
}

// pedirApunte registra la ruta y atiende un PUT con la cookie si la hay.
func pedirApunte(t *testing.T, a *Rutas, id, ruta, cuerpo string) *httptest.ResponseRecorder {
	t.Helper()
	enrutador := web.NuevoEnrutador()
	a.Registrar(enrutador)
	req := httptest.NewRequest(http.MethodPut, ruta, strings.NewReader(cuerpo))
	if id != "" {
		req.Header.Set("Cookie", "gbsid="+id)
	}
	req.Header.Set("X-GB", "1")
	rec := httptest.NewRecorder()
	enrutador.Atender(rec, req)
	return rec
}

// elementoJSON es una respuesta de /library/metadata con ese elemento.
func elementoJSON(elemento string) string {
	return `{"MediaContainer":{"Metadata":[` + elemento + `]}}`
}

// cuerpoApunte codifica {"texto": texto, "section": seccion}.
func cuerpoApunte(t *testing.T, texto string, seccion int64) string {
	t.Helper()
	datos, err := json.Marshal(map[string]any{"texto": texto, "section": seccion})
	if err != nil {
		t.Fatalf("no se pudo codificar el cuerpo: %v", err)
	}
	return string(datos)
}

// TestSummaryEscrito cubre el apunte de álbum, artista y pista (guardar y
// borrar) tal y como sale hacia Plex.
func TestSummaryEscrito(t *testing.T) {
	casos := []struct {
		nombre   string
		elemento string
		texto    string
		valor    string
		bloqueo  string
	}{
		{"álbum con reseña", `{"type":"album","summary":"reseña"}`, "mi apunte",
			"mi apunte\n\n--- lauds ---\n\nreseña", "1"},
		{"álbum sin reseña", `{"type":"album"}`, "mi apunte",
			"mi apunte\n\n--- lauds ---", "1"},
		{"borrar apunte de álbum", `{"type":"album","summary":"viejo\n\n--- lauds ---\n\nreseña"}`, "",
			"reseña", "0"},
		{"artista con biografía", `{"type":"artist","summary":"bio"}`, "nota",
			"nota\n\n--- lauds ---\n\nbio", "1"},
		{"pista con apunte", `{"type":"track"}`, "solo esto", "solo esto", "1"},
		{"pista sin apunte", `{"type":"track"}`, "", "", "0"},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			registro := capturarRegistro(t)
			p, srv := nuevoPlexFalso(t, tokenSecreto, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet {
					io.WriteString(w, elementoJSON(caso.elemento))
				}
			})
			almacen, id := sesionNueva(t, &plex.Servidor{BaseURI: srv.URL, Token: tokenSecreto})
			rec := pedirApunte(t, rutasPrueba(almacen), id, "/api/apuntes/12", cuerpoApunte(t, caso.texto, 0))
			if rec.Code != http.StatusOK || rec.Body.String() != `{"ok":true}` {
				t.Fatalf("estado %d, cuerpo %q", rec.Code, rec.Body.String())
			}
			vistas := p.vistas()
			if len(vistas) != 2 {
				t.Fatalf("Plex recibió %d peticiones; se esperaban dos: %v", len(vistas), vistas)
			}
			if vistas[0].metodo != http.MethodGet || vistas[0].camino != "/library/metadata/12" {
				t.Errorf("lectura = %s %s", vistas[0].metodo, vistas[0].camino)
			}
			escritura := vistas[1]
			if escritura.metodo != http.MethodPut || escritura.camino != "/library/metadata/12" {
				t.Fatalf("escritura = %s %s", escritura.metodo, escritura.camino)
			}
			if got := escritura.query.Get("summary.value"); got != caso.valor {
				t.Errorf("summary.value = %q; se esperaba %q", got, caso.valor)
			}
			if got := escritura.query.Get("summary.locked"); got != caso.bloqueo {
				t.Errorf("summary.locked = %q; se esperaba %q", got, caso.bloqueo)
			}
			comprobarSinToken(t, registro, rec.Body.String())
		})
	}
}

// TestTipoNoAdmite comprueba que un tipo que no es álbum, artista ni pista no
// se escribe.
func TestTipoNoAdmite(t *testing.T) {
	registro := capturarRegistro(t)
	p, srv := nuevoPlexFalso(t, tokenSecreto, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			io.WriteString(w, elementoJSON(`{"type":"movie"}`))
		}
	})
	almacen, id := sesionNueva(t, &plex.Servidor{BaseURI: srv.URL, Token: tokenSecreto})
	rec := pedirApunte(t, rutasPrueba(almacen), id, "/api/apuntes/12", cuerpoApunte(t, "x", 0))
	if rec.Code != http.StatusBadRequest ||
		rec.Body.String() != `{"error":"Ese elemento no admite apuntes"}` {
		t.Fatalf("estado %d, cuerpo %q", rec.Code, rec.Body.String())
	}
	for _, vista := range p.vistas() {
		if vista.metodo == http.MethodPut {
			t.Errorf("se escribió pese al tipo no admitido: %v", vista)
		}
	}
	comprobarSinToken(t, registro, rec.Body.String())
}

// TestElementoNoExiste cubre el 404 de Plex y el contenedor sin metadatos.
func TestElementoNoExiste(t *testing.T) {
	casos := []struct {
		nombre  string
		atender func(w http.ResponseWriter, r *http.Request)
		estado  int
		mensaje string
	}{
		{"Plex 404", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		}, http.StatusNotFound, "Plex 404 en /library/metadata/12"},
		{"sin metadatos", func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, `{"MediaContainer":{"Metadata":[]}}`)
		}, http.StatusNotFound, "Ese elemento no existe en Plex"},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			registro := capturarRegistro(t)
			_, srv := nuevoPlexFalso(t, tokenSecreto, caso.atender)
			almacen, id := sesionNueva(t, &plex.Servidor{BaseURI: srv.URL, Token: tokenSecreto})
			rec := pedirApunte(t, rutasPrueba(almacen), id, "/api/apuntes/12", cuerpoApunte(t, "x", 0))
			esperado := `{"error":"` + caso.mensaje + `"}`
			if rec.Code != caso.estado || rec.Body.String() != esperado {
				t.Fatalf("estado %d, cuerpo %q; se esperaba %d %q", rec.Code, rec.Body.String(), caso.estado, esperado)
			}
			comprobarSinToken(t, registro, rec.Body.String())
		})
	}
}

// TestPlexRechazaEscritura comprueba que un estado fuera de 2xx del PUT de Plex
// se devuelve con su mensaje y que no se reindexa.
func TestPlexRechazaEscritura(t *testing.T) {
	registro := capturarRegistro(t)
	_, srv := nuevoPlexFalso(t, tokenSecreto, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			io.WriteString(w, elementoJSON(`{"type":"album","summary":"reseña"}`))
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	})
	almacen, id := sesionNueva(t, &plex.Servidor{BaseURI: srv.URL, Token: tokenSecreto})
	a := rutasPrueba(almacen)
	reindexadas := 0
	a.Reindexar = func(s plex.Servidor, seccionID int64) { reindexadas++ }
	rec := pedirApunte(t, a, id, "/api/apuntes/12", cuerpoApunte(t, "mi apunte", 3))
	if rec.Code != http.StatusInternalServerError ||
		rec.Body.String() != `{"error":"Plex rechazó el apunte"}` {
		t.Fatalf("estado %d, cuerpo %q", rec.Code, rec.Body.String())
	}
	if reindexadas != 0 {
		t.Errorf("Reindexar se llamó %d veces tras el rechazo; se esperaban 0", reindexadas)
	}
	comprobarSinToken(t, registro, rec.Body.String())
}

// TestSinSesion comprueba el 401 sin cookie y con sesión sin servidor.
func TestSinSesion(t *testing.T) {
	registro := capturarRegistro(t)
	p, srv := nuevoPlexFalso(t, tokenSecreto, func(w http.ResponseWriter, r *http.Request) {
		t.Error("Plex no debía recibir petición")
	})

	almacen, _ := sesionNueva(t, &plex.Servidor{BaseURI: srv.URL, Token: tokenSecreto})
	rec := pedirApunte(t, rutasPrueba(almacen), "", "/api/apuntes/12", cuerpoApunte(t, "x", 0))

	almacen2, id2 := sesionNueva(t, nil)
	rec2 := pedirApunte(t, rutasPrueba(almacen2), id2, "/api/apuntes/12", cuerpoApunte(t, "x", 0))

	for _, rec := range []*httptest.ResponseRecorder{rec, rec2} {
		if rec.Code != http.StatusUnauthorized ||
			rec.Body.String() != `{"error":"Sesión sin servidor Plex configurado"}` {
			t.Errorf("estado %d, cuerpo %q", rec.Code, rec.Body.String())
		}
	}
	if len(p.vistas()) != 0 {
		t.Errorf("Plex recibió %d peticiones; se esperaba ninguna", len(p.vistas()))
	}
	comprobarSinToken(t, registro, rec.Body.String(), rec2.Body.String())
}

// TestJSONInvalido comprueba el 400 de un cuerpo que no es JSON, sin llegar a
// consultar Plex.
func TestJSONInvalido(t *testing.T) {
	registro := capturarRegistro(t)
	p, srv := nuevoPlexFalso(t, tokenSecreto, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, elementoJSON(`{"type":"album"}`))
	})
	almacen, id := sesionNueva(t, &plex.Servidor{BaseURI: srv.URL, Token: tokenSecreto})
	rec := pedirApunte(t, rutasPrueba(almacen), id, "/api/apuntes/12", `{mal`)
	if rec.Code != http.StatusBadRequest || rec.Body.String() != `{"error":"JSON inválido"}` {
		t.Fatalf("estado %d, cuerpo %q", rec.Code, rec.Body.String())
	}
	if len(p.vistas()) != 0 {
		t.Errorf("Plex recibió %d peticiones; se esperaba ninguna", len(p.vistas()))
	}
	comprobarSinToken(t, registro, rec.Body.String())
}

// TestRegistroSinToken recorre el camino que sí registra (Plex caído) y
// comprueba que el token no aparece en el registro.
func TestRegistroSinToken(t *testing.T) {
	registro := capturarRegistro(t)
	_, srv := nuevoPlexFalso(t, tokenSecreto, func(w http.ResponseWriter, r *http.Request) {})
	srv.Close()
	almacen, id := sesionNueva(t, &plex.Servidor{BaseURI: srv.URL, Token: tokenSecreto})
	rec := pedirApunte(t, rutasPrueba(almacen), id, "/api/apuntes/12", cuerpoApunte(t, "x", 0))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("estado %d, cuerpo %q; se esperaba 502", rec.Code, rec.Body.String())
	}
	if registro.Len() == 0 {
		t.Fatal("se esperaba un registro con el fallo de conexión")
	}
	comprobarSinToken(t, registro, rec.Body.String())
}

// TestReindexar comprueba que la sección reindexa una sola vez y con el
// servidor de la sesión.
func TestReindexar(t *testing.T) {
	registro := capturarRegistro(t)
	type llamada struct {
		srv     plex.Servidor
		seccion int64
	}
	casos := []struct {
		nombre   string
		cuerpo   string
		seccion  int64
		esperado int
	}{
		{"section 3", `{"texto":"x","section":3}`, 3, 1},
		{"section 0", `{"texto":"x","section":0}`, 0, 0},
		{"sin section", `{"texto":"x"}`, 0, 0},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			_, srv := nuevoPlexFalso(t, tokenSecreto, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet {
					io.WriteString(w, elementoJSON(`{"type":"album","summary":"reseña"}`))
				}
			})
			almacen, id := sesionNueva(t, &plex.Servidor{BaseURI: srv.URL, Token: tokenSecreto})
			a := rutasPrueba(almacen)
			var llamadas []llamada
			a.Reindexar = func(s plex.Servidor, seccionID int64) {
				llamadas = append(llamadas, llamada{s, seccionID})
			}
			rec := pedirApunte(t, a, id, "/api/apuntes/12", caso.cuerpo)
			if rec.Code != http.StatusOK {
				t.Fatalf("estado %d, cuerpo %q", rec.Code, rec.Body.String())
			}
			if len(llamadas) != caso.esperado {
				t.Fatalf("Reindexar se llamó %d veces; se esperaban %d", len(llamadas), caso.esperado)
			}
			if caso.esperado == 1 {
				if llamadas[0].seccion != caso.seccion {
					t.Errorf("seccionID = %d; se esperaba %d", llamadas[0].seccion, caso.seccion)
				}
				if llamadas[0].srv.BaseURI != srv.URL || llamadas[0].srv.Token != tokenSecreto {
					t.Errorf("servidor = %+v", llamadas[0].srv)
				}
			}
			comprobarSinToken(t, registro, rec.Body.String())
		})
	}

	t.Run("sin Reindexar", func(t *testing.T) {
		_, srv := nuevoPlexFalso(t, tokenSecreto, func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet {
				io.WriteString(w, elementoJSON(`{"type":"album","summary":"reseña"}`))
			}
		})
		almacen, id := sesionNueva(t, &plex.Servidor{BaseURI: srv.URL, Token: tokenSecreto})
		rec := pedirApunte(t, rutasPrueba(almacen), id, "/api/apuntes/12", `{"texto":"x","section":3}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("estado %d, cuerpo %q", rec.Code, rec.Body.String())
		}
		comprobarSinToken(t, registro, rec.Body.String())
	})
}

// TestRegistrar comprueba el método y la forma de la ruta.
func TestRegistrar(t *testing.T) {
	registro := capturarRegistro(t)
	almacen, _ := sesionNueva(t, nil)
	enrutador := web.NuevoEnrutador()
	rutasPrueba(almacen).Registrar(enrutador)

	casos := []struct {
		nombre string
		metodo string
		ruta   string
		xgb    bool
		casa   bool
	}{
		{"PUT /api/apuntes/12", http.MethodPut, "/api/apuntes/12", true, true},
		{"GET /api/apuntes/12", http.MethodGet, "/api/apuntes/12", false, false},
		{"PUT /api/apuntes/12/x", http.MethodPut, "/api/apuntes/12/x", true, false},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			req := httptest.NewRequest(caso.metodo, caso.ruta, nil)
			if caso.xgb {
				req.Header.Set("X-GB", "1")
			}
			rec := httptest.NewRecorder()
			if got := enrutador.Atender(rec, req); got != caso.casa {
				t.Errorf("casó = %v; se esperaba %v", got, caso.casa)
			}
			comprobarSinToken(t, registro, rec.Body.String())
		})
	}

	// El manejador espía anota la clave con la que el enrutador llama: la ruta
	// /api/apuntes/:key entrega p["key"] ya descodificado.
	t.Run("clave del manejador", func(t *testing.T) {
		var clave string
		espia := func(w http.ResponseWriter, r *http.Request, p web.Params) error {
			clave = p["key"]
			return nil
		}
		enrutadorEspia := web.NuevoEnrutador()
		enrutadorEspia.Registrar(http.MethodPut, "/api/apuntes/:key", espia)
		req := httptest.NewRequest(http.MethodPut, "/api/apuntes/12", nil)
		req.Header.Set("X-GB", "1")
		if !enrutadorEspia.Atender(httptest.NewRecorder(), req) {
			t.Fatal("la ruta no casó con el manejador espía")
		}
		if clave != "12" {
			t.Errorf("p[\"key\"] = %q; se esperaba \"12\"", clave)
		}
	})
}
