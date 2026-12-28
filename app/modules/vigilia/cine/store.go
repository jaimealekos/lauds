// Consultas en solo lectura sobre cine.db.
package cine

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"lauds/common/sqlitecli"
	"lauds/modules/vigilia/imdb"
)

// maxSearchLimit es el número máximo de resultados de Search.
const maxSearchLimit = 100

// minIndexedPrefix es la longitud mínima (en runas) de una palabra que se busca
// por prefijo en el índice; las más cortas solo filtran o coinciden enteras.
const minIndexedPrefix = 3

// Store consulta cine.db en cada llamada, así que ve las sustituciones atómicas
// de Build sin reabrir nada.
type Store struct {
	path   string
	runner *sqlitecli.Runner
}

// Open no toca el disco: cada consulta abre la base en ese momento, así que
// ve la nueva en cuanto Build la cambia. sqlite = programa sqlite3.
func Open(path, sqlite string) *Store {
	return &Store{
		path:   path,
		runner: sqlitecli.NewWithTimeout(sqlite, queryTimeout),
	}
}

// query comprueba que la base existe y lanza la consulta en solo lectura.
func (s *Store) query(ctx context.Context, query string, fn func(sqlitecli.Row) error) error {
	if _, err := os.Stat(s.path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("%w: %s", ErrNoDB, s.path)
		}
		return fmt.Errorf("no se pudo comprobar la base de cine %s: %w", s.path, err)
	}
	return s.runner.Query(ctx, dbURI(s.path), query, fn)
}

// Info lee el resumen de la base de la tabla meta.
func (s *Store) Info(ctx context.Context) (Info, error) {
	info := Info{Schema: 1}
	seen := map[string]bool{}
	err := s.query(ctx, "SELECT key, value FROM meta", func(row sqlitecli.Row) error {
		key, err := textColumn(row, "key")
		if err != nil {
			return err
		}
		value, err := textColumn(row, "value")
		if err != nil {
			return fmt.Errorf("meta %s: %w", key, err)
		}
		seen[key] = true
		switch key {
		case "built_at":
			t, err := time.Parse(time.RFC3339, value)
			if err != nil {
				return fmt.Errorf("meta built_at %q: %w", value, err)
			}
			info.BuiltAt = t
		case "source_at":
			t, err := time.Parse(time.RFC3339, value)
			if err != nil {
				return fmt.Errorf("meta source_at %q: %w", value, err)
			}
			info.SourceAt = t
		case "titles":
			n, err := strconv.ParseInt(value, 10, 64)
			if err != nil {
				return fmt.Errorf("meta titles %q: %w", value, err)
			}
			info.Titles = n
		case "people":
			n, err := strconv.ParseInt(value, 10, 64)
			if err != nil {
				return fmt.Errorf("meta people %q: %w", value, err)
			}
			info.People = n
		case "credits":
			n, err := strconv.ParseInt(value, 10, 64)
			if err != nil {
				return fmt.Errorf("meta credits %q: %w", value, err)
			}
			info.Credits = n
		case "photos":
			n, err := strconv.ParseInt(value, 10, 64)
			if err != nil {
				return fmt.Errorf("meta photos %q: %w", value, err)
			}
			info.Photos = n
		case "schema":
			n, err := strconv.ParseInt(value, 10, 64)
			if err != nil {
				return fmt.Errorf("meta schema %q: %w", value, err)
			}
			info.Schema = n
		case "tmdb_updated_at":
			t, err := time.Parse(time.RFC3339, value)
			if err != nil {
				return fmt.Errorf("meta tmdb_updated_at %q: %w", value, err)
			}
			info.TMDbUpdatedAt = t
		case "tmdb_fingerprint":
			info.TMDbFingerprint = value
		}
		return nil
	})
	if err != nil {
		return Info{}, fmt.Errorf("leyendo info de %s: %w", s.path, err)
	}
	for _, key := range []string{"built_at", "source_at", "titles", "people", "credits"} {
		if !seen[key] {
			return Info{}, fmt.Errorf("leyendo info de %s: meta sin %s", s.path, key)
		}
	}
	return info, nil
}

// Person devuelve la ficha y la filmografía de una persona.
func (s *Store) Person(ctx context.Context, id string) (*Person, error) {
	n, ok := parsePersonID(id)
	if !ok {
		return nil, fmt.Errorf("persona %s: %w", id, ErrBadID)
	}

	person := &Person{Credits: []Credit{}}
	found := false
	briefQuery := fmt.Sprintf(`SELECT id, name, birth, death, professions, credits_n, photo FROM people WHERE id = %d`, n)
	if err := s.query(ctx, briefQuery, func(row sqlitecli.Row) error {
		found = true
		brief, err := buildBrief(row)
		if err != nil {
			return err
		}
		person.PersonBrief = brief
		return nil
	}); err != nil {
		return nil, fmt.Errorf("persona %s: %w", id, err)
	}
	if !found {
		return nil, fmt.Errorf("persona %s: %w", id, ErrNotFound)
	}

	creditsQuery := fmt.Sprintf(`SELECT c.role AS role, c.ord AS ord, c.part AS part,
       t.id AS id, t.type AS type, t.title AS title, t.title_es AS title_es, t.original AS original,
       t.year AS year, t.runtime AS runtime, t.genres AS genres, t.rating AS rating, t.votes AS votes
FROM credits c JOIN titles t ON t.id = c.title
WHERE c.person = %d
ORDER BY CASE WHEN t.year IS NULL OR t.year = 0 THEN 1 ELSE 0 END, t.year DESC,
         COALESCE(NULLIF(t.title_es, ''), t.title) ASC, c.role ASC, t.id ASC, c.ord ASC`, n)
	if err := s.query(ctx, creditsQuery, func(row sqlitecli.Row) error {
		role, err := textColumn(row, "role")
		if err != nil {
			return err
		}
		ord, err := intColumn(row, "ord")
		if err != nil {
			return err
		}
		part, err := nullableTextColumn(row, "part")
		if err != nil {
			return err
		}
		title, err := buildTitle(row)
		if err != nil {
			return err
		}
		person.Credits = append(person.Credits, Credit{
			Person: person.ID,
			Role:   role,
			Order:  int(ord),
			Part:   part,
			Title:  title,
		})
		return nil
	}); err != nil {
		return nil, fmt.Errorf("créditos de la persona %s: %w", id, err)
	}
	return person, nil
}

// Title devuelve la ficha de un título con sus créditos ordenados.
func (s *Store) Title(ctx context.Context, id string) (*TitleCard, error) {
	n, ok := parseID(id, "tt")
	if !ok {
		return nil, fmt.Errorf("título %s: %w", id, ErrBadID)
	}

	card := &TitleCard{Credits: []CastMember{}}
	found := false
	titleQuery := fmt.Sprintf(`SELECT id, type, title, title_es, original, year, runtime, genres, rating, votes
FROM titles WHERE id = %d`, n)
	if err := s.query(ctx, titleQuery, func(row sqlitecli.Row) error {
		found = true
		title, err := buildTitle(row)
		if err != nil {
			return err
		}
		card.Title = title
		return nil
	}); err != nil {
		return nil, fmt.Errorf("título %s: %w", id, err)
	}
	if !found {
		return nil, fmt.Errorf("título %s: %w", id, ErrNotFound)
	}

	creditsQuery := fmt.Sprintf(`SELECT c.role AS role, c.ord AS ord, c.part AS part, c.extra AS extra,
       p.id AS id, p.name AS name, p.birth AS birth, p.death AS death,
       p.professions AS professions, p.credits_n AS credits_n, p.photo AS photo
FROM credits c JOIN people p ON p.id = c.person
WHERE c.title = %d
ORDER BY %s, c.extra ASC, c.ord ASC, c.person ASC`, n, roleOrderSQL())
	if err := s.query(ctx, creditsQuery, func(row sqlitecli.Row) error {
		role, err := textColumn(row, "role")
		if err != nil {
			return err
		}
		ord, err := intColumn(row, "ord")
		if err != nil {
			return err
		}
		part, err := nullableTextColumn(row, "part")
		if err != nil {
			return err
		}
		extra, err := intColumn(row, "extra")
		if err != nil {
			return err
		}
		brief, err := buildBrief(row)
		if err != nil {
			return err
		}
		card.Credits = append(card.Credits, CastMember{
			Person: brief,
			Role:   role,
			Order:  int(ord),
			Part:   part,
			Extra:  extra != 0,
		})
		return nil
	}); err != nil {
		return nil, fmt.Errorf("créditos del título %s: %w", id, err)
	}
	return card, nil
}

// roleOrderSQL construye el CASE que ordena los roles según RoleOrder.
func roleOrderSQL() string {
	var b strings.Builder
	b.WriteString("CASE c.role")
	for i, role := range RoleOrder {
		fmt.Fprintf(&b, "\n           WHEN %s THEN %d", sqlQuote(role), i)
	}
	b.WriteString("\n           ELSE 99\n         END")
	return b.String()
}

// Search busca personas por palabras del nombre y devuelve como mucho limit.
func (s *Store) Search(ctx context.Context, q string, limit int) ([]PersonBrief, error) {
	words := searchWords(q)
	if len(words) == 0 {
		return []PersonBrief{}, nil
	}
	if limit < 1 {
		limit = 1
	} else if limit > maxSearchLimit {
		limit = maxSearchLimit
	}

	var long, short []string
	for _, word := range words {
		if utf8.RuneCountInString(word) >= minIndexedPrefix {
			long = append(long, word)
		} else {
			short = append(short, word)
		}
	}

	var b strings.Builder
	b.WriteString("SELECT p.id AS id, p.name AS name, p.birth AS birth, p.death AS death,\n")
	b.WriteString("       p.professions AS professions, p.credits_n AS credits_n, p.photo AS photo\n")
	b.WriteString("FROM people p\nWHERE p.id IN (")
	if len(long) > 0 {
		// Las palabras largas se cruzan por el índice words_word, por prefijo.
		for i, word := range long {
			if i > 0 {
				b.WriteString("\n  INTERSECT ")
			}
			lit := sqlQuote(word)
			fmt.Fprintf(&b, "SELECT person FROM words WHERE word >= %s AND word < %s || char(1114111)", lit, lit)
		}
		b.WriteString(")")
		// Las cortas solo filtran a los candidatos por el nombre normalizado.
		for _, word := range short {
			fmt.Fprintf(&b, "\n  AND (' ' || p.name_norm) LIKE %s", sqlQuote("% "+word+"%"))
		}
	} else {
		// Solo palabras cortas: un prefijo de dos letras casa con cientos de
		// miles de personas, así que tienen que coincidir enteras.
		for i, word := range short {
			if i > 0 {
				b.WriteString("\n  INTERSECT ")
			}
			fmt.Fprintf(&b, "SELECT person FROM words WHERE word = %s", sqlQuote(word))
		}
		b.WriteString(")")
	}
	fmt.Fprintf(&b, "\nORDER BY p.credits_n DESC, p.name ASC, p.id ASC\nLIMIT %d", limit)

	people := []PersonBrief{}
	if err := s.query(ctx, b.String(), func(row sqlitecli.Row) error {
		brief, err := buildBrief(row)
		if err != nil {
			return err
		}
		people = append(people, brief)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("buscando personas %q: %w", q, err)
	}
	return people, nil
}

// searchWords obtiene las palabras de la consulta. Cuando imdb.Words deja
// alguna (si no, la búsqueda es vacía), añade las de una runa que aquél omite
// para que «pedro x» no encuentre a «Pedro Almodóvar» (criterio 7).
func searchWords(q string) []string {
	words := imdb.Words(q)
	if len(words) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(words))
	for _, word := range words {
		seen[word] = true
	}
	for _, word := range strings.Fields(imdb.Normalize(q)) {
		if len([]rune(word)) < 2 && !seen[word] {
			seen[word] = true
			words = append(words, word)
		}
	}
	return words
}

// Missing devuelve los ids válidos que no están en titles, en orden y sin
// repetir.
func (s *Store) Missing(ctx context.Context, ids []string) ([]string, error) {
	items := parseUniqueTitleIDs(ids)
	result := []string{}
	if len(items) == 0 {
		return result, nil
	}
	query := idCTE(items) + `SELECT q.id AS id FROM q
WHERE NOT EXISTS (SELECT 1 FROM titles t WHERE t.id = q.id)`
	missing := map[int64]bool{}
	if err := s.query(ctx, query, func(row sqlitecli.Row) error {
		id, err := intColumn(row, "id")
		if err != nil {
			return err
		}
		missing[id] = true
		return nil
	}); err != nil {
		return nil, fmt.Errorf("comprobando títulos que faltan: %w", err)
	}
	for _, item := range items {
		if missing[item.n] {
			result = append(result, item.id)
		}
	}
	return result, nil
}

// MissingTMDb devuelve los ids válidos que no están en tmdb_titles, en orden y
// sin repetir.
func (s *Store) MissingTMDb(ctx context.Context, ids []string) ([]string, error) {
	items := parseUniqueTitleIDs(ids)
	result := []string{}
	if len(items) == 0 {
		return result, nil
	}
	query := idCTE(items) + `SELECT q.id AS id FROM q
WHERE NOT EXISTS (SELECT 1 FROM tmdb_titles t WHERE t.title = q.id)`
	missing := map[int64]bool{}
	if err := s.query(ctx, query, func(row sqlitecli.Row) error {
		id, err := intColumn(row, "id")
		if err != nil {
			return err
		}
		missing[id] = true
		return nil
	}); err != nil {
		return nil, fmt.Errorf("comprobando títulos sin reparto de TMDb: %w", err)
	}
	for _, item := range items {
		if missing[item.n] {
			result = append(result, item.id)
		}
	}
	return result, nil
}

type numericID struct {
	n  int64
	id string
}

// parseUniqueTitleIDs valida, normaliza y quita repetidos los ids de título.
func parseUniqueTitleIDs(ids []string) []numericID {
	seen := make(map[int64]bool, len(ids))
	items := make([]numericID, 0, len(ids))
	for _, raw := range ids {
		n, ok := parseID(raw, "tt")
		if !ok || seen[n] {
			continue
		}
		seen[n] = true
		items = append(items, numericID{n: n, id: formatID("tt", n)})
	}
	return items
}

// idCTE construye el WITH q(id) AS (VALUES (1),(2)...) de una lista de ids.
func idCTE(items []numericID) string {
	var b strings.Builder
	b.WriteString("WITH q(id) AS (VALUES ")
	for i, item := range items {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, "(%d)", item.n)
	}
	b.WriteString(") ")
	return b.String()
}

// parseID comprueba que id sea prefijo + 1..10 dígitos y devuelve su número.
func parseID(id, prefix string) (int64, bool) {
	if !strings.HasPrefix(id, prefix) {
		return 0, false
	}
	digits := id[len(prefix):]
	if len(digits) < 1 || len(digits) > 10 {
		return 0, false
	}
	for i := 0; i < len(digits); i++ {
		if digits[i] < '0' || digits[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

// parsePersonID acepta nm<dígitos> (positivo) y tm<dígitos> (negativo).
func parsePersonID(id string) (int64, bool) {
	if n, ok := parseID(id, "nm"); ok {
		return n, true
	}
	if n, ok := parseID(id, "tm"); ok {
		return -n, true
	}
	return 0, false
}

// formatID escribe un id con su prefijo y al menos siete cifras.
func formatID(prefix string, n int64) string {
	return fmt.Sprintf("%s%07d", prefix, n)
}

// formatPersonID escribe el id público de una persona: nm para los de IMDb y
// tm para los de TMDb (id negativo).
func formatPersonID(id int64) string {
	if id < 0 {
		return formatID("tm", -id)
	}
	return formatID("nm", id)
}

// buildBrief construye PersonBrief a partir de una fila con las columnas de
// people (id, name, birth, death, professions, credits_n).
func buildBrief(row sqlitecli.Row) (PersonBrief, error) {
	id, err := intColumn(row, "id")
	if err != nil {
		return PersonBrief{}, err
	}
	name, err := textColumn(row, "name")
	if err != nil {
		return PersonBrief{}, err
	}
	birth, err := nullableIntColumn(row, "birth")
	if err != nil {
		return PersonBrief{}, err
	}
	death, err := nullableIntColumn(row, "death")
	if err != nil {
		return PersonBrief{}, err
	}
	professions, err := nullableTextColumn(row, "professions")
	if err != nil {
		return PersonBrief{}, err
	}
	creditCount, err := intColumn(row, "credits_n")
	if err != nil {
		return PersonBrief{}, err
	}
	photo, err := nullableTextColumn(row, "photo")
	if err != nil {
		return PersonBrief{}, err
	}
	return PersonBrief{
		ID:          formatPersonID(id),
		Name:        name,
		Birth:       int(birth),
		Death:       int(death),
		Professions: splitList(professions),
		CreditCount: int(creditCount),
		Photo:       photo,
	}, nil
}

// buildTitle construye Title a partir de una fila con las columnas de titles.
func buildTitle(row sqlitecli.Row) (Title, error) {
	id, err := intColumn(row, "id")
	if err != nil {
		return Title{}, err
	}
	kind, err := textColumn(row, "type")
	if err != nil {
		return Title{}, err
	}
	primary, err := textColumn(row, "title")
	if err != nil {
		return Title{}, err
	}
	titleES, err := nullableTextColumn(row, "title_es")
	if err != nil {
		return Title{}, err
	}
	original, err := nullableTextColumn(row, "original")
	if err != nil {
		return Title{}, err
	}
	year, err := nullableIntColumn(row, "year")
	if err != nil {
		return Title{}, err
	}
	runtime, err := nullableIntColumn(row, "runtime")
	if err != nil {
		return Title{}, err
	}
	genres, err := nullableTextColumn(row, "genres")
	if err != nil {
		return Title{}, err
	}
	rating, err := nullableFloatColumn(row, "rating")
	if err != nil {
		return Title{}, err
	}
	votes, err := nullableIntColumn(row, "votes")
	if err != nil {
		return Title{}, err
	}

	name := primary
	if titleES != "" {
		name = titleES
	}
	orig := primary
	if original != "" {
		orig = original
	}
	if orig == name {
		orig = ""
	}
	return Title{
		ID:       formatID("tt", id),
		Type:     kind,
		Name:     name,
		Original: orig,
		Year:     int(year),
		Runtime:  int(runtime),
		Genres:   splitList(genres),
		Rating:   rating,
		Votes:    int(votes),
	}, nil
}

// intColumn lee un entero obligatorio; un NULL, un valor ausente o no
// numérico dan error con el nombre de la columna.
func intColumn(row sqlitecli.Row, key string) (int64, error) {
	value, err := columnValue(row, key)
	if err != nil {
		return 0, err
	}
	if value == nil {
		return 0, fmt.Errorf("columna %s: es NULL", key)
	}
	n, ok := row.Int(key)
	if !ok {
		return 0, fmt.Errorf("columna %s: %v no es un entero", key, value)
	}
	return n, nil
}

// nullableIntColumn es intColumn salvo que un NULL explícito vale 0.
func nullableIntColumn(row sqlitecli.Row, key string) (int64, error) {
	value, err := columnValue(row, key)
	if err != nil {
		return 0, err
	}
	if value == nil {
		return 0, nil
	}
	n, ok := row.Int(key)
	if !ok {
		return 0, fmt.Errorf("columna %s: %v no es un entero", key, value)
	}
	return n, nil
}

// nullableFloatColumn lee un número decimal; un NULL explícito vale 0.
func nullableFloatColumn(row sqlitecli.Row, key string) (float64, error) {
	value, err := columnValue(row, key)
	if err != nil {
		return 0, err
	}
	if value == nil {
		return 0, nil
	}
	n, ok := row.Float(key)
	if !ok {
		return 0, fmt.Errorf("columna %s: %v no es un número", key, value)
	}
	return n, nil
}

// textColumn lee un texto obligatorio.
func textColumn(row sqlitecli.Row, key string) (string, error) {
	value, err := columnValue(row, key)
	if err != nil {
		return "", err
	}
	if value == nil {
		return "", fmt.Errorf("columna %s: es NULL", key)
	}
	text, ok := row.String(key)
	if !ok {
		return "", fmt.Errorf("columna %s: %v no es texto", key, value)
	}
	return text, nil
}

// nullableTextColumn es textColumn salvo que un NULL explícito vale "".
func nullableTextColumn(row sqlitecli.Row, key string) (string, error) {
	value, err := columnValue(row, key)
	if err != nil {
		return "", err
	}
	if value == nil {
		return "", nil
	}
	text, ok := row.String(key)
	if !ok {
		return "", fmt.Errorf("columna %s: %v no es texto", key, value)
	}
	return text, nil
}

// columnValue comprueba que la columna existe en la fila.
func columnValue(row sqlitecli.Row, key string) (any, error) {
	value, ok := row[key]
	if !ok {
		return nil, fmt.Errorf("columna %s: falta en la fila", key)
	}
	return value, nil
}

// splitList parte una lista separada por comas y devuelve siempre un slice no
// nulo.
func splitList(value string) []string {
	items := []string{}
	if value == "" {
		return items
	}
	for _, part := range strings.Split(value, ",") {
		if part = strings.TrimSpace(part); part != "" {
			items = append(items, part)
		}
	}
	return items
}
