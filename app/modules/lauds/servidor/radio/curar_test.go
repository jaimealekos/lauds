package radio

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/radio/directo"
	"lauds/modules/lauds/servidor/radio/emisoras"
	"lauds/modules/lauds/servidor/radio/origen"
)

// TestCurarRenuevaURL cubre el criterio 9: una emisora caída cuyo uuid apunta
// en el catálogo a otra URL viva se sustituye y queda marcada como renovada.
func TestCurarRenuevaURL(t *testing.T) {
	ent := nuevoEntorno(t, true)
	caida := servidorMP3Falso(t)
	cat, _ := catalogoRadioFalso(t)
	ent.rutas.catalogo = clienteDeCatalogo(cat)

	const uuid = "44444444-4444-4444-4444-444444444444"
	urlCaida := caida.URL + "/noexiste"
	emisora, err := ent.rutas.emisoras.Crear(emisoras.Nueva{
		URL: urlCaida, Nombre: "Radio Caída", UUID: uuid})
	if err != nil {
		t.Fatalf("creando la emisora: %v", err)
	}

	ent.rutas.curar(context.Background(), emisora.ID)

	obtenida, ok := ent.rutas.emisoras.Obtener(emisora.ID)
	if !ok {
		t.Fatal("la emisora desapareció")
	}
	if obtenida.URL != cat.URL+"/stream" {
		t.Errorf("url = %q, quería %q", obtenida.URL, cat.URL+"/stream")
	}
	if obtenida.URLAnterior != urlCaida {
		t.Errorf("urlAnterior = %q, quería %q", obtenida.URLAnterior, urlCaida)
	}
	if obtenida.Renovada == 0 || obtenida.Caida {
		t.Errorf("tras curar: renovada=%d caida=%v", obtenida.Renovada, obtenida.Caida)
	}
}

// TestCurarMarcaCaida cubre la rama sin catálogo: una emisora que no suena y no
// tiene uuid queda marcada como caída y comprobada.
func TestCurarMarcaCaida(t *testing.T) {
	ent := nuevoEntorno(t, true)
	ent.sinCatalogo()
	caida := servidorMP3Falso(t)
	emisora, err := ent.rutas.emisoras.Crear(emisoras.Nueva{
		URL: caida.URL + "/noexiste", Nombre: "Radio Caída"})
	if err != nil {
		t.Fatalf("creando la emisora: %v", err)
	}

	ent.rutas.curar(context.Background(), emisora.ID)

	obtenida, ok := ent.rutas.emisoras.Obtener(emisora.ID)
	if !ok {
		t.Fatal("la emisora desapareció")
	}
	if !obtenida.Caida || obtenida.Comprobada == 0 {
		t.Errorf("tras curar: caida=%v comprobada=%d", obtenida.Caida, obtenida.Comprobada)
	}
}

// TestCurarNoSeSolapa comprueba que no se cura dos veces la misma emisora a la
// vez: la segunda llamada vuelve sin sondear.
func TestCurarNoSeSolapa(t *testing.T) {
	ent := nuevoEntorno(t, true)
	ent.sinCatalogo()
	emisora, err := ent.rutas.emisoras.Crear(emisoras.Nueva{
		URL: "http://emisora.example/stream", Nombre: "Radio"})
	if err != nil {
		t.Fatalf("creando la emisora: %v", err)
	}

	var llamadas atomic.Int32
	soltar := make(chan struct{})
	ent.rutas.probar = func(ctx context.Context, url string) (origen.Sonda, error) {
		llamadas.Add(1)
		<-soltar
		return origen.Sonda{Codec: "mp3"}, nil
	}

	hecha := make(chan struct{})
	go func() {
		ent.rutas.curar(context.Background(), emisora.ID)
		close(hecha)
	}()
	for llamadas.Load() == 0 {
		time.Sleep(time.Millisecond)
	}

	// La segunda coincide con la primera en curso: no debe sondear.
	ent.rutas.curar(context.Background(), emisora.ID)
	close(soltar)
	<-hecha

	if n := llamadas.Load(); n != 1 {
		t.Errorf("probar se llamó %d veces, quería 1", n)
	}
}

// TestCurarNoPisaURLCambiada comprueba que una renovación no pisa la URL que el
// usuario cambió mientras se comprobaba el catálogo.
func TestCurarNoPisaURLCambiada(t *testing.T) {
	ent := nuevoEntorno(t, true)
	cat, _ := catalogoRadioFalso(t)
	ent.rutas.catalogo = clienteDeCatalogo(cat)

	const uuid = "66666666-6666-6666-6666-666666666666"
	urlCaida := "http://caida.example/stream"
	urlUsuario := "http://usuario.example/stream"
	emisora, err := ent.rutas.emisoras.Crear(emisoras.Nueva{
		URL: urlCaida, Nombre: "Radio Caída", UUID: uuid})
	if err != nil {
		t.Fatalf("creando la emisora: %v", err)
	}

	ent.rutas.probar = func(ctx context.Context, url string) (origen.Sonda, error) {
		if url == urlCaida {
			return origen.Sonda{}, errors.New("no suena")
		}
		// Mientras se prueba la URL del catálogo, el usuario cambia la suya.
		if _, err := ent.rutas.emisoras.Cambiar(emisora.ID, emisoras.Cambios{URL: &urlUsuario}); err != nil {
			t.Errorf("cambiando la URL: %v", err)
		}
		return origen.Sonda{Codec: "mp3", Bitrate: 128}, nil
	}

	ent.rutas.curar(context.Background(), emisora.ID)

	guardada, ok := ent.rutas.emisoras.Obtener(emisora.ID)
	if !ok {
		t.Fatal("la emisora desapareció")
	}
	if guardada.URL != urlUsuario {
		t.Errorf("url = %q, quería la del usuario %q", guardada.URL, urlUsuario)
	}
	if guardada.Renovada != 0 || guardada.URLAnterior != "" {
		t.Errorf("se pisó la URL del usuario: renovada=%d anterior=%q",
			guardada.Renovada, guardada.URLAnterior)
	}
}

// TestColaLogosNoEsperaCuracion cubre que la búsqueda de logo tiene su propia
// gorrutina: mientras una curación está bloqueada, un logo nuevo se resuelve
// igual.
func TestColaLogosNoEsperaCuracion(t *testing.T) {
	ent := nuevoEntorno(t, true)
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="128" height="128"></svg>`)
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Write(svg)
	}))
	t.Cleanup(servidor.Close)
	ent.rutas.busqueda.HTTP = servidor.Client()

	emisora, err := ent.rutas.emisoras.Crear(emisoras.Nueva{
		URL: "http://emisora.example/stream", Nombre: "Radio",
		Favicon: servidor.URL + "/logo.svg"})
	if err != nil {
		t.Fatalf("creando la emisora: %v", err)
	}

	// La curación se queda bloqueada dentro de probar.
	entrando := make(chan struct{}, 1)
	soltar := make(chan struct{})
	ent.rutas.probar = func(ctx context.Context, url string) (origen.Sonda, error) {
		select {
		case entrando <- struct{}{}:
		default:
		}
		<-soltar
		return origen.Sonda{Codec: "mp3"}, nil
	}

	ctx, cancelar := context.WithCancel(context.Background())
	t.Cleanup(cancelar)
	ent.rutas.Arrancar(ctx)

	ent.rutas.encolar(tareaCola{id: emisora.ID, curar: true})
	select {
	case <-entrando:
	case <-time.After(3 * time.Second):
		t.Fatal("la curación no empezó")
	}

	// Con la curación bloqueada, el logo debe completarse igual.
	ent.rutas.encolar(tareaCola{id: emisora.ID, logo: true})
	limite := time.Now().Add(3 * time.Second)
	var guardada emisoras.Emisora
	for {
		guardada, _ = ent.rutas.emisoras.Obtener(emisora.ID)
		if guardada.Logo != "" {
			break
		}
		if time.Now().After(limite) {
			t.Fatal("el logo no se buscó: la cola de logos espera a la curación")
		}
		time.Sleep(20 * time.Millisecond)
	}
	close(soltar)
	if guardada.LogoVer == 0 {
		t.Errorf("el logo no selló LogoVer: %+v", guardada)
	}
	// La curación anota en emisoras.json al soltarla: hay que esperarla antes de que
	// la prueba acabe y se borre la carpeta de datos.
	limite = time.Now().Add(3 * time.Second)
	for !ent.rutas.empezarCuracion(emisora.ID) {
		if time.Now().After(limite) {
			t.Fatal("la curación no acabó tras soltarla")
		}
		time.Sleep(5 * time.Millisecond)
	}
	ent.rutas.acabarCuracion(emisora.ID)
}

// TestAlCaerNoSeAutobloquea recorre el sintonizador real: al caer avisa por
// AlCaer y la curación (que renueva y llama a Parar) no puede quedarse esperando
// a la propia gorrutina del sintonizador.
func TestAlCaerNoSeAutobloquea(t *testing.T) {
	ent := nuevoEntorno(t, true)
	cat, _ := catalogoRadioFalso(t)
	ent.rutas.catalogo = clienteDeCatalogo(cat)

	const uuid = "55555555-5555-5555-5555-555555555555"
	urlCaida := "http://caida.example/stream"
	emisora, err := ent.rutas.emisoras.Crear(emisoras.Nueva{
		URL: urlCaida, Nombre: "Radio Caída", UUID: uuid})
	if err != nil {
		t.Fatalf("creando la emisora: %v", err)
	}
	ent.rutas.probar = func(ctx context.Context, url string) (origen.Sonda, error) {
		if url == urlCaida {
			return origen.Sonda{}, errors.New("no suena")
		}
		return origen.Sonda{Codec: "mp3", Bitrate: 128}, nil
	}

	// Gestor real con reintentos cortos: en cuanto se cae, avisa por AlCaer.
	gestor := directo.NuevoGestor(directo.Opciones{
		Abrir: func(ctx context.Context, url string) (directo.Fuente, error) {
			return nil, errors.New("no suena")
		},
		MinutosBufer: func() int { return 30 },
		Reintentos:   []time.Duration{20 * time.Millisecond},
		AlCaer:       ent.rutas.alCaer,
	})
	ent.rutas.directo = gestor

	ctx, cancelar := context.WithCancel(context.Background())
	t.Cleanup(cancelar)
	ent.rutas.Arrancar(ctx)
	t.Cleanup(gestor.Cerrar)

	// Un oyente arranca el sintonizador de verdad; como la fuente no abre,
	// acabará cayendo y disparará alCaer.
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req = req.WithContext(ctx)
	go gestor.Servir(httptest.NewRecorder(), req, emisora.ID, emisora.URL, 0)

	// Si curar se ejecutara en la gorrutina del sintonizador, Parar nunca
	// volvería y la URL no se renovaría.
	limite := time.Now().Add(5 * time.Second)
	for {
		guardada, _ := ent.rutas.emisoras.Obtener(emisora.ID)
		if guardada.URL == cat.URL+"/stream" && guardada.Renovada != 0 {
			break
		}
		if time.Now().After(limite) {
			t.Fatalf("no se renovó la URL; la curación sigue bloqueada (url=%q)", guardada.URL)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
