package biblioteca

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"lauds/common/catalog"
	"lauds/common/model"
	commonpack "lauds/common/syncpack"
	"lauds/modules/biblioteca/health"
	syncpkg "lauds/modules/biblioteca/sync"
)

// partitionSyncFixture construye una biblioteca, una salud y una base de cine
// fijas para comparar byte a byte la salida de la sincronización antes y
// después de sacar el cine de modules/biblioteca/sync.
func partitionSyncFixture() (*model.Snapshot, syncpkg.ImageInfo, *health.Report) {
	added := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	year := int64(1999)
	index := int64(1)
	size1 := int64(100)
	size2 := int64(200)
	snap := &model.Snapshot{
		Server: model.ServerPlex,
		ReadAt: time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC),
		Libraries: []model.Library{
			{ID: "lib-movies", Name: "PELIS", Kind: model.LibraryMovies},
			{ID: "lib-shows", Name: "SERIES", Kind: model.LibraryShows},
		},
		Items: []model.Item{
			{
				ID:          "plex:item:movie1",
				LibraryID:   "lib-movies",
				Kind:        model.KindMovie,
				Title:       "El Árbol",
				SortTitle:   "Árbol, El",
				Year:        &year,
				Index:       &index,
				AddedAt:     &added,
				ExternalIDs: map[string]string{"imdb": "tt0133093"},
				Genres:      []string{"Drama"},
				Studios:     []string{"Estudio Árbol"},
				People: []model.Person{
					{Name: "Directora", Role: model.RoleDirector},
					{Name: "Actor A", Role: model.RoleActor, Part: "Papel A", Order: 1},
				},
				Media: []model.MediaVersion{{
					ID:         "v1",
					Container:  "mkv",
					Width:      &size1,
					Height:     &size2,
					VideoCodec: "h264",
					Parts: []model.MediaPart{{
						ID:        "p1",
						Path:      "/peli.mkv",
						SizeBytes: &size1,
						Streams: []model.Stream{
							{Kind: model.StreamAudio, Language: "spa"},
							{Kind: model.StreamSubtitle, Language: "eng"},
						},
					}},
				}},
			},
			{ID: "plex:item:movie2", LibraryID: "lib-movies", Kind: model.KindMovie, Title: "The Matrix"},
			{ID: "plex:item:show1", LibraryID: "lib-shows", Kind: model.KindShow, Title: "Serie Uno"},
			{ID: "plex:item:season1", LibraryID: "lib-shows", Kind: model.KindSeason, ParentID: "plex:item:show1", Title: "Temporada 1", Index: &index},
			{ID: "plex:item:ep01", LibraryID: "lib-shows", Kind: model.KindEpisode, ParentID: "plex:item:season1", Title: "Episodio 1", Index: &index},
		},
	}
	img := &partitionFakeImages{
		keys: map[string]string{
			"plex:item:movie1": "cover-movie1",
			"plex:item:show1":  "cover-show1",
		},
		colors: map[string]string{
			"cover-movie1": "#112233",
			"cover-show1":  "#445566",
		},
	}
	report := &health.Report{
		CheckedAt: time.Date(2026, 12, 18, 11, 22, 33, 0, time.UTC),
		Files:     health.FilesOK,
		Counts: map[health.Check]int{
			health.CheckUnidentified: 1,
			health.CheckDuplicate:    1,
		},
		Findings: []health.Finding{
			{
				Check:     health.CheckUnidentified,
				Reason:    "sin_agente",
				ItemID:    "plex:item:movie1",
				LibraryID: "lib-movies",
				Detail:    "Ficha sin identificar",
			},
			{
				Check:     health.CheckDuplicate,
				Reason:    "versiones",
				ItemID:    "plex:item:movie2",
				LibraryID: "lib-movies",
				Detail:    "Dos versiones",
				Paths:     []string{"/a.mkv", "/b.mkv"},
			},
		},
	}
	return snap, img, report
}

type partitionFakeImages struct {
	keys   map[string]string
	colors map[string]string
}

func (f *partitionFakeImages) Key(itemID string) string { return f.keys[itemID] }
func (f *partitionFakeImages) Color(key string) string  { return f.colors[key] }

// partitionPublisher construye el publicador de la prueba con la biblioteca,
// la salud y la extensión de cine guardada en testdata.
func partitionPublisher() *syncpkg.Publisher {
	snap, img, report := partitionSyncFixture()
	p := syncpkg.New(syncpkg.Options{
		ChunkRows: 2,
		Widths:    []int{240, 480},
		Logger:    log.New(io.Discard, "", 0),
	})
	p.Rebuild(snap, img, report)
	ext := partitionExtension()
	p.SetExtension("cine", ext)
	return p
}

func partitionExtension() *commonpack.Extension {
	data, err := os.ReadFile(filepath.Join(partitionTestdataDir(), "extension.json"))
	if err != nil {
		panic(err)
	}
	var raw struct {
		Doc    json.RawMessage `json:"doc"`
		Hashes []string        `json:"hashes"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		panic(err)
	}
	chunks := map[string][]byte{}
	for _, hash := range raw.Hashes {
		compressed, err := os.ReadFile(filepath.Join(partitionTestdataDir(), "chunks", hash+".gz"))
		if err != nil {
			panic(err)
		}
		chunks[hash] = compressed
	}
	return &commonpack.Extension{Doc: raw.Doc, Hashes: raw.Hashes, Chunks: chunks}
}

func partitionTestdataDir() string {
	return filepath.Join("testdata", "particion")
}

func partitionFetchManifest(t *testing.T, p *syncpkg.Publisher) []byte {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/sync/manifest", nil)
	p.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("manifiesto: código %d: %s", rec.Code, rec.Body.String())
	}
	return rec.Body.Bytes()
}

func partitionChunkHashes(t *testing.T, manifest []byte) []string {
	t.Helper()
	var doc any
	dec := json.NewDecoder(bytes.NewReader(manifest))
	dec.UseNumber()
	if err := dec.Decode(&doc); err != nil {
		t.Fatalf("manifiesto no JSON: %v", err)
	}
	seen := map[string]bool{}
	var walk func(any)
	walk = func(v any) {
		switch value := v.(type) {
		case map[string]any:
			if raw, ok := value["hash"].(string); ok && raw != "" {
				seen[raw] = true
			}
			for _, child := range value {
				walk(child)
			}
		case []any:
			for _, child := range value {
				walk(child)
			}
		}
	}
	walk(doc)
	hashes := make([]string, 0, len(seen))
	for hash := range seen {
		hashes = append(hashes, hash)
	}
	sort.Strings(hashes)
	return hashes
}

func partitionFetchChunkGzip(t *testing.T, p *syncpkg.Publisher, hash string) []byte {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/sync/chunk/"+hash, nil)
	req.Header.Set("Accept-Encoding", "gzip")
	p.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("paquete %s: código %d: %s", hash, rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("paquete %s: no se sirvió comprimido", hash)
	}
	return rec.Body.Bytes()
}

// TestParticionSyncSnapshot fija el manifiesto, la versión y los paquetes de
// la sincronización con una biblioteca y un cine de prueba. Al refactorizar
// P1 deben salir idénticos byte a byte.
func TestParticionSyncSnapshot(t *testing.T) {
	p := partitionPublisher()
	update := os.Getenv("UPDATE_PARTICION_TESTDATA") == "1"
	dir := partitionTestdataDir()
	chunksDir := filepath.Join(dir, "chunks")
	if update {
		if err := os.MkdirAll(chunksDir, 0o755); err != nil {
			t.Fatalf("MkdirAll testdata: %v", err)
		}
	} else {
		if _, err := os.Stat(filepath.Join(dir, "manifest.json")); err != nil {
			t.Fatalf("falta el dato de prueba %s (genéralo con UPDATE_PARTICION_TESTDATA=1): %v", dir, err)
		}
	}

	manifest := partitionFetchManifest(t, p)
	if update {
		if err := os.WriteFile(filepath.Join(dir, "manifest.json"), manifest, 0o644); err != nil {
			t.Fatalf("escribir manifest.json: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "version.txt"), []byte(p.Version()), 0o644); err != nil {
			t.Fatalf("escribir version.txt: %v", err)
		}
	} else {
		wantManifest, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
		if err != nil {
			t.Fatalf("leer manifest.json: %v", err)
		}
		if !bytes.Equal(manifest, wantManifest) {
			t.Fatalf("el manifiesto cambió:\nobtenido: %s\nesperado: %s", manifest, wantManifest)
		}
		wantVersion, err := os.ReadFile(filepath.Join(dir, "version.txt"))
		if err != nil {
			t.Fatalf("leer version.txt: %v", err)
		}
		if p.Version() != string(wantVersion) {
			t.Fatalf("la versión cambió: %q != %q", p.Version(), string(wantVersion))
		}
	}

	hashes := partitionChunkHashes(t, manifest)
	if update {
		for _, hash := range hashes {
			data := partitionFetchChunkGzip(t, p, hash)
			if err := os.WriteFile(filepath.Join(chunksDir, hash+".gz"), data, 0o644); err != nil {
				t.Fatalf("escribir paquete %s: %v", hash, err)
			}
		}
		return
	}

	entries, err := os.ReadDir(chunksDir)
	if err != nil {
		t.Fatalf("leer chunks testdata: %v", err)
	}
	var saved []string
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".gz" {
			continue
		}
		saved = append(saved, entry.Name()[:len(entry.Name())-len(".gz")])
	}
	sort.Strings(saved)
	if len(saved) != len(hashes) {
		t.Fatalf("paquetes: obtenidos %d, guardados %d", len(hashes), len(saved))
	}
	for i, hash := range hashes {
		if saved[i] != hash {
			t.Fatalf("conjunto de paquetes distinto: %q != %q", hash, saved[i])
		}
		data := partitionFetchChunkGzip(t, p, hash)
		want, err := os.ReadFile(filepath.Join(chunksDir, hash+".gz"))
		if err != nil {
			t.Fatalf("leer paquete %s: %v", hash, err)
		}
		if !bytes.Equal(data, want) {
			t.Fatalf("el paquete %s cambió de bytes", hash)
		}
	}
}

// TestParticionSyncModuleManifestWithoutVigilia comprueba que el manifiesto
// montado por el módulo biblioteca lleva siempre "cine": null aunque vigilia
// no esté registrado.
func TestParticionSyncModuleManifestWithoutVigilia(t *testing.T) {
	snap, _, _ := partitionSyncFixture()
	logger := log.New(io.Discard, "", 0)
	publisher := syncpkg.New(syncpkg.Options{
		ChunkRows: 2,
		Widths:    []int{240, 480},
		Logger:    logger,
	})
	cat := catalog.New()
	opts := testOptions(cat, func(context.Context) (*model.Snapshot, error) { return snap, nil })
	opts.Sync = publisher
	srv := newTestServer(t, opts)
	defer srv.Close()
	if err := srv.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	rec := doRequest(t, srv.Handler(), http.MethodGet, "/api/biblioteca/sync/manifest", "", testRemoteLocal)
	if rec.Code != http.StatusOK {
		t.Fatalf("manifiesto: código %d: %s", rec.Code, rec.Body.String())
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("manifiesto JSON: %v", err)
	}
	cineRaw, ok := raw["cine"]
	if !ok {
		t.Fatal("el manifiesto no lleva la clave cine cuando vigilia está apagado")
	}
	if string(bytes.TrimSpace(cineRaw)) != "null" {
		t.Fatalf("cine = %s; se esperaba null", cineRaw)
	}
}
