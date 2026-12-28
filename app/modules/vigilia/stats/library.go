package stats

import (
	"sort"
	"time"

	"lauds/common/model"
)

// LibraryStats resume el estado de la biblioteca en casa.
type LibraryStats struct {
	Coverage      Coverage       `json:"coverage"`
	PendingHours  float64        `json:"pending_hours"`
	PendingBytes  int64          `json:"pending_bytes"`
	TotalBytes    int64          `json:"total_bytes"`
	PaceHoursYear float64        `json:"pace_hours_year"`
	YearsLeft     *float64       `json:"years_left"`
	Debt          []DebtMonth    `json:"debt"`
	Quits         Quits          `json:"quits"`
	QuitList      []QuitEntry    `json:"quit_list"`
	Intros        Intros         `json:"intros"`
	Rewatched     []Rewatched    `json:"rewatched"`
	Forgotten     []Forgotten    `json:"forgotten"`
	ColdDirectors []ColdDirector `json:"cold_directors"`
}

// Coverage cuenta lo visto sobre el total.
type Coverage struct {
	Movies   CountPair `json:"movies"`
	Series   CountPair `json:"series"`
	Episodes CountPair `json:"episodes"`
}

// CountPair es un par visto/total.
type CountPair struct {
	Seen  int `json:"seen"`
	Total int `json:"total"`
}

// DebtMonth mide horas llegadas, vistas y pendientes por mes.
type DebtMonth struct {
	Key     string  `json:"key"`
	Added   float64 `json:"added"`
	Watched float64 `json:"watched"`
	Pending float64 `json:"pending"`
}

// Quits cuenta posiciones guardadas por decenas.
type Quits struct {
	Total   int     `json:"total"`
	Buckets [10]int `json:"buckets"`
}

// QuitEntry es un visionado abandonado a medias.
type QuitEntry struct {
	Ref     Ref     `json:"ref"`
	Percent float64 `json:"percent"`
	At      int64   `json:"at"`
}

// Intros suma las duraciones de marcadores de intro y créditos.
type Intros struct {
	Hours        float64 `json:"hours"`
	CreditsHours float64 `json:"credits_hours"`
}

// Rewatched es una película vista en días distintos.
type Rewatched struct {
	Ref   Ref `json:"ref"`
	Plays int `json:"plays"`
}

// Forgotten es una película antigua sin ver.
type Forgotten struct {
	Ref   Ref   `json:"ref"`
	Added int64 `json:"added"`
}

// ColdDirector es un director del catálogo sin ninguna vista.
type ColdDirector struct {
	Key    string `json:"key"`
	Titles int    `json:"titles"`
}

// Library calcula las estadísticas de la biblioteca (sin usar el periodo).
func (d *Dataset) Library(f Filter, now time.Time) (LibraryStats, error) {
	if err := validateFilter(f); err != nil {
		return LibraryStats{}, err
	}
	movies := d.homeMovies(f.LibraryID)
	shows := d.homeShows(f.LibraryID)
	episodes := d.homeEpisodes(f.LibraryID)
	videos := d.homeVideos(f.LibraryID)
	out := LibraryStats{
		Debt:          make([]DebtMonth, 0),
		QuitList:      make([]QuitEntry, 0),
		Rewatched:     make([]Rewatched, 0),
		Forgotten:     make([]Forgotten, 0),
		ColdDirectors: make([]ColdDirector, 0),
	}
	seenShows := make(map[string]bool)
	for _, ep := range episodes {
		if d.isSeen(ep.item.ID, f.AccountID) {
			out.Coverage.Episodes.Seen++
			if ep.showID != "" {
				seenShows[ep.showID] = true
			}
		}
	}
	for _, m := range movies {
		if d.isSeen(m.item.ID, f.AccountID) {
			out.Coverage.Movies.Seen++
		}
	}
	for _, s := range shows {
		if seenShows[s.item.ID] {
			out.Coverage.Series.Seen++
		}
	}
	out.Coverage.Movies.Total = len(movies)
	out.Coverage.Series.Total = len(shows)
	out.Coverage.Episodes.Total = len(episodes)

	media := make([]*itemMeta, 0, len(movies)+len(episodes)+len(videos))
	media = append(media, movies...)
	media = append(media, episodes...)
	media = append(media, videos...)
	pendingMinutes := 0.0
	for _, m := range media {
		out.TotalBytes += m.sizeBytes
		if !d.isSeen(m.item.ID, f.AccountID) {
			pendingMinutes += m.minutes
			out.PendingBytes += m.sizeBytes
		}
	}
	out.PendingHours = round2(hoursOf(pendingMinutes))
	fromYear := now.Add(-365 * 24 * time.Hour)
	yearPlays := d.filteredPlays(f, fromYear, now, fromYear, true)
	paceMinutes := 0.0
	for _, p := range yearPlays {
		paceMinutes += p.minutes
	}
	out.PaceHoursYear = round2(hoursOf(paceMinutes))
	if paceMinutes > 0 {
		left := round2(pendingMinutes / paceMinutes)
		out.YearsLeft = &left
	}
	out.Debt = d.libraryDebt(f, media, now)
	out.Quits, out.QuitList = d.libraryQuits(f)
	out.Intros = d.libraryIntros(f)
	out.Rewatched = d.libraryRewatched(f)
	out.Forgotten = d.libraryForgotten(f, movies)
	out.ColdDirectors = d.libraryColdDirectors(f, movies)
	return out, nil
}

type debtEntry struct {
	added    time.Time
	hasAdded bool
	minutes  float64
	seen     time.Time
	hasSeen  bool
}

func (d *Dataset) libraryDebt(f Filter, media []*itemMeta, now time.Time) []DebtMonth {
	local := now.In(d.loc)
	curMonth := time.Date(local.Year(), local.Month(), 1, 0, 0, 0, 0, d.loc)
	firstSeen := d.historyFirstSeen(f)
	stateSeen := d.stateFirstSeen(f)
	entries := buildDebtEntries(media, firstSeen, stateSeen)
	watched := d.watchedHoursByMonth(f)
	out := make([]DebtMonth, 0, 24)
	for i := 23; i >= 0; i-- {
		start := curMonth.AddDate(0, -i, 0)
		end := start.AddDate(0, 1, 0)
		key := start.Format(monthLayout)
		added, pending := debtTotals(entries, start, end)
		out = append(out, DebtMonth{
			Key:     key,
			Added:   round2(hoursOf(added)),
			Watched: round2(watched[key]),
			Pending: round2(hoursOf(pending)),
		})
	}
	return out
}

func (d *Dataset) historyFirstSeen(f Filter) map[string]time.Time {
	firstSeen := make(map[string]time.Time)
	for _, p := range d.allPlays {
		if !d.matchFilter(p, f) || p.itemID == "" {
			continue
		}
		if t, ok := firstSeen[p.itemID]; !ok || p.at.Before(t) {
			firstSeen[p.itemID] = p.at
		}
	}
	return firstSeen
}

func (d *Dataset) stateFirstSeen(f Filter) map[string]time.Time {
	stateSeen := make(map[string]time.Time)
	for _, st := range d.states {
		if st.PlayCount <= 0 {
			continue
		}
		if f.AccountID != "" && st.UserID != f.AccountID {
			continue
		}
		when := time.Time{}
		if st.LastPlayedAt != nil {
			when = *st.LastPlayedAt
		}
		prev, ok := stateSeen[st.ItemID]
		if !ok || (!prev.IsZero() && (when.IsZero() || when.Before(prev))) {
			stateSeen[st.ItemID] = when
		}
	}
	return stateSeen
}

func buildDebtEntries(media []*itemMeta, firstSeen, stateSeen map[string]time.Time) []debtEntry {
	entries := make([]debtEntry, 0, len(media))
	for _, item := range media {
		entry := debtEntry{minutes: item.minutes}
		if item.addedAt != nil {
			entry.added = *item.addedAt
			entry.hasAdded = true
		}
		if t, ok := firstSeen[item.item.ID]; ok {
			entry.seen = t
			entry.hasSeen = true
		}
		if t, ok := stateSeen[item.item.ID]; ok {
			if !entry.hasSeen || t.IsZero() || t.Before(entry.seen) {
				entry.seen = t
				entry.hasSeen = true
			}
		}
		entries = append(entries, entry)
	}
	return entries
}

func debtTotals(entries []debtEntry, start, end time.Time) (added, pending float64) {
	for _, entry := range entries {
		if entry.hasAdded {
			if !entry.added.Before(end) {
				continue
			}
			if !entry.added.Before(start) {
				added += entry.minutes
			}
		}
		if entry.hasSeen && entry.seen.Before(end) {
			continue
		}
		pending += entry.minutes
	}
	return added, pending
}

func (d *Dataset) watchedHoursByMonth(f Filter) map[string]float64 {
	watched := make(map[string]float64)
	for _, p := range d.plays {
		if !d.matchFilter(p, f) {
			continue
		}
		key := p.at.In(d.loc).Format(monthLayout)
		watched[key] += hoursOf(p.minutes)
	}
	return watched
}

func (d *Dataset) libraryQuits(f Filter) (Quits, []QuitEntry) {
	var quits Quits
	list := make([]QuitEntry, 0)
	for _, st := range d.states {
		if f.AccountID != "" && st.UserID != f.AccountID {
			continue
		}
		if st.PositionMs == nil {
			continue
		}
		meta := d.metas[st.ItemID]
		if !d.inScope(meta, f.LibraryID) {
			continue
		}
		if meta.item.DurationMs == nil || *meta.item.DurationMs <= 0 {
			continue
		}
		percent := float64(*st.PositionMs) * 100 / float64(*meta.item.DurationMs)
		if percent < 2 || percent > 95 {
			continue
		}
		quits.Total++
		bucket := int(percent / 10)
		if bucket > 9 {
			bucket = 9
		}
		quits.Buckets[bucket]++
		at := int64(0)
		if st.LastPlayedAt != nil {
			at = unix(*st.LastPlayedAt)
		}
		list = append(list, QuitEntry{Ref: meta.ref, Percent: round2(percent), At: at})
	}
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if a.At != b.At {
			return a.At > b.At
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
	if len(list) > 12 {
		list = list[:12]
	}
	return quits, list
}

func (d *Dataset) libraryIntros(f Filter) Intros {
	var introMs, creditMs int64
	for _, p := range d.plays {
		if !d.matchFilter(p, f) || p.meta == nil {
			continue
		}
		for _, marker := range p.meta.item.Markers {
			if marker.Kind != "intro" && marker.Kind != "credits" {
				continue
			}
			dur := marker.EndMs - marker.StartMs
			if dur <= 0 || dur > 10*60000 {
				continue
			}
			if marker.Kind == "intro" {
				introMs += dur
			} else {
				creditMs += dur
			}
		}
	}
	return Intros{
		Hours:        round2(float64(introMs) / 3600000),
		CreditsHours: round2(float64(creditMs) / 3600000),
	}
}

func (d *Dataset) libraryRewatched(f Filter) []Rewatched {
	type acc struct {
		ref   Ref
		plays int
		days  map[string]bool
	}
	byKey := make(map[string]*acc)
	for _, p := range d.plays {
		if !d.matchFilter(p, f) || p.kind != model.KindMovie {
			continue
		}
		key := p.workKey()
		a := byKey[key]
		if a == nil {
			a = &acc{ref: p.ref, days: make(map[string]bool)}
			byKey[key] = a
		}
		a.plays++
		a.days[p.at.In(d.loc).Format(dayLayout)] = true
	}
	out := make([]Rewatched, 0)
	for _, a := range byKey {
		if len(a.days) >= 2 {
			out = append(out, Rewatched{Ref: a.ref, Plays: a.plays})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Plays != out[j].Plays {
			return out[i].Plays > out[j].Plays
		}
		if out[i].Ref.Title != out[j].Ref.Title {
			return out[i].Ref.Title < out[j].Ref.Title
		}
		return out[i].Ref.ID < out[j].Ref.ID
	})
	if len(out) > 12 {
		out = out[:12]
	}
	return out
}

func (d *Dataset) libraryForgotten(f Filter, movies []*itemMeta) []Forgotten {
	candidates := make([]*itemMeta, 0)
	for _, m := range movies {
		if d.isSeen(m.item.ID, f.AccountID) || m.addedAt == nil {
			continue
		}
		candidates = append(candidates, m)
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if !candidates[i].addedAt.Equal(*candidates[j].addedAt) {
			return candidates[i].addedAt.Before(*candidates[j].addedAt)
		}
		return candidates[i].item.ID < candidates[j].item.ID
	})
	if len(candidates) > 12 {
		candidates = candidates[:12]
	}
	out := make([]Forgotten, 0, len(candidates))
	for _, m := range candidates {
		out = append(out, Forgotten{Ref: m.ref, Added: unix(*m.addedAt)})
	}
	return out
}

func (d *Dataset) libraryColdDirectors(f Filter, movies []*itemMeta) []ColdDirector {
	type acc struct {
		titles  map[string]bool
		watched bool
	}
	byDirector := make(map[string]*acc)
	for _, m := range movies {
		seen := d.isSeen(m.item.ID, f.AccountID)
		for _, name := range m.directors {
			a := byDirector[name]
			if a == nil {
				a = &acc{titles: make(map[string]bool)}
				byDirector[name] = a
			}
			a.titles[m.item.ID] = true
			if seen {
				a.watched = true
			}
		}
	}
	out := make([]ColdDirector, 0)
	for name, a := range byDirector {
		if a.watched {
			continue
		}
		out = append(out, ColdDirector{Key: name, Titles: len(a.titles)})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Titles != out[j].Titles {
			return out[i].Titles > out[j].Titles
		}
		return out[i].Key < out[j].Key
	})
	if len(out) > 12 {
		out = out[:12]
	}
	return out
}
