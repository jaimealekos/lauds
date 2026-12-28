// Borrado definitivo de la copia que sobra de una película duplicada, con las
// comprobaciones de seguridad previas y registro de lo borrado.
package removal

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"lauds/common/model"
	"lauds/modules/biblioteca/health"
)

// Options configura el módulo removal.
type Options struct {
	LogPath string      // registro JSON Lines de borrados; obligatorio
	Logger  *log.Logger // nil = log.Default()
}

// Request pide borrar una versión concreta de un grupo de duplicados.
type Request struct {
	GroupID string   `json:"group_id"` // Group.ID del hallazgo de duplicado
	MediaID string   `json:"media_id"` // versión que se borra
	Paths   []string `json:"paths"`    // rutas que la interfaz enseñó al usuario; tienen que coincidir exactamente
}

// Entry es una línea del registro de borrados.
type Entry struct {
	Time      time.Time `json:"time"`
	GroupID   string    `json:"group_id"`
	ItemID    string    `json:"item_id"`
	MediaID   string    `json:"media_id"`
	Title     string    `json:"title"`
	Path      string    `json:"path"`
	SizeBytes int64     `json:"size_bytes"`
	Result    string    `json:"result"` // "borrado" o "error: <motivo>"
}

var (
	ErrNotFound = errors.New("grupo o versión no encontrados en el informe vigente")
	ErrRejected = errors.New("la petición no pasa una comprobación de seguridad")
	ErrChanged  = errors.New("el fichero en disco no es el que se leyó")
)

// Remover borra ficheros de la biblioteca y lleva su registro.
type Remover struct {
	logPath string
	logger  *log.Logger
	mu      sync.Mutex
}

// New crea el Remover y la carpeta del registro si falta.
func New(opts Options) (*Remover, error) {
	if opts.LogPath == "" {
		return nil, errors.New("removal.New: LogPath vacío")
	}
	logger := opts.Logger
	if logger == nil {
		logger = log.Default()
	}
	dir := filepath.Dir(opts.LogPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("no se pudo crear la carpeta del registro %s: %w", dir, err)
	}
	return &Remover{logPath: opts.LogPath, logger: logger}, nil
}

// Delete comprueba la petición y borra las partes de la versión indicada.
func (r *Remover) Delete(snap *model.Snapshot, rep *health.Report, req Request) ([]Entry, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if err := validateRequestPaths(req.Paths); err != nil {
		return nil, err
	}

	group, ver, err := findGroupVersion(rep, req.GroupID, req.MediaID)
	if err != nil {
		return nil, err
	}

	// 2. Debe quedar otra versión completa en disco, sin ficheros compartidos.
	if err := ensureOtherVersion(group, req.MediaID, ver); err != nil {
		return nil, err
	}

	// 3 y 4. La versión y sus rutas coinciden con la snapshot y están dentro
	// de alguna raíz de la biblioteca del elemento.
	item, media, resolved, err := checkSnapshotRequest(snap, ver, req)
	if err != nil {
		return nil, err
	}

	// 5. Cada ruta es un fichero normal del tamaño esperado.
	sizes, err := checkPartFiles(req.Paths, resolved, media)
	if err != nil {
		return nil, err
	}

	// Borrado y registro, ruta a ruta en orden.
	return r.deleteParts(item, req, resolved, sizes, group, ver)
}

// ensureOtherVersion comprueba que la versión a borrar está completa y que
// queda otra versión completa sin ficheros compartidos con ella.
func ensureOtherVersion(group *health.Group, mediaID string, ver health.Version) error {
	if !versionComplete(ver.Paths) {
		return fmt.Errorf("la versión que se quiere borrar ya no está completa en disco: %w", ErrRejected)
	}
	deletedPaths, err := resolvedPathSet(ver.Paths)
	if err != nil {
		return fmt.Errorf("no se pudieron resolver las rutas de la versión que se quiere borrar: %w", ErrRejected)
	}
	deletedInfos, err := statPaths(ver.Paths)
	if err != nil {
		return fmt.Errorf("no se pudieron comprobar las rutas de la versión que se quiere borrar: %w", ErrRejected)
	}
	otherComplete := false
	for _, v := range group.Versions {
		if v.MediaID == mediaID {
			continue
		}
		if !versionComplete(v.Paths) {
			continue
		}
		otherPaths, err := resolvedPathSet(v.Paths)
		if err != nil {
			continue
		}
		if sharesAnyPath(deletedPaths, otherPaths) {
			continue
		}
		otherInfos, err := statPaths(v.Paths)
		if err != nil {
			continue
		}
		if sharesAnyFile(deletedInfos, otherInfos) {
			continue
		}
		otherComplete = true
		break
	}
	if !otherComplete {
		return fmt.Errorf("no se borra la única copia que queda: %w", ErrRejected)
	}
	return nil
}

// checkSnapshotRequest comprueba que la versión y sus rutas coinciden con la
// snapshot y que cada ruta queda dentro de una raíz de la biblioteca.
func checkSnapshotRequest(snap *model.Snapshot, ver health.Version, req Request) (*model.Item, *model.MediaVersion, []string, error) {
	item, media, err := findSnapshotVersion(snap, ver.ItemID, req.MediaID)
	if err != nil {
		return nil, nil, nil, err
	}
	partPaths := make([]string, len(media.Parts))
	for i, p := range media.Parts {
		partPaths[i] = p.Path
	}
	if !samePaths(partPaths, req.Paths) {
		return nil, nil, nil, fmt.Errorf("las rutas no coinciden con las de la última lectura: %w", ErrRejected)
	}
	roots := libraryRoots(snap, item.LibraryID)
	resolved := make([]string, len(req.Paths))
	for i, path := range req.Paths {
		rp, ok := pathWithinRoots(path, roots)
		if !ok {
			return nil, nil, nil, fmt.Errorf("la ruta %s queda fuera de las carpetas de la biblioteca: %w", path, ErrRejected)
		}
		resolved[i] = rp
	}
	return item, media, resolved, nil
}

// checkPartFiles comprueba que cada ruta resuelta es un fichero normal del
// tamaño esperado y devuelve sus tamaños.
func checkPartFiles(paths, resolved []string, media *model.MediaVersion) ([]int64, error) {
	sizes := make([]int64, len(paths))
	for i, path := range paths {
		info, err := os.Lstat(resolved[i])
		if err != nil {
			return nil, fmt.Errorf("no se pudo comprobar %s: %w", path, ErrChanged)
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%s no es un fichero normal: %w", path, ErrChanged)
		}
		if clean := filepath.Clean(path); clean != resolved[i] {
			if rawInfo, err := os.Lstat(clean); err == nil && rawInfo.Mode()&os.ModeSymlink != 0 {
				return nil, fmt.Errorf("%s es un enlace simbólico: %w", path, ErrChanged)
			}
		}
		if part := media.Parts[i]; part.SizeBytes != nil && info.Size() != *part.SizeBytes {
			return nil, fmt.Errorf("el tamaño de %s cambió desde la lectura: %w", path, ErrChanged)
		}
		sizes[i] = info.Size()
	}
	return sizes, nil
}

// deleteParts borra las partes en orden y registra cada entrada.
func (r *Remover) deleteParts(item *model.Item, req Request, resolved []string, sizes []int64, group *health.Group, ver health.Version) ([]Entry, error) {
	// Se repite justo antes de borrar por si otra copia apareció o cambió entre
	// las comprobaciones iniciales y el primer borrado.
	if err := ensureOtherVersion(group, req.MediaID, ver); err != nil {
		return nil, err
	}
	entries := make([]Entry, 0, len(req.Paths))
	for i, path := range req.Paths {
		entry := Entry{
			Time:      time.Now(),
			GroupID:   req.GroupID,
			ItemID:    item.ID,
			MediaID:   req.MediaID,
			Title:     item.Title,
			Path:      path,
			SizeBytes: sizes[i],
		}
		if err := os.Remove(resolved[i]); err != nil {
			entry.Result = "error: " + err.Error()
			if logErr := r.appendEntry(entry); logErr != nil {
				r.logger.Printf("no se pudo registrar el error de borrado de %s: %v", path, logErr)
			}
			entries = append(entries, entry)
			return entries, fmt.Errorf("no se pudo borrar %s: %w", resolved[i], err)
		}
		entry.Result = "borrado"
		if err := r.appendEntry(entry); err != nil {
			entries = append(entries, entry)
			return entries, fmt.Errorf("no se pudo registrar el borrado de %s: %w", path, err)
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

func validateRequestPaths(paths []string) error {
	seen := make(map[string]bool, len(paths))
	for _, path := range paths {
		for _, part := range strings.Split(filepath.ToSlash(path), "/") {
			if part == ".." {
				return fmt.Errorf("la ruta %s contiene un componente ..: %w", path, ErrRejected)
			}
		}
		if seen[path] {
			return fmt.Errorf("la ruta %s está repetida: %w", path, ErrRejected)
		}
		seen[path] = true
	}
	return nil
}

func resolvedPathSet(paths []string) (map[string]bool, error) {
	set := make(map[string]bool, len(paths))
	for _, p := range paths {
		resolved, err := filepath.EvalSymlinks(filepath.Clean(p))
		if err != nil {
			return nil, err
		}
		set[resolved] = true
	}
	return set, nil
}

func sharesAnyPath(a, b map[string]bool) bool {
	for p := range a {
		if b[p] {
			return true
		}
	}
	return false
}

func statPaths(paths []string) ([]os.FileInfo, error) {
	infos := make([]os.FileInfo, 0, len(paths))
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil {
			return nil, err
		}
		infos = append(infos, info)
	}
	return infos, nil
}

// sharesAnyFile compara por dispositivo e inodo, no por ruta: cubre montajes
// enlazados y enlaces duros del mismo fichero.
func sharesAnyFile(a, b []os.FileInfo) bool {
	for _, ai := range a {
		for _, bi := range b {
			if os.SameFile(ai, bi) {
				return true
			}
		}
	}
	return false
}

func findGroupVersion(rep *health.Report, groupID, mediaID string) (*health.Group, health.Version, error) {
	if rep != nil {
		for _, f := range rep.Findings {
			if f.Check != health.CheckDuplicate || f.Group == nil || f.Group.ID != groupID {
				continue
			}
			for _, v := range f.Group.Versions {
				if v.MediaID == mediaID {
					return f.Group, v, nil
				}
			}
			return nil, health.Version{}, fmt.Errorf("la versión %q no está en el grupo %q: %w", mediaID, groupID, ErrNotFound)
		}
	}
	return nil, health.Version{}, fmt.Errorf("no hay un grupo de duplicados con id %q: %w", groupID, ErrNotFound)
}

func versionComplete(paths []string) bool {
	if len(paths) == 0 {
		return false
	}
	for _, p := range paths {
		if _, err := os.Stat(p); err != nil {
			return false
		}
	}
	return true
}

func findSnapshotVersion(snap *model.Snapshot, itemID, mediaID string) (*model.Item, *model.MediaVersion, error) {
	if snap != nil {
		for i := range snap.Items {
			item := &snap.Items[i]
			if item.ID != itemID {
				continue
			}
			for j := range item.Media {
				if item.Media[j].ID == mediaID {
					return item, &item.Media[j], nil
				}
			}
			break
		}
	}
	return nil, nil, fmt.Errorf("la versión %q del elemento %q no está en la última lectura: %w", mediaID, itemID, ErrRejected)
}

func samePaths(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func libraryRoots(snap *model.Snapshot, libraryID string) []string {
	if snap == nil {
		return nil
	}
	for _, lib := range snap.Libraries {
		if lib.ID == libraryID {
			return lib.Paths
		}
	}
	return nil
}

func pathWithinRoots(path string, roots []string) (string, bool) {
	resolved, err := filepath.EvalSymlinks(filepath.Clean(path))
	if err != nil {
		return "", false
	}
	for _, root := range roots {
		resolvedRoot, err := filepath.EvalSymlinks(filepath.Clean(root))
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(resolvedRoot, resolved)
		if err != nil || filepath.IsAbs(rel) {
			continue
		}
		if rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return resolved, true
		}
	}
	return "", false
}

// Deleted devuelve las rutas con Result "borrado" del registro, sin repetir y
// en orden de aparición.
func (r *Remover) Deleted() ([]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	entries, err := r.readEntries()
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var paths []string
	for _, e := range entries {
		if e.Result != "borrado" || seen[e.Path] {
			continue
		}
		seen[e.Path] = true
		if _, err := os.Lstat(e.Path); err == nil {
			continue
		} else if !errors.Is(err, fs.ErrNotExist) {
			r.logger.Printf("removal: no se pudo comprobar si sigue borrada %s: %v", e.Path, err)
		}
		paths = append(paths, e.Path)
	}
	return paths, nil
}

// Entries devuelve las últimas limit entradas del registro, la más reciente
// primero.
func (r *Remover) Entries(limit int) ([]Entry, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	entries, err := r.readEntries()
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		return nil, nil
	}
	if limit > len(entries) {
		limit = len(entries)
	}
	out := make([]Entry, 0, limit)
	for i := len(entries) - 1; i >= len(entries)-limit; i-- {
		out = append(out, entries[i])
	}
	return out, nil
}
