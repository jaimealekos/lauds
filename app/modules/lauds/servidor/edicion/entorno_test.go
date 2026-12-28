package edicion

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/ajustes"
	"lauds/modules/lauds/servidor/caratulas"
	"lauds/modules/lauds/servidor/carpetas"
	"lauds/modules/lauds/servidor/edicion/etiquetas"
	"lauds/modules/lauds/servidor/edicion/identidad"
	"lauds/modules/lauds/servidor/edicion/plexed"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/indice"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/sesiones"
	"lauds/modules/lauds/servidor/web"
)

// Claves del disco de prueba.
const (
	claveDisco   = 100
	clavePista1  = 101 // CD1/01.flac
	clavePista2  = 102 // CD1/02.flac
	clavePista3  = 103 // CD2/01.mp3
	claveArtista = 50  // artista padre del disco en Plex
)

// silenciarRegistro deja el registro del log en un búfer y lo restaura al acabar.
func silenciarRegistro(t *testing.T) {
	t.Helper()
	anterior := log.Writer()
	log.SetOutput(&bytes.Buffer{})
	t.Cleanup(func() { log.SetOutput(anterior) })
}

// fijado es una llamada a FijarCampos del Plex falso.
type fijado struct {
	clave  int64
	campos map[string]string
}

// plexFalso es el Plex de mentira: guarda discos y pistas en memoria y apunta
// lo que se le pide. (Los plazos de plexed son privados, así que se sustituye
// el acceso entero en vez de levantar un servidor HTTP.)
type plexFalso struct {
	mu        sync.Mutex
	secciones []plexed.Seccion
	discos    map[int64]plexed.Disco
	pistas    map[int64][]plexed.Pista
	// porCarpeta: carpeta nueva → clave del disco, para el último recurso del
	// asentar (tarea 48).
	porCarpeta map[string]int64

	// artistas: título → artista de la sección; hijos: discos de cada artista
	// (si no hay entrada, el disco del que se pregunta es el único).
	artistas map[string]plexed.Artista
	hijos    map[int64][]plexed.Disco

	fusiones      [][2]int64 // {destino, origen}
	renombrados   []plexed.Artista
	escaneos      []string
	refrescos     []int64
	vaciadas      []int64
	fijados       []fijado
	desbloqueados []int64

	// entroEscaneo recibe un aviso cuando un escaneo empieza, y bloqueoEscaneo,
	// si no es nil, lo mantiene parado hasta que se cierre.
	entroEscaneo   chan struct{}
	bloqueoEscaneo chan struct{}

	// errEscaneos: error que devuelve el escaneo n.º n (desde 1); alEscanear,
	// si no es nil, se ejecuta al empezar cada escaneo.
	errEscaneos map[int]error
	alEscanear  func(carpeta string)
	// escaneoSinAcabar: todo escaneo vence su tope sin error.
	escaneoSinAcabar bool
}

func (p *plexFalso) Secciones(context.Context, plex.Servidor) ([]plexed.Seccion, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]plexed.Seccion{}, p.secciones...), nil
}

func (p *plexFalso) Disco(_ context.Context, _ plex.Servidor, clave int64) (plexed.Disco, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if d, ok := p.discos[clave]; ok {
		return d, nil
	}
	return plexed.Disco{Clave: clave, Seccion: 1, Generos: []string{}}, nil
}

// DiscoPorCarpeta devuelve lo que las pruebas hayan puesto en `porCarpeta`.
func (p *plexFalso) DiscoPorCarpeta(_ context.Context, _ plex.Servidor, _ int64, carpeta string) (int64, bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	clave, ok := p.porCarpeta[carpeta]
	return clave, ok, nil
}

func (p *plexFalso) PistasDeDisco(_ context.Context, _ plex.Servidor, clave int64) ([]plexed.Pista, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]plexed.Pista{}, p.pistas[clave]...), nil
}

func (p *plexFalso) EscanearCarpeta(_ context.Context, _ plex.Servidor, _ int64, carpeta string) (bool, error) {
	p.mu.Lock()
	p.escaneos = append(p.escaneos, carpeta)
	entro, bloqueo := p.entroEscaneo, p.bloqueoEscaneo
	errEscaneo, alEscanear, sinAcabar := p.errEscaneos[len(p.escaneos)], p.alEscanear, p.escaneoSinAcabar
	p.mu.Unlock()
	if alEscanear != nil {
		alEscanear(carpeta)
	}
	if entro != nil {
		entro <- struct{}{}
	}
	if bloqueo != nil {
		<-bloqueo
	}
	return errEscaneo == nil && !sinAcabar, errEscaneo
}

func (p *plexFalso) VaciarPapelera(_ context.Context, _ plex.Servidor, seccion int64) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.vaciadas = append(p.vaciadas, seccion)
	return nil
}

func (p *plexFalso) Refrescar(_ context.Context, _ plex.Servidor, disco int64) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.refrescos = append(p.refrescos, disco)
	return true, nil
}

func (p *plexFalso) FijarCampos(_ context.Context, _ plex.Servidor, clave int64, campos map[string]string, _ bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.fijados = append(p.fijados, fijado{clave: clave, campos: campos})
	return nil
}

func (p *plexFalso) Desbloquear(_ context.Context, _ plex.Servidor, clave int64, _ []string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.desbloqueados = append(p.desbloqueados, clave)
	return nil
}

func (p *plexFalso) DiscosDeArtista(_ context.Context, _ plex.Servidor, artista int64) ([]plexed.Disco, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if hijos, ok := p.hijos[artista]; ok {
		return append([]plexed.Disco{}, hijos...), nil
	}
	for _, d := range p.discos {
		if d.ClaveArtista == artista {
			return []plexed.Disco{d}, nil
		}
	}
	return nil, nil
}

func (p *plexFalso) BuscarArtista(_ context.Context, _ plex.Servidor, _ int64, titulo string) (plexed.Artista, bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for t, a := range p.artistas {
		if strings.EqualFold(t, titulo) {
			return a, true, nil
		}
	}
	return plexed.Artista{}, false, nil
}

func (p *plexFalso) FusionarArtistas(_ context.Context, _ plex.Servidor, destino, origen int64) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.fusiones = append(p.fusiones, [2]int64{destino, origen})
	return nil
}

func (p *plexFalso) RenombrarArtista(_ context.Context, _ plex.Servidor, _, artista int64, titulo string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.renombrados = append(p.renombrados, plexed.Artista{Clave: artista, Titulo: titulo})
	return nil
}

// identidadFalsa apunta las fotos y reasignaciones y devuelve las claves
// nuevas que se le hayan puesto.
type identidadFalsa struct {
	mu             sync.Mutex
	fotos          [][]string
	reasignaciones []map[string]string
	claves         map[int64]int64
	// avisos y sinCasar van tal cual en el informe de Reasignar.
	avisos   []string
	sinCasar []string
}

func (i *identidadFalsa) Fotografiar(_ context.Context, _ plex.Servidor, seccion indice.Seccion, carpetas []string) (identidad.Foto, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.fotos = append(i.fotos, carpetas)
	return identidad.Foto{
		Seccion: seccion.ID, Carpetas: carpetas,
		Pistas: []identidad.FotoPista{{Clave: clavePista1}},
	}, nil
}

func (i *identidadFalsa) Reasignar(_ context.Context, _ plex.Servidor, _ identidad.Foto, mapa map[string]string) (identidad.Informe, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.reasignaciones = append(i.reasignaciones, mapa)
	claves := map[int64]int64{}
	for vieja, nueva := range i.claves {
		claves[vieja] = nueva
	}
	return identidad.Informe{ClavesNuevas: claves, Avisos: i.avisos, SinCasar: i.sinCasar}, nil
}

// entorno reúne las rutas de edición, el enrutador real, una sesión con
// servidor Plex y los dobles de Plex, identidad e índice.
type entorno struct {
	t        *testing.T
	rutas    *Rutas
	router   *web.Enrutador
	datos    string
	raiz     string
	cookie   string
	ajustes  *ajustes.Almacen
	sesiones *sesiones.Almacen
	plex     *plexFalso
	ident    *identidadFalsa

	mu          sync.Mutex
	reindexadas []int64
}

// nuevoEntorno monta la edición con el módulo encendido o apagado, una raíz de
// música vacía y una sesión con servidor Plex.
func nuevoEntorno(t *testing.T, activo bool) *entorno {
	t.Helper()
	silenciarRegistro(t)
	datos := t.TempDir()
	raiz, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("no se pudo resolver la raíz de música: %v", err)
	}

	almacenSesiones := sesiones.Cargar(filepath.Join(datos, "sessions.json"))
	almacenAjustes := ajustes.NuevoAlmacen(filepath.Join(datos, "ajustes.json"), ajustes.Ajustes{
		EdicionActivo:   activo,
		EdicionCarpetas: []carpetas.Par{{Plex: raiz, Local: raiz}},
	})
	s := almacenSesiones.Asegurar(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	almacenSesiones.Actualizar(s.ID, func(x *sesiones.Sesion) {
		x.Server = &plex.Servidor{BaseURI: "http://plex.local", Token: "TOKEN"}
		x.User = &sesiones.Usuario{Username: "ana"}
	})

	ent := &entorno{
		t: t, datos: datos, raiz: raiz, cookie: s.ID, ajustes: almacenAjustes, sesiones: almacenSesiones,
		plex: &plexFalso{
			secciones:  []plexed.Seccion{{ID: 1, Titulo: "Música", Ubicaciones: []string{raiz}}},
			discos:     map[int64]plexed.Disco{},
			pistas:     map[int64][]plexed.Pista{},
			porCarpeta: map[string]int64{},
		},
		ident: &identidadFalsa{claves: map[int64]int64{}},
	}
	ent.montar()
	return ent
}

// montar crea las Rutas sobre la carpeta de datos (de nuevo, si ya había:
// es el «reinicio» de las pruebas) con los dobles puestos.
func (e *entorno) montar() {
	e.t.Helper()
	rutas, err := Nuevo(Dependencias{
		Sesiones: e.sesiones, Ajustes: e.ajustes.Leer, CarpetaDatos: e.datos,
	})
	if err != nil {
		e.t.Fatalf("Nuevo: %v", err)
	}
	rutas.plex = e.plex
	rutas.identidad = e.ident
	rutas.reconstruir = func(_ context.Context, _ plex.Servidor, s indice.Seccion) error {
		e.mu.Lock()
		defer e.mu.Unlock()
		e.reindexadas = append(e.reindexadas, s.ID)
		return nil
	}
	rutas.bajarCaratula = func(context.Context, caratulas.Eleccion) ([]byte, string, error) {
		return nil, "", fallo.Nuevo(http.StatusNotFound, "sin portada de prueba")
	}
	router := web.NuevoEnrutador()
	rutas.Registrar(router)
	e.rutas, e.router = rutas, router
}

// respuesta es lo que se lee de una respuesta atendida.
type respuesta struct {
	estado int
	cuerpo []byte
}

// peticion describe qué se pide en una prueba.
type peticion struct {
	metodo string
	ruta   string
	cuerpo []byte
	tipo   string // Content-Type
	cookie string // vacío: la de la sesión del entorno; "-": ninguna
}

// pedir atiende una petición con el enrutador.
func (e *entorno) pedir(p peticion) respuesta {
	e.t.Helper()
	var cuerpo io.Reader
	if p.cuerpo != nil {
		cuerpo = bytes.NewReader(p.cuerpo)
	}
	req := httptest.NewRequest(p.metodo, p.ruta, cuerpo)
	if p.metodo != http.MethodGet {
		req.Header.Set("X-GB", "1")
	}
	if p.tipo != "" {
		req.Header.Set("Content-Type", p.tipo)
	}
	cookie := p.cookie
	if cookie == "" {
		cookie = e.cookie
	}
	if cookie != "-" {
		req.Header.Set("Cookie", "gbsid="+cookie)
	}
	rr := httptest.NewRecorder()
	if !e.router.Atender(rr, req) {
		e.t.Fatalf("%s %s no fue atendida", p.metodo, p.ruta)
	}
	datos, err := io.ReadAll(rr.Result().Body)
	if err != nil {
		e.t.Fatalf("no se pudo leer la respuesta: %v", err)
	}
	return respuesta{estado: rr.Code, cuerpo: datos}
}

// json arma una petición con cuerpo JSON.
func (e *entorno) json(metodo, ruta string, cuerpo any) respuesta {
	e.t.Helper()
	var datos []byte
	if cuerpo != nil {
		var err error
		if datos, err = json.Marshal(cuerpo); err != nil {
			e.t.Fatalf("no se pudo codificar el cuerpo: %v", err)
		}
	}
	return e.pedir(peticion{metodo: metodo, ruta: ruta, cuerpo: datos, tipo: "application/json"})
}

// comoJSON descodifica la respuesta en un mapa.
func (r respuesta) comoJSON(t *testing.T) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(r.cuerpo, &m); err != nil {
		t.Fatalf("la respuesta no es JSON: %q", r.cuerpo)
	}
	return m
}

// esperarEstado exige el estado HTTP y devuelve el mapa de la respuesta.
func (r respuesta) esperarEstado(t *testing.T, estado int) map[string]any {
	t.Helper()
	if r.estado != estado {
		t.Fatalf("estado %d (%s), quería %d", r.estado, r.cuerpo, estado)
	}
	return r.comoJSON(t)
}

// esperarError exige el estado y el mensaje de error exactos.
func (r respuesta) esperarError(t *testing.T, estado int, mensaje string) {
	t.Helper()
	if m := r.esperarEstado(t, estado); m["error"] != mensaje {
		t.Fatalf("error %q, quería %q", m["error"], mensaje)
	}
}

// operacion consulta una operación y falla si no está.
func (e *entorno) operacion(id string) Operacion {
	e.t.Helper()
	m := e.pedir(peticion{metodo: http.MethodGet, ruta: "/api/edicion/operaciones/" + id})
	if m.estado != http.StatusOK {
		e.t.Fatalf("operación %s: %d %s", id, m.estado, m.cuerpo)
	}
	var op Operacion
	if err := json.Unmarshal(m.cuerpo, &op); err != nil {
		e.t.Fatalf("operación ilegible: %v", err)
	}
	return op
}

// terminada espera a que acabe el segundo plano y devuelve la operación que
// respondió la petición.
func (e *entorno) terminada(r respuesta, estado int) Operacion {
	e.t.Helper()
	m := r.esperarEstado(e.t, estado)
	e.rutas.esperarFondo()
	return e.operacion(m["operacion"].(string))
}

// asientos lee las líneas de registro.jsonl.
func (e *entorno) asientos() []Asiento {
	e.t.Helper()
	datos, err := os.ReadFile(filepath.Join(e.datos, carpetaEdicion, ficheroRegistro))
	if err != nil {
		e.t.Fatalf("no se pudo leer el registro: %v", err)
	}
	var lista []Asiento
	for _, linea := range strings.Split(strings.TrimSpace(string(datos)), "\n") {
		if linea == "" {
			continue
		}
		var a Asiento
		if err := json.Unmarshal([]byte(linea), &a); err != nil {
			e.t.Fatalf("línea de registro ilegible %q: %v", linea, err)
		}
		lista = append(lista, a)
	}
	return lista
}

// ultimoAsiento devuelve el último asiento del registro.
func (e *entorno) ultimoAsiento() Asiento {
	e.t.Helper()
	lista := e.asientos()
	if len(lista) == 0 {
		e.t.Fatal("el registro está vacío")
	}
	return lista[len(lista)-1]
}

// --- ficheros de audio de prueba ---

// flacMinimo es un FLAC con solo STREAMINFO y unas tramas de relleno.
func flacMinimo() []byte {
	var b bytes.Buffer
	b.WriteString("fLaC")
	b.Write([]byte{0x80, 0, 0, 34})
	b.Write(make([]byte, 34))
	b.Write(append([]byte{0xFF, 0xF8}, bytes.Repeat([]byte{7}, 998)...))
	return b.Bytes()
}

// mp3Minimo es un MP3 con una etiqueta ID3v2.4 vacía y unas tramas de relleno.
func mp3Minimo() []byte {
	var b bytes.Buffer
	b.WriteString("ID3")
	b.Write([]byte{4, 0, 0, 0, 0, 0, 0})
	b.Write(append([]byte{0xFF, 0xFB}, bytes.Repeat([]byte{9}, 998)...))
	return b.Bytes()
}

// pistaDePrueba describe una pista del disco de prueba.
type pistaDePrueba struct {
	clave    int64
	relativo string // dentro de la carpeta del disco
	disco    int
	numero   int
	titulo   string
	genero   string
}

// discoDePrueba crea el disco 100 en <raiz>/ROCK/Artista - 1979 - Titulo
// [FLAC] con dos FLAC en CD1 y un MP3 en CD2, escribe sus etiquetas, lo da de
// alta en el Plex falso y devuelve la carpeta.
func (e *entorno) discoDePrueba() string {
	e.t.Helper()
	carpeta := filepath.Join(e.raiz, "ROCK", "Artista - 1979 - Titulo [FLAC]")
	pistas := []pistaDePrueba{
		{clavePista1, filepath.Join("CD1", "01.flac"), 1, 1, "Uno", "Rock"},
		{clavePista2, filepath.Join("CD1", "02.flac"), 1, 2, "Dos", "Rock"},
		{clavePista3, filepath.Join("CD2", "01.mp3"), 2, 1, "Tres", "Pop"},
	}
	var delPlex []plexed.Pista
	for _, p := range pistas {
		fichero := filepath.Join(carpeta, p.relativo)
		if err := os.MkdirAll(filepath.Dir(fichero), 0o755); err != nil {
			e.t.Fatal(err)
		}
		contenido := flacMinimo()
		if filepath.Ext(fichero) == ".mp3" {
			contenido = mp3Minimo()
		}
		if err := os.WriteFile(fichero, contenido, 0o644); err != nil {
			e.t.Fatal(err)
		}
		titulo, artista, disco, artistaDisco, genero := p.titulo, "Artista", "Titulo", "Artista", p.genero
		anio, numeroDisco, numeroPista := 1979, p.disco, p.numero
		if err := etiquetas.Escribir(fichero, etiquetas.Cambios{
			Titulo: &titulo, Artista: &artista, Disco: &disco, ArtistaDisco: &artistaDisco,
			Genero: &genero, Anio: &anio, NumeroDisco: &numeroDisco, NumeroPista: &numeroPista,
		}); err != nil {
			e.t.Fatalf("no se pudieron escribir las etiquetas de prueba: %v", err)
		}
		delPlex = append(delPlex, plexed.Pista{
			Clave: p.clave, Titulo: p.titulo, Artista: "Artista", Disco: p.disco, Numero: p.numero, Fichero: fichero,
		})
	}
	e.plex.discos[claveDisco] = plexed.Disco{
		Clave: claveDisco, Seccion: 1, Titulo: "Titulo", Artista: "Artista", ClaveArtista: claveArtista,
		Anio: 1979, Generos: []string{"Rock"},
	}
	e.plex.pistas[claveDisco] = delPlex
	return carpeta
}

// etiquetasDe lee las etiquetas de un fichero o falla.
func (e *entorno) etiquetasDe(fichero string) etiquetas.Etiquetas {
	e.t.Helper()
	et, err := etiquetas.Leer(fichero)
	if err != nil {
		e.t.Fatalf("no se pudieron leer las etiquetas de %s: %v", fichero, err)
	}
	return et
}

// existe dice si la ruta existe.
func existe(ruta string) bool {
	_, err := os.Stat(ruta)
	return err == nil
}

// momento es un reloj fijo para las pruebas del registro.
func momento(desplazamiento time.Duration) time.Time {
	return time.Now().Add(desplazamiento)
}

// pistaPlexDe arma una pista del Plex falso.
func pistaPlexDe(clave int64, fichero, titulo string, disco, numero int) plexed.Pista {
	return plexed.Pista{Clave: clave, Titulo: titulo, Artista: "Artista", Disco: disco, Numero: numero, Fichero: fichero}
}
