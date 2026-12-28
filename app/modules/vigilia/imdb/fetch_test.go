package imdb

import (
	"bytes"
	"compress/gzip"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func gzipData(t *testing.T, content []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	if _, err := gz.Write(content); err != nil {
		t.Fatalf("gzip: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("gzip close: %v", err)
	}
	return buf.Bytes()
}

func TestFetchDownloadAndNotModified(t *testing.T) {
	lastMod := time.Date(2026, 12, 18, 10, 20, 30, 0, time.UTC)
	payloads := make(map[string][]byte)
	for _, name := range Sources {
		payloads[name] = gzipData(t, []byte("cabecera\n"+name+"\n"))
	}
	var ifModified []string
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/"), ".tsv.gz")
		body, ok := payloads[name]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if ims := r.Header.Get("If-Modified-Since"); ims != "" {
			ifModified = append(ifModified, ims)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Last-Modified", lastMod.Format(http.TimeFormat))
		_, _ = w.Write(body)
	})
	srv := httptest.NewServer(handler)
	defer srv.Close()

	dir := filepath.Join(t.TempDir(), "imdb")
	d := &Downloader{BaseURL: srv.URL, Dir: dir, Client: srv.Client()}

	res, err := d.Fetch(t.Context())
	if err != nil {
		t.Fatalf("primer Fetch: %v", err)
	}
	if !res.Changed {
		t.Error("primer Fetch: Changed = false")
	}
	if !res.SourceAt.UTC().Equal(lastMod) {
		t.Errorf("primer Fetch: SourceAt = %s, quiero %s", res.SourceAt, lastMod)
	}
	for _, name := range Sources {
		path := filepath.Join(dir, name+".tsv.gz")
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("no se bajó %s: %v", name, err)
		}
		if !bytes.Equal(data, payloads[name]) {
			t.Errorf("contenido de %s no coincide", name)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if !info.ModTime().UTC().Equal(lastMod) {
			t.Errorf("fecha de %s = %s, quiero %s", name, info.ModTime().UTC(), lastMod)
		}
	}

	res, err = d.Fetch(t.Context())
	if err != nil {
		t.Fatalf("segundo Fetch: %v", err)
	}
	if res.Changed {
		t.Error("segundo Fetch: Changed = true")
	}
	if !res.SourceAt.UTC().Equal(lastMod) {
		t.Errorf("segundo Fetch: SourceAt = %s, quiero %s", res.SourceAt, lastMod)
	}
	if len(ifModified) != len(Sources) {
		t.Errorf("If-Modified-Since recibidos = %d, quiero %d", len(ifModified), len(Sources))
	}
	wantIMS := lastMod.Format(http.TimeFormat)
	for _, ims := range ifModified {
		if ims != wantIMS {
			t.Errorf("If-Modified-Since = %q, quiero %q", ims, wantIMS)
		}
	}
	for _, name := range Sources {
		info, err := os.Stat(filepath.Join(dir, name+".tsv.gz"))
		if err != nil {
			t.Fatal(err)
		}
		if !info.ModTime().UTC().Equal(lastMod) {
			t.Errorf("el 304 tocó la fecha de %s", name)
		}
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".part") {
			t.Errorf("quedó un .part: %s", e.Name())
		}
	}
}

func TestFetchStatusErrorKeepsDownloaded(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "title.crew") {
			http.Error(w, "fallo", http.StatusInternalServerError)
			return
		}
		w.Write(gzipData(t, []byte("ok\n")))
	})
	srv := httptest.NewServer(handler)
	defer srv.Close()

	dir := t.TempDir()
	d := &Downloader{BaseURL: srv.URL, Dir: dir, Client: srv.Client()}
	_, err := d.Fetch(t.Context())
	if err == nil {
		t.Fatal("se esperaba error por 500")
	}
	if !strings.Contains(err.Error(), "title.crew") || !strings.Contains(err.Error(), "500") {
		t.Errorf("error sin fichero/código: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "title.ratings.tsv.gz")); statErr != nil {
		t.Errorf("el fichero ya bajado debería quedarse: %v", statErr)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "title.crew.tsv.gz")); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("title.crew.tsv.gz no debería existir, stat = %v", statErr)
	}
}

func TestFetchInvalidLastModified(t *testing.T) {
	payload := gzipData(t, []byte("cabecera\n"))
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Last-Modified", "esto no es una fecha")
		_, _ = w.Write(payload)
	})
	srv := httptest.NewServer(handler)
	defer srv.Close()

	dir := t.TempDir()
	d := &Downloader{BaseURL: srv.URL, Dir: dir, Client: srv.Client()}
	_, err := d.Fetch(t.Context())
	if err == nil {
		t.Fatal("se esperaba error por Last-Modified inválido")
	}
	if !strings.Contains(err.Error(), "Last-Modified") {
		t.Errorf("error sin Last-Modified: %v", err)
	}
	entries, readErr := os.ReadDir(dir)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if len(entries) != 0 {
		t.Errorf("quedaron ficheros tras el error: %v", entries)
	}
}

func TestFetchMissingLastModifiedUsesNow(t *testing.T) {
	payload := gzipData(t, []byte("cabecera\n"))
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	})
	srv := httptest.NewServer(handler)
	defer srv.Close()

	dir := t.TempDir()
	d := &Downloader{BaseURL: srv.URL, Dir: dir, Client: srv.Client()}
	before := time.Now().Add(-time.Minute)
	res, err := d.Fetch(t.Context())
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if !res.Changed {
		t.Error("Changed = false")
	}
	after := time.Now().Add(time.Minute)
	if res.SourceAt.Before(before) || res.SourceAt.After(after) {
		t.Errorf("SourceAt = %s, fuera del intervalo esperado", res.SourceAt)
	}
}

func TestFetchPartWriteErrorIsNotGzip(t *testing.T) {
	if _, err := os.Stat("/dev/full"); err != nil {
		t.Skip("/dev/full no disponible")
	}
	payload := gzipData(t, []byte("cabecera\n"))
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	})
	srv := httptest.NewServer(handler)
	defer srv.Close()

	dir := t.TempDir()
	dest := filepath.Join(dir, Sources[0]+".tsv.gz")
	partPath := dest + ".part"
	if err := os.Symlink("/dev/full", partPath); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	d := &Downloader{BaseURL: srv.URL, Dir: dir, Client: srv.Client()}
	_, err := d.Fetch(t.Context())
	if err == nil {
		t.Fatal("se esperaba error de escritura")
	}
	msg := err.Error()
	lower := strings.ToLower(msg)
	if strings.Contains(lower, "gzip incompleto") || strings.Contains(lower, "gzip inválido") {
		t.Errorf("el error de escritura se confundió con gzip: %v", err)
	}
	if !strings.Contains(msg, "escribir") {
		t.Errorf("el error debería decir que no se pudo escribir: %v", err)
	}
	if _, statErr := os.Lstat(partPath); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("el .part debería haberse borrado: %v", statErr)
	}
	if _, statErr := os.Stat(dest); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("el destino no debería existir: %v", statErr)
	}
}

func TestFetchTruncatedGzipRemovesPart(t *testing.T) {
	full := gzipData(t, []byte("títulos y más cosas\n"))
	truncated := full[:len(full)-4]
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(truncated)
	})
	srv := httptest.NewServer(handler)
	defer srv.Close()

	dir := t.TempDir()
	d := &Downloader{BaseURL: srv.URL, Dir: dir, Client: srv.Client()}
	_, err := d.Fetch(t.Context())
	if err == nil {
		t.Fatal("se esperaba error por gzip cortado")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "gzip") {
		t.Errorf("el error debería decir gzip: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		t.Errorf("quedó un fichero tras el gzip cortado: %s", e.Name())
	}
}
