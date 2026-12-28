package biblioteca

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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
	"lauds/modules/biblioteca/health"
	"lauds/modules/biblioteca/removal"
	syncpkg "lauds/modules/biblioteca/sync"
)

func duplicateSnapshot(root string, bestSize, worstSize int64) (*model.Snapshot, string, string) {
	bestPath := filepath.Join(root, "best.mkv")
	worstPath := filepath.Join(root, "worst.mkv")
	bestW, bestH := int64(1920), int64(1080)
	worstW, worstH := int64(1280), int64(720)
	snap := &model.Snapshot{
		Server: model.ServerPlex,
		ReadAt: time.Now(),
		Libraries: []model.Library{{
			ID:    "lib1",
			Name:  "Películas",
			Kind:  model.LibraryMovies,
			Paths: []string{root},
		}},
		Items: []model.Item{
			{
				ID:          "plex:item:1",
				Kind:        model.KindMovie,
				LibraryID:   "lib1",
				Title:       "Mejor copia",
				ExternalIDs: map[string]string{"imdb": "tt0133093"},
				Media: []model.MediaVersion{{
					ID:         "m-best",
					Width:      &bestW,
					Height:     &bestH,
					VideoCodec: "hevc",
					SizeBytes:  &bestSize,
					Parts: []model.MediaPart{{
						ID:        "p-best",
						Path:      bestPath,
						SizeBytes: &bestSize,
						Streams:   []model.Stream{{Kind: model.StreamAudio, Language: "es"}},
					}},
				}},
			},
			{
				ID:          "plex:item:2",
				Kind:        model.KindMovie,
				LibraryID:   "lib1",
				Title:       "Peor copia",
				ExternalIDs: map[string]string{"imdb": "tt0133093"},
				Media: []model.MediaVersion{{
					ID:         "m-worst",
					Width:      &worstW,
					Height:     &worstH,
					VideoCodec: "h264",
					SizeBytes:  &worstSize,
					Parts: []model.MediaPart{{
						ID:        "p-worst",
						Path:      worstPath,
						SizeBytes: &worstSize,
						Streams:   []model.Stream{{Kind: model.StreamAudio, Language: "en"}},
					}},
				}},
			},
		},
	}
	return snap, bestPath, worstPath
}

type gatedHealthFS struct {
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (f *gatedHealthFS) Stat(string) (int64, bool, error) { return 100, false, nil }

func (f *gatedHealthFS) Walk(root string, fn func(path string, size int64) error) error {
	f.once.Do(func() { close(f.started) })
	<-f.release
	return nil
}

func manifestHealth(t *testing.T, handler http.Handler) (string, string) {
	t.Helper()
	rec := doRequest(t, handler, http.MethodGet, "/api/biblioteca/sync/manifest", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/biblioteca/sync/manifest = %d: %s", rec.Code, rec.Body.String())
	}
	var manifest struct {
		Version string `json:"version"`
		Health  *struct {
			Files string `json:"files"`
		} `json:"health"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &manifest); err != nil {
		t.Fatalf("manifiesto JSON: %v", err)
	}
	files := ""
	if manifest.Health != nil {
		files = manifest.Health.Files
	}
	return manifest.Version, files
}

func TestFourthDeliveryHealthAndDiskCheckManifest(t *testing.T) {
	root := t.TempDir()
	fake := &gatedHealthFS{started: make(chan struct{}), release: make(chan struct{})}
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(fake.release) }) }
	defer release()

	logger := log.New(io.Discard, "", 0)
	publisher := syncpkg.New(syncpkg.Options{ChunkRows: 100, Widths: []int{240}, Logger: logger})
	snap, _, _ := duplicateSnapshot(root, 100, 100)
	opts := testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return snap, nil
	})
	opts.Sync = publisher
	opts.CheckFiles = true
	opts.HealthFS = fake
	srv := newTestServer(t, opts)
	defer func() {
		release()
		_ = srv.Close()
	}()
	if err := srv.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	select {
	case <-fake.started:
	case <-time.After(2 * time.Second):
		t.Fatal("la comprobación de disco no empezó")
	}

	rec := doRequest(t, srv.Handler(), http.MethodGet, "/api/biblioteca/health", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/biblioteca/health = %d: %s", rec.Code, rec.Body.String())
	}
	var report health.Report
	if err := json.Unmarshal(rec.Body.Bytes(), &report); err != nil {
		t.Fatalf("/api/biblioteca/health JSON: %v", err)
	}
	found := false
	for _, f := range report.Findings {
		if f.Check == health.CheckDuplicate && f.Group != nil && f.Group.ID == "imdb:tt0133093" {
			found = true
			if len(f.Group.Versions) != 2 || f.Group.Keep != "m-best" {
				t.Errorf("grupo inesperado: %+v", f.Group)
			}
		}
	}
	if !found {
		t.Fatalf("/api/biblioteca/health sin el grupo de duplicados: %+v", report)
	}

	versionPending, filesPending := manifestHealth(t, srv.Handler())
	if filesPending != string(health.FilesPending) {
		t.Fatalf("manifiesto health.files = %q, se esperaba %q", filesPending, health.FilesPending)
	}
	if versionPending == "" {
		t.Fatal("manifiesto sin versión")
	}

	release()
	deadline := time.Now().Add(2 * time.Second)
	var versionOK, filesOK string
	for time.Now().Before(deadline) {
		versionOK, filesOK = manifestHealth(t, srv.Handler())
		if filesOK == string(health.FilesOK) && versionOK != versionPending {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if filesOK != string(health.FilesOK) {
		t.Fatalf("manifiesto health.files = %q, se esperaba %q", filesOK, health.FilesOK)
	}
	if versionOK == versionPending {
		t.Fatalf("la versión del manifiesto no cambió: %q", versionOK)
	}

	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/biblioteca/health", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/biblioteca/health tras disco = %d", rec.Code)
	}
	report = health.Report{}
	if err := json.Unmarshal(rec.Body.Bytes(), &report); err != nil {
		t.Fatalf("/api/biblioteca/health JSON: %v", err)
	}
	if report.Files != health.FilesOK {
		t.Errorf("informe health.files = %q, se esperaba %q", report.Files, health.FilesOK)
	}
}

func TestFourthDeliveryHealthDelete(t *testing.T) {
	root := t.TempDir()
	bestSize, worstSize := int64(120), int64(80)
	snap, bestPath, worstPath := duplicateSnapshot(root, bestSize, worstSize)
	if err := os.WriteFile(bestPath, bytes.Repeat([]byte("a"), int(bestSize)), 0o644); err != nil {
		t.Fatalf("escribir mejor copia: %v", err)
	}
	worstData := bytes.Repeat([]byte("b"), int(worstSize))
	if err := os.WriteFile(worstPath, worstData, 0o644); err != nil {
		t.Fatalf("escribir peor copia: %v", err)
	}
	logger := log.New(io.Discard, "", 0)
	remover, err := removal.New(removal.Options{LogPath: filepath.Join(t.TempDir(), "borrados.jsonl"), Logger: logger})
	if err != nil {
		t.Fatalf("removal.New: %v", err)
	}
	publisher := syncpkg.New(syncpkg.Options{ChunkRows: 100, Widths: []int{240}, Logger: logger})
	opts := testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return snap, nil
	})
	opts.Sync = publisher
	opts.Removal = remover
	srv := newTestServer(t, opts)
	defer srv.Close()
	if err := srv.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	rec := doRequest(t, srv.Handler(), http.MethodGet, "/api/biblioteca/health", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/biblioteca/health = %d", rec.Code)
	}
	var report health.Report
	if err := json.Unmarshal(rec.Body.Bytes(), &report); err != nil {
		t.Fatalf("/api/biblioteca/health JSON: %v", err)
	}
	found := false
	for _, f := range report.Findings {
		if f.Check == health.CheckDuplicate && f.Group != nil && f.Group.ID == "imdb:tt0133093" {
			found = true
			if len(f.Group.Versions) != 2 || f.Group.Keep != "m-best" {
				t.Fatalf("grupo inesperado: %+v", f.Group)
			}
		}
	}
	if !found {
		t.Fatal("/api/biblioteca/health sin el grupo de duplicados")
	}
	oldVersion, _ := manifestHealth(t, srv.Handler())

	requestJSON := func(groupID, mediaID string, paths []string) string {
		data, _ := json.Marshal(map[string]any{"group_id": groupID, "media_id": mediaID, "paths": paths})
		return string(data)
	}
	validBody := requestJSON("imdb:tt0133093", "m-worst", []string{worstPath})

	rec = doRequest(t, srv.Handler(), http.MethodPost, "/api/biblioteca/health/delete",
		requestJSON("imdb:tt0133093", "m-no-existe", []string{worstPath}), testRemoteLocal)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("delete 404: código %d: %s", rec.Code, rec.Body.String())
	}
	if got := decodeError(t, rec); got == "" {
		t.Fatal("404 sin mensaje")
	}

	rec = doRequest(t, srv.Handler(), http.MethodPost, "/api/biblioteca/health/delete",
		requestJSON("imdb:tt0133093", "m-worst", []string{filepath.Join(root, "otro.mkv")}), testRemoteLocal)
	if rec.Code != http.StatusConflict {
		t.Fatalf("delete ErrRejected: código %d: %s", rec.Code, rec.Body.String())
	}
	_ = decodeError(t, rec)

	if err := os.WriteFile(worstPath, append(append([]byte{}, worstData...), 'x'), 0o644); err != nil {
		t.Fatalf("cambiar tamaño: %v", err)
	}
	rec = doRequest(t, srv.Handler(), http.MethodPost, "/api/biblioteca/health/delete", validBody, testRemoteLocal)
	if rec.Code != http.StatusConflict {
		t.Fatalf("delete ErrChanged: código %d: %s", rec.Code, rec.Body.String())
	}
	_ = decodeError(t, rec)
	if err := os.WriteFile(worstPath, worstData, 0o644); err != nil {
		t.Fatalf("restaurar tamaño: %v", err)
	}

	rec = doRequest(t, srv.Handler(), http.MethodPost, "/api/biblioteca/health/delete",
		`{"group_id":"imdb:tt0133093","media_id":"m-worst","paths":[],"desconocida":1}`, testRemoteLocal)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("delete 400: código %d: %s", rec.Code, rec.Body.String())
	}
	if got := decodeError(t, rec); got == "" {
		t.Fatal("400 sin mensaje")
	}

	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/biblioteca/health/delete", "", testRemoteLocal)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET /api/biblioteca/health/delete: código %d: %s", rec.Code, rec.Body.String())
	}
	_ = decodeError(t, rec)

	rec = doRequest(t, srv.Handler(), http.MethodPost, "/api/biblioteca/health/delete", validBody, testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/biblioteca/health/delete = %d: %s", rec.Code, rec.Body.String())
	}
	var deleted struct {
		Entries []removal.Entry `json:"entries"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &deleted); err != nil {
		t.Fatalf("respuesta delete JSON: %v", err)
	}
	if len(deleted.Entries) != 1 || deleted.Entries[0].Result != "borrado" || deleted.Entries[0].Path != worstPath {
		t.Fatalf("entradas de borrado inesperadas: %+v", deleted.Entries)
	}
	if _, err := os.Stat(worstPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("la peor copia sigue existiendo: %v", err)
	}
	if _, err := os.Stat(bestPath); err != nil {
		t.Fatalf("la mejor copia desapareció: %v", err)
	}

	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/biblioteca/health", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/biblioteca/health tras borrado = %d", rec.Code)
	}
	report = health.Report{}
	if err := json.Unmarshal(rec.Body.Bytes(), &report); err != nil {
		t.Fatalf("/api/biblioteca/health JSON tras borrado: %v", err)
	}
	for _, f := range report.Findings {
		if f.Check == health.CheckDuplicate && f.Group != nil && f.Group.ID == "imdb:tt0133093" {
			t.Fatalf("el grupo sigue en /api/biblioteca/health tras el borrado: %+v", f)
		}
	}
	newVersion, _ := manifestHealth(t, srv.Handler())
	if newVersion == oldVersion {
		t.Fatalf("la versión del manifiesto no cambió tras el borrado: %q", newVersion)
	}

	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/biblioteca/health/deletions?limit=1", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/biblioteca/health/deletions = %d: %s", rec.Code, rec.Body.String())
	}
	var listed struct {
		Entries []removal.Entry `json:"entries"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatalf("deletions JSON: %v", err)
	}
	if len(listed.Entries) != 1 || listed.Entries[0].Path != worstPath {
		t.Fatalf("entradas listadas inesperadas: %+v", listed.Entries)
	}
}

func TestFourthDeliveryHealthDeleteDisabledAndNotLoaded(t *testing.T) {
	snap := &model.Snapshot{Server: model.ServerPlex, ReadAt: time.Now()}
	opts := testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return snap, nil
	})
	srv := newTestServer(t, opts)
	defer srv.Close()

	rec := doRequest(t, srv.Handler(), http.MethodPost, "/api/biblioteca/health/delete",
		`{"group_id":"g","media_id":"m","paths":[]}`, testRemoteLocal)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("delete con Removal nil: código %d: %s", rec.Code, rec.Body.String())
	}
	if got := decodeError(t, rec); got != "el borrado está desactivado en la configuración" {
		t.Errorf("mensaje 403 = %q", got)
	}
	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/biblioteca/health/deletions", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("deletions con Removal nil: código %d", rec.Code)
	}
	var empty struct {
		Entries []removal.Entry `json:"entries"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &empty); err != nil {
		t.Fatalf("deletions JSON: %v", err)
	}
	if empty.Entries == nil || len(empty.Entries) != 0 {
		t.Fatalf("deletions con Removal nil = %+v", empty.Entries)
	}

	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/biblioteca/health", "", testRemoteLocal)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("GET /api/biblioteca/health sin cargar: código %d: %s", rec.Code, rec.Body.String())
	}

	remover, err := removal.New(removal.Options{LogPath: filepath.Join(t.TempDir(), "borrados.jsonl")})
	if err != nil {
		t.Fatalf("removal.New: %v", err)
	}
	opts2 := testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return snap, nil
	})
	opts2.Removal = remover
	srv2 := newTestServer(t, opts2)
	defer srv2.Close()
	rec = doRequest(t, srv2.Handler(), http.MethodPost, "/api/biblioteca/health/delete",
		`{"group_id":"g","media_id":"m","paths":[]}`, testRemoteLocal)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("delete sin catálogo: código %d: %s", rec.Code, rec.Body.String())
	}
}

type blockingHealthFS struct {
	walkStarts int32
	started    chan struct{}
	canceled   chan struct{}
	release    chan struct{}
}

func (f *blockingHealthFS) Stat(string) (int64, bool, error) { return 100, false, nil }

func (f *blockingHealthFS) Walk(root string, fn func(path string, size int64) error) error {
	atomic.AddInt32(&f.walkStarts, 1)
	select {
	case f.started <- struct{}{}:
	default:
	}
	for {
		if err := fn(filepath.Join(root, "ignorado.jpg"), 1); err != nil {
			select {
			case f.canceled <- struct{}{}:
			default:
			}
			<-f.release
			return err
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func TestFourthDeliveryDiskCheckCanceledByRefreshAndClose(t *testing.T) {
	fake := &blockingHealthFS{
		started:  make(chan struct{}, 2),
		canceled: make(chan struct{}, 2),
		release:  make(chan struct{}),
	}
	snap := &model.Snapshot{
		Server: model.ServerPlex,
		ReadAt: time.Now(),
		Libraries: []model.Library{{
			ID:    "lib1",
			Name:  "Películas",
			Kind:  model.LibraryMovies,
			Paths: []string{"/biblioteca-falsa"},
		}},
	}
	opts := testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return snap, nil
	})
	opts.CheckFiles = true
	opts.HealthFS = fake
	srv := newTestServer(t, opts)

	if err := srv.Refresh(context.Background()); err != nil {
		t.Fatalf("primer Refresh: %v", err)
	}
	select {
	case <-fake.started:
	case <-time.After(2 * time.Second):
		t.Fatal("la primera comprobación de disco no empezó")
	}
	if err := srv.Refresh(context.Background()); err != nil {
		t.Fatalf("segundo Refresh: %v", err)
	}
	select {
	case <-fake.canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("la relectura no canceló la comprobación de disco")
	}

	rec := doRequest(t, srv.Handler(), http.MethodGet, "/api/biblioteca/health", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/biblioteca/health = %d: %s", rec.Code, rec.Body.String())
	}
	var report health.Report
	if err := json.Unmarshal(rec.Body.Bytes(), &report); err != nil {
		t.Fatalf("/api/biblioteca/health JSON: %v", err)
	}
	if report.Files != health.FilesPending {
		t.Fatalf("informe health.files = %q, se esperaba %q", report.Files, health.FilesPending)
	}

	closed := make(chan error, 1)
	go func() { closed <- srv.Close() }()
	select {
	case err := <-closed:
		t.Fatalf("Close volvió antes de terminar la comprobación de disco: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(fake.release)
	select {
	case err := <-closed:
		if err != nil {
			t.Fatalf("Close: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Close no volvió tras cancelar la comprobación de disco")
	}

	srv.mu.Lock()
	final := srv.healthReport
	srv.mu.Unlock()
	if final == nil || final.Files != health.FilesPending {
		t.Fatalf("la comprobación cancelada publicó un informe: %+v", final)
	}
}

func TestFourthDeliveryRemovalPartialFailure(t *testing.T) {
	root := t.TempDir()
	bestPath := filepath.Join(root, "best.mkv")
	aPath := filepath.Join(root, "worst-a.mkv")
	bPath := filepath.Join(root, "worst-b.mkv")
	bestSize, aSize, bSize := int64(100), int64(60), int64(40)
	bestW, bestH := int64(1920), int64(1080)
	worstW, worstH := int64(1280), int64(720)
	total := aSize + bSize
	snap := &model.Snapshot{
		Server: model.ServerPlex,
		ReadAt: time.Now(),
		Libraries: []model.Library{{
			ID: "lib1", Name: "Películas", Kind: model.LibraryMovies, Paths: []string{root},
		}},
		Items: []model.Item{
			{
				ID: "plex:item:1", Kind: model.KindMovie, LibraryID: "lib1", Title: "Mejor",
				ExternalIDs: map[string]string{"imdb": "tt-partial"},
				Media: []model.MediaVersion{{
					ID: "m-best", Width: &bestW, Height: &bestH, VideoCodec: "hevc", SizeBytes: &bestSize,
					Parts: []model.MediaPart{{
						ID: "p-best", Path: bestPath, SizeBytes: &bestSize,
					}},
				}},
			},
			{
				ID: "plex:item:2", Kind: model.KindMovie, LibraryID: "lib1", Title: "Dos partes",
				ExternalIDs: map[string]string{"imdb": "tt-partial"},
				Media: []model.MediaVersion{{
					ID: "m-worst", Width: &worstW, Height: &worstH, VideoCodec: "h264", SizeBytes: &total,
					Parts: []model.MediaPart{
						{ID: "p-a", Path: aPath, SizeBytes: &aSize, Index: 0},
						{ID: "p-b", Path: bPath, SizeBytes: &bSize, Index: 1},
					},
				}},
			},
		},
	}
	for path, size := range map[string]int64{bestPath: bestSize, aPath: aSize, bPath: bSize} {
		if err := os.WriteFile(path, bytes.Repeat([]byte("x"), int(size)), 0o644); err != nil {
			t.Fatalf("escribir %s: %v", path, err)
		}
	}
	logPath := filepath.Join(t.TempDir(), "registro", "borrados.jsonl")
	logger := log.New(io.Discard, "", 0)
	remover, err := removal.New(removal.Options{LogPath: logPath, Logger: logger})
	if err != nil {
		t.Fatalf("removal.New: %v", err)
	}
	opts := testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return snap, nil
	})
	opts.Removal = remover
	srv := newTestServer(t, opts)
	defer srv.Close()
	if err := srv.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	// El registro pasa a ser un directorio: el primer borrado se hace, pero no
	// se puede registrar, así que el Remover falla a medias.
	if err := os.Mkdir(logPath, 0o755); err != nil {
		t.Fatalf("convertir registro en directorio: %v", err)
	}
	body, _ := json.Marshal(map[string]any{
		"group_id": "imdb:tt-partial",
		"media_id": "m-worst",
		"paths":    []string{aPath, bPath},
	})
	rec := doRequest(t, srv.Handler(), http.MethodPost, "/api/biblioteca/health/delete", string(body), testRemoteLocal)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("borrado parcial: código %d: %s", rec.Code, rec.Body.String())
	}
	var failure struct {
		Error   string          `json:"error"`
		Entries []removal.Entry `json:"entries"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &failure); err != nil {
		t.Fatalf("respuesta de error JSON: %v", err)
	}
	if failure.Error == "" {
		t.Error("500 sin mensaje de error")
	}
	if len(failure.Entries) != 1 || failure.Entries[0].Result != "borrado" || failure.Entries[0].Path != aPath {
		t.Fatalf("entradas parciales inesperadas: %+v", failure.Entries)
	}
	if _, err := os.Stat(aPath); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("la primera parte sigue en disco: %v", err)
	}
	if _, err := os.Stat(bPath); err != nil {
		t.Errorf("la segunda parte desapareció: %v", err)
	}
}

func TestFourthDeliveryDeleteConcurrentWithRefresh(t *testing.T) {
	root := t.TempDir()
	bestSize, worstSize := int64(120), int64(80)
	snap1, bestPath, worstPath := duplicateSnapshot(root, bestSize, worstSize)
	for i := 0; i < 2; i++ {
		snap1.Items = append(snap1.Items, model.Item{
			ID:          "plex:item:old-" + string(rune('a'+i)),
			Kind:        model.KindMovie,
			LibraryID:   "lib1",
			Title:       "Vieja",
			ExternalIDs: map[string]string{"imdb": "tt-old-777"},
		})
	}
	for path, size := range map[string]int64{bestPath: bestSize, worstPath: worstSize} {
		if err := os.WriteFile(path, bytes.Repeat([]byte("x"), int(size)), 0o644); err != nil {
			t.Fatalf("escribir %s: %v", path, err)
		}
	}
	snap2 := &model.Snapshot{
		Server: model.ServerPlex,
		ReadAt: time.Now(),
		Libraries: []model.Library{{
			ID: "lib2", Name: "Otra", Kind: model.LibraryMovies, Paths: []string{t.TempDir()},
		}},
		Items: []model.Item{{
			ID: "plex:item:new", Kind: model.KindMovie, LibraryID: "lib2", Title: "Nueva",
			ExternalIDs: map[string]string{"imdb": "tt-new-777"},
		}},
	}
	logger := log.New(io.Discard, "", 0)
	remover, err := removal.New(removal.Options{LogPath: filepath.Join(t.TempDir(), "borrados.jsonl"), Logger: logger})
	if err != nil {
		t.Fatalf("removal.New: %v", err)
	}
	publisher := syncpkg.New(syncpkg.Options{ChunkRows: 100, Widths: []int{240}, Logger: logger})
	var current atomic.Pointer[model.Snapshot]
	current.Store(snap1)
	opts := testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return current.Load(), nil
	})
	opts.Sync = publisher
	opts.Removal = remover
	srv := newTestServer(t, opts)
	defer srv.Close()
	if err := srv.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh inicial: %v", err)
	}

	captured := make(chan struct{})
	release := make(chan struct{})
	srv.removeFn = func(snap *model.Snapshot, report *health.Report, req removal.Request) ([]removal.Entry, error) {
		close(captured)
		<-release
		return srv.removal.Delete(snap, report, req)
	}

	body, _ := json.Marshal(map[string]any{
		"group_id": "imdb:tt0133093",
		"media_id": "m-worst",
		"paths":    []string{worstPath},
	})
	recCh := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		recCh <- doRequest(t, srv.Handler(), http.MethodPost, "/api/biblioteca/health/delete", string(body), testRemoteLocal)
	}()
	select {
	case <-captured:
	case <-time.After(2 * time.Second):
		t.Fatal("el borrado no capturó la instantánea")
	}

	current.Store(snap2)
	if err := srv.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh concurrente: %v", err)
	}
	v2, _ := manifestHealth(t, srv.Handler())
	close(release)
	rec := <-recCh
	if rec.Code != http.StatusOK {
		t.Fatalf("el borrado devolvió %d: %s", rec.Code, rec.Body.String())
	}

	rec = doRequest(t, srv.Handler(), http.MethodGet, "/api/biblioteca/health", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/biblioteca/health final = %d", rec.Code)
	}
	var report health.Report
	if err := json.Unmarshal(rec.Body.Bytes(), &report); err != nil {
		t.Fatalf("/api/biblioteca/health JSON final: %v", err)
	}
	for _, f := range report.Findings {
		if f.Check == health.CheckDuplicate && f.Group != nil && f.Group.ID == "imdb:tt-old-777" {
			t.Fatalf("el informe viejo pisó al concurrente: %+v", f)
		}
	}
	version, _ := manifestHealth(t, srv.Handler())
	if version != v2 {
		t.Fatalf("la versión del manifiesto cambió de %q a %q con la instantánea vieja", v2, version)
	}
}

func TestFourthDeliveryFailedRefreshKeepsDiskCheck(t *testing.T) {
	root := t.TempDir()
	fake := &gatedHealthFS{started: make(chan struct{}), release: make(chan struct{})}
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(fake.release) }) }
	defer release()
	snap, _, _ := duplicateSnapshot(root, 100, 100)
	var fail atomic.Bool
	opts := testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		if fail.Load() {
			return nil, errors.New("lectura simulada fallida")
		}
		return snap, nil
	})
	opts.CheckFiles = true
	opts.HealthFS = fake
	srv := newTestServer(t, opts)
	defer srv.Close()
	if err := srv.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh inicial: %v", err)
	}
	select {
	case <-fake.started:
	case <-time.After(2 * time.Second):
		t.Fatal("la comprobación de disco no empezó")
	}
	fail.Store(true)
	if err := srv.Refresh(context.Background()); err == nil {
		t.Fatal("la lectura fallida no devolvió error")
	}
	release()
	deadline := time.Now().Add(2 * time.Second)
	var report health.Report
	for time.Now().Before(deadline) {
		rec := doRequest(t, srv.Handler(), http.MethodGet, "/api/biblioteca/health", "", testRemoteLocal)
		if rec.Code == http.StatusOK {
			report = health.Report{}
			if err := json.Unmarshal(rec.Body.Bytes(), &report); err == nil && report.Files == health.FilesOK {
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("la comprobación de disco no terminó tras fallar la relectura: files=%q", report.Files)
}

func TestFourthDeliveryHealthDeletionsLimit(t *testing.T) {
	logger := log.New(io.Discard, "", 0)
	remover, err := removal.New(removal.Options{LogPath: filepath.Join(t.TempDir(), "borrados.jsonl"), Logger: logger})
	if err != nil {
		t.Fatalf("removal.New: %v", err)
	}
	opts := testOptions(catalog.New(), func(context.Context) (*model.Snapshot, error) {
		return &model.Snapshot{ReadAt: time.Now()}, nil
	})
	opts.Removal = remover
	srv := newTestServer(t, opts)
	defer srv.Close()

	for _, target := range []string{
		"/api/biblioteca/health/deletions?limit=0",
		"/api/biblioteca/health/deletions?limit=1001",
		"/api/biblioteca/health/deletions?limit=abc",
	} {
		rec := doRequest(t, srv.Handler(), http.MethodGet, target, "", testRemoteLocal)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: código %d: %s", target, rec.Code, rec.Body.String())
		}
		if msg := decodeError(t, rec); !strings.Contains(msg, "limit") {
			t.Errorf("%s: mensaje poco claro %q", target, msg)
		}
	}
	for _, target := range []string{
		"/api/biblioteca/health/deletions",
		"/api/biblioteca/health/deletions?limit=1",
		"/api/biblioteca/health/deletions?limit=1000",
	} {
		rec := doRequest(t, srv.Handler(), http.MethodGet, target, "", testRemoteLocal)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: código %d: %s", target, rec.Code, rec.Body.String())
		}
	}
}
