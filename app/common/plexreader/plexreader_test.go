// Pruebas de aceptación de plexreader sobre la fixture datos.sql.
package plexreader

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"lauds/common/model"
	"lauds/common/sqlitecli"
)

func readFixture(t *testing.T) *model.Snapshot {
	t.Helper()
	dbPath, runner := fixtureDB(t)
	snapshot, err := Read(context.Background(), runner, dbPath)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	return snapshot
}

func findItem(t *testing.T, snapshot *model.Snapshot, native string) model.Item {
	t.Helper()
	want := "plex:item:" + native
	for _, item := range snapshot.Items {
		if item.ID == want {
			return item
		}
	}
	t.Fatalf("no está el elemento %s", want)
	return model.Item{}
}

func checkTime(t *testing.T, name string, got *time.Time, want time.Time) {
	t.Helper()
	if got == nil {
		t.Fatalf("%s = nil; se esperaba %v", name, want)
	}
	if !got.Equal(want) {
		t.Fatalf("%s = %v; se esperaba %v", name, *got, want)
	}
}

func TestVideoKindAndHierarchy(t *testing.T) {
	snapshot := readFixture(t)
	if got := findItem(t, snapshot, "4001").Kind; got != model.KindVideo {
		t.Errorf("kind de 4001 = %q; se esperaba video", got)
	}
	pairs := [][2]string{
		{"2002", "2001"}, {"2003", "2002"},
		{"3002", "3001"}, {"3003", "3002"},
	}
	for _, pair := range pairs {
		child := findItem(t, snapshot, pair[0])
		parent := findItem(t, snapshot, pair[1])
		if child.ParentID != parent.ID {
			t.Errorf("ParentID de %s = %q; se esperaba %q", child.ID, child.ParentID, parent.ID)
		}
	}
}

func TestParentMissing(t *testing.T) {
	snapshot := readFixture(t)
	orphan := findItem(t, snapshot, "2004")
	if orphan.ParentID != "" {
		t.Errorf("ParentID de 2004 = %q; se esperaba vacío", orphan.ParentID)
	}
	if snapshot.Report.Skipped["parent_missing"] != 1 {
		t.Errorf("parent_missing = %d; se esperaba 1", snapshot.Report.Skipped["parent_missing"])
	}
	if !hasWarning(snapshot, "elemento 2004: padre 9999 no existe") {
		t.Errorf("falta el aviso del padre inexistente en %v", snapshot.Report.Warnings)
	}
}

func hasWarning(snapshot *model.Snapshot, part string) bool {
	for _, warning := range snapshot.Report.Warnings {
		if strings.Contains(warning, part) {
			return true
		}
	}
	return false
}

func TestType42Skipped(t *testing.T) {
	snapshot := readFixture(t)
	for _, item := range snapshot.Items {
		if item.ID == "plex:item:9001" {
			t.Fatal("el tipo 42 no debía aparecer en Items")
		}
	}
	if snapshot.Report.Skipped["metadata_type_42"] != 1 {
		t.Errorf("metadata_type_42 = %d; se esperaba 1", snapshot.Report.Skipped["metadata_type_42"])
	}
}

func TestDates(t *testing.T) {
	snapshot := readFixture(t)
	movie := findItem(t, snapshot, "1001")
	if movie.ReleaseDate != "1998-07-24" {
		t.Errorf("ReleaseDate de 1001 = %q; se esperaba 1998-07-24", movie.ReleaseDate)
	}
	checkTime(t, "AddedAt de 1001", movie.AddedAt, time.Unix(1651758240, 0).UTC())
	checkTime(t, "UpdatedAt de 1001", movie.UpdatedAt, time.Unix(1753264640, 0).UTC())
	if movie.Details["created_at"] != time.Unix(1670521093, 0).UTC().Format(time.RFC3339) {
		t.Errorf("created_at en Details = %q", movie.Details["created_at"])
	}

	old := findItem(t, snapshot, "1002")
	if old.ReleaseDate != "1900-01-01" {
		t.Errorf("ReleaseDate de 1002 = %q; se esperaba 1900-01-01", old.ReleaseDate)
	}
	checkTime(t, "AddedAt de 1002", old.AddedAt, time.Date(2022, 12, 8, 19, 38, 13, 0, time.UTC))
	if old.UpdatedAt != nil {
		t.Errorf("UpdatedAt de 1002 = %v; se esperaba nil", old.UpdatedAt)
	}
	if !hasWarning(snapshot, "elemento 1002: fecha updated_at ilegible") {
		t.Errorf("falta aviso de fecha ilegible en %v", snapshot.Report.Warnings)
	}

	noDate := findItem(t, snapshot, "1003")
	if noDate.AddedAt != nil || noDate.ReleaseDate != "" {
		t.Errorf("1003 debía tener fecha vacía/nil: %v %q", noDate.AddedAt, noDate.ReleaseDate)
	}
}

func TestExternalIDs(t *testing.T) {
	snapshot := readFixture(t)
	movie := findItem(t, snapshot, "1001")
	want := map[string]string{
		"plex": "plex://movie/abc", "imdb": "tt1", "tmdb": "2",
		"tvdb": "3", "musicbrainz": "x",
	}
	if !reflect.DeepEqual(movie.ExternalIDs, want) {
		t.Errorf("ExternalIDs de 1001 = %v; se esperaba %v", movie.ExternalIDs, want)
	}
	if !hasWarning(snapshot, "imdb") || !hasWarning(snapshot, "tt99") {
		t.Errorf("falta aviso de identificador 314 duplicado en %v", snapshot.Report.Warnings)
	}
	old := findItem(t, snapshot, "1002")
	if old.ExternalIDs["imdb"] != "tt9" {
		t.Errorf("imdb de 1002 = %q; se esperaba tt9", old.ExternalIDs["imdb"])
	}
	overridden := findItem(t, snapshot, "1003")
	if overridden.ExternalIDs["imdb"] != "ttB" {
		t.Errorf("imdb de 1003 = %q; la etiqueta 314 debía mandar sobre ttA", overridden.ExternalIDs["imdb"])
	}
	if movie.Details["guid"] != "plex://movie/abc" || movie.Details["slug"] != "pelicula-principal" ||
		movie.Details["user_fields"] != "lockedFields=1" || movie.Details["content_rating_age"] != "13" ||
		movie.Details["rating_count"] != "100" {
		t.Errorf("Details de 1001 inesperado: %v", movie.Details)
	}
	if movie.Details["num"] != "1" || movie.Details["obj"] != `{"a":1}` ||
		movie.Details["at:ratingImage"] != "imdb://image.rating" {
		t.Errorf("extra_data de 1001 inesperado: %v", movie.Details)
	}
	if _, exists := movie.Details["url"]; exists {
		t.Errorf("Details no debía tener url: %v", movie.Details)
	}
}

func TestTags(t *testing.T) {
	snapshot := readFixture(t)
	movie := findItem(t, snapshot, "1001")
	if !reflect.DeepEqual(movie.Genres, []string{"Drama", "Accion"}) {
		t.Errorf("Genres = %v", movie.Genres)
	}
	if !reflect.DeepEqual(movie.Studios, []string{"Estudio A", "Estudio B"}) {
		t.Errorf("Studios = %v", movie.Studios)
	}
	if !reflect.DeepEqual(movie.Countries, []string{"Pais Uno"}) ||
		!reflect.DeepEqual(movie.Networks, []string{"HBO"}) {
		t.Errorf("Countries/Networks = %v / %v", movie.Countries, movie.Networks)
	}

	roles := map[model.PersonRole]model.Person{}
	for _, person := range movie.People {
		roles[person.Role] = person
	}
	if a := roles[model.RoleActor]; a.Name != "Actor Uno" || a.Part != "Personaje Principal" ||
		a.Order != 12 || a.Thumb != "actor.jpg" {
		t.Errorf("actor = %+v", a)
	}
	if roles[model.RoleDirector].Name != "Director Uno" || roles[model.RoleDirector].Part != "Director" {
		t.Errorf("director = %+v", roles[model.RoleDirector])
	}
	if roles[model.RoleWriter].Name != "Guionista Uno" || roles[model.RoleWriter].Part != "Screenplay" {
		t.Errorf("guionista = %+v", roles[model.RoleWriter])
	}
	if roles[model.RoleProducer].Name != "Productor Uno" {
		t.Errorf("productor = %+v", roles[model.RoleProducer])
	}

	if len(movie.Chapters) != 2 {
		t.Fatalf("capítulos = %d; se esperaban 2", len(movie.Chapters))
	}
	if movie.Chapters[0].Title != "Inicio" || movie.Chapters[0].Index != 14 ||
		movie.Chapters[0].StartMs != 0 || movie.Chapters[0].EndMs != 100000 {
		t.Errorf("capítulo 0 = %+v", movie.Chapters[0])
	}
	if movie.Chapters[1].Title != "Cap2" || movie.Chapters[1].StartMs != 100000 ||
		movie.Chapters[1].EndMs != 200000 {
		t.Errorf("capítulo 1 = %+v", movie.Chapters[1])
	}
	if len(movie.Markers) != 2 || movie.Markers[0].Kind != "intro" ||
		movie.Markers[0].StartMs != 0 || movie.Markers[0].EndMs != 60000 ||
		movie.Markers[1].Kind != "credits" || movie.Markers[1].StartMs != 5000000 {
		t.Errorf("marcadores = %+v", movie.Markers)
	}

	if len(movie.OtherTags) != 1 {
		t.Fatalf("OtherTags = %+v", movie.OtherTags)
	}
	wantTag := model.Tag{Type: "316", Tag: "Rara", Text: "Texto raro", Index: 25}
	if movie.OtherTags[0] != wantTag {
		t.Errorf("OtherTags[0] = %+v; se esperaba %+v", movie.OtherTags[0], wantTag)
	}
	if snapshot.Report.OtherTagTypes["316"] != 1 {
		t.Errorf("OtherTagTypes[316] = %d", snapshot.Report.OtherTagTypes["316"])
	}
	if snapshot.Report.Skipped["tagging_without_item"] != 1 {
		t.Errorf("tagging_without_item = %d; se esperaba 1 (la de la colección se ignora)",
			snapshot.Report.Skipped["tagging_without_item"])
	}
}

func TestMedia(t *testing.T) {
	snapshot := readFixture(t)
	movie := findItem(t, snapshot, "1001")
	if len(movie.Media) != 2 {
		t.Fatalf("versiones = %d; se esperaban 2", len(movie.Media))
	}
	first, second := movie.Media[0], movie.Media[1]
	if first.ID != "plex:media:100" || second.ID != "plex:media:101" {
		t.Fatalf("ids de versiones = %s, %s", first.ID, second.ID)
	}
	if len(first.Parts) != 2 || first.Parts[0].ID != "plex:part:1001" ||
		first.Parts[1].ID != "plex:part:1002" {
		t.Fatalf("partes de la primera versión = %+v", first.Parts)
	}
	if second.Parts[0].ID != "plex:part:1003" {
		t.Fatalf("parte de la segunda versión = %+v", second.Parts)
	}
	if first.Details["ma:bitDepth"] != "10" || first.Details["provider"] != "x" {
		t.Errorf("Details de versión = %v", first.Details)
	}
	if _, exists := first.Details["url"]; exists {
		t.Errorf("la versión no debía tener url: %v", first.Details)
	}
	if first.Parts[0].Details["partkey"] != "pv" {
		t.Errorf("Details de parte = %v", first.Parts[0].Details)
	}

	streams := first.Parts[0].Streams
	if len(streams) != 3 {
		t.Fatalf("pistas de la primera parte = %d; se esperaban 3", len(streams))
	}
	video, audio, subtitle := streams[0], streams[1], streams[2]
	if video.Kind != model.StreamVideo || !video.Default || video.Forced {
		t.Errorf("pista de vídeo = %+v", video)
	}
	if video.Details["ma:videoProfile"] != "main 10" {
		t.Errorf("Details de vídeo = %v", video.Details)
	}
	if _, exists := video.Details["url"]; exists {
		t.Errorf("el vídeo no debía tener url en Details: %v", video.Details)
	}
	if audio.Kind != model.StreamAudio || audio.Channels == nil || *audio.Channels != 6 {
		t.Errorf("pista de audio = %+v", audio)
	}
	if subtitle.Kind != model.StreamSubtitle || !subtitle.Forced ||
		subtitle.ExternalPath != "/volume1/media/PELIS/NONESP/2016/13 Hours The Secret Soldiers.srt" {
		t.Errorf("subtítulo = %+v", subtitle)
	}
	if subtitle.Details["ma:format"] != "srt" {
		t.Errorf("Details de subtítulo = %v", subtitle.Details)
	}

	other := second.Parts[0].Streams
	if len(other) != 2 {
		t.Fatalf("pistas de la segunda parte = %d; se esperaban 2", len(other))
	}
	if other[0].Kind != model.StreamSubtitle || other[0].ExternalPath != "" ||
		other[0].Details["url"] != "https://example.com/subs.srt" {
		t.Errorf("subtítulo remoto = %+v", other[0])
	}
	if other[1].Kind != model.StreamOther || other[1].Details["stream_type"] != "9" {
		t.Errorf("pista desconocida = %+v", other[1])
	}
}

func TestInvalidExtraData(t *testing.T) {
	snapshot := readFixture(t)
	item := findItem(t, snapshot, "1003")
	if item.Details["extra_data"] != "{esto no es json" {
		t.Errorf("extra_data = %q", item.Details["extra_data"])
	}
	if !hasWarning(snapshot, "elemento 1003: extra_data") {
		t.Errorf("falta aviso de extra_data inválido en %v", snapshot.Report.Warnings)
	}
}

func TestExtra(t *testing.T) {
	snapshot := readFixture(t)
	extra := findItem(t, snapshot, "5001")
	if extra.Kind != model.KindExtra || extra.LibraryID != "" {
		t.Errorf("extra = %+v", extra)
	}
	if !reflect.DeepEqual(extra.ExtraOf, []string{"plex:item:1001"}) {
		t.Errorf("ExtraOf = %v", extra.ExtraOf)
	}
	if extra.Details["relation_types"] != "1,5" {
		t.Errorf("relation_types = %q", extra.Details["relation_types"])
	}
}

func TestCollection(t *testing.T) {
	snapshot := readFixture(t)
	if len(snapshot.Collections) != 1 {
		t.Fatalf("colecciones = %d; se esperaba 1", len(snapshot.Collections))
	}
	coll := snapshot.Collections[0]
	if coll.ID != "plex:collection:6001" || coll.LibraryID != "plex:library:1" ||
		coll.Title != "Coleccion Uno" || coll.SortTitle != "Coleccion Uno" ||
		coll.Summary != "Resumen coleccion" {
		t.Errorf("colección = %+v", coll)
	}
	if !reflect.DeepEqual(coll.ItemIDs, []string{"plex:item:1001"}) {
		t.Errorf("ItemIDs = %v; se esperaba solo el elemento de su biblioteca", coll.ItemIDs)
	}
	if coll.Images.Poster != "coll-thumb" || coll.Details["guid"] != "plex://collection/c1" ||
		coll.Details["pv:foo"] != "bar" {
		t.Errorf("colección imágenes/detalles = %+v %v", coll.Images, coll.Details)
	}
	if _, exists := coll.Details["url"]; exists {
		t.Errorf("Details de colección no debía tener url: %v", coll.Details)
	}
	checkTime(t, "AddedAt de colección", coll.AddedAt, time.Unix(1660000000, 0).UTC())
}

func TestPlaylists(t *testing.T) {
	snapshot := readFixture(t)
	if len(snapshot.Playlists) != 2 {
		t.Fatalf("listas = %d; se esperaban 2", len(snapshot.Playlists))
	}
	normal, smart := snapshot.Playlists[0], snapshot.Playlists[1]
	if normal.ID != "plex:playlist:7001" || normal.Title != "Lista Normal" ||
		normal.OwnerID != "plex:user:1" || normal.Smart {
		t.Errorf("lista normal = %+v", normal)
	}
	if !reflect.DeepEqual(normal.ItemIDs, []string{"plex:item:1001", "plex:item:3003"}) {
		t.Errorf("ItemIDs de lista normal = %v", normal.ItemIDs)
	}
	if normal.Details["pv:owner"] != "1" {
		t.Errorf("Details de lista normal = %v", normal.Details)
	}
	if _, exists := normal.Details["url"]; exists {
		t.Errorf("Details de lista normal no debía tener url: %v", normal.Details)
	}
	if smart.ID != "plex:playlist:7002" || !smart.Smart || smart.OwnerID != "plex:user:2" {
		t.Errorf("lista inteligente = %+v", smart)
	}
	if smart.Details["uri"] != "library://x/directory/1\nlibrary://x/directory/2" {
		t.Errorf("uri de lista inteligente = %q", smart.Details["uri"])
	}
	if len(smart.ItemIDs) != 0 {
		t.Errorf("ItemIDs de lista inteligente = %v", smart.ItemIDs)
	}
}

func TestUsers(t *testing.T) {
	snapshot := readFixture(t)
	if len(snapshot.Users) != 2 {
		t.Fatalf("usuarios = %d; se esperaban 2", len(snapshot.Users))
	}
	if snapshot.Users[0].ID != "plex:user:1" || snapshot.Users[0].Name != "Ana" ||
		snapshot.Users[1].ID != "plex:user:2" || snapshot.Users[1].Name != "Ana" {
		t.Errorf("usuarios = %+v", snapshot.Users)
	}
	if snapshot.Report.Skipped["account_without_name"] != 1 {
		t.Errorf("account_without_name = %d", snapshot.Report.Skipped["account_without_name"])
	}
}

func TestUserStates(t *testing.T) {
	snapshot := readFixture(t)
	if len(snapshot.UserStates) != 3 {
		t.Fatalf("estados = %d; se esperaban 3", len(snapshot.UserStates))
	}
	first, second, third := snapshot.UserStates[0], snapshot.UserStates[1], snapshot.UserStates[2]
	if first.UserID != "plex:user:1" || first.ItemID != "plex:item:1004" ||
		second.UserID != "plex:user:1" || second.ItemID != "plex:item:4002" {
		t.Errorf("dos estados del guid compartido = %+v / %+v", first, second)
	}
	if first.PlayCount != 2 || first.SkipCount != 1 || first.PositionMs == nil ||
		*first.PositionMs != 12345 || first.Rating == nil || *first.Rating != 7.5 {
		t.Errorf("estado compartido = %+v", first)
	}
	checkTime(t, "LastPlayedAt", first.LastPlayedAt, time.Unix(1700000000, 0).UTC())
	if third.UserID != "plex:user:2" || third.ItemID != "plex:item:1001" ||
		third.PositionMs != nil || third.Rating == nil || *third.Rating != 8.0 {
		t.Errorf("estado de cuenta 2 = %+v", third)
	}
	if snapshot.Report.Skipped["user_state_empty"] != 1 {
		t.Errorf("user_state_empty = %d", snapshot.Report.Skipped["user_state_empty"])
	}
	if snapshot.Report.Skipped["user_state_unknown_guid"] != 1 {
		t.Errorf("user_state_unknown_guid = %d", snapshot.Report.Skipped["user_state_unknown_guid"])
	}
}

func TestHistory(t *testing.T) {
	snapshot := readFixture(t)
	if len(snapshot.History) != 3 {
		t.Fatalf("historial = %d; se esperaban 3", len(snapshot.History))
	}
	shared, known, unknown := snapshot.History[0], snapshot.History[1], snapshot.History[2]
	if shared.ItemID != "plex:item:4002" || shared.Kind != model.KindVideo ||
		shared.UserID != "plex:user:2" {
		t.Errorf("historial compartido debía preferir la misma biblioteca: %+v", shared)
	}
	if shared.Details["library_section_id"] != "4" || shared.Details["view_type"] != "0" {
		t.Errorf("Details del historial compartido = %v", shared.Details)
	}
	checkTime(t, "ViewedAt del compartido", shared.ViewedAt, time.Unix(1700000050, 0).UTC())
	if known.ItemID != "plex:item:1001" || known.Kind != model.KindMovie ||
		known.Details["device_id"] != "5" || known.Title != "Pelicula Principal" {
		t.Errorf("historial conocido = %+v", known)
	}
	if unknown.ItemID != "" || unknown.Kind != model.KindShow {
		t.Errorf("historial desconocido = %+v", unknown)
	}
	checkTime(t, "ViewedAt del conocido", known.ViewedAt, time.Unix(1700000100, 0).UTC())
}

func TestTotalsAndItemsByLibrary(t *testing.T) {
	snapshot := readFixture(t)
	wantTotals := map[string]int64{
		"libraries": 4, "items": 14, "media": 2, "parts": 3, "streams": 5,
		"collections": 1, "playlists": 2, "users": 2, "user_states": 3, "history": 3,
	}
	if !reflect.DeepEqual(snapshot.Report.Totals, wantTotals) {
		t.Errorf("Totals = %v; se esperaba %v", snapshot.Report.Totals, wantTotals)
	}
	wantByLibrary := map[string]map[string]int64{
		"plex:library:1": {"movie": 4},
		"plex:library:2": {"show": 1, "season": 1, "episode": 2},
		"plex:library:3": {"artist": 1, "album": 1, "track": 1},
		"plex:library:4": {"video": 2},
		"":               {"extra": 1},
	}
	if !reflect.DeepEqual(snapshot.Report.ItemsByLibrary, wantByLibrary) {
		t.Errorf("ItemsByLibrary = %v; se esperaba %v", snapshot.Report.ItemsByLibrary, wantByLibrary)
	}
	if snapshot.Report.SchemaVersion != "500000000001.231" {
		t.Errorf("SchemaVersion = %q", snapshot.Report.SchemaVersion)
	}
	if snapshot.Report.SourcePath != "" {
		t.Errorf("SourcePath = %q; se esperaba vacío", snapshot.Report.SourcePath)
	}
}

func TestNoNilListsAndMaps(t *testing.T) {
	snapshot := readFixture(t)
	checkNonNil(t, reflect.ValueOf(snapshot).Elem(), "Snapshot")
}

func checkNonNil(t *testing.T, v reflect.Value, path string) {
	t.Helper()
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return
		}
		checkNonNil(t, v.Elem(), path)
	case reflect.Struct:
		if v.Type() == reflect.TypeOf(time.Time{}) {
			return
		}
		for i := 0; i < v.NumField(); i++ {
			field := v.Type().Field(i)
			if !field.IsExported() {
				continue
			}
			checkNonNil(t, v.Field(i), path+"."+field.Name)
		}
	case reflect.Slice:
		if v.IsNil() {
			t.Errorf("%s es un slice nil", path)
			return
		}
		for i := 0; i < v.Len(); i++ {
			checkNonNil(t, v.Index(i), path+"[]")
		}
	case reflect.Map:
		if v.IsNil() {
			t.Errorf("%s es un mapa nil", path)
			return
		}
		for _, key := range v.MapKeys() {
			checkNonNil(t, v.MapIndex(key), path+"["+key.String()+"]")
		}
	}
}

func TestErrors(t *testing.T) {
	binary := sqliteBinary(t)
	runner := sqlitecli.New(binary)

	empty := createDBWithSQL(t, binary, "CREATE TABLE otra (x integer);")
	_, err := Read(context.Background(), runner, "file:"+empty+"?immutable=1")
	if err == nil || !strings.Contains(err.Error(), "leyendo") {
		t.Errorf("error en base ajena = %v; debía contener «leyendo»", err)
	}

	dbPath, runner := fixtureDB(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = Read(ctx, runner, dbPath)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("error con contexto cancelado = %v; debía envolver context.Canceled", err)
	}
}
