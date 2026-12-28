package plexapi

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type recordedRequest struct {
	Method   string
	Path     string
	RawQuery string
	Header   http.Header
}

type recorder struct {
	mu   sync.Mutex
	reqs []recordedRequest
}

func (r *recorder) add(req *http.Request) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reqs = append(r.reqs, recordedRequest{
		Method:   req.Method,
		Path:     req.URL.Path,
		RawQuery: req.URL.RawQuery,
		Header:   req.Header.Clone(),
	})
	return len(r.reqs)
}

func (r *recorder) all() []recordedRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]recordedRequest, len(r.reqs))
	copy(out, r.reqs)
	return out
}

func (r *recorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.reqs)
}

func writePrefsFile(t *testing.T, path, token string) {
	t.Helper()
	content := `<Preferences PlexOnlineToken="` + token + `"/>`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("no se pudo escribir Preferences.xml: %v", err)
	}
}

func newTestClient(t *testing.T, baseURL, prefsPath string) *Client {
	t.Helper()
	c, err := New(Options{
		BaseURL:   baseURL,
		PrefsPath: prefsPath,
		ClientID:  "bibliotecario-nas",
		Logger:    log.New(io.Discard, "", 0),
	})
	if err != nil {
		t.Fatalf("New falló: %v", err)
	}
	return c
}

func assertPlexHeaders(t *testing.T, h http.Header, token string) {
	t.Helper()
	want := map[string]string{
		"X-Plex-Token":             token,
		"X-Plex-Client-Identifier": "bibliotecario-nas",
		"X-Plex-Product":           "bibliotecario",
		"X-Plex-Version":           "1",
		"X-Plex-Platform":          "Chrome",
		"X-Plex-Device":            "Windows",
		"Accept":                   "application/json",
	}
	for key, value := range want {
		if got := h.Get(key); got != value {
			t.Errorf("cabecera %s = %q; se esperaba %q", key, got, value)
		}
	}
}

const stateJSONReal = `{"MediaContainer":{"size":1,"Metadata":[{"ratingKey":"1441","duration":6432032,"Media":[{"id":2516,"Part":[{"id":74523}]}]}]}}`

const stateJSONProgress = `{"MediaContainer":{"size":1,"Metadata":[{"ratingKey":"1441","viewOffset":120000,"viewCount":2,"duration":6432032,"Media":[{"id":2516,"Part":[{"id":74523}]}]}]}}`

func TestStateRealJSON(t *testing.T) {
	rec := &recorder{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.add(r)
		io.WriteString(w, stateJSONReal)
	}))
	defer srv.Close()
	prefs := filepath.Join(t.TempDir(), "Preferences.xml")
	writePrefsFile(t, prefs, "token-state")
	c := newTestClient(t, srv.URL, prefs)

	state, err := c.State(context.Background(), "1441")
	if err != nil {
		t.Fatalf("State falló: %v", err)
	}
	if state.ViewOffsetMs != 0 || state.ViewCount != 0 || state.DurationMs != 6432032 {
		t.Fatalf("State = %+v; se esperaban offsets 0 y duración 6432032", state)
	}
	if len(state.Media) != 1 || state.Media[0].ID != "2516" || len(state.Media[0].Parts) != 1 || state.Media[0].Parts[0] != "74523" {
		t.Fatalf("Media = %+v; se esperaba [{2516 [74523]}]", state.Media)
	}
	reqs := rec.all()
	if len(reqs) != 1 {
		t.Fatalf("peticiones = %d; se esperaba 1", len(reqs))
	}
	if reqs[0].Method != http.MethodGet || reqs[0].Path != "/library/metadata/1441" {
		t.Fatalf("petición = %s %s; se esperaba GET /library/metadata/1441", reqs[0].Method, reqs[0].Path)
	}
	assertPlexHeaders(t, reqs[0].Header, "token-state")
}

func TestStateViewOffsetAndViewCount(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, stateJSONProgress)
	}))
	defer srv.Close()
	prefs := filepath.Join(t.TempDir(), "Preferences.xml")
	writePrefsFile(t, prefs, "token-state")
	c := newTestClient(t, srv.URL, prefs)

	state, err := c.State(context.Background(), "1441")
	if err != nil {
		t.Fatalf("State falló: %v", err)
	}
	if state.ViewOffsetMs != 120000 || state.ViewCount != 2 || state.DurationMs != 6432032 {
		t.Fatalf("State = %+v; se esperaban viewOffset 120000 y viewCount 2", state)
	}
	if len(state.Media) != 1 || state.Media[0].ID != "2516" || len(state.Media[0].Parts) != 1 || state.Media[0].Parts[0] != "74523" {
		t.Fatalf("Media = %+v; se esperaba [{2516 [74523]}]", state.Media)
	}
}

func TestStateNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	prefs := filepath.Join(t.TempDir(), "Preferences.xml")
	writePrefsFile(t, prefs, "token-state")
	c := newTestClient(t, srv.URL, prefs)

	state, err := c.State(context.Background(), "1441")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("State = (%+v, %v); se esperaba ErrNotFound", state, err)
	}
}

func TestRequestHeadersAndTokenRefresh(t *testing.T) {
	rec := &recorder{}
	prefs := filepath.Join(t.TempDir(), "Preferences.xml")
	writePrefsFile(t, prefs, "viejo")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := rec.add(r)
		if n == 1 {
			if err := os.WriteFile(prefs, []byte(`<Preferences PlexOnlineToken="nuevo"/>`), 0o600); err != nil {
				t.Errorf("no se pudo cambiar Preferences.xml: %v", err)
			}
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	var logBuf bytes.Buffer
	c, err := New(Options{
		BaseURL:   srv.URL,
		PrefsPath: prefs,
		ClientID:  "bibliotecario-nas",
		Logger:    log.New(&logBuf, "", 0),
	})
	if err != nil {
		t.Fatalf("New falló: %v", err)
	}

	if err := c.Scrobble(context.Background(), "1441"); err != nil {
		t.Fatalf("Scrobble falló tras 401 y recarga: %v", err)
	}
	reqs := rec.all()
	if len(reqs) != 2 {
		t.Fatalf("peticiones = %d; se esperaban 2 (401 y reintento)", len(reqs))
	}
	assertPlexHeaders(t, reqs[0].Header, "viejo")
	assertPlexHeaders(t, reqs[1].Header, "nuevo")

	if err := c.Scrobble(context.Background(), "1441"); err != nil {
		t.Fatalf("Scrobble posterior falló: %v", err)
	}
	reqs = rec.all()
	if len(reqs) != 3 {
		t.Fatalf("peticiones = %d; se esperaban 3", len(reqs))
	}
	if got := reqs[2].Header.Get("X-Plex-Token"); got != "nuevo" {
		t.Fatalf("token en uso = %q; se esperaba %q", got, "nuevo")
	}
	if strings.Contains(logBuf.String(), "viejo") || strings.Contains(logBuf.String(), "nuevo") {
		t.Fatalf("el registro contiene el token: %q", logBuf.String())
	}
}

func TestPersistent401ReturnsErrPlexWithoutToken(t *testing.T) {
	rec := &recorder{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.add(r)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	const secret = "TOKEN-SECRETO-401"
	prefs := filepath.Join(t.TempDir(), "Preferences.xml")
	writePrefsFile(t, prefs, secret)
	var logBuf bytes.Buffer
	c, err := New(Options{
		BaseURL:   srv.URL,
		PrefsPath: prefs,
		ClientID:  "bibliotecario-nas",
		Logger:    log.New(&logBuf, "", 0),
	})
	if err != nil {
		t.Fatalf("New falló: %v", err)
	}

	err = c.Scrobble(context.Background(), "1441")
	if !errors.Is(err, ErrPlex) {
		t.Fatalf("error = %v; se esperaba ErrPlex", err)
	}
	if !strings.Contains(err.Error(), "401") {
		t.Fatalf("error = %q; se esperaba el código 401", err.Error())
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("el error contiene el token: %q", err.Error())
	}
	if strings.Contains(logBuf.String(), secret) {
		t.Fatalf("el registro contiene el token: %q", logBuf.String())
	}
	if got := rec.count(); got != 2 {
		t.Fatalf("peticiones = %d; se esperaba 2 (original y un solo reintento)", got)
	}
}

func TestTimelineRequestExact(t *testing.T) {
	rec := &recorder{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.add(r)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	prefs := filepath.Join(t.TempDir(), "Preferences.xml")
	writePrefsFile(t, prefs, "token")
	c := newTestClient(t, srv.URL, prefs)

	err := c.Timeline(context.Background(), Timeline{
		RatingKey:  "1441",
		State:      "playing",
		TimeMs:     1234,
		DurationMs: 5678,
		Session:    "sesion-1",
	})
	if err != nil {
		t.Fatalf("Timeline falló: %v", err)
	}
	reqs := rec.all()
	if len(reqs) != 1 {
		t.Fatalf("peticiones = %d; se esperaba 1", len(reqs))
	}
	req := reqs[0]
	if req.Method != http.MethodGet || req.Path != "/:/timeline" {
		t.Fatalf("petición = %s %s; se esperaba GET /:/timeline", req.Method, req.Path)
	}
	wantQuery := "ratingKey=1441&key=%2Flibrary%2Fmetadata%2F1441&identifier=com.plexapp.plugins.library&state=playing&time=1234&duration=5678&playbackTime=1234"
	if req.RawQuery != wantQuery {
		t.Fatalf("consulta = %q; se esperaba %q", req.RawQuery, wantQuery)
	}
	if got := req.Header.Get("X-Plex-Session-Identifier"); got != "sesion-1" {
		t.Fatalf("X-Plex-Session-Identifier = %q; se esperaba %q", got, "sesion-1")
	}
}

func TestTimelineInvalidStateDoesNotRequest(t *testing.T) {
	rec := &recorder{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.add(r)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	prefs := filepath.Join(t.TempDir(), "Preferences.xml")
	writePrefsFile(t, prefs, "token")
	c := newTestClient(t, srv.URL, prefs)

	err := c.Timeline(context.Background(), Timeline{RatingKey: "1441", State: "volando"})
	if err == nil {
		t.Fatalf("Timeline con estado inválido no devolvió error")
	}
	if got := rec.count(); got != 0 {
		t.Fatalf("peticiones = %d; se esperaba ninguna", got)
	}
}

func TestScrobbleRequestExact(t *testing.T) {
	rec := &recorder{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.add(r)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	prefs := filepath.Join(t.TempDir(), "Preferences.xml")
	writePrefsFile(t, prefs, "token")
	c := newTestClient(t, srv.URL, prefs)

	if err := c.Scrobble(context.Background(), "1441"); err != nil {
		t.Fatalf("Scrobble falló: %v", err)
	}
	reqs := rec.all()
	if len(reqs) != 1 {
		t.Fatalf("peticiones = %d; se esperaba 1", len(reqs))
	}
	req := reqs[0]
	if req.Method != http.MethodGet || req.Path != "/:/scrobble" {
		t.Fatalf("petición = %s %s; se esperaba GET /:/scrobble", req.Method, req.Path)
	}
	wantQuery := "key=1441&identifier=com.plexapp.plugins.library"
	if req.RawQuery != wantQuery {
		t.Fatalf("consulta = %q; se esperaba %q", req.RawQuery, wantQuery)
	}
}

func TestSelectStreamsRequestExact(t *testing.T) {
	rec := &recorder{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.add(r)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	prefs := filepath.Join(t.TempDir(), "Preferences.xml")
	writePrefsFile(t, prefs, "token")
	c := newTestClient(t, srv.URL, prefs)

	if err := c.SelectStreams(context.Background(), "74523", "1001", "1002"); err != nil {
		t.Fatalf("SelectStreams falló: %v", err)
	}
	if err := c.SelectStreams(context.Background(), "74523", "", ""); err != nil {
		t.Fatalf("SelectStreams con audio y subtítulo vacíos falló: %v", err)
	}
	reqs := rec.all()
	if len(reqs) != 2 {
		t.Fatalf("peticiones = %d; se esperaban 2", len(reqs))
	}
	if reqs[0].Method != http.MethodPut || reqs[0].Path != "/library/parts/74523" {
		t.Fatalf("primera petición = %s %s; se esperaba PUT /library/parts/74523", reqs[0].Method, reqs[0].Path)
	}
	if want := "allParts=1&audioStreamID=1001&subtitleStreamID=1002"; reqs[0].RawQuery != want {
		t.Fatalf("primera consulta = %q; se esperaba %q", reqs[0].RawQuery, want)
	}
	if reqs[1].Method != http.MethodPut || reqs[1].Path != "/library/parts/74523" {
		t.Fatalf("segunda petición = %s %s; se esperaba PUT /library/parts/74523", reqs[1].Method, reqs[1].Path)
	}
	if want := "allParts=1&subtitleStreamID=0"; reqs[1].RawQuery != want {
		t.Fatalf("segunda consulta = %q; se esperaba %q", reqs[1].RawQuery, want)
	}
}

func TestStopTranscodeNotFound(t *testing.T) {
	rec := &recorder{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.add(r)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	prefs := filepath.Join(t.TempDir(), "Preferences.xml")
	writePrefsFile(t, prefs, "token")
	c := newTestClient(t, srv.URL, prefs)

	if err := c.StopTranscode(context.Background(), "sesion-1"); err != nil {
		t.Fatalf("StopTranscode con 404 devolvió error: %v", err)
	}
	reqs := rec.all()
	if len(reqs) != 1 {
		t.Fatalf("peticiones = %d; se esperaba 1", len(reqs))
	}
	req := reqs[0]
	if req.Method != http.MethodGet || req.Path != "/video/:/transcode/universal/stop" {
		t.Fatalf("petición = %s %s; se esperaba GET /video/:/transcode/universal/stop", req.Method, req.Path)
	}
	if want := "session=sesion-1"; req.RawQuery != want {
		t.Fatalf("consulta = %q; se esperaba %q", req.RawQuery, want)
	}
}

func TestTranscodePath(t *testing.T) {
	prefs := filepath.Join(t.TempDir(), "Preferences.xml")
	writePrefsFile(t, prefs, "TOKEN-QUE-NO-DEBE-SALIR")
	c := newTestClient(t, "http://127.0.0.1:32400", prefs)

	p := Transcode{
		RatingKey:      "1441",
		MediaIndex:     0,
		PartIndex:      1,
		Session:        "s1",
		MaxBitrateKbps: 20000,
		Resolution:     "1920x1080",
	}
	got := c.TranscodePath(p)
	want := "start.m3u8?path=%2Flibrary%2Fmetadata%2F1441&mediaIndex=0&partIndex=1&protocol=hls&directPlay=0&directStream=1&fastSeek=1&offset=0&videoQuality=100&maxVideoBitrate=20000&videoResolution=1920x1080&subtitles=none&session=s1&X-Plex-Session-Identifier=s1&X-Plex-Client-Identifier=bibliotecario-nas&X-Plex-Product=bibliotecario&X-Plex-Platform=Chrome"
	if got != want {
		t.Fatalf("TranscodePath = %q;\nse esperaba        %q", got, want)
	}
	if strings.HasPrefix(got, "/") {
		t.Fatalf("TranscodePath empieza por barra: %q", got)
	}
	if strings.Contains(got, "TOKEN-QUE-NO-DEBE-SALIR") {
		t.Fatalf("TranscodePath contiene el token: %q", got)
	}

	p.Burn = true
	burned := c.TranscodePath(p)
	wantBurned := strings.Replace(want, "subtitles=none", "subtitles=burn", 1)
	if burned != wantBurned {
		t.Fatalf("TranscodePath con Burn = %q;\nse esperaba           %q", burned, wantBurned)
	}
}

func TestNewValidation(t *testing.T) {
	prefs := filepath.Join(t.TempDir(), "Preferences.xml")
	writePrefsFile(t, prefs, "token")
	cases := []struct {
		name string
		opts Options
	}{
		{name: "esquema no http", opts: Options{BaseURL: "ftp://127.0.0.1:32400", PrefsPath: prefs}},
		{name: "sin host", opts: Options{BaseURL: "http://", PrefsPath: prefs}},
		{name: "sin esquema", opts: Options{BaseURL: "127.0.0.1:32400", PrefsPath: prefs}},
		{name: "con ruta", opts: Options{BaseURL: "http://127.0.0.1:32400/plex", PrefsPath: prefs}},
		{name: "sin prefs", opts: Options{BaseURL: "http://127.0.0.1:32400", PrefsPath: ""}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, err := New(tc.opts)
			if err == nil || c != nil {
				t.Fatalf("New = (%v, %v); se esperaba error", c, err)
			}
		})
	}
	if _, err := New(Options{BaseURL: "http://127.0.0.1:32400/", PrefsPath: prefs}); err != nil {
		t.Fatalf("New con barra final falló: %v", err)
	}
}

func TestTimeoutIsUnreachable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer srv.Close()
	prefs := filepath.Join(t.TempDir(), "Preferences.xml")
	writePrefsFile(t, prefs, "token")
	c, err := New(Options{
		BaseURL:   srv.URL,
		PrefsPath: prefs,
		ClientID:  "bibliotecario-nas",
		HTTP:      &http.Client{Timeout: 100 * time.Millisecond},
		Logger:    log.New(io.Discard, "", 0),
	})
	if err != nil {
		t.Fatalf("New falló: %v", err)
	}

	_, err = c.State(context.Background(), "1441")
	if !errors.Is(err, ErrUnreachable) {
		t.Fatalf("error = %v; se esperaba ErrUnreachable", err)
	}
}

func TestInProgressRequestAndFilter(t *testing.T) {
	rec := &recorder{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.add(r)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"MediaContainer":{"size":3,"Metadata":[`+
			`{"ratingKey":"11","viewOffset":5000,"duration":10000,"lastViewedAt":1700000000},`+
			`{"ratingKey":"12","duration":10000,"lastViewedAt":1700000001},`+
			`{"ratingKey":"13","viewOffset":0,"duration":10000,"lastViewedAt":1700000002}]}}`)
	}))
	defer srv.Close()
	prefs := filepath.Join(t.TempDir(), "Preferences.xml")
	writePrefsFile(t, prefs, "token-progress")
	c := newTestClient(t, srv.URL, prefs)

	progress, err := c.InProgress(context.Background(), "3", 5)
	if err != nil {
		t.Fatalf("InProgress falló: %v", err)
	}
	if len(progress) != 1 {
		t.Fatalf("Progress = %+v; se esperaba 1 elemento", progress)
	}
	got := progress[0]
	if got.RatingKey != "11" || got.ViewOffsetMs != 5000 || got.DurationMs != 10000 {
		t.Fatalf("Progress = %+v; se esperaba ratingKey 11, offset 5000 y duración 10000", got)
	}
	if !got.LastViewedAt.Equal(time.Unix(1700000000, 0)) {
		t.Fatalf("LastViewedAt = %v; se esperaba %v", got.LastViewedAt, time.Unix(1700000000, 0))
	}
	reqs := rec.all()
	if len(reqs) != 1 {
		t.Fatalf("peticiones = %d; se esperaba 1", len(reqs))
	}
	req := reqs[0]
	if req.Method != http.MethodGet || req.Path != "/library/sections/3/all" {
		t.Fatalf("petición = %s %s; se esperaba GET /library/sections/3/all", req.Method, req.Path)
	}
	wantQuery := "type=1&inProgress=1&sort=lastViewedAt:desc&X-Plex-Container-Start=0&X-Plex-Container-Size=5"
	if req.RawQuery != wantQuery {
		t.Fatalf("consulta = %q; se esperaba %q", req.RawQuery, wantQuery)
	}
	assertPlexHeaders(t, req.Header, "token-progress")
}

func TestInProgressErrorStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	prefs := filepath.Join(t.TempDir(), "Preferences.xml")
	writePrefsFile(t, prefs, "token-progress")
	c := newTestClient(t, srv.URL, prefs)

	progress, err := c.InProgress(context.Background(), "3", 5)
	if !errors.Is(err, ErrPlex) {
		t.Fatalf("InProgress = (%+v, %v); se esperaba ErrPlex", progress, err)
	}
	if !strings.Contains(err.Error(), "500") {
		t.Fatalf("error = %q; se esperaba el código 500", err.Error())
	}
}
