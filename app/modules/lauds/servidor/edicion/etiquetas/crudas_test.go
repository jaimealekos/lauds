package etiquetas

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"
	"unicode/utf16"

	"lauds/modules/lauds/servidor/edicion/etiquetas/flac"
	"lauds/modules/lauds/servidor/edicion/etiquetas/id3"
)

// frame de prueba con ese id, para mirar los valores crudos de un MP3.
func frameDeTest(t *testing.T, e id3.Etiqueta, id string) id3.Frame {
	t.Helper()
	for _, f := range e.Frames {
		if f.ID == id {
			return f
		}
	}
	t.Fatalf("no está el frame %s", id)
	return id3.Frame{}
}

// textoUTF16 arma un frame de texto en UTF-16 con BOM, como los escribe iTunes.
func textoUTF16(s string) []byte {
	datos := []byte{1, 0xFF, 0xFE}
	for _, u := range utf16.Encode([]rune(s)) {
		datos = append(datos, byte(u), byte(u>>8))
	}
	return datos
}

// valoresDeFrameTest parte por NUL el cuerpo UTF-8 de un frame, como hace el
// lector.
func valoresDeFrameTest(f id3.Frame) []string {
	if len(f.Datos) == 0 || f.Datos[0] != 3 {
		return nil
	}
	valores := []string{}
	for _, v := range strings.Split(string(f.Datos[1:]), "\x00") {
		if v != "" {
			valores = append(valores, v)
		}
	}
	return valores
}

// Criterio 1: FLAC con valores repetidos y fecha completa; editar y deshacer
// devuelve los dos valores, en orden.
func TestCrudasFLACRepetidos(t *testing.T) {
	ruta := flacDePrueba(t, []flac.Campo{
		{Clave: "ARTIST", Valor: "Primero"},
		{Clave: "ARTIST", Valor: "Segundo"},
		{Clave: "GENRE", Valor: "Rock"},
		{Clave: "GENRE", Valor: "Pop"},
		{Clave: "DATE", Valor: "1999-05-01"},
		{Clave: "MUSICBRAINZ_ALBUMID", Valor: "rel"},
	}, nil)

	artista, genero := "Nuevo", "Jazz"
	cambios := Cambios{Artista: &artista, Genero: &genero}
	crudas, err := LeerCrudas(ruta, cambios)
	if err != nil {
		t.Fatalf("LeerCrudas: %v", err)
	}
	if err := Escribir(ruta, cambios); err != nil {
		t.Fatalf("Escribir: %v", err)
	}
	if err := RestaurarCrudas(ruta, crudas); err != nil {
		t.Fatalf("RestaurarCrudas: %v", err)
	}

	fe, err := flac.Leer(ruta)
	if err != nil {
		t.Fatalf("flac.Leer: %v", err)
	}
	if got := fe.Comentarios.Valores("ARTIST"); !reflect.DeepEqual(got, []string{"Primero", "Segundo"}) {
		t.Errorf("ARTIST = %v", got)
	}
	if got := fe.Comentarios.Valores("GENRE"); !reflect.DeepEqual(got, []string{"Rock", "Pop"}) {
		t.Errorf("GENRE = %v", got)
	}
	if got := fe.Comentarios.Valor("DATE"); got != "1999-05-01" {
		t.Errorf("DATE = %q", got)
	}
	if got := fe.Comentarios.Valor("MUSICBRAINZ_ALBUMID"); got != "rel" {
		t.Errorf("MUSICBRAINZ_ALBUMID = %q", got)
	}
}

// Criterio 2: editar el año de una fecha completa y deshacer devuelve la fecha
// entera.
func TestCrudasFLACFechaCompleta(t *testing.T) {
	ruta := flacDePrueba(t, []flac.Campo{{Clave: "DATE", Valor: "1999-05-01"}}, nil)
	anio := 2001
	crudas, err := LeerCrudas(ruta, Cambios{Anio: &anio})
	if err != nil {
		t.Fatalf("LeerCrudas: %v", err)
	}
	if err := Escribir(ruta, Cambios{Anio: &anio}); err != nil {
		t.Fatalf("Escribir: %v", err)
	}
	if err := RestaurarCrudas(ruta, crudas); err != nil {
		t.Fatalf("RestaurarCrudas: %v", err)
	}
	fe, err := flac.Leer(ruta)
	if err != nil {
		t.Fatalf("flac.Leer: %v", err)
	}
	if got := fe.Comentarios.Valor("DATE"); got != "1999-05-01" {
		t.Errorf("DATE = %q, se esperaba 1999-05-01", got)
	}
}

// Criterio 3: el número de pista conserva el «/total» exacto.
func TestCrudasFLACNumeroConTotal(t *testing.T) {
	ruta := flacDePrueba(t, []flac.Campo{{Clave: "TRACKNUMBER", Valor: "3/12"}}, nil)
	numero := 7
	crudas, err := LeerCrudas(ruta, Cambios{NumeroPista: &numero})
	if err != nil {
		t.Fatalf("LeerCrudas: %v", err)
	}
	if err := Escribir(ruta, Cambios{NumeroPista: &numero}); err != nil {
		t.Fatalf("Escribir: %v", err)
	}
	if err := RestaurarCrudas(ruta, crudas); err != nil {
		t.Fatalf("RestaurarCrudas: %v", err)
	}
	fe, err := flac.Leer(ruta)
	if err != nil {
		t.Fatalf("flac.Leer: %v", err)
	}
	if got := fe.Comentarios.Valor("TRACKNUMBER"); got != "3/12" {
		t.Errorf("TRACKNUMBER = %q, se esperaba 3/12", got)
	}
}

// Criterio 4: lo mismo con MP3 (ID3v2.4), incluidos los valores repetidos en
// un mismo frame separados por NUL.
func TestCrudasID3Repetidos(t *testing.T) {
	ruta := mp3DePrueba(t, []framePrueba{
		{"TPE1", textoUTF8("Primero\x00Segundo")},
		{"TCON", textoUTF8("Rock\x00Pop")},
		{"TDRC", textoUTF8("1999-05-01")},
		{"TXXX", txxx("MusicBrainz Album Id", "rel")},
	})
	artista, genero := "Nuevo", "Jazz"
	cambios := Cambios{Artista: &artista, Genero: &genero}
	crudas, err := LeerCrudas(ruta, cambios)
	if err != nil {
		t.Fatalf("LeerCrudas: %v", err)
	}
	if err := Escribir(ruta, cambios); err != nil {
		t.Fatalf("Escribir: %v", err)
	}
	if err := RestaurarCrudas(ruta, crudas); err != nil {
		t.Fatalf("RestaurarCrudas: %v", err)
	}

	e, err := id3.Leer(ruta)
	if err != nil {
		t.Fatalf("id3.Leer: %v", err)
	}
	if got := valoresDeFrameTest(frameDeTest(t, e, "TPE1")); !reflect.DeepEqual(got, []string{"Primero", "Segundo"}) {
		t.Errorf("TPE1 = %v", got)
	}
	if got := valoresDeFrameTest(frameDeTest(t, e, "TCON")); !reflect.DeepEqual(got, []string{"Rock", "Pop"}) {
		t.Errorf("TCON = %v", got)
	}
	if got := e.Texto("TDRC"); got != "1999-05-01" {
		t.Errorf("TDRC = %q", got)
	}
	if got := e.TextoUsuario("MusicBrainz Album Id"); got != "rel" {
		t.Errorf("MusicBrainz Album Id = %q", got)
	}
}

// Los valores separados por NUL de un frame UTF-16 se capturan y se devuelven
// por separado, no unidos con «/».
func TestCrudasID3UTF16VariosValores(t *testing.T) {
	ruta := mp3DePrueba(t, []framePrueba{{"TPE1", textoUTF16("Primero\x00Segundo")}})
	artista := "Nuevo"
	cambios := Cambios{Artista: &artista}
	crudas, err := LeerCrudas(ruta, cambios)
	if err != nil {
		t.Fatalf("LeerCrudas: %v", err)
	}
	if got := crudas.Valores["TPE1"]; !reflect.DeepEqual(got, []string{"Primero", "Segundo"}) {
		t.Fatalf("TPE1 capturado = %v", got)
	}
	if err := Escribir(ruta, cambios); err != nil {
		t.Fatalf("Escribir: %v", err)
	}
	if err := RestaurarCrudas(ruta, crudas); err != nil {
		t.Fatalf("RestaurarCrudas: %v", err)
	}
	e, err := id3.Leer(ruta)
	if err != nil {
		t.Fatalf("id3.Leer: %v", err)
	}
	if got := valoresDeFrameTest(frameDeTest(t, e, "TPE1")); !reflect.DeepEqual(got, []string{"Primero", "Segundo"}) {
		t.Errorf("TPE1 tras deshacer = %v", got)
	}
}

// Dos TXXX con la misma descripción se capturan los dos y vuelven los dos.
func TestCrudasID3VariosTXXXMismaDescripcion(t *testing.T) {
	descripcion := "MusicBrainz Album Id"
	ruta := mp3DePrueba(t, []framePrueba{
		{"TXXX", txxx(descripcion, "uno")},
		{"TXXX", txxx(descripcion, "dos")},
	})
	nuevo := "nuevo"
	cambios := Cambios{MBIDEdicion: &nuevo}
	crudas, err := LeerCrudas(ruta, cambios)
	if err != nil {
		t.Fatalf("LeerCrudas: %v", err)
	}
	if got := crudas.Valores[prefijoTXXX+descripcion]; !reflect.DeepEqual(got, []string{"uno", "dos"}) {
		t.Fatalf("TXXX capturado = %v", got)
	}
	if err := Escribir(ruta, cambios); err != nil {
		t.Fatalf("Escribir: %v", err)
	}
	if err := RestaurarCrudas(ruta, crudas); err != nil {
		t.Fatalf("RestaurarCrudas: %v", err)
	}
	e, err := id3.Leer(ruta)
	if err != nil {
		t.Fatalf("id3.Leer: %v", err)
	}
	if got := e.ValoresUsuario(descripcion); !reflect.DeepEqual(got, []string{"uno", "dos"}) {
		t.Errorf("TXXX tras deshacer = %v", got)
	}
}

// Criterio 4 (fecha y número) en MP3.
func TestCrudasID3FechaYNumero(t *testing.T) {
	t.Run("fecha", func(t *testing.T) {
		ruta := mp3DePrueba(t, []framePrueba{{"TDRC", textoUTF8("1999-05-01")}})
		anio := 2001
		crudas, err := LeerCrudas(ruta, Cambios{Anio: &anio})
		if err != nil {
			t.Fatalf("LeerCrudas: %v", err)
		}
		if err := Escribir(ruta, Cambios{Anio: &anio}); err != nil {
			t.Fatalf("Escribir: %v", err)
		}
		if err := RestaurarCrudas(ruta, crudas); err != nil {
			t.Fatalf("RestaurarCrudas: %v", err)
		}
		e, err := id3.Leer(ruta)
		if err != nil {
			t.Fatalf("id3.Leer: %v", err)
		}
		if got := e.Texto("TDRC"); got != "1999-05-01" {
			t.Errorf("TDRC = %q", got)
		}
	})
	t.Run("numero", func(t *testing.T) {
		ruta := mp3DePrueba(t, []framePrueba{{"TRCK", textoUTF8("3/12")}})
		numero := 7
		crudas, err := LeerCrudas(ruta, Cambios{NumeroPista: &numero})
		if err != nil {
			t.Fatalf("LeerCrudas: %v", err)
		}
		if err := Escribir(ruta, Cambios{NumeroPista: &numero}); err != nil {
			t.Fatalf("Escribir: %v", err)
		}
		if err := RestaurarCrudas(ruta, crudas); err != nil {
			t.Fatalf("RestaurarCrudas: %v", err)
		}
		e, err := id3.Leer(ruta)
		if err != nil {
			t.Fatalf("id3.Leer: %v", err)
		}
		if got := e.Texto("TRCK"); got != "3/12" {
			t.Errorf("TRCK = %q", got)
		}
	})
}

// Criterio 5: cambiar ArtistaDisco quita el MBID por coherencia; deshacer lo
// devuelve.
func TestCrudasArtistaDiscoConservaMBID(t *testing.T) {
	t.Run("flac", func(t *testing.T) {
		ruta := flacDePrueba(t, []flac.Campo{
			{Clave: "ALBUMARTIST", Valor: "Viejo"},
			{Clave: "MUSICBRAINZ_ALBUMARTISTID", Valor: "mbid-viejo"},
		}, nil)
		nuevo := "Nuevo"
		cambios := Cambios{ArtistaDisco: &nuevo}
		crudas, err := LeerCrudas(ruta, cambios)
		if err != nil {
			t.Fatalf("LeerCrudas: %v", err)
		}
		if got := crudas.Valores[claveMBIDArtistaDisco]; !reflect.DeepEqual(got, []string{"mbid-viejo"}) {
			t.Fatalf("MBID capturado = %v", got)
		}
		if err := Escribir(ruta, cambios); err != nil {
			t.Fatalf("Escribir: %v", err)
		}
		fe, err := flac.Leer(ruta)
		if err != nil {
			t.Fatalf("flac.Leer: %v", err)
		}
		if got := fe.Comentarios.Valor("MUSICBRAINZ_ALBUMARTISTID"); got != "" {
			t.Fatalf("la coherencia debía quitar el MBID: %q", got)
		}
		if err := RestaurarCrudas(ruta, crudas); err != nil {
			t.Fatalf("RestaurarCrudas: %v", err)
		}
		fe, err = flac.Leer(ruta)
		if err != nil {
			t.Fatalf("flac.Leer final: %v", err)
		}
		if got := fe.Comentarios.Valor("ALBUMARTIST"); got != "Viejo" {
			t.Errorf("ALBUMARTIST = %q", got)
		}
		if got := fe.Comentarios.Valor("MUSICBRAINZ_ALBUMARTISTID"); got != "mbid-viejo" {
			t.Errorf("MBID = %q", got)
		}
	})
	t.Run("mp3", func(t *testing.T) {
		ruta := mp3DePrueba(t, []framePrueba{
			{"TPE2", textoUTF8("Viejo")},
			{"TXXX", txxx("MusicBrainz Album Artist Id", "mbid-viejo")},
		})
		nuevo := "Nuevo"
		cambios := Cambios{ArtistaDisco: &nuevo}
		crudas, err := LeerCrudas(ruta, cambios)
		if err != nil {
			t.Fatalf("LeerCrudas: %v", err)
		}
		if err := Escribir(ruta, cambios); err != nil {
			t.Fatalf("Escribir: %v", err)
		}
		if err := RestaurarCrudas(ruta, crudas); err != nil {
			t.Fatalf("RestaurarCrudas: %v", err)
		}
		e, err := id3.Leer(ruta)
		if err != nil {
			t.Fatalf("id3.Leer: %v", err)
		}
		if got := e.Texto("TPE2"); got != "Viejo" {
			t.Errorf("TPE2 = %q", got)
		}
		if got := e.TextoUsuario("MusicBrainz Album Artist Id"); got != "mbid-viejo" {
			t.Errorf("MBID = %q", got)
		}
	})
}

// Criterio 6: un campo que no existía, tras añadirlo y deshacer, desaparece.
func TestCrudasCampoQueNoExistiaDesaparece(t *testing.T) {
	t.Run("flac", func(t *testing.T) {
		ruta := flacDePrueba(t, []flac.Campo{{Clave: "TITLE", Valor: "Uno"}}, nil)
		genero := "Rock"
		crudas, err := LeerCrudas(ruta, Cambios{Genero: &genero})
		if err != nil {
			t.Fatalf("LeerCrudas: %v", err)
		}
		if got := crudas.Valores[claveGenero]; len(got) != 0 {
			t.Fatalf("GENRE debía entrar vacío: %v", got)
		}
		if err := Escribir(ruta, Cambios{Genero: &genero}); err != nil {
			t.Fatalf("Escribir: %v", err)
		}
		if err := RestaurarCrudas(ruta, crudas); err != nil {
			t.Fatalf("RestaurarCrudas: %v", err)
		}
		fe, err := flac.Leer(ruta)
		if err != nil {
			t.Fatalf("flac.Leer: %v", err)
		}
		if got := fe.Comentarios.Valores("GENRE"); len(got) != 0 {
			t.Errorf("GENRE debía desaparecer: %v", got)
		}
	})
	t.Run("mp3", func(t *testing.T) {
		ruta := mp3DePrueba(t, []framePrueba{{"TIT2", textoUTF8("Uno")}})
		genero := "Rock"
		crudas, err := LeerCrudas(ruta, Cambios{Genero: &genero})
		if err != nil {
			t.Fatalf("LeerCrudas: %v", err)
		}
		if err := Escribir(ruta, Cambios{Genero: &genero}); err != nil {
			t.Fatalf("Escribir: %v", err)
		}
		if err := RestaurarCrudas(ruta, crudas); err != nil {
			t.Fatalf("RestaurarCrudas: %v", err)
		}
		e, err := id3.Leer(ruta)
		if err != nil {
			t.Fatalf("id3.Leer: %v", err)
		}
		if got := e.Texto("TCON"); got != "" {
			t.Errorf("TCON debía desaparecer: %q", got)
		}
	})
}

// Criterio 7: ni el COMMENT ni la imagen incrustada cambian al editar y
// deshacer.
func TestCrudasNoTocaComentarioNiImagen(t *testing.T) {
	t.Run("flac", func(t *testing.T) {
		imagen := flac.Imagen{Tipo: flac.TipoPortada, Mime: "image/jpeg", Datos: []byte("jpeg")}
		ruta := flacDePrueba(t, []flac.Campo{
			{Clave: "TITLE", Valor: "Uno"},
			{Clave: "COMMENT", Valor: "no tocar"},
		}, []flac.Imagen{imagen})
		titulo := "Dos"
		crudas, err := LeerCrudas(ruta, Cambios{Titulo: &titulo})
		if err != nil {
			t.Fatalf("LeerCrudas: %v", err)
		}
		if err := Escribir(ruta, Cambios{Titulo: &titulo}); err != nil {
			t.Fatalf("Escribir: %v", err)
		}
		if err := RestaurarCrudas(ruta, crudas); err != nil {
			t.Fatalf("RestaurarCrudas: %v", err)
		}
		fe, err := flac.Leer(ruta)
		if err != nil {
			t.Fatalf("flac.Leer: %v", err)
		}
		if got := fe.Comentarios.Valores("COMMENT"); !reflect.DeepEqual(got, []string{"no tocar"}) {
			t.Errorf("COMMENT = %v", got)
		}
		if len(fe.Imagenes) != 1 || !bytes.Equal(fe.Imagenes[0].Datos, []byte("jpeg")) {
			t.Errorf("imágenes = %+v", fe.Imagenes)
		}
	})
	t.Run("mp3", func(t *testing.T) {
		comentario := append([]byte{3}, []byte("no tocar")...)
		imagen := apic(flac.TipoPortada, "image/jpeg", []byte("jpeg"))
		ruta := mp3DePrueba(t, []framePrueba{
			{"TIT2", textoUTF8("Uno")},
			{"COMM", comentario},
			{"APIC", imagen},
		})
		titulo := "Dos"
		crudas, err := LeerCrudas(ruta, Cambios{Titulo: &titulo})
		if err != nil {
			t.Fatalf("LeerCrudas: %v", err)
		}
		if err := Escribir(ruta, Cambios{Titulo: &titulo}); err != nil {
			t.Fatalf("Escribir: %v", err)
		}
		if err := RestaurarCrudas(ruta, crudas); err != nil {
			t.Fatalf("RestaurarCrudas: %v", err)
		}
		e, err := id3.Leer(ruta)
		if err != nil {
			t.Fatalf("id3.Leer: %v", err)
		}
		if got := frameDeTest(t, e, "COMM").Datos; !bytes.Equal(got, comentario) {
			t.Errorf("COMM = %v", got)
		}
		if got := frameDeTest(t, e, "APIC").Datos; !bytes.Equal(got, imagen) {
			t.Errorf("APIC = %v", got)
		}
	})
}

// Caso límite: un formato sin escritor no tiene crudas.
func TestCrudasFormatoNoSoportado(t *testing.T) {
	ruta := escribirFichero(t, "prueba.m4a", []byte("no es audio"))
	titulo := "X"
	if _, err := LeerCrudas(ruta, Cambios{Titulo: &titulo}); !errors.Is(err, ErrFormatoNoSoportado) {
		t.Fatalf("LeerCrudas = %v, se esperaba ErrFormatoNoSoportado", err)
	}
	if err := RestaurarCrudas(ruta, Crudas{Formato: "flac"}); !errors.Is(err, ErrFormatoNoSoportado) {
		t.Fatalf("RestaurarCrudas = %v, se esperaba ErrFormatoNoSoportado", err)
	}
}
