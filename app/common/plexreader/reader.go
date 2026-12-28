// Lectura completa de una copia de la base de Plex y traducción a model.Snapshot.
package plexreader

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"lauds/common/model"
	"lauds/common/sqlitecli"
)

// Read lee la base de Plex dbPath (URI o ruta que se pasa tal cual a r.Query) y
// devuelve la lectura completa. Report.SourcePath se deja vacío.
func Read(ctx context.Context, r *sqlitecli.Runner, dbPath string) (*model.Snapshot, error) {
	snapshot := newSnapshot()
	if err := fillSnapshot(ctx, r, dbPath, snapshot); err != nil {
		return nil, err
	}
	return snapshot, nil
}

// newSnapshot crea la instantánea con sus listas y totales iniciales.
func newSnapshot() *model.Snapshot {
	return &model.Snapshot{
		Server:      model.ServerPlex,
		ReadAt:      time.Now().UTC(),
		Libraries:   []model.Library{},
		Items:       []model.Item{},
		Collections: []model.Collection{},
		Playlists:   []model.Playlist{},
		Users:       []model.User{},
		UserStates:  []model.UserState{},
		History:     []model.HistoryEntry{},
		Report: model.Report{
			ItemsByLibrary: map[string]map[string]int64{},
			Totals: map[string]int64{
				"libraries":   0,
				"items":       0,
				"media":       0,
				"parts":       0,
				"streams":     0,
				"collections": 0,
				"playlists":   0,
				"users":       0,
				"user_states": 0,
				"history":     0,
			},
			Skipped:       map[string]int64{},
			OtherTagTypes: map[string]int64{},
			Warnings:      []string{},
		},
	}
}

// fillSnapshot lee todas las secciones de Plex y rellena la instantánea.
func fillSnapshot(ctx context.Context, r *sqlitecli.Runner, dbPath string, snapshot *model.Snapshot) error {
	report := &snapshot.Report

	if err := readSchema(ctx, r, dbPath, report); err != nil {
		return err
	}

	libraries, libraryKinds, err := readLibraries(ctx, r, dbPath, report)
	if err != nil {
		return err
	}
	snapshot.Libraries = libraries

	metadata, err := readMetadata(ctx, r, dbPath, libraryKinds, report)
	if err != nil {
		return err
	}
	if err := applyTags(ctx, r, dbPath, metadata, report); err != nil {
		return err
	}
	populateCollections(metadata, report)
	if err := readMedia(ctx, r, dbPath, metadata, report); err != nil {
		return err
	}

	users, accounts, err := readUsers(ctx, r, dbPath, report)
	if err != nil {
		return err
	}
	snapshot.Users = users

	if err := readPlaylists(ctx, r, dbPath, metadata, accounts, report); err != nil {
		return err
	}
	userStates, err := readUserStates(ctx, r, dbPath, metadata, report)
	if err != nil {
		return err
	}
	snapshot.UserStates = userStates

	history, err := readHistory(ctx, r, dbPath, metadata, libraryKinds, report)
	if err != nil {
		return err
	}
	snapshot.History = history

	buildSnapshotLists(snapshot, metadata)
	fillItemsReport(snapshot)
	return nil
}

// buildSnapshotLists pasa los elementos, colecciones y listas de la lectura
// interna a la instantánea y suelta las referencias internas.
func buildSnapshotLists(snapshot *model.Snapshot, metadata *metadataResult) {
	snapshot.Items = make([]model.Item, 0, len(metadata.items))
	for _, item := range metadata.items {
		snapshot.Items = append(snapshot.Items, *item)
	}
	metadata.items = nil
	metadata.itemsByNative = nil
	metadata.refsByGuid = nil

	snapshot.Collections = make([]model.Collection, 0, len(metadata.collections))
	for _, work := range metadata.collections {
		snapshot.Collections = append(snapshot.Collections, *work.coll)
	}
	metadata.collections = nil

	snapshot.Playlists = make([]model.Playlist, 0, len(metadata.playlists))
	for _, work := range metadata.playlists {
		snapshot.Playlists = append(snapshot.Playlists, *work.pl)
	}
	metadata.playlists = nil
}

// readSchema lee la versión del esquema de Plex.
func readSchema(ctx context.Context, r *sqlitecli.Runner, dbPath string, report *model.Report) error {
	query := `select max(version) as v from schema_migrations`
	if err := r.Query(ctx, dbPath, query, func(row sqlitecli.Row) error {
		report.SchemaVersion = schemaVersion(row)
		return nil
	}); err != nil {
		return fmt.Errorf("leyendo esquema de Plex: %w", err)
	}
	return nil
}

// schemaVersion convierte el valor de max(version) a texto.
func schemaVersion(row sqlitecli.Row) string {
	if s, ok := row.String("v"); ok {
		return s
	}
	switch v := row["v"].(type) {
	case json.Number:
		return v.String()
	case float64:
		return strconv.FormatFloat(v, 'g', -1, 64)
	case int64:
		return strconv.FormatInt(v, 10)
	case nil:
		return ""
	default:
		return fmt.Sprint(v)
	}
}

// fillItemsReport cuenta elementos por biblioteca y tipo y los totales de
// medios, partes y pistas.
func fillItemsReport(snapshot *model.Snapshot) {
	report := &snapshot.Report
	var media, parts, streams int64
	for _, item := range snapshot.Items {
		byKind := report.ItemsByLibrary[item.LibraryID]
		if byKind == nil {
			byKind = map[string]int64{}
			report.ItemsByLibrary[item.LibraryID] = byKind
		}
		byKind[string(item.Kind)]++
		for _, version := range item.Media {
			media++
			for _, part := range version.Parts {
				parts++
				streams += int64(len(part.Streams))
			}
		}
	}
	report.Totals["items"] = int64(len(snapshot.Items))
	report.Totals["media"] = media
	report.Totals["parts"] = parts
	report.Totals["streams"] = streams
	report.Totals["collections"] = int64(len(snapshot.Collections))
	report.Totals["playlists"] = int64(len(snapshot.Playlists))
}
