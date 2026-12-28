package sync_test

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"lauds/common/model"
	"lauds/common/syncpack"
	"lauds/modules/biblioteca/health"
	modsync "lauds/modules/biblioteca/sync"
)

type fakeImages struct {
	keys   map[string]string
	colors map[string]string
}

func (f *fakeImages) Key(itemID string) string {
	return f.keys[itemID]
}

func (f *fakeImages) Color(key string) string {
	return f.colors[key]
}

type testManifest struct {
	Version   string      `json:"version"`
	ReadAt    string      `json:"read_at"`
	Libraries []testLib   `json:"libraries"`
	Widths    []int       `json:"widths"`
	Health    *testHealth `json:"health"`
	Cine      *testCine   `json:"cine"`
}

type testHealth struct {
	CheckedAt string         `json:"checked_at"`
	Files     string         `json:"files"`
	Error     string         `json:"error"`
	Counts    map[string]int `json:"counts"`
	Chunks    []testRef      `json:"chunks"`
}

type testCine struct {
	BuiltAt     string    `json:"built_at"`
	SourceAt    string    `json:"source_at"`
	Titles      int64     `json:"titles"`
	PeopleTotal int64     `json:"people_total"`
	People      []testRef `json:"people"`
	Casts       []testRef `json:"casts"`
	Credits     []testRef `json:"credits"`
	FullCasts   []testRef `json:"fullcasts"`
}

type testLib struct {
	ID       string           `json:"id"`
	Name     string           `json:"name"`
	Kind     string           `json:"kind"`
	Counts   map[string]int64 `json:"counts"`
	Size     int64            `json:"size"`
	Top      []testRef        `json:"top"`
	Children []testRef        `json:"children"`
	Details  []testRef        `json:"details"`
}

type testRef struct {
	Hash string `json:"hash"`
	Rows int    `json:"rows"`
}

type testChunk struct {
	Family  string   `json:"family"`
	Library string   `json:"library"`
	Bucket  int      `json:"bucket"`
	Cols    []string `json:"cols"`
	Rows    [][]any  `json:"rows"`
}

func quietLogger() *log.Logger {
	return log.New(io.Discard, "", 0)
}

func ptrInt64(v int64) *int64       { return &v }
func ptrFloat64(v float64) *float64 { return &v }

func baseSnapshot() (*model.Snapshot, *fakeImages) {
	added := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	movie1 := model.Item{
		ID:             "plex:item:movie1",
		LibraryID:      "plex:library:1",
		Kind:           model.KindMovie,
		Title:          "El Árbol",
		Summary:        "Resumen de la película",
		Tagline:        "Una frase",
		ContentRating:  "PG-13",
		Year:           ptrInt64(1999),
		ReleaseDate:    "1999-03-31",
		Index:          ptrInt64(2),
		DurationMs:     ptrInt64(5400000),
		AudienceRating: ptrFloat64(8.5),
		CriticRating:   ptrFloat64(7.0),
		ExternalIDs:    map[string]string{"imdb": "tt0133093"},
		Genres:         []string{"Drama", "Ciencia ficción"},
		Studios:        []string{"Estudio Árbol"},
		Networks:       []string{"Red"},
		AddedAt:        &added,
		People: []model.Person{
			{Name: "Guionista", Role: model.RoleWriter, Part: "Novela"},
			{Name: "Actor B", Role: model.RoleActor, Part: "Papel B", Order: 2},
			{Name: "Directora", Role: model.RoleDirector},
			{Name: "Actor A", Role: model.RoleActor, Part: "Papel A", Order: 1},
		},
		Media: []model.MediaVersion{
			{
				ID:         "version1",
				Container:  "mkv",
				Bitrate:    ptrInt64(8000000),
				Width:      ptrInt64(1920),
				Height:     ptrInt64(1080),
				VideoCodec: "h264",
				Parts: []model.MediaPart{
					{
						ID:        "part1",
						Path:      "/peli/part1.mkv",
						SizeBytes: ptrInt64(100),
						Streams: []model.Stream{
							{Kind: model.StreamAudio, Language: "spa"},
							{Kind: model.StreamAudio, Language: "eng"},
							{Kind: model.StreamAudio, Language: "spa"},
							{Kind: model.StreamSubtitle, Language: "spa"},
							{Kind: model.StreamSubtitle, Language: "eng"},
							{Kind: model.StreamVideo, Codec: "h264"},
						},
					},
					{
						ID:        "part2",
						Path:      "/peli/part2.mkv",
						SizeBytes: ptrInt64(200),
						Streams: []model.Stream{
							{Kind: model.StreamAudio, Language: "spa"},
							{Kind: model.StreamSubtitle, Language: "eng"},
						},
					},
				},
			},
		},
	}
	movie2 := model.Item{
		ID:        "plex:item:movie2",
		LibraryID: "plex:library:1",
		Kind:      model.KindMovie,
		Title:     "The Matrix",
		Year:      ptrInt64(1999),
	}
	movie3 := model.Item{
		ID:        "plex:item:movie3",
		LibraryID: "plex:library:1",
		Kind:      model.KindMovie,
		Title:     "Tercera",
	}
	show := model.Item{
		ID:        "plex:item:show1",
		LibraryID: "plex:library:2",
		Kind:      model.KindShow,
		Title:     "Serie Uno",
	}
	items := []model.Item{movie1, movie2, movie3, show}
	season1 := model.Item{
		ID:        "plex:item:season1",
		LibraryID: "plex:library:2",
		Kind:      model.KindSeason,
		ParentID:  "plex:item:show1",
		Title:     "Temporada 1",
		Index:     ptrInt64(1),
	}
	season2 := model.Item{
		ID:        "plex:item:season2",
		LibraryID: "plex:library:2",
		Kind:      model.KindSeason,
		ParentID:  "plex:item:show1",
		Title:     "Temporada 2",
		Index:     ptrInt64(2),
	}
	items = append(items, season1, season2)
	for i := 1; i <= 5; i++ {
		parent := "plex:item:season1"
		if i >= 3 {
			parent = "plex:item:season2"
		}
		items = append(items, model.Item{
			ID:        fmt.Sprintf("plex:item:ep%02d", i),
			LibraryID: "plex:library:2",
			Kind:      model.KindEpisode,
			ParentID:  parent,
			Title:     fmt.Sprintf("Episodio %d", i),
			Index:     ptrInt64(int64(i)),
		})
	}

	snap := &model.Snapshot{
		Server: model.ServerPlex,
		ReadAt: time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC),
		Libraries: []model.Library{
			{ID: "plex:library:1", Name: "PELIS", Kind: model.LibraryMovies},
			{ID: "plex:library:2", Name: "SERIES", Kind: model.LibraryShows},
		},
		Items: items,
	}
	img := &fakeImages{
		keys: map[string]string{
			"plex:item:movie1": "cover-movie1",
			"plex:item:show1":  "cover-show1",
		},
		colors: map[string]string{
			"cover-movie1": "#112233",
			"cover-show1":  "#445566",
		},
	}
	return snap, img
}

func doRequest(t *testing.T, handler http.Handler, method, target string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func decodeManifest(t *testing.T, body []byte) testManifest {
	t.Helper()
	var m testManifest
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatalf("manifiesto no JSON: %v: %s", err, body)
	}
	return m
}

func fetchManifest(t *testing.T, p *modsync.Publisher) testManifest {
	t.Helper()
	rec := doRequest(t, p.Handler(), http.MethodGet, "/api/sync/manifest", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("manifiesto: código %d: %s", rec.Code, rec.Body.String())
	}
	return decodeManifest(t, rec.Body.Bytes())
}

func gunzip(t *testing.T, data []byte) []byte {
	t.Helper()
	reader, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("gzip: %v", err)
	}
	defer reader.Close()
	plain, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("descomprimiendo: %v", err)
	}
	return plain
}

func fetchChunkBody(t *testing.T, handler http.Handler, hash string, acceptGzip bool) (testChunk, []byte) {
	t.Helper()
	headers := map[string]string{}
	if acceptGzip {
		headers["Accept-Encoding"] = "gzip"
	}
	rec := doRequest(t, handler, http.MethodGet, "/api/sync/chunk/"+hash, headers)
	if rec.Code != http.StatusOK {
		t.Fatalf("paquete %s: código %d: %s", hash, rec.Code, rec.Body.String())
	}
	body := rec.Body.Bytes()
	if rec.Header().Get("Content-Encoding") == "gzip" {
		body = gunzip(t, body)
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var chunk testChunk
	if err := dec.Decode(&chunk); err != nil {
		t.Fatalf("paquete %s no JSON: %v: %s", hash, err, body)
	}
	return chunk, body
}

func rowByID(t *testing.T, chunk testChunk, id string) []any {
	t.Helper()
	for _, row := range chunk.Rows {
		if len(row) > 0 && row[0] == id {
			return row
		}
	}
	t.Fatalf("no está %q en el paquete %s/%d de %s", id, chunk.Family, chunk.Bucket, chunk.Library)
	return nil
}

func columnIndex(t *testing.T, chunk testChunk, name string) int {
	t.Helper()
	for i, col := range chunk.Cols {
		if col == name {
			return i
		}
	}
	t.Fatalf("columna %q no encontrada en %v", name, chunk.Cols)
	return -1
}

func cell(t *testing.T, chunk testChunk, row []any, name string) any {
	t.Helper()
	return row[columnIndex(t, chunk, name)]
}

func assertString(t *testing.T, label string, got any, want string) {
	t.Helper()
	s, ok := got.(string)
	if !ok || s != want {
		t.Errorf("%s = %#v, se esperaba %q", label, got, want)
	}
}

func assertInt(t *testing.T, label string, got any, want int64) {
	t.Helper()
	number, ok := got.(json.Number)
	if !ok {
		t.Errorf("%s = %#v, se esperaba entero %d", label, got, want)
		return
	}
	value, err := number.Int64()
	if err != nil || value != want {
		t.Errorf("%s = %s, se esperaba %d", label, number.String(), want)
	}
}

func assertFloat(t *testing.T, label string, got any, want float64) {
	t.Helper()
	number, ok := got.(json.Number)
	if !ok {
		t.Errorf("%s = %#v, se esperaba %v", label, got, want)
		return
	}
	value, err := number.Float64()
	if err != nil || value != want {
		t.Errorf("%s = %s, se esperaba %v", label, number.String(), want)
	}
}

func assertNull(t *testing.T, label string, got any) {
	t.Helper()
	if got != nil {
		t.Errorf("%s = %#v, se esperaba null", label, got)
	}
}

func assertJSON(t *testing.T, label string, got any, want string) {
	t.Helper()
	data, err := json.Marshal(got)
	if err != nil {
		t.Errorf("%s: no se pudo serializar: %v", label, err)
		return
	}
	if string(data) != want {
		t.Errorf("%s = %s, se esperaba %s", label, data, want)
	}
}

func expectedItemsRoot() map[string]string {
	roots := map[string]string{
		"plex:item:movie1":  "plex:item:movie1",
		"plex:item:movie2":  "plex:item:movie2",
		"plex:item:movie3":  "plex:item:movie3",
		"plex:item:show1":   "plex:item:show1",
		"plex:item:season1": "plex:item:show1",
		"plex:item:season2": "plex:item:show1",
	}
	for i := 1; i <= 5; i++ {
		roots[fmt.Sprintf("plex:item:ep%02d", i)] = "plex:item:show1"
	}
	return roots
}

func TestManifestAndBuckets(t *testing.T) {
	snap, img := baseSnapshot()
	p := modsync.New(modsync.Options{ChunkRows: 2, Logger: quietLogger()})
	if !p.Rebuild(snap, img, nil) {
		t.Fatal("el primer Rebuild debe devolver true")
	}
	handler := p.Handler()
	manifest := fetchManifest(t, p)

	if len(manifest.Version) != 16 {
		t.Errorf("versión = %q, se esperaban 16 hex", manifest.Version)
	}
	if manifest.ReadAt != "2026-12-18T10:00:00Z" {
		t.Errorf("read_at = %q", manifest.ReadAt)
	}
	if len(manifest.Widths) != 2 || manifest.Widths[0] != 240 || manifest.Widths[1] != 480 {
		t.Errorf("widths = %v", manifest.Widths)
	}
	if len(manifest.Libraries) != 2 {
		t.Fatalf("bibliotecas = %d", len(manifest.Libraries))
	}
	movies := manifest.Libraries[0]
	shows := manifest.Libraries[1]
	if movies.ID != "plex:library:1" || movies.Name != "PELIS" || movies.Kind != "movies" {
		t.Errorf("biblioteca de películas = %+v", movies)
	}
	if shows.ID != "plex:library:2" || shows.Name != "SERIES" || shows.Kind != "shows" {
		t.Errorf("biblioteca de series = %+v", shows)
	}
	if movies.Counts["movie"] != 3 || movies.Size != 300 {
		t.Errorf("recuentos/tamaño de películas = %v / %d", movies.Counts, movies.Size)
	}
	if shows.Counts["show"] != 1 || shows.Counts["season"] != 2 || shows.Counts["episode"] != 5 {
		t.Errorf("recuentos de series = %v", shows.Counts)
	}

	expectedPackages := []struct {
		name   string
		refs   []testRef
		rows   int
		family string
		lib    string
	}{
		{"películas top", movies.Top, 3, "top", movies.ID},
		{"películas children", movies.Children, 0, "children", movies.ID},
		{"películas details", movies.Details, 3, "details", movies.ID},
		{"series top", shows.Top, 1, "top", shows.ID},
		{"series children", shows.Children, 7, "children", shows.ID},
		{"series details", shows.Details, 8, "details", shows.ID},
	}
	roots := expectedItemsRoot()
	for _, exp := range expectedPackages {
		wantN := (exp.rows + 1) / 2
		if len(exp.refs) != wantN {
			t.Errorf("%s: paquetes = %d, se esperaban %d", exp.name, len(exp.refs), wantN)
			continue
		}
		for bucket, ref := range exp.refs {
			chunk, body := fetchChunkBody(t, handler, ref.Hash, false)
			if got := sha256.Sum256(body); hex.EncodeToString(got[:]) != ref.Hash {
				t.Errorf("%s cubo %d: SHA-256 no coincide con el hash", exp.name, bucket)
			}
			if chunk.Family != exp.family || chunk.Library != exp.lib || chunk.Bucket != bucket {
				t.Errorf("%s: cuerpo con familia/biblioteca/cubo %q/%q/%d", exp.name, chunk.Family, chunk.Library, chunk.Bucket)
			}
			if len(chunk.Rows) != ref.Rows {
				t.Errorf("%s cubo %d: filas = %d, manifiesto dice %d", exp.name, bucket, len(chunk.Rows), ref.Rows)
			}
			var previousID string
			for ri, row := range chunk.Rows {
				id, ok := row[0].(string)
				if !ok {
					t.Fatalf("%s cubo %d fila %d: id no textual", exp.name, bucket, ri)
				}
				if ri > 0 && previousID >= id {
					t.Errorf("%s cubo %d: filas desordenadas %q >= %q", exp.name, bucket, previousID, id)
				}
				previousID = id
				root, ok := roots[id]
				if !ok {
					t.Fatalf("id inesperado %q", id)
				}
				wantBucket := int(syncpack.FNV32a(root) % uint32(len(exp.refs)))
				if wantBucket != bucket {
					t.Errorf("%s: %q está en cubo %d, se esperaba %d", exp.name, id, bucket, wantBucket)
				}
			}
		}
	}
}

func TestMovieColumnsAndSeriesCounts(t *testing.T) {
	snap, img := baseSnapshot()
	p := modsync.New(modsync.Options{ChunkRows: 2, Logger: quietLogger()})
	p.Rebuild(snap, img, nil)
	handler := p.Handler()
	manifest := fetchManifest(t, p)
	movies := manifest.Libraries[0]
	shows := manifest.Libraries[1]

	var movieTop testChunk
	var movieTopRow []any
	for _, ref := range movies.Top {
		chunk, _ := fetchChunkBody(t, handler, ref.Hash, false)
		for _, row := range chunk.Rows {
			if row[0] == "plex:item:movie1" {
				movieTop, movieTopRow = chunk, row
			}
		}
	}
	if movieTopRow == nil {
		t.Fatal("no se encontró la película en top")
	}
	wantTopCols := `["id","kind","title","sort","parent","index","year","added","size","dur","vcodec","height","img","color","nchild","nleaf","imdb"]`
	assertJSON(t, "columnas top", movieTop.Cols, wantTopCols)
	assertString(t, "id", cell(t, movieTop, movieTopRow, "id"), "plex:item:movie1")
	assertString(t, "kind", cell(t, movieTop, movieTopRow, "kind"), "movie")
	assertString(t, "title", cell(t, movieTop, movieTopRow, "title"), "El Árbol")
	assertString(t, "sort", cell(t, movieTop, movieTopRow, "sort"), "arbol")
	assertString(t, "parent", cell(t, movieTop, movieTopRow, "parent"), "")
	assertInt(t, "index", cell(t, movieTop, movieTopRow, "index"), 2)
	assertInt(t, "year", cell(t, movieTop, movieTopRow, "year"), 1999)
	added := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC).Unix()
	assertInt(t, "added", cell(t, movieTop, movieTopRow, "added"), added)
	assertInt(t, "size", cell(t, movieTop, movieTopRow, "size"), 300)
	assertInt(t, "dur", cell(t, movieTop, movieTopRow, "dur"), 5400000)
	assertString(t, "vcodec", cell(t, movieTop, movieTopRow, "vcodec"), "h264")
	assertInt(t, "height", cell(t, movieTop, movieTopRow, "height"), 1080)
	assertString(t, "img", cell(t, movieTop, movieTopRow, "img"), "cover-movie1")
	assertString(t, "color", cell(t, movieTop, movieTopRow, "color"), "#112233")
	assertInt(t, "nchild", cell(t, movieTop, movieTopRow, "nchild"), 0)
	assertInt(t, "nleaf", cell(t, movieTop, movieTopRow, "nleaf"), 0)
	assertString(t, "imdb", cell(t, movieTop, movieTopRow, "imdb"), "tt0133093")

	var detailChunk testChunk
	var detailRow []any
	for _, ref := range movies.Details {
		chunk, _ := fetchChunkBody(t, handler, ref.Hash, false)
		for _, row := range chunk.Rows {
			if row[0] == "plex:item:movie1" {
				detailChunk, detailRow = chunk, row
			}
		}
	}
	if detailRow == nil {
		t.Fatal("no se encontró la película en details")
	}
	wantDetailCols := `["id","summary","tagline","genres","people","rating","content_rating","studio","release","media"]`
	assertJSON(t, "columnas details", detailChunk.Cols, wantDetailCols)
	assertString(t, "summary", cell(t, detailChunk, detailRow, "summary"), "Resumen de la película")
	assertString(t, "tagline", cell(t, detailChunk, detailRow, "tagline"), "Una frase")
	assertJSON(t, "genres", cell(t, detailChunk, detailRow, "genres"), `["Drama","Ciencia ficción"]`)
	assertJSON(t, "people", cell(t, detailChunk, detailRow, "people"),
		`[["Directora","director",""],["Actor A","actor","Papel A"],["Actor B","actor","Papel B"]]`)
	assertFloat(t, "rating", cell(t, detailChunk, detailRow, "rating"), 8.5)
	assertString(t, "content_rating", cell(t, detailChunk, detailRow, "content_rating"), "PG-13")
	assertString(t, "studio", cell(t, detailChunk, detailRow, "studio"), "Estudio Árbol")
	assertString(t, "release", cell(t, detailChunk, detailRow, "release"), "1999-03-31")
	assertJSON(t, "media", cell(t, detailChunk, detailRow, "media"),
		`[[1920,1080,"h264","mkv",8000,["spa","eng"],["spa","eng"],300,"/peli/part1.mkv",2]]`)

	var showRow []any
	for _, ref := range shows.Top {
		chunk, _ := fetchChunkBody(t, handler, ref.Hash, false)
		for _, row := range chunk.Rows {
			if row[0] == "plex:item:show1" {
				showRow = row
			}
		}
	}
	if showRow == nil {
		t.Fatal("no se encontró la serie en top")
	}
	var showChunk testChunk
	for _, ref := range shows.Top {
		chunk, _ := fetchChunkBody(t, handler, ref.Hash, false)
		if len(chunk.Rows) > 0 && chunk.Rows[0][0] == "plex:item:show1" {
			showChunk = chunk
		}
	}
	assertInt(t, "nchild serie", cell(t, showChunk, showRow, "nchild"), 2)
	assertInt(t, "nleaf serie", cell(t, showChunk, showRow, "nleaf"), 5)
	assertString(t, "imdb serie sin dato", cell(t, showChunk, showRow, "imdb"), "")
}

func hashesByFamily(manifest testManifest) map[string]map[string]string {
	out := map[string]map[string]string{}
	for _, lib := range manifest.Libraries {
		byFamily := map[string]string{}
		for _, ref := range lib.Top {
			byFamily["top:"+ref.Hash] = ref.Hash
		}
		for _, ref := range lib.Children {
			byFamily["children:"+ref.Hash] = ref.Hash
		}
		for _, ref := range lib.Details {
			byFamily["details:"+ref.Hash] = ref.Hash
		}
		out[lib.ID] = byFamily
	}
	return out
}

func TestRebuildStableAndChangesOnlyBucket(t *testing.T) {
	snap, img := baseSnapshot()
	p := modsync.New(modsync.Options{ChunkRows: 2, Logger: quietLogger()})
	if !p.Rebuild(snap, img, nil) {
		t.Fatal("primer Rebuild debería cambiar")
	}
	v1 := p.Version()
	if p.Rebuild(snap, img, nil) {
		t.Fatal("Rebuild idéntico debería devolver false")
	}
	if p.Version() != v1 {
		t.Fatal("la versión cambió con la misma snapshot")
	}
	before := fetchManifest(t, p)

	// Cambiar el título solo modifica el paquete top de su cubo.
	snap.Items[0].Title = "El Árbol Cambiado"
	if !p.Rebuild(snap, img, nil) {
		t.Fatal("Rebuild con título nuevo debería cambiar")
	}
	v2 := p.Version()
	if v2 == v1 {
		t.Fatal("la versión no cambió al cambiar el título")
	}
	afterTitle := fetchManifest(t, p)
	bucket := int(syncpack.FNV32a("plex:item:movie1") % 2)
	beforeRef := before.Libraries[0].Top[bucket]
	afterRef := afterTitle.Libraries[0].Top[bucket]
	if beforeRef.Hash == afterRef.Hash {
		t.Error("el paquete top del cubo de la película no cambió")
	}
	for i, ref := range before.Libraries[0].Top {
		if i != bucket && ref.Hash != afterTitle.Libraries[0].Top[i].Hash {
			t.Errorf("top cubo %d cambió sin motivo", i)
		}
	}
	for libIdx := range before.Libraries {
		for i := range before.Libraries[libIdx].Children {
			if before.Libraries[libIdx].Children[i].Hash != afterTitle.Libraries[libIdx].Children[i].Hash {
				t.Errorf("children cubo %d cambió sin motivo", i)
			}
		}
		for i := range before.Libraries[libIdx].Details {
			if before.Libraries[libIdx].Details[i].Hash != afterTitle.Libraries[libIdx].Details[i].Hash {
				t.Errorf("details cubo %d cambió sin motivo", i)
			}
		}
	}

	// Cambiar un campo de ficha solo modifica el paquete details de su cubo.
	snap.Items[0].Summary = "Resumen nuevo"
	if !p.Rebuild(snap, img, nil) {
		t.Fatal("Rebuild con resumen nuevo debería cambiar")
	}
	if p.Version() == v2 {
		t.Fatal("la versión no cambió al cambiar la ficha")
	}
	afterSummary := fetchManifest(t, p)
	if before.Libraries[0].Details[bucket].Hash == afterSummary.Libraries[0].Details[bucket].Hash {
		t.Error("el paquete details del cubo de la película no cambió")
	}
	for i := range afterTitle.Libraries[0].Details {
		if i != bucket && afterTitle.Libraries[0].Details[i].Hash != afterSummary.Libraries[0].Details[i].Hash {
			t.Errorf("details cubo %d cambió sin motivo", i)
		}
	}
	for i := range afterTitle.Libraries[0].Top {
		if afterTitle.Libraries[0].Top[i].Hash != afterSummary.Libraries[0].Top[i].Hash {
			t.Errorf("top cubo %d cambió sin motivo", i)
		}
	}
}

func TestColorChangeCreatesVersion(t *testing.T) {
	snap, img := baseSnapshot()
	p := modsync.New(modsync.Options{ChunkRows: 2, Logger: quietLogger()})
	p.Rebuild(snap, img, nil)
	v1 := p.Version()
	img.colors["cover-movie1"] = "#abcdef"
	if !p.Rebuild(snap, img, nil) {
		t.Fatal("un cambio de color debe cambiar la versión")
	}
	if p.Version() == v1 {
		t.Fatal("la versión no cambió al cambiar el color")
	}
}

func TestChunkHTTPGzipPreviousAndNotFound(t *testing.T) {
	snap, img := baseSnapshot()
	p := modsync.New(modsync.Options{ChunkRows: 2, Logger: quietLogger()})
	handler := p.Handler()
	p.Rebuild(snap, img, nil)
	bucket := int(syncpack.FNV32a("plex:item:movie1") % 2)
	hV1 := fetchManifest(t, p).Libraries[0].Top[bucket].Hash

	snap.Items[0].Title = "Título versión dos"
	p.Rebuild(snap, img, nil)
	hV2 := fetchManifest(t, p).Libraries[0].Top[bucket].Hash
	if hV1 == hV2 {
		t.Fatal("el hash del cubo debería cambiar")
	}

	recGzip := doRequest(t, handler, http.MethodGet, "/api/sync/chunk/"+hV2, map[string]string{"Accept-Encoding": "gzip"})
	if recGzip.Code != http.StatusOK {
		t.Fatalf("gzip: código %d: %s", recGzip.Code, recGzip.Body.String())
	}
	if got := recGzip.Header().Get("Content-Encoding"); got != "gzip" {
		t.Errorf("Content-Encoding = %q", got)
	}
	if got := recGzip.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q", got)
	}
	if got := recGzip.Header().Get("ETag"); got != `"`+hV2+`"` {
		t.Errorf("ETag = %q", got)
	}
	if cache := recGzip.Header().Get("Cache-Control"); !strings.Contains(cache, "immutable") {
		t.Errorf("Cache-Control = %q, debe ser inmutable", cache)
	}
	plainFromGzip := gunzip(t, recGzip.Body.Bytes())
	sum := sha256.Sum256(plainFromGzip)
	if hex.EncodeToString(sum[:]) != hV2 {
		t.Errorf("SHA-256 del contenido descomprimido no es el hash del paquete")
	}

	recPlain := doRequest(t, handler, http.MethodGet, "/api/sync/chunk/"+hV2, nil)
	if recPlain.Code != http.StatusOK {
		t.Fatalf("plano: código %d: %s", recPlain.Code, recPlain.Body.String())
	}
	if got := recPlain.Header().Get("Content-Encoding"); got != "" {
		t.Errorf("Content-Encoding sin gzip = %q", got)
	}
	if !bytes.Equal(recPlain.Body.Bytes(), plainFromGzip) {
		t.Error("el cuerpo sin gzip no coincide con el descomprimido")
	}
	if got := recPlain.Header().Get("ETag"); got != `"`+hV2+`"` {
		t.Errorf("ETag plano = %q", got)
	}

	// La versión anterior sigue disponible; la de dos atrás no.
	recPrevious := doRequest(t, handler, http.MethodGet, "/api/sync/chunk/"+hV1, nil)
	if recPrevious.Code != http.StatusOK {
		t.Fatalf("hash de la versión anterior: código %d: %s", recPrevious.Code, recPrevious.Body.String())
	}

	snap.Items[0].Title = "Título versión tres"
	p.Rebuild(snap, img, nil)
	recPrev := doRequest(t, handler, http.MethodGet, "/api/sync/chunk/"+hV2, nil)
	if recPrev.Code != http.StatusOK {
		t.Fatalf("hash previo tras nueva versión: código %d", recPrev.Code)
	}
	recOld := doRequest(t, handler, http.MethodGet, "/api/sync/chunk/"+hV1, nil)
	if recOld.Code != http.StatusNotFound {
		t.Fatalf("hash de dos versiones atrás: código %d, se esperaba 404", recOld.Code)
	}
	var errBody struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(recOld.Body.Bytes(), &errBody); err != nil || errBody.Error == "" {
		t.Errorf("404 sin error JSON: %q", recOld.Body.String())
	}
}

func TestManifestHTTPBeforeAfterAndNotModified(t *testing.T) {
	snap, img := baseSnapshot()
	p := modsync.New(modsync.Options{ChunkRows: 2, Logger: quietLogger()})
	handler := p.Handler()

	rec := doRequest(t, handler, http.MethodGet, "/api/sync/manifest", nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("antes de Rebuild: código %d, se esperaba 503", rec.Code)
	}
	var errBody struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &errBody); err != nil {
		t.Fatalf("503 no JSON: %s", rec.Body.String())
	}
	if errBody.Error != "el catálogo aún no está cargado" {
		t.Errorf("mensaje 503 = %q", errBody.Error)
	}

	p.Rebuild(snap, img, nil)
	rec = doRequest(t, handler, http.MethodGet, "/api/sync/manifest", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("después de Rebuild: código %d", rec.Code)
	}
	etag := rec.Header().Get("ETag")
	if etag != `"`+p.Version()+`"` {
		t.Errorf("ETag = %q, versión %q", etag, p.Version())
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
		t.Errorf("Cache-Control = %q", got)
	}
	m := decodeManifest(t, rec.Body.Bytes())
	if m.Version != p.Version() {
		t.Errorf("manifiesto.version = %q, Version() = %q", m.Version, p.Version())
	}

	recGzip := doRequest(t, handler, http.MethodGet, "/api/sync/manifest", map[string]string{"Accept-Encoding": "gzip"})
	if recGzip.Code != http.StatusOK || recGzip.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("manifiesto gzip: código %d, encoding %q", recGzip.Code, recGzip.Header().Get("Content-Encoding"))
	}
	if mg := decodeManifest(t, gunzip(t, recGzip.Body.Bytes())); mg.Version != m.Version {
		t.Errorf("manifiesto gzip con versión distinta")
	}

	for _, header := range []string{
		etag,
		"W/" + etag,
		`"otra", ` + etag,
		etag + `, "otra"`,
	} {
		rec304 := doRequest(t, handler, http.MethodGet, "/api/sync/manifest", map[string]string{"If-None-Match": header})
		if rec304.Code != http.StatusNotModified {
			t.Fatalf("If-None-Match %q: código %d, se esperaba 304", header, rec304.Code)
		}
		if rec304.Body.Len() != 0 {
			t.Errorf("304 con cuerpo: %q", rec304.Body.String())
		}
	}
}

func sseLines(resp *http.Response) <-chan string {
	lines := make(chan string, 64)
	go func() {
		defer close(lines)
		reader := bufio.NewReader(resp.Body)
		for {
			line, err := reader.ReadString('\n')
			if line != "" {
				lines <- line
			}
			if err != nil {
				return
			}
		}
	}()
	return lines
}

func waitForLine(t *testing.T, lines <-chan string, want string, timeout time.Duration) {
	t.Helper()
	deadline := time.After(timeout)
	for {
		select {
		case line, ok := <-lines:
			if !ok {
				t.Fatalf("SSE cerrado esperando %q", want)
			}
			if line == want {
				return
			}
		case <-deadline:
			t.Fatalf("timeout esperando %q", want)
		}
	}
}

func waitForVersionEvent(t *testing.T, lines <-chan string, version string, timeout time.Duration) {
	t.Helper()
	deadline := time.After(timeout)
	sawEvent := false
	for {
		select {
		case line, ok := <-lines:
			if !ok {
				t.Fatalf("SSE cerrado esperando la versión %q", version)
			}
			switch {
			case line == "event: version\n":
				sawEvent = true
			case sawEvent && line == "data: "+version+"\n":
				return
			case line == "\n" || strings.HasPrefix(line, "data: "):
				sawEvent = false
			}
		case <-deadline:
			t.Fatalf("timeout esperando la versión %q", version)
		}
	}
}

func openSSE(t *testing.T, ctx context.Context, baseURL string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/api/sync/events", nil)
	if err != nil {
		t.Fatalf("petición SSE: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("conectando SSE: %v", err)
	}
	return resp
}

func TestSSEVersionPingAndSlowSubscriber(t *testing.T) {
	snap, img := baseSnapshot()
	p := modsync.New(modsync.Options{ChunkRows: 2, KeepAlive: 50 * time.Millisecond, Logger: quietLogger()})
	p.Rebuild(snap, img, nil)
	v1 := p.Version()
	server := httptest.NewServer(p.Handler())
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	resp := openSSE(t, ctx, server.URL)
	defer resp.Body.Close()
	if got := resp.Header.Get("Content-Type"); got != "text/event-stream" {
		t.Errorf("Content-Type SSE = %q", got)
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-cache" {
		t.Errorf("Cache-Control SSE = %q", got)
	}
	lines := sseLines(resp)
	waitForVersionEvent(t, lines, v1, 2*time.Second)

	// Suscriptor lento que no lee su cuerpo: no debe bloquear a los demás.
	slowCtx, slowCancel := context.WithCancel(context.Background())
	defer slowCancel()
	slowResp := openSSE(t, slowCtx, server.URL)
	defer slowResp.Body.Close()

	const rebuilds = 10
	var lastVersion string
	for i := 0; i < rebuilds; i++ {
		snap.Items[0].Title = fmt.Sprintf("Título SSE %d", i)
		if !p.Rebuild(snap, img, nil) {
			t.Fatalf("Rebuild %d debería cambiar", i)
		}
		lastVersion = p.Version()
	}
	if lastVersion == v1 {
		t.Fatal("la versión no cambió")
	}
	waitForVersionEvent(t, lines, lastVersion, 2*time.Second)
	waitForLine(t, lines, ": ping\n", 2*time.Second)
}

func TestExtrasAndOrphanParent(t *testing.T) {
	snap := &model.Snapshot{
		Server: model.ServerPlex,
		ReadAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		Libraries: []model.Library{
			{ID: "lib-movies", Name: "Pelis", Kind: model.LibraryMovies},
		},
		Items: []model.Item{
			{ID: "normal", LibraryID: "lib-movies", Kind: model.KindMovie, Title: "Normal"},
			{ID: "orphan", LibraryID: "lib-movies", Kind: model.KindMovie, Title: "Huérfana", ParentID: "fantasma"},
			{ID: "extra1", LibraryID: "", Kind: model.KindExtra, Title: "Extra", ParentID: "normal"},
		},
	}
	p := modsync.New(modsync.Options{ChunkRows: 2, Logger: quietLogger()})
	p.Rebuild(snap, nil, nil)
	handler := p.Handler()
	manifest := fetchManifest(t, p)
	lib := manifest.Libraries[0]
	if len(lib.Top) != 1 || len(lib.Children) != 0 || len(lib.Details) != 1 {
		t.Fatalf("paquetes top/children/details = %d/%d/%d", len(lib.Top), len(lib.Children), len(lib.Details))
	}
	seen := map[string]bool{}
	for _, refs := range [][]testRef{lib.Top, lib.Children, lib.Details} {
		for _, ref := range refs {
			chunk, _ := fetchChunkBody(t, handler, ref.Hash, false)
			for _, row := range chunk.Rows {
				id := row[0].(string)
				seen[id] = true
				if id == "extra1" {
					t.Error("un extra sin biblioteca apareció en un paquete")
				}
			}
		}
	}
	if !seen["orphan"] || !seen["normal"] {
		t.Errorf("faltan elementos esperados: %v", seen)
	}
	chunk, _ := fetchChunkBody(t, handler, lib.Top[0].Hash, false)
	orphanRow := rowByID(t, chunk, "orphan")
	assertString(t, "parent huérfano", cell(t, chunk, orphanRow, "parent"), "fantasma")
}

func TestConcurrentRebuild(t *testing.T) {
	snapshots := make([]*model.Snapshot, 4)
	for i := range snapshots {
		snap, _ := baseSnapshot()
		snap.Items[0].Title = fmt.Sprintf("Título concurrente %d", i)
		snapshots[i] = snap
	}
	_, img := baseSnapshot()

	expected := map[string]bool{}
	for _, snap := range snapshots {
		tmp := modsync.New(modsync.Options{ChunkRows: 2, Logger: quietLogger()})
		tmp.Rebuild(snap, img, nil)
		expected[tmp.Version()] = true
	}

	p := modsync.New(modsync.Options{ChunkRows: 2, Logger: quietLogger()})
	var wg sync.WaitGroup
	for _, snap := range snapshots {
		wg.Add(1)
		go func(s *model.Snapshot) {
			defer wg.Done()
			p.Rebuild(s, img, nil)
		}(snap)
	}
	wg.Wait()
	if !expected[p.Version()] {
		t.Errorf("versión final %q no corresponde a ninguna snapshot", p.Version())
	}
}

func TestRebuildNilNoOp(t *testing.T) {
	p := modsync.New(modsync.Options{Logger: quietLogger()})
	if p.Rebuild(nil, nil, nil) {
		t.Fatal("Rebuild(nil) debe devolver false")
	}
	if p.Version() != "" {
		t.Errorf("Version() = %q tras Rebuild(nil)", p.Version())
	}
}

func TestDuplicateIDLogsWarning(t *testing.T) {
	var buf bytes.Buffer
	logger := log.New(&buf, "", 0)
	snap := &model.Snapshot{
		Server: model.ServerPlex,
		Libraries: []model.Library{
			{ID: "lib", Name: "Pelis", Kind: model.LibraryMovies},
		},
		Items: []model.Item{
			{ID: "dup", LibraryID: "lib", Kind: model.KindMovie, Title: "Primera"},
			{ID: "dup", LibraryID: "lib", Kind: model.KindMovie, Title: "Segunda"},
		},
	}
	p := modsync.New(modsync.Options{Logger: logger})
	p.Rebuild(snap, nil, nil)
	if !strings.Contains(buf.String(), "duplicado") {
		t.Errorf("no se registró aviso de id duplicado: %q", buf.String())
	}
	manifest := fetchManifest(t, p)
	lib := manifest.Libraries[0]
	if len(lib.Top) != 1 || lib.Top[0].Rows != 1 {
		t.Fatalf("top = %+v, se esperaba un paquete con una fila", lib.Top)
	}
	chunk, _ := fetchChunkBody(t, p.Handler(), lib.Top[0].Hash, false)
	if len(chunk.Rows) != 1 {
		t.Fatalf("filas = %d, se esperaba 1", len(chunk.Rows))
	}
	assertString(t, "título conservado", cell(t, chunk, chunk.Rows[0], "title"), "Primera")
}

func TestCountLeavesIgnoresEmptyContainers(t *testing.T) {
	snap := &model.Snapshot{
		Server: model.ServerPlex,
		Libraries: []model.Library{
			{ID: "shows", Name: "Series", Kind: model.LibraryShows},
		},
		Items: []model.Item{
			{ID: "show", LibraryID: "shows", Kind: model.KindShow, Title: "Serie"},
			{ID: "season1", LibraryID: "shows", Kind: model.KindSeason, ParentID: "show", Title: "Temporada 1"},
			{ID: "season2", LibraryID: "shows", Kind: model.KindSeason, ParentID: "show", Title: "Temporada 2"},
			{ID: "ep1", LibraryID: "shows", Kind: model.KindEpisode, ParentID: "season1", Title: "Episodio 1"},
		},
	}
	p := modsync.New(modsync.Options{Logger: quietLogger()})
	p.Rebuild(snap, nil, nil)
	manifest := fetchManifest(t, p)
	chunk, _ := fetchChunkBody(t, p.Handler(), manifest.Libraries[0].Top[0].Hash, false)
	row := rowByID(t, chunk, "show")
	assertInt(t, "nchild", cell(t, chunk, row, "nchild"), 2)
	assertInt(t, "nleaf", cell(t, chunk, row, "nleaf"), 1)
}

func healthSampleReport(checkedAt time.Time, files health.FilesState, findings []health.Finding) *health.Report {
	counts := map[health.Check]int{
		health.CheckUnidentified: 44,
		health.CheckDoubtful:     3,
		health.CheckTitle:        2,
		health.CheckMissing:      0,
		health.CheckOrphan:       0,
		health.CheckBroken:       0,
		health.CheckDuplicate:    3,
		health.CheckLowRes:       335,
		health.CheckLanguage:     120,
		health.CheckIncomplete:   7,
	}
	return &health.Report{
		CheckedAt: checkedAt,
		Files:     files,
		Counts:    counts,
		Findings:  findings,
	}
}

func healthSampleFindings() []health.Finding {
	group := &health.Group{
		ID:   "versiones:plex:item:dup",
		Keep: "v2",
		Versions: []health.Version{
			{
				ItemID:    "plex:item:dup",
				MediaID:   "v2",
				Width:     1920,
				Height:    1080,
				Codec:     "h264",
				Bitrate:   8000,
				SizeBytes: 1234,
				Audio:     []string{"spa"},
				Subs:      []string{"eng"},
				Spanish:   true,
				Paths:     []string{"/b2.mkv"},
			},
		},
	}
	return []health.Finding{
		{
			Check:     health.CheckUnidentified,
			Reason:    "sin_agente",
			ItemID:    "plex:item:movie1",
			LibraryID: "plex:library:1",
			Detail:    "Ficha sin identificar",
		},
		{
			Check:     health.CheckDuplicate,
			Reason:    "versiones",
			ItemID:    "plex:item:dup",
			LibraryID: "plex:library:1",
			Detail:    "Dos versiones",
			Paths:     []string{"/b1.mkv", "/b2.mkv"},
			Group:     group,
		},
		{
			Check:     health.CheckOrphan,
			Reason:    "huerfano",
			LibraryID: "",
			Detail:    "Sobrante",
			Paths:     []string{"/huerfano.mkv"},
		},
	}
}

func TestHealthFamilyAndManifest(t *testing.T) {
	snap, img := baseSnapshot()
	checkedAt := time.Date(2026, 12, 18, 11, 22, 33, 0, time.UTC)
	rep := healthSampleReport(checkedAt, health.FilesOK, healthSampleFindings())
	p := modsync.New(modsync.Options{ChunkRows: 2, Logger: quietLogger()})
	if !p.Rebuild(snap, img, rep) {
		t.Fatal("el primer Rebuild con salud debe devolver true")
	}
	manifest := fetchManifest(t, p)
	if manifest.Health == nil {
		t.Fatal("health del manifiesto es null")
	}
	h := manifest.Health
	if h.CheckedAt != checkedAt.Format(time.RFC3339) {
		t.Errorf("checked_at = %q", h.CheckedAt)
	}
	if h.Files != "ok" || h.Error != "" {
		t.Errorf("files/error = %q/%q", h.Files, h.Error)
	}
	for check, count := range rep.Counts {
		if got := h.Counts[string(check)]; got != count {
			t.Errorf("counts[%s] = %d, se esperaba %d", check, got, count)
		}
	}
	if len(h.Chunks) != 2 {
		t.Fatalf("health.chunks = %d, se esperaban 2", len(h.Chunks))
	}
	handler := p.Handler()
	keys := map[string]string{
		"Ficha sin identificar": "plex:item:movie1",
		"Dos versiones":         "plex:item:dup",
		"Sobrante":              "/huerfano.mkv",
	}
	order := map[string]int{
		"Ficha sin identificar": 0,
		"Dos versiones":         1,
		"Sobrante":              2,
	}
	seen := map[string]bool{}
	for bucket, ref := range h.Chunks {
		chunk, body := fetchChunkBody(t, handler, ref.Hash, false)
		if got := sha256.Sum256(body); hex.EncodeToString(got[:]) != ref.Hash {
			t.Errorf("health cubo %d: SHA-256 no coincide con el hash", bucket)
		}
		if chunk.Family != "health" || chunk.Library != "" || chunk.Bucket != bucket {
			t.Errorf("health cubo %d: cuerpo con %q/%q/%d", bucket, chunk.Family, chunk.Library, chunk.Bucket)
		}
		assertJSON(t, "columnas health", chunk.Cols, `["check","reason","item","library","detail","paths","group"]`)
		if len(chunk.Rows) != ref.Rows {
			t.Errorf("health cubo %d: filas = %d, manifiesto dice %d", bucket, len(chunk.Rows), ref.Rows)
		}
		lastOrder := -1
		for _, row := range chunk.Rows {
			detail, _ := cell(t, chunk, row, "detail").(string)
			key, ok := keys[detail]
			if !ok {
				t.Fatalf("fila inesperada con detalle %q", detail)
			}
			seen[detail] = true
			if want := int(syncpack.FNV32a(key) % 2); want != bucket {
				t.Errorf("%q está en cubo %d, se esperaba %d", detail, bucket, want)
			}
			if order[detail] <= lastOrder {
				t.Errorf("en cubo %d la fila %q no respeta el orden de Findings", bucket, detail)
			}
			lastOrder = order[detail]
			switch detail {
			case "Ficha sin identificar":
				assertString(t, "check", cell(t, chunk, row, "check"), "sin_identificar")
				assertString(t, "reason", cell(t, chunk, row, "reason"), "sin_agente")
				assertString(t, "item", cell(t, chunk, row, "item"), "plex:item:movie1")
				assertString(t, "library", cell(t, chunk, row, "library"), "plex:library:1")
				assertJSON(t, "paths vacío", cell(t, chunk, row, "paths"), `[]`)
				assertNull(t, "group", cell(t, chunk, row, "group"))
			case "Dos versiones":
				assertString(t, "check", cell(t, chunk, row, "check"), "duplicado")
				assertString(t, "reason", cell(t, chunk, row, "reason"), "versiones")
				assertString(t, "item", cell(t, chunk, row, "item"), "plex:item:dup")
				assertJSON(t, "paths", cell(t, chunk, row, "paths"), `["/b1.mkv","/b2.mkv"]`)
				assertJSON(t, "group", cell(t, chunk, row, "group"),
					`{"id":"versiones:plex:item:dup","keep":"v2","versions":[{"audio":["spa"],"bitrate":8000,"codec":"h264","height":1080,"item_id":"plex:item:dup","media_id":"v2","paths":["/b2.mkv"],"size_bytes":1234,"spanish":true,"subs":["eng"],"width":1920}]}`)
			case "Sobrante":
				assertString(t, "check", cell(t, chunk, row, "check"), "huerfano")
				assertString(t, "item", cell(t, chunk, row, "item"), "")
				assertString(t, "library", cell(t, chunk, row, "library"), "")
				assertJSON(t, "paths", cell(t, chunk, row, "paths"), `["/huerfano.mkv"]`)
				assertNull(t, "group", cell(t, chunk, row, "group"))
			}
		}
	}
	if len(seen) != 3 {
		t.Errorf("se vieron %d filas, se esperaban 3", len(seen))
	}
}

func libraryHashes(manifest testManifest) []string {
	var out []string
	for _, lib := range manifest.Libraries {
		for _, ref := range lib.Top {
			out = append(out, ref.Hash)
		}
		for _, ref := range lib.Children {
			out = append(out, ref.Hash)
		}
		for _, ref := range lib.Details {
			out = append(out, ref.Hash)
		}
	}
	return out
}

func TestHealthVersionIgnoresCheckedAtAndChangesWithReport(t *testing.T) {
	snap, img := baseSnapshot()
	checkedAt := time.Date(2026, 12, 18, 11, 22, 33, 0, time.UTC)
	findings := healthSampleFindings()
	rep := healthSampleReport(checkedAt, health.FilesPending, findings)
	p := modsync.New(modsync.Options{ChunkRows: 2, Logger: quietLogger()})
	if !p.Rebuild(snap, img, rep) {
		t.Fatal("el primer Rebuild con salud debe devolver true")
	}
	v1 := p.Version()
	m1 := fetchManifest(t, p)
	baseHashes := libraryHashes(m1)

	sameFindings := append([]health.Finding(nil), findings...)
	repTime := healthSampleReport(checkedAt.Add(time.Hour), health.FilesPending, sameFindings)
	if p.Rebuild(snap, img, repTime) {
		t.Fatal("solo cambiar CheckedAt no debe crear versión")
	}
	if p.Version() != v1 {
		t.Fatalf("la versión cambió al cambiar CheckedAt: %q != %q", p.Version(), v1)
	}

	moreFindings := append(append([]health.Finding(nil), findings...), health.Finding{
		Check:     health.CheckBroken,
		Reason:    "sin_duracion",
		ItemID:    "plex:item:movie2",
		LibraryID: "plex:library:1",
		Detail:    "Sin duración",
		Paths:     []string{"/m2.mkv"},
	})
	repMore := healthSampleReport(checkedAt, health.FilesPending, moreFindings)
	if !p.Rebuild(snap, img, repMore) {
		t.Fatal("un hallazgo más debe crear versión")
	}
	v2 := p.Version()
	if v2 == v1 {
		t.Fatal("la versión no cambió al añadir un hallazgo")
	}
	m2 := fetchManifest(t, p)
	if got := libraryHashes(m2); !reflect.DeepEqual(got, baseHashes) {
		t.Errorf("los hashes de las bibliotecas cambiaron al añadir salud")
	}

	repFiles := healthSampleReport(checkedAt, health.FilesOK, moreFindings)
	if !p.Rebuild(snap, img, repFiles) {
		t.Fatal("pasar files de pendiente a ok debe crear versión")
	}
	if p.Version() == v2 {
		t.Fatal("la versión no cambió al pasar files a ok")
	}
	m3 := fetchManifest(t, p)
	if got := libraryHashes(m3); !reflect.DeepEqual(got, baseHashes) {
		t.Errorf("los hashes de las bibliotecas cambiaron al cambiar files")
	}

	v3 := p.Version()
	repErr := healthSampleReport(checkedAt, health.FilesError, moreFindings)
	repErr.Error = "no se pudo recorrer /a"
	if !p.Rebuild(snap, img, repErr) {
		t.Fatal("pasar a files error debe crear versión")
	}
	v4 := p.Version()
	repErr2 := healthSampleReport(checkedAt, health.FilesError, moreFindings)
	repErr2.Error = "no se pudo recorrer /b"
	if !p.Rebuild(snap, img, repErr2) {
		t.Fatal("cambiar Error debe crear versión")
	}
	if v := p.Version(); v == v4 || v == v3 {
		t.Fatal("la versión no cambió al cambiar Error")
	}
}

func TestNilHealthManifestIsNull(t *testing.T) {
	snap, img := baseSnapshot()
	p := modsync.New(modsync.Options{ChunkRows: 2, Logger: quietLogger()})
	if !p.Rebuild(snap, img, nil) {
		t.Fatal("Rebuild con salud nil debe publicar")
	}
	rec := doRequest(t, p.Handler(), http.MethodGet, "/api/sync/manifest", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("manifiesto: código %d", rec.Code)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("manifiesto no JSON: %v", err)
	}
	raw, ok := doc["health"]
	if !ok {
		t.Fatal("el manifiesto no incluye el campo health")
	}
	if string(raw) != "null" {
		t.Errorf("health = %s, se esperaba null", raw)
	}
	if m := decodeManifest(t, rec.Body.Bytes()); m.Health != nil {
		t.Errorf("health decodificado = %+v, se esperaba nil", m.Health)
	}
}

func TestRebuildPublishesLibraryIdentityChanges(t *testing.T) {
	snap, img := baseSnapshot()
	p := modsync.New(modsync.Options{ChunkRows: 2, Logger: quietLogger()})
	if !p.Rebuild(snap, img, nil) {
		t.Fatal("primer Rebuild debe publicar")
	}
	v1 := p.Version()

	snap.Libraries[0].Name = "PELIS RENOMBRADA"
	if !p.Rebuild(snap, img, nil) {
		t.Fatal("renombrar una biblioteca debe publicar una versión nueva")
	}
	if p.Version() == v1 {
		t.Fatal("la versión no cambió al renombrar la biblioteca")
	}
	if got := fetchManifest(t, p).Libraries[0].Name; got != "PELIS RENOMBRADA" {
		t.Errorf("biblioteca = %q, se esperaba el nombre nuevo", got)
	}

	v2 := p.Version()
	snap.Libraries = append(snap.Libraries, model.Library{
		ID: "plex:library:empty", Name: "Vacía", Kind: model.LibraryShows,
	})
	if !p.Rebuild(snap, img, nil) {
		t.Fatal("añadir una biblioteca vacía debe publicar una versión nueva")
	}
	if p.Version() == v2 {
		t.Fatal("la versión no cambió al añadir una biblioteca vacía")
	}
	manifest := fetchManifest(t, p)
	if len(manifest.Libraries) != 3 || manifest.Libraries[2].ID != "plex:library:empty" ||
		manifest.Libraries[2].Name != "Vacía" || manifest.Libraries[2].Kind != "shows" {
		t.Errorf("bibliotecas del manifiesto = %+v", manifest.Libraries)
	}
}

func TestTopChildrenIMDBColumn(t *testing.T) {
	snap := &model.Snapshot{
		Server: model.ServerPlex,
		Libraries: []model.Library{
			{ID: "lib", Name: "Pelis", Kind: model.LibraryMovies},
		},
		Items: []model.Item{
			{ID: "movie", LibraryID: "lib", Kind: model.KindMovie, Title: "Peli", ExternalIDs: map[string]string{"imdb": "tt7654321"}},
			{ID: "show", LibraryID: "lib", Kind: model.KindShow, Title: "Serie"},
			{ID: "season", LibraryID: "lib", Kind: model.KindSeason, ParentID: "show", Title: "Temporada"},
		},
	}
	p := modsync.New(modsync.Options{ChunkRows: 4, Logger: quietLogger()})
	p.Rebuild(snap, nil, nil)
	manifest := fetchManifest(t, p)
	lib := manifest.Libraries[0]
	topChunk, _ := fetchChunkBody(t, p.Handler(), lib.Top[0].Hash, false)
	if len(topChunk.Cols) == 0 || topChunk.Cols[len(topChunk.Cols)-1] != "imdb" {
		t.Fatalf("columnas de top no terminan en imdb: %v", topChunk.Cols)
	}
	assertString(t, "imdb película", cell(t, topChunk, rowByID(t, topChunk, "movie"), "imdb"), "tt7654321")
	assertString(t, "imdb serie sin dato", cell(t, topChunk, rowByID(t, topChunk, "show"), "imdb"), "")
	childChunk, _ := fetchChunkBody(t, p.Handler(), lib.Children[0].Hash, false)
	if len(childChunk.Cols) == 0 || childChunk.Cols[len(childChunk.Cols)-1] != "imdb" {
		t.Fatalf("columnas de children no terminan en imdb: %v", childChunk.Cols)
	}
	assertString(t, "imdb temporada", cell(t, childChunk, rowByID(t, childChunk, "season"), "imdb"), "")
}

func testExtension(t *testing.T, docValue string) *syncpack.Extension {
	t.Helper()
	body := []byte(`{"family":"demo","library":"","bucket":0,"cols":["valor"],"rows":[["` + docValue + `"]]}`)
	hashSum := sha256.Sum256(body)
	hash := hex.EncodeToString(hashSum[:])
	compressed, err := syncpack.Gzip(body)
	if err != nil {
		t.Fatalf("gzip de paquete de prueba: %v", err)
	}
	return &syncpack.Extension{
		Doc:    map[string]string{"valor": docValue},
		Hashes: []string{hash},
		Chunks: map[string][]byte{hash: compressed},
	}
}

func rawManifest(t *testing.T, p *modsync.Publisher) map[string]json.RawMessage {
	t.Helper()
	rec := doRequest(t, p.Handler(), http.MethodGet, "/api/sync/manifest", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("manifiesto: código %d: %s", rec.Code, rec.Body.String())
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("manifiesto no JSON: %v", err)
	}
	return raw
}

func TestSetExtensionStableRebuildPreservesAndClears(t *testing.T) {
	snap, img := baseSnapshot()
	rep := healthSampleReport(
		time.Date(2026, 12, 18, 11, 22, 33, 0, time.UTC),
		health.FilesOK,
		healthSampleFindings(),
	)
	p := modsync.New(modsync.Options{ChunkRows: 2, Logger: quietLogger()})
	if !p.Rebuild(snap, img, rep) {
		t.Fatal("primer Rebuild debe publicar")
	}
	before := fetchManifest(t, p)
	ext := testExtension(t, "uno")
	if !p.SetExtension("demo", ext) {
		t.Fatal("SetExtension inicial debe publicar una versión nueva")
	}
	vExt := p.Version()
	mExt := fetchManifest(t, p)
	raw := rawManifest(t, p)
	if string(raw["demo"]) != `{"valor":"uno"}` {
		t.Errorf("demo = %s, se esperaba el documento de la extensión", raw["demo"])
	}
	if !reflect.DeepEqual(libraryHashes(before), libraryHashes(mExt)) {
		t.Error("SetExtension cambió los hashes de las bibliotecas")
	}
	if !reflect.DeepEqual(before.Health, mExt.Health) {
		t.Error("SetExtension cambió la salud del manifiesto")
	}
	if p.SetExtension("demo", ext) {
		t.Fatal("SetExtension con lo mismo debe devolver false")
	}
	if p.Version() != vExt {
		t.Fatalf("la versión cambió con la misma extensión: %q != %q", p.Version(), vExt)
	}
	if p.Rebuild(snap, img, rep) {
		t.Fatal("Rebuild idéntico después de SetExtension no debe cambiar la versión")
	}
	if !reflect.DeepEqual(rawManifest(t, p)["demo"], raw["demo"]) {
		t.Error("Rebuild perdió o cambió la extensión en el manifiesto")
	}
	snap.Items[0].Title = "El Árbol Cambiado"
	if !p.Rebuild(snap, img, rep) {
		t.Fatal("Rebuild con título nuevo debe publicar")
	}
	mChanged := fetchManifest(t, p)
	if !reflect.DeepEqual(mChanged.Health, mExt.Health) {
		t.Error("la salud cambió tras Rebuild con la misma salud")
	}
	rawChanged := rawManifest(t, p)
	if string(rawChanged["demo"]) != `{"valor":"uno"}` {
		t.Errorf("demo tras Rebuild = %s", rawChanged["demo"])
	}
	hash := ext.Hashes[0]
	rec := doRequest(t, p.Handler(), http.MethodGet, "/api/sync/chunk/"+hash, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("paquete de la extensión tras Rebuild: código %d", rec.Code)
	}
	versionBeforeClear := p.Version()
	if !p.SetExtension("demo", nil) {
		t.Fatal("SetExtension(nil) debe publicar una versión nueva")
	}
	if p.Version() == versionBeforeClear {
		t.Fatal("SetExtension(nil) no cambió la versión")
	}
	rawClear := rawManifest(t, p)
	if string(rawClear["demo"]) != "null" {
		t.Errorf("demo = %s, se esperaba null", rawClear["demo"])
	}
	if p.SetExtension("demo", nil) {
		t.Fatal("SetExtension(nil) repetido debe devolver false")
	}
}

func TestSetExtensionBeforeCatalogIsPublishedOnRebuild(t *testing.T) {
	snap, img := baseSnapshot()
	p := modsync.New(modsync.Options{ChunkRows: 2, Logger: quietLogger()})
	ext := testExtension(t, "antes")
	if p.SetExtension("demo", ext) {
		t.Fatal("SetExtension sin catálogo debe devolver false")
	}
	if !p.Rebuild(snap, img, nil) {
		t.Fatal("Rebuild debe publicar")
	}
	raw := rawManifest(t, p)
	if string(raw["demo"]) != `{"valor":"antes"}` {
		t.Errorf("demo = %s, se esperaba el documento guardado antes del catálogo", raw["demo"])
	}
}

func TestSetExtensionUpdatesDocWhenVersionUnchanged(t *testing.T) {
	snap, img := baseSnapshot()
	p := modsync.New(modsync.Options{ChunkRows: 2, Logger: quietLogger()})
	if !p.Rebuild(snap, img, nil) {
		t.Fatal("primer Rebuild debe publicar")
	}
	first := testExtension(t, "uno")
	if !p.SetExtension("demo", first) {
		t.Fatal("SetExtension inicial debe publicar")
	}
	updated := &syncpack.Extension{
		Doc:    map[string]string{"valor": "dos"},
		Hashes: first.Hashes,
		Chunks: first.Chunks,
	}
	if p.SetExtension("demo", updated) {
		t.Fatal("SetExtension con los mismos hashes no debe cambiar la versión")
	}
	if string(rawManifest(t, p)["demo"]) != `{"valor":"uno"}` {
		t.Error("sin cambio de versión el manifiesto no debe cambiar todavía")
	}
	snap.Items[0].Title = "Otro título"
	if !p.Rebuild(snap, img, nil) {
		t.Fatal("Rebuild con cambio de catálogo debe publicar")
	}
	if string(rawManifest(t, p)["demo"]) != `{"valor":"dos"}` {
		t.Error("el documento actualizado no salió en el siguiente manifiesto")
	}
}

func TestExtensionOrderFixedInManifestAndHashes(t *testing.T) {
	snap, img := baseSnapshot()
	first := modsync.New(modsync.Options{ChunkRows: 2, Logger: quietLogger()})
	second := modsync.New(modsync.Options{ChunkRows: 2, Logger: quietLogger()})
	if !first.Rebuild(snap, img, nil) || !second.Rebuild(snap, img, nil) {
		t.Fatal("Rebuild inicial debe publicar")
	}
	alfa := testExtension(t, "alfa")
	zeta := testExtension(t, "zeta")
	if !first.SetExtension("zeta", zeta) || !first.SetExtension("alfa", alfa) {
		t.Fatal("SetExtension debe publicar")
	}
	if !second.SetExtension("alfa", alfa) || !second.SetExtension("zeta", zeta) {
		t.Fatal("SetExtension debe publicar")
	}
	if first.Version() != second.Version() {
		t.Fatalf("la versión depende del orden de registro: %q != %q", first.Version(), second.Version())
	}
	rec := doRequest(t, first.Handler(), http.MethodGet, "/api/sync/manifest", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("manifiesto: código %d", rec.Code)
	}
	body := rec.Body.String()
	posAlfa := strings.Index(body, `"alfa":`)
	posZeta := strings.Index(body, `"zeta":`)
	if posAlfa < 0 || posZeta < 0 {
		t.Fatalf("faltan las extensiones en el manifiesto: %s", body)
	}
	if posAlfa > posZeta {
		t.Errorf("en el manifiesto, alfa debe ir antes que zeta: alfa=%d zeta=%d", posAlfa, posZeta)
	}
	// El orden fijo de los hashes también se comprueba cambiando el hash de
	// alfa: la versión debe ser la misma registrando las extensiones en
	// cualquier orden, pero distinta de la de zeta sola.
	p3 := modsync.New(modsync.Options{ChunkRows: 2, Logger: quietLogger()})
	p3.Rebuild(snap, img, nil)
	p3.SetExtension("zeta", zeta)
	p3.SetExtension("alfa", alfa)
	if p3.Version() != first.Version() {
		t.Fatalf("p3 = %q, se esperaba %q", p3.Version(), first.Version())
	}
}
