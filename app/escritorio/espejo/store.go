// Almacén en disco del espejo: objetos por hash, actual.json atómico y limpieza.
package espejo

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

type catalogManifest struct {
	Version   string           `json:"version"`
	ReadAt    string           `json:"read_at"`
	Libraries []catalogLibrary `json:"libraries"`
	Widths    []int            `json:"widths"`
	Health    *catalogHealth   `json:"health"`
	Cine      *catalogCine     `json:"cine"`
}

type catalogHealth struct {
	Chunks []chunkRef `json:"chunks"`
}

type catalogCine struct {
	People    []chunkRef `json:"people"`
	Casts     []chunkRef `json:"casts"`
	Credits   []chunkRef `json:"credits"`
	Fullcasts []chunkRef `json:"fullcasts"`
}

type catalogLibrary struct {
	ID       string         `json:"id"`
	Name     string         `json:"name"`
	Kind     string         `json:"kind"`
	Counts   map[string]int `json:"counts"`
	Size     int64          `json:"size"`
	Top      []chunkRef     `json:"top"`
	Children []chunkRef     `json:"children"`
	Details  []chunkRef     `json:"details"`
}

type chunkRef struct {
	Hash string `json:"hash"`
	Rows int    `json:"rows"`
}

type webManifest struct {
	Version string            `json:"version"`
	Files   map[string]string `json:"files"`
}

type actualRecord struct {
	Catalog json.RawMessage `json:"catalog"`
	Web     json.RawMessage `json:"web"`
}

// packageBody es el cuerpo de un paquete del catálogo.
type packageBody struct {
	Family  string              `json:"family"`
	Library string              `json:"library"`
	Bucket  int                 `json:"bucket"`
	Cols    []string            `json:"cols"`
	Rows    [][]json.RawMessage `json:"rows"`
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (m *Mirror) actualPath() string {
	return filepath.Join(m.opts.DataDir, "actual.json")
}

func (m *Mirror) objectsRoot() string {
	return filepath.Join(m.opts.DataDir, "objetos")
}

func (m *Mirror) imagesRoot() string {
	return filepath.Join(m.opts.DataDir, "img")
}

func hashPrefix(hash string) string {
	if len(hash) > 2 {
		return hash[:2]
	}
	return hash
}

func (m *Mirror) objectPath(hash string) string {
	return filepath.Join(m.objectsRoot(), hashPrefix(hash), hash)
}

func (m *Mirror) thumbPath(width int, key string) string {
	return filepath.Join(m.imagesRoot(), fmt.Sprint(width), hashPrefix(key), key+".jpg")
}

func validPathPart(s string) bool {
	return s != "" && s != "." && s != ".." && !strings.ContainsAny(s, `/\`)
}

// writeAtomic escribe un temporal en la misma carpeta, hace fsync y renombra.
func writeAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+"-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	fail := func(err error) error {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		return fail(err)
	}
	if err := tmp.Chmod(perm); err != nil {
		return fail(err)
	}
	if err := tmp.Sync(); err != nil {
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

// cleanTemps borra los *.tmp que hayan quedado de un corte anterior.
func (m *Mirror) cleanTemps() {
	err := filepath.WalkDir(m.opts.DataDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			m.logger.Printf("espejo: leyendo %s al limpiar temporales: %v", path, walkErr)
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if strings.HasSuffix(d.Name(), ".tmp") {
			info, infoErr := d.Info()
			if infoErr != nil {
				m.logger.Printf("espejo: no se puede medir el temporal %s: %v", path, infoErr)
				return nil
			}
			// No se borran los temporales creados después de arrancar: puede
			// ser una escritura de una petición en curso.
			if info.ModTime().After(m.startedAt) {
				return nil
			}
			if rmErr := os.Remove(path); rmErr != nil {
				m.logger.Printf("espejo: no se puede borrar el temporal %s: %v", path, rmErr)
			}
		}
		return nil
	})
	if err != nil {
		m.logger.Printf("espejo: recorriendo %s al limpiar temporales: %v", m.opts.DataDir, err)
	}
}

// loadActual lee actual.json; si está roto lo aparta y arranca sin caché.
func (m *Mirror) loadActual() {
	path := m.actualPath()
	data, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			m.logger.Printf("espejo: leyendo actual.json: %v", err)
		}
		return
	}
	var rec actualRecord
	var cat catalogManifest
	var web webManifest
	ok := json.Unmarshal(data, &rec) == nil &&
		len(rec.Catalog) > 0 && len(rec.Web) > 0 &&
		json.Unmarshal(rec.Catalog, &cat) == nil &&
		json.Unmarshal(rec.Web, &web) == nil &&
		cat.Version != "" && web.Version != ""
	if !ok {
		m.logger.Printf("espejo: actual.json roto; se aparta como actual.json.roto y se arranca sin caché")
		roto := path + ".roto"
		if rmErr := os.Remove(roto); rmErr != nil && !os.IsNotExist(rmErr) {
			m.logger.Printf("espejo: no se puede borrar %s: %v", roto, rmErr)
		}
		if err := os.Rename(path, roto); err != nil {
			m.logger.Printf("espejo: no se puede renombrar actual.json roto: %v", err)
		}
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.catalogRaw = append([]byte(nil), rec.Catalog...)
	m.catalog = cat
	m.webRaw = append([]byte(nil), rec.Web...)
	m.web = web
	m.currentChunks = catalogChunkSet(cat)
	m.prevChunks = map[string]struct{}{}
	m.currentObjects = objectSet(cat, web)
	m.prevCatalogObjects = map[string]struct{}{}
	m.prevWebObjects = map[string]struct{}{}
	m.status.Version = cat.Version
	m.status.Web = web.Version
}

func (m *Mirror) saveActual(catalogRaw, webRaw []byte) error {
	rec := actualRecord{Catalog: json.RawMessage(catalogRaw), Web: json.RawMessage(webRaw)}
	data, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	return writeAtomic(m.actualPath(), data, 0o644)
}

func manifestRefs(cat catalogManifest, family string) []string {
	if family == "health" {
		var hashes []string
		if cat.Health != nil {
			for _, ref := range cat.Health.Chunks {
				if ref.Hash != "" {
					hashes = append(hashes, ref.Hash)
				}
			}
		}
		return hashes
	}
	if family == "people" || family == "casts" || family == "credits" || family == "fullcasts" {
		var hashes []string
		if cat.Cine != nil {
			var refs []chunkRef
			switch family {
			case "people":
				refs = cat.Cine.People
			case "casts":
				refs = cat.Cine.Casts
			case "credits":
				refs = cat.Cine.Credits
			case "fullcasts":
				refs = cat.Cine.Fullcasts
			}
			for _, ref := range refs {
				if ref.Hash != "" {
					hashes = append(hashes, ref.Hash)
				}
			}
		}
		return hashes
	}
	var hashes []string
	for _, lib := range cat.Libraries {
		var refs []chunkRef
		switch family {
		case "top":
			refs = lib.Top
		case "details":
			refs = lib.Details
		case "children":
			refs = lib.Children
		}
		for _, ref := range refs {
			if ref.Hash != "" {
				hashes = append(hashes, ref.Hash)
			}
		}
	}
	return hashes
}

func catalogChunkSet(cat catalogManifest) map[string]struct{} {
	set := make(map[string]struct{})
	for _, family := range []string{"top", "details", "health", "people", "casts", "children", "credits", "fullcasts"} {
		for _, h := range manifestRefs(cat, family) {
			set[h] = struct{}{}
		}
	}
	return set
}

func webHashSet(web webManifest) map[string]struct{} {
	set := make(map[string]struct{}, len(web.Files))
	for _, h := range web.Files {
		if h != "" {
			set[h] = struct{}{}
		}
	}
	return set
}

func objectSet(cat catalogManifest, web webManifest) map[string]struct{} {
	set := catalogChunkSet(cat)
	for h := range webHashSet(web) {
		set[h] = struct{}{}
	}
	return set
}

// faltanObjetos dice si falta en disco alguno de los objetos de cat y web.
func (m *Mirror) faltanObjetos(cat catalogManifest, web webManifest) bool {
	for hash := range objectSet(cat, web) {
		if !m.objectExists(hash) {
			return true
		}
	}
	return false
}

func (m *Mirror) objectExists(hash string) bool {
	if !validPathPart(hash) {
		return false
	}
	info, err := os.Stat(m.objectPath(hash))
	return err == nil && info.Mode().IsRegular()
}

func (m *Mirror) readObject(hash string) ([]byte, error) {
	if !validPathPart(hash) {
		return nil, fmt.Errorf("hash no válido: %q", hash)
	}
	return os.ReadFile(m.objectPath(hash))
}

func (m *Mirror) storeObject(hash string, data []byte) error {
	if !validPathPart(hash) {
		return fmt.Errorf("hash no válido: %q", hash)
	}
	return writeAtomic(m.objectPath(hash), data, 0o644)
}

// cleanupAfterSwitch borra los objetos que no están ni en la versión actual ni
// en la anterior, y llama a la limpieza de miniaturas si toca.
func (m *Mirror) cleanupAfterSwitch() {
	m.mu.RLock()
	keep := make(map[string]struct{}, len(m.currentObjects)+len(m.prevCatalogObjects)+len(m.prevWebObjects))
	for h := range m.currentObjects {
		keep[h] = struct{}{}
	}
	for h := range m.prevCatalogObjects {
		keep[h] = struct{}{}
	}
	for h := range m.prevWebObjects {
		keep[h] = struct{}{}
	}
	m.mu.RUnlock()

	root := m.objectsRoot()
	var toDelete []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			m.logger.Printf("espejo: leyendo %s al limpiar objetos: %v", path, walkErr)
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if _, ok := keep[d.Name()]; !ok {
			toDelete = append(toDelete, path)
		}
		return nil
	})
	if err != nil {
		m.logger.Printf("espejo: recorriendo %s al limpiar objetos: %v", root, err)
	}
	if len(toDelete) > 0 {
		m.objMu.Lock()
		for _, path := range toDelete {
			if rmErr := os.Remove(path); rmErr != nil {
				m.logger.Printf("espejo: no se puede borrar el objeto %s: %v", path, rmErr)
			}
		}
		m.objMu.Unlock()
	}

	m.cleanupThumbnailsIfNeeded()
}

// currentImageKeys devuelve las claves de miniatura de los paquetes top y
// children de la versión actual, en orden y sin repetir.
func (m *Mirror) currentImageKeys() []string {
	m.mu.RLock()
	cat := m.catalog
	m.mu.RUnlock()
	return m.imageKeysOf(cat)
}

func (m *Mirror) imageKeysOf(cat catalogManifest) []string {
	var hashes []string
	hashes = append(hashes, manifestRefs(cat, "top")...)
	hashes = append(hashes, manifestRefs(cat, "children")...)
	seen := make(map[string]struct{})
	var keys []string
	seenKeys := make(map[string]struct{})
	for _, hash := range hashes {
		if _, ok := seen[hash]; ok {
			continue
		}
		seen[hash] = struct{}{}
		data, err := m.readObject(hash)
		if err != nil {
			m.logger.Printf("espejo: paquete %s ilegible al leer miniaturas: %v", hash, err)
			continue
		}
		plain, err := gunzipBytes(data)
		if err != nil {
			m.logger.Printf("espejo: paquete %s con gzip roto: %v", hash, err)
			continue
		}
		var pkg packageBody
		if err := json.Unmarshal(plain, &pkg); err != nil {
			m.logger.Printf("espejo: paquete %s corrupto: %v", hash, err)
			continue
		}
		imgCol := -1
		for i, col := range pkg.Cols {
			if col == "img" {
				imgCol = i
				break
			}
		}
		if imgCol < 0 {
			continue
		}
		for _, row := range pkg.Rows {
			if imgCol >= len(row) {
				continue
			}
			var key string
			if err := json.Unmarshal(row[imgCol], &key); err != nil || key == "" {
				continue
			}
			if _, ok := seenKeys[key]; ok {
				continue
			}
			seenKeys[key] = struct{}{}
			keys = append(keys, key)
		}
	}
	return keys
}
