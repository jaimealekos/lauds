package stats

import (
	"fmt"
	"sort"
	"strconv"
	"time"

	"lauds/common/model"
)

// TopRow es una fila de ranking.
type TopRow struct {
	Key     string  `json:"key"`
	ID      string  `json:"id"`
	Plays   int     `json:"plays"`
	Minutes float64 `json:"minutes"`
	Titles  int     `json:"titles"`
	First   int64   `json:"first"`
	Last    int64   `json:"last"`
}

var topDims = map[string]bool{
	"movies": true, "series": true, "directors": true, "actors": true,
	"writers": true, "genres": true, "countries": true, "studios": true,
	"decades": true,
}

// Tops devuelve el ranking de la dimensión pedida dentro del periodo.
func (d *Dataset) Tops(f Filter, dim string, limit int, now time.Time) ([]TopRow, error) {
	if err := validateFilter(f); err != nil {
		return nil, err
	}
	if !topDims[dim] {
		return nil, fmt.Errorf("%w: dimensión %q", ErrBadFilter, dim)
	}
	if limit < 1 || limit > 500 {
		return nil, fmt.Errorf("%w: limit %d", ErrBadFilter, limit)
	}
	return topRows(d.periodPlays(f, now), dim, limit), nil
}

type topAcc struct {
	key     string
	id      string
	plays   int
	minutes float64
	titles  map[string]bool
	first   time.Time
	last    time.Time
}

type topLabel struct {
	key string
	id  string
}

func topRows(plays []play, dim string, limit int) []TopRow {
	accs := make(map[string]*topAcc)
	add := func(label topLabel, p play) {
		key := label.key + "\x00" + label.id
		acc := accs[key]
		if acc == nil {
			acc = &topAcc{key: label.key, id: label.id, titles: make(map[string]bool), first: p.at, last: p.at}
			accs[key] = acc
		}
		acc.plays++
		acc.minutes += p.minutes
		acc.titles[p.workKey()] = true
		if p.at.Before(acc.first) {
			acc.first = p.at
		}
		if p.at.After(acc.last) {
			acc.last = p.at
		}
	}
	for _, p := range plays {
		for _, label := range playLabels(p, dim) {
			add(label, p)
		}
	}
	rows := make([]TopRow, 0, len(accs))
	for _, acc := range accs {
		rows = append(rows, TopRow{
			Key:     acc.key,
			ID:      acc.id,
			Plays:   acc.plays,
			Minutes: round2(acc.minutes),
			Titles:  len(acc.titles),
			First:   unix(acc.first),
			Last:    unix(acc.last),
		})
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Minutes != rows[j].Minutes {
			return rows[i].Minutes > rows[j].Minutes
		}
		if rows[i].Key != rows[j].Key {
			return rows[i].Key < rows[j].Key
		}
		return rows[i].ID < rows[j].ID
	})
	if limit > 0 && len(rows) > limit {
		rows = rows[:limit]
	}
	return rows
}

func playLabels(p play, dim string) []topLabel {
	if p.meta == nil {
		return nil
	}
	switch dim {
	case "movies":
		if p.kind != model.KindMovie {
			return nil
		}
		return []topLabel{{key: p.ref.Title, id: p.itemID}}
	case "series":
		if p.kind != model.KindEpisode {
			return nil
		}
		title := p.series
		if title == "" {
			title = p.ref.Title
		}
		return []topLabel{{key: title, id: p.seriesID}}
	}
	var names []string
	switch dim {
	case "directors":
		names = p.meta.directors
	case "actors":
		names = p.meta.actors
	case "writers":
		names = p.meta.writers
	case "genres":
		names = p.meta.genres
	case "countries":
		names = p.meta.countries
	case "studios":
		names = p.meta.studios
	case "decades":
		if p.meta.year > 0 {
			names = []string{strconv.Itoa(p.meta.year / 10 * 10)}
		}
	}
	out := make([]topLabel, 0, len(names))
	for _, name := range names {
		out = append(out, topLabel{key: name})
	}
	return out
}
