package stats_test

import (
	"fmt"
	"testing"
	"time"

	"lauds/common/model"
	"lauds/modules/vigilia/stats"
)

func TestPerformanceSectionsUnder200ms(t *testing.T) {
	loc := madrid(t)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, loc)
	const (
		movies   = 14000
		shows    = 500
		episodes = 4000
		videos   = 1000
		plays    = 3000
	)
	items := make([]model.Item, 0, movies+shows+shows+episodes+videos)
	for i := 0; i < movies; i++ {
		m := movieItem(fmt.Sprintf("plex:item:m%05d", i), fmt.Sprintf("Peli %05d", i),
			"lib-movies", 1960+i%65, 70+i%70)
		m.AddedAt = timep(now.AddDate(0, 0, -((i * 17) % 1400)))
		m.Genres = []string{fmt.Sprintf("G%d", i%12), "Drama"}
		m.Countries = []string{fmt.Sprintf("P%d", i%20)}
		m.Studios = []string{fmt.Sprintf("E%d", i%30)}
		m.AudienceRating = float64p(float64(5+(i%50)) / 10)
		m.People = []model.Person{
			{Name: fmt.Sprintf("Dir %03d", i%200), Role: model.RoleDirector, Order: 1},
			{Name: fmt.Sprintf("Act %03d", i%500), Role: model.RoleActor, Order: 1},
			{Name: fmt.Sprintf("Act %03d", (i+1)%500), Role: model.RoleActor, Order: 2},
		}
		setMediaSize(&m, int64(1000000+i))
		items = append(items, m)
	}
	episodeIDs := make([]string, 0, episodes)
	episodeTitles := make([]string, 0, episodes)
	for s := 0; s < shows; s++ {
		show := showItem(fmt.Sprintf("plex:item:s%04d", s), fmt.Sprintf("Serie %03d", s), "lib-shows", 1990+s%30)
		show.Genres = []string{"Drama", fmt.Sprintf("G%d", s%12)}
		show.Countries = []string{fmt.Sprintf("P%d", s%20)}
		show.Studios = []string{fmt.Sprintf("E%d", s%30)}
		show.People = []model.Person{
			{Name: fmt.Sprintf("Dir %03d", s%200), Role: model.RoleDirector, Order: 1},
			{Name: fmt.Sprintf("Act %03d", s%500), Role: model.RoleActor, Order: 1},
		}
		season := seasonItem(fmt.Sprintf("plex:item:se%04d", s), show.ID, "T1", "lib-shows", 1)
		items = append(items, show, season)
		for e := 0; e < episodes/shows; e++ {
			ep := episodeItem(fmt.Sprintf("plex:item:ep%05d", s*(episodes/shows)+e), season.ID,
				fmt.Sprintf("Capítulo %d", e+1), "lib-shows", e+1, 30+e%20)
			episodeIDs = append(episodeIDs, ep.ID)
			episodeTitles = append(episodeTitles, ep.Title)
			items = append(items, ep)
		}
	}
	for v := 0; v < videos; v++ {
		video := videoItem(fmt.Sprintf("plex:item:v%04d", v), fmt.Sprintf("Vídeo %04d", v), "lib-videos", 5+v%50)
		video.AddedAt = timep(now.AddDate(0, 0, -v))
		setMediaSize(&video, int64(500000+v))
		items = append(items, video)
	}
	if len(items) != 20000 {
		t.Fatalf("elementos del banco = %d; se esperaban 20000", len(items))
	}
	history := make([]model.HistoryEntry, 0, plays)
	for i := 0; i < plays; i++ {
		at := now.Add(-time.Duration(i+1) * time.Hour)
		user := fmt.Sprintf("plex:user:%d", i%4+1)
		var entry model.HistoryEntry
		if i%5 == 0 {
			idx := i % len(episodeIDs)
			entry = historyAt(user, episodeIDs[idx], model.KindEpisode, episodeTitles[idx], at)
		} else {
			idx := i % movies
			entry = model.HistoryEntry{
				UserID: user, ItemID: fmt.Sprintf("plex:item:m%05d", idx),
				Kind: model.KindMovie, Title: fmt.Sprintf("Peli %05d", idx), ViewedAt: timep(at),
			}
		}
		entry.Details = map[string]string{"device": fmt.Sprintf("Dev %d", i%7)}
		history = append(history, entry)
	}
	snap := &model.Snapshot{
		ReadAt: now,
		Libraries: []model.Library{
			{ID: "lib-movies", Name: "Películas", Kind: model.LibraryMovies},
			{ID: "lib-shows", Name: "Series", Kind: model.LibraryShows},
			{ID: "lib-videos", Name: "Vídeos", Kind: model.LibraryVideos},
		},
		Items: items,
		Users: []model.User{
			{ID: "plex:user:1", Name: "Uno"},
			{ID: "plex:user:2", Name: "Dos"},
			{ID: "plex:user:3", Name: "Tres"},
			{ID: "plex:user:4", Name: "Cuatro"},
		},
		History: history,
	}
	startBuild := time.Now()
	d := stats.New(snap, loc)
	t.Logf("New: %s", time.Since(startBuild))
	measure := func(name string, fn func() error) {
		t.Helper()
		start := time.Now()
		err := fn()
		elapsed := time.Since(start)
		t.Logf("%s: %s", name, elapsed)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if elapsed > 200*time.Millisecond {
			t.Errorf("%s tardó %s; el tope es 200 ms", name, elapsed)
		}
	}
	f := stats.Filter{Period: "365d"}
	measure("Status", func() error {
		d.Status()
		return nil
	})
	measure("Summary", func() error { _, err := d.Summary(f, now); return err })
	measure("Detail", func() error { _, err := d.Detail(f, "month_current", 0, now); return err })
	measure("Plays", func() error { _, err := d.Plays(f, "month_current", 0, 200, 0, now); return err })
	measure("Tops", func() error { _, err := d.Tops(f, "movies", 25, now); return err })
	measure("Rhythms", func() error { _, err := d.Rhythms(f, now); return err })
	measure("Sessions", func() error { _, err := d.Sessions(f, now); return err })
	measure("Findings", func() error { _, err := d.Findings(f, now); return err })
	measure("Library", func() error { _, err := d.Library(stats.Filter{}, now); return err })
	measure("Ideas", func() error { _, err := d.Ideas(stats.Filter{}, now); return err })
	measure("Year", func() error { _, err := d.Year(f, 2026, now); return err })
	measure("Person", func() error {
		_, _, err := d.Person(stats.Filter{}, "Dir 000", now)
		return err
	})
}
