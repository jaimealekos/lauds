package images

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Plex guarda algunas portadas en GIF, WebP o BMP (de los agentes de música o
// subidas a mano); todas deben decodificarse con su color intacto. Son
// ficheros de testdata para que la prueba no importe codificadores, que
// registrarían también los decodificadores y taparían su falta.
func TestDecodeImageFileFormatosDePlex(t *testing.T) {
	for _, name := range []string{"solido.gif", "solido.webp", "solido.bmp"} {
		t.Run(name, func(t *testing.T) {
			img, err := decodeImageFile(filepath.Join("testdata", name), maxSourceBytes)
			if err != nil {
				t.Fatalf("no se pudo decodificar %s: %v", name, err)
			}
			if b := img.Bounds(); b.Dx() != 8 || b.Dy() != 12 {
				t.Fatalf("tamaño %dx%d, se esperaba 8x12", b.Dx(), b.Dy())
			}
			if got := meanColor(img); got != "#112233" {
				t.Fatalf("color medio %s, se esperaba #112233", got)
			}
		})
	}
}

func hugePNG(width, height uint32) []byte {
	var buf bytes.Buffer
	buf.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	chunk := func(typ string, data []byte) {
		var lenBuf [4]byte
		binary.BigEndian.PutUint32(lenBuf[:], uint32(len(data)))
		buf.Write(lenBuf[:])
		buf.WriteString(typ)
		buf.Write(data)
		crc := crc32.NewIEEE()
		_, _ = crc.Write([]byte(typ))
		_, _ = crc.Write(data)
		var crcBuf [4]byte
		binary.BigEndian.PutUint32(crcBuf[:], crc.Sum32())
		buf.Write(crcBuf[:])
	}
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:4], width)
	binary.BigEndian.PutUint32(ihdr[4:8], height)
	ihdr[8] = 8 // profundidad
	ihdr[9] = 2 // color RGB
	chunk("IHDR", ihdr)
	chunk("IEND", nil)
	return buf.Bytes()
}

func TestDecodeImageFileRejectsTooManyPixels(t *testing.T) {
	path := filepath.Join(t.TempDir(), "grande.png")
	if err := os.WriteFile(path, hugePNG(10000, 5001), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	_, err := decodeImageFile(path, maxSourceBytes)
	if err == nil || !strings.Contains(err.Error(), "píxeles") {
		t.Fatalf("err=%v, esperado error por exceso de píxeles", err)
	}
}
