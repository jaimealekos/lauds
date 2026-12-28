// Lectura de las listas de reproducción de Plex (metadata_type 15 y
// play_queue_generators).
package plexreader

import (
	"context"
	"fmt"
	"strconv"

	"lauds/common/model"
	"lauds/common/sqlitecli"
)

// readPlaylists completa dueño, elementos y condición de lista inteligente.
func readPlaylists(ctx context.Context, r *sqlitecli.Runner, dbPath string, result *metadataResult, accounts map[int64]bool, report *model.Report) error {
	byNative := map[int64]*playlistWork{}
	for _, work := range result.playlists {
		byNative[work.native] = work
		owner := work.pl.Details["pv:owner"]
		if owner != "" {
			if ownerID, err := strconv.ParseInt(owner, 10, 64); err == nil && accounts[ownerID] {
				work.pl.OwnerID = plexID("user", ownerID)
			}
		}
	}

	query := `select playlist_id, metadata_item_id, uri, "order"
		from play_queue_generators where playlist_id is not null
		order by playlist_id, "order", id`
	if err := r.Query(ctx, dbPath, query, func(row sqlitecli.Row) error {
		playlistNative, ok := row.Int("playlist_id")
		if !ok {
			return nil
		}
		work := byNative[playlistNative]
		if work == nil {
			report.Skip("playlist_row_unknown_playlist", 1)
			return nil
		}
		if itemNative, hasItem := row.Int("metadata_item_id"); hasItem {
			item := result.itemsByNative[itemNative]
			if item == nil {
				report.Skip("playlist_item_missing", 1)
				return nil
			}
			work.pl.ItemIDs = append(work.pl.ItemIDs, item.ID)
			return nil
		}
		if uri := text(row, "uri"); uri != "" {
			work.pl.Smart = true
			if previous := work.pl.Details["uri"]; previous != "" {
				work.pl.Details["uri"] = previous + "\n" + uri
			} else {
				work.pl.Details["uri"] = uri
			}
			return nil
		}
		report.Skip("playlist_row_empty", 1)
		return nil
	}); err != nil {
		return fmt.Errorf("leyendo listas de Plex: %w", err)
	}
	return nil
}
