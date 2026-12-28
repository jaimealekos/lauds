// Publicador de versiones del catálogo troceado.
package sync

import (
	"log"
	"sort"
	gosync "sync"
	"time"

	"lauds/common/model"
	"lauds/common/syncpack"
	"lauds/modules/biblioteca/health"
)

// ImageInfo la implementa *images.Store.
type ImageInfo interface {
	Key(itemID string) string // "" si no tiene portada
	Color(key string) string  // "#rrggbb" o ""
}

// Options reúne la configuración del publicador.
type Options struct {
	ChunkRows int           // filas objetivo por paquete; 0 = 4000
	KeepAlive time.Duration // comentario SSE de mantenimiento; 0 = 25 s
	Logger    *log.Logger
	Widths    []int // anchos de las miniaturas; vacío = [240, 480]
}

const (
	defaultChunkRows = 4000
	defaultKeepAlive = 25 * time.Second
)

var defaultWidths = []int{240, 480}

type extensionState struct {
	doc    any
	hashes []string
	chunks map[string][]byte
}

// Publisher construye y sirve las versiones del catálogo.
type Publisher struct {
	chunkRows int
	keepAlive time.Duration
	logger    *log.Logger
	widths    []int

	rebuildMu gosync.Mutex

	mu          gosync.RWMutex
	version     string
	manifest    []byte
	chunks      map[string][]byte
	prevChunks  map[string][]byte
	subscribers map[chan string]struct{}

	catalog    catalogState
	hasCatalog bool
	extensions map[string]extensionState
}

// New crea un publicador vacío.
func New(opts Options) *Publisher {
	chunkRows := opts.ChunkRows
	if chunkRows <= 0 {
		chunkRows = defaultChunkRows
	}
	keepAlive := opts.KeepAlive
	if keepAlive <= 0 {
		keepAlive = defaultKeepAlive
	}
	widths := append([]int(nil), opts.Widths...)
	if len(widths) == 0 {
		widths = append([]int(nil), defaultWidths...)
	}
	logger := opts.Logger
	if logger == nil {
		logger = log.Default()
	}
	return &Publisher{
		chunkRows:   chunkRows,
		keepAlive:   keepAlive,
		logger:      logger,
		widths:      widths,
		chunks:      map[string][]byte{},
		prevChunks:  map[string][]byte{},
		subscribers: map[chan string]struct{}{},
		extensions:  map[string]extensionState{},
	}
}

// ChunkRows devuelve el número de filas objetivo por paquete configurado.
func (p *Publisher) ChunkRows() int {
	return p.chunkRows
}

// Rebuild construye todo fuera del cerrojo; si la versión cambia, la publica y
// avisa a los suscriptores SSE. Si falla la construcción interna, registra el
// error y deja publicada la versión anterior.
func (p *Publisher) Rebuild(snap *model.Snapshot, img ImageInfo, h *health.Report) (changed bool) {
	if snap == nil {
		return false
	}
	p.rebuildMu.Lock()
	defer p.rebuildMu.Unlock()

	p.mu.RLock()
	extDocs, extHashes, extChunks := collectExtensionData(p.extensions)
	p.mu.RUnlock()

	cat, err := buildCatalog(snap, img, h, p.chunkRows)
	if err != nil {
		p.logger.Printf("sync: no se pudo construir la versión: %v", err)
		return false
	}
	for _, warning := range cat.warnings {
		p.logger.Printf("%s", warning)
	}
	version := computeVersion(cat.libraries, cat.hashes, cat.healthHashes, cat.healthFiles, cat.healthError, extHashes, p.widths)
	manifest, err := composeManifest(version, cat.readAt, cat.libraries, p.widths, cat.health, extDocs)
	if err != nil {
		p.logger.Printf("sync: no se pudo construir la versión: %v", err)
		return false
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	if version == p.version {
		return false
	}
	cat.warnings = nil
	p.prevChunks = p.chunks
	p.chunks = mergeChunks(cat.chunks, extChunks)
	p.manifest = manifest
	p.version = version
	p.catalog = *cat
	p.hasCatalog = true
	for subscriber := range p.subscribers {
		notifyLatest(subscriber, version)
	}
	return true
}

// SetExtension sustituye la extensión name del manifiesto. ext nil deja
// "<name>": null. Devuelve true si cambia la versión.
func (p *Publisher) SetExtension(name string, ext *syncpack.Extension) (changed bool) {
	if name == "" {
		p.logger.Printf("sync: SetExtension con nombre vacío; se ignora")
		return false
	}
	p.rebuildMu.Lock()
	defer p.rebuildMu.Unlock()

	newState := extensionState{chunks: map[string][]byte{}}
	if ext != nil {
		newState.doc = ext.Doc
		newState.hashes = append([]string(nil), ext.Hashes...)
		for hash, data := range ext.Chunks {
			newState.chunks[hash] = data
		}
	}

	p.mu.RLock()
	hasCatalog := p.hasCatalog
	cat := p.catalog
	states := make(map[string]extensionState, len(p.extensions)+1)
	for extensionName, state := range p.extensions {
		states[extensionName] = state
	}
	p.mu.RUnlock()
	states[name] = newState
	if !hasCatalog {
		p.mu.Lock()
		if p.extensions == nil {
			p.extensions = map[string]extensionState{}
		}
		p.extensions[name] = newState
		p.mu.Unlock()
		return false
	}

	extDocs, extHashes, extChunks := collectExtensionData(states)
	version := computeVersion(cat.libraries, cat.hashes, cat.healthHashes, cat.healthFiles, cat.healthError, extHashes, p.widths)
	manifest, err := composeManifest(version, cat.readAt, cat.libraries, p.widths, cat.health, extDocs)
	if err != nil {
		p.logger.Printf("sync: no se pudo empaquetar el manifiesto: %v", err)
		return false
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	if p.extensions == nil {
		p.extensions = map[string]extensionState{}
	}
	if version == p.version {
		p.extensions[name] = newState
		return false
	}
	p.prevChunks = p.chunks
	p.chunks = mergeChunks(cat.chunks, extChunks)
	p.extensions[name] = newState
	p.manifest = manifest
	p.version = version
	for subscriber := range p.subscribers {
		notifyLatest(subscriber, version)
	}
	return true
}

// collectExtensionData reúne el documento, los hashes y los paquetes de las
// extensiones por orden alfabético de su nombre.
func collectExtensionData(states map[string]extensionState) (map[string]any, []string, map[string][]byte) {
	names := make([]string, 0, len(states))
	for name := range states {
		names = append(names, name)
	}
	sort.Strings(names)
	docs := make(map[string]any, len(names))
	var hashes []string
	chunks := map[string][]byte{}
	for _, name := range names {
		state := states[name]
		docs[name] = state.doc
		hashes = append(hashes, state.hashes...)
		for hash, data := range state.chunks {
			chunks[hash] = data
		}
	}
	return docs, hashes, chunks
}

// Version devuelve la versión publicada, o "" hasta el primer Rebuild.
func (p *Publisher) Version() string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.version
}

func notifyLatest(ch chan string, version string) {
	select {
	case ch <- version:
		return
	default:
	}
	select {
	case <-ch:
	default:
	}
	select {
	case ch <- version:
	default:
	}
}
