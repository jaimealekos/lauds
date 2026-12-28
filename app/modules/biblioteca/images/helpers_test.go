package images

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"log"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"lauds/common/model"
)

func solidImage(width, height int, r, g, b uint8) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i] = r
		img.Pix[i+1] = g
		img.Pix[i+2] = b
		img.Pix[i+3] = 255
	}
	return img
}

func gradientImage(width, height int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			i := y*img.Stride + x*4
			img.Pix[i] = uint8(x * 255 / max(width-1, 1))
			img.Pix[i+1] = uint8(y * 255 / max(height-1, 1))
			img.Pix[i+2] = 128
			img.Pix[i+3] = 255
		}
	}
	return img
}

func encodeImage(t *testing.T, img image.Image, format string) []byte {
	t.Helper()
	var buf bytes.Buffer
	var err error
	switch format {
	case "jpeg":
		err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80})
	case "png":
		err = png.Encode(&buf, img)
	default:
		t.Fatalf("formato de prueba no admitido: %s", format)
	}
	if err != nil {
		t.Fatalf("no se pudo codificar la imagen de prueba: %v", err)
	}
	return buf.Bytes()
}

func writeImageFile(t *testing.T, path string, img image.Image, format string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("no se pudo crear %s: %v", filepath.Dir(path), err)
	}
	data := encodeImage(t, img, format)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("no se pudo escribir %s: %v", path, err)
	}
}

func newTestStore(t *testing.T, plexDir, cacheDir string, widths []int) *Store {
	t.Helper()
	st, err := New(Options{
		PlexDataDir: plexDir,
		CacheDir:    cacheDir,
		Widths:      widths,
		Logger:      log.New(io.Discard, "", 0),
	})
	if err != nil {
		t.Fatalf("images.New: %v", err)
	}
	return st
}

func sha1Hex(s string) string {
	sum := sha1.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

func metadataCombinedPath(plexDir, folder, guid, sub string) string {
	h := sha1Hex(guid)
	return filepath.Join(plexDir, "Metadata", folder, h[:1], h[1:]+".bundle", "Contents", "_combined", filepath.FromSlash(sub))
}

func metadataUploadsPath(plexDir, folder, guid, sub string) string {
	h := sha1Hex(guid)
	return filepath.Join(plexDir, "Metadata", folder, h[:1], h[1:]+".bundle", "Uploads", filepath.FromSlash(sub))
}

func mediaLocalPath(plexDir, rest string) string {
	return filepath.Join(plexDir, "Media", "localhost", filepath.FromSlash(rest))
}

func getImage(h http.Handler, target string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decodedSize(t *testing.T, data []byte) (int, int) {
	t.Helper()
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("la respuesta no es una imagen decodificable: %v", err)
	}
	return img.Bounds().Dx(), img.Bounds().Dy()
}

func snapshotWith(items ...model.Item) *model.Snapshot {
	return &model.Snapshot{Items: items}
}

func movieItem(id, poster string) model.Item {
	return model.Item{ID: id, Kind: model.KindMovie, Images: model.Images{Poster: poster}}
}

func meanHexFromImageFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("no se pudo leer %s: %v", path, err)
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("no se pudo decodificar %s: %v", path, err)
	}
	bounds := img.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(out, out.Bounds(), img, bounds.Min, draw.Src)
	var sr, sg, sb, n uint64
	for y := 0; y < out.Bounds().Dy(); y++ {
		row := out.Pix[y*out.Stride:]
		for x := 0; x < out.Bounds().Dx(); x++ {
			i := x * 4
			sr += uint64(row[i])
			sg += uint64(row[i+1])
			sb += uint64(row[i+2])
			n++
		}
	}
	toByte := func(v uint64) uint8 {
		return uint8(math.Round(float64(v) / float64(n)))
	}
	return fmt.Sprintf("#%02x%02x%02x", toByte(sr), toByte(sg), toByte(sb))
}
