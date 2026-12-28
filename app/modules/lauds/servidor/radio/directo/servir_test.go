package directo

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/radio/tramas"
)

// respuestaFalsa es un http.ResponseWriter controlado por el test, con mutex y
// Flush, para observar cabeceras, estado, bytes y número de descargas.
type respuestaFalsa struct {
	mu        sync.Mutex
	cabeceras http.Header
	estado    int
	datos     []byte
	flushes   int
}

func nuevaRespuestaFalsa() *respuestaFalsa {
	return &respuestaFalsa{cabeceras: make(http.Header)}
}

func (w *respuestaFalsa) Header() http.Header { return w.cabeceras }

func (w *respuestaFalsa) Write(b []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.datos = append(w.datos, b...)
	return len(b), nil
}

func (w *respuestaFalsa) WriteHeader(estado int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.estado = estado
}

func (w *respuestaFalsa) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.flushes++
}

// SetWriteDeadline hace que respuestaFalsa pase por http.ResponseController.
func (w *respuestaFalsa) SetWriteDeadline(time.Time) error { return nil }

// respuestaSinPlazo es una respuesta que rechaza fijar el plazo de escritura.
type respuestaSinPlazo struct {
	respuestaFalsa
}

func (w *respuestaSinPlazo) SetWriteDeadline(time.Time) error {
	return errors.New("no se puede fijar el plazo")
}

func (w *respuestaFalsa) contenido() []byte {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]byte(nil), w.datos...)
}

func (w *respuestaFalsa) codigo() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.estado
}

func (w *respuestaFalsa) cuantosFlush() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.flushes
}

// tramaConDatos arma una trama con los bytes y la duración indicados.
func tramaConDatos(datos []byte, dur time.Duration) tramas.Elemento {
	return tramas.Elemento{Trama: &tramas.Trama{Datos: datos, Duracion: dur}}
}

// gestorServir crea un gestor con una fuente controlada por el test.
func gestorServir(a *Opciones, fuentes chan<- *fuenteFalsa) *Gestor {
	a.Abrir = func(ctx context.Context, url string) (Fuente, error) {
		f := nuevaFuenteFalsa(ctx, tramas.AAC)
		fuentes <- f
		return f, nil
	}
	if a.Reintentos == nil {
		a.Reintentos = []time.Duration{time.Millisecond}
	}
	return NuevoGestor(*a)
}

// Criterio 4: las cabeceras son las del contrato y los bytes escritos son la
// concatenación exacta de los bloques desde la posición calculada.
func TestServirCriterio4BytesYCabeceras(t *testing.T) {
	fuentes := make(chan *fuenteFalsa, 1)
	g := gestorServir(&Opciones{MinutosBufer: func() int { return 5 }}, fuentes)
	t.Cleanup(g.Cerrar)

	s, err := g.obtener("e", "url")
	if err != nil {
		t.Fatalf("obtener: %v", err)
	}
	f := recibirFuente(t, fuentes, "la fuente")

	// Diez bloques de 500 ms (5 s). Con retraso 0 se aplica el mínimo de 3 s,
	// así que el oyente empieza en el quinto bloque.
	bloques := make([][]byte, 10)
	for i := range bloques {
		bloques[i] = []byte{0xAB, byte(i), 0xCD}
		f.ch <- tramaConDatos(bloques[i], duracionBloque)
	}
	esperarA(t, func() bool { return s.buf.disponible() >= 5*time.Second }, "los cinco segundos de búfer")

	ctx, cancelar := context.WithCancel(context.Background())
	defer cancelar()
	req := httptest.NewRequest(http.MethodGet, "/radio/e/flujo", nil).WithContext(ctx)
	resp := nuevaRespuestaFalsa()

	errCh := make(chan error, 1)
	go func() { errCh <- g.Servir(resp, req, "e", "url", 0) }()

	var esperado []byte
	for i := 4; i < len(bloques); i++ {
		esperado = append(esperado, bloques[i]...)
	}
	esperarA(t, func() bool { return len(resp.contenido()) >= len(esperado) }, "el audio servido")

	cancelar()
	select {
	case e := <-errCh:
		if e != nil {
			t.Fatalf("Servir devolvió %v, se esperaba nil", e)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Servir no terminó al cancelar el contexto")
	}

	if got := resp.codigo(); got != http.StatusOK {
		t.Errorf("estado = %d, se esperaba 200", got)
	}
	if got := resp.cabeceras.Get("Content-Type"); got != "audio/aac" {
		t.Errorf("Content-Type = %q, se esperaba audio/aac", got)
	}
	if got := resp.cabeceras.Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, se esperaba no-store", got)
	}
	if got := resp.cabeceras.Get("Accept-Ranges"); got != "none" {
		t.Errorf("Accept-Ranges = %q, se esperaba none", got)
	}
	if got := resp.cabeceras.Get("X-Lauds-Retraso"); got != "3.0" {
		t.Errorf("X-Lauds-Retraso = %q, se esperaba 3.0", got)
	}
	if got := resp.cabeceras.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, se esperaba nosniff", got)
	}
	if got := resp.contenido(); !bytes.Equal(got, esperado) {
		t.Errorf("bytes servidos = %d, se esperaban %d exactos", len(got), len(esperado))
	}
	if resp.cuantosFlush() == 0 {
		t.Error("no se hizo Flush tras ningún bloque")
	}
}

// Criterio 10: AlTiempo suma 60 + 60 + 5 s para un oyente de 125 s de reloj,
// con reloj inyectado y periodoTiempo corto.
func TestServirCriterio10TiempoEscuchado(t *testing.T) {
	periodoTiempoAntes := periodoTiempo
	periodoTiempo = 10 * time.Millisecond
	t.Cleanup(func() { periodoTiempo = periodoTiempoAntes })

	rel := &reloj{t: time.Unix(1000, 0)}
	tramos := make(chan time.Duration, 10)
	fuentes := make(chan *fuenteFalsa, 1)
	g := gestorServir(&Opciones{
		MinutosBufer: func() int { return 5 },
		Ahora:        rel.ahora,
		AlTiempo: func(id string, desde, hasta time.Time) {
			tramos <- hasta.Sub(desde)
		},
	}, fuentes)
	t.Cleanup(g.Cerrar)

	s, err := g.obtener("e", "url")
	if err != nil {
		t.Fatalf("obtener: %v", err)
	}
	f := recibirFuente(t, fuentes, "la fuente")
	f.ch <- tramaConDatos([]byte{1, 2, 3}, duracionBloque)
	esperarA(t, func() bool { return s.buf.disponible() > 0 }, "audio en el búfer")

	ctx, cancelar := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodGet, "/radio/e/flujo", nil).WithContext(ctx)
	resp := nuevaRespuestaFalsa()
	errCh := make(chan error, 1)
	go func() { errCh <- g.Servir(resp, req, "e", "url", 0) }()
	esperarA(t, func() bool { return len(resp.contenido()) > 0 }, "el primer bloque")

	leerTramo := func() time.Duration {
		t.Helper()
		select {
		case d := <-tramos:
			return d
		case <-time.After(2 * time.Second):
			t.Fatal("no llegó un tramo de AlTiempo")
			return 0
		}
	}

	for i, paso := range []time.Duration{60 * time.Second, 60 * time.Second, 5 * time.Second} {
		rel.avanzar(paso)
		if got := leerTramo(); got != paso {
			t.Fatalf("tramo %d = %v, se esperaba %v", i+1, got, paso)
		}
	}

	cancelar()
	select {
	case e := <-errCh:
		if e != nil {
			t.Fatalf("Servir devolvió %v, se esperaba nil", e)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Servir no terminó al cancelar el contexto")
	}
}

// Sin audio en EsperaPrimera, Servir devuelve un 504 sin escribir cabeceras.
func TestServirSinAudioDa504(t *testing.T) {
	g := NuevoGestor(Opciones{
		Abrir: func(ctx context.Context, url string) (Fuente, error) {
			return nuevaFuenteFalsa(ctx, tramas.AAC), nil
		},
		MinutosBufer:  func() int { return 5 },
		Reintentos:    []time.Duration{time.Millisecond},
		EsperaPrimera: 50 * time.Millisecond,
	})
	t.Cleanup(g.Cerrar)

	ctx, cancelar := context.WithCancel(context.Background())
	defer cancelar()
	req := httptest.NewRequest(http.MethodGet, "/radio/e/flujo", nil).WithContext(ctx)
	resp := nuevaRespuestaFalsa()

	err := g.Servir(resp, req, "e", "url", 0)
	var f *fallo.Error
	if !errors.As(err, &f) || f.Estado != 504 {
		t.Fatalf("err = %v, se esperaba 504", err)
	}
	if !strings.Contains(err.Error(), "sin respuesta") {
		t.Fatalf("mensaje = %q, se esperaba el detalle «sin respuesta»", err.Error())
	}
	if got := resp.codigo(); got != 0 {
		t.Fatalf("se escribió estado %d antes de fallar", got)
	}
}

// Servir termina (sin error) cuando se cancela el contexto del cliente.
func TestServirTerminaAlCancelar(t *testing.T) {
	fuentes := make(chan *fuenteFalsa, 1)
	g := gestorServir(&Opciones{MinutosBufer: func() int { return 5 }}, fuentes)
	t.Cleanup(g.Cerrar)

	s, err := g.obtener("e", "url")
	if err != nil {
		t.Fatalf("obtener: %v", err)
	}
	f := recibirFuente(t, fuentes, "la fuente")
	f.ch <- tramaConDatos([]byte{1, 2, 3}, duracionBloque)
	esperarA(t, func() bool { return s.buf.disponible() > 0 }, "audio en el búfer")

	ctx, cancelar := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodGet, "/radio/e/flujo", nil).WithContext(ctx)
	resp := nuevaRespuestaFalsa()
	errCh := make(chan error, 1)
	go func() { errCh <- g.Servir(resp, req, "e", "url", 0) }()
	esperarA(t, func() bool { return len(resp.contenido()) > 0 }, "el primer bloque")

	cancelar()
	select {
	case e := <-errCh:
		if e != nil {
			t.Fatalf("Servir devolvió %v, se esperaba nil", e)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Servir no terminó al cancelar el contexto")
	}
}

// Servir termina (sin error) cuando se para el sintonizador desde fuera.
func TestServirTerminaAlParar(t *testing.T) {
	fuentes := make(chan *fuenteFalsa, 1)
	g := gestorServir(&Opciones{MinutosBufer: func() int { return 5 }}, fuentes)
	t.Cleanup(g.Cerrar)

	s, err := g.obtener("e", "url")
	if err != nil {
		t.Fatalf("obtener: %v", err)
	}
	f := recibirFuente(t, fuentes, "la fuente")
	f.ch <- tramaConDatos([]byte{1, 2, 3}, duracionBloque)
	esperarA(t, func() bool { return s.buf.disponible() > 0 }, "audio en el búfer")

	ctx, cancelar := context.WithCancel(context.Background())
	defer cancelar()
	req := httptest.NewRequest(http.MethodGet, "/radio/e/flujo", nil).WithContext(ctx)
	resp := nuevaRespuestaFalsa()
	errCh := make(chan error, 1)
	go func() { errCh <- g.Servir(resp, req, "e", "url", 0) }()
	esperarA(t, func() bool { return len(resp.contenido()) > 0 }, "el primer bloque")

	g.Parar("e")
	select {
	case e := <-errCh:
		if e != nil {
			t.Fatalf("Servir devolvió %v, se esperaba nil", e)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Servir no terminó al parar el sintonizador")
	}
}

// Si el codec cambia al reconectar, el MIME ya enviado no vale: el oyente del
// codec viejo debe terminar en vez de seguir con audio de otro formato.
func TestServirTerminaAlCambiarCodec(t *testing.T) {
	var abiertas atomic.Int32
	fuentes := make(chan *fuenteFalsa, 2)
	g := NuevoGestor(Opciones{
		Abrir: func(ctx context.Context, url string) (Fuente, error) {
			codec := tramas.AAC
			if abiertas.Add(1) > 1 {
				codec = tramas.MP3
			}
			f := nuevaFuenteFalsa(ctx, codec)
			fuentes <- f
			return f, nil
		},
		MinutosBufer: func() int { return 5 },
		Reintentos:   []time.Duration{time.Millisecond},
	})
	t.Cleanup(g.Cerrar)

	s, err := g.obtener("e", "url")
	if err != nil {
		t.Fatalf("obtener: %v", err)
	}
	f1 := recibirFuente(t, fuentes, "la primera fuente")
	f1.ch <- tramaConDatos([]byte{1, 2, 3}, duracionBloque)
	esperarA(t, func() bool { return s.buf.disponible() > 0 }, "audio en el búfer")

	ctx, cancelar := context.WithCancel(context.Background())
	defer cancelar()
	req := httptest.NewRequest(http.MethodGet, "/radio/e/flujo", nil).WithContext(ctx)
	resp := nuevaRespuestaFalsa()
	errCh := make(chan error, 1)
	go func() { errCh <- g.Servir(resp, req, "e", "url", 0) }()
	esperarA(t, func() bool { return len(resp.contenido()) > 0 }, "el primer bloque")

	close(f1.ch) // fuerza la reconexión
	f2 := recibirFuente(t, fuentes, "la fuente reconectada")
	f2.ch <- tramaConDatos([]byte{4, 5, 6}, duracionBloque)

	select {
	case e := <-errCh:
		if e != nil {
			t.Fatalf("Servir devolvió %v, se esperaba nil", e)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Servir no terminó al cambiar el codec")
	}
}

// Si no se puede fijar el plazo de escritura, Servir termina y da de baja al
// oyente en vez de quedarse colgado con un cliente mudo.
func TestServirSinPlazoSeDaDeBaja(t *testing.T) {
	fuentes := make(chan *fuenteFalsa, 1)
	g := gestorServir(&Opciones{MinutosBufer: func() int { return 5 }}, fuentes)
	t.Cleanup(g.Cerrar)

	s, err := g.obtener("e", "url")
	if err != nil {
		t.Fatalf("obtener: %v", err)
	}
	f := recibirFuente(t, fuentes, "la fuente")
	f.ch <- tramaConDatos([]byte{1, 2, 3}, duracionBloque)
	esperarA(t, func() bool { return s.buf.disponible() > 0 }, "audio en el búfer")

	ctx, cancelar := context.WithCancel(context.Background())
	defer cancelar()
	req := httptest.NewRequest(http.MethodGet, "/radio/e/flujo", nil).WithContext(ctx)
	resp := &respuestaSinPlazo{*nuevaRespuestaFalsa()}
	s.salir() // el test suelta su oyente: el que apunte Servir y suelte luego

	if err := g.Servir(resp, req, "e", "url", 0); err != nil {
		t.Fatalf("Servir devolvió %v, se esperaba nil", err)
	}
	if got := resp.codigo(); got != http.StatusOK {
		t.Fatalf("estado = %d, se esperaba 200", got)
	}
	if got := resp.contenido(); len(got) != 0 {
		t.Fatalf("se escribieron %d bytes pese a fallar el plazo", len(got))
	}
	if !s.sinOyentes() {
		t.Fatal("el oyente no se dio de baja al fallar el plazo")
	}
}

// pausaPuestaAlDia no frena los primeros 10 s de colchón y luego limita la
// puesta al día a 8× el tiempo real.
func TestPausaPuestaAlDia(t *testing.T) {
	if got := pausaPuestaAlDia(5*time.Second, 0); got != 0 {
		t.Errorf("dentro del colchón: pausa = %v, se esperaba 0", got)
	}
	if got := pausaPuestaAlDia(20*time.Second, 0); got != 1250*time.Millisecond {
		t.Errorf("20 s de golpe: pausa = %v, se esperaba 1,25 s", got)
	}
	if got := pausaPuestaAlDia(20*time.Second, 2*time.Second); got != 0 {
		t.Errorf("ya puesto al día: pausa = %v, se esperaba 0", got)
	}
}

// Un bloque que se cierra mientras el oyente espera no se pierde: el aviso se
// toma antes de consultar el búfer, así que el bloque nuevo llega.
func TestServirNoPierdeBloqueAlEsperar(t *testing.T) {
	fuentes := make(chan *fuenteFalsa, 1)
	g := gestorServir(&Opciones{MinutosBufer: func() int { return 5 }}, fuentes)
	t.Cleanup(g.Cerrar)

	s, err := g.obtener("e", "url")
	if err != nil {
		t.Fatalf("obtener: %v", err)
	}
	f := recibirFuente(t, fuentes, "la fuente")
	f.ch <- tramaConDatos([]byte{1}, duracionBloque)
	esperarA(t, func() bool { return s.buf.disponible() > 0 }, "audio en el búfer")

	ctx, cancelar := context.WithCancel(context.Background())
	defer cancelar()
	req := httptest.NewRequest(http.MethodGet, "/radio/e/flujo", nil).WithContext(ctx)
	resp := nuevaRespuestaFalsa()
	errCh := make(chan error, 1)
	go func() { errCh <- g.Servir(resp, req, "e", "url", 0) }()
	esperarA(t, func() bool { return len(resp.contenido()) >= 1 }, "el primer bloque")

	// El oyente está esperando: un bloque nuevo debe despertarlo.
	f.ch <- tramaConDatos([]byte{2}, duracionBloque)
	esperarA(t, func() bool { return len(resp.contenido()) >= 2 }, "el bloque nuevo")

	cancelar()
	select {
	case e := <-errCh:
		if e != nil {
			t.Fatalf("Servir devolvió %v, se esperaba nil", e)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Servir no terminó al cancelar")
	}
}
