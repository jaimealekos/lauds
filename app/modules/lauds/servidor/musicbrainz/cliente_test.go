package musicbrainz

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/fallo"
)

// capturaMB anota lo que llega al servidor falso de MusicBrainz: camino,
// cabeceras, formato y la hora de cada llegada. Los tests son concurrentes en
// el del límite, así que todo va con cerrojo.
type capturaMB struct {
	mu       sync.Mutex
	caminos  []string
	agentes  []string
	aceptar  []string
	formatos []string
	llegadas []time.Time
}

// apuntar guarda una petición.
func (c *capturaMB) apuntar(r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.caminos = append(c.caminos, r.URL.Path)
	c.agentes = append(c.agentes, r.Header.Get("User-Agent"))
	c.aceptar = append(c.aceptar, r.Header.Get("Accept"))
	c.formatos = append(c.formatos, r.URL.Query().Get("fmt"))
	c.llegadas = append(c.llegadas, time.Now())
}

// total es cuántas peticiones han llegado.
func (c *capturaMB) total() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.caminos)
}

// copiaLlegadas devuelve una copia de las horas de llegada.
func (c *capturaMB) copiaLlegadas() []time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	copia := make([]time.Time, len(c.llegadas))
	copy(copia, c.llegadas)
	return copia
}

// ultimoCamino devuelve el camino de la última petición que llegó.
func (c *capturaMB) ultimoCamino() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.caminos) == 0 {
		return ""
	}
	return c.caminos[len(c.caminos)-1]
}

// servidorMB arranca un servidor local que anota la petición y responde lo que
// haga atender. Nunca hay red real.
func servidorMB(t *testing.T, atender http.HandlerFunc) (*httptest.Server, *capturaMB) {
	t.Helper()
	captura := &capturaMB{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captura.apuntar(r)
		atender(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv, captura
}

// responderJSON escribe un cuerpo JSON tal cual.
func responderJSON(w http.ResponseWriter, datos []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.Write(datos)
}

// clientePara apunta un cliente nuevo a un servidor falso, sin espera entre
// peticiones.
func clientePara(t *testing.T, srv *httptest.Server) *Cliente {
	t.Helper()
	c, err := Nuevo(t.TempDir())
	if err != nil {
		t.Fatalf("Nuevo: %v", err)
	}
	c.Base = srv.URL
	c.HTTP = srv.Client()
	c.espera = 0
	return c
}

// comprobarFallo exige un *fallo.Error con ese estado y un mensaje que contenga
// el texto indicado.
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

// Criterio 1: toda petición a MusicBrainz lleva el User-Agent exacto, fmt=json y
// Accept: application/json.
func TestPeticionCabecerasYFormato(t *testing.T) {
	srv, captura := servidorMB(t, func(w http.ResponseWriter, r *http.Request) {
		responderJSON(w, []byte(`{"artists":[]}`))
	})
	cliente := clientePara(t, srv)

	if _, err := cliente.BuscarArtistas(context.Background(), "radiohead"); err != nil {
		t.Fatalf("BuscarArtistas: %v", err)
	}
	if captura.total() != 1 {
		t.Fatalf("peticiones = %d, se esperaba 1", captura.total())
	}
	captura.mu.Lock()
	defer captura.mu.Unlock()
	if captura.agentes[0] != AgenteUsuario {
		t.Errorf("User-Agent = %q, se esperaba %q", captura.agentes[0], AgenteUsuario)
	}
	if captura.aceptar[0] != "application/json" {
		t.Errorf("Accept = %q", captura.aceptar[0])
	}
	if captura.formatos[0] != "json" {
		t.Errorf("fmt = %q, se esperaba json", captura.formatos[0])
	}
}

// Criterio 2: con espera=200ms, tres consultas distintas desde tres gorrutinas
// llegan separadas al menos 200 ms.
func TestLimiteUnaPorSegundo(t *testing.T) {
	srv, captura := servidorMB(t, func(w http.ResponseWriter, r *http.Request) {
		responderJSON(w, []byte(`{"artists":[]}`))
	})
	cliente := clientePara(t, srv)
	cliente.espera = 200 * time.Millisecond

	var grupo sync.WaitGroup
	for i := 0; i < 3; i++ {
		grupo.Add(1)
		go func(n int) {
			defer grupo.Done()
			if _, err := cliente.BuscarArtistas(context.Background(), "grupo-"+string(rune('a'+n))); err != nil {
				t.Errorf("BuscarArtistas: %v", err)
			}
		}(i)
	}
	grupo.Wait()

	if captura.total() != 3 {
		t.Fatalf("peticiones = %d, se esperaban 3", captura.total())
	}
	llegadas := captura.copiaLlegadas()
	sort.Slice(llegadas, func(i, j int) bool { return llegadas[i].Before(llegadas[j]) })
	for i := 1; i < len(llegadas); i++ {
		if d := llegadas[i].Sub(llegadas[i-1]); d < 200*time.Millisecond {
			t.Errorf("llegadas separadas %v, se esperaba al menos 200ms", d)
		}
	}
}

// Criterio 3: 503 dos veces y luego 200 da resultado bueno en 3 peticiones; 503
// siempre acaba en 502 «saturado» tras 3.
func TestReintentosOcupado(t *testing.T) {
	t.Run("se recupera", func(t *testing.T) {
		var mu sync.Mutex
		llamadas := 0
		srv, captura := servidorMB(t, func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			llamadas++
			n := llamadas
			mu.Unlock()
			if n <= 2 {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			responderJSON(w, []byte(`{"artists":[{"id":"a","name":"A"}]}`))
		})
		cliente := clientePara(t, srv)
		artistas, err := cliente.BuscarArtistas(context.Background(), "x")
		if err != nil {
			t.Fatalf("BuscarArtistas: %v", err)
		}
		if len(artistas) != 1 {
			t.Errorf("artistas = %d, se esperaba 1", len(artistas))
		}
		if captura.total() != 3 {
			t.Errorf("peticiones = %d, se esperaban 3", captura.total())
		}
	})

	t.Run("saturado", func(t *testing.T) {
		srv, captura := servidorMB(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
		})
		cliente := clientePara(t, srv)
		_, err := cliente.BuscarArtistas(context.Background(), "x")
		comprobarFallo(t, err, http.StatusBadGateway, "saturado")
		if captura.total() != 3 {
			t.Errorf("peticiones = %d, se esperaban 3", captura.total())
		}
	})

	t.Run("429 se recupera", func(t *testing.T) {
		var mu sync.Mutex
		llamadas := 0
		srv, captura := servidorMB(t, func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			llamadas++
			n := llamadas
			mu.Unlock()
			if n <= 2 {
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			responderJSON(w, []byte(`{"artists":[{"id":"a","name":"A"}]}`))
		})
		cliente := clientePara(t, srv)
		artistas, err := cliente.BuscarArtistas(context.Background(), "x")
		if err != nil {
			t.Fatalf("BuscarArtistas: %v", err)
		}
		if len(artistas) != 1 || captura.total() != 3 {
			t.Errorf("artistas = %d, peticiones = %d", len(artistas), captura.total())
		}
	})
}

// Las esperas de 2 s y 4 s escalan con la espera inyectada.
func TestEsperasReintento(t *testing.T) {
	var mu sync.Mutex
	llamadas := 0
	srv, captura := servidorMB(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		llamadas++
		n := llamadas
		mu.Unlock()
		if n <= 2 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		responderJSON(w, []byte(`{"artists":[]}`))
	})
	cliente := clientePara(t, srv)
	cliente.espera = 50 * time.Millisecond

	if _, err := cliente.BuscarArtistas(context.Background(), "x"); err != nil {
		t.Fatalf("BuscarArtistas: %v", err)
	}
	llegadas := captura.copiaLlegadas()
	if len(llegadas) != 3 {
		t.Fatalf("peticiones = %d, se esperaban 3", len(llegadas))
	}
	// factor = 50ms/1s = 0,05 → 2 s y 4 s son 100 ms y 200 ms.
	primera := llegadas[1].Sub(llegadas[0])
	segunda := llegadas[2].Sub(llegadas[1])
	if primera < 80*time.Millisecond {
		t.Errorf("espera tras el primer 503 = %v, se esperaba ~100ms", primera)
	}
	if segunda < 160*time.Millisecond {
		t.Errorf("espera tras el segundo 503 = %v, se esperaba ~200ms", segunda)
	}
	if segunda <= primera {
		t.Errorf("la segunda espera (%v) debía ser mayor que la primera (%v)", segunda, primera)
	}
}

// Criterio nuevo: un 404 de MusicBrainz da ErrNoEncontrado y no se cachea.
func TestNoEncontrado(t *testing.T) {
	srv, captura := servidorMB(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	cliente := clientePara(t, srv)

	_, err := cliente.BuscarArtistas(context.Background(), "x")
	if !errors.Is(err, ErrNoEncontrado) {
		t.Fatalf("error = %v, se esperaba ErrNoEncontrado", err)
	}
	if _, err := cliente.BuscarArtistas(context.Background(), "x"); !errors.Is(err, ErrNoEncontrado) {
		t.Fatalf("segunda llamada = %v", err)
	}
	if captura.total() != 2 {
		t.Errorf("peticiones = %d, se esperaban 2 (los 404 no se cachean)", captura.total())
	}
}

// Criterio 4: la misma consulta dos veces solo pide una; con el reloj adelantado
// ocho días vuelve a pedir; si MusicBrainz falla y hay copia caducada, la sirve.
func TestCacheConsultas(t *testing.T) {
	var mu sync.Mutex
	fallar := false
	srv, captura := servidorMB(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		roto := fallar
		mu.Unlock()
		if roto {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		responderJSON(w, []byte(`{"artists":[{"id":"a","name":"A"}]}`))
	})
	cliente := clientePara(t, srv)

	reloj := time.Now()
	cliente.ahora = func() time.Time { return reloj }

	if _, err := cliente.BuscarArtistas(context.Background(), "x"); err != nil {
		t.Fatalf("BuscarArtistas: %v", err)
	}
	if _, err := cliente.BuscarArtistas(context.Background(), "x"); err != nil {
		t.Fatalf("BuscarArtistas (caché): %v", err)
	}
	if captura.total() != 1 {
		t.Errorf("peticiones = %d, se esperaba 1 (la segunda sale de caché)", captura.total())
	}

	reloj = reloj.Add(8 * 24 * time.Hour)
	artistas, err := cliente.BuscarArtistas(context.Background(), "x")
	if err != nil {
		t.Fatalf("BuscarArtistas (caducada): %v", err)
	}
	if len(artistas) != 1 {
		t.Errorf("artistas = %d, se esperaba 1", len(artistas))
	}
	if captura.total() != 2 {
		t.Errorf("peticiones = %d, se esperaban 2", captura.total())
	}

	mu.Lock()
	fallar = true
	mu.Unlock()
	reloj = reloj.Add(8 * 24 * time.Hour)
	artistas, err = cliente.BuscarArtistas(context.Background(), "x")
	if err != nil {
		t.Fatalf("con copia caducada no debía fallar: %v", err)
	}
	if len(artistas) != 1 {
		t.Errorf("artistas = %d, se esperaba 1", len(artistas))
	}
	if captura.total() != 3 {
		t.Errorf("peticiones = %d, se esperaban 3", captura.total())
	}
}

// Una búsqueda sin resultados no se cachea: la siguiente vuelve a pedir y
// recoge el resultado que antes faltaba (T64).
func TestCacheNoGuardaVacio(t *testing.T) {
	var mu sync.Mutex
	vacio := true
	srv, captura := servidorMB(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		sinNada := vacio
		mu.Unlock()
		if sinNada {
			responderJSON(w, []byte(`{"artists":[]}`))
			return
		}
		responderJSON(w, []byte(`{"artists":[{"id":"a","name":"A"}]}`))
	})
	cliente := clientePara(t, srv)

	artistas, err := cliente.BuscarArtistas(context.Background(), "x")
	if err != nil || len(artistas) != 0 {
		t.Fatalf("primera búsqueda = %d artistas, %v", len(artistas), err)
	}
	mu.Lock()
	vacio = false
	mu.Unlock()
	artistas, err = cliente.BuscarArtistas(context.Background(), "x")
	if err != nil {
		t.Fatalf("segunda búsqueda: %v", err)
	}
	if len(artistas) != 1 {
		t.Errorf("artistas = %d, se esperaba 1 (el vacío no debía quedar cacheado)", len(artistas))
	}
	if captura.total() != 2 {
		t.Errorf("peticiones = %d, se esperaban 2", captura.total())
	}
}

// Criterio 5: un MBID mal formado no llega a pedir nada.
func TestMBIDInvalidoNoPide(t *testing.T) {
	srv, captura := servidorMB(t, func(w http.ResponseWriter, r *http.Request) {
		responderJSON(w, []byte(`{}`))
	})
	cliente := clientePara(t, srv)

	_, err := cliente.Artista(context.Background(), "no-es-un-mbid")
	if !errors.Is(err, ErrMBIDInvalido) {
		t.Fatalf("error = %v, se esperaba ErrMBIDInvalido", err)
	}
	if captura.total() != 0 {
		t.Errorf("peticiones = %d, se esperaban 0", captura.total())
	}
}

// Criterio 13: con MusicBrainz caído y sin caché, 502 «no responde».
func TestSinConexion(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := srv.URL
	srv.Close()

	cliente, err := Nuevo(t.TempDir())
	if err != nil {
		t.Fatalf("Nuevo: %v", err)
	}
	cliente.Base = url
	cliente.HTTP = srv.Client()
	cliente.espera = 0

	_, err = cliente.BuscarArtistas(context.Background(), "x")
	comprobarFallo(t, err, http.StatusBadGateway, "MusicBrainz no responde")
}

// El cuerpo de una respuesta que no es JSON da 502 si no hay copia que servir.
func TestRespuestaNoJSON(t *testing.T) {
	srv, _ := servidorMB(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("esto no es json"))
	})
	cliente := clientePara(t, srv)
	_, err := cliente.BuscarArtistas(context.Background(), "x")
	comprobarFallo(t, err, http.StatusBadGateway, "no es JSON")
}

// Un 200 que no es JSON sirve la copia caducada en vez de fallar.
func TestRespuestaNoJSONSirveCopia(t *testing.T) {
	var mu sync.Mutex
	roto := false
	srv, captura := servidorMB(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		malo := roto
		mu.Unlock()
		if malo {
			w.Write([]byte("esto no es json"))
			return
		}
		responderJSON(w, []byte(`{"artists":[{"id":"a","name":"A"}]}`))
	})
	cliente := clientePara(t, srv)
	reloj := time.Now()
	cliente.ahora = func() time.Time { return reloj }

	if _, err := cliente.BuscarArtistas(context.Background(), "x"); err != nil {
		t.Fatalf("BuscarArtistas: %v", err)
	}
	reloj = reloj.Add(8 * 24 * time.Hour)
	mu.Lock()
	roto = true
	mu.Unlock()

	artistas, err := cliente.BuscarArtistas(context.Background(), "x")
	if err != nil {
		t.Fatalf("con copia caducada no debía fallar: %v", err)
	}
	if len(artistas) != 1 {
		t.Errorf("artistas = %d, se esperaba 1", len(artistas))
	}
	if captura.total() != 2 {
		t.Errorf("peticiones = %d, se esperaban 2", captura.total())
	}
}

// Una copia vigente pero ilegible se vuelve a pedir.
func TestCopiaVigenteIlegible(t *testing.T) {
	srv, captura := servidorMB(t, func(w http.ResponseWriter, r *http.Request) {
		responderJSON(w, []byte(`{"artists":[{"id":"a","name":"A"}]}`))
	})
	cliente := clientePara(t, srv)

	if _, err := cliente.BuscarArtistas(context.Background(), "x"); err != nil {
		t.Fatalf("BuscarArtistas: %v", err)
	}
	if captura.total() != 1 {
		t.Fatalf("peticiones = %d, se esperaba 1", captura.total())
	}

	// Se estropea el cuerpo de la copia guardada, que sigue vigente.
	ficheros, err := filepath.Glob(filepath.Join(cliente.carpetaConsultas, "*.json"))
	if err != nil || len(ficheros) != 1 {
		t.Fatalf("caché inesperada: %v (%d ficheros)", err, len(ficheros))
	}
	entrada := entradaCache{H: time.Now().Unix(), URL: "x", Cuerpo: json.RawMessage(`"no json"`)}
	datos, err := json.Marshal(entrada)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if err := os.WriteFile(ficheros[0], datos, 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	artistas, err := cliente.BuscarArtistas(context.Background(), "x")
	if err != nil {
		t.Fatalf("BuscarArtistas (copia ilegible): %v", err)
	}
	if len(artistas) != 1 {
		t.Errorf("artistas = %d, se esperaba 1", len(artistas))
	}
	if captura.total() != 2 {
		t.Errorf("peticiones = %d, se esperaban 2", captura.total())
	}
}
