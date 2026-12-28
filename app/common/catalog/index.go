package catalog

import (
	"sort"
	"strings"
	"unicode"

	"lauds/common/model"
)

// index es la vista inmutable construida a partir de un snapshot.
type index struct {
	snap          *model.Snapshot
	libraries     []LibrarySummary
	entries       []*entry
	byID          map[string]*entry
	children      map[string][]string
	extras        map[string][]string
	collections   map[string][]model.Collection
	states        map[string][]model.UserState
	orderTitle    []*entry
	orderAdded    []*entry
	orderSize     []*entry
	orderYear     []*entry
	orderChildren []*entry
}

// entry guarda un elemento con sus datos precalculados para consultas.
type entry struct {
	item       *model.Item
	summary    ItemSummary
	titleNorm  string
	searchText string
}

func build(s *model.Snapshot) *index {
	idx := &index{
		snap:        s,
		byID:        map[string]*entry{},
		children:    map[string][]string{},
		extras:      map[string][]string{},
		collections: map[string][]model.Collection{},
		states:      map[string][]model.UserState{},
	}
	if s == nil {
		return idx
	}

	items := map[string]*model.Item{}
	for i := range s.Items {
		it := &s.Items[i]
		if _, ok := items[it.ID]; ok {
			continue
		}
		items[it.ID] = it
	}

	for _, it := range items {
		if it.ParentID != "" {
			idx.children[it.ParentID] = append(idx.children[it.ParentID], it.ID)
		}
		for _, target := range it.ExtraOf {
			idx.extras[target] = append(idx.extras[target], it.ID)
		}
	}
	for _, coll := range s.Collections {
		for _, id := range coll.ItemIDs {
			idx.collections[id] = append(idx.collections[id], coll)
		}
	}
	for _, st := range s.UserStates {
		idx.states[st.ItemID] = append(idx.states[st.ItemID], st)
	}

	for i := range s.Items {
		it := &s.Items[i]
		if idx.byID[it.ID] != nil {
			continue
		}
		e := &entry{item: it}
		e.summary = makeSummary(it, items, len(idx.children[it.ID]))
		e.titleNorm = Normalize(sortTitle(it))
		e.searchText = makeSearchText(it, items)
		idx.entries = append(idx.entries, e)
		idx.byID[it.ID] = e
	}

	for parent, ids := range idx.children {
		sortByIndex(ids, idx.byID)
		idx.children[parent] = ids
	}
	for target, ids := range idx.extras {
		sortByIndex(ids, idx.byID)
		idx.extras[target] = ids
	}

	idx.libraries = makeLibraries(s.Libraries, idx.entries)
	idx.orderTitle = sortEntries(idx.entries, lessTitle)
	idx.orderAdded = sortEntries(idx.entries, lessAdded)
	idx.orderSize = sortEntries(idx.entries, lessSize)
	idx.orderYear = sortEntries(idx.entries, lessYear)
	idx.orderChildren = sortEntries(idx.entries, lessIndex)
	return idx
}

func makeSummary(it *model.Item, items map[string]*model.Item, childCount int) ItemSummary {
	var parentTitle string
	if it.ParentID != "" {
		if p := items[it.ParentID]; p != nil {
			parentTitle = p.Title
		}
	}
	var showTitle string
	if it.Kind == model.KindEpisode {
		showTitle = seriesTitleFor(it, items)
	}
	summary := ItemSummary{
		ID:          it.ID,
		LibraryID:   it.LibraryID,
		Kind:        it.Kind,
		Title:       it.Title,
		ParentID:    it.ParentID,
		ParentTitle: parentTitle,
		ShowTitle:   showTitle,
		Year:        copyInt64(it.Year),
		Index:       copyInt64(it.Index),
		DurationMs:  copyInt64(it.DurationMs),
		SizeBytes:   itemSize(it),
		Poster:      it.Images.Poster,
		AddedAt:     copyTime(it.AddedAt),
		ChildCount:  childCount,
	}
	if len(it.Media) > 0 {
		first := it.Media[0]
		summary.VideoCodec = first.VideoCodec
		summary.Width = copyInt64(first.Width)
		summary.Height = copyInt64(first.Height)
	}
	return summary
}

// itemSize suma los SizeBytes conocidos de todas las partes del elemento.
func itemSize(it *model.Item) int64 {
	var total int64
	for _, media := range it.Media {
		for _, part := range media.Parts {
			if part.SizeBytes != nil {
				total += *part.SizeBytes
			}
		}
	}
	return total
}

// seriesTitleFor devuelve el título de la serie para episodios y temporadas.
func seriesTitleFor(it *model.Item, items map[string]*model.Item) string {
	switch it.Kind {
	case model.KindEpisode:
		parent := items[it.ParentID]
		if parent == nil {
			return ""
		}
		if parent.Kind == model.KindShow {
			return parent.Title
		}
		grand := items[parent.ParentID]
		if grand == nil {
			return ""
		}
		return grand.Title
	case model.KindSeason:
		parent := items[it.ParentID]
		if parent == nil {
			return ""
		}
		return parent.Title
	}
	return ""
}

func sortTitle(it *model.Item) string {
	if it.SortTitle != "" {
		return it.SortTitle
	}
	return it.Title
}

func makeSearchText(it *model.Item, items map[string]*model.Item) string {
	parts := []string{
		Normalize(it.Title),
		Normalize(it.OriginalTitle),
		Normalize(it.SortTitle),
	}
	if st := seriesTitleFor(it, items); st != "" {
		parts = append(parts, Normalize(st))
	}
	return strings.Join(parts, " ")
}

// makeLibraries cuenta tipos y suma tamaños por biblioteca en el orden de s.Libraries.
func makeLibraries(libs []model.Library, entries []*entry) []LibrarySummary {
	countsByLib := map[string]map[string]int64{}
	sizeByLib := map[string]int64{}
	for _, e := range entries {
		lib := e.item.LibraryID
		counts := countsByLib[lib]
		if counts == nil {
			counts = map[string]int64{}
			countsByLib[lib] = counts
		}
		counts[string(e.item.Kind)]++
		sizeByLib[lib] += e.summary.SizeBytes
	}
	out := make([]LibrarySummary, 0, len(libs))
	for _, lib := range libs {
		counts := countsByLib[lib.ID]
		if counts == nil {
			counts = map[string]int64{}
		}
		out = append(out, LibrarySummary{
			Library:   lib,
			Counts:    counts,
			SizeBytes: sizeByLib[lib.ID],
		})
	}
	return out
}

func sortEntries(entries []*entry, less func(a, b *entry) bool) []*entry {
	out := append([]*entry{}, entries...)
	sort.Slice(out, func(i, j int) bool { return less(out[i], out[j]) })
	return out
}

func lessTitle(a, b *entry) bool {
	if a.titleNorm != b.titleNorm {
		return a.titleNorm < b.titleNorm
	}
	return a.item.ID < b.item.ID
}

func lessAdded(a, b *entry) bool {
	at, bt := a.item.AddedAt, b.item.AddedAt
	if at == nil || bt == nil {
		if at == nil && bt == nil {
			return lessTitle(a, b)
		}
		return at != nil
	}
	if !at.Equal(*bt) {
		return at.After(*bt)
	}
	return lessTitle(a, b)
}

func lessSize(a, b *entry) bool {
	if a.summary.SizeBytes != b.summary.SizeBytes {
		return a.summary.SizeBytes > b.summary.SizeBytes
	}
	return lessTitle(a, b)
}

func lessYear(a, b *entry) bool {
	ay, by := a.item.Year, b.item.Year
	if ay == nil || by == nil {
		if ay == nil && by == nil {
			return lessTitle(a, b)
		}
		return ay != nil
	}
	if *ay != *by {
		return *ay > *by
	}
	return lessTitle(a, b)
}

// lessIndex ordena por Index ascendente (nulos al final) y luego título.
func lessIndex(a, b *entry) bool {
	ai, bi := a.item.Index, b.item.Index
	if ai == nil || bi == nil {
		if ai == nil && bi == nil {
			return lessTitle(a, b)
		}
		return ai != nil
	}
	if *ai != *bi {
		return *ai < *bi
	}
	return lessTitle(a, b)
}

// sortByIndex ordena por Index ascendente (nulos al final) y luego título.
func sortByIndex(ids []string, byID map[string]*entry) {
	sort.Slice(ids, func(i, j int) bool {
		a, b := byID[ids[i]], byID[ids[j]]
		if a == nil || b == nil {
			if a == b {
				return ids[i] < ids[j]
			}
			return a != nil
		}
		return lessIndex(a, b)
	})
}

// Normalize pasa a minúsculas y quita los diacríticos indicados en el contrato.
func Normalize(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		r = unicode.ToLower(r)
		switch r {
		case 'á', 'à', 'â':
			r = 'a'
		case 'é', 'è', 'ê':
			r = 'e'
		case 'í', 'ì', 'î':
			r = 'i'
		case 'ó', 'ò', 'ô':
			r = 'o'
		case 'ú', 'ù', 'û', 'ü':
			r = 'u'
		case 'ñ':
			r = 'n'
		case 'ç':
			r = 'c'
		}
		b.WriteRune(r)
	}
	return b.String()
}

func copyInt64(p *int64) *int64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}
