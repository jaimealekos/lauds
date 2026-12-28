// Módulo biblioteca: catálogo, salud, miniaturas, paquetes de sincronización y
// relectura de Plex.
package biblioteca

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"lauds/common/catalog"
	"lauds/common/model"
	"lauds/common/syncpack"
	"lauds/core/host"
	"lauds/modules/biblioteca/health"
	"lauds/modules/biblioteca/images"
	"lauds/modules/biblioteca/removal"
	syncpkg "lauds/modules/biblioteca/sync"
)

// ErrBusy se devuelve cuando ya hay una lectura de Plex en marcha.
var ErrBusy = errors.New("ya hay una lectura de Plex en marcha")

const maxRemovalBody = 64 << 10

// Module implementa host.Module y ofrece los servicios de biblioteca.
type Module struct {
	injected bool
	host     *host.Host
	cfg      Config
	logger   *log.Logger

	catalog    *catalog.Catalog
	read       func(context.Context) (*model.Snapshot, error)
	images     *images.Store
	sync       *syncpkg.Publisher
	removal    *removal.Remover
	healthFS   health.FS
	healthCfg  health.Options
	checkFiles bool

	sourcesMu sync.RWMutex
	sources   map[string]http.Handler

	rootCtx    context.Context
	rootCancel context.CancelFunc
	closeOnce  sync.Once
	closing    bool
	bgWG       sync.WaitGroup

	mu             sync.Mutex
	applyMu        sync.Mutex
	refreshing     bool
	lastStarted    time.Time
	lastFinished   time.Time
	lastDurationMs int64
	lastError      string
	gen            uint64

	pregenSeq     uint64
	pregenCancel  context.CancelFunc
	pregenDone    chan struct{}
	pregenerating bool

	healthSnap    *model.Snapshot
	healthReport  *health.Report
	healthSeq     uint64
	healthCancel  context.CancelFunc
	healthDone    chan struct{}
	checkingFiles bool

	removeFn func(*model.Snapshot, *health.Report, removal.Request) ([]removal.Entry, error)
}

// New crea el módulo de biblioteca; Prepare lee la configuración del Host.
func New() *Module {
	return &Module{logger: log.New(io.Discard, "", 0)}
}

// SetRead inyecta la lectura de Plex (para pruebas o usos integrados).
func (m *Module) SetRead(fn func(context.Context) (*model.Snapshot, error)) {
	m.read = fn
}

// Info devuelve la ficha del módulo.
func (m *Module) Info() host.Info {
	return host.Info{
		ID:       "biblioteca",
		Name:     "Biblioteca",
		Version:  "1.0.0",
		Provides: []string{"biblioteca.catalog", "biblioteca.sync", "biblioteca.images", "biblioteca.refresh"},
		Required: true,
		HasWeb:   true,
	}
}

// Prepare lee la configuración, abre datos y registra servicios y estado.
func (m *Module) Prepare(ctx context.Context, h *host.Host) error {
	m.host = h
	if !m.injected {
		cfg := DefaultConfig()
		if err := h.Config(&cfg); err != nil {
			return err
		}
		if err := cfg.resolve(h); err != nil {
			return err
		}
		m.cfg = cfg
		m.logger = h.Logger()
		if m.catalog == nil {
			m.catalog = catalog.New()
		}
		if m.images == nil {
			store, err := images.New(images.Options{
				PlexDataDir: cfg.PlexDataDir,
				CacheDir:    cfg.ImagesDir,
				Widths:      cfg.ImageWidths,
				Logger:      m.logger,
			})
			if err != nil {
				return err
			}
			m.images = store
		}
		if m.sync == nil {
			m.sync = syncpkg.New(syncpkg.Options{
				ChunkRows: cfg.SyncChunkRows,
				Widths:    cfg.ImageWidths,
				Logger:    m.logger,
			})
		}
		if cfg.Health.RemovalEnabled && m.removal == nil {
			remover, err := removal.New(removal.Options{LogPath: cfg.Health.RemovalLog, Logger: m.logger})
			if err != nil {
				return err
			}
			m.removal = remover
		}
		m.healthFS = health.OSFS{}
		m.checkFiles = cfg.Health.CheckFiles
		if m.read == nil {
			m.read = m.readSnapshot
		}
	} else {
		if m.logger == nil {
			if h != nil {
				m.logger = h.Logger()
			} else {
				m.logger = log.New(io.Discard, "", 0)
			}
		}
		if m.catalog == nil {
			m.catalog = catalog.New()
		}
		if m.healthFS == nil {
			m.healthFS = health.OSFS{}
		}
	}
	if m.read == nil {
		return errors.New("biblioteca: falta la lectura de Plex; configúrala o inyecta una función")
	}
	if m.sync != nil {
		m.sync.SetExtension("cine", nil)
	}
	if m.sources == nil {
		m.sources = map[string]http.Handler{}
	}
	if err := h.Provide("biblioteca.catalog", m); err != nil {
		return err
	}
	if err := h.Provide("biblioteca.sync", m); err != nil {
		return err
	}
	if err := h.Provide("biblioteca.images", m); err != nil {
		return err
	}
	if err := h.Provide("biblioteca.refresh", m); err != nil {
		return err
	}
	h.StatusFragment("catalog", func(context.Context) any { return m.catalogStatus() })
	h.StatusFragment("sync", func(context.Context) any {
		version := ""
		if m.sync != nil {
			version = m.sync.Version()
		}
		return syncStatus{Version: version}
	})
	h.StatusFragment("images", func(context.Context) any {
		m.mu.Lock()
		pregen := m.pregenerating
		m.mu.Unlock()
		return imagesStatus{Pregenerating: pregen}
	})
	h.StatusFragment("health", func(context.Context) any { return m.healthStatus() })
	return nil
}

// Start lanza la lectura inicial y la relectura periódica en producción.
func (m *Module) Start(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	m.mu.Lock()
	m.rootCtx, m.rootCancel = context.WithCancel(ctx)
	rootCtx := m.rootCtx
	interval := time.Duration(m.cfg.RefreshInterval)
	autoRefresh := !m.injected
	m.mu.Unlock()
	if !autoRefresh {
		return nil
	}
	m.bgWG.Add(1)
	go func() {
		defer m.bgWG.Done()
		m.logRefreshError("lectura de Plex fallida", m.Refresh(rootCtx))
	}()
	if interval > 0 {
		m.bgWG.Add(1)
		go func() {
			defer m.bgWG.Done()
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			for {
				select {
				case <-rootCtx.Done():
					return
				case <-ticker.C:
					m.logRefreshError("relectura de Plex fallida", m.Refresh(rootCtx))
				}
			}
		}()
	}
	return nil
}

func (m *Module) logRefreshError(message string, err error) {
	if err == nil || errors.Is(err, ErrBusy) || errors.Is(err, context.Canceled) {
		return
	}
	m.logger.Printf("%s: %v", message, err)
}

// Stop cancela las tareas en segundo plano y espera a que terminen.
func (m *Module) Stop(ctx context.Context) error {
	return m.Close()
}

// Close cancela las tareas en segundo plano y espera a que terminen.
func (m *Module) Close() error {
	m.closeOnce.Do(func() {
		m.mu.Lock()
		m.closing = true
		cancel := m.pregenCancel
		healthCancel := m.healthCancel
		rootCancel := m.rootCancel
		m.mu.Unlock()
		if rootCancel != nil {
			rootCancel()
		}
		if cancel != nil {
			cancel()
		}
		if healthCancel != nil {
			healthCancel()
		}
	})
	m.bgWG.Wait()
	return nil
}

// Wait espera a que terminen las tareas en segundo plano.
func (m *Module) Wait() { m.bgWG.Wait() }

// ---- Servicios entre módulos ----

// Loaded implementa services.Catalog.
func (m *Module) Loaded() bool { return m.catalog.Loaded() }

// Snapshot implementa services.Catalog.
func (m *Module) Snapshot() *model.Snapshot { return m.catalog.Snapshot() }

// Item implementa services.Catalog.
func (m *Module) Item(id string) (catalog.ItemDetail, bool) { return m.catalog.Item(id) }

// Deleted implementa services.Catalog: rutas borradas por el borrado de salud.
func (m *Module) Deleted() (map[string]bool, error) {
	out := map[string]bool{}
	if m.removal == nil {
		return out, nil
	}
	paths, err := m.removal.Deleted()
	if err != nil {
		return nil, err
	}
	for _, p := range paths {
		out[p] = true
	}
	return out, nil
}

// Generation implementa services.Catalog: sube con cada instantánea y borrado.
func (m *Module) Generation() uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.gen
}

// SetExtension implementa services.Sync.
func (m *Module) SetExtension(name string, ext *syncpack.Extension) bool {
	if m.sync == nil {
		return false
	}
	return m.sync.SetExtension(name, ext)
}

// ChunkRows implementa services.Sync.
func (m *Module) ChunkRows() int {
	if m.sync == nil {
		return 0
	}
	return m.sync.ChunkRows()
}

// AddSource implementa services.Images.
func (m *Module) AddSource(prefix string, h http.Handler) {
	if prefix == "" {
		m.logger.Printf("biblioteca: AddSource rechazado: el prefijo no puede estar vacío")
		return
	}
	if m.images != nil {
		if err := m.images.AddSource(prefix, h); err != nil {
			m.logger.Printf("biblioteca: AddSource: %v", err)
		}
		return
	}
	m.sourcesMu.Lock()
	defer m.sourcesMu.Unlock()
	if m.sources == nil {
		m.sources = map[string]http.Handler{}
	}
	if h == nil {
		delete(m.sources, prefix)
		return
	}
	m.sources[prefix] = h
}

func (m *Module) sourceHandler(path string) (http.Handler, bool) {
	const imgPrefix = "/img/"
	if !strings.HasPrefix(path, imgPrefix) {
		return nil, false
	}
	parts := strings.Split(strings.TrimPrefix(path, imgPrefix), "/")
	if len(parts) < 2 {
		return nil, false
	}
	name := parts[1]
	m.sourcesMu.RLock()
	defer m.sourcesMu.RUnlock()
	var chosen string
	var handler http.Handler
	for prefix, source := range m.sources {
		if strings.HasPrefix(name, prefix) && len(prefix) > len(chosen) {
			chosen = prefix
			handler = source
		}
	}
	return handler, chosen != ""
}

func (m *Module) imageHandler() http.Handler {
	if m.images != nil {
		return m.images.Handler()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if source, ok := m.sourceHandler(r.URL.Path); ok {
			source.ServeHTTP(w, r)
			return
		}
		http.NotFound(w, r)
	})
}

// imageInfo devuelve el ImageInfo que espera syncpkg.Publisher.
func (m *Module) imageInfo() syncpkg.ImageInfo {
	if m.images == nil {
		return nil
	}
	return m.images
}

// ---- Trozos de estado ----

type syncStatus struct {
	Version string `json:"version"`
}

type imagesStatus struct {
	Pregenerating bool `json:"pregenerating"`
}

type healthStatus struct {
	CheckedAt time.Time `json:"checked_at"`
	Files     string    `json:"files"`
	Error     string    `json:"error"`
	Total     int       `json:"total"`
}

type catalogStatus struct {
	Loaded         bool       `json:"loaded"`
	ReadAt         *time.Time `json:"read_at"`
	Refreshing     bool       `json:"refreshing"`
	LastStarted    *time.Time `json:"last_started"`
	LastFinished   *time.Time `json:"last_finished"`
	LastDurationMs int64      `json:"last_duration_ms"`
	LastError      string     `json:"last_error"`
}

func (m *Module) catalogStatus() catalogStatus {
	readAt := m.catalog.ReadAt()
	m.mu.Lock()
	defer m.mu.Unlock()
	return catalogStatus{
		Loaded:         m.catalog.Loaded(),
		ReadAt:         timePointer(readAt),
		Refreshing:     m.refreshing,
		LastStarted:    timePointer(m.lastStarted),
		LastFinished:   timePointer(m.lastFinished),
		LastDurationMs: m.lastDurationMs,
		LastError:      m.lastError,
	}
}

func (m *Module) healthStatus() *healthStatus {
	m.mu.Lock()
	report := m.healthReport
	m.mu.Unlock()
	if report == nil {
		return nil
	}
	return &healthStatus{
		CheckedAt: report.CheckedAt,
		Files:     string(report.Files),
		Error:     report.Error,
		Total:     len(report.Findings),
	}
}

func timePointer(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	v := t
	return &v
}

// ---- Configuración de salud ----

func (m *Module) healthOpts() health.Options {
	opts := health.Options{
		LowResWidth:   m.cfg.Health.LowResWidth,
		LowResHeight:  m.cfg.Health.LowResHeight,
		Languages:     m.cfg.Health.Languages,
		VideoExts:     m.cfg.Health.VideoExts,
		YearTolerance: m.cfg.Health.YearTolerance,
	}
	if m.injected {
		opts = m.healthCfg
	}
	if m.removal != nil {
		deleted, err := m.removal.Deleted()
		if err != nil {
			m.logger.Printf("biblioteca: no se pudieron leer las rutas borradas: %v", err)
		} else {
			opts.Deleted = deleted
		}
	}
	return opts
}
