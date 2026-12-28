// Dibuja el icono de lauds: la vidriera de la marca (marca/arco.svg), una ventana
// gótica dorada con la cruz en hueco y dos vanos de cristales de color, sobre fondo
// casi negro.
// Escribe el .ico de la app (16, 24, 32, 48, 64 y 256 px) y el PNG de 180 px
// para la pantalla de inicio de iOS, usando solo la biblioteca estándar.
package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
)

var tamanos = []int{16, 24, 32, 48, 64, 256}

func main() {
	salida := flag.String("o", "lauds.ico", "ruta del .ico de salida")
	apple := flag.String("apple", "", "ruta del PNG de 180 px para iOS (vacía: no se escribe)")
	flag.Parse()

	if *apple != "" {
		if err := escribirPNG(*apple, dibujar(ladoApple, false)); err != nil {
			fmt.Fprintf(os.Stderr, "no se pudo escribir %s: %v\n", *apple, err)
			os.Exit(1)
		}
	}

	var fichero bytes.Buffer
	// Cabecera ICONDIR: reservado 0, tipo 1 (icono), número de imágenes.
	_ = binary.Write(&fichero, binary.LittleEndian, uint16(0))
	_ = binary.Write(&fichero, binary.LittleEndian, uint16(1))
	_ = binary.Write(&fichero, binary.LittleEndian, uint16(len(tamanos)))

	imagenes := make([][]byte, len(tamanos))
	for i, lado := range tamanos {
		imagenes[i] = imagenICO(lado)
	}
	offset := uint32(6 + 16*len(tamanos))
	for i, lado := range tamanos {
		ancho := byte(lado)
		if lado == 256 {
			ancho = 0
		}
		_ = binary.Write(&fichero, binary.LittleEndian, ancho)
		_ = binary.Write(&fichero, binary.LittleEndian, ancho)
		_ = fichero.WriteByte(0) // colores de paleta
		_ = fichero.WriteByte(0) // reservado
		_ = binary.Write(&fichero, binary.LittleEndian, uint16(1))
		_ = binary.Write(&fichero, binary.LittleEndian, uint16(32))
		_ = binary.Write(&fichero, binary.LittleEndian, uint32(len(imagenes[i])))
		_ = binary.Write(&fichero, binary.LittleEndian, offset)
		offset += uint32(len(imagenes[i]))
	}
	for _, datos := range imagenes {
		_, _ = fichero.Write(datos)
	}
	if err := os.WriteFile(*salida, fichero.Bytes(), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "no se pudo escribir %s: %v\n", *salida, err)
		os.Exit(1)
	}
}

const (
	ladoApple  = 180
	radioFondo = 24.0 // esquinas del cuadrado de fondo, en unidades de 128×128
	muestras   = 8    // por lado de píxel, para suavizar los bordes
)

var (
	fondo = color.NRGBA{R: 0x0a, G: 0x0c, B: 0x12, A: 0xff}
	oro   = color.NRGBA{R: 0xe8, G: 0xc2, B: 0x68, A: 0xff}

	// Cristales: los del tema oscuro de la web (core/web/css/app.css, --vidrio-*).
	cielo     = color.NRGBA{R: 0x4a, G: 0x7f, B: 0xe0, A: 0xff}
	alba      = color.NRGBA{R: 0xc9, G: 0x3a, B: 0x2e, A: 0xff}
	horizonte = color.NRGBA{R: 0xe8, G: 0x79, B: 0x2f, A: 0xff}
	sol       = color.NRGBA{R: 0xff, G: 0xe9, B: 0xae, A: 0xff}
)

// arco es un vano apuntado: jambas rectas hasta la altura del arranque y dos
// arcos de circunferencia que se cruzan en la punta.
type arco struct {
	centro, ancho, arranque, base, radio float64
}

func (a arco) contiene(x, y float64) bool {
	dx := math.Abs(x - a.centro)
	if dx > a.ancho/2 || y > a.base {
		return false
	}
	return y >= a.arranque || math.Hypot(dx+a.radio-a.ancho/2, y-a.arranque) <= a.radio
}

// Geometría en unidades de 128×128, la misma que marca/arco.svg.
var (
	ventana = arco{centro: 64, ancho: 96, arranque: 73, base: 122, radio: 74}
	vanos   = []vano{nuevoVano(43), nuevoVano(85)}
)

const centroVentana = 62.86 // mitad de la altura de la ventana

const (
	anchoVano    = 28.0
	arranqueVano = 78.0
	baseVano     = 110.0
	radioLobulo  = anchoVano * .29
)

type punto struct{ x, y float64 }

// vano es un hueco con cabeza trilobulada: rectángulo, un lóbulo a cada lado y
// una punta curva en medio.
type vano struct {
	centro float64
	punta  []punto
}

func nuevoVano(centro float64) vano {
	en := func(x, y float64) punto { return punto{centro + x*radioLobulo, arranqueVano + y*anchoVano} }
	izquierda, cima, derecha, pie := en(-1, -.42), en(0, -.98), en(1, -.42), en(0, 0)
	var punta []punto
	punta = append(punta, curva(izquierda, en(-1, -.72), cima)...)
	punta = append(punta, curva(cima, en(1, -.72), derecha)...)
	punta = append(punta, curva(derecha, en(.9, -.1), pie)...)
	punta = append(punta, curva(pie, en(-.9, -.1), izquierda)...)
	return vano{centro: centro, punta: punta}
}

// curva devuelve los puntos de una Bézier cuadrática, sin el último.
func curva(a, control, b punto) []punto {
	const tramos = 10
	puntos := make([]punto, tramos)
	for i := range puntos {
		t := float64(i) / tramos
		u := 1 - t
		puntos[i] = punto{u*u*a.x + 2*t*u*control.x + t*t*b.x, u*u*a.y + 2*t*u*control.y + t*t*b.y}
	}
	return puntos
}

func (v vano) contiene(x, y float64) bool {
	dx := math.Abs(x - v.centro)
	if dx <= anchoVano/2 && y >= arranqueVano && y <= baseVano {
		return true
	}
	return math.Hypot(dx-(anchoVano/2-radioLobulo), y-arranqueVano) <= radioLobulo || enPoligono(v.punta, x, y)
}

func enPoligono(poligono []punto, x, y float64) bool {
	dentro := false
	for i, a := range poligono {
		b := poligono[(i+1)%len(poligono)]
		if (a.y > y) != (b.y > y) && x < a.x+(b.x-a.x)*(y-a.y)/(b.y-a.y) {
			dentro = !dentro
		}
	}
	return dentro
}

func enCruz(x, y float64) bool {
	return (x >= 59 && x <= 69 && y >= 13 && y <= 64) || (x >= 47 && x <= 81 && y >= 24 && y <= 34)
}

// Los cristales son discos con el mismo centro, al pie de los vanos: el sol, el
// horizonte y el alba; lo que queda fuera es cielo.
var cristales = []struct {
	radio float64
	color color.NRGBA
}{{30, sol}, {44, horizonte}, {58, alba}}

const (
	centroCristalX, centroCristalY = 64, 118
	medioPlomo                     = 1.5 // mitad del grosor de la línea entre cristales
	junta                          = 2.0 // borde oscuro del vano por dentro
	ladoConPlomo                   = 32  // por debajo, las líneas solo ensucian el color
)

func cristal(v vano, x, y float64, conPlomo bool) color.NRGBA {
	if conPlomo && enJunta(v, x, y) {
		return fondo
	}
	distancia := math.Hypot(x-centroCristalX, y-centroCristalY)
	for _, c := range cristales {
		if conPlomo && math.Abs(distancia-c.radio) <= medioPlomo {
			return fondo
		}
		if distancia < c.radio {
			return c.color
		}
	}
	return cielo
}

func enJunta(v vano, x, y float64) bool {
	const direcciones = 8
	for i := 0; i < direcciones; i++ {
		angulo := 2 * math.Pi * float64(i) / direcciones
		if !v.contiene(x+junta*math.Cos(angulo), y+junta*math.Sin(angulo)) {
			return true
		}
	}
	return false
}

// escalaPara dice cuánto ocupa la ventana dentro del fondo: a 24 px o menos, casi todo.
func escalaPara(lado int) float64 {
	if lado <= 24 {
		return .92
	}
	return .82
}

// colorEn dice de qué color es la ventana en un punto del icono.
func colorEn(x, y, escala float64, conPlomo bool) color.NRGBA {
	x, y = 64+(x-64)/escala, centroVentana+(y-64)/escala
	if !ventana.contiene(x, y) || enCruz(x, y) {
		return fondo
	}
	for _, v := range vanos {
		if v.contiene(x, y) {
			return cristal(v, x, y, conPlomo)
		}
	}
	return oro
}

func enFondo(x, y float64) bool {
	qx := math.Max(math.Abs(x-64)-(64-radioFondo), 0)
	qy := math.Max(math.Abs(y-64)-(64-radioFondo), 0)
	return math.Hypot(qx, qy) <= radioFondo
}

// dibujar pinta el icono; sin redondear, el fondo llena el cuadrado (iOS
// recorta las esquinas por su cuenta).
func dibujar(lado int, redondeado bool) *image.NRGBA {
	escalaVentana := escalaPara(lado)
	escala := 128.0 / float64(lado)
	img := image.NewNRGBA(image.Rect(0, 0, lado, lado))
	for py := 0; py < lado; py++ {
		for px := 0; px < lado; px++ {
			var suma [3]int
			cubierto := 0
			for sy := 0; sy < muestras; sy++ {
				for sx := 0; sx < muestras; sx++ {
					x := (float64(px) + (float64(sx)+0.5)/muestras) * escala
					y := (float64(py) + (float64(sy)+0.5)/muestras) * escala
					if redondeado && !enFondo(x, y) {
						continue
					}
					cubierto++
					c := colorEn(x, y, escalaVentana, lado >= ladoConPlomo)
					suma[0] += int(c.R)
					suma[1] += int(c.G)
					suma[2] += int(c.B)
				}
			}
			if cubierto == 0 {
				continue
			}
			media := func(canal int) uint8 { return uint8(math.Round(float64(suma[canal]) / float64(cubierto))) }
			alfa := uint8(math.Round(float64(cubierto) * 255 / (muestras * muestras)))
			img.SetNRGBA(px, py, color.NRGBA{R: media(0), G: media(1), B: media(2), A: alfa})
		}
	}
	return img
}

func escribirPNG(ruta string, img image.Image) error {
	var datos bytes.Buffer
	if err := png.Encode(&datos, img); err != nil {
		return err
	}
	return os.WriteFile(ruta, datos.Bytes(), 0o644)
}

// imagenICO devuelve una imagen BMP/DIB de 32 bits con máscara AND, en el
// formato que guarda un .ico.
func imagenICO(lado int) []byte {
	img := dibujar(lado, true)

	// BITMAPINFOHEADER de 40 bytes con altura doble (XOR + AND).
	var salida bytes.Buffer
	escribir := func(v any) { _ = binary.Write(&salida, binary.LittleEndian, v) }
	escribir(uint32(40))
	escribir(int32(lado))
	escribir(int32(lado * 2))
	escribir(uint16(1))
	escribir(uint16(32))
	escribir(uint32(0)) // BI_RGB
	escribir(uint32(0))
	escribir(int32(0))
	escribir(int32(0))
	escribir(uint32(0))
	escribir(uint32(0))

	// Mapa XOR, de abajo arriba, BGRA.
	for y := lado - 1; y >= 0; y-- {
		for x := 0; x < lado; x++ {
			c := img.NRGBAAt(x, y)
			_ = salida.WriteByte(c.B)
			_ = salida.WriteByte(c.G)
			_ = salida.WriteByte(c.R)
			_ = salida.WriteByte(c.A)
		}
	}
	// Máscara AND, de abajo arriba, 1 bit por píxel, filas a 32 bits.
	filaBytes := ((lado + 31) / 32) * 4
	mascara := make([]byte, filaBytes)
	for y := lado - 1; y >= 0; y-- {
		for i := range mascara {
			mascara[i] = 0
		}
		for x := 0; x < lado; x++ {
			if img.NRGBAAt(x, y).A < 128 {
				mascara[x/8] |= 1 << (7 - uint(x%8))
			}
		}
		_, _ = salida.Write(mascara)
	}
	return salida.Bytes()
}
