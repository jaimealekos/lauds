package stats

import (
	"sort"
	"time"

	"lauds/common/model"
)

// Summary resume el periodo elegido.
type Summary struct {
	Hours         float64      `json:"hours"`
	Plays         int          `json:"plays"`
	PlaysPrevious *int         `json:"plays_previous"`
	Movies        int          `json:"movies"`
	Series        int          `json:"series"`
	Episodes      int          `json:"episodes"`
	Days          int          `json:"days"`
	BestStreak    int          `json:"best_streak"`
	Last          *RefAt       `json:"last"`
	Peak          *Peak        `json:"peak"`
	Pulse         []PulsePoint `json:"pulse"`
}

// Peak es el día con más horas vistas.
type Peak struct {
	Day   string  `json:"day"`
	Plays int     `json:"plays"`
	Hours float64 `json:"hours"`
}

// PulsePoint agrupa la actividad de un día o un mes.
type PulsePoint struct {
	Key      string  `json:"key"`
	Movies   int     `json:"movies"`
	Episodes int     `json:"episodes"`
	Videos   int     `json:"videos"`
	Hours    float64 `json:"hours"`
}

// Summary calcula el resumen del periodo.
func (d *Dataset) Summary(f Filter, now time.Time) (Summary, error) {
	if err := validateFilter(f); err != nil {
		return Summary{}, err
	}
	plays := d.periodPlays(f, now)
	from, to, bounded := d.inPeriod(f, now)
	var prev *int
	if bounded {
		dur, _ := periodDuration(f)
		prevFrom := from.Add(-dur)
		previous := d.filteredPlays(f, prevFrom, from, prevFrom, false)
		n := len(previous)
		prev = &n
	}
	out := Summary{PlaysPrevious: prev, Pulse: make([]PulsePoint, 0)}
	movieSet := make(map[string]bool)
	seriesSet := make(map[string]bool)
	episodeSet := make(map[string]bool)
	daySet := make(map[string]bool)
	dayHours := make(map[string]float64)
	dayPlays := make(map[string]int)
	total := 0.0
	for _, p := range plays {
		out.Plays++
		total += p.minutes
		day := p.at.In(d.loc).Format(dayLayout)
		daySet[day] = true
		dayHours[day] += hoursOf(p.minutes)
		dayPlays[day]++
		switch p.kind {
		case model.KindMovie:
			movieSet[p.workKey()] = true
		case model.KindEpisode:
			seriesSet[p.workKey()] = true
			if p.itemID != "" {
				episodeSet["item:"+p.itemID] = true
			} else {
				episodeSet["title:"+p.ref.Title+"|"+p.ref.Subtitle] = true
			}
		}
	}
	out.Hours = round2(hoursOf(total))
	out.Movies = len(movieSet)
	out.Series = len(seriesSet)
	out.Episodes = len(episodeSet)
	out.Days = len(daySet)
	days := make([]string, 0, len(daySet))
	for day := range daySet {
		days = append(days, day)
	}
	sort.Strings(days)
	out.BestStreak = bestStreak(days)
	var peakDay string
	var peakHours float64
	var peakPlays int
	for day, hs := range dayHours {
		if out.Peak == nil || hs > peakHours || (hs == peakHours && day < peakDay) {
			out.Peak = &Peak{}
			peakDay, peakHours, peakPlays = day, hs, dayPlays[day]
		}
	}
	if out.Peak != nil {
		out.Peak = &Peak{Day: peakDay, Plays: peakPlays, Hours: round2(peakHours)}
	}
	if len(plays) > 0 {
		p := plays[len(plays)-1]
		for _, cand := range plays {
			if cand.at.After(p.at) {
				p = cand
			}
		}
		out.Last = &RefAt{Ref: p.ref, At: unix(p.at)}
	}
	out.Pulse = d.summaryPulse(f, plays, from, to, bounded, now)
	return out, nil
}

func bestStreak(sortedDays []string) int {
	best, cur := 0, 0
	var prev time.Time
	for i, raw := range sortedDays {
		day, err := time.Parse(dayLayout, raw)
		if err != nil {
			continue
		}
		if i > 0 && day.Equal(prev.AddDate(0, 0, 1)) {
			cur++
		} else {
			cur = 1
		}
		if cur > best {
			best = cur
		}
		prev = day
	}
	return best
}

func (d *Dataset) summaryPulse(f Filter, plays []play, from, to time.Time, bounded bool, now time.Time) []PulsePoint {
	byDay := f.Period == "7d" || f.Period == "30d"
	startT := from
	if !bounded {
		if len(plays) == 0 {
			return []PulsePoint{}
		}
		startT = plays[0].at
	}
	localNow := now.In(d.loc)
	buckets := make([]string, 0)
	index := make(map[string]int)
	if byDay {
		start := dateOnly(startT.In(d.loc))
		end := dateOnly(localNow)
		for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
			key := day.Format(dayLayout)
			index[key] = len(buckets)
			buckets = append(buckets, key)
		}
	} else {
		startLocal := startT.In(d.loc)
		start := time.Date(startLocal.Year(), startLocal.Month(), 1, 0, 0, 0, 0, d.loc)
		end := time.Date(localNow.Year(), localNow.Month(), 1, 0, 0, 0, 0, d.loc)
		for month := start; !month.After(end); month = month.AddDate(0, 1, 0) {
			key := month.Format(monthLayout)
			index[key] = len(buckets)
			buckets = append(buckets, key)
		}
	}
	out := make([]PulsePoint, len(buckets))
	for i, key := range buckets {
		out[i].Key = key
	}
	for _, p := range plays {
		local := p.at.In(d.loc)
		key := local.Format(monthLayout)
		if byDay {
			key = local.Format(dayLayout)
		}
		i, ok := index[key]
		if !ok {
			continue
		}
		switch p.kind {
		case model.KindMovie:
			out[i].Movies++
		case model.KindEpisode:
			out[i].Episodes++
		case model.KindVideo:
			out[i].Videos++
		}
		out[i].Hours += hoursOf(p.minutes)
	}
	for i := range out {
		out[i].Hours = round2(out[i].Hours)
	}
	return out
}
