package logos

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"strconv"
	"testing"
)

// pngBytes codifica una imagen a PNG en memoria.
func pngBytes(img image.Image) []byte {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

// imagenLlena crea una imagen opaca de un solo color.
func imagenLlena(ancho, alto int, c color.NRGBA) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, ancho, alto))
	for y := 0; y < alto; y++ {
		for x := 0; x < ancho; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

// imagenRojaConBorde pinta un cuadrado rojo con borde blanco sobre fondo
// transparente.
func imagenRojaConBorde(lado int) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, lado, lado))
	for y := 0; y < lado; y++ {
		for x := 0; x < lado; x++ {
			if x < 2 || y < 2 || x >= lado-2 || y >= lado-2 {
				img.SetNRGBA(x, y, color.NRGBA{255, 255, 255, 255})
			} else {
				img.SetNRGBA(x, y, color.NRGBA{255, 0, 0, 255})
			}
		}
	}
	return img
}

// icoBytes monta un ICO con entradas del tamaño indicado (256 se codifica como
// 0). El directorio basta: Medir no lee los datos de las imágenes.
func icoBytes(lados ...int) []byte {
	datos := make([]byte, 6+len(lados)*16)
	datos[2] = 1
	binary.LittleEndian.PutUint16(datos[4:6], uint16(len(lados)))
	for i, lado := range lados {
		off := 6 + i*16
		if lado != 256 {
			datos[off] = byte(lado)
			datos[off+1] = byte(lado)
		}
	}
	return datos
}

// webpBytesVP8X monta un WebP con trozo VP8X y un lienzo de ancho×alto.
func webpBytesVP8X(ancho, alto int) []byte {
	datos := make([]byte, 30)
	copy(datos[0:4], "RIFF")
	binary.LittleEndian.PutUint32(datos[4:8], uint32(len(datos)-8))
	copy(datos[8:12], "WEBP")
	copy(datos[12:16], "VP8X")
	binary.LittleEndian.PutUint32(datos[16:20], 10)
	ponerLE24(datos[24:27], ancho-1)
	ponerLE24(datos[27:30], alto-1)
	return datos
}

// webpBytesVP8 monta un WebP con trozo VP8 y una cabecera de trama con las
// medidas.
func webpBytesVP8(ancho, alto int) []byte {
	datos := make([]byte, 30)
	copy(datos[0:4], "RIFF")
	binary.LittleEndian.PutUint32(datos[4:8], uint32(len(datos)-8))
	copy(datos[8:12], "WEBP")
	copy(datos[12:16], "VP8 ")
	binary.LittleEndian.PutUint32(datos[16:20], 10)
	datos[23], datos[24], datos[25] = 0x9d, 0x01, 0x2a
	binary.LittleEndian.PutUint16(datos[26:28], uint16(ancho))
	binary.LittleEndian.PutUint16(datos[28:30], uint16(alto))
	return datos
}

// webpBytesVP8L monta un WebP sin pérdida con las medidas empaquetadas.
func webpBytesVP8L(ancho, alto int) []byte {
	datos := make([]byte, 25)
	copy(datos[0:4], "RIFF")
	binary.LittleEndian.PutUint32(datos[4:8], uint32(len(datos)-8))
	copy(datos[8:12], "WEBP")
	copy(datos[12:16], "VP8L")
	binary.LittleEndian.PutUint32(datos[16:20], 5)
	datos[20] = 0x2f
	bits := uint32(ancho-1) | uint32(alto-1)<<14
	binary.LittleEndian.PutUint32(datos[21:25], bits)
	return datos
}

func ponerLE24(b []byte, v int) {
	b[0] = byte(v)
	b[1] = byte(v >> 8)
	b[2] = byte(v >> 16)
}

// parseHex traduce "#rrggbb" a sus componentes.
func parseHex(s string) (int, int, int, bool) {
	if len(s) != 7 || s[0] != '#' {
		return 0, 0, 0, false
	}
	v, err := strconv.ParseUint(s[1:], 16, 32)
	if err != nil {
		return 0, 0, 0, false
	}
	return int(v>>16) & 0xff, int(v>>8) & 0xff, int(v) & 0xff, true
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func TestMedirPNGProporcionYNota(t *testing.T) {
	ancha, err := Medir(pngBytes(imagenLlena(200, 100, color.NRGBA{10, 20, 30, 255})))
	if err != nil {
		t.Fatalf("Medir(200x100): %v", err)
	}
	if ancha.Tipo != "image/png" || ancha.Ext != "png" || ancha.Ancho != 200 || ancha.Alto != 100 {
		t.Fatalf("medidas inesperadas: %+v", ancha)
	}
	if nota := Nota(ancha); nota != 100 {
		t.Fatalf("Nota(200x100) = %d, quiero 100", nota)
	}

	cuadrada, err := Medir(pngBytes(imagenLlena(180, 180, color.NRGBA{10, 20, 30, 255})))
	if err != nil {
		t.Fatalf("Medir(180x180): %v", err)
	}
	if nota := Nota(cuadrada); nota != 180 {
		t.Fatalf("Nota(180x180) = %d, quiero 180", nota)
	}
}

// TestNotaLadoMenor: una imagen apaisada puntúa por su lado menor, no por el
// mayor ni por el mayor a la mitad.
func TestNotaLadoMenor(t *testing.T) {
	ancha, err := Medir(pngBytes(imagenLlena(1200, 630, color.NRGBA{10, 20, 30, 255})))
	if err != nil {
		t.Fatalf("Medir(1200x630): %v", err)
	}
	if nota := Nota(ancha); nota != 630 {
		t.Fatalf("Nota(1200x630) = %d, quiero 630", nota)
	}
}

func TestMedirJPEGyGIF(t *testing.T) {
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, imagenLlena(50, 50, color.NRGBA{1, 2, 3, 255}), nil); err != nil {
		t.Fatal(err)
	}
	l, err := Medir(jpg.Bytes())
	if err != nil || l.Tipo != "image/jpeg" || l.Ext != "jpg" || l.Ancho != 50 || l.Alto != 50 {
		t.Fatalf("Medir(JPEG) = %+v, %v", l, err)
	}

	var gifBuf bytes.Buffer
	if err := gif.Encode(&gifBuf, imagenLlena(40, 30, color.NRGBA{1, 2, 3, 255}), nil); err != nil {
		t.Fatal(err)
	}
	l, err = Medir(gifBuf.Bytes())
	if err != nil || l.Tipo != "image/gif" || l.Ext != "gif" || l.Ancho != 40 || l.Alto != 30 {
		t.Fatalf("Medir(GIF) = %+v, %v", l, err)
	}
}

func TestMedirICOEntradaMayor(t *testing.T) {
	l, err := Medir(icoBytes(16, 32, 0))
	if err != nil {
		t.Fatalf("Medir(ICO): %v", err)
	}
	if l.Tipo != "image/x-icon" || l.Ext != "ico" || l.Ancho != 256 || l.Alto != 256 {
		t.Fatalf("Medir(ICO) = %+v", l)
	}
}

func TestMedirWebP(t *testing.T) {
	casos := []struct {
		nombre string
		datos  []byte
		ancho  int
		alto   int
	}{
		{"VP8X", webpBytesVP8X(300, 300), 300, 300},
		{"VP8", webpBytesVP8(320, 240), 320, 240},
		{"VP8L", webpBytesVP8L(64, 48), 64, 48},
	}
	for _, c := range casos {
		l, err := Medir(c.datos)
		if err != nil {
			t.Fatalf("Medir(WebP %s): %v", c.nombre, err)
		}
		if l.Tipo != "image/webp" || l.Ext != "webp" || l.Ancho != c.ancho || l.Alto != c.alto {
			t.Fatalf("Medir(WebP %s) = %+v", c.nombre, l)
		}
	}
}

func TestMedirSVG(t *testing.T) {
	svg := []byte("  <?xml version=\"1.0\"?>\n<!-- logo -->\n<svg xmlns=\"http://www.w3.org/2000/svg\"></svg>")
	l, err := Medir(svg)
	if err != nil {
		t.Fatalf("Medir(SVG): %v", err)
	}
	if l.Tipo != "image/svg+xml" || l.Ext != "svg" || l.Ancho != 0 || l.Alto != 0 {
		t.Fatalf("Medir(SVG) = %+v", l)
	}
	if nota := Nota(l); nota != 1024 {
		t.Fatalf("Nota(SVG) = %d, quiero 1024", nota)
	}
}

func TestMedirRechazaHTMLYGrandes(t *testing.T) {
	if _, err := Medir([]byte("<!DOCTYPE html><html><body>hola</body></html>")); err == nil {
		t.Fatal("Medir(texto HTML) no devolvió error")
	}
	if _, err := Medir(make([]byte, TopeBytes+1)); err == nil {
		t.Fatal("Medir(imagen por encima del tope) no devolvió error")
	}
}

// TestMedirRechazaDemasiadosPixeles exige el error cuando Ancho*Alto pasa de
// maxPixeles; justo en el tope se admite.
func TestMedirRechazaDemasiadosPixeles(t *testing.T) {
	if _, err := Medir(webpBytesVP8X(ladoMaximo, ladoMaximo)); err != nil {
		t.Fatalf("Medir(%dx%d) en el tope devolvió error: %v", ladoMaximo, ladoMaximo, err)
	}
	if _, err := Medir(webpBytesVP8X(ladoMaximo+1, ladoMaximo+1)); err == nil {
		t.Fatal("Medir por encima de maxPixeles no devolvió error")
	}
}

// TestColorDominanteNoDecodificaPorEncimaDelTope comprueba que un logo con
// medidas por encima de maxPixeles no se decodifica: aunque sus bytes sean un
// rojo válido, devuelve "".
func TestColorDominanteNoDecodificaPorEncimaDelTope(t *testing.T) {
	l := Logo{
		Datos: pngBytes(imagenLlena(64, 64, color.NRGBA{255, 0, 0, 255})),
		Tipo:  "image/png",
		Ancho: ladoMaximo + 1,
		Alto:  ladoMaximo + 1,
	}
	if got := ColorDominante(l); got != "" {
		t.Fatalf("ColorDominante por encima del tope = %q, quiero \"\"", got)
	}
}

func TestColorDominanteRojo(t *testing.T) {
	l, err := Medir(pngBytes(imagenRojaConBorde(100)))
	if err != nil {
		t.Fatal(err)
	}
	hex := ColorDominante(l)
	r, g, b, ok := parseHex(hex)
	if !ok {
		t.Fatalf("ColorDominante = %q, no es #rrggbb", hex)
	}
	if absInt(r-255) > 2 || g > 2 || b > 2 {
		t.Fatalf("ColorDominante = %q, esperaba rojo (±2)", hex)
	}
}

func TestColorDominanteGrisYTransparente(t *testing.T) {
	gris, err := Medir(pngBytes(imagenLlena(64, 64, color.NRGBA{128, 128, 128, 255})))
	if err != nil {
		t.Fatal(err)
	}
	if got := ColorDominante(gris); got != "" {
		t.Fatalf("ColorDominante(gris) = %q, quiero \"\"", got)
	}

	transparente, err := Medir(pngBytes(imagenLlena(64, 64, color.NRGBA{255, 0, 0, 0})))
	if err != nil {
		t.Fatal(err)
	}
	if got := ColorDominante(transparente); got != "" {
		t.Fatalf("ColorDominante(transparente) = %q, quiero \"\"", got)
	}
}
