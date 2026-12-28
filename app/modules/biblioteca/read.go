// Lectura completa de Plex para el módulo de biblioteca.
package biblioteca

import (
	"context"

	"lauds/common/export"
	"lauds/common/model"
	"lauds/common/plexreader"
	"lauds/common/plexsource"
	"lauds/common/sqlitecli"
)

// readSnapshot copia la base de Plex, la lee y exporta la instantánea.
func (m *Module) readSnapshot(ctx context.Context) (snapshot *model.Snapshot, err error) {
	runner := sqlitecli.New(m.cfg.SQLite)
	copied, err := plexsource.Prepare(ctx, runner, plexsource.Options{
		LivePath:     m.cfg.PlexDB,
		SnapshotPath: m.cfg.PlexCopy,
		WorkDir:      m.cfg.WorkDir,
	})
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := copied.Close(); closeErr != nil && err == nil {
			err = closeErr
		}
	}()
	snapshot, err = plexreader.Read(ctx, runner, copied.Path())
	if err != nil {
		return nil, err
	}
	snapshot.Report.SourcePath = copied.Origin()
	if m.cfg.ExportDir != "" {
		if err := export.Write(m.cfg.ExportDir, snapshot); err != nil {
			return nil, err
		}
	}
	return snapshot, nil
}
