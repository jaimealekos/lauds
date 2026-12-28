// Construcción de cine.db a partir de los intermedios de imdb.Convert.
package cine

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"lauds/common/sqlitecli"
	"lauds/modules/vigilia/imdb"
)

const (
	defaultMinRatio  = 0.9
	defaultBuildTime = 3 * time.Hour
	queryTimeout     = 10 * time.Minute
)

// Nombres de los ficheros de la salida de tmdb.
const (
	tmdbFilePeople  = "personas.tsv"
	tmdbFileCredits = "creditos.tsv"
	tmdbFileTitles  = "titulos.tsv"
)

// sourceMeta es el contenido de meta.json que escribe imdb.Convert.
type sourceMeta struct {
	SourceAt time.Time
	Counts   imdb.Counts
}

// tmdbSource es el contenido de meta.json de la salida de tmdb.
type tmdbSource struct {
	UpdatedAt   time.Time
	Fingerprint string
}

// Build crea <DBPath>.nuevo con el esquema de arriba, importa los intermedios,
// comprueba que los recuentos coinciden con meta.json y la cambia por DBPath
// con os.Rename. Si no se puede, borra <DBPath>.nuevo y deja la base anterior.
func Build(ctx context.Context, opts BuildOptions) (Info, error) {
	meta, err := readSourceMeta(opts.SourceDir)
	if err != nil {
		return Info{}, err
	}
	tmdb, err := readTMDbMeta(opts.TMDbDir)
	if err != nil {
		return Info{}, err
	}

	ratio := opts.MinRatio
	if ratio == 0 {
		ratio = defaultMinRatio
	}
	if err := checkExisting(ctx, opts, meta.Counts, ratio); err != nil {
		return Info{}, err
	}

	nuevo := opts.DBPath + ".nuevo"
	// También su journal: uno huérfano de una construcción cortada se aplicaría a la base nueva.
	for _, stale := range []string{nuevo, nuevo + "-journal"} {
		if err := os.Remove(stale); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return Info{}, fmt.Errorf("no se pudo borrar %s: %w", stale, err)
		}
	}

	done := false
	defer func() {
		if !done {
			_ = os.Remove(nuevo)
			_ = os.Remove(nuevo + "-journal")
		}
	}()

	builtAt := time.Now().UTC()
	script, err := buildScript(opts.SourceDir, meta, tmdb, opts.TMDbDir, builtAt)
	if err != nil {
		return Info{}, err
	}

	if opts.Progress != nil {
		opts.Progress("importando")
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultBuildTime
	}
	if err := runScript(ctx, opts.SQLite, nuevo, script, timeout); err != nil {
		return Info{}, err
	}
	if opts.Progress != nil {
		opts.Progress("índices")
		opts.Progress("comprobando")
	}

	photos, err := checkCounts(ctx, opts.SQLite, nuevo, meta.Counts)
	if err != nil {
		return Info{}, err
	}
	if err := os.Rename(nuevo, opts.DBPath); err != nil {
		return Info{}, fmt.Errorf("no se pudo sustituir %s: %w", opts.DBPath, err)
	}
	done = true

	if opts.Progress != nil {
		opts.Progress("lista")
	}
	info := Info{
		BuiltAt:  builtAt,
		SourceAt: meta.SourceAt,
		Titles:   meta.Counts.Titles,
		People:   meta.Counts.People,
		Credits:  meta.Counts.Credits,
		Photos:   photos,
	}
	if tmdb != nil {
		info.TMDbUpdatedAt = tmdb.UpdatedAt
		info.TMDbFingerprint = tmdb.Fingerprint
	}
	return info, nil
}

// readTMDbMeta lee meta.json de la salida de tmdb si existe.
func readTMDbMeta(dir string) (*tmdbSource, error) {
	if dir == "" {
		return nil, nil
	}
	path := filepath.Join(dir, "meta.json")
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("no se pudo leer %s: %w", path, err)
	}
	var raw struct {
		UpdatedAt   string `json:"updated_at"`
		Fingerprint string `json:"fingerprint"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("%s no es válido: %w", path, err)
	}
	updatedAt, err := time.Parse(time.RFC3339, raw.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("%s: updated_at %q no es RFC 3339: %w", path, raw.UpdatedAt, err)
	}
	return &tmdbSource{UpdatedAt: updatedAt, Fingerprint: raw.Fingerprint}, nil
}

// readSourceMeta lee meta.json de la carpeta de intermedios.
func readSourceMeta(sourceDir string) (sourceMeta, error) {
	path := filepath.Join(sourceDir, imdb.FileMeta)
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return sourceMeta{}, fmt.Errorf("%s: %w", path, ErrNoMeta)
		}
		return sourceMeta{}, fmt.Errorf("no se pudo leer %s: %w", path, err)
	}
	var raw struct {
		SourceAt string      `json:"source_at"`
		Counts   imdb.Counts `json:"counts"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return sourceMeta{}, fmt.Errorf("meta.json no es válido: %w", err)
	}
	sourceAt, err := time.Parse(time.RFC3339, raw.SourceAt)
	if err != nil {
		return sourceMeta{}, fmt.Errorf("meta.json: source_at %q no es RFC 3339: %w", raw.SourceAt, err)
	}
	return sourceMeta{
		SourceAt: sourceAt,
		Counts:   raw.Counts,
	}, nil
}

// checkExisting comprueba que la base nueva no ha encogido respecto a la actual.
func checkExisting(ctx context.Context, opts BuildOptions, counts imdb.Counts, ratio float64) error {
	if _, err := os.Stat(opts.DBPath); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("no se pudo comprobar la base de cine %s: %w", opts.DBPath, err)
	}
	store := Open(opts.DBPath, opts.SQLite)
	current, err := store.Info(ctx)
	if err != nil {
		return fmt.Errorf("leyendo la base de cine actual %s: %w", opts.DBPath, err)
	}
	if float64(counts.Titles) < ratio*float64(current.Titles) {
		return shrinkError("títulos", counts.Titles, current.Titles)
	}
	if float64(counts.People) < ratio*float64(current.People) {
		return shrinkError("personas", counts.People, current.People)
	}
	if float64(counts.Credits) < ratio*float64(current.Credits) {
		return shrinkError("créditos", counts.Credits, current.Credits)
	}
	return nil
}

// shrinkError devuelve ErrShrunk con las cifras que lo motivan.
func shrinkError(label string, current, previous int64) error {
	return fmt.Errorf("%w: %s %s frente a %s", ErrShrunk, label,
		formatThousands(current), formatThousands(previous))
}

// formatThousands escribe un entero no negativo con puntos de millar.
func formatThousands(n int64) string {
	s := strconv.FormatInt(n, 10)
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	first := len(s) % 3
	if first == 0 {
		first = 3
	}
	b.WriteString(s[:first])
	for i := first; i < len(s); i += 3 {
		b.WriteByte('.')
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

// tmdbNorm y tmdbWord son los datos normalizados de una persona de TMDb.
type tmdbNorm struct {
	tmdb int64
	norm string
}

type tmdbWord struct {
	tmdb int64
	word string
}

// buildScript devuelve el guion de sqlite3 que crea e importa la base nueva.
func buildScript(sourceDir string, meta sourceMeta, tmdb *tmdbSource, tmdbDir string, builtAt time.Time) (string, error) {
	abs := func(dir, name string) (string, error) {
		path, err := filepath.Abs(filepath.Join(dir, name))
		if err != nil {
			return "", fmt.Errorf("no se pudo resolver la ruta de %s: %w", name, err)
		}
		return path, nil
	}
	titlesPath, err := abs(sourceDir, imdb.FileTitles)
	if err != nil {
		return "", err
	}
	peoplePath, err := abs(sourceDir, imdb.FilePeople)
	if err != nil {
		return "", err
	}
	creditsPath, err := abs(sourceDir, imdb.FileCredits)
	if err != nil {
		return "", err
	}
	wordsPath, err := abs(sourceDir, imdb.FileWords)
	if err != nil {
		return "", err
	}

	var tmdbPeoplePath, tmdbCreditsPath, tmdbTitlesPath string
	var norms []tmdbNorm
	var wordRows []tmdbWord
	if tmdb != nil {
		if tmdbPeoplePath, err = abs(tmdbDir, tmdbFilePeople); err != nil {
			return "", err
		}
		if tmdbCreditsPath, err = abs(tmdbDir, tmdbFileCredits); err != nil {
			return "", err
		}
		if tmdbTitlesPath, err = abs(tmdbDir, tmdbFileTitles); err != nil {
			return "", err
		}
		if norms, wordRows, err = readTMDbPeopleExtras(tmdbPeoplePath); err != nil {
			return "", err
		}
	}

	var b strings.Builder
	b.WriteString(".bail on\n")
	b.WriteString("PRAGMA journal_mode=OFF;\n")
	b.WriteString("PRAGMA synchronous=OFF;\n")
	b.WriteString("CREATE TABLE stage_titles (id, type, title, title_es, original, year, runtime, genres, rating, votes);\n")
	b.WriteString("CREATE TABLE stage_people (id, name, name_norm, birth, death, professions);\n")
	b.WriteString("CREATE TABLE stage_credits (person, title, role, ord, part);\n")
	b.WriteString("CREATE TABLE stage_words (word, person);\n")
	if tmdb != nil {
		b.WriteString("CREATE TABLE stage_tmdb_people (tmdb, imdb, name, photo);\n")
		b.WriteString("CREATE TABLE stage_tmdb_credits (title, person, role, ord, part, extra);\n")
		b.WriteString("CREATE TABLE stage_tmdb_titles (title);\n")
	}
	b.WriteString(".mode ascii\n")
	fmt.Fprintf(&b, ".import %s stage_titles\n", dotQuote(titlesPath))
	fmt.Fprintf(&b, ".import %s stage_people\n", dotQuote(peoplePath))
	fmt.Fprintf(&b, ".import %s stage_credits\n", dotQuote(creditsPath))
	fmt.Fprintf(&b, ".import %s stage_words\n", dotQuote(wordsPath))
	if tmdb != nil {
		// ascii con separadores de TSV: .mode tabs lee comillas como en CSV y
		// estropea nombres y personajes con «"».
		b.WriteString(".mode ascii\n.separator \"\\t\" \"\\n\"\n")
		fmt.Fprintf(&b, ".import --skip 1 %s stage_tmdb_people\n", dotQuote(tmdbPeoplePath))
		fmt.Fprintf(&b, ".import --skip 1 %s stage_tmdb_credits\n", dotQuote(tmdbCreditsPath))
		fmt.Fprintf(&b, ".import --skip 1 %s stage_tmdb_titles\n", dotQuote(tmdbTitlesPath))
	}
	b.WriteString("CREATE TABLE titles  (id INTEGER PRIMARY KEY, type TEXT NOT NULL, title TEXT NOT NULL, title_es TEXT, original TEXT, year INTEGER, runtime INTEGER, genres TEXT, rating REAL, votes INTEGER);\n")
	b.WriteString("CREATE TABLE people  (id INTEGER PRIMARY KEY, name TEXT NOT NULL, name_norm TEXT NOT NULL, birth INTEGER, death INTEGER, professions TEXT, credits_n INTEGER NOT NULL, photo TEXT, tmdb INTEGER);\n")
	b.WriteString("CREATE TABLE credits (person INTEGER NOT NULL, title INTEGER NOT NULL, role TEXT NOT NULL, ord INTEGER NOT NULL, part TEXT, src INTEGER NOT NULL DEFAULT 0, extra INTEGER NOT NULL DEFAULT 0);\n")
	b.WriteString("CREATE TABLE tmdb_titles (title INTEGER PRIMARY KEY);\n")
	b.WriteString("CREATE TABLE words   (word TEXT NOT NULL, person INTEGER NOT NULL);\n")
	b.WriteString("CREATE TABLE meta    (key TEXT PRIMARY KEY, value TEXT NOT NULL);\n")
	b.WriteString(`INSERT INTO titles (id, type, title, title_es, original, year, runtime, genres, rating, votes)
SELECT CAST(id AS INTEGER), type, title, NULLIF(title_es, ''), NULLIF(original, ''),
       CAST(NULLIF(year, '') AS INTEGER), CAST(NULLIF(runtime, '') AS INTEGER),
       NULLIF(genres, ''), CAST(NULLIF(rating, '') AS REAL), CAST(NULLIF(votes, '') AS INTEGER)
FROM stage_titles;
INSERT INTO credits (person, title, role, ord, part)
SELECT CAST(person AS INTEGER), CAST(title AS INTEGER), role, CAST(ord AS INTEGER), NULLIF(part, '')
FROM stage_credits;
CREATE TABLE credit_counts (person INTEGER PRIMARY KEY, n INTEGER NOT NULL);
INSERT INTO credit_counts (person, n) SELECT person, COUNT(*) FROM credits GROUP BY person;
INSERT INTO people (id, name, name_norm, birth, death, professions, credits_n)
SELECT CAST(s.id AS INTEGER), s.name, s.name_norm,
       CAST(NULLIF(s.birth, '') AS INTEGER), CAST(NULLIF(s.death, '') AS INTEGER),
       NULLIF(s.professions, ''), COALESCE(c.n, 0)
FROM stage_people s LEFT JOIN credit_counts c ON c.person = CAST(s.id AS INTEGER);
DROP TABLE credit_counts;
INSERT INTO words (word, person)
SELECT word, CAST(person AS INTEGER) FROM stage_words;
DROP TABLE stage_titles;
DROP TABLE stage_people;
DROP TABLE stage_credits;
DROP TABLE stage_words;
`)
	if tmdb != nil {
		b.WriteString("CREATE TABLE tmdb_norms (tmdb INTEGER PRIMARY KEY, name_norm TEXT NOT NULL);\n")
		b.WriteString("CREATE TABLE tmdb_words (tmdb INTEGER NOT NULL, word TEXT NOT NULL);\n")
		const batch = 200
		for i := 0; i < len(norms); i += batch {
			end := i + batch
			if end > len(norms) {
				end = len(norms)
			}
			b.WriteString("INSERT INTO tmdb_norms (tmdb, name_norm) VALUES ")
			for j := i; j < end; j++ {
				if j > i {
					b.WriteByte(',')
				}
				fmt.Fprintf(&b, "(%d,%s)", norms[j].tmdb, sqlQuote(norms[j].norm))
			}
			b.WriteString(";\n")
		}
		for i := 0; i < len(wordRows); i += batch {
			end := i + batch
			if end > len(wordRows) {
				end = len(wordRows)
			}
			b.WriteString("INSERT INTO tmdb_words (tmdb, word) VALUES ")
			for j := i; j < end; j++ {
				if j > i {
					b.WriteByte(',')
				}
				fmt.Fprintf(&b, "(%d,%s)", wordRows[j].tmdb, sqlQuote(wordRows[j].word))
			}
			b.WriteString(";\n")
		}
		b.WriteString(`CREATE TABLE tmdb_map (tmdb INTEGER PRIMARY KEY, imdb_id INTEGER, name TEXT NOT NULL, photo TEXT);
INSERT INTO tmdb_map (tmdb, imdb_id, name, photo)
SELECT CAST(s.tmdb AS INTEGER), p.id, s.name, NULLIF(s.photo, '')
FROM stage_tmdb_people s
LEFT JOIN people p ON s.imdb <> ''
  AND p.id = CASE WHEN s.imdb LIKE 'nm%' THEN CAST(substr(s.imdb, 3) AS INTEGER) ELSE 0 END;
CREATE INDEX tmdb_map_imdb ON tmdb_map(imdb_id);
UPDATE people
SET photo = (SELECT m.photo FROM tmdb_map m WHERE m.imdb_id = people.id),
    tmdb = (SELECT m.tmdb FROM tmdb_map m WHERE m.imdb_id = people.id)
WHERE id IN (SELECT imdb_id FROM tmdb_map WHERE imdb_id IS NOT NULL);
INSERT INTO people (id, name, name_norm, birth, death, professions, credits_n, photo, tmdb)
SELECT -m.tmdb, m.name, n.name_norm, NULL, NULL, NULL, 0, m.photo, m.tmdb
FROM tmdb_map m JOIN tmdb_norms n ON n.tmdb = m.tmdb
WHERE m.imdb_id IS NULL
  AND EXISTS (SELECT 1 FROM stage_tmdb_credits c
              JOIN titles t ON t.id = CAST(substr(c.title, 3) AS INTEGER)
              WHERE CAST(c.person AS INTEGER) = m.tmdb);
INSERT INTO words (word, person)
SELECT w.word, p.id
FROM tmdb_words w JOIN people p ON p.id = -w.tmdb AND p.id < 0;
CREATE TABLE imdb_actors (person INTEGER NOT NULL, title INTEGER NOT NULL, PRIMARY KEY (person, title)) WITHOUT ROWID;
INSERT OR IGNORE INTO imdb_actors (person, title)
SELECT person, title FROM credits
WHERE src = 0 AND role IN ('actor', 'actress')
  AND title IN (SELECT CAST(substr(title, 3) AS INTEGER) FROM stage_tmdb_titles WHERE title LIKE 'tt%');
INSERT INTO credits (person, title, role, ord, part, src, extra)
SELECT CASE WHEN m.imdb_id IS NULL THEN -m.tmdb ELSE m.imdb_id END AS person,
       CAST(substr(c.title, 3) AS INTEGER) AS title,
       c.role, CAST(c.ord AS INTEGER), NULLIF(c.part, ''), 1, CAST(c.extra AS INTEGER)
FROM stage_tmdb_credits c
JOIN tmdb_map m ON m.tmdb = CAST(c.person AS INTEGER)
JOIN titles t ON t.id = CAST(substr(c.title, 3) AS INTEGER)
WHERE NOT (c.role = 'actor' AND EXISTS (
    SELECT 1 FROM imdb_actors x
    WHERE x.person = CASE WHEN m.imdb_id IS NULL THEN -m.tmdb ELSE m.imdb_id END
      AND x.title = CAST(substr(c.title, 3) AS INTEGER)));
DROP TABLE imdb_actors;
CREATE TABLE tmdb_credit_counts (person INTEGER PRIMARY KEY, n INTEGER NOT NULL);
INSERT INTO tmdb_credit_counts (person, n)
SELECT person, COUNT(*) FROM credits WHERE person < 0 GROUP BY person;
UPDATE people
SET credits_n = (SELECT cc.n FROM tmdb_credit_counts cc WHERE cc.person = people.id)
WHERE id IN (SELECT person FROM tmdb_credit_counts);
DROP TABLE tmdb_credit_counts;
INSERT OR IGNORE INTO tmdb_titles (title)
SELECT DISTINCT CAST(substr(title, 3) AS INTEGER)
FROM stage_tmdb_titles WHERE title LIKE 'tt%';
DROP TABLE tmdb_map;
DROP TABLE tmdb_norms;
DROP TABLE tmdb_words;
DROP TABLE stage_tmdb_people;
DROP TABLE stage_tmdb_credits;
DROP TABLE stage_tmdb_titles;
`)
	}
	b.WriteString("CREATE INDEX credits_person ON credits(person, title);\n")
	b.WriteString("CREATE INDEX credits_title  ON credits(title, ord);\n")
	b.WriteString("CREATE INDEX words_word     ON words(word, person);\n")
	fmt.Fprintf(&b, "INSERT INTO meta (key, value) VALUES ('built_at', %s), ('source_at', %s), ('titles', %s), ('people', %s), ('credits', %s);\n",
		sqlQuote(builtAt.Format(time.RFC3339Nano)),
		sqlQuote(meta.SourceAt.Format(time.RFC3339Nano)),
		sqlQuote(strconv.FormatInt(meta.Counts.Titles, 10)),
		sqlQuote(strconv.FormatInt(meta.Counts.People, 10)),
		sqlQuote(strconv.FormatInt(meta.Counts.Credits, 10)))
	b.WriteString("INSERT INTO meta (key, value) SELECT 'photos', CAST(COUNT(*) AS TEXT) FROM people WHERE photo IS NOT NULL;\n")
	fmt.Fprintf(&b, "INSERT INTO meta (key, value) VALUES ('schema', '%d');\n", SchemaVersion)
	if tmdb != nil {
		fmt.Fprintf(&b, "INSERT INTO meta (key, value) VALUES ('tmdb_fingerprint', %s), ('tmdb_updated_at', %s);\n",
			sqlQuote(tmdb.Fingerprint),
			sqlQuote(tmdb.UpdatedAt.Format(time.RFC3339Nano)))
	}
	b.WriteString("ANALYZE;\n")
	return b.String(), nil
}

// readTMDbPeopleExtras lee personas.tsv y calcula el nombre normalizado y las
// palabras de búsqueda de cada persona.
func readTMDbPeopleExtras(path string) ([]tmdbNorm, []tmdbWord, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, fmt.Errorf("no se pudo leer %s: %w", path, err)
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 64*1024)
	if _, err := r.ReadString('\n'); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, nil, nil
		}
		return nil, nil, fmt.Errorf("leyendo %s: %w", path, err)
	}
	var norms []tmdbNorm
	var wordRows []tmdbWord
	lineNo := 1
	for {
		raw, rerr := r.ReadString('\n')
		if len(raw) == 0 && errors.Is(rerr, io.EOF) {
			break
		}
		if rerr != nil && !errors.Is(rerr, io.EOF) {
			return nil, nil, fmt.Errorf("leyendo %s: %w", path, rerr)
		}
		lineNo++
		text := strings.TrimSuffix(raw, "\n")
		text = strings.TrimSuffix(text, "\r")
		if text != "" {
			fields := strings.Split(text, "\t")
			if len(fields) != 4 {
				return nil, nil, fmt.Errorf("%s línea %d: se esperaban 4 columnas y hay %d", path, lineNo, len(fields))
			}
			tmdbID, perr := strconv.ParseInt(fields[0], 10, 64)
			if perr != nil || tmdbID <= 0 {
				return nil, nil, fmt.Errorf("%s línea %d: id de TMDb %q no válido", path, lineNo, fields[0])
			}
			name := fields[2]
			norms = append(norms, tmdbNorm{tmdb: tmdbID, norm: imdb.Normalize(name)})
			for _, word := range imdb.Words(name) {
				wordRows = append(wordRows, tmdbWord{tmdb: tmdbID, word: word})
			}
		}
		if errors.Is(rerr, io.EOF) {
			break
		}
	}
	return norms, wordRows, nil
}

// dotQuote entrecomilla una ruta para un comando punto de sqlite3. El
// intérprete de sqlite3 no admite comillas simples dobladas dentro de comillas
// simples, así que las rutas con ' pasan a comillas dobles con barra invertida.
func dotQuote(path string) string {
	if !strings.Contains(path, "'") {
		return "'" + path + "'"
	}
	escaped := strings.ReplaceAll(path, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	return `"` + escaped + `"`
}

// sqlQuote entrecomilla un literal de texto SQL.
func sqlQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

// runScript lanza sqlite3 con el guion por la entrada estándar.
func runScript(ctx context.Context, sqlite, dbPath, script string, timeout time.Duration) error {
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(runCtx, sqlite, dbPath)
	cmd.Stdin = strings.NewReader(script)
	cmd.Stdout = io.Discard
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("importación de cine interrumpida: %w", ctx.Err())
		}
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("la importación de cine en %s no terminó en %v: %w", dbPath, timeout, context.DeadlineExceeded)
		}
		if line := firstLine(stderr.Bytes()); line != "" {
			return fmt.Errorf("sqlite3 falló importando cine en %s: %s", dbPath, line)
		}
		return fmt.Errorf("sqlite3 falló importando cine en %s: %w", dbPath, err)
	}
	return nil
}

// firstLine devuelve la primera línea no vacía de la salida de error.
func firstLine(data []byte) string {
	for _, line := range strings.Split(string(data), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}

// checkCounts comprueba con count(*) los recuentos de la base nueva y
// devuelve el número de personas con retrato.
func checkCounts(ctx context.Context, sqlite, dbPath string, expected imdb.Counts) (int64, error) {
	runner := sqlitecli.NewWithTimeout(sqlite, queryTimeout)
	query := `SELECT (SELECT count(*) FROM titles) AS titles,
       (SELECT count(*) FROM people WHERE id > 0) AS people,
       (SELECT count(*) FROM credits WHERE src = 0) AS credits,
       (SELECT count(*) FROM people WHERE photo IS NOT NULL) AS photos`
	var gotTitles, gotPeople, gotCredits, gotPhotos int64
	seen := false
	err := runner.Query(ctx, dbURI(dbPath), query, func(row sqlitecli.Row) error {
		seen = true
		titles, err := intColumn(row, "titles")
		if err != nil {
			return err
		}
		people, err := intColumn(row, "people")
		if err != nil {
			return err
		}
		credits, err := intColumn(row, "credits")
		if err != nil {
			return err
		}
		photos, err := intColumn(row, "photos")
		if err != nil {
			return err
		}
		gotTitles, gotPeople, gotCredits, gotPhotos = titles, people, credits, photos
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("comprobando los recuentos de %s: %w", dbPath, err)
	}
	if !seen {
		return 0, fmt.Errorf("comprobando los recuentos de %s: la consulta no devolvió filas", dbPath)
	}
	if gotTitles != expected.Titles || gotPeople != expected.People || gotCredits != expected.Credits {
		return 0, fmt.Errorf("los recuentos de %s no coinciden con meta.json: títulos %d de %d, personas %d de %d, créditos %d de %d",
			dbPath, gotTitles, expected.Titles, gotPeople, expected.People, gotCredits, expected.Credits)
	}
	return gotPhotos, nil
}

// uriPathEscaper codifica los caracteres de la ruta que la sintaxis URI de
// SQLite interpretaría como separadores.
var uriPathEscaper = strings.NewReplacer("%", "%25", "?", "%3F", "#", "%23")

// dbURI es la URI de solo lectura de una base de cine.
func dbURI(path string) string {
	return "file:" + uriPathEscaper.Replace(path) + "?mode=ro"
}

// SchemaVersion es la versión del esquema que escribe Build. Súbela cuando
// cambien las tablas: una base con otra versión hay que reconstruirla.
// Versión 1: sexta entrega (sin clave schema en meta); 2: octava (TMDb).
// Info.Schema dice la de una base.
const SchemaVersion = 2
