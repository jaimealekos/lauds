package icy_test

import (
	"bytes"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"

	"lauds/modules/lauds/servidor/radio/icy"
)

// secuencia devuelve n bytes correlativos, para reconocer el audio sin
// depender de datos concretos.
func secuencia(n int) []byte {
	datos := make([]byte, n)
	for i := range datos {
		datos[i] = byte(i)
	}
	return datos
}

// metadatos arma un bloque ICY con un StreamTitle y relleno NUL hasta múltiplo
// de 16, precedido del byte L.
func metadatos(titulo string) []byte {
	crudo := []byte("StreamTitle='" + titulo + "';")
	relleno := (16 - len(crudo)%16) % 16
	crudo = append(crudo, make([]byte, relleno)...)
	return append([]byte{byte(len(crudo) / 16)}, crudo...)
}

// ciclo arma un ciclo ICY: el audio y su bloque de metadatos.
func ciclo(audio []byte, titulo string) []byte {
	salida := append([]byte{}, audio...)
	return append(salida, metadatos(titulo)...)
}

// leerConBuffer lee r entero usando un búfer del tamaño indicado.
func leerConBuffer(r io.Reader, tam int) ([]byte, error) {
	var salida []byte
	buf := make([]byte, tam)
	for {
		n, err := r.Read(buf)
		salida = append(salida, buf[:n]...)
		if err == io.EOF {
			return salida, nil
		}
		if err != nil {
			return salida, err
		}
	}
}

// Criterio 1: audio contiguo exacto y solo los títulos que cambian.
func TestAudioContiguoYTitulosRepetidos(t *testing.T) {
	audio := secuencia(48)
	var flujo []byte
	flujo = append(flujo, ciclo(audio[0:16], "A")...)
	flujo = append(flujo, ciclo(audio[16:32], "A")...)
	flujo = append(flujo, ciclo(audio[32:48], "B")...)

	var titulos []string
	lector := icy.NuevoLector(bytes.NewReader(flujo), 16, func(t string) {
		titulos = append(titulos, t)
	})
	salida, err := io.ReadAll(lector)
	if err != nil {
		t.Fatalf("ReadAll devolvió error: %v", err)
	}
	if !bytes.Equal(salida, audio) {
		t.Fatalf("audio = %v, se esperaba %v", salida, audio)
	}
	if !reflect.DeepEqual(titulos, []string{"A", "B"}) {
		t.Fatalf("títulos = %v, se esperaba [A B]", titulos)
	}
}

// Criterio 2: búferes de 1 y 7 bytes dan el mismo audio que uno grande.
func TestLecturasTroceadasDanElMismoAudio(t *testing.T) {
	audio := secuencia(48)
	var flujo []byte
	flujo = append(flujo, ciclo(audio[0:16], "A")...)
	flujo = append(flujo, ciclo(audio[16:32], "B")...)
	flujo = append(flujo, ciclo(audio[32:48], "C")...)

	referencia, err := leerConBuffer(icy.NuevoLector(bytes.NewReader(flujo), 16, func(string) {}), 4096)
	if err != nil {
		t.Fatalf("lectura grande: %v", err)
	}
	for _, tam := range []int{1, 7} {
		salida, err := leerConBuffer(icy.NuevoLector(bytes.NewReader(flujo), 16, func(string) {}), tam)
		if err != nil {
			t.Fatalf("búfer de %d bytes: %v", tam, err)
		}
		if !bytes.Equal(salida, referencia) {
			t.Fatalf("búfer de %d bytes: audio distinto al de la lectura grande", tam)
		}
		if !bytes.Equal(salida, audio) {
			t.Fatalf("búfer de %d bytes: audio = %v, se esperaba %v", tam, salida, audio)
		}
	}
}

// Criterio 3: L=0 no llama a alTitulo.
func TestLargoCeroNoLlamaAlTitulo(t *testing.T) {
	audio := secuencia(32)
	var flujo []byte
	flujo = append(flujo, ciclo(audio[0:16], "A")...)
	flujo = append(flujo, audio[16:32]...)
	flujo = append(flujo, 0x00)

	var titulos []string
	lector := icy.NuevoLector(bytes.NewReader(flujo), 16, func(t string) {
		titulos = append(titulos, t)
	})
	salida, err := io.ReadAll(lector)
	if err != nil {
		t.Fatalf("ReadAll devolvió error: %v", err)
	}
	if !bytes.Equal(salida, audio) {
		t.Fatalf("audio = %v, se esperaba %v", salida, audio)
	}
	if !reflect.DeepEqual(titulos, []string{"A"}) {
		t.Fatalf("títulos = %v, se esperaba [A]", titulos)
	}
}

// Criterio 7: metaint <= 0 copia literal y no interpreta metadatos.
func TestMetaintNoPositivoCopiaLiteral(t *testing.T) {
	flujo := append(secuencia(64), []byte("StreamTitle='X';")...)
	for _, metaint := range []int{0, -5} {
		llamadas := 0
		lector := icy.NuevoLector(bytes.NewReader(flujo), metaint, func(string) { llamadas++ })
		salida, err := io.ReadAll(lector)
		if err != nil {
			t.Fatalf("metaint=%d: ReadAll devolvió error: %v", metaint, err)
		}
		if !bytes.Equal(salida, flujo) {
			t.Fatalf("metaint=%d: copia distinta", metaint)
		}
		if llamadas != 0 {
			t.Fatalf("metaint=%d: alTitulo llamado %d veces", metaint, llamadas)
		}
	}
}

// Criterio: un metaint por encima de 64 KiB se rechaza con error explícito.
func TestMetaintDemasiadoGrande(t *testing.T) {
	lector := icy.NuevoLector(bytes.NewReader(secuencia(32)), (64<<10)+1, func(string) {})
	n, err := lector.Read(make([]byte, 16))
	if n != 0 {
		t.Fatalf("Read devolvió %d bytes, se esperaban 0", n)
	}
	if err == nil || !strings.Contains(err.Error(), "icy-metaint demasiado grande") {
		t.Fatalf("error = %v, se esperaba el aviso de metaint grande", err)
	}
	if !strings.Contains(err.Error(), "65537") {
		t.Fatalf("error = %v, se esperaba el valor 65537", err)
	}
}

// Criterio 8: flujo cortado a mitad de bloque entrega el audio que sí llegó
// (al vuelo) y luego el error de r.
func TestFlujoCortadoAMitadDeBloque(t *testing.T) {
	audio := secuencia(32)
	var flujo []byte
	flujo = append(flujo, ciclo(audio[0:16], "A")...)
	flujo = append(flujo, audio[16:23]...) // 7 de los 16 bytes del segundo bloque

	lector := icy.NuevoLector(bytes.NewReader(flujo), 16, func(string) {})
	var (
		salida []byte
		ultimo error
		buf    = make([]byte, 4096)
	)
	for {
		n, err := lector.Read(buf)
		salida = append(salida, buf[:n]...)
		if err != nil {
			ultimo = err
			break
		}
	}
	if !bytes.Equal(salida, audio[0:23]) {
		t.Fatalf("audio = %v, se esperaba %v", salida, audio[0:23])
	}
	if !errors.Is(ultimo, io.EOF) {
		t.Fatalf("error = %v, se esperaba io.EOF", ultimo)
	}
}

// Criterio 1 (corrección): el audio se entrega al vuelo, sin esperar a completar
// un bloque entero de metaint bytes.
func TestAudioAlVueloNoEsperaAlBloque(t *testing.T) {
	audio := secuencia(100)
	lector := icy.NuevoLector(bytes.NewReader(audio), 64<<10, func(string) {})
	salida, err := io.ReadAll(lector)
	if err != nil {
		t.Fatalf("ReadAll devolvió error: %v", err)
	}
	if !bytes.Equal(salida, audio) {
		t.Fatalf("audio = %v, se esperaba entregar los 100 bytes sin esperar al bloque de 64 KB", salida)
	}
}

// Corrección 8: un StreamTitle vacío limpia el vigente sin romper la
// deduplicación: A, vacío, vacío, A vuelve a avisar.
func TestTituloVacioLimpiaElVigente(t *testing.T) {
	audio := secuencia(64)
	var flujo []byte
	flujo = append(flujo, ciclo(audio[0:16], "A")...)
	flujo = append(flujo, ciclo(audio[16:32], "")...)
	flujo = append(flujo, ciclo(audio[32:48], "")...)
	flujo = append(flujo, ciclo(audio[48:64], "A")...)

	var titulos []string
	lector := icy.NuevoLector(bytes.NewReader(flujo), 16, func(t string) {
		titulos = append(titulos, t)
	})
	salida, err := io.ReadAll(lector)
	if err != nil {
		t.Fatalf("ReadAll devolvió error: %v", err)
	}
	if !bytes.Equal(salida, audio) {
		t.Fatalf("audio = %v, se esperaba %v", salida, audio)
	}
	if !reflect.DeepEqual(titulos, []string{"A", "", "A"}) {
		t.Fatalf("títulos = %q, se esperaba [A  A]", titulos)
	}
}

// Criterio 4 y casos límite de ExtraerTitulo.
func TestExtraerTitulo(t *testing.T) {
	casos := []struct {
		nombre string
		bloque string
		espera string
	}{
		{"titulo con comilla y url", "StreamTitle='It's Me - Band';StreamUrl='';", "It's Me - Band"},
		{"sin punto y coma final", "StreamTitle='Solo'", "Solo"},
		{"bloque sin StreamTitle", "StreamUrl='http://x';", ""},
		{"titulo vacio", "StreamTitle='';", ""},
		{"solo guiones y espacios", "StreamTitle=' - ';", ""},
		{"solo digitos", "StreamTitle='12345';", ""},
	}
	for _, caso := range casos {
		if got := icy.ExtraerTitulo([]byte(caso.bloque)); got != caso.espera {
			t.Errorf("%s: ExtraerTitulo = %q, se esperaba %q", caso.nombre, got, caso.espera)
		}
	}
}

// Criterio 5: los bytes altos de Windows-1252 (0x80–0x9F) usan su tabla, no
// Latin-1: 0x92 es la comilla tipográfica derecha.
func TestExtraerTituloWindows1252(t *testing.T) {
	crudo := []byte{0x49, 0x74, 0x92, 0x73} // "It’s"
	bloque := append([]byte("StreamTitle='"), crudo...)
	bloque = append(bloque, []byte("';")...)
	if got := icy.ExtraerTitulo(bloque); got != "It\u2019s" {
		t.Errorf("Windows-1252: ExtraerTitulo = %q, se esperaba %q", got, "It\u2019s")
	}
}

// Criterio 5: Latin-1 se pasa a UTF-8 y el UTF-8 válido no se toca.
func TestExtraerTituloLatin1(t *testing.T) {
	latino := []byte{0x43, 0x61, 0x6e, 0x63, 0x69, 0xf3, 0x6e} // "Canción" en Windows-1252
	bloqueLatin := append([]byte("StreamTitle='"), latino...)
	bloqueLatin = append(bloqueLatin, []byte("';")...)
	if got := icy.ExtraerTitulo(bloqueLatin); got != "Canción" {
		t.Errorf("Latin-1: ExtraerTitulo = %q, se esperaba %q", got, "Canción")
	}

	bloqueUTF8 := append([]byte("StreamTitle='"), []byte("Canción")...)
	bloqueUTF8 = append(bloqueUTF8, []byte("';")...)
	if got := icy.ExtraerTitulo(bloqueUTF8); got != "Canción" {
		t.Errorf("UTF-8: ExtraerTitulo = %q, se esperaba %q", got, "Canción")
	}
}
