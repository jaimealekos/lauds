// Las cabeceras de trama de MPEG audio y AAC ADTS, sin tocar red ni disco.
//
// `leerMP3` y `leerADTS` descifran una cabecera ya presente al principio de `b`
// y devuelven su longitud, duración, frecuencia y bitrate; `DetectarCodec`
// decide entre MP3 y AAC por el Content-Type o, si no basta, buscando una
// sincronía confirmada en los primeros bytes. El troceador (otro fichero del
// paquete) usa estas piezas.
package tramas

import (
	"math"
	"strings"
	"time"
)

// Codec es el tipo de audio que sabe trocear este paquete.
type Codec string

const (
	MP3 Codec = "mp3"
	AAC Codec = "aac" // AAC en tramas ADTS (incluye HE-AAC)
)

// TipoMIME devuelve "audio/mpeg" para MP3 y "audio/aac" para AAC.
func (c Codec) TipoMIME() string {
	switch c {
	case MP3:
		return "audio/mpeg"
	case AAC:
		return "audio/aac"
	default:
		return ""
	}
}

// Trama es una trama completa del flujo, con sus bytes tal cual.
type Trama struct {
	Datos    []byte
	Duracion time.Duration
}

// Elemento es lo que sale de un troceador o de una fuente: o una trama o un
// título (exactamente uno de los dos no vacío).
type Elemento struct {
	Trama  *Trama
	Titulo string
}

// cabecera es lo que se deduce de una cabecera de trama válida.
type cabecera struct {
	longitud   int
	duracion   time.Duration
	frecuencia int
	kbps       int
}

// Tamaños de las cabeceras.
const (
	tamCabeceraMP3     = 4
	tamCabeceraADTS    = 7
	tamCabeceraADTSCRC = 9
	tamCabeceraID3     = 10
	tamPieID3          = 10
)

// Versiones MPEG tal como las codifica la cabecera; la 1 está reservada.
const (
	versionMPEG25 = 0
	versionMPEG2  = 2
	versionMPEG1  = 3
)

// Versiones de ID3v2 que se admiten al saltar una etiqueta inicial.
const (
	versionID3Min = 2
	versionID3Max = 4
)

// Capas MPEG tal como las codifica la cabecera; la 0 está reservada.
const (
	capaIII = 1
	capaII  = 2
	capaI   = 3
)

// frecuenciasMPEG indexa la tabla de frecuencias de cada versión por el índice
// de la cabecera (0..2). El índice 3 no vale.
var frecuenciasMPEG = map[int][3]int{
	versionMPEG25: {11025, 12000, 8000},
	versionMPEG2:  {22050, 24000, 16000},
	versionMPEG1:  {44100, 48000, 32000},
}

// Tablas de bitrate en kbps por versión y capa, indexadas por el índice de la
// cabecera (1..14). El índice 0 («libre») y el 15 no valen, por eso quedan a 0.
var (
	bitratesMPEG1CapaI     = [16]int{0, 32, 64, 96, 128, 160, 192, 224, 256, 288, 320, 352, 384, 416, 448, 0}
	bitratesMPEG1CapaII    = [16]int{0, 32, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 384, 0}
	bitratesMPEG1CapaIII   = [16]int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 0}
	bitratesMPEG2CapaI     = [16]int{0, 32, 48, 56, 64, 80, 96, 112, 128, 144, 160, 176, 192, 224, 256, 0}
	bitratesMPEG2CapaIIIII = [16]int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160, 0}
)

// frecuenciasADTS es la tabla de frecuencias ADTS por índice (0..12).
var frecuenciasADTS = [13]int{96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050, 16000, 12000, 11025, 8000, 7350}

// leerMP3 descifra una cabecera MPEG audio al principio de b. false si no hay
// cabecera válida o no hay 4 bytes.
func leerMP3(b []byte) (cabecera, bool) {
	if len(b) < tamCabeceraMP3 {
		return cabecera{}, false
	}
	if b[0] != 0xFF || b[1]&0xE0 != 0xE0 {
		return cabecera{}, false
	}
	version := int(b[1]>>3) & 3
	frecuencias, ok := frecuenciasMPEG[version]
	if !ok { // versión reservada
		return cabecera{}, false
	}
	capa := int(b[1]>>1) & 3
	if capa == 0 { // capa reservada
		return cabecera{}, false
	}
	bitrateIdx := int(b[2] >> 4)
	if bitrateIdx == 0 || bitrateIdx == 15 {
		return cabecera{}, false
	}
	fsIdx := int(b[2]>>2) & 3
	if fsIdx == 3 {
		return cabecera{}, false
	}
	relleno := int(b[2]>>1) & 1

	tabla := tablaBitrates(version, capa)
	kbps := tabla[bitrateIdx]
	if kbps == 0 {
		return cabecera{}, false
	}
	fs := frecuencias[fsIdx]
	br := kbps * 1000

	var longitud, muestras int
	switch capa {
	case capaI:
		longitud = (12*br/fs + relleno) * 4
		muestras = 384
	case capaII:
		longitud = 144*br/fs + relleno
		muestras = 1152
	case capaIII:
		if version == versionMPEG1 {
			longitud = 144*br/fs + relleno
			muestras = 1152
		} else {
			longitud = 72*br/fs + relleno
			muestras = 576
		}
	default:
		return cabecera{}, false
	}

	return cabecera{
		longitud:   longitud,
		duracion:   time.Duration(muestras) * time.Second / time.Duration(fs),
		frecuencia: fs,
		kbps:       kbps,
	}, true
}

// tablaBitrates elige la tabla de bitrates de una cabecera MP3 ya validada.
func tablaBitrates(version, capa int) [16]int {
	if version == versionMPEG1 {
		switch capa {
		case capaI:
			return bitratesMPEG1CapaI
		case capaII:
			return bitratesMPEG1CapaII
		case capaIII:
			return bitratesMPEG1CapaIII
		}
	}
	if capa == capaI {
		return bitratesMPEG2CapaI
	}
	return bitratesMPEG2CapaIIIII
}

// leerADTS descifra una cabecera AAC ADTS al principio de b. false si no hay
// cabecera válida o no hay 7 bytes.
func leerADTS(b []byte) (cabecera, bool) {
	if len(b) < tamCabeceraADTS {
		return cabecera{}, false
	}
	if b[0] != 0xFF || b[1]&0xF6 != 0xF0 {
		return cabecera{}, false
	}
	tamCabecera := tamCabeceraADTS
	if b[1]&1 == 0 { // protección presente: 2 bytes de CRC
		tamCabecera = tamCabeceraADTSCRC
	}
	fsIdx := int(b[2]>>2) & 0xF
	if fsIdx >= len(frecuenciasADTS) {
		return cabecera{}, false
	}
	longitud := (int(b[3])&3)<<11 | int(b[4])<<3 | int(b[5])>>5
	if longitud < tamCabecera {
		return cabecera{}, false
	}
	fs := frecuenciasADTS[fsIdx]
	rdb := int(b[6] & 3)
	muestras := 1024 * (rdb + 1)
	duracion := time.Duration(muestras) * time.Second / time.Duration(fs)
	kbps := int(math.Round(float64(longitud*8) / (float64(duracion) / float64(time.Second)) / 1000))
	return cabecera{
		longitud:   longitud,
		duracion:   duracion,
		frecuencia: fs,
		kbps:       kbps,
	}, true
}

// DetectarCodec decide el codec por los primeros bytes (sincronía MP3 o ADTS
// confirmada) y, solo si estos no bastan, por el Content-Type. false si no es
// MP3 ni AAC ADTS.
func DetectarCodec(contentType string, primeros []byte) (Codec, bool) {
	if codec, ok := detectarPorBytes(primeros); ok {
		return codec, true
	}
	ct := contentType
	if i := strings.IndexByte(ct, ';'); i >= 0 {
		ct = ct[:i]
	}
	ct = strings.ToLower(strings.TrimSpace(ct))
	switch ct {
	case "audio/mpeg", "audio/mp3", "audio/mpeg3", "audio/x-mpeg":
		return MP3, true
	case "audio/aac", "audio/aacp", "audio/x-aac", "audio/x-hx-aac-adts":
		return AAC, true
	}
	return "", false
}

// detectarPorBytes busca una sincronía confirmada saltando la etiqueta ID3
// inicial si la hay.
func detectarPorBytes(b []byte) (Codec, bool) {
	inicio := finEtiquetaID3(b)
	for i := inicio; i < len(b); i++ {
		if c, ok := leerMP3(b[i:]); ok && confirmaSiguiente(b, i, c, MP3) {
			return MP3, true
		}
		if c, ok := leerADTS(b[i:]); ok && confirmaSiguiente(b, i, c, AAC) {
			return AAC, true
		}
	}
	return "", false
}

// confirmaSiguiente comprueba que en inicio+longitud empieza otra cabecera del
// mismo codec y la misma frecuencia.
func confirmaSiguiente(b []byte, inicio int, c cabecera, codec Codec) bool {
	siguiente := inicio + c.longitud
	if siguiente > len(b) {
		return false
	}
	switch codec {
	case MP3:
		c2, ok := leerMP3(b[siguiente:])
		return ok && c2.frecuencia == c.frecuencia
	case AAC:
		c2, ok := leerADTS(b[siguiente:])
		return ok && c2.frecuencia == c.frecuencia
	default:
		return false
	}
}

// finEtiquetaID3 devuelve los bytes que ocupa una etiqueta ID3v2 inicial
// (cabecera, tamaño syncsafe y pie), o 0 si no empieza por "ID3", la versión no
// es 2, 3 o 4, el tamaño no es syncsafe o no hay cabecera que leer.
func finEtiquetaID3(b []byte) int {
	if len(b) < tamCabeceraID3 || b[0] != 'I' || b[1] != 'D' || b[2] != '3' {
		return 0
	}
	if b[3] < versionID3Min || b[3] > versionID3Max {
		return 0
	}
	if b[6]&0x80 != 0 || b[7]&0x80 != 0 || b[8]&0x80 != 0 || b[9]&0x80 != 0 {
		// El tamaño ID3v2 es syncsafe: cada byte usa solo 7 bits.
		return 0
	}
	tamano := int(b[6]&0x7F)<<21 | int(b[7]&0x7F)<<14 | int(b[8]&0x7F)<<7 | int(b[9]&0x7F)
	total := tamCabeceraID3 + tamano
	if b[5]&0x10 != 0 { // flag de pie
		total += tamPieID3
	}
	return total
}
