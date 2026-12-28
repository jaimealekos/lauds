// Pruebas de construcción de cine.db.
package cine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBuildInfoYProgreso(t *testing.T) {
	binary := sqliteBinary(t)
	tmp := t.TempDir()
	source := filepath.Join(tmp, "src")
	writeFixture(t, source, fullFixture())
	db := filepath.Join(tmp, "cine.db")

	var progress []string
	before := time.Now().UTC().Add(-time.Minute)
	info, err := Build(context.Background(), BuildOptions{
		SQLite:    binary,
		DBPath:    db,
		SourceDir: source,
		Progress:  func(msg string) { progress = append(progress, msg) },
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if info.Titles != 8 || info.People != 6 || info.Credits != 21 {
		t.Fatalf("recuentos = %d/%d/%d; se esperaban 8/6/21", info.Titles, info.People, info.Credits)
	}
	if info.BuiltAt.Before(before) || info.BuiltAt.After(time.Now().UTC().Add(time.Minute)) {
		t.Errorf("BuiltAt = %v; no es reciente", info.BuiltAt)
	}
	wantSource := time.Date(2026, 12, 18, 10, 20, 30, 0, time.UTC)
	if !info.SourceAt.Equal(wantSource) {
		t.Errorf("SourceAt = %v; se esperaba %v", info.SourceAt, wantSource)
	}
	wantProgress := []string{"importando", "índices", "comprobando", "lista"}
	if len(progress) != len(wantProgress) {
		t.Fatalf("Progress = %v; se esperaba %v", progress, wantProgress)
	}
	for i := range wantProgress {
		if progress[i] != wantProgress[i] {
			t.Errorf("Progress[%d] = %q; se esperaba %q", i, progress[i], wantProgress[i])
		}
	}
	if _, err := os.Stat(db + ".nuevo"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("cine.db.nuevo debía no existir; Stat devolvió %v", err)
	}

	stored, err := Open(db, binary).Info(context.Background())
	if err != nil {
		t.Fatalf("Info guardada: %v", err)
	}
	if stored.Titles != info.Titles || stored.People != info.People || stored.Credits != info.Credits {
		t.Errorf("Info guardada = %+v; se esperaba %+v", stored, info)
	}
	if !stored.BuiltAt.Equal(info.BuiltAt) || !stored.SourceAt.Equal(info.SourceAt) {
		t.Errorf("fechas guardadas = %v/%v; se esperaban %v/%v",
			stored.BuiltAt, stored.SourceAt, info.BuiltAt, info.SourceAt)
	}
}

func TestBuildEncogidaYMinRatio(t *testing.T) {
	binary := sqliteBinary(t)
	tmp := t.TempDir()
	sourceFull := filepath.Join(tmp, "full")
	writeFixture(t, sourceFull, fullFixture())
	sourceHalf := filepath.Join(tmp, "half")
	writeFixture(t, sourceHalf, halfFixture())
	db := filepath.Join(tmp, "cine.db")

	if _, err := Build(context.Background(), BuildOptions{
		SQLite: binary, DBPath: db, SourceDir: sourceFull,
	}); err != nil {
		t.Fatalf("Build completa: %v", err)
	}
	store := Open(db, binary)

	_, err := Build(context.Background(), BuildOptions{
		SQLite: binary, DBPath: db, SourceDir: sourceHalf,
	})
	if !errors.Is(err, ErrShrunk) {
		t.Fatalf("Build encogida: err = %v; se esperaba ErrShrunk", err)
	}
	if !strings.Contains(err.Error(), "frente a") {
		t.Errorf("error de encogimiento sin cifras comparadas: %v", err)
	}
	info, err := store.Info(context.Background())
	if err != nil {
		t.Fatalf("Info tras ErrShrunk: %v", err)
	}
	if info.Titles != 8 || info.People != 6 || info.Credits != 21 {
		t.Errorf("la base cambió tras ErrShrunk: %+v", info)
	}
	if _, err := store.Person(context.Background(), "nm0000206"); err != nil {
		t.Errorf("la base anterior debía seguir respondiendo: %v", err)
	}
	if _, err := os.Stat(db + ".nuevo"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("tras ErrShrunk no debía quedar cine.db.nuevo; Stat devolvió %v", err)
	}

	if _, err := Build(context.Background(), BuildOptions{
		SQLite: binary, DBPath: db, SourceDir: sourceHalf, MinRatio: 0.4,
	}); err != nil {
		t.Fatalf("Build con MinRatio 0,4: %v", err)
	}
	info, err = store.Info(context.Background())
	if err != nil {
		t.Fatalf("Info tras MinRatio 0,4: %v", err)
	}
	if info.Titles != 4 || info.People != 6 || info.Credits != 12 {
		t.Errorf("Info tras MinRatio 0,4 = %+v; se esperaba 4/6/12", info)
	}
	if _, err := store.Title(context.Background(), "tt0234215"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Title tras sustituir = %v; se esperaba ErrNotFound", err)
	}
}

func TestBuildSinMeta(t *testing.T) {
	binary := sqliteBinary(t)
	tmp := t.TempDir()
	source := filepath.Join(tmp, "src")
	if err := os.MkdirAll(source, 0o755); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(tmp, "cine.db")
	_, err := Build(context.Background(), BuildOptions{
		SQLite: binary, DBPath: db, SourceDir: source,
	})
	if !errors.Is(err, ErrNoMeta) {
		t.Fatalf("Build sin meta.json: err = %v; se esperaba ErrNoMeta", err)
	}
	if _, statErr := os.Stat(db + ".nuevo"); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("sin meta.json no debía quedar cine.db.nuevo; Stat devolvió %v", statErr)
	}
}

func TestBuildFallidaConservaBaseAnterior(t *testing.T) {
	binary := sqliteBinary(t)
	tmp := t.TempDir()
	goodSource := filepath.Join(tmp, "good")
	writeFixture(t, goodSource, fullFixture())
	db := filepath.Join(tmp, "cine.db")
	if _, err := Build(context.Background(), BuildOptions{
		SQLite: binary, DBPath: db, SourceDir: goodSource,
	}); err != nil {
		t.Fatalf("Build inicial: %v", err)
	}
	store := Open(db, binary)
	before, err := store.Info(context.Background())
	if err != nil {
		t.Fatalf("Info inicial: %v", err)
	}

	badSource := filepath.Join(tmp, "bad")
	data := fullFixture()
	data.titles = append(data.titles, data.titles[0])
	writeFixture(t, badSource, data)
	if _, err := Build(context.Background(), BuildOptions{
		SQLite: binary, DBPath: db, SourceDir: badSource,
	}); err == nil {
		t.Fatal("Build con fila rechazada debía fallar")
	}

	after, err := store.Info(context.Background())
	if err != nil {
		t.Fatalf("Info tras Build fallida: %v", err)
	}
	if after.Titles != before.Titles || after.People != before.People ||
		after.Credits != before.Credits || !after.BuiltAt.Equal(before.BuiltAt) {
		t.Errorf("la base previa cambió tras Build fallida: antes %+v, después %+v", before, after)
	}
	if _, err := store.Person(context.Background(), "nm0000206"); err != nil {
		t.Errorf("la base previa debía seguir respondiendo: %v", err)
	}
	if _, err := os.Stat(db + ".nuevo"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("tras la Build fallida no debía quedar cine.db.nuevo; Stat devolvió %v", err)
	}
}

func TestBuildBorraJournalHuerfano(t *testing.T) {
	binary := sqliteBinary(t)
	tmp := t.TempDir()
	source := filepath.Join(tmp, "src")
	writeFixture(t, source, fullFixture())
	db := filepath.Join(tmp, "cine.db")
	journal := db + ".nuevo-journal"
	if err := os.WriteFile(journal, []byte("restos de una construcción cortada"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Build(context.Background(), BuildOptions{
		SQLite: binary, DBPath: db, SourceDir: source,
	}); err != nil {
		t.Fatalf("Build con journal huérfano: %v", err)
	}
	if _, err := os.Stat(journal); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("el journal huérfano debía borrarse; Stat devolvió %v", err)
	}
}

func TestBuildRutaConCaracteresDeURI(t *testing.T) {
	binary := sqliteBinary(t)
	tmp := t.TempDir()
	source := filepath.Join(tmp, "src")
	writeFixture(t, source, fullFixture())
	db := filepath.Join(tmp, "ci?ne#1%.db")
	if _, err := Build(context.Background(), BuildOptions{
		SQLite: binary, DBPath: db, SourceDir: source,
	}); err != nil {
		t.Fatalf("Build con ?#%% en la ruta: %v", err)
	}
	store := Open(db, binary)
	if _, err := store.Info(context.Background()); err != nil {
		t.Errorf("Info con ?#%% en la ruta: %v", err)
	}
	if _, err := store.Title(context.Background(), "tt0133093"); err != nil {
		t.Errorf("Title con ?#%% en la ruta: %v", err)
	}
}

func TestBuildFilaRechazada(t *testing.T) {
	binary := sqliteBinary(t)
	tmp := t.TempDir()
	source := filepath.Join(tmp, "src")
	data := fullFixture()
	// Un id de título repetido no pasa la clave primaria de titles.
	data.titles = append(data.titles, data.titles[0])
	writeFixture(t, source, data)
	db := filepath.Join(tmp, "cine.db")

	_, err := Build(context.Background(), BuildOptions{
		SQLite: binary, DBPath: db, SourceDir: source,
	})
	if err == nil {
		t.Fatal("Build con una fila rechazada debía devolver error")
	}
	lower := strings.ToLower(err.Error())
	if !strings.Contains(lower, "unique") && !strings.Contains(lower, "constraint") {
		t.Errorf("el error no trae el mensaje de sqlite3: %v", err)
	}
	if _, statErr := os.Stat(db + ".nuevo"); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("tras el error no debía quedar cine.db.nuevo; Stat devolvió %v", statErr)
	}
	if _, statErr := os.Stat(db); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("tras el error no debía existir cine.db; Stat devolvió %v", statErr)
	}
}
