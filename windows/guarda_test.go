// Pruebas de guarda.go. GuardaJS y OrigenDe son puras; comprobarServidor usa
// servidores httptest locales y nunca sale a la red.
package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// 1. La guarda lleva el origen entrecomillado y una línea «delete window.» por
// cada puente, recorriendo la misma lista que usa el código.
func TestGuardaJSBorraCadaPuenteYVuelveAlOrigen(t *testing.T) {
	const origen = "http://127.0.0.1:1"
	js := GuardaJS(origen)

	if !strings.Contains(js, `var ok = "http://127.0.0.1:1";`) {
		t.Errorf("GuardaJS debería llevar el origen entrecomillado y fue:\n%s", js)
	}

	vistos := make(map[string]bool)
	for _, nombre := range nombresPuente {
		if vistos[nombre] {
			t.Errorf("el puente «%s» aparece dos veces en nombresPuente", nombre)
		}
		vistos[nombre] = true
		if !strings.Contains(js, "delete window."+nombre+";") {
			t.Errorf("GuardaJS debería borrar el puente «%s» y no lo hace:\n%s", nombre, js)
		}
	}
	if n := strings.Count(js, "\n  delete window."); n != len(nombresPuente) {
		t.Errorf("GuardaJS debería borrar %d puentes y borra %d:\n%s", len(nombresPuente), n, js)
	}

	for _, fragmento := range []string{
		"location.origin === ok",
		"location.href === 'about:blank'",
		"delete window.external.invoke",
		"Object.defineProperty(window.chrome, 'webview'",
		"location.replace(",
	} {
		if !strings.Contains(js, fragmento) {
			t.Errorf("falta %q en GuardaJS:\n%s", fragmento, js)
		}
	}
}

// 1b. La vuelta es al destino con las marcas de app e idioma, no al origen
// pelado: sin ellas la ventana perdería sus botones.
func TestGuardaJSVuelveAlDestinoConMarca(t *testing.T) {
	const origen = "http://h:1"
	js := GuardaJS(origen)
	destino := URLConMarca(origen, IdiomaDeWindows())

	if !strings.Contains(js, "location.replace("+strconv.Quote(destino)+")") {
		t.Errorf("GuardaJS debería volver a %q y fue:\n%s", destino, js)
	}
	if strings.Contains(js, "location.replace("+strconv.Quote(origen)+")") {
		t.Errorf("GuardaJS no debería volver al origen pelado, sin app=windows ni idioma:\n%s", js)
	}
}

// 2. OrigenDe se queda con esquema, host y puerto y descarta ruta y query; lo
// que no se puede analizar devuelve cadena vacía.
func TestOrigenDe(t *testing.T) {
	casos := []struct {
		entrada  string
		esperado string
	}{
		{"http://h:1/a?b=c", "http://h:1"},
		{"https://servidor:32500/ruta?x=1#/inicio", "https://servidor:32500"},
		// location.origin da el host en minúsculas y sin el puerto por defecto.
		{"http://SERVIDOR:32500", "http://servidor:32500"},
		{"https://H:443", "https://h"},
		{"http://H:80/ruta", "http://h"},
		{"HTTP://Servidor:8080", "http://servidor:8080"},
		{"%%", ""},
		{"", ""},
		{"mailto:x@y", ""},
		{"/solo/ruta", ""},
	}
	for _, caso := range casos {
		if obtenido := OrigenDe(caso.entrada); obtenido != caso.esperado {
			t.Errorf("OrigenDe(%q) debería dar %q y dio %q", caso.entrada, caso.esperado, obtenido)
		}
	}
}

// 3a. Cualquier respuesta HTTP vale, un 403 incluido.
func TestComprobarServidorAceptaUn403(t *testing.T) {
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer servidor.Close()

	if err := comprobarServidor(servidor.URL, time.Second); err != nil {
		t.Errorf("un 403 debería valer y comprobarServidor devolvió: %v", err)
	}
}

// 3b. Una redirección también es una respuesta: no se sigue.
func TestComprobarServidorNoSigueRedirecciones(t *testing.T) {
	var peticiones int32
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&peticiones, 1)
		http.Redirect(w, r, "/destino", http.StatusFound)
	}))
	defer servidor.Close()

	if err := comprobarServidor(servidor.URL, time.Second); err != nil {
		t.Errorf("un 302 debería valer y comprobarServidor devolvió: %v", err)
	}
	if n := atomic.LoadInt32(&peticiones); n != 1 {
		t.Errorf("no debería seguir la redirección y pidió %d veces", n)
	}
}

// 3c. Un puerto cerrado es un error de red.
func TestComprobarServidorFallaConPuertoCerrado(t *testing.T) {
	escucha, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("no se pudo abrir un puerto de pruebas: %v", err)
	}
	direccion := escucha.Addr().String()
	escucha.Close()

	if err := comprobarServidor("http://"+direccion, time.Second); err == nil {
		t.Error("un puerto cerrado debería devolver error y no lo hizo")
	}
}

// 3d. Si se vence el plazo, la comprobación falla.
func TestComprobarServidorFallaConPlazoVencido(t *testing.T) {
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer servidor.Close()

	if err := comprobarServidor(servidor.URL, 50*time.Millisecond); err == nil {
		t.Error("un plazo vencido debería devolver error y no lo hizo")
	}
}

// 3e. La query se quita antes de pedir: el servidor no la recibe.
func TestComprobarServidorNoEnviaLaQuery(t *testing.T) {
	consultas := make(chan string, 1)
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		consultas <- r.URL.RawQuery
		w.WriteHeader(http.StatusOK)
	}))
	defer servidor.Close()

	if err := comprobarServidor(servidor.URL+"/ruta?secreto=1&otra=2", time.Second); err != nil {
		t.Fatalf("comprobarServidor devolvió error: %v", err)
	}
	select {
	case consulta := <-consultas:
		if consulta != "" {
			t.Errorf("el servidor no debería recibir la query y recibió %q", consulta)
		}
	case <-time.After(time.Second):
		t.Fatal("el servidor no llegó a recibir la petición")
	}
}
