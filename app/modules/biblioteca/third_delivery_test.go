package biblioteca

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"lauds/common/catalog"
	"lauds/common/model"
	"lauds/common/webstatic"
	"lauds/modules/biblioteca/images"
	syncpkg "lauds/modules/biblioteca/sync"
)

func writeSolidJPEG(t *testing.T, width, height int, r, g, b uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i] = r
		img.Pix[i+1] = g
		img.Pix[i+2] = b
		img.Pix[i+3] = 255
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatalf("codificar JPEG: %v", err)
	}
	return buf.Bytes()
}

func waitPregenerating(t *testing.T, handler http.Handler, want bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	var last bool
	for {
		rec := doRequest(t, handler, http.MethodGet, "/api/core/status", "", testRemoteLocal)
		if rec.Code == http.StatusOK {
			var status struct {
				Images struct {
					Pregenerating bool `json:"pregenerating"`
				} `json:"images"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
				t.Fatalf("/api/core/status JSON: %v", err)
			}
			last = status.Images.Pregenerating
			if last == want {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("timeout esperando images.pregenerating=%v (último %v)", want, last)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func thirdDeliverySnapshot(readAt time.Time) *model.Snapshot {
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
				Images:    model.Images{Poster: "media://posters/cover.jpg"},
			},
		},
		Report: model.Report{SchemaVersion: "1", Totals: map[string]int64{"items": 1}},
	}
}

func TestThirdDeliveryRoutesWithRealModules(t *testing.T) {
	plexDir := t.TempDir()
	coverPath := filepath.Join(plexDir, "Media", "localhost", "posters", "cover.jpg")
	if err := os.MkdirAll(filepath.Dir(coverPath), 0o755); err != nil {
		t.Fatalf("crear carpeta de portadas: %v", err)
	}
	if err := os.WriteFile(coverPath, writeSolidJPEG(t, 200, 300, 51, 102, 153), 0o644); err != nil {
		t.Fatalf("escribir portada: %v", err)
	}
	logger := log.New(io.Discard, "", 0)
	store, err := images.New(images.Options{
		PlexDataDir: plexDir,
		CacheDir:    t.TempDir(),
		Widths:      []int{240, 480},
		Logger:      logger,
	})
	if err != nil {
		t.Fatalf("images.New: %v", err)
	}
	publisher := syncpkg.New(syncpkg.Options{
		ChunkRows: 100,
		Widths:    []int{240, 480},
		Logger:    logger,
	})
	webDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(webDir, "index.html"), []byte("<html>inicio</html>"), 0o644); err != nil {
		t.Fatalf("escribir index.html: %v", err)
	}
	site, err := webstatic.New(webDir)
	if err != nil {
		t.Fatalf("webstatic.New: %v", err)
	}
	snap := thirdDeliverySnapshot(time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC))
	opts := testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return snap, nil
	})
	opts.Images = store
	opts.Sync = publisher
	opts.Web = site
	srv := newTestServer(t, opts)

	if err := srv.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	waitPregenerating(t, srv.Handler(), false)

	rec := doRequest(t, srv.Handler(), http.MethodGet, "/", "", testRemoteLocal)
	if rec.Code != http.StatusOK || rec.Body.String() != "<html>inicio</html>" {
		t.Fatalf("GET / = %d %q", rec.Code, rec.Body.String())
	}
	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/biblioteca/sync/manifest", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/biblioteca/sync/manifest = %d: %s", rec.Code, rec.Body.String())
	}
	var manifest struct {
		Version   string `json:"version"`
		Libraries []struct {
			Top []struct {
				Hash string `json:"hash"`
			} `json:"top"`
		} `json:"libraries"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &manifest); err != nil {
		t.Fatalf("manifiesto JSON: %v", err)
	}
	if manifest.Version == "" || len(manifest.Libraries) != 1 || len(manifest.Libraries[0].Top) == 0 {
		t.Fatalf("manifiesto inesperado: %+v", manifest)
	}
	if manifest.Version != publisher.Version() {
		t.Errorf("versión del manifiesto %q != Publisher.Version() %q", manifest.Version, publisher.Version())
	}
	key := store.Key("plex:item:1")
	if key == "" {
		t.Fatal("Key de la película vacía tras Refresh")
	}
	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/biblioteca/img/240/"+key+".jpg", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/biblioteca/img/240/<key>.jpg = %d: %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/jpeg" {
		t.Errorf("Content-Type de la miniatura = %q", ct)
	}
	// El color generado por la pregeneración cambia la versión publicada.
	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/core/status", "", testRemoteLocal)
	var status struct {
		Sync struct {
			Version string `json:"version"`
		} `json:"sync"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
		t.Fatalf("/api/core/status JSON: %v", err)
	}
	if status.Sync.Version != manifest.Version {
		t.Errorf("status sync.version = %q, manifiesto %q", status.Sync.Version, manifest.Version)
	}

	for _, target := range []string{"/", "/api/biblioteca/sync/manifest", "/api/biblioteca/img/240/" + key + ".jpg"} {
		rec := doRequest(t, srv.Handler(), http.MethodGet, target, "", testRemotePublic)
		if rec.Code != http.StatusForbidden {
			t.Errorf("pública %s: código %d, se esperaba 403", target, rec.Code)
		}
	}
}

func TestJSONGzip(t *testing.T) {
	libs := make([]model.Library, 0, 80)
	for i := 0; i < 80; i++ {
		libs = append(libs, model.Library{
			ID:   "lib" + strings.Repeat("x", 8) + string(rune('a'+i%26)),
			Name: "Biblioteca de prueba con nombre largo " + strings.Repeat("y", 40),
			Kind: model.LibraryMovies,
		})
	}
	snap := &model.Snapshot{Server: model.ServerPlex, ReadAt: time.Now(), Libraries: libs}
	srv := newTestServer(t, testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return snap, nil
	}))
	if err := srv.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/biblioteca/libraries", nil)
	req.RemoteAddr = testRemoteLocal
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("libraries gzip: código %d", rec.Code)
	}
	if enc := rec.Header().Get("Content-Encoding"); enc != "gzip" {
		t.Fatalf("Content-Encoding = %q, se esperaba gzip", enc)
	}
	if vary := rec.Header().Values("Vary"); !strings.Contains(strings.Join(vary, ","), "Accept-Encoding") {
		t.Errorf("Vary = %v, debería incluir Accept-Encoding", vary)
	}
	zr, err := gzip.NewReader(bytes.NewReader(rec.Body.Bytes()))
	if err != nil {
		t.Fatalf("cuerpo no gzip: %v", err)
	}
	plain, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("descomprimir: %v", err)
	}
	_ = zr.Close()
	var got []catalog.LibrarySummary
	if err := json.Unmarshal(plain, &got); err != nil || len(got) != len(libs) {
		t.Fatalf("JSON descomprimido inesperado: %v %q", err, plain)
	}

	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/biblioteca/libraries", "", testRemoteLocal)
	if enc := rec.Header().Get("Content-Encoding"); enc != "" {
		t.Errorf("sin Accept-Encoding no debería comprimir: %q", enc)
	}
	if vary := rec.Header().Values("Vary"); !strings.Contains(strings.Join(vary, ","), "Accept-Encoding") {
		t.Errorf("Vary sin comprimir = %v, debería incluir Accept-Encoding", vary)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/biblioteca/libraries", nil)
	req.RemoteAddr = testRemoteLocal
	req.Header.Set("Accept-Encoding", "gzip;q=0")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if enc := rec.Header().Get("Content-Encoding"); enc != "" {
		t.Errorf("gzip;q=0 no debería comprimir: %q", enc)
	}
	if vary := rec.Header().Values("Vary"); !strings.Contains(strings.Join(vary, ","), "Accept-Encoding") {
		t.Errorf("Vary con gzip;q=0 = %v, debería incluir Accept-Encoding", vary)
	}

	// Cuerpo pequeño: no se comprime aunque se acepte gzip.
	req = httptest.NewRequest(http.MethodGet, "/api/core/status", nil)
	req.RemoteAddr = testRemoteLocal
	req.Header.Set("Accept-Encoding", "gzip")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if enc := rec.Header().Get("Content-Encoding"); enc != "" {
		t.Errorf("/api/core/status pequeño no debería comprimirse: %q", enc)
	}
}

func TestRefreshCancelsPreviousPregeneration(t *testing.T) {
	jpegData := writeSolidJPEG(t, 120, 180, 200, 50, 50)
	aStarted := make(chan struct{}, 1)
	releaseA := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseA) }) }
	defer release()
	var bRequests int32
	imageServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/a.jpg":
			select {
			case aStarted <- struct{}{}:
			default:
			}
			<-releaseA
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(jpegData)
		case "/b.jpg":
			atomic.AddInt32(&bRequests, 1)
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(jpegData)
		default:
			http.NotFound(w, r)
		}
	}))
	defer imageServer.Close()

	logger := log.New(io.Discard, "", 0)
	store, err := images.New(images.Options{
		PlexDataDir: t.TempDir(),
		CacheDir:    t.TempDir(),
		Widths:      []int{240},
		HTTPClient:  imageServer.Client(),
		Logger:      logger,
	})
	if err != nil {
		t.Fatalf("images.New: %v", err)
	}
	publisher := syncpkg.New(syncpkg.Options{ChunkRows: 100, Widths: []int{240}, Logger: logger})

	item := func(id, title, poster string) model.Item {
		return model.Item{
			ID:        id,
			Kind:      model.KindMovie,
			LibraryID: "lib1",
			Title:     title,
			Images:    model.Images{Poster: poster},
		}
	}
	snap1 := &model.Snapshot{
		Server:    model.ServerPlex,
		ReadAt:    time.Now(),
		Libraries: []model.Library{{ID: "lib1", Name: "Películas", Kind: model.LibraryMovies}},
		Items: []model.Item{
			item("plex:item:a", "A", imageServer.URL+"/a.jpg"),
			item("plex:item:b", "B", imageServer.URL+"/b.jpg"),
		},
	}
	snap2 := &model.Snapshot{
		Server:    model.ServerPlex,
		ReadAt:    time.Now().Add(time.Second),
		Libraries: []model.Library{{ID: "lib1", Name: "Películas", Kind: model.LibraryMovies}},
		Items: []model.Item{
			item("plex:item:c", "C", ""),
		},
	}
	var current atomic.Pointer[model.Snapshot]
	current.Store(snap1)
	opts := testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return current.Load(), nil
	})
	opts.Images = store
	opts.Sync = publisher
	srv := newTestServer(t, opts)

	if err := srv.Refresh(context.Background()); err != nil {
		t.Fatalf("primer Refresh: %v", err)
	}
	select {
	case <-aStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("la pregeneración no llegó a pedir /a.jpg")
	}

	current.Store(snap2)
	if err := srv.Refresh(context.Background()); err != nil {
		t.Fatalf("segundo Refresh: %v", err)
	}
	version2 := publisher.Version()
	if version2 == "" {
		t.Fatal("sin versión tras el segundo Refresh")
	}
	release()
	waitPregenerating(t, srv.Handler(), false)

	if n := atomic.LoadInt32(&bRequests); n != 0 {
		t.Errorf("la pregeneración cancelada siguió con /b.jpg (%d peticiones)", n)
	}
	if got := publisher.Version(); got != version2 {
		t.Errorf("la versión cambió a %q tras cancelar la pregeneración; se esperaba %q", got, version2)
	}
}

func TestFailedRefreshRelaunchesPregeneration(t *testing.T) {
	jpegData := writeSolidJPEG(t, 120, 180, 90, 40, 10)
	aStarted := make(chan struct{})
	bStarted := make(chan struct{})
	releaseA := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseA) }) }
	imageServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/a.jpg":
			select {
			case <-aStarted:
			default:
				close(aStarted)
				<-releaseA
			}
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(jpegData)
		case "/b.jpg":
			select {
			case <-bStarted:
			default:
				close(bStarted)
			}
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(jpegData)
		default:
			http.NotFound(w, r)
		}
	}))

	logger := log.New(io.Discard, "", 0)
	store, err := images.New(images.Options{
		PlexDataDir: t.TempDir(),
		CacheDir:    t.TempDir(),
		Widths:      []int{240},
		HTTPClient:  imageServer.Client(),
		Logger:      logger,
	})
	if err != nil {
		t.Fatalf("images.New: %v", err)
	}
	item := func(id, title, poster string) model.Item {
		return model.Item{
			ID:        id,
			Kind:      model.KindMovie,
			LibraryID: "lib1",
			Title:     title,
			Images:    model.Images{Poster: poster},
		}
	}
	snap := &model.Snapshot{
		Server:    model.ServerPlex,
		ReadAt:    time.Now(),
		Libraries: []model.Library{{ID: "lib1", Name: "Películas", Kind: model.LibraryMovies}},
		Items: []model.Item{
			item("plex:item:a", "A", imageServer.URL+"/a.jpg"),
			item("plex:item:b", "B", imageServer.URL+"/b.jpg"),
		},
	}
	var fail atomic.Bool
	opts := testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		if fail.Load() {
			return nil, errors.New("plex caído")
		}
		return snap, nil
	})
	opts.Images = store
	srv := newTestServer(t, opts)
	defer func() {
		release()
		imageServer.Close()
		_ = srv.Close()
	}()

	if err := srv.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh inicial: %v", err)
	}
	select {
	case <-aStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("la pregeneración no llegó a pedir /a.jpg")
	}
	fail.Store(true)
	if err := srv.Refresh(context.Background()); err == nil {
		t.Fatal("la lectura fallida no devolvió error")
	}
	release()
	select {
	case <-bStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("la pregeneración no se relanzó tras la lectura fallida")
	}
}

func TestCloseCancelsBackgroundRefresh(t *testing.T) {
	started := make(chan struct{})
	canceled := make(chan error, 1)
	srv := newTestServer(t, testOptions(catalog.New(), func(ctx context.Context) (*model.Snapshot, error) {
		close(started)
		<-ctx.Done()
		canceled <- ctx.Err()
		return nil, ctx.Err()
	}))
	rec := doRequest(t, srv.Handler(), http.MethodPost, "/api/biblioteca/refresh", "", testRemoteLocal)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("POST refresh: código %d: %s", rec.Code, rec.Body.String())
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("el refresco en segundo plano no empezó")
	}
	if err := srv.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	select {
	case err := <-canceled:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("la lectura recibió %v, se esperaba context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Close no canceló el refresco en segundo plano")
	}
}

func TestLaunchPregenAfterCloseDoesNotStart(t *testing.T) {
	srv := newTestServer(t, testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return basicSnapshot(time.Now()), nil
	}))
	if err := srv.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	srv.mu.Lock()
	seqBefore := srv.pregenSeq
	srv.mu.Unlock()
	srv.launchPregen(basicSnapshot(time.Now()))
	srv.mu.Lock()
	seqAfter := srv.pregenSeq
	pregenerating := srv.pregenerating
	srv.mu.Unlock()
	if seqAfter != seqBefore || pregenerating {
		t.Fatalf("se lanzó una pregeneración tras Close: seq %d → %d, pregenerating=%v",
			seqBefore, seqAfter, pregenerating)
	}
	srv.Wait()
}

func TestCloseWaitsForPregeneration(t *testing.T) {
	jpegData := writeSolidJPEG(t, 100, 150, 30, 60, 90)
	started := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseServer := func() { releaseOnce.Do(func() { close(release) }) }
	imageServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write(jpegData)
	}))
	defer imageServer.Close()
	defer releaseServer()

	logger := log.New(io.Discard, "", 0)
	store, err := images.New(images.Options{
		PlexDataDir: t.TempDir(),
		CacheDir:    t.TempDir(),
		Widths:      []int{240},
		HTTPClient:  imageServer.Client(),
		Logger:      logger,
	})
	if err != nil {
		t.Fatalf("images.New: %v", err)
	}
	snap := &model.Snapshot{
		Server:    model.ServerPlex,
		ReadAt:    time.Now(),
		Libraries: []model.Library{{ID: "lib1", Name: "Películas", Kind: model.LibraryMovies}},
		Items: []model.Item{{
			ID: "plex:item:1", Kind: model.KindMovie, LibraryID: "lib1", Title: "Una",
			Images: model.Images{Poster: imageServer.URL + "/lenta.jpg"},
		}},
	}
	opts := testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return snap, nil
	})
	opts.Images = store
	srv := newTestServer(t, opts)
	if err := srv.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("la pregeneración no empezó")
	}

	closed := make(chan error, 1)
	go func() { closed <- srv.Close() }()
	select {
	case err := <-closed:
		t.Fatalf("Close volvió antes de terminar la pregeneración: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	releaseServer()
	select {
	case err := <-closed:
		if err != nil {
			t.Fatalf("Close: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Close no volvió tras desbloquear la pregeneración")
	}
}
