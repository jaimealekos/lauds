// Familias de sincronización de la base de cine: personas, repartos,
// créditos y repartos completos, con su documento del manifiesto.
package cinesync

import (
	"time"

	"lauds/common/syncpack"
	"lauds/modules/vigilia/cine"
)

// ExtensionName es la clave del manifiesto y de las extensiones de cine.
const ExtensionName = "cine"

type manifestCine struct {
	BuiltAt     string              `json:"built_at"`
	SourceAt    string              `json:"source_at"`
	Titles      int64               `json:"titles"`
	PeopleTotal int64               `json:"people_total"`
	People      []syncpack.ChunkRef `json:"people"`
	Casts       []syncpack.ChunkRef `json:"casts"`
	Credits     []syncpack.ChunkRef `json:"credits"`
	FullCasts   []syncpack.ChunkRef `json:"fullcasts"`
}

// Build construye la extensión "cine" del manifiesto con sus paquetes. lib o
// info nil devuelve una extensión con documento nulo.
func Build(lib *cine.Library, info *cine.Info, chunkRows int) (*syncpack.Extension, error) {
	if lib == nil || info == nil {
		return &syncpack.Extension{}, nil
	}
	chunks := make(map[string][]byte)
	var hashes []string
	peopleRefs, err := buildPeopleFamily(lib.People, chunkRows, chunks, &hashes)
	if err != nil {
		return nil, err
	}
	castsRefs, err := buildCastsFamily(lib.Casts, chunkRows, chunks, &hashes)
	if err != nil {
		return nil, err
	}
	creditsRefs, err := buildCreditsFamily(lib.Credits, lib.Titles, chunkRows, chunks, &hashes)
	if err != nil {
		return nil, err
	}
	fullCastsRefs, err := buildFullCastsFamily(lib.FullCasts, chunkRows, chunks, &hashes)
	if err != nil {
		return nil, err
	}
	doc := &manifestCine{
		BuiltAt:     info.BuiltAt.UTC().Format(time.RFC3339),
		SourceAt:    info.SourceAt.UTC().Format(time.RFC3339),
		Titles:      info.Titles,
		PeopleTotal: info.People,
		People:      peopleRefs,
		Casts:       castsRefs,
		Credits:     creditsRefs,
		FullCasts:   fullCastsRefs,
	}
	return &syncpack.Extension{Doc: doc, Hashes: hashes, Chunks: chunks}, nil
}

func buildPeopleFamily(
	people []cine.LibraryPerson,
	chunkRows int,
	chunks map[string][]byte,
	hashes *[]string,
) ([]syncpack.ChunkRef, error) {
	return syncpack.BuildKeyedFamily(
		"people", peopleColumns, len(people), chunkRows,
		func(i int) string { return people[i].ID },
		func(i, j int) bool { return people[i].ID < people[j].ID },
		func(i int) []any { return personRow(&people[i]) },
		chunks, hashes,
	)
}

func buildCastsFamily(
	casts []cine.Cast,
	chunkRows int,
	chunks map[string][]byte,
	hashes *[]string,
) ([]syncpack.ChunkRef, error) {
	return syncpack.BuildKeyedFamily(
		"casts", castsColumns, len(casts), chunkRows,
		func(i int) string { return casts[i].Title },
		func(i, j int) bool {
			a, b := &casts[i], &casts[j]
			if a.Title != b.Title {
				return a.Title < b.Title
			}
			return a.Order < b.Order
		},
		func(i int) []any { return castRow(&casts[i]) },
		chunks, hashes,
	)
}

func buildCreditsFamily(
	credits []cine.LibraryCredit,
	titles map[string]*cine.Title,
	chunkRows int,
	chunks map[string][]byte,
	hashes *[]string,
) ([]syncpack.ChunkRef, error) {
	return syncpack.BuildKeyedFamily(
		"credits", creditsColumns, len(credits), chunkRows,
		func(i int) string { return credits[i].Person },
		func(i, j int) bool { return credits[i].Person < credits[j].Person },
		func(i int) []any { return creditRow(&credits[i], titles[credits[i].Title]) },
		chunks, hashes,
	)
}

func buildFullCastsFamily(
	fullcasts []cine.FullCast,
	chunkRows int,
	chunks map[string][]byte,
	hashes *[]string,
) ([]syncpack.ChunkRef, error) {
	return syncpack.BuildKeyedFamily(
		"fullcasts", fullcastsColumns, len(fullcasts), chunkRows,
		func(i int) string { return fullcasts[i].Title },
		func(i, j int) bool {
			a, b := &fullcasts[i], &fullcasts[j]
			if a.Title != b.Title {
				return a.Title < b.Title
			}
			return a.Order < b.Order
		},
		func(i int) []any { return fullCastRow(&fullcasts[i]) },
		chunks, hashes,
	)
}
