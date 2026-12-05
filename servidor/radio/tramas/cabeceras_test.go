package tramas

import (
	"testing"
	"time"
)

// Longitudes que anuncia la cabecera MP3 de referencia (128 kbps, 44,1 kHz),
// según lleve relleno o no.
const (
	longitudMP3SinRelleno = 417
	longitudMP3ConRelleno = 418
)

// Longitud de las tramas ADTS de prueba.
const longitudADTS = 100

// tramaMP3 arma una trama MPEG1 capa III 128 kbps 44,1 kHz (cabecera
// FF FB 90 00, o FF FB 92 00 con relleno) completada con ceros hasta la
// longitud que anuncia su cabecera.
func tramaMP3(relleno bool) []byte {
	cab := []byte{0xFF, 0xFB, 0x90, 0x00}
	longitud := longitudMP3SinRelleno
	if relleno {
		cab[2] = 0x92
		longitud = longitudMP3ConRelleno
	}
	return completar(cab, longitud)
}

// tramaADTS arma una trama ADTS de 48 kHz con el número de bloques y la
// longitud dados, con protección presente (CRC, cabecera de 9 bytes) o ausente
// (7 bytes), completada con ceros.
func tramaADTS(conCRC bool, rdb, longitud int) []byte {
	cab := make([]byte, tamCabeceraADTS)
	cab[0] = 0xFF
	cab[1] = 0xF1
	if conCRC {
		cab[1] = 0xF0
	}
	cab[2] = 0x40 | (3 << 2) // perfil AAC LC, índice de frecuencia 3 = 48 kHz
	cab[3] = byte((longitud >> 11) & 3)
	cab[4] = byte((longitud >> 3) & 0xFF)
	cab[5] = byte((longitud & 7) << 5)
	cab[6] = byte(rdb & 3)
	return completar(cab, longitud)
}

// completar devuelve una trama de la longitud pedida con la cabecera delante y
// ceros detrás.
func completar(cab []byte, longitud int) []byte {
	trama := make([]byte, longitud)
	copy(trama, cab)
	return trama
}

// flujoMP3 devuelve dos tramas MP3 seguidas, para que la sincronía se confirme.
func flujoMP3() []byte {
	return append(tramaMP3(false), tramaMP3(false)...)
}

// flujoADTS devuelve dos tramas ADTS de 48 kHz seguidas.
func flujoADTS() []byte {
	return append(tramaADTS(false, 0, longitudADTS), tramaADTS(false, 0, longitudADTS)...)
}

// Criterio 1 (y 9): la cabecera MP3 de referencia da longitud, frecuencia,
// duración y kbps exactos, con y sin relleno.
func TestLeerMP3Criterio1(t *testing.T) {
	casos := []struct {
		nombre   string
		relleno  bool
		longitud int
	}{
		{"sin relleno", false, longitudMP3SinRelleno},
		{"con relleno", true, longitudMP3ConRelleno},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			c, ok := leerMP3(tramaMP3(caso.relleno))
			if !ok {
				t.Fatalf("leerMP3 no aceptó la trama")
			}
			if c.longitud != caso.longitud {
				t.Errorf("longitud = %d, se esperaba %d", c.longitud, caso.longitud)
			}
			if c.frecuencia != 44100 {
				t.Errorf("frecuencia = %d, se esperaba 44100", c.frecuencia)
			}
			if esperada := 1152 * time.Second / 44100; c.duracion != esperada {
				t.Errorf("duración = %v, se esperaba %v", c.duracion, esperada)
			}
			if c.kbps != 128 {
				t.Errorf("kbps = %d, se esperaba 128", c.kbps)
			}
		})
	}
}

// Criterio 2: MPEG2 capa III a 22,05 kHz dura lo mismo (576 muestras).
func TestLeerMP3MPEG2Criterio2(t *testing.T) {
	cab := completar([]byte{0xFF, 0xF3, 0xC0, 0x00}, 417)
	c, ok := leerMP3(cab)
	if !ok {
		t.Fatalf("leerMP3 no aceptó la trama MPEG2")
	}
	if c.frecuencia != 22050 {
		t.Errorf("frecuencia = %d, se esperaba 22050", c.frecuencia)
	}
	if esperada := 576 * time.Second / 22050; c.duracion != esperada {
		t.Errorf("duración = %v, se esperaba %v", c.duracion, esperada)
	}
}

// Criterio 3: ADTS de 48 kHz con rdb=0 dura 21,333 ms y, con protección
// presente (cabecera de 9 bytes), la longitud es la que anuncia la cabecera.
func TestLeerADTSCriterio3(t *testing.T) {
	c, ok := leerADTS(tramaADTS(false, 0, longitudADTS))
	if !ok {
		t.Fatalf("leerADTS no aceptó la trama sin protección")
	}
	if c.frecuencia != 48000 {
		t.Errorf("frecuencia = %d, se esperaba 48000", c.frecuencia)
	}
	if c.longitud != longitudADTS {
		t.Errorf("longitud = %d, se esperaba %d", c.longitud, longitudADTS)
	}
	if esperada := 1024 * time.Second / 48000; c.duracion != esperada {
		t.Errorf("duración = %v, se esperaba %v", c.duracion, esperada)
	}

	c, ok = leerADTS(tramaADTS(true, 0, longitudADTS))
	if !ok {
		t.Fatalf("leerADTS no aceptó la trama con protección")
	}
	if c.longitud != longitudADTS {
		t.Errorf("longitud con protección = %d, se esperaba %d", c.longitud, longitudADTS)
	}

	// Una longitud menor que la cabecera (9 bytes con CRC) no vale.
	if _, ok := leerADTS(tramaADTS(true, 0, 8)); ok {
		t.Errorf("leerADTS aceptó una trama con longitud menor que su cabecera")
	}
}

// Criterio 8: el codec se decide por los bytes y, solo si no bastan, por el
// Content-Type.
func TestDetectarCodecCriterio8(t *testing.T) {
	conID3 := append([]byte("ID3\x03\x00\x00\x00\x00\x00\x00"), flujoMP3()...)
	casos := []struct {
		nombre      string
		contentType string
		primeros    []byte
		codec       Codec
		ok          bool
	}{
		{"aacp sin bytes por Content-Type", "audio/aacp", nil, AAC, true},
		{"mpeg sin bytes por Content-Type", "audio/mpeg", nil, MP3, true},
		{"ogg sin bytes se rechaza", "audio/ogg", make([]byte, 64), "", false},
		{"flujo MP3 por bytes", "application/octet-stream", flujoMP3(), MP3, true},
		{"flujo ADTS por bytes", "", flujoADTS(), AAC, true},
		{"MP3 tras etiqueta ID3", "application/octet-stream", conID3, MP3, true},
		{"los bytes MP3 ganan a un Content-Type AAC", "audio/aac", flujoMP3(), MP3, true},
		{"los bytes ganan a un Content-Type ogg", "audio/ogg", flujoMP3(), MP3, true},
		{"basura", "", make([]byte, 64), "", false},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			codec, ok := DetectarCodec(caso.contentType, caso.primeros)
			if ok != caso.ok || codec != caso.codec {
				t.Errorf("DetectarCodec(%q, %d bytes) = (%q, %v), se esperaba (%q, %v)",
					caso.contentType, len(caso.primeros), codec, ok, caso.codec, caso.ok)
			}
		})
	}
}

// Casos límite: cabeceras inválidas o truncadas no se aceptan.
func TestCabecerasInvalidas(t *testing.T) {
	if _, ok := leerMP3([]byte{0xFF, 0xFB, 0x90}); ok {
		t.Errorf("leerMP3 aceptó 3 bytes")
	}
	if _, ok := leerADTS([]byte{0xFF, 0xF1, 0x4C, 0, 0, 0}); ok {
		t.Errorf("leerADTS aceptó 6 bytes")
	}
	// Versión reservada (bits 4-3 = 01).
	if _, ok := leerMP3([]byte{0xFF, 0xEB, 0x90, 0x00}); ok {
		t.Errorf("leerMP3 aceptó la versión reservada")
	}
	// Capa reservada (bits 2-1 = 00).
	if _, ok := leerMP3([]byte{0xFF, 0xF9, 0x90, 0x00}); ok {
		t.Errorf("leerMP3 aceptó la capa reservada")
	}
	// Índice de bitrate 0 («libre»).
	if _, ok := leerMP3([]byte{0xFF, 0xFB, 0x00, 0x00}); ok {
		t.Errorf("leerMP3 aceptó el bitrate libre")
	}
	// Índice de frecuencia 3.
	if _, ok := leerMP3([]byte{0xFF, 0xFB, 0x9C, 0x00}); ok {
		t.Errorf("leerMP3 aceptó el índice de frecuencia reservado")
	}
	// Índice de frecuencia ADTS 13.
	if _, ok := leerADTS([]byte{0xFF, 0xF1, 0x74, 0, 0, 0, 0}); ok {
		t.Errorf("leerADTS aceptó el índice de frecuencia 13")
	}
}

// finEtiquetaID3 rechaza versiones fuera de 2-4 y tamaños no syncsafe.
func TestFinEtiquetaID3Valida(t *testing.T) {
	base := []byte("ID3\x03\x00\x00\x00\x00\x00\x00")
	if got := finEtiquetaID3(base); got != tamCabeceraID3 {
		t.Errorf("finEtiquetaID3 = %d, se esperaba %d", got, tamCabeceraID3)
	}
	for _, version := range []byte{0, 1, 5, 0xFF} {
		etiqueta := append([]byte(nil), base...)
		etiqueta[3] = version
		if got := finEtiquetaID3(etiqueta); got != 0 {
			t.Errorf("versión %d: finEtiquetaID3 = %d, se esperaba 0", version, got)
		}
	}
	for i := 6; i <= 9; i++ {
		etiqueta := append([]byte(nil), base...)
		etiqueta[i] = 0x80
		if got := finEtiquetaID3(etiqueta); got != 0 {
			t.Errorf("tamaño syncsafe con el bit alto en %d: finEtiquetaID3 = %d, se esperaba 0", i, got)
		}
	}
}

// TipoMIME traduce cada codec conocido.
func TestTipoMIME(t *testing.T) {
	if got := MP3.TipoMIME(); got != "audio/mpeg" {
		t.Errorf("MP3.TipoMIME() = %q, se esperaba audio/mpeg", got)
	}
	if got := AAC.TipoMIME(); got != "audio/aac" {
		t.Errorf("AAC.TipoMIME() = %q, se esperaba audio/aac", got)
	}
}
