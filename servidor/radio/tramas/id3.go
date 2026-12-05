package tramas

import (
	"encoding/binary"
	"strings"
	"unicode/utf16"
)

const (
	// id3TamCabecera son los 10 bytes de cabecera de una etiqueta ID3v2.
	id3TamCabecera = 10
	// id3TamMarco son los bytes de cabecera de un marco: id, tamaño y flags.
	id3TamMarco = 10
	// id3Cabecera identifica una etiqueta ID3v2.
	id3Cabecera = "ID3"
	// id3FlagExtension marca que la etiqueta lleva cabecera extendida.
	id3FlagExtension = 0x40
	// id3Version23 e id3Version24 son las versiones que sabemos leer.
	id3Version23 = 3
	id3Version24 = 4
	// id3Relleno es el identificador de un marco de relleno.
	id3Relleno = "\x00\x00\x00\x00"
)

// TituloID3 lee una etiqueta ID3v2 completa (empieza por "ID3") y devuelve
// "TPE1 - TIT2", solo TIT2 si no hay TPE1, o "" si no hay TIT2. Con una etiqueta
// truncada devuelve lo que haya podido leer, sin pánico.
func TituloID3(etiqueta []byte) string {
	if len(etiqueta) < id3TamCabecera || string(etiqueta[:3]) != id3Cabecera {
		return ""
	}
	version := etiqueta[3]
	if version != id3Version23 && version != id3Version24 {
		return ""
	}
	flags := etiqueta[5]
	tamano := id3TamanoSyncsafe(etiqueta[6:10])

	// El límite es lo declarado en la cabecera, pero nunca más allá de los
	// bytes disponibles (etiqueta truncada).
	fin := id3TamCabecera + tamano
	if fin > len(etiqueta) {
		fin = len(etiqueta)
	}

	pos := id3TamCabecera
	if flags&id3FlagExtension != 0 {
		if pos+4 > fin {
			return ""
		}
		if version == id3Version24 {
			// En v2.4 el tamaño incluye los propios 4 bytes.
			pos += id3TamanoSyncsafe(etiqueta[pos : pos+4])
		} else {
			// En v2.3 el tamaño no incluye los 4 bytes que lo declaran.
			pos += 4 + id3TamanoNormal(etiqueta[pos:pos+4])
		}
		if pos < id3TamCabecera || pos > fin {
			return ""
		}
	}

	var titulo, interprete string
	for pos+id3TamMarco <= fin {
		id := string(etiqueta[pos : pos+4])
		if id == id3Relleno {
			break
		}
		var tamMarco int
		if version == id3Version24 {
			tamMarco = id3TamanoSyncsafe(etiqueta[pos+4 : pos+8])
		} else {
			tamMarco = id3TamanoNormal(etiqueta[pos+4 : pos+8])
		}
		cuerpo := pos + id3TamMarco
		finCuerpo := cuerpo + tamMarco
		if finCuerpo > fin {
			// Marco truncado: se lee lo que quepa.
			finCuerpo = fin
		}
		switch id {
		case "TIT2":
			titulo = id3TextoMarco(etiqueta[cuerpo:finCuerpo])
		case "TPE1":
			interprete = id3TextoMarco(etiqueta[cuerpo:finCuerpo])
		}
		pos = cuerpo + tamMarco
	}

	switch {
	case titulo == "":
		return ""
	case interprete == "":
		return titulo
	default:
		return interprete + " - " + titulo
	}
}

// id3TamanoSyncsafe lee un entero de 4 bytes con 7 bits útiles por byte, como
// los tamaños de ID3v2.4. Quien llama garantiza los 4 bytes.
func id3TamanoSyncsafe(b []byte) int {
	return int(b[0]&0x7F)<<21 | int(b[1]&0x7F)<<14 | int(b[2]&0x7F)<<7 | int(b[3]&0x7F)
}

// id3TamanoNormal lee un entero de 4 bytes con 8 bits útiles por byte, como los
// tamaños de ID3v2.3. Quien llama garantiza los 4 bytes.
func id3TamanoNormal(b []byte) int {
	return int(b[0])<<24 | int(b[1])<<16 | int(b[2])<<8 | int(b[3])
}

// id3TextoMarco decodifica el cuerpo de un marco de texto: el primer byte es la
// codificación y el resto, el texto.
func id3TextoMarco(cuerpo []byte) string {
	if len(cuerpo) == 0 {
		return ""
	}
	datos := cuerpo[1:]
	var texto string
	switch cuerpo[0] {
	case 0: // ISO-8859-1: cada byte es una runa.
		runas := make([]rune, len(datos))
		for i, b := range datos {
			runas[i] = rune(b)
		}
		texto = string(runas)
	case 1: // UTF-16 con BOM.
		texto = id3UTF16(datos)
	case 2: // UTF-16BE sin BOM.
		texto = id3UTF16BE(datos)
	case 3: // UTF-8.
		texto = string(datos)
	default:
		return ""
	}
	return id3PrimerValor(texto)
}

// id3PrimerValor se queda con el primer valor de un texto con varios separados
// por NUL y le quita los NUL finales y los espacios sobrantes.
func id3PrimerValor(texto string) string {
	if i := strings.IndexByte(texto, 0); i >= 0 {
		texto = texto[:i]
	}
	return strings.TrimSpace(texto)
}

// id3UTF16 decodifica UTF-16 usando el BOM para el orden de bytes; sin BOM usa
// big-endian.
func id3UTF16(datos []byte) string {
	if len(datos) >= 2 {
		switch {
		case datos[0] == 0xFF && datos[1] == 0xFE:
			return id3UTF16AString(datos[2:], binary.LittleEndian)
		case datos[0] == 0xFE && datos[1] == 0xFF:
			return id3UTF16AString(datos[2:], binary.BigEndian)
		}
	}
	return id3UTF16AString(datos, binary.BigEndian)
}

// id3UTF16BE decodifica UTF-16 big-endian sin BOM.
func id3UTF16BE(datos []byte) string {
	return id3UTF16AString(datos, binary.BigEndian)
}

// id3UTF16AString convierte unidades de 16 bits a una cadena, emparejando
// subrogados. Con un número impar de bytes se ignora el último.
func id3UTF16AString(datos []byte, orden binary.ByteOrder) string {
	unidades := make([]uint16, len(datos)/2)
	for i := range unidades {
		unidades[i] = orden.Uint16(datos[i*2:])
	}
	return string(utf16.Decode(unidades))
}
