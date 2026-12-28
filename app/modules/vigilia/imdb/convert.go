package imdb

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Nombres de los ficheros intermedios que escribe Convert en outDir.
const (
	FileTitles  = "titles.txt"
	FilePeople  = "people.txt"
	FileCredits = "credits.txt"
	FileWords   = "words.txt"
	FileMeta    = "meta.json"
)

const (
	fieldSep  = 0x1F
	recordSep = 0x1E
)

type Counts struct {
	Titles  int64 `json:"titles"`
	People  int64 `json:"people"`
	Credits int64 `json:"credits"`
	Words   int64 `json:"words"`
}

// progressEveryRows es cada cuántas filas se avisa del avance en millones.
const progressEveryRows = 1_000_000

type rowProgress struct {
	label string
	fn    func(string)
	rows  int64
}

func (p *rowProgress) row() {
	if p.fn == nil {
		return
	}
	p.rows++
	if p.rows%progressEveryRows != 0 {
		return
	}
	millions := p.rows / progressEveryRows
	unit := "millones"
	if millions == 1 {
		unit = "millón"
	}
	p.fn(fmt.Sprintf("%s: %d %s", p.label, millions, unit))
}

// Convert lee los seis ficheros de srcDir y escribe los cinco intermedios en
// outDir (que crea; si ya tienen algo, lo sobrescribe). progress, si no es nil,
// recibe frases cortas en castellano ("títulos", "créditos: 12 millones"...).
func Convert(ctx context.Context, srcDir, outDir string, progress func(string)) (Counts, error) {
	if err := ctx.Err(); err != nil {
		return Counts{}, err
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return Counts{}, fmt.Errorf("no se pudo crear %s: %w", outDir, err)
	}
	metaPath := filepath.Join(outDir, FileMeta)
	if err := os.Remove(metaPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Counts{}, fmt.Errorf("no se pudo borrar %s: %w", metaPath, err)
	}

	var sourceMod time.Time
	for _, name := range Sources {
		fname := name + ".tsv.gz"
		path := filepath.Join(srcDir, fname)
		info, err := os.Stat(path)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return Counts{}, fmt.Errorf("falta %s en %s: ejecuta primero la descarga", fname, srcDir)
			}
			return Counts{}, fmt.Errorf("no se pudo consultar %s: %w", path, err)
		}
		if info.IsDir() {
			return Counts{}, fmt.Errorf("%s no es un fichero", path)
		}
		sourceMod = latestTime(sourceMod, info.ModTime())
	}

	report := func(msg string) error {
		if progress != nil {
			progress(msg)
		}
		return ctx.Err()
	}

	titlesBits := &bitset{}
	peopleBits := &bitset{}
	counts := Counts{}

	if err := report("títulos"); err != nil {
		return Counts{}, err
	}
	var err error
	counts.Titles, err = passTitles(ctx, srcDir, outDir, titlesBits, progress)
	if err != nil {
		return Counts{}, err
	}
	if err := ctx.Err(); err != nil {
		return Counts{}, err
	}

	if err := report("créditos"); err != nil {
		return Counts{}, err
	}
	counts.Credits, err = passCredits(ctx, srcDir, outDir, titlesBits, peopleBits, progress)
	if err != nil {
		return Counts{}, err
	}
	if err := ctx.Err(); err != nil {
		return Counts{}, err
	}

	if err := report("personas"); err != nil {
		return Counts{}, err
	}
	counts.People, counts.Words, err = passPeople(ctx, srcDir, outDir, peopleBits, progress)
	if err != nil {
		return Counts{}, err
	}
	if err := ctx.Err(); err != nil {
		return Counts{}, err
	}

	if err := report("metadatos"); err != nil {
		return Counts{}, err
	}
	meta := struct {
		ConvertedAt string `json:"converted_at"`
		SourceAt    string `json:"source_at"`
		Counts      Counts `json:"counts"`
	}{
		ConvertedAt: time.Now().UTC().Format(time.RFC3339),
		SourceAt:    sourceMod.UTC().Format(time.RFC3339),
		Counts:      counts,
	}
	raw, err := json.Marshal(meta)
	if err != nil {
		return Counts{}, fmt.Errorf("no se pudo preparar %s: %w", metaPath, err)
	}
	if err := writeFileAtomic(metaPath, raw); err != nil {
		return Counts{}, err
	}
	return counts, nil
}

// writeFileAtomic escribe data en un .tmp, lo sincroniza y lo renombra sobre
// path para que nunca quede un fichero a medias.
func writeFileAtomic(path string, data []byte) error {
	tmpPath := path + ".tmp"
	f, err := os.Create(tmpPath)
	if err != nil {
		return fmt.Errorf("no se pudo crear %s: %w", tmpPath, err)
	}
	var errs []error
	if _, err := f.Write(data); err != nil {
		errs = append(errs, fmt.Errorf("no se pudo escribir %s: %w", tmpPath, err))
	}
	if err := f.Sync(); err != nil {
		errs = append(errs, fmt.Errorf("no se pudo sincronizar %s: %w", tmpPath, err))
	}
	if err := f.Close(); err != nil {
		errs = append(errs, fmt.Errorf("no se pudo cerrar %s: %w", tmpPath, err))
	}
	if len(errs) > 0 {
		if rmErr := os.Remove(tmpPath); rmErr != nil && !errors.Is(rmErr, fs.ErrNotExist) {
			errs = append(errs, fmt.Errorf("borrando %s: %w", tmpPath, rmErr))
		}
		return errors.Join(errs...)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		renameErr := fmt.Errorf("no se pudo renombrar %s a %s: %w", tmpPath, path, err)
		if rmErr := os.Remove(tmpPath); rmErr != nil && !errors.Is(rmErr, fs.ErrNotExist) {
			return errors.Join(renameErr, fmt.Errorf("borrando %s: %w", tmpPath, rmErr))
		}
		return renameErr
	}
	return nil
}

func passTitles(ctx context.Context, srcDir, outDir string, titles *bitset, progress func(string)) (count int64, err error) {
	advance := &rowProgress{label: "títulos", fn: progress}
	basics, err := openTSV(ctx, filepath.Join(srcDir, "title.basics.tsv.gz"), "title.basics.tsv.gz", "tt")
	if err != nil {
		return 0, err
	}
	defer func() {
		if cerr := basics.close(); cerr != nil && err == nil {
			err = cerr
		}
	}()
	ratings, err := openTSV(ctx, filepath.Join(srcDir, "title.ratings.tsv.gz"), "title.ratings.tsv.gz", "tt")
	if err != nil {
		return 0, err
	}
	defer func() {
		if cerr := ratings.close(); cerr != nil && err == nil {
			err = cerr
		}
	}()
	akas, err := openTSV(ctx, filepath.Join(srcDir, "title.akas.tsv.gz"), "title.akas.tsv.gz", "tt")
	if err != nil {
		return 0, err
	}
	defer func() {
		if cerr := akas.close(); cerr != nil && err == nil {
			err = cerr
		}
	}()
	w, err := newIntermediateWriter(filepath.Join(outDir, FileTitles))
	if err != nil {
		return 0, err
	}
	defer func() {
		if cerr := w.Close(); cerr != nil && err == nil {
			err = cerr
		}
	}()

	bFields, bLine, bOK, rerr := basics.next()
	if rerr != nil {
		return 0, rerr
	}
	rFields, _, rOK, rerr := ratings.next()
	if rerr != nil {
		return 0, rerr
	}
	aFields, aLine, aOK, rerr := akas.next()
	if rerr != nil {
		return 0, rerr
	}

	for bOK {
		advance.row()
		rawID := bFields[0]
		idNum, titleID, perr := parseID(rawID, "tt")
		if perr != nil {
			return 0, fmt.Errorf("title.basics.tsv.gz: %w", perr)
		}
		kept := bFields[4] == "0" && bFields[1] != "tvEpisode" && bFields[1] != "videoGame"

		for rOK && rFields[0] < rawID {
			rFields, _, rOK, rerr = ratings.next()
			if rerr != nil {
				return 0, rerr
			}
		}
		rating, votes := "", ""
		if rOK && rFields[0] == rawID {
			rating, votes = rFields[1], rFields[2]
			for rOK && rFields[0] == rawID {
				rFields, _, rOK, rerr = ratings.next()
				if rerr != nil {
					return 0, rerr
				}
			}
		}

		for aOK && aFields[0] < rawID {
			aFields, aLine, aOK, rerr = akas.next()
			if rerr != nil {
				return 0, rerr
			}
		}
		titleES := ""
		if kept {
			bestP, bestOrd := 0, 0
			bestTitle := ""
			hasBest := false
			for aOK && aFields[0] == rawID {
				if aFields[3] == "ES" {
					if p, ok := akaPriority(aFields[5]); ok {
						ord, oerr := strconv.Atoi(aFields[1])
						if oerr != nil {
							return 0, fmt.Errorf("title.akas.tsv.gz línea %d: ordering inválido %q", aLine, aFields[1])
						}
						if !hasBest || p < bestP || (p == bestP && ord < bestOrd) {
							bestP, bestOrd, bestTitle, hasBest = p, ord, aFields[2], true
						}
					}
				}
				aFields, aLine, aOK, rerr = akas.next()
				if rerr != nil {
					return 0, rerr
				}
			}
			if hasBest && bestTitle != bFields[2] {
				titleES = bestTitle
			}
		} else {
			for aOK && aFields[0] == rawID {
				aFields, aLine, aOK, rerr = akas.next()
				if rerr != nil {
					return 0, rerr
				}
			}
		}

		if kept {
			original := ""
			if bFields[3] != bFields[2] {
				original = bFields[3]
			}
			row := []string{
				titleID, bFields[1], bFields[2], titleES, original,
				bFields[5], bFields[7], bFields[8], rating, votes,
			}
			if werr := w.write(row); werr != nil {
				return 0, werr
			}
			count++
			if serr := titles.Set(idNum); serr != nil {
				return 0, fmt.Errorf("title.basics.tsv.gz línea %d: %q: %w", bLine, rawID, serr)
			}
		}

		bFields, bLine, bOK, rerr = basics.next()
		if rerr != nil {
			return 0, rerr
		}
	}
	// Termina de recorrer ratings y akas para comprobar orden y formato aunque
	// no queden títulos con los que cruzarlos.
	for rOK {
		rFields, _, rOK, rerr = ratings.next()
		if rerr != nil {
			return 0, rerr
		}
	}
	for aOK {
		aFields, aLine, aOK, rerr = akas.next()
		if rerr != nil {
			return 0, rerr
		}
	}
	return count, nil
}

// akaPriority devuelve la preferencia de un aka para title_es: 0 si types
// contiene imdbDisplay, 1 si types está vacío, 2 para cualquier otro que no sea
// working ni alternative.
func akaPriority(types string) (int, bool) {
	if types == "" {
		return 1, true
	}
	display, blocked := false, false
	for _, tok := range strings.Split(types, ",") {
		switch tok {
		case "imdbDisplay":
			display = true
		case "working", "alternative":
			blocked = true
		}
	}
	if display {
		return 0, true
	}
	if blocked {
		return 0, false
	}
	return 2, true
}

func passCredits(ctx context.Context, srcDir, outDir string, titles, people *bitset, progress func(string)) (count int64, err error) {
	advance := &rowProgress{label: "créditos", fn: progress}
	principals, err := openTSV(ctx, filepath.Join(srcDir, "title.principals.tsv.gz"), "title.principals.tsv.gz", "tt")
	if err != nil {
		return 0, err
	}
	defer func() {
		if cerr := principals.close(); cerr != nil && err == nil {
			err = cerr
		}
	}()
	crew, err := openTSV(ctx, filepath.Join(srcDir, "title.crew.tsv.gz"), "title.crew.tsv.gz", "tt")
	if err != nil {
		return 0, err
	}
	defer func() {
		if cerr := crew.close(); cerr != nil && err == nil {
			err = cerr
		}
	}()
	w, err := newIntermediateWriter(filepath.Join(outDir, FileCredits))
	if err != nil {
		return 0, err
	}
	defer func() {
		if cerr := w.Close(); cerr != nil && err == nil {
			err = cerr
		}
	}()

	pFields, pLine, pOK, rerr := principals.next()
	if rerr != nil {
		return 0, rerr
	}
	cFields, cLine, cOK, rerr := crew.next()
	if rerr != nil {
		return 0, rerr
	}

	seen := make(map[string]struct{})
	for pOK || cOK {
		var chosen string
		if pOK && (!cOK || pFields[0] <= cFields[0]) {
			chosen = pFields[0]
		} else {
			chosen = cFields[0]
		}
		idNum, titleID, perr := parseID(chosen, "tt")
		if perr != nil {
			return 0, fmt.Errorf("título %q: %w", chosen, perr)
		}
		inUniverse := titles.Has(idNum)
		clear(seen)

		for pOK && pFields[0] == chosen {
			advance.row()
			pNum, pID, nerr := parseID(pFields[2], "nm")
			if nerr != nil {
				return 0, fmt.Errorf("title.principals.tsv.gz línea %d: %w", pLine, nerr)
			}
			if inUniverse {
				if role, ok := roleForCategory(pFields[3]); ok {
					key := pID + "\x00" + role
					if _, dup := seen[key]; !dup {
						seen[key] = struct{}{}
						part := principalPart(pFields[5], pFields[4])
						row := []string{pID, titleID, role, pFields[1], part}
						if werr := w.write(row); werr != nil {
							return 0, werr
						}
						count++
						if serr := people.Set(pNum); serr != nil {
							return 0, fmt.Errorf("title.principals.tsv.gz línea %d: %w", pLine, serr)
						}
					}
				}
			}
			pFields, pLine, pOK, rerr = principals.next()
			if rerr != nil {
				return 0, rerr
			}
		}

		credit := &creditWriter{
			w: w, titleID: titleID, inUniverse: inUniverse, seen: seen,
			people: people, count: &count, source: "title.crew.tsv.gz",
		}
		for cOK && cFields[0] == chosen {
			advance.row()
			if cerr := credit.addCrewList(cFields[1], "director", cLine); cerr != nil {
				return 0, cerr
			}
			if cerr := credit.addCrewList(cFields[2], "writer", cLine); cerr != nil {
				return 0, cerr
			}
			cFields, cLine, cOK, rerr = crew.next()
			if rerr != nil {
				return 0, rerr
			}
		}
	}
	return count, nil
}

func roleForCategory(category string) (string, bool) {
	switch category {
	case "director", "writer", "cinematographer", "editor", "composer",
		"producer", "production_designer", "casting_director":
		return category, true
	case "actor", "actress":
		return "actor", true
	default:
		return "", false
	}
}

// principalPart construye el campo part de un crédito de title.principals.
func principalPart(characters, job string) string {
	if characters != "" {
		var texts []string
		if err := json.Unmarshal([]byte(characters), &texts); err == nil {
			return strings.Join(texts, " / ")
		}
		return strings.NewReplacer("[", "", "]", "").Replace(characters)
	}
	return job
}

type creditWriter struct {
	w          *intermediateWriter
	titleID    string
	inUniverse bool
	seen       map[string]struct{}
	people     *bitset
	count      *int64
	source     string
}

func (c *creditWriter) addCrewList(list, role string, line int) error {
	if list == "" {
		return nil
	}
	for i, token := range strings.Split(list, ",") {
		num, id, err := parseID(token, "nm")
		if err != nil {
			return fmt.Errorf("%s línea %d: %w", c.source, line, err)
		}
		if !c.inUniverse {
			continue
		}
		key := id + "\x00" + role
		if _, dup := c.seen[key]; dup {
			continue
		}
		c.seen[key] = struct{}{}
		row := []string{id, c.titleID, role, strconv.Itoa(1000 + i), ""}
		if err := c.w.write(row); err != nil {
			return err
		}
		*c.count = *c.count + 1
		if err := c.people.Set(num); err != nil {
			return fmt.Errorf("%s línea %d: %w", c.source, line, err)
		}
	}
	return nil
}

func passPeople(ctx context.Context, srcDir, outDir string, people *bitset, progress func(string)) (peopleCount, wordCount int64, err error) {
	advance := &rowProgress{label: "personas", fn: progress}
	names, err := openTSV(ctx, filepath.Join(srcDir, "name.basics.tsv.gz"), "name.basics.tsv.gz", "nm")
	if err != nil {
		return 0, 0, err
	}
	defer func() {
		if cerr := names.close(); cerr != nil && err == nil {
			err = cerr
		}
	}()
	pw, err := newIntermediateWriter(filepath.Join(outDir, FilePeople))
	if err != nil {
		return 0, 0, err
	}
	defer func() {
		if cerr := pw.Close(); cerr != nil && err == nil {
			err = cerr
		}
	}()
	ww, err := newIntermediateWriter(filepath.Join(outDir, FileWords))
	if err != nil {
		return 0, 0, err
	}
	defer func() {
		if cerr := ww.Close(); cerr != nil && err == nil {
			err = cerr
		}
	}()

	for {
		fields, _, ok, rerr := names.next()
		if rerr != nil {
			return 0, 0, rerr
		}
		if !ok {
			break
		}
		advance.row()
		num, id, perr := parseID(fields[0], "nm")
		if perr != nil {
			return 0, 0, fmt.Errorf("name.basics.tsv.gz: %w", perr)
		}
		if !people.Has(num) {
			continue
		}
		name := fields[1]
		row := []string{id, name, Normalize(name), fields[2], fields[3], fields[4]}
		if werr := pw.write(row); werr != nil {
			return 0, 0, werr
		}
		peopleCount++
		for _, word := range Words(name) {
			if werr := ww.write([]string{word, id}); werr != nil {
				return 0, 0, werr
			}
			wordCount++
		}
	}
	return peopleCount, wordCount, nil
}

// intermediateWriter escribe registros del formato .mode ascii de sqlite3.
type intermediateWriter struct {
	path string
	file *os.File
	bw   *bufio.Writer
}

func newIntermediateWriter(path string) (*intermediateWriter, error) {
	f, err := os.Create(path)
	if err != nil {
		return nil, fmt.Errorf("no se pudo crear %s: %w", path, err)
	}
	return &intermediateWriter{path: path, file: f, bw: bufio.NewWriterSize(f, ioBufSize)}, nil
}

func (w *intermediateWriter) write(fields []string) error {
	for i, field := range fields {
		if i > 0 {
			if err := w.bw.WriteByte(fieldSep); err != nil {
				return fmt.Errorf("escribiendo %s: %w", w.path, err)
			}
		}
		if _, err := w.bw.WriteString(cleanField(field)); err != nil {
			return fmt.Errorf("escribiendo %s: %w", w.path, err)
		}
	}
	if err := w.bw.WriteByte(recordSep); err != nil {
		return fmt.Errorf("escribiendo %s: %w", w.path, err)
	}
	return nil
}

func (w *intermediateWriter) Close() error {
	flushErr := w.bw.Flush()
	closeErr := w.file.Close()
	if flushErr != nil {
		flushErr = fmt.Errorf("escribiendo %s: %w", w.path, flushErr)
	}
	if closeErr != nil {
		closeErr = fmt.Errorf("cerrando %s: %w", w.path, closeErr)
	}
	return errors.Join(flushErr, closeErr)
}

// cleanField quita los separadores 0x1E y 0x1F y cambia los saltos de línea por
// un espacio.
func cleanField(s string) string {
	if strings.IndexAny(s, "\r\n\x1e\x1f") < 0 {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\r':
			if i+1 < len(s) && s[i+1] == '\n' {
				i++
			}
			b.WriteByte(' ')
		case '\n':
			b.WriteByte(' ')
		case 0x1E, 0x1F:
			// se descartan
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}
