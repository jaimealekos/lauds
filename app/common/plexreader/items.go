// Lectura de los elementos de Plex (metadata_items) y de las relaciones de
// extras (metadata_relations).
package plexreader

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"lauds/common/model"
	"lauds/common/sqlitecli"
)

// itemRef apunta a un elemento con su id nativo, para ordenar.
type itemRef struct {
	native int64
	item   *model.Item
}

type collectionWork struct {
	native int64
	coll   *model.Collection
}

type playlistWork struct {
	native int64
	pl     *model.Playlist
}

type pendingParent struct {
	item         *model.Item
	parentNative int64
}

type metadataResult struct {
	items         []*model.Item
	itemsByNative map[int64]*model.Item
	refsByGuid    map[string][]itemRef
	collections   []*collectionWork
	playlists     []*playlistWork
	collectionIDs map[int64]bool
	playlistIDs   map[int64]bool
}

// readMetadata lee metadata_items y reparte cada fila según su tipo: elementos,
// colecciones (18) o listas (15). Después resuelve padres y relaciones.
func readMetadata(ctx context.Context, r *sqlitecli.Runner, dbPath string, libraryKinds map[int64]model.LibraryKind, report *model.Report) (*metadataResult, error) {
	result := &metadataResult{
		items:         []*model.Item{},
		itemsByNative: map[int64]*model.Item{},
		refsByGuid:    map[string][]itemRef{},
		collections:   []*collectionWork{},
		playlists:     []*playlistWork{},
		collectionIDs: map[int64]bool{},
		playlistIDs:   map[int64]bool{},
	}
	pending := []pendingParent{}

	query := `select id, library_section_id, parent_id, metadata_type, guid, title, title_sort,
		original_title, edition_title, summary, tagline, content_rating, studio, year,
		originally_available_at, "index", absolute_index, duration, rating, audience_rating,
		rating_count, content_rating_age, added_at, updated_at, created_at, refreshed_at,
		deleted_at, slug, user_fields, user_thumb_url, user_art_url, user_banner_url,
		user_clear_logo_url, user_square_art_url, user_music_url, extra_data
		from metadata_items order by id`

	if err := r.Query(ctx, dbPath, query, func(row sqlitecli.Row) error {
		addMetadataRow(row, result, &pending, libraryKinds, report)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("leyendo elementos de Plex: %w", err)
	}

	resolveParents(pending, result.itemsByNative, report)
	if err := readRelations(ctx, r, dbPath, result.itemsByNative, report); err != nil {
		return nil, err
	}
	return result, nil
}

// addMetadataRow incorpora una fila de metadata_items según su tipo.
func addMetadataRow(row sqlitecli.Row, result *metadataResult, pending *[]pendingParent, libraryKinds map[int64]model.LibraryKind, report *model.Report) {
	id, ok := row.Int("id")
	if !ok {
		return
	}
	metadataType, hasType := row.Int("metadata_type")
	if !hasType {
		report.Skip("metadata_type_null", 1)
		return
	}
	owner := fmt.Sprintf("elemento %d", id)
	guid := text(row, "guid")
	libraryID, libNative, hasLib := libraryOf(row)

	switch metadataType {
	case 1, 2, 3, 4, 8, 9, 10, 12:
		item, parent := buildItem(row, id, metadataType, hasLib, libNative, libraryID, owner, libraryKinds, report)
		result.items = append(result.items, item)
		result.itemsByNative[id] = item
		if guid != "" {
			result.refsByGuid[guid] = append(result.refsByGuid[guid], itemRef{native: id, item: item})
		}
		if parent != nil {
			*pending = append(*pending, pendingParent{item: item, parentNative: *parent})
		}
	case 15:
		pl := buildPlaylist(row, id, guid, fmt.Sprintf("lista %d", id), report)
		result.playlists = append(result.playlists, &playlistWork{native: id, pl: pl})
		result.playlistIDs[id] = true
	case 18:
		coll := buildCollection(row, id, libraryID, guid, fmt.Sprintf("colección %d", id), report)
		result.collections = append(result.collections, &collectionWork{native: id, coll: coll})
		result.collectionIDs[id] = true
	default:
		report.Skip("metadata_type_"+strconv.FormatInt(metadataType, 10), 1)
	}
}

// libraryOf devuelve el id propio de biblioteca y el id nativo de la fila.
func libraryOf(row sqlitecli.Row) (string, int64, bool) {
	libNative, hasLib := row.Int("library_section_id")
	if !hasLib {
		return "", 0, false
	}
	return plexID("library", libNative), libNative, true
}

// buildItem construye un Item y devuelve también el padre nativo si lo tiene.
func buildItem(row sqlitecli.Row, id, metadataType int64, hasLib bool, libNative int64, libraryID, owner string, libraryKinds map[int64]model.LibraryKind, report *model.Report) (*model.Item, *int64) {
	guid := text(row, "guid")
	item := &model.Item{
		ID:             plexID("item", id),
		Source:         plexSource(id),
		LibraryID:      libraryID,
		Kind:           itemKind(metadataType, hasLib, libNative, libraryKinds),
		ExtraOf:        []string{},
		Title:          text(row, "title"),
		SortTitle:      text(row, "title_sort"),
		OriginalTitle:  text(row, "original_title"),
		Edition:        text(row, "edition_title"),
		Summary:        text(row, "summary"),
		Tagline:        text(row, "tagline"),
		ContentRating:  text(row, "content_rating"),
		Year:           intPtr(row, "year"),
		ReleaseDate:    releaseDate(row, owner, report),
		Index:          intPtr(row, "index"),
		AbsoluteIndex:  intPtr(row, "absolute_index"),
		DurationMs:     intPtr(row, "duration"),
		CriticRating:   floatPtr(row, "rating"),
		AudienceRating: floatPtr(row, "audience_rating"),
		ExternalIDs:    map[string]string{},
		Genres:         []string{},
		Countries:      []string{},
		Studios:        []string{},
		Networks:       []string{},
		Collections:    []string{},
		Labels:         []string{},
		Moods:          []string{},
		Styles:         []string{},
		Similar:        []string{},
		People:         []model.Person{},
		Images:         readImages(row),
		Markers:        []model.Marker{},
		Chapters:       []model.Chapter{},
		Media:          []model.MediaVersion{},
		OtherTags:      []model.Tag{},
		AddedAt:        parseInstant(row, "added_at", owner, report),
		UpdatedAt:      parseInstant(row, "updated_at", owner, report),
		Details:        map[string]string{},
	}
	applyItemRowExtras(item, row, guid, owner, report)

	var parent *int64
	if value, ok := row.Int("parent_id"); ok {
		parent = &value
	}
	return item, parent
}

// applyItemRowExtras añade al elemento los campos que van a sus listas o mapas.
func applyItemRowExtras(item *model.Item, row sqlitecli.Row, guid, owner string, report *model.Report) {
	if studio := text(row, "studio"); studio != "" {
		item.Studios = appendUnique(item.Studios, studio)
	}
	externalIDsFromGuid(guid, item.ExternalIDs)
	detailsText(item.Details, row, "guid")
	detailsText(item.Details, row, "slug")
	detailsText(item.Details, row, "user_fields")
	detailsInt(item.Details, row, "content_rating_age")
	detailsInt(item.Details, row, "rating_count")
	detailsInstant(item.Details, row, "created_at", owner, report)
	detailsInstant(item.Details, row, "refreshed_at", owner, report)
	detailsInstant(item.Details, row, "deleted_at", owner, report)
	addExtraData(item.Details, text(row, "extra_data"), owner, report)
}

// buildPlaylist construye una lista de reproducción base.
func buildPlaylist(row sqlitecli.Row, id int64, guid, owner string, report *model.Report) *model.Playlist {
	details := map[string]string{}
	if guid != "" {
		details["guid"] = guid
	}
	addExtraData(details, text(row, "extra_data"), owner, report)
	return &model.Playlist{
		ID:      plexID("playlist", id),
		Source:  plexSource(id),
		Title:   text(row, "title"),
		ItemIDs: []string{},
		AddedAt: parseInstant(row, "added_at", owner, report),
		Details: details,
	}
}

// buildCollection construye una colección base.
func buildCollection(row sqlitecli.Row, id int64, libraryID, guid, owner string, report *model.Report) *model.Collection {
	details := map[string]string{}
	if guid != "" {
		details["guid"] = guid
	}
	addExtraData(details, text(row, "extra_data"), owner, report)
	return &model.Collection{
		ID:        plexID("collection", id),
		Source:    plexSource(id),
		LibraryID: libraryID,
		Title:     text(row, "title"),
		SortTitle: text(row, "title_sort"),
		Summary:   text(row, "summary"),
		Images:    readImages(row),
		ItemIDs:   []string{},
		AddedAt:   parseInstant(row, "added_at", owner, report),
		Details:   details,
	}
}

// resolveParents enlaza cada elemento con su padre o lo avisa si falta.
func resolveParents(pending []pendingParent, itemsByNative map[int64]*model.Item, report *model.Report) {
	for _, p := range pending {
		if parent, ok := itemsByNative[p.parentNative]; ok {
			p.item.ParentID = parent.ID
			continue
		}
		report.AddWarning(fmt.Sprintf("elemento %s: padre %d no existe",
			p.item.Source.NativeID, p.parentNative))
		report.Skip("parent_missing", 1)
	}
}

// itemKind traduce metadata_type a ItemKind para los elementos.
func itemKind(metadataType int64, hasLib bool, libNative int64, libraryKinds map[int64]model.LibraryKind) model.ItemKind {
	switch metadataType {
	case 1:
		if hasLib && libraryKinds[libNative] == model.LibraryVideos {
			return model.KindVideo
		}
		return model.KindMovie
	case 2:
		return model.KindShow
	case 3:
		return model.KindSeason
	case 4:
		return model.KindEpisode
	case 8:
		return model.KindArtist
	case 9:
		return model.KindAlbum
	case 10:
		return model.KindTrack
	case 12:
		return model.KindExtra
	}
	return ""
}

// readRelations monta ExtraOf y relation_types de los extras.
func readRelations(ctx context.Context, r *sqlitecli.Runner, dbPath string, itemsByNative map[int64]*model.Item, report *model.Report) error {
	type extraData struct {
		parents map[int64]bool
		types   map[int64]bool
	}
	extras := map[int64]*extraData{}
	query := `select metadata_item_id, related_metadata_item_id, relation_type
		from metadata_relations order by related_metadata_item_id, metadata_item_id, relation_type, id`
	if err := r.Query(ctx, dbPath, query, func(row sqlitecli.Row) error {
		related, ok := row.Int("related_metadata_item_id")
		if !ok {
			return nil
		}
		item, exists := itemsByNative[related]
		if !exists || item.Kind != model.KindExtra {
			return nil
		}
		entry := extras[related]
		if entry == nil {
			entry = &extraData{parents: map[int64]bool{}, types: map[int64]bool{}}
			extras[related] = entry
		}
		if parentID, ok := row.Int("metadata_item_id"); ok {
			if _, exists := itemsByNative[parentID]; exists {
				entry.parents[parentID] = true
			}
		}
		if relationType, ok := row.Int("relation_type"); ok {
			entry.types[relationType] = true
		}
		return nil
	}); err != nil {
		return fmt.Errorf("leyendo relaciones de Plex: %w", err)
	}

	for native, entry := range extras {
		item := itemsByNative[native]
		parentIDs := sortedKeys(entry.parents)
		item.ExtraOf = []string{}
		for _, id := range parentIDs {
			item.ExtraOf = append(item.ExtraOf, plexID("item", id))
		}
		typeIDs := sortedKeys(entry.types)
		if len(typeIDs) > 0 {
			parts := make([]string, len(typeIDs))
			for i, id := range typeIDs {
				parts[i] = strconv.FormatInt(id, 10)
			}
			item.Details["relation_types"] = strings.Join(parts, ",")
		}
	}
	return nil
}

// sortedKeys devuelve las claves de un conjunto de enteros ordenadas.
func sortedKeys(set map[int64]bool) []int64 {
	keys := make([]int64, 0, len(set))
	for id := range set {
		keys = append(keys, id)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	return keys
}

// readImages lee las referencias de imagen de una fila de metadata_items.
func readImages(row sqlitecli.Row) model.Images {
	return model.Images{
		Poster:    text(row, "user_thumb_url"),
		Art:       text(row, "user_art_url"),
		Banner:    text(row, "user_banner_url"),
		Logo:      text(row, "user_clear_logo_url"),
		SquareArt: text(row, "user_square_art_url"),
		Theme:     text(row, "user_music_url"),
	}
}
