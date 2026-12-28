package espejo

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeLibrary struct {
	ID       string     `json:"id"`
	Name     string     `json:"name"`
	Kind     string     `json:"kind"`
	Top      []chunkRef `json:"top"`
	Children []chunkRef `json:"children"`
	Details  []chunkRef `json:"details"`
}

type fakePackage struct {
	Family  string `json:"family"`
	Library string `json:"library"`
	Bucket  int    `json:"bucket"`
	Cols    []string
	Rows    [][]any
}

func makePackage(family, library string, cols []string, rows [][]any) []byte {
	body := map[string]any{
		"family":  family,
		"library": library,
		"bucket":  0,
		"cols":    cols,
		"rows":    rows,
	}
	raw, err := json.Marshal(body)
	if err != nil {
		panic(err)
	}
	return raw
}

type fakeNAS struct {
	srv       *httptest.Server
	closeOnce sync.Once
	shutdown  chan struct{}

	mu             sync.Mutex
	catalogRaw     []byte
	catalogVer     string
	chunks         map[string][]byte
	webRaw         []byte
	webVer         string
	webContents    map[string][]byte
	hold           map[string]chan struct{}
	corrupt        map[string]bool
	chunkRequests  map[string]int
	webRequests    map[string]int
	imgRequests    map[string]int
	imgDelay       time.Duration
	imgCur         int
	imgMax         int
	missingImg     map[string]bool
	sseDown        bool
	sseSubs        map[chan string]struct{}
	gatewayXFF     [][]string
	gatewayPaths   []string
	gatewayMethods []string
	gatewayBodies  []string
	gatewayOrigins []string
	gatewaySecSite []string
}

func newFakeNAS(t *testing.T) *fakeNAS {
	t.Helper()
	f := &fakeNAS{
		shutdown:      make(chan struct{}),
		chunks:        make(map[string][]byte),
		webContents:   make(map[string][]byte),
		hold:          make(map[string]chan struct{}),
		corrupt:       make(map[string]bool),
		chunkRequests: make(map[string]int),
		webRequests:   make(map[string]int),
		imgRequests:   make(map[string]int),
		missingImg:    make(map[string]bool),
		sseSubs:       make(map[chan string]struct{}),
	}
	f.srv = httptest.NewServer(f)
	t.Cleanup(f.close)
	return f
}

func (f *fakeNAS) close() {
	f.closeOnce.Do(func() {
		close(f.shutdown)
		f.srv.CloseClientConnections()
		f.srv.Close()
	})
}

func (f *fakeNAS) URL() string { return f.srv.URL }

func (f *fakeNAS) addChunk(plain []byte) string {
	h := sha256Hex(plain)
	f.mu.Lock()
	f.chunks[h] = append([]byte(nil), plain...)
	f.mu.Unlock()
	return h
}

func (f *fakeNAS) setCatalog(ver string, libs []fakeLibrary, widths []int) {
	man := map[string]any{
		"version":   ver,
		"read_at":   "2026-12-18T00:00:00Z",
		"libraries": libs,
		"widths":    widths,
	}
	raw, err := json.Marshal(man)
	if err != nil {
		panic(err)
	}
	f.mu.Lock()
	f.catalogVer = ver
	f.catalogRaw = raw
	f.mu.Unlock()
}

func (f *fakeNAS) setCatalogWithHealth(ver string, libs []fakeLibrary, widths []int, health any) {
	man := map[string]any{
		"version":   ver,
		"read_at":   "2026-12-18T00:00:00Z",
		"libraries": libs,
		"widths":    widths,
		"health":    health,
	}
	raw, err := json.Marshal(man)
	if err != nil {
		panic(err)
	}
	f.mu.Lock()
	f.catalogVer = ver
	f.catalogRaw = raw
	f.mu.Unlock()
}

func (f *fakeNAS) setCatalogWithCine(ver string, libs []fakeLibrary, widths []int, cine any) {
	man := map[string]any{
		"version":   ver,
		"read_at":   "2026-12-18T00:00:00Z",
		"libraries": libs,
		"widths":    widths,
		"cine":      cine,
	}
	raw, err := json.Marshal(man)
	if err != nil {
		panic(err)
	}
	f.mu.Lock()
	f.catalogVer = ver
	f.catalogRaw = raw
	f.mu.Unlock()
}

func (f *fakeNAS) setWeb(ver string, files map[string][]byte) map[string]string {
	hashes := make(map[string]string, len(files))
	f.mu.Lock()
	for p, content := range files {
		h := sha256Hex(content)
		f.webContents[h] = append([]byte(nil), content...)
		hashes[p] = h
	}
	raw, err := json.Marshal(map[string]any{"version": ver, "files": hashes})
	if err != nil {
		f.mu.Unlock()
		panic(err)
	}
	f.webVer = ver
	f.webRaw = raw
	f.mu.Unlock()
	return hashes
}

func (f *fakeNAS) holdChunk(hash string, ch chan struct{}) {
	f.mu.Lock()
	f.hold[hash] = ch
	f.mu.Unlock()
}

func (f *fakeNAS) releaseHold(hash string) {
	f.mu.Lock()
	delete(f.hold, hash)
	f.mu.Unlock()
}

func (f *fakeNAS) corruptChunk(hash string) {
	f.mu.Lock()
	f.corrupt[hash] = true
	f.mu.Unlock()
}

func (f *fakeNAS) chunkCount(hash string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.chunkRequests[hash]
}

func (f *fakeNAS) webCount(hash string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.webRequests[hash]
}

func (f *fakeNAS) pushVersion(ver string) {
	f.mu.Lock()
	subs := make([]chan string, 0, len(f.sseSubs))
	for ch := range f.sseSubs {
		subs = append(subs, ch)
	}
	f.mu.Unlock()
	for _, ch := range subs {
		select {
		case ch <- ver:
		default:
		}
	}
}

func (f *fakeNAS) sseSubCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.sseSubs)
}

func (f *fakeNAS) maxImgConcurrency() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.imgMax
}

func (f *fakeNAS) imgCount(key string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.imgRequests[key]
}

func (f *fakeNAS) setImageDelay(d time.Duration) {
	f.mu.Lock()
	f.imgDelay = d
	f.mu.Unlock()
}

func (f *fakeNAS) setSSEDown(down bool) {
	f.mu.Lock()
	f.sseDown = down
	if down {
		for ch := range f.sseSubs {
			close(ch)
			delete(f.sseSubs, ch)
		}
	}
	f.mu.Unlock()
}

func (f *fakeNAS) markImageMissing(key string) {
	f.mu.Lock()
	f.missingImg[key] = true
	f.mu.Unlock()
}

func (f *fakeNAS) gatewaySnapshot() ([]string, [][]string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	paths := append([]string(nil), f.gatewayPaths...)
	xff := make([][]string, len(f.gatewayXFF))
	for i, v := range f.gatewayXFF {
		xff[i] = append([]string(nil), v...)
	}
	return paths, xff
}

func (f *fakeNAS) gatewayFullSnapshot() (paths, methods, bodies []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.gatewayPaths...),
		append([]string(nil), f.gatewayMethods...),
		append([]string(nil), f.gatewayBodies...)
}

func (f *fakeNAS) gatewaySecuritySnapshot() (origins, secSite []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.gatewayOrigins...),
		append([]string(nil), f.gatewaySecSite...)
}

func (f *fakeNAS) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	switch {
	case p == "/api/biblioteca/sync/manifest":
		f.mu.Lock()
		raw := append([]byte(nil), f.catalogRaw...)
		ver := f.catalogVer
		f.mu.Unlock()
		etag := `"` + ver + `"`
		if r.Header.Get("If-None-Match") == etag {
			w.Header().Set("ETag", etag)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("ETag", etag)
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(raw)
	case p == "/web/manifest.json":
		f.mu.Lock()
		raw := append([]byte(nil), f.webRaw...)
		ver := f.webVer
		f.mu.Unlock()
		etag := `"` + ver + `"`
		if r.Header.Get("If-None-Match") == etag {
			w.Header().Set("ETag", etag)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("ETag", etag)
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(raw)
	case strings.HasPrefix(p, "/api/biblioteca/sync/chunk/"):
		hash := strings.TrimPrefix(p, "/api/biblioteca/sync/chunk/")
		f.mu.Lock()
		data, ok := f.chunks[hash]
		f.chunkRequests[hash]++
		corrupt := f.corrupt[hash]
		hold := f.hold[hash]
		f.mu.Unlock()
		if hold != nil {
			select {
			case <-hold:
			case <-r.Context().Done():
				return
			case <-f.shutdown:
				return
			}
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
		if corrupt {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"corrupt":true}`))
			return
		}
		if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			var buf bytes.Buffer
			gz := gzip.NewWriter(&buf)
			_, _ = gz.Write(data)
			_ = gz.Close()
			w.Header().Set("Content-Encoding", "gzip")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(buf.Bytes())
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data)
	case p == "/api/biblioteca/sync/events":
		f.mu.Lock()
		down := f.sseDown
		ver := f.catalogVer
		if down {
			f.mu.Unlock()
			http.Error(w, "SSE caído", http.StatusInternalServerError)
			return
		}
		ch := make(chan string, 16)
		f.sseSubs[ch] = struct{}{}
		f.mu.Unlock()
		defer func() {
			f.mu.Lock()
			delete(f.sseSubs, ch)
			f.mu.Unlock()
		}()
		flusher, _ := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprintf(w, "event: version\ndata: %s\n\n", ver)
		if flusher != nil {
			flusher.Flush()
		}
		for {
			select {
			case <-r.Context().Done():
				return
			case <-f.shutdown:
				return
			case v, ok := <-ch:
				if !ok {
					return
				}
				if _, err := fmt.Fprintf(w, "event: version\ndata: %s\n\n", v); err != nil {
					return
				}
				if flusher != nil {
					flusher.Flush()
				}
			}
		}
	case strings.HasPrefix(p, "/web/file/"):
		hash := strings.TrimPrefix(p, "/web/file/")
		f.mu.Lock()
		data, ok := f.webContents[hash]
		f.webRequests[hash]++
		f.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(data)
	case strings.HasPrefix(p, "/api/biblioteca/img/"):
		rest := strings.TrimPrefix(p, "/api/biblioteca/img/")
		parts := strings.SplitN(rest, "/", 2)
		if len(parts) != 2 {
			http.NotFound(w, r)
			return
		}
		key := strings.TrimSuffix(parts[1], ".jpg")
		f.mu.Lock()
		f.imgRequests[key]++
		f.imgCur++
		if f.imgCur > f.imgMax {
			f.imgMax = f.imgCur
		}
		delay := f.imgDelay
		missing := f.missingImg[key]
		f.mu.Unlock()
		if delay > 0 {
			timer := time.NewTimer(delay)
			select {
			case <-timer.C:
			case <-r.Context().Done():
				timer.Stop()
				f.mu.Lock()
				f.imgCur--
				f.mu.Unlock()
				return
			}
		}
		f.mu.Lock()
		f.imgCur--
		f.mu.Unlock()
		if missing {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write([]byte("JPEG:" + key))
	default:
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "pasarela falsa: no se pudo leer el cuerpo: "+err.Error(), http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		f.gatewayPaths = append(f.gatewayPaths, p)
		f.gatewayXFF = append(f.gatewayXFF, append([]string(nil), r.Header.Values("X-Forwarded-For")...))
		f.gatewayMethods = append(f.gatewayMethods, r.Method)
		f.gatewayBodies = append(f.gatewayBodies, string(body))
		f.gatewayOrigins = append(f.gatewayOrigins, r.Header.Get("Origin"))
		f.gatewaySecSite = append(f.gatewaySecSite, r.Header.Get("Sec-Fetch-Site"))
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}
}

func testLogger() *log.Logger {
	return log.New(io.Discard, "", 0)
}

func startMirror(t *testing.T, opts Options) (*Mirror, string) {
	t.Helper()
	if opts.Logger == nil {
		opts.Logger = testLogger()
	}
	if opts.Listen == "" {
		opts.Listen = "127.0.0.1:0"
	}
	m, err := New(opts)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	addr, err := m.Start(context.Background())
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = m.Close() })
	return m, addr
}

var testHTTP = &http.Client{Timeout: 4 * time.Second}

func httpGet(t *testing.T, url string) (int, http.Header, []byte) {
	t.Helper()
	resp, err := testHTTP.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("leyendo %s: %v", url, err)
	}
	return resp.StatusCode, resp.Header.Clone(), body
}

func waitFor(t *testing.T, timeout time.Duration, what string, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if fn() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("tiempo de espera agotado: %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func localManifest(t *testing.T, addr string) (string, int) {
	t.Helper()
	status, _, body := httpGet(t, addr+"/api/biblioteca/sync/manifest")
	if status != http.StatusOK {
		return "", status
	}
	var man struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(body, &man); err != nil {
		t.Fatalf("manifiesto local no es JSON: %v", err)
	}
	return man.Version, status
}

func waitLocalVersion(t *testing.T, addr, want string, timeout time.Duration) {
	t.Helper()
	waitFor(t, timeout, "versión local "+want, func() bool {
		version, status := localManifest(t, addr)
		return status == http.StatusOK && version == want
	})
}

func localStatus(t *testing.T, addr string) status {
	t.Helper()
	code, _, body := httpGet(t, addr+"/api/local/status")
	if code != http.StatusOK {
		t.Fatalf("estado local: HTTP %d", code)
	}
	var st status
	if err := json.Unmarshal(body, &st); err != nil {
		t.Fatalf("estado local no es JSON: %v", err)
	}
	return st
}

type sseMsg struct {
	event   string
	data    string
	comment string
}

type sseClient struct {
	ch     chan sseMsg
	cancel context.CancelFunc
}

func openSSE(t *testing.T, url string) *sseClient {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		cancel()
		t.Fatalf("SSE %s: %v", url, err)
	}
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		cancel()
		t.Fatalf("SSE %s: %v", url, err)
	}
	if resp.StatusCode != http.StatusOK {
		cancel()
		t.Fatalf("SSE %s: HTTP %d", url, resp.StatusCode)
	}
	ch := make(chan sseMsg, 256)
	go func() {
		defer close(ch)
		defer resp.Body.Close()
		reader := bufio.NewReader(resp.Body)
		var event, data string
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimRight(line, "\r\n")
			if line == "" {
				if event != "" || data != "" {
					select {
					case ch <- sseMsg{event: event, data: data}:
					case <-ctx.Done():
						return
					}
				}
				event, data = "", ""
				continue
			}
			if strings.HasPrefix(line, ":") {
				select {
				case ch <- sseMsg{comment: line}:
				case <-ctx.Done():
					return
				}
				continue
			}
			field, value, found := strings.Cut(line, ":")
			if !found {
				field, value = line, ""
			} else {
				value = strings.TrimPrefix(value, " ")
			}
			switch field {
			case "event":
				event = value
			case "data":
				if data == "" {
					data = value
				} else {
					data += "\n" + value
				}
			}
		}
	}()
	t.Cleanup(cancel)
	return &sseClient{ch: ch, cancel: cancel}
}

func (c *sseClient) waitEvent(t *testing.T, event, data string, timeout time.Duration) time.Duration {
	t.Helper()
	start := time.Now()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case msg, ok := <-c.ch:
			if !ok {
				t.Fatalf("SSE local cerrado esperando %s=%s", event, data)
			}
			if msg.event == event && (data == "" || msg.data == data) {
				return time.Since(start)
			}
		case <-timer.C:
			t.Fatalf("tiempo agotado esperando SSE local %s=%s", event, data)
		}
	}
}

func (c *sseClient) waitSeen(t *testing.T, wanted map[string]string, timeout time.Duration) {
	t.Helper()
	seen := make(map[string]bool)
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for len(seen) < len(wanted) {
		select {
		case msg, ok := <-c.ch:
			if !ok {
				t.Fatalf("SSE local cerrado; faltan %v", wanted)
			}
			if want, ok := wanted[msg.event]; ok && msg.data == want {
				seen[msg.event] = true
			}
		case <-timer.C:
			t.Fatalf("tiempo agotado esperando eventos SSE locales %v", wanted)
		}
	}
}
