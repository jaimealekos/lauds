// Módulo vigilia: base de cine y reproductor de vídeo.
package vigilia

import (
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"lauds/common/plexapi"
	"lauds/common/services"
	"lauds/core/events"
	"lauds/core/host"
	"lauds/modules/vigilia/cine"
	"lauds/modules/vigilia/cinephotos"
	"lauds/modules/vigilia/playback"
)

const (
	statusTimeout  = 2 * time.Second
	gatewayTimeout = 30 * time.Second
)

// Module implementa host.Module para cine y reproducción.
type Module struct {
	injected bool
	host     *host.Host
	cfg      Config
	logger   *log.Logger

	catalog services.Catalog
	sync    services.Sync
	images  services.Images

	cine                *cine.Store
	cineUpdate          func(context.Context) error
	cineRefreshInterval time.Duration
	cineMinInterval     time.Duration
	cinePhotosDir       string
	plex                *plexapi.Client

	play         PlayOptions
	playBase     *url.URL
	playRegistry *playback.Registry

	transport    *http.Transport
	statusClient *http.Client

	rootCtx    context.Context
	rootCancel context.CancelFunc
	closeOnce  sync.Once
	bgWG       sync.WaitGroup

	eventCh     <-chan events.Event
	eventCancel func()

	cineMu               sync.Mutex
	cineState            string
	cineErr              string
	cineInfo             *cine.Info
	cineLastAttempt      time.Time
	cineLatestIDs        []string
	cineLatestTMDbIDs    []string
	cinePending          bool
	cinePendingIDs       []string
	cinePendingTMDbIDs   []string
	cinePendingForce     bool
	cineWake             chan struct{}
	cineExported         bool
	cineExportedIDs      []string
	cineExportedBuiltAt  time.Time
	cineLibraryTitles    int
	cineMissing          int
	cineKnownMissing     map[string]struct{}
	cineKnownTMDbMissing map[string]struct{}
	cineExportFn         func(context.Context, []string) (*cine.Library, error)
	cineCycles           uint64

	applyMu sync.Mutex

	playMu         sync.Mutex
	playCount      int
	playPlexStatus string
	playTranscodes map[string]struct{}

	statsMu    sync.Mutex
	statsCache statsCacheEntry
}

// New crea el módulo vigilia.
func New() *Module {
	return &Module{logger: log.New(io.Discard, "", 0), cineState: "idle", playPlexStatus: "ok"}
}

// SetCineUpdate inyecta la función que lanza cine-actualizar.
func (m *Module) SetCineUpdate(fn func(context.Context) error) { m.cineUpdate = fn }

// SetPlex inyecta el cliente de Plex (para pruebas o usos integrados).
func (m *Module) SetPlex(client *plexapi.Client) { m.plex = client }

// Info devuelve la ficha del módulo.
func (m *Module) Info() host.Info {
	return host.Info{
		ID:       "vigilia",
		Name:     "Vigilia",
		Version:  "1.0.0",
		Requires: []string{"biblioteca.catalog", "biblioteca.sync", "biblioteca.images"},
		HasWeb:   true,
	}
}

// Prepare lee configuración, abre la base de cine y registra motores y estado.
func (m *Module) Prepare(ctx context.Context, h *host.Host) error {
	m.host = h
	if m.cineState == "" {
		m.cineState = "idle"
	}
	if m.playPlexStatus == "" {
		m.playPlexStatus = "ok"
	}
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
		m.cineRefreshInterval = time.Duration(cfg.Cine.RefreshInterval)
		m.cineMinInterval = time.Duration(cfg.Cine.MinInterval)
		if cfg.Cine.Enabled {
			if err := os.MkdirAll(cfg.Cine.Dir, 0o755); err != nil {
				return fmt.Errorf("vigilia: no se pudo preparar la carpeta de cine %s: %w", cfg.Cine.Dir, err)
			}
			if _, err := os.ReadDir(cfg.Cine.Dir); err != nil {
				return fmt.Errorf("vigilia: la carpeta de cine %s no se puede leer: %w", cfg.Cine.Dir, err)
			}
			m.cine = cine.Open(filepath.Join(cfg.Cine.Dir, "cine.db"), cfg.SQLite)
			m.cinePhotosDir = filepath.Join(cfg.Cine.Dir, "tmdb", "fotos")
		}
		m.play = cfg.Play.options()
	} else if m.logger == nil {
		m.logger = h.Logger()
	}
	var catalog services.Catalog
	if err := h.Lookup("biblioteca.catalog", &catalog); err != nil {
		return err
	}
	m.catalog = catalog
	var syncSvc services.Sync
	if err := h.Lookup("biblioteca.sync", &syncSvc); err != nil {
		return err
	}
	m.sync = syncSvc
	var imagesSvc services.Images
	if err := h.Lookup("biblioteca.images", &imagesSvc); err != nil {
		return err
	}
	m.images = imagesSvc
	if m.images != nil {
		m.images.AddSource(cinephotos.Prefix, cinephotos.New(m.cinePhotosDir))
	}
	if m.play.Enabled {
		base, err := validatePlayOptions(m.play)
		if err != nil {
			return err
		}
		m.playBase = base
		if m.playRegistry == nil {
			m.playRegistry = playback.NewRegistry(m.play.MaxSessions, m.play.SessionTTL, nil)
		}
		if !m.injected && m.plex == nil {
			plexClient, err := plexapi.New(plexapi.Options{
				BaseURL:   m.cfg.Play.PlexURL,
				PrefsPath: m.cfg.Play.PlexPreferences,
				ClientID:  m.cfg.Play.ClientID,
				Logger:    m.logger,
			})
			if err != nil {
				return err
			}
			m.plex = plexClient
		}
		h.AddEngine("reproduccion", base, "/salud")
	}
	if m.playTranscodes == nil {
		m.playTranscodes = make(map[string]struct{})
	}
	if m.cineWake == nil {
		m.cineWake = make(chan struct{}, 1)
	}
	m.transport = newTransport()
	m.statusClient = &http.Client{Transport: m.transport, Timeout: statusTimeout, CheckRedirect: noRedirect}

	ch, cancel := h.Subscribe("biblioteca.catalog.published", 16)
	m.eventCh = ch
	m.eventCancel = cancel
	h.StatusFragment("cine", func(context.Context) any { return m.cineStatusSummary() })
	h.StatusFragment("play", func(context.Context) any { return m.playStatusFragment() })
	return nil
}

// Start lanza el gestor de cine, la suscripción al catálogo y el mantenimiento
// de sesiones de reproducción.
func (m *Module) Start(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	m.rootCtx, m.rootCancel = context.WithCancel(ctx)
	if m.cine != nil {
		m.bgWG.Add(1)
		go m.cineManager()
		m.requestCineCycle(false)
	}
	if m.eventCh != nil {
		m.bgWG.Add(1)
		go func() {
			defer m.bgWG.Done()
			for {
				select {
				case <-m.rootCtx.Done():
					return
				case _, ok := <-m.eventCh:
					if !ok {
						return
					}
					m.requestCineAfterRefresh(m.catalog.Snapshot())
				}
			}
		}()
	}
	if m.playRegistry != nil {
		m.bgWG.Add(1)
		go m.playMaintenance()
	}
	return nil
}

// Stop cancela las tareas y para las transcodificaciones abiertas.
func (m *Module) Stop(ctx context.Context) error {
	return m.Close()
}

// Close cancela las tareas en segundo plano y espera a que terminen.
func (m *Module) Close() error {
	m.closeOnce.Do(func() {
		if m.eventCancel != nil {
			m.eventCancel()
		}
		if m.rootCancel != nil {
			m.rootCancel()
		}
		if m.cineWake != nil {
			select {
			case m.cineWake <- struct{}{}:
			default:
			}
		}
		m.stopAllPlayTranscodes()
	})
	m.bgWG.Wait()
	return nil
}

func newTransport() *http.Transport {
	return &http.Transport{
		Proxy: nil,
		DialContext: (&net.Dialer{
			Timeout:   gatewayTimeout,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: gatewayTimeout,
		ExpectContinueTimeout: time.Second,
		IdleConnTimeout:       90 * time.Second,
		MaxIdleConns:          100,
	}
}

func noRedirect(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}

func parseBaseURL(name, raw string) (*url.URL, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, fmt.Errorf("vigilia: opción %s obligatoria", name)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("vigilia: opción %s: URL no válida %q: %v", name, raw, err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("vigilia: opción %s: URL no válida %q: debe ser http o https con host", name, raw)
	}
	return u, nil
}

func joinURLPath(base, suffix string) string {
	if base == "" || base == "/" {
		return suffix
	}
	return strings.TrimRight(base, "/") + suffix
}

func endpointURL(base *url.URL, suffix string) string {
	u := *base
	u.Path = joinURLPath(u.Path, suffix)
	u.RawPath = ""
	u.RawQuery = ""
	return u.String()
}

// checkWorker comprueba un motor HTTP con el plazo de estado.
func (m *Module) checkWorker(base *url.URL, suffix string) string {
	ctx, cancel := context.WithTimeout(context.Background(), statusTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpointURL(base, suffix), nil)
	if err != nil {
		return err.Error()
	}
	resp, err := m.statusClient.Do(req)
	if err != nil {
		return err.Error()
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	return "ok"
}

func (m *Module) playStatusFragment() any {
	sessions, plexStatus := m.playStatusSnapshot()
	remux := "unreachable"
	if m.play.Enabled && m.playBase != nil && m.checkWorker(m.playBase, "/salud") == "ok" {
		remux = "ok"
	}
	return playStatus{
		Enabled:  m.play.Enabled,
		Sessions: sessions,
		Remux:    remux,
		Plex:     plexStatus,
	}
}

func (m *Module) cineStatusSummary() any {
	state, builtAt, tmdb, photos := m.cineSummary()
	return cineStatusSummary{
		State:         state,
		BuiltAt:       builtAt,
		TMDbUpdatedAt: tmdb,
		Photos:        photos,
	}
}

func (m *Module) cineSummary() (string, *time.Time, string, int64) {
	m.cineMu.Lock()
	defer m.cineMu.Unlock()
	state := m.cineState
	var builtAt *time.Time
	var tmdbUpdatedAt string
	var photos int64
	if m.cineInfo != nil {
		builtAt = timePointer(m.cineInfo.BuiltAt)
		if !m.cineInfo.TMDbUpdatedAt.IsZero() {
			tmdbUpdatedAt = m.cineInfo.TMDbUpdatedAt.UTC().Format(time.RFC3339)
		}
		photos = m.cineInfo.Photos
	}
	return state, builtAt, tmdbUpdatedAt, photos
}

type cineStatusSummary struct {
	State         string     `json:"state"`
	BuiltAt       *time.Time `json:"built_at"`
	TMDbUpdatedAt string     `json:"tmdb_updated_at"`
	Photos        int64      `json:"photos"`
}

type playStatus struct {
	Enabled  bool   `json:"enabled"`
	Sessions int    `json:"sessions"`
	Remux    string `json:"remux"`
	Plex     string `json:"plex"`
}
