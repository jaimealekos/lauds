// Servidor local del .exe: copia en disco de la web, los paquetes y las miniaturas.
package espejo

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	defaultPoll          = 60 * time.Second
	defaultParallel      = 6
	defaultListen        = "127.0.0.1:32519"
	defaultClientTimeout = 15 * time.Second
	maxBackoff           = 60 * time.Second
)

type Options struct {
	NASURL     string        // "https://lauds.local:9443"
	DataDir    string        // "<carpeta del exe>/datos/espejo"
	Listen     string        // "127.0.0.1:32519"
	Poll       time.Duration // sondeo de respaldo del manifiesto; 0 = 60 s
	Parallel   int           // descargas simultáneas al NAS; 0 = 6
	ThumbWidth int           // ancho de la precarga de miniaturas; 0 = el primero del manifiesto
	HTTPClient *http.Client  // nil = uno con 15 s de tiempo límite por petición (sin límite en SSE)
	Logger     *log.Logger
}

type Mirror struct {
	opts      Options
	baseURL   *url.URL
	client    *http.Client
	sseClient *http.Client
	logger    *log.Logger
	poll      time.Duration
	parallel  int
	proxy     http.Handler
	thumbSem  chan struct{}
	syncCh    chan struct{}

	lifeMu    sync.Mutex
	started   bool
	startedAt time.Time
	ctx       context.Context
	cancel    context.CancelFunc
	srv       *http.Server
	ln        net.Listener
	localHost string
	wgMu      sync.Mutex
	closing   bool
	wg        sync.WaitGroup
	closeOnce sync.Once
	closeErr  error

	sseConnected   int32
	lastPollOK     atomic.Bool
	objectsChecked bool // solo lo toca syncLoop; una comprobación por arranque

	objMu sync.RWMutex // solo para comprobar+leer objetos frente a la limpieza

	mu                 sync.RWMutex
	catalogRaw         []byte
	catalog            catalogManifest
	webRaw             []byte
	web                webManifest
	status             status
	currentChunks      map[string]struct{}
	prevChunks         map[string]struct{}
	currentObjects     map[string]struct{}
	prevCatalogObjects map[string]struct{}
	prevWebObjects     map[string]struct{}

	gzipMu    sync.Mutex
	gzipCache map[string][]byte

	subsMu sync.Mutex
	subs   map[*localSub]struct{}

	thumbMu      sync.Mutex
	thumbCancel  context.CancelFunc
	thumbPending bool
}

func New(opts Options) (*Mirror, error) {
	if !strings.HasPrefix(opts.NASURL, "http://") && !strings.HasPrefix(opts.NASURL, "https://") {
		return nil, fmt.Errorf("espejo: NASURL debe empezar por http:// o https://: %q", opts.NASURL)
	}
	base, err := url.Parse(opts.NASURL)
	if err != nil || base.Host == "" {
		return nil, fmt.Errorf("espejo: NASURL no es una URL válida: %q", opts.NASURL)
	}
	if opts.DataDir == "" {
		return nil, fmt.Errorf("espejo: DataDir vacío")
	}
	if err := os.MkdirAll(opts.DataDir, 0o755); err != nil {
		return nil, fmt.Errorf("espejo: no se puede crear DataDir %q: %w", opts.DataDir, err)
	}
	if info, err := os.Stat(opts.DataDir); err != nil || !info.IsDir() {
		return nil, fmt.Errorf("espejo: DataDir %q no es una carpeta: %v", opts.DataDir, err)
	}
	if opts.Poll <= 0 {
		opts.Poll = defaultPoll
	}
	if opts.Parallel <= 0 {
		opts.Parallel = defaultParallel
	}
	if opts.Listen == "" {
		opts.Listen = defaultListen
	}
	if opts.Logger == nil {
		opts.Logger = log.Default()
	}
	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: defaultClientTimeout}
	}
	sseClient := *client
	sseClient.Timeout = 0

	m := &Mirror{
		opts:               opts,
		baseURL:            base,
		client:             client,
		sseClient:          &sseClient,
		logger:             opts.Logger,
		poll:               opts.Poll,
		parallel:           opts.Parallel,
		status:             status{NAS: "sincronizando"},
		thumbSem:           make(chan struct{}, thumbParallel),
		syncCh:             make(chan struct{}, 1),
		subs:               make(map[*localSub]struct{}),
		gzipCache:          make(map[string][]byte),
		currentChunks:      make(map[string]struct{}),
		prevChunks:         make(map[string]struct{}),
		currentObjects:     make(map[string]struct{}),
		prevCatalogObjects: make(map[string]struct{}),
		prevWebObjects:     make(map[string]struct{}),
	}
	m.proxy = m.newGateway()
	m.lastPollOK.Store(true)
	return m, nil
}

func (m *Mirror) nasURL(path string) string {
	u := *m.baseURL
	u.Path = joinURLPath(u.Path, path)
	u.RawPath = ""
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}

func (m *Mirror) spawn(fn func()) bool {
	m.wgMu.Lock()
	defer m.wgMu.Unlock()
	if m.closing {
		return false
	}
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		fn()
	}()
	return true
}

func (m *Mirror) Start(ctx context.Context) (string, error) {
	m.lifeMu.Lock()
	if m.started {
		m.lifeMu.Unlock()
		return "", fmt.Errorf("espejo: ya está arrancado")
	}
	m.started = true
	m.startedAt = time.Now()
	m.lifeMu.Unlock()

	m.loadActual()

	ln, err := net.Listen("tcp", m.opts.Listen)
	if err != nil {
		host, _, splitErr := net.SplitHostPort(m.opts.Listen)
		if splitErr != nil || host == "" {
			host = "127.0.0.1"
		}
		fallback := net.JoinHostPort(host, "0")
		ln2, err2 := net.Listen("tcp", fallback)
		if err2 != nil {
			m.lifeMu.Lock()
			m.started = false
			m.lifeMu.Unlock()
			return "", fmt.Errorf("espejo: no se puede escuchar en %q ni en %q: %v; %w",
				m.opts.Listen, fallback, err, err2)
		}
		m.logger.Printf("espejo: %s ocupado (%v); escuchando en %s", m.opts.Listen, err, ln2.Addr())
		ln = ln2
	}
	if ctx == nil {
		ctx = context.Background()
	}
	runCtx, cancel := context.WithCancel(ctx)
	srv := &http.Server{Handler: handler{m: m}}

	m.lifeMu.Lock()
	m.ctx = runCtx
	m.cancel = cancel
	m.srv = srv
	m.ln = ln
	m.localHost = ln.Addr().String()
	m.lifeMu.Unlock()

	if !m.spawn(func() {
		if serveErr := srv.Serve(ln); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			m.logger.Printf("espejo: servidor HTTP: %v", serveErr)
		}
	}) {
		_ = ln.Close()
		cancel()
		return "", fmt.Errorf("espejo: no se pudo arrancar el servidor")
	}
	m.spawn(func() { m.syncLoop(runCtx) })
	m.spawn(func() { m.nasSSELoop(runCtx) })
	return "http://" + ln.Addr().String(), nil
}

func (m *Mirror) Close() error {
	m.lifeMu.Lock()
	started := m.started
	m.lifeMu.Unlock()
	if !started {
		return nil
	}
	m.closeOnce.Do(func() {
		m.lifeMu.Lock()
		cancel := m.cancel
		srv := m.srv
		m.lifeMu.Unlock()
		m.wgMu.Lock()
		m.closing = true
		m.wgMu.Unlock()
		m.cancelThumbPreload()
		if cancel != nil {
			cancel()
		}
		if srv != nil {
			if err := srv.Close(); err != nil {
				m.closeErr = err
			}
		}
		m.wg.Wait()
	})
	return m.closeErr
}
