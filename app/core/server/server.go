// Escuchas HTTP, control de acceso, montaje por prefijo, rutas heredadas y
// rutas propias del núcleo.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"lauds/core/configfile"
	"lauds/core/engines"
	"lauds/core/events"
	"lauds/core/host"
	"lauds/core/httpx"
	"lauds/core/i18n"
	"lauds/core/registry"
)

// shutdownTimeout es el plazo de apagado de los servidores HTTP.
const shutdownTimeout = 5 * time.Second

// Límites de las escuchas heredadas: los del servidor propio de lauds
// (servidor.PlazoCabeceras, PlazoInactiva y TopeCabeceras).
const (
	legacyReadHeaderTimeout = 60 * time.Second
	legacyIdleTimeout       = 5 * time.Second
	legacyMaxHeaderBytes    = 16 << 10
)

const (
	dirPerm      = 0o755
	filePerm     = 0o644
	maxBodyBytes = 1 << 20
)

// Options reúne las dependencias del servidor.
type Options struct {
	Config   *configfile.File
	Registry *registry.Registry
	Bus      *events.Bus
	Monitor  *engines.Monitor
	I18n     *i18n.Catalog
	Shell    http.Handler // web del armazón para "/" (nil = sin web)
	Logger   *log.Logger
}

// Server sirve la escucha principal y las heredadas de los módulos.
type Server struct {
	config       *configfile.File
	registry     *registry.Registry
	bus          *events.Bus
	monitor      *engines.Monitor
	catalog      *i18n.Catalog
	shell        http.Handler
	logger       *log.Logger
	trusted      []*net.IPNet
	settingsPath string
	settingsMu   sync.Mutex
	mux          *http.ServeMux
	handler      http.Handler
	listeners    []listener
}

type settings struct {
	Language string `json:"language"`
}

type moduleItem struct {
	Info   host.Info   `json:"info"`
	Status host.Status `json:"status"`
}

type modulesResponse struct {
	Modules []moduleItem    `json:"modules"`
	Engines []engines.State `json:"engines"`
}

// New valida las opciones y construye el servidor y sus manejadores.
func New(opts Options) (*Server, error) {
	if opts.Config == nil {
		return nil, errors.New("server: opción Config obligatoria")
	}
	if opts.Registry == nil {
		return nil, errors.New("server: opción Registry obligatoria")
	}
	logger := opts.Logger
	if logger == nil {
		logger = log.Default()
	}
	bus := opts.Bus
	if bus == nil {
		bus = events.NewBus(logger)
	}
	trusted, err := opts.Config.TrustedNets()
	if err != nil {
		return nil, fmt.Errorf("server: redes de confianza no válidas: %w", err)
	}
	s := &Server{
		config:       opts.Config,
		registry:     opts.Registry,
		bus:          bus,
		monitor:      opts.Monitor,
		catalog:      opts.I18n,
		shell:        opts.Shell,
		logger:       logger,
		trusted:      trusted,
		settingsPath: filepath.Join(opts.Config.Core.DataDir, "core", "settings.json"),
	}
	s.mux = s.mainHandler()
	s.handler = s.requireTrusted(s.recoverCore(s.mux))
	return s, nil
}

// Handler devuelve el manejador de la escucha principal.
func (s *Server) Handler() http.Handler { return s.handler }

func (s *Server) mainHandler() *http.ServeMux {
	mux := http.NewServeMux()
	mux.Handle("GET /api/core/events", s.bus.SSEHandler())
	mux.HandleFunc("GET /api/core/modules", s.handleModules)
	mux.HandleFunc("GET /api/core/i18n", s.handleI18nLanguages)
	mux.HandleFunc("GET /api/core/i18n/{code}/{module}", s.handleI18nTexts)
	mux.HandleFunc("POST /api/core/i18n/reload", s.handleI18nReload)
	mux.HandleFunc("GET /api/core/settings", s.handleGetSettings)
	mux.HandleFunc("PUT /api/core/settings", s.handlePutSettings)
	statusHandler := httpx.GzipJSON(http.HandlerFunc(s.handleStatus))
	mux.Handle("GET /api/core/status", statusHandler)
	s.registry.Mount(mux)
	mux.HandleFunc("/", s.handleFallback)
	return mux
}

// LegacyHandler construye el manejador de la escucha heredada de un módulo.
// Sirve lo mismo que la escucha principal (armazón, API del núcleo y de los
// módulos), salvo dos cosas: GET / lleva a la web del módulo (/<módulo>/), y
// las rutas /api/ que la principal no conoce van a las rutas HandleOwnListener
// del módulo (su API antigua), con el mismo control de acceso.
func (s *Server) LegacyHandler(module string) (http.Handler, error) {
	if _, _, ok := s.registry.Module(module); !ok {
		return nil, fmt.Errorf("server: no hay ningún módulo registrado con id %q; revisa core.legacy_listeners en lauds.json", module)
	}
	own := http.NewServeMux()
	hasOwn := false
	for _, route := range s.registry.ModuleRoutes(module) {
		if route.Kind != host.RouteOwnListener {
			continue
		}
		own.Handle(route.Pattern, route.Handler)
		hasOwn = true
	}
	home := "/" + module + "/"
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
			target := home
			if r.URL.RawQuery != "" {
				target += "?" + r.URL.RawQuery
			}
			http.Redirect(w, r, target, http.StatusFound)
			return
		}
		if hasOwn && strings.HasPrefix(r.URL.Path, "/api/") && s.onlyFallback(r) {
			own.ServeHTTP(w, r)
			return
		}
		s.mux.ServeHTTP(w, r)
	})
	return s.requireTrusted(s.recoverCore(handler)), nil
}

// onlyFallback dice si la escucha principal atendería la petición solo con su
// ruta de reserva "/" (es decir, si no tiene una ruta propia para ella).
func (s *Server) onlyFallback(r *http.Request) bool {
	_, pattern := s.mux.Handler(r)
	return pattern == "" || pattern == "/"
}

func patternPath(pattern string) string {
	if i := strings.IndexByte(pattern, ' '); i >= 0 {
		return strings.TrimSpace(pattern[i+1:])
	}
	return strings.TrimSpace(pattern)
}

func (s *Server) handleFallback(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(r.URL.Path, "/api/") && !strings.HasPrefix(r.URL.Path, "/api") {
		if s.shell != nil {
			s.shell.ServeHTTP(w, r)
			return
		}
	}
	httpx.WriteError(w, http.StatusNotFound, "core.not_found",
		fmt.Sprintf("ruta no encontrada: %s", r.URL.Path))
}

func (s *Server) handleModules(w http.ResponseWriter, r *http.Request) {
	infos := s.registry.Infos()
	statuses := s.registry.Statuses()
	byModule := make(map[string]host.Status, len(statuses))
	for _, status := range statuses {
		byModule[status.Module] = status
	}
	items := make([]moduleItem, 0, len(infos))
	for _, info := range infos {
		items = append(items, moduleItem{Info: info, Status: byModule[info.ID]})
	}
	states := make([]engines.State, 0)
	if s.monitor != nil {
		states = s.monitor.States()
	}
	httpx.WriteJSON(w, http.StatusOK, modulesResponse{Modules: items, Engines: states})
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, s.registry.StatusFragments(r.Context()))
}

func (s *Server) handleI18nLanguages(w http.ResponseWriter, r *http.Request) {
	if s.catalog == nil {
		httpx.WriteJSON(w, http.StatusOK, []i18n.Language{})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, s.catalog.Languages())
}

func (s *Server) handleI18nTexts(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	module := r.PathValue("module")
	if s.catalog == nil {
		httpx.WriteError(w, http.StatusNotFound, "core.i18n.unknown_language",
			fmt.Sprintf("el idioma %q no está disponible: no hay catálogo de idiomas cargado", code))
		return
	}
	texts, err := s.catalog.Texts(code, module)
	if err != nil {
		if errors.Is(err, i18n.ErrUnknownLanguage) {
			httpx.WriteError(w, http.StatusNotFound, "core.i18n.unknown_language",
				fmt.Sprintf("el idioma %q no existe en el catálogo; revisa el código o las carpetas de idiomas", code))
			return
		}
		httpx.WriteError(w, http.StatusInternalServerError, "core.i18n.read_failed",
			fmt.Sprintf("no se pudieron leer los textos de %s/%s: %v", code, module, err))
		return
	}
	etag := s.catalog.ETag(code, module)
	if etag != "" {
		w.Header().Set("ETag", etag)
		if etagMatches(r.Header.Get("If-None-Match"), etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	httpx.WriteJSON(w, http.StatusOK, texts)
}

func etagMatches(header, etag string) bool {
	if strings.TrimSpace(header) == "" {
		return false
	}
	for _, part := range strings.Split(header, ",") {
		candidate := strings.TrimSpace(part)
		candidate = strings.TrimPrefix(candidate, "W/")
		if candidate == etag || candidate == "*" {
			return true
		}
	}
	return false
}

func (s *Server) handleI18nReload(w http.ResponseWriter, r *http.Request) {
	if s.catalog == nil {
		httpx.WriteError(w, http.StatusInternalServerError, "core.i18n.unavailable",
			"no hay catálogo de idiomas cargado; no se puede recargar")
		return
	}
	if err := s.catalog.Reload(); err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "core.i18n.reload_failed",
			fmt.Sprintf("no se pudieron releer los idiomas de la comunidad: %v", err))
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	current, err := s.loadSettings()
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "core.settings.read_failed", err.Error())
		return
	}
	httpx.WriteJSON(w, http.StatusOK, current)
}

func (s *Server) loadSettings() (settings, error) {
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	var current settings
	data, err := os.ReadFile(s.settingsPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return current, nil
		}
		return current, fmt.Errorf("no se pudo leer %s: %v", s.settingsPath, err)
	}
	if err := json.Unmarshal(data, &current); err != nil {
		return settings{}, fmt.Errorf("el fichero %s no es JSON válido: %v; corrígelo o bórralo", s.settingsPath, err)
	}
	return current, nil
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var next settings
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&next); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "core.settings.invalid",
			fmt.Sprintf("cuerpo no válido: %v; envía {\"language\": \"es\"} o {\"language\": \"\"} para automático", err))
		return
	}
	if next.Language != "" && !s.availableLanguage(next.Language) {
		httpx.WriteError(w, http.StatusBadRequest, "core.settings.unknown_language",
			fmt.Sprintf("el idioma %q no está disponible; elige uno de /api/core/i18n o deja language vacío para automático", next.Language))
		return
	}
	if err := s.saveSettings(next); err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "core.settings.write_failed", err.Error())
		return
	}
	httpx.WriteJSON(w, http.StatusOK, next)
}

func (s *Server) availableLanguage(code string) bool {
	if s.catalog == nil {
		return false
	}
	for _, lang := range s.catalog.Languages() {
		if lang.Code == code {
			return true
		}
	}
	return false
}

func (s *Server) saveSettings(value settings) error {
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	dir := filepath.Dir(s.settingsPath)
	if err := os.MkdirAll(dir, dirPerm); err != nil {
		return fmt.Errorf("no se pudo crear la carpeta %s: %v", dir, err)
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("no se pudieron serializar los ajustes: %v", err)
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(dir, "settings-*.tmp")
	if err != nil {
		return fmt.Errorf("no se pudo crear el temporal de ajustes en %s: %v", dir, err)
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return fmt.Errorf("no se pudo escribir el temporal %s: %v", tmpName, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return fmt.Errorf("no se pudo volcar a disco el temporal %s: %v", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("no se pudo cerrar el temporal %s: %v", tmpName, err)
	}
	if err := os.Chmod(tmpName, filePerm); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("no se pudo dar permisos a %s: %v", tmpName, err)
	}
	if err := os.Rename(tmpName, s.settingsPath); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("no se pudo guardar %s: %v", s.settingsPath, err)
	}
	return nil
}

// requireTrusted rechaza las peticiones cuya IP no está en las redes de
// confianza y las que, desde un navegador, vienen de otro origen en métodos
// que modifican estado.
func (s *Server) requireTrusted(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.isTrusted(r.RemoteAddr) {
			httpx.WriteError(w, http.StatusForbidden, "", "acceso solo desde la red local o la tailnet")
			return
		}
		if !sameOriginRequest(r) {
			httpx.WriteError(w, http.StatusForbidden, "", "origen de la petición no permitido")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// sameOriginRequest comprueba que un método que modifica estado no llegue de
// una página de otro origen. Manda Sec-Fetch-Site, que todos los navegadores
// actuales envían: cross-site se rechaza y same-origin pasa aunque un proxy
// (tailscale serve) cambie Host. Sin esa cabecera, o con same-site, el Origin
// debe coincidir con Host o ser de loopback: la pasarela de la app de
// escritorio publicada reenvía Origin http://127.0.0.1:<puerto>. Las
// peticiones sin Origin (curl) pasan.
func sameOriginRequest(r *http.Request) bool {
	switch r.Method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
	default:
		return true
	}
	switch strings.ToLower(r.Header.Get("Sec-Fetch-Site")) {
	case "cross-site":
		return false
	case "same-origin", "none":
		return true
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	if strings.EqualFold(u.Host, r.Host) {
		return true
	}
	ip := net.ParseIP(strings.Trim(u.Hostname(), "[]"))
	return strings.EqualFold(u.Hostname(), "localhost") || (ip != nil && ip.IsLoopback())
}

func (s *Server) isTrusted(remote string) bool {
	host := remote
	if h, _, err := net.SplitHostPort(remote); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	for _, network := range s.trusted {
		if network.Contains(ip) {
			return true
		}
	}
	return false
}

func (s *Server) recoverCore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				if rec == http.ErrAbortHandler {
					panic(rec)
				}
				s.logger.Printf("server: pánico en %s %s: %v\n%s", r.Method, r.URL.Path, rec, debug.Stack())
				httpx.WriteError(w, http.StatusInternalServerError, "core.internal_error",
					"error interno; el detalle está en el registro de lauds")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// listener es una escucha ya abierta con su servidor HTTP.
type listener struct {
	srv  *http.Server
	ln   net.Listener
	addr string
}

// Listen abre la escucha principal y las heredadas sin empezar a servir. Si
// alguna falla, cierra las ya abiertas y devuelve el error.
func (s *Server) Listen() error {
	if len(s.listeners) > 0 {
		return errors.New("server: las escuchas ya están abiertas")
	}
	type target struct {
		addr    string
		handler http.Handler
		legacy  bool
	}
	targets := []target{{addr: s.config.Core.Listen, handler: s.handler}}
	for _, legacy := range s.config.Core.LegacyListeners {
		handler, err := s.LegacyHandler(legacy.Module)
		if err != nil {
			return err
		}
		targets = append(targets, target{addr: legacy.Listen, handler: handler, legacy: true})
	}
	var opened []listener
	for _, t := range targets {
		ln, err := net.Listen("tcp", t.addr)
		if err != nil {
			for _, item := range opened {
				_ = item.ln.Close()
			}
			return fmt.Errorf("server: no se pudo abrir la escucha %s: %w", t.addr, err)
		}
		srv := &http.Server{Handler: t.handler}
		if t.legacy {
			// Los mismos límites que tenía el servidor propio del módulo (lauds en
			// :32500): defensa frente a cabeceras lentas y cierre de inactivas.
			srv.ReadHeaderTimeout = legacyReadHeaderTimeout
			srv.IdleTimeout = legacyIdleTimeout
			srv.MaxHeaderBytes = legacyMaxHeaderBytes
		}
		opened = append(opened, listener{srv: srv, ln: ln, addr: t.addr})
	}
	s.listeners = opened
	return nil
}

// Serve sirve sobre las escuchas abiertas por Listen y las cierra al cancelar
// ctx. Si no se llamó antes a Listen, las abre ahora.
func (s *Server) Serve(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(s.listeners) == 0 {
		if err := s.Listen(); err != nil {
			return err
		}
	}
	listeners := s.listeners
	// Las escuchas se apagan a la vez, cada una con el plazo entero; las
	// conexiones que siguen abiertas al vencer (SSE) se cierran a la fuerza.
	closeAll := func() {
		var wg sync.WaitGroup
		for _, item := range listeners {
			wg.Add(1)
			go func(item listener) {
				defer wg.Done()
				shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
				defer cancel()
				if err := item.srv.Shutdown(shutdownCtx); err != nil {
					s.logger.Printf("server: la escucha %s no se apagó a tiempo (%v); se cierran sus conexiones", item.addr, err)
					_ = item.srv.Close()
				}
				_ = item.ln.Close()
			}(item)
		}
		wg.Wait()
	}
	if ctx.Err() != nil {
		closeAll()
		s.listeners = nil
		return nil
	}
	errCh := make(chan error, len(listeners))
	for _, item := range listeners {
		go func(item listener) {
			err := item.srv.Serve(item.ln)
			if err != nil && !errors.Is(err, http.ErrServerClosed) {
				errCh <- fmt.Errorf("server: la escucha %s falló: %w", item.addr, err)
				return
			}
			errCh <- nil
		}(item)
	}
	var serveErr error
	select {
	case <-ctx.Done():
	case err := <-errCh:
		serveErr = err
	}
	closeAll()
	s.listeners = nil
	return serveErr
}
