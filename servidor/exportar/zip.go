// Package exportar prepara la descarga de «Exportar» de una playlist: los
// nombres de fichero de las pistas, la lista .m3u8, la cabecera
// Content-Disposition y el zip. El audio ya viene comprimido y una playlist
// pesa gigas, así que el zip va sin comprimir y en streaming: cada fichero se
// abre justo antes de escribirlo y se cierra antes de abrir el siguiente, y
// nada se guarda entero en memoria. No sabe de HTTP ni de Plex: quien llama da
// las entradas y el destino.
package exportar

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"time"
)

const (
	maximoBytesNombre = 0xFFFF    // TOPE_16: tope del nombre en UTF-8
	banderaUTF8       = 0x800     // bit 11: nombre en UTF-8
	tamanoTrozo       = 32 * 1024 // búfer de lectura, uno para todo el zip
)

// Entrada es un fichero del zip.
type Entrada struct {
	// Nombre dentro del zip, en UTF-8, de 65.535 bytes como mucho.
	Nombre string
	// Abrir da el contenido. EscribirZip la llama una vez, justo antes de
	// escribir los datos de la entrada y con la fuente anterior ya cerrada, y
	// le pasa su propio ctx. Devuelve un lector no nil o un error; si
	// devuelve error, ya ha cerrado lo que hubiera abierto.
	Abrir func(ctx context.Context) (io.ReadCloser, error)
}

// EscribirZip equivale a escribirZip: escribe en destino, en streaming, un zip
// sin comprimir con las entradas en orden y fecha como fecha de modificación
// de todas. No cierra destino. Si ctx termina, para y devuelve ctx.Err().
func EscribirZip(ctx context.Context, destino io.Writer, entradas []Entrada, fecha time.Time) error {
	err := escribirZip(ctx, destino, entradas, fecha)
	if err != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

// escribirZip hace el trabajo de EscribirZip. Nunca llama a Close del zip
// después de un error: el zip cortado tiene que quedar inválido, sin directorio
// central.
func escribirZip(ctx context.Context, destino io.Writer, entradas []Entrada, fecha time.Time) error {
	zw := zip.NewWriter(destino)
	trozo := make([]byte, tamanoTrozo)
	for _, e := range entradas {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if len(e.Nombre) > maximoBytesNombre {
			return fmt.Errorf("La entrada «%s» tiene un nombre de más de 65.535 bytes en UTF-8", e.Nombre)
		}
		// La cabecera local se escribe antes de abrir la fuente, como en Node.
		w, err := zw.CreateHeader(&zip.FileHeader{
			Name:     e.Nombre,
			Method:   zip.Store,
			Modified: fecha,
			Flags:    banderaUTF8,
		})
		if err != nil {
			return err
		}
		if err := copiarEntrada(ctx, w, e, trozo); err != nil {
			return err
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return zw.Close()
}

// copiarEntrada abre la fuente de una entrada, la vuelca en w y la cierra. Va
// aparte para que el defer cierre en cada entrada, no al final del zip.
func copiarEntrada(ctx context.Context, w io.Writer, e Entrada, trozo []byte) error {
	fuente, err := e.Abrir(ctx)
	if err != nil {
		return err
	}
	defer fuente.Close() // su error se ignora, como el destroy() de Node
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		n, errLectura := fuente.Read(trozo)
		if n > 0 {
			if _, err := w.Write(trozo[:n]); err != nil {
				return err
			}
		}
		if errLectura == io.EOF {
			return nil
		}
		if errLectura != nil {
			return errLectura
		}
	}
}
