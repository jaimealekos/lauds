package catalog_test

import (
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"lauds/common/catalog"
	"lauds/common/model"
)

func int64p(v int64) *int64        { return &v }
func timep(t time.Time) *time.Time { return &t }
func part(n int64) model.MediaPart { return model.MediaPart{SizeBytes: int64p(n)} }
func media(codec string, w, h int64, parts ...model.MediaPart) model.MediaVersion {
	return model.MediaVersion{
		VideoCodec: codec,
		Width:      int64p(w),
		Height:     int64p(h),
		Parts:      parts,
	}
}

func newSnapshot() *model.Snapshot {
	base := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	items := []model.Item{
		{
			ID:        "movie-1",
			LibraryID: "lib-movies",
			Kind:      model.KindMovie,
			Title:     "Canción",
			Year:      int64p(2001),
			AddedAt:   timep(base.Add(2 * time.Hour)),
			Images:    model.Images{Poster: "/poster/movie-1.jpg"},
			Media: []model.MediaVersion{
				media("h264", 1920, 1080, part(100), part(200)),
			},
		},
		{
			ID:        "movie-2",
			LibraryID: "lib-movies",
			Kind:      model.KindMovie,
			Title:     "Alpha",
			Year:      int64p(2010),
			AddedAt:   timep(base.Add(3 * time.Hour)),
			Media: []model.MediaVersion{
				media("hevc", 3840, 2160, part(900)),
			},
		},
		{
			ID:        "movie-3",
			LibraryID: "lib-movies",
			Kind:      model.KindMovie,
			Title:     "Zeta",
		},
		{
			ID:        "extra-1",
			LibraryID: "lib-movies",
			Kind:      model.KindExtra,
			ExtraOf:   []string{"movie-1"},
			Title:     "Tráiler",
			Media:     []model.MediaVersion{media("h264", 640, 360, part(50))},
		},
		{
			ID:        "show-1",
			LibraryID: "lib-shows",
			Kind:      model.KindShow,
			Title:     "Serie Palabra",
			Year:      int64p(2020),
		},
		{
			ID:        "season-2",
			LibraryID: "lib-shows",
			Kind:      model.KindSeason,
			ParentID:  "show-1",
			Title:     "Temporada 2",
			Index:     int64p(2),
		},
		{
			ID:        "season-1",
			LibraryID: "lib-shows",
			Kind:      model.KindSeason,
			ParentID:  "show-1",
			Title:     "Temporada 1",
			Index:     int64p(1),
		},
		{
			ID:        "ep-3",
			LibraryID: "lib-shows",
			Kind:      model.KindEpisode,
			ParentID:  "season-2",
			Title:     "Tercero",
			Index:     int64p(1),
			Media:     []model.MediaVersion{media("h264", 1280, 720, part(30))},
		},
		{
			ID:        "ep-2",
			LibraryID: "lib-shows",
			Kind:      model.KindEpisode,
			ParentID:  "season-1",
			Title:     "Segundo",
			Index:     int64p(2),
			Media:     []model.MediaVersion{media("h264", 1280, 720, part(20))},
		},
		{
			ID:        "ep-1",
			LibraryID: "lib-shows",
			Kind:      model.KindEpisode,
			ParentID:  "season-1",
			SortTitle: "Uno",
			Title:     "Primero",
			Index:     int64p(1),
			Media:     []model.MediaVersion{media("h264", 1280, 720, part(10))},
		},
	}
	return &model.Snapshot{
		Server: model.ServerPlex,
		ReadAt: base,
		Libraries: []model.Library{
			{ID: "lib-movies", Name: "Películas", Kind: model.LibraryMovies},
			{ID: "lib-shows", Name: "Series", Kind: model.LibraryShows},
		},
		Items: items,
		Collections: []model.Collection{
			{ID: "coll-1", LibraryID: "lib-movies", Title: "Colección", ItemIDs: []string{"movie-1"}},
		},
		Users:      []model.User{{ID: "user-1", Name: "Ana"}},
		UserStates: []model.UserState{{UserID: "user-1", ItemID: "movie-1", PlayCount: 2}},
		Report:     model.Report{Totals: map[string]int64{"items": int64(len(items))}},
	}
}

func newBigSnapshot(n int) *model.Snapshot {
	items := make([]model.Item, 0, n)
	for i := 0; i < n; i++ {
		items = append(items, model.Item{
			ID:        fmt.Sprintf("m-%03d", i),
			LibraryID: "lib-big",
			Kind:      model.KindMovie,
			Title:     fmt.Sprintf("Peli %03d", i),
		})
	}
	return &model.Snapshot{
		ReadAt:    time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC),
		Libraries: []model.Library{{ID: "lib-big", Name: "Grande"}},
		Items:     items,
	}
}

func newParentSnapshot() *model.Snapshot {
	return &model.Snapshot{
		ReadAt:    time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC),
		Libraries: []model.Library{{ID: "lib", Name: "Biblioteca"}},
		Items: []model.Item{
			{ID: "parent", LibraryID: "lib", Kind: model.KindShow, Title: "Padre"},
			{ID: "idx-10", LibraryID: "lib", Kind: model.KindSeason, ParentID: "parent", Title: "Temporada 2", Index: int64p(10)},
			{ID: "idx-2", LibraryID: "lib", Kind: model.KindSeason, ParentID: "parent", Title: "Temporada 10", Index: int64p(2)},
			{ID: "idx-2-b", LibraryID: "lib", Kind: model.KindSeason, ParentID: "parent", Title: "Temporada 1", Index: int64p(2)},
			{ID: "nil-z", LibraryID: "lib", Kind: model.KindSeason, ParentID: "parent", Title: "Zeta"},
			{ID: "nil-a", LibraryID: "lib", Kind: model.KindSeason, ParentID: "parent", Title: "Árbol"},
		},
	}
}

func newOrderSnapshot() *model.Snapshot {
	base := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	items := []model.Item{
		{ID: "new", LibraryID: "lib", Kind: model.KindMovie, Title: "Nuevo", AddedAt: timep(base.Add(4 * time.Hour)), Year: int64p(2021)},
		{ID: "tie-z", LibraryID: "lib", Kind: model.KindMovie, Title: "Alpha", AddedAt: timep(base.Add(2 * time.Hour)), Year: int64p(2020)},
		{ID: "tie-a", LibraryID: "lib", Kind: model.KindMovie, Title: "Beta", AddedAt: timep(base.Add(2 * time.Hour)), Year: int64p(2019)},
		{ID: "same-2", LibraryID: "lib", Kind: model.KindMovie, Title: "Igual", AddedAt: timep(base.Add(2 * time.Hour)), Year: int64p(2020)},
		{ID: "same-1", LibraryID: "lib", Kind: model.KindMovie, Title: "Igual", AddedAt: timep(base.Add(2 * time.Hour)), Year: int64p(2020)},
		{ID: "year-zero", LibraryID: "lib", Kind: model.KindMovie, Title: "Cero", AddedAt: timep(base.Add(1 * time.Hour)), Year: int64p(0)},
		{ID: "nil-z", LibraryID: "lib", Kind: model.KindMovie, Title: "Zeta", Year: nil},
		{ID: "nil-a", LibraryID: "lib", Kind: model.KindMovie, Title: "Árbol", Year: nil},
	}
	return &model.Snapshot{
		ReadAt:    base,
		Libraries: []model.Library{{ID: "lib", Name: "Biblioteca"}},
		Items:     items,
	}
}

func newCoherenceSnapshot(prefix string, count int, readAt time.Time) *model.Snapshot {
	items := make([]model.Item, 0, count)
	for i := 0; i < count; i++ {
		items = append(items, model.Item{
			ID:        fmt.Sprintf("%s-%d", prefix, i),
			LibraryID: "lib-" + prefix,
			Kind:      model.KindMovie,
			Title:     fmt.Sprintf("%s Película %d", prefix, i),
		})
	}
	return &model.Snapshot{
		ReadAt:    readAt,
		Libraries: []model.Library{{ID: "lib-" + prefix}},
		Items:     items,
	}
}

func TestBeforeReplace(t *testing.T) {
	c := catalog.New()
	if c.Loaded() {
		t.Error("Loaded debe ser false antes de Replace")
	}
	if libs := c.Libraries(); len(libs) != 0 {
		t.Errorf("Libraries = %d, quiero 0", len(libs))
	}
	if page := c.Search(catalog.Query{}); page.Total != 0 || len(page.Items) != 0 {
		t.Errorf("Search = %+v, quiero Total 0 y sin elementos", page)
	}
	if c.Snapshot() != nil {
		t.Error("Snapshot debe ser nil antes de Replace")
	}
	if !c.ReadAt().IsZero() {
		t.Errorf("ReadAt = %v, quiero cero", c.ReadAt())
	}
	if got := c.Report(); !reflect.DeepEqual(got, model.Report{}) {
		t.Errorf("Report = %+v, quiero vacío", got)
	}
	if _, ok := c.Item("movie-1"); ok {
		t.Error("Item debe devolver false antes de Replace")
	}
}

func TestLibrariesAndSnapshotInfo(t *testing.T) {
	snap := newSnapshot()
	c := catalog.New()
	c.Replace(snap)
	if !c.Loaded() {
		t.Error("Loaded debe ser true tras Replace")
	}
	if !c.ReadAt().Equal(snap.ReadAt) {
		t.Errorf("ReadAt = %v, quiero %v", c.ReadAt(), snap.ReadAt)
	}
	if c.Snapshot() != snap {
		t.Error("Snapshot debe devolver la lectura vigente")
	}
	if got := c.Report().Totals["items"]; got != 10 {
		t.Errorf("Report.Totals[items] = %d, quiero 10", got)
	}

	libs := c.Libraries()
	if len(libs) != 2 {
		t.Fatalf("Libraries = %d, quiero 2", len(libs))
	}
	if libs[0].Library.ID != "lib-movies" || libs[1].Library.ID != "lib-shows" {
		t.Errorf("orden de bibliotecas = %s, %s", libs[0].Library.ID, libs[1].Library.ID)
	}
	wantCounts := []map[string]int64{
		{"movie": 3, "extra": 1},
		{"show": 1, "season": 2, "episode": 3},
	}
	wantSizes := []int64{1250, 60}
	for i, lib := range libs {
		if !reflect.DeepEqual(lib.Counts, wantCounts[i]) {
			t.Errorf("Counts[%d] = %v, quiero %v", i, lib.Counts, wantCounts[i])
		}
		if lib.SizeBytes != wantSizes[i] {
			t.Errorf("SizeBytes[%d] = %d, quiero %d", i, lib.SizeBytes, wantSizes[i])
		}
	}

	libs[0].Counts["movie"] = 999
	libs[0].Counts["extra"] = 0
	libs[0].Counts["nuevo"] = 1
	again := c.Libraries()
	if !reflect.DeepEqual(again[0].Counts, wantCounts[0]) {
		t.Errorf("Libraries devolvió Counts compartido: %v, quiero %v", again[0].Counts, wantCounts[0])
	}
}

func TestSearchAccents(t *testing.T) {
	c := catalog.New()
	c.Replace(newSnapshot())
	for _, text := range []string{"cancion", "CANCIÓN"} {
		page := c.Search(catalog.Query{Text: text})
		if page.Total != 1 || len(page.Items) != 1 {
			t.Fatalf("Text %q: Total = %d, len = %d, quiero 1 y 1", text, page.Total, len(page.Items))
		}
		if page.Items[0].ID != "movie-1" {
			t.Errorf("Text %q: id = %s, quiero movie-1", text, page.Items[0].ID)
		}
	}
}

func TestSearchWords(t *testing.T) {
	c := catalog.New()
	c.Replace(newSnapshot())
	if page := c.Search(catalog.Query{Text: "serie palabra"}); page.Total != 6 {
		t.Errorf("Text serie palabra: Total = %d, quiero 6", page.Total)
	}
	if page := c.Search(catalog.Query{Text: "serie zzz"}); page.Total != 0 {
		t.Errorf("Text serie zzz: Total = %d, quiero 0", page.Total)
	}
	if page := c.Search(catalog.Query{Text: "serie prim"}); page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != "ep-1" {
		t.Errorf("Text serie prim: %+v, quiero solo ep-1", page)
	}
}

func TestSearchEpisodeShowTitle(t *testing.T) {
	c := catalog.New()
	c.Replace(newSnapshot())
	page := c.Search(catalog.Query{Kind: "episode", Text: "serie palabra"})
	if page.Total != 3 || len(page.Items) != 3 {
		t.Fatalf("Total = %d, len = %d, quiero 3 y 3", page.Total, len(page.Items))
	}
	for _, item := range page.Items {
		if item.ShowTitle != "Serie Palabra" {
			t.Errorf("%s: ShowTitle = %q, quiero Serie Palabra", item.ID, item.ShowTitle)
		}
	}
}

func TestSearchFilters(t *testing.T) {
	c := catalog.New()
	c.Replace(newSnapshot())
	page := c.Search(catalog.Query{LibraryID: "lib-movies", Kind: "movie"})
	if page.Total != 3 || len(page.Items) != 3 {
		t.Fatalf("Total = %d, len = %d, quiero 3 y 3", page.Total, len(page.Items))
	}
	for _, item := range page.Items {
		if item.LibraryID != "lib-movies" || item.Kind != model.KindMovie {
			t.Errorf("elemento inesperado: %+v", item)
		}
	}
	empty := c.Search(catalog.Query{LibraryID: "lib-movies", Kind: "nope"})
	if empty.Total != 0 || len(empty.Items) != 0 {
		t.Errorf("Kind nope: %+v, quiero vacío", empty)
	}
}

func TestPagination(t *testing.T) {
	c := catalog.New()
	c.Replace(newSnapshot())
	page := c.Search(catalog.Query{LibraryID: "lib-movies", Kind: "movie", Sort: "title", Limit: 2, Offset: 2})
	if page.Total != 3 || len(page.Items) != 1 {
		t.Fatalf("Total = %d, len = %d, quiero 3 y 1", page.Total, len(page.Items))
	}
	if page.Items[0].ID != "movie-3" {
		t.Errorf("último elemento = %s, quiero movie-3", page.Items[0].ID)
	}

	all := c.Search(catalog.Query{LibraryID: "lib-movies", Kind: "movie", Limit: 0})
	if all.Total != 3 || len(all.Items) != 3 {
		t.Errorf("Limit 0: Total = %d, len = %d, quiero 3 y 3", all.Total, len(all.Items))
	}
	if all.Items[0].ID != "movie-2" || all.Items[1].ID != "movie-1" || all.Items[2].ID != "movie-3" {
		t.Errorf("orden por título inesperado: %v", ids(all.Items))
	}

	negOffset := c.Search(catalog.Query{LibraryID: "lib-movies", Kind: "movie", Offset: -5, Limit: 1})
	if negOffset.Total != 3 || len(negOffset.Items) != 1 || negOffset.Items[0].ID != "movie-2" {
		t.Errorf("Offset negativo: %+v", negOffset)
	}
}

func TestLimitClamp(t *testing.T) {
	c := catalog.New()
	c.Replace(newBigSnapshot(600))
	if page := c.Search(catalog.Query{Limit: 0}); page.Total != 600 || len(page.Items) != 50 {
		t.Errorf("Limit 0: Total = %d, len = %d, quiero 600 y 50", page.Total, len(page.Items))
	}
	if page := c.Search(catalog.Query{Limit: 1000}); page.Total != 600 || len(page.Items) != 500 {
		t.Errorf("Limit 1000: Total = %d, len = %d, quiero 600 y 500", page.Total, len(page.Items))
	}
}

func TestSortSize(t *testing.T) {
	c := catalog.New()
	c.Replace(newSnapshot())
	page := c.Search(catalog.Query{LibraryID: "lib-movies", Kind: "movie", Sort: "size"})
	if page.Total != 3 || len(page.Items) != 3 {
		t.Fatalf("Total = %d, len = %d, quiero 3 y 3", page.Total, len(page.Items))
	}
	want := []string{"movie-2", "movie-1", "movie-3"}
	for i, id := range want {
		if page.Items[i].ID != id {
			t.Errorf("posición %d = %s, quiero %s", i, page.Items[i].ID, id)
		}
	}
	if page.Items[2].SizeBytes != 0 {
		t.Errorf("elemento sin tamaño = %d, quiero 0", page.Items[2].SizeBytes)
	}
}

func TestItemShowAndEpisode(t *testing.T) {
	c := catalog.New()
	c.Replace(newSnapshot())

	show, ok := c.Item("show-1")
	if !ok {
		t.Fatal("Item(show-1) devolvió false")
	}
	if len(show.Children) != 2 {
		t.Fatalf("Children = %d, quiero 2", len(show.Children))
	}
	if show.Children[0].ID != "season-1" || show.Children[1].ID != "season-2" {
		t.Errorf("Children = %s, %s; quiero season-1, season-2", show.Children[0].ID, show.Children[1].ID)
	}

	ep, ok := c.Item("ep-1")
	if !ok {
		t.Fatal("Item(ep-1) devolvió false")
	}
	if ep.Parent == nil || ep.Parent.ID != "season-1" {
		t.Errorf("Parent = %+v, quiero season-1", ep.Parent)
	}
}

func TestItemMovieRelations(t *testing.T) {
	c := catalog.New()
	c.Replace(newSnapshot())
	movie, ok := c.Item("movie-1")
	if !ok {
		t.Fatal("Item(movie-1) devolvió false")
	}
	if movie.Parent != nil {
		t.Errorf("Parent = %+v, quiero nil", movie.Parent)
	}
	if len(movie.Extras) != 1 || movie.Extras[0].ID != "extra-1" {
		t.Errorf("Extras = %+v, quiero solo extra-1", movie.Extras)
	}
	if len(movie.Collections) != 1 || movie.Collections[0].ID != "coll-1" {
		t.Errorf("Collections = %+v, quiero solo coll-1", movie.Collections)
	}
	if len(movie.States) != 1 || movie.States[0].UserID != "user-1" {
		t.Errorf("States = %+v, quiero solo user-1", movie.States)
	}
}

func TestItemMissing(t *testing.T) {
	c := catalog.New()
	c.Replace(newSnapshot())
	if _, ok := c.Item("no-existe"); ok {
		t.Error("Item(no-existe) debe devolver false")
	}
}

func TestSearchParentDefaultOrder(t *testing.T) {
	c := catalog.New()
	c.Replace(newParentSnapshot())
	page := c.Search(catalog.Query{ParentID: "parent"})
	want := []string{"idx-2-b", "idx-2", "idx-10", "nil-a", "nil-z"}
	if page.Total != len(want) {
		t.Fatalf("Total = %d, quiero %d", page.Total, len(want))
	}
	got := ids(page.Items)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("orden con ParentID = %v, quiero %v", got, want)
	}

	byTitle := c.Search(catalog.Query{ParentID: "parent", Sort: "title"})
	wantTitle := []string{"nil-a", "idx-2-b", "idx-2", "idx-10", "nil-z"}
	if gotTitle := ids(byTitle.Items); !reflect.DeepEqual(gotTitle, wantTitle) {
		t.Errorf("orden con Sort title = %v, quiero %v", gotTitle, wantTitle)
	}

	parent, ok := c.Item("parent")
	if !ok {
		t.Fatal("Item(parent) devolvió false")
	}
	if gotChildren := ids(parent.Children); !reflect.DeepEqual(gotChildren, want) {
		t.Errorf("Children = %v, quiero %v", gotChildren, want)
	}
}

func TestSortAdded(t *testing.T) {
	c := catalog.New()
	c.Replace(newOrderSnapshot())
	page := c.Search(catalog.Query{Sort: "added", Limit: 100})
	want := []string{"new", "tie-z", "tie-a", "same-1", "same-2", "year-zero", "nil-a", "nil-z"}
	if got := ids(page.Items); !reflect.DeepEqual(got, want) {
		t.Errorf("orden added = %v, quiero %v", got, want)
	}
}

func TestSortYear(t *testing.T) {
	c := catalog.New()
	c.Replace(newOrderSnapshot())
	page := c.Search(catalog.Query{Sort: "year", Limit: 100})
	want := []string{"new", "tie-z", "same-1", "same-2", "tie-a", "year-zero", "nil-a", "nil-z"}
	if got := ids(page.Items); !reflect.DeepEqual(got, want) {
		t.Errorf("orden year = %v, quiero %v", got, want)
	}
}

func TestDuplicateIDsFirstWins(t *testing.T) {
	c := catalog.New()
	c.Replace(&model.Snapshot{
		ReadAt:    time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC),
		Libraries: []model.Library{{ID: "lib"}},
		Items: []model.Item{
			{ID: "dup", LibraryID: "lib", Kind: model.KindMovie, Title: "Primero"},
			{ID: "dup", LibraryID: "lib", Kind: model.KindMovie, Title: "Segundo"},
			{ID: "other", LibraryID: "lib", Kind: model.KindMovie, Title: "Otro"},
		},
	})
	detail, ok := c.Item("dup")
	if !ok || detail.Item.Title != "Primero" {
		t.Errorf("Item(dup) = %q, %v; quiero Primero", detail.Item.Title, ok)
	}
	if page := c.Search(catalog.Query{Text: "primero"}); page.Total != 1 || len(page.Items) != 1 {
		t.Errorf("búsqueda del primero: %+v", page)
	}
	if page := c.Search(catalog.Query{Text: "segundo"}); page.Total != 0 {
		t.Errorf("el duplicado debe desaparecer: Total = %d", page.Total)
	}
	if page := c.Search(catalog.Query{}); page.Total != 2 {
		t.Errorf("Total = %d, quiero 2 elementos únicos", page.Total)
	}
}

func TestConcurrentReplace(t *testing.T) {
	readAtA := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	readAtB := readAtA.Add(time.Hour)
	snapA := newCoherenceSnapshot("A", 3, readAtA)
	snapB := newCoherenceSnapshot("B", 5, readAtB)
	const totalA, totalB = 3, 5

	c := catalog.New()
	c.Replace(snapA)

	genOf := func(rt time.Time) string {
		switch {
		case rt.Equal(readAtA):
			return "A"
		case rt.Equal(readAtB):
			return "B"
		}
		return ""
	}
	check := func() {
		before := c.ReadAt()
		page := c.Search(catalog.Query{Kind: "movie", Limit: 500})
		after := c.ReadAt()

		gen := ""
		total := 0
		switch page.Total {
		case totalA:
			gen, total = "A", totalA
		case totalB:
			gen, total = "B", totalB
		default:
			t.Errorf("Total = %d, quiero %d o %d", page.Total, totalA, totalB)
			return
		}
		if len(page.Items) != total {
			t.Errorf("lote %s: len = %d, quiero %d", gen, len(page.Items), total)
			return
		}
		for _, item := range page.Items {
			if !strings.HasPrefix(item.ID, gen+"-") {
				t.Errorf("lote %s con elemento de otro lote: %s", gen, item.ID)
				return
			}
		}
		bg, ag := genOf(before), genOf(after)
		if bg == "" || ag == "" {
			t.Errorf("ReadAt inesperado: before=%v after=%v", before, after)
			return
		}
		if before.Equal(after) && bg != gen {
			t.Errorf("Total del lote %s con ReadAt del lote %s", gen, bg)
		}
		if gen != bg && gen != ag {
			t.Errorf("página del lote %s con ReadAt observado %s/%s", gen, bg, ag)
		}
	}

	const rounds = 100
	for r := 0; r < rounds; r++ {
		start := make(chan struct{})
		var wg sync.WaitGroup
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				for j := 0; j < 10; j++ {
					check()
				}
			}()
		}
		close(start)
		if r%2 == 0 {
			c.Replace(snapB)
		} else {
			c.Replace(snapA)
		}
		wg.Wait()
	}
}

func ids(items []catalog.ItemSummary) []string {
	out := make([]string, len(items))
	for i, item := range items {
		out[i] = item.ID
	}
	return out
}
