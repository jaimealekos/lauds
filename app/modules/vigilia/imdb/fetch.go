package imdb

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	defaultBaseURL = "https://datasets.imdbws.com"
	defaultTimeout = 30 * time.Minute
)

// Sources son los nombres de los ficheros de origen, sin ".tsv.gz", en el
// orden en que se bajan.
var Sources = []string{"title.ratings", "title.crew", "title.basics", "name.basics", "title.akas", "title.principals"}

type Downloader struct {
	BaseURL string       // "" = "https://datasets.imdbws.com"
	Dir     string       // carpeta de los .tsv.gz; se crea si no existe
	Client  *http.Client // nil = cliente con Timeout de 30 min por fichero
}

type FetchResult struct {
	Changed  bool      // algún fichero se bajó de nuevo (respuesta 200)
	SourceAt time.Time // el Last-Modified más reciente de los seis (o la fecha del fichero local si fue 304)
}

// Fetch baja los seis ficheros de Sources. Si el fichero ya existe, manda
// If-Modified-Since con su fecha de modificación; 304 lo deja como está.
// Con 200 escribe <nombre>.tsv.gz.part, comprueba que es un gzip completo
// (lo descomprime entero sin guardar nada), lo renombra a <nombre>.tsv.gz y le
// pone como fecha de modificación el Last-Modified de la respuesta (si falta,
// la hora actual). Si un fichero falla, los ya bajados se quedan y devuelve error.
func (d *Downloader) Fetch(ctx context.Context) (FetchResult, error) {
	base := d.BaseURL
	if base == "" {
		base = defaultBaseURL
	}
	client := d.Client
	if client == nil {
		client = &http.Client{Timeout: defaultTimeout}
	}
	if err := os.MkdirAll(d.Dir, 0o755); err != nil {
		return FetchResult{}, fmt.Errorf("no se pudo crear %s: %w", d.Dir, err)
	}

	var result FetchResult
	for _, name := range Sources {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		fname := name + ".tsv.gz"
		dest := filepath.Join(d.Dir, fname)

		var localMod time.Time
		info, err := os.Stat(dest)
		if err == nil {
			localMod = info.ModTime()
		} else if !errors.Is(err, fs.ErrNotExist) {
			return result, fmt.Errorf("no se pudo consultar %s: %w", dest, err)
		}

		url := strings.TrimRight(base, "/") + "/" + fname
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return result, fmt.Errorf("%s: %w", fname, err)
		}
		if !localMod.IsZero() {
			req.Header.Set("If-Modified-Since", localMod.UTC().Format(http.TimeFormat))
		}
		resp, err := client.Do(req)
		if err != nil {
			return result, fmt.Errorf("%s: %w", fname, err)
		}

		switch resp.StatusCode {
		case http.StatusNotModified:
			closeErr := resp.Body.Close()
			if closeErr != nil {
				return result, fmt.Errorf("%s: %w", fname, closeErr)
			}
			if localMod.IsZero() {
				return result, fmt.Errorf("%s: respuesta 304 sin fichero local", fname)
			}
			result.SourceAt = latestTime(result.SourceAt, localMod)

		case http.StatusOK:
			modTime, saveErr := saveResponse(resp, dest, fname)
			closeErr := resp.Body.Close()
			if saveErr != nil {
				if closeErr != nil {
					return result, errors.Join(saveErr, fmt.Errorf("%s: %w", fname, closeErr))
				}
				return result, saveErr
			}
			if closeErr != nil {
				return result, fmt.Errorf("%s: %w", fname, closeErr)
			}
			result.Changed = true
			result.SourceAt = latestTime(result.SourceAt, modTime)

		default:
			closeErr := resp.Body.Close()
			err := fmt.Errorf("%s: respuesta HTTP %d", fname, resp.StatusCode)
			if closeErr != nil {
				err = errors.Join(err, fmt.Errorf("%s: %w", fname, closeErr))
			}
			return result, err
		}
	}
	return result, nil
}

// saveResponse guarda el cuerpo de una respuesta 200 en dest pasando antes por
// <dest>.part y comprobando que el gzip se descomprime entero.
func saveResponse(resp *http.Response, dest, fname string) (time.Time, error) {
	partPath := dest + ".part"
	part, err := os.Create(partPath)
	if err != nil {
		return time.Time{}, fmt.Errorf("no se pudo crear %s: %w", partPath, err)
	}

	tracked := &trackedWriter{w: part}
	gz, err := gzip.NewReader(io.TeeReader(resp.Body, tracked))
	if err != nil {
		if tracked.err != nil {
			return time.Time{}, failPart(partPath, part, true,
				fmt.Errorf("no se pudo escribir %s: %w", partPath, tracked.err))
		}
		return time.Time{}, failPart(partPath, part, true,
			fmt.Errorf("%s: gzip incompleto o inválido: %w", fname, err))
	}
	_, copyErr := io.Copy(io.Discard, gz)
	gzCloseErr := gz.Close()
	if tracked.err != nil {
		return time.Time{}, failPart(partPath, part, true,
			fmt.Errorf("no se pudo escribir %s: %w", partPath, tracked.err))
	}
	if copyErr != nil || gzCloseErr != nil {
		base := copyErr
		if base == nil {
			base = gzCloseErr
		}
		return time.Time{}, failPart(partPath, part, true,
			fmt.Errorf("%s: gzip incompleto o inválido: %w", fname, base))
	}
	if err := part.Sync(); err != nil {
		return time.Time{}, failPart(partPath, part, true,
			fmt.Errorf("no se pudo sincronizar %s: %w", partPath, err))
	}
	if err := part.Close(); err != nil {
		return time.Time{}, failPart(partPath, part, false,
			fmt.Errorf("no se pudo cerrar %s: %w", partPath, err))
	}

	modTime := time.Now()
	if raw := resp.Header.Get("Last-Modified"); raw != "" {
		parsed, perr := http.ParseTime(raw)
		if perr != nil {
			return time.Time{}, failPart(partPath, part, false,
				fmt.Errorf("%s: Last-Modified inválido %q: %w", fname, raw, perr))
		}
		modTime = parsed
	}
	if err := os.Chtimes(partPath, modTime, modTime); err != nil {
		return time.Time{}, failPart(partPath, part, false,
			fmt.Errorf("no se pudo poner fecha a %s: %w", partPath, err))
	}
	if err := os.Rename(partPath, dest); err != nil {
		return time.Time{}, failPart(partPath, part, false,
			fmt.Errorf("no se pudo renombrar %s a %s: %w", partPath, dest, err))
	}
	return modTime, nil
}

// trackedWriter guarda el primer error de escritura para poder distinguirlo de
// un error de lectura del gzip.
type trackedWriter struct {
	w   io.Writer
	err error
}

func (t *trackedWriter) Write(p []byte) (int, error) {
	n, err := t.w.Write(p)
	if err != nil && t.err == nil {
		t.err = err
	}
	return n, err
}

// failPart cierra (si hace falta) y borra el .part, sin callar ningún error.
func failPart(partPath string, part *os.File, closePart bool, primary error) error {
	errs := []error{primary}
	if closePart {
		if err := part.Close(); err != nil {
			errs = append(errs, fmt.Errorf("cerrando %s: %w", partPath, err))
		}
	}
	if err := os.Remove(partPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
		errs = append(errs, fmt.Errorf("borrando %s: %w", partPath, err))
	}
	return errors.Join(errs...)
}

func latestTime(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}
