package export

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"lauds/common/model"
)

func testSnapshot() *model.Snapshot {
	readAt := time.Date(2026, 12, 15, 10, 30, 0, 0, time.UTC)
	added := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	year := int64(2024)
	rate := 8.5
	return &model.Snapshot{
		Server: model.ServerPlex,
		ReadAt: readAt,
		Libraries: []model.Library{
			{ID: "lib-1", Source: model.Source{Server: model.ServerPlex, NativeID: "1"}, Name: "Películas", Kind: model.LibraryMovies},
			{ID: "lib-2", Source: model.Source{Server: model.ServerPlex, NativeID: "2"}, Name: "Series", Kind: model.LibraryShows},
		},
		Items: []model.Item{
			{ID: "item-1", LibraryID: "lib-1", Kind: model.KindMovie, Title: "Uno", Year: &year, AddedAt: &added},
			{ID: "item-2", LibraryID: "lib-1", Kind: model.KindMovie, Title: "Dos"},
			{ID: "item-3", LibraryID: "lib-2", Kind: model.KindShow, Title: "Tres"},
		},
		Collections: []model.Collection{
			{ID: "col-1", LibraryID: "lib-1", Title: "Colección", ItemIDs: []string{"item-1"}},
		},
		Playlists: []model.Playlist{},
		Users: []model.User{
			{ID: "user-1", Source: model.Source{Server: model.ServerPlex, NativeID: "u1"}, Name: "Ana"},
			{ID: "user-2", Source: model.Source{Server: model.ServerPlex, NativeID: "u2"}, Name: "Luis"},
		},
		UserStates: []model.UserState{
			{UserID: "user-1", ItemID: "item-1", PlayCount: 2, Rating: &rate},
		},
		History: []model.HistoryEntry{
			{UserID: "user-1", ItemID: "item-1", Kind: model.KindMovie, Title: "Uno", ViewedAt: &added},
			{UserID: "user-2", ItemID: "item-2", Kind: model.KindMovie, Title: "Dos", ViewedAt: &added},
		},
		Report: model.Report{
			SourcePath: "/tmp/plex.db",
			Totals:     map[string]int64{"items": 3},
		},
	}
}

func TestWriteFormatoCompleto(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "export")
	s := testSnapshot()
	if err := Write(dir, s); err != nil {
		t.Fatalf("Write: %v", err)
	}

	expected := []string{
		"libraries.json", "items.jsonl", "collections.json", "playlists.json",
		"users.json", "user_states.jsonl", "history.jsonl", "report.json",
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != len(expected) {
		t.Fatalf("hay %d ficheros, se esperaban %d", len(entries), len(expected))
	}
	for _, name := range expected {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("falta %s: %v", name, err)
		}
	}

	raw, err := os.ReadFile(filepath.Join(dir, "items.jsonl"))
	if err != nil {
		t.Fatalf("leer items.jsonl: %v", err)
	}
	lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("items.jsonl tiene %d líneas, se esperaban 3", len(lines))
	}
	for i, line := range lines {
		var got model.Item
		if err := json.Unmarshal([]byte(line), &got); err != nil {
			t.Fatalf("línea %d: %v", i, err)
		}
		if !reflect.DeepEqual(got, s.Items[i]) {
			t.Errorf("línea %d no coincide:\ngot  %+v\nwant %+v", i, got, s.Items[i])
		}
	}

	playlists, err := os.ReadFile(filepath.Join(dir, "playlists.json"))
	if err != nil {
		t.Fatalf("leer playlists.json: %v", err)
	}
	if strings.TrimSpace(string(playlists)) != "[]" {
		t.Errorf("playlists.json = %q, se esperaba []", playlists)
	}

	var report struct {
		Server     model.Server `json:"server"`
		ReadAt     time.Time    `json:"read_at"`
		SourcePath string       `json:"source_path"`
	}
	rawReport, err := os.ReadFile(filepath.Join(dir, "report.json"))
	if err != nil {
		t.Fatalf("leer report.json: %v", err)
	}
	if err := json.Unmarshal(rawReport, &report); err != nil {
		t.Fatalf("report.json: %v", err)
	}
	if report.Server != s.Server || !report.ReadAt.Equal(s.ReadAt) || report.SourcePath != s.Report.SourcePath {
		t.Errorf("report.json inesperado: %+v", report)
	}

	checkIndent := func(name string) {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("leer %s: %v", name, err)
		}
		if !strings.Contains(string(data), "\n  {") && !strings.Contains(string(data), "\n  [") && !strings.Contains(string(data), "\n  \"") {
			t.Errorf("%s no tiene sangría de 2 espacios: %s", name, data)
		}
	}
	checkIndent("libraries.json")
	checkIndent("collections.json")
	checkIndent("report.json")

	var libraries []model.Library
	rawLibraries, err := os.ReadFile(filepath.Join(dir, "libraries.json"))
	if err != nil {
		t.Fatalf("leer libraries.json: %v", err)
	}
	if err := json.Unmarshal(rawLibraries, &libraries); err != nil {
		t.Fatalf("libraries.json: %v", err)
	}
	if len(libraries) != 2 {
		t.Errorf("libraries.json tiene %d elementos, se esperaban 2", len(libraries))
	}

	var users []model.User
	rawUsers, err := os.ReadFile(filepath.Join(dir, "users.json"))
	if err != nil {
		t.Fatalf("leer users.json: %v", err)
	}
	if err := json.Unmarshal(rawUsers, &users); err != nil {
		t.Fatalf("users.json: %v", err)
	}
	if len(users) != 2 {
		t.Errorf("users.json tiene %d elementos, se esperaban 2", len(users))
	}

	statesRaw, err := os.ReadFile(filepath.Join(dir, "user_states.jsonl"))
	if err != nil {
		t.Fatalf("leer user_states.jsonl: %v", err)
	}
	if lines := strings.Count(string(statesRaw), "\n"); lines != 1 {
		t.Errorf("user_states.jsonl tiene %d líneas, se esperaba 1", lines)
	}

	historyRaw, err := os.ReadFile(filepath.Join(dir, "history.jsonl"))
	if err != nil {
		t.Fatalf("leer history.jsonl: %v", err)
	}
	if lines := strings.Count(string(historyRaw), "\n"); lines != 2 {
		t.Errorf("history.jsonl tiene %d líneas, se esperaban 2", lines)
	}
}

func TestWriteNoEscapaHTML(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "export")
	s := testSnapshot()
	s.Items[0].Title = "<&> ñ"
	s.Libraries[0].Name = "<&> ñ"
	if err := Write(dir, s); err != nil {
		t.Fatalf("Write: %v", err)
	}
	for _, name := range []string{"items.jsonl", "libraries.json"} {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("leer %s: %v", name, err)
		}
		if !strings.Contains(string(raw), `"<&> ñ"`) {
			t.Errorf("%s no contiene el texto literal: %s", name, raw)
		}
		if strings.Contains(string(raw), `\u003c`) {
			t.Errorf("%s escapa HTML: %s", name, raw)
		}
	}
}

func TestWriteReemplazaContenidoAnterior(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "export")
	first := testSnapshot()
	if err := Write(dir, first); err != nil {
		t.Fatalf("primera Write: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sobrante.txt"), []byte("viejo"), 0o644); err != nil {
		t.Fatalf("crear sobrante: %v", err)
	}

	second := testSnapshot()
	second.Items = second.Items[:1]
	second.Items[0].Title = "Nuevo"
	second.Playlists = []model.Playlist{{ID: "pl-1", Title: "Lista"}}
	if err := Write(dir, second); err != nil {
		t.Fatalf("segunda Write: %v", err)
	}

	if _, err := os.Stat(filepath.Join(dir, "sobrante.txt")); !os.IsNotExist(err) {
		t.Errorf("sobrante.txt sigue existiendo (err=%v)", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "items.jsonl"))
	if err != nil {
		t.Fatalf("leer items.jsonl: %v", err)
	}
	if lines := strings.Count(string(raw), "\n"); lines != 1 {
		t.Errorf("items.jsonl tiene %d líneas, se esperaba 1", lines)
	}
	if !strings.Contains(string(raw), "Nuevo") || strings.Contains(string(raw), "Uno") {
		t.Errorf("items.jsonl no contiene el contenido nuevo: %s", raw)
	}
	playlists, err := os.ReadFile(filepath.Join(dir, "playlists.json"))
	if err != nil {
		t.Fatalf("leer playlists.json: %v", err)
	}
	if !strings.Contains(string(playlists), "pl-1") {
		t.Errorf("playlists.json no contiene la lista nueva: %s", playlists)
	}
}

func TestWriteBorraTemporalesPrevios(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "export")
	stale := dir + ".tmp-999"
	if err := os.Mkdir(stale, 0o755); err != nil {
		t.Fatalf("crear temporal previo: %v", err)
	}
	if err := os.WriteFile(filepath.Join(stale, "resto"), []byte("x"), 0o644); err != nil {
		t.Fatalf("crear resto: %v", err)
	}
	staleOld := dir + ".old-999"
	if err := os.Mkdir(staleOld, 0o755); err != nil {
		t.Fatalf("crear antiguo previo: %v", err)
	}
	if err := Write(dir, testSnapshot()); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Errorf("el temporal previo no se borró (err=%v)", err)
	}
	if _, err := os.Stat(staleOld); !os.IsNotExist(err) {
		t.Errorf("el antiguo previo no se borró (err=%v)", err)
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	names := make([]string, len(entries))
	for i, entry := range entries {
		names[i] = entry.Name()
	}
	if len(names) != 2 || names[0] != "export" || names[1] != "export.lock" {
		t.Errorf("quedan ficheros inesperados en %s: %v", base, names)
	}
}

func TestWriteSinPermiso(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("las pruebas como root ignoran los permisos de escritura")
	}
	parent := filepath.Join(t.TempDir(), "sin-permiso")
	if err := os.Mkdir(parent, 0o700); err != nil {
		t.Fatalf("crear padre: %v", err)
	}
	if err := os.Chmod(parent, 0o500); err != nil {
		t.Fatalf("chmod padre: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(parent, 0o700) })

	dir := filepath.Join(parent, "export")
	err := Write(dir, testSnapshot())
	if err == nil {
		t.Fatal("Write debía fallar sin permiso de escritura")
	}
	if !strings.Contains(err.Error(), dir) {
		t.Errorf("el error no contiene la ruta %q: %v", dir, err)
	}
	entries, readErr := os.ReadDir(parent)
	if readErr != nil {
		t.Fatalf("ReadDir padre: %v", readErr)
	}
	if len(entries) != 0 {
		t.Errorf("quedaron temporales en el padre: %v", entries)
	}
}

func TestWriteDirConCorchetes(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "export[1]")
	stale := dir + ".tmp-999"
	if err := os.Mkdir(stale, 0o755); err != nil {
		t.Fatalf("crear temporal previo: %v", err)
	}
	if err := Write(dir, testSnapshot()); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "items.jsonl")); err != nil {
		t.Errorf("no se escribió items.jsonl: %v", err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Errorf("el temporal previo no se borró (err=%v)", err)
	}
}

func TestWriteSnapshotNulo(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "export")
	err := Write(dir, nil)
	if err == nil {
		t.Fatal("Write con snapshot nulo debía fallar")
	}
	if err.Error() != "export.Write: snapshot nulo" {
		t.Errorf("error = %q, se esperaba %q", err.Error(), "export.Write: snapshot nulo")
	}
	if _, statErr := os.Stat(dir); !os.IsNotExist(statErr) {
		t.Errorf("no debía crear %s (err=%v)", dir, statErr)
	}
}

func TestWriteCreaDirectorioPadre(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "no", "existe", "plex")
	if err := Write(dir, &model.Snapshot{}); err != nil {
		t.Fatalf("Write con padre inexistente: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "report.json")); err != nil {
		t.Fatalf("falta report.json: %v", err)
	}
}

func TestWriteConBarraFinal(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "plex") + "/"
	if err := Write(dir, testSnapshot()); err != nil {
		t.Fatalf("primera Write con barra final: %v", err)
	}
	if err := Write(dir, testSnapshot()); err != nil {
		t.Fatalf("segunda Write con barra final: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "items.jsonl")); err != nil {
		t.Fatalf("falta items.jsonl: %v", err)
	}
}
