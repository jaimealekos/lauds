package sync

import (
	"fmt"
	"io"
	"log"
	"testing"
	"time"

	"lauds/common/model"
	"lauds/common/syncpack"
)

// Un suscriptor que no lee nunca no puede frenar Rebuild ni a los demás:
// su canal guarda solo la última versión.
func TestRebuildNoSeBloqueaConSuscriptorQueNoLee(t *testing.T) {
	p := New(Options{ChunkRows: 2, Logger: log.New(io.Discard, "", 0)})
	stuck := make(chan string, 1)
	reader := make(chan string, 1)
	p.mu.Lock()
	p.subscribers[stuck] = struct{}{}
	p.subscribers[reader] = struct{}{}
	p.mu.Unlock()

	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 10; i++ {
			snap := &model.Snapshot{
				Server:    model.ServerPlex,
				Libraries: []model.Library{{ID: "lib", Name: "Pelis", Kind: model.LibraryMovies}},
				Items:     []model.Item{{ID: "m", LibraryID: "lib", Kind: model.KindMovie, Title: fmt.Sprintf("Título %d", i)}},
			}
			p.Rebuild(snap, nil, nil)
		}
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Rebuild se bloqueó con un suscriptor que no lee")
	}
	want := p.Version()
	for name, ch := range map[string]chan string{"sin leer": stuck, "lector": reader} {
		select {
		case got := <-ch:
			if got != want {
				t.Errorf("suscriptor %s: versión %q, se esperaba la última %q", name, got, want)
			}
		default:
			t.Errorf("suscriptor %s: no tiene ninguna versión pendiente", name)
		}
	}
}

func TestHashOrderOfExtensionsIsAlphabetical(t *testing.T) {
	p := New(Options{ChunkRows: 2, Logger: log.New(io.Discard, "", 0)})
	snap := &model.Snapshot{
		Server:    model.ServerPlex,
		Libraries: []model.Library{{ID: "lib", Name: "Pelis", Kind: model.LibraryMovies}},
		Items:     []model.Item{{ID: "m", LibraryID: "lib", Kind: model.KindMovie, Title: "Una"}},
	}
	if !p.Rebuild(snap, nil, nil) {
		t.Fatal("Rebuild debe publicar")
	}
	ext := func(hash string) *syncpack.Extension {
		return &syncpack.Extension{
			Doc:    map[string]string{"valor": hash},
			Hashes: []string{hash},
			Chunks: map[string][]byte{},
		}
	}
	if !p.SetExtension("zeta", ext("hash-z")) {
		t.Fatal("SetExtension zeta debe publicar")
	}
	if !p.SetExtension("alfa", ext("hash-a")) {
		t.Fatal("SetExtension alfa debe publicar")
	}
	p.mu.RLock()
	cat := p.catalog
	widths := append([]int(nil), p.widths...)
	version := p.version
	p.mu.RUnlock()
	want := computeVersion(cat.libraries, cat.hashes, cat.healthHashes, cat.healthFiles, cat.healthError,
		[]string{"hash-a", "hash-z"}, widths)
	if version != want {
		t.Fatalf("versión = %q, se esperaba %q (hashes en orden alfabético de extensión)", version, want)
	}
	reverse := computeVersion(cat.libraries, cat.hashes, cat.healthHashes, cat.healthFiles, cat.healthError,
		[]string{"hash-z", "hash-a"}, widths)
	if want == reverse {
		t.Fatal("el cálculo de versión debe distinguir el orden de los hashes")
	}
}
