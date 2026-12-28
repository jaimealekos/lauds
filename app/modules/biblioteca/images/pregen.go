// Pregeneración de las miniaturas del primer ancho para todas las claves de
// la snapshot actual.
package images

import (
	"context"
	"os"
	"time"
)

// Pregenerate recorre las claves de la snapshot actual en el orden de
// pregeneración y genera de una en una las miniaturas que falten del primer
// ancho. Devuelve cuántos colores nuevos se calcularon, si alguna portada ha
// pasado a faltar o ha vuelto, y el error del contexto si se cancela. Los fallos
// por imagen se registran y no interrumpen la pasada.
func (s *Store) Pregenerate(ctx context.Context) (newColors int, availabilityChanged bool, err error) {
	s.mu.RLock()
	order := append([]string(nil), s.order...)
	origins := make(map[string]origin, len(order))
	for _, key := range order {
		if o, ok := s.known[key]; ok {
			origins[key] = o
		}
	}
	s.mu.RUnlock()

	failures := 0
	missing := 0
	logFailure := func(format string, args ...any) {
		failures++
		if failures <= maxPregenFailureLines {
			s.logger.Printf(format, args...)
		}
	}

	lastWrite := time.Now()
	for _, key := range order {
		if err := ctx.Err(); err != nil {
			if s.colorsNeedWrite() {
				s.writeColors()
			}
			return newColors, availabilityChanged, err
		}
		o, ok := origins[key]
		if !ok {
			continue
		}
		if s.isMissing(key) {
			if !s.forgetIfBack(key, o) {
				missing++
				continue
			}
			availabilityChanged = true
		}
		if s.isFailed(key) {
			continue
		}
		thumbPath := s.thumbPath(s.firstWidth, key)
		colorKnown := s.colorExists(key)
		_, statErr := os.Stat(thumbPath)
		if statErr != nil && !os.IsNotExist(statErr) {
			logFailure("images: no se pudo consultar la miniatura %s: %v", thumbPath, statErr)
			continue
		}
		if statErr == nil {
			if !colorKnown {
				color, err := s.colorFromThumb(thumbPath)
				if err != nil {
					logFailure("images: no se pudo calcular el color de %s leyendo la miniatura: %v", key, err)
				} else {
					s.setColor(key, color)
					newColors++
				}
			}
		} else {
			if err := s.generateThumb(key, s.firstWidth, o); err != nil {
				if s.sourceIsGone(o, err) {
					missing++
					availabilityChanged = true
					continue
				}
				logFailure("images: no se pudo generar la miniatura %s: %v", key, err)
			} else if !colorKnown {
				if s.colorExists(key) {
					newColors++
				} else {
					logFailure("images: la miniatura %s se generó sin color", key)
				}
			}
		}
		if s.colorsNeedWrite() && time.Since(lastWrite) >= colorFlushInterval {
			s.writeColors()
			lastWrite = time.Now()
		}
	}
	if missing > 0 {
		s.logger.Printf("images: %d portadas apuntan a ficheros que no existen en disco; se reintentan cuando Plex cambie la ruta (en Plex: «Actualizar metadatos»)", missing)
	}
	if failures > maxPregenFailureLines {
		s.logger.Printf("images: %d imágenes fallidas en la pregeneración", failures)
	}
	if err := ctx.Err(); err != nil {
		if s.colorsNeedWrite() {
			s.writeColors()
		}
		return newColors, availabilityChanged, err
	}
	s.pruneUnused()
	if s.colorsNeedWrite() {
		s.writeColors()
	}
	return newColors, availabilityChanged, nil
}
