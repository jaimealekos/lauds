package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Una base con el esquema actual y sin trabajo/ está al día; la misma base sin
// meta.schema (de la sexta entrega) obliga a reconstruir.
func TestCineUpToDateSchema(t *testing.T) {
	binary := sqliteBinary(t)
	dir := t.TempDir()
	db := filepath.Join(dir, "cine.db")
	workDir := filepath.Join(dir, "trabajo")
	buildCineFixtureDB(t, binary, db)

	sourceAt := time.Now().Add(-time.Hour).Truncate(time.Second)
	upToDate, err := cineUpToDate(context.Background(), binary, db, workDir, sourceAt, "")
	if err != nil {
		t.Fatal(err)
	}
	if !upToDate {
		t.Fatal("una base con el esquema actual debería estar al día")
	}

	cmd := exec.Command(binary, db)
	cmd.Stdin = strings.NewReader("DELETE FROM meta WHERE key = 'schema';\n")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sqlite3: %v: %s", err, out)
	}
	upToDate, err = cineUpToDate(context.Background(), binary, db, workDir, sourceAt, "")
	if err != nil {
		t.Fatal(err)
	}
	if upToDate {
		t.Fatal("una base sin meta.schema (esquema 1) no debería estar al día")
	}
}

func TestCineUpToDateSourceAtYTMDbFingerprint(t *testing.T) {
	binary := sqliteBinary(t)
	dir := t.TempDir()
	db := filepath.Join(dir, "cine.db")
	workDir := filepath.Join(dir, "trabajo")
	buildCineFixtureDB(t, binary, db)
	oldSource := time.Now().Add(-time.Hour).Truncate(time.Second)

	upToDate, err := cineUpToDate(context.Background(), binary, db, workDir, time.Now().Add(time.Hour).Truncate(time.Second), "")
	if err != nil {
		t.Fatal(err)
	}
	if upToDate {
		t.Fatal("una base con ficheros de IMDb anteriores a los bajados no debería estar al día")
	}

	cmd := exec.Command(binary, db)
	cmd.Stdin = strings.NewReader("INSERT OR REPLACE INTO meta VALUES ('tmdb_fingerprint', 'huella-1');\n")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sqlite3: %v: %s", err, out)
	}
	tmdbDir := filepath.Join(dir, "tmdb", "salida")
	if err := os.MkdirAll(tmdbDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeMeta := func(fingerprint string) {
		t.Helper()
		data := `{"updated_at":"2026-12-18T10:20:30Z","fingerprint":"` + fingerprint + `"}`
		if err := os.WriteFile(filepath.Join(tmdbDir, "meta.json"), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	writeMeta("huella-1")
	upToDate, err = cineUpToDate(context.Background(), binary, db, workDir, oldSource, tmdbDir)
	if err != nil {
		t.Fatal(err)
	}
	if !upToDate {
		t.Fatal("con la misma huella de TMDb la base debería estar al día")
	}

	writeMeta("huella-2")
	upToDate, err = cineUpToDate(context.Background(), binary, db, workDir, oldSource, tmdbDir)
	if err != nil {
		t.Fatal(err)
	}
	if upToDate {
		t.Fatal("con otra huella de TMDb la base no debería estar al día")
	}
}
