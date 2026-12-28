package procesado

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
)

// FirmaCarpeta resume los ficheros de una carpeta por nombre, tamaño y fecha de
// modificación, para saber si cambiaron desde que se calculó una propuesta. Es
// barata: no lee el contenido. La usan los trabajos para no repetir la
// propuesta de un disco que nadie tocó (T40).
func FirmaCarpeta(carpeta string) (string, error) {
	var lineas []string
	err := filepath.WalkDir(carpeta, func(ruta string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(carpeta, ruta)
		if err != nil {
			return err
		}
		lineas = append(lineas, fmt.Sprintf("%s|%d|%d", filepath.ToSlash(rel), info.Size(), info.ModTime().UnixNano()))
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(lineas)
	suma := sha1.Sum([]byte(strings.Join(lineas, "\n")))
	return hex.EncodeToString(suma[:]), nil
}
