package stats_test

import (
	"fmt"
	"testing"
	"time"

	"lauds/common/model"
	"lauds/modules/vigilia/stats"
)

func TestIdeasSeasonZeroIgnoredAndFinishDropped(t *testing.T) {
	loc := madrid(t)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, loc)
	lib := "lib-shows"
	items := make([]model.Item, 0)
	states := make([]model.UserState, 0)
	history := make([]model.HistoryEntry, 0)

	buildShow := func(id, title string, season0, season1 int) (model.Item, []model.Item, []model.Item) {
		show := showItem(id, title, lib, 2020)
		seasonZero := seasonItem(id+":s0", id, "Especiales", lib, 0)
		seasonOne := seasonItem(id+":s1", id, "Temporada 1", lib, 1)
		items = append(items, show, seasonZero, seasonOne)
		zeroEps := make([]model.Item, 0, season0)
		for i := 1; i <= season0; i++ {
			ep := episodeItem(fmt.Sprintf("%s:z%d", id, i), seasonZero.ID, fmt.Sprintf("Especial %d", i), lib, i, 30)
			items = append(items, ep)
			zeroEps = append(zeroEps, ep)
		}
		oneEps := make([]model.Item, 0, season1)
		for i := 1; i <= season1; i++ {
			ep := episodeItem(fmt.Sprintf("%s:o%d", id, i), seasonOne.ID, fmt.Sprintf("Cap %d", i), lib, i, 30)
			items = append(items, ep)
			oneEps = append(oneEps, ep)
		}
		return show, zeroEps, oneEps
	}
	_, _, easyEps := buildShow("plex:item:easy", "Serie Fácil", 0, 10)
	for i := 0; i < 9; i++ {
		states = append(states, model.UserState{UserID: "plex:user:1", ItemID: easyEps[i].ID, PlayCount: 1})
	}
	_, _, zeroEps := buildShow("plex:item:zero", "Serie Cero", 10, 10)
	for i := 0; i < 6; i++ {
		states = append(states, model.UserState{UserID: "plex:user:1", ItemID: zeroEps[i].ID, PlayCount: 1})
	}
	_, droppedZero, droppedEps := buildShow("plex:item:drop", "Serie Abandonada", 5, 10)
	states = append(states, model.UserState{UserID: "plex:user:1", ItemID: droppedZero[0].ID, PlayCount: 1})
	states = append(states,
		model.UserState{UserID: "plex:user:1", ItemID: droppedEps[0].ID, PlayCount: 1},
		model.UserState{UserID: "plex:user:1", ItemID: droppedEps[1].ID, PlayCount: 1},
	)
	lastDropped := time.Date(2025, 11, 1, 12, 0, 0, 0, loc)
	history = append(history, historyAt("plex:user:1", droppedEps[0].ID, model.KindEpisode, droppedEps[0].Title, lastDropped))

	snap := &model.Snapshot{
		Libraries:  []model.Library{{ID: lib, Name: "Series", Kind: model.LibraryShows}},
		Items:      items,
		UserStates: states,
		History:    history,
	}
	d := stats.New(snap, loc)
	got, err := d.Ideas(stats.Filter{}, now)
	if err != nil {
		t.Fatalf("Ideas: %v", err)
	}
	if len(got) != 2 || got[0].Type != "finish" || got[1].Type != "dropped" {
		t.Fatalf("ideas = %+v; se esperaban finish y dropped", got)
	}
	if len(got[0].Items) != 2 {
		t.Fatalf("items de finish = %+v", got[0].Items)
	}
	if got[0].Items[0].Ref.Title != "Serie Fácil" || got[0].Items[0].N != 1 ||
		got[0].Items[0].Total != 10 || got[0].Items[0].Minutes != 30 {
		t.Fatalf("primer finish = %+v", got[0].Items[0])
	}
	if got[0].Items[1].Ref.Title != "Serie Cero" || got[0].Items[1].N != 4 ||
		got[0].Items[1].Total != 10 || got[0].Items[1].Minutes != 120 {
		t.Fatalf("segundo finish = %+v; la temporada 0 no cuenta", got[0].Items[1])
	}
	if len(got[1].Items) != 1 || got[1].Items[0].Ref.Title != "Serie Abandonada" ||
		got[1].Items[0].N != 2 || got[1].Items[0].Total != 10 ||
		got[1].Items[0].At != lastDropped.Unix() {
		t.Fatalf("dropped = %+v; la temporada 0 no cuenta", got[1].Items)
	}
	assertNoNilOrNonFinite(t, got)
}

func TestIdeasBasicTypes(t *testing.T) {
	loc := madrid(t)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, loc)
	lib := "lib-movies"
	items := make([]model.Item, 0)
	states := make([]model.UserState, 0)
	history := make([]model.HistoryEntry, 0)
	addMovie := func(id, title string, year, minutes int) model.Item {
		m := movieItem(id, title, lib, year, minutes)
		items = append(items, m)
		return m
	}
	setItem := func(m model.Item) { items[len(items)-1] = m }
	m1 := addMovie("plex:item:m1", "D1 A", 2000, 60)
	m1.People = []model.Person{{Name: "D1", Role: model.RoleDirector, Order: 1}}
	m1.Genres = []string{"Accion"}
	setItem(m1)
	history = append(history, historyAt("plex:user:1", m1.ID, model.KindMovie, m1.Title,
		time.Date(2026, 6, 1, 12, 0, 0, 0, loc)))
	m2 := addMovie("plex:item:m2", "D1 B", 2001, 60)
	m2.People = []model.Person{{Name: "D1", Role: model.RoleDirector, Order: 1}}
	setItem(m2)
	m3 := addMovie("plex:item:m3", "D1 C", 2002, 60)
	m3.People = []model.Person{{Name: "D1", Role: model.RoleDirector, Order: 1}}
	setItem(m3)
	for _, id := range []string{m1.ID, m2.ID, m3.ID} {
		states = append(states, model.UserState{UserID: "plex:user:1", ItemID: id, PlayCount: 1})
	}
	m4 := addMovie("plex:item:m4", "D1 Futura", 2003, 90)
	m4.People = []model.Person{{Name: "D1", Role: model.RoleDirector, Order: 1}}
	setItem(m4)
	m5 := addMovie("plex:item:m5", "Gema", 2004, 150)
	m5.AudienceRating = float64p(8.5)
	setItem(m5)
	m6 := addMovie("plex:item:m6", "Noche", 2005, 90)
	m6.AudienceRating = float64p(7.5)
	m6.Genres = []string{"Accion"}
	setItem(m6)
	m7 := addMovie("plex:item:m7", "Hace Dos Años", 2006, 100)
	m7.AudienceRating = float64p(8.0)
	setItem(m7)
	againAt := time.Date(2023, 6, 1, 12, 0, 0, 0, loc)
	history = append(history, historyAt("plex:user:1", m7.ID, model.KindMovie, m7.Title, againAt))
	addMovie("plex:item:m8", "Aniversario", 2007, 100)
	m8 := items[len(items)-1]
	todayAt := time.Date(2024, 6, 15, 10, 0, 0, 0, loc)
	history = append(history, historyAt("plex:user:1", m8.ID, model.KindMovie, m8.Title, todayAt))
	addMovie("plex:item:m9", "Cumple", 2001, 100)
	m9 := items[len(items)-1]
	m10 := addMovie("plex:item:m10", "Saga Uno", 2010, 100)
	states = append(states, model.UserState{UserID: "plex:user:1", ItemID: m10.ID, PlayCount: 1})
	m11 := addMovie("plex:item:m11", "Saga Dos", 2011, 100)
	m12 := addMovie("plex:item:m12", "Vecina", 2012, 100)
	states = append(states, model.UserState{UserID: "plex:user:2", ItemID: m12.ID, PlayCount: 1})
	snap := &model.Snapshot{
		Libraries: []model.Library{{ID: lib, Name: "Películas", Kind: model.LibraryMovies}},
		Items:     items,
		Users: []model.User{
			{ID: "plex:user:1", Name: "Ana"},
			{ID: "plex:user:2", Name: "Ana"},
		},
		UserStates: states,
		History:    history,
		Collections: []model.Collection{
			{ID: "plex:collection:saga", LibraryID: lib, Title: "Saga X", ItemIDs: []string{m10.ID, m11.ID}},
		},
	}
	d := stats.New(snap, loc)
	got, err := d.Ideas(stats.Filter{}, now)
	if err != nil {
		t.Fatalf("Ideas: %v", err)
	}
	byType := make(map[string][]stats.IdeaItem)
	order := make([]string, 0, len(got))
	for _, idea := range got {
		if len(idea.Items) == 0 || len(idea.Items) > 60 {
			t.Fatalf("idea %s con %d items", idea.Type, len(idea.Items))
		}
		byType[idea.Type] = idea.Items
		order = append(order, idea.Type)
	}
	wantOrder := []string{"director", "tonight", "gems", "again", "today", "birthday", "saga", "neighbours"}
	if fmt.Sprint(order) != fmt.Sprint(wantOrder) {
		t.Fatalf("orden de ideas = %v; se esperaba %v", order, wantOrder)
	}
	if it := byType["director"][0]; it.Key != "D1" || it.N != 3 || it.Total != 4 ||
		it.Ref.ID != m4.ID || len(it.Detail) != 1 || it.Detail[0] != "D1 Futura" {
		t.Fatalf("idea director = %+v", it)
	}
	if it := byType["tonight"][0]; it.Ref.ID != m6.ID || it.N != 75 || it.Minutes != 90 {
		t.Fatalf("idea tonight = %+v", it)
	}
	if it := byType["gems"][0]; it.Ref.ID != m5.ID || it.N != 85 {
		t.Fatalf("idea gems = %+v", it)
	}
	if it := byType["again"][0]; it.Ref.ID != m7.ID || it.At != againAt.Unix() {
		t.Fatalf("idea again = %+v", it)
	}
	if it := byType["today"][0]; it.Ref.ID != m8.ID || it.At != todayAt.Unix() {
		t.Fatalf("idea today = %+v", it)
	}
	if it := byType["birthday"][0]; it.Ref.ID != m9.ID || it.N != 25 {
		t.Fatalf("idea birthday = %+v", it)
	}
	if it := byType["saga"][0]; it.Key != "Saga X" || it.N != 1 || it.Total != 2 ||
		len(it.Detail) != 1 || it.Detail[0] != "Saga Dos" {
		t.Fatalf("idea saga = %+v", it)
	}
	if it := byType["neighbours"][0]; it.Ref.ID != m12.ID || it.N != 1 ||
		len(it.Detail) != 1 || it.Detail[0] != "Ana" {
		t.Fatalf("idea neighbours = %+v", it)
	}
	assertNoNilOrNonFinite(t, got)
}

func TestIdeasBlindGenre(t *testing.T) {
	loc := madrid(t)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, loc)
	items := make([]model.Item, 0, 10)
	states := make([]model.UserState, 0)
	for i := 1; i <= 10; i++ {
		id := fmt.Sprintf("plex:item:m%02d", i)
		m := movieItem(id, fmt.Sprintf("Peli %02d", i), "lib-movies", 2000+i, 60)
		m.Genres = []string{"Comun"}
		if i >= 9 {
			m.Genres = append(m.Genres, "Raro")
		}
		items = append(items, m)
		if i <= 5 {
			states = append(states, model.UserState{UserID: "plex:user:1", ItemID: id, PlayCount: 1})
		}
	}
	snap := &model.Snapshot{
		Libraries:  []model.Library{{ID: "lib-movies", Name: "Películas", Kind: model.LibraryMovies}},
		Items:      items,
		UserStates: states,
	}
	got, err := stats.New(snap, loc).Ideas(stats.Filter{}, now)
	if err != nil {
		t.Fatalf("Ideas: %v", err)
	}
	found := false
	for _, idea := range got {
		if idea.Type != "blind" {
			continue
		}
		found = true
		if len(idea.Items) != 1 || idea.Items[0].Key != "Raro" || idea.Items[0].N != 0 || idea.Items[0].Total != 2 {
			t.Fatalf("idea blind = %+v", idea.Items)
		}
	}
	if !found {
		t.Fatalf("no salió la idea blind en %+v", got)
	}
}

func TestYearAndPerson(t *testing.T) {
	loc := madrid(t)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, loc)
	mOld := movieItem("plex:item:mold", "Vieja", "lib-movies", 1980, 100)
	mOld.AudienceRating = float64p(8.0)
	mOld.People = []model.Person{
		{Name: "DirUno", Role: model.RoleDirector, Order: 1},
		{Name: "Actor Uno", Role: model.RoleActor, Order: 1},
	}
	mOld.Genres = []string{"Drama"}
	mNew := movieItem("plex:item:mnew", "Nueva", "lib-movies", 2010, 120)
	mNew.AudienceRating = float64p(7.0)
	mNew.People = []model.Person{
		{Name: "DirUno", Role: model.RoleDirector, Order: 1},
		{Name: "Actor Dos", Role: model.RoleActor, Order: 1},
	}
	mNew.Genres = []string{"Accion"}
	show := showItem("plex:item:s1", "Serie", "lib-shows", 2000)
	show.People = []model.Person{{Name: "DirUno", Role: model.RoleDirector, Order: 1}}
	show.Genres = []string{"Drama"}
	season := seasonItem("plex:item:se1", show.ID, "T1", "lib-shows", 1)
	ep1 := episodeItem("plex:item:ep1", season.ID, "Cap 1", "lib-shows", 1, 40)
	ep2 := episodeItem("plex:item:ep2", season.ID, "Cap 2", "lib-shows", 2, 50)
	snap := &model.Snapshot{
		Libraries: []model.Library{
			{ID: "lib-movies", Name: "Películas", Kind: model.LibraryMovies},
			{ID: "lib-shows", Name: "Series", Kind: model.LibraryShows},
		},
		Items: []model.Item{mOld, mNew, show, season, ep1, ep2},
		History: []model.HistoryEntry{
			historyAt("plex:user:1", mOld.ID, model.KindMovie, mOld.Title, time.Date(2025, 12, 31, 23, 0, 0, 0, loc)),
			historyAt("plex:user:1", mOld.ID, model.KindMovie, mOld.Title, time.Date(2026, 1, 10, 10, 0, 0, 0, loc)),
			historyAt("plex:user:1", ep1.ID, model.KindEpisode, ep1.Title, time.Date(2026, 3, 5, 12, 0, 0, 0, loc)),
			historyAt("plex:user:1", ep2.ID, model.KindEpisode, ep2.Title, time.Date(2026, 3, 5, 12, 30, 0, 0, loc)),
			historyAt("plex:user:1", mNew.ID, model.KindMovie, mNew.Title, time.Date(2026, 6, 10, 11, 0, 0, 0, loc)),
			historyAt("plex:user:1", mNew.ID, model.KindMovie, mNew.Title, time.Date(2027, 1, 1, 11, 0, 0, 0, loc)),
		},
	}
	d := stats.New(snap, loc)
	year, err := d.Year(stats.Filter{}, 2026, now)
	if err != nil {
		t.Fatalf("Year: %v", err)
	}
	if year.Year != 2026 || year.Plays != 4 || year.Hours != 5.17 || year.Movies != 2 ||
		year.Series != 1 || year.Episodes != 2 || year.Days != 3 {
		t.Fatalf("year = %+v", year)
	}
	if len(year.TopMovies) != 2 || year.TopMovies[0].Key != "Nueva" || year.TopMovies[1].Key != "Vieja" {
		t.Fatalf("top_movies = %+v", year.TopMovies)
	}
	if len(year.TopSeries) != 1 || year.TopSeries[0].Key != "Serie" || year.TopSeries[0].Plays != 2 {
		t.Fatalf("top_series = %+v", year.TopSeries)
	}
	if year.Clock[10] != 1 || year.Clock[11] != 1 || year.Clock[12] != 2 {
		t.Fatalf("clock = %v", year.Clock)
	}
	if len(year.Calendar) != 3 || year.Calendar[0].Day != "2026-01-10" ||
		year.Calendar[1].Day != "2026-03-05" || year.Calendar[2].Day != "2026-06-10" {
		t.Fatalf("calendar = %+v", year.Calendar)
	}
	if year.First == nil || year.First.Ref.ID != mOld.ID ||
		year.Last == nil || year.Last.Ref.ID != mNew.ID {
		t.Fatalf("first/last = %+v / %+v", year.First, year.Last)
	}
	if year.Longest == nil || year.Longest.Minutes != 120 ||
		year.Longest.At != time.Date(2026, 6, 10, 11, 0, 0, 0, loc).Unix() ||
		len(year.Longest.Titles) != 1 || year.Longest.Titles[0] != "Nueva" {
		t.Fatalf("longest = %+v", year.Longest)
	}
	if year.Oldest == nil || year.Oldest.ID != mOld.ID {
		t.Fatalf("oldest = %+v", year.Oldest)
	}
	prev, err := d.Year(stats.Filter{}, 2025, now)
	if err != nil || prev.Plays != 1 || prev.Hours != 1.67 {
		t.Fatalf("year 2025 = %+v, %v", prev, err)
	}
	person, found, err := d.Person(stats.Filter{}, "DirUno", now)
	if err != nil || !found {
		t.Fatalf("Person: %+v, %v, %v", person, found, err)
	}
	if person.Name != "DirUno" || len(person.Roles) != 1 || person.Roles[0] != "director" ||
		person.Plays != 5 || person.Hours != 6.83 || person.Seen != 3 || person.Total != 3 {
		t.Fatalf("person = %+v", person)
	}
	if person.First != time.Date(2025, 12, 31, 23, 0, 0, 0, loc).Unix() ||
		person.Last != time.Date(2026, 6, 10, 11, 0, 0, 0, loc).Unix() {
		t.Fatalf("first/last de persona = %d/%d", person.First, person.Last)
	}
	if len(person.ByMonth) != 7 || person.ByMonth[0].Key != "2025-12" || person.ByMonth[0].Plays != 1 ||
		person.ByMonth[1].Key != "2026-01" || person.ByMonth[2].Key != "2026-02" || person.ByMonth[2].Plays != 0 ||
		person.ByMonth[3].Key != "2026-03" || person.ByMonth[3].Plays != 2 ||
		person.ByMonth[6].Key != "2026-06" || person.ByMonth[6].Plays != 1 {
		t.Fatalf("by_month = %+v", person.ByMonth)
	}
	if len(person.Films) != 3 || !person.Films[0].Seen || person.Films[0].Ref.ID != mNew.ID ||
		person.Films[0].Plays != 1 || person.Films[0].Rating != 7.0 ||
		person.Films[1].Ref.ID != show.ID || person.Films[1].Plays != 2 ||
		person.Films[2].Ref.ID != mOld.ID || person.Films[2].Plays != 2 {
		t.Fatalf("films = %+v", person.Films)
	}
	if _, found, err := d.Person(stats.Filter{}, "Nadie", now); err != nil || found {
		t.Fatalf("persona inexistente = %v, %v", found, err)
	}
	assertNoNilOrNonFinite(t, year)
	assertNoNilOrNonFinite(t, person)
}
