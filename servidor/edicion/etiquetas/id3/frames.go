package id3

import (
	"bytes"
	"encoding/binary"
	"regexp"
	"strings"
	"unicode/utf16"
)

var (
	// reCuatroCifras es la forma de un año, un TDAT o un TIME.
	reCuatroCifras = regexp.MustCompile(`^[0-9]{4}$`)
	// reFechaISO es el principio de un TRDA que se puede pasar a TDRC.
	reFechaISO = regexp.MustCompile(`^[0-9]{4}(-[0-9]{2}(-[0-9]{2})?)?`)
)

// analizarFrames recorre el cuerpo de la etiqueta desde pos y devuelve los
// frames en orden. version es 3 o 4. En v2.4 deshace la desincronización y
// quita el indicador de longitud; en v2.3 convierte las banderas a v2.4.
func analizarFrames(cuerpo []byte, pos, version int) ([]Frame, error) {
	var frames []Frame
	for pos < len(cuerpo) {
		if len(cuerpo)-pos < tamFrame {
			if todosCeros(cuerpo[pos:]) {
				break
			}
			return nil, ErrCorrupta
		}
		id := string(cuerpo[pos : pos+4])
		if id == rellenoFrame {
			break
		}
		if !idValido(id) {
			return nil, ErrCorrupta
		}
		var tam int
		if version == 4 {
			tam = tamanoSyncsafe(cuerpo[pos+4 : pos+8])
		} else {
			tam = tamanoNormal(cuerpo[pos+4 : pos+8])
		}
		if tam < 0 || pos+tamFrame+tam > len(cuerpo) {
			return nil, ErrCorrupta
		}
		banderas := binary.BigEndian.Uint16(cuerpo[pos+8 : pos+10])
		datos := cuerpo[pos+tamFrame : pos+tamFrame+tam]
		pos += tamFrame + tam

		if version == 4 {
			if banderas&0x0002 != 0 {
				datos = desincronizar(datos)
				banderas &^= 0x0002
			}
			if banderas&0x0001 != 0 {
				if len(datos) < 4 {
					return nil, ErrCorrupta
				}
				datos = datos[4:]
				banderas &^= 0x0001
			}
		} else {
			banderas = banderasV23aV24(banderas)
		}
		frames = append(frames, Frame{ID: id, Banderas: banderas, Datos: datos})
	}
	return frames, nil
}

// banderasV23aV24 traduce las banderas de estado y formato de v2.3 a las de
// v2.4, incluidos los bits de compresión y cifrado para poder detectarlos.
func banderasV23aV24(b uint16) uint16 {
	var n uint16
	if b&0x8000 != 0 {
		n |= 0x4000
	}
	if b&0x4000 != 0 {
		n |= 0x2000
	}
	if b&0x2000 != 0 {
		n |= 0x1000
	}
	if b&0x0080 != 0 {
		n |= 0x0008
	}
	if b&0x0040 != 0 {
		n |= 0x0004
	}
	if b&0x0020 != 0 {
		n |= 0x0040
	}
	return n
}

// convertirV23 aplica los cambios de identificadores de v2.3 a v2.4: TYER, TDAT,
// TIME y TRDA se funden en un TDRC (si no hay ya uno), en el sitio del primero
// de ellos; TORY pasa a TDOR y TSIZ se quita.
func convertirV23(frames []Frame) []Frame {
	fecha := fechaV23(frames)
	salida := make([]Frame, 0, len(frames))
	for _, f := range frames {
		switch f.ID {
		case "TSIZ":
			continue
		case "TORY":
			f.ID = "TDOR"
		case "TYER", "TDAT", "TIME", "TRDA":
			if fecha == "" {
				continue
			}
			f = Frame{ID: "TDRC", Banderas: f.Banderas, Datos: append([]byte{3}, fecha...)}
			fecha = ""
		}
		salida = append(salida, f)
	}
	return salida
}

// fechaV23 funde los frames de fecha de v2.3 en un valor de TDRC; "" si ya hay
// un TDRC o no hay fecha. TYER es el año, TDAT (DDMM) y TIME (HHMM) lo completan,
// y TRDA, de texto libre, solo vale si empieza por una fecha ISO que aporte más:
// otro texto no cabe en TDRC y se pierde.
func fechaV23(frames []Frame) string {
	e := Etiqueta{Frames: frames}
	if e.Texto("TDRC") != "" {
		return ""
	}
	anio := e.Texto("TYER")
	if dia := fechaDia(e.Texto("TDAT")); dia != "" && reCuatroCifras.MatchString(anio) {
		return anio + dia + fechaHora(e.Texto("TIME"))
	}
	if iso := reFechaISO.FindString(e.Texto("TRDA")); iso != "" && (anio == "" || strings.HasPrefix(iso, anio)) {
		return iso
	}
	return anio
}

// fechaDia pasa un TDAT (DDMM) a «-MM-DD»; "" si no es una fecha.
func fechaDia(ddmm string) string {
	if !reCuatroCifras.MatchString(ddmm) || ddmm[:2] < "01" || ddmm[:2] > "31" || ddmm[2:] < "01" || ddmm[2:] > "12" {
		return ""
	}
	return "-" + ddmm[2:] + "-" + ddmm[:2]
}

// fechaHora pasa un TIME (HHMM) a «THH:MM»; "" si no es una hora.
func fechaHora(hhmm string) string {
	if !reCuatroCifras.MatchString(hhmm) || hhmm[:2] > "23" || hhmm[2:] > "59" {
		return ""
	}
	return "T" + hhmm[:2] + ":" + hhmm[2:]
}

// serializarFrames arma los frames como ID3v2.4 (tamaños syncsafe y banderas
// tal cual), sin cabecera extendida ni relleno.
func serializarFrames(frames []Frame) []byte {
	var total int
	for _, f := range frames {
		total += tamFrame + len(f.Datos)
	}
	salida := make([]byte, 0, total)
	for _, f := range frames {
		salida = append(salida, f.ID...)
		salida = append(salida, escribirSyncsafe(len(f.Datos))...)
		salida = append(salida, byte(f.Banderas>>8), byte(f.Banderas))
		salida = append(salida, f.Datos...)
	}
	return salida
}

// noReescribible dice si el frame está comprimido o cifrado.
func noReescribible(banderas uint16) bool {
	return banderas&0x0008 != 0 || banderas&0x0004 != 0
}

// --- texto ---

// Texto devuelve los valores de los frames con ese id, unidos con "/"; "" si no
// hay ninguno.
func (e Etiqueta) Texto(id string) string {
	return strings.Join(e.Valores(id), "/")
}

// Valores devuelve todos los valores de los frames con ese id, cada uno aparte,
// en su orden y en cualquier codificación (varios por frame separados por NUL).
func (e Etiqueta) Valores(id string) []string {
	valores := []string{}
	for _, f := range e.Frames {
		if f.ID != id {
			continue
		}
		valores = append(valores, valoresTexto(f.Datos)...)
	}
	return valores
}

// FijarTexto escribe el valor como UTF-8 sin terminador; "" quita el frame.
func (e *Etiqueta) FijarTexto(id, valor string) {
	coincide := func(f Frame) bool { return f.ID == id }
	if valor == "" {
		quitarFrames(e, coincide)
		return
	}
	datos := append([]byte{3}, []byte(valor)...)
	sustituirFrame(e, coincide, Frame{ID: id, Datos: datos})
}

// TextoUsuario devuelve el primer valor del TXXX con esa descripción, sin
// distinguir mayúsculas; "" si no está.
func (e Etiqueta) TextoUsuario(descripcion string) string {
	if valores := e.ValoresUsuario(descripcion); len(valores) > 0 {
		return valores[0]
	}
	return ""
}

// ValoresUsuario devuelve todos los valores de los TXXX con esa descripción, sin
// distinguir mayúsculas, en su orden.
func (e Etiqueta) ValoresUsuario(descripcion string) []string {
	var valores []string
	for _, f := range e.Frames {
		if f.ID != "TXXX" {
			continue
		}
		desc, valor, ok := parsearTXXX(f.Datos)
		if ok && strings.EqualFold(desc, descripcion) {
			valores = append(valores, valor)
		}
	}
	return valores
}

// FijarTextoUsuario escribe el valor del TXXX con esa descripción; "" lo quita.
func (e *Etiqueta) FijarTextoUsuario(descripcion, valor string) {
	coincide := func(f Frame) bool {
		if f.ID != "TXXX" {
			return false
		}
		desc, _, ok := parsearTXXX(f.Datos)
		return ok && strings.EqualFold(desc, descripcion)
	}
	if valor == "" {
		quitarFrames(e, coincide)
		return
	}
	datos := append([]byte{3}, []byte(descripcion)...)
	datos = append(datos, 0)
	datos = append(datos, []byte(valor)...)
	sustituirFrame(e, coincide, Frame{ID: "TXXX", Datos: datos})
}

// UFID devuelve el identificador del UFID cuyo dueño es dueño; "" si no está.
func (e Etiqueta) UFID(dueno string) string {
	for _, f := range e.Frames {
		if f.ID != "UFID" {
			continue
		}
		d, id, ok := parsearUFID(f.Datos)
		if ok && d == dueno {
			return id
		}
	}
	return ""
}

// FijarUFID escribe el identificador del UFID de ese dueño; "" lo quita.
func (e *Etiqueta) FijarUFID(dueno, valor string) {
	coincide := func(f Frame) bool {
		if f.ID != "UFID" {
			return false
		}
		d, _, ok := parsearUFID(f.Datos)
		return ok && d == dueno
	}
	if valor == "" {
		quitarFrames(e, coincide)
		return
	}
	datos := append([]byte(dueno), 0)
	datos = append(datos, []byte(valor)...)
	sustituirFrame(e, coincide, Frame{ID: "UFID", Datos: datos})
}

// Imagenes devuelve los APIC de la etiqueta en orden.
func (e Etiqueta) Imagenes() []Imagen {
	var imgs []Imagen
	for _, f := range e.Frames {
		if f.ID != "APIC" {
			continue
		}
		if img, ok := parsearAPIC(f.Datos); ok {
			imgs = append(imgs, img)
		}
	}
	return imgs
}

// FijarImagenes sustituye TODOS los APIC por los indicados, al final.
func (e *Etiqueta) FijarImagenes(imgs []Imagen) {
	quitarFrames(e, func(f Frame) bool { return f.ID == "APIC" })
	for _, img := range imgs {
		datos := append([]byte{3}, []byte(img.Mime)...)
		datos = append(datos, 0)
		datos = append(datos, img.Tipo)
		datos = append(datos, []byte(img.Descripcion)...)
		datos = append(datos, 0)
		datos = append(datos, img.Datos...)
		e.Frames = append(e.Frames, Frame{ID: "APIC", Datos: datos})
	}
}

// quitarFrames borra los frames que cumplan el criterio.
func quitarFrames(e *Etiqueta, coincide func(Frame) bool) {
	salida := make([]Frame, 0, len(e.Frames))
	for _, f := range e.Frames {
		if coincide(f) {
			continue
		}
		salida = append(salida, f)
	}
	e.Frames = salida
}

// sustituirFrame deja el frame nuevo donde estaba el primero que cumpla el
// criterio y quita los repetidos; si no había ninguno, lo añade al final.
func sustituirFrame(e *Etiqueta, coincide func(Frame) bool, nuevo Frame) {
	idx := -1
	for i := range e.Frames {
		if coincide(e.Frames[i]) {
			idx = i
			break
		}
	}
	if idx < 0 {
		e.Frames = append(e.Frames, nuevo)
		return
	}
	e.Frames[idx] = nuevo
	salida := make([]Frame, 0, len(e.Frames))
	salida = append(salida, e.Frames[:idx+1]...)
	for _, f := range e.Frames[idx+1:] {
		if coincide(f) {
			continue
		}
		salida = append(salida, f)
	}
	e.Frames = salida
}

// valoresTexto descodifica el cuerpo de un frame de texto y devuelve sus
// valores (varios separados por NUL en v2.4).
func valoresTexto(datos []byte) []string {
	if len(datos) < 1 {
		return nil
	}
	switch datos[0] {
	case 0:
		return partirPorNulo(latin1AString(datos[1:]))
	case 1:
		return partirPorNulo(decodificarUTF16(datos[1:], true))
	case 2:
		return partirPorNulo(decodificarUTF16(datos[1:], false))
	case 3:
		return partirPorNulo(string(datos[1:]))
	default:
		return nil
	}
}

// partirPorNulo parte por NUL y quita los valores vacíos del final.
func partirPorNulo(texto string) []string {
	partes := strings.Split(texto, "\x00")
	for len(partes) > 0 && partes[len(partes)-1] == "" {
		partes = partes[:len(partes)-1]
	}
	return partes
}

// latin1AString convierte ISO-8859-1 (un byte por runa) a texto.
func latin1AString(datos []byte) string {
	runas := make([]rune, len(datos))
	for i, b := range datos {
		runas[i] = rune(b)
	}
	return string(runas)
}

// decodificarUTF16 descodifica unidades de 16 bits. Con BOM usa el orden que
// marca; sin BOM la codificación 1 usa little-endian.
func decodificarUTF16(datos []byte, conBOM bool) string {
	var orden binary.ByteOrder = binary.LittleEndian
	if conBOM {
		if len(datos) >= 2 {
			switch {
			case datos[0] == 0xFF && datos[1] == 0xFE:
				datos = datos[2:]
			case datos[0] == 0xFE && datos[1] == 0xFF:
				orden = binary.BigEndian
				datos = datos[2:]
			}
		}
	} else {
		orden = binary.BigEndian
	}
	unidades := make([]uint16, len(datos)/2)
	for i := range unidades {
		unidades[i] = orden.Uint16(datos[i*2:])
	}
	return string(utf16.Decode(unidades))
}

// decodificarConEncoding descodifica un texto según el byte de codificación.
func decodificarConEncoding(datos []byte, enc byte) string {
	switch enc {
	case 0:
		return latin1AString(datos)
	case 1:
		return decodificarUTF16(datos, true)
	case 2:
		return decodificarUTF16(datos, false)
	case 3:
		return string(datos)
	default:
		return ""
	}
}

// separarTerminado parte el tramo en la primera parte terminada por NUL (uno o
// dos bytes según la codificación) y el resto.
func separarTerminado(datos []byte, enc byte) ([]byte, []byte) {
	if enc == 1 || enc == 2 {
		for i := 0; i+1 < len(datos); i += 2 {
			if datos[i] == 0 && datos[i+1] == 0 {
				return datos[:i], datos[i+2:]
			}
		}
		return datos, nil
	}
	if i := bytes.IndexByte(datos, 0); i >= 0 {
		return datos[:i], datos[i+1:]
	}
	return datos, nil
}

// parsearTXXX saca la descripción y el valor de un TXXX.
func parsearTXXX(datos []byte) (string, string, bool) {
	if len(datos) < 1 {
		return "", "", false
	}
	enc := datos[0]
	descBytes, resto := separarTerminado(datos[1:], enc)
	desc := strings.TrimRight(decodificarConEncoding(descBytes, enc), "\x00")
	valor := strings.TrimRight(decodificarConEncoding(resto, enc), "\x00")
	return desc, valor, true
}

// parsearUFID saca el dueño y el identificador de un UFID.
func parsearUFID(datos []byte) (string, string, bool) {
	i := bytes.IndexByte(datos, 0)
	if i < 0 {
		return "", "", false
	}
	return latin1AString(datos[:i]), string(datos[i+1:]), true
}

// parsearAPIC saca la imagen de un APIC.
func parsearAPIC(datos []byte) (Imagen, bool) {
	if len(datos) < 1 {
		return Imagen{}, false
	}
	enc := datos[0]
	resto := datos[1:]
	i := bytes.IndexByte(resto, 0)
	if i < 0 {
		return Imagen{}, false
	}
	mime := latin1AString(resto[:i])
	resto = resto[i+1:]
	if len(resto) < 1 {
		return Imagen{}, false
	}
	tipo := resto[0]
	resto = resto[1:]
	descBytes, imgDatos := separarTerminado(resto, enc)
	desc := strings.TrimRight(decodificarConEncoding(descBytes, enc), "\x00")
	return Imagen{Tipo: tipo, Mime: mime, Descripcion: desc, Datos: imgDatos}, true
}
