package soulseek

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	pngpkg "image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	carpetasrutas "lauds/modules/lauds/servidor/carpetas"
	"lauds/modules/lauds/servidor/musicbrainz"
	"lauds/modules/lauds/servidor/soulseek/busqueda"
	"lauds/modules/lauds/servidor/soulseek/procesado"
	"lauds/modules/lauds/servidor/soulseek/protocolo"
	"lauds/modules/lauds/servidor/soulseek/trabajos"
)

// TestDescargasDeSueltosUsanLosLocales exige que la carpeta de descargas de
// los trabajos sueltos salga de las carpetas locales configuradas y no de las
// rutas de Plex.
func TestDescargasDeSueltosUsanLosLocales(t *testing.T) {
	e := nuevoEntorno(t, true)
	pares, err := json.Marshal(map[string]any{
		"edicionCarpetas":          []carpetasrutas.Par{{Plex: filepath.Join(e.dir, "plex", "m"), Local: e.musica}},
		"soulseekCarpetaDescargas": "",
	})
	if err != nil {
		t.Fatal(err)
	}
	e.cambiarAjustes(string(pares))

	got, err := e.rutas.carpetaDescargas()
	if err != nil {
		t.Fatalf("carpetaDescargas: %v", err)
	}
	want := filepath.Join(filepath.Dir(e.musica), ".lauds-descargas")
	if got != want {
		t.Errorf("carpeta de descargas = %q; se esperaba %q (la del Local, no la de Plex)", got, want)
	}
}

func TestBusquedaLibreLanzaUnaSolaConsulta(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.conectado()
	r := e.pedir(peticion{metodo: http.MethodPost, ruta: "/api/soulseek/busquedas", cuerpo: `{"consulta":"  the pixies - doolittle flac "}`})
	if r.estado != http.StatusCreated {
		t.Fatalf("POST busquedas libre = %d %s", r.estado, r.cuerpo)
	}
	esperar(t, "FileSearch con el texto tal cual", func() bool {
		e.falso.mu.Lock()
		defer e.falso.mu.Unlock()
		return len(e.falso.busquedas) == 1 && e.falso.busquedas[0] == "the pixies - doolittle flac"
	})
	id := r.mapa(t)["id"].(string)
	if !e.rutas.libres[id] || len(e.rutas.pistasDe(id)) != 0 {
		t.Error("la búsqueda debe quedar marcada como libre y sin pistas esperadas")
	}
}

func TestBusquedaLibreVaciaDa400(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.conectado()
	e.pedir(peticion{metodo: http.MethodPost, ruta: "/api/soulseek/busquedas", cuerpo: `{"consulta":"   "}`}).
		esperarError(t, http.StatusBadRequest, "La búsqueda está vacía: escribe artista o disco")
}

func TestBusquedaLibreNoFiltraCalidadYLlegaHasta200(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.conectado()
	e.cambiarAjustes(`{"soulseekCalidad":"flac"}`)
	r := e.pedir(peticion{metodo: http.MethodPost, ruta: "/api/soulseek/busquedas", cuerpo: `{"consulta":"x"}`})
	id := r.mapa(t)["id"].(string)
	var resultados []protocolo.Resultado
	for i := 0; i < 250; i++ {
		resultados = append(resultados, resultadoDe(fmt.Sprintf("u%03d", i), fmt.Sprintf("@@u\\Disco%03d", i), "mp3", 3))
	}
	e.inyectarBusqueda(busqueda.Instantanea{ID: id, Consulta: "x", Terminada: true, Resultados: resultados})
	b, err := e.rutas.verBusqueda(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Fuentes) != 200 {
		t.Errorf("fuentes = %d; se esperaban 200 (el tope de una búsqueda libre)", len(b.Fuentes))
	}
}

func TestTrabajoSueltoYProcesarRechazos(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.conectado()
	const idB = "0123456789abcdef"
	e.inyectarBusqueda(busqueda.Instantanea{ID: idB, Consulta: "x", Terminada: true,
		Resultados: []protocolo.Resultado{resultadoDe("ana", "@@a\\Pixies\\Doolittle", "flac", 5)}})
	e.rutas.mu.Lock()
	e.rutas.libres[idB] = true
	e.rutas.mu.Unlock()
	fuente := e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/soulseek/busquedas/" + idB}).
		mapa(t)["fuentes"].([]any)[0].(map[string]any)["id"].(string)

	r := e.json(http.MethodPost, "/api/soulseek/trabajos", map[string]any{"busqueda": idB, "fuente": fuente, "suelto": true})
	if r.estado != http.StatusCreated {
		t.Fatalf("POST suelto = %d %s", r.estado, r.cuerpo)
	}
	m := r.mapa(t)
	if m["suelto"] != true || m["artista"] != "ana" || m["disco"] != "Doolittle" || m["estado"] != "en-cola" {
		t.Errorf("trabajo suelto = %v", m)
	}
	id := m["id"].(string)

	e.json(http.MethodPost, "/api/soulseek/trabajos", map[string]any{"busqueda": idB, "fuente": "0000000000000000", "suelto": true}).
		esperarError(t, http.StatusNotFound, "Esa fuente ya no está en la búsqueda: elige otra")

	// Aún descargando: ni propuesta ni carátula ni procesar.
	for _, ruta := range []string{"propuesta", "caratula"} {
		e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/soulseek/trabajos/" + id + "/" + ruta}).
			esperarError(t, http.StatusConflict, mensajeNoProcesable)
	}
	destino := filepath.Join(e.musica, "Rock")
	cuerpo := map[string]any{"artista": "Pixies", "disco": "Doolittle", "anio": "1989", "destino": destino, "nombreCarpeta": "D",
		"pistas": []any{map[string]any{"ruta": "01.flac", "disco": 1, "numero": 1, "titulo": "x", "artista": "Pixies"}}}
	mk := func(k string, v any) map[string]any {
		c := map[string]any{}
		for a, b := range cuerpo {
			c[a] = b
		}
		c[k] = v
		return c
	}
	procesar := func(c map[string]any) respuesta {
		return e.json(http.MethodPost, "/api/soulseek/trabajos/"+id+"/procesar", c)
	}
	procesar(mk("anio", "mil")).esperarError(t, http.StatusBadRequest, mensajeAnioInvalido)
	procesar(mk("rgmbid", "xx")).esperarError(t, http.StatusBadRequest, mensajeRGMBID)
	procesar(mk("artista", " ")).esperarError(t, http.StatusBadRequest, mensajeFaltanArtistaDisco)
	fuera := filepath.Join(e.dir, "fuera")
	mkdirTodo(t, fuera)
	procesar(mk("destino", fuera)).
		esperarError(t, http.StatusBadRequest, "Esa carpeta está fuera de la biblioteca de música")
	procesar(cuerpo).esperarError(t, http.StatusBadRequest, "La carpeta de destino no existe: "+destino)
	mkdirTodo(t, destino)
	procesar(cuerpo).esperarError(t, http.StatusConflict, mensajeNoProcesable)
	e.json(http.MethodPost, "/api/soulseek/trabajos/ffffffffffff/procesar", cuerpo).
		esperarError(t, http.StatusNotFound, mensajeTrabajoNoEsta)
	e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/soulseek/trabajos/ffffffffffff/propuesta"}).
		esperarError(t, http.StatusNotFound, mensajeTrabajoNoEsta)

	// DELETE sobre un trabajo activo lo cancela (el de por-procesar se prueba en trabajos).
	if r := e.pedir(peticion{metodo: http.MethodDelete, ruta: "/api/soulseek/trabajos/" + id}); r.estado != http.StatusNoContent {
		t.Errorf("DELETE = %d", r.estado)
	}
	if !strings.Contains(string(e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/soulseek/trabajos"}).cuerpo), `"cancelado"`) {
		t.Error("el trabajo debía quedar cancelado")
	}
}

func mkdirTodo(t *testing.T, ruta string) {
	t.Helper()
	if err := os.MkdirAll(ruta, 0o755); err != nil {
		t.Fatal(err)
	}
}

// catalogoContador es un MusicBrainz que no casa nunca y cuenta sus consultas.
type catalogoContador struct {
	mu       sync.Mutex
	llamadas int
}

func (c *catalogoContador) BuscarEdiciones(context.Context, string, string) ([]musicbrainz.EdicionMB, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.llamadas++
	return nil, nil
}
func (c *catalogoContador) Edicion(context.Context, string) (musicbrainz.DiscoMB, error) {
	return musicbrainz.DiscoMB{}, nil
}
func (c *catalogoContador) Disco(context.Context, string) (musicbrainz.DiscoMB, error) {
	return musicbrainz.DiscoMB{}, nil
}
func (c *catalogoContador) Portada(context.Context, string, int) ([]byte, string, error) {
	return nil, "", nil
}
func (c *catalogoContador) numLlamadas() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.llamadas
}

// montarEnEstado deja un trabajo en el estado dado con esos ficheros en su
// carpeta (la final si rutaFinal no es "", si no la de descargas) y un gestor
// cargado desde trabajos.json. Devuelve la carpeta de los ficheros.
func montarEnEstado(t *testing.T, e *entorno, id, estado, rutaFinal string, ficheros map[string][]byte) string {
	t.Helper()
	descargas := filepath.Join(e.dir, "descargas")
	carpeta := filepath.Join(descargas, id)
	if rutaFinal != "" {
		carpeta = filepath.Join(e.dir, "final", id)
	}
	mkdirTodo(t, carpeta)
	for nombre, datos := range ficheros {
		if err := os.WriteFile(filepath.Join(carpeta, nombre), datos, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	registro := fmt.Sprintf(`[{"trabajo":{"id":%q,"estado":%q,"suelto":true,"disco":"Disco","rutaFinal":%q},"carpetaDescargas":%q}]`,
		id, estado, filepath.ToSlash(rutaFinal), filepath.ToSlash(descargas))
	base := filepath.Join(e.dir, "datos", "soulseek")
	if err := os.WriteFile(filepath.Join(base, "trabajos.json"), []byte(registro), 0o644); err != nil {
		t.Fatal(err)
	}
	g, err := trabajos.Nuevo(trabajos.Opciones{Carpeta: base})
	if err != nil {
		t.Fatal(err)
	}
	e.rutas.trabajos = g
	return carpeta
}

// montarPorProcesar deja un trabajo por procesar con esos ficheros en su
// carpeta de descargas y un catálogo falso, como la propuesta real.
func montarPorProcesar(t *testing.T, e *entorno, id string, ficheros map[string][]byte) string {
	t.Helper()
	return montarEnEstado(t, e, id, "por-procesar", "", ficheros)
}

func TestPropuestaSeGuardaYReutiliza(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.cambiarAjustes(`{"soulseekEtiquetar":true}`)
	const id = "0123456789ab"
	carpeta := montarPorProcesar(t, e, id, map[string][]byte{"01.flac": []byte("x")})
	cat := &catalogoContador{}
	e.rutas.catalogo = cat
	ruta := "/api/soulseek/trabajos/" + id + "/propuesta"

	if r := e.pedir(peticion{metodo: http.MethodGet, ruta: ruta}); r.estado != http.StatusOK {
		t.Fatalf("primera propuesta = %d %s", r.estado, r.cuerpo)
	}
	if n := cat.numLlamadas(); n != 1 {
		t.Fatalf("consultas = %d, se esperaba 1", n)
	}
	if r := e.pedir(peticion{metodo: http.MethodGet, ruta: ruta}); r.estado != http.StatusOK {
		t.Fatalf("segunda propuesta = %d", r.estado)
	}
	if n := cat.numLlamadas(); n != 1 {
		t.Fatalf("la propuesta guardada no se reutilizó: %d consultas", n)
	}
	if err := os.WriteFile(filepath.Join(carpeta, "02.flac"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := e.pedir(peticion{metodo: http.MethodGet, ruta: ruta}); r.estado != http.StatusOK {
		t.Fatalf("tercera propuesta = %d", r.estado)
	}
	if n := cat.numLlamadas(); n != 2 {
		t.Fatalf("un fichero nuevo debe recalcular la propuesta: %d consultas", n)
	}
}

func TestPortadaSirveLaImagenDeLaCarpeta(t *testing.T) {
	e := nuevoEntorno(t, true)
	const id = "0123456789ab"
	var png bytes.Buffer
	if err := pngpkg.Encode(&png, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	montarPorProcesar(t, e, id, map[string][]byte{"01.flac": []byte("x"), "cover.png": png.Bytes()})

	ruta := "/api/soulseek/trabajos/" + id + "/portada"
	e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/soulseek/trabajos/nope/portada"}).
		esperarError(t, http.StatusNotFound, mensajeTrabajoNoEsta)
	r := e.pedir(peticion{metodo: http.MethodGet, ruta: ruta})
	if r.estado != http.StatusOK || !bytes.Equal(r.cuerpo, png.Bytes()) {
		t.Fatalf("portada = %d, %d bytes", r.estado, len(r.cuerpo))
	}
}

// portadasFalsas es un Cover Art Archive en memoria.
type portadasFalsas struct{ datos []byte }

func (portadasFalsas) BuscarEdiciones(context.Context, string, string) ([]musicbrainz.EdicionMB, error) {
	return nil, nil
}
func (portadasFalsas) Edicion(context.Context, string) (musicbrainz.DiscoMB, error) {
	return musicbrainz.DiscoMB{}, nil
}
func (portadasFalsas) Disco(context.Context, string) (musicbrainz.DiscoMB, error) {
	return musicbrainz.DiscoMB{}, nil
}
func (p portadasFalsas) Portada(context.Context, string, int) ([]byte, string, error) {
	return p.datos, "image/png", nil
}

func TestCaratulaConRGMBIDSirveLaDeCoverArt(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.conectado()
	e.cambiarAjustes(`{"soulseekEtiquetar":true}`)
	const id = "0123456789ab"
	descargas := filepath.Join(e.dir, "descargas")
	mkdirTodo(t, filepath.Join(descargas, id))
	if err := os.WriteFile(filepath.Join(descargas, id, "01.flac"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	registro := fmt.Sprintf(`[{"trabajo":{"id":%q,"estado":"por-procesar","suelto":true},"carpetaDescargas":%q}]`, id, filepath.ToSlash(descargas))
	base := filepath.Join(e.dir, "datos", "soulseek")
	if err := os.WriteFile(filepath.Join(base, "trabajos.json"), []byte(registro), 0o644); err != nil {
		t.Fatal(err)
	}
	g, err := trabajos.Nuevo(trabajos.Opciones{Carpeta: base})
	if err != nil {
		t.Fatal(err)
	}
	e.rutas.trabajos = g
	var png bytes.Buffer
	if err := pngpkg.Encode(&png, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	e.rutas.catalogo = portadasFalsas{datos: png.Bytes()}

	ruta := "/api/soulseek/trabajos/" + id + "/caratula"
	e.pedir(peticion{metodo: http.MethodGet, ruta: ruta}).esperarError(t, http.StatusNotFound, mensajeSinCaratula)
	e.pedir(peticion{metodo: http.MethodGet, ruta: ruta + "?rgmbid=nope"}).esperarError(t, http.StatusBadRequest, mensajeRGMBID)
	r := e.pedir(peticion{metodo: http.MethodGet, ruta: ruta + "?rgmbid=11111111-1111-1111-1111-111111111111"})
	if r.estado != http.StatusOK || !bytes.Equal(r.cuerpo, png.Bytes()) {
		t.Errorf("con rgmbid = %d, %d bytes; se esperaba la carátula de Cover Art Archive", r.estado, len(r.cuerpo))
	}
}

func TestPortadaSinImagenDa404(t *testing.T) {
	e := nuevoEntorno(t, true)
	const id = "0123456789ab"
	montarPorProcesar(t, e, id, map[string][]byte{"01.flac": []byte("x")})
	e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/soulseek/trabajos/" + id + "/portada"}).
		esperarError(t, http.StatusNotFound, mensajeSinCaratula)
}

func TestPortadaDeTrabajoMovido(t *testing.T) {
	e := nuevoEntorno(t, true)
	const id = "0123456789ab"
	var png bytes.Buffer
	if err := pngpkg.Encode(&png, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	final := filepath.Join(e.dir, "final", id)
	montarEnEstado(t, e, id, "listo", final, map[string][]byte{"01.flac": []byte("x"), "cover.png": png.Bytes()})
	r := e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/soulseek/trabajos/" + id + "/portada"})
	if r.estado != http.StatusOK || !bytes.Equal(r.cuerpo, png.Bytes()) {
		t.Fatalf("portada de un trabajo movido = %d, %d bytes", r.estado, len(r.cuerpo))
	}
}

// Subir la carátula propia: se guarda junto al trabajo, se sirve por /caratula
// y la propuesta la anuncia como «propia» por delante del arte local (T65).
func TestCaratulaPropiaSeGuardaYGana(t *testing.T) {
	e := nuevoEntorno(t, true)
	const id = "0123456789ab"
	montarPorProcesar(t, e, id, map[string][]byte{"01.flac": []byte("x")})
	ruta := "/api/soulseek/trabajos/" + id + "/caratula-propia"

	e.pedir(peticion{metodo: http.MethodPost, ruta: ruta, cuerpo: ""}).
		esperarError(t, http.StatusBadRequest, mensajeCaratulaPropiaFalta)
	e.pedir(peticion{metodo: http.MethodPost, ruta: ruta, cuerpo: "no es una imagen"}).
		esperarError(t, http.StatusBadRequest, mensajeCaratulaPropiaMala)
	e.pedir(peticion{metodo: http.MethodPost, ruta: ruta, cuerpo: "GIF89a\x01\x00\x01\x00"}).
		esperarError(t, http.StatusBadRequest, mensajeCaratulaPropiaMala)

	var png bytes.Buffer
	if err := pngpkg.Encode(&png, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	e.pedir(peticion{metodo: http.MethodPost, ruta: "/api/soulseek/trabajos/nope/caratula-propia", cuerpo: string(png.Bytes())}).
		esperarError(t, http.StatusNotFound, mensajeTrabajoNoEsta)
	e.pedir(peticion{metodo: http.MethodPost, ruta: ruta, cuerpo: strings.Repeat("a", topeCaratulaPropia+1)}).
		esperarError(t, http.StatusRequestEntityTooLarge, "Cuerpo demasiado grande")

	r := e.pedir(peticion{metodo: http.MethodPost, ruta: ruta, cuerpo: string(png.Bytes())})
	if r.estado != http.StatusOK {
		t.Fatalf("caratula-propia = %d %s", r.estado, r.cuerpo)
	}
	m := r.mapa(t)
	if m["origen"] != procesado.OrigenPropia || m["ancho"].(float64) != 8 || m["alto"].(float64) != 8 {
		t.Errorf("respuesta = %v", m)
	}
	c := e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/soulseek/trabajos/" + id + "/caratula"})
	if c.estado != http.StatusOK || !bytes.Equal(c.cuerpo, png.Bytes()) {
		t.Errorf("/caratula = %d, %d bytes; se esperaba la propia", c.estado, len(c.cuerpo))
	}
	p := e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/soulseek/trabajos/" + id + "/propuesta"}).mapa(t)
	if car, _ := p["caratula"].(map[string]any); car["origen"] != procesado.OrigenPropia {
		t.Errorf("la propuesta no anuncia la propia: %v", p["caratula"])
	}
}

// Subir la propia a un trabajo que no espera en «Procesar» da 409 (T65).
func TestCaratulaPropiaFueraDePorProcesarDa409(t *testing.T) {
	e := nuevoEntorno(t, true)
	const id = "0123456789ac"
	final := filepath.Join(e.dir, "final", id)
	montarEnEstado(t, e, id, "listo", final, map[string][]byte{"01.flac": []byte("x")})
	e.pedir(peticion{metodo: http.MethodPost, ruta: "/api/soulseek/trabajos/" + id + "/caratula-propia", cuerpo: "x"}).
		esperarError(t, http.StatusConflict, mensajeNoProcesable)
}

// TestAlPasarAListoSePoneLaCaratula: al terminar un trabajo, terminarListo
// encola su propuesta; al calcularla se completa la carátula del trabajo con
// la imagen de su carpeta final.
func TestAlPasarAListoSePoneLaCaratula(t *testing.T) {
	e := nuevoEntorno(t, true)
	const id = "0123456789ab"
	var png bytes.Buffer
	if err := pngpkg.Encode(&png, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	final := filepath.Join(e.dir, "final", id)
	montarEnEstado(t, e, id, "listo", final, map[string][]byte{"01.flac": []byte("x"), "cover.png": png.Bytes()})
	if _, err := e.rutas.proponerTrabajo(context.Background(), id, final, "Disco"); err != nil {
		t.Fatal(err)
	}
	if x := e.rutas.trabajos.Listar()[0]; x.Caratula != "/api/soulseek/trabajos/"+id+"/portada" {
		t.Fatalf("caratula = %q, se esperaba la portada de la carpeta", x.Caratula)
	}
}

// catalogoBloqueado es un MusicBrainz que se queda en BuscarEdiciones hasta que
// se le suelta, para probar la deduplicación de propuestas en curso.
type catalogoBloqueado struct {
	mu       sync.Mutex
	llamadas int
	entro    chan struct{}
	soltar   chan struct{}
	una      sync.Once
}

func (c *catalogoBloqueado) BuscarEdiciones(ctx context.Context, _, _ string) ([]musicbrainz.EdicionMB, error) {
	c.mu.Lock()
	c.llamadas++
	c.mu.Unlock()
	c.una.Do(func() { close(c.entro) })
	select {
	case <-c.soltar:
		return nil, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
func (c *catalogoBloqueado) Edicion(context.Context, string) (musicbrainz.DiscoMB, error) {
	return musicbrainz.DiscoMB{}, nil
}
func (c *catalogoBloqueado) Disco(context.Context, string) (musicbrainz.DiscoMB, error) {
	return musicbrainz.DiscoMB{}, nil
}
func (c *catalogoBloqueado) Portada(context.Context, string, int) ([]byte, string, error) {
	return nil, "", nil
}
func (c *catalogoBloqueado) numLlamadas() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.llamadas
}

func TestPropuestaEnCalculoSeDeduplica(t *testing.T) {
	e := nuevoEntorno(t, true)
	e.cambiarAjustes(`{"soulseekEtiquetar":true}`)
	const id = "0123456789ab"
	carpeta := montarPorProcesar(t, e, id, map[string][]byte{"01.flac": []byte("x")})
	cat := &catalogoBloqueado{entro: make(chan struct{}), soltar: make(chan struct{})}
	e.rutas.catalogo = cat

	resultados := make(chan error, 2)
	pedir := func() {
		_, err := e.rutas.proponerTrabajo(context.Background(), id, carpeta, "Disco")
		resultados <- err
	}
	go pedir()
	<-cat.entro
	go pedir()
	// La segunda petición no debe lanzar otra consulta mientras la primera
	// sigue en curso.
	time.Sleep(20 * time.Millisecond)
	if n := cat.numLlamadas(); n != 1 {
		t.Fatalf("consultas en curso = %d, se esperaba 1", n)
	}
	close(cat.soltar)
	for i := 0; i < 2; i++ {
		if err := <-resultados; err != nil {
			t.Fatalf("proponerTrabajo: %v", err)
		}
	}
	if n := cat.numLlamadas(); n != 1 {
		t.Fatalf("consultas totales = %d, se esperaba 1", n)
	}
}
