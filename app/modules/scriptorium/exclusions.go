// Exentos del análisis de compresión: fichero en disco y rutas HTTP.
package scriptorium

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"lauds/modules/scriptorium/compression"
)

const (
	exclusionsFileName = "exclusions.json"
	maxExclusionsBody  = 1 << 20
)

func emptyExclusions() compression.Exclusions {
	return compression.Exclusions{
		Libraries: []string{},
		Folders:   []string{},
		Names:     []string{},
	}
}

func cloneExclusions(e compression.Exclusions) compression.Exclusions {
	return compression.Exclusions{
		Libraries: append([]string{}, e.Libraries...),
		Folders:   append([]string{}, e.Folders...),
		Names:     append([]string{}, e.Names...),
	}
}

// loadExclusions lee <DataDir>/exclusions.json y lo guarda en el módulo.
func (m *Module) loadExclusions(dataDir string) error {
	filePath := filepath.Join(dataDir, exclusionsFileName)
	loaded, err := readExclusionsFile(filePath)
	if err != nil {
		return err
	}
	m.mu.Lock()
	m.exclusions = loaded
	m.exclusionsPath = filePath
	m.mu.Unlock()
	return nil
}

func readExclusionsFile(filePath string) (compression.Exclusions, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return emptyExclusions(), nil
		}
		return compression.Exclusions{}, fmt.Errorf(
			"scriptorium: no se pudo leer %s: %v; corrígelo o bórralo", filePath, err)
	}
	// Puntero para distinguir un "null" suelto, que no es un fichero válido.
	var e *compression.Exclusions
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&e); err != nil {
		return compression.Exclusions{}, fmt.Errorf(
			"scriptorium: %s no es un fichero de exentos válido (%v); corrígelo o bórralo", filePath, err)
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return compression.Exclusions{}, fmt.Errorf(
			"scriptorium: %s tiene datos sobrantes; corrígelo o bórralo", filePath)
	}
	if e == nil {
		return compression.Exclusions{}, fmt.Errorf(
			"scriptorium: %s no es un fichero de exentos válido (contiene null); corrígelo o bórralo", filePath)
	}
	cleaned, err := e.Clean()
	if err != nil {
		return compression.Exclusions{}, fmt.Errorf(
			"scriptorium: %s no es un fichero de exentos válido (%v); corrígelo o bórralo", filePath, err)
	}
	return cleaned, nil
}

func writeExclusionsFile(filePath string, e compression.Exclusions) error {
	dir := filepath.Dir(filePath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("scriptorium: no se pudo crear la carpeta %s: %v", dir, err)
	}
	data, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return fmt.Errorf("scriptorium: no se pudieron serializar los exentos: %v", err)
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(dir, "exclusions-*.tmp")
	if err != nil {
		return fmt.Errorf("scriptorium: no se pudo crear el temporal de exentos en %s: %v", dir, err)
	}
	tmpName := tmp.Name()
	fail := func(err error) error {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		return fail(fmt.Errorf("scriptorium: no se pudo escribir el temporal %s: %v", tmpName, err))
	}
	if err := tmp.Sync(); err != nil {
		return fail(fmt.Errorf("scriptorium: no se pudo volcar a disco el temporal %s: %v", tmpName, err))
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("scriptorium: no se pudo cerrar el temporal %s: %v", tmpName, err)
	}
	if err := os.Rename(tmpName, filePath); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("scriptorium: no se pudo guardar %s: %v", filePath, err)
	}
	return nil
}

func (m *Module) currentExclusions() compression.Exclusions {
	m.mu.Lock()
	e := m.exclusions
	m.mu.Unlock()
	return cloneExclusions(e)
}

func (m *Module) handleGetExclusions(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, m.currentExclusions())
}

func (m *Module) handlePutExclusions(w http.ResponseWriter, r *http.Request) {
	var req compression.Exclusions
	if r.Body != nil {
		r.Body = http.MaxBytesReader(w, r.Body, maxExclusionsBody)
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "el cuerpo de la petición supera el máximo de 1 MiB")
			return
		}
		writeError(w, http.StatusBadRequest, fmt.Sprintf("cuerpo JSON no válido: %v", err))
		return
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "cuerpo JSON no válido: sobran datos tras el objeto")
		return
	}
	cleaned, err := req.Clean()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if err := m.saveExclusions(cleaned); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cleaned)
}

// saveExclusions escribe las listas y, solo si ha ido bien, las pone en vigor.
func (m *Module) saveExclusions(e compression.Exclusions) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := writeExclusionsFile(m.exclusionsPath, e); err != nil {
		return err
	}
	m.exclusions = cloneExclusions(e)
	m.exclusionsGen++
	return nil
}
