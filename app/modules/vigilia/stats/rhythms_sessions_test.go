package stats_test

import (
	"fmt"
	"testing"
	"time"

	"lauds/common/model"
	"lauds/modules/vigilia/stats"
)

func TestRhythmsClockHeatSlotsAndCalendarLimit(t *testing.T) {
	loc := madrid(t)
	now := time.Date(2026, 6, 15, 23, 30, 0, 0, loc) // lunes
	m := movieItem("plex:item:1", "Peli", "lib-movies", 2000, 60)
	m.Genres = []string{"G4", "G3", "G2", "G1"}
	snap := &model.Snapshot{
		Libraries: []model.Library{{ID: "lib-movies", Name: "Películas", Kind: model.LibraryMovies}},
		Items:     []model.Item{m},
		History: []model.HistoryEntry{
			{UserID: "plex:user:1", ItemID: m.ID, Kind: model.KindMovie, Title: m.Title,
				ViewedAt: timep(time.Date(2026, 6, 14, 23, 0, 0, 0, loc)), Details: map[string]string{"device": "Tele"}},
			{UserID: "plex:user:1", ItemID: m.ID, Kind: model.KindMovie, Title: m.Title,
				ViewedAt: timep(time.Date(2026, 6, 15, 5, 0, 0, 0, loc)), Details: map[string]string{"device": "Móvil"}},
			{UserID: "plex:user:1", ItemID: m.ID, Kind: model.KindMovie, Title: m.Title,
				ViewedAt: timep(time.Date(2026, 6, 15, 6, 0, 0, 0, loc))},
			{UserID: "plex:user:1", ItemID: m.ID, Kind: model.KindMovie, Title: m.Title,
				ViewedAt: timep(time.Date(2026, 6, 15, 12, 0, 0, 0, loc))},
			{UserID: "plex:user:1", ItemID: m.ID, Kind: model.KindMovie, Title: m.Title,
				ViewedAt: timep(time.Date(2026, 6, 15, 13, 0, 0, 0, loc))},
			{UserID: "plex:user:1", ItemID: m.ID, Kind: model.KindMovie, Title: m.Title,
				ViewedAt: timep(time.Date(2026, 6, 15, 19, 0, 0, 0, loc))},
			{UserID: "plex:user:1", ItemID: m.ID, Kind: model.KindMovie, Title: m.Title,
				ViewedAt: timep(time.Date(2026, 6, 15, 20, 0, 0, 0, loc))},
		},
	}
	d := stats.New(snap, loc)
	got, err := d.Rhythms(stats.Filter{Period: "7d"}, now)
	if err != nil {
		t.Fatalf("Rhythms: %v", err)
	}
	if got.Clock[23] != 1 || got.Clock[5] != 1 || got.Clock[6] != 1 || got.Clock[12] != 1 ||
		got.Clock[13] != 1 || got.Clock[19] != 1 || got.Clock[20] != 1 {
		t.Fatalf("clock = %v", got.Clock)
	}
	if got.Heat[6][23] != 1 || got.Heat[0][5] != 1 || got.Heat[0][20] != 1 || got.Heat[0][23] != 0 {
		t.Fatalf("heat = %v; lunes primero", got.Heat)
	}
	if len(got.Calendar) != 2 || got.Calendar[0].Day != "2026-06-14" || got.Calendar[0].Plays != 1 ||
		got.Calendar[1].Day != "2026-06-15" || got.Calendar[1].Plays != 6 {
		t.Fatalf("calendar = %+v", got.Calendar)
	}
	wantSlots := []struct {
		key   string
		plays int
	}{{"dawn", 1}, {"morning", 2}, {"afternoon", 2}, {"night", 2}}
	if len(got.Slots) != 4 {
		t.Fatalf("slots = %+v", got.Slots)
	}
	for i, want := range wantSlots {
		if got.Slots[i].Key != want.key || got.Slots[i].Plays != want.plays {
			t.Fatalf("slot %d = %+v; se esperaba %s con %d", i, got.Slots[i], want.key, want.plays)
		}
		if len(got.Slots[i].Genres) != 3 {
			t.Fatalf("slot %d géneros = %+v; se esperaban 3", i, got.Slots[i].Genres)
		}
	}
	if got.Slots[0].Genres[0].Key != "G1" || got.Slots[0].Genres[0].Plays != 1 {
		t.Fatalf("géneros del slot = %+v", got.Slots[0].Genres)
	}
	if len(got.Devices) != 2 || got.Devices[0].Key != "Móvil" || got.Devices[1].Key != "Tele" {
		t.Fatalf("devices = %+v", got.Devices)
	}
	assertNoNilOrNonFinite(t, got)

	// El calendario deja como mucho los últimos 371 días con actividad.
	base := time.Date(2024, 1, 1, 12, 0, 0, 0, loc)
	history := make([]model.HistoryEntry, 0, 372)
	for i := 0; i < 372; i++ {
		history = append(history, historyAt("plex:user:1", m.ID, model.KindMovie, m.Title, base.AddDate(0, 0, i)))
	}
	long := stats.New(&model.Snapshot{
		Libraries: snap.Libraries,
		Items:     snap.Items,
		History:   history,
	}, loc)
	gotLong, err := long.Rhythms(stats.Filter{Period: "all"}, base.AddDate(0, 0, 371))
	if err != nil {
		t.Fatalf("Rhythms largo: %v", err)
	}
	if len(gotLong.Calendar) != 371 {
		t.Fatalf("calendar largo = %d días; se esperaban 371", len(gotLong.Calendar))
	}
}

func TestSessionsSplitAt45MinutesAndMarathons(t *testing.T) {
	loc := madrid(t)
	now := time.Date(2026, 6, 15, 18, 0, 0, 0, loc)
	a := movieItem("plex:item:a", "A", "lib-movies", 2000, 60)
	b := movieItem("plex:item:b", "B", "lib-movies", 2001, 30)
	c := movieItem("plex:item:c", "C", "lib-movies", 2002, 10)
	show := showItem("plex:item:s", "Serie", "lib-shows", 2010)
	season := seasonItem("plex:item:se", show.ID, "T1", "lib-shows", 1)
	ep1 := episodeItem("plex:item:e1", season.ID, "E1", "lib-shows", 1, 25)
	ep2 := episodeItem("plex:item:e2", season.ID, "E2", "lib-shows", 2, 25)
	ep3 := episodeItem("plex:item:e3", season.ID, "E3", "lib-shows", 3, 25)
	ep4 := episodeItem("plex:item:e4", season.ID, "E4", "lib-shows", 4, 25)
	start := time.Date(2026, 6, 14, 10, 0, 0, 0, loc)
	snap := &model.Snapshot{
		Libraries: []model.Library{
			{ID: "lib-movies", Name: "Películas", Kind: model.LibraryMovies},
			{ID: "lib-shows", Name: "Series", Kind: model.LibraryShows},
		},
		Items: []model.Item{a, b, c, show, season, ep1, ep2, ep3, ep4},
		History: []model.HistoryEntry{
			historyAt("plex:user:1", a.ID, model.KindMovie, a.Title, start),
			historyAt("plex:user:1", b.ID, model.KindMovie, b.Title, start.Add(105*time.Minute)),
			historyAt("plex:user:1", c.ID, model.KindMovie, c.Title, start.Add(240*time.Minute)),
			historyAt("plex:user:1", ep1.ID, model.KindEpisode, ep1.Title, start.Add(6*time.Hour)),
			historyAt("plex:user:1", ep2.ID, model.KindEpisode, ep2.Title, start.Add(6*time.Hour+30*time.Minute)),
			historyAt("plex:user:1", ep3.ID, model.KindEpisode, ep3.Title, start.Add(7*time.Hour)),
			historyAt("plex:user:1", ep4.ID, model.KindEpisode, ep4.Title, start.Add(12*time.Hour)),
		},
	}
	d := stats.New(snap, loc)
	got, err := d.Sessions(stats.Filter{Period: "7d"}, now)
	if err != nil {
		t.Fatalf("Sessions: %v", err)
	}
	if got.Count != 4 {
		t.Fatalf("sesiones = %d; se esperaban 4 (dos de películas y dos de episodios)", got.Count)
	}
	if got.DoubleBills != 1 || len(got.Doubles) != 1 {
		t.Fatalf("double_bills/doubles = %d/%+v", got.DoubleBills, got.Doubles)
	}
	if got.Doubles[0].At != start.Unix() || len(got.Doubles[0].Titles) != 2 ||
		got.Doubles[0].Titles[0].ID != a.ID || got.Doubles[0].Titles[1].ID != b.ID {
		t.Fatalf("double = %+v", got.Doubles[0])
	}
	if len(got.Marathons) != 1 || got.Marathons[0].Title != "Serie" || got.Marathons[0].Episodes != 3 ||
		got.Marathons[0].Minutes != 75 || got.Marathons[0].At != start.Add(6*time.Hour).Unix() {
		t.Fatalf("maratones = %+v", got.Marathons)
	}
	// Duraciones de sesión: 90, 10, 75, 25 minutos.
	if got.MinutesMedian != 50 {
		t.Fatalf("minutes_median = %v; se esperaba 50", got.MinutesMedian)
	}
	if got.TitlesMedian != 1 {
		t.Fatalf("titles_median = %v; se esperaba 1", got.TitlesMedian)
	}
	assertNoNilOrNonFinite(t, got)

	// Un segundo más de hueco parte la sesión: 60 + 45 = 105 minutos es el límite.
	atLimit := stats.New(&model.Snapshot{
		Libraries: snap.Libraries,
		Items:     snap.Items,
		History: []model.HistoryEntry{
			historyAt("plex:user:1", a.ID, model.KindMovie, a.Title, start),
			historyAt("plex:user:1", b.ID, model.KindMovie, b.Title, start.Add(105*time.Minute)),
		},
	}, loc)
	joined, err := atLimit.Sessions(stats.Filter{Period: "7d"}, now)
	if err != nil || joined.Count != 1 || joined.DoubleBills != 1 {
		t.Fatalf("en el límite = %+v, %v; debía unir", joined, err)
	}
	overLimit := stats.New(&model.Snapshot{
		Libraries: snap.Libraries,
		Items:     snap.Items,
		History: []model.HistoryEntry{
			historyAt("plex:user:1", a.ID, model.KindMovie, a.Title, start),
			historyAt("plex:user:1", b.ID, model.KindMovie, b.Title, start.Add(105*time.Minute+time.Second)),
		},
	}, loc)
	split, err := overLimit.Sessions(stats.Filter{Period: "7d"}, now)
	if err != nil || split.Count != 2 || split.DoubleBills != 0 {
		t.Fatalf("un segundo más = %+v, %v; debía partir", split, err)
	}
}

func TestThreadLongestChainAndRepeatedBreaks(t *testing.T) {
	loc := madrid(t)
	now := time.Date(2026, 6, 15, 18, 0, 0, 0, loc)
	mA := movieItem("plex:item:a", "A", "lib-movies", 2000, 60)
	mA.People = []model.Person{{Name: "D1", Role: model.RoleDirector, Order: 1}}
	mB := movieItem("plex:item:b", "B", "lib-movies", 2001, 60)
	mB.People = []model.Person{
		{Name: "D1", Role: model.RoleDirector, Order: 1},
		{Name: "Actor 1", Role: model.RoleActor, Order: 1},
	}
	mC := movieItem("plex:item:c", "C", "lib-movies", 2002, 60)
	mC.People = []model.Person{
		{Name: "D2", Role: model.RoleDirector, Order: 1},
		{Name: "Actor 1", Role: model.RoleActor, Order: 1},
	}
	mD := movieItem("plex:item:d", "D", "lib-movies", 2003, 60)
	mD.People = []model.Person{{Name: "D3", Role: model.RoleDirector, Order: 1}}
	show := showItem("plex:item:s", "Serie", "lib-shows", 2010)
	season := seasonItem("plex:item:se", show.ID, "T1", "lib-shows", 1)
	ep := episodeItem("plex:item:e", season.ID, "E1", "lib-shows", 1, 30)
	start := time.Date(2026, 6, 14, 10, 0, 0, 0, loc)
	snap := &model.Snapshot{
		Libraries: []model.Library{
			{ID: "lib-movies", Name: "Películas", Kind: model.LibraryMovies},
			{ID: "lib-shows", Name: "Series", Kind: model.LibraryShows},
		},
		Items: []model.Item{mA, mB, mC, mD, show, season, ep},
		History: []model.HistoryEntry{
			historyAt("plex:user:1", mA.ID, model.KindMovie, mA.Title, start),
			historyAt("plex:user:1", mB.ID, model.KindMovie, mB.Title, start.Add(time.Hour)),
			historyAt("plex:user:1", ep.ID, model.KindEpisode, ep.Title, start.Add(2*time.Hour)),
			historyAt("plex:user:1", mC.ID, model.KindMovie, mC.Title, start.Add(3*time.Hour)),
			historyAt("plex:user:1", mD.ID, model.KindMovie, mD.Title, start.Add(4*time.Hour)),
		},
	}
	d := stats.New(snap, loc)
	got, err := d.Sessions(stats.Filter{Period: "7d"}, now)
	if err != nil {
		t.Fatalf("Sessions: %v", err)
	}
	if len(got.Thread) != 3 {
		t.Fatalf("hilo = %+v; se esperaban tres eslabones", got.Thread)
	}
	if got.Thread[0].Ref.ID != mA.ID || got.Thread[0].Link != "" {
		t.Fatalf("primer eslabón = %+v", got.Thread[0])
	}
	if got.Thread[1].Ref.ID != mB.ID || got.Thread[1].Link != "D1" {
		t.Fatalf("segundo eslabón = %+v; debía enlazar por D1", got.Thread[1])
	}
	if got.Thread[2].Ref.ID != mC.ID || got.Thread[2].Link != "Actor 1" {
		t.Fatalf("tercer eslabón = %+v; debía enlazar por Actor 1", got.Thread[2])
	}
	// Repetir la misma película seguida corta la cadena y, si no queda hilo, devuelve [].
	repeated := stats.New(&model.Snapshot{
		Libraries: snap.Libraries,
		Items:     snap.Items,
		History: []model.HistoryEntry{
			historyAt("plex:user:1", mA.ID, model.KindMovie, mA.Title, start),
			historyAt("plex:user:1", mA.ID, model.KindMovie, mA.Title, start.Add(time.Hour)),
			historyAt("plex:user:1", mB.ID, model.KindMovie, mB.Title, start.Add(2*time.Hour)),
			historyAt("plex:user:1", mC.ID, model.KindMovie, mC.Title, start.Add(3*time.Hour)),
		},
	}, loc)
	repeatedGot, err := repeated.Sessions(stats.Filter{Period: "7d"}, now)
	if err != nil {
		t.Fatalf("Sessions repetida: %v", err)
	}
	if len(repeatedGot.Thread) != 3 || repeatedGot.Thread[0].Ref.ID != mA.ID ||
		repeatedGot.Thread[0].At != start.Add(time.Hour).Unix() ||
		repeatedGot.Thread[1].Ref.ID != mB.ID || repeatedGot.Thread[2].Ref.ID != mC.ID {
		t.Fatalf("hilo con repetición = %+v; la cadena no debe repetir A seguida", repeatedGot.Thread)
	}
	single := stats.New(&model.Snapshot{
		Libraries: snap.Libraries,
		Items:     snap.Items,
		History:   []model.HistoryEntry{historyAt("plex:user:1", mA.ID, model.KindMovie, mA.Title, start)},
	}, loc)
	singleGot, err := single.Sessions(stats.Filter{Period: "7d"}, now)
	if err != nil || singleGot.Thread == nil || len(singleGot.Thread) != 0 {
		t.Fatalf("hilo de menos de 2 = %#v, %v", singleGot.Thread, err)
	}
}

func TestDeviceStatsAndOrderStable(t *testing.T) {
	loc := madrid(t)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, loc)
	m := movieItem("plex:item:m", "Peli", "lib-movies", 2000, 60)
	snap := &model.Snapshot{
		Libraries: []model.Library{{ID: "lib-movies", Name: "Películas", Kind: model.LibraryMovies}},
		Items:     []model.Item{m},
		Users: []model.User{
			{ID: "plex:user:2", Name: "B"},
			{ID: "plex:user:3", Name: "A"},
		},
		History: []model.HistoryEntry{
			{UserID: "plex:user:1", ItemID: m.ID, Kind: model.KindMovie, Title: m.Title,
				ViewedAt: timep(time.Date(2026, 6, 14, 10, 0, 0, 0, loc)), Details: map[string]string{"device": "Zeta"}},
			{UserID: "plex:user:2", ItemID: m.ID, Kind: model.KindMovie, Title: m.Title,
				ViewedAt: timep(time.Date(2026, 6, 14, 11, 0, 0, 0, loc)), Details: map[string]string{"device": "Alfa"}},
			{UserID: "plex:user:3", ItemID: m.ID, Kind: model.KindMovie, Title: m.Title,
				ViewedAt: timep(time.Date(2026, 6, 14, 12, 0, 0, 0, loc)), Details: map[string]string{"device_id": "42"}},
		},
	}
	d := stats.New(snap, loc)
	var firstStatus stats.Status
	var firstDevices []stats.DeviceStat
	for i := 0; i < 5; i++ {
		status := d.Status()
		if status.Accounts[0].ID != "plex:user:3" || status.Accounts[1].ID != "plex:user:2" ||
			status.Accounts[2].ID != "plex:user:1" {
			t.Fatalf("cuentas empatadas = %+v; por nombre y luego id", status.Accounts)
		}
		detail, err := d.Detail(stats.Filter{}, "month_current", 0, now)
		if err != nil {
			t.Fatalf("Detail: %v", err)
		}
		if len(detail.Devices) != 3 || detail.Devices[0].Key != "42" ||
			detail.Devices[1].Key != "Alfa" || detail.Devices[2].Key != "Zeta" {
			t.Fatalf("devices = %+v", detail.Devices)
		}
		if i == 0 {
			firstStatus = status
			firstDevices = detail.Devices
		} else if fmt.Sprint(status.Accounts) != fmt.Sprint(firstStatus.Accounts) ||
			fmt.Sprint(detail.Devices) != fmt.Sprint(firstDevices) {
			t.Fatalf("el orden cambió entre ejecuciones")
		}
	}
}
