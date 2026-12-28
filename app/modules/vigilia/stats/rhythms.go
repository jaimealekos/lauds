package stats

import (
	"sort"
	"time"
)

// Rhythms describe hábitos horarios y de calendario.
type Rhythms struct {
	Clock    [24]int       `json:"clock"`
	Heat     [7][24]int    `json:"heat"`
	Calendar []CalendarDay `json:"calendar"`
	Slots    []Slot        `json:"slots"`
	Devices  []DeviceStat  `json:"devices"`
}

// CalendarDay resume un día con actividad.
type CalendarDay struct {
	Day   string  `json:"day"`
	Hours float64 `json:"hours"`
	Plays int     `json:"plays"`
}

// Slot agrupa un tramo horario con sus géneros preferidos.
type Slot struct {
	Key    string       `json:"key"`
	Plays  int          `json:"plays"`
	Genres []GenrePlays `json:"genres"`
}

// GenrePlays cuenta visionados de un género.
type GenrePlays struct {
	Key   string `json:"key"`
	Plays int    `json:"plays"`
}

// DeviceStat resume el uso de un dispositivo.
type DeviceStat struct {
	Key   string  `json:"key"`
	Plays int     `json:"plays"`
	Hours float64 `json:"hours"`
}

// Rhythms calcula reloj, mapa de calor, calendario, tramos y dispositivos.
func (d *Dataset) Rhythms(f Filter, now time.Time) (Rhythms, error) {
	if err := validateFilter(f); err != nil {
		return Rhythms{}, err
	}
	plays := d.periodPlays(f, now)
	out := Rhythms{Calendar: make([]CalendarDay, 0), Slots: make([]Slot, 0), Devices: make([]DeviceStat, 0)}
	days := make(map[string]*CalendarDay)
	rawHours := make(map[string]float64)
	slotNames := []string{"dawn", "morning", "afternoon", "night"}
	slotPlays := [4]int{}
	slotGenres := [4]map[string]int{}
	for i := range slotGenres {
		slotGenres[i] = make(map[string]int)
	}
	for _, p := range plays {
		local := p.at.In(d.loc)
		hour := local.Hour()
		out.Clock[hour]++
		out.Heat[(int(local.Weekday())+6)%7][hour]++
		key := local.Format(dayLayout)
		day := days[key]
		if day == nil {
			day = &CalendarDay{Day: key}
			days[key] = day
		}
		day.Plays++
		rawHours[key] += hoursOf(p.minutes)
		slot := slotIndex(hour)
		slotPlays[slot]++
		if p.meta != nil {
			for _, genre := range p.meta.genres {
				slotGenres[slot][genre]++
			}
		}
	}
	keys := make([]string, 0, len(days))
	for key := range days {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	if len(keys) > 371 {
		keys = keys[len(keys)-371:]
	}
	for _, key := range keys {
		day := days[key]
		day.Hours = round2(rawHours[key])
		out.Calendar = append(out.Calendar, *day)
	}
	for i, name := range slotNames {
		genres := make([]GenrePlays, 0, len(slotGenres[i]))
		for key, n := range slotGenres[i] {
			genres = append(genres, GenrePlays{Key: key, Plays: n})
		}
		sort.Slice(genres, func(a, b int) bool {
			if genres[a].Plays != genres[b].Plays {
				return genres[a].Plays > genres[b].Plays
			}
			return genres[a].Key < genres[b].Key
		})
		if len(genres) > 3 {
			genres = genres[:3]
		}
		out.Slots = append(out.Slots, Slot{Key: name, Plays: slotPlays[i], Genres: genres})
	}
	out.Devices = deviceStats(plays, 10)
	return out, nil
}

func slotIndex(hour int) int {
	switch {
	case hour <= 5:
		return 0
	case hour <= 12:
		return 1
	case hour <= 19:
		return 2
	default:
		return 3
	}
}

func deviceStats(plays []play, limit int) []DeviceStat {
	type acc struct {
		plays   int
		minutes float64
	}
	byDevice := make(map[string]*acc)
	for _, p := range plays {
		if p.device == "" {
			continue
		}
		a := byDevice[p.device]
		if a == nil {
			a = &acc{}
			byDevice[p.device] = a
		}
		a.plays++
		a.minutes += p.minutes
	}
	out := make([]DeviceStat, 0, len(byDevice))
	for key, a := range byDevice {
		out = append(out, DeviceStat{Key: key, Plays: a.plays, Hours: round2(hoursOf(a.minutes))})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Plays != out[j].Plays {
			return out[i].Plays > out[j].Plays
		}
		return out[i].Key < out[j].Key
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}
