package stats_test

import (
	"testing"
	"time"

	"lauds/common/model"
	"lauds/modules/vigilia/stats"
)

func TestDetailRepeatedDevicesAndClock(t *testing.T) {
	loc := madrid(t)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, loc)
	m := movieItem("plex:item:m1", "Peli", "lib-movies", 2000, 120)
	m.People = []model.Person{{Name: "Dir", Role: model.RoleDirector, Order: 1}}
	show := showItem("plex:item:s1", "Serie", "lib-shows", 2010)
	show.People = []model.Person{{Name: "Dir Serie", Role: model.RoleDirector, Order: 1}}
	season := seasonItem("plex:item:se1", show.ID, "T1", "lib-shows", 1)
	ep := episodeItem("plex:item:ep1", season.ID, "Cap", "lib-shows", 1, 30)
	snap := &model.Snapshot{
		Libraries: []model.Library{
			{ID: "lib-movies", Name: "Películas", Kind: model.LibraryMovies},
			{ID: "lib-shows", Name: "Series", Kind: model.LibraryShows},
		},
		Items: []model.Item{m, show, season, ep},
		History: []model.HistoryEntry{
			{
				UserID: "plex:user:1", ItemID: m.ID, Kind: model.KindMovie, Title: m.Title,
				ViewedAt: timep(time.Date(2026, 6, 15, 9, 0, 0, 0, loc)),
				Details:  map[string]string{"device": "Salón", "device_id": "5"},
			},
			{
				UserID: "plex:user:1", ItemID: m.ID, Kind: model.KindMovie, Title: m.Title,
				ViewedAt: timep(time.Date(2026, 6, 15, 8, 0, 0, 0, loc)),
				Details:  map[string]string{"device_id": "5"},
			},
			{
				UserID: "plex:user:2", ItemID: m.ID, Kind: model.KindMovie, Title: m.Title,
				ViewedAt: timep(time.Date(2026, 6, 14, 20, 0, 0, 0, loc)),
				Details:  map[string]string{"device": "Cocina", "device_id": "6"},
			},
			{
				UserID: "plex:user:1", ItemID: ep.ID, Kind: model.KindEpisode, Title: ep.Title,
				ViewedAt: timep(time.Date(2026, 6, 14, 21, 0, 0, 0, loc)),
				Details:  map[string]string{"device": "Salón"},
			},
			{
				UserID: "plex:user:1", ItemID: ep.ID, Kind: model.KindEpisode, Title: ep.Title,
				ViewedAt: timep(time.Date(2026, 6, 13, 21, 0, 0, 0, loc)),
				Details:  map[string]string{"device": ""},
			},
		},
	}
	d := stats.New(snap, loc)
	got, err := d.Detail(stats.Filter{}, "month_current", 0, now)
	if err != nil {
		t.Fatalf("Detail: %v", err)
	}
	if got.Plays != 5 || got.Movies != 1 || got.Series != 1 || got.ActiveDays != 3 || got.Hours != 7 {
		t.Fatalf("detail = %+v", got)
	}
	if got.Clock[8] != 1 || got.Clock[9] != 1 || got.Clock[20] != 1 || got.Clock[21] != 2 {
		t.Fatalf("clock = %v", got.Clock)
	}
	if len(got.ByDay) != 15 || got.ByDay[0].Day != "2026-06-01" || got.ByDay[14].Day != "2026-06-15" {
		t.Fatalf("by_day = %+v", got.ByDay)
	}
	if got.ByDay[13].Day != "2026-06-14" || got.ByDay[13].Plays != 2 || got.ByDay[13].Hours != 2.5 {
		t.Fatalf("by_day del 14 = %+v", got.ByDay[13])
	}
	if len(got.TopMovies) != 1 || got.TopMovies[0].ID != m.ID || got.TopMovies[0].Plays != 3 ||
		got.TopMovies[0].Minutes != 360 || len(got.TopSeries) != 1 || got.TopSeries[0].ID != show.ID ||
		got.TopSeries[0].Plays != 2 || len(got.TopDirectors) != 2 {
		t.Fatalf("tops del detalle = %+v / %+v / %+v", got.TopMovies, got.TopSeries, got.TopDirectors)
	}
	if len(got.Repeated) != 2 || got.Repeated[0].Ref.ID != m.ID || got.Repeated[0].Plays != 3 ||
		got.Repeated[1].Ref.ID != ep.ID || got.Repeated[1].Plays != 2 {
		t.Fatalf("repeated = %+v", got.Repeated)
	}
	if len(got.Devices) != 3 || got.Devices[0].Key != "Salón" || got.Devices[0].Plays != 2 ||
		got.Devices[0].Hours != 2.5 || got.Devices[1].Key != "5" || got.Devices[2].Key != "Cocina" {
		t.Fatalf("devices = %+v", got.Devices)
	}
	page, err := d.Plays(stats.Filter{}, "month_current", 0, 2, 1, now)
	if err != nil {
		t.Fatalf("Plays: %v", err)
	}
	if page.Total != 5 || len(page.Rows) != 2 || page.Rows[0].At != time.Date(2026, 6, 15, 8, 0, 0, 0, loc).Unix() ||
		page.Rows[0].Device != "5" || page.Rows[0].Account != "plex:user:1" || page.Rows[0].Minutes != 120 {
		t.Fatalf("página de plays = %+v", page)
	}
	onlyShows, err := d.Detail(stats.Filter{LibraryID: "lib-shows"}, "month_current", 0, now)
	if err != nil || onlyShows.Plays != 2 {
		t.Fatalf("detail por biblioteca = %+v, %v; se esperaban 2", onlyShows, err)
	}
	assertNoNilOrNonFinite(t, got)
	assertNoNilOrNonFinite(t, page)
}

func TestTopsDimensionsTiesAndActorsOrder(t *testing.T) {
	loc := madrid(t)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, loc)
	actors := make([]model.Person, 0, 11)
	for i := 11; i >= 1; i-- {
		actors = append(actors, model.Person{Name: nameWithNumber(i), Role: model.RoleActor, Order: int64(i)})
	}
	m1 := movieItem("plex:item:m1", "Alfa", "lib-movies", 1999, 120)
	m1.Genres = []string{"Accion", "Drama"}
	m1.Countries = []string{"España"}
	m1.Studios = []string{"Estudio 1"}
	m1.People = append([]model.Person{{Name: "Dir A", Role: model.RoleDirector, Order: 1}}, actors...)
	m3 := movieItem("plex:item:m3", "Alfa", "lib-movies", 2010, 120)
	m3.Genres = []string{"Accion"}
	m3.People = []model.Person{{Name: "Dir A", Role: model.RoleDirector, Order: 1}, {Name: "Actor A01", Role: model.RoleActor, Order: 1}}
	m2 := movieItem("plex:item:m2", "Beta", "lib-movies", 2005, 120)
	m2.Genres = []string{"Drama"}
	m2.People = []model.Person{{Name: "Dir A", Role: model.RoleDirector, Order: 1}, {Name: "Actor A01", Role: model.RoleActor, Order: 1}}
	show := showItem("plex:item:s1", "Serie", "lib-shows", 2010)
	show.Genres = []string{"Drama"}
	show.Countries = []string{"España"}
	show.Studios = []string{"Estudio 1"}
	show.People = []model.Person{
		{Name: "Dir B", Role: model.RoleDirector, Order: 1},
		{Name: "Actor A01", Role: model.RoleActor, Order: 1},
	}
	season := seasonItem("plex:item:se1", show.ID, "T1", "lib-shows", 1)
	ep1 := episodeItem("plex:item:ep1", season.ID, "Cap 1", "lib-shows", 1, 60)
	ep2 := episodeItem("plex:item:ep2", season.ID, "Cap 2", "lib-shows", 2, 60)
	snap := &model.Snapshot{
		Libraries: []model.Library{
			{ID: "lib-movies", Name: "Películas", Kind: model.LibraryMovies},
			{ID: "lib-shows", Name: "Series", Kind: model.LibraryShows},
		},
		Items: []model.Item{m1, m2, m3, show, season, ep1, ep2},
		History: []model.HistoryEntry{
			historyAt("plex:user:1", m1.ID, model.KindMovie, m1.Title, time.Date(2026, 6, 10, 10, 0, 0, 0, loc)),
			historyAt("plex:user:1", m2.ID, model.KindMovie, m2.Title, time.Date(2026, 6, 11, 10, 0, 0, 0, loc)),
			historyAt("plex:user:1", m3.ID, model.KindMovie, m3.Title, time.Date(2026, 6, 12, 10, 0, 0, 0, loc)),
			historyAt("plex:user:1", ep1.ID, model.KindEpisode, ep1.Title, time.Date(2026, 6, 13, 10, 0, 0, 0, loc)),
			historyAt("plex:user:1", ep2.ID, model.KindEpisode, ep2.Title, time.Date(2026, 6, 14, 10, 0, 0, 0, loc)),
		},
	}
	d := stats.New(snap, loc)
	movies, err := d.Tops(stats.Filter{Period: "30d"}, "movies", 10, now)
	if err != nil {
		t.Fatalf("Tops movies: %v", err)
	}
	if len(movies) != 3 || movies[0].ID != m1.ID || movies[0].Key != "Alfa" ||
		movies[1].ID != m3.ID || movies[1].Key != "Alfa" || movies[2].ID != m2.ID ||
		movies[0].Plays != 1 || movies[0].Minutes != 120 {
		t.Fatalf("tops movies = %+v; el empate va por nombre y luego id", movies)
	}
	series, err := d.Tops(stats.Filter{Period: "30d"}, "series", 10, now)
	if err != nil {
		t.Fatalf("Tops series: %v", err)
	}
	if len(series) != 1 || series[0].Key != "Serie" || series[0].ID != show.ID ||
		series[0].Plays != 2 || series[0].Minutes != 120 || series[0].Titles != 1 {
		t.Fatalf("tops series = %+v", series)
	}
	directors, err := d.Tops(stats.Filter{Period: "30d"}, "directors", 10, now)
	if err != nil {
		t.Fatalf("Tops directors: %v", err)
	}
	if len(directors) != 2 || directors[0].Key != "Dir A" || directors[0].Plays != 3 ||
		directors[0].Minutes != 360 || directors[0].ID != "" || directors[1].Key != "Dir B" || directors[1].Plays != 2 {
		t.Fatalf("tops directors = %+v", directors)
	}
	actorRows, err := d.Tops(stats.Filter{Period: "30d"}, "actors", 10, now)
	if err != nil {
		t.Fatalf("Tops actors: %v", err)
	}
	found := make(map[string]bool)
	for _, row := range actorRows {
		found[row.Key] = true
	}
	if !found["Actor A01"] || found["Actor A11"] {
		t.Fatalf("tops actors = %+v; solo cuentan los 10 primeros por Order", actorRows)
	}
	genres, err := d.Tops(stats.Filter{Period: "30d"}, "genres", 10, now)
	if err != nil {
		t.Fatalf("Tops genres: %v", err)
	}
	if len(genres) != 2 || genres[0].Key != "Drama" || genres[0].Plays != 4 || genres[1].Key != "Accion" || genres[1].Plays != 2 {
		t.Fatalf("tops genres = %+v", genres)
	}
	countries, err := d.Tops(stats.Filter{Period: "30d"}, "countries", 10, now)
	if err != nil || len(countries) != 1 || countries[0].Key != "España" || countries[0].Plays != 3 {
		t.Fatalf("tops countries = %+v, %v", countries, err)
	}
	studios, err := d.Tops(stats.Filter{Period: "30d"}, "studios", 10, now)
	if err != nil || len(studios) != 1 || studios[0].Key != "Estudio 1" || studios[0].Plays != 3 {
		t.Fatalf("tops studios = %+v, %v", studios, err)
	}
	decades, err := d.Tops(stats.Filter{Period: "30d"}, "decades", 10, now)
	if err != nil {
		t.Fatalf("Tops decades: %v", err)
	}
	if len(decades) != 3 || decades[0].Key != "2010" || decades[1].Key != "1990" || decades[2].Key != "2000" ||
		decades[0].Plays != 3 {
		t.Fatalf("tops decades = %+v; orden por minutos y empate por nombre", decades)
	}
	empty, err := d.Tops(stats.Filter{Period: "30d"}, "writers", 10, now)
	if err != nil || len(empty) != 0 || empty == nil {
		t.Fatalf("tops writers vacío = %#v, %v", empty, err)
	}
}

func nameWithNumber(n int) string {
	if n < 10 {
		return "Actor A0" + string(rune('0'+n))
	}
	return "Actor A" + string(rune('0'+n/10)) + string(rune('0'+n%10))
}
