package biblioteca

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
	"lauds/common/webstatic"
	"lauds/core/configfile"
	"lauds/core/events"
	"lauds/core/registry"
	"lauds/core/server"
	"lauds/modules/biblioteca/health"
	"lauds/modules/biblioteca/images"
	"lauds/modules/biblioteca/removal"
	syncpkg "lauds/modules/biblioteca/sync"
)

const (
	testRemoteLocal   = "127.0.0.1:12345"
	testRemoteTailnet = "100.100.1.1:12345"
	testRemotePublic  = "203.0.113.5:12345"
	jsonContentType   = "application/json; charset=utf-8"
)

// Options reproduce las dependencias inyectables del servidor de prueba.
type Options struct {
	Catalog         *catalog.Catalog
	Read            func(ctx context.Context) (*model.Snapshot, error)
	TrustedNetworks []string
	Images          *images.Store
	Sync            *syncpkg.Publisher
	Web             *webstatic.Site
	Health          health.Options
	CheckFiles      bool
	Removal         *removal.Remover
	HealthFS        health.FS
	Logger          *log.Logger
}

func testOptions(cat *catalog.Catalog, read func(context.Context) (*model.Snapshot, error)) Options {
	return Options{
		Catalog:         cat,
		Read:            read,
		TrustedNetworks: []string{"127.0.0.0/8", "100.64.0.0/10"},
		Logger:          log.New(io.Discard, "", 0),
	}
}

type testServer struct {
	*Module
	reg *registry.Registry
	srv *server.Server
	bus *events.Bus
}

func newTestServer(t *testing.T, opts Options) *testServer {
	t.Helper()
	if opts.Logger == nil {
		opts.Logger = log.New(io.Discard, "", 0)
	}
	if opts.Catalog == nil {
		t.Fatal("biblioteca: Catalog obligatorio en la prueba")
	}
	if opts.Read == nil {
		t.Fatal("biblioteca: Read obligatorio en la prueba")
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
			WebDir:          "",
		},
		Modules: map[string]json.RawMessage{},
	}
	bus := events.NewBus(opts.Logger)
	reg := registry.New(registry.Options{Config: file, Bus: bus, Logger: opts.Logger})
	mod := &Module{
		injected:   true,
		catalog:    opts.Catalog,
		read:       opts.Read,
		images:     opts.Images,
		sync:       opts.Sync,
		removal:    opts.Removal,
		healthCfg:  opts.Health,
		healthFS:   opts.HealthFS,
		checkFiles: opts.CheckFiles,
		logger:     opts.Logger,
		sources:    map[string]http.Handler{},
	}
	if err := reg.Register(mod); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := reg.Prepare(context.Background()); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	var shell http.Handler
	if opts.Web != nil {
		shell = opts.Web.Handler()
	}
	srv, err := server.New(server.Options{
		Config:   file,
		Registry: reg,
		Bus:      bus,
		Shell:    shell,
		Logger:   opts.Logger,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	if err := reg.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	return &testServer{Module: mod, reg: reg, srv: srv, bus: bus}
}

func (s *testServer) Handler() http.Handler { return s.srv.Handler() }

func (s *testServer) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s.reg.Stop(ctx)
	s.bus.Close()
	return nil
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
