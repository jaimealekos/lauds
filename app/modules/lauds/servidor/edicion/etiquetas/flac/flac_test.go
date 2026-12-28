package flac

import (
	"bytes"
	"errors"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// bloquePrueba es un bloque armado a mano, sin cabecera.
type bloquePrueba struct {
	tipo  byte
	datos []byte
}

// opcionesFLAC describe lo que lleva el fichero generado. El orden de los
// bloques es STREAMINFO, SEEKTABLE, APPLICATION, VORBIS_COMMENT, PICTURE(s) y
// PADDING.
type opcionesFLAC struct {
	id3         []byte
	comentario  *Comentarios
	imagenes    []Imagen
	padding     int
	seektable   []byte
	application []byte
	audio       []byte
}

// audioDePrueba son 4.000 bytes pseudoaleatorios con semilla fija que empiezan
// por la marca de una trama FLAC (0xFF 0xF8).
func audioDePrueba() []byte {
	audio := make([]byte, 4000)
	r := rand.New(rand.NewSource(1))
	for i := range audio {
		audio[i] = byte(r.Intn(256))
	}
	audio[0] = 0xFF
	audio[1] = 0xF8
	return audio
}

// armarFLAC pone las cabeceras y el bit de último, y añade el audio.
func armarFLAC(bloques []bloquePrueba, audio []byte) []byte {
	var buf bytes.Buffer
	buf.WriteString("fLaC")
	for i, b := range bloques {
		cab := b.tipo
		if i == len(bloques)-1 {
			cab |= 0x80
		}
		buf.Write([]byte{cab, byte(len(b.datos) >> 16), byte(len(b.datos) >> 8), byte(len(b.datos))})
		buf.Write(b.datos)
	}
	buf.Write(audio)
	return buf.Bytes()
}

// comentarioDePrueba serializa un VORBIS_COMMENT a mano (little-endian).
func comentarioDePrueba(c Comentarios) []byte {
	var buf bytes.Buffer
	u32le := func(n int) {
		buf.Write([]byte{byte(n), byte(n >> 8), byte(n >> 16), byte(n >> 24)})
	}
	u32le(len(c.Vendedor))
	buf.WriteString(c.Vendedor)
	u32le(len(c.Campos))
	for _, campo := range c.Campos {
		texto := campo.Clave + "=" + campo.Valor
		u32le(len(texto))
		buf.WriteString(texto)
	}
	return buf.Bytes()
}

// imagenDePrueba serializa un PICTURE a mano (big-endian).
func imagenDePrueba(img Imagen) []byte {
	var buf bytes.Buffer
	u32be := func(n uint32) {
		buf.Write([]byte{byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n)})
	}
	u32be(img.Tipo)
	u32be(uint32(len(img.Mime)))
	buf.WriteString(img.Mime)
	u32be(uint32(len(img.Descripcion)))
	buf.WriteString(img.Descripcion)
	u32be(img.Ancho)
	u32be(img.Alto)
	u32be(img.Profundidad)
	u32be(img.Colores)
	u32be(uint32(len(img.Datos)))
	buf.Write(img.Datos)
	return buf.Bytes()
}

// flacDePrueba arma un FLAC válido en un t.TempDir() y devuelve su ruta y los
// bytes de audio que lleva.
func flacDePrueba(t *testing.T, opciones opcionesFLAC) (string, []byte) {
	t.Helper()
	audio := opciones.audio
	if audio == nil {
		audio = audioDePrueba()
	}
	bloques := []bloquePrueba{{tipo: 0, datos: make([]byte, 34)}}
	if opciones.seektable != nil {
		bloques = append(bloques, bloquePrueba{tipo: 3, datos: opciones.seektable})
	}
	if opciones.application != nil {
		bloques = append(bloques, bloquePrueba{tipo: 2, datos: opciones.application})
	}
	if opciones.comentario != nil {
		bloques = append(bloques, bloquePrueba{tipo: 4, datos: comentarioDePrueba(*opciones.comentario)})
	}
	for _, img := range opciones.imagenes {
		bloques = append(bloques, bloquePrueba{tipo: 6, datos: imagenDePrueba(img)})
	}
	if opciones.padding > 0 {
		bloques = append(bloques, bloquePrueba{tipo: 1, datos: make([]byte, opciones.padding)})
	}
	datos := armarFLAC(bloques, audio)
	if opciones.id3 != nil {
		datos = append(append([]byte{}, opciones.id3...), datos...)
	}
	ruta := filepath.Join(t.TempDir(), "prueba.flac")
	if err := os.WriteFile(ruta, datos, 0644); err != nil {
		t.Fatalf("no se pudo crear el FLAC de prueba: %v", err)
	}
	return ruta, audio
}

// analizarFLAC parte un fichero en bloques y audio, sin usar el paquete.
func analizarFLAC(t *testing.T, datos []byte) ([]bloquePrueba, []byte) {
	t.Helper()
	pos := 0
	if len(datos) >= 10 && string(datos[:3]) == "ID3" {
		tam := int(datos[6]&0x7F)<<21 | int(datos[7]&0x7F)<<14 | int(datos[8]&0x7F)<<7 | int(datos[9]&0x7F)
		pos = 10 + tam
		if datos[5]&0x10 != 0 {
			pos += 10
		}
	}
	if pos+4 > len(datos) || string(datos[pos:pos+4]) != "fLaC" {
		t.Fatalf("el fichero no lleva la marca fLaC")
	}
	pos += 4
	var bloques []bloquePrueba
	for {
		if pos+4 > len(datos) {
			t.Fatalf("bloque incompleto")
		}
		cab := datos[pos]
		largo := int(datos[pos+1])<<16 | int(datos[pos+2])<<8 | int(datos[pos+3])
		pos += 4
		if pos+largo > len(datos) {
			t.Fatalf("un bloque se sale del fichero")
		}
		bloques = append(bloques, bloquePrueba{tipo: cab & 0x7F, datos: datos[pos : pos+largo]})
		pos += largo
		if cab&0x80 != 0 {
			break
		}
	}
	return bloques, datos[pos:]
}

func leerFichero(t *testing.T, ruta string) []byte {
	t.Helper()
	datos, err := os.ReadFile(ruta)
	if err != nil {
		t.Fatalf("no se pudo leer %s: %v", ruta, err)
	}
	return datos
}

func sinTemporal(t *testing.T, ruta string) {
	t.Helper()
	entradas, err := os.ReadDir(filepath.Dir(ruta))
	if err != nil {
		t.Fatalf("no se pudo listar la carpeta: %v", err)
	}
	for _, e := range entradas {
		if strings.HasSuffix(e.Name(), ".lauds-tmp") {
			t.Fatalf("quedó un temporal: %s", e.Name())
		}
	}
}

// compararImagen comprueba campo a campo (Imagen lleva un slice y no se puede
// comparar con ==).
func compararImagen(t *testing.T, got, quiero Imagen) {
	t.Helper()
	if got.Tipo != quiero.Tipo || got.Mime != quiero.Mime || got.Descripcion != quiero.Descripcion ||
		got.Ancho != quiero.Ancho || got.Alto != quiero.Alto ||
		got.Profundidad != quiero.Profundidad || got.Colores != quiero.Colores ||
		!bytes.Equal(got.Datos, quiero.Datos) {
		t.Fatalf("imagen = %+v, se esperaba %+v", got, quiero)
	}
}

func iguales(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Criterio 1.
func TestLeerComentarios(t *testing.T) {
	ruta, _ := flacDePrueba(t, opcionesFLAC{
		comentario: &Comentarios{
			Vendedor: "MusicBrainz",
			Campos: []Campo{
				{Clave: "TITLE", Valor: "Uno"},
				{Clave: "artist", Valor: "A"},
				{Clave: "ARTIST", Valor: "B"},
			},
		},
	})
	et, err := Leer(ruta)
	if err != nil {
		t.Fatalf("Leer() = %v", err)
	}
	if et.Comentarios.Vendedor != "MusicBrainz" {
		t.Fatalf("vendedor = %q", et.Comentarios.Vendedor)
	}
	if got := et.Comentarios.Valor("TITLE"); got != "Uno" {
		t.Fatalf("Valor(TITLE) = %q", got)
	}
	if got := et.Comentarios.Valores("Artist"); !iguales(got, []string{"A", "B"}) {
		t.Fatalf("Valores(Artist) = %v", got)
	}
}

// Criterio 2 y 7.
func TestFijarYQuitar(t *testing.T) {
	c := Comentarios{
		Vendedor: "v",
		Campos: []Campo{
			{Clave: "TITLE", Valor: "Uno"},
			{Clave: "artist", Valor: "A"},
			{Clave: "ARTIST", Valor: "B"},
			{Clave: "MUSICBRAINZ_ALBUMID", Valor: "id"},
		},
	}
	c.Fijar("ARTIST", "C")
	if c.Valor("ARTIST") != "C" || len(c.Valores("ARTIST")) != 1 {
		t.Fatalf("tras Fijar(ARTIST): %+v", c.Campos)
	}
	if c.Campos[1].Clave != "ARTIST" {
		t.Fatalf("ARTIST no quedó en su sitio: %+v", c.Campos)
	}
	c.Fijar("ALBUM", "X")
	if ultimo := c.Campos[len(c.Campos)-1]; ultimo.Clave != "ALBUM" || ultimo.Valor != "X" {
		t.Fatalf("ALBUM no quedó al final: %+v", c.Campos)
	}
	c.Fijar("TITLE", "")
	if c.Valor("TITLE") != "" || len(c.Valores("TITLE")) != 0 {
		t.Fatalf("TITLE no se quitó: %+v", c.Campos)
	}
}

func TestFijarClaveInvalida(t *testing.T) {
	c := Comentarios{Campos: []Campo{{Clave: "TITLE", Valor: "Uno"}}}
	c.Fijar("CLAVE=RARA", "x")
	c.Fijar("", "x")
	c.Fijar("acentué", "x")
	if len(c.Campos) != 1 || c.Campos[0].Valor != "Uno" {
		t.Fatalf("una clave inválida cambió los campos: %+v", c.Campos)
	}
}

// Criterios 3 y 5.
func TestEscribirEnSitio(t *testing.T) {
	ruta, audio := flacDePrueba(t, opcionesFLAC{
		comentario:  &Comentarios{Vendedor: "v", Campos: []Campo{{Clave: "TITLE", Valor: "Uno"}}},
		seektable:   []byte("seekt"),
		application: []byte("app"),
		padding:     1000,
	})
	antes := leerFichero(t, ruta)

	err := Escribir(ruta, Etiquetas{Comentarios: Comentarios{
		Vendedor: "v",
		Campos:   []Campo{{Clave: "TITLE", Valor: "Dos"}},
	}})
	if err != nil {
		t.Fatalf("Escribir() = %v", err)
	}
	despues := leerFichero(t, ruta)
	if len(despues) != len(antes) {
		t.Fatalf("el tamaño cambió: %d → %d", len(antes), len(despues))
	}
	sinTemporal(t, ruta)

	bloquesAntes, audioAntes := analizarFLAC(t, antes)
	bloquesDespues, audioDespues := analizarFLAC(t, despues)
	if !bytes.Equal(audioAntes, audio) || !bytes.Equal(audioDespues, audio) {
		t.Fatalf("el audio cambió")
	}
	for i := 0; i < 3; i++ {
		if bloquesAntes[i].tipo != bloquesDespues[i].tipo || !bytes.Equal(bloquesAntes[i].datos, bloquesDespues[i].datos) {
			t.Fatalf("el bloque %d no se conservó", i)
		}
	}

	et, err := Leer(ruta)
	if err != nil {
		t.Fatalf("Leer() = %v", err)
	}
	if et.Comentarios.Valor("TITLE") != "Dos" || et.Comentarios.Vendedor != "v" {
		t.Fatalf("Leer() tras escribir = %+v", et.Comentarios)
	}
}

// En sitio sin holgura (N == M): el mismo tamaño y el bit de último en el
// último bloque.
func TestEscribirEnSitioSinHolgura(t *testing.T) {
	ruta, audio := flacDePrueba(t, opcionesFLAC{
		comentario: &Comentarios{Vendedor: "v", Campos: []Campo{{Clave: "TITLE", Valor: "Uno"}}},
	})
	antes := leerFichero(t, ruta)

	// «Uno» y «Dos» miden lo mismo: N == M.
	err := Escribir(ruta, Etiquetas{Comentarios: Comentarios{
		Vendedor: "v",
		Campos:   []Campo{{Clave: "TITLE", Valor: "Dos"}},
	}})
	if err != nil {
		t.Fatalf("Escribir() = %v", err)
	}
	despues := leerFichero(t, ruta)
	if len(despues) != len(antes) {
		t.Fatalf("el tamaño cambió: %d → %d", len(antes), len(despues))
	}
	sinTemporal(t, ruta)
	// El último bloque es el segundo (STREAMINFO + VORBIS_COMMENT, sin ID3):
	// su cabecera arranca tras fLaC (4) y el STREAMINFO (4 + 34).
	if despues[4+4+34]&0x80 == 0 {
		t.Fatalf("falta el bit de «último bloque»")
	}
	_, audioDespues := analizarFLAC(t, despues)
	if !bytes.Equal(audioDespues, audio) {
		t.Fatalf("el audio cambió")
	}
	et, err := Leer(ruta)
	if err != nil || et.Comentarios.Valor("TITLE") != "Dos" {
		t.Fatalf("Leer() = %+v, %v", et.Comentarios, err)
	}
}

// Criterios 4 y 5.
func TestEscribirReescribe(t *testing.T) {
	ruta, audio := flacDePrueba(t, opcionesFLAC{
		comentario:  &Comentarios{Vendedor: "v", Campos: []Campo{{Clave: "TITLE", Valor: "Uno"}}},
		seektable:   []byte("seekt"),
		application: []byte("app"),
	})
	antes := leerFichero(t, ruta)

	tituloLargo := strings.Repeat("x", 200)
	err := Escribir(ruta, Etiquetas{Comentarios: Comentarios{
		Vendedor: "v",
		Campos:   []Campo{{Clave: "TITLE", Valor: tituloLargo}},
	}})
	if err != nil {
		t.Fatalf("Escribir() = %v", err)
	}
	despues := leerFichero(t, ruta)
	if len(despues) <= len(antes) {
		t.Fatalf("no creció: %d → %d", len(antes), len(despues))
	}
	sinTemporal(t, ruta)

	bloquesAntes, audioAntes := analizarFLAC(t, antes)
	bloquesDespues, audioDespues := analizarFLAC(t, despues)
	if !bytes.Equal(audioAntes, audioDespues) || !bytes.Equal(audioDespues, audio) {
		t.Fatalf("el audio cambió")
	}
	for i := 0; i < 3; i++ {
		if bloquesAntes[i].tipo != bloquesDespues[i].tipo || !bytes.Equal(bloquesAntes[i].datos, bloquesDespues[i].datos) {
			t.Fatalf("el bloque %d no se conservó", i)
		}
	}
	ultimo := bloquesDespues[len(bloquesDespues)-1]
	if ultimo.tipo != 1 || len(ultimo.datos) != RellenoAlReescribir {
		t.Fatalf("PADDING esperado de %d: tipo %d, %d bytes", RellenoAlReescribir, ultimo.tipo, len(ultimo.datos))
	}

	et, err := Leer(ruta)
	if err != nil {
		t.Fatalf("Leer() = %v", err)
	}
	if et.Comentarios.Valor("TITLE") != tituloLargo {
		t.Fatalf("Leer() tras escribir no devuelve el título largo")
	}
}

// Criterio 6.
func TestHolguraMenorDeCuatroReescribe(t *testing.T) {
	for sobra := 1; sobra <= 3; sobra++ {
		sobra := sobra
		t.Run(string(rune('0'+sobra)), func(t *testing.T) {
			ruta, audio := flacDePrueba(t, opcionesFLAC{
				comentario: &Comentarios{Vendedor: "base", Campos: []Campo{{Clave: "TITLE", Valor: "Uno"}}},
			})
			antes := leerFichero(t, ruta)

			// El vendedor nuevo es `sobra` bytes más corto: M−N cae en 1..3.
			nuevo := strings.Repeat("V", len("base")-sobra)
			err := Escribir(ruta, Etiquetas{Comentarios: Comentarios{
				Vendedor: nuevo,
				Campos:   []Campo{{Clave: "TITLE", Valor: "Uno"}},
			}})
			if err != nil {
				t.Fatalf("Escribir() = %v", err)
			}
			despues := leerFichero(t, ruta)
			if len(despues) <= len(antes) {
				t.Fatalf("con holgura %d debía reescribir: %d → %d", sobra, len(antes), len(despues))
			}
			sinTemporal(t, ruta)

			bloques, audioDespues := analizarFLAC(t, despues)
			if ultimo := bloques[len(bloques)-1]; ultimo.tipo != 1 || len(ultimo.datos) != RellenoAlReescribir {
				t.Fatalf("PADDING esperado: tipo %d, %d bytes", ultimo.tipo, len(ultimo.datos))
			}
			if !bytes.Equal(audioDespues, audio) {
				t.Fatalf("el audio cambió")
			}
			et, err := Leer(ruta)
			if err != nil || et.Comentarios.Vendedor != nuevo {
				t.Fatalf("Leer() = %+v, %v", et.Comentarios, err)
			}
		})
	}
}

// Criterio 7.
func TestCamposNoTocadosSeConservan(t *testing.T) {
	ruta, _ := flacDePrueba(t, opcionesFLAC{
		comentario: &Comentarios{
			Vendedor: "v",
			Campos: []Campo{
				{Clave: "MUSICBRAINZ_ALBUMID", Valor: "abc"},
				{Clave: "REPLAYGAIN_TRACK_GAIN", Valor: "-3.5 dB"},
				{Clave: "titulo", Valor: "en minúsculas"},
			},
		},
	})
	et, err := Leer(ruta)
	if err != nil {
		t.Fatalf("Leer() = %v", err)
	}
	et.Comentarios.Fijar("ARTIST", "Nuevo")
	if err := Escribir(ruta, et); err != nil {
		t.Fatalf("Escribir() = %v", err)
	}
	otra, err := Leer(ruta)
	if err != nil {
		t.Fatalf("Leer() = %v", err)
	}
	if otra.Comentarios.Valor("MUSICBRAINZ_ALBUMID") != "abc" ||
		otra.Comentarios.Valor("REPLAYGAIN_TRACK_GAIN") != "-3.5 dB" ||
		otra.Comentarios.Valor("titulo") != "en minúsculas" {
		t.Fatalf("campos perdidos: %+v", otra.Comentarios.Campos)
	}
}

// Criterio 8.
func TestImagenesIdaYVuelta(t *testing.T) {
	jpeg := Imagen{
		Tipo: 3, Mime: "image/jpeg", Descripcion: "portada",
		Ancho: 600, Alto: 600, Profundidad: 24, Colores: 0,
		Datos: []byte{0xFF, 0xD8, 0xFF, 0xE0, 1, 2, 3},
	}
	png := Imagen{
		Tipo: 0, Mime: "image/png", Descripcion: "",
		Ancho: 32, Alto: 16, Profundidad: 8, Colores: 2,
		Datos: []byte{0x89, 'P', 'N', 'G', 4, 5, 6},
	}
	ruta, _ := flacDePrueba(t, opcionesFLAC{padding: 0})
	if err := Escribir(ruta, Etiquetas{Comentarios: Comentarios{Vendedor: "v"}, Imagenes: []Imagen{jpeg, png}}); err != nil {
		t.Fatalf("Escribir() = %v", err)
	}
	et, err := Leer(ruta)
	if err != nil {
		t.Fatalf("Leer() = %v", err)
	}
	if len(et.Imagenes) != 2 {
		t.Fatalf("imágenes = %d", len(et.Imagenes))
	}
	compararImagen(t, et.Imagenes[0], jpeg)
	compararImagen(t, et.Imagenes[1], png)

	if err := Escribir(ruta, Etiquetas{Comentarios: Comentarios{Vendedor: "v"}}); err != nil {
		t.Fatalf("Escribir() sin imágenes = %v", err)
	}
	bloques, _ := analizarFLAC(t, leerFichero(t, ruta))
	for _, b := range bloques {
		if b.tipo == 6 {
			t.Fatalf("quedó un PICTURE")
		}
	}
}

// Criterio 9.
func TestPrefijoID3SeConserva(t *testing.T) {
	id3 := []byte{'I', 'D', '3', 4, 0, 0, 0, 0, 0, 20}
	id3 = append(id3, make([]byte, 20)...)
	ruta, audio := flacDePrueba(t, opcionesFLAC{
		id3:         id3,
		comentario:  &Comentarios{Vendedor: "v", Campos: []Campo{{Clave: "TITLE", Valor: "Uno"}}},
		seektable:   []byte("seekt"),
		application: []byte("app"),
	})
	antes := leerFichero(t, ruta)
	et, err := Leer(ruta)
	if err != nil {
		t.Fatalf("Leer() = %v", err)
	}
	if et.Comentarios.Valor("TITLE") != "Uno" {
		t.Fatalf("no se leyó el comentario tras el ID3")
	}
	// Reescribe sin PADDING y con un valor más largo.
	titulo := strings.Repeat("y", 100)
	if err := Escribir(ruta, Etiquetas{Comentarios: Comentarios{Vendedor: "v", Campos: []Campo{{Clave: "TITLE", Valor: titulo}}}}); err != nil {
		t.Fatalf("Escribir() = %v", err)
	}
	datos := leerFichero(t, ruta)
	if !bytes.Equal(datos[:len(id3)], id3) {
		t.Fatalf("el prefijo ID3 cambió")
	}
	// El audio y los bloques que no se tocan siguen iguales.
	bloquesAntes, audioAntes := analizarFLAC(t, antes)
	bloquesDespues, audioDespues := analizarFLAC(t, datos)
	if !bytes.Equal(audioAntes, audio) || !bytes.Equal(audioDespues, audio) {
		t.Fatalf("el audio cambió")
	}
	for i := 0; i < 3; i++ {
		if bloquesAntes[i].tipo != bloquesDespues[i].tipo || !bytes.Equal(bloquesAntes[i].datos, bloquesDespues[i].datos) {
			t.Fatalf("el bloque %d no se conservó", i)
		}
	}
}

// Criterio 10.
func TestSinVorbisComment(t *testing.T) {
	ruta, _ := flacDePrueba(t, opcionesFLAC{padding: 0})
	et, err := Leer(ruta)
	if err != nil {
		t.Fatalf("Leer() = %v", err)
	}
	if et.Comentarios.Vendedor != "" || et.Comentarios.Campos != nil {
		t.Fatalf("se esperaba comentario vacío: %+v", et.Comentarios)
	}
	et.Comentarios.Fijar("TITLE", "Nuevo")
	if err := Escribir(ruta, et); err != nil {
		t.Fatalf("Escribir() = %v", err)
	}
	otra, err := Leer(ruta)
	if err != nil {
		t.Fatalf("Leer() = %v", err)
	}
	if otra.Comentarios.Vendedor != VendedorPorDefecto || otra.Comentarios.Valor("TITLE") != "Nuevo" {
		t.Fatalf("vendedor/comentario = %+v", otra.Comentarios)
	}
}

// Criterio 11.
func TestNoEsFLAC(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "no.flac")
	original := []byte("esto no es un FLAC")
	if err := os.WriteFile(ruta, original, 0644); err != nil {
		t.Fatalf("no se pudo crear: %v", err)
	}
	if _, err := Leer(ruta); !errors.Is(err, ErrNoEsFLAC) {
		t.Fatalf("Leer() = %v, se esperaba ErrNoEsFLAC", err)
	}
	if err := Escribir(ruta, Etiquetas{Comentarios: Comentarios{Vendedor: "v"}}); !errors.Is(err, ErrNoEsFLAC) {
		t.Fatalf("Escribir() = %v, se esperaba ErrNoEsFLAC", err)
	}
	if !bytes.Equal(leerFichero(t, ruta), original) {
		t.Fatalf("el fichero cambió")
	}
}

func TestCorrupto(t *testing.T) {
	// STREAMINFO dice 34 bytes pero solo hay 5.
	roto := append([]byte("fLaC"), 0x00, 0x00, 0x00, 34)
	roto = append(roto, 1, 2, 3, 4, 5)
	ruta := filepath.Join(t.TempDir(), "roto.flac")
	if err := os.WriteFile(ruta, roto, 0644); err != nil {
		t.Fatalf("no se pudo crear: %v", err)
	}
	if _, err := Leer(ruta); !errors.Is(err, ErrCorrupto) {
		t.Fatalf("Leer() = %v, se esperaba ErrCorrupto", err)
	}
	if err := Escribir(ruta, Etiquetas{Comentarios: Comentarios{Vendedor: "v"}}); !errors.Is(err, ErrCorrupto) {
		t.Fatalf("Escribir() = %v, se esperaba ErrCorrupto", err)
	}
	if !bytes.Equal(leerFichero(t, ruta), roto) {
		t.Fatalf("el fichero cambió")
	}
}

func TestPrimerBloqueNoEsStreaminfo(t *testing.T) {
	roto := armarFLAC([]bloquePrueba{{tipo: 4, datos: comentarioDePrueba(Comentarios{Vendedor: "v"})}}, []byte("audio"))
	ruta := filepath.Join(t.TempDir(), "roto.flac")
	if err := os.WriteFile(ruta, roto, 0644); err != nil {
		t.Fatalf("no se pudo crear: %v", err)
	}
	if _, err := Leer(ruta); !errors.Is(err, ErrCorrupto) {
		t.Fatalf("Leer() = %v, se esperaba ErrCorrupto", err)
	}
}

// Tabla de ficheros malformados: todos deben dar ErrCorrupto sin pánico y sin
// tocarse.
func TestMalformados(t *testing.T) {
	streaminfo := make([]byte, 34)
	casos := map[string][]byte{
		"tipo 127":                  append([]byte("fLaC"), 0xFF, 0x00, 0x00, 0x00),
		"ID3 truncado":              []byte{'I', 'D', '3', 4, 0, 0, 0},
		"STREAMINFO que no mide 34": append(append([]byte("fLaC"), 0x00, 0x00, 0x00, 10), make([]byte, 10)...),
		"comentario con longitudes que no casan": armarFLAC([]bloquePrueba{
			{tipo: 0, datos: streaminfo},
			{tipo: 4, datos: []byte{4, 0, 0, 0, 'T', 'I'}},
		}, nil),
		"imagen con longitudes que no casan": armarFLAC([]bloquePrueba{
			{tipo: 0, datos: streaminfo},
			{tipo: 6, datos: []byte{0, 0, 0, 3, 0, 0, 0, 4, 'j', 'p', 'g'}},
		}, nil),
		"número de campos enorme": armarFLAC([]bloquePrueba{
			{tipo: 0, datos: streaminfo},
			{tipo: 4, datos: []byte{0, 0, 0, 0, 0xFF, 0xFF, 0xFF, 0xFF}},
		}, nil),
		"sin bit de último": append(append([]byte("fLaC"), 0x00, 0x00, 0x00, 34), streaminfo...),
	}
	for nombre, roto := range casos {
		roto := roto
		t.Run(nombre, func(t *testing.T) {
			ruta := filepath.Join(t.TempDir(), "roto.flac")
			if err := os.WriteFile(ruta, roto, 0644); err != nil {
				t.Fatalf("no se pudo crear: %v", err)
			}
			copia := append([]byte{}, roto...)
			if _, err := Leer(ruta); !errors.Is(err, ErrCorrupto) {
				t.Fatalf("Leer() = %v, se esperaba ErrCorrupto", err)
			}
			if !bytes.Equal(leerFichero(t, ruta), copia) {
				t.Fatalf("el fichero cambió")
			}
		})
	}
}

// Criterio 12.
func TestImagenGrande(t *testing.T) {
	ruta, _ := flacDePrueba(t, opcionesFLAC{
		comentario: &Comentarios{Vendedor: "v", Campos: []Campo{{Clave: "TITLE", Valor: "Uno"}}},
		padding:    1000,
	})
	original := leerFichero(t, ruta)

	err := Escribir(ruta, Etiquetas{
		Comentarios: Comentarios{Vendedor: "v"},
		Imagenes:    []Imagen{{Tipo: 3, Mime: "image/jpeg", Datos: make([]byte, 16_777_216)}},
	})
	if !errors.Is(err, ErrImagenGrande) {
		t.Fatalf("Escribir() = %v, se esperaba ErrImagenGrande", err)
	}
	if !bytes.Equal(leerFichero(t, ruta), original) {
		t.Fatalf("el fichero cambió")
	}
}

// Criterio 13.
func TestUTF8IdaYVuelta(t *testing.T) {
	campos := []Campo{
		{Clave: "TITLE", Valor: "Canción con acentos"},
		{Clave: "ARTIST", Valor: "Ñoño 🎵"},
		{Clave: "COMMENT", Valor: "a=b=c"},
	}
	ruta, _ := flacDePrueba(t, opcionesFLAC{comentario: &Comentarios{Vendedor: "v", Campos: campos}, padding: 64})
	if err := Escribir(ruta, Etiquetas{Comentarios: Comentarios{Vendedor: "v", Campos: campos}}); err != nil {
		t.Fatalf("Escribir() = %v", err)
	}
	et, err := Leer(ruta)
	if err != nil {
		t.Fatalf("Leer() = %v", err)
	}
	if !iguales(et.Comentarios.Valores("TITLE"), []string{"Canción con acentos"}) ||
		!iguales(et.Comentarios.Valores("ARTIST"), []string{"Ñoño 🎵"}) ||
		!iguales(et.Comentarios.Valores("COMMENT"), []string{"a=b=c"}) {
		t.Fatalf("ida y vuelta distinta: %+v", et.Comentarios.Campos)
	}
}

// Criterio 14.
func TestReescrituraEnCarpetaSoloLectura(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows no monta carpetas de solo lectura de forma fiable")
	}
	carpeta := t.TempDir()
	ruta, _ := flacDePrueba(t, opcionesFLAC{})
	original := leerFichero(t, ruta)
	// Mueve el FLAC a la carpeta que se va a cerrar.
	destino := filepath.Join(carpeta, "cancion.flac")
	if err := os.WriteFile(destino, original, 0644); err != nil {
		t.Fatalf("no se pudo preparar: %v", err)
	}
	if err := os.Chmod(carpeta, 0o555); err != nil {
		t.Skip("no se pudo cerrar la carpeta")
	}
	defer os.Chmod(carpeta, 0o755)

	// Si aun así se puede escribir (root), no tiene sentido la prueba.
	if err := os.WriteFile(filepath.Join(carpeta, "prueba"), []byte("x"), 0644); err == nil {
		os.Remove(filepath.Join(carpeta, "prueba"))
		t.Skip("la carpeta no impide escribir (¿root?)")
	}

	err := Escribir(destino, Etiquetas{Comentarios: Comentarios{
		Vendedor: "v",
		Campos:   []Campo{{Clave: "TITLE", Valor: strings.Repeat("z", 100)}},
	}})
	if err == nil {
		t.Fatalf("se esperaba un error de escritura")
	}
	if !bytes.Equal(leerFichero(t, destino), original) {
		t.Fatalf("el original cambió")
	}
}

// Fallo de escritura que también salta en Windows: el nombre del temporal está
// ocupado por un directorio. El original no cambia, no queda temporal y los
// permisos se conservan.
func TestFalloEscrituraOriginalIntacto(t *testing.T) {
	ruta, _ := flacDePrueba(t, opcionesFLAC{
		comentario: &Comentarios{Vendedor: "v", Campos: []Campo{{Clave: "TITLE", Valor: "Uno"}}},
	})
	original := leerFichero(t, ruta)
	infoAntes, err := os.Stat(ruta)
	if err != nil {
		t.Fatalf("no se pudieron leer los permisos: %v", err)
	}

	temporal := filepath.Join(filepath.Dir(ruta), "."+filepath.Base(ruta)+".lauds-tmp")
	if err := os.Mkdir(temporal, 0o755); err != nil {
		t.Fatalf("no se pudo ocupar el temporal: %v", err)
	}

	err = Escribir(ruta, Etiquetas{Comentarios: Comentarios{
		Vendedor: "v",
		Campos:   []Campo{{Clave: "TITLE", Valor: strings.Repeat("z", 100)}},
	}})
	if err == nil {
		t.Fatalf("se esperaba un error de escritura")
	}
	if !bytes.Equal(leerFichero(t, ruta), original) {
		t.Fatalf("el original cambió")
	}
	infoDespues, err := os.Stat(ruta)
	if err != nil {
		t.Fatalf("no se pudieron leer los permisos: %v", err)
	}
	if infoAntes.Mode().Perm() != infoDespues.Mode().Perm() {
		t.Fatalf("los permisos cambiaron: %v → %v", infoAntes.Mode().Perm(), infoDespues.Mode().Perm())
	}
	entradas, err := os.ReadDir(filepath.Dir(ruta))
	if err != nil {
		t.Fatalf("no se pudo listar la carpeta: %v", err)
	}
	for _, e := range entradas {
		if e.Name() != filepath.Base(temporal) && strings.HasSuffix(e.Name(), ".lauds-tmp") {
			t.Fatalf("quedó un temporal: %s", e.Name())
		}
	}
}

// Aunque los metadatos quepan en el hueco, el fichero se sustituye entero: un
// corte a mitad de escritura nunca deja el original a medias.
func TestEscribirConHuecoSustituyeElFichero(t *testing.T) {
	for _, padding := range []int{0, 1000} {
		ruta, _ := flacDePrueba(t, opcionesFLAC{
			comentario: &Comentarios{Vendedor: "v", Campos: []Campo{{Clave: "TITLE", Valor: "Uno"}}},
			padding:    padding,
		})
		antes, err := os.Stat(ruta)
		if err != nil {
			t.Fatal(err)
		}
		os.SameFile(antes, antes) // en Windows el identificador se lee aquí, no en Stat
		if err := Escribir(ruta, Etiquetas{Comentarios: Comentarios{Vendedor: "v", Campos: []Campo{{Clave: "TITLE", Valor: "Dos"}}}}); err != nil {
			t.Fatalf("Escribir() = %v", err)
		}
		despues, err := os.Stat(ruta)
		if err != nil {
			t.Fatal(err)
		}
		if os.SameFile(antes, despues) {
			t.Errorf("con padding %d se escribió sobre el fichero abierto", padding)
		}
		if antes.Size() != despues.Size() {
			t.Errorf("con padding %d cambió el tamaño: %d → %d", padding, antes.Size(), despues.Size())
		}
		sinTemporal(t, ruta)
	}
}
