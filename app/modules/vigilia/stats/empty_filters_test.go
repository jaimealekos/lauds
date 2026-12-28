package stats_test

import (
	"sync"
	"testing"
	"time"

	"lauds/common/model"
	"lauds/modules/vigilia/stats"
)

func TestEmptyCatalogAllSections(t *testing.T) {
	loc := madrid(t)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, loc)
	d := stats.New(&model.Snapshot{}, loc)
	status := d.Status()
	if status.Owner != "plex:user:1" || status.Bulk != 0 || status.FirstAt != 0 {
		t.Fatalf("status vacío = %+v", status)
	}
	assertNoNilOrNonFinite(t, status)

	summary, err := d.Summary(stats.Filter{}, now)
	if err != nil {
		t.Fatalf("Summary: %v", err)
	}
	if summary.Plays != 0 || summary.Hours != 0 || summary.PlaysPrevious == nil || *summary.PlaysPrevious != 0 {
		t.Fatalf("summary vacío = %+v", summary)
	}
	assertNoNilOrNonFinite(t, summary)

	detail, err := d.Detail(stats.Filter{}, "month_current", 0, now)
	if err != nil {
		t.Fatalf("Detail: %v", err)
	}
	if detail.Plays != 0 || len(detail.ByDay) != 15 || len(detail.TopMovies) != 0 {
		t.Fatalf("detail vacío = %+v", detail)
	}
	assertNoNilOrNonFinite(t, detail)

	page, err := d.Plays(stats.Filter{}, "month_current", 0, 200, 0, now)
	if err != nil || page.Total != 0 || len(page.Rows) != 0 {
		t.Fatalf("plays vacío = %+v, %v", page, err)
	}
	assertNoNilOrNonFinite(t, page)

	for _, dim := range []string{"movies", "series", "directors", "actors", "writers", "genres", "countries", "studios", "decades"} {
		rows, err := d.Tops(stats.Filter{}, dim, 25, now)
		if err != nil || len(rows) != 0 || rows == nil {
			t.Fatalf("tops %s vacío = %#v, %v", dim, rows, err)
		}
		assertNoNilOrNonFinite(t, rows)
	}
	rhythms, err := d.Rhythms(stats.Filter{}, now)
	if err != nil || len(rhythms.Slots) != 4 || len(rhythms.Calendar) != 0 || len(rhythms.Devices) != 0 {
		t.Fatalf("rhythms vacío = %+v, %v", rhythms, err)
	}
	assertNoNilOrNonFinite(t, rhythms)
	sessions, err := d.Sessions(stats.Filter{}, now)
	if err != nil || sessions.Count != 0 || len(sessions.Thread) != 0 || len(sessions.Marathons) != 0 {
		t.Fatalf("sessions vacío = %+v, %v", sessions, err)
	}
	assertNoNilOrNonFinite(t, sessions)
	findings, err := d.Findings(stats.Filter{}, now)
	if err != nil || len(findings.Wait.Buckets) != 6 || len(findings.Twins) != 0 {
		t.Fatalf("findings vacío = %+v, %v", findings, err)
	}
	assertNoNilOrNonFinite(t, findings)
	library, err := d.Library(stats.Filter{}, now)
	if err != nil || library.YearsLeft != nil || len(library.Debt) != 24 {
		t.Fatalf("library vacío = %+v, %v", library, err)
	}
	assertNoNilOrNonFinite(t, library)
	ideas, err := d.Ideas(stats.Filter{}, now)
	if err != nil || len(ideas) != 0 || ideas == nil {
		t.Fatalf("ideas vacío = %#v, %v", ideas, err)
	}
	assertNoNilOrNonFinite(t, ideas)
	year, err := d.Year(stats.Filter{}, 2026, now)
	if err != nil || year.Plays != 0 || year.First != nil || year.Longest != nil || year.Oldest != nil {
		t.Fatalf("year vacío = %+v, %v", year, err)
	}
	assertNoNilOrNonFinite(t, year)
	if _, found, err := d.Person(stats.Filter{}, "Nadie", now); err != nil || found {
		t.Fatalf("person vacío = found %v, err %v", found, err)
	}
}

func TestFiltersByAccountAndLibrary(t *testing.T) {
	loc := madrid(t)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, loc)
	m1 := movieItem("plex:item:m1", "Uno", "lib1", 2000, 60)
	m2 := movieItem("plex:item:m2", "Dos", "lib2", 2001, 90)
	snap := &model.Snapshot{
		Libraries: []model.Library{
			{ID: "lib1", Name: "Películas 1", Kind: model.LibraryMovies},
			{ID: "lib2", Name: "Películas 2", Kind: model.LibraryMovies},
		},
		Items: []model.Item{m1, m2},
		Users: []model.User{
			{ID: "plex:user:1", Name: "Ana"},
			{ID: "plex:user:2", Name: "Ana"},
		},
		History: []model.HistoryEntry{
			historyAt("plex:user:1", m1.ID, model.KindMovie, m1.Title, now.Add(-1*time.Hour)),
			historyAt("plex:user:2", m1.ID, model.KindMovie, m1.Title, now.Add(-2*time.Hour)),
			historyAt("plex:user:2", m2.ID, model.KindMovie, m2.Title, now.Add(-3*time.Hour)),
		},
	}
	d := stats.New(snap, loc)
	f := stats.Filter{Period: "7d", AccountID: "plex:user:2", LibraryID: "lib2"}
	summary, err := d.Summary(f, now)
	if err != nil || summary.Plays != 1 || summary.Hours != 1.5 || summary.Movies != 1 {
		t.Fatalf("summary filtrado = %+v, %v", summary, err)
	}
	top, err := d.Tops(f, "movies", 10, now)
	if err != nil || len(top) != 1 || top[0].ID != m2.ID || top[0].Plays != 1 {
		t.Fatalf("tops filtrado = %+v, %v", top, err)
	}
	page, err := d.Plays(f, "month_current", 0, 10, 0, now)
	if err != nil || page.Total != 1 || len(page.Rows) != 1 || page.Rows[0].Ref.ID != m2.ID ||
		page.Rows[0].Account != "plex:user:2" {
		t.Fatalf("plays filtrado = %+v, %v", page, err)
	}
	detail, err := d.Detail(f, "month_current", 0, now)
	if err != nil || detail.Plays != 1 || detail.Hours != 1.5 {
		t.Fatalf("detail filtrado = %+v, %v", detail, err)
	}
	rhythms, err := d.Rhythms(f, now)
	if err != nil || rhythms.Clock[now.Add(-3*time.Hour).Hour()] != 1 {
		t.Fatalf("rhythms filtrado = %+v, %v", rhythms, err)
	}
	sessions, err := d.Sessions(f, now)
	if err != nil || sessions.Count != 1 {
		t.Fatalf("sessions filtrado = %+v, %v", sessions, err)
	}
	year, err := d.Year(f, 2026, now)
	if err != nil || year.Plays != 1 || year.Movies != 1 {
		t.Fatalf("year filtrado = %+v, %v", year, err)
	}
	library, err := d.Library(stats.Filter{LibraryID: "lib2", AccountID: "plex:user:2"}, now)
	if err != nil || library.Coverage.Movies != (stats.CountPair{Seen: 1, Total: 1}) ||
		library.PendingHours != 0 || library.TotalBytes != 0 {
		t.Fatalf("library filtrado = %+v, %v", library, err)
	}
	libraryOther, err := d.Library(stats.Filter{LibraryID: "lib2", AccountID: "plex:user:1"}, now)
	if err != nil || libraryOther.Coverage.Movies != (stats.CountPair{Seen: 0, Total: 1}) ||
		libraryOther.PendingHours != 1.5 {
		t.Fatalf("library de otra cuenta = %+v, %v", libraryOther, err)
	}
	summaryLib1, err := d.Summary(stats.Filter{Period: "7d", LibraryID: "lib1"}, now)
	if err != nil || summaryLib1.Plays != 2 {
		t.Fatalf("summary sin cuenta y lib1 = %+v, %v", summaryLib1, err)
	}
	summaryAcc1, err := d.Summary(stats.Filter{Period: "7d", AccountID: "plex:user:1"}, now)
	if err != nil || summaryAcc1.Plays != 1 {
		t.Fatalf("summary de la cuenta 1 = %+v, %v", summaryAcc1, err)
	}
}

func TestDatasetConcurrentReads(t *testing.T) {
	loc := madrid(t)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, loc)
	m := movieItem("plex:item:m1", "Peli", "lib-movies", 2000, 60)
	snap := &model.Snapshot{
		Libraries: []model.Library{{ID: "lib-movies", Name: "Películas", Kind: model.LibraryMovies}},
		Items:     []model.Item{m},
		History:   []model.HistoryEntry{historyAt("plex:user:1", m.ID, model.KindMovie, m.Title, now.Add(-time.Hour))},
	}
	d := stats.New(snap, loc)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = d.Status()
			_, _ = d.Summary(stats.Filter{}, now)
			_, _ = d.Detail(stats.Filter{}, "month_current", 0, now)
			_, _ = d.Plays(stats.Filter{}, "month_current", 0, 50, 0, now)
			_, _ = d.Tops(stats.Filter{}, "movies", 10, now)
			_, _ = d.Rhythms(stats.Filter{}, now)
			_, _ = d.Sessions(stats.Filter{}, now)
			_, _ = d.Findings(stats.Filter{}, now)
			_, _ = d.Library(stats.Filter{}, now)
			_, _ = d.Ideas(stats.Filter{}, now)
			_, _ = d.Year(stats.Filter{}, 2026, now)
			_, _, _ = d.Person(stats.Filter{}, "Dir", now)
		}()
	}
	wg.Wait()
}
