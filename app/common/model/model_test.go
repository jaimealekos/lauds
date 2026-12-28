package model

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestID(t *testing.T) {
	got := ID(ServerPlex, "item", "69743")
	if got != "plex:item:69743" {
		t.Fatalf("ID = %q, quiero %q", got, "plex:item:69743")
	}
	if got := ID(ServerJellyfin, "item", "abc"); got != "jellyfin:item:abc" {
		t.Fatalf("ID = %q, quiero %q", got, "jellyfin:item:abc")
	}
}

func TestIDPanic(t *testing.T) {
	cases := []struct {
		name     string
		server   Server
		kind     string
		nativeID string
	}{
		{"kind vacío", ServerPlex, "", "1"},
		{"nativeID vacío", ServerPlex, "item", ""},
		{"kind con dos puntos", ServerPlex, "a:b", "1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			defer func() {
				r := recover()
				if r == nil {
					t.Fatalf("no hubo panic")
				}
				msg, ok := r.(string)
				if !ok || !strings.HasPrefix(msg, "model.ID: ") {
					t.Fatalf("panic = %v, quiero prefijo model.ID: ", r)
				}
			}()
			ID(c.server, c.kind, c.nativeID)
		})
	}
}

func TestItemListasVaciasYNulls(t *testing.T) {
	item := Item{
		ExtraOf:     []string{},
		Genres:      []string{},
		Countries:   []string{},
		Studios:     []string{},
		Networks:    []string{},
		Collections: []string{},
		Labels:      []string{},
		Moods:       []string{},
		Styles:      []string{},
		Similar:     []string{},
		People:      []Person{},
		Markers:     []Marker{},
		Chapters:    []Chapter{},
		Media:       []MediaVersion{},
		OtherTags:   []Tag{},
	}
	raw, err := json.Marshal(item)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	listas := []string{
		"extra_of", "genres", "countries", "studios", "networks", "collections",
		"labels", "moods", "styles", "similar", "people", "markers", "chapters",
		"media", "other_tags",
	}
	for _, k := range listas {
		v, ok := m[k].([]any)
		if !ok || len(v) != 0 {
			t.Errorf("lista %q = %#v, quiero []", k, m[k])
		}
	}
	for _, k := range []string{"year", "index", "absolute_index", "duration_ms", "critic_rating", "audience_rating", "added_at", "updated_at"} {
		if m[k] != nil {
			t.Errorf("puntero %q = %#v, quiero null", k, m[k])
		}
	}
}

func TestUserStateLastPlayedAtUTC(t *testing.T) {
	ts := time.Date(2022, 12, 8, 22, 31, 56, 0, time.FixedZone("CET", 3600)).UTC()
	u := UserState{LastPlayedAt: &ts}
	raw, err := json.Marshal(u)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if !strings.Contains(string(raw), `"last_played_at":"2022-12-08T21:31:56Z"`) {
		t.Fatalf("JSON = %s", raw)
	}
}

func TestReportAddWarningTope(t *testing.T) {
	var r Report
	for i := 0; i < MaxWarnings+1; i++ {
		r.AddWarning("aviso")
	}
	if len(r.Warnings) != MaxWarnings {
		t.Fatalf("len(Warnings) = %d, quiero %d", len(r.Warnings), MaxWarnings)
	}
	if r.Skipped["warnings_truncated"] != 1 {
		t.Fatalf("Skipped[warnings_truncated] = %d, quiero 1", r.Skipped["warnings_truncated"])
	}
}

func TestReportSkipSinInicializar(t *testing.T) {
	var r Report
	r.Skip("motivo", 2)
	r.Skip("motivo", 3)
	if r.Skipped["motivo"] != 5 {
		t.Fatalf("Skipped[motivo] = %d, quiero 5", r.Skipped["motivo"])
	}
}

func TestSnapshotIdaYVuelta(t *testing.T) {
	ts := time.Date(2022, 12, 8, 21, 31, 56, 0, time.UTC)
	snap := Snapshot{
		Server:      ServerPlex,
		ReadAt:      ts,
		Libraries:   []Library{{ID: "lib1", Source: Source{Server: ServerPlex, NativeID: "1"}, Name: "Películas", Kind: LibraryMovies, Paths: []string{}, Details: map[string]string{}}},
		Items:       []Item{{ID: "item1", Source: Source{Server: ServerPlex, NativeID: "2"}, Kind: KindMovie, Title: "X", ExtraOf: []string{}, Genres: []string{}, Countries: []string{}, Studios: []string{}, Networks: []string{}, Collections: []string{}, Labels: []string{}, Moods: []string{}, Styles: []string{}, Similar: []string{}, People: []Person{}, Markers: []Marker{}, Chapters: []Chapter{}, Media: []MediaVersion{}, OtherTags: []Tag{}}},
		Collections: []Collection{},
		Playlists:   []Playlist{},
		Users:       []User{},
		UserStates:  []UserState{{UserID: "u1", ItemID: "item1", LastPlayedAt: &ts, PositionMs: ptrInt64(1000), Rating: ptrFloat64(8.5)}},
		History:     []HistoryEntry{},
		Report: Report{
			ItemsByLibrary: map[string]map[string]int64{"lib1": {"movie": 1}},
			Totals:         map[string]int64{"items": 1},
			Skipped:        map[string]int64{},
			OtherTagTypes:  map[string]int64{},
			Warnings:       []string{},
		},
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var back Snapshot
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if !reflect.DeepEqual(snap, back) {
		t.Fatalf("no coincide:\n%#v\n%#v", snap, back)
	}
}

func ptrInt64(v int64) *int64       { return &v }
func ptrFloat64(v float64) *float64 { return &v }
