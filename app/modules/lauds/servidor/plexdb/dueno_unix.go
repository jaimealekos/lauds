//go:build !windows

package plexdb

import (
	"fmt"
	"os"
	"syscall"
)

// duenoReal devuelve el uid del fichero; si no existe, el error cumple
// errors.Is(err, fs.ErrNotExist).
func duenoReal(ruta string) (int, error) {
	fi, err := os.Stat(ruta)
	if err != nil {
		return 0, err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, fmt.Errorf("no se pudo leer el dueño de %s", ruta)
	}
	return int(st.Uid), nil
}

// uidActual es el uid del proceso de lauds.
func uidActual() int {
	return os.Getuid()
}
