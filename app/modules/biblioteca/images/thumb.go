// Lectura, decodificación (JPEG, PNG, GIF, WebP y BMP, los formatos que
// guarda Plex), reducción por caja, codificación JPEG y color
// medio de las portadas.
package images

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"
)

const (
	maxSourceBytes   = 40 << 20
	maxDownloadBytes = 15 << 20
	maxSourcePixels  = 50_000_000
	jpegQuality      = 80
)

// errGone marca un origen que ya no está disponible de forma definitiva.
var errGone = errors.New("la portada ya no está disponible")

func keyPrefix(key string) string {
	if len(key) > 2 {
		return key[:2]
	}
	return key
}

func (s *Store) thumbPath(width int, key string) string {
	return filepath.Join(s.cacheDir, strconv.Itoa(width), keyPrefix(key), key+".jpg")
}

func (s *Store) originPath(key string) string {
	return filepath.Join(s.cacheDir, "origen", keyPrefix(key), key)
}

func (s *Store) generateThumb(key string, width int, o origin) error {
	id := fmt.Sprintf("%s/%d", key, width)
	err := s.runOnce(s.generating, id, func() error {
		path := s.thumbPath(width, key)
		if _, err := os.Stat(path); err == nil {
			return nil
		}
		s.limit <- struct{}{}
		defer func() { <-s.limit }()
		if _, err := os.Stat(path); err == nil {
			return nil
		}
		if s.onGenerate != nil {
			s.onGenerate(key)
		}
		srcPath := o.src
		if o.isURL {
			p, err := s.ensureOrigin(key, o.src)
			if err != nil {
				return err
			}
			srcPath = p
		}
		if s.onReadSource != nil {
			s.onReadSource(srcPath)
		}
		img, err := decodeImageFile(srcPath, maxSourceBytes)
		if err != nil {
			if o.isURL {
				if rmErr := os.Remove(srcPath); rmErr != nil && !os.IsNotExist(rmErr) {
					s.logger.Printf("images: no se pudo borrar el origen inválido %s: %v", srcPath, rmErr)
				}
			}
			return err
		}
		resized := resizeBox(img, width)
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, resized, &jpeg.Options{Quality: jpegQuality}); err != nil {
			return fmt.Errorf("no se pudo codificar la miniatura en JPEG: %w", err)
		}
		if err := atomicWrite(path, 0o644, func(f *os.File) error {
			_, err := f.Write(buf.Bytes())
			return err
		}); err != nil {
			return fmt.Errorf("no se pudo escribir la miniatura %s: %w", path, err)
		}
		if width == s.firstWidth {
			s.setColor(key, meanColor(resized))
		}
		return nil
	})
	if err != nil {
		if s.sourceIsGone(o, err) {
			s.markMissing(key, o.src)
		} else {
			s.markFailed(key)
		}
	}
	return err
}

func (s *Store) ensureOrigin(key, rawURL string) (string, error) {
	path := s.originPath(key)
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	err := s.runOnce(s.downloading, key, func() error {
		if _, err := os.Stat(path); err == nil {
			return nil
		}
		req, err := http.NewRequest(http.MethodGet, rawURL, nil)
		if err != nil {
			return fmt.Errorf("URL de portada no válida: %w", err)
		}
		resp, err := s.client.Do(req)
		if err != nil {
			return fmt.Errorf("no se pudo descargar la portada: %w", err)
		}
		defer resp.Body.Close()
		// 408 y 429 son pasajeros: se reintentan como un 5xx.
		if resp.StatusCode >= 400 && resp.StatusCode < 500 &&
			resp.StatusCode != http.StatusRequestTimeout && resp.StatusCode != http.StatusTooManyRequests {
			return fmt.Errorf("%w: la descarga de la portada devolvió %s", errGone, resp.Status)
		}
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("la descarga de la portada devolvió %s", resp.Status)
		}
		if resp.ContentLength > maxDownloadBytes {
			return fmt.Errorf("la descarga de la portada (%d bytes) supera el límite de %d MiB", resp.ContentLength, maxDownloadBytes>>20)
		}
		return atomicWrite(path, 0o644, func(f *os.File) error {
			n, err := io.Copy(f, io.LimitReader(resp.Body, maxDownloadBytes+1))
			if err != nil {
				return fmt.Errorf("error al leer la descarga de la portada: %w", err)
			}
			if n > maxDownloadBytes {
				return fmt.Errorf("la descarga de la portada supera el límite de %d MiB", maxDownloadBytes>>20)
			}
			if _, err := f.Seek(0, io.SeekStart); err != nil {
				return fmt.Errorf("no se pudo releer la descarga de la portada: %w", err)
			}
			if _, _, err := image.DecodeConfig(f); err != nil {
				return fmt.Errorf("la descarga de la portada no es una imagen válida: %w", err)
			}
			return nil
		})
	})
	if err != nil {
		return "", err
	}
	return path, nil
}

func decodeImageFile(path string, maxBytes int64) (*image.RGBA, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("no se pudo abrir la imagen %s: %w", path, err)
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil && info.Mode().IsRegular() && info.Size() > maxBytes {
		return nil, fmt.Errorf("la imagen %s supera el tamaño máximo de %d MiB", path, maxBytes>>20)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("no se pudo leer la imagen %s: %w", path, err)
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("la imagen %s supera el tamaño máximo de %d MiB", path, maxBytes>>20)
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		if errors.Is(err, image.ErrFormat) {
			return nil, errors.New("formato de imagen no admitido")
		}
		return nil, fmt.Errorf("no se pudo leer la cabecera de la imagen %s: %w", path, err)
	}
	if int64(config.Width)*int64(config.Height) > maxSourcePixels {
		return nil, fmt.Errorf("la imagen %s tiene %dx%d píxeles y supera el máximo de %d", path, config.Width, config.Height, maxSourcePixels)
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		if errors.Is(err, image.ErrFormat) {
			return nil, errors.New("formato de imagen no admitido")
		}
		return nil, fmt.Errorf("no se pudo decodificar la imagen %s: %w", path, err)
	}
	return toRGBA(img), nil
}

func (s *Store) colorFromThumb(path string) (string, error) {
	img, err := decodeImageFile(path, maxSourceBytes)
	if err != nil {
		return "", err
	}
	return meanColor(img), nil
}

func toRGBA(img image.Image) *image.RGBA {
	bounds := img.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(out, out.Bounds(), img, bounds.Min, draw.Src)
	return out
}

type boxSpan struct {
	start   int
	weights []float64
}

func axisSpans(srcLen, dstLen int) []boxSpan {
	spans := make([]boxSpan, dstLen)
	scale := float64(srcLen) / float64(dstLen)
	for i := 0; i < dstLen; i++ {
		a := float64(i) * scale
		b := float64(i+1) * scale
		first := int(math.Floor(a))
		last := int(math.Ceil(b))
		if first < 0 {
			first = 0
		}
		if last > srcLen {
			last = srcLen
		}
		if last <= first {
			if first >= srcLen {
				first = srcLen - 1
			}
			last = first + 1
		}
		weights := make([]float64, last-first)
		for p := first; p < last; p++ {
			lo := math.Max(a, float64(p))
			hi := math.Min(b, float64(p+1))
			if hi > lo {
				weights[p-first] = hi - lo
			}
		}
		spans[i] = boxSpan{start: first, weights: weights}
	}
	return spans
}

// resizeBox reduce src a maxWidth (sin ampliar) con un reductor de caja
// ponderado por el área de los píxeles de origen que cubre cada destino.
func resizeBox(src *image.RGBA, maxWidth int) *image.RGBA {
	sw := src.Bounds().Dx()
	sh := src.Bounds().Dy()
	tw := maxWidth
	if tw > sw {
		tw = sw
	}
	if tw < 1 {
		tw = 1
	}
	th := int(math.Round(float64(sh) * float64(tw) / float64(sw)))
	if th < 1 {
		th = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, tw, th))
	xs := axisSpans(sw, tw)
	ys := axisSpans(sh, th)
	for dy := 0; dy < th; dy++ {
		ySpan := ys[dy]
		for dx := 0; dx < tw; dx++ {
			xSpan := xs[dx]
			var sr, sg, sb, weight float64
			for yi, yw := range ySpan.weights {
				y := ySpan.start + yi
				rowOffset := y * src.Stride
				for xi, xw := range xSpan.weights {
					x := xSpan.start + xi
					w := xw * yw
					if w == 0 {
						continue
					}
					idx := rowOffset + x*4
					sr += float64(src.Pix[idx]) * w
					sg += float64(src.Pix[idx+1]) * w
					sb += float64(src.Pix[idx+2]) * w
					weight += w
				}
			}
			out := dy*dst.Stride + dx*4
			if weight > 0 {
				dst.Pix[out] = clampByte(math.Round(sr / weight))
				dst.Pix[out+1] = clampByte(math.Round(sg / weight))
				dst.Pix[out+2] = clampByte(math.Round(sb / weight))
			}
			dst.Pix[out+3] = 255
		}
	}
	return dst
}

// meanColor calcula la media de R, G y B de la imagen en "#rrggbb".
func meanColor(img *image.RGBA) string {
	bounds := img.Bounds()
	var sr, sg, sb, n uint64
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		row := img.Pix[(y-bounds.Min.Y)*img.Stride:]
		for x := 0; x < bounds.Dx(); x++ {
			i := x * 4
			sr += uint64(row[i])
			sg += uint64(row[i+1])
			sb += uint64(row[i+2])
			n++
		}
	}
	if n == 0 {
		return "#000000"
	}
	r := clampByte(math.Round(float64(sr) / float64(n)))
	g := clampByte(math.Round(float64(sg) / float64(n)))
	b := clampByte(math.Round(float64(sb) / float64(n)))
	return fmt.Sprintf("#%02x%02x%02x", r, g, b)
}

func clampByte(v float64) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}
