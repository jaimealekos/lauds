package id3

const (
	// tamCabecera son los 10 bytes de cabecera de una etiqueta ID3v2.
	tamCabecera = 10
	// tamFrame son los 10 bytes de cabecera de un frame.
	tamFrame = 10
	// rellenoFrame es el identificador que marca el inicio del relleno.
	rellenoFrame = "\x00\x00\x00\x00"
	// maxCuerpo es el mayor tamaño de cuerpo que cabe en syncsafe (256 MB − 1).
	maxCuerpo = 1<<28 - 1
)

// tamanoSyncsafe lee un entero de 4 bytes con 7 bits útiles por byte, como los
// tamaños de ID3v2.4. Quien llama garantiza los 4 bytes.
func tamanoSyncsafe(b []byte) int {
	return int(b[0]&0x7F)<<21 | int(b[1]&0x7F)<<14 | int(b[2]&0x7F)<<7 | int(b[3]&0x7F)
}

// escribirSyncsafe arma el entero de 4 bytes con 7 bits útiles por byte.
func escribirSyncsafe(n int) []byte {
	return []byte{byte(n >> 21 & 0x7F), byte(n >> 14 & 0x7F), byte(n >> 7 & 0x7F), byte(n & 0x7F)}
}

// tamanoNormal lee un entero de 4 bytes con 8 bits útiles por byte, como los
// tamaños de ID3v2.3. Quien llama garantiza los 4 bytes.
func tamanoNormal(b []byte) int {
	return int(b[0])<<24 | int(b[1])<<16 | int(b[2])<<8 | int(b[3])
}

// desincronizar deshace la desincronización: cada `0xFF 0x00` vuelve a ser
// `0xFF`. Un `0x00` insertado tras un `0xFF` se descarta.
func desincronizar(datos []byte) []byte {
	salida := make([]byte, 0, len(datos))
	for i := 0; i < len(datos); i++ {
		salida = append(salida, datos[i])
		if datos[i] == 0xFF && i+1 < len(datos) && datos[i+1] == 0x00 {
			i++
		}
	}
	return salida
}

// cabeceraTag arma la cabecera de 10 bytes de una etiqueta ID3v2.4.
func cabeceraTag(tamano int) []byte {
	c := make([]byte, 0, tamCabecera)
	c = append(c, 'I', 'D', '3', 4, 0, 0)
	return append(c, escribirSyncsafe(tamano)...)
}

// tamanoCabeceraExtendida devuelve cuántos bytes ocupa la cabecera extendida
// al principio del cuerpo, para saltársela. En v2.3 el tamaño declarado no se
// cuenta; en v2.4 sí.
func tamanoCabeceraExtendida(cuerpo []byte, version int) (int, error) {
	if len(cuerpo) < 4 {
		return 0, ErrCorrupta
	}
	if version == 4 {
		tam := tamanoSyncsafe(cuerpo[:4])
		if tam < 4 || tam > len(cuerpo) {
			return 0, ErrCorrupta
		}
		return tam, nil
	}
	tam := tamanoNormal(cuerpo[:4])
	if tam < 0 || 4+tam > len(cuerpo) {
		return 0, ErrCorrupta
	}
	return 4 + tam, nil
}

// todosCeros dice si el tramo es todo relleno.
func todosCeros(b []byte) bool {
	for _, c := range b {
		if c != 0 {
			return false
		}
	}
	return true
}

// idValido dice si un identificador de frame tiene solo `[A-Z0-9]`.
func idValido(id string) bool {
	for i := 0; i < len(id); i++ {
		c := id[i]
		if (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			continue
		}
		return false
	}
	return true
}
