package images

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestServeThumbnailCacheHeadersAndConditional(t *testing.T) {
	plexDir := t.TempDir()
	cacheDir := t.TempDir()
	writeImageFile(t, mediaLocalPath(plexDir, "1/cover.jpg"), gradientImage(1000, 1500), "jpeg")

	st := newTestStore(t, plexDir, cacheDir, []int{240, 480})
	st.Update(snapshotWith(movieItem("m", "media://1/cover.jpg")))
	key := st.Key("m")
	handler := st.Handler()

	rec := getImage(handler, "/img/240/"+key+".jpg", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET miniatura: %d %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "image/jpeg" {
		t.Fatalf("Content-Type=%q", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Fatalf("Cache-Control=%q", got)
	}
	etag := `"` + key + `-240"`
	if got := rec.Header().Get("ETag"); got != etag {
		t.Fatalf("ETag=%q, esperado %q", got, etag)
	}
	width, height := decodedSize(t, rec.Body.Bytes())
	if width != 240 || height != 360 {
		t.Fatalf("miniatura %dx%d, esperada 240x360", width, height)
	}
	cachePath := filepath.Join(cacheDir, "240", key[:2], key+".jpg")
	if _, err := os.Stat(cachePath); err != nil {
		t.Fatalf("la miniatura no quedó en %s: %v", cachePath, err)
	}

	rec304 := getImage(handler, "/img/240/"+key+".jpg", map[string]string{"If-None-Match": etag})
	if rec304.Code != http.StatusNotModified {
		t.Fatalf("segunda petición con If-None-Match: %d", rec304.Code)
	}
	if rec304.Body.Len() != 0 {
		t.Fatalf("304 con cuerpo de %d bytes", rec304.Body.Len())
	}
}

func TestPNGAndNoUpscale(t *testing.T) {
	plexDir := t.TempDir()
	cacheDir := t.TempDir()
	writeImageFile(t, mediaLocalPath(plexDir, "png.png"), solidImage(300, 300, 0x11, 0x22, 0x33), "png")
	writeImageFile(t, mediaLocalPath(plexDir, "small.png"), solidImage(100, 150, 0x44, 0x55, 0x66), "png")

	st := newTestStore(t, plexDir, cacheDir, []int{240, 480})
	st.Update(snapshotWith(
		movieItem("png", "media://png.png"),
		movieItem("small", "media://small.png"),
	))
	handler := st.Handler()

	rec := getImage(handler, "/img/240/"+st.Key("png")+".jpg", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("PNG 300x300 dio %d", rec.Code)
	}
	w, h := decodedSize(t, rec.Body.Bytes())
	if w != 240 || h != 240 {
		t.Fatalf("PNG 300x300 reducido a %dx%d, esperado 240x240", w, h)
	}

	rec = getImage(handler, "/img/480/"+st.Key("small")+".jpg", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("PNG estrecho dio %d", rec.Code)
	}
	w, h = decodedSize(t, rec.Body.Bytes())
	if w != 100 || h != 150 {
		t.Fatalf("imagen estrecha se amplió a %dx%d, esperado 100x150", w, h)
	}
}

func TestNotFoundAndFailureCaching(t *testing.T) {
	plexDir := t.TempDir()
	cacheDir := t.TempDir()
	st := newTestStore(t, plexDir, cacheDir, []int{240, 480})
	var sourceReads atomic.Int32
	st.onReadSource = func(path string) { sourceReads.Add(1) }
	var urlHits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		urlHits.Add(1)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	st.Update(snapshotWith(
		movieItem("missing", "media://missing.jpg"),
		movieItem("missing-url", server.URL+"/missing.jpg"),
	))
	handler := st.Handler()
	missingKey := st.Key("missing")

	if rec := getImage(handler, "/img/999/"+missingKey+".jpg", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("ancho no permitido dio %d", rec.Code)
	}
	if rec := getImage(handler, "/img/240/00000000000000000000.jpg", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("clave desconocida dio %d", rec.Code)
	}
	for i := 0; i < 2; i++ {
		rec := getImage(handler, "/img/240/"+missingKey+".jpg", nil)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("origen ausente, petición %d: %d", i+1, rec.Code)
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-store" {
			t.Fatalf("origen ausente: Cache-Control=%q", got)
		}
		var body map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body["error"] == "" {
			t.Fatalf("cuerpo de error inválido: %q (%v)", rec.Body.String(), err)
		}
	}
	if got := sourceReads.Load(); got != 1 {
		t.Fatalf("el origen local ausente se intentó leer %d veces; esperado 1", got)
	}

	urlKey := st.Key("missing-url")
	for i := 0; i < 2; i++ {
		rec := getImage(handler, "/img/240/"+urlKey+".jpg", nil)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("URL ausente, petición %d: %d", i+1, rec.Code)
		}
	}
	if got := urlHits.Load(); got != 1 {
		t.Fatalf("la URL ausente se intentó descargar %d veces; esperado 1", got)
	}
}

func TestHTTPDownloadOnceAndSizeLimit(t *testing.T) {
	plexDir := t.TempDir()
	cacheDir := t.TempDir()
	imageData := encodeImage(t, gradientImage(300, 450), "jpeg")
	var validHits atomic.Int32
	big := make([]byte, (15<<20)+1)

	mux := http.NewServeMux()
	mux.HandleFunc("/valid.jpg", func(w http.ResponseWriter, r *http.Request) {
		validHits.Add(1)
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write(imageData)
	})
	mux.HandleFunc("/big.jpg", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write(big)
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	st := newTestStore(t, plexDir, cacheDir, []int{240, 480})
	st.Update(snapshotWith(
		movieItem("valid", server.URL+"/valid.jpg"),
		movieItem("big", server.URL+"/big.jpg"),
	))
	handler := st.Handler()
	validKey := st.Key("valid")

	rec := getImage(handler, "/img/240/"+validKey+".jpg", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("descarga 240 dio %d: %s", rec.Code, rec.Body.String())
	}
	w, h := decodedSize(t, rec.Body.Bytes())
	if w != 240 || h != 360 {
		t.Fatalf("miniatura http 240: %dx%d", w, h)
	}
	rec = getImage(handler, "/img/480/"+validKey+".jpg", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("descarga 480 dio %d: %s", rec.Code, rec.Body.String())
	}
	w, h = decodedSize(t, rec.Body.Bytes())
	if w != 300 || h != 450 {
		t.Fatalf("miniatura http 480 de origen 300x450: %dx%d, esperado sin ampliar 300x450", w, h)
	}
	if got := validHits.Load(); got != 1 {
		t.Fatalf("la URL se descargó %d veces; esperado 1", got)
	}
	originPath := filepath.Join(cacheDir, "origen", validKey[:2], validKey)
	if _, err := os.Stat(originPath); err != nil {
		t.Fatalf("no quedó el original descargado en %s: %v", originPath, err)
	}

	rec = getImage(handler, "/img/240/"+st.Key("big")+".jpg", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("respuesta de más de 15 MiB dio %d", rec.Code)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("respuesta demasiado grande: Cache-Control=%q", got)
	}
}

func TestConcurrentSameKeySingleGeneration(t *testing.T) {
	plexDir := t.TempDir()
	cacheDir := t.TempDir()
	writeImageFile(t, mediaLocalPath(plexDir, "local.jpg"), gradientImage(1000, 1500), "jpeg")

	st := newTestStore(t, plexDir, cacheDir, []int{240, 480})
	st.Update(snapshotWith(movieItem("m", "media://local.jpg")))
	var generations atomic.Int32
	st.onGenerate = func(key string) {
		generations.Add(1)
		time.Sleep(50 * time.Millisecond)
	}
	key := st.Key("m")
	handler := st.Handler()

	const n = 10
	start := make(chan struct{})
	recs := make([]*httptest.ResponseRecorder, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			recs[i] = getImage(handler, "/img/240/"+key+".jpg", nil)
		}(i)
	}
	close(start)
	wg.Wait()

	if got := generations.Load(); got != 1 {
		t.Fatalf("generaciones simultáneas de la misma clave: %d; esperado 1", got)
	}
	for i, rec := range recs {
		if rec.Code != http.StatusOK {
			t.Fatalf("petición %d dio %d: %s", i, rec.Code, rec.Body.String())
		}
		w, h := decodedSize(t, rec.Body.Bytes())
		if w != 240 || h != 360 {
			t.Fatalf("petición %d: %dx%d", i, w, h)
		}
	}
}

func TestMeanColorSingleColor(t *testing.T) {
	plexDir := t.TempDir()
	cacheDir := t.TempDir()
	writeImageFile(t, mediaLocalPath(plexDir, "color.png"), solidImage(64, 64, 0x33, 0x66, 0x99), "png")
	st := newTestStore(t, plexDir, cacheDir, []int{240})
	st.Update(snapshotWith(movieItem("m", "media://color.png")))
	key := st.Key("m")

	rec := getImage(st.Handler(), "/img/240/"+key+".jpg", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET miniatura de color: %d", rec.Code)
	}
	if got := st.Color(key); got != "#336699" {
		t.Fatalf("Color(%s)=%q, esperado #336699", key, got)
	}
	if got := st.Color("desconocida"); got != "" {
		t.Fatalf("Color de clave desconocida=%q, esperado vacío", got)
	}
}

func TestNewRemovesOldTmpFiles(t *testing.T) {
	plexDir := t.TempDir()
	cacheDir := t.TempDir()
	oldDir := filepath.Join(cacheDir, "240", "ab")
	if err := os.MkdirAll(oldDir, 0o755); err != nil {
		t.Fatal(err)
	}
	oldPath := filepath.Join(oldDir, "old.jpg.tmp")
	freshPath := filepath.Join(oldDir, "fresh.jpg.tmp")
	for _, p := range []string{oldPath, freshPath} {
		if err := os.WriteFile(p, []byte("tmp"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	oldTime := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(oldPath, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}

	_ = newTestStore(t, plexDir, cacheDir, []int{240})
	if _, err := os.Stat(oldPath); !os.IsNotExist(err) {
		t.Fatalf("el temporal antiguo no se borró: %v", err)
	}
	if _, err := os.Stat(freshPath); err != nil {
		t.Fatalf("el temporal reciente no debería borrarse: %v", err)
	}
}

func TestDownloadedOriginIsRemovedIfNotDecodable(t *testing.T) {
	validJPEG := encodeImage(t, gradientImage(300, 450), "jpeg")
	cases := []struct {
		name string
		body []byte
	}{
		{name: "html", body: []byte("<html>no es una imagen</html>")},
		{name: "jpeg cortado", body: validJPEG[:len(validJPEG)/2]},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var hits atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(tc.body)
			}))
			defer server.Close()

			plexDir := t.TempDir()
			cacheDir := t.TempDir()
			url := server.URL + "/portada.jpg"
			snap := snapshotWith(movieItem("m1", url))
			st := newTestStore(t, plexDir, cacheDir, []int{240})
			st.Update(snap)
			key := st.Key("m1")
			rec := getImage(st.Handler(), "/img/240/"+key+".jpg", nil)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("primera petición: código=%d, esperado 404", rec.Code)
			}
			if _, err := os.Stat(st.originPath(key)); !os.IsNotExist(err) {
				t.Fatalf("el origen inválido quedó guardado (err=%v)", err)
			}

			st2 := newTestStore(t, plexDir, cacheDir, []int{240})
			st2.Update(snap)
			rec = getImage(st2.Handler(), "/img/240/"+key+".jpg", nil)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("petición tras reiniciar: código=%d, esperado 404", rec.Code)
			}
			if got := hits.Load(); got != 2 {
				t.Fatalf("se intentó descargar %d veces; esperado 2 (no se debe quedar en caché un origen inválido)", got)
			}
		})
	}
}
