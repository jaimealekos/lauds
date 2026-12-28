// Módulo scriptorium: análisis de compresión y pasarela al motor de compresión.
package scriptorium

import (
	"context"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"lauds/common/services"
	"lauds/core/host"
	"lauds/core/httpx"
	"lauds/modules/scriptorium/compression"
)

const (
	statusTimeout  = 2 * time.Second
	gatewayTimeout = 30 * time.Second
)

// Module implementa host.Module para scriptorium.
type Module struct {
	injected bool
	host     *host.Host
	cfg      Config
	logger   *log.Logger

	catalog services.Catalog

	compressionURL  string
	compressionBase *url.URL
	params          compression.Params

	transport     *http.Transport
	gatewayClient *http.Client
	statusClient  *http.Client

	mu              sync.Mutex
	analysis        *compression.Analysis
	analysisGen     uint64
	analysisExclGen uint64
	exclusions      compression.Exclusions
	exclusionsGen   uint64
	exclusionsPath  string

	computeDir string
	computeMu  sync.Mutex
}

// New crea el módulo scriptorium.
func New() *Module { return &Module{logger: log.New(io.Discard, "", 0)} }

// Info devuelve la ficha del módulo.
func (m *Module) Info() host.Info {
	return host.Info{
		ID:       "scriptorium",
		Name:     "Scriptorium",
		Version:  "1.0.0",
		Requires: []string{"biblioteca.catalog"},
		Optional: []string{"biblioteca.refresh"},
		HasWeb:   true,
	}
}

// Prepare lee la configuración, valida la URL y registra el motor.
func (m *Module) Prepare(ctx context.Context, h *host.Host) error {
	m.host = h
	if !m.injected {
		cfg := DefaultConfig()
		if err := h.Config(&cfg); err != nil {
			return err
		}
		if err := cfg.validate(); err != nil {
			return err
		}
		m.cfg = cfg
		m.logger = h.Logger()
		m.compressionURL = cfg.URL
		m.params = cfg.Params
	} else if m.logger == nil {
		m.logger = h.Logger()
	}
	base, err := parseURL("CompressionURL", m.compressionURL)
	if err != nil {
		return err
	}
	m.compressionBase = base
	dataDir := h.DataDir()
	m.computeDir = dataDir
	if err := m.loadExclusions(dataDir); err != nil {
		return err
	}
	var catalog services.Catalog
	if err := h.Lookup("biblioteca.catalog", &catalog); err != nil {
		return err
	}
	m.catalog = catalog
	m.transport = &http.Transport{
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
	m.gatewayClient = &http.Client{Transport: m.transport, CheckRedirect: noRedirect}
	m.statusClient = &http.Client{Transport: m.transport, Timeout: statusTimeout, CheckRedirect: noRedirect}
	h.AddEngine("compresion", base, "/status")
	h.StatusFragment("workers.compression", func(context.Context) any {
		return m.checkWorker(m.compressionBase, "/status")
	})
	return nil
}

// Mount registra las rutas nuevas.
func (m *Module) Mount(r *host.Router) {
	gz := func(h http.Handler) http.Handler { return gzipJSON(h) }
	r.Handle("GET /candidates", gz(http.HandlerFunc(m.handleCandidates)))
	r.Handle("GET /exclusions", gz(http.HandlerFunc(m.handleGetExclusions)))
	r.Handle("PUT /exclusions", http.HandlerFunc(m.handlePutExclusions))
	r.Handle("GET /compute", gz(http.HandlerFunc(m.handleGetCompute)))
	r.Handle("PUT /compute", http.HandlerFunc(m.handlePutCompute))
	r.Handle("POST /compute/test", http.HandlerFunc(m.handleTestCompute))
	r.Handle("POST /probes", gz(http.HandlerFunc(m.handleProbes)))
	r.Handle("POST /jobs", gz(http.HandlerFunc(m.handleJobs)))
	r.Handle("/engine/{rest...}", m.compressionHandler("/api/scriptorium/engine"))
}

// Start no lanza trabajo en segundo plano.
func (m *Module) Start(ctx context.Context) error { return nil }

// Stop no tiene nada que terminar.
func (m *Module) Stop(ctx context.Context) error { return nil }

func noRedirect(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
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

func rewriteTarget(req *http.Request, target *url.URL, prefix, prepend string) {
	suffix := strings.TrimPrefix(req.URL.Path, prefix)
	req.URL.Scheme = target.Scheme
	req.URL.Host = target.Host
	req.URL.Path = joinURLPath(target.Path, prepend+suffix)
	req.URL.RawPath = ""
	req.Host = target.Host
}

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

func gzipJSON(next http.Handler) http.Handler {
	return httpx.GzipJSON(next)
}
