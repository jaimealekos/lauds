package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sort"
	"strings"
	"syscall"
	"time"

	"lauds/common/export"
	"lauds/common/model"
	"lauds/common/plexreader"
	"lauds/common/plexsource"
	"lauds/common/sqlitecli"
)

const (
	defaultBase   = "/volume1/PlexMediaServer/AppData/Plex Media Server/Plug-in Support/Databases/com.plexapp.plugins.library.db"
	defaultWork   = "tmp"
	defaultExport = "exportacion/plex"
	defaultSQLite = "sqlite3"

	usageText = `Uso:
  bibliotecario leer-plex [-base RUTA] [-copia RUTA] [-trabajo DIR] [-salida DIR] [-sqlite PROGRAMA] [-conservar-copia]
  bibliotecario servir [-config RUTA] [-copia RUTA] [-escuchar DIRECCION] [-web DIR] [-portadas DIR]
  bibliotecario cine-actualizar [-config RUTA] [-forzar] [-tmdb-limite N]
  bibliotecario migrar-configuracion -desde config.json -hasta lauds.json

Parámetros de leer-plex:
  -base RUTA          base viva de Plex (por defecto ` + defaultBase + `)
  -copia RUTA         copia ya hecha; si se da, no se toca -base
  -trabajo DIR        directorio de la copia temporal (por defecto ` + defaultWork + `)
  -salida DIR         directorio de exportación (por defecto ` + defaultExport + `)
  -sqlite PROGRAMA    programa sqlite3 (por defecto ` + defaultSQLite + `)
  -conservar-copia    no borrar la copia temporal

Parámetros de servir:
  -config RUTA        fichero de configuración JSON (por defecto ` + defaultConfig + `)
  -copia RUTA         pisa plex_copy de la configuración
  -escuchar DIRECCION pisa listen de la configuración
  -web DIR            pisa web_dir de la configuración
  -portadas DIR       pisa plex_data_dir de la configuración (portadas de Plex)

Parámetros de cine-actualizar:
  -config RUTA        fichero de configuración JSON (por defecto ` + defaultConfig + `)
  -forzar             reconstruye aunque los ficheros de IMDb no hayan cambiado
  -tmdb-limite N      solo las N primeras películas de TMDb (0 = todas)
`
)

// readOptions reúne los parámetros de la lectura completa de Plex que
// comparten leer-plex y servir.
type readOptions struct {
	Base      string
	Snapshot  string
	WorkDir   string
	ExportDir string
	SQLite    string
	Keep      bool
}

// readPlex prepara la copia, lee Plex, exporta si ExportDir no está vacío y
// cierra la copia siempre.
func readPlex(ctx context.Context, opts readOptions) (snapshot *model.Snapshot, err error) {
	runner := sqlitecli.New(opts.SQLite)
	copied, err := plexsource.Prepare(ctx, runner, plexsource.Options{
		LivePath:     opts.Base,
		SnapshotPath: opts.Snapshot,
		WorkDir:      opts.WorkDir,
		Keep:         opts.Keep,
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

	if opts.ExportDir != "" {
		if err := export.Write(opts.ExportDir, snapshot); err != nil {
			return nil, err
		}
	}
	return snapshot, nil
}

// run es la orden entera, separada de main para probarla. Devuelve el código
// de salida.
func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usageText)
		return 2
	}
	switch args[0] {
	case "leer-plex":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
		defer stop()
		return runLeerPlex(ctx, args[1:], stdout, stderr)
	case "servir":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return runServir(ctx, args[1:], stdout, stderr)
	case "cine-actualizar":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return runCineActualizar(ctx, args[1:], stdout, stderr)
	case "migrar-configuracion":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return runMigrarConfiguracion(ctx, args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "subcomando desconocido: %s\n", args[0])
		fmt.Fprint(stderr, usageText)
		return 2
	}
}

// runLeerPlex ejecuta la orden leer-plex completa con el contexto dado.
func runLeerPlex(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	start := time.Now()

	fs := flag.NewFlagSet("leer-plex", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, usageText) }

	base := fs.String("base", defaultBase, "base viva de Plex")
	snapshotPath := fs.String("copia", "", "copia ya hecha; si se da, no se toca -base")
	workDir := fs.String("trabajo", defaultWork, "directorio de la copia temporal")
	exportDir := fs.String("salida", defaultExport, "directorio de exportación")
	sqlite := fs.String("sqlite", defaultSQLite, "programa sqlite3")
	keepCopy := fs.Bool("conservar-copia", false, "no borrar la copia temporal")

	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "argumento sobrante: %s\n", fs.Arg(0))
		fs.Usage()
		return 2
	}
	if *exportDir == "" {
		fmt.Fprintln(stderr, "error: -salida no puede estar vacío; indica un directorio de exportación")
		return 1
	}

	snapshot, err := readPlex(ctx, readOptions{
		Base:      *base,
		Snapshot:  *snapshotPath,
		WorkDir:   *workDir,
		ExportDir: *exportDir,
		SQLite:    *sqlite,
		Keep:      *keepCopy,
	})
	if snapshot != nil {
		writeSummary(stdout, snapshot, snapshot.Report.SourcePath, *exportDir, time.Since(start))
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	return 0
}

// writeSummary escribe por w el resumen legible de la lectura.
func writeSummary(w io.Writer, s *model.Snapshot, origin, exportPath string, elapsed time.Duration) {
	fmt.Fprintf(w, "Origen: %s\n", origin)
	fmt.Fprintf(w, "Versión del esquema: %s\n", s.Report.SchemaVersion)
	for _, lib := range s.Libraries {
		counts := s.Report.ItemsByLibrary[lib.ID]
		fmt.Fprintf(w, "Biblioteca %s (%s): %s\n", lib.Name, lib.Kind, formatCounts(counts))
	}
	fmt.Fprintf(w, "Totales: %s\n", formatCounts(s.Report.Totals))
	if len(s.Report.Skipped) > 0 {
		fmt.Fprintf(w, "Descartados: %s\n", formatCounts(s.Report.Skipped))
	}
	fmt.Fprintf(w, "Avisos: %d\n", len(s.Report.Warnings))
	fmt.Fprintf(w, "Exportación: %s\n", exportPath)
	fmt.Fprintf(w, "Tiempo total: %s\n", elapsed.Round(time.Millisecond))
}

// formatCounts formatea un mapa de cuentas por clave en orden alfabético.
func formatCounts(counts map[string]int64) string {
	if len(counts) == 0 {
		return "ninguno"
	}
	keys := make([]string, 0, len(counts))
	for key := range counts {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, fmt.Sprintf("%s=%d", key, counts[key]))
	}
	return strings.Join(parts, ", ")
}
