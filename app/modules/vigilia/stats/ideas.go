package stats

import (
	"sort"
	"time"

	"lauds/common/model"
)

// Idea agrupa recomendaciones de un mismo tipo.
type Idea struct {
	Type  string     `json:"type"`
	Items []IdeaItem `json:"items"`
}

// IdeaItem es una recomendación concreta.
type IdeaItem struct {
	Ref     Ref      `json:"ref"`
	Key     string   `json:"key"`
	N       int      `json:"n"`
	Total   int      `json:"total"`
	Minutes float64  `json:"minutes"`
	At      int64    `json:"at"`
	Detail  []string `json:"detail"`
}

const ideaMax = 60

func newIdeaItem() IdeaItem {
	return IdeaItem{Detail: []string{}}
}

func limitIdeas(items []IdeaItem) []IdeaItem {
	if len(items) > ideaMax {
		return items[:ideaMax]
	}
	return items
}

// Ideas devuelve las recomendaciones de la biblioteca (sin usar el periodo).
func (d *Dataset) Ideas(f Filter, now time.Time) ([]Idea, error) {
	if err := validateFilter(f); err != nil {
		return nil, err
	}
	plays := d.filteredPlays(f, time.Time{}, now, time.Time{}, true)
	movies := d.homeMovies(f.LibraryID)
	episodes := d.homeEpisodes(f.LibraryID)
	out := make([]Idea, 0, 12)
	add := func(kind string, items []IdeaItem) {
		if len(items) > 0 {
			out = append(out, Idea{Type: kind, Items: limitIdeas(items)})
		}
	}
	add("director", d.ideasDirectorActor(f, movies, false))
	add("actor", d.ideasDirectorActor(f, movies, true))
	add("finish", d.ideasFinishDropped(f, episodes, plays, now, false))
	add("dropped", d.ideasFinishDropped(f, episodes, plays, now, true))
	add("tonight", d.ideasTonight(f, movies, plays))
	add("gems", d.ideasGems(f, movies))
	add("again", d.ideasAgain(f, movies, plays, now))
	add("today", d.ideasToday(f, plays, now))
	add("birthday", d.ideasBirthday(f, movies, now))
	add("saga", d.ideasSaga(f, movies))
	add("blind", d.ideasBlind(f, movies))
	add("neighbours", d.ideasNeighbours(f, movies))
	return out, nil
}

func (d *Dataset) ideasDirectorActor(f Filter, movies []*itemMeta, actor bool) []IdeaItem {
	type acc struct {
		total  int
		seen   int
		unseen []*itemMeta
	}
	byPerson := make(map[string]*acc)
	for _, m := range movies {
		var names []string
		if actor {
			names = m.top5
		} else {
			names = m.directors
		}
		seen := d.isSeen(m.item.ID, f.AccountID)
		for _, name := range names {
			a := byPerson[name]
			if a == nil {
				a = &acc{}
				byPerson[name] = a
			}
			a.total++
			if seen {
				a.seen++
			} else {
				a.unseen = append(a.unseen, m)
			}
		}
	}
	minSeen := 3
	if actor {
		minSeen = 5
	}
	out := make([]IdeaItem, 0)
	for name, a := range byPerson {
		if a.seen < minSeen || len(a.unseen) == 0 {
			continue
		}
		sortByRating(a.unseen)
		detail := make([]string, 0, 3)
		for i := 0; i < len(a.unseen) && i < 3; i++ {
			detail = append(detail, a.unseen[i].item.Title)
		}
		item := newIdeaItem()
		item.Ref = a.unseen[0].ref
		item.Key = name
		item.N = a.seen
		item.Total = a.total
		item.Detail = detail
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].N != out[j].N {
			return out[i].N > out[j].N
		}
		return out[i].Key < out[j].Key
	})
	return out
}

func sortByRating(metas []*itemMeta) {
	sort.SliceStable(metas, func(i, j int) bool {
		if metas[i].rating != metas[j].rating {
			return metas[i].rating > metas[j].rating
		}
		if metas[i].item.Title != metas[j].item.Title {
			return metas[i].item.Title < metas[j].item.Title
		}
		return metas[i].item.ID < metas[j].item.ID
	})
}

type ideaSeriesGroup struct {
	ref     Ref
	title   string
	total   int
	seen    int
	missing float64
}

func (d *Dataset) ideasFinishDropped(f Filter, episodes []*itemMeta, plays []play, now time.Time, dropped bool) []IdeaItem {
	groups := d.groupEpisodes(f, episodes)
	lastPlay := lastSeriesPlays(plays)
	cutoff := now.AddDate(0, 0, -180)
	out := make([]IdeaItem, 0)
	for key, g := range groups {
		if g.total == 0 {
			continue
		}
		if !dropped {
			if item, ok := finishIdeaItem(g); ok {
				out = append(out, item)
			}
			continue
		}
		if item, ok := droppedIdeaItem(g, key, lastPlay, cutoff); ok {
			out = append(out, item)
		}
	}
	if dropped {
		sort.Slice(out, func(i, j int) bool {
			if out[i].At != out[j].At {
				return out[i].At < out[j].At
			}
			if out[i].Ref.Title != out[j].Ref.Title {
				return out[i].Ref.Title < out[j].Ref.Title
			}
			return out[i].Ref.ID < out[j].Ref.ID
		})
	} else {
		sort.Slice(out, func(i, j int) bool {
			if out[i].N != out[j].N {
				return out[i].N < out[j].N
			}
			if out[i].Ref.Title != out[j].Ref.Title {
				return out[i].Ref.Title < out[j].Ref.Title
			}
			return out[i].Ref.ID < out[j].Ref.ID
		})
	}
	return out
}

func (d *Dataset) groupEpisodes(f Filter, episodes []*itemMeta) map[string]*ideaSeriesGroup {
	groups := make(map[string]*ideaSeriesGroup)
	for _, ep := range episodes {
		if ep.hasSeason && ep.seasonNum == 0 {
			continue
		}
		key := ep.showID
		if key == "" {
			key = "series:" + ep.seriesTitle
		}
		g := groups[key]
		if g == nil {
			g = &ideaSeriesGroup{ref: d.seriesRef(ep), title: ep.seriesTitle}
			groups[key] = g
		}
		g.total++
		if d.isSeen(ep.item.ID, f.AccountID) {
			g.seen++
		} else {
			g.missing += ep.minutes
		}
	}
	return groups
}

func (d *Dataset) seriesRef(ep *itemMeta) Ref {
	if show := d.metas[ep.showID]; show != nil {
		return show.ref
	}
	return Ref{Title: ep.seriesTitle, Year: ep.year, Kind: string(model.KindShow)}
}

func lastSeriesPlays(plays []play) map[string]time.Time {
	lastPlay := make(map[string]time.Time)
	for _, p := range plays {
		if p.kind != model.KindEpisode {
			continue
		}
		key := p.seriesID
		if key == "" {
			key = "series:" + p.series
		}
		if t, ok := lastPlay[key]; !ok || p.at.After(t) {
			lastPlay[key] = p.at
		}
	}
	return lastPlay
}

func finishIdeaItem(g *ideaSeriesGroup) (IdeaItem, bool) {
	if g.seen == 0 || g.seen*100 < g.total*60 || g.seen >= g.total {
		return IdeaItem{}, false
	}
	item := newIdeaItem()
	item.Ref = g.ref
	item.N = g.total - g.seen
	item.Total = g.total
	item.Minutes = round2(g.missing)
	return item, true
}

func droppedIdeaItem(g *ideaSeriesGroup, key string, lastPlay map[string]time.Time, cutoff time.Time) (IdeaItem, bool) {
	if g.seen < 2 || g.seen*100 >= g.total*60 {
		return IdeaItem{}, false
	}
	last, ok := lastPlay[key]
	if !ok || last.After(cutoff) {
		return IdeaItem{}, false
	}
	item := newIdeaItem()
	item.Ref = g.ref
	item.N = g.seen
	item.Total = g.total
	item.At = unix(last)
	return item, true
}

func (d *Dataset) ideasTonight(f Filter, movies []*itemMeta, plays []play) []IdeaItem {
	genreCount := make(map[string]int)
	for _, p := range plays {
		if p.meta == nil {
			continue
		}
		for _, g := range p.meta.genres {
			genreCount[g]++
		}
	}
	genres := make([]GenrePlays, 0, len(genreCount))
	for key, n := range genreCount {
		genres = append(genres, GenrePlays{Key: key, Plays: n})
	}
	sort.Slice(genres, func(i, j int) bool {
		if genres[i].Plays != genres[j].Plays {
			return genres[i].Plays > genres[j].Plays
		}
		return genres[i].Key < genres[j].Key
	})
	if len(genres) > 5 {
		genres = genres[:5]
	}
	topGenres := make(map[string]bool)
	for _, g := range genres {
		topGenres[g.Key] = true
	}
	candidates := make([]*itemMeta, 0)
	for _, m := range movies {
		if d.isSeen(m.item.ID, f.AccountID) {
			continue
		}
		if m.minutes <= 0 || m.minutes > 100 || !m.hasRating || m.rating < 7 {
			continue
		}
		match := false
		for _, g := range m.genres {
			if topGenres[g] {
				match = true
				break
			}
		}
		if match {
			candidates = append(candidates, m)
		}
	}
	sortByRating(candidates)
	out := make([]IdeaItem, 0, len(candidates))
	for _, m := range candidates {
		item := newIdeaItem()
		item.Ref = m.ref
		item.Minutes = round2(m.minutes)
		item.N = int(m.rating*10 + 0.5)
		out = append(out, item)
	}
	return out
}

func (d *Dataset) ideasGems(f Filter, movies []*itemMeta) []IdeaItem {
	candidates := make([]*itemMeta, 0)
	for _, m := range movies {
		if d.isSeen(m.item.ID, f.AccountID) {
			continue
		}
		if m.hasRating && m.rating >= 8 {
			candidates = append(candidates, m)
		}
	}
	sortByRating(candidates)
	out := make([]IdeaItem, 0, len(candidates))
	for _, m := range candidates {
		item := newIdeaItem()
		item.Ref = m.ref
		item.N = int(m.rating*10 + 0.5)
		out = append(out, item)
	}
	return out
}

func (d *Dataset) ideasAgain(f Filter, movies []*itemMeta, plays []play, now time.Time) []IdeaItem {
	type acc struct {
		count int
		last  time.Time
	}
	byMovie := make(map[string]*acc)
	for _, p := range plays {
		if p.kind != model.KindMovie || p.itemID == "" {
			continue
		}
		a := byMovie[p.itemID]
		if a == nil {
			a = &acc{}
			byMovie[p.itemID] = a
		}
		a.count++
		if p.at.After(a.last) {
			a.last = p.at
		}
	}
	cutoff := now.AddDate(-2, 0, 0)
	out := make([]IdeaItem, 0)
	for _, m := range movies {
		a := byMovie[m.item.ID]
		if a == nil || a.count != 1 || !m.hasRating || m.rating < 7.5 {
			continue
		}
		if a.last.After(cutoff) {
			continue
		}
		item := newIdeaItem()
		item.Ref = m.ref
		item.At = unix(a.last)
		out = append(out, item)
	}
	sortByRatingItems(out, movies)
	return out
}

func sortByRatingItems(items []IdeaItem, movies []*itemMeta) {
	rating := make(map[string]float64)
	for _, m := range movies {
		rating[m.item.ID] = m.rating
	}
	sort.SliceStable(items, func(i, j int) bool {
		if rating[items[i].Ref.ID] != rating[items[j].Ref.ID] {
			return rating[items[i].Ref.ID] > rating[items[j].Ref.ID]
		}
		if items[i].At != items[j].At {
			return items[i].At < items[j].At
		}
		return items[i].Ref.ID < items[j].Ref.ID
	})
}

func nearDay(t time.Time, now time.Time, loc *time.Location) bool {
	today := time.Date(now.In(loc).Year(), now.In(loc).Month(), now.In(loc).Day(), 12, 0, 0, 0, loc)
	for y := today.Year() - 1; y <= today.Year()+1; y++ {
		cand := time.Date(y, t.In(loc).Month(), t.In(loc).Day(), 12, 0, 0, 0, loc)
		diff := cand.Sub(today)
		if diff < 0 {
			diff = -diff
		}
		if diff <= 3*24*time.Hour {
			return true
		}
	}
	return false
}

func (d *Dataset) ideasToday(f Filter, plays []play, now time.Time) []IdeaItem {
	nowLocal := now.In(d.loc)
	type acc struct {
		ref Ref
		at  time.Time
	}
	byWork := make(map[string]*acc)
	for _, p := range plays {
		if p.kind != model.KindMovie {
			continue
		}
		local := p.at.In(d.loc)
		if local.Year() >= nowLocal.Year() {
			continue
		}
		if !nearDay(local, now, d.loc) {
			continue
		}
		key := p.workKey()
		a := byWork[key]
		if a == nil {
			a = &acc{ref: p.ref}
			byWork[key] = a
		}
		if p.at.After(a.at) {
			a.at = p.at
		}
	}
	out := make([]IdeaItem, 0, len(byWork))
	for _, a := range byWork {
		item := newIdeaItem()
		item.Ref = a.ref
		item.At = unix(a.at)
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].At != out[j].At {
			return out[i].At > out[j].At
		}
		return out[i].Ref.Title < out[j].Ref.Title
	})
	return out
}

func (d *Dataset) ideasBirthday(f Filter, movies []*itemMeta, now time.Time) []IdeaItem {
	yearNow := now.In(d.loc).Year()
	out := make([]IdeaItem, 0)
	for _, m := range movies {
		if d.isSeen(m.item.ID, f.AccountID) || m.year <= 0 {
			continue
		}
		age := yearNow - m.year
		if age != 25 && age != 50 && age != 75 && age != 100 {
			continue
		}
		item := newIdeaItem()
		item.Ref = m.ref
		item.N = age
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].N != out[j].N {
			return out[i].N > out[j].N
		}
		if out[i].Ref.Title != out[j].Ref.Title {
			return out[i].Ref.Title < out[j].Ref.Title
		}
		return out[i].Ref.ID < out[j].Ref.ID
	})
	return out
}

func (d *Dataset) ideasSaga(f Filter, movies []*itemMeta) []IdeaItem {
	byID := make(map[string]*itemMeta, len(movies))
	for _, m := range movies {
		byID[m.item.ID] = m
	}
	out := make([]IdeaItem, 0)
	for _, col := range d.collections {
		if f.LibraryID != "" && col.LibraryID != "" && col.LibraryID != f.LibraryID {
			continue
		}
		seenIDs := make(map[string]bool)
		list := make([]*itemMeta, 0)
		for _, id := range col.ItemIDs {
			if seenIDs[id] {
				continue
			}
			m := byID[id]
			if m == nil {
				continue
			}
			seenIDs[id] = true
			list = append(list, m)
		}
		if len(list) < 2 || len(list) > 40 {
			continue
		}
		seen := 0
		missing := make([]*itemMeta, 0)
		for _, m := range list {
			if d.isSeen(m.item.ID, f.AccountID) {
				seen++
			} else {
				missing = append(missing, m)
			}
		}
		if seen == 0 || len(missing) == 0 {
			continue
		}
		sortByRating(missing)
		detail := make([]string, 0, 3)
		for i := 0; i < len(missing) && i < 3; i++ {
			detail = append(detail, missing[i].item.Title)
		}
		item := newIdeaItem()
		item.Ref = missing[0].ref
		item.Key = col.Title
		item.N = seen
		item.Total = len(list)
		item.Detail = detail
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Key != out[j].Key {
			return out[i].Key < out[j].Key
		}
		return out[i].Ref.ID < out[j].Ref.ID
	})
	return out
}

func (d *Dataset) ideasBlind(f Filter, movies []*itemMeta) []IdeaItem {
	if len(movies) == 0 {
		return nil
	}
	totalMovies := len(movies)
	watched := 0
	for _, m := range movies {
		if d.isSeen(m.item.ID, f.AccountID) {
			watched++
		}
	}
	if watched == 0 {
		return nil
	}
	type acc struct {
		total  int
		seen   int
		unseen []*itemMeta
	}
	byGenre := make(map[string]*acc)
	for _, m := range movies {
		isSeen := d.isSeen(m.item.ID, f.AccountID)
		for _, g := range m.genres {
			a := byGenre[g]
			if a == nil {
				a = &acc{}
				byGenre[g] = a
			}
			a.total++
			if isSeen {
				a.seen++
			} else {
				a.unseen = append(a.unseen, m)
			}
		}
	}
	minShare := 0.02 * float64(totalMovies)
	out := make([]IdeaItem, 0)
	for genre, a := range byGenre {
		if float64(a.total) < minShare || len(a.unseen) == 0 {
			continue
		}
		expected := float64(a.total) / float64(totalMovies) * float64(watched)
		if float64(a.seen) >= 0.5*expected {
			continue
		}
		sortByRating(a.unseen)
		item := newIdeaItem()
		item.Ref = a.unseen[0].ref
		item.Key = genre
		item.N = a.seen
		item.Total = a.total
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		left := out[i].N * out[j].Total
		right := out[j].N * out[i].Total
		if left != right {
			return left < right
		}
		return out[i].Key < out[j].Key
	})
	return out
}

func (d *Dataset) ideasNeighbours(f Filter, movies []*itemMeta) []IdeaItem {
	owner := f.AccountID
	if owner == "" {
		owner = ownerUserID
	}
	out := make([]IdeaItem, 0)
	for _, m := range movies {
		if d.isSeen(m.item.ID, owner) {
			continue
		}
		others := make([]string, 0)
		for account := range d.seenAccount[m.item.ID] {
			if account == owner {
				continue
			}
			others = append(others, d.accountName(account))
		}
		if len(others) == 0 {
			continue
		}
		sort.Strings(others)
		item := newIdeaItem()
		item.Ref = m.ref
		item.N = len(others)
		item.Detail = others
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].N != out[j].N {
			return out[i].N > out[j].N
		}
		if out[i].Ref.Title != out[j].Ref.Title {
			return out[i].Ref.Title < out[j].Ref.Title
		}
		return out[i].Ref.ID < out[j].Ref.ID
	})
	return out
}
