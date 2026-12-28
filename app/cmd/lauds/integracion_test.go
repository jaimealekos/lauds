package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"lauds/common/model"
)

// reportJSON es report.json tal como lo escribe export.
type reportJSON struct {
	model.Report
	Server model.Server `json:"server"`
	ReadAt string       `json:"read_at"`
}

// readJSONL lee un fichero JSON Lines completo.
func readJSONL[T any](t *testing.T, path string) []T {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("no se pudo abrir %s: %v", path, err)
	}
	defer f.Close()
	dec := json.NewDecoder(bufio.NewReader(f))
	items := []T{}
	for {
		var v T
		if err := dec.Decode(&v); err == io.EOF {
			return items
		} else if err != nil {
			t.Fatalf("JSON Lines no válido en %s: %v", path, err)
		}
		items = append(items, v)
	}
}

// readJSONFile decodifica un fichero JSON completo.
func readJSONFile[T any](t *testing.T, path string) T {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("no se pudo leer %s: %v", path, err)
	}
	var v T
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatalf("JSON no válido en %s: %v", path, err)
	}
	return v
}

// checkTotalsYRecuentos comprueba que los recuentos del informe coinciden con
// los ficheros exportados.
func checkTotalsYRecuentos(t *testing.T, report model.Report, libs []model.Library, items []model.Item,
	colls []model.Collection, pls []model.Playlist, users []model.User,
	states []model.UserState, history []model.HistoryEntry) {
	t.Helper()

	want := map[string]int64{
		"libraries":   int64(len(libs)),
		"items":       int64(len(items)),
		"collections": int64(len(colls)),
		"playlists":   int64(len(pls)),
		"users":       int64(len(users)),
		"user_states": int64(len(states)),
		"history":     int64(len(history)),
	}
	var media, parts, streams int64
	byLibrary := map[string]map[string]int64{}
	for _, item := range items {
		if byLibrary[item.LibraryID] == nil {
			byLibrary[item.LibraryID] = map[string]int64{}
		}
		byLibrary[item.LibraryID][string(item.Kind)]++
		for _, v := range item.Media {
			media++
			parts += int64(len(v.Parts))
			for _, p := range v.Parts {
				streams += int64(len(p.Streams))
			}
		}
	}
	want["media"] = media
	want["parts"] = parts
	want["streams"] = streams

	for key, w := range want {
		if got := report.Totals[key]; got != w {
			t.Errorf("Totals[%q] = %d; los ficheros dan %d", key, got, w)
		}
	}
	if !reflect.DeepEqual(report.ItemsByLibrary, byLibrary) {
		t.Errorf("ItemsByLibrary = %#v; los items dan %#v", report.ItemsByLibrary, byLibrary)
	}
}

// checkReferencias comprueba que todo id referenciado existe en su fichero.
func checkReferencias(t *testing.T, libs []model.Library, items []model.Item,
	colls []model.Collection, pls []model.Playlist, users []model.User,
	states []model.UserState, history []model.HistoryEntry) {
	t.Helper()

	libIDs := map[string]bool{}
	for _, l := range libs {
		libIDs[l.ID] = true
	}
	itemIDs := map[string]bool{}
	for _, it := range items {
		itemIDs[it.ID] = true
	}
	userIDs := map[string]bool{}
	for _, u := range users {
		userIDs[u.ID] = true
	}

	for _, it := range items {
		if it.LibraryID != "" && !libIDs[it.LibraryID] {
			t.Errorf("elemento %s: library_id %q no está en libraries.json", it.ID, it.LibraryID)
		}
		if it.ParentID != "" && !itemIDs[it.ParentID] {
			t.Errorf("elemento %s: parent_id %q no está en items.jsonl", it.ID, it.ParentID)
		}
		for _, ref := range it.ExtraOf {
			if !itemIDs[ref] {
				t.Errorf("elemento %s: extra_of %q no está en items.jsonl", it.ID, ref)
			}
		}
	}
	for _, c := range colls {
		if c.LibraryID != "" && !libIDs[c.LibraryID] {
			t.Errorf("colección %s: library_id %q no está en libraries.json", c.ID, c.LibraryID)
		}
		for _, ref := range c.ItemIDs {
			if !itemIDs[ref] {
				t.Errorf("colección %s: item_id %q no está en items.jsonl", c.ID, ref)
			}
		}
	}
	for _, p := range pls {
		if p.OwnerID != "" && !userIDs[p.OwnerID] {
			t.Errorf("lista %s: owner_id %q no está en users.json", p.ID, p.OwnerID)
		}
		for _, ref := range p.ItemIDs {
			if !itemIDs[ref] {
				t.Errorf("lista %s: item_id %q no está en items.jsonl", p.ID, ref)
			}
		}
	}
	for i, s := range states {
		if s.UserID == "" || !userIDs[s.UserID] {
			t.Errorf("user_states[%d]: user_id %q no está en users.json", i, s.UserID)
		}
		if s.ItemID == "" || !itemIDs[s.ItemID] {
			t.Errorf("user_states[%d]: item_id %q no está en items.jsonl", i, s.ItemID)
		}
	}
	for i, h := range history {
		if h.UserID == "" || !userIDs[h.UserID] {
			t.Errorf("history[%d]: user_id %q no está en users.json", i, h.UserID)
		}
		if h.ItemID != "" && !itemIDs[h.ItemID] {
			t.Errorf("history[%d]: item_id %q no está en items.jsonl", i, h.ItemID)
		}
	}
}

func TestIntegracionLeerPlex(t *testing.T) {
	binary := sqliteBinary(t)
	fixture := filepath.Join(t.TempDir(), "fixture.db")
	buildFixture(t, binary, fixture, "")
	out := filepath.Join(t.TempDir(), "salida")

	var stdout, stderr bytes.Buffer
	code := run([]string{"leer-plex", "-copia", fixture, "-salida", out, "-sqlite", binary}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("código = %d; stderr: %s", code, stderr.String())
	}

	wantFiles := []string{
		"libraries.json", "items.jsonl", "collections.json", "playlists.json",
		"users.json", "user_states.jsonl", "history.jsonl", "report.json",
	}
	entries, err := os.ReadDir(out)
	if err != nil {
		t.Fatalf("no se pudo leer la exportación: %v", err)
	}
	gotFiles := map[string]bool{}
	for _, e := range entries {
		gotFiles[e.Name()] = true
	}
	if len(gotFiles) != len(wantFiles) {
		t.Fatalf("la exportación tiene %v; se esperaban %v", gotFiles, wantFiles)
	}
	for _, name := range wantFiles {
		if !gotFiles[name] {
			t.Fatalf("falta %s en la exportación", name)
		}
	}

	libs := readJSONFile[[]model.Library](t, filepath.Join(out, "libraries.json"))
	items := readJSONL[model.Item](t, filepath.Join(out, "items.jsonl"))
	colls := readJSONFile[[]model.Collection](t, filepath.Join(out, "collections.json"))
	pls := readJSONFile[[]model.Playlist](t, filepath.Join(out, "playlists.json"))
	users := readJSONFile[[]model.User](t, filepath.Join(out, "users.json"))
	states := readJSONL[model.UserState](t, filepath.Join(out, "user_states.jsonl"))
	history := readJSONL[model.HistoryEntry](t, filepath.Join(out, "history.jsonl"))
	report := readJSONFile[reportJSON](t, filepath.Join(out, "report.json"))

	if report.Server != model.ServerPlex {
		t.Errorf("server = %q; se esperaba %q", report.Server, model.ServerPlex)
	}
	if report.SourcePath != fixture {
		t.Errorf("source_path = %q; se esperaba %q", report.SourcePath, fixture)
	}
	if len(libs) == 0 || len(items) == 0 || len(colls) == 0 || len(pls) == 0 || len(users) == 0 || len(states) == 0 || len(history) == 0 {
		t.Fatalf("la fixture exportada está incompleta: libs=%d items=%d colls=%d pls=%d users=%d states=%d history=%d",
			len(libs), len(items), len(colls), len(pls), len(users), len(states), len(history))
	}

	checkTotalsYRecuentos(t, report.Report, libs, items, colls, pls, users, states, history)
	checkReferencias(t, libs, items, colls, pls, users, states, history)
}
