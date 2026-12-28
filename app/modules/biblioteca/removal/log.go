// Escritura y lectura del registro JSON Lines de borrados.
package removal

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
)

// appendEntry añade una línea JSON al registro con O_APPEND y fsync.
func (r *Remover) appendEntry(e Entry) error {
	line, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("no se pudo codificar la entrada del registro: %w", err)
	}
	line = append(line, '\n')

	f, err := os.OpenFile(r.logPath, os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return fmt.Errorf("no se pudo abrir el registro %s: %w", r.logPath, err)
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return fmt.Errorf("no se pudo consultar el registro %s: %w", r.logPath, err)
	}
	if info.Size() > 0 {
		last := make([]byte, 1)
		if _, err := f.ReadAt(last, info.Size()-1); err != nil {
			_ = f.Close()
			return fmt.Errorf("no se pudo leer el final del registro %s: %w", r.logPath, err)
		}
		if last[0] != '\n' {
			line = append([]byte{'\n'}, line...)
		}
	}
	if _, err := f.Write(line); err != nil {
		_ = f.Close()
		return fmt.Errorf("no se pudo escribir en el registro %s: %w", r.logPath, err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return fmt.Errorf("no se pudo sincronizar el registro %s: %w", r.logPath, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("no se pudo cerrar el registro %s: %w", r.logPath, err)
	}
	return nil
}

// readEntries lee todas las entradas del registro en orden de escritura. Si
// el fichero no existe devuelve una lista vacía. Las líneas que no son JSON
// válido se ignoran avisando por el Logger.
func (r *Remover) readEntries() ([]Entry, error) {
	f, err := os.Open(r.logPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("no se pudo abrir el registro %s: %w", r.logPath, err)
	}
	defer f.Close()

	var entries []Entry
	reader := bufio.NewReader(f)
	for {
		line, readErr := reader.ReadBytes('\n')
		if len(line) > 0 {
			var e Entry
			if err := json.Unmarshal(line, &e); err != nil {
				r.logger.Printf("registro de borrados %s: línea no válida ignorada: %v", r.logPath, err)
			} else {
				entries = append(entries, e)
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			return nil, fmt.Errorf("no se pudo leer el registro %s: %w", r.logPath, readErr)
		}
	}
	return entries, nil
}
