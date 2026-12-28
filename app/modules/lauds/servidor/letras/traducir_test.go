// Pruebas de POST /api/traduccion: detección de idioma, traducción con Google,
// caída a MyMemory, caché, plazos y cancelación, sin salir a internet.
package letras

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/sesiones"
	"lauds/modules/lauds/servidor/web"
)

// llamadaTrad es una petición recibida por un servicio de traducción simulado.
type llamadaTrad struct {
	ruta      string
	consulta  url.Values
	userAgent string
}

// servicioTrad es un Google o MyMemory de pruebas que apunta las peticiones.
type servicioTrad struct {
	atender func(w http.ResponseWriter, r *http.Request)

	mu       sync.Mutex
	llamadas []llamadaTrad
}

// nuevoServicioTrad levanta el servicio simulado.
func nuevoServicioTrad(t *testing.T, atender func(w http.ResponseWriter, r *http.Request)) (*servicioTrad, *httptest.Server) {
	t.Helper()
	s := &servicioTrad{atender: atender}
	srv := httptest.NewServer(http.HandlerFunc(s.servir))
	t.Cleanup(srv.Close)
	return s, srv
}

func (s *servicioTrad) servir(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.llamadas = append(s.llamadas, llamadaTrad{
		ruta:      r.RequestURI,
		consulta:  r.URL.Query(),
		userAgent: r.Header.Get("User-Agent"),
	})
	s.mu.Unlock()
	s.atender(w, r)
}

func (s *servicioTrad) vistas() []llamadaTrad {
	s.mu.Lock()
	defer s.mu.Unlock()
	salida := make([]llamadaTrad, len(s.llamadas))
	copy(salida, s.llamadas)
	return salida
}

// letrasTraduccionPrueba crea un Letras con sesión y los servicios simulados.
func letrasTraduccionPrueba(t *testing.T, google, mymemory string, fuera bool) (*Letras, string) {
	t.Helper()
	almacen, id := sesionNueva(t, &plex.Servidor{BaseURI: "http://plex.invalido", Token: tokenSecreto})
	l := Nuevo(almacen, nil, fuera)
	l.HTTP = &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	l.BaseGoogle = google
	l.BaseMyMemory = mymemory
	return l, id
}

// cuerpoTraduccion codifica una petición de traducción.
func cuerpoTraduccion(t *testing.T, lineas []string, destino string) string {
	t.Helper()
	datos, err := json.Marshal(peticionTraduccion{Lineas: lineas, Destino: destino})
	if err != nil {
		t.Fatalf("no se pudo codificar la petición: %v", err)
	}
	return string(datos)
}

// pedirTraduccion atiende una petición con la cookie y la cabecera X-GB.
func pedirTraduccion(t *testing.T, l *Letras, id, cuerpo string) *httptest.ResponseRecorder {
	return pedirTraduccionCtx(t, l, id, cuerpo, context.Background())
}

// pedirTraduccionCtx es pedirTraduccion con un contexto propio.
func pedirTraduccionCtx(t *testing.T, l *Letras, id, cuerpo string, ctx context.Context) *httptest.ResponseRecorder {
	t.Helper()
	enrutador := web.NuevoEnrutador()
	l.Registrar(enrutador)
	req := httptest.NewRequest(http.MethodPost, "/api/traduccion", strings.NewReader(cuerpo)).WithContext(ctx)
	req.Header.Set("X-GB", "1")
	if id != "" {
		req.Header.Set("Cookie", "gbsid="+id)
	}
	rec := httptest.NewRecorder()
	enrutador.Atender(rec, req)
	return rec
}

// respuestaGoogleTrad arma una respuesta de translate_a/single con esos
// segmentos traducidos.
func respuestaGoogleTrad(origen string, segmentos ...string) string {
	lista := make([]any, 0, len(segmentos))
	for _, segmento := range segmentos {
		lista = append(lista, []any{segmento, "original"})
	}
	datos, _ := json.Marshal([]any{lista, nil, origen})
	return string(datos)
}

// respuestaMyMemoryTrad arma una respuesta válida de MyMemory.
func respuestaMyMemoryTrad(texto string) string {
	datos, _ := json.Marshal(map[string]any{
		"responseStatus": 200,
		"responseData":   map[string]any{"translatedText": texto},
	})
	return string(datos)
}

// TestTraduccionApagada cubre el criterio 1.
func TestTraduccionApagada(t *testing.T) {
	g, srvG := nuevoServicioTrad(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("Google no debía recibir petición")
	})
	m, srvM := nuevoServicioTrad(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("MyMemory no debía recibir petición")
	})
	l, id := letrasTraduccionPrueba(t, srvG.URL, srvM.URL, false)

	rec := pedirTraduccion(t, l, id, cuerpoTraduccion(t, []string{"hola"}, "es"))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("estado = %d; se esperaba 403", rec.Code)
	}
	if rec.Body.String() != `{"error":"La traducción está apagada (GB_LETRAS_FUERA=0)."}` {
		t.Errorf("cuerpo = %q", rec.Body.String())
	}
	if len(g.vistas()) != 0 || len(m.vistas()) != 0 {
		t.Errorf("peticiones externas: Google %d, MyMemory %d", len(g.vistas()), len(m.vistas()))
	}
}

// TestTraduccionValidacion cubre el criterio 2.
func TestTraduccionValidacion(t *testing.T) {
	l, id := letrasTraduccionPrueba(t, "http://google.invalido", "http://mymemory.invalido", true)
	casos := []struct {
		nombre string
		cuerpo string
	}{
		{"destino no válido", cuerpoTraduccion(t, []string{"hola"}, "xx_YY")},
		{"lineas vacía", cuerpoTraduccion(t, []string{}, "es")},
		{"json roto", `{mal`},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			rec := pedirTraduccion(t, l, id, caso.cuerpo)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("estado = %d; se esperaba 400", rec.Code)
			}
			var cuerpo map[string]string
			if err := json.Unmarshal(rec.Body.Bytes(), &cuerpo); err != nil || cuerpo["error"] == "" {
				t.Errorf("cuerpo = %q; se esperaba un mensaje de error", rec.Body.String())
			}
		})
	}
}

// TestTraduccionLimites cubre el criterio 3.
func TestTraduccionLimites(t *testing.T) {
	l, id := letrasTraduccionPrueba(t, "http://google.invalido", "http://mymemory.invalido", true)

	muchas := make([]string, TraduccionMaxLineas+1)
	for i := range muchas {
		muchas[i] = "a"
	}
	casos := []struct {
		nombre string
		cuerpo string
	}{
		{"demasiadas líneas", cuerpoTraduccion(t, muchas, "es")},
		{"demasiados caracteres", cuerpoTraduccion(t, []string{strings.Repeat("a", TraduccionMaxCaracteres+1)}, "es")},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			rec := pedirTraduccion(t, l, id, caso.cuerpo)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("estado = %d; se esperaba 400", rec.Code)
			}
		})
	}
}

// TestTraduccionDeteccion cubre el criterio 4.
func TestTraduccionDeteccion(t *testing.T) {
	g, srvG := nuevoServicioTrad(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, respuestaGoogleTrad("en", "Hello"))
	})
	l, id := letrasTraduccionPrueba(t, srvG.URL, "http://mymemory.invalido", true)

	rec := pedirTraduccion(t, l, id, cuerpoTraduccion(t, []string{strings.Repeat("a", TraduccionDeteccion+100)}, ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("estado = %d", rec.Code)
	}
	if rec.Body.String() != `{"origen":"en","destino":"","lineas":[]}` {
		t.Errorf("cuerpo = %q", rec.Body.String())
	}
	vistas := g.vistas()
	if len(vistas) != 1 {
		t.Fatalf("Google recibió %d peticiones; se esperaba una", len(vistas))
	}
	if vistas[0].consulta.Get("tl") != "en" || vistas[0].consulta.Get("sl") != "auto" ||
		vistas[0].consulta.Get("client") != "gtx" || vistas[0].consulta.Get("dt") != "t" {
		t.Errorf("consulta = %v", vistas[0].consulta)
	}
	if largura := len([]rune(vistas[0].consulta.Get("q"))); largura != TraduccionDeteccion {
		t.Errorf("q tiene %d runas; se esperaban %d", largura, TraduccionDeteccion)
	}
	if vistas[0].userAgent != "lauds" {
		t.Errorf("User-Agent = %q", vistas[0].userAgent)
	}
}

// TestTraduccionDeteccionGoogleCaido cubre el criterio 5.
func TestTraduccionDeteccionGoogleCaido(t *testing.T) {
	g, srvG := nuevoServicioTrad(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	m, srvM := nuevoServicioTrad(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("MyMemory no debía recibir petición al detectar")
	})
	l, id := letrasTraduccionPrueba(t, srvG.URL, srvM.URL, true)

	rec := pedirTraduccion(t, l, id, cuerpoTraduccion(t, []string{"Hello"}, ""))
	if rec.Code != http.StatusOK || rec.Body.String() != `{"origen":"","destino":"","lineas":[]}` {
		t.Fatalf("estado %d, cuerpo %q", rec.Code, rec.Body.String())
	}
	if len(g.vistas()) != 1 || len(m.vistas()) != 0 {
		t.Errorf("peticiones: Google %d, MyMemory %d", len(g.vistas()), len(m.vistas()))
	}
}

// TestTraduccionTresLineas cubre el criterio 6.
func TestTraduccionTresLineas(t *testing.T) {
	g, srvG := nuevoServicioTrad(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, respuestaGoogleTrad("en", "Hola oscuridad", "\nmi vieja amiga"))
	})
	m, srvM := nuevoServicioTrad(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("MyMemory no debía recibir petición")
	})
	l, id := letrasTraduccionPrueba(t, srvG.URL, srvM.URL, true)

	rec := pedirTraduccion(t, l, id, cuerpoTraduccion(t, []string{"Hello darkness", "", "my old friend"}, "es"))
	esperado := `{"origen":"en","destino":"es","lineas":["Hola oscuridad","","mi vieja amiga"]}`
	if rec.Code != http.StatusOK || rec.Body.String() != esperado {
		t.Fatalf("estado %d, cuerpo %q; se esperaba %q", rec.Code, rec.Body.String(), esperado)
	}
	vistas := g.vistas()
	if len(vistas) != 1 {
		t.Fatalf("Google recibió %d peticiones; se esperaba una", len(vistas))
	}
	if q := vistas[0].consulta.Get("q"); q != "Hello darkness\nmy old friend" {
		t.Errorf("q = %q; la línea vacía no debía viajar", q)
	}
	if len(m.vistas()) != 0 {
		t.Errorf("MyMemory recibió %d peticiones", len(m.vistas()))
	}
}

// TestTraduccionSegmentosConcatenados cubre el criterio 7.
func TestTraduccionSegmentosConcatenados(t *testing.T) {
	g, srvG := nuevoServicioTrad(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, respuestaGoogleTrad("en", "A", "\nB", "\nC"))
	})
	l, id := letrasTraduccionPrueba(t, srvG.URL, "http://mymemory.invalido", true)

	rec := pedirTraduccion(t, l, id, cuerpoTraduccion(t, []string{"a", "b", "c"}, "es"))
	esperado := `{"origen":"en","destino":"es","lineas":["A","B","C"]}`
	if rec.Code != http.StatusOK || rec.Body.String() != esperado {
		t.Fatalf("estado %d, cuerpo %q; se esperaba %q", rec.Code, rec.Body.String(), esperado)
	}
	if len(g.vistas()) != 1 {
		t.Errorf("Google recibió %d peticiones; se esperaba una", len(g.vistas()))
	}
}

// TestTraduccionRepiteLineaALinea cubre el criterio 8.
func TestTraduccionRepiteLineaALinea(t *testing.T) {
	g, srvG := nuevoServicioTrad(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("q")
		if strings.Contains(q, "\n") {
			io.WriteString(w, respuestaGoogleTrad("en", "UNA"))
			return
		}
		io.WriteString(w, respuestaGoogleTrad("en", strings.ToUpper(q)))
	})
	l, id := letrasTraduccionPrueba(t, srvG.URL, "http://mymemory.invalido", true)

	rec := pedirTraduccion(t, l, id, cuerpoTraduccion(t, []string{"uno", "dos"}, "es"))
	esperado := `{"origen":"en","destino":"es","lineas":["UNO","DOS"]}`
	if rec.Code != http.StatusOK || rec.Body.String() != esperado {
		t.Fatalf("estado %d, cuerpo %q; se esperaba %q", rec.Code, rec.Body.String(), esperado)
	}
	if len(g.vistas()) != 3 {
		t.Errorf("Google recibió %d peticiones; se esperaban tres", len(g.vistas()))
	}
}

// TestTraduccionTroceaGoogle cubre el criterio 9.
func TestTraduccionTroceaGoogle(t *testing.T) {
	g, srvG := nuevoServicioTrad(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, respuestaGoogleTrad("en", r.URL.Query().Get("q")))
	})
	l, id := letrasTraduccionPrueba(t, srvG.URL, "http://mymemory.invalido", true)

	lineas := []string{strings.Repeat("a", 1000), strings.Repeat("b", 1000)}
	rec := pedirTraduccion(t, l, id, cuerpoTraduccion(t, lineas, "es"))
	datos, _ := json.Marshal(respuestaTraduccion{Origen: "en", Destino: "es", Lineas: lineas})
	if rec.Code != http.StatusOK || rec.Body.String() != string(datos) {
		t.Fatalf("estado %d, cuerpo %q", rec.Code, rec.Body.String())
	}
	vistas := g.vistas()
	if len(vistas) != 2 {
		t.Fatalf("Google recibió %d peticiones; se esperaban dos", len(vistas))
	}
	for i, vista := range vistas {
		q := vista.consulta.Get("q")
		if len([]rune(q)) > TraduccionTrozo {
			t.Errorf("q %d tiene %d runas", i, len([]rune(q)))
		}
		if q != lineas[i] {
			t.Errorf("q %d = %q; se esperaba %q", i, q, lineas[i])
		}
	}
}

// TestTraduccionMyMemoryEntidades cubre el criterio 10.
func TestTraduccionMyMemoryEntidades(t *testing.T) {
	g, srvG := nuevoServicioTrad(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	})
	m, srvM := nuevoServicioTrad(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, respuestaMyMemoryTrad("don&#39;t &amp;lt;"))
	})
	l, id := letrasTraduccionPrueba(t, srvG.URL, srvM.URL, true)

	rec := pedirTraduccion(t, l, id, cuerpoTraduccion(t, []string{"Hello", "World"}, "es"))
	esperado := `{"origen":"","destino":"es","lineas":["don't &lt;","don't &lt;"]}`
	if rec.Code != http.StatusOK || rec.Body.String() != esperado {
		t.Fatalf("estado %d, cuerpo %q; se esperaba %q", rec.Code, rec.Body.String(), esperado)
	}
	if len(g.vistas()) != 1 {
		t.Errorf("Google recibió %d peticiones; se esperaba una", len(g.vistas()))
	}
	vistas := m.vistas()
	if len(vistas) != 2 {
		t.Fatalf("MyMemory recibió %d peticiones; se esperaban dos", len(vistas))
	}
	if vistas[0].consulta.Get("langpair") != "Autodetect|es" || vistas[0].userAgent != "lauds" {
		t.Errorf("consulta = %v, User-Agent = %q", vistas[0].consulta, vistas[0].userAgent)
	}
}

// TestTraduccionAmbosFallan cubre el criterio 11.
func TestTraduccionAmbosFallan(t *testing.T) {
	_, srvG := nuevoServicioTrad(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	_, srvM := nuevoServicioTrad(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	l, id := letrasTraduccionPrueba(t, srvG.URL, srvM.URL, true)

	rec := pedirTraduccion(t, l, id, cuerpoTraduccion(t, []string{"Hello"}, "es"))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("estado = %d; se esperaba 502", rec.Code)
	}
	if rec.Body.String() != `{"error":"No se pudo traducir: MyMemory respondió 500"}` {
		t.Errorf("cuerpo = %q", rec.Body.String())
	}
}

// TestTraduccionMyMemoryTrocea cubre el criterio 12.
func TestTraduccionMyMemoryTrocea(t *testing.T) {
	_, srvG := nuevoServicioTrad(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	m, srvM := nuevoServicioTrad(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, respuestaMyMemoryTrad("x"))
	})
	l, id := letrasTraduccionPrueba(t, srvG.URL, srvM.URL, true)

	rec := pedirTraduccion(t, l, id, cuerpoTraduccion(t, []string{strings.Repeat("a", 1200)}, "es"))
	esperado := `{"origen":"","destino":"es","lineas":["x x x"]}`
	if rec.Code != http.StatusOK || rec.Body.String() != esperado {
		t.Fatalf("estado %d, cuerpo %q; se esperaba %q", rec.Code, rec.Body.String(), esperado)
	}
	vistas := m.vistas()
	if len(vistas) != 3 {
		t.Fatalf("MyMemory recibió %d peticiones; se esperaban tres", len(vistas))
	}
	for i, vista := range vistas {
		if largura := len([]rune(vista.consulta.Get("q"))); largura > TraduccionMyMemoryMax {
			t.Errorf("q %d tiene %d runas", i, largura)
		}
	}
}

// TestTraduccionMismoIdioma cubre el criterio 13.
func TestTraduccionMismoIdioma(t *testing.T) {
	for _, destino := range []string{"en", "en-GB"} {
		t.Run(destino, func(t *testing.T) {
			_, srvG := nuevoServicioTrad(t, func(w http.ResponseWriter, r *http.Request) {
				io.WriteString(w, respuestaGoogleTrad("en", "whatever"))
			})
			_, srvM := nuevoServicioTrad(t, func(w http.ResponseWriter, r *http.Request) {
				t.Error("MyMemory no debía recibir petición")
			})
			l, id := letrasTraduccionPrueba(t, srvG.URL, srvM.URL, true)

			lineas := []string{" Hola ", "", "mundo"}
			rec := pedirTraduccion(t, l, id, cuerpoTraduccion(t, lineas, destino))
			datos, _ := json.Marshal(respuestaTraduccion{Origen: "en", Destino: destino, Lineas: lineas})
			if rec.Code != http.StatusOK || rec.Body.String() != string(datos) {
				t.Fatalf("estado %d, cuerpo %q; se esperaba %s", rec.Code, rec.Body.String(), datos)
			}
		})
	}
}

// TestTraduccionCache cubre el criterio 14.
func TestTraduccionCache(t *testing.T) {
	g, srvG := nuevoServicioTrad(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, respuestaGoogleTrad("en", "Hola"))
	})
	_, srvM := nuevoServicioTrad(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("MyMemory no debía recibir petición")
	})
	l, id := letrasTraduccionPrueba(t, srvG.URL, srvM.URL, true)
	cuerpo := cuerpoTraduccion(t, []string{"Hello"}, "es")

	primera := pedirTraduccion(t, l, id, cuerpo)
	segunda := pedirTraduccion(t, l, id, cuerpo)
	esperado := `{"origen":"en","destino":"es","lineas":["Hola"]}`
	if primera.Code != http.StatusOK || primera.Body.String() != esperado {
		t.Fatalf("primera: estado %d, cuerpo %q", primera.Code, primera.Body.String())
	}
	if segunda.Code != http.StatusOK || segunda.Body.String() != esperado {
		t.Fatalf("segunda: estado %d, cuerpo %q", segunda.Code, segunda.Body.String())
	}
	if len(g.vistas()) != 1 {
		t.Errorf("Google recibió %d peticiones; la segunda debía salir de la caché", len(g.vistas()))
	}
}

// TestTraduccionPlazo cubre el criterio 15.
func TestTraduccionPlazo(t *testing.T) {
	g, srvG := nuevoServicioTrad(t, func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	})
	m, srvM := nuevoServicioTrad(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, respuestaMyMemoryTrad("Hola"))
	})
	l, id := letrasTraduccionPrueba(t, srvG.URL, srvM.URL, true)
	l.plazoTraduccion = 50 * time.Millisecond

	inicio := time.Now()
	rec := pedirTraduccion(t, l, id, cuerpoTraduccion(t, []string{"Hello"}, "es"))
	if transcurrido := time.Since(inicio); transcurrido > time.Second {
		t.Fatalf("tardó %v", transcurrido)
	}
	esperado := `{"origen":"","destino":"es","lineas":["Hola"]}`
	if rec.Code != http.StatusOK || rec.Body.String() != esperado {
		t.Fatalf("estado %d, cuerpo %q; se esperaba %q", rec.Code, rec.Body.String(), esperado)
	}
	if len(g.vistas()) != 1 || len(m.vistas()) != 1 {
		t.Errorf("peticiones: Google %d, MyMemory %d", len(g.vistas()), len(m.vistas()))
	}
}

// TestTraduccionClienteCancela cubre el criterio 16.
func TestTraduccionClienteCancela(t *testing.T) {
	ctx, cancelar := context.WithCancel(context.Background())
	defer cancelar()

	_, srvG := nuevoServicioTrad(t, func(w http.ResponseWriter, r *http.Request) {
		cancelar()
		<-r.Context().Done()
	})
	_, srvM := nuevoServicioTrad(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("MyMemory no debía recibir petición")
	})
	l, id := letrasTraduccionPrueba(t, srvG.URL, srvM.URL, true)

	rec := pedirTraduccionCtx(t, l, id, cuerpoTraduccion(t, []string{"Hello"}, "es"), ctx)
	if rec.Body.Len() != 0 || len(rec.Header()) != 0 {
		t.Errorf("se escribió algo: cuerpo %q, cabeceras %v", rec.Body.String(), rec.Header())
	}
	l.mu.Lock()
	guardadas := len(l.trad)
	l.mu.Unlock()
	if guardadas != 0 {
		t.Errorf("la caché tiene %d entradas; no debía guardarse nada", guardadas)
	}
}

// TestTraduccionSinSesion cubre el criterio 17.
func TestTraduccionSinSesion(t *testing.T) {
	g, srvG := nuevoServicioTrad(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("Google no debía recibir petición")
	})
	m, srvM := nuevoServicioTrad(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("MyMemory no debía recibir petición")
	})
	almacen := sesiones.Cargar(filepath.Join(t.TempDir(), "sessions.json"))
	l := Nuevo(almacen, nil, true)
	l.HTTP = &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	l.BaseGoogle = srvG.URL
	l.BaseMyMemory = srvM.URL

	rec := pedirTraduccion(t, l, "", cuerpoTraduccion(t, []string{"Hello"}, "es"))
	if rec.Code == http.StatusOK {
		t.Fatalf("estado = %d; sin sesión no podía responder 200", rec.Code)
	}
	if len(g.vistas()) != 0 || len(m.vistas()) != 0 {
		t.Errorf("peticiones externas: Google %d, MyMemory %d", len(g.vistas()), len(m.vistas()))
	}
}
