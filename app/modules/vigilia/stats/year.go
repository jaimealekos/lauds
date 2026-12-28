package stats

import (
	"sort"
	"time"

	"lauds/common/model"
)

// Year resume un año natural.
type Year struct {
	Year         int           `json:"year"`
	Plays        int           `json:"plays"`
	Hours        float64       `json:"hours"`
	Movies       int           `json:"movies"`
	Series       int           `json:"series"`
	Episodes     int           `json:"episodes"`
	Days         int           `json:"days"`
	TopMovies    []TopRow      `json:"top_movies"`
	TopSeries    []TopRow      `json:"top_series"`
	TopDirectors []TopRow      `json:"top_directors"`
	TopActors    []TopRow      `json:"top_actors"`
	TopGenres    []TopRow      `json:"top_genres"`
	TopCountries []TopRow      `json:"top_countries"`
	Clock        [24]int       `json:"clock"`
	Calendar     []CalendarDay `json:"calendar"`
	First        *RefAt        `json:"first"`
	Last         *RefAt        `json:"last"`
	Longest      *YearSession  `json:"longest"`
	Oldest       *Ref          `json:"oldest"`
}

// YearSession es la sesión más larga del año.
type YearSession struct {
	At      int64    `json:"at"`
	Minutes float64  `json:"minutes"`
	Titles  []string `json:"titles"`
}

// Year calcula las estadísticas de un año natural.
func (d *Dataset) Year(f Filter, year int, now time.Time) (Year, error) {
	if err := validateFilter(f); err != nil {
		return Year{}, err
	}
	from := time.Date(year, 1, 1, 0, 0, 0, 0, d.loc)
	to := from.AddDate(1, 0, 0)
	plays := d.filteredPlays(f, from, to, from, false)
	out := Year{
		Year:         year,
		Calendar:     make([]CalendarDay, 0),
		TopMovies:    topRows(plays, "movies", 10),
		TopSeries:    topRows(plays, "series", 10),
		TopDirectors: topRows(plays, "directors", 10),
		TopActors:    topRows(plays, "actors", 10),
		TopGenres:    topRows(plays, "genres", 10),
		TopCountries: topRows(plays, "countries", 10),
	}
	if len(plays) > 0 {
		out.First = &RefAt{Ref: plays[0].ref, At: unix(plays[0].at)}
		out.Last = &RefAt{Ref: plays[len(plays)-1].ref, At: unix(plays[len(plays)-1].at)}
	}
	d.fillYearTotals(&out, plays)
	out.Longest = longestYearSession(plays)
	out.Oldest = oldestYearMovie(plays)
	return out, nil
}

type yearTally struct {
	movies   map[string]bool
	series   map[string]bool
	episodes map[string]bool
	days     map[string]*CalendarDay
	rawHours map[string]float64
	total    float64
}

func (d *Dataset) fillYearTotals(out *Year, plays []play) {
	tally := yearTally{
		movies:   make(map[string]bool),
		series:   make(map[string]bool),
		episodes: make(map[string]bool),
		days:     make(map[string]*CalendarDay),
		rawHours: make(map[string]float64),
	}
	for _, p := range plays {
		out.Plays++
		tally.total += p.minutes
		local := p.at.In(d.loc)
		out.Clock[local.Hour()]++
		day := tally.day(local.Format(dayLayout))
		day.Plays++
		tally.rawHours[day.Day] += hoursOf(p.minutes)
		tally.addWork(p)
	}
	out.Hours = round2(hoursOf(tally.total))
	out.Movies = len(tally.movies)
	out.Series = len(tally.series)
	out.Episodes = len(tally.episodes)
	out.Days = len(tally.days)
	out.Calendar = sortedCalendarDays(tally.days, tally.rawHours)
}

func (t *yearTally) day(key string) *CalendarDay {
	day := t.days[key]
	if day == nil {
		day = &CalendarDay{Day: key}
		t.days[key] = day
	}
	return day
}

func (t *yearTally) addWork(p play) {
	switch p.kind {
	case model.KindMovie:
		t.movies[p.workKey()] = true
	case model.KindEpisode:
		t.series[p.workKey()] = true
		if p.itemID != "" {
			t.episodes["item:"+p.itemID] = true
		} else {
			t.episodes["title:"+p.ref.Title+"|"+p.ref.Subtitle] = true
		}
	}
}

func sortedCalendarDays(days map[string]*CalendarDay, rawHours map[string]float64) []CalendarDay {
	keys := make([]string, 0, len(days))
	for key := range days {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make([]CalendarDay, 0, len(keys))
	for _, key := range keys {
		day := days[key]
		day.Hours = round2(rawHours[key])
		out = append(out, *day)
	}
	return out
}

func longestYearSession(plays []play) *YearSession {
	var longest *YearSession
	best := 0.0
	for _, s := range splitSessions(plays) {
		if longest != nil && s.minutes <= best {
			continue
		}
		best = s.minutes
		titles := make([]string, 0)
		seen := make(map[string]bool)
		for _, p := range s.plays {
			title := p.workTitle()
			if title == "" || seen[title] {
				continue
			}
			seen[title] = true
			titles = append(titles, title)
		}
		longest = &YearSession{At: unix(s.start), Minutes: round2(s.minutes), Titles: titles}
	}
	return longest
}

func oldestYearMovie(plays []play) *Ref {
	var oldest *itemMeta
	for _, p := range plays {
		if p.kind != model.KindMovie || p.meta == nil || p.meta.year <= 0 {
			continue
		}
		if oldest == nil || p.meta.year < oldest.year ||
			(p.meta.year == oldest.year && (p.meta.item.Title < oldest.item.Title ||
				(p.meta.item.Title == oldest.item.Title && p.meta.item.ID < oldest.item.ID))) {
			oldest = p.meta
		}
	}
	if oldest == nil {
		return nil
	}
	ref := oldest.ref
	return &ref
}
