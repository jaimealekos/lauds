// Medición de imágenes y cálculo del color dominante de un logo.
//
// Reconoce por los propios bytes los formatos que sirven como logo (PNG, JPEG,
// GIF, WebP, ICO y SVG), sin fiarse del Content-Type. Del resto solo hacen
// falta las medidas y, en PNG/JPEG/GIF, un color para teñir el escenario.
package logos

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"

	// Registran los decodificadores que usa image.DecodeConfig y image.Decode.
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
)

// notaMinima es la nota a partir de la cual un logo se considera aceptable.
const notaMinima = 96

// ladoMaximo es el lado máximo admitido de una imagen.
const ladoMaximo = 4096

// maxPixeles es el tope de Ancho*Alto de una imagen admitida.
const maxPixeles = ladoMaximo * ladoMaximo

// Parámetros de muestreo y filtrado del color dominante.
const (
	// rejillaColor es la rejilla de puntos que se muestrea por lado.
	rejillaColor = 32
	// cubosTono es el número de cubos de tono de 30°.
	cubosTono = 12
	// luminosidadClara es el umbral por encima del cual un punto es casi blanco.
	luminosidadClara = 0.92
	// luminosidadOscura es el umbral por debajo del cual un punto es casi negro.
	luminosidadOscura = 0.08
	// saturacionMinima es la saturación por debajo de la cual un punto es gris.
	saturacionMinima = 0.15
)

// comprobarPixeles rechaza imágenes con más de maxPixeles píxeles.
func comprobarPixeles(ancho, alto int) error {
	if int64(ancho)*int64(alto) > maxPixeles {
		return fmt.Errorf("la imagen mide %dx%d y supera el tope de %d píxeles", ancho, alto, maxPixeles)
	}
	return nil
}

// Medir identifica el formato por los bytes y devuelve el logo con medidas
// (Datos, Tipo, Ext, Ancho, Alto; sin Color). Error si no es imagen admitida o
// si pasa del tope de píxeles.
func Medir(datos []byte) (Logo, error) {
	if len(datos) == 0 {
		return Logo{}, errors.New("la imagen está vacía")
	}
	if len(datos) > TopeBytes {
		return Logo{}, fmt.Errorf("la imagen supera el tope de %d bytes", TopeBytes)
	}

	if esSVG(datos) {
		return Logo{Datos: datos, Tipo: "image/svg+xml", Ext: "svg"}, nil
	}
	if len(datos) >= 6 && datos[0] == 0 && datos[1] == 0 && datos[2] == 1 && datos[3] == 0 {
		ancho, alto, err := medirICO(datos)
		if err != nil {
			return Logo{}, err
		}
		if err := comprobarPixeles(ancho, alto); err != nil {
			return Logo{}, err
		}
		return Logo{Datos: datos, Tipo: "image/x-icon", Ext: "ico", Ancho: ancho, Alto: alto}, nil
	}
	if len(datos) >= 16 && string(datos[0:4]) == "RIFF" && string(datos[8:12]) == "WEBP" {
		ancho, alto, err := medirWebP(datos)
		if err != nil {
			return Logo{}, err
		}
		if err := comprobarPixeles(ancho, alto); err != nil {
			return Logo{}, err
		}
		return Logo{Datos: datos, Tipo: "image/webp", Ext: "webp", Ancho: ancho, Alto: alto}, nil
	}

	cfg, formato, err := image.DecodeConfig(bytes.NewReader(datos))
	if err != nil {
		return Logo{}, fmt.Errorf("formato de imagen no admitido: %w", err)
	}
	tipo, ext := tipoDeFormato(formato)
	if tipo == "" {
		return Logo{}, fmt.Errorf("formato de imagen no admitido: %s", formato)
	}
	if err := comprobarPixeles(cfg.Width, cfg.Height); err != nil {
		return Logo{}, err
	}
	return Logo{Datos: datos, Tipo: tipo, Ext: ext, Ancho: cfg.Width, Alto: cfg.Height}, nil
}

// tipoDeFormato traduce el nombre que devuelve image.DecodeConfig.
func tipoDeFormato(formato string) (string, string) {
	switch formato {
	case "png":
		return "image/png", "png"
	case "jpeg":
		return "image/jpeg", "jpg"
	case "gif":
		return "image/gif", "gif"
	default:
		return "", ""
	}
}

// esSVG mira si, tras espacios, una posible declaración XML y comentarios,
// aparece "<svg" en los primeros 1024 bytes.
func esSVG(datos []byte) bool {
	limite := len(datos)
	if limite > 1024 {
		limite = 1024
	}
	i := 0
	if bytes.HasPrefix(datos, []byte{0xEF, 0xBB, 0xBF}) {
		i = 3
	}
	for {
		for i < limite && esEspacio(datos[i]) {
			i++
		}
		if i+2 <= limite && datos[i] == '<' && datos[i+1] == '?' {
			fin := bytes.Index(datos[i:limite], []byte("?>"))
			if fin < 0 {
				return false
			}
			i += fin + 2
			continue
		}
		if i+4 <= limite && string(datos[i:i+4]) == "<!--" {
			fin := bytes.Index(datos[i:limite], []byte("-->"))
			if fin < 0 {
				return false
			}
			i += fin + 3
			continue
		}
		break
	}
	return i+4 <= limite && string(datos[i:i+4]) == "<svg"
}

func esEspacio(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}

// medirICO recorre el directorio del ICO y se queda con la entrada mayor (0
// significa 256).
func medirICO(datos []byte) (int, int, error) {
	if len(datos) < 6 {
		return 0, 0, errors.New("ICO truncado")
	}
	n := int(le16(datos[4:6]))
	mejorAncho, mejorAlto, mejorTam := 0, 0, 0
	for i := 0; i < n; i++ {
		off := 6 + i*16
		if off+16 > len(datos) {
			break
		}
		ancho := int(datos[off])
		if ancho == 0 {
			ancho = 256
		}
		alto := int(datos[off+1])
		if alto == 0 {
			alto = 256
		}
		tam := ancho
		if alto > tam {
			tam = alto
		}
		if tam > mejorTam {
			mejorAncho, mejorAlto, mejorTam = ancho, alto, tam
		}
	}
	if mejorTam == 0 {
		return 0, 0, errors.New("ICO sin entradas válidas")
	}
	return mejorAncho, mejorAlto, nil
}

// medirWebP lee las medidas de los trozos VP8 (con pérdida), VP8L (sin
// pérdida) y VP8X (contenedor con lienzo).
func medirWebP(datos []byte) (int, int, error) {
	if len(datos) < 16 {
		return 0, 0, errors.New("WebP truncado")
	}
	switch string(datos[12:16]) {
	case "VP8X":
		if len(datos) < 30 {
			return 0, 0, errors.New("WebP VP8X truncado")
		}
		return le24(datos[24:27]) + 1, le24(datos[27:30]) + 1, nil
	case "VP8 ":
		if len(datos) < 30 {
			return 0, 0, errors.New("WebP VP8 truncado")
		}
		if datos[23] != 0x9d || datos[24] != 0x01 || datos[25] != 0x2a {
			return 0, 0, errors.New("WebP VP8 sin cabecera de trama")
		}
		return le16(datos[26:28]) & 0x3fff, le16(datos[28:30]) & 0x3fff, nil
	case "VP8L":
		if len(datos) < 25 {
			return 0, 0, errors.New("WebP VP8L truncado")
		}
		if datos[20] != 0x2f {
			return 0, 0, errors.New("WebP VP8L sin firma")
		}
		bits := le32(datos[21:25])
		return int(bits&0x3fff) + 1, int((bits>>14)&0x3fff) + 1, nil
	default:
		return 0, 0, fmt.Errorf("trozo WebP no admitido: %q", string(datos[12:16]))
	}
}

func le16(b []byte) int { return int(b[0]) | int(b[1])<<8 }

func le24(b []byte) int { return int(b[0]) | int(b[1])<<8 | int(b[2])<<16 }

func le32(b []byte) uint32 {
	return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24
}

// Nota de un candidato: cuanto mayor, mejor. SVG se queda con la nota máxima;
// del resto pesa el LADO MENOR, de modo que una imagen muy apaisada (como un
// og:image 1200x630, que vale 630) no se sobrevalora por su lado largo. Esa es
// la penalización por relación de aspecto: cuanto menos cuadrada, menos pesa su
// lado largo.
func Nota(l Logo) int {
	if l.Tipo == "image/svg+xml" {
		return 1024
	}
	if l.Ancho <= 0 || l.Alto <= 0 {
		return 0
	}
	if l.Alto < l.Ancho {
		return l.Alto
	}
	return l.Ancho
}

// ColorDominante calcula el color de un logo PNG, JPEG o GIF; "" para el resto
// o si no hay color claro.
func ColorDominante(l Logo) string {
	switch l.Tipo {
	case "image/png", "image/jpeg", "image/gif":
	default:
		return ""
	}
	if int64(l.Ancho)*int64(l.Alto) > maxPixeles {
		return ""
	}
	img, _, err := image.Decode(bytes.NewReader(l.Datos))
	if err != nil {
		return ""
	}
	caja := img.Bounds()
	if caja.Dx() <= 0 || caja.Dy() <= 0 {
		return ""
	}

	var cubos [cubosTono]struct{ r, g, b, peso float64 }
	for i := 0; i < rejillaColor; i++ {
		for j := 0; j < rejillaColor; j++ {
			x := caja.Min.X + i*caja.Dx()/rejillaColor
			y := caja.Min.Y + j*caja.Dy()/rejillaColor
			n := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			if n.A < 128 {
				continue
			}
			r := float64(n.R) / 255
			g := float64(n.G) / 255
			b := float64(n.B) / 255
			h, s, l := hsl(r, g, b)
			if l > luminosidadClara || l < luminosidadOscura || s < saturacionMinima {
				continue
			}
			c := &cubos[int(h/30)%cubosTono]
			c.r += r * s
			c.g += g * s
			c.b += b * s
			c.peso += s
		}
	}

	mejor := -1
	for i := range cubos {
		if mejor < 0 || cubos[i].peso > cubos[mejor].peso {
			mejor = i
		}
	}
	if mejor < 0 || cubos[mejor].peso == 0 {
		return ""
	}
	ganador := cubos[mejor]
	return fmt.Sprintf("#%02x%02x%02x",
		canal(ganador.r/ganador.peso),
		canal(ganador.g/ganador.peso),
		canal(ganador.b/ganador.peso))
}

// hsl convierte componentes RGB en [0,1] a tono (0-360), saturación y
// luminosidad.
func hsl(r, g, b float64) (h, s, l float64) {
	max := math.Max(r, math.Max(g, b))
	min := math.Min(r, math.Min(g, b))
	l = (max + min) / 2
	if max == min {
		return 0, 0, l
	}
	d := max - min
	if l > 0.5 {
		s = d / (2 - max - min)
	} else {
		s = d / (max + min)
	}
	switch max {
	case r:
		h = (g - b) / d
		if g < b {
			h += 6
		}
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	return h * 60, s, l
}

// canal redondea un componente en [0,1] a un entero 0-255.
func canal(v float64) int {
	n := int(math.Round(v * 255))
	if n < 0 {
		return 0
	}
	if n > 255 {
		return 255
	}
	return n
}
