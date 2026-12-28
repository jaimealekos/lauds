// Estadísticas de vídeo calculadas sobre el catálogo en memoria.
package stats

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"lauds/common/model"
)

const (
	ownerUserID   = "plex:user:1"
	dayLayout     = "2006-01-02"
	monthLayout   = "2006-01"
	periodDefault = "365d"
)

// ErrBadFilter señala un periodo, modo o dimensión desconocidos.
var ErrBadFilter = errors.New("filtro no válido")

// Filter restringe las estadísticas por periodo, biblioteca y cuenta.
type Filter struct {
	Period    string
	LibraryID string
	AccountID string
}

// Ref identifica un título de forma compacta.
type Ref struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Subtitle string `json:"subtitle"`
	Year     int    `json:"year"`
	Kind     string `json:"kind"`
}

// RefAt empareja un título con un instante Unix.
type RefAt struct {
	Ref Ref   `json:"ref"`
	At  int64 `json:"at"`
}

// Dataset es la vista indexada e inmutable de un Snapshot.
type Dataset struct {
	snap *model.Snapshot
	loc  *time.Location

	libraries []model.Library
	libByID   map[string]model.Library
	items     map[string]*model.Item

	metas       map[string]*itemMeta
	movies      []*itemMeta
	shows       []*itemMeta
	episodes    []*itemMeta
	videos      []*itemMeta
	collections []*model.Collection

	users       map[string]string
	plays       []play // visionados válidos, sin tandas, orden ascendente
	allPlays    []play // incluye tandas; solo para «visto»
	bulk        int
	firstAt     time.Time
	seenAccount map[string]map[string]bool // item -> cuenta -> visto
	states      []model.UserState
}

type itemMeta struct {
	item        *model.Item
	show        *model.Item
	season      *model.Item
	showID      string
	seriesTitle string
	kind        model.ItemKind
	libraryID   string
	ref         Ref
	year        int
	minutes     float64
	sizeBytes   int64
	addedAt     *time.Time
	genres      []string
	countries   []string
	studios     []string
	actors      []string // ordenados por Order, como mucho 10
	top5        []string
	directors   []string
	writers     []string
	rating      float64
	hasRating   bool
	people      []model.Person // reparto efectivo del elemento
	markers     []model.Marker
	seasonNum   int
	hasSeason   bool
}

type play struct {
	at        time.Time
	userID    string
	itemID    string
	kind      model.ItemKind
	meta      *itemMeta
	ref       Ref
	libraryID string
	device    string
	minutes   float64
	seriesID  string
	series    string
	bulk      bool
}

// New indexa el catálogo una sola vez. El resultado admite lecturas concurrentes.
func New(snap *model.Snapshot, loc *time.Location) *Dataset {
	if loc == nil {
		loc = time.Local
	}
	if snap == nil {
		snap = &model.Snapshot{}
	}
	d := &Dataset{
		snap:    snap,
		loc:     loc,
		libByID: make(map[string]model.Library),
		items:   make(map[string]*model.Item, len(snap.Items)),
		metas:   make(map[string]*itemMeta, len(snap.Items)),
		collections: append([]*model.Collection(nil), func() []*model.Collection {
			out := make([]*model.Collection, 0, len(snap.Collections))
			for i := range snap.Collections {
				out = append(out, &snap.Collections[i])
			}
			return out
		}()...),
		users:       make(map[string]string, len(snap.Users)),
		seenAccount: make(map[string]map[string]bool),
		states:      snap.UserStates,
	}
	for i := range snap.Libraries {
		lib := snap.Libraries[i]
		if lib.Kind != model.LibraryMovies && lib.Kind != model.LibraryShows && lib.Kind != model.LibraryVideos {
			continue
		}
		d.libraries = append(d.libraries, lib)
		d.libByID[lib.ID] = lib
	}
	sort.Slice(d.libraries, func(i, j int) bool {
		if d.libraries[i].Name != d.libraries[j].Name {
			return d.libraries[i].Name < d.libraries[j].Name
		}
		return d.libraries[i].ID < d.libraries[j].ID
	})
	for _, u := range snap.Users {
		d.users[u.ID] = u.Name
	}
	for i := range snap.Items {
		it := &snap.Items[i]
		d.items[it.ID] = it
	}
	for i := range snap.Items {
		it := &snap.Items[i]
		switch it.Kind {
		case model.KindMovie, model.KindShow, model.KindEpisode, model.KindVideo:
			d.metas[it.ID] = d.newMeta(it)
		}
	}
	for _, m := range d.metas {
		switch m.kind {
		case model.KindMovie:
			d.movies = append(d.movies, m)
		case model.KindShow:
			d.shows = append(d.shows, m)
		case model.KindEpisode:
			d.episodes = append(d.episodes, m)
		case model.KindVideo:
			d.videos = append(d.videos, m)
		}
	}
	sortMetas(d.movies)
	sortMetas(d.shows)
	sortMetas(d.episodes)
	sortMetas(d.videos)
	for _, st := range snap.UserStates {
		if st.PlayCount > 0 {
			d.markSeen(st.ItemID, st.UserID)
		}
	}
	d.buildPlays()
	return d
}

func sortMetas(list []*itemMeta) {
	sort.Slice(list, func(i, j int) bool {
		if list[i].ref.Title != list[j].ref.Title {
			return list[i].ref.Title < list[j].ref.Title
		}
		return list[i].item.ID < list[j].item.ID
	})
}

func (d *Dataset) markSeen(itemID, userID string) {
	if itemID == "" {
		return
	}
	set := d.seenAccount[itemID]
	if set == nil {
		set = make(map[string]bool)
		d.seenAccount[itemID] = set
	}
	set[userID] = true
}

func (d *Dataset) isSeen(itemID, account string) bool {
	set := d.seenAccount[itemID]
	if len(set) == 0 {
		return false
	}
	if account == "" {
		return true
	}
	return set[account]
}

func (d *Dataset) newMeta(it *model.Item) *itemMeta {
	m := newItemMeta(it)
	source := it
	if it.Kind == model.KindEpisode {
		source = d.fillEpisodeMeta(m, it)
	}
	m.rating, m.hasRating = ratingValue(source)
	if it.Kind == model.KindEpisode && !m.hasRating && it != source {
		m.rating, m.hasRating = ratingValue(it)
	}
	fillMetaPeople(m, it, source)
	m.ref = metaRef(it, m)
	return m
}

func newItemMeta(it *model.Item) *itemMeta {
	m := &itemMeta{
		item:      it,
		kind:      it.Kind,
		libraryID: it.LibraryID,
		addedAt:   it.AddedAt,
		markers:   it.Markers,
	}
	if it.DurationMs != nil && *it.DurationMs > 0 {
		m.minutes = float64(*it.DurationMs) / 60000
	}
	m.sizeBytes = itemBytes(it)
	m.genres = dedupeStrings(it.Genres)
	m.countries = dedupeStrings(it.Countries)
	m.studios = dedupeStrings(it.Studios)
	if it.Year != nil {
		m.year = int(*it.Year)
	}
	return m
}

func (d *Dataset) fillEpisodeMeta(m *itemMeta, it *model.Item) *model.Item {
	m.season, m.show = d.episodeParents(it)
	source := it
	if m.show != nil {
		m.showID = m.show.ID
		m.seriesTitle = m.show.Title
		source = m.show
	}
	if m.season != nil && m.season.Index != nil {
		m.seasonNum = int(*m.season.Index)
		m.hasSeason = true
	}
	m.genres = dedupeStrings(source.Genres)
	m.countries = dedupeStrings(source.Countries)
	m.studios = dedupeStrings(source.Studios)
	if m.year == 0 && m.show != nil && m.show.Year != nil {
		m.year = int(*m.show.Year)
	}
	return source
}

func fillMetaPeople(m *itemMeta, it, source *model.Item) {
	m.actors = topActors(source.People, 10)
	if len(m.actors) > 5 {
		m.top5 = m.actors[:5]
	} else {
		m.top5 = m.actors
	}
	m.directors = peopleByRole(it.People, model.RoleDirector)
	if it.Kind == model.KindEpisode && len(m.directors) == 0 && m.show != nil {
		m.directors = peopleByRole(m.show.People, model.RoleDirector)
	}
	m.writers = peopleByRole(it.People, model.RoleWriter)
	if it.Kind == model.KindEpisode && len(m.writers) == 0 && m.show != nil {
		m.writers = peopleByRole(m.show.People, model.RoleWriter)
	}
	m.people = effectivePeople(it, source, m)
}

func metaRef(it *model.Item, m *itemMeta) Ref {
	if it.Kind != model.KindEpisode {
		return Ref{ID: it.ID, Title: it.Title, Year: m.year, Kind: string(it.Kind)}
	}
	idx := int64(0)
	if it.Index != nil {
		idx = *it.Index
	}
	subtitle := fmt.Sprintf("T%d · E%d", m.seasonNum, idx)
	if it.Title != "" {
		subtitle += " · " + it.Title
	}
	return Ref{
		ID:       it.ID,
		Title:    m.seriesTitle,
		Subtitle: subtitle,
		Year:     m.year,
		Kind:     string(model.KindEpisode),
	}
}

func (d *Dataset) episodeParents(it *model.Item) (season, show *model.Item) {
	cur := it
	for steps := 0; steps < 4; steps++ {
		if cur.ParentID == "" {
			break
		}
		parent := d.items[cur.ParentID]
		if parent == nil {
			break
		}
		switch parent.Kind {
		case model.KindSeason:
			if season == nil {
				season = parent
			}
		case model.KindShow:
			show = parent
			return season, show
		}
		cur = parent
	}
	return season, show
}

func ratingValue(it *model.Item) (float64, bool) {
	if it == nil || it.AudienceRating == nil {
		return 0, false
	}
	return *it.AudienceRating, true
}

func peopleByRole(people []model.Person, role model.PersonRole) []string {
	list := make([]model.Person, 0)
	for _, p := range people {
		if p.Role == role && p.Name != "" {
			list = append(list, p)
		}
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].Order != list[j].Order {
			return list[i].Order < list[j].Order
		}
		return list[i].Name < list[j].Name
	})
	out := make([]string, 0, len(list))
	seen := make(map[string]bool)
	for _, p := range list {
		if seen[p.Name] {
			continue
		}
		seen[p.Name] = true
		out = append(out, p.Name)
	}
	return out
}

func topActors(people []model.Person, limit int) []string {
	names := peopleByRole(people, model.RoleActor)
	if len(names) > limit {
		return names[:limit]
	}
	return names
}

func effectivePeople(it, source *model.Item, m *itemMeta) []model.Person {
	out := make([]model.Person, 0, len(source.People)+len(it.People))
	seen := make(map[string]bool)
	add := func(p model.Person) {
		if p.Name == "" {
			return
		}
		key := string(p.Role) + "\x00" + p.Name
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, p)
	}
	if it.Kind == model.KindEpisode && m.show != nil {
		for _, p := range m.show.People {
			if p.Role == model.RoleActor || p.Role == model.RoleProducer {
				add(p)
			}
		}
		for _, name := range m.directors {
			add(model.Person{Name: name, Role: model.RoleDirector})
		}
		for _, name := range m.writers {
			add(model.Person{Name: name, Role: model.RoleWriter})
		}
		return out
	}
	for _, p := range it.People {
		add(p)
	}
	return out
}

func itemBytes(it *model.Item) int64 {
	var total int64
	for _, mv := range it.Media {
		if mv.SizeBytes != nil && *mv.SizeBytes > 0 {
			total += *mv.SizeBytes
			continue
		}
		for _, part := range mv.Parts {
			if part.SizeBytes != nil && *part.SizeBytes > 0 {
				total += *part.SizeBytes
			}
		}
	}
	return total
}

func dedupeStrings(list []string) []string {
	out := make([]string, 0, len(list))
	seen := make(map[string]bool, len(list))
	for _, v := range list {
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func (d *Dataset) buildPlays() {
	raws := make([]play, 0, len(d.snap.History))
	for _, h := range d.snap.History {
		p, ok := d.playFromHistory(h)
		if !ok {
			continue
		}
		raws = append(raws, p)
		d.markSeen(h.ItemID, h.UserID)
	}
	groups := make(map[string]int)
	for _, p := range raws {
		groups[playSecondKey(p)]++
	}
	for i := range raws {
		if groups[playSecondKey(raws[i])] >= 3 {
			raws[i].bulk = true
			d.bulk++
		}
		d.allPlays = append(d.allPlays, raws[i])
		if !raws[i].bulk {
			d.plays = append(d.plays, raws[i])
		}
	}
	sortPlays(d.plays)
	sortPlays(d.allPlays)
	if len(d.plays) > 0 {
		d.firstAt = d.plays[0].at
	}
}

func playSecondKey(p play) string {
	return p.userID + "\x00" + strconv.FormatInt(p.at.Unix(), 10)
}

func (d *Dataset) playFromHistory(h model.HistoryEntry) (play, bool) {
	if h.ViewedAt == nil {
		return play{}, false
	}
	meta := d.metas[h.ItemID]
	kind := h.Kind
	if meta != nil {
		kind = meta.kind
	}
	if kind != model.KindMovie && kind != model.KindEpisode && kind != model.KindVideo {
		return play{}, false
	}
	p := play{at: *h.ViewedAt, userID: h.UserID, itemID: h.ItemID, kind: kind, meta: meta}
	if meta != nil {
		p.ref = meta.ref
		p.libraryID = meta.libraryID
		p.minutes = meta.minutes
		if kind == model.KindEpisode {
			p.seriesID = meta.showID
			p.series = meta.seriesTitle
		}
	} else {
		p.ref = deletedRef(h, kind)
	}
	fillEpisodeFallback(&p, h, kind)
	if h.Details != nil {
		p.device = h.Details["device"]
		if p.device == "" {
			p.device = h.Details["device_id"]
		}
	}
	return p, true
}

func fillEpisodeFallback(p *play, h model.HistoryEntry, kind model.ItemKind) {
	if kind != model.KindEpisode || p.series != "" {
		return
	}
	p.series = h.GrandparentTitle
	if p.series == "" {
		p.series = h.ParentTitle
	}
	if p.ref.Title == "" {
		p.ref.Title = p.series
	}
	if p.ref.Subtitle == "" && h.Title != "" {
		p.ref.Subtitle = h.Title
	}
}

func deletedRef(h model.HistoryEntry, kind model.ItemKind) Ref {
	if kind != model.KindEpisode {
		return Ref{Title: h.Title, Kind: string(kind)}
	}
	title := h.GrandparentTitle
	if title == "" {
		title = h.ParentTitle
	}
	if title == "" {
		title = h.Title
	}
	return Ref{Title: title, Subtitle: deletedEpisodeSubtitle(h), Kind: string(kind)}
}

func deletedEpisodeSubtitle(h model.HistoryEntry) string {
	season, hasSeason := detailInt(h.Details, "parent_index")
	episode, hasEpisode := detailInt(h.Details, "index")
	if !hasSeason || !hasEpisode {
		return h.Title
	}
	subtitle := fmt.Sprintf("T%d · E%d", season, episode)
	if h.Title != "" {
		subtitle += " · " + h.Title
	}
	return subtitle
}

func detailInt(details map[string]string, key string) (int, bool) {
	if details == nil {
		return 0, false
	}
	raw, ok := details[key]
	if !ok {
		return 0, false
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return 0, false
	}
	return value, true
}

func sortPlays(list []play) {
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if !a.at.Equal(b.at) {
			return a.at.Before(b.at)
		}
		if a.ref.Title != b.ref.Title {
			return a.ref.Title < b.ref.Title
		}
		if a.ref.Subtitle != b.ref.Subtitle {
			return a.ref.Subtitle < b.ref.Subtitle
		}
		if a.ref.ID != b.ref.ID {
			return a.ref.ID < b.ref.ID
		}
		if a.userID != b.userID {
			return a.userID < b.userID
		}
		return a.itemID < b.itemID
	})
}

func (p play) workKey() string {
	switch p.kind {
	case model.KindEpisode:
		if p.seriesID != "" {
			return "show:" + p.seriesID
		}
		if p.series != "" {
			return "series:" + p.series
		}
	}
	if p.itemID != "" {
		return "item:" + p.itemID
	}
	return "title:" + string(p.kind) + ":" + p.ref.Title
}

func (p play) workTitle() string {
	if p.kind == model.KindEpisode {
		if p.series != "" {
			return p.series
		}
	}
	return p.ref.Title
}

func (d *Dataset) accountName(id string) string {
	if name := d.users[id]; name != "" {
		return name
	}
	return id
}

func validateFilter(f Filter) error {
	switch f.Period {
	case "", "7d", "30d", "90d", "365d", "all":
		return nil
	default:
		return fmt.Errorf("%w: periodo %q", ErrBadFilter, f.Period)
	}
}

func periodDuration(f Filter) (time.Duration, bool) {
	switch f.Period {
	case "", "365d":
		return 365 * 24 * time.Hour, true
	case "7d":
		return 7 * 24 * time.Hour, true
	case "30d":
		return 30 * 24 * time.Hour, true
	case "90d":
		return 90 * 24 * time.Hour, true
	case "all":
		return 0, false
	}
	return 365 * 24 * time.Hour, true
}

func (d *Dataset) inPeriod(f Filter, now time.Time) (time.Time, time.Time, bool) {
	dur, bounded := periodDuration(f)
	to := now
	if !bounded {
		return time.Time{}, to, false
	}
	return now.Add(-dur), to, true
}

func (d *Dataset) matchFilter(p play, f Filter) bool {
	if f.LibraryID != "" {
		if p.meta == nil || p.meta.libraryID != f.LibraryID {
			return false
		}
	}
	if f.AccountID != "" && p.userID != f.AccountID {
		return false
	}
	return true
}

func (d *Dataset) filteredPlays(f Filter, from, to time.Time, desde time.Time, inclusivo bool) []play {
	out := make([]play, 0, len(d.plays))
	for _, p := range d.plays {
		if !d.matchFilter(p, f) {
			continue
		}
		if !desde.IsZero() && p.at.Before(desde) {
			continue
		}
		if inclusivo {
			if p.at.After(to) {
				continue
			}
		} else if !p.at.Before(to) {
			continue
		}
		if desde.IsZero() && p.at.After(to) {
			continue
		}
		out = append(out, p)
	}
	return out
}

// periodPlays devuelve los visionados dentro del periodo de Filter.
func (d *Dataset) periodPlays(f Filter, now time.Time) []play {
	from, to, bounded := d.inPeriod(f, now)
	if !bounded {
		return d.filteredPlays(f, time.Time{}, to, time.Time{}, true)
	}
	return d.filteredPlays(f, from, to, from, true)
}

func modeRange(mode string, back int, now time.Time, loc *time.Location) (from, to time.Time, inclusivo bool, err error) {
	if back < 0 {
		return time.Time{}, time.Time{}, false, fmt.Errorf("%w: back %d", ErrBadFilter, back)
	}
	current := strings.HasSuffix(mode, "_current")
	base := strings.TrimSuffix(mode, "_current")
	n := now.In(loc)
	switch base {
	case "week":
		t := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, loc)
		offset := (int(t.Weekday()) + 6) % 7
		from = t.AddDate(0, 0, -offset)
		if back > 0 {
			from = from.AddDate(0, 0, -7*back)
		}
		to = from.AddDate(0, 0, 7)
	case "month":
		from = time.Date(n.Year(), n.Month(), 1, 0, 0, 0, 0, loc)
		if back > 0 {
			from = from.AddDate(0, -back, 0)
		}
		to = from.AddDate(0, 1, 0)
	case "year":
		from = time.Date(n.Year(), 1, 1, 0, 0, 0, 0, loc)
		if back > 0 {
			from = from.AddDate(-back, 0, 0)
		}
		to = from.AddDate(1, 0, 0)
	default:
		return time.Time{}, time.Time{}, false, fmt.Errorf("%w: modo %q", ErrBadFilter, mode)
	}
	if current && back == 0 {
		return from, now, true, nil
	}
	return from, to, false, nil
}

func modePlays(d *Dataset, f Filter, mode string, back int, now time.Time) ([]play, time.Time, time.Time, bool, error) {
	from, to, inclusive, err := modeRange(mode, back, now, d.loc)
	if err != nil {
		return nil, from, to, false, err
	}
	return d.filteredPlays(f, from, to, from, inclusive), from, to, inclusive, nil
}

func unix(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

func hoursOf(minutes float64) float64 { return minutes / 60 }

func round2(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*100) / 100
}

func median(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	cp := append([]float64(nil), values...)
	sort.Float64s(cp)
	mid := len(cp) / 2
	if len(cp)%2 == 1 {
		return cp[mid]
	}
	return (cp[mid-1] + cp[mid]) / 2
}

func dateOnly(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

func (d *Dataset) filterLib(list []*itemMeta, libraryID string) []*itemMeta {
	out := make([]*itemMeta, 0, len(list))
	for _, m := range list {
		if libraryID != "" {
			if m.libraryID != libraryID {
				continue
			}
		} else if _, ok := d.libByID[m.libraryID]; !ok {
			continue
		}
		out = append(out, m)
	}
	return out
}

func (d *Dataset) homeMovies(libraryID string) []*itemMeta {
	return d.filterLib(d.movies, libraryID)
}

func (d *Dataset) homeShows(libraryID string) []*itemMeta {
	return d.filterLib(d.shows, libraryID)
}

func (d *Dataset) homeEpisodes(libraryID string) []*itemMeta {
	return d.filterLib(d.episodes, libraryID)
}

func (d *Dataset) homeVideos(libraryID string) []*itemMeta {
	return d.filterLib(d.videos, libraryID)
}

func (d *Dataset) inScope(m *itemMeta, libraryID string) bool {
	if m == nil {
		return false
	}
	if libraryID != "" {
		return m.libraryID == libraryID
	}
	_, ok := d.libByID[m.libraryID]
	return ok
}
