package logos

import (
	"context"
	"errors"
	"image/color"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"lauds/modules/lauds/servidor/podcasts/red"
	"lauds/modules/lauds/servidor/version"
)

// TestMain deja pasar los httptest.Server, que escuchan en 127.0.0.1; el resto
// de la red local sigue cerrado.
func TestMain(m *testing.M) {
	red.PermitirLoopback = true
	os.Exit(m.Run())
}

// buscadorDePrueba devuelve un buscador con el cliente por defecto.
func buscadorDePrueba() *Buscador {
	return &Buscador{}
}

// logoDePrueba mide una imagen PNG del tamaño pedido.
func logoDePrueba(t *testing.T, ancho, alto int) Logo {
	t.Helper()
	l, err := Medir(pngBytes(imagenLlena(ancho, alto, color.NRGBA{255, 0, 0, 255})))
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestBuscarEligeAppleTouchYColor(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/fav16.png", func(w http.ResponseWriter, r *http.Request) {
		w.Write(pngBytes(imagenLlena(16, 16, color.NRGBA{0, 255, 0, 255})))
	})
	mux.HandleFunc("/apple180.png", func(w http.ResponseWriter, r *http.Request) {
		w.Write(pngBytes(imagenRojaConBorde(180)))
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<html><head><link rel="apple-touch-icon" href="/apple180.png"></head></html>`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	b := buscadorDePrueba()
	l, err := b.Buscar(context.Background(), srv.URL+"/fav16.png", srv.URL+"/")
	if err != nil {
		t.Fatalf("Buscar: %v", err)
	}
	if l.Ancho != 180 || l.Alto != 180 {
		t.Fatalf("Buscar eligió %dx%d, quiero 180x180", l.Ancho, l.Alto)
	}
	if _, _, _, ok := parseHex(l.Color); !ok {
		t.Fatalf("Buscar no trajo color dominante: %q", l.Color)
	}
}

// TestBuscarPrefiereIconoAntesQueOg: un og:image grande no gana a un icono que
// ya supera la nota mínima; og solo se prueba como último recurso.
func TestBuscarPrefiereIconoAntesQueOg(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/apple.png", func(w http.ResponseWriter, r *http.Request) {
		w.Write(pngBytes(imagenLlena(180, 180, color.NRGBA{0, 255, 0, 255})))
	})
	mux.HandleFunc("/og.png", func(w http.ResponseWriter, r *http.Request) {
		w.Write(pngBytes(imagenLlena(1200, 630, color.NRGBA{255, 0, 0, 255})))
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`<link rel="apple-touch-icon" href="/apple.png">` +
			`<meta property="og:image" content="/og.png">`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	b := buscadorDePrueba()
	l, err := b.Buscar(context.Background(), "", srv.URL+"/")
	if err != nil {
		t.Fatalf("Buscar: %v", err)
	}
	if l.Ancho != 180 || l.Alto != 180 {
		t.Fatalf("Buscar eligió %dx%d, quiero el icono de 180", l.Ancho, l.Alto)
	}
}

func TestBuscarSinLogoSuficiente(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(pngBytes(imagenLlena(16, 16, color.NRGBA{0, 0, 255, 255})))
	}))
	defer srv.Close()

	b := buscadorDePrueba()
	if _, err := b.Buscar(context.Background(), srv.URL+"/fav.png", ""); !errors.Is(err, ErrSinLogo) {
		t.Fatalf("Buscar con solo 16 px = %v, quiero ErrSinLogo", err)
	}
}

func TestBuscarSalta404(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/bueno.png", func(w http.ResponseWriter, r *http.Request) {
		w.Write(pngBytes(imagenLlena(200, 200, color.NRGBA{255, 0, 0, 255})))
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`<link rel="icon" sizes="200x200" href="/bueno.png">`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	b := buscadorDePrueba()
	l, err := b.Buscar(context.Background(), srv.URL+"/roto.png", srv.URL+"/")
	if err != nil {
		t.Fatalf("Buscar: %v", err)
	}
	if l.Ancho != 200 || l.Alto != 200 {
		t.Fatalf("Buscar saltó mal el 404: %+v", l)
	}
}

func TestBuscarUsaAgente(t *testing.T) {
	var visto string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		visto = r.Header.Get("User-Agent")
		w.Write(pngBytes(imagenLlena(100, 100, color.NRGBA{255, 0, 0, 255})))
	}))
	defer srv.Close()

	b := buscadorDePrueba()
	if _, err := b.Buscar(context.Background(), srv.URL+"/f.png", ""); err != nil {
		t.Fatalf("Buscar: %v", err)
	}
	if visto != "lauds/"+version.Numero+" (radio)" {
		t.Fatalf("User-Agent = %q", visto)
	}
}

func TestDescargarMideYColorea(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(pngBytes(imagenRojaConBorde(120)))
	}))
	defer srv.Close()

	b := buscadorDePrueba()
	l, err := b.Descargar(context.Background(), srv.URL+"/logo.png")
	if err != nil {
		t.Fatalf("Descargar: %v", err)
	}
	if l.Ancho != 120 || l.Alto != 120 || l.Ext != "png" {
		t.Fatalf("Descargar = %+v", l)
	}
	if l.Color == "" {
		t.Fatal("Descargar no calculó color")
	}
}

func TestGuardarDejaUnSoloFichero(t *testing.T) {
	dir := t.TempDir()
	b := &Buscador{Carpeta: dir}
	png := logoDePrueba(t, 64, 64)
	jpg := Logo{Datos: []byte("jpeg"), Tipo: "image/jpeg", Ext: "jpg", Ancho: 64, Alto: 64}

	if _, err := b.Guardar("abc", png); err != nil {
		t.Fatalf("Guardar PNG: %v", err)
	}
	nombre, err := b.Guardar("abc", jpg)
	if err != nil {
		t.Fatalf("Guardar JPG: %v", err)
	}
	if nombre != "abc.jpg" {
		t.Fatalf("nombre = %q, quiero abc.jpg", nombre)
	}
	entradas, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entradas) != 1 || entradas[0].Name() != "abc.jpg" {
		t.Fatalf("quedaron ficheros: %v", nombres(entradas))
	}
}

func TestGuardarIDInvalido(t *testing.T) {
	b := &Buscador{Carpeta: t.TempDir()}
	if _, err := b.Guardar("../x", logoDePrueba(t, 64, 64)); err == nil {
		t.Fatal("Guardar con id ../x no devolvió error")
	}
}

// TestGuardarExtensionInvalida rechaza una extensión fuera de las seis
// admitidas para no escribir un fichero raro en la carpeta.
func TestGuardarExtensionInvalida(t *testing.T) {
	b := &Buscador{Carpeta: t.TempDir()}
	l := Logo{Datos: []byte("x"), Tipo: "text/php", Ext: "php"}
	if _, err := b.Guardar("abc", l); err == nil {
		t.Fatal("Guardar con extensión php no devolvió error")
	}
}

// TestBuscarContextoCancelado devuelve el error del contexto, no ErrSinLogo.
func TestBuscarContextoCancelado(t *testing.T) {
	ctx, cancelar := context.WithCancel(context.Background())
	cancelar()

	b := buscadorDePrueba()
	if _, err := b.Buscar(ctx, "http://emisora.example/favicon.ico", ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("Buscar con contexto cancelado = %v, quiero context.Canceled", err)
	}
}

func TestBorrar(t *testing.T) {
	dir := t.TempDir()
	b := &Buscador{Carpeta: dir}
	if _, err := b.Guardar("abc", logoDePrueba(t, 64, 64)); err != nil {
		t.Fatal(err)
	}
	if err := b.Borrar("abc"); err != nil {
		t.Fatalf("Borrar: %v", err)
	}
	entradas, _ := os.ReadDir(dir)
	if len(entradas) != 0 {
		t.Fatalf("quedaron ficheros: %v", nombres(entradas))
	}
	if err := b.Borrar("abc"); err != nil {
		t.Fatalf("Borrar sin ficheros: %v", err)
	}
}

// TestDescargarRechazaRedLocal comprueba que el guardián corta las direcciones
// de la red interna, incluidas Tailscale y 0.0.0.0, antes de conectar.
func TestDescargarRechazaRedLocal(t *testing.T) {
	red.PermitirLoopback = false
	defer func() { red.PermitirLoopback = true }()
	for _, host := range []string{"10.0.0.1", "192.168.1.1", "127.0.0.1", "169.254.1.1", "100.64.0.1", "100.100.100.100", "0.0.0.0", "[::1]", "[fe80::1]"} {
		_, err := (&Buscador{}).Descargar(context.Background(), "http://"+host+"/logo.png")
		if !errors.Is(err, red.ErrLocal) {
			t.Errorf("Descargar(%s): error = %v, quería ErrLocal", host, err)
		}
	}
}

// TestGuardianMiraLaIPDeLaConexion comprueba que un nombre que resuelve a la red
// local se corta en el dial, sin llegar a pedirle nada.
func TestGuardianMiraLaIPDeLaConexion(t *testing.T) {
	var peticiones atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { peticiones.Add(1) }))
	defer srv.Close()
	red.PermitirLoopback = false
	defer func() { red.PermitirLoopback = true }()

	puerto := srv.URL[strings.LastIndexByte(srv.URL, ':'):]
	_, err := (&Buscador{}).Descargar(context.Background(), "http://localhost"+puerto+"/logo.png")
	if !errors.Is(err, red.ErrLocal) {
		t.Fatalf("error = %v, quería ErrLocal", err)
	}
	if n := peticiones.Load(); n != 0 {
		t.Fatalf("el servidor local recibió %d peticiones", n)
	}
}

// TestDescargarRechazaEsquema comprueba que solo se admiten http y https.
func TestDescargarRechazaEsquema(t *testing.T) {
	b := buscadorDePrueba()
	if _, err := b.Descargar(context.Background(), "file:///etc/passwd"); err == nil {
		t.Fatal("Descargar no rechazó file://")
	}
}

// TestDescargarRechazaRedireccionPrivada comprueba que el guardián se aplica
// también tras una redirección.
func TestDescargarRechazaRedireccionPrivada(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://10.0.0.1/logo.png", http.StatusFound)
	}))
	defer srv.Close()

	if _, err := (&Buscador{}).Descargar(context.Background(), srv.URL); !errors.Is(err, red.ErrLocal) {
		t.Fatalf("error = %v, quería ErrLocal", err)
	}
}

func nombres(entradas []os.DirEntry) []string {
	salida := make([]string, 0, len(entradas))
	for _, e := range entradas {
		salida = append(salida, e.Name())
	}
	return salida
}
