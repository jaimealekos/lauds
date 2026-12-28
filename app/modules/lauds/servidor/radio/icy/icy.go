// Separa los metadatos ICY (Shoutcast/Icecast) del audio de una emisora.
//
// Muchas emisoras intercalan cada `metaint` bytes de audio un bloque de
// metadatos con el título en curso (`StreamTitle`). `Lector` entrega al
// reproductor solo el audio y avisa de cada título nuevo; `ExtraerTitulo` saca
// el título de un bloque ya suelto. Paquete puro: no toca disco ni red.
package icy

import (
	"bytes"
	"fmt"
	"io"
	"unicode/utf8"
)

// maxMetaint es el mayor metaint admitido (64 KiB).
const maxMetaint = 64 << 10

// Lector lee de r un flujo con metadatos ICY cada metaint bytes de audio y
// devuelve solo el audio. Cada título nuevo llama a alTitulo (síncrono, desde
// Read); un StreamTitle vacío también avisa, para poder limpiar el vigente.
// metaint <= 0: pasa todo tal cual.
type Lector struct {
	r        io.Reader
	metaint  int
	alTitulo func(string)

	quedan  int  // bytes de audio que faltan hasta el próximo bloque de metadatos
	hayMeta bool // ya se leyó el audio del ciclo: toca leer los metadatos

	ultimo    string
	hayUltimo bool
	err       error
}

// NuevoLector prepara la separación de metadatos sobre r.
func NuevoLector(r io.Reader, metaint int, alTitulo func(string)) *Lector {
	return &Lector{r: r, metaint: metaint, alTitulo: alTitulo}
}

// Read entrega solo audio al vuelo: cada lectura devuelve como mucho los bytes
// que faltan hasta el siguiente bloque de metadatos y no espera a completar el
// bloque entero. Los metadatos se leen perezosamente justo antes del audio del
// ciclo siguiente, de modo que los títulos se entregan antes que el audio que
// los sigue. Los errores de r (incluido io.EOF) se devuelven tal cual una vez
// entregado el audio leído.
func (l *Lector) Read(p []byte) (int, error) {
	if l.metaint > maxMetaint {
		return 0, fmt.Errorf("icy-metaint demasiado grande (%d)", l.metaint)
	}
	if l.metaint <= 0 {
		return l.r.Read(p)
	}
	if len(p) == 0 {
		return 0, nil
	}
	if l.err != nil {
		return 0, l.err
	}
	if l.quedan == 0 && l.hayMeta {
		if err := l.leerMetadatos(); err != nil {
			l.err = err
			return 0, err
		}
		l.hayMeta = false
	}
	if l.quedan == 0 {
		l.quedan = l.metaint
	}
	limite := len(p)
	if limite > l.quedan {
		limite = l.quedan
	}
	n, err := l.r.Read(p[:limite])
	if n > 0 {
		l.quedan -= n
		if l.quedan == 0 {
			l.hayMeta = true
		}
		if err != nil {
			l.err = err
		}
		return n, nil
	}
	if err != nil {
		l.err = err
		return 0, err
	}
	return 0, nil
}

// leerMetadatos lee el byte L y el bloque de L*16 bytes, extrae el título y
// avisa si cambió. L=0 significa que este ciclo no trae metadatos. Un
// StreamTitle presente pero vacío también se avisa (con "") para limpiar el
// vigente, y la deduplicación lo tiene en cuenta.
func (l *Lector) leerMetadatos() error {
	var cabecera [1]byte
	if _, err := io.ReadFull(l.r, cabecera[:]); err != nil {
		return err
	}
	largo := int(cabecera[0])
	if largo == 0 {
		return nil
	}
	bloque := make([]byte, largo*16)
	if _, err := io.ReadFull(l.r, bloque); err != nil {
		return err
	}

	titulo, hay := extraerTitulo(bloque)
	if !hay || (l.hayUltimo && titulo == l.ultimo) {
		return nil
	}
	l.ultimo = titulo
	l.hayUltimo = true
	if l.alTitulo != nil {
		l.alTitulo(titulo)
	}
	return nil
}

// ExtraerTitulo saca el valor de StreamTitle de un bloque de metadatos; "" si
// no hay StreamTitle o si el que hay no dice nada.
func ExtraerTitulo(bloque []byte) string {
	titulo, _ := extraerTitulo(bloque)
	return titulo
}

// extraerTitulo saca el valor de StreamTitle y dice si el bloque traía la
// clave (aunque su valor se quedara en "").
func extraerTitulo(bloque []byte) (string, bool) {
	marca := []byte("StreamTitle='")
	i := bytes.Index(bloque, marca)
	if i < 0 {
		return "", false
	}
	resto := bloque[i+len(marca):]

	// El valor acaba en el primer `';` posterior o, si no lo hay, en la última
	// comilla simple; si no hay ninguna, llega hasta el final del bloque.
	var valor []byte
	if j := bytes.Index(resto, []byte("';")); j >= 0 {
		valor = resto[:j]
	} else if k := bytes.LastIndexByte(resto, '\''); k >= 0 {
		valor = resto[:k]
	} else {
		valor = resto
	}

	valor = bytes.Trim(valor, "\x00 ")
	if len(valor) == 0 {
		return "", true
	}

	var texto string
	if utf8.Valid(valor) {
		texto = string(valor)
	} else {
		texto = windows1252AUTF8(valor)
	}
	if !tituloUtil(texto) {
		return "", true
	}
	return texto, true
}

// tituloUtil descarta los títulos que no dicen nada: vacíos, solo guiones o
// espacios, o solo dígitos.
func tituloUtil(texto string) bool {
	if texto == "" {
		return false
	}
	soloGuiones := true
	soloDigitos := true
	for _, r := range texto {
		if r != '-' && r != ' ' {
			soloGuiones = false
		}
		if r < '0' || r > '9' {
			soloDigitos = false
		}
	}
	return !soloGuiones && !soloDigitos
}

// cp1252Altos es la traducción de los bytes 0x80–0x9F de Windows-1252, que no
// coinciden con Latin-1. Las posiciones sin carácter asignado se dejan como el
// mismo punto de código de control, como hacen los descodificadores habituales.
var cp1252Altos = [32]rune{
	0x20AC, 0x0081, 0x201A, 0x0192, 0x201E, 0x2026, 0x2020, 0x2021,
	0x02C6, 0x2030, 0x0160, 0x2039, 0x0152, 0x008D, 0x017D, 0x008F,
	0x0090, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022, 0x2013, 0x2014,
	0x02DC, 0x2122, 0x0161, 0x203A, 0x0153, 0x009D, 0x017E, 0x0178,
}

// windows1252AUTF8 convierte bytes Windows-1252 a texto UTF-8.
func windows1252AUTF8(datos []byte) string {
	salida := make([]byte, 0, len(datos)*2)
	for _, b := range datos {
		if b >= 0x80 && b <= 0x9F {
			salida = utf8.AppendRune(salida, cp1252Altos[b-0x80])
		} else {
			salida = utf8.AppendRune(salida, rune(b))
		}
	}
	return string(salida)
}
