package imdb

import (
	"bufio"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// ErrUnsorted dice que un fichero de origen tiene un id menor que el anterior.
var ErrUnsorted = errors.New("fichero de IMDb desordenado")

// ctxCheckRows es cada cuántas filas se comprueba si el contexto está cancelado.
const ctxCheckRows = 1000

// maxIDValue es el tope exclusivo de los ids numéricos que se aceptan; evita
// reservar memoria desmesurada en el bitset con un id corrupto.
const maxIDValue uint64 = 1 << 34

// ioBufSize es el tamaño de los búferes de lectura y escritura.
const ioBufSize = 64 * 1024

type requiredColumn struct {
	index int
	name  string
}

// requiredColumns son las columnas que cada pasada indexa por posición. Se
// comprueban contra la cabecera al abrir cada fichero de origen.
var requiredColumns = map[string][]requiredColumn{
	"title.basics.tsv.gz": {
		{0, "tconst"}, {1, "titleType"}, {2, "primaryTitle"}, {3, "originalTitle"},
		{4, "isAdult"}, {5, "startYear"}, {7, "runtimeMinutes"}, {8, "genres"},
	},
	"title.akas.tsv.gz": {
		{0, "titleId"}, {1, "ordering"}, {2, "title"}, {3, "region"}, {5, "types"},
	},
	"title.ratings.tsv.gz": {
		{0, "tconst"}, {1, "averageRating"}, {2, "numVotes"},
	},
	"title.principals.tsv.gz": {
		{0, "tconst"}, {1, "ordering"}, {2, "nconst"}, {3, "category"},
		{4, "job"}, {5, "characters"},
	},
	"title.crew.tsv.gz": {
		{0, "tconst"}, {1, "directors"}, {2, "writers"},
	},
	"name.basics.tsv.gz": {
		{0, "nconst"}, {1, "primaryName"}, {2, "birthYear"}, {3, "deathYear"},
		{4, "primaryProfession"},
	},
}

// tsvReader lee un TSV comprimido con gzip en streaming, comprueba que las
// columnas bastan y que el id de la primera columna no desciende en orden de bytes.
type tsvReader struct {
	ctx      context.Context
	source   string // nombre del fichero, para los mensajes de error
	prefix   string // "tt" o "nm"
	file     *os.File
	gz       *gzip.Reader
	br       *bufio.Reader
	header   int
	line     int
	prevID   string
	hasPrev  bool
	rowsRead int
}

func openTSV(ctx context.Context, path, source, prefix string) (*tsvReader, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("no se pudo abrir %s: %w", path, err)
	}
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("no se pudo abrir %s: gzip inválido: %w", source, err), f.Close())
	}
	r := &tsvReader{
		ctx:    ctx,
		source: source,
		prefix: prefix,
		file:   f,
		br:     bufio.NewReaderSize(gz, ioBufSize),
	}
	raw, rerr := r.readRawLine()
	if rerr != nil {
		cerr := errors.Join(fmt.Errorf("%s: no se pudo leer la cabecera: %w", source, rerr), gz.Close(), f.Close())
		return nil, cerr
	}
	if raw == "" {
		cerr := errors.Join(fmt.Errorf("%s: falta la cabecera", source), gz.Close(), f.Close())
		return nil, cerr
	}
	headerCols := strings.Split(raw, "\t")
	if verr := validateHeader(source, headerCols); verr != nil {
		cerr := errors.Join(verr, gz.Close(), f.Close())
		return nil, cerr
	}
	r.header = len(headerCols)
	r.line = 1
	// Guardamos el gzip para cerrarlo; bufio lee de él.
	r.gz = gz
	return r, nil
}

func validateHeader(source string, cols []string) error {
	required, ok := requiredColumns[source]
	if !ok {
		return fmt.Errorf("%s: no hay columnas esperadas definidas", source)
	}
	for _, col := range required {
		if col.index >= len(cols) {
			return fmt.Errorf("%s: cabecera con %d columnas, falta la columna %q (posición %d)",
				source, len(cols), col.name, col.index+1)
		}
		if cols[col.index] != col.name {
			return fmt.Errorf("%s: cabecera con columna %d = %q, se esperaba %q",
				source, col.index+1, cols[col.index], col.name)
		}
	}
	return nil
}

// readRawLine devuelve una línea sin \n final ni \r; err == io.EOF solo si no
// quedaba nada por leer.
func (r *tsvReader) readRawLine() (string, error) {
	raw, err := r.br.ReadString('\n')
	if err != nil {
		if errors.Is(err, io.EOF) {
			if raw == "" {
				return "", io.EOF
			}
			return trimLineEnding(raw), nil
		}
		return "", err
	}
	return trimLineEnding(raw), nil
}

func trimLineEnding(raw string) string {
	raw = strings.TrimSuffix(raw, "\n")
	raw = strings.TrimSuffix(raw, "\r")
	return raw
}

// next devuelve las columnas de la siguiente fila (con \N convertido en vacío),
// el número de línea y si quedaba fila.
func (r *tsvReader) next() ([]string, int, bool, error) {
	raw, err := r.readRawLine()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return nil, 0, false, nil
		}
		return nil, 0, false, fmt.Errorf("%s: %w", r.source, err)
	}
	r.line++
	line := r.line
	parts := strings.Split(raw, "\t")
	if len(parts) < r.header {
		return nil, line, false, fmt.Errorf("%s línea %d: %d columnas, se esperaban %d",
			r.source, line, len(parts), r.header)
	}
	if len(parts) > r.header {
		return nil, line, false, fmt.Errorf("%s línea %d: %d columnas, más que las %d de la cabecera",
			r.source, line, len(parts), r.header)
	}
	for i := range parts {
		if parts[i] == `\N` {
			parts[i] = ""
		}
	}
	if _, _, err := parseID(parts[0], r.prefix); err != nil {
		return nil, line, false, fmt.Errorf("%s línea %d: %w", r.source, line, err)
	}
	if r.hasPrev && parts[0] < r.prevID {
		return nil, line, false, fmt.Errorf("%w: %s línea %d", ErrUnsorted, r.source, line)
	}
	r.prevID = parts[0]
	r.hasPrev = true
	r.rowsRead++
	if r.rowsRead%ctxCheckRows == 0 {
		if err := r.ctx.Err(); err != nil {
			return nil, line, false, err
		}
	}
	return parts, line, true, nil
}

func (r *tsvReader) close() error {
	var errs []error
	if r.gz != nil {
		if err := r.gz.Close(); err != nil {
			errs = append(errs, fmt.Errorf("cerrando %s: %w", r.source, err))
		}
	}
	if r.file != nil {
		if err := r.file.Close(); err != nil {
			errs = append(errs, fmt.Errorf("cerrando %s: %w", r.source, err))
		}
	}
	return errors.Join(errs...)
}

// parseID comprueba que s sea prefix seguido de dígitos y devuelve su valor
// numérico y su forma sin ceros a la izquierda.
func parseID(s, prefix string) (uint64, string, error) {
	if !strings.HasPrefix(s, prefix) {
		return 0, "", fmt.Errorf("id %q sin el prefijo %q", s, prefix)
	}
	digits := s[len(prefix):]
	if digits == "" {
		return 0, "", fmt.Errorf("id %q sin dígitos", s)
	}
	for i := 0; i < len(digits); i++ {
		if digits[i] < '0' || digits[i] > '9' {
			return 0, "", fmt.Errorf("id %q con caracteres que no son dígitos", s)
		}
	}
	n, err := strconv.ParseUint(digits, 10, 64)
	if err != nil {
		return 0, "", fmt.Errorf("id %q fuera de rango: %w", s, err)
	}
	if n >= maxIDValue {
		return 0, "", fmt.Errorf("id %q fuera de rango (máximo permitido: menor que %d)", s, maxIDValue)
	}
	canon := strings.TrimLeft(digits, "0")
	if canon == "" {
		canon = "0"
	}
	return n, canon, nil
}
