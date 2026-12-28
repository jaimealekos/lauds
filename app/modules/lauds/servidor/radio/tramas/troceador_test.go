package tramas

import (
	"math/rand"
	"testing"
	"time"
)

// recoger lee del troceador hasta que no haya más elementos.
func recoger(t *testing.T, tr *Troceador) []Elemento {
	t.Helper()
	var elementos []Elemento
	for {
		el, ok := tr.Siguiente()
		if !ok {
			return elementos
		}
		elementos = append(elementos, el)
	}
}

// Criterio 1: tres tramas MP3 escritas byte a byte dan tres tramas con su
// longitud y duración, y Kbps conserva el de la última.
func TestTroceadorMP3Criterio1(t *testing.T) {
	flujo := [][]byte{tramaMP3(false), tramaMP3(true), tramaMP3(false)}
	tr := NuevoTroceador(MP3)
	for _, trama := range flujo {
		for _, b := range trama {
			tr.Escribir([]byte{b})
		}
	}

	elementos := recoger(t, tr)
	if len(elementos) != len(flujo) {
		t.Fatalf("elementos = %d, se esperaban %d", len(elementos), len(flujo))
	}
	largos := []int{longitudMP3SinRelleno, longitudMP3ConRelleno, longitudMP3SinRelleno}
	esperada := 1152 * time.Second / 44100
	for i, el := range elementos {
		if el.Trama == nil {
			t.Fatalf("elemento %d no es una trama: %+v", i, el)
		}
		if len(el.Trama.Datos) != largos[i] {
			t.Errorf("elemento %d: longitud = %d, se esperaba %d", i, len(el.Trama.Datos), largos[i])
		}
		if el.Trama.Duracion != esperada {
			t.Errorf("elemento %d: duración = %v, se esperaba %v", i, el.Trama.Duracion, esperada)
		}
	}
	if tr.Kbps() != 128 {
		t.Errorf("Kbps() = %d, se esperaba 128", tr.Kbps())
	}
}

// Criterio 4: 1000 bytes de basura aleatoria delante no producen tramas falsas
// ni impiden leer las tres de verdad.
func TestTroceadorBasuraCriterio4(t *testing.T) {
	basura := make([]byte, 1000)
	r := rand.New(rand.NewSource(1))
	for i := range basura {
		basura[i] = byte(r.Intn(256))
	}
	flujo := append([]byte{}, basura...)
	for i := 0; i < 3; i++ {
		flujo = append(flujo, tramaMP3(false)...)
	}

	tr := NuevoTroceador(MP3)
	tr.Escribir(flujo)
	elementos := recoger(t, tr)
	if len(elementos) != 3 {
		t.Fatalf("elementos = %d, se esperaban 3", len(elementos))
	}
	for i, el := range elementos {
		if el.Trama == nil || len(el.Trama.Datos) != longitudMP3SinRelleno {
			t.Errorf("elemento %d no es una trama de %d bytes: %+v", i, longitudMP3SinRelleno, el)
		}
	}
}

// Criterio 5: una sola trama sin la siguiente no se entrega hasta que llega la
// cabecera que la confirma.
func TestTroceadorEsperaSiguienteCriterio5(t *testing.T) {
	tr := NuevoTroceador(MP3)
	tr.Escribir(tramaMP3(false))
	if _, ok := tr.Siguiente(); ok {
		t.Fatalf("Siguiente devolvió una trama sin poder confirmar la siguiente")
	}
	tr.Escribir(tramaMP3(false))
	el, ok := tr.Siguiente()
	if !ok || el.Trama == nil {
		t.Fatalf("Siguiente no devolvió la trama confirmada: %+v", el)
	}
	if len(el.Trama.Datos) != longitudMP3SinRelleno {
		t.Errorf("longitud = %d, se esperaba %d", len(el.Trama.Datos), longitudMP3SinRelleno)
	}
}

// Criterio 6: una etiqueta ID3 entre dos tramas sale como título entre ambas.
func TestTroceadorID3Criterio6(t *testing.T) {
	flujo := append([]byte{}, tramaMP3(false)...)
	flujo = append(flujo, etiquetaID3v23("Song", "Artist")...)
	flujo = append(flujo, tramaMP3(false)...)

	tr := NuevoTroceador(MP3)
	tr.Escribir(flujo)
	elementos := recoger(t, tr)
	if len(elementos) != 3 {
		t.Fatalf("elementos = %d, se esperaban 3", len(elementos))
	}
	if elementos[0].Trama == nil {
		t.Errorf("el primer elemento no es una trama: %+v", elementos[0])
	}
	if elementos[1].Titulo != "Artist - Song" {
		t.Errorf("título = %q, se esperaba %q", elementos[1].Titulo, "Artist - Song")
	}
	if elementos[2].Trama == nil {
		t.Errorf("el tercer elemento no es una trama: %+v", elementos[2])
	}
}

// Criterio 3: ADTS a 48 kHz, con y sin protección, da la duración y longitud
// que anuncia su cabecera.
func TestTroceadorADTS(t *testing.T) {
	for _, conCRC := range []bool{false, true} {
		flujo := append(tramaADTS(conCRC, 0, longitudADTS), tramaADTS(conCRC, 0, longitudADTS)...)
		tr := NuevoTroceador(AAC)
		tr.Escribir(flujo)

		el, ok := tr.Siguiente()
		if !ok || el.Trama == nil {
			t.Fatalf("conCRC=%v: Siguiente no devolvió la trama: %+v", conCRC, el)
		}
		if len(el.Trama.Datos) != longitudADTS {
			t.Errorf("conCRC=%v: longitud = %d, se esperaba %d", conCRC, len(el.Trama.Datos), longitudADTS)
		}
		if esperada := 1024 * time.Second / 48000; el.Trama.Duracion != esperada {
			t.Errorf("conCRC=%v: duración = %v, se esperaba %v", conCRC, el.Trama.Duracion, esperada)
		}
	}
}

// El troceador no retiene más de 1 MB sin sincronizar y, aun así, luego
// encuentra las tramas.
func TestTroceadorTopePendiente(t *testing.T) {
	tr := NuevoTroceador(MP3)
	tr.Escribir(make([]byte, topePendiente+1000))
	if span := len(tr.pendiente) - tr.inicio; span > topePendiente {
		t.Errorf("pendiente = %d bytes, se esperaba como mucho %d", span, topePendiente)
	}

	tr.Escribir(tramaMP3(false))
	tr.Escribir(tramaMP3(false))
	if elementos := recoger(t, tr); len(elementos) != 2 {
		t.Errorf("elementos = %d, se esperaban 2", len(elementos))
	}
}

// Una etiqueta ID3 que declara más bytes que el tope de pendiente es basura: se
// descarta byte a byte y se siguen encontrando las tramas.
func TestTroceadorID3SobreTope(t *testing.T) {
	cab := []byte("ID3\x03\x00\x00\x7F\x7F\x7F\x7F") // total > topePendiente
	flujo := append([]byte{}, cab...)
	flujo = append(flujo, tramaMP3(false)...)
	flujo = append(flujo, tramaMP3(false)...)

	tr := NuevoTroceador(MP3)
	tr.Escribir(flujo)
	if elementos := recoger(t, tr); len(elementos) != 2 {
		t.Errorf("elementos = %d, se esperaban 2", len(elementos))
	}
}

// etiquetaID3v23 arma una etiqueta ID3v2.3 con TIT2 y TPE1 en ISO-8859-1.
func etiquetaID3v23(titulo, interprete string) []byte {
	var cuerpo []byte
	if interprete != "" {
		cuerpo = append(cuerpo, marcoID3v23("TPE1", interprete)...)
	}
	if titulo != "" {
		cuerpo = append(cuerpo, marcoID3v23("TIT2", titulo)...)
	}
	cab := []byte("ID3\x03\x00\x00")
	cab = append(cab,
		byte(len(cuerpo)>>21&0x7F),
		byte(len(cuerpo)>>14&0x7F),
		byte(len(cuerpo)>>7&0x7F),
		byte(len(cuerpo)&0x7F),
	)
	return append(cab, cuerpo...)
}

// marcoID3v23 arma un marco de texto ID3v2.3 con codificación ISO-8859-1.
func marcoID3v23(id, texto string) []byte {
	cuerpo := append([]byte{0}, []byte(texto)...)
	m := append([]byte(id),
		byte(len(cuerpo)>>24), byte(len(cuerpo)>>16),
		byte(len(cuerpo)>>8), byte(len(cuerpo)),
		0, 0,
	)
	return append(m, cuerpo...)
}
