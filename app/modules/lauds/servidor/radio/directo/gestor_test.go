package directo

import (
	"context"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/radio/tramas"
)

// reloj es un reloj inyectable: las pruebas de vida avanzan a mano.
type reloj struct {
	mu sync.Mutex
	t  time.Time
}

func (r *reloj) ahora() time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.t
}

func (r *reloj) avanzar(d time.Duration) {
	r.mu.Lock()
	r.t = r.t.Add(d)
	r.mu.Unlock()
}

// fuenteFalsa es una Fuente controlada por el test: entrega los elementos que
// se le mandan por el canal y se desbloquea al cancelar su contexto.
type fuenteFalsa struct {
	ctx     context.Context
	codec   tramas.Codec
	ch      chan tramas.Elemento
	cerrada chan struct{}
	una     sync.Once
}

func nuevaFuenteFalsa(ctx context.Context, codec tramas.Codec) *fuenteFalsa {
	return &fuenteFalsa{
		ctx:     ctx,
		codec:   codec,
		ch:      make(chan tramas.Elemento),
		cerrada: make(chan struct{}),
	}
}

func (f *fuenteFalsa) Siguiente() (tramas.Elemento, error) {
	select {
	case <-f.ctx.Done():
		return tramas.Elemento{}, f.ctx.Err()
	case e, ok := <-f.ch:
		if !ok {
			return tramas.Elemento{}, io.EOF
		}
		return e, nil
	}
}

func (f *fuenteFalsa) Codec() tramas.Codec { return f.codec }

func (f *fuenteFalsa) Cerrar() {
	f.una.Do(func() { close(f.cerrada) })
}

// adts construye una trama ADTS de 48 kHz con el relleno pedido, para que el
// audio de las pruebas se parezca al real.
func adts(relleno int) []byte {
	longitud := 7 + relleno
	b := []byte{
		0xFF, 0xF1, 0x4C, 0x80 | byte((longitud>>11)&3),
		byte((longitud >> 3) & 0xFF),
		byte((longitud&7)<<5) | 0x1F,
		0xFC,
	}
	return append(b, make([]byte, relleno)...)
}

// elementoAudio es una trama con la duración indicada.
func elementoAudio(dur time.Duration) tramas.Elemento {
	return tramas.Elemento{Trama: &tramas.Trama{Datos: adts(20), Duracion: dur}}
}

// recibirFuente espera a que el sintonizador abra una fuente.
func recibirFuente(t *testing.T, ch <-chan *fuenteFalsa, que string) *fuenteFalsa {
	t.Helper()
	select {
	case f := <-ch:
		return f
	case <-time.After(2 * time.Second):
		t.Fatalf("no llegó %s", que)
		return nil
	}
}

// esperarA insiste en cond durante dos segundos; si no se cumple, falla.
func esperarA(t *testing.T, cond func() bool, que string) {
	t.Helper()
	limite := time.Now().Add(2 * time.Second)
	for time.Now().Before(limite) {
		if cond() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("se agotó el tiempo esperando %s", que)
}

// conexionDe lee el estado de conexión de una emisora.
func conexionDe(t *testing.T, g *Gestor, id string) string {
	t.Helper()
	est, ok := g.Estado(id, 0)
	if !ok {
		return ""
	}
	return est.Conexion
}

// Criterio 5: la fuente falla dos veces al abrir y luego funciona. El estado
// pasa por «reconectando» y acaba en «sonando», y AlCaer no se llama.
func TestGestorCriterio5ReconectaSinCaer(t *testing.T) {
	var llamadas atomic.Int32
	var caidas atomic.Int32
	soltar := make(chan struct{})
	fuentes := make(chan *fuenteFalsa, 1)

	abrir := func(ctx context.Context, url string) (Fuente, error) {
		switch llamadas.Add(1) {
		case 1, 2:
			return nil, errors.New("la emisora no responde")
		default:
			select {
			case <-soltar:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			f := nuevaFuenteFalsa(ctx, tramas.AAC)
			fuentes <- f
			return f, nil
		}
	}

	g := NuevoGestor(Opciones{
		Abrir:        abrir,
		MinutosBufer: func() int { return 5 },
		Reintentos:   []time.Duration{time.Millisecond, time.Millisecond},
		AlCaer:       func(string) { caidas.Add(1) },
	})
	t.Cleanup(g.Cerrar)

	if _, err := g.obtener("e", "http://emisora"); err != nil {
		t.Fatalf("obtener: %v", err)
	}
	esperarA(t, func() bool { return llamadas.Load() >= 3 }, "el tercer Abrir")

	if got := conexionDe(t, g, "e"); got != "reconectando" {
		t.Fatalf("conexión = %q, se esperaba «reconectando»", got)
	}

	close(soltar)
	f := recibirFuente(t, fuentes, "la fuente reconectada")
	f.ch <- elementoAudio(tramaDur)
	esperarA(t, func() bool { return conexionDe(t, g, "e") == "sonando" }, "que la emisora suene")

	if n := caidas.Load(); n != 0 {
		t.Fatalf("AlCaer se llamó %d veces, se esperaba 0", n)
	}
}

// Criterio 6: una fuente que nunca abre, con tres reintentos de 1 ms, acaba en
// «caida» y AlCaer se llama exactamente una vez.
func TestGestorCriterio6CaeUnaVez(t *testing.T) {
	var caidas atomic.Int32
	caido := make(chan struct{}, 1)

	g := NuevoGestor(Opciones{
		Abrir: func(ctx context.Context, url string) (Fuente, error) {
			return nil, errors.New("sin respuesta")
		},
		MinutosBufer: func() int { return 5 },
		Reintentos:   []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond},
		AlCaer: func(string) {
			if caidas.Add(1) == 1 {
				caido <- struct{}{}
			}
		},
	})
	t.Cleanup(g.Cerrar)

	if _, err := g.obtener("e", "url"); err != nil {
		t.Fatalf("obtener: %v", err)
	}
	select {
	case <-caido:
	case <-time.After(2 * time.Second):
		t.Fatal("no llegó a «caida»")
	}

	time.Sleep(20 * time.Millisecond)
	if n := caidas.Load(); n != 1 {
		t.Fatalf("AlCaer se llamó %d veces, se esperaba 1", n)
	}
	if got := conexionDe(t, g, "e"); got != "caida" {
		t.Fatalf("conexión = %q, se esperaba «caida»", got)
	}
}

// Criterio 7: dos peticiones de la misma emisora reutilizan el sintonizador y
// solo abren la fuente una vez.
func TestGestorCriterio7UnSoloAbrir(t *testing.T) {
	var abiertas atomic.Int32
	fuentes := make(chan *fuenteFalsa, 1)

	abrir := func(ctx context.Context, url string) (Fuente, error) {
		abiertas.Add(1)
		f := nuevaFuenteFalsa(ctx, tramas.AAC)
		fuentes <- f
		return f, nil
	}

	g := NuevoGestor(Opciones{
		Abrir:        abrir,
		MinutosBufer: func() int { return 5 },
		Reintentos:   []time.Duration{time.Millisecond},
	})
	t.Cleanup(g.Cerrar)

	s1, err := g.obtener("e", "url")
	if err != nil {
		t.Fatalf("primer obtener: %v", err)
	}
	s2, err := g.obtener("e", "url")
	if err != nil {
		t.Fatalf("segundo obtener: %v", err)
	}
	if s1 != s2 {
		t.Fatal("obtener no reutilizó el mismo sintonizador")
	}

	esperarA(t, func() bool { return abiertas.Load() >= 1 }, "el primer Abrir")
	time.Sleep(20 * time.Millisecond)
	if n := abiertas.Load(); n != 1 {
		t.Fatalf("Abrir se llamó %d veces, se esperaba 1", n)
	}
}

// Criterio 8: con el tope en 2, la tercera emisora da 503 mientras las otras
// dos tienen oyentes; si una se queda sin oyentes, se desaloja y arranca.
func TestGestorCriterio8TopeYDesalojo(t *testing.T) {
	abrir := func(ctx context.Context, url string) (Fuente, error) {
		return nuevaFuenteFalsa(ctx, tramas.AAC), nil
	}

	g := NuevoGestor(Opciones{
		Abrir:             abrir,
		MinutosBufer:      func() int { return 5 },
		MaxSintonizadores: 2,
		Reintentos:        []time.Duration{time.Millisecond},
	})
	t.Cleanup(g.Cerrar)

	s1, err := g.obtener("a", "u1")
	if err != nil {
		t.Fatalf("emisora a: %v", err)
	}
	if _, err = g.obtener("b", "u2"); err != nil {
		t.Fatalf("emisora b: %v", err)
	}

	_, err = g.obtener("c", "u3")
	var f *fallo.Error
	if !errors.As(err, &f) || f.Estado != 503 {
		t.Fatalf("tercera emisora: err = %v, se esperaba 503", err)
	}

	// s1 se queda sin oyentes: la tercera debe desalojarla.
	s1.salir()
	if _, err := g.obtener("c", "u3"); err != nil {
		t.Fatalf("con hueco libre: %v", err)
	}
	select {
	case <-s1.terminado:
	case <-time.After(time.Second):
		t.Fatal("el sintonizador desalojado no se paró")
	}
	if _, ok := g.Estado("a", 0); ok {
		t.Fatal("el sintonizador desalojado sigue en el gestor")
	}
}

// Criterio 9: sin oyentes, pasado MinutosBufer (reloj inyectado) el
// sintonizador se retira y la fuente se cierra; antes, sigue vivo.
func TestGestorCriterio9VidaSinOyentes(t *testing.T) {
	rel := &reloj{t: time.Unix(1000, 0)}
	fuentes := make(chan *fuenteFalsa, 1)

	g := NuevoGestor(Opciones{
		Abrir: func(ctx context.Context, url string) (Fuente, error) {
			f := nuevaFuenteFalsa(ctx, tramas.AAC)
			fuentes <- f
			return f, nil
		},
		MinutosBufer: func() int { return 1 },
		Reintentos:   []time.Duration{time.Millisecond},
		Ahora:        rel.ahora,
	})
	t.Cleanup(g.Cerrar)

	s, err := g.obtener("e", "url")
	if err != nil {
		t.Fatalf("obtener: %v", err)
	}
	f := recibirFuente(t, fuentes, "la fuente")
	f.ch <- elementoAudio(tramaDur) // dio audio: le toca la vida larga
	esperarA(t, func() bool { return s.dioAudio() }, "que el sintonizador dé audio")
	s.salir() // se fue el último oyente

	rel.avanzar(59 * time.Second)
	g.revisarVida()
	if _, ok := g.Estado("e", 0); !ok {
		t.Fatal("se paró antes de cumplir el minuto")
	}

	rel.avanzar(2 * time.Second)
	g.revisarVida()
	select {
	case <-f.cerrada:
	case <-time.After(time.Second):
		t.Fatal("la fuente no se cerró al morir el sintonizador")
	}
	if _, ok := g.Estado("e", 0); ok {
		t.Fatal("el sintonizador sigue en el gestor tras cumplir su vida")
	}
}

// Criterio 11: si el codec cambia al reconectar, el búfer se vacía y solo
// queda el audio nuevo.
func TestGestorCriterio11CodecCambiaVaciaBufer(t *testing.T) {
	var abiertas atomic.Int32
	fuentes := make(chan *fuenteFalsa, 2)

	abrir := func(ctx context.Context, url string) (Fuente, error) {
		codec := tramas.AAC
		if abiertas.Add(1) > 1 {
			codec = tramas.MP3
		}
		f := nuevaFuenteFalsa(ctx, codec)
		fuentes <- f
		return f, nil
	}

	g := NuevoGestor(Opciones{
		Abrir:        abrir,
		MinutosBufer: func() int { return 5 },
		Reintentos:   []time.Duration{time.Millisecond},
	})
	t.Cleanup(g.Cerrar)

	s, err := g.obtener("e", "url")
	if err != nil {
		t.Fatalf("obtener: %v", err)
	}
	f1 := recibirFuente(t, fuentes, "la primera fuente")

	f1.ch <- elementoAudio(time.Second)
	f1.ch <- elementoAudio(time.Second)
	esperarA(t, func() bool { return s.buf.disponible() >= 2*time.Second }, "dos segundos de búfer")

	close(f1.ch) // fuerza el error de lectura y la reconexión
	f2 := recibirFuente(t, fuentes, "la fuente reconectada")
	f2.ch <- elementoAudio(time.Second)
	esperarA(t, func() bool {
		d := s.buf.disponible()
		return d > 0 && d <= time.Second
	}, "que el búfer quede solo con el audio nuevo")
}

// obtener deja el oyente ya apuntado al devolver el sintonizador: así el
// vigilante de vida no puede retirarlo entre la creación y el uso.
func TestGestorObtenerCuentaOyente(t *testing.T) {
	g := NuevoGestor(Opciones{
		Abrir: func(ctx context.Context, url string) (Fuente, error) {
			return nuevaFuenteFalsa(ctx, tramas.AAC), nil
		},
		MinutosBufer: func() int { return 5 },
		Reintentos:   []time.Duration{time.Millisecond},
	})
	t.Cleanup(g.Cerrar)

	s, err := g.obtener("e", "url")
	if err != nil {
		t.Fatalf("obtener: %v", err)
	}
	if s.sinOyentes() {
		t.Fatal("obtener devolvió el sintonizador sin apuntar al oyente")
	}
}

// Cerrar termina el vigilante de vida aunque el plazo sea largo, y cierra su
// canal aunque se llame dos veces.
func TestGestorCerrarParaVigilante(t *testing.T) {
	anterior := revisionVida
	revisionVida = time.Hour
	t.Cleanup(func() { revisionVida = anterior })

	g := NuevoGestor(Opciones{
		MinutosBufer: func() int { return 5 },
		Reintentos:   []time.Duration{time.Millisecond},
	})
	t.Cleanup(g.Cerrar)

	g.Cerrar()
	select {
	case <-g.hecho:
	default:
		t.Fatal("Cerrar no cerró el canal hecho")
	}
	select {
	case <-g.vigilanteParado:
	case <-time.After(5 * time.Second):
		t.Fatal("el vigilante no paró con Cerrar")
	}
}

// Un sintonizador que nunca dio audio se retira a los 30 s sin oyentes, sin
// esperar los MinutosBufer.
func TestGestorVidaCortaSinAudio(t *testing.T) {
	rel := &reloj{t: time.Unix(1000, 0)}
	g := NuevoGestor(Opciones{
		Abrir: func(ctx context.Context, url string) (Fuente, error) {
			return nuevaFuenteFalsa(ctx, tramas.AAC), nil
		},
		MinutosBufer: func() int { return 5 },
		Reintentos:   []time.Duration{time.Millisecond},
		Ahora:        rel.ahora,
	})
	t.Cleanup(g.Cerrar)

	s, err := g.obtener("e", "url")
	if err != nil {
		t.Fatalf("obtener: %v", err)
	}
	s.salir()
	rel.avanzar(31 * time.Second)
	g.revisarVida()

	if _, ok := g.Estado("e", 0); ok {
		t.Fatal("un sintonizador sin audio sobrevivió más de la vida corta")
	}
}

// Una previa del catálogo con oyente ido se retira a los 30 s aunque haya dado
// audio.
func TestGestorVidaCortaPrevia(t *testing.T) {
	rel := &reloj{t: time.Unix(1000, 0)}
	fuentes := make(chan *fuenteFalsa, 1)
	g := NuevoGestor(Opciones{
		Abrir: func(ctx context.Context, url string) (Fuente, error) {
			f := nuevaFuenteFalsa(ctx, tramas.AAC)
			fuentes <- f
			return f, nil
		},
		MinutosBufer: func() int { return 5 },
		Reintentos:   []time.Duration{time.Millisecond},
		Ahora:        rel.ahora,
	})
	t.Cleanup(g.Cerrar)

	s, err := g.obtener("previa-abc", "url")
	if err != nil {
		t.Fatalf("obtener: %v", err)
	}
	f := recibirFuente(t, fuentes, "la fuente")
	f.ch <- elementoAudio(tramaDur)
	esperarA(t, func() bool { return s.dioAudio() }, "que el sintonizador dé audio")

	s.salir()
	rel.avanzar(31 * time.Second)
	g.revisarVida()

	if _, ok := g.Estado("previa-abc", 0); ok {
		t.Fatal("una previa sobrevivió más de la vida corta")
	}
}

// Con el tope lleno, se desaloja el sintonizador sin oyentes cuyo último oyente
// se fue antes, no el creado antes.
func TestGestorMasAntiguoLibrePorSalida(t *testing.T) {
	rel := &reloj{t: time.Unix(1000, 0)}
	g := NuevoGestor(Opciones{
		Abrir: func(ctx context.Context, url string) (Fuente, error) {
			return nuevaFuenteFalsa(ctx, tramas.AAC), nil
		},
		MinutosBufer:      func() int { return 5 },
		MaxSintonizadores: 2,
		Reintentos:        []time.Duration{time.Millisecond},
		Ahora:             rel.ahora,
	})
	t.Cleanup(g.Cerrar)

	sa, err := g.obtener("a", "u1")
	if err != nil {
		t.Fatalf("emisora a: %v", err)
	}
	sb, err := g.obtener("b", "u2")
	if err != nil {
		t.Fatalf("emisora b: %v", err)
	}

	// b se queda libre antes, aunque a se creó antes: debe caer b.
	rel.avanzar(time.Second)
	sb.salir()
	rel.avanzar(time.Second)
	sa.salir()

	if _, err := g.obtener("c", "u3"); err != nil {
		t.Fatalf("con hueco libre: %v", err)
	}
	select {
	case <-sb.terminado:
	case <-time.After(time.Second):
		t.Fatal("no se desalojó al sintonizador libre más antiguo por salida")
	}
	if _, ok := g.Estado("a", 0); !ok {
		t.Fatal("se desalojó al sintonizador equivocado")
	}
}

// Una fuente que cae cada pocos segundos, sin llegar a sonar 30 s seguidos,
// acumula reintentos hasta caer; no se reinicia con cada trama.
func TestGestorCaidasCortasAcabanEnCaida(t *testing.T) {
	var caidas atomic.Int32
	caido := make(chan struct{}, 1)
	rel := &reloj{t: time.Unix(1000, 0)}
	fuentes := make(chan *fuenteFalsa, 4)

	g := NuevoGestor(Opciones{
		Abrir: func(ctx context.Context, url string) (Fuente, error) {
			f := nuevaFuenteFalsa(ctx, tramas.AAC)
			fuentes <- f
			return f, nil
		},
		MinutosBufer: func() int { return 5 },
		Reintentos:   []time.Duration{time.Millisecond, time.Millisecond},
		Ahora:        rel.ahora,
		AlCaer: func(string) {
			if caidas.Add(1) == 1 {
				caido <- struct{}{}
			}
		},
	})
	t.Cleanup(g.Cerrar)

	if _, err := g.obtener("e", "url"); err != nil {
		t.Fatalf("obtener: %v", err)
	}
	for i := 0; i < 3; i++ {
		f := recibirFuente(t, fuentes, "una fuente")
		f.ch <- elementoAudio(tramaDur)
		rel.avanzar(time.Second) // muy por debajo de los 30 s estables
		close(f.ch)
	}

	select {
	case <-caido:
	case <-time.After(2 * time.Second):
		t.Fatal("una fuente que cae cada pocos segundos no llegó a «caida»")
	}
	if n := caidas.Load(); n != 1 {
		t.Fatalf("AlCaer se llamó %d veces, se esperaba 1", n)
	}
}

// Estado publica el retraso efectivo (con el mínimo) y el título de esa
// posición.
func TestGestorEstadoRetrasoEfectivo(t *testing.T) {
	fuentes := make(chan *fuenteFalsa, 1)
	g := NuevoGestor(Opciones{
		Abrir: func(ctx context.Context, url string) (Fuente, error) {
			f := nuevaFuenteFalsa(ctx, tramas.AAC)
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
	f := recibirFuente(t, fuentes, "la fuente")
	for i := 0; i < 10; i++ {
		f.ch <- elementoAudio(duracionBloque)
	}
	esperarA(t, func() bool { return s.buf.disponible() >= 5*time.Second }, "los cinco segundos de búfer")

	est, ok := g.Estado("e", 0)
	if !ok {
		t.Fatal("Estado no encontró el sintonizador")
	}
	if est.Retraso < 2.9 || est.Retraso > 3.0 {
		t.Fatalf("retraso = %v, se esperaba ≈ 3 s", est.Retraso)
	}
	if est.Disponible < 4.5 || est.Disponible > 5.0 {
		t.Fatalf("disponible = %v, se esperaba ≈ 5 s", est.Disponible)
	}
}

// Si el gestor se cierra mientras se desaloja un sintonizador por cambio de
// url, obtener no debe crear otro: vuelve a comprobar el estado y da 503.
func TestGestorNoRecreaTrasCerrar(t *testing.T) {
	soltar := make(chan struct{})
	abriendo := make(chan struct{}, 1)

	abrir := func(ctx context.Context, url string) (Fuente, error) {
		select {
		case abriendo <- struct{}{}:
		default:
		}
		// La apertura se queda bloqueada hasta que el test la suelte, así
		// parar() no puede terminar mientras el gestor se cierra.
		select {
		case <-soltar:
			return nuevaFuenteFalsa(ctx, tramas.AAC), nil
		case <-time.After(5 * time.Second):
			return nil, errors.New("apertura bloqueada")
		}
	}

	g := NuevoGestor(Opciones{
		Abrir:        abrir,
		MinutosBufer: func() int { return 5 },
		Reintentos:   []time.Duration{time.Hour},
	})
	t.Cleanup(g.Cerrar)

	s1, err := g.obtener("e", "url1")
	if err != nil {
		t.Fatalf("primer obtener: %v", err)
	}
	select {
	case <-abriendo:
	case <-time.After(2 * time.Second):
		t.Fatal("el bucle no llamó a Abrir")
	}

	errCh := make(chan error, 1)
	go func() {
		_, err := g.obtener("e", "url2")
		errCh <- err
	}()
	esperarA(t, func() bool { return s1.ctx.Err() != nil }, "que parar() cancele el sintonizador")

	g.Cerrar()
	close(soltar)

	var f *fallo.Error
	select {
	case err := <-errCh:
		if !errors.As(err, &f) || f.Estado != 503 {
			t.Fatalf("obtener tras Cerrar = %v, se esperaba 503", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("obtener no terminó")
	}
}
