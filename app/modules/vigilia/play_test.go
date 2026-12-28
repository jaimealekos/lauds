package vigilia

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"lauds/common/catalog"
	"lauds/common/model"
	"lauds/common/plexapi"
	"lauds/modules/vigilia/playback"
)

// gzipJSONMinBytes es el umbral de compresión de httpx.GzipJSON; las pruebas
// lo usan para construir respuestas que se compriman.
const gzipJSONMinBytes = 1 << 10

type playPlexRequest struct {
	Method   string
	Path     string
	RawQuery string
	Header   http.Header
}

type fakePlayPlex struct {
	mu              sync.Mutex
	reqs            []playPlexRequest
	states          map[string]string
	scrobbleGate    <-chan struct{}
	scrobbleStarted chan struct{}
	server          *httptest.Server
}

func newFakePlayPlex(t *testing.T, states map[string]string) *fakePlayPlex {
	t.Helper()
	f := &fakePlayPlex{states: states}
	f.server = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakePlayPlex) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.reqs = append(f.reqs, playPlexRequest{
		Method:   r.Method,
		Path:     r.URL.Path,
		RawQuery: r.URL.RawQuery,
		Header:   r.Header.Clone(),
	})
	f.mu.Unlock()
	switch {
	case strings.HasPrefix(r.URL.Path, "/library/metadata/"):
		key := strings.TrimPrefix(r.URL.Path, "/library/metadata/")
		f.mu.Lock()
		body, ok := f.states[key]
		f.mu.Unlock()
		if !ok {
			body = fmt.Sprintf(`{"MediaContainer":{"size":1,"Metadata":[{"ratingKey":%q,"duration":0,"Media":[]}]}}`, key)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, body)
	case strings.HasPrefix(r.URL.Path, "/library/parts/"):
		w.WriteHeader(http.StatusOK)
	case r.URL.Path == "/:/scrobble":
		if f.scrobbleStarted != nil {
			select {
			case f.scrobbleStarted <- struct{}{}:
			default:
			}
		}
		if f.scrobbleGate != nil {
			<-f.scrobbleGate
		}
		w.WriteHeader(http.StatusOK)
	case r.URL.Path == "/:/timeline" || r.URL.Path == "/video/:/transcode/universal/stop":
		w.WriteHeader(http.StatusOK)
	case strings.HasPrefix(r.URL.Path, "/video/:/transcode/universal/"):
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		_, _ = io.WriteString(w, "#EXTM3U\n")
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakePlayPlex) snapshot() []playPlexRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]playPlexRequest, len(f.reqs))
	copy(out, f.reqs)
	return out
}

func (f *fakePlayPlex) byPath(path string) []playPlexRequest {
	var out []playPlexRequest
	for _, req := range f.snapshot() {
		if req.Path == path {
			out = append(out, req)
		}
	}
	return out
}

func (f *fakePlayPlex) byPathPrefix(prefix string) []playPlexRequest {
	var out []playPlexRequest
	for _, req := range f.snapshot() {
		if strings.HasPrefix(req.Path, prefix) {
			out = append(out, req)
		}
	}
	return out
}

type playWorkerRequest struct {
	Method string
	Path   string
	Query  url.Values
}

type fakePlayWorker struct {
	mu        sync.Mutex
	reqs      []playWorkerRequest
	remuxGate <-chan struct{}
	server    *httptest.Server
}

func newFakePlayWorker(t *testing.T, remuxGate <-chan struct{}) *fakePlayWorker {
	t.Helper()
	f := &fakePlayWorker{remuxGate: remuxGate}
	f.server = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakePlayWorker) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.reqs = append(f.reqs, playWorkerRequest{
		Method: r.Method,
		Path:   r.URL.Path,
		Query:  r.URL.Query(),
	})
	f.mu.Unlock()
	switch r.URL.Path {
	case "/salud":
		w.WriteHeader(http.StatusOK)
	case "/remux":
		if f.remuxGate != nil {
			_, _ = io.WriteString(w, "primer-trozo")
			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush()
			}
			<-f.remuxGate
			_, _ = io.WriteString(w, "final")
			return
		}
		_, _ = io.WriteString(w, "remux")
	case "/subtitulo":
		_, _ = io.WriteString(w, "WEBVTT\n")
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakePlayWorker) snapshot() []playWorkerRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]playWorkerRequest, len(f.reqs))
	copy(out, f.reqs)
	return out
}

func (f *fakePlayWorker) byPath(path string) []playWorkerRequest {
	var out []playWorkerRequest
	for _, req := range f.snapshot() {
		if req.Path == path {
			out = append(out, req)
		}
	}
	return out
}

type playFixture struct {
	snap    *model.Snapshot
	mp4Path string
	mkvPath string
	srtPath string
	mp4Data []byte
}

func newPlayFixture(t *testing.T) *playFixture {
	t.Helper()
	dir := t.TempDir()
	mp4Path := filepath.Join(dir, "pelicula.mp4")
	mp4Data := make([]byte, 256)
	for i := range mp4Data {
		mp4Data[i] = byte(i)
	}
	if err := os.WriteFile(mp4Path, mp4Data, 0o644); err != nil {
		t.Fatalf("escribir mp4: %v", err)
	}
	mkvPath := filepath.Join(dir, "otra.mkv")
	if err := os.WriteFile(mkvPath, []byte("mkv-falso"), 0o644); err != nil {
		t.Fatalf("escribir mkv: %v", err)
	}
	srtPath := filepath.Join(dir, "otra.srt")
	if err := os.WriteFile(srtPath, []byte("1\n00:00:01,000 --> 00:00:02,000\nhola\n"), 0o644); err != nil {
		t.Fatalf("escribir srt: %v", err)
	}

	width := int64(1920)
	height := int64(1080)
	durMovie1 := int64(6432032)
	durMovie2 := int64(10000)
	durEp := int64(1000)
	bitrate1 := int64(8_000_000)
	bitrate2 := int64(15_700_000)
	channels6 := int64(6)
	channels2 := int64(2)
	year2019 := int64(2019)
	year2020 := int64(2020)

	mkvStreams := []model.Stream{
		{ID: "plex:stream:v2", Kind: model.StreamVideo, Index: int64Ptr(0), Codec: "hevc", Details: map[string]string{"ma:bitDepth": "10"}},
		{ID: "plex:stream:a-dts", Kind: model.StreamAudio, Index: int64Ptr(1), Codec: "dts", Language: "spa", Channels: &channels6, Default: true},
		{ID: "plex:stream:sub-pgs", Kind: model.StreamSubtitle, Index: int64Ptr(8), Codec: "pgs", Language: "spa"},
		{ID: "plex:stream:sub-srt", Kind: model.StreamSubtitle, Codec: "srt", Language: "spa", ExternalPath: srtPath, Default: true},
	}
	for i := 0; i < 6; i++ {
		mkvStreams = append(mkvStreams, model.Stream{
			ID:       fmt.Sprintf("plex:stream:extra-%d", i),
			Kind:     model.StreamAudio,
			Index:    int64Ptr(int64(2 + i)),
			Codec:    "ac3",
			Language: "eng",
		})
	}

	episodeMedia := func(tag string) []model.MediaVersion {
		return []model.MediaVersion{{
			ID:         "plex:media:" + tag,
			Container:  "mp4",
			DurationMs: int64Ptr(durEp),
			Width:      &width,
			Height:     &height,
			VideoCodec: "h264",
			Parts: []model.MediaPart{{
				ID:         "plex:part:" + tag,
				Path:       mp4Path,
				DurationMs: &durEp,
				Streams: []model.Stream{
					{ID: "plex:stream:v-" + tag, Kind: model.StreamVideo, Index: int64Ptr(0), Codec: "h264"},
					{ID: "plex:stream:a-" + tag, Kind: model.StreamAudio, Index: int64Ptr(1), Codec: "aac", Language: "spa", Channels: &channels2, Default: true},
				},
			}},
		}}
	}

	snap := &model.Snapshot{
		Server: model.ServerPlex,
		ReadAt: time.Now(),
		Libraries: []model.Library{{
			ID: "lib1", Name: "Películas", Kind: model.LibraryMovies,
		}},
		Items: []model.Item{
			{
				ID:          "plex:item:1441",
				Kind:        model.KindMovie,
				LibraryID:   "lib1",
				Title:       "Mientras dure la guerra",
				Year:        &year2019,
				DurationMs:  &durMovie1,
				ExternalIDs: map[string]string{"imdb": "tt0001441"},
				Media: []model.MediaVersion{{
					ID:         "plex:media:2516",
					Container:  "mp4",
					DurationMs: &durMovie1,
					Width:      &width,
					Height:     &height,
					VideoCodec: "h264",
					Bitrate:    &bitrate1,
					Parts: []model.MediaPart{{
						ID:         "plex:part:74523",
						Path:       mp4Path,
						DurationMs: &durMovie1,
						Streams: []model.Stream{
							{ID: "plex:stream:v1", Kind: model.StreamVideo, Index: int64Ptr(0), Codec: "h264"},
							{ID: "plex:stream:159740", Kind: model.StreamAudio, Index: int64Ptr(1), Codec: "aac", Language: "spa", Channels: &channels2, Default: true},
						},
					}},
				}},
			},
			{
				ID:         "plex:item:1545",
				Kind:       model.KindMovie,
				LibraryID:  "lib1",
				Title:      "Otra película",
				Year:       &year2020,
				DurationMs: &durMovie2,
				Media: []model.MediaVersion{{
					ID:         "plex:media:2517",
					Container:  "mkv",
					DurationMs: &durMovie2,
					Width:      &width,
					Height:     &height,
					VideoCodec: "hevc",
					Bitrate:    &bitrate2,
					Details:    map[string]string{"ma:bitDepth": "10"},
					Parts: []model.MediaPart{{
						ID:         "plex:part:74524",
						Path:       mkvPath,
						DurationMs: &durMovie2,
						Streams:    mkvStreams,
					}},
				}},
			},
			{ID: "plex:item:show1", Kind: model.KindShow, LibraryID: "lib1", Title: "Serie"},
			{ID: "plex:item:s1", Kind: model.KindSeason, LibraryID: "lib1", ParentID: "plex:item:show1", Title: "Temporada 1", Index: int64Ptr(1)},
			{ID: "plex:item:s2", Kind: model.KindSeason, LibraryID: "lib1", ParentID: "plex:item:show1", Title: "Temporada 2", Index: int64Ptr(2)},
			{ID: "plex:item:s1e1", Kind: model.KindEpisode, LibraryID: "lib1", ParentID: "plex:item:s1", Title: "Uno", Index: int64Ptr(1), DurationMs: &durEp, Media: episodeMedia("s1e1")},
			{ID: "plex:item:s1e2", Kind: model.KindEpisode, LibraryID: "lib1", ParentID: "plex:item:s1", Title: "Dos", Index: int64Ptr(2), DurationMs: &durEp, Media: episodeMedia("s1e2")},
			{ID: "plex:item:s2e1", Kind: model.KindEpisode, LibraryID: "lib1", ParentID: "plex:item:s2", Title: "Tres", Index: int64Ptr(1), DurationMs: &durEp, Media: episodeMedia("s2e1")},
			{ID: "plex:item:s2e2", Kind: model.KindEpisode, LibraryID: "lib1", ParentID: "plex:item:s2", Title: "Cuatro", Index: int64Ptr(2), DurationMs: &durEp, Media: episodeMedia("s2e2")},
			{ID: "plex:item:sinvideo", Kind: model.KindMovie, LibraryID: "lib1", Title: "Sin vídeo"},
			{
				ID: "plex:item:sinpista", Kind: model.KindMovie, LibraryID: "lib1", Title: "Solo audio",
				Media: []model.MediaVersion{{
					ID: "plex:media:novideo", Container: "mp4",
					Parts: []model.MediaPart{{
						ID: "plex:part:novideo", Path: mp4Path,
						Streams: []model.Stream{{ID: "plex:stream:audio-only", Kind: model.StreamAudio, Index: int64Ptr(0), Codec: "aac", Default: true}},
					}},
				}},
			},
		},
	}
	return &playFixture{snap: snap, mp4Path: mp4Path, mkvPath: mkvPath, srtPath: srtPath, mp4Data: mp4Data}
}

func newPlayPlexClient(t *testing.T, baseURL string) *plexapi.Client {
	t.Helper()
	prefs := filepath.Join(t.TempDir(), "Preferences.xml")
	if err := os.WriteFile(prefs, []byte(`<Preferences PlexOnlineToken="token-play"/>`), 0o600); err != nil {
		t.Fatalf("escribir Preferences.xml: %v", err)
	}
	client, err := plexapi.New(plexapi.Options{
		BaseURL:   baseURL,
		PrefsPath: prefs,
		ClientID:  "bibliotecario-nas",
		Logger:    log.New(io.Discard, "", 0),
	})
	if err != nil {
		t.Fatalf("plexapi.New: %v", err)
	}
	return client
}

func defaultPlayOptions(remuxURL string) PlayOptions {
	return PlayOptions{
		Enabled:        true,
		RemuxURL:       remuxURL,
		MaxSessions:    6,
		SessionTTL:     time.Hour,
		WatchedRatio:   0.9,
		MaxBitrateKbps: 20000,
		Resolution:     "1920x1080",
	}
}

func newPlayAPIServer(t *testing.T, fx *playFixture, plexClient *plexapi.Client, workerURL string, mod func(*Options)) *testServer {
	t.Helper()
	opts := testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return fx.snap, nil
	})
	opts.Plex = plexClient
	opts.Play = defaultPlayOptions(workerURL)
	if mod != nil {
		mod(&opts)
	}
	srv := newTestServer(t, opts)
	if err := srv.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	return srv
}

func playStart(t *testing.T, srv *testServer, itemID, versionID, partID, audioID, subtitleID string, caps playback.Caps) playStartResponse {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"item":     itemID,
		"version":  versionID,
		"part":     partID,
		"audio":    audioID,
		"subtitle": subtitleID,
		"caps":     caps,
	})
	if err != nil {
		t.Fatalf("marshal start: %v", err)
	}
	rec := doRequest(t, srv.Handler(), http.MethodPost, "/api/vigilia/play/start", string(body), testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/vigilia/play/start = %d: %s", rec.Code, rec.Body.String())
	}
	var resp playStartResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("respuesta start JSON: %v", err)
	}
	return resp
}

func playGetItem(t *testing.T, srv *testServer, id string) (*httptest.ResponseRecorder, playItemResponse) {
	t.Helper()
	rec := doRequest(t, srv.Handler(), http.MethodGet, "/api/vigilia/play/item/"+id, "", testRemoteLocal)
	var resp playItemResponse
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("respuesta item JSON: %v", err)
		}
	}
	return rec, resp
}

func playPostProgress(t *testing.T, srv *testServer, session string, timeMs int64, state string) (*httptest.ResponseRecorder, playProgressResponse) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"time_ms": timeMs, "state": state})
	rec := doRequest(t, srv.Handler(), http.MethodPost, "/api/vigilia/play/progress/"+session, string(body), testRemoteLocal)
	var resp playProgressResponse
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("respuesta progress JSON: %v", err)
		}
	}
	return rec, resp
}

func playWaitFor(t *testing.T, timeout time.Duration, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timeout esperando %s", desc)
}

func moviePlexStates() map[string]string {
	return map[string]string{
		"1441": `{"MediaContainer":{"size":1,"Metadata":[{"ratingKey":"1441","viewOffset":120000,"viewCount":2,"duration":6432032,"Media":[{"id":2516,"Part":[{"id":74523}]}]}]}}`,
		"1545": `{"MediaContainer":{"size":1,"Metadata":[{"ratingKey":"1545","duration":10000,"Media":[{"id":2517,"Part":[{"id":74524}]}]}]}}`,
	}
}

func findPlaySubtitle(subs []playSubtitleJSON, id string) (playSubtitleJSON, bool) {
	for _, sub := range subs {
		if sub.ID == id {
			return sub, true
		}
	}
	return playSubtitleJSON{}, false
}

func TestSeventhDeliveryPlayItemResponse(t *testing.T) {
	fx := newPlayFixture(t)
	fakePlex := newFakePlayPlex(t, moviePlexStates())
	srv := newPlayAPIServer(t, fx, newPlayPlexClient(t, fakePlex.server.URL), "http://127.0.0.1:1", nil)
	defer srv.Close()

	rec, item := playGetItem(t, srv, "plex:item:1441")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET item MP4 = %d: %s", rec.Code, rec.Body.String())
	}
	if item.ID != "plex:item:1441" || item.Title != "Mientras dure la guerra" || item.Subtitle != "2019" {
		t.Fatalf("cabecera de la película inesperada: %+v", item)
	}
	if item.DurationMs != 6432032 || item.ResumeMs != 120000 || !item.Watched || item.Plex != "ok" || item.Next != "" {
		t.Fatalf("estado de la película inesperado: %+v", item)
	}
	if len(item.Versions) != 1 {
		t.Fatalf("versiones = %d; se esperaba 1", len(item.Versions))
	}
	v := item.Versions[0]
	if v.ID != "plex:media:2516" || v.Container != "mp4" || len(v.Parts) != 1 {
		t.Fatalf("versión MP4 inesperada: %+v", v)
	}
	if v.Parts[0].ID != "plex:part:74523" || v.Parts[0].DurationMs != 6432032 {
		t.Fatalf("parte MP4 inesperada: %+v", v.Parts[0])
	}
	if len(v.Parts[0].Audio) != 1 || v.Parts[0].Audio[0].ID != "plex:stream:159740" ||
		v.Parts[0].Audio[0].Language != "spa" || v.Parts[0].Audio[0].Codec != "aac" ||
		v.Parts[0].Audio[0].Channels != 2 || !v.Parts[0].Audio[0].Default {
		t.Fatalf("audio MP4 inesperado: %+v", v.Parts[0].Audio)
	}

	rec, mkv := playGetItem(t, srv, "plex:item:1545")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET item MKV = %d: %s", rec.Code, rec.Body.String())
	}
	if mkv.Subtitle != "2020" || mkv.ResumeMs != 0 || mkv.Watched || mkv.Plex != "ok" {
		t.Fatalf("estado MKV inesperado: %+v", mkv)
	}
	if len(mkv.Versions) != 1 {
		t.Fatalf("versiones MKV = %d", len(mkv.Versions))
	}
	mv := mkv.Versions[0]
	if mv.Label != "1080p · HEVC 10 bits · 15,7 Mb/s" {
		t.Errorf("label MKV = %q", mv.Label)
	}
	subs := mv.Parts[0].Subtitles
	if len(subs) != 2 {
		t.Fatalf("subtítulos MKV = %+v", subs)
	}
	pgs, ok := findPlaySubtitle(subs, "plex:stream:sub-pgs")
	if !ok || pgs.Kind != "image" || pgs.External {
		t.Errorf("subtítulo PGS inesperado: %+v", pgs)
	}
	srt, ok := findPlaySubtitle(subs, "plex:stream:sub-srt")
	if !ok || srt.Kind != "text" || !srt.External {
		t.Errorf("subtítulo SRT inesperado: %+v", srt)
	}

	rec, ep1 := playGetItem(t, srv, "plex:item:s1e2")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET episodio s1e2 = %d: %s", rec.Code, rec.Body.String())
	}
	if ep1.Subtitle != "Serie · T1 · E2" {
		t.Errorf("subtítulo episodio s1e2 = %q", ep1.Subtitle)
	}
	if ep1.Next != "plex:item:s2e1" {
		t.Errorf("next s1e2 = %q; se esperaba plex:item:s2e1", ep1.Next)
	}
	rec, epLast := playGetItem(t, srv, "plex:item:s2e2")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET episodio s2e2 = %d: %s", rec.Code, rec.Body.String())
	}
	if epLast.Subtitle != "Serie · T2 · E2" {
		t.Errorf("subtítulo episodio s2e2 = %q", epLast.Subtitle)
	}
	if epLast.Next != "" {
		t.Errorf("next s2e2 = %q; se esperaba vacío", epLast.Next)
	}

	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/vigilia/play/item/plex:item:no-existe", "", testRemoteLocal)
	if rec.Code != http.StatusNotFound || decodeError(t, rec) != "no existe ese elemento" {
		t.Fatalf("item inexistente = %d: %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/vigilia/play/item/plex:item:sinvideo", "", testRemoteLocal)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("item sin vídeo = %d: %s", rec.Code, rec.Body.String())
	}
	if msg := decodeError(t, rec); msg != "este elemento no tiene vídeo" {
		t.Errorf("mensaje sin vídeo = %q", msg)
	}
}

func TestSeventhDeliveryPlayItemPlexUnreachableAndOff(t *testing.T) {
	fx := newPlayFixture(t)
	t.Run("Plex caído", func(t *testing.T) {
		fakePlex := newFakePlayPlex(t, moviePlexStates())
		client := newPlayPlexClient(t, fakePlex.server.URL)
		fakePlex.server.Close()
		srv := newPlayAPIServer(t, fx, client, "http://127.0.0.1:1", nil)
		defer srv.Close()

		rec, item := playGetItem(t, srv, "plex:item:1441")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET item con Plex caído = %d: %s", rec.Code, rec.Body.String())
		}
		if item.Plex != "unreachable" || item.ResumeMs != 0 || item.Watched {
			t.Fatalf("item con Plex caído = %+v", item)
		}
	})
	t.Run("Plex nil", func(t *testing.T) {
		srv := newPlayAPIServer(t, fx, nil, "http://127.0.0.1:1", nil)
		defer srv.Close()
		rec, item := playGetItem(t, srv, "plex:item:1441")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET item sin Plex = %d: %s", rec.Code, rec.Body.String())
		}
		if item.Plex != "off" || item.ResumeMs != 0 || item.Watched {
			t.Fatalf("item sin Plex = %+v", item)
		}
	})
}

func TestSeventhDeliveryPlayDirectStartAndRange(t *testing.T) {
	fx := newPlayFixture(t)
	fakePlex := newFakePlayPlex(t, moviePlexStates())
	srv := newPlayAPIServer(t, fx, newPlayPlexClient(t, fakePlex.server.URL), "http://127.0.0.1:1", nil)
	defer srv.Close()

	resp := playStart(t, srv, "plex:item:1441", "plex:media:2516", "plex:part:74523", "", "",
		playback.Caps{Video: []string{"h264"}, Audio: []string{"aac"}})
	if resp.Mode != "direct" {
		t.Fatalf("mode = %q; se esperaba direct (reason: %s)", resp.Mode, resp.Reason)
	}
	if resp.URL != "/api/vigilia/play/direct/"+resp.Session {
		t.Errorf("url = %q", resp.URL)
	}
	if resp.Seek != "native" || resp.SubtitleURL != "" || resp.DurationMs != 6432032 {
		t.Errorf("respuesta direct inesperada: %+v", resp)
	}

	req := httptest.NewRequest(http.MethodGet, resp.URL, nil)
	req.RemoteAddr = testRemoteLocal
	req.Header.Set("Range", "bytes=0-99")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusPartialContent {
		t.Fatalf("GET direct con Range = %d: %s", rec.Code, rec.Body.String())
	}
	if rec.Body.Len() != 100 {
		t.Fatalf("cuerpo direct = %d bytes; se esperaban 100", rec.Body.Len())
	}
	if string(rec.Body.Bytes()) != string(fx.mp4Data[:100]) {
		t.Fatal("los 100 bytes recibidos no coinciden con el fichero")
	}
	if ct := rec.Header().Get("Content-Type"); ct != "video/mp4" {
		t.Errorf("Content-Type = %q", ct)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control = %q", cc)
	}
}

func TestSeventhDeliveryPlayTranscodeAndHLSProxy(t *testing.T) {
	fx := newPlayFixture(t)
	fakePlex := newFakePlayPlex(t, moviePlexStates())
	srv := newPlayAPIServer(t, fx, newPlayPlexClient(t, fakePlex.server.URL), "http://127.0.0.1:1", nil)
	defer srv.Close()

	caps := playback.Caps{Video: []string{"h264"}, Audio: []string{"aac"}}
	resp := playStart(t, srv, "plex:item:1545", "plex:media:2517", "plex:part:74524", "", "plex:stream:sub-srt", caps)
	if resp.Mode != "transcode" {
		t.Fatalf("mode = %q; se esperaba transcode", resp.Mode)
	}
	prefix := "/api/vigilia/play/plex/" + resp.Session + "/start.m3u8?"
	if !strings.HasPrefix(resp.URL, prefix) {
		t.Fatalf("url = %q; se esperaba prefijo %q", resp.URL, prefix)
	}
	if resp.SubtitleURL != "/api/vigilia/play/subtitle/"+resp.Session {
		t.Errorf("subtitle_url = %q", resp.SubtitleURL)
	}
	selects := fakePlex.byPathPrefix("/library/parts/")
	if len(selects) != 1 {
		t.Fatalf("SelectStreams recibidas = %d; se esperaba 1", len(selects))
	}
	selectQuery, err := url.ParseQuery(selects[0].RawQuery)
	if err != nil {
		t.Fatalf("query SelectStreams: %v", err)
	}
	if got := selectQuery.Get("subtitleStreamID"); got != "0" {
		t.Fatalf("subtitleStreamID SRT = %q; se esperaba 0", got)
	}

	req := httptest.NewRequest(http.MethodGet, resp.URL, nil)
	req.RemoteAddr = testRemoteLocal
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET url HLS = %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "#EXTM3U") {
		t.Errorf("cuerpo HLS = %q", rec.Body.String())
	}
	transcodes := fakePlex.byPath("/video/:/transcode/universal/start.m3u8")
	if len(transcodes) != 1 {
		t.Fatalf("peticiones HLS a Plex = %d; se esperaba 1", len(transcodes))
	}
	if got := transcodes[0].Header.Get("X-Plex-Token"); got != "token-play" {
		t.Errorf("X-Plex-Token = %q", got)
	}

	pgsResp := playStart(t, srv, "plex:item:1545", "plex:media:2517", "plex:part:74524", "", "plex:stream:sub-pgs", caps)
	if pgsResp.Mode != "transcode" {
		t.Fatalf("mode PGS = %q; se esperaba transcode", pgsResp.Mode)
	}
	if !strings.Contains(pgsResp.URL, "subtitles=burn") {
		t.Errorf("url PGS = %q; falta subtitles=burn", pgsResp.URL)
	}
	selects = fakePlex.byPathPrefix("/library/parts/")
	if len(selects) != 2 {
		t.Fatalf("SelectStreams tras PGS = %d; se esperaba 2", len(selects))
	}
	pgsQuery, err := url.ParseQuery(selects[1].RawQuery)
	if err != nil {
		t.Fatalf("query SelectStreams PGS: %v", err)
	}
	if got := pgsQuery.Get("subtitleStreamID"); got != "sub-pgs" {
		t.Fatalf("subtitleStreamID PGS = %q; se esperaba sub-pgs", got)
	}
}

func TestSeventhDeliveryPlayRemuxStreaming(t *testing.T) {
	fx := newPlayFixture(t)
	fakePlex := newFakePlayPlex(t, moviePlexStates())
	gate := make(chan struct{})
	var gateOnce sync.Once
	releaseGate := func() { gateOnce.Do(func() { close(gate) }) }
	defer releaseGate()
	worker := newFakePlayWorker(t, gate)
	srv := newPlayAPIServer(t, fx, newPlayPlexClient(t, fakePlex.server.URL), worker.server.URL, nil)
	defer srv.Close()

	resp := playStart(t, srv, "plex:item:1545", "plex:media:2517", "plex:part:74524", "", "",
		playback.Caps{Video: []string{"h264", "hevc10"}, Audio: []string{"aac"}})
	if resp.Mode != "remux" {
		t.Fatalf("mode = %q; se esperaba remux (reason: %s)", resp.Mode, resp.Reason)
	}
	if resp.URL != "/api/vigilia/play/remux/"+resp.Session || resp.Seek != "restart" || resp.SubtitleURL != "" {
		t.Fatalf("respuesta remux inesperada: %+v", resp)
	}

	httpSrv := httptest.NewServer(srv.Handler())
	defer httpSrv.Close()
	client := &http.Client{Timeout: 5 * time.Second}
	httpResp, err := client.Get(httpSrv.URL + resp.URL + "?start_ms=5000")
	if err != nil {
		t.Fatalf("GET remux: %v", err)
	}
	defer httpResp.Body.Close()
	if httpResp.StatusCode != http.StatusOK {
		t.Fatalf("GET remux = %d", httpResp.StatusCode)
	}
	first := make([]byte, len("primer-trozo"))
	if _, err := io.ReadFull(httpResp.Body, first); err != nil {
		t.Fatalf("no llegó el primer trozo antes de acabar el trabajador: %v", err)
	}
	if string(first) != "primer-trozo" {
		t.Fatalf("primer trozo = %q", first)
	}
	releaseGate()
	rest, err := io.ReadAll(httpResp.Body)
	if err != nil {
		t.Fatalf("leer resto: %v", err)
	}
	if string(rest) != "final" {
		t.Fatalf("resto = %q; se esperaba final", rest)
	}

	remuxReqs := worker.byPath("/remux")
	if len(remuxReqs) != 1 {
		t.Fatalf("peticiones /remux = %d; se esperaba 1", len(remuxReqs))
	}
	q := remuxReqs[0].Query
	checks := map[string]string{
		"ruta":       fx.mkvPath,
		"inicio_ms":  "5000",
		"video":      "0",
		"audio":      "1",
		"audio_modo": "aac",
		"canales":    "6",
	}
	for key, want := range checks {
		if got := q.Get(key); got != want {
			t.Errorf("query remux %s = %q; se esperaba %q", key, got, want)
		}
	}
}

func TestSeventhDeliveryPlayProgressTimelineScrobbleStop(t *testing.T) {
	fx := newPlayFixture(t)
	fakePlex := newFakePlayPlex(t, moviePlexStates())
	worker := newFakePlayWorker(t, nil)
	srv := newPlayAPIServer(t, fx, newPlayPlexClient(t, fakePlex.server.URL), worker.server.URL, nil)
	defer srv.Close()

	resp := playStart(t, srv, "plex:item:1545", "plex:media:2517", "plex:part:74524", "", "",
		playback.Caps{Video: []string{"h264"}, Audio: []string{"aac"}})
	if resp.Mode != "transcode" {
		t.Fatalf("mode = %q; se esperaba transcode", resp.Mode)
	}

	rec, below := playPostProgress(t, srv, resp.Session, 1000, "playing")
	if rec.Code != http.StatusOK || !below.Saved || below.Watched || below.Error != "" {
		t.Fatalf("progress debajo del 90%%: %d %+v: %s", rec.Code, below, rec.Body.String())
	}
	if got := len(fakePlex.byPath("/:/timeline")); got != 1 {
		t.Fatalf("timeline = %d; se esperaba 1", got)
	}
	if got := len(fakePlex.byPath("/:/scrobble")); got != 0 {
		t.Fatalf("scrobble debajo del 90%% = %d", got)
	}

	rec, above := playPostProgress(t, srv, resp.Session, 9500, "playing")
	if rec.Code != http.StatusOK || !above.Saved || !above.Watched || above.Error != "" {
		t.Fatalf("progress encima del 90%%: %d %+v: %s", rec.Code, above, rec.Body.String())
	}
	if got := len(fakePlex.byPath("/:/scrobble")); got != 1 {
		t.Fatalf("scrobble encima del 90%% = %d; se esperaba 1", got)
	}

	rec, again := playPostProgress(t, srv, resp.Session, 9600, "paused")
	if rec.Code != http.StatusOK || !again.Saved || !again.Watched {
		t.Fatalf("progress repetido = %d %+v", rec.Code, again)
	}
	if got := len(fakePlex.byPath("/:/scrobble")); got != 1 {
		t.Fatalf("scrobble repetido = %d; no debía repetirse", got)
	}
	if got := len(fakePlex.byPath("/:/timeline")); got != 3 {
		t.Fatalf("timeline total = %d; se esperaban 3", got)
	}

	rec, stopped := playPostProgress(t, srv, resp.Session, 10000, "stopped")
	if rec.Code != http.StatusOK {
		t.Fatalf("progress stopped = %d: %s", rec.Code, rec.Body.String())
	}
	_ = stopped
	stops := fakePlex.byPath("/video/:/transcode/universal/stop")
	if len(stops) != 1 {
		t.Fatalf("stop en Plex = %d; se esperaba 1", len(stops))
	}
	stopQuery, _ := url.ParseQuery(stops[0].RawQuery)
	if stopQuery.Get("session") != resp.Session {
		t.Errorf("stop session = %q; se esperaba %q", stopQuery.Get("session"), resp.Session)
	}
	rec = doRequest(t, srv.Handler(), http.MethodGet, resp.URL, "", testRemoteLocal)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("sesión tras stopped = %d; se esperaba 404", rec.Code)
	}
}

func TestPlayProgressWithoutDurationDoesNotScrobble(t *testing.T) {
	fx := newPlayFixture(t)
	fx.snap.Items = append(fx.snap.Items, model.Item{
		ID:        "plex:item:sindur",
		Kind:      model.KindMovie,
		LibraryID: "lib1",
		Title:     "Sin duración",
		Media: []model.MediaVersion{{
			ID:        "plex:media:sindur",
			Container: "mp4",
			Parts: []model.MediaPart{{
				ID:   "plex:part:sindur",
				Path: fx.mp4Path,
				Streams: []model.Stream{
					{ID: "plex:stream:vd", Kind: model.StreamVideo, Index: int64Ptr(0), Codec: "h264"},
					{ID: "plex:stream:ad", Kind: model.StreamAudio, Index: int64Ptr(1), Codec: "aac", Default: true},
				},
			}},
		}},
	})
	fakePlex := newFakePlayPlex(t, moviePlexStates())
	worker := newFakePlayWorker(t, nil)
	srv := newPlayAPIServer(t, fx, newPlayPlexClient(t, fakePlex.server.URL), worker.server.URL, nil)
	defer srv.Close()

	resp := playStart(t, srv, "plex:item:sindur", "plex:media:sindur", "plex:part:sindur", "", "",
		playback.Caps{Video: []string{"h264"}, Audio: []string{"aac"}})
	if resp.DurationMs != 0 {
		t.Fatalf("duration_ms = %d; se esperaba 0", resp.DurationMs)
	}
	rec, progress := playPostProgress(t, srv, resp.Session, 0, "playing")
	if rec.Code != http.StatusOK || !progress.Saved || progress.Watched || progress.Error != "" {
		t.Fatalf("progress sin duración: %d %+v: %s", rec.Code, progress, rec.Body.String())
	}
	if got := len(fakePlex.byPath("/:/scrobble")); got != 0 {
		t.Fatalf("scrobble sin duración = %d; se esperaba 0", got)
	}
}

func TestPlayProgressConcurrentScrobbleOnce(t *testing.T) {
	fx := newPlayFixture(t)
	fakePlex := newFakePlayPlex(t, moviePlexStates())
	gate := make(chan struct{})
	var gateOnce sync.Once
	releaseGate := func() { gateOnce.Do(func() { close(gate) }) }
	fakePlex.scrobbleGate = gate
	started := make(chan struct{}, 1)
	fakePlex.scrobbleStarted = started
	worker := newFakePlayWorker(t, nil)
	srv := newPlayAPIServer(t, fx, newPlayPlexClient(t, fakePlex.server.URL), worker.server.URL, nil)
	defer func() {
		releaseGate()
		_ = srv.Close()
	}()

	resp := playStart(t, srv, "plex:item:1545", "plex:media:2517", "plex:part:74524", "", "",
		playback.Caps{Video: []string{"h264"}, Audio: []string{"aac"}})
	body, _ := json.Marshal(map[string]any{"time_ms": 9500, "state": "playing"})
	start := make(chan struct{})
	recs := make(chan *httptest.ResponseRecorder, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			recs <- doRequest(t, srv.Handler(), http.MethodPost, "/api/vigilia/play/progress/"+resp.Session, string(body), testRemoteLocal)
		}()
	}
	close(start)
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("no llegó la primera petición de scrobble")
	}
	playWaitFor(t, 2*time.Second, "las dos llamadas a /:/timeline", func() bool {
		return len(fakePlex.byPath("/:/timeline")) >= 2
	})
	time.Sleep(50 * time.Millisecond)
	releaseGate()
	wg.Wait()
	close(recs)
	for rec := range recs {
		if rec.Code != http.StatusOK {
			t.Errorf("progress concurrente: código %d: %s", rec.Code, rec.Body.String())
		}
	}
	if got := len(fakePlex.byPath("/:/scrobble")); got != 1 {
		t.Fatalf("scrobble concurrente = %d; se esperaba 1", got)
	}
}

func TestSeventhDeliveryPlayModeMismatchDisabledAndNoGzip(t *testing.T) {
	fx := newPlayFixture(t)
	t.Run("modo distinto", func(t *testing.T) {
		fakePlex := newFakePlayPlex(t, moviePlexStates())
		worker := newFakePlayWorker(t, nil)
		srv := newPlayAPIServer(t, fx, newPlayPlexClient(t, fakePlex.server.URL), worker.server.URL, nil)
		defer srv.Close()
		direct := playStart(t, srv, "plex:item:1441", "plex:media:2516", "plex:part:74523", "", "",
			playback.Caps{Video: []string{"h264"}, Audio: []string{"aac"}})
		remux := playStart(t, srv, "plex:item:1545", "plex:media:2517", "plex:part:74524", "", "",
			playback.Caps{Video: []string{"h264", "hevc10"}, Audio: []string{"aac"}})
		transcode := playStart(t, srv, "plex:item:1545", "plex:media:2517", "plex:part:74524", "", "",
			playback.Caps{Video: []string{"h264"}, Audio: []string{"aac"}})
		for _, target := range []string{
			"/api/vigilia/play/direct/" + remux.Session,
			"/api/vigilia/play/direct/" + transcode.Session,
			"/api/vigilia/play/remux/" + direct.Session,
			"/api/vigilia/play/remux/" + transcode.Session,
			"/api/vigilia/play/plex/" + direct.Session + "/start.m3u8",
			"/api/vigilia/play/plex/" + remux.Session + "/start.m3u8",
		} {
			rec := doRequest(t, srv.Handler(), http.MethodGet, target, "", testRemoteLocal)
			if rec.Code != http.StatusNotFound {
				t.Errorf("%s: código %d; se esperaba 404", target, rec.Code)
			}
			if msg := decodeError(t, rec); msg != errPlaySessionMissing {
				t.Errorf("%s: mensaje = %q", target, msg)
			}
		}
	})

	t.Run("desactivada", func(t *testing.T) {
		opts := testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
			return fx.snap, nil
		})
		srv := newTestServer(t, opts)
		defer srv.Close()
		cases := []struct{ method, target string }{
			{http.MethodGet, "/api/vigilia/play/item/plex:item:1441"},
			{http.MethodPost, "/api/vigilia/play/start"},
			{http.MethodGet, "/api/vigilia/play/direct/x"},
			{http.MethodGet, "/api/vigilia/play/remux/x"},
			{http.MethodGet, "/api/vigilia/play/subtitle/x"},
			{http.MethodGet, "/api/vigilia/play/plex/x/y"},
			{http.MethodPost, "/api/vigilia/play/progress/x"},
		}
		for _, tc := range cases {
			rec := doRequest(t, srv.Handler(), tc.method, tc.target, "", testRemoteLocal)
			if rec.Code != http.StatusNotFound {
				t.Errorf("%s %s: código %d; se esperaba 404", tc.method, tc.target, rec.Code)
			}
			if msg := decodeError(t, rec); msg != "la reproducción está desactivada" {
				t.Errorf("%s %s: mensaje = %q", tc.method, tc.target, msg)
			}
		}
	})

	t.Run("sin gzip", func(t *testing.T) {
		fakePlex := newFakePlayPlex(t, moviePlexStates())
		srv := newPlayAPIServer(t, fx, newPlayPlexClient(t, fakePlex.server.URL), "http://127.0.0.1:1", nil)
		defer srv.Close()
		req := httptest.NewRequest(http.MethodGet, "/api/vigilia/play/item/plex:item:1545", nil)
		req.RemoteAddr = testRemoteLocal
		req.Header.Set("Accept-Encoding", "gzip")
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET item gzip = %d: %s", rec.Code, rec.Body.String())
		}
		if rec.Body.Len() <= gzipJSONMinBytes {
			t.Fatalf("respuesta de prueba demasiado corta (%d bytes) para detectar gzip", rec.Body.Len())
		}
		if enc := rec.Header().Get("Content-Encoding"); enc != "" {
			t.Fatalf("Content-Encoding = %q; ninguna ruta /api/vigilia/play/ debe comprimirse", enc)
		}
	})
}

func TestSeventhDeliveryPlayMaxSessionsStopsExpelled(t *testing.T) {
	fx := newPlayFixture(t)
	fakePlex := newFakePlayPlex(t, moviePlexStates())
	worker := newFakePlayWorker(t, nil)
	srv := newPlayAPIServer(t, fx, newPlayPlexClient(t, fakePlex.server.URL), worker.server.URL, func(opts *Options) {
		opts.Play.MaxSessions = 1
	})
	defer srv.Close()

	caps := playback.Caps{Video: []string{"h264"}, Audio: []string{"aac"}}
	first := playStart(t, srv, "plex:item:1545", "plex:media:2517", "plex:part:74524", "", "", caps)
	second := playStart(t, srv, "plex:item:1545", "plex:media:2517", "plex:part:74524", "", "", caps)
	if first.Session == second.Session {
		t.Fatalf("las dos sesiones tienen el mismo id %q", first.Session)
	}
	playWaitFor(t, 2*time.Second, "stop de la sesión expulsada", func() bool {
		for _, req := range fakePlex.byPath("/video/:/transcode/universal/stop") {
			q, err := url.ParseQuery(req.RawQuery)
			if err == nil && q.Get("session") == first.Session {
				return true
			}
		}
		return false
	})
}

func TestSeventhDeliveryPlayStatusAndCloseStopsTranscode(t *testing.T) {
	fx := newPlayFixture(t)
	fakePlex := newFakePlayPlex(t, moviePlexStates())
	worker := newFakePlayWorker(t, nil)
	srv := newPlayAPIServer(t, fx, newPlayPlexClient(t, fakePlex.server.URL), worker.server.URL, nil)

	rec := doRequest(t, srv.Handler(), http.MethodGet, "/api/core/status", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/core/status = %d: %s", rec.Code, rec.Body.String())
	}
	var status struct {
		Play playStatus `json:"play"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
		t.Fatalf("/api/core/status JSON: %v", err)
	}
	if !status.Play.Enabled || status.Play.Sessions != 0 || status.Play.Remux != "ok" || status.Play.Plex != "ok" {
		t.Fatalf("play en /api/core/status = %+v", status.Play)
	}

	started := playStart(t, srv, "plex:item:1545", "plex:media:2517", "plex:part:74524", "", "",
		playback.Caps{Video: []string{"h264"}, Audio: []string{"aac"}})
	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/core/status", "", testRemoteLocal)
	status.Play = playStatus{}
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
		t.Fatalf("/api/core/status tras start JSON: %v", err)
	}
	if status.Play.Sessions != 1 {
		t.Fatalf("play.sessions = %d; se esperaba 1", status.Play.Sessions)
	}

	if err := srv.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	foundStop := false
	for _, req := range fakePlex.byPath("/video/:/transcode/universal/stop") {
		q, _ := url.ParseQuery(req.RawQuery)
		if q.Get("session") == started.Session {
			foundStop = true
		}
	}
	if !foundStop {
		t.Fatal("Close no paró la conversión de Plex abierta")
	}
}

func TestSeventhDeliveryPlayValidationAndErrors(t *testing.T) {
	validPlay := defaultPlayOptions("http://127.0.0.1:8099")
	baseOpts := func() Options {
		return testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
			return &model.Snapshot{ReadAt: time.Now()}, nil
		})
	}
	bad := []struct {
		name string
		mod  func(*PlayOptions)
	}{
		{"remux_url", func(p *PlayOptions) { p.RemuxURL = "no-es-url" }},
		{"max_sessions", func(p *PlayOptions) { p.MaxSessions = 0 }},
		{"session_ttl", func(p *PlayOptions) { p.SessionTTL = 0 }},
		{"watched_ratio_cero", func(p *PlayOptions) { p.WatchedRatio = 0 }},
		{"watched_ratio_mayor", func(p *PlayOptions) { p.WatchedRatio = 1.5 }},
		{"max_bitrate", func(p *PlayOptions) { p.MaxBitrateKbps = 0 }},
		{"resolution", func(p *PlayOptions) { p.Resolution = "1920" }},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			opts := baseOpts()
			opts.Play = validPlay
			tc.mod(&opts.Play)
			if _, err := validatePlayOptions(opts.Play); err == nil {
				t.Fatalf("New aceptó Play inválido (%s)", tc.name)
			}
		})
	}

	fx := newPlayFixture(t)
	fakePlex := newFakePlayPlex(t, moviePlexStates())
	worker := newFakePlayWorker(t, nil)
	srv := newPlayAPIServer(t, fx, newPlayPlexClient(t, fakePlex.server.URL), worker.server.URL, nil)
	defer srv.Close()

	for _, body := range []string{"", "{roto", `{"item":"plex:item:1441","version":"x","part":"y"}`} {
		rec := doRequest(t, srv.Handler(), http.MethodPost, "/api/vigilia/play/start", body, testRemoteLocal)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("start %q: código %d; se esperaba 400", body, rec.Code)
		}
		_ = decodeError(t, rec)
	}
	badStreamBody := `{"item":"plex:item:1441","version":"plex:media:2516","part":"plex:part:74523","audio":"plex:stream:v1","caps":{"video":["h264"],"audio":["aac"]}}`
	rec := doRequest(t, srv.Handler(), http.MethodPost, "/api/vigilia/play/start", badStreamBody, testRemoteLocal)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("audio de vídeo: código %d; se esperaba 400", rec.Code)
	}
	noVideoBody := `{"item":"plex:item:sinpista","version":"plex:media:novideo","part":"plex:part:novideo","caps":{"video":["h264"],"audio":["aac"]}}`
	rec = doRequest(t, srv.Handler(), http.MethodPost, "/api/vigilia/play/start", noVideoBody, testRemoteLocal)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("parte sin vídeo: código %d; se esperaba 422", rec.Code)
	}
	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/vigilia/play/start", "", testRemoteLocal)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET /api/vigilia/play/start = %d; se esperaba 405", rec.Code)
	}
	for _, body := range []string{
		`{"time_ms":-1,"state":"playing"}`,
		`{"time_ms":10,"state":"otro"}`,
		`{roto`,
	} {
		rec = doRequest(t, srv.Handler(), http.MethodPost, "/api/vigilia/play/progress/x", body, testRemoteLocal)
		if rec.Code != http.StatusBadRequest && rec.Code != http.StatusNotFound {
			t.Errorf("progress %q: código %d; se esperaba 400 o 404", body, rec.Code)
		}
	}
	rec = doRequest(t, srv.Handler(), http.MethodPost, "/api/vigilia/play/progress/no-existe", `{"time_ms":0,"state":"playing"}`, testRemoteLocal)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("progress sesión inexistente = %d; se esperaba 404", rec.Code)
	}
	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/vigilia/play/direct/no-existe", "", testRemoteLocal)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("direct sesión inexistente = %d; se esperaba 404", rec.Code)
	}
	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/vigilia/play/remux/no-existe", "", testRemoteLocal)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("remux sesión inexistente = %d; se esperaba 404", rec.Code)
	}

	// Transcode sin Plex configurado.
	noPlexOpts := testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return fx.snap, nil
	})
	noPlexOpts.Play = defaultPlayOptions(worker.server.URL)
	noPlexSrv := newTestServer(t, noPlexOpts)
	defer noPlexSrv.Close()
	if err := noPlexSrv.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh sin Plex: %v", err)
	}
	body, _ := json.Marshal(map[string]any{
		"item": "plex:item:1545", "version": "plex:media:2517", "part": "plex:part:74524",
		"caps": map[string]any{"video": []string{"h264"}, "audio": []string{"aac"}},
	})
	rec = doRequest(t, noPlexSrv.Handler(), http.MethodPost, "/api/vigilia/play/start", string(body), testRemoteLocal)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("transcode sin Plex = %d; se esperaba 503", rec.Code)
	}
	if msg := decodeError(t, rec); msg != "este vídeo necesita conversión y Plex no está configurado" {
		t.Errorf("mensaje transcode sin Plex = %q", msg)
	}

	// Valores inválidos de query en remux y direct.
	remux := playStart(t, srv, "plex:item:1545", "plex:media:2517", "plex:part:74524", "", "",
		playback.Caps{Video: []string{"h264", "hevc10"}, Audio: []string{"aac"}})
	rec = doRequest(t, srv.Handler(), http.MethodGet, remux.URL+"?start_ms=-5", "", testRemoteLocal)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("remux start_ms negativo = %d; se esperaba 400", rec.Code)
	}
	rec = doRequest(t, srv.Handler(), http.MethodGet, remux.URL+"?start_ms=abc", "", testRemoteLocal)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("remux start_ms no entero = %d; se esperaba 400", rec.Code)
	}
}
