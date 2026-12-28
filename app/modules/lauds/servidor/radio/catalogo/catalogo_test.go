package catalogo_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/radio/catalogo"
)

// leerTestdata carga una respuesta JSON de ejemplo de testdata.
func leerTestdata(t *testing.T, nombre string) []byte {
	t.Helper()
	datos, err := os.ReadFile(filepath.Join("testdata", nombre))
	if err != nil {
		t.Fatalf("no se pudo leer testdata/%s: %v", nombre, err)
	}
	return datos
}

// captura guarda lo que llegó al servidor de prueba. Los tests son secuenciales.
type captura struct {
	metodo string
	camino string
	query  url.Values
	agente string
}

// servidorDePrueba arranca un servidor local que anota la petición y responde
// lo que haga atender. Nunca hay red real.
func servidorDePrueba(t *testing.T, atender func(w http.ResponseWriter, r *http.Request)) (*httptest.Server, *captura) {
	t.Helper()
	c := &captura{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.metodo = r.Method
		c.camino = r.URL.Path
		c.query = r.URL.Query()
		c.agente = r.Header.Get("User-Agent")
		atender(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv, c
}

// clientePara apunta un cliente al servidor local con el agente indicado.
func clientePara(srv *httptest.Server, agente string) *catalogo.Cliente {
	return &catalogo.Cliente{
		HTTP:       srv.Client(),
		Servidores: func() []string { return []string{srv.URL} },
		Agente:     agente,
	}
}

// responderJSON escribe un cuerpo JSON tal cual.
func responderJSON(w http.ResponseWriter, datos []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.Write(datos)
}

// comprobarFallo exige un *fallo.Error con ese estado y mensaje.
func comprobarFallo(t *testing.T, err error, estado int, contiene string) {
	t.Helper()
	var f *fallo.Error
	if !errors.As(err, &f) {
		t.Fatalf("error = %v, se esperaba *fallo.Error", err)
	}
	if f.Estado != estado {
		t.Errorf("estado = %d, se esperaba %d", f.Estado, estado)
	}
	if contiene != "" && !strings.Contains(f.Mensaje, contiene) {
		t.Errorf("mensaje = %q, se esperaba que contuviera %q", f.Mensaje, contiene)
	}
}

// Criterio 1: Buscar manda exactamente los parámetros y traduce los campos, con
// url_resolved preferido sobre url.
func TestBuscarParametrosYConversion(t *testing.T) {
	srv, cap := servidorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		responderJSON(w, leerTestdata(t, "buscar.json"))
	})
	cliente := clientePara(srv, "pruebas/1")

	emisoras, err := cliente.Buscar(context.Background(), catalogo.Consulta{
		Nombre: "  jazz  ", Pais: " ES ", Etiqueta: " smooth ", Limite: 10,
	})
	if err != nil {
		t.Fatalf("Buscar devolvió error: %v", err)
	}

	if cap.metodo != http.MethodGet {
		t.Errorf("método = %q, se esperaba GET", cap.metodo)
	}
	if cap.camino != "/json/stations/search" {
		t.Errorf("camino = %q, se esperaba /json/stations/search", cap.camino)
	}
	esperados := map[string]string{
		"name": "jazz", "countrycode": "ES", "tag": "smooth",
		"limit": "10", "hidebroken": "true", "order": "clickcount", "reverse": "true",
	}
	if len(cap.query) != len(esperados) {
		t.Errorf("parámetros = %v, se esperaban %d", cap.query, len(esperados))
	}
	for clave, valor := range esperados {
		if got := cap.query.Get(clave); got != valor {
			t.Errorf("%s = %q, se esperaba %q", clave, got, valor)
		}
	}
	if cap.agente != "pruebas/1" {
		t.Errorf("User-Agent = %q, se esperaba pruebas/1", cap.agente)
	}

	if len(emisoras) != 3 {
		t.Fatalf("se obtuvieron %d emisoras, se esperaban 3", len(emisoras))
	}
	primera := emisoras[0]
	if primera.UUID != "11111111-1111-1111-1111-111111111111" || primera.Nombre != "Radio Jazz" {
		t.Errorf("primera = %+v", primera)
	}
	if primera.URL != "http://emisora.example/jazz-resuelto" {
		t.Errorf("URL = %q, se esperaba url_resolved", primera.URL)
	}
	if primera.Favicon != "http://emisora.example/logo.png" || primera.Web != "http://emisora.example" {
		t.Errorf("favicon/web = %q/%q", primera.Favicon, primera.Web)
	}
	if primera.Pais != "ES" || primera.Codec != "MP3" || primera.Bitrate != 128 {
		t.Errorf("país/codec/bitrate = %q/%q/%d", primera.Pais, primera.Codec, primera.Bitrate)
	}
	if primera.HLS || primera.Votos != 42 || !primera.Compatible {
		t.Errorf("hls/votos/compatible = %v/%d/%v", primera.HLS, primera.Votos, primera.Compatible)
	}
	if !reflect.DeepEqual(primera.Etiquetas, []string{"jazz", "smooth jazz"}) {
		t.Errorf("etiquetas = %v, se esperaban [jazz smooth jazz]", primera.Etiquetas)
	}

	// Sin url_resolved se usa url; el codec OGG no es compatible.
	if emisoras[1].URL != "http://otra.example/ogg" {
		t.Errorf("segunda URL = %q, se esperaba url", emisoras[1].URL)
	}
	if emisoras[1].Compatible {
		t.Errorf("OGG no debería ser compatible")
	}
	if len(emisoras[1].Etiquetas) != 0 {
		t.Errorf("etiquetas vacías = %v", emisoras[1].Etiquetas)
	}

	// HLS siempre compatible.
	if !emisoras[2].HLS || !emisoras[2].Compatible {
		t.Errorf("tercera hls/compatible = %v/%v", emisoras[2].HLS, emisoras[2].Compatible)
	}
}

// Solo se envían los campos no vacíos de la consulta.
func TestBuscarSoloCamposNoVacios(t *testing.T) {
	srv, cap := servidorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		responderJSON(w, []byte("[]"))
	})
	cliente := clientePara(srv, "")
	if _, err := cliente.Buscar(context.Background(), catalogo.Consulta{Nombre: "rock"}); err != nil {
		t.Fatalf("Buscar devolvió error: %v", err)
	}
	for _, ausente := range []string{"countrycode", "tag"} {
		if _, ok := cap.query[ausente]; ok {
			t.Errorf("no debía enviarse %s", ausente)
		}
	}
	if cap.query.Get("name") != "rock" {
		t.Errorf("name = %q", cap.query.Get("name"))
	}
}

// Limite: 0 o negativo → 50; por encima de 100 → 100.
func TestBuscarLimite(t *testing.T) {
	casos := []struct {
		limite   int
		esperado string
	}{{0, "50"}, {-3, "50"}, {5, "5"}, {200, "100"}}

	for _, caso := range casos {
		srv, cap := servidorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
			responderJSON(w, []byte("[]"))
		})
		cliente := clientePara(srv, "")
		if _, err := cliente.Buscar(context.Background(), catalogo.Consulta{Nombre: "x", Limite: caso.limite}); err != nil {
			t.Fatalf("limite %d: %v", caso.limite, err)
		}
		if got := cap.query.Get("limit"); got != caso.esperado {
			t.Errorf("limite %d: limit = %q, se esperaba %q", caso.limite, got, caso.esperado)
		}
	}
}

// Consulta enteramente vacía → 400 sin llamar a ningún servidor.
func TestBuscarVacia(t *testing.T) {
	llamadas := 0
	cliente := &catalogo.Cliente{Servidores: func() []string { llamadas++; return nil }}
	for _, q := range []catalogo.Consulta{{}, {Nombre: "   "}, {Pais: "\t"}, {Etiqueta: " "}} {
		_, err := cliente.Buscar(context.Background(), q)
		comprobarFallo(t, err, 400, "Escribe un nombre, un país o un género para buscar")
	}
	if llamadas != 0 {
		t.Errorf("se llamó a Servidores %d veces, se esperaba 0", llamadas)
	}
}

// Un servidor que falla se aparta unos minutos: la siguiente petición no
// vuelve a pagar su caída y prueba primero los que siguen vivos.
func TestServidorCaidoSeAparta(t *testing.T) {
	var caidas, aciertos int32
	caido, _ := servidorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&caidas, 1)
		w.WriteHeader(http.StatusInternalServerError)
	})
	bueno, _ := servidorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&aciertos, 1)
		responderJSON(w, []byte("[]"))
	})
	cliente := &catalogo.Cliente{
		HTTP:       bueno.Client(),
		Servidores: func() []string { return []string{caido.URL, bueno.URL} },
	}

	for i := 0; i < 2; i++ {
		if _, err := cliente.Buscar(context.Background(), catalogo.Consulta{Nombre: "x"}); err != nil {
			t.Fatalf("Buscar %d devolvió error: %v", i, err)
		}
	}
	if got := atomic.LoadInt32(&caidas); got != 1 {
		t.Errorf("al servidor caído se le llamó %d veces; debía apartarse tras la primera", got)
	}
	if got := atomic.LoadInt32(&aciertos); got != 2 {
		t.Errorf("al servidor bueno se le llamó %d veces, se esperaban 2", got)
	}
}

// Criterio 3: primer servidor 500, segundo bien → resultado del segundo.
func TestBuscarServidorCaidoPasaAlSiguiente(t *testing.T) {
	caido, capCaido := servidorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	})
	bueno, capBueno := servidorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		responderJSON(w, leerTestdata(t, "buscar.json"))
	})
	cliente := &catalogo.Cliente{
		HTTP:       bueno.Client(),
		Servidores: func() []string { return []string{caido.URL, bueno.URL} },
		Agente:     "pruebas/1",
	}

	emisoras, err := cliente.Buscar(context.Background(), catalogo.Consulta{Nombre: "jazz"})
	if err != nil {
		t.Fatalf("Buscar devolvió error: %v", err)
	}
	if len(emisoras) != 3 {
		t.Fatalf("se obtuvieron %d emisoras, se esperaban 3", len(emisoras))
	}
	if capCaido.camino != "/json/stations/search" || capBueno.camino != "/json/stations/search" {
		t.Errorf("caminos = %q / %q", capCaido.camino, capBueno.camino)
	}
	if capBueno.agente != "pruebas/1" {
		t.Errorf("User-Agent = %q, se esperaba pruebas/1", capBueno.agente)
	}
}

// JSON roto también pasa al siguiente servidor.
func TestBuscarJSONRotoPasaAlSiguiente(t *testing.T) {
	roto, _ := servidorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		responderJSON(w, []byte("esto no es json["))
	})
	bueno, _ := servidorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		responderJSON(w, leerTestdata(t, "buscar.json"))
	})
	cliente := &catalogo.Cliente{
		HTTP:       bueno.Client(),
		Servidores: func() []string { return []string{roto.URL, bueno.URL} },
	}
	emisoras, err := cliente.Buscar(context.Background(), catalogo.Consulta{Nombre: "jazz"})
	if err != nil {
		t.Fatalf("Buscar devolvió error: %v", err)
	}
	if len(emisoras) != 3 {
		t.Fatalf("se obtuvieron %d emisoras, se esperaban 3", len(emisoras))
	}
}

// Criterio 4: todos caídos → 502 con el texto del contrato.
func TestBuscarTodosCaidos(t *testing.T) {
	caido, _ := servidorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	cliente := clientePara(caido, "")

	_, err := cliente.Buscar(context.Background(), catalogo.Consulta{Nombre: "jazz"})
	comprobarFallo(t, err, 502, "No se pudo conectar con Radio Browser")
	if !strings.Contains(err.Error(), "revisa la conexión del NAS a internet") {
		t.Errorf("mensaje = %q", err.Error())
	}
}

// Como mucho se prueban 3 servidores por llamada.
func TestMaximoTresIntentos(t *testing.T) {
	var llamadas [4]int32
	servidores := make([]string, 0, 4)
	for i := 0; i < 4; i++ {
		i := i
		srv, _ := servidorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
			atomic.AddInt32(&llamadas[i], 1)
			if i < 3 {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			responderJSON(w, []byte("[]"))
		})
		servidores = append(servidores, srv.URL)
	}
	cliente := &catalogo.Cliente{
		HTTP:       http.DefaultClient,
		Servidores: func() []string { return servidores },
	}

	_, err := cliente.Buscar(context.Background(), catalogo.Consulta{Nombre: "x"})
	comprobarFallo(t, err, 502, "")
	if got := atomic.LoadInt32(&llamadas[3]); got != 0 {
		t.Errorf("se llamó al cuarto servidor %d veces; solo debía probar 3", got)
	}
}

// Criterio 5: PorUUID pide la emisora y traduce los campos.
func TestPorUUID(t *testing.T) {
	srv, cap := servidorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		responderJSON(w, leerTestdata(t, "poruuid.json"))
	})
	cliente := clientePara(srv, "pruebas/1")

	const uuid = "11111111-1111-1111-1111-111111111111"
	emisora, err := cliente.PorUUID(context.Background(), uuid)
	if err != nil {
		t.Fatalf("PorUUID devolvió error: %v", err)
	}
	if cap.camino != "/json/stations/byuuid/"+uuid {
		t.Errorf("camino = %q", cap.camino)
	}
	if cap.metodo != http.MethodGet || cap.agente != "pruebas/1" {
		t.Errorf("método/agente = %q/%q", cap.metodo, cap.agente)
	}
	if emisora.Nombre != "Radio Jazz" || emisora.URL != "http://emisora.example/jazz-resuelto" || !emisora.Compatible {
		t.Errorf("emisora = %+v", emisora)
	}
}

// Criterio 5: lista vacía → ErrNoEncontrada.
func TestPorUUIDNoEncontrada(t *testing.T) {
	srv, _ := servidorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		responderJSON(w, []byte("[]"))
	})
	cliente := clientePara(srv, "")

	_, err := cliente.PorUUID(context.Background(), "11111111-1111-1111-1111-111111111111")
	if !errors.Is(err, catalogo.ErrNoEncontrada) {
		t.Fatalf("error = %v, se esperaba ErrNoEncontrada", err)
	}
	comprobarFallo(t, err, 404, "Esa emisora ya no está en Radio Browser")
}

// Criterio 5: uuid inválido → 400 sin llamar a nadie.
func TestPorUUIDInvalido(t *testing.T) {
	llamadas := 0
	srv, _ := servidorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		llamadas++
		responderJSON(w, []byte("[]"))
	})
	cliente := clientePara(srv, "")

	for _, uuid := range []string{"", "abc/def", "con espacio", "11111111_1111"} {
		_, err := cliente.PorUUID(context.Background(), uuid)
		comprobarFallo(t, err, 400, "uuid")
	}
	if llamadas != 0 {
		t.Errorf("se hizo %d peticiones, se esperaban 0", llamadas)
	}
}

// Criterio: PorURL devuelve la primera y true.
func TestPorURL(t *testing.T) {
	srv, cap := servidorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		responderJSON(w, leerTestdata(t, "porurl.json"))
	})
	cliente := clientePara(srv, "pruebas/1")

	const direccion = "http://porurl.example/directo"
	emisora, ok, err := cliente.PorURL(context.Background(), direccion)
	if err != nil {
		t.Fatalf("PorURL devolvió error: %v", err)
	}
	if !ok {
		t.Fatal("ok = false, se esperaba true")
	}
	if cap.camino != "/json/stations/byurl" || cap.query.Get("url") != direccion {
		t.Errorf("camino/url = %q/%q", cap.camino, cap.query.Get("url"))
	}
	if cap.agente != "pruebas/1" {
		t.Errorf("User-Agent = %q", cap.agente)
	}
	if emisora.Nombre != "Por URL" {
		t.Errorf("emisora = %+v", emisora)
	}
}

// PorURL sin resultado devuelve false y sin error.
func TestPorURLNoEsta(t *testing.T) {
	srv, _ := servidorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		responderJSON(w, []byte("[]"))
	})
	cliente := clientePara(srv, "")

	_, ok, err := cliente.PorURL(context.Background(), "http://no.existe/x")
	if err != nil {
		t.Fatalf("PorURL devolvió error: %v", err)
	}
	if ok {
		t.Error("ok = true, se esperaba false")
	}
}

// Criterio 6: Paises dos veces → una sola petición (caché), sin códigos vacíos
// y ordenado por nombre.
func TestPaisesCache(t *testing.T) {
	var llamadas int32
	srv, cap := servidorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&llamadas, 1)
		responderJSON(w, leerTestdata(t, "paises.json"))
	})
	cliente := clientePara(srv, "pruebas/1")

	paises, err := cliente.Paises(context.Background())
	if err != nil {
		t.Fatalf("Paises devolvió error: %v", err)
	}
	if cap.camino != "/json/countries" || cap.agente != "pruebas/1" {
		t.Errorf("camino/agente = %q/%q", cap.camino, cap.agente)
	}

	nombres := make([]string, 0, len(paises))
	for _, p := range paises {
		nombres = append(nombres, p.Nombre)
	}
	if !reflect.DeepEqual(nombres, []string{"Argentina", "France", "Spain"}) {
		t.Errorf("nombres = %v, se esperaban [Argentina France Spain]", nombres)
	}
	if paises[0].Codigo != "AR" || paises[0].Emisoras != 10 {
		t.Errorf("primer país = %+v", paises[0])
	}

	// La copia no debe alterar la caché.
	paises[0].Nombre = "mutado"
	otra, err := cliente.Paises(context.Background())
	if err != nil {
		t.Fatalf("segunda llamada a Paises: %v", err)
	}
	if otra[0].Nombre != "Argentina" {
		t.Errorf("la caché se alteró: %q", otra[0].Nombre)
	}
	if got := atomic.LoadInt32(&llamadas); got != 1 {
		t.Errorf("peticiones = %d, se esperaba 1", got)
	}
}

// Criterio 7: Compatible según el codec y HLS.
func TestCompatible(t *testing.T) {
	casos := []struct {
		nombre string
		codec  string
		hls    bool
		espera bool
	}{
		{"MP3", "MP3", false, true},
		{"minúsculas", "mp3", false, true},
		{"AAC", "AAC", false, true},
		{"AAC+", "AAC+", false, true},
		{"UNKNOWN", "UNKNOWN", false, true},
		{"OGG", "OGG", false, false},
		{"FLAC", "FLAC", false, false},
		{"HLS con OGG", "OGG", true, true},
		{"HLS con UNKNOWN", "UNKNOWN", true, true},
	}

	const uuid = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	for _, caso := range casos {
		hls := 0
		if caso.hls {
			hls = 1
		}
		cuerpo := []byte(fmt.Sprintf(
			`[{"stationuuid":%q,"name":"n","codec":%q,"hls":%d}]`, uuid, caso.codec, hls))
		srv, _ := servidorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
			responderJSON(w, cuerpo)
		})
		cliente := clientePara(srv, "")

		emisora, err := cliente.PorUUID(context.Background(), uuid)
		if err != nil {
			t.Fatalf("%s: PorUUID devolvió error: %v", caso.nombre, err)
		}
		if emisora.Compatible != caso.espera {
			t.Errorf("%s: Compatible = %v, se esperaba %v", caso.nombre, emisora.Compatible, caso.espera)
		}
	}
}

// Criterio 8: Clic llama a /json/url/<uuid> con el User-Agent.
func TestClic(t *testing.T) {
	srv, cap := servidorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		responderJSON(w, []byte(`{"ok":true}`))
	})
	cliente := clientePara(srv, "pruebas/1")

	const uuid = "11111111-1111-1111-1111-111111111111"
	cliente.Clic(context.Background(), uuid)
	if cap.camino != "/json/url/"+uuid {
		t.Errorf("camino = %q", cap.camino)
	}
	if cap.metodo != http.MethodGet || cap.agente != "pruebas/1" {
		t.Errorf("método/agente = %q/%q", cap.metodo, cap.agente)
	}
}

// Clic no revienta si el servidor falla: se queda en el log.
func TestClicErrorNoPropaga(t *testing.T) {
	srv, _ := servidorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	cliente := clientePara(srv, "")
	cliente.Clic(context.Background(), "11111111-1111-1111-1111-111111111111")
}

// Clic con un uuid fuera del patrón se registra y no llama a ningún servidor.
func TestClicUUIDInvalido(t *testing.T) {
	var llamadas int32
	srv, _ := servidorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&llamadas, 1)
		responderJSON(w, []byte(`{"ok":true}`))
	})
	cliente := clientePara(srv, "")

	for _, uuid := range []string{"", "abc/def", "con espacio"} {
		cliente.Clic(context.Background(), uuid)
	}
	if got := atomic.LoadInt32(&llamadas); got != 0 {
		t.Fatalf("Clic con uuid inválido hizo %d peticiones, se esperaban 0", got)
	}
}

// lectorInfinito entrega bytes sin acabar y anota cuántos se le han pedido.
type lectorInfinito struct{ leidos int }

func (l *lectorInfinito) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'x'
	}
	l.leidos += len(p)
	return len(p), nil
}

// transporteRespuestaFija devuelve siempre la misma respuesta.
type transporteRespuestaFija struct{ respuesta *http.Response }

func (t transporteRespuestaFija) RoundTrip(*http.Request) (*http.Response, error) {
	return t.respuesta, nil
}

// Al descartar el cuerpo de un error solo se leen tamanoMaximo bytes, no todo
// lo que quiera mandar el servidor.
func TestDescartaCuerpoConTope(t *testing.T) {
	const topeCuerpo = 4 << 20
	cuerpo := &lectorInfinito{}
	cliente := &catalogo.Cliente{
		HTTP: &http.Client{Transport: transporteRespuestaFija{respuesta: &http.Response{
			StatusCode: http.StatusInternalServerError,
			Status:     "500 Internal Server Error",
			Header:     http.Header{},
			Body:       io.NopCloser(cuerpo),
		}}},
		Servidores: func() []string { return []string{"https://servidor.test"} },
	}

	_, err := cliente.Buscar(context.Background(), catalogo.Consulta{Nombre: "x"})
	comprobarFallo(t, err, 502, "")
	if cuerpo.leidos != topeCuerpo {
		t.Fatalf("se descartaron %d bytes, se esperaban %d", cuerpo.leidos, topeCuerpo)
	}
}

// Una respuesta de más de 4 MB se corta y cuenta como error del servidor.
func TestTamanoMaximo(t *testing.T) {
	grande := bytes.Repeat([]byte("a"), (4<<20)+1)
	srv, _ := servidorDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write(grande)
	})
	cliente := clientePara(srv, "")

	_, err := cliente.Buscar(context.Background(), catalogo.Consulta{Nombre: "x"})
	comprobarFallo(t, err, 502, "4 MB")
}
