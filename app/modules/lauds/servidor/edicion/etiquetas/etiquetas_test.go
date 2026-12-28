package etiquetas

import (
	"bytes"
	"errors"
	"math/rand"
	"os"
	"path/filepath"
	"testing"

	"lauds/modules/lauds/servidor/edicion/etiquetas/flac"
	"lauds/modules/lauds/servidor/edicion/etiquetas/id3"
)

// --- constructores de ficheros de prueba ---

// audioFLAC son 4.000 bytes pseudoaleatorios con semilla fija que empiezan por
// la marca de una trama FLAC (0xFF 0xF8).
func audioFLAC() []byte {
	a := make([]byte, 4000)
	rand.New(rand.NewSource(1)).Read(a)
	a[0], a[1] = 0xFF, 0xF8
	return a
}

// audioMP3 son 4.000 bytes pseudoaleatorios con semilla fija que empiezan por
// la cabecera de un frame MPEG (0xFF 0xFB).
func audioMP3() []byte {
	a := make([]byte, 4000)
	rand.New(rand.NewSource(7)).Read(a)
	a[0], a[1] = 0xFF, 0xFB
	return a
}

// comentarioVorbis serializa un VORBIS_COMMENT a mano (little-endian).
func comentarioVorbis(campos []flac.Campo) []byte {
	var b bytes.Buffer
	u32 := func(n int) {
		b.Write([]byte{byte(n), byte(n >> 8), byte(n >> 16), byte(n >> 24)})
	}
	u32(len("lauds"))
	b.WriteString("lauds")
	u32(len(campos))
	for _, c := range campos {
		texto := c.Clave + "=" + c.Valor
		u32(len(texto))
		b.WriteString(texto)
	}
	return b.Bytes()
}

// serializarImagen serializa un PICTURE a mano (big-endian).
func serializarImagen(img flac.Imagen) []byte {
	var b bytes.Buffer
	u32 := func(n uint32) {
		b.Write([]byte{byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n)})
	}
	u32(img.Tipo)
	u32(uint32(len(img.Mime)))
	b.WriteString(img.Mime)
	u32(uint32(len(img.Descripcion)))
	b.WriteString(img.Descripcion)
	u32(img.Ancho)
	u32(img.Alto)
	u32(img.Profundidad)
	u32(img.Colores)
	u32(uint32(len(img.Datos)))
	b.Write(img.Datos)
	return b.Bytes()
}

// flacDePrueba arma un FLAC válido con esos comentarios e imágenes.
func flacDePrueba(t *testing.T, campos []flac.Campo, imagenes []flac.Imagen) string {
	t.Helper()
	var buf bytes.Buffer
	buf.WriteString("fLaC")
	escribirBloque := func(tipo byte, datos []byte, ultimo bool) {
		cab := tipo
		if ultimo {
			cab |= 0x80
		}
		buf.Write([]byte{cab, byte(len(datos) >> 16), byte(len(datos) >> 8), byte(len(datos))})
		buf.Write(datos)
	}
	escribirBloque(0, make([]byte, 34), false)
	escribirBloque(4, comentarioVorbis(campos), len(imagenes) == 0)
	for i, img := range imagenes {
		escribirBloque(6, serializarImagen(img), i == len(imagenes)-1)
	}
	buf.Write(audioFLAC())
	return escribirFichero(t, "prueba.flac", buf.Bytes())
}

// framePrueba es un frame ID3 armado a mano.
type framePrueba struct {
	id    string
	datos []byte
}

// syncsafe arma el entero syncsafe de 4 bytes de v2.4.
func syncsafe(n int) []byte {
	return []byte{byte(n>>21) & 0x7F, byte(n>>14) & 0x7F, byte(n>>7) & 0x7F, byte(n) & 0x7F}
}

func textoUTF8(s string) []byte { return append([]byte{3}, []byte(s)...) }

func txxx(descripcion, valor string) []byte {
	d := append([]byte{3}, []byte(descripcion)...)
	d = append(d, 0)
	return append(d, []byte(valor)...)
}

func ufid(valor string) []byte {
	d := append([]byte(id3.DuenoMusicBrainz), 0)
	return append(d, []byte(valor)...)
}

func apic(tipo byte, mime string, datos []byte) []byte {
	d := append([]byte{3}, []byte(mime)...)
	d = append(d, 0, tipo, 0)
	return append(d, datos...)
}

// mp3DePrueba arma un MP3 con esos frames ID3v2.4 (sin ID3v1).
func mp3DePrueba(t *testing.T, frames []framePrueba) string {
	t.Helper()
	var cuerpo bytes.Buffer
	for _, f := range frames {
		cuerpo.WriteString(f.id)
		cuerpo.Write(syncsafe(len(f.datos)))
		cuerpo.Write([]byte{0, 0})
		cuerpo.Write(f.datos)
	}
	var buf bytes.Buffer
	buf.WriteString("ID3")
	buf.Write([]byte{4, 0, 0})
	buf.Write(syncsafe(cuerpo.Len()))
	buf.Write(cuerpo.Bytes())
	buf.Write(audioMP3())
	return escribirFichero(t, "prueba.mp3", buf.Bytes())
}

func escribirFichero(t *testing.T, nombre string, datos []byte) string {
	t.Helper()
	ruta := filepath.Join(t.TempDir(), nombre)
	if err := os.WriteFile(ruta, datos, 0o644); err != nil {
		t.Fatalf("no se pudo crear %s: %v", ruta, err)
	}
	return ruta
}

// esperadas son los campos que llevan flacConTodos y mp3ConTodos.
func esperadas() Etiquetas {
	return Etiquetas{
		Titulo: "Uno", Artista: "Dos", Disco: "Tres", ArtistaDisco: "Cuatro",
		Anio: 1979, Genero: "Rock", Compilacion: true, NumeroDisco: 1, NumeroPista: 3,
		MBIDGrupo: "rg", MBIDEdicion: "rel", MBIDGrabacion: "rec",
		MBIDPista: "trk", MBIDArtista: "art", MBIDArtistaDisco: "aa",
		Caratula: true,
	}
}

func flacConTodos(t *testing.T) string {
	t.Helper()
	return flacDePrueba(t, []flac.Campo{
		{Clave: "TITLE", Valor: "Uno"},
		{Clave: "ARTIST", Valor: "Dos"},
		{Clave: "ALBUM", Valor: "Tres"},
		{Clave: "ALBUMARTIST", Valor: "Cuatro"},
		{Clave: "DATE", Valor: "1979-05-01"},
		{Clave: "GENRE", Valor: "Rock"},
		{Clave: "COMPILATION", Valor: "1"},
		{Clave: "DISCNUMBER", Valor: "1/2"},
		{Clave: "TRACKNUMBER", Valor: "3/12"},
		{Clave: "MUSICBRAINZ_RELEASEGROUPID", Valor: "rg"},
		{Clave: "MUSICBRAINZ_ALBUMID", Valor: "rel"},
		{Clave: "MUSICBRAINZ_TRACKID", Valor: "rec"},
		{Clave: "MUSICBRAINZ_RELEASETRACKID", Valor: "trk"},
		{Clave: "MUSICBRAINZ_ARTISTID", Valor: "art"},
		{Clave: "MUSICBRAINZ_ALBUMARTISTID", Valor: "aa"},
	}, []flac.Imagen{{Tipo: flac.TipoPortada, Mime: "image/jpeg", Datos: []byte("jpeg")}})
}

func mp3ConTodos(t *testing.T) string {
	t.Helper()
	return mp3DePrueba(t, []framePrueba{
		{"TIT2", textoUTF8("Uno")},
		{"TPE1", textoUTF8("Dos")},
		{"TALB", textoUTF8("Tres")},
		{"TPE2", textoUTF8("Cuatro")},
		{"TDRC", textoUTF8("1979-05-01")},
		{"TCON", textoUTF8("(17)")},
		{"TCMP", textoUTF8("1")},
		{"TPOS", textoUTF8("1/2")},
		{"TRCK", textoUTF8("3/12")},
		{"TXXX", txxx("MusicBrainz Release Group Id", "rg")},
		{"TXXX", txxx("MusicBrainz Album Id", "rel")},
		{"UFID", ufid("rec")},
		{"TXXX", txxx("MusicBrainz Release Track Id", "trk")},
		{"TXXX", txxx("MusicBrainz Artist Id", "art")},
		{"TXXX", txxx("MusicBrainz Album Artist Id", "aa")},
		{"APIC", apic(flac.TipoPortada, "image/jpeg", []byte("jpeg"))},
	})
}

// --- criterios de aceptación ---

// Criterio 1.
func TestFormato(t *testing.T) {
	casos := []struct {
		ruta, quiero string
		editable     bool
	}{
		{"a/B.FLAC", "flac", true},
		{"x.mp3", "mp3", true},
		{"x.m4a", "otro", false},
		{"x", "otro", false},
	}
	for _, c := range casos {
		if got := Formato(c.ruta); got != c.quiero {
			t.Fatalf("Formato(%q) = %q, se esperaba %q", c.ruta, got, c.quiero)
		}
		if got := Editable(c.ruta); got != c.editable {
			t.Fatalf("Editable(%q) = %v, se esperaba %v", c.ruta, got, c.editable)
		}
	}
}

// Criterio 2.
func TestLeerTodosLosCampos(t *testing.T) {
	casos := []struct {
		nombre string
		ruta   string
	}{
		{"flac", flacConTodos(t)},
		{"mp3", mp3ConTodos(t)},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			got, err := Leer(c.ruta)
			if err != nil {
				t.Fatalf("Leer devolvió error: %v", err)
			}
			if got != esperadas() {
				t.Fatalf("Leer = %+v, se esperaba %+v", got, esperadas())
			}
		})
	}
}

// Criterio 2 (sin imagen).
func TestLeerSinCaratula(t *testing.T) {
	rutas := map[string]string{
		"flac": flacDePrueba(t, []flac.Campo{{Clave: "TITLE", Valor: "Uno"}}, nil),
		"mp3":  mp3DePrueba(t, []framePrueba{{"TIT2", textoUTF8("Uno")}}),
	}
	for nombre, ruta := range rutas {
		got, err := Leer(ruta)
		if err != nil {
			t.Fatalf("%s: Leer devolvió error: %v", nombre, err)
		}
		if got.Caratula {
			t.Fatalf("%s: Caratula = true, se esperaba false", nombre)
		}
	}
}

// Criterio 3.
func TestEscribirSoloTitulo(t *testing.T) {
	casos := []struct {
		nombre string
		ruta   string
	}{
		{"flac", flacConTodos(t)},
		{"mp3", mp3ConTodos(t)},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			antes, err := Leer(c.ruta)
			if err != nil {
				t.Fatalf("Leer inicial: %v", err)
			}
			titulo := "Nuevo"
			if err := Escribir(c.ruta, Cambios{Titulo: &titulo}); err != nil {
				t.Fatalf("Escribir: %v", err)
			}
			despues, err := Leer(c.ruta)
			if err != nil {
				t.Fatalf("Leer final: %v", err)
			}
			quiero := antes
			quiero.Titulo = "Nuevo"
			if despues != quiero {
				t.Fatalf("Leer = %+v, se esperaba %+v", despues, quiero)
			}
		})
	}
}

// cambiosCompletos son un Cambios con todos los campos y las Etiquetas que
// tienen que salir de él al leer.
func cambiosCompletos() (Cambios, Etiquetas) {
	titulo, artista, disco, artistaDisco, genero := "Título", "Artista", "Álbum", "Artista del disco", "Rock"
	anio, numeroDisco, numeroPista := 1985, 1, 4
	mbidGrupo, mbidEdicion, mbidGrabacion := "rg-1", "rel-1", "rec-1"
	mbidPista, mbidArtista, mbidArtistaDisco := "trk-1", "art-1", "aa-1"
	compilacion := true
	cambios := Cambios{
		Titulo: &titulo, Artista: &artista, Disco: &disco, ArtistaDisco: &artistaDisco, Genero: &genero,
		Anio: &anio, NumeroDisco: &numeroDisco, NumeroPista: &numeroPista, Compilacion: &compilacion,
		MBIDGrupo: &mbidGrupo, MBIDEdicion: &mbidEdicion, MBIDGrabacion: &mbidGrabacion,
		MBIDPista: &mbidPista, MBIDArtista: &mbidArtista, MBIDArtistaDisco: &mbidArtistaDisco,
	}
	quiero := Etiquetas{
		Titulo: titulo, Artista: artista, Disco: disco, ArtistaDisco: artistaDisco,
		Anio: anio, Genero: genero, Compilacion: true, NumeroDisco: numeroDisco, NumeroPista: numeroPista,
		MBIDGrupo: mbidGrupo, MBIDEdicion: mbidEdicion, MBIDGrabacion: mbidGrabacion,
		MBIDPista: mbidPista, MBIDArtista: mbidArtista, MBIDArtistaDisco: mbidArtistaDisco,
	}
	return cambios, quiero
}

// BLOQUEANTE: ida y vuelta con todos los campos de Cambios en los dos formatos.
func TestIdaYVueltaTodosLosCampos(t *testing.T) {
	cambios, quiero := cambiosCompletos()
	casos := []struct {
		nombre string
		ruta   string
	}{
		{"flac", flacDePrueba(t, nil, nil)},
		{"mp3", mp3DePrueba(t, nil)},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			if err := Escribir(c.ruta, cambios); err != nil {
				t.Fatalf("Escribir: %v", err)
			}
			got, err := Leer(c.ruta)
			if err != nil {
				t.Fatalf("Leer: %v", err)
			}
			if got != quiero {
				t.Fatalf("Leer = %+v, se esperaba %+v", got, quiero)
			}
		})
	}
}

// IMPORTANTE: "" borra ArtistaDisco, Genero y un MBID sin tocar el resto.
func TestBorradoConVacio(t *testing.T) {
	casos := []struct {
		nombre string
		ruta   string
	}{
		{"flac", flacConTodos(t)},
		{"mp3", mp3ConTodos(t)},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			vacio := ""
			if err := Escribir(c.ruta, Cambios{ArtistaDisco: &vacio, Genero: &vacio, MBIDGrupo: &vacio}); err != nil {
				t.Fatalf("Escribir: %v", err)
			}
			got, err := Leer(c.ruta)
			if err != nil {
				t.Fatalf("Leer: %v", err)
			}
			if got.ArtistaDisco != "" || got.Genero != "" || got.MBIDGrupo != "" {
				t.Fatalf("no se borraron: %+v", got)
			}
			if got.Titulo != "Uno" || got.MBIDArtista != "art" {
				t.Fatalf("se perdió el resto: %+v", got)
			}
		})
	}
}

// IMPORTANTE: los campos nil de Cambios dejan intacto el resto.
func TestCambiosParcialesDejanElResto(t *testing.T) {
	casos := []struct {
		nombre string
		ruta   string
	}{
		{"flac", flacConTodos(t)},
		{"mp3", mp3ConTodos(t)},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			antes, err := Leer(c.ruta)
			if err != nil {
				t.Fatalf("Leer inicial: %v", err)
			}
			titulo := "Otro"
			numero := 9
			if err := Escribir(c.ruta, Cambios{Titulo: &titulo, NumeroPista: &numero}); err != nil {
				t.Fatalf("Escribir: %v", err)
			}
			got, err := Leer(c.ruta)
			if err != nil {
				t.Fatalf("Leer: %v", err)
			}
			quiero := antes
			quiero.Titulo = "Otro"
			quiero.NumeroPista = 9
			if got != quiero {
				t.Fatalf("Leer = %+v, se esperaba %+v", got, quiero)
			}
		})
	}
}

// MENOR: casos límite de anioDe.
func TestAnioDe(t *testing.T) {
	casos := []struct {
		in     string
		quiero int
	}{
		{"1979-05-01", 1979}, {"1979", 1979}, {"abc", 0}, {"197", 0},
		{"05/01/1979", 0}, {" 1985 ", 1985}, {"", 0}, {"0abc", 0},
	}
	for _, c := range casos {
		if got := anioDe(c.in); got != c.quiero {
			t.Fatalf("anioDe(%q) = %d, se esperaba %d", c.in, got, c.quiero)
		}
	}
}

// MENOR: casos límite de numeroAntesDeBarra.
func TestNumeroAntesDeBarra(t *testing.T) {
	casos := []struct {
		in     string
		quiero int
	}{
		{"3/12", 3}, {"3", 3}, {"abc", 0}, {" 3 / 12 ", 3},
		{"-1", 0}, {"", 0}, {"0", 0}, {"12/3", 12},
	}
	for _, c := range casos {
		if got := numeroAntesDeBarra(c.in); got != c.quiero {
			t.Fatalf("numeroAntesDeBarra(%q) = %d, se esperaba %d", c.in, got, c.quiero)
		}
	}
}

// Criterio 4.
func TestEscribirNumeroPista(t *testing.T) {
	casos := []struct {
		nombre    string
		nuevaRuta func(t *testing.T, inicial string) string
		valor     func(t *testing.T, ruta string) string
	}{
		{
			"flac",
			func(t *testing.T, inicial string) string {
				return flacDePrueba(t, []flac.Campo{{Clave: "TRACKNUMBER", Valor: inicial}}, nil)
			},
			func(t *testing.T, ruta string) string {
				e, err := flac.Leer(ruta)
				if err != nil {
					t.Fatalf("flac.Leer: %v", err)
				}
				return e.Comentarios.Valor("TRACKNUMBER")
			},
		},
		{
			"mp3",
			func(t *testing.T, inicial string) string {
				return mp3DePrueba(t, []framePrueba{{"TRCK", textoUTF8(inicial)}})
			},
			func(t *testing.T, ruta string) string {
				e, err := id3.Leer(ruta)
				if err != nil {
					t.Fatalf("id3.Leer: %v", err)
				}
				return e.Texto("TRCK")
			},
		},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			cuatro := 4

			conTotal := c.nuevaRuta(t, "3/12")
			if err := Escribir(conTotal, Cambios{NumeroPista: &cuatro}); err != nil {
				t.Fatalf("Escribir 4: %v", err)
			}
			if got := c.valor(t, conTotal); got != "4/12" {
				t.Fatalf("TRACKNUMBER = %q, se esperaba %q", got, "4/12")
			}

			sinTotal := c.nuevaRuta(t, "3")
			if err := Escribir(sinTotal, Cambios{NumeroPista: &cuatro}); err != nil {
				t.Fatalf("Escribir 4 sin total: %v", err)
			}
			if got := c.valor(t, sinTotal); got != "4" {
				t.Fatalf("TRACKNUMBER = %q, se esperaba %q", got, "4")
			}

			cero := 0
			if err := Escribir(sinTotal, Cambios{NumeroPista: &cero}); err != nil {
				t.Fatalf("Escribir 0: %v", err)
			}
			if got := c.valor(t, sinTotal); got != "" {
				t.Fatalf("TRACKNUMBER tras quitar = %q, se esperaba ausente", got)
			}
		})
	}
}

// Criterio 5.
func TestEscribirAnio(t *testing.T) {
	casos := []struct {
		nombre    string
		nuevaRuta func(t *testing.T) string
		valor     func(t *testing.T, ruta string) string
	}{
		{
			"flac",
			func(t *testing.T) string {
				return flacDePrueba(t, []flac.Campo{{Clave: "DATE", Valor: "1979-05-01"}}, nil)
			},
			func(t *testing.T, ruta string) string {
				e, err := flac.Leer(ruta)
				if err != nil {
					t.Fatalf("flac.Leer: %v", err)
				}
				return e.Comentarios.Valor("DATE")
			},
		},
		{
			"mp3",
			func(t *testing.T) string {
				return mp3DePrueba(t, []framePrueba{{"TDRC", textoUTF8("1979-05-01")}})
			},
			func(t *testing.T, ruta string) string {
				e, err := id3.Leer(ruta)
				if err != nil {
					t.Fatalf("id3.Leer: %v", err)
				}
				return e.Texto("TDRC")
			},
		},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			ruta := c.nuevaRuta(t)
			anio := 1985
			if err := Escribir(ruta, Cambios{Anio: &anio}); err != nil {
				t.Fatalf("Escribir: %v", err)
			}
			if got := c.valor(t, ruta); got != "1985" {
				t.Fatalf("fecha = %q, se esperaba %q", got, "1985")
			}
			cero := 0
			if err := Escribir(ruta, Cambios{Anio: &cero}); err != nil {
				t.Fatalf("Escribir 0: %v", err)
			}
			if got := c.valor(t, ruta); got != "" {
				t.Fatalf("fecha tras quitar = %q, se esperaba ausente", got)
			}
		})
	}
}

// Compilacion: «1» al marcar, ausente al quitar y nil = no tocar.
func TestEscribirCompilacion(t *testing.T) {
	casos := []struct {
		nombre    string
		nuevaRuta func(t *testing.T) string
		valor     func(t *testing.T, ruta string) string
	}{
		{
			"flac",
			func(t *testing.T) string { return flacDePrueba(t, nil, nil) },
			func(t *testing.T, ruta string) string {
				e, err := flac.Leer(ruta)
				if err != nil {
					t.Fatalf("flac.Leer: %v", err)
				}
				return e.Comentarios.Valor("COMPILATION")
			},
		},
		{
			"mp3",
			func(t *testing.T) string { return mp3DePrueba(t, nil) },
			func(t *testing.T, ruta string) string {
				e, err := id3.Leer(ruta)
				if err != nil {
					t.Fatalf("id3.Leer: %v", err)
				}
				return e.Texto("TCMP")
			},
		},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			si := true
			no := false
			ruta := c.nuevaRuta(t)
			if err := Escribir(ruta, Cambios{Compilacion: &si}); err != nil {
				t.Fatalf("Escribir true: %v", err)
			}
			if got := c.valor(t, ruta); got != "1" {
				t.Fatalf("marca = %q, se esperaba %q", got, "1")
			}
			if e, err := Leer(ruta); err != nil || !e.Compilacion {
				t.Fatalf("Leer.Compilacion = %v (%v)", e.Compilacion, err)
			}
			if err := Escribir(ruta, Cambios{Compilacion: &no}); err != nil {
				t.Fatalf("Escribir false: %v", err)
			}
			if got := c.valor(t, ruta); got != "" {
				t.Fatalf("marca tras quitar = %q, se esperaba ausente", got)
			}
			if e, err := Leer(ruta); err != nil || e.Compilacion {
				t.Fatalf("Leer.Compilacion tras quitar = %v (%v)", e.Compilacion, err)
			}
			// nil no toca la marca: con true puesta, un cambio de título la deja.
			if err := Escribir(ruta, Cambios{Compilacion: &si}); err != nil {
				t.Fatalf("Escribir true: %v", err)
			}
			titulo := "X"
			if err := Escribir(ruta, Cambios{Titulo: &titulo}); err != nil {
				t.Fatalf("Escribir título: %v", err)
			}
			if got := c.valor(t, ruta); got != "1" {
				t.Fatalf("nil no debe tocar la marca: %q", got)
			}
		})
	}
}

// Criterio 6.
func TestTituloVacioQuita(t *testing.T) {
	casos := []struct {
		nombre string
		ruta   string
	}{
		{"flac", flacDePrueba(t, []flac.Campo{{Clave: "TITLE", Valor: "Uno"}}, nil)},
		{"mp3", mp3DePrueba(t, []framePrueba{{"TIT2", textoUTF8("Uno")}})},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			vacio := ""
			if err := Escribir(c.ruta, Cambios{Titulo: &vacio}); err != nil {
				t.Fatalf("Escribir: %v", err)
			}
			got, err := Leer(c.ruta)
			if err != nil {
				t.Fatalf("Leer: %v", err)
			}
			if got.Titulo != "" {
				t.Fatalf("Titulo = %q, se esperaba vacío", got.Titulo)
			}
		})
	}
}

// Criterio 7.
func TestVacioNoTocaElFichero(t *testing.T) {
	for _, ruta := range []string{flacConTodos(t), mp3ConTodos(t)} {
		antes, err := os.ReadFile(ruta)
		if err != nil {
			t.Fatalf("no se pudo leer: %v", err)
		}
		infoAntes, err := os.Stat(ruta)
		if err != nil {
			t.Fatalf("no se pudo mirar: %v", err)
		}
		if err := Escribir(ruta, Cambios{}); err != nil {
			t.Fatalf("Escribir vacío: %v", err)
		}
		despues, err := os.ReadFile(ruta)
		if err != nil {
			t.Fatalf("no se pudo releer: %v", err)
		}
		infoDespues, err := os.Stat(ruta)
		if err != nil {
			t.Fatalf("no se pudo mirar: %v", err)
		}
		if !bytes.Equal(antes, despues) {
			t.Fatalf("%s cambió de bytes", ruta)
		}
		if !infoAntes.ModTime().Equal(infoDespues.ModTime()) {
			t.Fatalf("%s cambió de fecha", ruta)
		}
	}
}

// Criterio 8.
func TestPonerImagenConservaOtrosTipos(t *testing.T) {
	t.Run("flac", func(t *testing.T) {
		ruta := flacDePrueba(t, nil, []flac.Imagen{
			{Tipo: flac.TipoPortada, Mime: "image/jpeg", Datos: []byte("vieja")},
			{Tipo: 4, Mime: "image/png", Datos: []byte("contra")},
		})
		if err := PonerImagen(ruta, []byte("nueva"), "image/png"); err != nil {
			t.Fatalf("PonerImagen: %v", err)
		}
		e, err := flac.Leer(ruta)
		if err != nil {
			t.Fatalf("flac.Leer: %v", err)
		}
		if len(e.Imagenes) != 2 {
			t.Fatalf("hay %d imágenes, se esperaban 2", len(e.Imagenes))
		}
		if e.Imagenes[0].Tipo != flac.TipoPortada || string(e.Imagenes[0].Datos) != "nueva" || e.Imagenes[0].Mime != "image/png" {
			t.Fatalf("portada = %+v", e.Imagenes[0])
		}
		if e.Imagenes[1].Tipo != 4 || string(e.Imagenes[1].Datos) != "contra" {
			t.Fatalf("imagen tipo 4 = %+v", e.Imagenes[1])
		}
	})

	t.Run("mp3", func(t *testing.T) {
		ruta := mp3DePrueba(t, []framePrueba{
			{"APIC", apic(flac.TipoPortada, "image/jpeg", []byte("vieja"))},
			{"APIC", apic(4, "image/png", []byte("contra"))},
		})
		if err := PonerImagen(ruta, []byte("nueva"), "image/png"); err != nil {
			t.Fatalf("PonerImagen: %v", err)
		}
		e, err := id3.Leer(ruta)
		if err != nil {
			t.Fatalf("id3.Leer: %v", err)
		}
		imgs := e.Imagenes()
		if len(imgs) != 2 {
			t.Fatalf("hay %d imágenes, se esperaban 2", len(imgs))
		}
		if imgs[0].Tipo != id3.TipoPortada || string(imgs[0].Datos) != "nueva" || imgs[0].Mime != "image/png" {
			t.Fatalf("portada = %+v", imgs[0])
		}
		if imgs[1].Tipo != 4 || string(imgs[1].Datos) != "contra" {
			t.Fatalf("imagen tipo 4 = %+v", imgs[1])
		}
	})
}

// Criterio 9.
func TestFormatoNoSoportado(t *testing.T) {
	ruta := escribirFichero(t, "prueba.m4a", []byte("no es audio soportado"))
	titulo := "X"
	if _, err := Leer(ruta); !errors.Is(err, ErrFormatoNoSoportado) {
		t.Fatalf("Leer = %v, se esperaba ErrFormatoNoSoportado", err)
	}
	if err := Escribir(ruta, Cambios{Titulo: &titulo}); !errors.Is(err, ErrFormatoNoSoportado) {
		t.Fatalf("Escribir = %v, se esperaba ErrFormatoNoSoportado", err)
	}
	if err := Escribir(ruta, Cambios{}); !errors.Is(err, ErrFormatoNoSoportado) {
		t.Fatalf("Escribir vacío = %v, se esperaba ErrFormatoNoSoportado", err)
	}
	if err := PonerImagen(ruta, []byte("x"), "image/jpeg"); !errors.Is(err, ErrFormatoNoSoportado) {
		t.Fatalf("PonerImagen = %v, se esperaba ErrFormatoNoSoportado", err)
	}

	for _, ruta := range []string{flacConTodos(t), mp3ConTodos(t)} {
		if err := PonerImagen(ruta, []byte("x"), "image/gif"); !errors.Is(err, errMime) {
			t.Fatalf("PonerImagen con gif = %v, se esperaba el error de mime", err)
		}
	}
}

// Criterio 10.
func TestFLACCorrupto(t *testing.T) {
	// fLaC + STREAMINFO (no último) + cabecera de bloque que se sale.
	var buf bytes.Buffer
	buf.WriteString("fLaC")
	buf.Write([]byte{0, 0, 0, 34})
	buf.Write(make([]byte, 34))
	buf.Write([]byte{4, 0xFF, 0xFF, 0xFF}) // longitud de 16 MB sin datos
	ruta := escribirFichero(t, "prueba.flac", buf.Bytes())

	if _, err := Leer(ruta); !errors.Is(err, flac.ErrCorrupto) {
		t.Fatalf("Leer = %v, se esperaba flac.ErrCorrupto", err)
	}
}
