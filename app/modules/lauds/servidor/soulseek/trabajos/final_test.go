package trabajos

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/ajustes"
	"lauds/modules/lauds/servidor/edicion/etiquetas"
	"lauds/modules/lauds/servidor/modelo"
	"lauds/modules/lauds/servidor/musicbrainz"
	"lauds/modules/lauds/servidor/soulseek/procesado"
)

var ctxPrueba = context.Background()

// escribir crea un fichero (y sus carpetas) con ese contenido.
func escribir(t *testing.T, ruta, contenido string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(ruta), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ruta, []byte(contenido), 0o644); err != nil {
		t.Fatal(err)
	}
}

// registroFinal arma un trabajo ya movido a biblioteca/Disco con esos ficheros de audio.
func (e *entorno) registroFinal(rgmbid string, nombres ...string) *registro {
	e.t.Helper()
	final := filepath.Join(e.biblioteca, "Disco")
	for _, n := range nombres {
		escribir(e.t, filepath.Join(final, filepath.FromSlash(n)), "fLaC"+strings.Repeat("x", 20))
	}
	return &registro{
		Trabajo: Trabajo{
			ID: "id1", RGMBID: rgmbid, Destino: e.biblioteca, NombreCarpeta: "Disco",
			RutaFinal: final, Estado: Moviendo, Intento: 1,
		},
		Servidor: servidorPrueba,
	}
}

// discoMB devuelve un disco de MusicBrainz con n pistas «T 1»…
func discoMB(n int) musicbrainz.DiscoMB {
	d := musicbrainz.DiscoMB{
		DiscoResumen: musicbrainz.DiscoResumen{RGMBID: "rg-1", Titulo: "Disco MB", Artista: "Artista MB", Anio: 1999},
		MBIDEdicion:  "ed", MBIDArtistaDisco: "aa",
	}
	for i := 1; i <= n; i++ {
		d.Pistas = append(d.Pistas, musicbrainz.PistaMB{
			Disco: 1, Numero: i, Titulo: fmt.Sprintf("T %d", i), Artista: "Art",
			MBIDGrabacion: fmt.Sprintf("rec%d", i), MBIDPista: fmt.Sprintf("pis%d", i),
		})
	}
	return d
}

func TestComprobarFichero(t *testing.T) {
	dir := t.TempDir()
	cabecera := func(nombre, contenido string) ficheroLista {
		ruta := filepath.Join(dir, nombre)
		escribir(t, ruta, contenido+strings.Repeat("\x00", 16))
		return ficheroLista{RutaLocal: ruta, Tamano: int64(len(contenido) + 16)}
	}
	casos := []struct {
		nombre, contenido, quiero string
	}{
		{"a.flac", "fLaC", ""},
		{"b.flac", "ID3\x04", ""},
		{"c.flac", "RIFF", "c.flac no es un FLAC válido"},
		{"d.mp3", "ID3\x03", ""},
		{"e.mp3", "\xFF\xFB\x90\x00", ""},
		{"f.mp3", "OggS", "f.mp3 no es un MP3 válido"},
		{"g.ogg", "OggS", ""},
		{"h.opus", "fLaC", "h.opus no es un OPUS válido"},
		{"i.wav", "RIFF", ""},
		{"j.m4a", "\x00\x00\x00\x18ftyp", ""},
		{"k.m4a", "RIFFRIFFRIFF", "k.m4a no es un M4A válido"},
		{"cover.jpg", "sin cabecera", ""},
		{"info.log", "texto", ""},
	}
	for _, c := range casos {
		if got := comprobarFichero(cabecera(c.nombre, c.contenido)); got != c.quiero {
			t.Errorf("%s: %q, quiero %q", c.nombre, got, c.quiero)
		}
	}
	f := cabecera("z.flac", "fLaC")
	f.Tamano += 5
	if got := comprobarFichero(f); !strings.Contains(got, "z.flac mide 20 bytes y se anunciaron 25") {
		t.Errorf("tamaño distinto: %q", got)
	}
	f.Tamano = -1
	if got := comprobarFichero(f); got != "" {
		t.Errorf("tamaño desconocido no se comprueba: %q", got)
	}
	if got := comprobarFichero(ficheroLista{RutaLocal: filepath.Join(dir, "no.flac"), Tamano: 1}); got == "" {
		t.Error("un fichero ausente debe rechazarse")
	}
}

func TestNombreLibre(t *testing.T) {
	dir := t.TempDir()
	got, err := nombreLibre(dir, "Disco")
	if err != nil || got != filepath.Join(dir, "Disco") {
		t.Fatalf("libre: %q, %v", got, err)
	}
	os.Mkdir(filepath.Join(dir, "Disco"), 0o755)
	if got, _ = nombreLibre(dir, "Disco"); got != filepath.Join(dir, "Disco (2)") {
		t.Fatalf("segundo: %q", got)
	}
	os.Mkdir(filepath.Join(dir, "Disco (2)"), 0o755)
	if got, _ = nombreLibre(dir, "Disco"); got != filepath.Join(dir, "Disco (3)") {
		t.Fatalf("tercero: %q", got)
	}
	for n := 3; n <= 99; n++ {
		os.Mkdir(filepath.Join(dir, fmt.Sprintf("Disco (%d)", n)), 0o755)
	}
	if _, err = nombreLibre(dir, "Disco"); err == nil || !strings.Contains(err.Error(), "demasiadas carpetas") {
		t.Fatalf("agotado: %v", err)
	}
}

// trabajoSinMover deja un trabajo con ficheros en su carpeta de descargas.
func (e *entorno) trabajoSinMover() *registro {
	e.t.Helper()
	origen := filepath.Join(e.descargas, "id1")
	escribir(e.t, filepath.Join(origen, "01.flac"), "fLaC uno")
	escribir(e.t, filepath.Join(origen, "CD2", "02.flac"), "fLaC dos")
	return &registro{
		Trabajo:          Trabajo{ID: "id1", Destino: e.biblioteca, NombreCarpeta: "Disco"},
		CarpetaDescargas: e.descargas,
	}
}

func TestMoverConRenameYNombreRepetido(t *testing.T) {
	e := nuevoEntorno(t, nil)
	os.Mkdir(filepath.Join(e.biblioteca, "Disco"), 0o755)
	os.Mkdir(filepath.Join(e.biblioteca, "Disco (2)"), 0o755)
	r := e.trabajoSinMover()
	if err := e.g.mover(ctxPrueba, r); err != nil {
		t.Fatal(err)
	}
	quiero := filepath.Join(e.biblioteca, "Disco (3)")
	if r.Trabajo.RutaFinal != quiero {
		t.Fatalf("RutaFinal = %q, quiero %q", r.Trabajo.RutaFinal, quiero)
	}
	if b, err := os.ReadFile(filepath.Join(quiero, "CD2", "02.flac")); err != nil || string(b) != "fLaC dos" {
		t.Fatalf("contenido movido: %q, %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(e.descargas, "id1")); !os.IsNotExist(err) {
		t.Fatal("la carpeta del trabajo debía desaparecer")
	}
}

func TestMoverCopiandoEntreVolumenes(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.g.renombrar = func(de, a string) error {
		return &os.LinkError{Op: "rename", Old: de, New: a, Err: errCruce}
	}
	r := e.trabajoSinMover()
	if err := e.g.mover(ctxPrueba, r); err != nil {
		t.Fatal(err)
	}
	final := filepath.Join(e.biblioteca, "Disco")
	if r.Trabajo.RutaFinal != final {
		t.Fatalf("RutaFinal = %q", r.Trabajo.RutaFinal)
	}
	if b, _ := os.ReadFile(filepath.Join(final, "01.flac")); string(b) != "fLaC uno" {
		t.Fatalf("contenido copiado: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(final, "CD2", "02.flac")); string(b) != "fLaC dos" {
		t.Fatalf("contenido copiado en subcarpeta: %q", b)
	}
	if _, err := os.Stat(filepath.Join(e.descargas, "id1")); !os.IsNotExist(err) {
		t.Fatal("el origen debía borrarse tras copiar")
	}
}

// TestMoverRechazaDestinoFueraDeLasCarpetas cubre que reanudar un movimiento
// revalida el destino guardado con las carpetas de música del momento.
func TestMoverRechazaDestinoFueraDeLasCarpetas(t *testing.T) {
	e := nuevoEntorno(t, nil)
	fuera := filepath.Join(filepath.Dir(e.biblioteca), "fuera")
	if err := os.MkdirAll(fuera, 0o755); err != nil {
		t.Fatal(err)
	}
	r := e.trabajoSinMover()
	r.Trabajo.Destino = fuera
	if err := e.g.mover(ctxPrueba, r); err == nil || !strings.Contains(err.Error(), "no está en tus carpetas de música") {
		t.Fatalf("mover a un destino fuera = %v", err)
	}
	if _, err := os.Stat(filepath.Join(e.descargas, "id1")); err != nil {
		t.Fatal("el origen no debía moverse")
	}
}

func TestMoverFallosDeDestino(t *testing.T) {
	e := nuevoEntorno(t, nil)
	r := e.trabajoSinMover()
	r.Trabajo.Destino = filepath.Join(e.biblioteca, "no-existe")
	if err := e.g.mover(ctxPrueba, r); err == nil || !strings.Contains(err.Error(), "La carpeta de destino ya no existe") {
		t.Fatalf("destino ausente: %v", err)
	}
	r.Trabajo.Destino = e.biblioteca
	e.g.renombrar = func(de, a string) error { return errors.New("denegado") }
	if err := e.g.mover(ctxPrueba, r); err == nil || !strings.Contains(err.Error(), "No se pudo mover el disco a") {
		t.Fatalf("rename imposible: %v", err)
	}
}

func TestEtiquetarEnElOrdenDelDisco(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.mb.disco = discoMB(3)
	r := e.registroFinal("rg-1", "10 c.flac", "01 a.flac", "02 b.flac", "cover.jpg")
	if err := e.g.etiquetar(ctxPrueba, r); err != nil {
		t.Fatal(err)
	}
	if len(e.et.escrituras) != 3 {
		t.Fatalf("escrituras = %+v", e.et.escrituras)
	}
	for i, nombre := range []string{"01 a.flac", "02 b.flac", "10 c.flac"} {
		w := e.et.escrituras[i]
		titulo := fmt.Sprintf("T %d", i+1)
		if w.nombre != nombre || *w.c.NumeroPista != i+1 || *w.c.Titulo != titulo || *w.c.NumeroDisco != 1 {
			t.Errorf("escritura %d = %s %+v", i, w.nombre, w.c)
		}
		if *w.c.Disco != "Disco MB" || *w.c.ArtistaDisco != "Artista MB" || *w.c.Anio != 1999 ||
			*w.c.MBIDGrupo != "rg-1" || *w.c.MBIDEdicion != "ed" || *w.c.MBIDArtistaDisco != "aa" ||
			*w.c.MBIDGrabacion != fmt.Sprintf("rec%d", i+1) || *w.c.MBIDPista != fmt.Sprintf("pis%d", i+1) ||
			*w.c.Compilacion {
			t.Errorf("escritura %d con campos erróneos: %+v", i, w.c)
		}
	}
	if r.Trabajo.Estado != Etiquetando {
		t.Fatalf("estado = %s", r.Trabajo.Estado)
	}
}

// cambiosDe marca el recopilatorio y pone «Various Artists» (tarea 42).
func TestCambiosDe(t *testing.T) {
	v := registro{Trabajo: Trabajo{RGMBID: "rg-1"}}
	p := musicbrainz.PistaMB{Disco: 1, Numero: 1, Titulo: "T", Artista: "Art"}
	casos := []struct {
		nombre        string
		artista       string
		mbid          string
		quieroArtista string
		quieroComp    bool
	}{
		{"disco normal", "Artista MB", "aa", "Artista MB", false},
		{"artista VA por nombre", "Various Artists", "aa", "Various Artists", true},
		{"artista VA por alias", "Varios", "", "Various Artists", true},
		{"MBID de VA con otro nombre (tarea 44)", "James Holden", etiquetas.MBIDVariosArtistas, "Various Artists", true},
	}
	for _, c := range casos {
		d := musicbrainz.DiscoMB{
			DiscoResumen: musicbrainz.DiscoResumen{Titulo: "Disco", Artista: c.artista, Anio: 2001},
			MBIDEdicion:  "ed", MBIDArtistaDisco: c.mbid,
		}
		got := cambiosDe(v, d, p)
		if *got.ArtistaDisco != c.quieroArtista || *got.Compilacion != c.quieroComp {
			t.Errorf("%s: ArtistaDisco=%q Compilacion=%v", c.nombre, *got.ArtistaDisco, *got.Compilacion)
		}
	}
}

// discoMBVarios es un disco de MusicBrainz de varios artistas.
func discoMBVarios(n int) musicbrainz.DiscoMB {
	d := discoMB(n)
	d.Artista = procesado.ArtistaVarios
	d.MBIDArtistaDisco = etiquetas.MBIDVariosArtistas
	return d
}

func TestEtiquetarRecopilatorio(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.mb.disco = discoMBVarios(2)
	r := e.registroFinal("rg-1", "01 - Uno - Canción Uno.flac", "02 - Dos - Canción Dos.flac")
	if err := e.g.etiquetar(ctxPrueba, r); err != nil {
		t.Fatal(err)
	}
	if len(e.et.escrituras) != 2 {
		t.Fatalf("escrituras = %+v", e.et.escrituras)
	}
	for _, w := range e.et.escrituras {
		if *w.c.ArtistaDisco != procesado.ArtistaVarios || !*w.c.Compilacion ||
			*w.c.MBIDArtistaDisco != etiquetas.MBIDVariosArtistas {
			t.Errorf("escritura %s = %+v", w.nombre, w.c)
		}
	}
}

func TestEtiquetarUsaElNumeroDeLaEtiquetaSiLaHay(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.mb.disco = discoMB(2)
	e.et.leidas["x.flac"] = etiquetas.Etiquetas{NumeroPista: 2}
	e.et.leidas["y.flac"] = etiquetas.Etiquetas{NumeroPista: 1}
	r := e.registroFinal("rg-1", "x.flac", "y.flac")
	if err := e.g.etiquetar(ctxPrueba, r); err != nil {
		t.Fatal(err)
	}
	if e.et.escrituras[0].nombre != "y.flac" || e.et.escrituras[1].nombre != "x.flac" {
		t.Fatalf("orden = %+v", e.et.escrituras)
	}
}

func TestEtiquetarNoTocaNadaSiNoCasa(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.mb.disco = discoMB(4)
	r := e.registroFinal("rg-1", "01 a.flac", "02 b.flac", "10 c.flac")
	if err := e.g.etiquetar(ctxPrueba, r); err != nil || len(e.et.escrituras) != 0 {
		t.Fatalf("err=%v escrituras=%+v", err, e.et.escrituras)
	}
}

func TestEtiquetarDesactivadoOSinRGMBID(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.mb.disco = discoMB(1)
	e.mb.portada, e.mb.mime = []byte("jpg"), "image/jpeg"
	e.ajustes(func(a *ajustes.Ajustes) { a.SoulseekEtiquetar = false })
	r := e.registroFinal("rg-1", "01 a.flac")
	if err := e.g.etiquetar(ctxPrueba, r); err != nil || len(e.et.escrituras) != 0 {
		t.Fatalf("etiquetar desactivado: err=%v %+v", err, e.et.escrituras)
	}
	if _, err := os.Stat(filepath.Join(r.Trabajo.RutaFinal, "cover.jpg")); err != nil {
		t.Fatalf("la carátula se pone aunque no se etiquete: %v", err)
	}

	e2 := nuevoEntorno(t, nil)
	e2.mb.disco = discoMB(1)
	r2 := e2.registroFinal("", "01 a.flac")
	if err := e2.g.etiquetar(ctxPrueba, r2); err != nil || len(e2.et.escrituras) != 0 || e2.mb.numPortadas() != 0 {
		t.Fatalf("sin RGMBID: err=%v %+v portadas=%d", err, e2.et.escrituras, e2.mb.numPortadas())
	}
}

func TestEtiquetarFalloDeEscrituraEsDelTrabajo(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.mb.disco = discoMB(1)
	e.et.errEscribir = errors.New("disco de solo lectura")
	r := e.registroFinal("rg-1", "01 a.flac")
	err := e.g.etiquetar(ctxPrueba, r)
	if err == nil || !strings.Contains(err.Error(), "No se pudo etiquetar 01 a.flac") {
		t.Fatalf("err = %v", err)
	}
}

func TestEtiquetarSinMusicBrainzSigueConLaCaratula(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.mb.errDisco = errors.New("sin red")
	e.mb.portada, e.mb.mime = []byte("png"), "image/png"
	r := e.registroFinal("rg-1", "01 a.flac")
	if err := e.g.etiquetar(ctxPrueba, r); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(r.Trabajo.RutaFinal, "cover.png")); err != nil || string(b) != "png" {
		t.Fatalf("cover.png: %q, %v", b, err)
	}
}

func TestCaratula(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.mb.disco = discoMB(1)
	e.mb.portada, e.mb.mime = []byte("bytes-de-portada"), "image/jpeg"
	r := e.registroFinal("rg-1", "01 a.flac")
	if err := e.g.etiquetar(ctxPrueba, r); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(r.Trabajo.RutaFinal, "cover.jpg")); err != nil || string(b) != "bytes-de-portada" {
		t.Fatalf("cover.jpg: %q, %v", b, err)
	}
	if len(e.mb.pedidasPort) != 1 || e.mb.pedidasPort[0] != 1200 {
		t.Fatalf("tamaños pedidos: %v", e.mb.pedidasPort)
	}
}

func TestCaratulaNoSePideSiYaHayImagen(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.mb.disco = discoMB(1)
	r := e.registroFinal("rg-1", "01 a.flac")
	escribir(t, filepath.Join(r.Trabajo.RutaFinal, "folder.jpg"), "x")
	if err := e.g.etiquetar(ctxPrueba, r); err != nil || e.mb.numPortadas() != 0 {
		t.Fatalf("err=%v portadas=%d", err, e.mb.numPortadas())
	}

	e2 := nuevoEntorno(t, nil)
	e2.mb.disco = discoMB(1)
	e2.et.leidas["01 a.flac"] = etiquetas.Etiquetas{Caratula: true}
	r2 := e2.registroFinal("rg-1", "01 a.flac")
	if err := e2.g.etiquetar(ctxPrueba, r2); err != nil || e2.mb.numPortadas() != 0 {
		t.Fatalf("carátula incrustada: err=%v portadas=%d", err, e2.mb.numPortadas())
	}
}

func TestCaratulaSinPortadaNoFalla(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.mb.disco = discoMB(1)
	e.mb.errPortada = musicbrainz.ErrSinPortada
	r := e.registroFinal("rg-1", "01 a.flac")
	if err := e.g.etiquetar(ctxPrueba, r); err != nil {
		t.Fatalf("ErrSinPortada no debe fallar el trabajo: %v", err)
	}
	if _, err := os.Stat(filepath.Join(r.Trabajo.RutaFinal, "cover.jpg")); !os.IsNotExist(err) {
		t.Fatal("no debía crearse cover.jpg")
	}
}

func pistaEn(fichero string, clave int64) modelo.Pista {
	return modelo.Pista{Fichero: filepath.ToSlash(fichero), ClaveAlbum: clave}
}

func TestEscanearEsperaAlIndiceYGuardaLaClave(t *testing.T) {
	e := nuevoEntorno(t, nil)
	r := e.registroFinal("", "01 a.flac")
	final := r.Trabajo.RutaFinal
	e.ix.pistas = func(n int) []modelo.Pista {
		if n < 2 {
			return []modelo.Pista{pistaEn(final+" (2)/x.flac", 5)} // otra carpeta con prefijo parecido
		}
		return []modelo.Pista{pistaEn(final+" (2)/x.flac", 5), pistaEn(final+"/01 a.flac", 42)}
	}
	if err := e.g.escanear(ctxPrueba, r); err != nil {
		t.Fatal(err)
	}
	if r.Trabajo.ClaveDisco != 42 || e.ix.numReconstruidas() != 2 {
		t.Fatalf("clave=%d reconstrucciones=%d", r.Trabajo.ClaveDisco, e.ix.numReconstruidas())
	}
	if len(e.px.escaneos) != 1 || e.px.escaneos[0] != (escaneo{7, e.biblioteca}) {
		t.Fatalf("escaneos = %+v", e.px.escaneos)
	}
}

func TestEscanearAgotaElTopeSinClave(t *testing.T) {
	e := nuevoEntorno(t, nil)
	r := e.registroFinal("", "01 a.flac")
	e.ix.pistas = func(int) []modelo.Pista { return nil }
	e.ix.alReconstruir = func() { e.reloj.Avanzar(TopeIndice / 2) }
	if err := e.g.escanear(ctxPrueba, r); err != nil {
		t.Fatal(err)
	}
	if r.Trabajo.ClaveDisco != 0 || e.ix.numReconstruidas() != 2 {
		t.Fatalf("clave=%d reconstrucciones=%d", r.Trabajo.ClaveDisco, e.ix.numReconstruidas())
	}
}

func TestEscanearErrores(t *testing.T) {
	e := nuevoEntorno(t, nil)
	r := e.registroFinal("", "01 a.flac")
	e.px.errSecc = errors.New("Plex no responde")
	if err := e.g.escanear(ctxPrueba, r); err == nil || err.Error() != "Plex no responde" {
		t.Fatalf("error de Plex: %v", err)
	}
	e.px.errSecc = nil
	e.px.secciones = nil
	if err := e.g.escanear(ctxPrueba, r); err == nil || !strings.Contains(err.Error(), "no está en ninguna sección de música de Plex") {
		t.Fatalf("sin sección: %v", err)
	}
	e.px.secciones = nuevoEntorno(t, nil).px.secciones
	e.px.secciones[0].Ubicaciones = []string{e.biblioteca}
	e.ix.errReconstruir = errors.New("índice roto")
	if err := e.g.escanear(ctxPrueba, r); err == nil || err.Error() != "índice roto" {
		t.Fatalf("error del índice: %v", err)
	}
}

// TestRefrescoDeCaratula comprueba que, tras el escaneo, el refresco aplazado
// vuelve a reconstruir el índice para recoger la portada que Plex pudo pegar
// más tarde (tarea 53).
func TestRefrescoDeCaratula(t *testing.T) {
	e := nuevoEntorno(t, func(o *Opciones) { o.RefrescoCaratula = 20 * time.Millisecond })
	e.arrancar()
	r := e.registroFinal("", "01 a.flac")
	if err := e.g.escanear(ctxPrueba, r); err != nil {
		t.Fatal(err)
	}
	if n := e.ix.numReconstruidas(); n != 1 {
		t.Fatalf("reconstrucciones tras escanear = %d, quiero 1", n)
	}
	esperar(t, "el refresco aplazado reconstruye el índice", func() bool {
		return e.ix.numReconstruidas() >= 2
	})
}

// TestRefrescoDeCaratulaUnaPorSeccion dice que dos discos de la misma sección
// comparten el refresco pendiente: no se acumulan reconstrucciones.
func TestRefrescoDeCaratulaUnaPorSeccion(t *testing.T) {
	e := nuevoEntorno(t, func(o *Opciones) { o.RefrescoCaratula = 200 * time.Millisecond })
	e.arrancar()
	for _, id := range []string{"id1", "id2"} {
		r := e.registroFinal("", "01 a.flac")
		r.Trabajo.ID = id
		if err := e.g.escanear(ctxPrueba, r); err != nil {
			t.Fatal(err)
		}
	}
	if n := e.ix.numReconstruidas(); n != 2 {
		t.Fatalf("reconstrucciones tras dos escaneos = %d, quiero 2", n)
	}
	esperar(t, "solo un refresco aplazado", func() bool { return e.ix.numReconstruidas() == 3 })
	time.Sleep(80 * time.Millisecond)
	if n := e.ix.numReconstruidas(); n != 3 {
		t.Fatalf("reconstrucciones = %d, quiero 3 (una sola tanda)", n)
	}
}

// TestDetenerCancelaElRefrescoDeCaratula dice que Detener para los temporizadores:
// no queda ninguna reconstrucción aplazada corriendo.
func TestDetenerCancelaElRefrescoDeCaratula(t *testing.T) {
	e := nuevoEntorno(t, func(o *Opciones) { o.RefrescoCaratula = 60 * time.Millisecond })
	e.arrancar()
	r := e.registroFinal("", "01 a.flac")
	if err := e.g.escanear(ctxPrueba, r); err != nil {
		t.Fatal(err)
	}
	e.g.Detener()
	time.Sleep(120 * time.Millisecond)
	if n := e.ix.numReconstruidas(); n != 1 {
		t.Fatalf("reconstrucciones = %d, quiero 1: Detener no paró el refresco", n)
	}
}

func TestErrorDePlexHaceFallidoElTrabajo(t *testing.T) {
	e := nuevoEntorno(t, nil)
	e.desc.autocompletar = true
	e.px.fijarError(errors.New("Plex no responde"))
	tr := e.crear(e.peticion(fuente("u", `u\D`, 100, "01.flac")))
	e.arrancar()
	fin := e.esperarEstado(tr.ID, Fallido)
	if fin.Error != "Plex no responde" || fin.RutaFinal == "" {
		t.Fatalf("trabajo = %+v", fin)
	}
}
