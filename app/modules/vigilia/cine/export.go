// Exportación de la parte de cine.db que se precarga en el PC.
package cine

import (
	"context"
	"fmt"

	"lauds/common/sqlitecli"
)

// Export calcula Library para los ids de títulos de la biblioteca (los no
// válidos se ignoran; los que no están en la base no aportan nada).
func (s *Store) Export(ctx context.Context, ids []string) (*Library, error) {
	lib := &Library{
		People:    []LibraryPerson{},
		Casts:     []Cast{},
		FullCasts: []FullCast{},
		Credits:   []LibraryCredit{},
		Titles:    map[string]*Title{},
	}
	items := parseUniqueTitleIDs(ids)
	if len(items) == 0 {
		return lib, nil
	}
	cte := idCTE(items)
	personIDs := newIDPool(formatPersonID)
	titleIDs := newIDPool(func(n int64) string { return formatID("tt", n) })
	roles := stringPool{}
	types := stringPool{}

	peopleQuery := cte + `SELECT p.id AS id, p.name AS name, p.birth AS birth, p.death AS death,
       p.professions AS professions, p.credits_n AS credits_n, p.photo AS photo,
       COUNT(DISTINCT c.title) AS owned
FROM credits c
JOIN q ON q.id = c.title
JOIN titles t ON t.id = c.title
JOIN people p ON p.id = c.person
WHERE c.extra = 0
GROUP BY p.id, p.name, p.birth, p.death, p.professions, p.credits_n, p.photo
ORDER BY ` + personOrderSQL("p.id")
	if err := s.query(ctx, peopleQuery, func(row sqlitecli.Row) error {
		personID, err := intColumn(row, "id")
		if err != nil {
			return err
		}
		owned, err := intColumn(row, "owned")
		if err != nil {
			return err
		}
		brief, err := buildBrief(row)
		if err != nil {
			return err
		}
		brief.ID = personIDs.get(personID)
		lib.People = append(lib.People, LibraryPerson{
			PersonBrief: brief,
			Owned:       int(owned),
		})
		return nil
	}); err != nil {
		return nil, fmt.Errorf("exportando personas de la biblioteca: %w", err)
	}

	castsQuery := cte + `SELECT c.title AS title, c.person AS person, c.role AS role,
       c.ord AS ord, c.part AS part, c.extra AS extra
FROM credits c
JOIN q ON q.id = c.title
JOIN titles t ON t.id = c.title
WHERE c.src = 0
ORDER BY printf('tt%07d', c.title), c.ord ASC, c.person ASC, c.role ASC`
	if err := s.query(ctx, castsQuery, func(row sqlitecli.Row) error {
		titleID, err := intColumn(row, "title")
		if err != nil {
			return err
		}
		personID, err := intColumn(row, "person")
		if err != nil {
			return err
		}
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
		lib.Casts = append(lib.Casts, Cast{
			Title:  titleIDs.get(titleID),
			Person: personIDs.get(personID),
			Role:   roles.intern(role),
			Order:  int(ord),
			Part:   part,
			Extra:  extra != 0,
		})
		return nil
	}); err != nil {
		return nil, fmt.Errorf("exportando créditos de los títulos de la biblioteca: %w", err)
	}

	fullCastsQuery := cte + `SELECT c.title AS title, c.person AS person, c.role AS role,
       c.ord AS ord, c.part AS part, c.extra AS extra,
       p.name AS name, p.photo AS photo
FROM credits c
JOIN q ON q.id = c.title
JOIN titles t ON t.id = c.title
JOIN people p ON p.id = c.person
WHERE c.src = 1
ORDER BY printf('tt%07d', c.title), c.ord ASC, c.person ASC, c.role ASC`
	if err := s.query(ctx, fullCastsQuery, func(row sqlitecli.Row) error {
		titleID, err := intColumn(row, "title")
		if err != nil {
			return err
		}
		personID, err := intColumn(row, "person")
		if err != nil {
			return err
		}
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
		name, err := textColumn(row, "name")
		if err != nil {
			return err
		}
		photo, err := nullableTextColumn(row, "photo")
		if err != nil {
			return err
		}
		lib.FullCasts = append(lib.FullCasts, FullCast{
			Cast: Cast{
				Title:  titleIDs.get(titleID),
				Person: personIDs.get(personID),
				Role:   roles.intern(role),
				Order:  int(ord),
				Part:   part,
				Extra:  extra != 0,
			},
			Name:  name,
			Photo: photo,
		})
		return nil
	}); err != nil {
		return nil, fmt.Errorf("exportando créditos de TMDb de los títulos de la biblioteca: %w", err)
	}

	creditsQuery := cte + `SELECT c.person AS person, c.title AS title, c.role AS role,
       c.ord AS ord, c.part AS part
FROM credits c
JOIN (SELECT DISTINCT c2.person AS person
      FROM credits c2
      JOIN q ON q.id = c2.title
      JOIN titles t2 ON t2.id = c2.title
      WHERE c2.extra = 0) lp ON lp.person = c.person
JOIN titles t ON t.id = c.title
WHERE c.person > 0 OR c.extra = 0
ORDER BY ` + personOrderSQL("c.person") + `,
         CASE WHEN t.year IS NULL OR t.year = 0 THEN 1 ELSE 0 END,
         t.year DESC,
         COALESCE(NULLIF(t.title_es, ''), t.title) ASC,
         c.role ASC,
         t.id ASC,
         c.ord ASC`
	if err := s.query(ctx, creditsQuery, func(row sqlitecli.Row) error {
		personID, err := intColumn(row, "person")
		if err != nil {
			return err
		}
		titleID, err := intColumn(row, "title")
		if err != nil {
			return err
		}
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
		lib.Credits = append(lib.Credits, LibraryCredit{
			Person: personIDs.get(personID),
			Title:  titleIDs.get(titleID),
			Role:   roles.intern(role),
			Order:  int(ord),
			Part:   part,
		})
		return nil
	}); err != nil {
		return nil, fmt.Errorf("exportando filmografías de las personas de la biblioteca: %w", err)
	}

	titlesQuery := cte + `SELECT DISTINCT t.id AS id, t.type AS type, t.title AS title,
       t.title_es AS title_es, t.original AS original, t.year AS year, t.runtime AS runtime,
       t.genres AS genres, t.rating AS rating, t.votes AS votes
FROM credits c
JOIN (SELECT DISTINCT c2.person AS person
      FROM credits c2
      JOIN q ON q.id = c2.title
      JOIN titles t2 ON t2.id = c2.title
      WHERE c2.extra = 0) lp ON lp.person = c.person
JOIN titles t ON t.id = c.title
WHERE c.person > 0 OR c.extra = 0`
	if err := s.query(ctx, titlesQuery, func(row sqlitecli.Row) error {
		id, err := intColumn(row, "id")
		if err != nil {
			return err
		}
		title, err := buildTitle(row)
		if err != nil {
			return err
		}
		title.ID = titleIDs.get(id)
		title.Type = types.intern(title.Type)
		lib.Titles[title.ID] = &title
		return nil
	}); err != nil {
		return nil, fmt.Errorf("exportando títulos de las filmografías de la biblioteca: %w", err)
	}
	return lib, nil
}

// personOrderSQL construye la expresión que ordena ids de persona por su id
// público.
func personOrderSQL(column string) string {
	return fmt.Sprintf("CASE WHEN %[1]s < 0 THEN printf('tm%%07d', -%[1]s) ELSE printf('nm%%07d', %[1]s) END", column)
}

// stringPool comparte una única cadena por cada valor distinto.
type stringPool map[string]string

func (p stringPool) intern(value string) string {
	if value == "" {
		return ""
	}
	if existing, ok := p[value]; ok {
		return existing
	}
	p[value] = value
	return value
}

// idPool reutiliza las cadenas de id ya formateadas para un número.
type idPool struct {
	format func(int64) string
	ids    map[int64]string
}

func newIDPool(format func(int64) string) *idPool {
	return &idPool{format: format, ids: make(map[int64]string)}
}

func (p *idPool) get(n int64) string {
	if id, ok := p.ids[n]; ok {
		return id
	}
	id := p.format(n)
	p.ids[n] = id
	return id
}
