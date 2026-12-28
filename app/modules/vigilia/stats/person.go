package stats

import (
	"sort"
	"time"

	"lauds/common/model"
)

// Person resume la trayectoria de una persona en el catálogo.
type Person struct {
	Name    string        `json:"name"`
	Roles   []string      `json:"roles"`
	Plays   int           `json:"plays"`
	Hours   float64       `json:"hours"`
	First   int64         `json:"first"`
	Last    int64         `json:"last"`
	ByMonth []PersonMonth `json:"by_month"`
	Films   []PersonFilm  `json:"films"`
	Seen    int           `json:"seen"`
	Total   int           `json:"total"`
}

// PersonMonth cuenta visionados por mes.
type PersonMonth struct {
	Key   string `json:"key"`
	Plays int    `json:"plays"`
}

// PersonFilm es una obra de casa con su estado de visionado.
type PersonFilm struct {
	Ref    Ref     `json:"ref"`
	Seen   bool    `json:"seen"`
	Plays  int     `json:"plays"`
	Rating float64 `json:"rating"`
}

// Person calcula las estadísticas históricas de una persona.
func (d *Dataset) Person(f Filter, name string, now time.Time) (Person, bool, error) {
	if err := validateFilter(f); err != nil {
		return Person{}, false, err
	}
	involved, roles := d.personWorks(f, name)
	if len(involved) == 0 {
		return Person{}, false, nil
	}
	out := Person{
		Name:    name,
		Roles:   sortedRoles(roles),
		ByMonth: make([]PersonMonth, 0),
		Films:   make([]PersonFilm, 0, len(involved)),
	}
	summary := d.personPlays(f, name, now, &out)
	out.ByMonth = buildPersonMonths(out.First, out.Last, summary.monthCounts, d.loc)
	out.Films = d.buildPersonFilms(f, involved, summary.playCounts)
	out.Total = len(out.Films)
	for _, film := range out.Films {
		if film.Seen {
			out.Seen++
		}
	}
	return out, true, nil
}

type personPlaySummary struct {
	playCounts  map[string]int
	monthCounts map[string]int
}

func (d *Dataset) personWorks(f Filter, name string) ([]*itemMeta, map[string]bool) {
	works := make([]*itemMeta, 0)
	works = append(works, d.homeMovies(f.LibraryID)...)
	works = append(works, d.homeShows(f.LibraryID)...)
	roles := make(map[string]bool)
	involved := make([]*itemMeta, 0)
	for _, m := range works {
		found := false
		for _, p := range m.people {
			if p.Name != name {
				continue
			}
			found = true
			if p.Role != "" {
				roles[string(p.Role)] = true
			}
		}
		if found {
			involved = append(involved, m)
		}
	}
	return involved, roles
}

func sortedRoles(roles map[string]bool) []string {
	out := make([]string, 0, len(roles))
	for role := range roles {
		out = append(out, role)
	}
	sort.Strings(out)
	return out
}

func (d *Dataset) personPlays(f Filter, name string, now time.Time, out *Person) personPlaySummary {
	plays := d.filteredPlays(f, time.Time{}, now, time.Time{}, true)
	summary := personPlaySummary{
		playCounts:  make(map[string]int),
		monthCounts: make(map[string]int),
	}
	totalMinutes := 0.0
	var first, last time.Time
	for _, p := range plays {
		summary.playCounts[p.workKey()]++
		if !personInvolved(p.meta, name) {
			continue
		}
		out.Plays++
		totalMinutes += p.minutes
		if first.IsZero() || p.at.Before(first) {
			first = p.at
		}
		if last.IsZero() || p.at.After(last) {
			last = p.at
		}
		summary.monthCounts[p.at.In(d.loc).Format(monthLayout)]++
	}
	out.Hours = round2(hoursOf(totalMinutes))
	out.First = unix(first)
	out.Last = unix(last)
	return summary
}

func buildPersonMonths(firstUnix, lastUnix int64, counts map[string]int, loc *time.Location) []PersonMonth {
	months := make([]PersonMonth, 0)
	if firstUnix == 0 || lastUnix == 0 {
		return months
	}
	first := time.Unix(firstUnix, 0).In(loc)
	last := time.Unix(lastUnix, 0).In(loc)
	start := time.Date(first.Year(), first.Month(), 1, 0, 0, 0, 0, loc)
	end := time.Date(last.Year(), last.Month(), 1, 0, 0, 0, 0, loc)
	for m := start; !m.After(end); m = m.AddDate(0, 1, 0) {
		key := m.Format(monthLayout)
		months = append(months, PersonMonth{Key: key, Plays: counts[key]})
	}
	return months
}

func (d *Dataset) buildPersonFilms(f Filter, involved []*itemMeta, playCounts map[string]int) []PersonFilm {
	seenShows := make(map[string]bool)
	for _, ep := range d.episodes {
		if ep.showID != "" && d.isSeen(ep.item.ID, f.AccountID) {
			seenShows[ep.showID] = true
		}
	}
	films := make([]PersonFilm, 0, len(involved))
	for _, m := range involved {
		key := "item:" + m.item.ID
		seen := d.isSeen(m.item.ID, f.AccountID)
		if m.kind == model.KindShow {
			key = "show:" + m.item.ID
			seen = seenShows[m.item.ID]
		}
		films = append(films, PersonFilm{
			Ref:    m.ref,
			Seen:   seen,
			Plays:  playCounts[key],
			Rating: m.rating,
		})
	}
	sort.SliceStable(films, func(i, j int) bool {
		if films[i].Seen != films[j].Seen {
			return films[i].Seen
		}
		if films[i].Ref.Year != films[j].Ref.Year {
			return films[i].Ref.Year > films[j].Ref.Year
		}
		if films[i].Ref.Title != films[j].Ref.Title {
			return films[i].Ref.Title < films[j].Ref.Title
		}
		return films[i].Ref.ID < films[j].Ref.ID
	})
	return films
}

func personInvolved(meta *itemMeta, name string) bool {
	if meta == nil {
		return false
	}
	for _, p := range meta.people {
		if p.Name == name {
			return true
		}
	}
	return false
}
