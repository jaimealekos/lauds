package images

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lauds/common/model"
)

func TestPregenerateAndColorsIndex(t *testing.T) {
	plexDir := t.TempDir()
	cacheDir := t.TempDir()
	items := make([]model.Item, 0, 5)
	for i := 0; i < 4; i++ {
		name := fmt.Sprintf("p%d.png", i)
		writeImageFile(t, mediaLocalPath(plexDir, name), solidImage(120, 180, uint8(40*i), 80, 160), "png")
		items = append(items, movieItem(fmt.Sprintf("m%d", i), "media://"+name))
	}
	items = append(items, movieItem("rota", "media://missing.png"))
	snap := snapshotWith(items...)

	st := newTestStore(t, plexDir, cacheDir, []int{240, 480})
	st.Update(snap)
	validKeys := make([]string, 0, 4)
	for i := 0; i < 4; i++ {
		key := st.Key(fmt.Sprintf("m%d", i))
		if key == "" {
			t.Fatalf("m%d sin clave", i)
		}
		validKeys = append(validKeys, key)
	}
	brokenKey := st.Key("rota")
	if brokenKey == "" {
		t.Fatal("la clave rota debe seguir devolviéndose")
	}

	newColors, _, err := st.Pregenerate(context.Background())
	if err != nil {
		t.Fatalf("Pregenerate: %v", err)
	}
	if newColors != 4 {
		t.Fatalf("newColors=%d, esperado 4", newColors)
	}
	if got := countJPGs(t, filepath.Join(cacheDir, "240")); got != 4 {
		t.Fatalf("miniaturas del primer ancho=%d, esperado 4", got)
	}
	if _, err := os.Stat(filepath.Join(cacheDir, "480")); !os.IsNotExist(err) {
		t.Fatalf("Pregenerate no debe generar el segundo ancho: %v", err)
	}

	colorsPath := filepath.Join(cacheDir, "colores.json")
	beforeData, err := os.ReadFile(colorsPath)
	if err != nil {
		t.Fatalf("no se escribió colores.json: %v", err)
	}
	var colors map[string]string
	if err := json.Unmarshal(beforeData, &colors); err != nil {
		t.Fatalf("colores.json inválido: %v", err)
	}
	if len(colors) != 4 {
		t.Fatalf("colores.json tiene %d entradas, esperado 4", len(colors))
	}
	for _, key := range validKeys {
		value, ok := colors[key]
		if !ok {
			t.Fatalf("colores.json no contiene %s", key)
		}
		if len(value) != 7 || !strings.HasPrefix(value, "#") {
			t.Fatalf("color inválido para %s: %q", key, value)
		}
		if got := st.Color(key); got != value {
			t.Fatalf("Color(%s)=%q, colores.json dice %q", key, got, value)
		}
	}
	beforeStat, err := os.Stat(colorsPath)
	if err != nil {
		t.Fatal(err)
	}
	beforeThumbs := make(map[string]time.Time, len(validKeys))
	for _, key := range validKeys {
		path := filepath.Join(cacheDir, "240", key[:2], key+".jpg")
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("no se pudo consultar la miniatura %s: %v", path, err)
		}
		beforeThumbs[path] = info.ModTime()
	}

	time.Sleep(20 * time.Millisecond)
	newColors, _, err = st.Pregenerate(context.Background())
	if err != nil {
		t.Fatalf("segunda Pregenerate: %v", err)
	}
	if newColors != 0 {
		t.Fatalf("segunda Pregenerate newColors=%d, esperado 0", newColors)
	}
	afterData, err := os.ReadFile(colorsPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(afterData) != string(beforeData) {
		t.Fatalf("la segunda Pregenerate reescribió colores.json")
	}
	afterStat, err := os.Stat(colorsPath)
	if err != nil {
		t.Fatal(err)
	}
	if !afterStat.ModTime().Equal(beforeStat.ModTime()) {
		t.Fatalf("la segunda Pregenerate reescribió colores.json: mtime %v -> %v", beforeStat.ModTime(), afterStat.ModTime())
	}
	for path, before := range beforeThumbs {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("no se pudo consultar la miniatura %s tras la segunda pasada: %v", path, err)
		}
		if !info.ModTime().Equal(before) {
			t.Fatalf("la segunda Pregenerate reescribió la miniatura %s: mtime %v -> %v", path, before, info.ModTime())
		}
	}

	reloaded := newTestStore(t, plexDir, cacheDir, []int{240, 480})
	reloaded.Update(snap)
	for _, key := range validKeys {
		if got := reloaded.Color(key); got != colors[key] {
			t.Fatalf("New no cargó el color de %s: %q, esperado %q", key, got, colors[key])
		}
	}
}

func countJPGs(t *testing.T, root string) int {
	t.Helper()
	count := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(d.Name(), ".jpg") {
			count++
		}
		return nil
	})
	if err != nil {
		t.Fatalf("contando miniaturas en %s: %v", root, err)
	}
	return count
}

// cancelAfterChecks devuelve nil durante las primeras n comprobaciones de Err y
// context.Canceled después.
type cancelAfterChecks struct {
	n     int
	count int
}

func (c *cancelAfterChecks) Deadline() (time.Time, bool) { return time.Time{}, false }
func (c *cancelAfterChecks) Done() <-chan struct{}       { return nil }
func (c *cancelAfterChecks) Err() error {
	c.count++
	if c.count > c.n {
		return context.Canceled
	}
	return nil
}
func (c *cancelAfterChecks) Value(any) any { return nil }

func TestPregenerateCancellationBetweenImages(t *testing.T) {
	plexDir := t.TempDir()
	cacheDir := t.TempDir()
	items := make([]model.Item, 0, 3)
	for i := 0; i < 3; i++ {
		name := fmt.Sprintf("c%d.png", i)
		writeImageFile(t, mediaLocalPath(plexDir, name), solidImage(80, 80, 100, uint8(50*i), 20), "png")
		items = append(items, movieItem(fmt.Sprintf("m%d", i), "media://"+name))
	}
	st := newTestStore(t, plexDir, cacheDir, []int{240, 480})
	st.Update(snapshotWith(items...))
	keys := []string{st.Key("m0"), st.Key("m1"), st.Key("m2")}

	ctx := &cancelAfterChecks{n: 1}
	newColors, _, err := st.Pregenerate(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Pregenerate con contexto cancelado devolvió err=%v, esperado context.Canceled", err)
	}
	if newColors != 1 {
		t.Fatalf("newColors=%d tras cancelar después de la primera, esperado 1", newColors)
	}
	firstThumb := filepath.Join(cacheDir, "240", keys[0][:2], keys[0]+".jpg")
	if _, err := os.Stat(firstThumb); err != nil {
		t.Fatalf("la primera miniatura no quedó hecha: %v", err)
	}
	for _, key := range keys[1:] {
		path := filepath.Join(cacheDir, "240", key[:2], key+".jpg")
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("no debería existir la miniatura posterior %s (err=%v)", path, err)
		}
	}
}

func TestNewLoadsBrokenColorsIndex(t *testing.T) {
	plexDir := t.TempDir()
	cacheDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(cacheDir, "colores.json"), []byte("{roto"), 0o644); err != nil {
		t.Fatal(err)
	}
	var logBuf bytes.Buffer
	st, err := New(Options{
		PlexDataDir: plexDir,
		CacheDir:    cacheDir,
		Widths:      []int{240},
		Logger:      log.New(&logBuf, "", 0),
	})
	if err != nil {
		t.Fatalf("New con colores.json roto no debe fallar: %v", err)
	}
	if got := st.Color("cualquiera"); got != "" {
		t.Fatalf("con índice roto se empieza vacío; Color=%q", got)
	}
	if !strings.Contains(logBuf.String(), "corrupto") {
		t.Fatalf("no se registró el índice roto: %q", logBuf.String())
	}
}

func TestPregenerateRecalculatesColorsFromExistingThumbs(t *testing.T) {
	plexDir := t.TempDir()
	cacheDir := t.TempDir()
	items := make([]model.Item, 0, 2)
	for i := 0; i < 2; i++ {
		name := fmt.Sprintf("r%d.png", i)
		writeImageFile(t, mediaLocalPath(plexDir, name), solidImage(90, 120, uint8(10+20*i), 60, 200), "png")
		items = append(items, movieItem(fmt.Sprintf("m%d", i), "media://"+name))
	}
	snap := snapshotWith(items...)
	st := newTestStore(t, plexDir, cacheDir, []int{240})
	st.Update(snap)
	if newColors, _, err := st.Pregenerate(context.Background()); err != nil || newColors != 2 {
		t.Fatalf("primera Pregenerate: newColors=%d err=%v", newColors, err)
	}
	keys := []string{st.Key("m0"), st.Key("m1")}
	wantColors := map[string]string{}
	thumbTimes := map[string]time.Time{}
	for _, key := range keys {
		wantColors[key] = st.Color(key)
		path := filepath.Join(cacheDir, "240", key[:2], key+".jpg")
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		thumbTimes[path] = info.ModTime()
	}
	if err := os.Remove(filepath.Join(cacheDir, "colores.json")); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := os.Remove(mediaLocalPath(plexDir, fmt.Sprintf("r%d.png", i))); err != nil {
			t.Fatal(err)
		}
	}

	st2 := newTestStore(t, plexDir, cacheDir, []int{240})
	st2.Update(snap)
	reads := 0
	st2.onReadSource = func(string) { reads++ }
	newColors, _, err := st2.Pregenerate(context.Background())
	if err != nil {
		t.Fatalf("Pregenerate tras perder colores.json: %v", err)
	}
	if newColors != 2 {
		t.Fatalf("newColors=%d al recalcular desde miniaturas, esperado 2", newColors)
	}
	if reads != 0 {
		t.Fatalf("se leyó el original %d veces; debía recalcularse desde la miniatura", reads)
	}
	for _, key := range keys {
		path := filepath.Join(cacheDir, "240", key[:2], key+".jpg")
		if got, want := st2.Color(key), meanHexFromImageFile(t, path); got != want {
			t.Fatalf("color recalculado de %s=%q, esperado leyendo la miniatura %q (original %q)", key, got, want, wantColors[key])
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if !info.ModTime().Equal(thumbTimes[path]) {
			t.Fatalf("se regeneró la miniatura %s al recalcular el color", path)
		}
	}
}

func TestPregenerateLogsAtMost20Failures(t *testing.T) {
	plexDir := t.TempDir()
	cacheDir := t.TempDir()
	const total = 25
	items := make([]model.Item, 0, total)
	for i := 0; i < total; i++ {
		rest := fmt.Sprintf("rota-%d.jpg", i)
		path := mediaLocalPath(plexDir, rest)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("no es una imagen"), 0o644); err != nil {
			t.Fatal(err)
		}
		items = append(items, movieItem(fmt.Sprintf("m%d", i), "media://"+rest))
	}
	var logBuf bytes.Buffer
	st, err := New(Options{
		PlexDataDir: plexDir,
		CacheDir:    cacheDir,
		Widths:      []int{240},
		Logger:      log.New(&logBuf, "", 0),
	})
	if err != nil {
		t.Fatal(err)
	}
	st.Update(snapshotWith(items...))
	newColors, _, err := st.Pregenerate(context.Background())
	if err != nil {
		t.Fatalf("Pregenerate: %v", err)
	}
	if newColors != 0 {
		t.Fatalf("newColors=%d, esperado 0", newColors)
	}
	out := logBuf.String()
	lines := strings.Count(out, "\n")
	if lines != maxPregenFailureLines+1 {
		t.Fatalf("líneas de log=%d, esperado %d (20 fallos + total); log=\n%s", lines, maxPregenFailureLines+1, out)
	}
	if !strings.Contains(out, fmt.Sprintf("%d imágenes fallidas", total)) {
		t.Fatalf("falta la línea resumen con el total: %q", out)
	}
}

func TestPregenerateOrder(t *testing.T) {
	plexDir := t.TempDir()
	cacheDir := t.TempDir()
	makeItem := func(id string, kind model.ItemKind) model.Item {
		name := id + ".png"
		writeImageFile(t, mediaLocalPath(plexDir, name), solidImage(50, 70, 80, 90, 100), "png")
		return model.Item{ID: id, Kind: kind, Images: model.Images{Poster: "media://" + name}}
	}
	items := []model.Item{
		makeItem("track", model.KindTrack),
		makeItem("episode", model.KindEpisode),
		makeItem("season", model.KindSeason),
		makeItem("extra", model.KindExtra),
		makeItem("album", model.KindAlbum),
		makeItem("artist", model.KindArtist),
		makeItem("video", model.KindVideo),
		makeItem("show", model.KindShow),
		makeItem("movie", model.KindMovie),
	}
	st := newTestStore(t, plexDir, cacheDir, []int{240})
	st.Update(snapshotWith(items...))
	var generated []string
	st.onGenerate = func(key string) { generated = append(generated, key) }
	newColors, _, err := st.Pregenerate(context.Background())
	if err != nil {
		t.Fatalf("Pregenerate: %v", err)
	}
	if newColors != len(items) {
		t.Fatalf("newColors=%d, esperado %d", newColors, len(items))
	}
	expectedIDs := []string{"album", "artist", "video", "show", "movie", "season", "episode", "track", "extra"}
	if len(generated) != len(expectedIDs) {
		t.Fatalf("generaciones=%d, esperado %d", len(generated), len(expectedIDs))
	}
	for i, id := range expectedIDs {
		if want := st.Key(id); generated[i] != want {
			t.Fatalf("posición %d: generada clave de %q, esperada la de %s (%q)", i, generated[i], id, want)
		}
	}
}

// Al terminar una pregeneración completa se borran las miniaturas, orígenes y
// colores de claves que ya no están en la snapshot actual.
func TestPregeneratePrunesUnusedKeys(t *testing.T) {
	plexDir := t.TempDir()
	cacheDir := t.TempDir()
	writeImageFile(t, mediaLocalPath(plexDir, "actual.png"), solidImage(100, 150, 10, 20, 30), "png")

	orphan := "0123456789abcdef0123"
	orphanThumb240 := filepath.Join(cacheDir, "240", orphan[:2], orphan+".jpg")
	orphanThumb480 := filepath.Join(cacheDir, "480", orphan[:2], orphan+".jpg")
	orphanOrigin := filepath.Join(cacheDir, "origen", orphan[:2], orphan)
	for _, path := range []string{orphanThumb240, orphanThumb480, orphanOrigin} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("huérfano"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(cacheDir, "colores.json"),
		[]byte(`{"`+orphan+`":"#112233"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	st := newTestStore(t, plexDir, cacheDir, []int{240, 480})
	if got := st.Color(orphan); got != "#112233" {
		t.Fatalf("color inicial de la clave huérfana=%q", got)
	}
	st.Update(snapshotWith(movieItem("m1", "media://actual.png")))
	newColors, _, err := st.Pregenerate(context.Background())
	if err != nil {
		t.Fatalf("Pregenerate: %v", err)
	}
	if newColors != 1 {
		t.Fatalf("newColors=%d, esperado 1", newColors)
	}
	for _, path := range []string{orphanThumb240, orphanThumb480, orphanOrigin} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("el fichero huérfano %s no se borró (err=%v)", path, err)
		}
	}
	if got := st.Color(orphan); got != "" {
		t.Errorf("el color de la clave huérfana sigue en el índice: %q", got)
	}
	key := st.Key("m1")
	if _, err := os.Stat(st.thumbPath(240, key)); err != nil {
		t.Errorf("se borró la miniatura actual: %v", err)
	}
	if got := st.Color(key); got == "" {
		t.Error("se borró el color de la clave actual")
	}
	var colors map[string]string
	data, err := os.ReadFile(filepath.Join(cacheDir, "colores.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &colors); err != nil {
		t.Fatal(err)
	}
	if _, ok := colors[orphan]; ok {
		t.Errorf("colores.json conserva la clave huérfana: %v", colors)
	}

	// Con una snapshot vacía no se poda nada.
	otro := "fedcba9876543210fedc"
	otroPath := filepath.Join(cacheDir, "240", otro[:2], otro+".jpg")
	if err := os.MkdirAll(filepath.Dir(otroPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(otroPath, []byte("huérfano"), 0o644); err != nil {
		t.Fatal(err)
	}
	st.Update(snapshotWith())
	if _, _, err := st.Pregenerate(context.Background()); err != nil {
		t.Fatalf("Pregenerate con snapshot vacía: %v", err)
	}
	if _, err := os.Stat(otroPath); err != nil {
		t.Errorf("con snapshot vacía no debía borrarse %s: %v", otroPath, err)
	}
}
