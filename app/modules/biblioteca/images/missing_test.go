package images

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func readMissingIndex(t *testing.T, cacheDir string) map[string]string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(cacheDir, missingFileName))
	if err != nil {
		t.Fatalf("no se pudo leer %s: %v", missingFileName, err)
	}
	var m map[string]string
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("%s no es JSON: %v", missingFileName, err)
	}
	return m
}

func TestPregenerateRemembersMissingSourcesAcrossRestarts(t *testing.T) {
	plexDir := t.TempDir()
	cacheDir := t.TempDir()
	snap := snapshotWith(movieItem("m1", "media://borrada.jpg"), movieItem("m2", "media://otra.jpg"))

	var logBuf bytes.Buffer
	st, err := New(Options{PlexDataDir: plexDir, CacheDir: cacheDir, Widths: []int{240}, Logger: log.New(&logBuf, "", 0)})
	if err != nil {
		t.Fatal(err)
	}
	st.Update(snap)
	if _, _, err := st.Pregenerate(context.Background()); err != nil {
		t.Fatalf("Pregenerate: %v", err)
	}
	out := logBuf.String()
	if strings.Count(out, "\n") != 1 || !strings.Contains(out, "2 portadas apuntan a ficheros que no existen") {
		t.Fatalf("se esperaba una sola línea resumen con 2 portadas; log=\n%s", out)
	}
	if got := readMissingIndex(t, cacheDir); len(got) != 2 {
		t.Fatalf("índice de portadas que faltan=%v, esperadas 2", got)
	}

	// Tras un reinicio no se vuelve a leer el origen.
	st2 := newTestStore(t, plexDir, cacheDir, []int{240})
	reads := 0
	st2.onReadSource = func(string) { reads++ }
	st2.Update(snap)
	if _, _, err := st2.Pregenerate(context.Background()); err != nil {
		t.Fatalf("Pregenerate: %v", err)
	}
	if reads != 0 {
		t.Fatalf("se leyeron %d orígenes apuntados como inexistentes", reads)
	}
}

func TestMissingSourceIsRetriedWhenPlexChangesThePath(t *testing.T) {
	plexDir := t.TempDir()
	cacheDir := t.TempDir()
	st := newTestStore(t, plexDir, cacheDir, []int{240})
	st.Update(snapshotWith(movieItem("m1", "media://vieja.jpg")))
	if _, _, err := st.Pregenerate(context.Background()); err != nil {
		t.Fatalf("Pregenerate: %v", err)
	}

	writeImageFile(t, mediaLocalPath(plexDir, "nueva.jpg"), solidImage(40, 60, 200, 10, 10), "jpeg")
	st.Update(snapshotWith(movieItem("m1", "media://nueva.jpg")))
	if got := readMissingIndex(t, cacheDir); len(got) != 0 {
		t.Fatalf("la entrada de la ruta vieja debía borrarse; índice=%v", got)
	}
	if _, _, err := st.Pregenerate(context.Background()); err != nil {
		t.Fatalf("Pregenerate: %v", err)
	}
	key := st.Key("m1")
	if _, err := os.Stat(st.thumbPath(240, key)); err != nil {
		t.Fatalf("no se generó la miniatura de la ruta nueva: %v", err)
	}
}

func TestHandlerDoesNotLogMissingSource(t *testing.T) {
	plexDir := t.TempDir()
	cacheDir := t.TempDir()
	var logBuf bytes.Buffer
	st, err := New(Options{PlexDataDir: plexDir, CacheDir: cacheDir, Widths: []int{240}, Logger: log.New(&logBuf, "", 0)})
	if err != nil {
		t.Fatal(err)
	}
	st.Update(snapshotWith(movieItem("m1", "media://borrada.jpg")))
	key := st.Key("m1")
	handler := st.Handler()
	for i := 0; i < 2; i++ {
		rec := getImage(handler, "/img/240/"+key+".jpg", nil)
		if rec.Code != 404 || !strings.Contains(rec.Body.String(), "no existe en disco") {
			t.Fatalf("petición %d: código=%d cuerpo=%q", i, rec.Code, rec.Body.String())
		}
	}
	if logBuf.Len() != 0 {
		t.Fatalf("una portada inexistente no debe ensuciar el registro: %q", logBuf.String())
	}
}

func TestMissingPlexDirIsNotRememberedAsMissing(t *testing.T) {
	plexDir := filepath.Join(t.TempDir(), "desmontado")
	cacheDir := t.TempDir()
	st := newTestStore(t, plexDir, cacheDir, []int{240})
	st.Update(snapshotWith(movieItem("m1", "media://portada.jpg")))
	if _, _, err := st.Pregenerate(context.Background()); err != nil {
		t.Fatalf("Pregenerate: %v", err)
	}
	if _, err := os.Stat(filepath.Join(cacheDir, missingFileName)); !os.IsNotExist(err) {
		t.Fatalf("con la carpeta de Plex desmontada no debe escribirse %s (err=%v)", missingFileName, err)
	}
	if !st.isFailed(st.Key("m1")) {
		t.Fatal("el fallo debía quedar como transitorio")
	}
}

func TestNewStartsEmptyWithCorruptMissingIndex(t *testing.T) {
	cacheDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(cacheDir, missingFileName), []byte("{roto"), 0o644); err != nil {
		t.Fatal(err)
	}
	var logBuf bytes.Buffer
	st, err := New(Options{PlexDataDir: t.TempDir(), CacheDir: cacheDir, Widths: []int{240}, Logger: log.New(&logBuf, "", 0)})
	if err != nil {
		t.Fatal(err)
	}
	if len(st.missing) != 0 || !strings.Contains(logBuf.String(), "corrupto") {
		t.Fatalf("missing=%v log=%q", st.missing, logBuf.String())
	}
}

func TestURLGoneIsRememberedAndRetriedWhenURLChanges(t *testing.T) {
	var goneHits, nuevaHits atomic.Int32
	imageData := encodeImage(t, gradientImage(120, 180), "jpeg")
	mux := http.NewServeMux()
	mux.HandleFunc("/rota.jpg", func(w http.ResponseWriter, r *http.Request) {
		goneHits.Add(1)
		w.WriteHeader(http.StatusNotFound)
	})
	mux.HandleFunc("/nueva.jpg", func(w http.ResponseWriter, r *http.Request) {
		nuevaHits.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(imageData)
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	plexDir := t.TempDir()
	cacheDir := t.TempDir()
	rota := server.URL + "/rota.jpg"
	st := newTestStore(t, plexDir, cacheDir, []int{240})
	st.Update(snapshotWith(movieItem("m1", rota)))
	if _, _, err := st.Pregenerate(context.Background()); err != nil {
		t.Fatalf("Pregenerate: %v", err)
	}
	key := st.itemKeys["m1"]
	if got := st.Key("m1"); got != "" {
		t.Fatalf("Key=%q: una portada que falta no debe ofrecerse a la web", got)
	}
	if got := goneHits.Load(); got != 1 {
		t.Fatalf("descargas de la URL con 404: %d, esperado 1", got)
	}
	if got := readMissingIndex(t, cacheDir); got[key] != rota {
		t.Fatalf("faltan.json=%v, esperada la clave %s de %s", got, key, rota)
	}

	st2 := newTestStore(t, plexDir, cacheDir, []int{240})
	st2.Update(snapshotWith(movieItem("m1", rota)))
	if _, _, err := st2.Pregenerate(context.Background()); err != nil {
		t.Fatalf("segunda Pregenerate: %v", err)
	}
	if got := goneHits.Load(); got != 1 {
		t.Fatalf("la URL con 404 se volvió a descargar tras reiniciar: %d descargas", got)
	}

	st2.Update(snapshotWith(movieItem("m1", server.URL+"/nueva.jpg")))
	if _, _, err := st2.Pregenerate(context.Background()); err != nil {
		t.Fatalf("Pregenerate con URL nueva: %v", err)
	}
	if got := nuevaHits.Load(); got != 1 {
		t.Fatalf("descargas de la URL nueva: %d, esperado 1", got)
	}
	newKey := st2.Key("m1")
	if _, err := os.Stat(st2.thumbPath(240, newKey)); err != nil {
		t.Fatalf("no se generó la miniatura de la URL nueva: %v", err)
	}
	if got := readMissingIndex(t, cacheDir); len(got) != 0 {
		t.Fatalf("faltan.json debía quedar vacío al cambiar la URL: %v", got)
	}
}

func TestURLServerErrorIsTransient(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	plexDir := t.TempDir()
	cacheDir := t.TempDir()
	url := server.URL + "/error.jpg"
	st := newTestStore(t, plexDir, cacheDir, []int{240})
	st.Update(snapshotWith(movieItem("m1", url)))
	if _, _, err := st.Pregenerate(context.Background()); err != nil {
		t.Fatalf("Pregenerate: %v", err)
	}
	key := st.Key("m1")
	if st.isMissing(key) {
		t.Fatal("un 500 no debe apuntarse como definitivo")
	}
	if !st.isFailed(key) {
		t.Fatal("un 500 debe quedar como fallo transitorio")
	}
	if data, err := os.ReadFile(filepath.Join(cacheDir, missingFileName)); err == nil {
		var got map[string]string
		if json.Unmarshal(data, &got) == nil && len(got) != 0 {
			t.Fatalf("faltan.json no debe tener entradas para un 500: %v", got)
		}
	}

	st2 := newTestStore(t, plexDir, cacheDir, []int{240})
	st2.Update(snapshotWith(movieItem("m1", url)))
	if _, _, err := st2.Pregenerate(context.Background()); err != nil {
		t.Fatalf("segunda Pregenerate: %v", err)
	}
	if got := hits.Load(); got != 2 {
		t.Fatalf("un 500 debe reintentarse tras reiniciar: %d descargas, esperado 2", got)
	}
}

func TestMissingSourceReturnsWhenTheFileIsBack(t *testing.T) {
	plexDir := t.TempDir()
	cacheDir := t.TempDir()
	st := newTestStore(t, plexDir, cacheDir, []int{240})
	st.Update(snapshotWith(movieItem("m1", "media://vuelve.jpg")))
	for i, wantChanged := range []bool{true, false} {
		_, changed, err := st.Pregenerate(context.Background())
		if err != nil || changed != wantChanged {
			t.Fatalf("pasada %d sin fichero: changed=%v err=%v, esperado %v", i, changed, err, wantChanged)
		}
	}

	writeImageFile(t, mediaLocalPath(plexDir, "vuelve.jpg"), solidImage(40, 60, 200, 10, 10), "jpeg")
	_, changed, err := st.Pregenerate(context.Background())
	if err != nil || !changed {
		t.Fatalf("con el fichero de vuelta: changed=%v err=%v", changed, err)
	}
	if st.Key("m1") == "" {
		t.Fatal("la portada recuperada debe volver a ofrecerse a la web")
	}
	if got := readMissingIndex(t, cacheDir); len(got) != 0 {
		t.Fatalf("la marca debía borrarse; índice=%v", got)
	}
}

func TestKeyKeepsCachedThumbWhenTheSourceDisappears(t *testing.T) {
	plexDir := t.TempDir()
	st := newTestStore(t, plexDir, t.TempDir(), []int{240, 480})
	path := mediaLocalPath(plexDir, "m1.jpg")
	writeImageFile(t, path, solidImage(40, 60, 200, 10, 10), "jpeg")
	st.Update(snapshotWith(movieItem("m1", "media://m1.jpg")))
	if _, _, err := st.Pregenerate(context.Background()); err != nil {
		t.Fatalf("Pregenerate: %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	key := st.Key("m1")
	if rec := getImage(st.Handler(), "/img/480/"+key+".jpg", nil); rec.Code != 404 {
		t.Fatalf("ancho sin caché ni origen: código=%d, esperado 404", rec.Code)
	}
	if !st.isMissing(key) || st.Key("m1") != key {
		t.Fatal("la miniatura en caché debe seguir ofreciéndose aunque falte el origen")
	}
}
