// Orden migrar-configuracion: escribe lauds.json desde el config.json viejo.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"

	"lauds/cmd/lauds/internal/config"
)

// runMigrarConfiguracion ejecuta la orden migrar-configuracion.
func runMigrarConfiguracion(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("migrar-configuracion", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, usageText) }

	desde := fs.String("desde", defaultConfig, "fichero config.json viejo")
	hasta := fs.String("hasta", "", "fichero lauds.json nuevo")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "argumento sobrante: %s\n", fs.Arg(0))
		fs.Usage()
		return 2
	}
	if *hasta == "" {
		fmt.Fprintln(stderr, "error: falta -hasta; indica el fichero lauds.json que se creará")
		fs.Usage()
		return 2
	}
	if _, err := os.Stat(*desde); err != nil {
		fmt.Fprintf(stderr, "error: no se pudo leer %s: %v\n", *desde, err)
		return 2
	}
	old, err := config.Load(*desde)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	file, err := migrateConfig(&old, *desde, *hasta)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if err := writeLaudsFile(file, *hasta); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "migrar-configuracion: escrito %s desde %s\n", *hasta, *desde)
	return 0
}
