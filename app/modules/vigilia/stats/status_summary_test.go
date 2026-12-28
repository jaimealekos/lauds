package stats_test

import (
	"errors"
	"testing"
	"time"

	"lauds/common/model"
	"lauds/modules/vigilia/stats"
)

func TestStatusBulkYearsAndLibraries(t *testing.T) {
	loc := madrid(t)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, loc)
	snap := &model.Snapshot{
		ReadAt: now,
		Libraries: []model.Library{
			{ID: "lib-shows", Name: "Series", Kind: model.LibraryShows},
			{ID: "lib-movies", Name: "Películas", Kind: model.LibraryMovies},
			{ID: "lib-music", Name: "Música", Kind: model.LibraryMusic},
			{ID: "lib-videos", Name: "Vídeos", Kind: model.LibraryVideos},
		},
		Items: []model.Item{
			movieItem("plex:item:1", "Uno", "lib-movies", 2000, 60),
			movieItem("plex:item:2", "Dos", "lib-movies", 2001, 60),
		},
		Users: []model.User{
			{ID: "plex:user:1", Name: "Ana"},
			{ID: "plex:user:2", Name: "Ana"},
		},
		History: []model.HistoryEntry{
			// Tanda de tres en el mismo segundo: queda fuera de los visionados.
			historyAt("plex:user:1", "plex:item:1", model.KindMovie, "Uno", time.Date(2026, 6, 10, 10, 0, 0, 0, loc)),
			historyAt("plex:user:1", "plex:item:2", model.KindMovie, "Dos", time.Date(2026, 6, 10, 10, 0, 0, 0, loc)),
			historyAt("plex:user:1", "plex:item:1", model.KindMovie, "Uno", time.Date(2026, 6, 10, 10, 0, 0, 0, loc)),
			// Visionados normales.
			historyAt("plex:user:1", "plex:item:2", model.KindMovie, "Dos", time.Date(2026, 6, 12, 12, 0, 0, 0, loc)),
			historyAt("plex:user:2", "plex:item:1", model.KindMovie, "Uno", time.Date(2026, 6, 11, 11, 0, 0, 0, loc)),
			historyAt("plex:user:2", "plex:item:1", model.KindMovie, "Uno", time.Date(2025, 6, 11, 11, 0, 0, 0, loc)),
		},
	}
	d := stats.New(snap, loc)
	got := d.Status()
	if got.Owner != "plex:user:1" || got.Bulk != 3 {
		t.Fatalf("owner/bulk = %q/%d; se esperaba plex:user:1 y 3", got.Owner, got.Bulk)
	}
	if len(got.Accounts) != 2 || got.Accounts[0].ID != "plex:user:2" || got.Accounts[0].Plays != 2 ||
		got.Accounts[1].ID != "plex:user:1" || got.Accounts[1].Plays != 1 {
		t.Fatalf("cuentas = %+v", got.Accounts)
	}
	if len(got.Libraries) != 3 ||
		got.Libraries[0].ID != "lib-movies" || got.Libraries[1].ID != "lib-shows" || got.Libraries[2].ID != "lib-videos" {
		t.Fatalf("bibliotecas = %+v; se esperaban solo las de vídeo ordenadas", got.Libraries)
	}
	if len(got.Years) != 2 || got.Years[0] != 2026 || got.Years[1] != 2025 {
		t.Fatalf("años = %v; se esperaba [2026 2025]", got.Years)
	}
	if got.FirstAt != time.Date(2025, 6, 11, 11, 0, 0, 0, loc).Unix() {
		t.Fatalf("first_at = %d", got.FirstAt)
	}
	if got.ReadAt != now.Unix() {
		t.Fatalf("read_at = %d; se esperaba %d", got.ReadAt, now.Unix())
	}
	assertNoNilOrNonFinite(t, got)
}

func TestDeletedItemCountsWithHistoryTitle(t *testing.T) {
	loc := madrid(t)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, loc)
	snap := &model.Snapshot{
		Libraries: []model.Library{{ID: "lib-movies", Name: "Películas", Kind: model.LibraryMovies}},
		Items: []model.Item{
			movieItem("plex:item:1", "Existente", "lib-movies", 2000, 120),
		},
		History: []model.HistoryEntry{
			historyAt("plex:user:1", "plex:item:1", model.KindMovie, "Existente", time.Date(2026, 6, 14, 10, 0, 0, 0, loc)),
			historyAt("plex:user:1", "plex:item:borrado", model.KindMovie, "Fantasma", time.Date(2026, 6, 14, 11, 0, 0, 0, loc)),
			{
				UserID:           "plex:user:1",
				ItemID:           "",
				Kind:             model.KindEpisode,
				Title:            "Capítulo 5",
				ParentTitle:      "Temporada 2",
				GrandparentTitle: "Serie Perdida",
				ViewedAt:         timep(time.Date(2026, 6, 14, 12, 0, 0, 0, loc)),
				Details:          map[string]string{"parent_index": "2", "index": "5"},
			},
		},
	}
	d := stats.New(snap, loc)
	summary, err := d.Summary(stats.Filter{Period: "7d"}, now)
	if err != nil {
		t.Fatalf("Summary: %v", err)
	}
	if summary.Plays != 3 || summary.Hours != 2 || summary.Movies != 2 || summary.Series != 1 ||
		summary.Episodes != 1 || summary.Days != 1 {
		t.Fatalf("summary = %+v", summary)
	}
	page, err := d.Plays(stats.Filter{}, "month_current", 0, 10, 0, now)
	if err != nil {
		t.Fatalf("Plays: %v", err)
	}
	if page.Total != 3 || len(page.Rows) != 3 {
		t.Fatalf("plays = %+v", page)
	}
	if page.Rows[0].Ref.Title != "Serie Perdida" || page.Rows[0].Ref.Subtitle != "T2 · E5 · Capítulo 5" ||
		page.Rows[0].Minutes != 0 {
		t.Fatalf("fila de episodio borrado = %+v", page.Rows[0])
	}
	if page.Rows[1].Ref.Title != "Fantasma" || page.Rows[1].Ref.ID != "" || page.Rows[1].Minutes != 0 {
		t.Fatalf("fila de película borrada = %+v", page.Rows[1])
	}
	tops, err := d.Tops(stats.Filter{Period: "7d"}, "movies", 10, now)
	if err != nil {
		t.Fatalf("Tops: %v", err)
	}
	if len(tops) != 1 || tops[0].Key != "Existente" || tops[0].Plays != 1 || tops[0].Minutes != 120 {
		t.Fatalf("tops movies = %+v; las borradas no aportan etiquetas", tops)
	}
	filtered, err := d.Summary(stats.Filter{Period: "7d", LibraryID: "lib-movies"}, now)
	if err != nil {
		t.Fatalf("Summary filtrado: %v", err)
	}
	if filtered.Plays != 1 || filtered.Hours != 2 {
		t.Fatalf("summary por biblioteca = %+v; las borradas deben quedar fuera", filtered)
	}
}

func TestSummaryPreviousPeriodAndPulse(t *testing.T) {
	loc := madrid(t)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, loc)
	m1 := movieItem("plex:item:m1", "Peli Uno", "lib-movies", 2000, 120)
	m2 := movieItem("plex:item:m2", "Peli Dos", "lib-movies", 2001, 60)
	show := showItem("plex:item:s1", "Serie", "lib-shows", 2010)
	season := seasonItem("plex:item:se1", show.ID, "Temporada 1", "lib-shows", 1)
	ep := episodeItem("plex:item:ep1", season.ID, "Capítulo 1", "lib-shows", 1, 30)
	snap := &model.Snapshot{
		Libraries: []model.Library{
			{ID: "lib-movies", Name: "Películas", Kind: model.LibraryMovies},
			{ID: "lib-shows", Name: "Series", Kind: model.LibraryShows},
		},
		Items: []model.Item{m1, m2, show, season, ep},
		History: []model.HistoryEntry{
			historyAt("plex:user:1", m1.ID, model.KindMovie, m1.Title, now.Add(-2*time.Hour)),
			historyAt("plex:user:1", m2.ID, model.KindMovie, m2.Title, now.Add(-24*time.Hour)),
			historyAt("plex:user:1", ep.ID, model.KindEpisode, ep.Title, now.Add(-3*24*time.Hour)),
			historyAt("plex:user:1", m1.ID, model.KindMovie, m1.Title, now.Add(-7*24*time.Hour)),
			historyAt("plex:user:1", m2.ID, model.KindMovie, m2.Title, now.Add(-8*24*time.Hour)),
			historyAt("plex:user:1", m1.ID, model.KindMovie, m1.Title, now.Add(-14*24*time.Hour)),
			historyAt("plex:user:1", m2.ID, model.KindMovie, m2.Title, now.Add(-15*24*time.Hour)),
		},
	}
	d := stats.New(snap, loc)
	got, err := d.Summary(stats.Filter{Period: "7d"}, now)
	if err != nil {
		t.Fatalf("Summary 7d: %v", err)
	}
	if got.Plays != 4 || got.PlaysPrevious == nil || *got.PlaysPrevious != 2 {
		t.Fatalf("plays/plays_previous = %d/%v; se esperaba 4/2", got.Plays, got.PlaysPrevious)
	}
	if got.Movies != 2 || got.Series != 1 || got.Episodes != 1 || got.Days != 4 || got.BestStreak != 2 {
		t.Fatalf("summary = %+v", got)
	}
	if got.Hours != 5.5 {
		t.Fatalf("hours = %v; se esperaba 5.5", got.Hours)
	}
	if got.Last == nil || got.Last.Ref.ID != m1.ID || got.Last.At != now.Add(-2*time.Hour).Unix() {
		t.Fatalf("last = %+v", got.Last)
	}
	if got.Peak == nil || got.Peak.Day != "2026-06-08" || got.Peak.Plays != 1 || got.Peak.Hours != 2 {
		t.Fatalf("peak = %+v; el empate se resuelve por día menor", got.Peak)
	}
	if len(got.Pulse) != 8 || got.Pulse[0].Key != "2026-06-08" || got.Pulse[7].Key != "2026-06-15" {
		t.Fatalf("pulse = %+v", got.Pulse)
	}
	if got.Pulse[1].Key != "2026-06-09" || got.Pulse[1].Hours != 0 || got.Pulse[1].Movies != 0 {
		t.Fatalf("hueco del pulse = %+v", got.Pulse[1])
	}
	if got.Pulse[0].Movies != 1 || got.Pulse[0].Hours != 2 {
		t.Fatalf("día 8 del pulse = %+v", got.Pulse[0])
	}
	all, err := d.Summary(stats.Filter{Period: "all"}, now)
	if err != nil {
		t.Fatalf("Summary all: %v", err)
	}
	if all.Plays != 7 || all.PlaysPrevious != nil {
		t.Fatalf("summary all = plays %d, previous %v", all.Plays, all.PlaysPrevious)
	}
	assertNoNilOrNonFinite(t, got)
	assertNoNilOrNonFinite(t, all)
}

func TestChangeOfHourKeepsLocalCalendarDays(t *testing.T) {
	loc := madrid(t)
	now := time.Date(2026, 3, 29, 12, 0, 0, 0, loc) // domingo del cambio de hora
	m := movieItem("plex:item:1", "Peli", "lib-movies", 2000, 60)
	snap := &model.Snapshot{
		Libraries: []model.Library{{ID: "lib-movies", Name: "Películas", Kind: model.LibraryMovies}},
		Items:     []model.Item{m},
		History: []model.HistoryEntry{
			historyAt("plex:user:1", m.ID, model.KindMovie, m.Title, time.Date(2026, 3, 22, 10, 0, 0, 0, loc)),
			historyAt("plex:user:1", m.ID, model.KindMovie, m.Title, time.Date(2026, 3, 23, 10, 0, 0, 0, loc)),
			historyAt("plex:user:1", m.ID, model.KindMovie, m.Title, time.Date(2026, 3, 28, 23, 30, 0, 0, loc)),
			historyAt("plex:user:1", m.ID, model.KindMovie, m.Title, time.Date(2026, 3, 29, 0, 30, 0, 0, loc)),
			historyAt("plex:user:1", m.ID, model.KindMovie, m.Title, time.Date(2026, 3, 29, 3, 30, 0, 0, loc)),
		},
	}
	d := stats.New(snap, loc)
	summary, err := d.Summary(stats.Filter{Period: "7d"}, now)
	if err != nil {
		t.Fatalf("Summary: %v", err)
	}
	if summary.Plays != 4 || summary.Days != 3 {
		t.Fatalf("summary = %+v; se esperaban 4 visionados en 3 días locales", summary)
	}
	pulse := make(map[string]stats.PulsePoint)
	for _, point := range summary.Pulse {
		pulse[point.Key] = point
	}
	if pulse["2026-03-29"].Movies != 2 {
		t.Fatalf("pulse del 29 = %+v; los dos visionados caen en el mismo día local", pulse["2026-03-29"])
	}
	if _, ok := pulse["2026-03-25"]; !ok {
		t.Fatalf("falta el hueco del 25 en %+v", summary.Pulse)
	}
	detail, err := d.Detail(stats.Filter{}, "week", 0, now)
	if err != nil {
		t.Fatalf("Detail week: %v", err)
	}
	if detail.Plays != 4 {
		t.Fatalf("plays de la semana = %d; se esperaban 4 (del lunes 23 al domingo 29)", detail.Plays)
	}
	from := time.Date(2026, 3, 23, 0, 0, 0, 0, loc)
	to := time.Date(2026, 3, 30, 0, 0, 0, 0, loc)
	if detail.From != from.Unix() || detail.To != to.Unix() {
		t.Fatalf("rango semanal = %d..%d; se esperaba %d..%d", detail.From, detail.To, from.Unix(), to.Unix())
	}
	if to.Sub(from) != 167*time.Hour {
		t.Fatalf("la semana dura %s; debía cruzar el cambio de hora", to.Sub(from))
	}
	days := make(map[string]stats.CalendarDay)
	for _, day := range detail.ByDay {
		days[day.Day] = day
	}
	if len(detail.ByDay) != 7 || days["2026-03-29"].Plays != 2 || days["2026-03-28"].Plays != 1 ||
		days["2026-03-24"].Plays != 0 {
		t.Fatalf("by_day = %+v", detail.ByDay)
	}
	rhythms, err := d.Rhythms(stats.Filter{Period: "7d"}, now)
	if err != nil {
		t.Fatalf("Rhythms: %v", err)
	}
	if rhythms.Clock[0] != 1 || rhythms.Clock[3] != 1 || rhythms.Clock[23] != 1 {
		t.Fatalf("clock = %v", rhythms.Clock)
	}
	if rhythms.Heat[6][0] != 1 || rhythms.Heat[0][10] != 1 {
		t.Fatalf("heat = %v; lunes primero y domingo al final", rhythms.Heat)
	}
	onlyTwo := stats.New(&model.Snapshot{
		Libraries: snap.Libraries,
		Items:     snap.Items,
		History: []model.HistoryEntry{
			historyAt("plex:user:1", m.ID, model.KindMovie, m.Title, time.Date(2026, 3, 28, 23, 30, 0, 0, loc)),
			historyAt("plex:user:1", m.ID, model.KindMovie, m.Title, time.Date(2026, 3, 29, 0, 30, 0, 0, loc)),
		},
	}, loc)
	localDays, err := onlyTwo.Summary(stats.Filter{Period: "7d"}, now)
	if err != nil {
		t.Fatalf("Summary local: %v", err)
	}
	if localDays.Days != 2 {
		t.Fatalf("days = %d; 23:30 y 00:30 son dos días locales, no uno UTC", localDays.Days)
	}
}

func TestModesBackAndFilterErrors(t *testing.T) {
	loc := madrid(t)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, loc) // lunes
	m := movieItem("plex:item:1", "Peli", "lib-movies", 2000, 60)
	snap := &model.Snapshot{
		Libraries: []model.Library{{ID: "lib-movies", Name: "Películas", Kind: model.LibraryMovies}},
		Items:     []model.Item{m},
		History: []model.HistoryEntry{
			historyAt("plex:user:1", m.ID, model.KindMovie, m.Title, time.Date(2026, 6, 8, 10, 0, 0, 0, loc)),
			historyAt("plex:user:1", m.ID, model.KindMovie, m.Title, time.Date(2026, 6, 15, 0, 0, 0, 0, loc)),
			historyAt("plex:user:1", m.ID, model.KindMovie, m.Title, time.Date(2026, 6, 15, 12, 0, 0, 0, loc)),
			historyAt("plex:user:1", m.ID, model.KindMovie, m.Title, time.Date(2026, 6, 15, 13, 0, 0, 0, loc)),
		},
	}
	d := stats.New(snap, loc)
	week, err := d.Detail(stats.Filter{}, "week_current", 0, now)
	if err != nil || week.Plays != 2 {
		t.Fatalf("week_current = %+v, %v; se esperaban 2 hasta now", week, err)
	}
	prev, err := d.Detail(stats.Filter{}, "week", 1, now)
	if err != nil || prev.Plays != 1 {
		t.Fatalf("week back=1 = %+v, %v; se esperaba 1", prev, err)
	}
	natural, err := d.Detail(stats.Filter{}, "week", 0, now)
	if err != nil || natural.Plays != 3 {
		t.Fatalf("week natural = %+v, %v; se esperaban 3 dentro de la semana", natural, err)
	}
	month, err := d.Detail(stats.Filter{}, "month_current", 0, now)
	if err != nil || month.Plays != 3 {
		t.Fatalf("month_current = %+v, %v; se esperaban 3", month, err)
	}
	if _, err := d.Detail(stats.Filter{}, "week_current", -1, now); !errors.Is(err, stats.ErrBadFilter) {
		t.Fatalf("back negativo = %v; se esperaba ErrBadFilter", err)
	}
	if _, err := d.Detail(stats.Filter{}, "quinzena", 0, now); !errors.Is(err, stats.ErrBadFilter) {
		t.Fatalf("modo desconocido = %v; se esperaba ErrBadFilter", err)
	}
	if _, err := d.Summary(stats.Filter{Period: "dosdias"}, now); !errors.Is(err, stats.ErrBadFilter) {
		t.Fatalf("periodo desconocido = %v; se esperaba ErrBadFilter", err)
	}
	if _, err := d.Tops(stats.Filter{}, "desconocida", 10, now); !errors.Is(err, stats.ErrBadFilter) {
		t.Fatalf("dimensión desconocida = %v; se esperaba ErrBadFilter", err)
	}
	for _, limit := range []int{0, -1, 501} {
		if _, err := d.Tops(stats.Filter{}, "movies", limit, now); !errors.Is(err, stats.ErrBadFilter) {
			t.Fatalf("Tops limit %d = %v; se esperaba ErrBadFilter", limit, err)
		}
		if _, err := d.Plays(stats.Filter{}, "week_current", 0, limit, 0, now); !errors.Is(err, stats.ErrBadFilter) {
			t.Fatalf("Plays limit %d = %v; se esperaba ErrBadFilter", limit, err)
		}
	}
	if _, err := d.Plays(stats.Filter{}, "week_current", 0, 10, -1, now); !errors.Is(err, stats.ErrBadFilter) {
		t.Fatalf("offset negativo = %v; se esperaba ErrBadFilter", err)
	}
	if _, err := d.Tops(stats.Filter{}, "movies", 1, now); err != nil {
		t.Fatalf("limit 1 debía valer: %v", err)
	}
	if _, err := d.Tops(stats.Filter{}, "movies", 500, now); err != nil {
		t.Fatalf("limit 500 debía valer: %v", err)
	}
}
