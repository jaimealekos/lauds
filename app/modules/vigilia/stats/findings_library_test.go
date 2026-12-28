package stats_test

import (
	"testing"
	"time"

	"lauds/common/model"
	"lauds/modules/vigilia/stats"
)

func TestFindingsPeriod(t *testing.T) {
	loc := madrid(t)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, loc)
	playM1 := time.Date(2026, 6, 10, 12, 0, 0, 0, loc)
	m1 := movieItem("plex:item:m1", "Nueva", "lib-movies", 1995, 100)
	m1.AddedAt = timep(playM1.Add(-100 * 24 * time.Hour))
	m1.Countries = []string{"Alemania"}
	m1.People = []model.Person{{Name: "DNew", Role: model.RoleDirector, Order: 1}}
	m2 := movieItem("plex:item:m2", "Vieja", "lib-movies", 1988, 90)
	m2.AddedAt = timep(time.Date(2026, 1, 10, 0, 0, 0, 0, loc))
	m2.Countries = []string{"Italia"}
	m2.People = []model.Person{{Name: "DOld", Role: model.RoleDirector, Order: 1}}
	m3 := movieItem("plex:item:m3", "Otra", "lib-movies", 2004, 80)
	m3.AddedAt = timep(time.Date(2026, 6, 13, 0, 0, 0, 0, loc))
	m3.Countries = []string{"Francia"}
	m3.People = []model.Person{{Name: "DNew2", Role: model.RoleDirector, Order: 1}}
	playM3 := time.Date(2026, 6, 12, 12, 0, 0, 0, loc)
	snap := &model.Snapshot{
		Libraries: []model.Library{{ID: "lib-movies", Name: "Películas", Kind: model.LibraryMovies}},
		Items:     []model.Item{m1, m2, m3},
		Users: []model.User{
			{ID: "plex:user:1", Name: "Ana"},
			{ID: "plex:user:2", Name: "Ana"},
		},
		History: []model.HistoryEntry{
			historyAt("plex:user:1", m2.ID, model.KindMovie, m2.Title, time.Date(2025, 1, 1, 12, 0, 0, 0, loc)),
			historyAt("plex:user:1", m2.ID, model.KindMovie, m2.Title, time.Date(2026, 6, 5, 12, 0, 0, 0, loc)),
			historyAt("plex:user:1", m1.ID, model.KindMovie, m1.Title, playM1),
			historyAt("plex:user:1", m3.ID, model.KindMovie, m3.Title, playM3),
			historyAt("plex:user:2", m1.ID, model.KindMovie, m1.Title, time.Date(2026, 6, 9, 12, 0, 0, 0, loc)),
			historyAt("plex:user:2", m2.ID, model.KindMovie, m2.Title, time.Date(2026, 6, 8, 12, 0, 0, 0, loc)),
		},
	}
	d := stats.New(snap, loc)
	got, err := d.Findings(stats.Filter{Period: "30d", AccountID: "plex:user:1"}, now)
	if err != nil {
		t.Fatalf("Findings: %v", err)
	}
	if got.NewDirectorsPct != 66.67 {
		t.Fatalf("new_directors_pct = %v; se esperaba 66.67", got.NewDirectorsPct)
	}
	if len(got.ByMonth) != 2 || got.ByMonth[0].Key != "2026-05" ||
		got.ByMonth[0].Movies != 0 || got.ByMonth[0].Directors != 0 ||
		got.ByMonth[1].Key != "2026-06" || got.ByMonth[1].Movies != 2 || got.ByMonth[1].Directors != 2 {
		t.Fatalf("by_month = %+v", got.ByMonth)
	}
	if len(got.Decades) != 3 || got.Decades[0].Key != "1980" || got.Decades[0].Plays != 1 ||
		got.Decades[1].Key != "1990" || got.Decades[2].Key != "2000" {
		t.Fatalf("decades = %+v", got.Decades)
	}
	if len(got.Machine) != 3 || got.Machine[0].ID != m3.ID || got.Machine[1].ID != m1.ID ||
		got.Machine[2].ID != m2.ID || got.Machine[0].Year != 2004 ||
		got.Machine[0].At != playM3.Unix() {
		t.Fatalf("machine = %+v", got.Machine)
	}
	if got.Wait.MedianDays != 100 || len(got.Wait.Buckets) != 6 {
		t.Fatalf("wait = %+v", got.Wait)
	}
	bucketCounts := make(map[string]int)
	for _, bucket := range got.Wait.Buckets {
		bucketCounts[bucket.Key] = bucket.N
	}
	if bucketCounts["year"] != 1 || bucketCounts["more"] != 0 {
		t.Fatalf("buckets de espera = %+v; el negativo queda fuera", got.Wait.Buckets)
	}
	if len(got.Passport) != 2 || got.Passport[0].Key != "Francia" || got.Passport[0].At != playM3.Unix() ||
		got.Passport[1].Key != "Alemania" || got.Passport[1].At != playM1.Unix() {
		t.Fatalf("passport = %+v", got.Passport)
	}
	if len(got.Twins) != 1 || got.Twins[0].Account != "plex:user:2" || got.Twins[0].Name != "Ana" ||
		got.Twins[0].Shared != 2 || got.Twins[0].Theirs != 2 || got.Twins[0].Mine != 3 {
		t.Fatalf("twins = %+v; debe comparar con las otras cuentas aunque se filtre una", got.Twins)
	}
	assertNoNilOrNonFinite(t, got)
}

func TestFindingsWaitBuckets(t *testing.T) {
	loc := madrid(t)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, loc)
	offsets := []float64{0.5, 5, 20, 60, 200, 400}
	items := make([]model.Item, 0, len(offsets)+1)
	history := make([]model.HistoryEntry, 0, len(offsets)+1)
	for i, days := range offsets {
		m := movieItem("plex:item:m"+string(rune('a'+i)), "Peli", "lib-movies", 2000, 60)
		playAt := time.Date(2026, 6, 1, 10+i, 0, 0, 0, loc)
		m.AddedAt = timep(playAt.Add(-time.Duration(days*24) * time.Hour))
		items = append(items, m)
		history = append(history, historyAt("plex:user:1", m.ID, model.KindMovie, m.Title, playAt))
	}
	negative := movieItem("plex:item:mneg", "Negativa", "lib-movies", 2000, 60)
	negative.AddedAt = timep(time.Date(2026, 6, 10, 0, 0, 0, 0, loc))
	items = append(items, negative)
	history = append(history, historyAt("plex:user:1", negative.ID, model.KindMovie, negative.Title,
		time.Date(2026, 6, 5, 12, 0, 0, 0, loc)))
	snap := &model.Snapshot{
		Libraries: []model.Library{{ID: "lib-movies", Name: "Películas", Kind: model.LibraryMovies}},
		Items:     items,
		History:   history,
	}
	d := stats.New(snap, loc)
	got, err := d.Findings(stats.Filter{Period: "30d"}, now)
	if err != nil {
		t.Fatalf("Findings: %v", err)
	}
	if got.Wait.MedianDays != 40 {
		t.Fatalf("median_days = %v; se esperaba 40", got.Wait.MedianDays)
	}
	want := map[string]int{"day": 1, "week": 1, "month": 1, "season": 1, "year": 1, "more": 1}
	if len(got.Wait.Buckets) != len(want) {
		t.Fatalf("buckets = %+v", got.Wait.Buckets)
	}
	for _, bucket := range got.Wait.Buckets {
		if bucket.N != want[bucket.Key] {
			t.Fatalf("bucket %s = %d; se esperaba %d", bucket.Key, bucket.N, want[bucket.Key])
		}
	}
}

func TestLibraryStatsSeenPendingDebtQuitsAndLists(t *testing.T) {
	loc := madrid(t)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, loc)
	mSeen1 := movieItem("plex:item:se1", "Vista", "lib-movies", 2020, 120)
	setMediaSize(&mSeen1, 1000)
	mSeen1.AddedAt = timep(time.Date(2025, 1, 1, 0, 0, 0, 0, loc))
	mSeen1.People = []model.Person{{Name: "DirVisto", Role: model.RoleDirector, Order: 1}}
	mSeen1.Markers = []model.Marker{
		{Kind: "intro", StartMs: 0, EndMs: 60000},
		{Kind: "credits", StartMs: 5000000, EndMs: 5300000},
		{Kind: "intro", StartMs: 1000000, EndMs: 1660000},
	}
	mSeen2 := movieItem("plex:item:se2", "Vista Dos", "lib-movies", 2021, 90)
	setMediaSize(&mSeen2, 2000)
	mSeen2.AddedAt = timep(time.Date(2025, 2, 1, 0, 0, 0, 0, loc))
	mSeen2.People = []model.Person{{Name: "DirVisto", Role: model.RoleDirector, Order: 1}}
	mBulk := movieItem("plex:item:bulk", "Tanda", "lib-movies", 2018, 50)
	setMediaSize(&mBulk, 600)
	mBulk.AddedAt = timep(time.Date(2023, 1, 1, 0, 0, 0, 0, loc))
	mBulk.People = []model.Person{{Name: "DirTanda", Role: model.RoleDirector, Order: 1}}
	mRewatch := movieItem("plex:item:rep", "Repe", "lib-movies", 2010, 110)
	setMediaSize(&mRewatch, 5000)
	mRewatch.AddedAt = timep(time.Date(2024, 5, 1, 0, 0, 0, 0, loc))
	mRewatch.People = []model.Person{{Name: "DirRepe", Role: model.RoleDirector, Order: 1}}
	mOld := movieItem("plex:item:old", "Antigua", "lib-movies", 1990, 100)
	setMediaSize(&mOld, 3000)
	mOld.AddedAt = timep(time.Date(2024, 1, 1, 0, 0, 0, 0, loc))
	mOld.People = []model.Person{{Name: "DirFrio", Role: model.RoleDirector, Order: 1}}
	mNew := movieItem("plex:item:new", "Nueva", "lib-movies", 2022, 80)
	setMediaSize(&mNew, 4000)
	mNew.AddedAt = timep(time.Date(2025, 6, 1, 0, 0, 0, 0, loc))
	mNew.People = []model.Person{{Name: "DirFrio", Role: model.RoleDirector, Order: 1}}
	show := showItem("plex:item:s1", "Serie Vista", "lib-shows", 2019)
	season := seasonItem("plex:item:t1", show.ID, "T1", "lib-shows", 1)
	ep1 := episodeItem("plex:item:ep1", season.ID, "Cap 1", "lib-shows", 1, 40)
	setMediaSize(&ep1, 500)
	ep1.AddedAt = timep(time.Date(2025, 3, 1, 0, 0, 0, 0, loc))
	ep2 := episodeItem("plex:item:ep2", season.ID, "Cap 2", "lib-shows", 2, 40)
	setMediaSize(&ep2, 600)
	ep2.AddedAt = timep(time.Date(2025, 4, 1, 0, 0, 0, 0, loc))
	video := videoItem("plex:item:v1", "Video", "lib-videos", 10)
	setMediaSize(&video, 700)
	video.AddedAt = timep(time.Date(2025, 5, 1, 0, 0, 0, 0, loc))
	bulkAt := time.Date(2026, 6, 10, 10, 0, 0, 0, loc)
	rew1 := time.Date(2026, 5, 1, 10, 0, 0, 0, loc)
	rew2 := time.Date(2026, 5, 10, 10, 0, 0, 0, loc)
	snap := &model.Snapshot{
		Libraries: []model.Library{
			{ID: "lib-movies", Name: "Películas", Kind: model.LibraryMovies},
			{ID: "lib-shows", Name: "Series", Kind: model.LibraryShows},
			{ID: "lib-videos", Name: "Vídeos", Kind: model.LibraryVideos},
		},
		Items: []model.Item{mSeen1, mSeen2, mBulk, mRewatch, mOld, mNew, show, season, ep1, ep2, video},
		History: []model.HistoryEntry{
			historyAt("plex:user:1", mSeen1.ID, model.KindMovie, mSeen1.Title, time.Date(2026, 6, 1, 10, 0, 0, 0, loc)),
			historyAt("plex:user:1", mRewatch.ID, model.KindMovie, mRewatch.Title, rew1),
			historyAt("plex:user:1", mRewatch.ID, model.KindMovie, mRewatch.Title, rew2),
			// Tanda de tres: no cuenta como visionado, pero sí como visto.
			historyAt("plex:user:1", mBulk.ID, model.KindMovie, mBulk.Title, bulkAt),
			historyAt("plex:user:1", mBulk.ID, model.KindMovie, mBulk.Title, bulkAt),
			historyAt("plex:user:1", mBulk.ID, model.KindMovie, mBulk.Title, bulkAt),
		},
		UserStates: []model.UserState{
			{UserID: "plex:user:1", ItemID: mSeen1.ID, PlayCount: 1, PositionMs: int64p(144000),
				LastPlayedAt: timep(time.Date(2026, 6, 1, 10, 0, 0, 0, loc))},
			{UserID: "plex:user:1", ItemID: mSeen2.ID, PlayCount: 1, PositionMs: int64p(810000),
				LastPlayedAt: timep(time.Date(2026, 6, 2, 10, 0, 0, 0, loc))},
			{UserID: "plex:user:1", ItemID: ep1.ID, PlayCount: 1},
			{UserID: "plex:user:1", ItemID: mRewatch.ID, PlayCount: 0, PositionMs: int64p(6270000),
				LastPlayedAt: timep(rew2)},
			{UserID: "plex:user:1", ItemID: mOld.ID, PlayCount: 0, PositionMs: int64p(5760000),
				LastPlayedAt: timep(time.Date(2026, 5, 1, 10, 0, 0, 0, loc))},
			{UserID: "plex:user:1", ItemID: mNew.ID, PlayCount: 0, PositionMs: int64p(48000),
				LastPlayedAt: timep(time.Date(2026, 5, 2, 10, 0, 0, 0, loc))},
		},
	}
	d := stats.New(snap, loc)
	got, err := d.Library(stats.Filter{}, now)
	if err != nil {
		t.Fatalf("Library: %v", err)
	}
	if got.Coverage.Movies != (stats.CountPair{Seen: 4, Total: 6}) ||
		got.Coverage.Series != (stats.CountPair{Seen: 1, Total: 1}) ||
		got.Coverage.Episodes != (stats.CountPair{Seen: 1, Total: 2}) {
		t.Fatalf("coverage = %+v", got.Coverage)
	}
	if got.PendingHours != 3.83 || got.PendingBytes != 8300 || got.TotalBytes != 17400 {
		t.Fatalf("pendiente/total = %.2f/%.0f/%.0f", got.PendingHours, float64(got.PendingBytes), float64(got.TotalBytes))
	}
	if got.PaceHoursYear != 5.67 {
		t.Fatalf("pace_hours_year = %v; se esperaba 5.67", got.PaceHoursYear)
	}
	if got.YearsLeft == nil || *got.YearsLeft != 0.68 {
		t.Fatalf("years_left = %v; se esperaba 0.68", got.YearsLeft)
	}
	if got.Quits.Total != 3 || got.Quits.Buckets[0] != 1 || got.Quits.Buckets[1] != 1 ||
		got.Quits.Buckets[9] != 1 {
		t.Fatalf("quits = %+v", got.Quits)
	}
	if len(got.QuitList) != 3 || got.QuitList[0].Ref.ID != mSeen2.ID || got.QuitList[0].Percent != 15 ||
		got.QuitList[1].Ref.ID != mSeen1.ID || got.QuitList[1].Percent != 2 ||
		got.QuitList[2].Ref.ID != mRewatch.ID || got.QuitList[2].Percent != 95 {
		t.Fatalf("quit_list = %+v", got.QuitList)
	}
	if got.Intros.Hours != 0.02 || got.Intros.CreditsHours != 0.08 {
		t.Fatalf("intros = %+v; el marcador de más de 10 min queda fuera", got.Intros)
	}
	if len(got.Rewatched) != 1 || got.Rewatched[0].Ref.ID != mRewatch.ID || got.Rewatched[0].Plays != 2 {
		t.Fatalf("rewatched = %+v", got.Rewatched)
	}
	if len(got.Forgotten) != 2 || got.Forgotten[0].Ref.ID != mOld.ID ||
		got.Forgotten[1].Ref.ID != mNew.ID || got.Forgotten[0].Added != mOld.AddedAt.Unix() {
		t.Fatalf("forgotten = %+v", got.Forgotten)
	}
	if len(got.ColdDirectors) != 1 || got.ColdDirectors[0].Key != "DirFrio" || got.ColdDirectors[0].Titles != 2 {
		t.Fatalf("cold_directors = %+v", got.ColdDirectors)
	}
	assertNoNilOrNonFinite(t, got)
}

func TestLibraryDebtAtMonthClose(t *testing.T) {
	loc := madrid(t)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, loc)
	mA := movieItem("plex:item:a", "A", "lib-movies", 2000, 120)
	mA.AddedAt = timep(time.Date(2026, 5, 10, 0, 0, 0, 0, loc))
	mB := movieItem("plex:item:b", "B", "lib-movies", 2001, 60)
	mB.AddedAt = timep(time.Date(2026, 6, 10, 0, 0, 0, 0, loc))
	mC := movieItem("plex:item:c", "C", "lib-movies", 2002, 180)
	mC.AddedAt = timep(time.Date(2026, 5, 20, 0, 0, 0, 0, loc))
	mD := movieItem("plex:item:d", "D", "lib-movies", 2003, 240)
	mD.AddedAt = timep(time.Date(2026, 4, 10, 0, 0, 0, 0, loc))
	snap := &model.Snapshot{
		Libraries: []model.Library{{ID: "lib-movies", Name: "Películas", Kind: model.LibraryMovies}},
		Items:     []model.Item{mA, mB, mC, mD},
		History: []model.HistoryEntry{
			historyAt("plex:user:1", mC.ID, model.KindMovie, mC.Title, time.Date(2026, 5, 25, 12, 0, 0, 0, loc)),
		},
		UserStates: []model.UserState{
			{UserID: "plex:user:1", ItemID: mD.ID, PlayCount: 1,
				LastPlayedAt: timep(time.Date(2026, 5, 5, 12, 0, 0, 0, loc))},
		},
	}
	d := stats.New(snap, loc)
	got, err := d.Library(stats.Filter{}, now)
	if err != nil {
		t.Fatalf("Library: %v", err)
	}
	if len(got.Debt) != 24 || got.Debt[0].Key != "2024-07" || got.Debt[23].Key != "2026-06" {
		t.Fatalf("debt = %d meses, %s..%s", len(got.Debt), got.Debt[0].Key, got.Debt[len(got.Debt)-1].Key)
	}
	byKey := make(map[string]stats.DebtMonth)
	for _, month := range got.Debt {
		byKey[month.Key] = month
	}
	if m := byKey["2026-04"]; m.Added != 4 || m.Watched != 0 || m.Pending != 4 {
		t.Fatalf("deuda abril = %+v; se esperaba 4/0/4", m)
	}
	if m := byKey["2026-05"]; m.Added != 5 || m.Watched != 3 || m.Pending != 2 {
		t.Fatalf("deuda mayo = %+v; se esperaba 5/3/2", m)
	}
	if m := byKey["2026-06"]; m.Added != 1 || m.Watched != 0 || m.Pending != 3 {
		t.Fatalf("deuda junio = %+v; se esperaba 1/0/3", m)
	}
	noPace, err := stats.New(&model.Snapshot{
		Libraries: snap.Libraries,
		Items:     snap.Items,
	}, loc).Library(stats.Filter{}, now)
	if err != nil {
		t.Fatalf("Library sin ritmo: %v", err)
	}
	if noPace.YearsLeft != nil {
		t.Fatalf("years_left sin ritmo = %v; debía ser null", *noPace.YearsLeft)
	}
	assertNoNilOrNonFinite(t, got)
}
