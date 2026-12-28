// Contrato de los módulos con el núcleo: interfaz Module, estado y Host.
package host

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"lauds/core/configfile"
	"lauds/core/engines"
	"lauds/core/events"
	"lauds/core/httpx"
)

// Phase es la fase del ciclo de vida de un módulo.
type Phase string

const (
	PhaseRegistered Phase = "registered"
	PhasePrepared   Phase = "prepared"
	PhaseActive     Phase = "active"
	PhaseDegraded   Phase = "degraded"
	PhaseFailed     Phase = "failed"
	PhaseDisabled   Phase = "disabled"
	PhaseStopped    Phase = "stopped"
)

const (
	dirPerm   = 0o755
	coreTopic = "core.module.status"
)

// Info describe a un módulo.
type Info struct {
	ID       string // [a-z]+: prefijo de rutas, eventos, carpetas y claves de idioma
	Name     string // nombre visible (marca), igual en todos los idiomas
	Version  string
	Provides []string // servicios que registra en Prepare ("<ID>.<nombre>")
	Requires []string // obligatorios
	Optional []string // los usa si existen
	Required bool     // no se puede apagar (solo biblioteca)
	HasWeb   bool     // publica web/<ID>/ (entrada: modulo.js)
}

// Status es el estado visible de un módulo.
type Status struct {
	Module string    `json:"module"`
	Phase  Phase     `json:"phase"`
	Reason string    `json:"reason,omitempty"` // castellano, para registro y depuración
	Code   string    `json:"code,omitempty"`   // clave de idioma del motivo
	Since  time.Time `json:"since"`
}

// Module es lo que implementa cada módulo de lauds.
type Module interface {
	Info() Info
	Prepare(ctx context.Context, h *Host) error // lee config, abre datos, registra servicios y motores; sin trabajo en segundo plano
	Mount(r *Router)                            // registra rutas
	Start(ctx context.Context) error            // lanza el trabajo en segundo plano; ctx se cancela al parar
	Stop(ctx context.Context) error             // termina dentro del plazo de ctx
}

var (
	// ErrUnknownService indica que nadie ofrece el servicio o su módulo no está activo.
	ErrUnknownService = errors.New("servicio desconocido")
	// ErrServiceName indica prefijo ajeno, servicio no declarado o duplicado.
	ErrServiceName = errors.New("nombre de servicio no válido")
	// ErrServiceType indica que el destino no es puntero a interfaz o la implementación no la cumple.
	ErrServiceType = errors.New("tipo de servicio no válido")
)

// Deps reúne lo que el registro entrega a cada Host.
type Deps struct {
	Info      Info
	Config    *configfile.File
	Bus       *events.Bus
	Monitor   *engines.Monitor
	Logger    *log.Logger
	Services  *ServiceStore
	Fragments *FragmentStore
	Active    func(module string) bool
}

// Host es la vista de un módulo sobre el núcleo; hay uno por módulo y lo crea el registro.
type Host struct {
	info      Info
	config    *configfile.File
	bus       *events.Bus
	monitor   *engines.Monitor
	logger    *log.Logger
	services  *ServiceStore
	fragments *FragmentStore
	active    func(module string) bool

	mu     sync.Mutex
	status Status
}

// New crea el Host de un módulo.
func New(deps Deps) *Host {
	logger := deps.Logger
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	prefixed := log.New(logger.Writer(), deps.Info.ID+": ", logger.Flags())
	config := deps.Config
	if config == nil {
		config = &configfile.File{Core: configfile.DefaultCore(), Modules: map[string]json.RawMessage{}}
	}
	services := deps.Services
	if services == nil {
		services = NewServiceStore()
	}
	fragments := deps.Fragments
	if fragments == nil {
		fragments = NewFragmentStore()
	}
	return &Host{
		info:      deps.Info,
		config:    config,
		bus:       deps.Bus,
		monitor:   deps.Monitor,
		logger:    prefixed,
		services:  services,
		fragments: fragments,
		active:    deps.Active,
		status: Status{
			Module: deps.Info.ID,
			Phase:  PhaseRegistered,
			Since:  time.Now(),
		},
	}
}

// ID devuelve el identificador del módulo.
func (h *Host) ID() string { return h.info.ID }

// Config decodifica la sección del módulo en lauds.json sobre dst, que ya trae
// sus valores por defecto.
func (h *Host) Config(dst any) error {
	var raw []byte
	if h.config != nil {
		if section, ok := h.config.Modules[h.info.ID]; ok {
			raw = section
		}
	}
	return configfile.DecodeSection(h.info.ID, raw, dst)
}

// DataDir devuelve <data_dir>/<id>, creándola si no existe.
func (h *Host) DataDir() string {
	base := h.config.Core.DataDir
	if base == "" {
		base = configfile.DefaultCore().DataDir
	}
	return h.ensureDir(filepath.Join(base, h.info.ID))
}

// TmpDir devuelve <tmp_dir>/<id>, creándola si no existe.
func (h *Host) TmpDir() string {
	base := h.config.Core.TmpDir
	if base == "" {
		base = configfile.DefaultCore().TmpDir
	}
	return h.ensureDir(filepath.Join(base, h.info.ID))
}

// WebDir devuelve <web_dir>/<id>, o "" si no hay web.
func (h *Host) WebDir() string {
	base := h.config.Core.WebDir
	if base == "" {
		return ""
	}
	return filepath.Join(base, h.info.ID)
}

func (h *Host) ensureDir(path string) string {
	if err := os.MkdirAll(path, dirPerm); err != nil {
		h.logger.Printf("no se pudo crear la carpeta %s: %v", path, err)
	}
	return path
}

// Logger devuelve el registro del módulo, con prefijo "<id>: ".
func (h *Host) Logger() *log.Logger { return h.logger }

// Publish publica un evento con el tema "<id>.<subject>".
func (h *Host) Publish(subject string, data any) {
	if h.bus == nil {
		return
	}
	h.bus.Publish(h.info.ID+"."+subject, data)
}

// Subscribe se suscribe al bus con el patrón dado.
func (h *Host) Subscribe(pattern string, buffer int) (<-chan events.Event, func()) {
	if h.bus == nil {
		closed := make(chan events.Event)
		close(closed)
		return closed, func() {}
	}
	return h.bus.Subscribe(pattern, buffer)
}

// Provide registra un servicio que ofrece este módulo.
func (h *Host) Provide(name string, impl any) error {
	prefix := h.info.ID + "."
	if !strings.HasPrefix(name, prefix) || name == prefix {
		return fmt.Errorf("%w: el módulo %s intentó ofrecer %q, que no empieza por %q; usa el prefijo de tu módulo",
			ErrServiceName, h.info.ID, name, prefix)
	}
	if !containsString(h.info.Provides, name) {
		return fmt.Errorf("%w: el módulo %s intentó ofrecer %q, que no está en Info.Provides; decláralo antes de arrancar",
			ErrServiceName, h.info.ID, name)
	}
	if impl == nil {
		return fmt.Errorf("%w: el módulo %s ofreció %q con una implementación nula; pasa una implementación válida",
			ErrServiceType, h.info.ID, name)
	}
	if err := h.services.provide(h.info.ID, name, impl); err != nil {
		return fmt.Errorf("%w: el módulo %s intentó ofrecer %q, que ya estaba registrado; ofrece cada servicio una sola vez",
			ErrServiceName, h.info.ID, name)
	}
	return nil
}

// Lookup rellena dst (puntero a interfaz) con la implementación de name.
func (h *Host) Lookup(name string, dst any) error {
	target := reflect.ValueOf(dst)
	if !target.IsValid() || target.Kind() != reflect.Ptr || target.IsNil() ||
		target.Elem().Kind() != reflect.Interface {
		return fmt.Errorf("%w: el módulo %s pidió %q con un destino que no es puntero a interfaz; pasa &variableInterfaz",
			ErrServiceType, h.info.ID, name)
	}
	impl, provider, ok := h.services.get(name)
	if !ok || (h.active != nil && !h.active(provider)) {
		return fmt.Errorf("%w: el módulo %s pidió %q y nadie lo ofrece o su módulo no está activo; revisa Requires y que el proveedor se haya preparado",
			ErrUnknownService, h.info.ID, name)
	}
	if impl == nil {
		return fmt.Errorf("%w: el módulo %s pidió %q y su implementación es nula; revisa el Provide del proveedor",
			ErrServiceType, h.info.ID, name)
	}
	implType := reflect.TypeOf(impl)
	interfaceType := target.Elem().Type()
	if !implType.Implements(interfaceType) {
		return fmt.Errorf("%w: el módulo %s pidió %q como %s, pero la implementación de %s no cumple esa interfaz; ajusta el tipo o el Provide",
			ErrServiceType, h.info.ID, name, interfaceType.String(), provider)
	}
	target.Elem().Set(reflect.ValueOf(impl))
	return nil
}

// AddEngine registra un motor externo para vigilarlo.
func (h *Host) AddEngine(name string, baseURL *url.URL, healthPath string) {
	if h.monitor == nil {
		return
	}
	h.monitor.Add(engines.Engine{
		Module:     h.info.ID,
		Name:       name,
		BaseURL:    baseURL,
		HealthPath: healthPath,
	})
}

// Degrade pasa el módulo a degraded y publica core.module.status.
func (h *Host) Degrade(reason, code string) {
	h.setPhaseIf(func(current Phase) bool {
		return current != PhaseFailed && current != PhaseDisabled && current != PhaseStopped
	}, PhaseDegraded, reason, code)
}

// Recover vuelve a active si el módulo estaba degraded.
func (h *Host) Recover() {
	h.setPhaseIf(func(current Phase) bool { return current == PhaseDegraded }, PhaseActive, "", "")
}

// Status devuelve el estado actual del módulo.
func (h *Host) Status() Status {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.status
}

// SetPhase cambia la fase del módulo y publica core.module.status. Lo usa el
// registro; los módulos usan Degrade y Recover.
func (h *Host) SetPhase(phase Phase, reason, code string) {
	h.setPhaseIf(func(Phase) bool { return true }, phase, reason, code)
}

// setPhaseIf cambia la fase solo si allowed acepta la actual, comprobándolo
// bajo el mismo cerrojo que el cambio (sin carrera con Stop).
func (h *Host) setPhaseIf(allowed func(Phase) bool, phase Phase, reason, code string) {
	h.mu.Lock()
	previous := h.status
	if !allowed(previous.Phase) {
		h.mu.Unlock()
		return
	}
	if previous.Phase == phase && previous.Reason == reason && previous.Code == code {
		h.mu.Unlock()
		return
	}
	next := Status{Module: h.info.ID, Phase: phase, Reason: reason, Code: code, Since: previous.Since}
	if previous.Phase != phase {
		next.Since = time.Now()
	}
	h.status = next
	h.mu.Unlock()
	if h.bus != nil {
		h.bus.Publish(coreTopic, next)
	}
}

// StatusFragment registra un trozo del estado común en path (con puntos).
func (h *Host) StatusFragment(path string, fn func(ctx context.Context) any) {
	h.fragments.Register(h.info.ID, path, fn)
}

// Router registra las rutas de un módulo.
type Router struct {
	host              *Host
	hasLegacyListener bool
	mu                sync.Mutex
	routes            []Route
}

// NewRouter crea el Router de un módulo.
func NewRouter(h *Host, hasLegacyListener bool) *Router {
	return &Router{host: h, hasLegacyListener: hasLegacyListener}
}

// Handle registra una ruta bajo /api/<id>/; pattern puede llevar método.
func (r *Router) Handle(pattern string, h http.Handler) {
	method, path := splitPattern(pattern)
	requireLeadingSlash(path, pattern)
	if path == "/" {
		path = "/api/" + r.host.ID() + "/"
	} else {
		path = "/api/" + r.host.ID() + path
	}
	r.add(Route{Module: r.host.ID(), Pattern: joinPattern(method, path), Handler: r.wrap(h), Kind: RouteAPI})
}

// HandleOwnListener registra una ruta para la escucha heredada del módulo.
func (r *Router) HandleOwnListener(pattern string, h http.Handler) {
	method, path := splitPattern(pattern)
	requireLeadingSlash(path, pattern)
	if !r.hasLegacyListener {
		r.host.Logger().Printf("aviso: ruta %q con HandleOwnListener sin escucha heredada configurada; no se sirve", pattern)
		return
	}
	r.add(Route{Module: r.host.ID(), Pattern: joinPattern(method, path), Handler: r.wrap(h), Kind: RouteOwnListener})
}

func (r *Router) add(route Route) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.routes = append(r.routes, route)
}

// Routes devuelve una copia de las rutas registradas.
func (r *Router) Routes() []Route {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Route, len(r.routes))
	copy(out, r.routes)
	return out
}

func (r *Router) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		status := r.host.Status()
		switch status.Phase {
		case PhaseFailed, PhaseDisabled, PhaseStopped:
			httpxWriteUnavailable(w, r.host.ID(), string(status.Phase))
			return
		}
		defer func() {
			if rec := recover(); rec != nil {
				if rec == http.ErrAbortHandler {
					panic(rec)
				}
				r.host.Logger().Printf("pánico en %s %s: %v\n%s",
					req.Method, req.URL.Path, rec, stackTrace())
				reason := fmt.Sprintf("pánico en %s %s: %v", req.Method, req.URL.Path, rec)
				r.host.Degrade(reason, "core.internal_error")
				httpxWriteInternalError(w, rec)
			}
		}()
		next.ServeHTTP(w, req)
	})
}

func splitPattern(pattern string) (method, path string) {
	trimmed := strings.TrimSpace(pattern)
	if i := strings.IndexByte(trimmed, ' '); i >= 0 {
		return strings.TrimSpace(trimmed[:i]), strings.TrimSpace(trimmed[i+1:])
	}
	return "", trimmed
}

func requireLeadingSlash(path, original string) {
	if path == "" || !strings.HasPrefix(path, "/") {
		panic(fmt.Sprintf("core/host: el patrón %q debe tener una ruta que empiece por /", original))
	}
}

func joinPattern(method, path string) string {
	if method == "" {
		return path
	}
	return method + " " + path
}

func containsString(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

func stackTrace() []byte {
	return debug.Stack()
}

func httpxWriteUnavailable(w http.ResponseWriter, module, phase string) {
	httpx.WriteError(w, http.StatusServiceUnavailable, "core.module_unavailable",
		fmt.Sprintf("el módulo %s no está disponible (fase %s); revisa su estado en /api/core/modules", module, phase))
}

// httpxWriteInternalError responde 500 sin el valor del pánico, que solo va
// al registro.
func httpxWriteInternalError(w http.ResponseWriter, _ any) {
	httpx.WriteError(w, http.StatusInternalServerError, "core.internal_error",
		"error interno; el detalle está en el registro de lauds")
}
