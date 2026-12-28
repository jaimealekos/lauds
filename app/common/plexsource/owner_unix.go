//go:build unix

package plexsource

import (
	"fmt"
	"os"
	"syscall"
)

// ownerReal devuelve el uid del fichero; si no existe, el error cumple
// errors.Is(err, fs.ErrNotExist).
func ownerReal(path string) (int, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, fmt.Errorf("no se pudo leer el dueño de %s", path)
	}
	return int(st.Uid), nil
}

// currentUID es el uid del proceso actual.
func currentUID() int {
	return os.Getuid()
}
