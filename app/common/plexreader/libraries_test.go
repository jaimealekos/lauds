// Lectura de bibliotecas.
package plexreader

import (
	"context"
	"testing"

	"lauds/common/model"
)

func TestLibrariesKindAndPaths(t *testing.T) {
	dbPath, runner := fixtureDB(t)
	snapshot, err := Read(context.Background(), runner, dbPath)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(snapshot.Libraries) != 4 {
		t.Fatalf("bibliotecas = %d; se esperaban 4", len(snapshot.Libraries))
	}
	wantKinds := []model.LibraryKind{
		model.LibraryMovies, model.LibraryShows, model.LibraryMusic, model.LibraryVideos,
	}
	for i, want := range wantKinds {
		if snapshot.Libraries[i].Kind != want {
			t.Errorf("biblioteca %d (%s): kind = %q; se esperaba %q",
				i, snapshot.Libraries[i].Name, snapshot.Libraries[i].Kind, want)
		}
	}
	paths := snapshot.Libraries[0].Paths
	if len(paths) != 2 || paths[0] != "/pelis/primera" || paths[1] != "/pelis/segunda" {
		t.Fatalf("Paths = %v; se esperaba [/pelis/primera /pelis/segunda]", paths)
	}
}
