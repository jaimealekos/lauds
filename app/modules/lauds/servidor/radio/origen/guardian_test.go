package origen

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"unicode/utf8"

	"lauds/modules/lauds/servidor/podcasts/red"
)

// TestMain deja pasar los httptest.Server, que escuchan en 127.0.0.1; el resto
// de la red local sigue cerrado.
func TestMain(m *testing.M) {
	red.PermitirLoopback = true
	os.Exit(m.Run())
}

// sinBucleLocal cierra también el bucle local durante una prueba, como en
// producción.
func sinBucleLocal(t *testing.T) {
	t.Helper()
	red.PermitirLoopback = false
	t.Cleanup(func() { red.PermitirLoopback = true })
}

// D2: el cliente de las emisoras no conecta con el bucle local, ni por http ni
// por https, así que /api/radio/probar no delata puertos.
func TestAbrirRechazaLaRedLocal(t *testing.T) {
	var peticiones atomic.Int32
	servidor := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { peticiones.Add(1) }))
	defer servidor.Close()
	sinBucleLocal(t)

	for _, direccion := range []string{servidor.URL + "/directo", "https://127.0.0.1:1/directo", "http://127.0.0.1:1/cerrado"} {
		_, err := Abrir(context.Background(), nil, direccion)
		if err == nil || !strings.Contains(err.Error(), variableRedLocal) {
			t.Errorf("Abrir(%s) = %v, quería el aviso de red local", direccion, err)
		}
	}
	if n := peticiones.Load(); n != 0 {
		t.Fatalf("el servidor local recibió %d peticiones", n)
	}
}

// D2: una redirección o una lista de una emisora tampoco llegan a la red local.
func TestListaYRedireccionNoLleganALaRedLocal(t *testing.T) {
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redir" {
			http.Redirect(w, r, "http://192.168.1.1/admin", http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "audio/x-scpls")
		fmt.Fprint(w, "[playlist]\nFile1=http://10.0.0.1/stream\n")
	}))
	defer servidor.Close()

	for _, ruta := range []string{"/redir", "/lista.pls"} {
		_, err := Abrir(context.Background(), nil, servidor.URL+ruta)
		if err == nil || !strings.Contains(err.Error(), variableRedLocal) {
			t.Errorf("Abrir(%s) = %v, quería el aviso de red local", ruta, err)
		}
	}
}

// D2: el guardián deja pasar las emisoras públicas.
func TestControlEmisoraDejaLasPublicas(t *testing.T) {
	for _, direccion := range []string{"93.184.216.34:80", "[2606:4700::1111]:443"} {
		if err := controlEmisora("tcp", direccion, nil); err != nil {
			t.Errorf("controlEmisora(%s) = %v", direccion, err)
		}
	}
}

// D2: con la variable puesta se sintonizan emisoras locales; apagada por defecto.
func TestVariableRedLocal(t *testing.T) {
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Write(audioMP3(5000))
	}))
	defer servidor.Close()
	sinBucleLocal(t)
	permitirRedLocal = true
	defer func() { permitirRedLocal = false }()

	f, err := Abrir(context.Background(), nil, servidor.URL+"/directo")
	if err != nil {
		t.Fatalf("Abrir = %v", err)
	}
	f.Cerrar()

	for valor, quiero := range map[string]bool{"": false, "0": false, "si": false, "1": true} {
		got := redLocalPermitida(func(nombre string) string {
			if nombre == variableRedLocal {
				return valor
			}
			return "1"
		})
		if got != quiero {
			t.Errorf("%s=%q: %v, quería %v", variableRedLocal, valor, got, quiero)
		}
	}
}

// D6: el título de una emisora se recorta sin partir un carácter.
func TestTituloConTope(t *testing.T) {
	f := &Flujo{}
	f.encolarTitulo(strings.Repeat("é", topeTituloBytes))
	f.encolarTitulo("corto")

	largo, _ := f.desencolarTitulo()
	if len(largo.Titulo) > topeTituloBytes || len(largo.Titulo) < topeTituloBytes-1 {
		t.Errorf("título de %d bytes, tope %d", len(largo.Titulo), topeTituloBytes)
	}
	if !utf8.ValidString(largo.Titulo) {
		t.Error("el recorte partió un carácter")
	}
	if corto, _ := f.desencolarTitulo(); corto.Titulo != "corto" {
		t.Errorf("título corto = %q", corto.Titulo)
	}
}
