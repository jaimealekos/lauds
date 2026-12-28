package stats

import (
	"fmt"
	"sort"
	"time"
)

// PlayPage es una página de visionados.
type PlayPage struct {
	Total int       `json:"total"`
	Rows  []PlayRow `json:"rows"`
}

// PlayRow describe un visionado concreto.
type PlayRow struct {
	At      int64   `json:"at"`
	Ref     Ref     `json:"ref"`
	Account string  `json:"account"`
	Device  string  `json:"device"`
	Minutes float64 `json:"minutes"`
}

// Plays devuelve los visionados del periodo, de reciente a antiguo.
func (d *Dataset) Plays(f Filter, mode string, back, limit, offset int, now time.Time) (PlayPage, error) {
	if err := validateFilter(f); err != nil {
		return PlayPage{}, err
	}
	if limit < 1 || limit > 500 {
		return PlayPage{}, fmt.Errorf("%w: limit %d", ErrBadFilter, limit)
	}
	if offset < 0 {
		return PlayPage{}, fmt.Errorf("%w: offset %d", ErrBadFilter, offset)
	}
	plays, _, _, _, err := modePlays(d, f, mode, back, now)
	if err != nil {
		return PlayPage{}, err
	}
	ordered := append([]play(nil), plays...)
	sort.SliceStable(ordered, func(i, j int) bool {
		a, b := ordered[i], ordered[j]
		if !a.at.Equal(b.at) {
			return a.at.After(b.at)
		}
		if a.ref.Title != b.ref.Title {
			return a.ref.Title < b.ref.Title
		}
		if a.ref.ID != b.ref.ID {
			return a.ref.ID < b.ref.ID
		}
		return a.userID < b.userID
	})
	page := PlayPage{Total: len(ordered), Rows: make([]PlayRow, 0)}
	if offset >= len(ordered) {
		return page, nil
	}
	end := offset + limit
	if end > len(ordered) {
		end = len(ordered)
	}
	for _, p := range ordered[offset:end] {
		page.Rows = append(page.Rows, PlayRow{
			At:      unix(p.at),
			Ref:     p.ref,
			Account: p.userID,
			Device:  p.device,
			Minutes: round2(p.minutes),
		})
	}
	return page, nil
}
