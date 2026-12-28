// Módulo vespers: pasarela HTTP al motor de descargas.
package vespers

import (
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"

	"lauds/core/host"
	"lauds/core/httpx"
)

const (
	statusTimeout   = 2 * time.Second
	gatewayTimeout  = 30 * time.Second
	maxDownloadBody = 64 << 20
)

// Module implementa host.Module para vespers.
type Module struct {
	injected bool
	host     *host.Host
	cfg      Config
	logger   *log.Logger

	downloadsURL  string
	downloadsBase *url.URL

	transport    *http.Transport
	statusClient *http.Client
}

// New crea el módulo vespers.
func New() *Module { return &Module{logger: log.New(io.Discard, "", 0)} }

// Info devuelve la ficha del módulo.
func (m *Module) Info() host.Info {
	return host.Info{ID: "vespers", Name: "Vespers", Version: "1.0.0", HasWeb: true}
}

// Prepare lee la configuración, valida la URL y registra el motor.
func (m *Module) Prepare(ctx context.Context, h *host.Host) error {
	m.host = h
	if !m.injected {
		cfg := DefaultConfig()
		if err := h.Config(&cfg); err != nil {
			return err
		}
		m.cfg = cfg
		m.logger = h.Logger()
		m.downloadsURL = cfg.URL
	} else if m.logger == nil {
		m.logger = h.Logger()
	}
	base, err := parseURL(m.downloadsURL)
	if err != nil {
		return err
	}
	m.downloadsBase = base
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
	m.statusClient = &http.Client{Transport: m.transport, Timeout: statusTimeout, CheckRedirect: noRedirect}
	h.AddEngine("descargas", base, "/")
	h.StatusFragment("workers.downloads", func(context.Context) any {
		return m.checkWorker(m.downloadsBase, "/")
	})
	return nil
}

// Mount registra la API del motor (/engine/) y su web entera (/web/), que el
// armazón enseña en /descargas.
func (m *Module) Mount(r *host.Router) {
	r.Handle("/engine/{rest...}", m.downloadsHandler(m.proxy("/api/vespers/engine", "/api")))
	r.Handle("/web/{rest...}", m.downloadsHandler(m.proxy("/api/vespers/web", "")))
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

func writeError(w http.ResponseWriter, status int, msg string) {
	httpx.WriteError(w, status, "", msg)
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

func (m *Module) proxy(prefix, prepend string) http.Handler {
	return &httputil.ReverseProxy{
		Transport: m.transport,
		Director: func(req *http.Request) {
			rewriteTarget(req, m.downloadsBase, prefix, prepend)
			req.Header.Del("Cookie")
			req.Header.Del("Origin")
			req.Header.Del("Referer")
			req.Header.Del("Authorization")
			req.Header.Del("X-Forwarded-For")
			req.Header.Del("X-Real-IP")
			if req.Header == nil {
				req.Header = make(http.Header)
			}
			req.Header["X-Forwarded-For"] = nil
		},
		ModifyResponse: func(resp *http.Response) error {
			resp.Header.Del("Set-Cookie")
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			m.writeGatewayError(w, "descargas", m.downloadsURL, err)
		},
		ErrorLog: m.logger,
	}
}

func (m *Module) downloadsHandler(proxy http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil {
			r.Body = http.MaxBytesReader(w, r.Body, maxDownloadBody)
		}
		proxy.ServeHTTP(w, r)
	})
}

func (m *Module) writeGatewayError(w http.ResponseWriter, service, baseURL string, err error) {
	msg := fmt.Sprintf("el servicio %s no responde en %s: %v; comprueba el contenedor bibliotecario-trabajador", service, baseURL, err)
	writeError(w, http.StatusBadGateway, msg)
}
