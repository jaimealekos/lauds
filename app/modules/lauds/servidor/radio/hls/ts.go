// Demultiplexor de MPEG-TS: de un flujo de paquetes de 188 bytes saca el audio
// elemental (AAC ADTS o MP3) y los títulos ID3. Sin red ni disco: solo memoria.
//
// Se apoya en `tramas.TituloID3` para leer las etiquetas ID3 y en `tramas.Codec`
// para decir el codec detectado en el PMT. El lector (otro fichero del paquete)
// usa este tipo para convertir cada trozo TS.
package hls

import (
	"encoding/binary"

	"lauds/modules/lauds/servidor/radio/tramas"
)

// Tamaño de un paquete de transporte y byte de sincronía.
const (
	tamPaqueteTS = 188
	syncTS       = 0x47

	// PID del PAT (tabla de programas).
	pidPAT = 0

	// Tipos de flujo del PMT que nos interesan.
	tipoAudioAAC  = 0x0F
	tipoAudioMP3  = 0x03
	tipoAudioMP3b = 0x04
	tipoID3       = 0x15

	// Cabecera mínima de un PES y bytes de prefijo antes de la longitud.
	tamCabeceraPES = 9
	tamPrefijoPES  = 6

	// Campos de adaptación.
	controlAdaptacion = 2
	controlAmbos      = 3
	maxLongAdaptacion = 183

	// topePES es el máximo de bytes que se acumulan por PID en d.pes; lo que
	// pase se descarta.
	topePES = 1 << 20
)

// Demux extrae el audio elemental de un flujo MPEG-TS.
type Demux struct {
	buf []byte

	pidPMT   int
	pidAudio int
	pidID3   int
	codec    tramas.Codec
	hayCodec bool

	// pes guarda, por PID, los bytes de un PES en curso (desde el prefijo).
	pes map[int][]byte

	audioOut   []byte
	titulosOut []string

	errCodec error
}

// NuevoDemux crea un demultiplexor vacío.
func NuevoDemux() *Demux {
	return &Demux{pes: make(map[int][]byte)}
}

// Escribir procesa bytes TS (cualquier troceo; se resincroniza en 0x47).
// Devuelve ErrCodecTS si el PMT no trae audio admitido.
func (d *Demux) Escribir(b []byte) error {
	if d.errCodec != nil {
		return d.errCodec
	}
	d.buf = append(d.buf, b...)
	d.procesar()
	return d.errCodec
}

// Audio devuelve y vacía el audio elemental acumulado.
func (d *Demux) Audio() []byte {
	d.cerrarAudioCompleto()
	audio := d.audioOut
	d.audioOut = nil
	return audio
}

// Titulos devuelve y vacía los títulos ID3 vistos (vía tramas.TituloID3).
func (d *Demux) Titulos() []string {
	titulos := d.titulosOut
	d.titulosOut = nil
	return titulos
}

// Codec devuelve el codec una vez visto el PMT.
func (d *Demux) Codec() (tramas.Codec, bool) {
	return d.codec, d.hayCodec
}

// procesar consume los paquetes completos del buffer, resincronizando cuando
// haga falta. Exige 0x47 al principio y otro 0x47 a 188 bytes para confirmar.
func (d *Demux) procesar() {
	for {
		i := indiceSincronia(d.buf)
		if i < 0 {
			// Sin confirmación: un paquete entero que empiece en 0x47 vale.
			if len(d.buf) >= tamPaqueteTS && d.buf[0] == syncTS {
				i = 0
			} else {
				// Ya no cabe un paquete desde los bytes viejos.
				if len(d.buf) >= tamPaqueteTS {
					d.buf = d.buf[len(d.buf)-(tamPaqueteTS-1):]
				}
				return
			}
		}
		if i > 0 {
			d.buf = d.buf[i:]
		}
		if len(d.buf) < tamPaqueteTS {
			return
		}
		d.paquete(d.buf[:tamPaqueteTS])
		d.buf = d.buf[tamPaqueteTS:]
	}
}

// indiceSincronia busca el primer 0x47 con otro 0x47 a 188 bytes.
func indiceSincronia(b []byte) int {
	for i := 0; i+tamPaqueteTS < len(b); i++ {
		if b[i] == syncTS && b[i+tamPaqueteTS] == syncTS {
			return i
		}
	}
	return -1
}

// paquete despacha un paquete TS completo entre PAT, PMT y PES.
func (d *Demux) paquete(b []byte) {
	if b[0] != syncTS {
		return
	}
	control := (b[3] >> 4) & 3
	if control == 0 {
		return
	}
	inicioCarga := 4
	if control == controlAdaptacion || control == controlAmbos {
		if int(b[4]) > maxLongAdaptacion {
			return
		}
		inicioCarga = 5 + int(b[4])
	}
	if control == controlAdaptacion || inicioCarga > tamPaqueteTS {
		return
	}
	carga := b[inicioCarga:]
	pid := int(b[1]&0x1F)<<8 | int(b[2])
	inicio := b[1]&0x40 != 0

	switch {
	case pid == pidPAT:
		d.pat(carga, inicio)
	case d.pidPMT != 0 && pid == d.pidPMT:
		d.pmt(carga, inicio)
	case d.pidAudio != 0 && pid == d.pidAudio:
		d.acumularPES(pid, carga, inicio)
	case d.pidID3 != 0 && pid == d.pidID3:
		d.acumularPES(pid, carga, inicio)
	}
}

// pat lee el PID del PMT del primer programa de la tabla de programas.
func (d *Demux) pat(carga []byte, inicio bool) {
	sec, ok := seccion(carga, inicio)
	if !ok || len(sec) < 8 || sec[0] != 0x00 {
		return
	}
	fin := 3 + sectionLength(sec)
	if fin > len(sec) {
		return
	}
	for i := 8; i+4 <= fin; i += 4 {
		programa := int(sec[i])<<8 | int(sec[i+1])
		if programa == 0 { // PID de red
			continue
		}
		d.pidPMT = int(sec[i+2]&0x1F)<<8 | int(sec[i+3])
		return
	}
}

// pmt lee del PMT el primer flujo de audio admitido y el flujo ID3.
func (d *Demux) pmt(carga []byte, inicio bool) {
	sec, ok := seccion(carga, inicio)
	if !ok || len(sec) < 12 || sec[0] != 0x02 {
		return
	}
	fin := 3 + sectionLength(sec)
	if fin > len(sec) {
		return
	}
	infoPrograma := int(sec[10]&0x0F)<<8 | int(sec[11])
	i := 12 + infoPrograma

	var (
		codec    tramas.Codec
		hayAudio bool
		pidID3   int
	)
	for i+5 <= fin {
		tipo := sec[i]
		pid := int(sec[i+1]&0x1F)<<8 | int(sec[i+2])
		infoFlujo := int(sec[i+3]&0x0F)<<8 | int(sec[i+4])
		switch tipo {
		case tipoAudioAAC:
			if !hayAudio {
				codec, hayAudio, d.pidAudio = tramas.AAC, true, pid
			}
		case tipoAudioMP3, tipoAudioMP3b:
			if !hayAudio {
				codec, hayAudio, d.pidAudio = tramas.MP3, true, pid
			}
		case tipoID3:
			if pidID3 == 0 {
				pidID3 = pid
			}
		}
		i += 5 + infoFlujo
	}
	if !hayAudio {
		d.errCodec = ErrCodecTS
		return
	}
	d.pidID3 = pidID3
	d.codec, d.hayCodec = codec, true
}

// seccion quita el pointer_field de una sección PSI que empieza en un paquete.
func seccion(carga []byte, inicio bool) ([]byte, bool) {
	if !inicio || len(carga) == 0 {
		return nil, false
	}
	salto := 1 + int(carga[0])
	if salto > len(carga) {
		return nil, false
	}
	return carga[salto:], true
}

// sectionLength lee los 12 bits de longitud de una sección.
func sectionLength(sec []byte) int {
	if len(sec) < 3 {
		return 0
	}
	return int(sec[1]&0x0F)<<8 | int(sec[2])
}

// pes acumula la carga de un PID entre marcas de inicio. Al empezar uno nuevo
// cierra el anterior; si la longitud del PES se conoce y ya está completo,
// también lo cierra sin esperar al siguiente.
func (d *Demux) acumularPES(pid int, carga []byte, inicio bool) {
	if inicio {
		d.cerrarPES(pid)
		d.pes[pid] = append([]byte(nil), carga...)
	} else {
		if d.pes[pid] == nil {
			return
		}
		d.pes[pid] = append(d.pes[pid], carga...)
	}
	if len(d.pes[pid]) > topePES {
		d.pes[pid] = d.pes[pid][:topePES]
	}
	if completo, _ := pesCompleto(d.pes[pid]); completo {
		d.cerrarPES(pid)
	}
}

// cerrarPES extrae y entrega la carga del PES en curso de un PID.
func (d *Demux) cerrarPES(pid int) {
	datos := d.pes[pid]
	if len(datos) == 0 {
		return
	}
	delete(d.pes, pid)
	if len(datos) < tamCabeceraPES || datos[0] != 0x00 || datos[1] != 0x00 || datos[2] != 0x01 {
		// Un PES que no llega a su cabecera mínima o no empieza por el código
		// de inicio no es de fiar: se descarta.
		return
	}
	fin := len(datos)
	if completo, total := pesCompleto(datos); completo {
		fin = total
	}
	inicioCarga := tamCabeceraPES + int(datos[8])
	if inicioCarga > fin {
		return
	}
	carga := datos[inicioCarga:fin]
	switch {
	case pid == d.pidAudio:
		d.audioOut = append(d.audioOut, carga...)
	case pid == d.pidID3:
		if titulo := tramas.TituloID3(carga); titulo != "" {
			d.titulosOut = append(d.titulosOut, titulo)
		}
	}
}

// cerrarAudioCompleto entrega los PES de audio de longitud conocida ya
// completos, para no perder el último si nadie inicia otro.
func (d *Demux) cerrarAudioCompleto() {
	if d.pidAudio == 0 {
		return
	}
	if completo, _ := pesCompleto(d.pes[d.pidAudio]); completo {
		d.cerrarPES(d.pidAudio)
	}
}

// pesCompleto dice si un PES de longitud conocida ya está entero y cuánto mide.
// Un PES_packet_length de 0 significa longitud indefinida: no se cierra solo.
func pesCompleto(datos []byte) (bool, int) {
	if len(datos) < tamPrefijoPES {
		return false, 0
	}
	long := int(binary.BigEndian.Uint16(datos[4:6]))
	if long == 0 {
		return false, 0
	}
	total := tamPrefijoPES + long
	return len(datos) >= total, total
}
