// Lectura de los usuarios de Plex (accounts).
package plexreader

import (
	"context"
	"fmt"
	"sort"

	"lauds/common/model"
	"lauds/common/sqlitecli"
)

// readUsers lee las cuentas con nombre y devuelve también el conjunto de ids
// de cuenta existentes (incluida la 0 sin nombre).
func readUsers(ctx context.Context, r *sqlitecli.Runner, dbPath string, report *model.Report) ([]model.User, map[int64]bool, error) {
	users := []model.User{}
	accounts := map[int64]bool{}
	query := `select id, name from accounts order by id`
	if err := r.Query(ctx, dbPath, query, func(row sqlitecli.Row) error {
		id, ok := row.Int("id")
		if !ok {
			return nil
		}
		accounts[id] = true
		name := text(row, "name")
		if name == "" {
			report.Skip("account_without_name", 1)
			return nil
		}
		users = append(users, model.User{
			ID:     plexID("user", id),
			Source: plexSource(id),
			Name:   name,
		})
		return nil
	}); err != nil {
		return nil, nil, fmt.Errorf("leyendo usuarios de Plex: %w", err)
	}
	report.Totals["users"] = int64(len(users))
	return users, accounts, nil
}

// stateEntry es un estado de usuario leído (cuenta, elemento nativo y estado) antes de resolver su elemento.
type stateEntry struct {
	account    int64
	itemNative int64
	state      model.UserState
}

// readUserStates lee las notas, posiciones, visionados y saltos por usuario.
func readUserStates(ctx context.Context, r *sqlitecli.Runner, dbPath string, result *metadataResult, report *model.Report) ([]model.UserState, error) {
	entries := []stateEntry{}
	query := `select id, account_id, guid, rating, view_offset, view_count, last_viewed_at, skip_count
		from metadata_item_settings order by account_id, id`
	if err := r.Query(ctx, dbPath, query, func(row sqlitecli.Row) error {
		appendStateEntry(row, result, report, &entries)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("leyendo estados de usuarios de Plex: %w", err)
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].account != entries[j].account {
			return entries[i].account < entries[j].account
		}
		return entries[i].itemNative < entries[j].itemNative
	})
	states := make([]model.UserState, 0, len(entries))
	for _, entry := range entries {
		states = append(states, entry.state)
	}
	report.Totals["user_states"] = int64(len(states))
	return states, nil
}

// appendStateEntry añade una fila de metadata_item_settings si tiene estado.
func appendStateEntry(row sqlitecli.Row, result *metadataResult, report *model.Report, entries *[]stateEntry) {
	settingID := intOrZero(row, "id")
	owner := fmt.Sprintf("estado %d", settingID)
	playCount := intOrZero(row, "view_count")
	skipCount := intOrZero(row, "skip_count")
	var position *int64
	if v, ok := row.Int("view_offset"); ok && v != 0 {
		position = &v
	}
	rating := floatPtr(row, "rating")
	if playCount == 0 && position == nil && rating == nil && skipCount == 0 {
		report.Skip("user_state_empty", 1)
		return
	}
	guid := text(row, "guid")
	refs := result.refsByGuid[guid]
	if len(refs) == 0 {
		report.Skip("user_state_unknown_guid", 1)
		return
	}
	accountID := intOrZero(row, "account_id")
	userID := plexID("user", accountID)
	lastPlayed := parseInstant(row, "last_viewed_at", owner, report)
	for _, ref := range refs {
		*entries = append(*entries, stateEntry{
			account:    accountID,
			itemNative: ref.native,
			state: model.UserState{
				UserID:       userID,
				ItemID:       ref.item.ID,
				PlayCount:    playCount,
				LastPlayedAt: lastPlayed,
				PositionMs:   position,
				Rating:       rating,
				SkipCount:    skipCount,
			},
		})
	}
}
