package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"lauds/cmd/lauds/internal/config"
	"lauds/modules/vigilia/cine"
	"lauds/modules/vigilia/imdb"
	"lauds/modules/vigilia/tmdb"
)

// runCineActualizar ejecuta la orden cine-actualizar completa con el contexto
// dado.
func runCineActualizar(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("cine-actualizar", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, usageText) }

	configPath := fs.String("config", defaultConfig, "fichero de configuración JSON")
	force := fs.Bool("forzar", false, "reconstruye aunque los ficheros de IMDb no hayan cambiado")
	tmdbLimit := fs.Int("tmdb-limite", 0, "solo las N primeras películas de TMDb (0 = todas)")

	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "argumento sobrante: %s\n", fs.Arg(0))
		fs.Usage()
		return 2
	}

	cfg, err := loadConfigCompat(*configPath)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	if !cfg.Cine.Enabled {
		fmt.Fprintln(stderr, "error: la base de cine está desactivada en la configuración; activa cine.enabled para usar cine-actualizar")
		return 2
	}

	if err := updateCine(ctx, cfg, *force, *tmdbLimit, stdout, stderr); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	return 0
}

// updateCine baja los conjuntos de IMDb, actualiza TMDb si está activado,
// construye cine.db y borra los intermedios si todo sale bien.
func updateCine(ctx context.Context, cfg config.Config, force bool, tmdbLimit int, stdout, stderr io.Writer) error {
	lock, err := lockCine(cfg.Cine.Dir)
	if err != nil {
		return err
	}
	defer lock.Close()

	imdbDir := filepath.Join(cfg.Cine.Dir, "imdb")
	downloader := imdb.Downloader{BaseURL: cfg.Cine.BaseURL, Dir: imdbDir}
	fetched, err := downloader.Fetch(ctx)
	if err != nil {
		return err
	}

	progress := func(msg string) {
		fmt.Fprintf(stdout, "%s %s\n", time.Now().Format("15:04:05"), msg)
	}

	tmdbChanged := false
	if cfg.Cine.TMDb.Enabled {
		itemsPath := filepath.Join(cfg.ExportDir, "items.jsonl")
		movies, err := tmdb.LibraryMovies(itemsPath)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				fmt.Fprintln(stdout, "TMDb: aún no hay exportación de la biblioteca; se omite")
			} else {
				fmt.Fprintf(stderr, "error: TMDb: %v; se sigue sin TMDb\n", err)
			}
		} else {
			report, err := tmdb.Update(ctx, tmdb.Options{
				BaseURL:   cfg.Cine.TMDb.BaseURL,
				ImageURL:  cfg.Cine.TMDb.ImageURL,
				TokenPath: cfg.Cine.TMDbTokenPath(),
				Dir:       filepath.Join(cfg.Cine.Dir, "tmdb"),
				RPS:       cfg.Cine.TMDb.RPS,
				Refresh:   time.Duration(cfg.Cine.TMDb.Refresh),
				Limit:     tmdbLimit,
				Progress:  progress,
			}, movies)
			if ctx.Err() != nil {
				return fmt.Errorf("cine-actualizar interrumpido: %w", ctx.Err())
			}
			switch {
			case err == nil:
				tmdbChanged = report.Changed
			case errors.Is(err, tmdb.ErrNoToken):
				fmt.Fprintf(stdout, "TMDb: sin token en %s; se omite\n", cfg.Cine.TMDbTokenPath())
			default:
				fmt.Fprintf(stderr, "error: %v\n", err)
			}
		}
	}

	tmdbDir := ""
	tmdbSalida := filepath.Join(cfg.Cine.Dir, "tmdb", "salida")
	if info, err := os.Stat(tmdbSalida); err == nil && info.IsDir() {
		tmdbDir = tmdbSalida
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("no se pudo comprobar %s: %w", tmdbSalida, err)
	}

	dbPath := filepath.Join(cfg.Cine.Dir, "cine.db")
	workDir := filepath.Join(cfg.Cine.Dir, "trabajo")
	if !fetched.Changed && !tmdbChanged && !force {
		upToDate, err := cineUpToDate(ctx, cfg.SQLite, dbPath, workDir, fetched.SourceAt, tmdbDir)
		if err != nil {
			return err
		}
		if upToDate {
			fmt.Fprintln(stdout, "base de cine al día")
			return nil
		}
	}

	if _, err := imdb.Convert(ctx, imdbDir, workDir, progress); err != nil {
		return err
	}
	if _, err := cine.Build(ctx, cine.BuildOptions{
		SQLite:    cfg.SQLite,
		DBPath:    dbPath,
		SourceDir: workDir,
		TMDbDir:   tmdbDir,
		MinRatio:  cfg.Cine.MinRatio,
		Progress:  progress,
	}); err != nil {
		return err
	}
	if err := os.RemoveAll(workDir); err != nil {
		return fmt.Errorf("no se pudo borrar %s: %w", workDir, err)
	}
	return nil
}

// lockCine toma el cerrojo exclusivo de cine-actualizar en el directorio de
// cine. El cerrojo se mantiene mientras el descriptor siga abierto.
func lockCine(dir string) (*os.File, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("no se pudo crear %s: %w", dir, err)
	}
	path := filepath.Join(dir, "cine-actualizar.lock")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, fmt.Errorf("no se pudo abrir %s: %w", path, err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return nil, fmt.Errorf("ya hay otra cine-actualizar en marcha sobre %s; espera a que acabe", dir)
		}
		return nil, fmt.Errorf("no se pudo bloquear %s: %w", path, err)
	}
	return f, nil
}

// cineUpToDate dice si no hace falta reconstruir aunque IMDb no haya cambiado:
// cine.db existe con el esquema actual, se construyó con ficheros de IMDb al
// menos tan recientes como los bajados, coincide con la huella de la salida de
// TMDb si existe y no queda trabajo/. Si trabajo/ sigue ahí, la última
// construcción no terminó (trabajo/ solo se borra al acabar bien), y la base no
// corresponde a los ficheros ya bajados. Con un esquema viejo se reconstruye
// desde los ficheros de IMDb ya bajados, sin descargar.
func cineUpToDate(ctx context.Context, sqlite, dbPath, workDir string, sourceAt time.Time, tmdbDir string) (bool, error) {
	if _, err := os.Stat(dbPath); errors.Is(err, os.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, fmt.Errorf("no se pudo comprobar %s: %w", dbPath, err)
	}
	info, err := cine.Open(dbPath, sqlite).Info(ctx)
	if err != nil {
		return false, err
	}
	if info.Schema != cine.SchemaVersion {
		return false, nil
	}
	if info.SourceAt.Unix() < sourceAt.Truncate(time.Second).Unix() {
		return false, nil
	}
	if tmdbDir != "" {
		fingerprint, ok, err := tmdbOutputFingerprint(tmdbDir)
		if err != nil {
			return false, err
		}
		if !ok {
			fingerprint = ""
		}
		if fingerprint != info.TMDbFingerprint {
			return false, nil
		}
	}
	if _, err := os.Stat(workDir); errors.Is(err, os.ErrNotExist) {
		return true, nil
	} else if err != nil {
		return false, fmt.Errorf("no se pudo comprobar %s: %w", workDir, err)
	}
	return false, nil
}

// tmdbOutputFingerprint lee la huella de meta.json en la salida de TMDb.
func tmdbOutputFingerprint(dir string) (string, bool, error) {
	path := filepath.Join(dir, "meta.json")
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("no se pudo leer %s: %w", path, err)
	}
	var meta struct {
		Fingerprint string `json:"fingerprint"`
	}
	if err := json.Unmarshal(data, &meta); err != nil {
		return "", false, fmt.Errorf("%s no es válido: %w", path, err)
	}
	return meta.Fingerprint, true, nil
}
