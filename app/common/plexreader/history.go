// Lectura del historial de Plex (metadata_item_views).
package plexreader

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"lauds/common/model"
	"lauds/common/sqlitecli"
)

// readHistory lee el historial y resuelve cada guid contra los elementos.
func readHistory(ctx context.Context, r *sqlitecli.Runner, dbPath string, result *metadataResult, libraryKinds map[int64]model.LibraryKind, report *model.Report) ([]model.HistoryEntry, error) {
	devices, err := readDevices(ctx, r, dbPath)
	if err != nil {
		return nil, err
	}
	history := []model.HistoryEntry{}
	query := `select id, account_id, guid, metadata_type, library_section_id,
		grandparent_title, parent_index, parent_title, "index", title, viewed_at,
		grandparent_guid, device_id, view_type
		from metadata_item_views order by viewed_at, id`
	if err := r.Query(ctx, dbPath, query, func(row sqlitecli.Row) error {
		history = append(history, buildHistoryEntry(row, result, libraryKinds, devices, report))
		return nil
	}); err != nil {
		return nil, fmt.Errorf("leyendo historial de Plex: %w", err)
	}
	report.Totals["history"] = int64(len(history))
	return history, nil
}

// readDevices lee los nombres de los aparatos. Si la base no tiene la tabla
// devices, devuelve un mapa vacío sin fallar.
func readDevices(ctx context.Context, r *sqlitecli.Runner, dbPath string) (map[int64]string, error) {
	devices := map[int64]string{}
	query := `select id, name, platform from devices`
	err := r.Query(ctx, dbPath, query, func(row sqlitecli.Row) error {
		id, ok := row.Int("id")
		if !ok {
			return nil
		}
		name := text(row, "name")
		if name == "" {
			name = text(row, "platform")
		}
		if name != "" {
			devices[id] = name
		}
		return nil
	})
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "no such table") {
		return devices, nil
	}
	if err != nil {
		return nil, fmt.Errorf("leyendo dispositivos de Plex: %w", err)
	}
	return devices, nil
}

// buildHistoryEntry construye una entrada de historial a partir de su fila.
func buildHistoryEntry(row sqlitecli.Row, result *metadataResult, libraryKinds map[int64]model.LibraryKind, devices map[int64]string, report *model.Report) model.HistoryEntry {
	viewID := intOrZero(row, "id")
	owner := fmt.Sprintf("historial %d", viewID)
	guid := text(row, "guid")
	libNative, hasLib := row.Int("library_section_id")
	libID := ""
	if hasLib {
		libID = plexID("library", libNative)
	}

	var chosen *model.Item
	refs := result.refsByGuid[guid]
	if len(refs) > 0 {
		chosen = refs[0].item
		if hasLib {
			for _, ref := range refs {
				if ref.item.LibraryID == libID {
					chosen = ref.item
					break
				}
			}
		}
	}
	itemID := ""
	if chosen != nil {
		itemID = chosen.ID
	}
	metadataType, hasType := row.Int("metadata_type")
	kind := historyKind(hasType, metadataType, hasLib, libNative, chosen, libraryKinds)

	details := map[string]string{}
	detailsText(details, row, "guid")
	detailsText(details, row, "grandparent_guid")
	for _, key := range []string{"device_id", "view_type", "index", "parent_index", "library_section_id"} {
		if v, ok := row.Int(key); ok {
			details[key] = strconv.FormatInt(v, 10)
		}
	}
	if deviceID, ok := row.Int("device_id"); ok {
		if name := devices[deviceID]; name != "" {
			details["device"] = name
		}
	}

	return model.HistoryEntry{
		UserID:           plexID("user", intOrZero(row, "account_id")),
		ItemID:           itemID,
		Kind:             kind,
		Title:            text(row, "title"),
		ParentTitle:      text(row, "parent_title"),
		GrandparentTitle: text(row, "grandparent_title"),
		ViewedAt:         parseInstant(row, "viewed_at", owner, report),
		Details:          details,
	}
}

// historyKind traduce el metadata_type de una entrada de historial.
func historyKind(hasType bool, metadataType int64, hasLib bool, libNative int64, chosen *model.Item, libraryKinds map[int64]model.LibraryKind) model.ItemKind {
	if !hasType {
		return ""
	}
	kind := itemKind(metadataType, hasLib, libNative, libraryKinds)
	if metadataType == 1 && !hasLib && chosen != nil && chosen.Kind == model.KindVideo {
		return model.KindVideo
	}
	return kind
}
