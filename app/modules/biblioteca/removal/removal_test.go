package removal

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"lauds/common/model"
	"lauds/modules/biblioteca/health"
)

func writeFile(t *testing.T, path string, size int) int64 {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll %s: %v", path, err)
	}
	data := bytes.Repeat([]byte("x"), size)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("WriteFile %s: %v", path, err)
	}
	return int64(size)
}

func newTestRemover(t *testing.T) *Remover {
	t.Helper()
	opts := Options{LogPath: filepath.Join(t.TempDir(), "registro", "borrados.jsonl")}
	rem, err := New(opts)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return rem
}

func pairData(root, goodPath, badPath string, goodSize, badSize int64) (*model.Snapshot, *health.Report) {
	gs, bs := goodSize, badSize
	snap := &model.Snapshot{
		Libraries: []model.Library{{
			ID:    "lib",
			Kind:  model.LibraryMovies,
			Paths: []string{root},
		}},
		Items: []model.Item{
			{
				ID:        "item-good",
				LibraryID: "lib",
				Kind:      model.KindMovie,
				Title:     "Copia buena",
				Media: []model.MediaVersion{{
					ID:    "m-good",
					Parts: []model.MediaPart{{Path: goodPath, SizeBytes: &gs}},
				}},
			},
			{
				ID:        "item-bad",
				LibraryID: "lib",
				Kind:      model.KindMovie,
				Title:     "Copia mala",
				Media: []model.MediaVersion{{
					ID:    "m-bad",
					Parts: []model.MediaPart{{Path: badPath, SizeBytes: &bs}},
				}},
			},
		},
	}
	rep := &health.Report{
		Findings: []health.Finding{{
			Check: health.CheckDuplicate,
			Group: &health.Group{
				ID: "imdb:tt0000001",
				Versions: []health.Version{
					{ItemID: "item-good", MediaID: "m-good", Paths: []string{goodPath}},
					{ItemID: "item-bad", MediaID: "m-bad", Paths: []string{badPath}},
				},
				Keep: "m-good",
			},
		}},
	}
	return snap, rep
}

type pairFixture struct {
	root, goodPath, badPath string
	goodSize, badSize       int64
	snap                    *model.Snapshot
	rep                     *health.Report
	rem                     *Remover
}

func newPair(t *testing.T) pairFixture {
	t.Helper()
	root := filepath.Join(t.TempDir(), "media")
	goodPath := filepath.Join(root, "buena", "peli.mkv")
	badPath := filepath.Join(root, "mala", "peli.mkv")
	goodSize := writeFile(t, goodPath, 30)
	badSize := writeFile(t, badPath, 10)
	snap, rep := pairData(root, goodPath, badPath, goodSize, badSize)
	return pairFixture{
		root: root, goodPath: goodPath, badPath: badPath,
		goodSize: goodSize, badSize: badSize,
		snap: snap, rep: rep, rem: newTestRemover(t),
	}
}

func (f pairFixture) badRequest() Request {
	return Request{
		GroupID: "imdb:tt0000001",
		MediaID: "m-bad",
		Paths:   []string{f.badPath},
	}
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// Criterio 1: borrar la peor copia de dos películas.
func TestDeleteBorraLaPeorCopia(t *testing.T) {
	f := newPair(t)
	entries, err := f.rem.Delete(f.snap, f.rep, f.badRequest())
	if err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if exists(f.badPath) {
		t.Errorf("la copia borrada sigue existiendo")
	}
	if !exists(f.goodPath) {
		t.Errorf("la copia buena desapareció")
	}
	if len(entries) != 1 {
		t.Fatalf("entradas devueltas = %d, quiero 1", len(entries))
	}
	e := entries[0]
	if e.Result != "borrado" || e.Title != "Copia mala" || e.Path != f.badPath || e.SizeBytes != f.badSize {
		t.Errorf("entrada inesperada: %+v", e)
	}
	if e.GroupID != "imdb:tt0000001" || e.MediaID != "m-bad" || e.ItemID != "item-bad" {
		t.Errorf("identificadores inesperados: %+v", e)
	}
	paths, err := f.rem.Deleted()
	if err != nil {
		t.Fatalf("Deleted: %v", err)
	}
	if len(paths) != 1 || paths[0] != f.badPath {
		t.Errorf("Deleted = %v, quiero [%s]", paths, f.badPath)
	}
}

func twoPartFixture(t *testing.T) (root, goodPath, p1, p2 string, snap *model.Snapshot, rep *health.Report, rem *Remover) {
	t.Helper()
	root = filepath.Join(t.TempDir(), "media")
	goodPath = filepath.Join(root, "buena", "peli.mkv")
	p1 = filepath.Join(root, "mala", "parte1.mkv")
	p2 = filepath.Join(root, "mala", "parte2.mkv")
	goodSize := writeFile(t, goodPath, 40)
	s1 := writeFile(t, p1, 10)
	s2 := writeFile(t, p2, 12)
	snap = &model.Snapshot{
		Libraries: []model.Library{{ID: "lib", Kind: model.LibraryMovies, Paths: []string{root}}},
		Items: []model.Item{
			{
				ID: "item-good", LibraryID: "lib", Kind: model.KindMovie, Title: "Copia buena",
				Media: []model.MediaVersion{{
					ID:    "m-good",
					Parts: []model.MediaPart{{Path: goodPath, SizeBytes: &goodSize}},
				}},
			},
			{
				ID: "item-bad", LibraryID: "lib", Kind: model.KindMovie, Title: "Copia en dos partes",
				Media: []model.MediaVersion{{
					ID: "m-bad",
					Parts: []model.MediaPart{
						{Path: p1, SizeBytes: &s1},
						{Path: p2, SizeBytes: &s2},
					},
				}},
			},
		},
	}
	rep = &health.Report{
		Findings: []health.Finding{{
			Check: health.CheckDuplicate,
			Group: &health.Group{
				ID: "imdb:tt0000002",
				Versions: []health.Version{
					{ItemID: "item-good", MediaID: "m-good", Paths: []string{goodPath}},
					{ItemID: "item-bad", MediaID: "m-bad", Paths: []string{p1, p2}},
				},
				Keep: "m-good",
			},
		}},
	}
	rem = newTestRemover(t)
	return
}

// Criterio 2: película con dos partes en la versión que se borra.
func TestDeleteBorraDosPartes(t *testing.T) {
	_, goodPath, p1, p2, snap, rep, rem := twoPartFixture(t)
	sub := p1[:len(p1)-len(filepath.Ext(p1))] + ".srt"
	writeFile(t, sub, 5)

	entries, err := rem.Delete(snap, rep, Request{
		GroupID: "imdb:tt0000002",
		MediaID: "m-bad",
		Paths:   []string{p1, p2},
	})
	if err != nil {
		t.Fatalf("Delete: %v", err)
	}
	for _, p := range []string{p1, p2} {
		if exists(p) {
			t.Errorf("%s sigue existiendo", p)
		}
	}
	if !exists(goodPath) {
		t.Errorf("la copia buena desapareció")
	}
	if !exists(sub) {
		t.Errorf("el subtítulo externo no se debía tocar")
	}
	if len(entries) != 2 {
		t.Fatalf("entradas = %d, quiero 2", len(entries))
	}
	paths, err := rem.Deleted()
	if err != nil {
		t.Fatalf("Deleted: %v", err)
	}
	if len(paths) != 2 || paths[0] != p1 || paths[1] != p2 {
		t.Errorf("Deleted = %v", paths)
	}
}

// Tras un registro con la última línea cortada, la siguiente entrada no se pega
// a la línea rota.
func TestRegistroTrasLineaCortada(t *testing.T) {
	f := newPair(t)
	vieja := Entry{Path: "/viejo", Result: "error: viejo"}
	linea, _ := json.Marshal(vieja)
	content := string(linea) + "\n" + `{"time":"2026-`
	if err := os.WriteFile(f.rem.logPath, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if _, err := f.rem.Delete(f.snap, f.rep, f.badRequest()); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	paths, err := f.rem.Deleted()
	if err != nil {
		t.Fatalf("Deleted: %v", err)
	}
	if len(paths) != 1 || paths[0] != f.badPath {
		t.Errorf("Deleted = %v, quiero [%s]", paths, f.badPath)
	}
}

// Otra versión completa que comparte un fichero con la que se borra no cuenta
// como copia que queda.
func TestDeleteRejectedSiComparteFichero(t *testing.T) {
	root := filepath.Join(t.TempDir(), "media")
	shared := filepath.Join(root, "peli.mkv")
	size := writeFile(t, shared, 10)
	alias := filepath.Join(root, "alias.mkv")
	if err := os.Symlink(shared, alias); err != nil {
		t.Fatalf("Symlink: %v", err)
	}
	snap := &model.Snapshot{
		Libraries: []model.Library{{ID: "lib", Kind: model.LibraryMovies, Paths: []string{root}}},
		Items: []model.Item{
			{
				ID: "item-good", LibraryID: "lib", Kind: model.KindMovie, Title: "Copia buena",
				Media: []model.MediaVersion{{
					ID:    "m-good",
					Parts: []model.MediaPart{{Path: alias, SizeBytes: &size}},
				}},
			},
			{
				ID: "item-bad", LibraryID: "lib", Kind: model.KindMovie, Title: "Copia mala",
				Media: []model.MediaVersion{{
					ID:    "m-bad",
					Parts: []model.MediaPart{{Path: shared, SizeBytes: &size}},
				}},
			},
		},
	}
	rep := &health.Report{
		Findings: []health.Finding{{
			Check: health.CheckDuplicate,
			Group: &health.Group{
				ID: "imdb:tt0000003",
				Versions: []health.Version{
					{ItemID: "item-good", MediaID: "m-good", Paths: []string{alias}},
					{ItemID: "item-bad", MediaID: "m-bad", Paths: []string{shared}},
				},
				Keep: "m-good",
			},
		}},
	}
	rem := newTestRemover(t)
	_, err := rem.Delete(snap, rep, Request{
		GroupID: "imdb:tt0000003", MediaID: "m-bad", Paths: []string{shared},
	})
	if !errors.Is(err, ErrRejected) {
		t.Fatalf("error = %v, quiero ErrRejected", err)
	}
	if !exists(shared) || !exists(alias) {
		t.Errorf("se borró algo compartido")
	}
}

// Un enlace duro del mismo fichero tampoco cuenta como otra copia.
func TestDeleteRejectedSiComparteFicheroEnlaceDuro(t *testing.T) {
	root := filepath.Join(t.TempDir(), "media")
	shared := filepath.Join(root, "peli.mkv")
	size := writeFile(t, shared, 10)
	alias := filepath.Join(root, "alias.mkv")
	if err := os.Link(shared, alias); err != nil {
		t.Fatalf("Link: %v", err)
	}
	snap := &model.Snapshot{
		Libraries: []model.Library{{ID: "lib", Kind: model.LibraryMovies, Paths: []string{root}}},
		Items: []model.Item{
			{
				ID: "item-good", LibraryID: "lib", Kind: model.KindMovie, Title: "Copia buena",
				Media: []model.MediaVersion{{
					ID:    "m-good",
					Parts: []model.MediaPart{{Path: alias, SizeBytes: &size}},
				}},
			},
			{
				ID: "item-bad", LibraryID: "lib", Kind: model.KindMovie, Title: "Copia mala",
				Media: []model.MediaVersion{{
					ID:    "m-bad",
					Parts: []model.MediaPart{{Path: shared, SizeBytes: &size}},
				}},
			},
		},
	}
	rep := &health.Report{
		Findings: []health.Finding{{
			Check: health.CheckDuplicate,
			Group: &health.Group{
				ID: "imdb:tt0000004",
				Versions: []health.Version{
					{ItemID: "item-good", MediaID: "m-good", Paths: []string{alias}},
					{ItemID: "item-bad", MediaID: "m-bad", Paths: []string{shared}},
				},
				Keep: "m-good",
			},
		}},
	}
	rem := newTestRemover(t)
	_, err := rem.Delete(snap, rep, Request{
		GroupID: "imdb:tt0000004", MediaID: "m-bad", Paths: []string{shared},
	})
	if !errors.Is(err, ErrRejected) {
		t.Fatalf("error = %v, quiero ErrRejected", err)
	}
	if !exists(shared) || !exists(alias) {
		t.Errorf("se borró algo compartido")
	}
}

// Si se recrea el fichero en la misma ruta, Deleted deja de devolverla.
func TestDeletedNoDevuelveRutaRecreada(t *testing.T) {
	f := newPair(t)
	if _, err := f.rem.Delete(f.snap, f.rep, f.badRequest()); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	writeFile(t, f.badPath, 10)
	paths, err := f.rem.Deleted()
	if err != nil {
		t.Fatalf("Deleted: %v", err)
	}
	if len(paths) != 0 {
		t.Errorf("Deleted = %v, quiero vacío tras recrear %s", paths, f.badPath)
	}
}

// Rutas con componente .. o repetidas se rechazan.
func TestDeleteRejectedRutasInvalidas(t *testing.T) {
	t.Run("componente ..", func(t *testing.T) {
		f := newPair(t)
		req := f.badRequest()
		req.Paths = []string{f.root + string(os.PathSeparator) + "mala" +
			string(os.PathSeparator) + ".." + string(os.PathSeparator) + "mala" +
			string(os.PathSeparator) + "peli.mkv"}
		_, err := f.rem.Delete(f.snap, f.rep, req)
		if !errors.Is(err, ErrRejected) {
			t.Fatalf("error = %v, quiero ErrRejected", err)
		}
		if !exists(f.badPath) {
			t.Errorf("se borró algo")
		}
	})
	t.Run("repetida", func(t *testing.T) {
		f := newPair(t)
		req := f.badRequest()
		req.Paths = []string{f.badPath, f.badPath}
		_, err := f.rem.Delete(f.snap, f.rep, req)
		if !errors.Is(err, ErrRejected) {
			t.Fatalf("error = %v, quiero ErrRejected", err)
		}
		if !exists(f.badPath) {
			t.Errorf("se borró algo")
		}
	})
}

// Mensaje propio cuando la versión pedida ya no está completa en disco.
func TestDeleteVersionPedidaIncompleta(t *testing.T) {
	f := newPair(t)
	if err := os.Remove(f.badPath); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	_, err := f.rem.Delete(f.snap, f.rep, f.badRequest())
	if !errors.Is(err, ErrRejected) {
		t.Fatalf("error = %v, quiero ErrRejected", err)
	}
	if !strings.Contains(err.Error(), "ya no está completa") {
		t.Errorf("mensaje inesperado: %v", err)
	}
}

// Si falla el registro tras un Remove correcto, la entrada devuelta incluye el
// borrado.
func TestDeleteFalloRegistroIncluyeEntrada(t *testing.T) {
	f := newPair(t)
	logPath := filepath.Join(t.TempDir(), "registro")
	if err := os.MkdirAll(logPath, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	rem, err := New(Options{LogPath: logPath})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	entries, err := rem.Delete(f.snap, f.rep, f.badRequest())
	if err == nil {
		t.Fatal("se esperaba error al escribir el registro")
	}
	if len(entries) != 1 || entries[0].Result != "borrado" || entries[0].Path != f.badPath {
		t.Errorf("entradas devueltas = %+v", entries)
	}
	if exists(f.badPath) {
		t.Errorf("el fichero no se borró")
	}
}

// Un enlace simbólico final dentro de la biblioteca tampoco se borra.
func TestDeleteRejectedEnlaceDentroDeRaiz(t *testing.T) {
	root := filepath.Join(t.TempDir(), "media")
	good := filepath.Join(root, "buena", "peli.mkv")
	target := filepath.Join(root, "otra", "real.mkv")
	gs := writeFile(t, good, 30)
	bs := writeFile(t, target, 10)
	link := filepath.Join(root, "enlace.mkv")
	if err := os.Symlink(target, link); err != nil {
		t.Fatalf("Symlink: %v", err)
	}
	snap, rep := pairData(root, good, link, gs, bs)
	rem := newTestRemover(t)
	_, err := rem.Delete(snap, rep, Request{
		GroupID: "imdb:tt0000001", MediaID: "m-bad", Paths: []string{link},
	})
	if !errors.Is(err, ErrChanged) {
		t.Fatalf("error = %v, quiero ErrChanged", err)
	}
	if !exists(target) || !exists(link) {
		t.Errorf("se borró algo")
	}
}

// Criterio 3: la otra copia ya no está en disco.
func TestDeleteRechazaSiNoQuedaOtraCopia(t *testing.T) {
	f := newPair(t)
	if err := os.Remove(f.goodPath); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	_, err := f.rem.Delete(f.snap, f.rep, f.badRequest())
	if !errors.Is(err, ErrRejected) {
		t.Fatalf("error = %v, quiero ErrRejected", err)
	}
	if !exists(f.badPath) {
		t.Errorf("se borró la copia pese a rechazar la petición")
	}
	entries, err := f.rem.Entries(10)
	if err != nil {
		t.Fatalf("Entries: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("había entradas en el registro: %+v", entries)
	}
}

// Criterio 4: GroupID inexistente o MediaID que no está en el grupo.
func TestDeleteNotFound(t *testing.T) {
	t.Run("grupo inexistente", func(t *testing.T) {
		f := newPair(t)
		req := f.badRequest()
		req.GroupID = "imdb:noexiste"
		_, err := f.rem.Delete(f.snap, f.rep, req)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("error = %v, quiero ErrNotFound", err)
		}
		if !exists(f.badPath) {
			t.Errorf("se borró algo con un grupo inexistente")
		}
	})
	t.Run("media fuera del grupo", func(t *testing.T) {
		f := newPair(t)
		req := f.badRequest()
		req.MediaID = "m-otro"
		_, err := f.rem.Delete(f.snap, f.rep, req)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("error = %v, quiero ErrNotFound", err)
		}
		if !exists(f.badPath) {
			t.Errorf("se borró algo con una media fuera del grupo")
		}
	})
}

// Criterio 5: Paths distintos, reordenados o con una de menos.
func TestDeleteRejectedPathsNoCoinciden(t *testing.T) {
	t.Run("ruta distinta", func(t *testing.T) {
		f := newPair(t)
		req := f.badRequest()
		req.Paths = []string{filepath.Join(f.root, "otra.mkv")}
		_, err := f.rem.Delete(f.snap, f.rep, req)
		if !errors.Is(err, ErrRejected) {
			t.Fatalf("error = %v, quiero ErrRejected", err)
		}
		if !exists(f.badPath) {
			t.Errorf("se borró algo")
		}
	})
	t.Run("otra ordenación", func(t *testing.T) {
		_, _, p1, p2, snap, rep, rem := twoPartFixture(t)
		_, err := rem.Delete(snap, rep, Request{
			GroupID: "imdb:tt0000002", MediaID: "m-bad", Paths: []string{p2, p1},
		})
		if !errors.Is(err, ErrRejected) {
			t.Fatalf("error = %v, quiero ErrRejected", err)
		}
		if !exists(p1) || !exists(p2) {
			t.Errorf("se borró alguna parte")
		}
	})
	t.Run("una de menos", func(t *testing.T) {
		_, _, p1, p2, snap, rep, rem := twoPartFixture(t)
		_, err := rem.Delete(snap, rep, Request{
			GroupID: "imdb:tt0000002", MediaID: "m-bad", Paths: []string{p1},
		})
		if !errors.Is(err, ErrRejected) {
			t.Fatalf("error = %v, quiero ErrRejected", err)
		}
		if !exists(p1) || !exists(p2) {
			t.Errorf("se borró alguna parte")
		}
	})
}

// Criterio 6: ruta fuera de las raíces, con .. o con enlace simbólico.
func TestDeleteRejectedFueraDeBiblioteca(t *testing.T) {
	t.Run("fuera de raíz", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "media")
		good := filepath.Join(root, "buena", "peli.mkv")
		outside := filepath.Join(t.TempDir(), "fuera.mkv")
		gs := writeFile(t, good, 30)
		bs := writeFile(t, outside, 10)
		snap, rep := pairData(root, good, outside, gs, bs)
		rem := newTestRemover(t)
		_, err := rem.Delete(snap, rep, Request{
			GroupID: "imdb:tt0000001", MediaID: "m-bad", Paths: []string{outside},
		})
		if !errors.Is(err, ErrRejected) {
			t.Fatalf("error = %v, quiero ErrRejected", err)
		}
		if !exists(outside) || !exists(good) {
			t.Errorf("se borró algo")
		}
	})
	t.Run("con puntos suspensivos", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "media")
		good := filepath.Join(root, "buena", "peli.mkv")
		outside := filepath.Join(filepath.Dir(root), "fuera.mkv")
		gs := writeFile(t, good, 30)
		bs := writeFile(t, outside, 10)
		badRaw := root + string(os.PathSeparator) + ".." + string(os.PathSeparator) + "fuera.mkv"
		snap, rep := pairData(root, good, badRaw, gs, bs)
		rem := newTestRemover(t)
		_, err := rem.Delete(snap, rep, Request{
			GroupID: "imdb:tt0000001", MediaID: "m-bad", Paths: []string{badRaw},
		})
		if !errors.Is(err, ErrRejected) {
			t.Fatalf("error = %v, quiero ErrRejected", err)
		}
		if !exists(outside) || !exists(good) {
			t.Errorf("se borró algo")
		}
	})
	t.Run("enlace simbólico fuera", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "media")
		good := filepath.Join(root, "buena", "peli.mkv")
		outside := filepath.Join(t.TempDir(), "fuera.mkv")
		gs := writeFile(t, good, 30)
		bs := writeFile(t, outside, 10)
		link := filepath.Join(root, "enlace.mkv")
		if err := os.Symlink(outside, link); err != nil {
			t.Fatalf("Symlink: %v", err)
		}
		snap, rep := pairData(root, good, link, gs, bs)
		rem := newTestRemover(t)
		_, err := rem.Delete(snap, rep, Request{
			GroupID: "imdb:tt0000001", MediaID: "m-bad", Paths: []string{link},
		})
		if !errors.Is(err, ErrRejected) {
			t.Fatalf("error = %v, quiero ErrRejected", err)
		}
		if !exists(outside) || !exists(good) || !exists(link) {
			t.Errorf("se borró algo")
		}
	})
}

// Criterio 7: el fichero en disco tiene otro tamaño.
func TestDeleteChangedSize(t *testing.T) {
	f := newPair(t)
	writeFile(t, f.badPath, 999)
	_, err := f.rem.Delete(f.snap, f.rep, f.badRequest())
	if !errors.Is(err, ErrChanged) {
		t.Fatalf("error = %v, quiero ErrChanged", err)
	}
	if !exists(f.badPath) {
		t.Errorf("se borró el fichero cambiado")
	}
}

// Criterio 8: la ruta es una carpeta.
func TestDeleteChangedCarpeta(t *testing.T) {
	root := filepath.Join(t.TempDir(), "media")
	good := filepath.Join(root, "buena", "peli.mkv")
	dir := filepath.Join(root, "carpeta")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	gs := writeFile(t, good, 30)
	snap, rep := pairData(root, good, dir, gs, 0)
	rem := newTestRemover(t)
	_, err := rem.Delete(snap, rep, Request{
		GroupID: "imdb:tt0000001", MediaID: "m-bad", Paths: []string{dir},
	})
	if !errors.Is(err, ErrChanged) {
		t.Fatalf("error = %v, quiero ErrChanged", err)
	}
	if !exists(dir) {
		t.Errorf("la carpeta desapareció")
	}
}

// Criterio 9: fallo de os.Remove.
func TestDeleteErrorAlBorrar(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root puede borrar en una carpeta sin permiso de escritura")
	}
	root := filepath.Join(t.TempDir(), "media")
	good := filepath.Join(root, "buena", "peli.mkv")
	bad := filepath.Join(root, "bloqueada", "peli.mkv")
	gs := writeFile(t, good, 30)
	bs := writeFile(t, bad, 10)
	locked := filepath.Dir(bad)
	if err := os.Chmod(locked, 0o555); err != nil {
		t.Fatalf("Chmod: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	snap, rep := pairData(root, good, bad, gs, bs)
	rem := newTestRemover(t)

	entries, err := rem.Delete(snap, rep, Request{
		GroupID: "imdb:tt0000001", MediaID: "m-bad", Paths: []string{bad},
	})
	if err == nil {
		t.Fatal("se esperaba error de borrado")
	}
	if !strings.Contains(err.Error(), bad) {
		t.Errorf("el error no nombra la ruta: %v", err)
	}
	if len(entries) != 1 || !strings.HasPrefix(entries[0].Result, "error: ") {
		t.Errorf("entrada de error inesperada: %+v", entries)
	}
	registradas, err := rem.Entries(10)
	if err != nil {
		t.Fatalf("Entries: %v", err)
	}
	if len(registradas) != 1 || !strings.HasPrefix(registradas[0].Result, "error: ") {
		t.Errorf("registro inesperado: %+v", registradas)
	}
	if !exists(bad) {
		t.Errorf("el fichero bloqueado desapareció")
	}
}

// Criterio 10: última línea del registro cortada.
func TestRegistroUltimaLineaCortada(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "borrados.jsonl")
	e1 := Entry{Path: "/a", Result: "borrado"}
	e2 := Entry{Path: "/b", Result: "borrado"}
	line1, _ := json.Marshal(e1)
	line2, _ := json.Marshal(e2)
	content := string(line1) + "\n" + string(line2) + "\n" + `{"time":"2026-`
	if err := os.WriteFile(logPath, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	var buf bytes.Buffer
	rem, err := New(Options{LogPath: logPath, Logger: log.New(&buf, "", 0)})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	paths, err := rem.Deleted()
	if err != nil {
		t.Fatalf("Deleted: %v", err)
	}
	if len(paths) != 2 || paths[0] != "/a" || paths[1] != "/b" {
		t.Errorf("Deleted = %v", paths)
	}
	entries, err := rem.Entries(10)
	if err != nil {
		t.Fatalf("Entries: %v", err)
	}
	if len(entries) != 2 || entries[0].Path != "/b" || entries[1].Path != "/a" {
		t.Errorf("Entries = %+v", entries)
	}
	if !strings.Contains(buf.String(), "línea no válida") {
		t.Errorf("el Logger no avisó de la línea cortada: %q", buf.String())
	}
}

// Criterio 11: Entries(2) con 3 entradas.
func TestEntriesLimitUltimasPrimero(t *testing.T) {
	rem := newTestRemover(t)
	for _, p := range []string{"/1", "/2", "/3"} {
		if err := rem.appendEntry(Entry{Path: p, Result: "borrado"}); err != nil {
			t.Fatalf("appendEntry: %v", err)
		}
	}
	entries, err := rem.Entries(2)
	if err != nil {
		t.Fatalf("Entries: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("entries = %d, quiero 2", len(entries))
	}
	if entries[0].Path != "/3" || entries[1].Path != "/2" {
		t.Errorf("Entries(2) = %+v, quiero /3 y /2", entries)
	}
}

// Criterio 12: dos Delete concurrentes sobre las dos copias del grupo.
func TestDeleteConcurrente(t *testing.T) {
	f := newPair(t)
	reqs := []Request{
		f.badRequest(),
		{GroupID: "imdb:tt0000001", MediaID: "m-good", Paths: []string{f.goodPath}},
	}
	errs := make([]error, 2)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range reqs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, errs[i] = f.rem.Delete(f.snap, f.rep, reqs[i])
		}(i)
	}
	close(start)
	wg.Wait()

	okCount, rejectedCount, otherCount := 0, 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			okCount++
		case errors.Is(err, ErrRejected):
			rejectedCount++
		default:
			otherCount++
		}
	}
	if okCount != 1 || rejectedCount != 1 || otherCount != 0 {
		t.Fatalf("errores = %v; quiero uno nil y uno ErrRejected", errs)
	}
	remaining := 0
	for _, p := range []string{f.goodPath, f.badPath} {
		if exists(p) {
			remaining++
		}
	}
	if remaining != 1 {
		t.Errorf("quedan %d copias en disco, quiero 1", remaining)
	}
}

func TestNewLogPathObligatorio(t *testing.T) {
	if _, err := New(Options{}); err == nil {
		t.Fatal("New sin LogPath debería fallar")
	}
	logPath := filepath.Join(t.TempDir(), "sub", "dir", "log.jsonl")
	if _, err := New(Options{LogPath: logPath}); err != nil {
		t.Fatalf("New: %v", err)
	}
	info, err := os.Stat(filepath.Dir(logPath))
	if err != nil || !info.IsDir() {
		t.Errorf("no se creó la carpeta del registro: %v", err)
	}
}
