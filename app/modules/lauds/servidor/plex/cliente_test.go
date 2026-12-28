package plex

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/fallo"
)

// capturarRegistro recoge lo que el cliente escribe en el registro para poder
// comprobar que no lleva secretos. Restaura el destino al acabar la prueba.
func capturarRegistro(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	anterior := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(anterior) })
	return &buf
}

// TestPedirCabecerasDeCliente comprueba las ocho cabeceras de identificación y
// que sin token no se manda X-Plex-Token.
func TestPedirCabecerasDeCliente(t *testing.T) {
	cabeceras := make(chan http.Header, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cabeceras <- r.Header.Clone()
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := Nuevo("id-prueba")
	resp, err := c.Pedir(context.Background(), srv.URL, "/x", Opciones{Token: "TOKEN-SECRETO"})
	if err != nil {
		t.Fatalf("Pedir devolvió error: %v", err)
	}
	resp.Body.Close()

	dispositivo := "Linux"
	if runtime.GOOS == "windows" {
		dispositivo = "Windows"
	}
	recibidas := <-cabeceras
	esperadas := map[string]string{
		"X-Plex-Client-Identifier": "id-prueba",
		"X-Plex-Product":           "lauds",
		"X-Plex-Version":           "0.2.0",
		"X-Plex-Platform":          "Web",
		"X-Plex-Device":            dispositivo,
		"X-Plex-Device-Name":       "lauds",
		"Accept":                   "application/json",
		"X-Plex-Token":             "TOKEN-SECRETO",
	}
	for nombre, valor := range esperadas {
		if obtenido := recibidas.Get(nombre); obtenido != valor {
			t.Errorf("%s = %q, se esperaba %q", nombre, obtenido, valor)
		}
	}

	resp, err = c.Pedir(context.Background(), srv.URL, "/x", Opciones{})
	if err != nil {
		t.Fatalf("Pedir sin token devolvió error: %v", err)
	}
	resp.Body.Close()
	recibidas = <-cabeceras
	if _, hay := recibidas["X-Plex-Token"]; hay {
		t.Errorf("sin token, X-Plex-Token = %q, no debería ir", recibidas.Get("X-Plex-Token"))
	}
}

// TestPedirOpciones comprueba que las opciones pisan las cabeceras de cliente y
// que método, cuerpo y Content-Length llegan.
func TestPedirOpciones(t *testing.T) {
	type peticion struct {
		metodo   string
		cuerpo   string
		longitud int64
		accept   string
		rango    string
	}
	recibidas := make(chan peticion, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		datos, _ := io.ReadAll(r.Body)
		recibidas <- peticion{
			metodo:   r.Method,
			cuerpo:   string(datos),
			longitud: r.ContentLength,
			accept:   r.Header.Get("Accept"),
			rango:    r.Header.Get("Range"),
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := Nuevo("id-prueba")
	resp, err := c.Pedir(context.Background(), srv.URL, "/x", Opciones{
		Metodo:    http.MethodPut,
		Cuerpo:    []byte("abc"),
		Cabeceras: map[string]string{"Accept": "image/*", "Range": "bytes=0-1"},
	})
	if err != nil {
		t.Fatalf("Pedir devolvió error: %v", err)
	}
	resp.Body.Close()

	p := <-recibidas
	if p.metodo != http.MethodPut {
		t.Errorf("método = %q, se esperaba PUT", p.metodo)
	}
	if p.cuerpo != "abc" {
		t.Errorf("cuerpo = %q, se esperaba %q", p.cuerpo, "abc")
	}
	if p.longitud != 3 {
		t.Errorf("Content-Length = %d, se esperaba 3", p.longitud)
	}
	if p.accept != "image/*" {
		t.Errorf("Accept = %q, se esperaba image/*", p.accept)
	}
	if p.rango != "bytes=0-1" {
		t.Errorf("Range = %q, se esperaba bytes=0-1", p.rango)
	}
}

// TestPedirEstadoNo2xx comprueba que la respuesta llega tal cual, sin error,
// para que quien llama lea el cuerpo.
func TestPedirEstadoNo2xx(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		io.WriteString(w, "no")
	}))
	defer srv.Close()

	c := Nuevo("id-prueba")
	resp, err := c.Pedir(context.Background(), srv.URL, "/x", Opciones{})
	if err != nil {
		t.Fatalf("Pedir devolvió error: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("estado = %d, se esperaba 404", resp.StatusCode)
	}
	datos, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("leer el cuerpo devolvió error: %v", err)
	}
	if string(datos) != "no" {
		t.Errorf("cuerpo = %q, se esperaba %q", datos, "no")
	}
}

// TestPedirPlazo comprueba el 504 y que el registro no lleva query ni token.
func TestPedirPlazo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer srv.Close()

	registro := capturarRegistro(t)
	c := Nuevo("id-prueba")
	inicio := time.Now()
	_, err := c.Pedir(context.Background(), srv.URL, "/x?X-Plex-Token=TOKEN-SECRETO", Opciones{Plazo: 50 * time.Millisecond})
	if transcurrido := time.Since(inicio); transcurrido > 5*time.Second {
		t.Errorf("tardó %v, se esperaba menos de 5s (sin plazo se colgaría)", transcurrido)
	}
	var f *fallo.Error
	if !errors.As(err, &f) || f.Estado != 504 || f.Mensaje != "Plex no respondió a tiempo" {
		t.Fatalf("err = %v, se esperaba fallo 504", err)
	}
	texto := registro.String()
	if !strings.Contains(texto, "no respondió en 50ms") {
		t.Errorf("registro = %q, se esperaba «no respondió en 50ms»", texto)
	}
	if !strings.Contains(texto, "/x") {
		t.Errorf("registro = %q, debería llevar el camino /x", texto)
	}
	if strings.Contains(texto, "TOKEN-SECRETO") || strings.Contains(texto, "?") {
		t.Errorf("registro = %q, no debería llevar la query ni el token", texto)
	}
}

// TestPedirPlazoNoCubreElCuerpo comprueba que, llegadas las cabeceras, el plazo
// ya no corta la lectura del cuerpo.
func TestPedirPlazoNoCubreElCuerpo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		time.Sleep(80 * time.Millisecond)
		io.WriteString(w, "cuerpo")
	}))
	defer srv.Close()

	c := Nuevo("id-prueba")
	resp, err := c.Pedir(context.Background(), srv.URL, "/x", Opciones{Plazo: 50 * time.Millisecond})
	if err != nil {
		t.Fatalf("Pedir devolvió error: %v", err)
	}
	defer resp.Body.Close()
	datos, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("leer el cuerpo devolvió error: %v", err)
	}
	if string(datos) != "cuerpo" {
		t.Errorf("cuerpo = %q, se esperaba %q", datos, "cuerpo")
	}
}

// TestPedirPuertoCerrado comprueba el 502 y que ni el error ni el registro
// llevan el token.
func TestPedirPuertoCerrado(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	base := srv.URL
	srv.Close()

	registro := capturarRegistro(t)
	c := Nuevo("id-prueba")
	_, err := c.Pedir(context.Background(), base, "/x?X-Plex-Token=TOKEN-SECRETO", Opciones{})
	var f *fallo.Error
	if !errors.As(err, &f) || f.Estado != 502 || f.Mensaje != "No se pudo conectar con Plex" {
		t.Fatalf("err = %v, se esperaba fallo 502", err)
	}
	for _, texto := range []string{err.Error(), registro.String()} {
		if strings.Contains(texto, "TOKEN-SECRETO") || strings.Contains(texto, "?") {
			t.Errorf("texto con secreto o query: %q", texto)
		}
	}
}

// TestPedirContextoCancelado comprueba que la marcha de quien pidió no se
// registra ni se convierte en fallo de Plex.
func TestPedirContextoCancelado(t *testing.T) {
	ctx, cancelar := context.WithCancel(context.Background())
	cancelar()

	registro := capturarRegistro(t)
	c := Nuevo("id-prueba")
	_, err := c.Pedir(ctx, "http://127.0.0.1:1", "/x", Opciones{})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, se esperaba context.Canceled", err)
	}
	var f *fallo.Error
	if errors.As(err, &f) {
		t.Errorf("err = %v, no debería ser *fallo.Error", err)
	}
	if registro.Len() != 0 {
		t.Errorf("registro = %q, no debería registrar nada", registro.String())
	}
}

// TestCerrarCuerpoCancelaPeticion comprueba que cerrar el cuerpo corta la
// petición que seguía en marcha.
func TestCerrarCuerpoCancelaPeticion(t *testing.T) {
	terminado := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		close(terminado)
	}))
	defer srv.Close()

	c := Nuevo("id-prueba")
	resp, err := c.Pedir(context.Background(), srv.URL, "/x", Opciones{})
	if err != nil {
		t.Fatalf("Pedir devolvió error: %v", err)
	}
	resp.Body.Close()
	select {
	case <-terminado:
	case <-time.After(time.Second):
		t.Fatal("el contexto del manejador no terminó al cerrar el cuerpo")
	}
}

// TestJSON recorre los cuatro desenlaces de JSON: descodificar, cuerpo vacío,
// respuesta que no es JSON y estado fuera de 2xx.
func TestJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/valido":
			io.WriteString(w, `{"MediaContainer":{"size":1}}`)
		case "/vacio":
			w.WriteHeader(http.StatusOK)
		case "/html":
			io.WriteString(w, "<html>")
		default:
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, "no")
		}
	}))
	defer srv.Close()

	c := Nuevo("id-prueba")

	t.Run("descodifica", func(t *testing.T) {
		var destino map[string]any
		if err := c.JSON(context.Background(), srv.URL, "/valido", Opciones{}, &destino); err != nil {
			t.Fatalf("JSON devolvió error: %v", err)
		}
		contenedor, ok := destino["MediaContainer"].(map[string]any)
		if !ok || contenedor["size"] != float64(1) {
			t.Errorf("destino = %#v", destino)
		}
	})

	t.Run("cuerpo vacío", func(t *testing.T) {
		destino := map[string]any{"a": float64(1)}
		if err := c.JSON(context.Background(), srv.URL, "/vacio", Opciones{}, &destino); err != nil {
			t.Fatalf("JSON devolvió error: %v", err)
		}
		if len(destino) != 1 || destino["a"] != float64(1) {
			t.Errorf("destino = %#v, no debería cambiar", destino)
		}
	})

	t.Run("no es JSON", func(t *testing.T) {
		registro := capturarRegistro(t)
		var destino map[string]any
		err := c.JSON(context.Background(), srv.URL, "/html", Opciones{}, &destino)
		var f *fallo.Error
		if !errors.As(err, &f) || f.Estado != 502 || f.Mensaje != "Respuesta de Plex no es JSON" {
			t.Fatalf("err = %v, se esperaba fallo 502", err)
		}
		if registro.Len() == 0 {
			t.Error("se esperaba un registro de respuesta inesperada")
		}
	})

	t.Run("404 sin query en el mensaje", func(t *testing.T) {
		var destino map[string]any
		err := c.JSON(context.Background(), srv.URL, "/library/metadata/5?X-Plex-Token=TOKEN-SECRETO&a=1", Opciones{}, &destino)
		var f *fallo.Error
		if !errors.As(err, &f) || f.Estado != 404 || f.Mensaje != "Plex 404 en /library/metadata/5" {
			t.Fatalf("err = %v, se esperaba fallo 404", err)
		}
		if strings.Contains(err.Error(), "TOKEN-SECRETO") {
			t.Errorf("el error lleva el token: %v", err)
		}
	})

	t.Run("error al leer el cuerpo", func(t *testing.T) {
		srv := servidorCuerpoIncompleto(t)
		registro := capturarRegistro(t)
		var destino map[string]any
		err := c.JSON(context.Background(), srv.URL, "/x", Opciones{}, &destino)
		var f *fallo.Error
		if !errors.As(err, &f) || f.Estado != 502 || f.Mensaje != "No se pudo conectar con Plex" {
			t.Fatalf("err = %v, se esperaba fallo 502", err)
		}
		if registro.Len() == 0 {
			t.Error("se esperaba un registro de error de conexión")
		}
	})
}

// servidorCuerpoIncompleto declara Content-Length 100 y solo manda 3 bytes, de
// modo que leer el cuerpo da error.
func servidorCuerpoIncompleto(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100")
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, "abc")
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestRedireccionOtroHost comprueba que una redirección a otro host se corta y
// el token no llega allí.
func TestRedireccionOtroHost(t *testing.T) {
	var visitas atomic.Int32
	destino := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		visitas.Add(1)
	}))
	defer destino.Close()
	origen := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, destino.URL+"/robar", http.StatusFound)
	}))
	defer origen.Close()
	capturarRegistro(t)

	_, err := Nuevo("id-prueba").Pedir(context.Background(), origen.URL, "/x", Opciones{Token: "TOKEN-SECRETO"})
	var propio *fallo.Error
	if !errors.As(err, &propio) || propio.Estado != http.StatusBadGateway {
		t.Fatalf("error = %v, se esperaba un 502", err)
	}
	if n := visitas.Load(); n != 0 {
		t.Errorf("el otro host recibió %d peticiones", n)
	}
}

// TestRedireccionMismoHost comprueba que dentro del mismo host se sigue y que
// las redirecciones sin fin se cortan.
func TestRedireccionMismoHost(t *testing.T) {
	var vueltas atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/a":
			http.Redirect(w, r, "/b", http.StatusFound)
		case "/bucle":
			vueltas.Add(1)
			http.Redirect(w, r, "/bucle", http.StatusFound)
		default:
			io.WriteString(w, r.Header.Get("X-Plex-Token"))
		}
	}))
	defer srv.Close()
	capturarRegistro(t)
	c := Nuevo("id-prueba")

	resp, err := c.Pedir(context.Background(), srv.URL, "/a", Opciones{Token: "TOKEN"})
	if err != nil {
		t.Fatalf("Pedir devolvió error: %v", err)
	}
	defer resp.Body.Close()
	if datos, _ := io.ReadAll(resp.Body); string(datos) != "TOKEN" {
		t.Errorf("cuerpo = %q, el token debía seguir la redirección", datos)
	}

	if _, err := c.Pedir(context.Background(), srv.URL, "/bucle", Opciones{}); err == nil {
		t.Error("un bucle de redirecciones debería dar error")
	}
	if n := vueltas.Load(); n != maximoRedirecciones {
		t.Errorf("el bucle dio %d vueltas, se esperaban %d", n, maximoRedirecciones)
	}
}

// TestJSONTope comprueba que un cuerpo de más del tope no se lee entero y que
// el tope justo sí vale.
func TestJSONTope(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"a":1}   `+strings.Repeat(" ", len(r.URL.Query().Get("mas"))))
	}))
	defer srv.Close()
	capturarRegistro(t)
	c := Nuevo("id-prueba")
	c.topeJSON = 10

	var destino map[string]int
	if err := c.JSON(context.Background(), srv.URL, "/x", Opciones{}, &destino); err != nil {
		t.Errorf("en el tope justo: %v", err)
	}
	err := c.JSON(context.Background(), srv.URL, "/x?mas=1", Opciones{}, &destino)
	var propio *fallo.Error
	if !errors.As(err, &propio) || propio.Estado != http.StatusBadGateway || propio.Mensaje != "Respuesta de Plex demasiado grande" {
		t.Errorf("pasado el tope: error = %v", err)
	}
}

// TestJSONPlazoLectura comprueba que un cuerpo que no acaba de llegar se corta
// al vencer el plazo de lectura, que empieza con las cabeceras.
func TestJSONPlazoLectura(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-time.After(3 * time.Second):
		}
	}))
	defer srv.Close()
	registro := capturarRegistro(t)

	var destino map[string]int
	hecho := make(chan error, 1)
	go func() {
		hecho <- Nuevo("id-prueba").JSON(context.Background(), srv.URL, "/x?t=SECRETO", Opciones{PlazoLectura: 50 * time.Millisecond}, &destino)
	}()
	select {
	case err := <-hecho:
		var propio *fallo.Error
		if !errors.As(err, &propio) || propio.Estado != http.StatusBadGateway {
			t.Errorf("error = %v, se esperaba un 502", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("JSON no cortó la lectura")
	}
	if texto := registro.String(); !strings.Contains(texto, "no acabó de enviar el cuerpo") || strings.Contains(texto, "SECRETO") {
		t.Errorf("registro = %q", texto)
	}
}

// TestOrigenDeSinCredenciales comprueba que el registro no lleva credenciales ni
// query, ni saltos de línea de una base que no se entiende como URL.
func TestOrigenDeSinCredenciales(t *testing.T) {
	casos := []struct{ base, esperado string }{
		{"http://u:clave@host:1/x?t=clave", "http://host:1"},
		{"//u:clave@host/x?t=clave", `"host/x"`},
		{"host/x#clave", `"host/x"`},
		{"http://[roto\nfalso?t=clave", `"http://[roto\nfalso"`},
	}
	for _, caso := range casos {
		if obtenido := origenDe(caso.base); obtenido != caso.esperado {
			t.Errorf("origenDe(%q) = %s, se esperaba %s", caso.base, obtenido, caso.esperado)
		}
	}
}
