package health

import (
	"context"
	"errors"
	"fmt"
	iofs "io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"lauds/common/model"
)

func i64(v int64) *int64 { return &v }

func videoStream() model.Stream {
	return model.Stream{Kind: model.StreamVideo, Codec: "h264"}
}

func audioStream(lang string) model.Stream {
	return model.Stream{Kind: model.StreamAudio, Language: lang}
}

func newPart(path string, streams ...model.Stream) model.MediaPart {
	if len(streams) == 0 {
		streams = []model.Stream{videoStream(), audioStream("spa")}
	}
	return model.MediaPart{
		Path:       path,
		DurationMs: i64(60000),
		Streams:    streams,
	}
}

func newMedia(id string, width, height *int64, parts ...model.MediaPart) model.MediaVersion {
	return model.MediaVersion{
		ID:         id,
		Width:      width,
		Height:     height,
		VideoCodec: "h264",
		Bitrate:    i64(4000),
		SizeBytes:  i64(1000),
		DurationMs: i64(60000),
		Parts:      parts,
	}
}

func baseMovie(id, libID, title, path string) model.Item {
	year := int64(2000)
	return model.Item{
		ID:          id,
		LibraryID:   libID,
		Kind:        model.KindMovie,
		Title:       title,
		SortTitle:   strings.ToLower(title),
		Summary:     "Sinopsis",
		Year:        &year,
		Images:      model.Images{Poster: "poster.jpg"},
		ExternalIDs: map[string]string{"imdb": "tt" + id},
		Media:       []model.MediaVersion{newMedia(id+"-v1", i64(1920), i64(800), newPart(path))},
		Details:     map[string]string{},
	}
}

func moviesLib(id string) model.Library {
	return model.Library{ID: id, Kind: model.LibraryMovies, Details: map[string]string{}}
}

func showsLib(id string) model.Library {
	return model.Library{ID: id, Kind: model.LibraryShows, Details: map[string]string{}}
}

func testSnap(libs []model.Library, items ...model.Item) *model.Snapshot {
	return &model.Snapshot{Libraries: libs, Items: items}
}

func findingsByCheck(rep *Report, check Check) []Finding {
	var out []Finding
	for _, f := range rep.Findings {
		if f.Check == check {
			out = append(out, f)
		}
	}
	return out
}

func TestAnalyzeHealthyMovie(t *testing.T) {
	s := testSnap([]model.Library{moviesLib("lib")}, baseMovie("ok", "lib", "Pelicula Sana", "/m/ok.mkv"))
	rep := Analyze(s, Options{})
	if len(rep.Findings) != 0 {
		t.Fatalf("hallazgos inesperados: %+v", rep.Findings)
	}
	if rep.Files != FilesPending {
		t.Fatalf("Files = %q, quiero %q", rep.Files, FilesPending)
	}
	if rep.CheckedAt.IsZero() {
		t.Fatal("CheckedAt vacío")
	}
	if len(rep.Counts) != len(allChecks) {
		t.Fatalf("Counts tiene %d claves, quiero %d", len(rep.Counts), len(allChecks))
	}
	for _, c := range allChecks {
		if v, ok := rep.Counts[c]; !ok || v != 0 {
			t.Fatalf("Counts[%q] = %d (ok=%v), quiero 0", c, v, ok)
		}
	}

	empty := Analyze(nil, Options{})
	if empty == nil || len(empty.Findings) != 0 || empty.Files != FilesPending || len(empty.Counts) != len(allChecks) {
		t.Fatalf("Analyze(nil) inesperado: %+v", empty)
	}
}

func TestUnidentified(t *testing.T) {
	lib := moviesLib("lib")
	libNone := moviesLib("libnone")
	libNone.Details["agent"] = "agents.none"

	mLocal := baseMovie("local", "lib", "Local", "/m/local.mkv")
	mLocal.ExternalIDs = nil
	mLocal.Details["guid"] = "local://movie/1"

	mAgents := baseMovie("agents", "lib", "Agents", "/m/agents.mkv")
	mAgents.ExternalIDs = nil
	mAgents.Details["guid"] = "plex://agents.none/2"

	mNoID := baseMovie("noid", "lib", "Sin id", "/m/noid.mkv")
	mNoID.ExternalIDs = nil
	mNoID.Details["guid"] = "plex://movie/3"

	mNoneLib := baseMovie("nonelib", "libnone", "Agente none", "/m/nonelib.mkv")
	mNoneLib.ExternalIDs = nil
	mNoneLib.Details["guid"] = "local://movie/4"

	s := testSnap([]model.Library{lib, libNone}, mLocal, mAgents, mNoID, mNoneLib)
	rep := Analyze(s, Options{})
	got := findingsByCheck(rep, CheckUnidentified)

	want := map[string]string{
		"local":  "agente_nulo",
		"agents": "agente_nulo",
		"noid":   "sin_id",
	}
	if len(got) != len(want) {
		t.Fatalf("hallazgos sin_identificar = %+v", got)
	}
	for _, f := range got {
		reason, ok := want[f.ItemID]
		if !ok {
			t.Fatalf("hallazgo inesperado: %+v", f)
		}
		if f.Reason != reason {
			t.Fatalf("ItemID %s Reason = %q, quiero %q", f.ItemID, f.Reason, reason)
		}
	}
}

func TestDoubtful(t *testing.T) {
	cases := []struct {
		name       string
		item       func(lib string) model.Item
		wantCheck  Check
		wantReason string
		wantDetail string
	}{
		{
			name: "tmdb distinto",
			item: func(lib string) model.Item {
				m := baseMovie("m", lib, "Pelicula", "/x/Pelicula (2020) [tmdbid=123]/Pelicula.mkv")
				m.Year = i64(2020)
				m.ExternalIDs = map[string]string{"tmdb": "456", "imdb": "ttm"}
				return m
			},
			wantCheck:  CheckDoubtful,
			wantReason: "id",
			wantDetail: "El fichero dice tmdb 123 y la ficha tmdb 456",
		},
		{
			name: "año distinto",
			item: func(lib string) model.Item {
				m := baseMovie("m", lib, "Pelicula", "/x/Pelicula (1998)/Pelicula.mkv")
				m.Year = i64(2004)
				return m
			},
			wantCheck:  CheckDoubtful,
			wantReason: "anio",
			wantDetail: "El fichero dice 1998 y la ficha 2004",
		},
		{
			name: "id gana a titulo",
			item: func(lib string) model.Item {
				m := baseMovie("m", lib, "Amanecer de esperanza", "/x/Dark Victory (2020) [tmdbid=123]/Dark Victory.mkv")
				m.Year = i64(2020)
				m.ExternalIDs = map[string]string{"tmdb": "456", "imdb": "ttm"}
				m.OriginalTitle = ""
				m.SortTitle = "amanecer de esperanza"
				return m
			},
			wantCheck:  CheckDoubtful,
			wantReason: "id",
			wantDetail: "El fichero dice tmdb 123 y la ficha tmdb 456",
		},
		{
			name: "año gana a titulo",
			item: func(lib string) model.Item {
				m := baseMovie("m", lib, "Amanecer de esperanza", "/x/Dark Victory (1998)/Dark Victory.mkv")
				m.Year = i64(2004)
				m.OriginalTitle = ""
				m.SortTitle = "amanecer de esperanza"
				return m
			},
			wantCheck:  CheckDoubtful,
			wantReason: "anio",
			wantDetail: "El fichero dice 1998 y la ficha 2004",
		},
		{
			name: "año dentro de tolerancia",
			item: func(lib string) model.Item {
				m := baseMovie("m", lib, "Pelicula", "/x/Pelicula (2003)/Pelicula.mkv")
				m.Year = i64(2004)
				return m
			},
		},
		{
			name: "titulo igual",
			item: func(lib string) model.Item {
				m := baseMovie("m", lib, "Baby Driver", "/x/Baby Driver (2020)/Baby Driver.mkv")
				m.Year = i64(2020)
				return m
			},
		},
		{
			name: "titulo en otro idioma con original",
			item: func(lib string) model.Item {
				m := baseMovie("m", lib, "El bebé conductor", "/x/Baby Driver (2020)/Baby Driver.mkv")
				m.Year = i64(2020)
				m.OriginalTitle = "Baby Driver"
				m.SortTitle = "bebe conductor"
				return m
			},
		},
		{
			name: "una sola palabra significativa",
			item: func(lib string) model.Item {
				m := baseMovie("m", lib, "Otra cosa distinta", "/x/Alien (2020)/Alien.mkv")
				m.Year = i64(2020)
				m.OriginalTitle = ""
				return m
			},
		},
		{
			name: "titulo distinto",
			item: func(lib string) model.Item {
				m := baseMovie("m", lib, "Amanecer de esperanza", "/x/Dark Victory (2020)/Dark Victory.mkv")
				m.Year = i64(2020)
				m.OriginalTitle = ""
				m.SortTitle = "amanecer de esperanza"
				return m
			},
			wantCheck:  CheckTitle,
			wantReason: "titulo",
			wantDetail: "El fichero dice «Dark Victory» y no coincide con la ficha",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			lib := moviesLib("lib")
			s := testSnap([]model.Library{lib}, tc.item("lib"))
			rep := Analyze(s, Options{})
			if tc.wantReason == "" {
				for _, check := range []Check{CheckDoubtful, CheckTitle} {
					if got := findingsByCheck(rep, check); len(got) != 0 {
						t.Fatalf("no esperaba %s: %+v", check, got)
					}
				}
				return
			}
			got := findingsByCheck(rep, tc.wantCheck)
			if len(got) != 1 {
				t.Fatalf("%s = %+v, quiero 1", tc.wantCheck, got)
			}
			other := CheckDoubtful
			if tc.wantCheck == CheckDoubtful {
				other = CheckTitle
			}
			if otherGot := findingsByCheck(rep, other); len(otherGot) != 0 {
				t.Fatalf("no esperaba %s: %+v", other, otherGot)
			}
			if got[0].Reason != tc.wantReason {
				t.Fatalf("Reason = %q, quiero %q", got[0].Reason, tc.wantReason)
			}
			if tc.wantDetail != "" && got[0].Detail != tc.wantDetail {
				t.Fatalf("Detail = %q, quiero %q", got[0].Detail, tc.wantDetail)
			}
		})
	}
}

func TestDuplicates(t *testing.T) {
	t.Run("español gana a altura", func(t *testing.T) {
		m1 := baseMovie("m1", "libA", "Uno", "/a/1.mkv")
		m1.Media[0].Height = i64(720)
		m2 := baseMovie("m2", "libB", "Dos", "/b/2.mkv")
		m2.Media[0].Height = i64(1080)
		m2.Media[0].Parts[0].Streams = []model.Stream{videoStream(), audioStream("eng")}
		m1.ExternalIDs["imdb"] = "tt1234567"
		m2.ExternalIDs["imdb"] = "tt1234567"

		s := testSnap([]model.Library{moviesLib("libA"), moviesLib("libB")}, m1, m2)
		rep := Analyze(s, Options{})
		got := findingsByCheck(rep, CheckDuplicate)
		if len(got) != 1 {
			t.Fatalf("duplicados = %+v, quiero 1", got)
		}
		f := got[0]
		if f.Reason != "mismo_id" || f.Group == nil || f.Group.ID != "imdb:tt1234567" {
			t.Fatalf("hallazgo inesperado: %+v", f)
		}
		if len(f.Group.Versions) != 2 {
			t.Fatalf("versiones = %d, quiero 2", len(f.Group.Versions))
		}
		if f.Group.Keep != "m1-v1" || f.Group.Versions[0].ItemID != "m1" || f.ItemID != "m1" {
			t.Fatalf("recomendada inesperada: %+v", f.Group)
		}
		if f.LibraryID != "libA" || len(f.Paths) != 2 {
			t.Fatalf("hallazgo inesperado: %+v", f)
		}
	})

	t.Run("igual idioma gana 1080", func(t *testing.T) {
		m1080 := baseMovie("m1080", "lib", "Alta", "/a/alta.mkv")
		m1080.Media[0].Height = i64(1080)
		m720 := baseMovie("m720", "lib", "Baja", "/a/baja.mkv")
		m720.Media[0].Height = i64(720)
		m1080.ExternalIDs["imdb"] = "tt7654321"
		m720.ExternalIDs["imdb"] = "tt7654321"

		s := testSnap([]model.Library{moviesLib("lib")}, m1080, m720)
		rep := Analyze(s, Options{})
		got := findingsByCheck(rep, CheckDuplicate)
		if len(got) != 1 || got[0].Group == nil {
			t.Fatalf("duplicados = %+v", got)
		}
		if got[0].Group.Keep != "m1080-v1" || got[0].Group.Versions[0].ItemID != "m1080" {
			t.Fatalf("recomendada inesperada: %+v", got[0].Group)
		}
	})

	t.Run("dos versiones", func(t *testing.T) {
		m := baseMovie("m1", "lib", "Peli", "/x/a.mkv")
		m.Media = []model.MediaVersion{
			newMedia("v720", i64(1280), i64(720), newPart("/x/a.mkv")),
			newMedia("v1080", i64(1920), i64(1080), newPart("/x/b.mkv")),
		}
		s := testSnap([]model.Library{moviesLib("lib")}, m)
		rep := Analyze(s, Options{})
		got := findingsByCheck(rep, CheckDuplicate)
		if len(got) != 1 {
			t.Fatalf("duplicados = %+v, quiero 1", got)
		}
		f := got[0]
		if f.Reason != "versiones" || f.Group == nil || f.Group.ID != "versiones:m1" {
			t.Fatalf("hallazgo inesperado: %+v", f)
		}
		if len(f.Group.Versions) != 2 || f.Group.Keep != "v1080" || f.ItemID != "m1" {
			t.Fatalf("grupo inesperado: %+v", f.Group)
		}
	})

	t.Run("versiones se unen al grupo por id", func(t *testing.T) {
		m1 := baseMovie("m1", "lib", "Uno", "/x/a.mkv")
		m1.ExternalIDs["imdb"] = "tt9999999"
		m1.Media = []model.MediaVersion{
			newMedia("m1-v1", i64(1280), i64(720), newPart("/x/a.mkv")),
			newMedia("m1-v2", i64(1920), i64(1080), newPart("/x/b.mkv")),
		}
		m2 := baseMovie("m2", "lib", "Dos", "/x/c.mkv")
		m2.ExternalIDs["imdb"] = "tt9999999"
		m2.Media[0].ID = "m2-v1"

		s := testSnap([]model.Library{moviesLib("lib")}, m1, m2)
		rep := Analyze(s, Options{})
		got := findingsByCheck(rep, CheckDuplicate)
		if len(got) != 1 {
			t.Fatalf("duplicados = %+v, quiero 1", got)
		}
		f := got[0]
		if f.Reason != "mismo_id" || f.Group == nil || f.Group.ID != "imdb:tt9999999" {
			t.Fatalf("hallazgo inesperado: %+v", f)
		}
		if len(f.Group.Versions) != 3 {
			t.Fatalf("versiones = %d, quiero 3", len(f.Group.Versions))
		}
	})
}

func TestLowResolution(t *testing.T) {
	m720 := baseMovie("m720", "lib", "SD", "/x/sd.mkv")
	m720.Media[0].Width = i64(720)
	m720.Media[0].Height = i64(576)
	mWide := baseMovie("mwide", "lib", "Ancha", "/x/wide.mkv")
	mWide.Media[0].Width = i64(1280)
	mWide.Media[0].Height = i64(536)
	mEdge := baseMovie("medge", "lib", "Borde", "/x/edge.mkv")
	mEdge.Media[0].Width = i64(1024)
	mEdge.Media[0].Height = i64(700)
	mNoData := baseMovie("mnodata", "lib", "Sin datos", "/x/nodata.mkv")
	mNoData.Media[0].Width = nil
	mNoData.Media[0].Height = nil
	mNoData.Media[0].Parts[0].Streams = []model.Stream{
		{Kind: model.StreamVideo},
		audioStream("spa"),
	}

	s := testSnap([]model.Library{moviesLib("lib")}, m720, mWide, mEdge, mNoData)
	rep := Analyze(s, Options{})
	got := findingsByCheck(rep, CheckLowRes)
	if len(got) != 1 {
		t.Fatalf("baja resolución = %+v, quiero 1", got)
	}
	if got[0].ItemID != "m720" || got[0].Reason != "sd" || got[0].Detail != "720×576" {
		t.Fatalf("hallazgo inesperado: %+v", got[0])
	}
}

func TestLowResolutionEpisodes(t *testing.T) {
	show := model.Item{
		ID: "show", LibraryID: "shows", Kind: model.KindShow,
		Title: "Serie", Summary: "Sinopsis", Year: i64(2020),
		Images: model.Images{Poster: "p.jpg"}, ExternalIDs: map[string]string{"imdb": "ttshow"},
	}
	season := model.Item{ID: "season", LibraryID: "shows", Kind: model.KindSeason, ParentID: "show"}
	var items []model.Item
	items = append(items, show, season)
	for i := 1; i <= 5; i++ {
		width, height := int64(1920), int64(1080)
		if i <= 3 {
			width, height = 720, 576
		}
		ep := model.Item{
			ID: fmt.Sprintf("ep%d", i), LibraryID: "shows", Kind: model.KindEpisode, ParentID: "season",
			Media: []model.MediaVersion{newMedia(fmt.Sprintf("ep%d-v1", i), &width, &height, newPart(fmt.Sprintf("/shows/ep%d.mkv", i)))},
		}
		items = append(items, ep)
	}
	s := testSnap([]model.Library{showsLib("shows")}, items...)
	rep := Analyze(s, Options{})
	got := findingsByCheck(rep, CheckLowRes)
	if len(got) != 1 {
		t.Fatalf("baja resolución episodios = %+v, quiero 1", got)
	}
	f := got[0]
	if f.ItemID != "show" || f.LibraryID != "shows" || f.Reason != "episodios" {
		t.Fatalf("hallazgo inesperado: %+v", f)
	}
	if !strings.Contains(f.Detail, "3 de 5") || len(f.Paths) != 0 {
		t.Fatalf("detalle o rutas inesperados: %+v", f)
	}
}

func TestLanguage(t *testing.T) {
	spa := baseMovie("spa", "lib", "Spa", "/x/spa.mkv")
	engSubEs := baseMovie("engsub", "lib", "EngSub", "/x/engsub.mkv")
	engSubEs.Media[0].Parts[0].Streams = []model.Stream{
		videoStream(),
		audioStream("eng"),
		{Kind: model.StreamSubtitle, Language: "es", ExternalPath: "/x/engsub.es.srt"},
	}
	es419 := baseMovie("es419", "lib", "Es419", "/x/es419.mkv")
	es419.Media[0].Parts[0].Streams = []model.Stream{videoStream(), audioStream("es-419")}
	engNoSubs := baseMovie("eng", "lib", "Eng", "/x/eng.mkv")
	engNoSubs.Media[0].Parts[0].Streams = []model.Stream{videoStream(), audioStream("eng")}
	unmarked := baseMovie("unmarked", "lib", "Unmarked", "/x/unmarked.mkv")
	unmarked.Media[0].Parts[0].Streams = []model.Stream{videoStream(), audioStream("")}

	s := testSnap([]model.Library{moviesLib("lib")}, spa, engSubEs, es419, engNoSubs, unmarked)
	rep := Analyze(s, Options{})
	got := findingsByCheck(rep, CheckLanguage)
	if len(got) != 2 {
		t.Fatalf("idioma = %+v, quiero 2", got)
	}
	reasons := map[string]string{}
	for _, f := range got {
		reasons[f.ItemID] = f.Reason
	}
	if reasons["eng"] != "sin_espanol" {
		t.Fatalf("eng Reason = %q", reasons["eng"])
	}
	if reasons["unmarked"] != "sin_marcar" {
		t.Fatalf("unmarked Reason = %q", reasons["unmarked"])
	}
	for _, id := range []string{"spa", "engsub", "es419"} {
		if _, ok := reasons[id]; ok {
			t.Fatalf("ItemID %s no debía señalarse", id)
		}
	}
}

func TestLanguageEpisodes(t *testing.T) {
	makeShow := func(id string) model.Item {
		return model.Item{
			ID: id, LibraryID: "shows", Kind: model.KindShow,
			Title: "Serie " + id, Summary: "Sinopsis", Year: i64(2020),
			Images: model.Images{Poster: "p.jpg"}, ExternalIDs: map[string]string{"imdb": "tt" + id},
		}
	}
	showA := makeShow("showA")
	seasonA := model.Item{ID: "seasonA", LibraryID: "shows", Kind: model.KindSeason, ParentID: "showA"}
	showB := makeShow("showB")
	seasonB := model.Item{ID: "seasonB", LibraryID: "shows", Kind: model.KindSeason, ParentID: "showB"}
	items := []model.Item{showA, seasonA, showB, seasonB}

	addEp := func(id, parent, lang string) {
		streams := []model.Stream{videoStream(), audioStream(lang)}
		items = append(items, model.Item{
			ID: id, LibraryID: "shows", Kind: model.KindEpisode, ParentID: parent,
			Media: []model.MediaVersion{newMedia(id+"-v1", i64(1920), i64(1080), newPart("/shows/"+id+".mkv", streams...))},
		})
	}
	addEp("a1", "seasonA", "eng")
	addEp("a2", "seasonA", "eng")
	addEp("a3", "seasonA", "")
	addEp("b1", "seasonB", "")
	addEp("b2", "seasonB", "")

	s := testSnap([]model.Library{showsLib("shows")}, items...)
	rep := Analyze(s, Options{})
	got := findingsByCheck(rep, CheckLanguage)
	if len(got) != 2 {
		t.Fatalf("idioma episodios = %+v, quiero 2", got)
	}
	bySeries := map[string]Finding{}
	for _, f := range got {
		bySeries[f.ItemID] = f
	}
	if f := bySeries["showA"]; f.Reason != "episodios_sin_espanol" || !strings.Contains(f.Detail, "3 de 3") {
		t.Fatalf("showA inesperado: %+v", f)
	}
	if f := bySeries["showB"]; f.Reason != "episodios_sin_marcar" || !strings.Contains(f.Detail, "2 de 2") {
		t.Fatalf("showB inesperado: %+v", f)
	}
}

func TestIncomplete(t *testing.T) {
	missing := baseMovie("missing", "lib", "Incompleta", "/x/missing.mkv")
	missing.Images.Poster = ""
	missing.Year = nil
	missing.Summary = "Sinopsis"

	unidentified := baseMovie("unid", "lib", "Sin identificar", "/x/unid.mkv")
	unidentified.ExternalIDs = nil
	unidentified.Images.Poster = ""
	unidentified.Year = nil
	unidentified.Summary = ""

	s := testSnap([]model.Library{moviesLib("lib")}, missing, unidentified)
	rep := Analyze(s, Options{})
	got := findingsByCheck(rep, CheckIncomplete)
	if len(got) != 1 {
		t.Fatalf("fichas incompletas = %+v, quiero 1", got)
	}
	f := got[0]
	if f.ItemID != "missing" || f.Reason != "incompleta" || f.Detail != "Falta portada, año" {
		t.Fatalf("hallazgo inesperado: %+v", f)
	}
}

type fakeFS struct {
	sizes    map[string]int64
	statErrs map[string]error
	walks    map[string][]string
	walkErrs map[string]error
}

func (f *fakeFS) Stat(path string) (int64, bool, error) {
	if err := f.statErrs[path]; err != nil {
		return 0, false, err
	}
	if size, ok := f.sizes[path]; ok {
		return size, false, nil
	}
	return 0, false, fmt.Errorf("stat %s: %w", path, iofs.ErrNotExist)
}

func (f *fakeFS) Walk(root string, fn func(path string, size int64) error) error {
	if err := f.walkErrs[root]; err != nil {
		return err
	}
	for _, path := range f.walks[root] {
		if err := fn(path, f.sizes[path]); err != nil {
			return err
		}
	}
	return nil
}

func TestAnalyzeFilesDiskChecks(t *testing.T) {
	lib := moviesLib("lib")
	lib.Paths = []string{"/root1"}
	missing := baseMovie("missing", "lib", "Missing", "/root1/missing.mkv")
	deleted := baseMovie("deleted", "lib", "Deleted", "/root1/deleted.mkv")
	empty := baseMovie("empty", "lib", "Empty", "/root1/empty.mkv")
	cut := baseMovie("cut", "lib", "Cut", "/root1/cut.mkv")
	cut.Media[0].Parts[0].SizeBytes = i64(1000)
	ok := baseMovie("ok", "lib", "Ok", "/root1/ok.mkv")

	s := testSnap([]model.Library{lib}, missing, deleted, empty, cut, ok)
	base := Analyze(s, Options{})
	fsys := &fakeFS{
		sizes: map[string]int64{
			"/root1/empty.mkv": 0,
			"/root1/cut.mkv":   100,
			"/root1/ok.mkv":    1000,
		},
		statErrs: map[string]error{
			"/root1/deleted.mkv": errors.New("no se debe consultar"),
		},
		walks: map[string][]string{
			"/root1": {
				"/root1/ok.mkv",
				"/root1/peli.mkv",
				"/root1/peli.srt",
				"/root1/.@eaDir/x.mkv",
				"/root1/#recycle/x.mkv",
				"/root1/sub/.hidden/x.mkv",
			},
		},
	}
	opts := Options{Deleted: []string{"/root1/deleted.mkv"}}
	rep, err := AnalyzeFiles(context.Background(), s, base, fsys, opts)
	if err != nil {
		t.Fatalf("AnalyzeFiles error: %v", err)
	}
	if rep.Files != FilesOK || rep.Error != "" {
		t.Fatalf("Files = %q Error = %q", rep.Files, rep.Error)
	}

	gotMissing := findingsByCheck(rep, CheckMissing)
	if len(gotMissing) != 1 || gotMissing[0].ItemID != "missing" || gotMissing[0].Reason != "no_existe" {
		t.Fatalf("perdidos = %+v", gotMissing)
	}
	for _, f := range gotMissing {
		if f.ItemID == "deleted" {
			t.Fatalf("la ruta borrada se señaló como perdida: %+v", f)
		}
	}

	broken := findingsByCheck(rep, CheckBroken)
	if len(broken) != 2 {
		t.Fatalf("rotos = %+v, quiero 2", broken)
	}
	brokenByID := map[string]Finding{}
	for _, f := range broken {
		brokenByID[f.ItemID] = f
	}
	if f := brokenByID["empty"]; f.Reason != "vacio" || len(f.Paths) != 1 || f.Paths[0] != "/root1/empty.mkv" {
		t.Fatalf("vacio inesperado: %+v", f)
	}
	if f := brokenByID["cut"]; f.Reason != "tamano" || len(f.Paths) != 1 || f.Paths[0] != "/root1/cut.mkv" {
		t.Fatalf("tamano inesperado: %+v", f)
	}

	orphans := findingsByCheck(rep, CheckOrphan)
	if len(orphans) != 1 {
		t.Fatalf("huérfanos = %+v, quiero 1", orphans)
	}
	f := orphans[0]
	if f.ItemID != "" || f.LibraryID != "lib" || f.Reason != "sin_ficha" || len(f.Paths) != 1 || f.Paths[0] != "/root1/peli.mkv" {
		t.Fatalf("huérfano inesperado: %+v", f)
	}
}

func TestAnalyzeFilesWalkErrorContinues(t *testing.T) {
	lib := moviesLib("lib")
	lib.Paths = []string{"/bad", "/good"}
	s := testSnap([]model.Library{lib})
	base := Analyze(s, Options{})
	fsys := &fakeFS{
		walkErrs: map[string]error{"/bad": errors.New("permiso denegado")},
		walks:    map[string][]string{"/good": {"/good/orphan.mkv"}},
	}
	rep, err := AnalyzeFiles(context.Background(), s, base, fsys, Options{})
	if err != nil {
		t.Fatalf("error devuelto: %v", err)
	}
	if rep.Files != FilesError {
		t.Fatalf("Files = %q, quiero error", rep.Files)
	}
	if !strings.Contains(rep.Error, "/bad") || !strings.Contains(rep.Error, "permiso denegado") {
		t.Fatalf("Error = %q", rep.Error)
	}
	orphans := findingsByCheck(rep, CheckOrphan)
	if len(orphans) != 1 || orphans[0].Paths[0] != "/good/orphan.mkv" {
		t.Fatalf("huérfanos = %+v", orphans)
	}
}

func TestAnalyzeFilesStatErrors(t *testing.T) {
	lib := moviesLib("lib")
	var items []model.Item
	statErrs := map[string]error{}
	for i := 1; i <= 4; i++ {
		path := fmt.Sprintf("/deny/%d.mkv", i)
		items = append(items, baseMovie(fmt.Sprintf("m%d", i), "lib", "Peli", path))
		statErrs[path] = errors.New("permiso denegado")
	}
	s := testSnap([]model.Library{lib}, items...)
	base := Analyze(s, Options{})
	rep, err := AnalyzeFiles(context.Background(), s, base, &fakeFS{statErrs: statErrs}, Options{})
	if err != nil {
		t.Fatalf("error devuelto: %v", err)
	}
	if rep.Files != FilesError {
		t.Fatalf("Files = %q, quiero error", rep.Files)
	}
	if !strings.Contains(rep.Error, "4") ||
		!strings.Contains(rep.Error, "/deny/1.mkv") ||
		!strings.Contains(rep.Error, "/deny/2.mkv") ||
		!strings.Contains(rep.Error, "/deny/3.mkv") {
		t.Fatalf("Error = %q", rep.Error)
	}
	if got := findingsByCheck(rep, CheckMissing); len(got) != 0 {
		t.Fatalf("un error de permisos no debe ser perdido: %+v", got)
	}
}

func TestAnalyzeFilesPreservesBaseAndOrder(t *testing.T) {
	lib := moviesLib("lib")
	lib.Paths = []string{"/r"}
	unid := baseMovie("m-unid", "lib", "Sin id", "/r/unid.mkv")
	unid.ExternalIDs = nil
	low := baseMovie("m-low", "lib", "Baja", "/r/low.mkv")
	low.Media[0].Width = i64(720)
	low.Media[0].Height = i64(576)
	title := baseMovie("m-title", "lib", "Amanecer de esperanza", "/r/Dark Victory (2020)/Dark Victory.mkv")
	title.Year = i64(2020)
	title.OriginalTitle = ""
	title.SortTitle = "amanecer de esperanza"
	missing := baseMovie("m-missing", "lib", "Missing", "/r/missing.mkv")
	ok := baseMovie("m-ok", "lib", "Ok", "/r/ok.mkv")

	s := testSnap([]model.Library{lib}, unid, low, title, missing, ok)
	base := Analyze(s, Options{})

	beforeFindings := cloneFindings(base.Findings)
	beforeCounts := make(map[Check]int, len(base.Counts))
	for k, v := range base.Counts {
		beforeCounts[k] = v
	}
	beforeFiles := base.Files
	beforeError := base.Error
	beforeCheckedAt := base.CheckedAt

	fsys := &fakeFS{
		sizes: map[string]int64{"/r/unid.mkv": 1000, "/r/low.mkv": 1000, "/r/Dark Victory (2020)/Dark Victory.mkv": 1000, "/r/ok.mkv": 1000},
		walks: map[string][]string{"/r": {"/r/orphan.mkv"}},
	}
	rep, err := AnalyzeFiles(context.Background(), s, base, fsys, Options{})
	if err != nil {
		t.Fatalf("AnalyzeFiles error: %v", err)
	}

	if !reflect.DeepEqual(base.Findings, beforeFindings) ||
		!reflect.DeepEqual(base.Counts, beforeCounts) ||
		base.Files != beforeFiles || base.Error != beforeError || !base.CheckedAt.Equal(beforeCheckedAt) {
		t.Fatal("base fue modificada")
	}

	if len(rep.Findings) != 5 {
		t.Fatalf("Findings = %+v, quiero 5", rep.Findings)
	}
	wantChecks := []Check{CheckUnidentified, CheckTitle, CheckMissing, CheckOrphan, CheckLowRes}
	for i, want := range wantChecks {
		if rep.Findings[i].Check != want {
			t.Fatalf("Findings[%d].Check = %q, quiero %q", i, rep.Findings[i].Check, want)
		}
	}

	if len(rep.Counts) != len(allChecks) {
		t.Fatalf("Counts tiene %d claves", len(rep.Counts))
	}
	sum := 0
	for _, c := range allChecks {
		v, ok := rep.Counts[c]
		if !ok {
			t.Fatalf("falta la clave %q en Counts", c)
		}
		sum += v
	}
	if sum != len(rep.Findings) {
		t.Fatalf("suma de Counts = %d, hallazgos = %d", sum, len(rep.Findings))
	}

	for i := 0; i < len(rep.Findings); i++ {
		for j := i + 1; j < len(rep.Findings); j++ {
			a, b := rep.Findings[i], rep.Findings[j]
			if checkOrder(a.Check) > checkOrder(b.Check) {
				t.Fatalf("desorden de Check: %+v antes de %+v", a, b)
			}
			if a.Check == b.Check && a.LibraryID > b.LibraryID {
				t.Fatalf("desorden de LibraryID: %+v antes de %+v", a, b)
			}
			if a.Check == b.Check && a.LibraryID == b.LibraryID && a.ItemID > b.ItemID {
				t.Fatalf("desorden de ItemID: %+v antes de %+v", a, b)
			}
			if a.Check == b.Check && a.LibraryID == b.LibraryID && a.ItemID == b.ItemID && firstPath(a) > firstPath(b) {
				t.Fatalf("desorden de ruta: %+v antes de %+v", a, b)
			}
		}
	}
}

func TestDeletedVersions(t *testing.T) {
	t.Run("copia borrada fuera de duplicados y perdido", func(t *testing.T) {
		lib := moviesLib("lib")
		lib.Paths = []string{"/x"}
		m1 := baseMovie("m1", "lib", "Uno", "/x/a.mkv")
		m2 := baseMovie("m2", "lib", "Dos", "/x/b.mkv")
		m1.ExternalIDs["imdb"] = "tt5555555"
		m2.ExternalIDs["imdb"] = "tt5555555"

		s := testSnap([]model.Library{lib}, m1, m2)
		opts := Options{Deleted: []string{"/x/b.mkv"}}
		base := Analyze(s, opts)
		if got := findingsByCheck(base, CheckDuplicate); len(got) != 0 {
			t.Fatalf("duplicados = %+v, quiero 0", got)
		}

		fsys := &fakeFS{
			sizes: map[string]int64{"/x/a.mkv": 1000},
			walks: map[string][]string{"/x": {"/x/b.mkv"}},
		}
		rep, err := AnalyzeFiles(context.Background(), s, base, fsys, opts)
		if err != nil {
			t.Fatalf("AnalyzeFiles error: %v", err)
		}
		if got := findingsByCheck(rep, CheckDuplicate); len(got) != 0 {
			t.Fatalf("duplicados = %+v, quiero 0", got)
		}
		if got := findingsByCheck(rep, CheckMissing); len(got) != 0 {
			t.Fatalf("perdidos = %+v, quiero 0", got)
		}
		if got := findingsByCheck(rep, CheckOrphan); len(got) != 0 {
			t.Fatalf("huérfanos = %+v, quiero 0", got)
		}
	})

	t.Run("version borrada fuera de grupo de versiones", func(t *testing.T) {
		m := baseMovie("m1", "lib", "Peli", "/x/v1.mkv")
		m.Media = []model.MediaVersion{
			newMedia("v1", i64(1920), i64(1080), newPart("/x/v1.mkv")),
			newMedia("v2", i64(1920), i64(1080), newPart("/x/v2.mkv")),
		}
		s := testSnap([]model.Library{moviesLib("lib")}, m)
		rep := Analyze(s, Options{Deleted: []string{"/x/v2.mkv"}})
		if got := findingsByCheck(rep, CheckDuplicate); len(got) != 0 {
			t.Fatalf("duplicados = %+v, quiero 0", got)
		}
	})

	t.Run("parte borrada ausente no cuenta como perdida", func(t *testing.T) {
		m := baseMovie("m1", "lib", "Peli", "/x/present.mkv")
		m.Media = []model.MediaVersion{
			newMedia("v1", i64(1920), i64(1080),
				newPart("/x/deleted.mkv"),
				newPart("/x/present.mkv"),
			),
		}
		s := testSnap([]model.Library{moviesLib("lib")}, m)
		opts := Options{Deleted: []string{"/x/deleted.mkv"}}
		base := Analyze(s, opts)
		fsys := &fakeFS{sizes: map[string]int64{"/x/present.mkv": 1000}}
		rep, err := AnalyzeFiles(context.Background(), s, base, fsys, opts)
		if err != nil {
			t.Fatalf("AnalyzeFiles error: %v", err)
		}
		if got := findingsByCheck(rep, CheckMissing); len(got) != 0 {
			t.Fatalf("perdidos = %+v, quiero 0", got)
		}
	})

	t.Run("pelicula sin versiones no se senala", func(t *testing.T) {
		m := baseMovie("m1", "lib", "Peli", "/x/only.mkv")
		m.ExternalIDs = nil
		m.Images.Poster = ""
		m.Year = nil
		m.Summary = ""
		m.Media[0].Parts[0].Streams = nil
		s := testSnap([]model.Library{moviesLib("lib")}, m)
		opts := Options{Deleted: []string{"/x/only.mkv"}}
		rep := Analyze(s, opts)
		if len(rep.Findings) != 0 {
			t.Fatalf("hallazgos = %+v, quiero 0", rep.Findings)
		}
	})
}

func TestAnalyzeFilesCanceled(t *testing.T) {
	s := testSnap([]model.Library{moviesLib("lib")}, baseMovie("m", "lib", "Peli", "/r/m.mkv"))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := AnalyzeFiles(ctx, s, Analyze(s, Options{}), &fakeFS{}, Options{})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, quiero context.Canceled", err)
	}
}

func TestOSFS(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "file.mkv")
	content := []byte("hola")
	if err := os.WriteFile(file, content, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}

	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "outside.mkv"), []byte("xx"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}

	fsys := OSFS{}
	size, isDir, err := fsys.Stat(file)
	if err != nil || size != int64(len(content)) || isDir {
		t.Fatalf("Stat(fichero) = %d, %v, %v", size, isDir, err)
	}
	_, isDir, err = fsys.Stat(root)
	if err != nil || !isDir {
		t.Fatalf("Stat(carpeta) = %v, %v; quiero isDir=true sin error", isDir, err)
	}
	_, _, err = fsys.Stat(filepath.Join(root, "no-existe.mkv"))
	if !errors.Is(err, iofs.ErrNotExist) {
		t.Fatalf("Stat(inexistente) err = %v, quiero fs.ErrNotExist", err)
	}

	found := map[string]int64{}
	err = fsys.Walk(root, func(path string, size int64) error {
		found[path] = size
		return nil
	})
	if err != nil {
		t.Fatalf("Walk error: %v", err)
	}
	if len(found) != 1 {
		t.Fatalf("Walk encontró %v, quiero solo %s", found, file)
	}
	if size, ok := found[file]; !ok || size != int64(len(content)) {
		t.Fatalf("Walk no encontró %s con tamaño %d: %v", file, len(content), found)
	}
}

func TestOSFSWalkContinuesAfterUnreadableDir(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("las pruebas como root ignoran los permisos de lectura")
	}
	root := t.TempDir()
	denied := filepath.Join(root, "a-denegada")
	recycle := filepath.Join(root, "#recycle")
	if err := os.Mkdir(denied, 0o000); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(recycle, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(denied, 0o700)
		_ = os.Chmod(recycle, 0o700)
	})
	goodDir := filepath.Join(root, "z")
	if err := os.Mkdir(goodDir, 0o755); err != nil {
		t.Fatal(err)
	}
	good := filepath.Join(goodDir, "pelicula.mkv")
	if err := os.WriteFile(good, []byte("video"), 0o644); err != nil {
		t.Fatal(err)
	}

	fsys := OSFS{}
	found := map[string]int64{}
	err := fsys.Walk(root, func(path string, size int64) error {
		found[path] = size
		return nil
	})
	if err == nil {
		t.Fatal("Walk debía devolver el error del directorio ilegible")
	}
	if !strings.Contains(err.Error(), denied) {
		t.Fatalf("error = %v; se esperaba la ruta %s", err, denied)
	}
	if strings.Contains(err.Error(), recycle) {
		t.Fatalf("error = %v; #recycle debía ignorarse sin bajarse a él", err)
	}
	if _, ok := found[good]; !ok {
		t.Fatalf("Walk no encontró %s tras el directorio ilegible: %v", good, found)
	}

	root2 := t.TempDir()
	denied2 := filepath.Join(root2, "a-denegada")
	if err := os.Mkdir(denied2, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(denied2, 0o700) })
	orphanDir := filepath.Join(root2, "z")
	if err := os.Mkdir(orphanDir, 0o755); err != nil {
		t.Fatal(err)
	}
	orphan := filepath.Join(orphanDir, "huerfano.mkv")
	if err := os.WriteFile(orphan, []byte("video"), 0o644); err != nil {
		t.Fatal(err)
	}
	lib := moviesLib("lib")
	lib.Paths = []string{root2}
	snap := testSnap([]model.Library{lib})
	rep, err := AnalyzeFiles(context.Background(), snap, nil, OSFS{}, Options{})
	if err != nil {
		t.Fatalf("AnalyzeFiles: %v", err)
	}
	if rep.Files != FilesError {
		t.Fatalf("Files = %q; se esperaba error", rep.Files)
	}
	orphans := findingsByCheck(rep, CheckOrphan)
	if len(orphans) != 1 || len(orphans[0].Paths) != 1 || orphans[0].Paths[0] != orphan {
		t.Fatalf("huérfanos = %+v; se esperaba %s", orphans, orphan)
	}
}
