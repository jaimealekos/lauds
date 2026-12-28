package compression_test

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"lauds/common/model"
	"lauds/modules/scriptorium/compression"
)

func i64(v int64) *int64     { return &v }
func f64(v float64) *float64 { return &v }

func params() compression.Params {
	return compression.Params{
		EfficientCodecs: []string{"hevc", "av1", "vp9"},
		TargetBPP: map[string]float64{
			"2160p": 0.0479,
			"1080p": 0.0479,
			"720p":  0.0532,
			"sd":    0.0484,
		},
		MinSizeBytes:     100 * 1024 * 1024,
		MinSavingBytes:   50 * 1024 * 1024,
		AudioBitsPerChan: 128000,
		FPSPerMegapixel:  2.0,
	}
}

func validVersion(id string) model.MediaVersion {
	return model.MediaVersion{
		ID:         id,
		DurationMs: i64(7_200_000),
		Width:      i64(1920),
		Height:     i64(1080),
		FrameRate:  f64(24),
		VideoCodec: "h264",
		SizeBytes:  i64(int64(8) * 1024 * 1024 * 1024),
		Parts: []model.MediaPart{
			{
				ID:        id + "-p1",
				Path:      "/media/" + id + ".mkv",
				Index:     1,
				SizeBytes: i64(int64(8) * 1024 * 1024 * 1024),
				Streams: []model.Stream{
					{Kind: model.StreamAudio, Bitrate: i64(640000)},
				},
			},
		},
	}
}

func movie(id, title string, v model.MediaVersion) model.Item {
	return model.Item{
		ID:        id,
		LibraryID: "lib1",
		Kind:      model.KindMovie,
		Title:     title,
		Year:      i64(2020),
		Media:     []model.MediaVersion{v},
	}
}

func snapshot(items ...model.Item) *model.Snapshot {
	return &model.Snapshot{Items: items}
}

func closeEnough(got, want float64) bool {
	if got == want {
		return true
	}
	scale := math.Max(math.Abs(got), math.Abs(want))
	return math.Abs(got-want) <= 1e-9*scale
}

func requireClose(t *testing.T, name string, got, want float64) {
	t.Helper()
	if !closeEnough(got, want) {
		t.Errorf("%s = %v, se esperaba %v", name, got, want)
	}
}

func TestMovieCandidate(t *testing.T) {
	p := params()
	s := snapshot(movie("movie1", "Una película", validVersion("v1")))

	got := compression.Analyze(s, p, compression.Exclusions{})
	if got.Examined != 1 {
		t.Fatalf("Examined = %d, se esperaba 1", got.Examined)
	}
	if len(got.Discarded) != 0 {
		t.Fatalf("Discarded = %v, se esperaba vacío", got.Discarded)
	}
	if len(got.Candidates) != 1 {
		t.Fatalf("Candidates = %d, se esperaba 1", len(got.Candidates))
	}
	c := got.Candidates[0]

	// Cálculos a mano:
	// tamaño = 8 GiB = 8 * 1024^3 = 8 589 934 592 bytes.
	// duración = 7200 s; bitrate total = round(8 589 934 592 * 8 / 7200) = 9 544 372.
	// audio = 640 000; vídeo = 9 544 372 - 640 000 = 8 904 372.
	// píxeles = 1920 * 1080 = 2 073 600; píxeles*fps = 49 766 400.
	// bpp = 8 904 372 / 49 766 400.
	// estimado = round((0.0479 * 49 766 400 + 640 000) * 7200 / 8) = 2 721 429 504.
	// ahorro = 8 589 934 592 - 2 721 429 504 = 5 868 505 088.
	// encode = (7200 * 24) * (2 073 600 / 1e6) / 2.0 = 179 159.04.
	const sizeBytes = int64(8589934592)
	const videoBits = int64(8904372)
	const estimated = int64(2721429504)
	const saving = int64(5868505088)
	const encode = 179159.04

	if c.ItemID != "movie1" || c.MediaID != "v1" || c.LibraryID != "lib1" {
		t.Errorf("identificadores inesperados: %+v", c)
	}
	if c.Kind != "movie" || c.Title != "Una película" {
		t.Errorf("Kind/Title = %q/%q", c.Kind, c.Title)
	}
	if c.Year == nil || *c.Year != 2020 {
		t.Errorf("Year = %v, se esperaba 2020", c.Year)
	}
	if len(c.Paths) != 1 || c.Paths[0] != "/media/v1.mkv" {
		t.Errorf("Paths = %v", c.Paths)
	}
	if c.Codec != "h264" || c.Width != 1920 || c.Height != 1080 {
		t.Errorf("Codec/Width/Height = %q/%d/%d", c.Codec, c.Width, c.Height)
	}
	requireClose(t, "FPS", c.FPS, 24)
	requireClose(t, "DurationS", c.DurationS, 7200)
	if c.SizeBytes != sizeBytes {
		t.Errorf("SizeBytes = %d, se esperaba %d", c.SizeBytes, sizeBytes)
	}
	if c.AudioBitsPerS != 640000 {
		t.Errorf("AudioBitsPerS = %d", c.AudioBitsPerS)
	}
	if c.VideoBitsPerS != videoBits {
		t.Errorf("VideoBitsPerS = %d, se esperaba %d", c.VideoBitsPerS, videoBits)
	}
	requireClose(t, "BPP", c.BPP, float64(videoBits)/(1920.0*1080.0*24.0))
	if c.Class != "1080p" {
		t.Errorf("Class = %q, se esperaba 1080p", c.Class)
	}
	requireClose(t, "TargetBPP", c.TargetBPP, 0.0479)
	if c.EstimatedBytes != estimated {
		t.Errorf("EstimatedBytes = %d, se esperaba %d", c.EstimatedBytes, estimated)
	}
	if c.SavingBytes != saving {
		t.Errorf("SavingBytes = %d, se esperaba %d", c.SavingBytes, saving)
	}
	requireClose(t, "SavingRatio", c.SavingRatio, float64(saving)/float64(sizeBytes))
	requireClose(t, "EncodeSeconds", c.EncodeSeconds, encode)
	requireClose(t, "Score", c.Score, float64(saving)/encode)
}

func TestEfficientCodecCaseInsensitive(t *testing.T) {
	v := validVersion("v1")
	v.VideoCodec = "HEVC"
	got := compression.Analyze(snapshot(movie("m1", "Peli", v)), params(), compression.Exclusions{})
	if len(got.Candidates) != 0 {
		t.Fatalf("Candidates = %d, se esperaba 0", len(got.Candidates))
	}
	if got.Discarded["efficient_codec"] != 1 {
		t.Errorf("Discarded = %v, se esperaba efficient_codec=1", got.Discarded)
	}
	if got.Examined != 1 {
		t.Errorf("Examined = %d, se esperaba 1", got.Examined)
	}
}

func TestTooSmall(t *testing.T) {
	v := validVersion("v1")
	v.SizeBytes = i64(10 * 1024 * 1024)
	v.Parts[0].SizeBytes = i64(10 * 1024 * 1024)
	got := compression.Analyze(snapshot(movie("m1", "Peli", v)), params(), compression.Exclusions{})
	if got.Discarded["too_small"] != 1 {
		t.Errorf("Discarded = %v, se esperaba too_small=1", got.Discarded)
	}
	if len(got.Candidates) != 0 {
		t.Errorf("Candidates = %d, se esperaba 0", len(got.Candidates))
	}
}

func TestBelowTarget(t *testing.T) {
	// 2 700 000 000 bytes en 7200 s dan bitrate total 3 000 000 y vídeo
	// 2 360 000; bpp = 2 360 000 / 49 766 400 ≈ 0.04742 ≤ 0.0479.
	v := validVersion("v1")
	v.SizeBytes = i64(2_700_000_000)
	v.Parts[0].SizeBytes = i64(2_700_000_000)
	got := compression.Analyze(snapshot(movie("m1", "Peli", v)), params(), compression.Exclusions{})
	if got.Discarded["below_target"] != 1 {
		t.Errorf("Discarded = %v, se esperaba below_target=1", got.Discarded)
	}
	if len(got.Candidates) != 0 {
		t.Errorf("Candidates = %d, se esperaba 0", len(got.Candidates))
	}
}

func TestNoParts(t *testing.T) {
	v := validVersion("v1")
	v.Parts = nil
	v.Width = nil // también falta metadato: no_parts debe ganar
	got := compression.Analyze(snapshot(movie("m1", "Peli", v)), params(), compression.Exclusions{})
	if got.Discarded["no_parts"] != 1 || len(got.Discarded) != 1 {
		t.Errorf("Discarded = %v, se esperaba sólo no_parts=1", got.Discarded)
	}
	if len(got.Candidates) != 0 {
		t.Errorf("Candidates = %d, se esperaba 0", len(got.Candidates))
	}
}

func TestInconsistentBitrate(t *testing.T) {
	v := validVersion("v1")
	v.Parts[0].Streams = []model.Stream{
		{Kind: model.StreamAudio, Bitrate: i64(100_000_000)},
	}
	got := compression.Analyze(snapshot(movie("m1", "Peli", v)), params(), compression.Exclusions{})
	if got.Discarded["inconsistent_bitrate"] != 1 || len(got.Discarded) != 1 {
		t.Errorf("Discarded = %v, se esperaba sólo inconsistent_bitrate=1", got.Discarded)
	}
	if len(got.Candidates) != 0 {
		t.Errorf("Candidates = %d, se esperaba 0", len(got.Candidates))
	}
}

func TestSmallSaving(t *testing.T) {
	// Estima 2 721 429 504 bytes; 10 MiB más deja un ahorro menor que
	// MinSavingBytes (50 MiB) con BPP todavía por encima del objetivo.
	const size = int64(2_731_915_264)
	v := validVersion("v1")
	v.SizeBytes = i64(size)
	v.Parts[0].SizeBytes = i64(size)
	got := compression.Analyze(snapshot(movie("m1", "Peli", v)), params(), compression.Exclusions{})
	if got.Discarded["small_saving"] != 1 || len(got.Discarded) != 1 {
		t.Errorf("Discarded = %v, se esperaba sólo small_saving=1", got.Discarded)
	}
	if len(got.Candidates) != 0 {
		t.Errorf("Candidates = %d, se esperaba 0", len(got.Candidates))
	}
}

func TestDiscardReasonOrder(t *testing.T) {
	t.Run("efficient_codec antes que too_small", func(t *testing.T) {
		v := validVersion("v1")
		v.VideoCodec = "HEVC"
		v.SizeBytes = i64(10 * 1024 * 1024)
		v.Parts[0].SizeBytes = i64(10 * 1024 * 1024)
		got := compression.Analyze(snapshot(movie("m1", "Peli", v)), params(), compression.Exclusions{})
		if got.Discarded["efficient_codec"] != 1 || len(got.Discarded) != 1 {
			t.Errorf("Discarded = %v, se esperaba sólo efficient_codec=1", got.Discarded)
		}
	})
	t.Run("missing_metadata antes que efficient_codec", func(t *testing.T) {
		v := validVersion("v1")
		v.FrameRate = nil
		v.VideoCodec = "HEVC"
		got := compression.Analyze(snapshot(movie("m1", "Peli", v)), params(), compression.Exclusions{})
		if got.Discarded["missing_metadata"] != 1 || len(got.Discarded) != 1 {
			t.Errorf("Discarded = %v, se esperaba sólo missing_metadata=1", got.Discarded)
		}
	})
	t.Run("too_small antes que below_target", func(t *testing.T) {
		v := validVersion("v1")
		v.SizeBytes = i64(10 * 1024 * 1024)
		v.Parts[0].SizeBytes = i64(10 * 1024 * 1024)
		got := compression.Analyze(snapshot(movie("m1", "Peli", v)), params(), compression.Exclusions{})
		if got.Discarded["too_small"] != 1 || len(got.Discarded) != 1 {
			t.Errorf("Discarded = %v, se esperaba sólo too_small=1", got.Discarded)
		}
	})
}

func TestMissingFrameRate(t *testing.T) {
	v := validVersion("v1")
	v.FrameRate = nil
	got := compression.Analyze(snapshot(movie("m1", "Peli", v)), params(), compression.Exclusions{})
	if got.Discarded["missing_metadata"] != 1 {
		t.Errorf("Discarded = %v, se esperaba missing_metadata=1", got.Discarded)
	}
	if len(got.Candidates) != 0 {
		t.Errorf("Candidates = %d, se esperaba 0", len(got.Candidates))
	}
}

func TestAudioChannelsWithoutBitrate(t *testing.T) {
	v := validVersion("v1")
	v.Parts[0].Streams = []model.Stream{
		{Kind: model.StreamAudio, Channels: i64(6), Bitrate: nil},
	}
	got := compression.Analyze(snapshot(movie("m1", "Peli", v)), params(), compression.Exclusions{})
	if len(got.Candidates) != 1 {
		t.Fatalf("Candidates = %d, se esperaba 1 (Discarded=%v)", len(got.Candidates), got.Discarded)
	}
	if got.Candidates[0].AudioBitsPerS != 6*128000 {
		t.Errorf("AudioBitsPerS = %d, se esperaba %d", got.Candidates[0].AudioBitsPerS, 6*128000)
	}
}

func TestAudioFallbackToVersionChannels(t *testing.T) {
	v := validVersion("v1")
	v.AudioChannels = nil
	v.Parts[0].Streams = nil
	got := compression.Analyze(snapshot(movie("m1", "Peli", v)), params(), compression.Exclusions{})
	if len(got.Candidates) != 1 {
		t.Fatalf("Candidates = %d, se esperaba 1 (Discarded=%v)", len(got.Candidates), got.Discarded)
	}
	if got.Candidates[0].AudioBitsPerS != 2*128000 {
		t.Errorf("AudioBitsPerS = %d, se esperaba %d", got.Candidates[0].AudioBitsPerS, 2*128000)
	}
}

func TestResolutionClasses(t *testing.T) {
	cases := []struct {
		name      string
		width     int64
		height    int64
		sizeBytes int64
		class     string
		target    float64
	}{
		{"2160p", 3840, 2160, int64(16) * 1024 * 1024 * 1024, "2160p", 0.0479},
		{"720p", 1280, 720, int64(8) * 1024 * 1024 * 1024, "720p", 0.0532},
		{"sd", 1024, 576, int64(8) * 1024 * 1024 * 1024, "sd", 0.0484},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v := validVersion("v1")
			v.Width = i64(tc.width)
			v.Height = i64(tc.height)
			v.SizeBytes = i64(tc.sizeBytes)
			v.Parts[0].SizeBytes = i64(tc.sizeBytes)
			got := compression.Analyze(snapshot(movie("m1", "Peli", v)), params(), compression.Exclusions{})
			if len(got.Candidates) != 1 {
				t.Fatalf("Candidates = %d, se esperaba 1 (Discarded=%v)", len(got.Candidates), got.Discarded)
			}
			c := got.Candidates[0]
			if c.Class != tc.class {
				t.Errorf("Class = %q, se esperaba %q", c.Class, tc.class)
			}
			requireClose(t, "TargetBPP", c.TargetBPP, tc.target)
		})
	}
}

func TestEpisodeTitle(t *testing.T) {
	show := model.Item{ID: "show1", Kind: model.KindShow, Title: "Serie"}
	season := model.Item{ID: "season1", Kind: model.KindSeason, ParentID: "show1", Index: i64(1)}
	episode := model.Item{
		ID:        "ep1",
		Kind:      model.KindEpisode,
		ParentID:  "season1",
		Index:     i64(5),
		Title:     "Piloto",
		Year:      i64(2019),
		LibraryID: "lib1",
		Media:     []model.MediaVersion{validVersion("v1")},
	}
	got := compression.Analyze(snapshot(show, season, episode), params(), compression.Exclusions{})
	if got.Examined != 1 {
		t.Fatalf("Examined = %d, se esperaba 1", got.Examined)
	}
	if len(got.Candidates) != 1 {
		t.Fatalf("Candidates = %d, se esperaba 1 (Discarded=%v)", len(got.Candidates), got.Discarded)
	}
	if want := "Serie · T01E05 · Piloto"; got.Candidates[0].Title != want {
		t.Errorf("Title = %q, se esperaba %q", got.Candidates[0].Title, want)
	}
	if got.Candidates[0].Kind != "episode" {
		t.Errorf("Kind = %q, se esperaba episode", got.Candidates[0].Kind)
	}
}

func TestTwoParts(t *testing.T) {
	v := validVersion("v1")
	v.DurationMs = nil
	v.SizeBytes = i64(1) // debe preferirse la suma de las partes
	v.Parts = []model.MediaPart{
		{
			ID:         "p2",
			Path:       "/media/part2.mkv",
			Index:      2,
			SizeBytes:  i64(int64(4) * 1024 * 1024 * 1024),
			DurationMs: i64(3_600_000),
		},
		{
			ID:         "p1",
			Path:       "/media/part1.mkv",
			Index:      1,
			SizeBytes:  i64(int64(4) * 1024 * 1024 * 1024),
			DurationMs: i64(3_600_000),
			Streams: []model.Stream{
				{Kind: model.StreamAudio, Bitrate: i64(640000)},
			},
		},
	}
	got := compression.Analyze(snapshot(movie("m1", "Peli", v)), params(), compression.Exclusions{})
	if len(got.Candidates) != 1 {
		t.Fatalf("Candidates = %d, se esperaba 1 (Discarded=%v)", len(got.Candidates), got.Discarded)
	}
	c := got.Candidates[0]
	if c.SizeBytes != int64(8)*1024*1024*1024 {
		t.Errorf("SizeBytes = %d, se esperaba 8 GiB", c.SizeBytes)
	}
	requireClose(t, "DurationS", c.DurationS, 7200)
	if c.AudioBitsPerS != 640000 {
		t.Errorf("AudioBitsPerS = %d, se esperaba 640000 (primera parte por Index)", c.AudioBitsPerS)
	}
	if c.EstimatedBytes != 2721429504 {
		t.Errorf("EstimatedBytes = %d, se esperaba 2721429504", c.EstimatedBytes)
	}
	if c.SavingBytes != 5868505088 {
		t.Errorf("SavingBytes = %d, se esperaba 5868505088", c.SavingBytes)
	}
	wantPaths := []string{"/media/part1.mkv", "/media/part2.mkv"}
	if len(c.Paths) != len(wantPaths) {
		t.Fatalf("Paths = %v, se esperaba %v", c.Paths, wantPaths)
	}
	for i := range wantPaths {
		if c.Paths[i] != wantPaths[i] {
			t.Errorf("Paths[%d] = %q, se esperaba %q", i, c.Paths[i], wantPaths[i])
		}
	}
}

func TestSortingByScore(t *testing.T) {
	const gib = int64(1024 * 1024 * 1024)
	makeMovie := func(id string, gibibytes int64) model.Item {
		v := validVersion("v-" + id)
		size := gibibytes * gib
		v.SizeBytes = i64(size)
		v.Parts[0].SizeBytes = i64(size)
		return movie(id, id, v)
	}
	high := makeMovie("high", 8)
	mid := makeMovie("mid", 5)
	low := makeMovie("low", 3)

	got := compression.Analyze(snapshot(mid, low, high), params(), compression.Exclusions{})
	if len(got.Candidates) != 3 {
		t.Fatalf("Candidates = %d, se esperaba 3 (Discarded=%v)", len(got.Candidates), got.Discarded)
	}
	wantOrder := []string{"high", "mid", "low"}
	for i, want := range wantOrder {
		if got.Candidates[i].ItemID != want {
			t.Errorf("Candidates[%d].ItemID = %q, se esperaba %q", i, got.Candidates[i].ItemID, want)
		}
	}
	if !(got.Candidates[0].Score > got.Candidates[1].Score && got.Candidates[1].Score > got.Candidates[2].Score) {
		t.Errorf("Scores no decrecientes: %v, %v, %v",
			got.Candidates[0].Score, got.Candidates[1].Score, got.Candidates[2].Score)
	}
}

func TestSortingTieBreakBySavingBytes(t *testing.T) {
	// Empate exacto por construcción: 7200 s/3000 s y 6e9/2.5e9 de ahorro
	// guardan la misma razón (12/5). El tamaño y la duración no se duplican.
	vHigh := validVersion("v-high")
	const highSize = int64(8_721_429_504)
	vHigh.SizeBytes = i64(highSize)
	vHigh.Parts[0].SizeBytes = i64(highSize)

	vLow := validVersion("v-low")
	const lowSize = int64(3_633_928_960)
	vLow.DurationMs = i64(3_000_000)
	vLow.SizeBytes = i64(lowSize)
	vLow.Parts[0].SizeBytes = i64(lowSize)
	vLow.Parts[0].DurationMs = i64(3_000_000)

	itemHigh := movie("z-high", "High", vHigh)
	itemLow := movie("a-low", "Low", vLow)

	got := compression.Analyze(snapshot(itemLow, itemHigh), params(), compression.Exclusions{})
	if len(got.Candidates) != 2 {
		t.Fatalf("Candidates = %d, se esperaba 2 (Discarded=%v)", len(got.Candidates), got.Discarded)
	}
	a, b := got.Candidates[0], got.Candidates[1]
	if a.SavingBytes != 6_000_000_000 || b.SavingBytes != 2_500_000_000 {
		t.Fatalf("SavingBytes = %d y %d, se esperaban 6e9 y 2.5e9", a.SavingBytes, b.SavingBytes)
	}
	if a.Score != b.Score {
		t.Fatalf("Score debería empatar exactamente: %v vs %v", a.Score, b.Score)
	}
	if a.ItemID != "z-high" || b.ItemID != "a-low" {
		t.Errorf("orden = %q, %q; se esperaba z-high (más ahorro) antes que a-low",
			a.ItemID, b.ItemID)
	}
}

func TestSortingTieBreakByItemID(t *testing.T) {
	v := validVersion("v1")
	itemB := movie("b-item", "B", v)
	itemA := movie("a-item", "A", v)

	got := compression.Analyze(snapshot(itemB, itemA), params(), compression.Exclusions{})
	if len(got.Candidates) != 2 {
		t.Fatalf("Candidates = %d, se esperaba 2 (Discarded=%v)", len(got.Candidates), got.Discarded)
	}
	a, b := got.Candidates[0], got.Candidates[1]
	if a.Score != b.Score || a.SavingBytes != b.SavingBytes {
		t.Fatalf("las dos versiones deberían empatar exactamente: Score %v/%v, SavingBytes %d/%d",
			a.Score, b.Score, a.SavingBytes, b.SavingBytes)
	}
	if a.ItemID != "a-item" || b.ItemID != "b-item" {
		t.Errorf("orden = %q, %q; se esperaba a-item antes que b-item", a.ItemID, b.ItemID)
	}
}

func TestIgnoredItemKinds(t *testing.T) {
	items := []model.Item{
		{ID: "s", Kind: model.KindShow, Title: "Serie", Media: []model.MediaVersion{validVersion("v1")}},
		{ID: "t", Kind: model.KindSeason, Title: "Temporada", Media: []model.MediaVersion{validVersion("v2")}},
		{ID: "tr", Kind: model.KindTrack, Title: "Pista", Media: []model.MediaVersion{validVersion("v3")}},
		{ID: "ex", Kind: model.KindExtra, Title: "Extra", Media: []model.MediaVersion{validVersion("v4")}},
	}
	got := compression.Analyze(snapshot(items...), params(), compression.Exclusions{})
	if got.Examined != 0 {
		t.Errorf("Examined = %d, se esperaba 0", got.Examined)
	}
	if len(got.Candidates) != 0 {
		t.Errorf("Candidates = %d, se esperaba 0", len(got.Candidates))
	}
	if len(got.Discarded) != 0 {
		t.Errorf("Discarded = %v, se esperaba vacío", got.Discarded)
	}
}

func TestTotalsAndNilSnapshot(t *testing.T) {
	const gib = int64(1024 * 1024 * 1024)
	vA := validVersion("vA")
	vA.SizeBytes = i64(8 * gib)
	vA.Parts[0].SizeBytes = i64(8 * gib)
	vB := validVersion("vB")
	vB.SizeBytes = i64(4 * gib)
	vB.Parts[0].SizeBytes = i64(4 * gib)

	got := compression.Analyze(snapshot(movie("m1", "A", vA), movie("m2", "B", vB)), params(), compression.Exclusions{})
	if len(got.Candidates) != 2 {
		t.Fatalf("Candidates = %d, se esperaba 2 (Discarded=%v)", len(got.Candidates), got.Discarded)
	}
	var wantSaving int64
	var wantEncode float64
	for _, c := range got.Candidates {
		wantSaving += c.SavingBytes
		wantEncode += c.EncodeSeconds
	}
	if got.TotalSavingBytes != wantSaving {
		t.Errorf("TotalSavingBytes = %d, se esperaba %d", got.TotalSavingBytes, wantSaving)
	}
	requireClose(t, "TotalEncodeSeconds", got.TotalEncodeSeconds, wantEncode)

	empty := compression.Analyze(nil, params(), compression.Exclusions{})
	if empty.Discarded == nil {
		t.Error("Discarded es nil en Analyze(nil)")
	}
	if len(empty.Discarded) != 0 || len(empty.Candidates) != 0 ||
		empty.Examined != 0 || empty.TotalSavingBytes != 0 || empty.TotalEncodeSeconds != 0 {
		t.Errorf("Analyze(nil) no está vacío: %+v", empty)
	}
	raw, err := json.Marshal(empty)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	if !strings.Contains(string(raw), `"candidates":[]`) {
		t.Errorf("Candidates vacío no serializa como []: %s", raw)
	}
}
