package vigilia

import (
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

	"lauds/common/catalog"
	"lauds/common/model"
	"lauds/common/plexapi"
	"lauds/common/syncpack"
	"lauds/core/configfile"
	"lauds/core/events"
	"lauds/core/host"
	"lauds/core/registry"
	"lauds/core/server"
	"lauds/modules/vigilia/cine"
)

const (
	testRemoteLocal   = "127.0.0.1:12345"
	testRemoteTailnet = "100.100.1.1:12345"
	testRemotePublic  = "203.0.113.5:12345"
	jsonContentType   = "application/json; charset=utf-8"
)

type Options struct {
	Catalog             *catalog.Catalog
	Read                func(ctx context.Context) (*model.Snapshot, error)
	TrustedNetworks     []string
	Logger              *log.Logger
	Cine                *cine.Store
	CineUpdate          func(ctx context.Context) error
	CineRefreshInterval time.Duration
	CineMinInterval     time.Duration
	CinePhotosDir       string
	Plex                *plexapi.Client
	Play                PlayOptions
}

func testOptions(cat *catalog.Catalog, read func(context.Context) (*model.Snapshot, error)) Options {
	return Options{
		Catalog:         cat,
		Read:            read,
		TrustedNetworks: []string{"127.0.0.0/8", "100.64.0.0/10"},
		Logger:          log.New(io.Discard, "", 0),
	}
}

type fakeBiblioteca struct {
	cat     *catalog.Catalog
	read    func(context.Context) (*model.Snapshot, error)
	gen     uint64
	loaded  bool
	version int
	exts    map[string]*syncpack.Extension
	host    *host.Host
	mu      sync.Mutex
	imgs    *fakeImageSources
}

func newFakeBiblioteca(cat *catalog.Catalog, read func(context.Context) (*model.Snapshot, error)) *fakeBiblioteca {
	return &fakeBiblioteca{
		cat:  cat,
		read: read,
		exts: map[string]*syncpack.Extension{},
		imgs: &fakeImageSources{sources: map[string]http.Handler{}},
	}
}

func (f *fakeBiblioteca) Info() host.Info {
	return host.Info{
		ID:       "biblioteca",
		Name:     "Biblioteca",
		Provides: []string{"biblioteca.catalog", "biblioteca.sync", "biblioteca.images"},
		Required: true,
	}
}
func (f *fakeBiblioteca) Prepare(ctx context.Context, h *host.Host) error {
	f.host = h
	if err := h.Provide("biblioteca.catalog", f); err != nil {
		return err
	}
	if err := h.Provide("biblioteca.sync", f); err != nil {
		return err
	}
	return h.Provide("biblioteca.images", f)
}
func (f *fakeBiblioteca) Mount(r *host.Router) {
	r.Handle("/sync/manifest", http.HandlerFunc(f.handleManifest))
	r.Handle("/img/", f.imgs.handler())
}
func (f *fakeBiblioteca) Start(ctx context.Context) error { return nil }
func (f *fakeBiblioteca) Stop(ctx context.Context) error  { return nil }
func (f *fakeBiblioteca) Loaded() bool                    { return f.cat.Loaded() }
func (f *fakeBiblioteca) Snapshot() *model.Snapshot       { return f.cat.Snapshot() }
func (f *fakeBiblioteca) Item(id string) (catalog.ItemDetail, bool) {
	return f.cat.Item(id)
}
func (f *fakeBiblioteca) Deleted() (map[string]bool, error) { return map[string]bool{}, nil }
func (f *fakeBiblioteca) Generation() uint64                { return f.gen }

func (f *fakeBiblioteca) SetExtension(name string, ext *syncpack.Extension) bool {
	if name == "" {
		return false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.exts[name] = ext
	if !f.loaded {
		return false
	}
	f.version++
	return true
}

func (f *fakeBiblioteca) ChunkRows() int { return 100 }

func (f *fakeBiblioteca) AddSource(prefix string, h http.Handler) {
	f.imgs.AddSource(prefix, h)
}

func (f *fakeBiblioteca) refresh(ctx context.Context) error {
	snap, err := f.read(ctx)
	if err != nil {
		return err
	}
	if snap == nil {
		return fmt.Errorf("la lectura de Plex devolvió un snapshot nulo")
	}
	f.cat.Replace(snap)
	f.gen++
	f.mu.Lock()
	f.loaded = true
	f.version++
	f.mu.Unlock()
	if f.host != nil {
		f.host.Publish("catalog.published", map[string]any{"read_at": snap.ReadAt})
	}
	return nil
}

func (f *fakeBiblioteca) handleManifest(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	loaded := f.loaded
	version := f.version
	doc := map[string]any{}
	if loaded {
		doc["version"] = fmt.Sprintf("v%d", version)
		for name, ext := range f.exts {
			if ext == nil {
				doc[name] = nil
			} else {
				doc[name] = ext.Doc
			}
		}
	}
	f.mu.Unlock()
	if !loaded {
		w.Header().Set("Content-Type", jsonContentType)
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":"el catálogo aún no está cargado"}` + "\n"))
		return
	}
	w.Header().Set("Content-Type", jsonContentType)
	_ = json.NewEncoder(w).Encode(doc)
}

type fakeImageSources struct {
	mu      sync.RWMutex
	sources map[string]http.Handler
}

func (f *fakeImageSources) AddSource(prefix string, h http.Handler) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if h == nil {
		delete(f.sources, prefix)
		return
	}
	f.sources[prefix] = h
}

func (f *fakeImageSources) handler() http.Handler {
	imgPrefix := "/api/biblioteca/img/"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if strings.HasPrefix(path, imgPrefix) {
			path = "/img/" + strings.TrimPrefix(path, imgPrefix)
		}
		parts := strings.Split(strings.TrimPrefix(path, "/img/"), "/")
		name := ""
		if len(parts) >= 2 {
			name = parts[1]
		}
		f.mu.RLock()
		var chosen string
		var source http.Handler
		for prefix, candidate := range f.sources {
			if strings.HasPrefix(name, prefix) && len(prefix) > len(chosen) {
				chosen = prefix
				source = candidate
			}
		}
		f.mu.RUnlock()
		if source != nil {
			cloned := r.Clone(r.Context())
			urlCopy := *r.URL
			urlCopy.Path = path
			cloned.URL = &urlCopy
			source.ServeHTTP(w, cloned)
			return
		}
		if name == "portada.jpg" {
			w.Header().Set("Content-Type", "image/jpeg")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("jpeg-falso"))
			return
		}
		w.Header().Set("Content-Type", jsonContentType)
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"no encontrado"}` + "\n"))
	})
}

type testServer struct {
	*Module
	reg  *registry.Registry
	srv  *server.Server
	bus  *events.Bus
	fake *fakeBiblioteca
	once sync.Once
}

func (s *testServer) Handler() http.Handler { return s.srv.Handler() }
func (s *testServer) Refresh(ctx context.Context) error {
	return s.fake.refresh(ctx)
}
func (s *testServer) Close() error {
	var err error
	s.once.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		s.reg.Stop(ctx)
		s.bus.Close()
	})
	return err
}

func newTestServer(t *testing.T, opts Options) *testServer {
	t.Helper()
	if opts.Logger == nil {
		opts.Logger = log.New(io.Discard, "", 0)
	}
	if opts.Catalog == nil || opts.Read == nil {
		t.Fatal("vigilia: Catalog y Read obligatorios en la prueba")
	}
	if len(opts.TrustedNetworks) == 0 {
		opts.TrustedNetworks = []string{"127.0.0.0/8", "100.64.0.0/10"}
	}
	file := &configfile.File{
		Core: configfile.Core{
			Listen:          ":8097",
			TrustedNetworks: append([]string(nil), opts.TrustedNetworks...),
			DataDir:         t.TempDir(),
			TmpDir:          t.TempDir(),
		},
		Modules: map[string]json.RawMessage{},
	}
	bus := events.NewBus(opts.Logger)
	reg := registry.New(registry.Options{Config: file, Bus: bus, Logger: opts.Logger})
	fake := newFakeBiblioteca(opts.Catalog, opts.Read)
	if err := reg.Register(fake); err != nil {
		t.Fatalf("Register biblioteca: %v", err)
	}
	mod := &Module{
		injected:            true,
		logger:              opts.Logger,
		cine:                opts.Cine,
		cineUpdate:          opts.CineUpdate,
		cineRefreshInterval: opts.CineRefreshInterval,
		cineMinInterval:     opts.CineMinInterval,
		cinePhotosDir:       opts.CinePhotosDir,
		plex:                opts.Plex,
		play:                opts.Play,
	}
	if err := reg.Register(mod); err != nil {
		t.Fatalf("Register vigilia: %v", err)
	}
	if err := reg.Prepare(context.Background()); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	srv, err := server.New(server.Options{Config: file, Registry: reg, Bus: bus, Logger: opts.Logger})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	if err := reg.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	return &testServer{Module: mod, reg: reg, srv: srv, bus: bus, fake: fake}
}

func doRequest(t *testing.T, handler http.Handler, method, target, body, remote string) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, reader)
	req.RemoteAddr = remote
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func basicSnapshot(readAt time.Time) *model.Snapshot {
	idx := int64(1)
	return &model.Snapshot{
		Server: model.ServerPlex,
		ReadAt: readAt,
		Libraries: []model.Library{
			{ID: "lib1", Name: "Películas", Kind: model.LibraryMovies},
		},
		Items: []model.Item{
			{
				ID:        "plex:item:1",
				Kind:      model.KindMovie,
				LibraryID: "lib1",
				Title:     "Una película",
				Index:     &idx,
				Media:     []model.MediaVersion{},
			},
		},
		Report: model.Report{SchemaVersion: "1", Totals: map[string]int64{"items": 1}},
	}
}

func decodeError(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("respuesta no JSON: %q: %v", rec.Body.String(), err)
	}
	if body.Error == "" {
		t.Fatalf("respuesta sin campo error: %q", rec.Body.String())
	}
	return body.Error
}

func int64Ptr(v int64) *int64 { return &v }
