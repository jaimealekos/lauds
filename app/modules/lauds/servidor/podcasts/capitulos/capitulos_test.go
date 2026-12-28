package capitulos_test

import (
	"bytes"
	"encoding/binary"
	"reflect"
	"strings"
	"testing"

	"lauds/modules/lauds/servidor/podcasts/capitulos"
)

// syncsafe4 empaqueta un entero en 4 bytes de 7 bits, como ID3v2.4.
func syncsafe4(n int) []byte {
	return []byte{byte(n>>21) & 0x7F, byte(n>>14) & 0x7F, byte(n>>7) & 0x7F, byte(n) & 0x7F}
}

// marco arma un marco ID3 con su id y su cuerpo.
func marco(id string, cuerpo []byte, version byte) []byte {
	cabecera := make([]byte, 10)
	copy(cabecera[:4], id)
	if version == 4 {
		copy(cabecera[4:8], syncsafe4(len(cuerpo)))
	} else {
		binary.BigEndian.PutUint32(cabecera[4:8], uint32(len(cuerpo)))
	}
	return append(cabecera, cuerpo...)
}

// chapConTIT2 arma el cuerpo de un marco CHAP con los offsets y el cuerpo del
// TIT2 (codificación incluida) que se indiquen.
func chapConTIT2(inicioMs, offsetIni, offsetFin uint32, cuerpoTitulo []byte, version byte) []byte {
	var b bytes.Buffer
	b.WriteString("chp1")
	b.WriteByte(0)
	cuatro := make([]byte, 4)
	binary.BigEndian.PutUint32(cuatro, inicioMs)
	b.Write(cuatro)
	binary.BigEndian.PutUint32(cuatro, inicioMs+1000)
	b.Write(cuatro)
	binary.BigEndian.PutUint32(cuatro, offsetIni)
	b.Write(cuatro)
	binary.BigEndian.PutUint32(cuatro, offsetFin)
	b.Write(cuatro)
	b.Write(marco("TIT2", cuerpoTitulo, version))
	return b.Bytes()
}

// chap arma el cuerpo de un marco CHAP con su TIT2 en UTF-8 y offsets -1.
func chap(inicioMs uint32, titulo string, version byte) []byte {
	cuerpoTitulo := append([]byte{3}, []byte(titulo)...) // UTF-8
	return chapConTIT2(inicioMs, 0xFFFFFFFF, 0xFFFFFFFF, cuerpoTitulo, version)
}

// etiqueta arma una etiqueta ID3v2 completa con los marcos dados.
func etiqueta(version byte, marcos ...[]byte) []byte {
	cuerpo := bytes.Join(marcos, nil)
	cabecera := make([]byte, 10)
	copy(cabecera[:3], "ID3")
	cabecera[3] = version
	// El tamaño de la cabecera de la etiqueta es syncsafe en todas las versiones.
	copy(cabecera[6:10], syncsafe4(len(cuerpo)))
	return append(cabecera, cuerpo...)
}

// TestLeerJSON cubre el orden por tiempo y el descarte de los toc:false.
func TestLeerJSON(t *testing.T) {
	const documento = `{"version":"1.2.0","chapters":[
		{"startTime":120,"title":"Segundo","img":"https://x/2.jpg","url":"https://x/2"},
		{"startTime":0,"title":"Primero","toc":true},
		{"startTime":60,"title":"Oculto","toc":false},
		{"startTime":30,"title":"Medio"}
	]}`
	obtenidos, err := capitulos.LeerJSON(strings.NewReader(documento))
	if err != nil {
		t.Fatalf("LeerJSON devolvió error: %v", err)
	}
	if len(obtenidos) != 3 {
		t.Fatalf("capítulos = %d, se esperaban 3 (el toc:false se descarta)", len(obtenidos))
	}
	esperados := []capitulos.Capitulo{
		{T: 0, Titulo: "Primero"},
		{T: 30, Titulo: "Medio"},
		{T: 120, Titulo: "Segundo", Imagen: "https://x/2.jpg", URL: "https://x/2"},
	}
	if !reflect.DeepEqual(obtenidos, esperados) {
		t.Errorf("capítulos = %+v, se esperaban %+v", obtenidos, esperados)
	}
}

// TestLeerJSONSinCapitulos cubre un JSON sin capítulos: lista vacía.
func TestLeerJSONSinCapitulos(t *testing.T) {
	obtenidos, err := capitulos.LeerJSON(strings.NewReader(`{"chapters":[]}`))
	if err != nil {
		t.Fatalf("LeerJSON devolvió error: %v", err)
	}
	if len(obtenidos) != 0 {
		t.Errorf("capítulos = %+v, se esperaba vacío", obtenidos)
	}
}

// TestLeerJSONRoto cubre que un JSON inválido da error en castellano.
func TestLeerJSONRoto(t *testing.T) {
	if _, err := capitulos.LeerJSON(strings.NewReader("no es json")); err == nil {
		t.Fatal("se esperaba error")
	}
}

// TestLeerID3v23 cubre los marcos CHAP de una etiqueta ID3v2.3, con su TIT2 y
// ordenados por tiempo.
func TestLeerID3v23(t *testing.T) {
	tag := etiqueta(3,
		marco("CHAP", chap(20000, "Segundo", 3), 3),
		marco("CHAP", chap(5000, "Primero", 3), 3),
	)
	obtenidos, err := capitulos.LeerID3(bytes.NewReader(tag), int64(len(tag)))
	if err != nil {
		t.Fatalf("LeerID3 devolvió error: %v", err)
	}
	esperados := []capitulos.Capitulo{
		{T: 5, Titulo: "Primero"},
		{T: 20, Titulo: "Segundo"},
	}
	if !reflect.DeepEqual(obtenidos, esperados) {
		t.Errorf("capítulos = %+v, se esperaban %+v", obtenidos, esperados)
	}
}

// TestLeerID3v24 cubre los marcos CHAP de una etiqueta ID3v2.4 (tamaños
// syncsafe).
func TestLeerID3v24(t *testing.T) {
	tag := etiqueta(4,
		marco("CHAP", chap(0, "Intro", 4), 4),
		marco("CHAP", chap(90000, "Final", 4), 4),
	)
	obtenidos, err := capitulos.LeerID3(bytes.NewReader(tag), int64(len(tag)))
	if err != nil {
		t.Fatalf("LeerID3 devolvió error: %v", err)
	}
	if len(obtenidos) != 2 || obtenidos[0].T != 0 || obtenidos[0].Titulo != "Intro" || obtenidos[1].T != 90 || obtenidos[1].Titulo != "Final" {
		t.Errorf("capítulos = %+v", obtenidos)
	}
}

// TestLeerID3SinTitulo cubre un CHAP sin TIT2: el capítulo sale igual, sin
// título.
func TestLeerID3SinTitulo(t *testing.T) {
	var b bytes.Buffer
	b.WriteString("chp1")
	b.WriteByte(0)
	cuatro := make([]byte, 4)
	binary.BigEndian.PutUint32(cuatro, 1000)
	b.Write(cuatro)
	b.Write(cuatro)
	tag := etiqueta(3, marco("CHAP", b.Bytes(), 3))

	obtenidos, err := capitulos.LeerID3(bytes.NewReader(tag), int64(len(tag)))
	if err != nil {
		t.Fatalf("LeerID3 devolvió error: %v", err)
	}
	if len(obtenidos) != 1 || obtenidos[0].T != 1 || obtenidos[0].Titulo != "" {
		t.Errorf("capítulos = %+v", obtenidos)
	}
}

// TestLeerID3SinEtiqueta cubre audio sin ID3: lista vacía, no error.
func TestLeerID3SinEtiqueta(t *testing.T) {
	datos := []byte("esto no es una etiqueta ID3")
	obtenidos, err := capitulos.LeerID3(bytes.NewReader(datos), int64(len(datos)))
	if err != nil {
		t.Fatalf("LeerID3 devolvió error: %v", err)
	}
	if len(obtenidos) != 0 {
		t.Errorf("capítulos = %+v, se esperaba vacío", obtenidos)
	}
}

// TestLeerID3Truncado cubre que un fichero más corto de lo que declara la
// etiqueta no revienta.
func TestLeerID3Truncado(t *testing.T) {
	tag := etiqueta(3, marco("CHAP", chap(0, "Corto", 3), 3))
	// Solo la cabecera: el tamaño declarado no cabe.
	obtenidos, err := capitulos.LeerID3(bytes.NewReader(tag), int64(len(tag)))
	if err != nil {
		t.Fatalf("LeerID3 devolvió error: %v", err)
	}
	truncados, err := capitulos.LeerID3(bytes.NewReader(tag[:12]), 12)
	if err != nil {
		t.Fatalf("LeerID3 truncado devolvió error: %v", err)
	}
	if len(obtenidos) == 0 {
		t.Errorf("el fichero entero debería dar capítulos")
	}
	if len(truncados) != 0 {
		t.Errorf("el fichero truncado debería dar lista vacía, no %+v", truncados)
	}
}

// TestLeerID3Tope cubre que una etiqueta que pasa de 4 MB se rechaza sin leerla
// entera.
func TestLeerID3Tope(t *testing.T) {
	cabecera := make([]byte, 10)
	copy(cabecera[:3], "ID3")
	cabecera[3] = 3
	const tamano = 5 << 20
	copy(cabecera[6:10], syncsafe4(tamano))
	if _, err := capitulos.LeerID3(bytes.NewReader(cabecera), tamano+10); err == nil {
		t.Fatal("se esperaba error por pasar de 4 MB")
	}
}

// TestLeerID3OffsetsDistintos cubre un CHAP con offsets reales (no 0xFFFFFFFF):
// los subframas empiezan igualmente 16 bytes después del inicio.
func TestLeerID3OffsetsDistintos(t *testing.T) {
	cuerpo := chapConTIT2(30000, 0x00001000, 0x00002000, append([]byte{3}, []byte("Capítulo")...), 3)
	tag := etiqueta(3, marco("CHAP", cuerpo, 3))
	obtenidos, err := capitulos.LeerID3(bytes.NewReader(tag), int64(len(tag)))
	if err != nil {
		t.Fatalf("LeerID3 devolvió error: %v", err)
	}
	esperados := []capitulos.Capitulo{{T: 30, Titulo: "Capítulo"}}
	if !reflect.DeepEqual(obtenidos, esperados) {
		t.Errorf("capítulos = %+v, se esperaban %+v", obtenidos, esperados)
	}
}

// TestLeerID3TIT2ISO cubre un TIT2 con codificación 0 (ISO-8859-1).
func TestLeerID3TIT2ISO(t *testing.T) {
	cuerpo := chapConTIT2(1000, 0xFFFFFFFF, 0xFFFFFFFF, append([]byte{0}, []byte("Caf\xe9")...), 3)
	tag := etiqueta(3, marco("CHAP", cuerpo, 3))
	obtenidos, err := capitulos.LeerID3(bytes.NewReader(tag), int64(len(tag)))
	if err != nil {
		t.Fatalf("LeerID3 devolvió error: %v", err)
	}
	if len(obtenidos) != 1 || obtenidos[0].Titulo != "Café" {
		t.Errorf("capítulos = %+v, se esperaba Café", obtenidos)
	}
}

// TestLeerID3TIT2UTF16 cubre un TIT2 con codificación 1 (UTF-16 con BOM).
func TestLeerID3TIT2UTF16(t *testing.T) {
	cuerpoTitulo := []byte{1, 0xFF, 0xFE} // codificación 1 + BOM little-endian
	for _, unidad := range []uint16{'N', 'i', 0xF1, 'o'} {
		cuerpoTitulo = append(cuerpoTitulo, byte(unidad), byte(unidad>>8))
	}
	cuerpo := chapConTIT2(2000, 0xFFFFFFFF, 0xFFFFFFFF, cuerpoTitulo, 3)
	tag := etiqueta(3, marco("CHAP", cuerpo, 3))
	obtenidos, err := capitulos.LeerID3(bytes.NewReader(tag), int64(len(tag)))
	if err != nil {
		t.Fatalf("LeerID3 devolvió error: %v", err)
	}
	if len(obtenidos) != 1 || obtenidos[0].Titulo != "Niño" {
		t.Errorf("capítulos = %+v, se esperaba Niño", obtenidos)
	}
}

// TestLeerJSONTope cubre que un JSON de capítulos que pasa de 1 MB da error.
func TestLeerJSONTope(t *testing.T) {
	_, err := capitulos.LeerJSON(strings.NewReader(strings.Repeat("a", 1<<20+1)))
	if err == nil || !strings.Contains(err.Error(), "pasa de 1 MB") {
		t.Fatalf("err = %v, se esperaba el error del tope de 1 MB", err)
	}
}
