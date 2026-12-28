package stats

import (
	"sort"
	"time"

	"lauds/common/model"
)

// Detail es el detalle de un periodo natural.
type Detail struct {
	From         int64         `json:"from"`
	To           int64         `json:"to"`
	Plays        int           `json:"plays"`
	Hours        float64       `json:"hours"`
	Movies       int           `json:"movies"`
	Series       int           `json:"series"`
	ActiveDays   int           `json:"active_days"`
	ByDay        []CalendarDay `json:"by_day"`
	Clock        [24]int       `json:"clock"`
	TopMovies    []TopRow      `json:"top_movies"`
	TopSeries    []TopRow      `json:"top_series"`
	TopDirectors []TopRow      `json:"top_directors"`
	Repeated     []Repeated    `json:"repeated"`
	Devices      []DeviceStat  `json:"devices"`
}

// Repeated es un título visto más de una vez.
type Repeated struct {
	Ref   Ref `json:"ref"`
	Plays int `json:"plays"`
}

// Detail calcula el detalle del modo y desplazamiento pedidos.
func (d *Dataset) Detail(f Filter, mode string, back int, now time.Time) (Detail, error) {
	if err := validateFilter(f); err != nil {
		return Detail{}, err
	}
	plays, from, to, inclusive, err := modePlays(d, f, mode, back, now)
	if err != nil {
		return Detail{}, err
	}
	out := Detail{From: unix(from), To: unix(to), Plays: len(plays), ByDay: make([]CalendarDay, 0), Repeated: make([]Repeated, 0)}
	out.Clock, out.Hours, out.Movies, out.Series, out.ActiveDays = d.detailTotals(plays)
	out.ByDay = detailByDay(plays, from, to, inclusive, d.loc)
	out.TopMovies = topRows(plays, "movies", 10)
	out.TopSeries = topRows(plays, "series", 10)
	out.TopDirectors = topRows(plays, "directors", 10)
	out.Repeated = detailRepeated(plays)
	out.Devices = deviceStats(plays, 10)
	return out, nil
}

func (d *Dataset) detailTotals(plays []play) ([24]int, float64, int, int, int) {
	var clock [24]int
	movies := make(map[string]bool)
	series := make(map[string]bool)
	days := make(map[string]bool)
	total := 0.0
	for _, p := range plays {
		total += p.minutes
		local := p.at.In(d.loc)
		clock[local.Hour()]++
		days[local.Format(dayLayout)] = true
		switch p.kind {
		case model.KindMovie:
			movies[p.workKey()] = true
		case model.KindEpisode:
			series[p.workKey()] = true
		}
	}
	return clock, round2(hoursOf(total)), len(movies), len(series), len(days)
}

func detailByDay(plays []play, from, to time.Time, inclusive bool, loc *time.Location) []CalendarDay {
	dayPlays := make(map[string]int)
	dayHours := make(map[string]float64)
	for _, p := range plays {
		key := p.at.In(loc).Format(dayLayout)
		dayPlays[key]++
		dayHours[key] += hoursOf(p.minutes)
	}
	lastDay := dateOnly(to.Add(-time.Nanosecond).In(loc))
	if inclusive {
		lastDay = dateOnly(to.In(loc))
	}
	firstDay := dateOnly(from.In(loc))
	out := make([]CalendarDay, 0)
	for day := firstDay; !day.After(lastDay); day = day.AddDate(0, 0, 1) {
		key := day.Format(dayLayout)
		out = append(out, CalendarDay{
			Day:   key,
			Plays: dayPlays[key],
			Hours: round2(dayHours[key]),
		})
	}
	return out
}

func detailRepeated(plays []play) []Repeated {
	repeated := make(map[string]*Repeated)
	for _, p := range plays {
		key := "item:" + p.itemID
		if p.itemID == "" {
			key = "deleted:" + string(p.kind) + ":" + p.ref.Title + "|" + p.ref.Subtitle
		}
		rep := repeated[key]
		if rep == nil {
			rep = &Repeated{Ref: p.ref}
			repeated[key] = rep
		}
		rep.Plays++
	}
	out := make([]Repeated, 0, len(repeated))
	for _, rep := range repeated {
		if rep.Plays >= 2 {
			out = append(out, *rep)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Plays != b.Plays {
			return a.Plays > b.Plays
		}
		if a.Ref.Title != b.Ref.Title {
			return a.Ref.Title < b.Ref.Title
		}
		if a.Ref.Subtitle != b.Ref.Subtitle {
			return a.Ref.Subtitle < b.Ref.Subtitle
		}
		if a.Ref.ID != b.Ref.ID {
			return a.Ref.ID < b.Ref.ID
		}
		return a.Ref.Kind < b.Ref.Kind
	})
	if len(out) > 12 {
		out = out[:12]
	}
	return out
}
