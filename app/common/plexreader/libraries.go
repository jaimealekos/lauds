// Lectura de las bibliotecas de Plex (library_sections y section_locations).
package plexreader

import (
	"context"
	"fmt"
	"strconv"

	"lauds/common/model"
	"lauds/common/sqlitecli"
)

// readLibraries lee las bibliotecas y devuelve también el tipo de cada una por
// id nativo, que hace falta al traducir elementos.
func readLibraries(ctx context.Context, r *sqlitecli.Runner, dbPath string, report *model.Report) ([]model.Library, map[int64]model.LibraryKind, error) {
	paths := map[int64][]string{}
	locationQuery := `select library_section_id, root_path from section_locations order by id`
	if err := r.Query(ctx, dbPath, locationQuery, func(row sqlitecli.Row) error {
		id, ok := row.Int("library_section_id")
		if !ok {
			return nil
		}
		paths[id] = append(paths[id], text(row, "root_path"))
		return nil
	}); err != nil {
		return nil, nil, fmt.Errorf("leyendo ubicaciones de Plex: %w", err)
	}

	libraries := []model.Library{}
	kinds := map[int64]model.LibraryKind{}
	sectionQuery := `select id, name, section_type, language, agent, scanner, uuid from library_sections order by id`
	if err := r.Query(ctx, dbPath, sectionQuery, func(row sqlitecli.Row) error {
		id, ok := row.Int("id")
		if !ok {
			return nil
		}
		sectionType := intOrZero(row, "section_type")
		agent := text(row, "agent")
		scanner := text(row, "scanner")
		kind := libraryKind(sectionType, agent)
		kinds[id] = kind

		details := map[string]string{
			"agent":        agent,
			"scanner":      scanner,
			"section_type": strconv.FormatInt(sectionType, 10),
		}
		if uuid := text(row, "uuid"); uuid != "" {
			details["uuid"] = uuid
		}
		libraryPaths := paths[id]
		if libraryPaths == nil {
			libraryPaths = []string{}
		}
		libraries = append(libraries, model.Library{
			ID:       plexID("library", id),
			Source:   plexSource(id),
			Name:     text(row, "name"),
			Kind:     kind,
			Language: text(row, "language"),
			Paths:    libraryPaths,
			Details:  details,
		})
		return nil
	}); err != nil {
		return nil, nil, fmt.Errorf("leyendo bibliotecas de Plex: %w", err)
	}
	report.Totals["libraries"] = int64(len(libraries))
	return libraries, kinds, nil
}

// libraryKind traduce section_type y agent a LibraryKind.
func libraryKind(sectionType int64, agent string) model.LibraryKind {
	switch sectionType {
	case 1:
		if agent == "com.plexapp.agents.none" || agent == "tv.plex.agents.none" {
			return model.LibraryVideos
		}
		return model.LibraryMovies
	case 2:
		return model.LibraryShows
	case 8:
		return model.LibraryMusic
	case 13:
		return model.LibraryPhotos
	default:
		return model.LibraryOther
	}
}
