//go:build windows

package plexdb

import "os"

// duenoReal comprueba que el fichero existe. Windows no tiene uid: devuelve 0
// y la comparación de dueños siempre casa.
func duenoReal(ruta string) (int, error) {
	if _, err := os.Stat(ruta); err != nil {
		return 0, err
	}
	return 0, nil
}

// uidActual no existe en Windows.
func uidActual() int {
	return -1
}
