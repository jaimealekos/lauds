// Análisis y serialización de los bloques de metadatos de un FLAC.
//
// Un FLAC empieza por la marca `fLaC` (tras una etiqueta ID3v2 opcional) y
// sigue con bloques de metadatos: 1 byte de tipo y bit de último, 3 bytes de
// longitud big-endian y los datos. Este fichero sabe leerlos y volverlos a
// escribir, sin saber nada de lo que hay dentro.
package flac

import (
	"bytes"
	"fmt"
	"io"
	"os"
)

// Tipos de bloque de metadatos FLAC.
const (
	tipoStreaminfo    byte = 0
	tipoPadding       byte = 1
	tipoVorbisComment byte = 4
	tipoPicture       byte = 6
	tipoInvalido      byte = 127

	// maxBloque es la mayor longitud que cabe en la cabecera de 3 bytes.
	maxBloque = 0xFFFFFF
	// topeMetadatos es lo máximo que se retiene en memoria de los bloques de un
	// FLAC: da para ocho imágenes del mayor tamaño posible.
	topeMetadatos = 128 << 20
	// tamanoStreaminfo es la longitud fija del bloque STREAMINFO.
	tamanoStreaminfo = 34
)

// bloque es un bloque de metadatos tal cual: su tipo y sus datos, sin cabecera.
type bloque struct {
	tipo  byte
	datos []byte
}

// estructura es el esqueleto de un FLAC: el prefijo ID3 opcional, los bloques
// de metadatos y dónde empieza el audio.
type estructura struct {
	prefijo  []byte
	bloques  []bloque
	inicio   int64 // offset del primer byte de audio
	tamano   int64
	permisos os.FileMode
}

// leerEstructura abre el fichero y devuelve su prefijo ID3, sus bloques de
// metadatos y el offset del primer byte de audio. Valida `fLaC`, el primer
// bloque (STREAMINFO) y que ningún bloque se salga del fichero.
func leerEstructura(ruta string) (*estructura, error) {
	f, err := os.Open(ruta)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	est := &estructura{tamano: info.Size(), permisos: info.Mode().Perm()}

	var cab [4]byte
	if _, err := io.ReadFull(f, cab[:]); err != nil {
		return nil, noEsFLAC(ruta)
	}
	esFLAC := string(cab[:]) == "fLaC"
	if !esFLAC {
		if string(cab[:3]) != "ID3" {
			return nil, noEsFLAC(ruta)
		}
		prefijo, err := leerPrefijoID3(f, cab[:], ruta, est.tamano)
		if err != nil {
			return nil, err
		}
		est.prefijo = prefijo
		var marca [4]byte
		if _, err := io.ReadFull(f, marca[:]); err != nil || string(marca[:]) != "fLaC" {
			return nil, noEsFLAC(ruta)
		}
	}

	acumulado := 0
	for {
		var cabecera [4]byte
		if _, err := io.ReadFull(f, cabecera[:]); err != nil {
			return nil, corruptoDe(ruta)
		}
		tipo := cabecera[0] & 0x7F
		if tipo == tipoInvalido {
			return nil, corruptoDe(ruta)
		}
		largo := int(cabecera[1])<<16 | int(cabecera[2])<<8 | int(cabecera[3])
		if int64(largo) > est.tamano {
			return nil, corruptoDe(ruta)
		}
		acumulado += largo
		if acumulado > topeMetadatos {
			return nil, fmt.Errorf("%s: %w: sus metadatos pasan de %d bytes", ruta, ErrCorrupto, topeMetadatos)
		}
		datos := make([]byte, largo)
		if _, err := io.ReadFull(f, datos); err != nil {
			return nil, corruptoDe(ruta)
		}
		if len(est.bloques) == 0 {
			if tipo != tipoStreaminfo || len(datos) != tamanoStreaminfo {
				return nil, corruptoDe(ruta)
			}
		}
		est.bloques = append(est.bloques, bloque{tipo: tipo, datos: datos})
		if cabecera[0]&0x80 != 0 {
			break
		}
	}
	inicio, err := f.Seek(0, io.SeekCurrent)
	if err != nil {
		return nil, err
	}
	est.inicio = inicio
	return est, nil
}

// leerPrefijoID3 acaba de leer los 4 primeros bytes de una etiqueta ID3v2 y
// devuelve la etiqueta entera, incluida su cabecera. El tamaño va en syncsafe
// en los bytes 6–9, más 10 si la bandera de pie (0x10) está puesta.
func leerPrefijoID3(f *os.File, cab []byte, ruta string, tamanoFichero int64) ([]byte, error) {
	resto := make([]byte, 6)
	if _, err := io.ReadFull(f, resto); err != nil {
		return nil, corruptoDe(ruta)
	}
	cabecera := append(append([]byte{}, cab...), resto...)
	tamano := 10 + tamanoSyncsafe(cabecera[6:10])
	if cabecera[5]&0x10 != 0 {
		tamano += 10
	}
	if int64(tamano) > tamanoFichero {
		return nil, corruptoDe(ruta)
	}
	prefijo := make([]byte, 0, tamano)
	prefijo = append(prefijo, cabecera...)
	if tamano > 10 {
		extra := make([]byte, tamano-10)
		if _, err := io.ReadFull(f, extra); err != nil {
			return nil, corruptoDe(ruta)
		}
		prefijo = append(prefijo, extra...)
	}
	return prefijo, nil
}

// tamanoSyncsafe descodifica un entero syncsafe de 4 bytes (7 bits útiles cada
// uno), el que usa ID3v2 para los tamaños.
func tamanoSyncsafe(b []byte) int {
	return int(b[0]&0x7F)<<21 | int(b[1]&0x7F)<<14 | int(b[2]&0x7F)<<7 | int(b[3]&0x7F)
}

// cabeceraBloque arma la cabecera de 4 bytes de un bloque.
func cabeceraBloque(tipo byte, largo int, ultimo bool) []byte {
	cab := tipo
	if ultimo {
		cab |= 0x80
	}
	return []byte{cab, byte(largo >> 16), byte(largo >> 8), byte(largo)}
}

// serializarBloques arma los bloques con sus cabeceras. Si marcarUltimo, el
// último bloque de la lista lleva el bit de «último bloque». Quien llama ya ha
// comprobado que ningún bloque pasa de maxBloque.
func serializarBloques(bloques []bloque, marcarUltimo bool) []byte {
	var buf bytes.Buffer
	for i, b := range bloques {
		ultimo := marcarUltimo && i == len(bloques)-1
		buf.Write(cabeceraBloque(b.tipo, len(b.datos), ultimo))
		buf.Write(b.datos)
	}
	return buf.Bytes()
}

// interpretarImagen descodifica el contenido de un bloque PICTURE, todo
// big-endian. Las longitudes internas tienen que cuadrar con el bloque.
func interpretarImagen(datos []byte) (Imagen, error) {
	pos := 0
	u32 := func() (uint32, bool) {
		if pos+4 > len(datos) {
			return 0, false
		}
		v := uint32(datos[pos])<<24 | uint32(datos[pos+1])<<16 | uint32(datos[pos+2])<<8 | uint32(datos[pos+3])
		pos += 4
		return v, true
	}
	texto := func() (string, bool) {
		v, ok := u32()
		if !ok || int(v) < 0 || pos+int(v) > len(datos) {
			return "", false
		}
		s := string(datos[pos : pos+int(v)])
		pos += int(v)
		return s, true
	}
	binario := func() ([]byte, bool) {
		v, ok := u32()
		if !ok || int(v) < 0 || pos+int(v) > len(datos) {
			return nil, false
		}
		b := datos[pos : pos+int(v)]
		pos += int(v)
		return b, true
	}

	var img Imagen
	var ok bool
	if img.Tipo, ok = u32(); !ok {
		return Imagen{}, ErrCorrupto
	}
	if img.Mime, ok = texto(); !ok {
		return Imagen{}, ErrCorrupto
	}
	if img.Descripcion, ok = texto(); !ok {
		return Imagen{}, ErrCorrupto
	}
	if img.Ancho, ok = u32(); !ok {
		return Imagen{}, ErrCorrupto
	}
	if img.Alto, ok = u32(); !ok {
		return Imagen{}, ErrCorrupto
	}
	if img.Profundidad, ok = u32(); !ok {
		return Imagen{}, ErrCorrupto
	}
	if img.Colores, ok = u32(); !ok {
		return Imagen{}, ErrCorrupto
	}
	if img.Datos, ok = binario(); !ok {
		return Imagen{}, ErrCorrupto
	}
	if pos != len(datos) {
		return Imagen{}, ErrCorrupto
	}
	return img, nil
}

// serializarImagen arma el contenido de un bloque PICTURE, todo big-endian.
func serializarImagen(img Imagen) []byte {
	var buf bytes.Buffer
	u32be := func(n uint32) {
		buf.Write([]byte{byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n)})
	}
	u32be(img.Tipo)
	u32be(uint32(len(img.Mime)))
	buf.WriteString(img.Mime)
	u32be(uint32(len(img.Descripcion)))
	buf.WriteString(img.Descripcion)
	u32be(img.Ancho)
	u32be(img.Alto)
	u32be(img.Profundidad)
	u32be(img.Colores)
	u32be(uint32(len(img.Datos)))
	buf.Write(img.Datos)
	return buf.Bytes()
}

// tamanoImagen calcula lo que ocupará el contenido de un PICTURE sin armarlo.
func tamanoImagen(img Imagen) int {
	return 32 + len(img.Mime) + len(img.Descripcion) + len(img.Datos)
}

// noEsFLAC envuelve ErrNoEsFLAC con la ruta.
func noEsFLAC(ruta string) error {
	return fmt.Errorf("%s: %w", ruta, ErrNoEsFLAC)
}

// corruptoDe envuelve ErrCorrupto con la ruta.
func corruptoDe(ruta string) error {
	return fmt.Errorf("%s: %w", ruta, ErrCorrupto)
}
