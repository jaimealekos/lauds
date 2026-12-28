package vigilia

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"lauds/common/model"
	"lauds/modules/vigilia/playback"
)

func TestWithSidecarSubtitlesAddsCandidates(t *testing.T) {
	dir := t.TempDir()
	videoPath := filepath.Join(dir, "Alien.mkv")
	if err := os.WriteFile(videoPath, []byte("video"), 0o644); err != nil {
		t.Fatalf("escribir vídeo: %v", err)
	}
	files := map[string]string{
		"alien.es.srt":            "es",
		"Alien.srt":               "",
		"Alien.es.srt":            "es",
		"Alien.en.forced.ass":     "en",
		"Alien.ES-ES.Forzado.vtt": "es",
		"Alien.eng.SDH.ssa":       "eng",
		"Alien.cc.srt":            "",
		"Alien.hi.srt":            "",
		"Alien.default.srt":       "",
		"Alien.special.srt":       "",
		"Alien.forced.SRT":        "",
		"Alien 3.srt":             "no",
		"Alien.bak.srt":           "no",
		"Alien.es.bak.srt":        "no",
		"Alien.fr.srt":            "no",
		"Otra.srt":                "no",
	}
	for name := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("sub"), 0o644); err != nil {
			t.Fatalf("escribir %s: %v", name, err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "Alien.dir.srt"), 0o755); err != nil {
		t.Fatalf("crear carpeta: %v", err)
	}
	if err := os.Symlink(filepath.Join(dir, "Alien.srt"), filepath.Join(dir, "Alien.link.srt")); err != nil {
		t.Fatalf("crear enlace: %v", err)
	}

	part := model.MediaPart{
		ID:   "plex:part:1",
		Path: videoPath,
		Streams: []model.Stream{
			{ID: "plex:stream:v", Kind: model.StreamVideo, Codec: "h264"},
			{ID: "plex:stream:sub", Kind: model.StreamSubtitle, Codec: "srt", ExternalPath: filepath.Join(dir, "Alien.fr.srt")},
		},
	}
	got := withSidecarSubtitles(part)
	if len(got.Streams) != len(part.Streams)+11 {
		t.Fatalf("pistas = %d; se esperaban %d", len(got.Streams), len(part.Streams)+11)
	}

	type want struct {
		language string
		forced   bool
		codec    string
	}
	expected := map[string]want{
		"alien.es.srt":            {"es", false, "srt"},
		"Alien.srt":               {"", false, "srt"},
		"Alien.es.srt":            {"es", false, "srt"},
		"Alien.en.forced.ass":     {"en", true, "ass"},
		"Alien.ES-ES.Forzado.vtt": {"es", true, "webvtt"},
		"Alien.eng.SDH.ssa":       {"eng", false, "ssa"},
		"Alien.cc.srt":            {"", false, "srt"},
		"Alien.hi.srt":            {"", false, "srt"},
		"Alien.default.srt":       {"", false, "srt"},
		"Alien.special.srt":       {"", false, "srt"},
		"Alien.forced.SRT":        {"", true, "srt"},
	}
	names := make([]string, 0, len(expected))
	for name := range expected {
		names = append(names, name)
	}
	sort.Strings(names)

	added := got.Streams[len(part.Streams):]
	gotNames := make([]string, 0, len(added))
	for _, st := range added {
		name := strings.TrimPrefix(st.ID, "ext:")
		gotNames = append(gotNames, name)
		if !strings.HasPrefix(st.ID, "ext:") {
			t.Errorf("ID de pista externa = %q; falta prefijo ext:", st.ID)
		}
		w, ok := expected[name]
		if !ok {
			t.Errorf("pista inesperada %q", name)
			continue
		}
		if st.Kind != model.StreamSubtitle {
			t.Errorf("%s: Kind = %q", name, st.Kind)
		}
		if st.Index != nil {
			t.Errorf("%s: Index no es nil", name)
		}
		if st.ExternalPath != filepath.Join(dir, name) {
			t.Errorf("%s: ExternalPath = %q", name, st.ExternalPath)
		}
		if st.Codec != w.codec {
			t.Errorf("%s: Codec = %q; se esperaba %q", name, st.Codec, w.codec)
		}
		if st.Language != w.language {
			t.Errorf("%s: Language = %q; se esperaba %q", name, st.Language, w.language)
		}
		if st.Forced != w.forced {
			t.Errorf("%s: Forced = %v; se esperaba %v", name, st.Forced, w.forced)
		}
		if st.Default {
			t.Errorf("%s: Default debe ser false", name)
		}
	}
	if !reflect.DeepEqual(gotNames, names) {
		t.Errorf("orden = %v; se esperaba %v", gotNames, names)
	}
}

func TestWithSidecarSubtitlesDoesNotModifyOriginal(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Alien.es.srt"), []byte("sub"), 0o644); err != nil {
		t.Fatalf("escribir subtítulo: %v", err)
	}
	base := make([]model.Stream, 1, 4)
	base[0] = model.Stream{ID: "plex:stream:orig", Kind: model.StreamSubtitle, Codec: "srt"}
	full := base[:cap(base)]
	before := append([]model.Stream(nil), full...)
	part := model.MediaPart{ID: "plex:part:1", Path: filepath.Join(dir, "Alien.mkv"), Streams: base}

	got := withSidecarSubtitles(part)
	if len(part.Streams) != 1 || part.Streams[0].ID != "plex:stream:orig" {
		t.Fatalf("la parte original cambió: %+v", part.Streams)
	}
	if !reflect.DeepEqual(full, before) {
		t.Fatalf("el slice original cambió: %+v", full)
	}
	if len(got.Streams) != 2 || got.Streams[0].ID != "plex:stream:orig" || got.Streams[1].ID != "ext:Alien.es.srt" {
		t.Fatalf("pistas devueltas = %+v", got.Streams)
	}
}

func TestWithSidecarSubtitlesUnreadableDir(t *testing.T) {
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(old)

	dir := filepath.Join(t.TempDir(), "noexiste")
	part := model.MediaPart{
		ID:      "plex:part:1",
		Path:    filepath.Join(dir, "Alien.mkv"),
		Streams: []model.Stream{{ID: "plex:stream:v", Kind: model.StreamVideo, Codec: "h264"}},
	}
	got := withSidecarSubtitles(part)
	if len(got.Streams) != 1 || got.Streams[0].ID != "plex:stream:v" {
		t.Fatalf("se esperaba la parte sin añadidos: %+v", got.Streams)
	}
	logged := buf.String()
	if !strings.Contains(logged, dir) {
		t.Errorf("el registro no incluye la ruta %q: %q", dir, logged)
	}
	if !strings.Contains(logged, "no such file") {
		t.Errorf("el registro no incluye la causa: %q", logged)
	}
}

func newSidecarAPIServer(t *testing.T) (*playFixture, *testServer) {
	t.Helper()
	fx := newPlayFixture(t)
	sidecar := filepath.Join(filepath.Dir(fx.mp4Path), "pelicula.es.srt")
	if err := os.WriteFile(sidecar, []byte("1\n00:00:01,000 --> 00:00:02,000\nhola\n"), 0o644); err != nil {
		t.Fatalf("escribir subtítulo lateral: %v", err)
	}
	worker := newFakePlayWorker(t, nil)
	srv := newPlayAPIServer(t, fx, nil, worker.server.URL, nil)
	t.Cleanup(func() { _ = srv.Close() })
	return fx, srv
}

func TestPlayItemListsSidecarSubtitle(t *testing.T) {
	fx, srv := newSidecarAPIServer(t)
	rec, item := playGetItem(t, srv, "plex:item:1441")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET play/item = %d: %s", rec.Code, rec.Body.String())
	}
	if len(item.Versions) != 1 || len(item.Versions[0].Parts) != 1 {
		t.Fatalf("respuesta inesperada: %+v", item.Versions)
	}
	sub, ok := findPlaySubtitle(item.Versions[0].Parts[0].Subtitles, "ext:pelicula.es.srt")
	if !ok {
		t.Fatalf("no aparece ext:pelicula.es.srt en %+v", item.Versions[0].Parts[0].Subtitles)
	}
	if !sub.External || sub.Kind != "text" || sub.Language != "es" || sub.Codec != "srt" {
		t.Fatalf("subtítulo lateral = %+v", sub)
	}
	if got := len(fx.snap.Items[0].Media[0].Parts[0].Streams); got != 2 {
		t.Fatalf("el catálogo original cambió: %d pistas", got)
	}
}

func TestPlayStartAcceptsSidecarSubtitle(t *testing.T) {
	_, srv := newSidecarAPIServer(t)
	resp := playStart(t, srv, "plex:item:1441", "plex:media:2516", "plex:part:74523", "", "ext:pelicula.es.srt",
		playback.Caps{Video: []string{"h264"}, Audio: []string{"aac"}})
	if resp.SubtitleURL == "" || !strings.HasPrefix(resp.SubtitleURL, "/api/vigilia/play/subtitle/") {
		t.Fatalf("subtitle_url = %q", resp.SubtitleURL)
	}
}

func TestPlayStartRejectsUnknownExternalSubtitle(t *testing.T) {
	_, srv := newSidecarAPIServer(t)
	for _, subtitle := range []string{"ext:../otro.srt", "ext:no-existe.srt"} {
		body, err := json.Marshal(map[string]any{
			"item":     "plex:item:1441",
			"version":  "plex:media:2516",
			"part":     "plex:part:74523",
			"subtitle": subtitle,
			"caps":     playback.Caps{Video: []string{"h264"}, Audio: []string{"aac"}},
		})
		if err != nil {
			t.Fatalf("marshal start: %v", err)
		}
		rec := doRequest(t, srv.Handler(), http.MethodPost, "/api/vigilia/play/start", string(body), testRemoteLocal)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("subtítulo %q: código %d; se esperaba 400", subtitle, rec.Code)
		}
		_ = decodeError(t, rec)
	}
}
