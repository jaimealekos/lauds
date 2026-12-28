package hls

import (
	"bytes"
	"errors"
	"testing"

	"lauds/modules/lauds/servidor/radio/tramas"
)

// PID usados por el contenedor de prueba.
const (
	pidPMTprueba   = 0x100
	pidAudioprueba = 0x101
	pidID3prueba   = 0x102
)

// Criterio 4: diez tramas ADTS y un ID3 con TIT2 «X» dan el audio exacto, el
// título y el codec AAC.
func TestDemuxAudioYTituloCriterio4(t *testing.T) {
	flujo := tramasPrueba(10)
	esperado := concatenar(flujo)

	d := NuevoDemux()
	if err := d.Escribir(construirTS(flujo, "X")); err != nil {
		t.Fatalf("Escribir devolvió %v", err)
	}

	if audio := d.Audio(); !bytes.Equal(audio, esperado) {
		t.Errorf("audio de %d bytes, se esperaban %d", len(audio), len(esperado))
	}
	if titulos := d.Titulos(); len(titulos) != 1 || titulos[0] != "X" {
		t.Errorf("títulos = %q, se esperaba [X]", titulos)
	}
	if codec, ok := d.Codec(); !ok || codec != tramas.AAC {
		t.Errorf("codec = %q, %v; se esperaba AAC", codec, ok)
	}
}

// Criterio 4 (troceo): los mismos bytes en pedazos de 100 dan lo mismo.
func TestDemuxTroceadoCriterio4(t *testing.T) {
	flujo := tramasPrueba(10)
	esperado := concatenar(flujo)
	ts := construirTS(flujo, "X")

	d := NuevoDemux()
	for i := 0; i < len(ts); i += 100 {
		fin := i + 100
		if fin > len(ts) {
			fin = len(ts)
		}
		if err := d.Escribir(ts[i:fin]); err != nil {
			t.Fatalf("Escribir (trozo %d) devolvió %v", i, err)
		}
	}

	if audio := d.Audio(); !bytes.Equal(audio, esperado) {
		t.Errorf("audio troceado de %d bytes, se esperaban %d", len(audio), len(esperado))
	}
	if titulos := d.Titulos(); len(titulos) != 1 || titulos[0] != "X" {
		t.Errorf("títulos = %q, se esperaba [X]", titulos)
	}
}

// Recriterio: cinco bytes de basura delante no impiden leer el flujo.
func TestDemuxResincronizaBasura(t *testing.T) {
	flujo := tramasPrueba(10)
	esperado := concatenar(flujo)
	ts := append([]byte{0x11, 0x22, 0x33, 0x44, 0x55}, construirTS(flujo, "X")...)

	d := NuevoDemux()
	if err := d.Escribir(ts); err != nil {
		t.Fatalf("Escribir devolvió %v", err)
	}
	if audio := d.Audio(); !bytes.Equal(audio, esperado) {
		t.Errorf("audio tras basura de %d bytes, se esperaban %d", len(audio), len(esperado))
	}
	if titulos := d.Titulos(); len(titulos) != 1 || titulos[0] != "X" {
		t.Errorf("títulos = %q, se esperaba [X]", titulos)
	}
}

// Criterio 5: un PMT que solo trae LATM da ErrCodecTS.
func TestDemuxSoloLATMErrCriterio5(t *testing.T) {
	d := NuevoDemux()
	err := d.Escribir(construirTSLATM())
	if !errors.Is(err, ErrCodecTS) {
		t.Fatalf("Escribir devolvió %v, se esperaba ErrCodecTS", err)
	}
	if _, ok := d.Codec(); ok {
		t.Errorf("Codec() dio un codec con un PMT sin audio admitido")
	}
}

// Un PES por debajo de su cabecera mínima o sin el código de inicio se
// descarta sin pánico.
func TestDemuxCerrarPESCabeceraInvalida(t *testing.T) {
	d := NuevoDemux()
	d.pidAudio = pidAudioprueba

	d.pes[pidAudioprueba] = []byte{0x00, 0x00, 0x01, 0xC0}
	d.cerrarPES(pidAudioprueba) // antes entraba en pánico indexando datos[8]
	if audio := d.Audio(); len(audio) != 0 {
		t.Errorf("audio = %d bytes, se esperaba 0", len(audio))
	}

	sinInicio := append([]byte{0xFF, 0xFF, 0xFF, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}, make([]byte, 20)...)
	d.pes[pidAudioprueba] = sinInicio
	d.cerrarPES(pidAudioprueba)
	if audio := d.Audio(); len(audio) != 0 {
		t.Errorf("audio sin código de inicio = %d bytes, se esperaba 0", len(audio))
	}
}

// Lo acumulado por PID nunca pasa del tope: el exceso se descarta.
func TestDemuxTopePES(t *testing.T) {
	d := NuevoDemux()
	d.pidAudio = pidAudioprueba
	carga := make([]byte, 184) // longitud de PES 0: no se cierra sola
	d.acumularPES(pidAudioprueba, carga, true)
	for i := 0; i < topePES/len(carga)+2; i++ {
		d.acumularPES(pidAudioprueba, carga, false)
	}
	if n := len(d.pes[pidAudioprueba]); n > topePES {
		t.Errorf("d.pes = %d bytes, se esperaba como mucho %d", n, topePES)
	}
}

// flujoPMT es un flujo declarado en el PMT de prueba.
type flujoPMT struct {
	tipo byte
	pid  int
}

// construirTS arma PAT, PMT (audio AAC + ID3), un PES con las tramas ADTS y,
// si hay título, un PES ID3.
func construirTS(tramasADTS [][]byte, titulo string) []byte {
	ts := cabecerasTS([]flujoPMT{
		{tipo: tipoAudioAAC, pid: pidAudioprueba},
		{tipo: tipoID3, pid: pidID3prueba},
	})
	if len(tramasADTS) > 0 {
		ts = append(ts, paquetesPES(pidAudioprueba, 0xC0, concatenar(tramasADTS))...)
	}
	if titulo != "" {
		ts = append(ts, paquetesPES(pidID3prueba, 0xBD, etiquetaID3v23(titulo))...)
	}
	return ts
}

// construirTSLATM arma PAT y un PMT con un único flujo LATM.
func construirTSLATM() []byte {
	return cabecerasTS([]flujoPMT{{tipo: 0x11, pid: pidAudioprueba}})
}

// cabecerasTS escribe la PAT y el PMT con los flujos indicados.
func cabecerasTS(flujos []flujoPMT) []byte {
	var ts []byte
	ts = append(ts, paquetesPSI(pidPAT, seccionPAT(pidPMTprueba))...)
	ts = append(ts, paquetesPSI(pidPMTprueba, seccionPMT(pidAudioprueba, flujos))...)
	return ts
}

// concatenar une las tramas en un solo bloque.
func concatenar(tramas [][]byte) []byte {
	var todo []byte
	for _, t := range tramas {
		todo = append(todo, t...)
	}
	return todo
}

// tramasPrueba genera n tramas ADTS de longitudes distintas. El demux no
// reinterpreta el audio, solo lo ensambla, así que basta con bytes variados.
func tramasPrueba(n int) [][]byte {
	lista := make([][]byte, n)
	for i := range lista {
		t := make([]byte, 20+i*7)
		t[0], t[1] = 0xFF, 0xF1
		for j := 2; j < len(t); j++ {
			t[j] = byte(j)
		}
		lista[i] = t
	}
	return lista
}

// seccionPAT arma una PAT con un programa que apunta al PID del PMT.
func seccionPAT(pidPMT int) []byte {
	cuerpo := []byte{
		0x00, 0x01, // transport_stream_id
		0xC1,       // versión 0, actual
		0x00,       // número de sección
		0x00,       // última sección
		0x00, 0x01, // program_number = 1
		byte(0xE0 | ((pidPMT >> 8) & 0x1F)), byte(pidPMT),
	}
	cuerpo = append(cuerpo, 0, 0, 0, 0) // CRC (no se comprueba)
	return armarSeccion(0x00, cuerpo)
}

// seccionPMT arma un PMT con el PID de audio y los flujos indicados.
func seccionPMT(pidAudio int, flujos []flujoPMT) []byte {
	cuerpo := []byte{
		0x00, 0x01, // program_number
		0xC1,                                                  // versión 0, actual
		0x00,                                                  // número de sección
		0x00,                                                  // última sección
		byte(0xE0 | ((pidAudio >> 8) & 0x1F)), byte(pidAudio), // PCR_PID
		0xF0, 0x00, // program_info_length = 0
	}
	for _, f := range flujos {
		cuerpo = append(cuerpo,
			f.tipo,
			byte(0xE0|((f.pid>>8)&0x1F)), byte(f.pid),
			0xF0, 0x00, // ES_info_length = 0
		)
	}
	cuerpo = append(cuerpo, 0, 0, 0, 0) // CRC (no se comprueba)
	return armarSeccion(0x02, cuerpo)
}

// armarSeccion antepone table_id y section_length a un cuerpo ya con su CRC.
// section_length cuenta todo lo que sigue a esos dos bytes de longitud.
func armarSeccion(tableID byte, cuerpo []byte) []byte {
	long := len(cuerpo)
	s := []byte{tableID, byte(0xC0 | (long >> 8)), byte(long)}
	return append(s, cuerpo...)
}

// paquetesPSI mete una sección PSI tras su pointer_field en paquetes TS.
func paquetesPSI(pid int, sec []byte) []byte {
	return paquetizar(pid, append([]byte{0x00}, sec...))
}

// paquetesPES arma un PES con cabecera mínima y lo mete en paquetes TS.
func paquetesPES(pid int, streamID byte, carga []byte) []byte {
	long := len(carga) + 3 // flags1, flags2 y PES_header_data_length
	pes := []byte{0x00, 0x00, 0x01, streamID, byte(long >> 8), byte(long), 0x80, 0x00, 0x00}
	return paquetizar(pid, append(pes, carga...))
}

// paquetizar reparte datos en paquetes de 188 bytes, con relleno de adaptación
// en el último cuando no llega justo.
func paquetizar(pid int, datos []byte) []byte {
	var salida []byte
	cc := byte(0)
	for inicio := true; len(datos) > 0; inicio = false {
		n := len(datos)
		if n > 184 {
			n = 184
		}
		salida = append(salida, paqueteTS(pid, cc, inicio, datos[:n])...)
		datos = datos[n:]
		cc = (cc + 1) & 0x0F
	}
	return salida
}

// paqueteTS arma un paquete de transporte de 188 bytes.
func paqueteTS(pid int, cc byte, inicio bool, carga []byte) []byte {
	b := make([]byte, tamPaqueteTS)
	b[0] = syncTS
	b[1] = byte(pid>>8) & 0x1F
	if inicio {
		b[1] |= 0x40
	}
	b[2] = byte(pid)
	if len(carga) == 184 {
		b[3] = 0x10 | cc
		copy(b[4:], carga)
		return b
	}
	b[3] = 0x30 | cc
	largoAdaptacion := 183 - len(carga)
	b[4] = byte(largoAdaptacion)
	if largoAdaptacion > 0 {
		b[5] = 0x00
		for i := 6; i < 5+largoAdaptacion; i++ {
			b[i] = 0xFF
		}
	}
	copy(b[5+largoAdaptacion:], carga)
	return b
}

// etiquetaID3v23 arma una etiqueta ID3v2.3 con un TIT2 en ISO-8859-1.
func etiquetaID3v23(titulo string) []byte {
	cuerpo := append([]byte{0}, []byte(titulo)...)
	marco := append([]byte("TIT2"),
		byte(len(cuerpo)>>24), byte(len(cuerpo)>>16), byte(len(cuerpo)>>8), byte(len(cuerpo)),
		0, 0,
	)
	marco = append(marco, cuerpo...)
	cab := []byte("ID3\x03\x00\x00")
	cab = append(cab,
		byte(len(marco)>>21&0x7F),
		byte(len(marco)>>14&0x7F),
		byte(len(marco)>>7&0x7F),
		byte(len(marco)&0x7F),
	)
	return append(cab, marco...)
}
