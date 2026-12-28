// Lectura de las etiquetas de Plex (taggings ⨝ tags).
package plexreader

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"lauds/common/model"
	"lauds/common/sqlitecli"
)

// applyTags lee todas las etiquetas y las aplica a sus elementos.
func applyTags(ctx context.Context, r *sqlitecli.Runner, dbPath string, result *metadataResult, report *model.Report) error {
	tagExternal := map[int64]map[string]string{}
	query := `select tg.metadata_item_id, t.tag_type, t.tag, tg.text, tg."index",
		tg.time_offset, tg.end_time_offset, t.user_thumb_url, tg.id
		from taggings tg join tags t on t.id = tg.tag_id
		order by tg.metadata_item_id, tg."index", tg.id`
	if err := r.Query(ctx, dbPath, query, func(row sqlitecli.Row) error {
		return applyTagRow(row, result, tagExternal, report)
	}); err != nil {
		return fmt.Errorf("leyendo etiquetas de Plex: %w", err)
	}
	return nil
}

// applyTagRow localiza el elemento de una etiqueta y la aplica si procede.
func applyTagRow(row sqlitecli.Row, result *metadataResult, tagExternal map[int64]map[string]string, report *model.Report) error {
	itemNative, ok := row.Int("metadata_item_id")
	if !ok {
		report.Skip("tagging_without_item", 1)
		return nil
	}
	item := result.itemsByNative[itemNative]
	if item == nil {
		if result.collectionIDs[itemNative] || result.playlistIDs[itemNative] {
			return nil
		}
		report.Skip("tagging_without_item", 1)
		return nil
	}
	applyTagToItem(row, item, itemNative, tagExternal, report)
	return nil
}

// applyTagToItem aplica al elemento los campos de una fila de etiqueta.
func applyTagToItem(row sqlitecli.Row, item *model.Item, itemNative int64, tagExternal map[int64]map[string]string, report *model.Report) {
	tagType, _ := row.Int("tag_type")
	tag := text(row, "tag")
	tagText := text(row, "text")
	index := intOrZero(row, "index")
	start := intOrZero(row, "time_offset")
	end := intOrZero(row, "end_time_offset")
	thumb := text(row, "user_thumb_url")
	switch tagType {
	case 1:
		item.Genres = appendUnique(item.Genres, tag)
	case 2:
		item.Collections = appendUnique(item.Collections, tag)
	case 4, 5, 6, 7:
		item.People = append(item.People, model.Person{
			Name:  tag,
			Role:  personRole(tagType),
			Part:  tagText,
			Order: index,
			Thumb: thumb,
		})
	case 8:
		item.Countries = appendUnique(item.Countries, tag)
	case 9:
		title := tagText
		if title == "" {
			title = tag
		}
		item.Chapters = append(item.Chapters, model.Chapter{
			Title:   title,
			Index:   index,
			StartMs: start,
			EndMs:   end,
		})
	case 11:
		item.Labels = appendUnique(item.Labels, tag)
	case 12:
		item.Markers = append(item.Markers, model.Marker{
			Kind:    tagText,
			StartMs: start,
			EndMs:   end,
		})
	case 300:
		item.Moods = appendUnique(item.Moods, tag)
	case 301:
		item.Styles = appendUnique(item.Styles, tag)
	case 305:
		item.Similar = appendUnique(item.Similar, tag)
	case 314:
		if !applyExternalTag(item, itemNative, tag, tagExternal, report) {
			report.AddWarning(fmt.Sprintf("elemento %d: etiqueta 314 sin esquema: %q", itemNative, tag))
			appendOtherTag(item, tagType, tag, tagText, index, report)
		}
	case 318:
		item.Studios = appendUnique(item.Studios, tag)
	case 319:
		item.Networks = appendUnique(item.Networks, tag)
	default:
		appendOtherTag(item, tagType, tag, tagText, index, report)
	}
}

// personRole traduce el tipo de etiqueta de persona a su papel.
func personRole(tagType int64) model.PersonRole {
	switch tagType {
	case 5:
		return model.RoleWriter
	case 6:
		return model.RoleActor
	case 7:
		return model.RoleProducer
	default:
		return model.RoleDirector
	}
}

// appendOtherTag guarda una etiqueta sin destino propio en OtherTags y la
// cuenta en OtherTagTypes.
func appendOtherTag(item *model.Item, tagType int64, tag, tagText string, index int64, report *model.Report) {
	typeText := strconv.FormatInt(tagType, 10)
	item.OtherTags = append(item.OtherTags, model.Tag{
		Type:  typeText,
		Tag:   tag,
		Text:  tagText,
		Index: index,
	})
	if report.OtherTagTypes == nil {
		report.OtherTagTypes = map[string]int64{}
	}
	report.OtherTagTypes[typeText]++
}

// applyExternalTag aplica una etiqueta 314; manda sobre el guid, pero entre
// etiquetas 314 de la misma clave se queda la primera y se avisa. Devuelve
// false si la etiqueta no lleva esquema «...://».
func applyExternalTag(item *model.Item, itemNative int64, tag string, tagExternal map[int64]map[string]string, report *model.Report) bool {
	idx := strings.Index(tag, "://")
	if idx <= 0 {
		return false
	}
	key := tag[:idx]
	value := tag[idx+3:]
	if key == "mbid" {
		key = "musicbrainz"
	}
	seen := tagExternal[itemNative]
	if seen == nil {
		seen = map[string]string{}
		tagExternal[itemNative] = seen
	}
	if previous, ok := seen[key]; ok {
		if previous != value {
			report.AddWarning(fmt.Sprintf("elemento %d: identificador externo %s ya tenía %q; se ignora %q",
				itemNative, key, previous, value))
		}
		return true
	}
	seen[key] = value
	item.ExternalIDs[key] = value
	return true
}
