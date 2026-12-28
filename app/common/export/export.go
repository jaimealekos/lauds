// Escritura de una lectura completa de un servidor (`model.Snapshot`) en un
// directorio con un formato estable, reemplazando de forma atómica la
// exportación anterior.
package export

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"lauds/common/model"
)

// Write escribe s en dir. Primero escribe en el directorio hermano
// "<dir>.tmp-<pid>"; si todo va bien, borra dir (si existe) y renombra el
// temporal a dir. Si algo falla, borra el temporal y deja dir como estaba.
func Write(dir string, s *model.Snapshot) error {
	if s == nil {
		return errors.New("export.Write: snapshot nulo")
	}
	dir = filepath.Clean(dir)
	parent := filepath.Dir(dir)
	// El directorio padre puede no existir aún (primera exportación).
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return writeError(parent, err)
	}
	unlock, err := lockExport(dir)
	if err != nil {
		return err
	}
	defer unlock()
	if err := removeStaleDirs(dir); err != nil {
		return err
	}

	tmp := fmt.Sprintf("%s.tmp-%d", dir, os.Getpid())
	if err := os.Mkdir(tmp, 0o755); err != nil {
		return writeError(tmp, err)
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(tmp)
		}
	}()

	if err := writeAll(tmp, s); err != nil {
		return err
	}

	old := fmt.Sprintf("%s.old-%d", dir, os.Getpid())
	hadOld := false
	if _, err := os.Stat(dir); err == nil {
		if err := os.Rename(dir, old); err != nil {
			return writeError(dir, err)
		}
		hadOld = true
	} else if !os.IsNotExist(err) {
		return writeError(dir, err)
	}
	if err := os.Rename(tmp, dir); err != nil {
		if hadOld {
			if restoreErr := os.Rename(old, dir); restoreErr != nil {
				return writeError(old, fmt.Errorf("no se pudo restaurar %s tras fallo de renombrado (%v): %w", dir, err, restoreErr))
			}
		}
		return writeError(tmp, err)
	}
	if hadOld {
		if err := os.RemoveAll(old); err != nil {
			return writeError(old, err)
		}
	}
	if err := syncDir(parent); err != nil {
		return writeError(parent, err)
	}
	ok = true
	return nil
}

// lockExport serializa las exportaciones al mismo dir con un cerrojo de
// fichero; la función devuelta lo suelta.
func lockExport(dir string) (func(), error) {
	path := dir + ".lock"
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, writeError(path, err)
	}
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		_ = f.Close()
		return nil, writeError(path, err)
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, nil
}

// syncDir fuerza a disco los cambios del directorio tras los renombrados.
func syncDir(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	syncErr := f.Sync()
	closeErr := f.Close()
	if syncErr != nil {
		return syncErr
	}
	return closeErr
}

// reportFile es model.Report más la cabecera del snapshot.
type reportFile struct {
	model.Report
	Server model.Server `json:"server"`
	ReadAt time.Time    `json:"read_at"`
}

func writeAll(tmp string, s *model.Snapshot) error {
	libraries := nonNil(s.Libraries)
	collections := nonNil(s.Collections)
	playlists := nonNil(s.Playlists)
	users := nonNil(s.Users)

	files := []struct {
		name  string
		write func(string) error
	}{
		{"libraries.json", func(path string) error { return writeJSON(path, libraries) }},
		{"items.jsonl", func(path string) error { return writeJSONL(path, s.Items) }},
		{"collections.json", func(path string) error { return writeJSON(path, collections) }},
		{"playlists.json", func(path string) error { return writeJSON(path, playlists) }},
		{"users.json", func(path string) error { return writeJSON(path, users) }},
		{"user_states.jsonl", func(path string) error { return writeJSONL(path, s.UserStates) }},
		{"history.jsonl", func(path string) error { return writeJSONL(path, s.History) }},
		{"report.json", func(path string) error {
			return writeJSON(path, reportFile{Report: s.Report, Server: s.Server, ReadAt: s.ReadAt})
		}},
	}
	for _, f := range files {
		if err := f.write(filepath.Join(tmp, f.name)); err != nil {
			return err
		}
	}
	return nil
}

// nonNil devuelve s o una lista vacía si es nil, para que JSON escriba [] en
// lugar de null.
func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// writeJSON escribe v en path con sangría de 2 espacios, sin escapar HTML y
// con salto de línea final.
func writeJSON(path string, v any) error {
	f, err := os.Create(path)
	if err != nil {
		return writeError(path, err)
	}
	enc := json.NewEncoder(f)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		_ = f.Close()
		return writeError(path, err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return writeError(path, err)
	}
	if err := f.Close(); err != nil {
		return writeError(path, err)
	}
	return nil
}

// writeJSONL escribe cada elemento de items como una línea JSON.
func writeJSONL[T any](path string, items []T) error {
	f, err := os.Create(path)
	if err != nil {
		return writeError(path, err)
	}
	enc := json.NewEncoder(f)
	enc.SetEscapeHTML(false)
	for _, item := range items {
		if err := enc.Encode(item); err != nil {
			_ = f.Close()
			return writeError(path, err)
		}
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return writeError(path, err)
	}
	if err := f.Close(); err != nil {
		return writeError(path, err)
	}
	return nil
}

// removeStaleDirs borra los "<dir>.tmp-*" y "<dir>.old-*" huérfanos que
// quedaron de ejecuciones anteriores.
func removeStaleDirs(dir string) error {
	parent := filepath.Dir(dir)
	prefix := filepath.Base(dir)
	entries, err := os.ReadDir(parent)
	if err != nil {
		return writeError(parent, err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, prefix+".tmp-") || strings.HasPrefix(name, prefix+".old-") {
			path := filepath.Join(parent, name)
			if err := os.RemoveAll(path); err != nil {
				return writeError(path, err)
			}
		}
	}
	return nil
}

func writeError(path string, err error) error {
	return fmt.Errorf("no se pudo escribir la exportación en %s: %w", path, err)
}
