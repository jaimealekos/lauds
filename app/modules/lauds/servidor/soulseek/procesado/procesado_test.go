package procesado

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"io"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/edicion/etiquetas"
	"lauds/modules/lauds/servidor/musicbrainz"
)

// lectorFalso devuelve etiquetas fijas por nombre de fichero.
type lectorFalso struct {
	etiquetas  map[string]Leida
	incrustada map[string][]byte
}

func (l lectorFalso) Leer(ruta string) (Leida, error) {
	if e, ok := l.etiquetas[filepath.Base(ruta)]; ok {
		return e, nil
	}
	return Leida{}, etiquetas.ErrFormatoNoSoportado
}

func (l lectorFalso) Incrustada(ruta string) ([]byte, string, error) {
	if d, ok := l.incrustada[filepath.Base(ruta)]; ok {
		return d, "image/png", nil
	}
	return nil, "", errSinImagen
}

// catalogoFalso es un MusicBrainz en memoria.
type catalogoFalso struct {
	ediciones []musicbrainz.EdicionMB
	edicion   musicbrainz.DiscoMB
	anio      int
	err       error
	busquedas int
}

func (c *catalogoFalso) BuscarEdiciones(context.Context, string, string) ([]musicbrainz.EdicionMB, error) {
	c.busquedas++
	return c.ediciones, c.err
}

func (c *catalogoFalso) Edicion(context.Context, string) (musicbrainz.DiscoMB, error) {
	return c.edicion, c.err
}

func (c *catalogoFalso) Disco(context.Context, string) (musicbrainz.DiscoMB, error) {
	var d musicbrainz.DiscoMB
	d.Anio = c.anio
	return d, c.err
}

// portadasFalsas devuelve siempre la misma imagen.
type portadasFalsas struct {
	datos []byte
	err   error
}

func (p portadasFalsas) Portada(context.Context, string, int) ([]byte, string, error) {
	return p.datos, "image/png", p.err
}

func silenciarLog(t *testing.T) {
	t.Helper()
	anterior := log.Writer()
	log.SetOutput(io.Discard)
	t.Cleanup(func() { log.SetOutput(anterior) })
}

// carpetaCon crea ficheros vacíos (o con el contenido dado) en una carpeta temporal.
func carpetaCon(t *testing.T, ficheros ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, f := range ficheros {
		ruta := filepath.Join(dir, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(ruta), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(ruta, []byte("audio"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// imagenPNG da un PNG de lado x lado.
func imagenPNG(t *testing.T, lado int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, lado, lado))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func ponerImagen(t *testing.T, carpeta, nombre string, lado int) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(carpeta, nombre), imagenPNG(t, lado), 0o644); err != nil {
		t.Fatal(err)
	}
}

func opcionesFijas(l lectorFalso) Opciones {
	return Opciones{Lector: l, Ahora: func() time.Time { return time.Date(2026, 10, 13, 0, 0, 0, 0, time.UTC) }}
}

func proponer(t *testing.T, carpeta, nombre string, o Opciones) Propuesta {
	t.Helper()
	silenciarLog(t)
	p, err := Proponer(context.Background(), carpeta, nombre, o)
	if err != nil {
		t.Fatalf("Proponer: %v", err)
	}
	return p
}

func tieneAviso(p Propuesta, aviso string) bool {
	for _, a := range p.Avisos {
		if a == aviso {
			return true
		}
	}
	return false
}

func TestSinEtiquetasSaleDeLaCarpetaYLosNombres(t *testing.T) {
	dir := carpetaCon(t, "01 - Debaser.flac", "02 - Tame.flac", "10 - Gouge Away.flac")
	p := proponer(t, dir, "Pixies - 1989 - Doolittle [FLAC]", opcionesFijas(lectorFalso{}))
	if p.Artista != "Pixies" || p.Disco != "Doolittle" || p.Anio != "1989" {
		t.Errorf("artista/disco/año = %q/%q/%q", p.Artista, p.Disco, p.Anio)
	}
	titulos := []string{p.Pistas[0].Titulo, p.Pistas[1].Titulo, p.Pistas[2].Titulo}
	if !reflect.DeepEqual(titulos, []string{"Debaser", "Tame", "Gouge Away"}) {
		t.Errorf("títulos = %v", titulos)
	}
	if p.Pistas[2].Numero != 10 || p.Pistas[0].Disco != 1 || p.Pistas[0].Artista != "Pixies" {
		t.Errorf("pistas = %+v", p.Pistas)
	}
	if p.Caratula.Origen != OrigenNinguna || !tieneAviso(p, AvisoSinCaratula) {
		t.Errorf("carátula = %+v, avisos = %v", p.Caratula, p.Avisos)
	}
}

func TestSinNadaAvisaDeAnioYArtista(t *testing.T) {
	dir := carpetaCon(t, "01.flac")
	p := proponer(t, dir, "Disco raro", opcionesFijas(lectorFalso{}))
	if p.Artista != "" || p.Disco != "Disco raro" || p.Anio != "" {
		t.Errorf("propuesta = %+v", p)
	}
	for _, aviso := range []string{AvisoSinAnio, AvisoSinArtista, AvisoPistasSinTitulo, AvisoSinCaratula} {
		if !tieneAviso(p, aviso) {
			t.Errorf("falta el aviso %q en %v", aviso, p.Avisos)
		}
	}
}

func TestMayoriaDeAlbumArtistYAlbum(t *testing.T) {
	dir := carpetaCon(t, "a.flac", "b.flac", "c.flac")
	l := lectorFalso{etiquetas: map[string]Leida{
		"a.flac": {Etiquetas: etiquetas.Etiquetas{ArtistaDisco: "Pixies", Artista: "Pixies", Disco: "Doolittle", NumeroPista: 1, Titulo: "Debaser"}},
		"b.flac": {Etiquetas: etiquetas.Etiquetas{ArtistaDisco: "pixies", Artista: "Pixies feat. X", Disco: "Doolittle", NumeroPista: 2, Titulo: "Tame"}},
		"c.flac": {Etiquetas: etiquetas.Etiquetas{ArtistaDisco: "Otro", Artista: "Pixies", Disco: "Dolittle", NumeroPista: 3, Titulo: "Wave of Mutilation"}},
	}}
	p := proponer(t, dir, "x", opcionesFijas(l))
	if p.Artista != "Pixies" || p.Disco != "Doolittle" {
		t.Errorf("artista/disco = %q/%q", p.Artista, p.Disco)
	}
	if p.Pistas[1].Artista != "Pixies feat. X" || p.Pistas[1].Titulo != "Tame" {
		t.Errorf("pista 2 = %+v", p.Pistas[1])
	}
	if tieneAviso(p, AvisoVariosArtistas) {
		t.Errorf("no es un disco de varios artistas: %v", p.Avisos)
	}
}

func TestVariosArtistasSinAlbumArtist(t *testing.T) {
	dir := carpetaCon(t, "a.flac", "b.flac", "c.flac")
	l := lectorFalso{etiquetas: map[string]Leida{
		"a.flac": {Etiquetas: etiquetas.Etiquetas{Artista: "Uno"}},
		"b.flac": {Etiquetas: etiquetas.Etiquetas{Artista: "Dos"}},
		"c.flac": {Etiquetas: etiquetas.Etiquetas{Artista: "Tres"}},
	}}
	p := proponer(t, dir, "Recopilatorio", opcionesFijas(l))
	if p.Artista != ArtistaVarios || !tieneAviso(p, AvisoVariosArtistas) {
		t.Errorf("artista = %q, avisos = %v", p.Artista, p.Avisos)
	}
	if p.Pistas[0].Artista != "Uno" {
		t.Errorf("el artista de la pista se pierde: %+v", p.Pistas[0])
	}
}

func TestMayoriaDeArtistSinAlbumArtist(t *testing.T) {
	dir := carpetaCon(t, "a.flac", "b.flac", "c.flac")
	l := lectorFalso{etiquetas: map[string]Leida{
		"a.flac": {Etiquetas: etiquetas.Etiquetas{Artista: "Pixies"}},
		"b.flac": {Etiquetas: etiquetas.Etiquetas{Artista: "Pixies"}},
		"c.flac": {Etiquetas: etiquetas.Etiquetas{Artista: "Invitado"}},
	}}
	if p := proponer(t, dir, "x", opcionesFijas(l)); p.Artista != "Pixies" {
		t.Errorf("artista = %q, se esperaba la mayoría", p.Artista)
	}
}

func TestAnioMasAntiguoPlausible(t *testing.T) {
	dir := carpetaCon(t, "a.flac", "b.flac")
	l := lectorFalso{etiquetas: map[string]Leida{
		"a.flac": {Etiquetas: etiquetas.Etiquetas{Anio: 1995}, AnioOriginal: 1989},
		"b.flac": {Etiquetas: etiquetas.Etiquetas{Anio: 1850}},
	}}
	p := proponer(t, dir, "Artista - Disco (2005)", opcionesFijas(l))
	if p.Anio != "1989" {
		t.Errorf("año = %q, se esperaba el original 1989 (1850 no es plausible)", p.Anio)
	}
}

func TestAnioFuturoLejanoNoVale(t *testing.T) {
	dir := carpetaCon(t, "a.flac")
	l := lectorFalso{etiquetas: map[string]Leida{"a.flac": {Etiquetas: etiquetas.Etiquetas{Anio: 2099}}}}
	if p := proponer(t, dir, "x", opcionesFijas(l)); p.Anio != "" || !tieneAviso(p, AvisoSinAnio) {
		t.Errorf("año = %q, avisos = %v", p.Anio, p.Avisos)
	}
	l = lectorFalso{etiquetas: map[string]Leida{"a.flac": {Etiquetas: etiquetas.Etiquetas{Anio: 2027}}}}
	if p := proponer(t, dir, "x", opcionesFijas(l)); p.Anio != "2027" {
		t.Errorf("el año siguiente al actual sí vale: %q", p.Anio)
	}
}

func TestDiscosEnSubcarpetas(t *testing.T) {
	dir := carpetaCon(t, "CD2/01 - Tres.flac", "CD1/02 - Dos.flac", "CD1/01 - Uno.flac")
	p := proponer(t, dir, "A - B", opcionesFijas(lectorFalso{}))
	rutas := []string{p.Pistas[0].Ruta, p.Pistas[1].Ruta, p.Pistas[2].Ruta}
	if !reflect.DeepEqual(rutas, []string{"CD1/01 - Uno.flac", "CD1/02 - Dos.flac", "CD2/01 - Tres.flac"}) {
		t.Errorf("orden = %v", rutas)
	}
	if p.Pistas[2].Disco != 2 || p.Pistas[0].Disco != 1 {
		t.Errorf("discos = %+v", p.Pistas)
	}
	if tieneAviso(p, AvisoFaltanDiscos) {
		t.Errorf("CD1 y CD2 no tienen huecos: %v", p.Avisos)
	}
}

func TestFaltanDiscos(t *testing.T) {
	dir := carpetaCon(t, "CD1/01.flac", "CD3/01.flac")
	p := proponer(t, dir, "A - B", opcionesFijas(lectorFalso{}))
	if !tieneAviso(p, AvisoFaltanDiscos) {
		t.Errorf("avisos = %v, falta faltan-discos", p.Avisos)
	}
}

func TestPistasSinNumeroSeNumeranPorPosicion(t *testing.T) {
	dir := carpetaCon(t, "alfa.flac", "beta.flac")
	p := proponer(t, dir, "A - B", opcionesFijas(lectorFalso{}))
	if p.Pistas[0].Numero != 1 || p.Pistas[1].Numero != 2 || p.Pistas[1].Titulo != "beta" {
		t.Errorf("pistas = %+v", p.Pistas)
	}
}

func TestCaratulaPorNombreYTamano(t *testing.T) {
	dir := carpetaCon(t, "01.flac")
	ponerImagen(t, dir, "back.png", 1200)
	ponerImagen(t, dir, "scan.png", 900)
	ponerImagen(t, dir, "front.png", 600)
	p := proponer(t, dir, "A - B", opcionesFijas(lectorFalso{}))
	if p.Caratula.Origen != OrigenCarpeta || p.Caratula.Ruta != "front.png" || p.Caratula.Ancho != 600 {
		t.Errorf("carátula = %+v, debía ganar front por el nombre", p.Caratula)
	}
	if tieneAviso(p, AvisoCaratulaPequena) || tieneAviso(p, AvisoSinCaratula) {
		t.Errorf("avisos = %v", p.Avisos)
	}
	if datos, mime, ok := p.Imagen(); !ok || len(datos) == 0 || mime != "image/png" {
		t.Errorf("Imagen() = %d bytes, %q, %v", len(datos), mime, ok)
	}
}

func TestCaratulaMismoNombreGanaLaMasGrande(t *testing.T) {
	dir := carpetaCon(t, "01.flac", "CD1/02.flac")
	ponerImagen(t, dir, "cover.png", 300)
	ponerImagen(t, dir, "folder.png", 700)
	if p := proponer(t, dir, "A - B", opcionesFijas(lectorFalso{})); p.Caratula.Ruta != "folder.png" {
		t.Errorf("carátula = %+v", p.Caratula)
	}
}

func TestSoloImagenesMalasNoHayCaratula(t *testing.T) {
	dir := carpetaCon(t, "01.flac")
	ponerImagen(t, dir, "back.png", 1200)
	ponerImagen(t, dir, "CD1.png", 1200)
	if p := proponer(t, dir, "A - B", opcionesFijas(lectorFalso{})); p.Caratula.Origen != OrigenNinguna {
		t.Errorf("carátula = %+v, back y cd restan", p.Caratula)
	}
}

func TestCaratulaIncrustadaYPequena(t *testing.T) {
	dir := carpetaCon(t, "01.flac")
	l := lectorFalso{incrustada: map[string][]byte{"01.flac": imagenPNG(t, 300)}}
	p := proponer(t, dir, "A - B", opcionesFijas(l))
	if p.Caratula.Origen != OrigenIncrustada || p.Caratula.Alto != 300 || !tieneAviso(p, AvisoCaratulaPequena) {
		t.Errorf("carátula = %+v, avisos = %v", p.Caratula, p.Avisos)
	}
}

func TestCaratulaLocalTienePrioridadSobreLaIncrustada(t *testing.T) {
	dir := carpetaCon(t, "01.flac")
	ponerImagen(t, dir, "cover.png", 520)
	l := lectorFalso{incrustada: map[string][]byte{"01.flac": imagenPNG(t, 1000)}}
	if p := proponer(t, dir, "A - B", opcionesFijas(l)); p.Caratula.Origen != OrigenCarpeta {
		t.Errorf("carátula = %+v", p.Caratula)
	}
}

func TestCaratulaPequenaSeSustituyePorLaDeCoverArt(t *testing.T) {
	dir := carpetaCon(t, "01.flac")
	ponerImagen(t, dir, "cover.png", 200)
	o := opcionesFijas(lectorFalso{})
	o.Portadas = portadasFalsas{datos: imagenPNG(t, 1200)}
	elegida := ElegirCaratula(context.Background(), dir, []string{"01.flac"}, "11111111-1111-1111-1111-111111111111", o)
	if elegida.Caratula.Origen != OrigenMusicBrainz || elegida.Caratula.Ancho != 1200 || elegida.Ext != "png" {
		t.Errorf("elegida = %+v", elegida.Caratula)
	}
	// Sin rgmbid se queda con la pequeña.
	if e := ElegirCaratula(context.Background(), dir, nil, "", o); e.Caratula.Origen != OrigenCarpeta {
		t.Errorf("sin rgmbid = %+v", e.Caratula)
	}
}

func TestCoverArtQueFallaDejaLaLocal(t *testing.T) {
	silenciarLog(t)
	dir := carpetaCon(t, "01.flac")
	ponerImagen(t, dir, "cover.png", 200)
	o := opcionesFijas(lectorFalso{})
	o.Portadas = portadasFalsas{err: errors.New("sin red")}
	if e := ElegirCaratula(context.Background(), dir, nil, "x", o); e.Caratula.Origen != OrigenCarpeta {
		t.Errorf("elegida = %+v", e.Caratula)
	}
}

func edicionFalsa(pistas int, titulos ...string) *catalogoFalso {
	c := &catalogoFalso{
		ediciones: []musicbrainz.EdicionMB{
			{MBID: "e1", RGMBID: "r0", Pistas: pistas + 3},
			{MBID: "e2", RGMBID: "r1", Pistas: pistas},
		},
		anio: 1989,
	}
	for i, titulo := range titulos {
		c.edicion.Pistas = append(c.edicion.Pistas, musicbrainz.PistaMB{Disco: 1, Numero: i + 1, Titulo: titulo})
	}
	return c
}

func TestMusicBrainzQueCasaDaIDAnioYTitulos(t *testing.T) {
	dir := carpetaCon(t, "01.flac", "02.flac")
	l := lectorFalso{etiquetas: map[string]Leida{
		"01.flac": {Etiquetas: etiquetas.Etiquetas{Titulo: "debaser", Artista: "Pixies", Disco: "Doolittle", Anio: 1990}},
		"02.flac": {Etiquetas: etiquetas.Etiquetas{Titulo: "tame", Artista: "Pixies", Disco: "Doolittle"}},
	}}
	o := opcionesFijas(l)
	o.Catalogo = edicionFalsa(2, "Debaser", "Tame")
	catalogo := o.Catalogo.(*catalogoFalso)
	catalogo.anio = 1989
	p := proponer(t, dir, "x", o)
	if p.RGMBID != "r1" || p.Anio != "1989" || p.Pistas[0].Titulo != "Debaser" || p.Pistas[1].Titulo != "Tame" {
		t.Errorf("propuesta = %+v", p)
	}
}

func TestMusicBrainzQueNoCasaDejaLasEtiquetas(t *testing.T) {
	dir := carpetaCon(t, "01.flac", "02.flac", "03.flac")
	l := lectorFalso{etiquetas: map[string]Leida{
		"01.flac": {Etiquetas: etiquetas.Etiquetas{Titulo: "uno", Artista: "A", Disco: "B", Anio: 2001}},
	}}
	o := opcionesFijas(l)
	o.Catalogo = edicionFalsa(2, "X", "Y")
	p := proponer(t, dir, "x", o)
	if p.RGMBID != "" || p.Anio != "2001" || p.Pistas[0].Titulo != "uno" {
		t.Errorf("propuesta = %+v", p)
	}
}

func TestMusicBrainzCaidoNoImpidePropuesta(t *testing.T) {
	dir := carpetaCon(t, "01.flac")
	o := opcionesFijas(lectorFalso{})
	o.Catalogo = &catalogoFalso{err: errors.New("sin red")}
	if p := proponer(t, dir, "Artista - Disco", o); p.Artista != "Artista" || p.RGMBID != "" {
		t.Errorf("propuesta = %+v", p)
	}
}

func TestSinCatalogoNoSeBusca(t *testing.T) {
	dir := carpetaCon(t, "01.flac")
	c := edicionFalsa(1, "X")
	con := opcionesFijas(lectorFalso{})
	con.Catalogo = c
	proponer(t, dir, "Artista - Disco", con)
	if c.busquedas != 1 {
		t.Fatalf("con catálogo se buscó %d veces, quiero 1", c.busquedas)
	}
	proponer(t, dir, "Artista - Disco", opcionesFijas(lectorFalso{}))
	if c.busquedas != 1 {
		t.Errorf("sin catálogo el contador pasó a %d, quiero 1", c.busquedas)
	}
}

func TestCarpetaInexistenteDaError(t *testing.T) {
	_, err := Proponer(context.Background(), filepath.Join(t.TempDir(), "nada"), "x", Opciones{})
	if err == nil || !strings.Contains(err.Error(), "No se pudo recorrer la carpeta") {
		t.Errorf("error = %v", err)
	}
}

func TestAnalizarNombreCarpeta(t *testing.T) {
	casos := []struct {
		nombre string
		quiero datosCarpeta
	}{
		{"Pixies - 1989 - Doolittle [FLAC]", datosCarpeta{"Pixies", "Doolittle", 1989}},
		{"Pixies - Doolittle (1989)", datosCarpeta{"Pixies", "Doolittle", 1989}},
		{"Pixies - Doolittle", datosCarpeta{"Pixies", "Doolittle", 0}},
		{"Doolittle [24-96]", datosCarpeta{"", "Doolittle", 0}},
		{"Pixies - Doolittle (Deluxe Edition) [FLAC] (2005)", datosCarpeta{"Pixies", "Doolittle (Deluxe Edition)", 2005}},
		{"Disco 1999 raro", datosCarpeta{"", "Disco 1999 raro", 1999}},
		{"Artista - Disco [320 kbps]", datosCarpeta{"Artista", "Disco", 0}},
	}
	for _, c := range casos {
		if got := analizarNombreCarpeta(c.nombre); got != c.quiero {
			t.Errorf("analizarNombreCarpeta(%q) = %+v, quiero %+v", c.nombre, got, c.quiero)
		}
	}
}

func TestTituloDeFichero(t *testing.T) {
	casos := []struct{ nombre, quiero string }{
		{"01 - Debaser.flac", "Debaser"},
		{"01. Debaser.mp3", "Debaser"},
		{"1-05 Debaser.flac", "Debaser"},
		{"03_Debaser.flac", "Debaser"},
		{"02 - Pixies - Tame.flac", "Tame"},
		{"Debaser.flac", "Debaser"},
		{"01 - Otro - Tame.flac", "Otro - Tame"},
		{"01.flac", ""},
	}
	for _, c := range casos {
		if got := tituloDeFichero(c.nombre, "Pixies"); got != c.quiero {
			t.Errorf("tituloDeFichero(%q) = %q, quiero %q", c.nombre, got, c.quiero)
		}
	}
}

// Tarea 42: alias normalizado de «varios artistas» (función pura).
func TestEsVariosArtistas(t *testing.T) {
	casos := []struct {
		nombre string
		varios bool
	}{
		{"Various Artists", true},
		{"various artists", true},
		{"Various", true},
		{"VA", true},
		{"V.A.", true},
		{"v.a.", true},
		{"V/A", true},
		{"Varios", true},
		{"Varios Artistas", true},
		{"Artistas Varios", true},
		{"Divers", true},
		{"Verschiedene", true},
		{"  various artists  ", true},
		{"Pixies", false},
		{"Vandal", false},
		{"V/A Team", false},
		{"", false},
	}
	for _, c := range casos {
		if got := EsVariosArtistas(c.nombre); got != c.varios {
			t.Errorf("EsVariosArtistas(%q) = %v, quiero %v", c.nombre, got, c.varios)
		}
	}
}

func TestCarpetaDeVarios(t *testing.T) {
	casos := []struct {
		nombre string
		varios bool
	}{
		{"VA - Disco", true},
		{"V.A. - Disco (2001)", true},
		{"Varios Artistas - Disco", true},
		{"VA-Disco", false}, // sin « - » no es un prefijo reconocible
		{"Pixies - 1989 - Doolittle", false},
		{"Vandal - Disco", false},
		{"Disco suelto", false},
	}
	for _, c := range casos {
		if got := carpetaDeVarios(c.nombre); got != c.varios {
			t.Errorf("carpetaDeVarios(%q) = %v, quiero %v", c.nombre, got, c.varios)
		}
	}
}

// Tarea 42 y su revisión: detección (a)-(d) de recopilatorio en decidirArtista.
func TestDecidirArtistaRecopilatorio(t *testing.T) {
	leida := func(a, album string, comp bool) Leida {
		return Leida{Etiquetas: etiquetas.Etiquetas{Artista: a, ArtistaDisco: album, Compilacion: comp}}
	}
	casos := []struct {
		nombre         string
		leidas         []Leida
		carpeta        string
		artistaCarpeta string
		artista        string
		varios         bool
	}{
		{
			"(a) mayoría de ALBUMARTIST de varios",
			[]Leida{leida("A", "Various Artists", false), leida("B", "Various Artists", false), leida("C", "Otro", false)},
			"x", "", ArtistaVarios, true,
		},
		{
			"(a) alias «V.A.»",
			[]Leida{leida("A", "V.A.", false), leida("B", "V.A.", false)},
			"x", "", ArtistaVarios, true,
		},
		{
			"(a) los alias de varios cuentan como un solo voto",
			[]Leida{
				leida("A", "Various Artists", false), leida("B", "VA", false),
				leida("C", "Pixies", false), leida("D", "Pixies", false),
			},
			"x", "", ArtistaVarios, true,
		},
		{
			"(b) mayoría con la marca, sin ALBUMARTIST",
			[]Leida{leida("Uno", "", true), leida("Dos", "", true), leida("Tres", "", false)},
			"x", "", ArtistaVarios, true,
		},
		{
			"(b) la marca minoritaria (1 de 3) no es recopilatorio",
			[]Leida{leida("Pixies", "", true), leida("Pixies", "", false), leida("Pixies", "", false)},
			"x", "", "Pixies", false,
		},
		{
			"(b) exactamente la mitad (2 de 4) no es recopilatorio",
			[]Leida{leida("Pixies", "", true), leida("Pixies", "", true), leida("Pixies", "", false), leida("Pixies", "", false)},
			"x", "", "Pixies", false,
		},
		{
			"(a) un ALBUMARTIST ajeno mayoritario manda sobre la marca",
			[]Leida{leida("A", "Pixies", true), leida("B", "Pixies", true)},
			"x", "", "Pixies", false,
		},
		{
			"(a) un ALBUMARTIST ajeno mayoritario manda sobre el alias de la carpeta",
			[]Leida{leida("A", "Pixies", false), leida("B", "Pixies", false)},
			"VA - Disco (2001)", "", "Pixies", false,
		},
		{
			"(c) la carpeta empieza por alias",
			[]Leida{leida("", "", false), leida("", "", false)},
			"VA - Disco (2001)", "", ArtistaVarios, true,
		},
		{
			"(d) mayoría de ARTIST sin ALBUMARTIST",
			[]Leida{leida("Pixies", "", false), leida("Pixies", "", false), leida("Invitado", "", false)},
			"x", "", "Pixies", false,
		},
		{
			"(d) quita el sufijo de colaboración antes de contar",
			[]Leida{leida("Pixies feat. X", "", false), leida("Pixies ft. Y", "", false), leida("Pixies featuring Z", "", false)},
			"x", "", "Pixies", false,
		},
		{
			"(d) sin mayoría, el artista de la carpeta si es el más repetido",
			[]Leida{leida("Pixies feat. X", "", false), leida("Pixies with Y", "", false), leida("Uno", "", false), leida("Dos", "", false)},
			"Pixies - Doolittle", "Pixies", "Pixies", false,
		},
		{
			"(d) sin mayoría y sin coincidencia con la carpeta",
			[]Leida{leida("Pixies feat. X", "", false), leida("Pixies with Y", "", false), leida("Uno", "", false), leida("Dos", "", false)},
			"Otro - Disco", "Otro", ArtistaVarios, true,
		},
		{
			"(d) artistas distintos",
			[]Leida{leida("Uno", "", false), leida("Dos", "", false), leida("Tres", "", false)},
			"x", "", ArtistaVarios, true,
		},
		{
			"mayoría de ALBUMARTIST normal no es recopilatorio",
			[]Leida{leida("A", "Pixies", false), leida("B", "Pixies", false), leida("C", "Otro", false)},
			"x", "", "Pixies", false,
		},
		{
			"sin nada",
			[]Leida{{}, {}},
			"Disco raro", "", "", false,
		},
	}
	for _, c := range casos {
		artista, varios := decidirArtista(c.leidas, c.carpeta, c.artistaCarpeta)
		if artista != c.artista || varios != c.varios {
			t.Errorf("%s: decidirArtista = (%q, %v), quiero (%q, %v)", c.nombre, artista, varios, c.artista, c.varios)
		}
	}
}

func TestPartirNombrePista(t *testing.T) {
	casos := []struct {
		nombre, artista, titulo string
	}{
		{"01 - Artista - Título.flac", "Artista", "Título"},
		{"01. Artista - Título.mp3", "Artista", "Título"},
		{"1-05 Artista - Título.flac", "Artista", "Título"},
		{"03_Artista - Título.mp3", "Artista", "Título"},
		{"12 - The Artist - Song Name.flac", "The Artist", "Song Name"},
		{"Artista - Título.flac", "Artista", "Título"},
		{"01 - Título.flac", "", "Título"},
		{"01.flac", "", ""},
		{"Título.flac", "", "Título"},
		// Un X que empieza por «Parte/Part/Pt./CD/Disc/Act/Acto» no es artista.
		{"01 - Part 1 - Título.flac", "", "Part 1 - Título"},
		{"01 - Parte 2 - Título.flac", "", "Parte 2 - Título"},
		{"02 - Pt. 3 - Título.flac", "", "Pt. 3 - Título"},
		{"02 - CD2 - Título.flac", "", "CD2 - Título"},
		{"03 - Disc 1 - Título.flac", "", "Disc 1 - Título"},
		{"04 - Acto 1 - Título.flac", "", "Acto 1 - Título"},
		{"05 - Act - Título.flac", "", "Act - Título"},
		{"06 - Activo - Título.flac", "Activo", "Título"},
	}
	for _, c := range casos {
		artista, titulo := partirNombrePista(c.nombre)
		if artista != c.artista || titulo != c.titulo {
			t.Errorf("partirNombrePista(%q) = (%q, %q), quiero (%q, %q)", c.nombre, artista, titulo, c.artista, c.titulo)
		}
	}
}

// Un recopilatorio propone «Various Artists» y el artista de cada pista desde el
// nombre del fichero (nunca el usuario de Soulseek ni el primer artista).
func TestPropuestaDeRecopilatorio(t *testing.T) {
	dir := carpetaCon(t, "01 - Uno - Canción Uno.flac", "02 - Dos - Canción Dos.flac")
	p := proponer(t, dir, "VA - Recopilatorio (2001)", opcionesFijas(lectorFalso{}))
	if p.Artista != ArtistaVarios || p.Disco != "Recopilatorio" || p.Anio != "2001" {
		t.Errorf("propuesta = %+v", p)
	}
	if !tieneAviso(p, AvisoVariosArtistas) {
		t.Errorf("avisos = %v, falta %q", p.Avisos, AvisoVariosArtistas)
	}
	pistas := []Pista{p.Pistas[0], p.Pistas[1]}
	if pistas[0].Artista != "Uno" || pistas[0].Titulo != "Canción Uno" ||
		pistas[1].Artista != "Dos" || pistas[1].Titulo != "Canción Dos" {
		t.Errorf("pistas = %+v", pistas)
	}
}

// En un recopilatorio, una pista sin ARTIST se queda sin artista (no «Various Artists»).
func TestPropuestaDeRecopilatorioDejaVacioElArtistaQueFalta(t *testing.T) {
	dir := carpetaCon(t, "01 - Uno - Canción Uno.flac", "02 - Tema.flac")
	p := proponer(t, dir, "VA - Recopilatorio (2001)", opcionesFijas(lectorFalso{}))
	if p.Artista != ArtistaVarios {
		t.Fatalf("artista = %q", p.Artista)
	}
	if p.Pistas[0].Artista != "Uno" || p.Pistas[1].Artista != "" {
		t.Errorf("artistas = %q, %q", p.Pistas[0].Artista, p.Pistas[1].Artista)
	}
}

func TestNombres(t *testing.T) {
	if got := NombrePista(3, "AC/DC", "Who Made Who?", ".flac"); got != "03 - AC_DC - Who Made Who_.flac" {
		t.Errorf("NombrePista = %q", got)
	}
	if got := NombrePista(12, "", "", ".mp3"); got != "12.mp3" {
		t.Errorf("NombrePista vacío = %q", got)
	}
	if got := LimpiarNombre(`a<b>c:d"e|f. `); got != "a_b_c_d_e_f" {
		t.Errorf("LimpiarNombre = %q", got)
	}
	if got := CarpetaDeDisco(2); got != "CD2" {
		t.Errorf("CarpetaDeDisco = %q", got)
	}
	for nombre, quiero := range map[string]bool{
		"Thumbs.db": true, "desktop.ini": true, "web.URL": true, "x.lnk": true, "setup.exe": true, "Album.db": true,
		"album.cue": false, "rip.log": false, "cover.jpg": false, "01.flac": false, "sin_extension": false,
	} {
		if EsBasura(nombre) != quiero {
			t.Errorf("EsBasura(%q) = %v", nombre, !quiero)
		}
	}
}

func TestLectorRealConFormatoSinSoporte(t *testing.T) {
	dir := carpetaCon(t, "01.ogg")
	if _, err := (LectorReal{}).Leer(filepath.Join(dir, "01.ogg")); !errors.Is(err, etiquetas.ErrFormatoNoSoportado) {
		t.Errorf("error = %v", err)
	}
	if _, _, err := (LectorReal{}).Incrustada(filepath.Join(dir, "01.ogg")); !errors.Is(err, etiquetas.ErrFormatoNoSoportado) {
		t.Errorf("error = %v", err)
	}
}

func TestPortadaFiableSoloConCoincidenciaClara(t *testing.T) {
	silenciarLog(t)
	o := Opciones{Catalogo: &catalogoFalso{ediciones: []musicbrainz.EdicionMB{
		{MBID: "e1", RGMBID: "r1", Titulo: "The Wall", Artista: "Pink Floyd", Pistas: 26},
	}}}
	if rgmbid, ok := PortadaFiable(context.Background(), o, "Pink Floyd", "The Wall", 26); !ok || rgmbid != "r1" {
		t.Fatalf("con coincidencia = %q, %v", rgmbid, ok)
	}
	if _, ok := PortadaFiable(context.Background(), o, "Pink Floyd", "The Wall", 10); ok {
		t.Error("el número de pistas distinto no es fiable")
	}
	if _, ok := PortadaFiable(context.Background(), o, "Otro", "The Wall", 26); ok {
		t.Error("el artista distinto no es fiable")
	}
	if _, ok := PortadaFiable(context.Background(), o, "Pink Floyd", "Animals", 26); ok {
		t.Error("el título distinto no es fiable")
	}
	if _, ok := PortadaFiable(context.Background(), Opciones{}, "Pink Floyd", "The Wall", 26); ok {
		t.Error("sin catálogo no se busca")
	}
	if _, ok := PortadaFiable(context.Background(), o, "", "The Wall", 26); ok {
		t.Error("sin artista no se busca")
	}
}

func TestCasanEsIgualdadPlegadaYSinArticulo(t *testing.T) {
	if casan("Air", "Airbourne") {
		t.Error("«Air» no casa con «Airbourne»")
	}
	if casan("Airbourne", "Air") {
		t.Error("«Airbourne» no casa con «Air»")
	}
	if !casan("The Beatles", "beatles") {
		t.Error("«The Beatles» casa con «beatles»")
	}
	if !casan("Björk", "bjork") {
		t.Error("los acentos se pliegan")
	}
	if casan("", "Air") || casan("Air", "") {
		t.Error("un texto vacío no casa con nada")
	}
}

func TestPortadaFiableNoCasaPorPrefijo(t *testing.T) {
	silenciarLog(t)
	o := Opciones{Catalogo: &catalogoFalso{ediciones: []musicbrainz.EdicionMB{
		{MBID: "e1", RGMBID: "r1", Titulo: "Airbourne", Artista: "Airbourne", Pistas: 10},
	}}}
	if _, ok := PortadaFiable(context.Background(), o, "Air", "Airbourne", 10); ok {
		t.Error("un título que solo contiene al otro no es una coincidencia fiable")
	}
}

func TestDatosDeCarpeta(t *testing.T) {
	if a, d, y := DatosDeCarpeta("Pink Floyd - 1979 - The Wall [FLAC]"); a != "Pink Floyd" || d != "The Wall" || y != 1979 {
		t.Errorf("DatosDeCarpeta = %q, %q, %d", a, d, y)
	}
	if a, d, _ := DatosDeCarpeta("The Wall"); a != "" || d != "The Wall" {
		t.Errorf("sin separador = %q, %q", a, d)
	}
}
