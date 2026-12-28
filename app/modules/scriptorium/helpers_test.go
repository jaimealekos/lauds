package scriptorium

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"lauds/common/catalog"
	"lauds/common/model"
	"lauds/core/configfile"
	"lauds/core/events"
	"lauds/core/host"
	"lauds/core/registry"
	"lauds/core/server"
	"lauds/modules/scriptorium/compression"
)

const (
	testRemoteLocal  = "127.0.0.1:12345"
	testRemotePublic = "203.0.113.5:12345"
)

type Options struct {
	Catalog         *catalog.Catalog
	Read            func(ctx context.Context) (*model.Snapshot, error)
	Compression     compression.Params
	CompressionURL  string
	TrustedNetworks []string
	Logger          *log.Logger
}

func testOptions(cat *catalog.Catalog, read func(context.Context) (*model.Snapshot, error)) Options {
	return Options{
		Catalog:         cat,
		Read:            read,
		TrustedNetworks: []string{"127.0.0.0/8", "100.64.0.0/10"},
		CompressionURL:  "http://127.0.0.1:1",
		Logger:          log.New(io.Discard, "", 0),
	}
}

type fakeBiblioteca struct {
	cat  *catalog.Catalog
	read func(context.Context) (*model.Snapshot, error)
	gen  uint64
	host *host.Host
}

func (f *fakeBiblioteca) Info() host.Info {
	return host.Info{ID: "biblioteca", Name: "Biblioteca", Provides: []string{"biblioteca.catalog"}, Required: true}
}
func (f *fakeBiblioteca) Prepare(ctx context.Context, h *host.Host) error {
	f.host = h
	return h.Provide("biblioteca.catalog", f)
}
func (f *fakeBiblioteca) Mount(r *host.Router)            {}
func (f *fakeBiblioteca) Start(ctx context.Context) error { return nil }
func (f *fakeBiblioteca) Stop(ctx context.Context) error  { return nil }
func (f *fakeBiblioteca) Loaded() bool                    { return f.cat.Loaded() }
func (f *fakeBiblioteca) Snapshot() *model.Snapshot       { return f.cat.Snapshot() }
func (f *fakeBiblioteca) Item(id string) (catalog.ItemDetail, bool) {
	return f.cat.Item(id)
}
func (f *fakeBiblioteca) Deleted() (map[string]bool, error) { return map[string]bool{}, nil }
func (f *fakeBiblioteca) Generation() uint64                { return f.gen }
func (f *fakeBiblioteca) refresh(ctx context.Context) error {
	snap, err := f.read(ctx)
	if err != nil {
		return err
	}
	f.cat.Replace(snap)
	f.gen++
	return nil
}

type testServer struct {
	*Module
	reg *registry.Registry
	srv *server.Server
	bus *events.Bus
}

func (s *testServer) Handler() http.Handler { return s.srv.Handler() }
func (s *testServer) Refresh(ctx context.Context) error {
	mod, _, _ := s.reg.Module("biblioteca")
	return mod.(*fakeBiblioteca).refresh(ctx)
}
func (s *testServer) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s.reg.Stop(ctx)
	s.bus.Close()
	return nil
}

func newTestServer(t *testing.T, opts Options) *testServer {
	t.Helper()
	if opts.Logger == nil {
		opts.Logger = log.New(io.Discard, "", 0)
	}
	if opts.Catalog == nil || opts.Read == nil {
		t.Fatal("scriptorium: Catalog y Read obligatorios en la prueba")
	}
	if len(opts.TrustedNetworks) == 0 {
		opts.TrustedNetworks = []string{"127.0.0.0/8", "100.64.0.0/10"}
	}
	if opts.CompressionURL == "" {
		opts.CompressionURL = "http://127.0.0.1:1"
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
	fake := &fakeBiblioteca{cat: opts.Catalog, read: opts.Read}
	if err := reg.Register(fake); err != nil {
		t.Fatalf("Register biblioteca: %v", err)
	}
	mod := &Module{
		injected:       true,
		compressionURL: opts.CompressionURL,
		params:         opts.Compression,
		logger:         opts.Logger,
	}
	if err := reg.Register(mod); err != nil {
		t.Fatalf("Register scriptorium: %v", err)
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
	return &testServer{Module: mod, reg: reg, srv: srv, bus: bus}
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

func newLoadedCompressionServer(t *testing.T, snap *model.Snapshot, compressionURL string) (*testServer, *catalog.Catalog) {
	t.Helper()
	cat := catalog.New()
	opts := testOptions(cat, func(context.Context) (*model.Snapshot, error) {
		return snap, nil
	})
	opts.Compression = testCompressionParams()
	if compressionURL != "" {
		opts.CompressionURL = compressionURL
	}
	srv := newTestServer(t, opts)
	if err := srv.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	return srv, cat
}
