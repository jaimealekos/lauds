package images

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNewValidatesOptions(t *testing.T) {
	plexDir := t.TempDir()
	cacheDir := t.TempDir()

	if _, err := New(Options{CacheDir: cacheDir, Widths: []int{240}}); err == nil || !strings.Contains(err.Error(), "PlexDataDir") {
		t.Fatalf("PlexDataDir vacío: err=%v", err)
	}
	if _, err := New(Options{PlexDataDir: plexDir, Widths: []int{240}}); err == nil || !strings.Contains(err.Error(), "CacheDir") {
		t.Fatalf("CacheDir vacío: err=%v", err)
	}
	if _, err := New(Options{PlexDataDir: plexDir, CacheDir: cacheDir}); err == nil || !strings.Contains(err.Error(), "Widths") {
		t.Fatalf("Widths vacío: err=%v", err)
	}
	for _, w := range []int{15, 2049} {
		_, err := New(Options{PlexDataDir: plexDir, CacheDir: cacheDir, Widths: []int{w}})
		if err == nil || !strings.Contains(err.Error(), "Widths") || !strings.Contains(err.Error(), "Rango") && !strings.Contains(err.Error(), "rango") && !strings.Contains(err.Error(), "2049") && !strings.Contains(err.Error(), "15") {
			t.Fatalf("Widths fuera de rango %d: err=%v", w, err)
		}
	}
	blocker := filepath.Join(t.TempDir(), "fichero")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	badCache := filepath.Join(blocker, "cache")
	_, err := New(Options{PlexDataDir: plexDir, CacheDir: badCache, Widths: []int{240}})
	if err == nil || !strings.Contains(err.Error(), "CacheDir") || !strings.Contains(err.Error(), badCache) {
		t.Fatalf("CacheDir no creable: err=%v", err)
	}
}

func TestRunOnceRecoversPanicAndCleansUp(t *testing.T) {
	st := newTestStore(t, t.TempDir(), t.TempDir(), []int{240})
	calls := map[string]*generationCall{}
	err := st.runOnce(calls, "clave/240", func() error {
		panic("boom")
	})
	if err == nil || !strings.Contains(err.Error(), "pánico") {
		t.Fatalf("err=%v, esperado error de pánico", err)
	}
	if len(calls) != 0 {
		t.Fatalf("la entrada del mapa no se borró: %v", calls)
	}
	called := false
	if err := st.runOnce(calls, "clave/240", func() error {
		called = true
		return nil
	}); err != nil {
		t.Fatalf("llamada posterior: %v", err)
	}
	if !called {
		t.Fatal("la llamada posterior no se ejecutó")
	}
}
