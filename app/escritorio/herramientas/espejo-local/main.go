// Arranca el espejo local (`lauds/escritorio/espejo`) contra un núcleo
// en Linux, para las pruebas de rendimiento con Playwright. No es la aplicación
// de escritorio: solo abre el espejo, imprime su dirección y espera hasta que
// se interrumpe.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"syscall"

	"lauds/escritorio/espejo"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

// run ejecuta la herramienta completa, separada de main para probarla sin
// señales reales. Devuelve el código de salida.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("espejo-local", flag.ContinueOnError)
	fs.SetOutput(stderr)
	nas := fs.String("nas", "", "URL del núcleo (http:// o https://)")
	datos := fs.String("datos", "", "carpeta de datos del espejo")
	escuchar := fs.String("escuchar", "127.0.0.1:0", "dirección de escucha; 127.0.0.1:0 elige un puerto libre")
	sondeo := fs.Duration("sondeo", 0, "intervalo de sondeo del manifiesto; 0 = 60 s")
	paralelo := fs.Int("paralelo", 0, "descargas simultáneas del espejo; 0 = 6")
	ancho := fs.Int("ancho", 0, "ancho de la precarga de miniaturas; 0 = el primero del manifiesto")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "espejo-local: argumento sobrante: %s\n", fs.Arg(0))
		return 2
	}
	if *nas == "" {
		fmt.Fprintln(stderr, "espejo-local: falta -nas <URL del núcleo>")
		return 2
	}
	if *datos == "" {
		fmt.Fprintln(stderr, "espejo-local: falta -datos <carpeta de datos>")
		return 2
	}

	logger := log.New(stderr, "", log.LstdFlags)
	m, err := espejo.New(espejo.Options{
		NASURL:     *nas,
		DataDir:    *datos,
		Listen:     *escuchar,
		Poll:       *sondeo,
		Parallel:   *paralelo,
		ThumbWidth: *ancho,
		Logger:     logger,
	})
	if err != nil {
		fmt.Fprintf(stderr, "espejo-local: %v\n", err)
		return 1
	}
	direccion, err := m.Start(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "espejo-local: %v\n", err)
		_ = m.Close()
		return 1
	}
	fmt.Fprintf(stdout, "espejo-local: escuchando en %s\n", direccion)
	<-ctx.Done()
	if err := m.Close(); err != nil {
		fmt.Fprintf(stderr, "espejo-local: no se pudo cerrar el espejo: %v\n", err)
		return 1
	}
	return 0
}
