// Caché de portadas de biblioteca, índice de colores medios y resolución de
// las referencias de Plex a ficheros locales o URL.
package images

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"lauds/common/model"
)

const (
	defaultHTTPTimeout    = 10 * time.Second
	maxConcurrentGens     = 2
	failureTTL            = 10 * time.Minute
	tmpMaxAge             = time.Hour
	colorFlushInterval    = 30 * time.Second
	colorsFileName        = "colores.json"
	maxPregenFailureLines = 20
	minWidth              = 16
	maxWidth              = 2048
)

// Options configura un Store.
type Options struct {
	PlexDataDir string       // "/volume1/PlexMediaServer/AppData/Plex Media Server"
	CacheDir    string       // "/volume1/apps/bibliotecario/imagenes"; se crea si falta
	Widths      []int        // anchos permitidos, p. ej. []int{240, 480}; el primero es el de la pregeneración
	HTTPClient  *http.Client // para referencias http(s); nil = cliente con 10 s de tiempo límite
	Logger      *log.Logger  // nil = log.Default()
}

type origin struct {
	ref   string
	src   string
	isURL bool
}

type generationCall struct {
	done chan struct{}
	err  error
}

// Store mantiene el mapa de portadas de la snapshot actual, la caché en disco
// y el índice de colores medios.
type Store struct {
	plexDataDir  string
	cacheDir     string
	widths       []int
	widthSet     map[int]bool
	firstWidth   int
	client       *http.Client
	logger       *log.Logger
	onGenerate   func(key string)
	onReadSource func(path string)

	missingWriteMu sync.Mutex // ordena las escrituras de faltan.json
	sourcesMu      sync.RWMutex
	sources        map[string]http.Handler // prefijo de fichero → manejador
	mu             sync.RWMutex
	itemKeys       map[string]string
	known          map[string]origin
	order          []string
	colors         map[string]string
	colorsDirty    bool
	colorsVersion  uint64
	failed         map[string]time.Time
	missing        map[string]string
	generating     map[string]*generationCall
	downloading    map[string]*generationCall
	limit          chan struct{}
}

// New valida las opciones, crea CacheDir, limpia temporales antiguos y carga
// el índice de colores.
func New(opts Options) (*Store, error) {
	if opts.PlexDataDir == "" {
		return nil, fmt.Errorf("images.New: PlexDataDir %q no puede estar vacío", opts.PlexDataDir)
	}
	if opts.CacheDir == "" {
		return nil, fmt.Errorf("images.New: CacheDir %q no puede estar vacío", opts.CacheDir)
	}
	if len(opts.Widths) == 0 {
		return nil, fmt.Errorf("images.New: Widths %v no puede estar vacío", opts.Widths)
	}
	widthSet := make(map[int]bool, len(opts.Widths))
	for _, w := range opts.Widths {
		if w < minWidth || w > maxWidth {
			return nil, fmt.Errorf("images.New: Widths %v: %d fuera del rango %d..%d", opts.Widths, w, minWidth, maxWidth)
		}
		widthSet[w] = true
	}
	if err := os.MkdirAll(opts.CacheDir, 0o755); err != nil {
		return nil, fmt.Errorf("images.New: CacheDir %q no se puede crear: %w", opts.CacheDir, err)
	}
	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: defaultHTTPTimeout}
	}
	logger := opts.Logger
	if logger == nil {
		logger = log.Default()
	}
	widths := append([]int(nil), opts.Widths...)
	s := &Store{
		plexDataDir: opts.PlexDataDir,
		cacheDir:    opts.CacheDir,
		widths:      widths,
		widthSet:    widthSet,
		firstWidth:  widths[0],
		client:      client,
		logger:      logger,
		itemKeys:    map[string]string{},
		known:       map[string]origin{},
		colors:      map[string]string{},
		failed:      map[string]time.Time{},
		missing:     map[string]string{},
		generating:  map[string]*generationCall{},
		downloading: map[string]*generationCall{},
		sources:     map[string]http.Handler{},
		limit:       make(chan struct{}, maxConcurrentGens),
	}
	s.cleanStaleTmp()
	s.loadColors()
	s.loadMissing()
	return s, nil
}

// Update recalcula id → clave → origen para la snapshot, sin tocar el disco.
func (s *Store) Update(snap *model.Snapshot) {
	itemKeys := map[string]string{}
	known := map[string]origin{}
	var buckets [4][]string
	if snap != nil {
		byID := make(map[string]*model.Item, len(snap.Items))
		for i := range snap.Items {
			byID[snap.Items[i].ID] = &snap.Items[i]
		}
		for i := range snap.Items {
			item := &snap.Items[i]
			o, ok := resolveOrigin(item, byID, s.plexDataDir)
			if !ok {
				continue
			}
			key := coverKey(o)
			itemKeys[item.ID] = key
			if _, exists := known[key]; !exists {
				known[key] = o
			}
			buckets[orderBucket(item.Kind)] = append(buckets[orderBucket(item.Kind)], key)
		}
	}
	var order []string
	seen := make(map[string]bool, len(known))
	for _, bucket := range buckets {
		for _, key := range bucket {
			if seen[key] {
				continue
			}
			seen[key] = true
			order = append(order, key)
		}
	}
	s.mu.Lock()
	s.itemKeys = itemKeys
	s.known = known
	s.order = order
	pruned := s.pruneMissingLocked()
	s.mu.Unlock()
	if pruned {
		s.writeMissing()
	}
}

func orderBucket(kind model.ItemKind) int {
	switch kind {
	case model.KindMovie, model.KindShow, model.KindArtist, model.KindAlbum, model.KindVideo:
		return 0
	case model.KindSeason:
		return 1
	case model.KindEpisode:
		return 2
	default:
		return 3
	}
}

// AddSource registra un manejador para las peticiones /img/{w}/<prefix>...
// con h nil quita el prefijo. Un prefijo vacío se rechaza con error.
func (s *Store) AddSource(prefix string, h http.Handler) error {
	if prefix == "" {
		return errors.New("images.AddSource: el prefijo no puede estar vacío; indica el prefijo de fichero (por ejemplo \"tmdb-\")")
	}
	s.sourcesMu.Lock()
	defer s.sourcesMu.Unlock()
	if s.sources == nil {
		s.sources = map[string]http.Handler{}
	}
	if h == nil {
		delete(s.sources, prefix)
		return nil
	}
	s.sources[prefix] = h
	return nil
}

// sourceHandler devuelve el manejador cuyo prefijo coincide con el nombre del
// fichero de /img/{w}/<fichero>..., prefiriendo el prefijo más largo.
func (s *Store) sourceHandler(path string) (http.Handler, bool) {
	const imgPrefix = "/img/"
	if !strings.HasPrefix(path, imgPrefix) {
		return nil, false
	}
	parts := strings.Split(strings.TrimPrefix(path, imgPrefix), "/")
	if len(parts) < 2 {
		return nil, false
	}
	name := parts[1]
	s.sourcesMu.RLock()
	defer s.sourcesMu.RUnlock()
	var chosen string
	var handler http.Handler
	for prefix, source := range s.sources {
		if strings.HasPrefix(name, prefix) && len(prefix) > len(chosen) {
			chosen = prefix
			handler = source
		}
	}
	return handler, chosen != ""
}

// Key devuelve la clave de la portada del elemento, o "" si no tiene, no se
// puede resolver o ya consta que su fichero no existe: así la web pinta la
// placa de color en vez de pedir una imagen que daría 404. Con color calculado
// hay miniatura en caché, que se sigue sirviendo aunque falte el origen.
func (s *Store) Key(itemID string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	key := s.itemKeys[itemID]
	_, gone := s.missing[key]
	if gone && s.colors[key] == "" {
		return ""
	}
	return key
}

// Color devuelve "#rrggbb" si el color medio ya se calculó, o "".
func (s *Store) Color(key string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.colors[key]
}

func (s *Store) cleanStaleTmp() {
	now := time.Now()
	err := filepath.WalkDir(s.cacheDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			s.logger.Printf("images: no se pudo revisar %s: %v", path, err)
			return nil
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".tmp") {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			s.logger.Printf("images: no se pudo consultar %s: %v", path, err)
			return nil
		}
		if now.Sub(info.ModTime()) <= tmpMaxAge {
			return nil
		}
		if err := os.Remove(path); err != nil {
			s.logger.Printf("images: no se pudo borrar el temporal %s: %v", path, err)
		}
		return nil
	})
	if err != nil {
		s.logger.Printf("images: no se pudo limpiar temporales en %s: %v", s.cacheDir, err)
	}
}

func (s *Store) loadColors() {
	path := filepath.Join(s.cacheDir, colorsFileName)
	data, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			s.logger.Printf("images: no se pudo leer %s: %v", path, err)
		}
		return
	}
	var colors map[string]string
	if err := json.Unmarshal(data, &colors); err != nil {
		s.logger.Printf("images: índice de colores %s corrupto: %v; se empieza vacío", path, err)
		return
	}
	if colors != nil {
		s.colors = colors
	}
}

func (s *Store) writeColors() {
	s.mu.RLock()
	data, err := json.Marshal(s.colors)
	version := s.colorsVersion
	s.mu.RUnlock()
	if err != nil {
		s.logger.Printf("images: no se pudo serializar el índice de colores: %v", err)
		return
	}
	path := filepath.Join(s.cacheDir, colorsFileName)
	if err := atomicWrite(path, 0o644, func(f *os.File) error {
		_, err := f.Write(data)
		return err
	}); err != nil {
		s.logger.Printf("images: no se pudo escribir %s: %v", path, err)
		return
	}
	s.mu.Lock()
	if s.colorsVersion == version {
		s.colorsDirty = false
	}
	s.mu.Unlock()
}

func (s *Store) setColor(key, color string) {
	s.mu.Lock()
	s.colors[key] = color
	s.colorsDirty = true
	s.colorsVersion++
	s.mu.Unlock()
}

func (s *Store) colorsNeedWrite() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.colorsDirty
}

func (s *Store) colorExists(key string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, ok := s.colors[key]
	return ok
}

func (s *Store) markFailed(key string) {
	s.mu.Lock()
	s.failed[key] = time.Now()
	s.mu.Unlock()
}

func (s *Store) isFailed(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.failed[key]
	if !ok {
		return false
	}
	if time.Since(t) >= failureTTL {
		delete(s.failed, key)
		return false
	}
	return true
}

func (s *Store) runOnce(m map[string]*generationCall, id string, fn func() error) (err error) {
	s.mu.Lock()
	if c, ok := m[id]; ok {
		s.mu.Unlock()
		<-c.done
		return c.err
	}
	c := &generationCall{done: make(chan struct{})}
	m[id] = c
	s.mu.Unlock()

	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("pánico al generar %s: %v", id, r)
		}
		c.err = err
		s.mu.Lock()
		delete(m, id)
		s.mu.Unlock()
		close(c.done)
	}()
	err = fn()
	return err
}

// atomicWrite escribe con un temporal en la misma carpeta y lo renombra al
// destino. Si algo falla, borra el temporal.
func atomicWrite(path string, perm os.FileMode, write func(*os.File) error) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(tmp)
		}
	}()
	if err := write(f); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Chmod(perm); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	ok = true
	return nil
}

// pruneUnused quita del índice de colores y de la caché en disco las claves que
// ya no están en la snapshot actual. Con una snapshot vacía no poda.
func (s *Store) pruneUnused() {
	s.mu.Lock()
	if len(s.known) == 0 {
		s.mu.Unlock()
		return
	}
	known := make(map[string]bool, len(s.known))
	for key := range s.known {
		known[key] = true
	}
	changed := false
	for key := range s.colors {
		if !known[key] {
			delete(s.colors, key)
			changed = true
		}
	}
	if changed {
		s.colorsDirty = true
		s.colorsVersion++
	}
	s.mu.Unlock()

	s.removeOrphanFiles(filepath.Join(s.cacheDir, "origen"), false, known)
	for _, width := range s.widths {
		dir := filepath.Join(s.cacheDir, fmt.Sprintf("%d", width))
		s.removeOrphanFiles(dir, true, known)
	}
}

func (s *Store) removeOrphanFiles(dir string, thumbs bool, known map[string]bool) {
	if _, err := os.Stat(dir); err != nil {
		if !os.IsNotExist(err) {
			s.logger.Printf("images: no se pudo revisar %s: %v", dir, err)
		}
		return
	}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			s.logger.Printf("images: no se pudo revisar %s: %v", path, err)
			return nil
		}
		if d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		name := d.Name()
		if strings.HasSuffix(name, ".tmp") {
			return nil
		}
		key := name
		if thumbs {
			if !strings.HasSuffix(name, ".jpg") {
				return nil
			}
			key = strings.TrimSuffix(name, ".jpg")
		}
		if known[key] {
			return nil
		}
		if err := os.Remove(path); err != nil {
			s.logger.Printf("images: no se pudo borrar el fichero huérfano %s: %v", path, err)
		}
		return nil
	})
	if err != nil {
		s.logger.Printf("images: no se pudo limpiar %s: %v", dir, err)
	}
}

func coverKey(o origin) string {
	sum := sha256.Sum256([]byte(o.ref + "\x00" + o.src))
	return hex.EncodeToString(sum[:])[:20]
}
