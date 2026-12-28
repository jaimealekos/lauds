// Ciclo de vida de los módulos, orden por servicios y aislamiento de fallos.
package registry

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"lauds/core/configfile"
	"lauds/core/engines"
	"lauds/core/events"
	"lauds/core/host"
)

const (
	defaultStopWait = 15 * time.Second
	moduleIDPattern = `^[a-z]+$`
)

var validModuleID = regexp.MustCompile(moduleIDPattern)

// Options reúne las dependencias y ajustes del registro.
type Options struct {
	Config   *configfile.File
	Bus      *events.Bus
	Monitor  *engines.Monitor
	Logger   *log.Logger
	StopWait time.Duration // plazo de parada por módulo; por defecto 15 s
}

// Registry guarda los módulos, su orden y su estado.
type Registry struct {
	config   *configfile.File
	bus      *events.Bus
	monitor  *engines.Monitor
	logger   *log.Logger
	stopWait time.Duration

	services  *host.ServiceStore
	fragments *host.FragmentStore

	mu         sync.Mutex
	entries    map[string]*entry
	order      []string
	bootOrder  []string
	routers    map[string]*host.Router
	runCancel  context.CancelFunc
	engineDown map[string]map[string]bool
}

type entry struct {
	module host.Module
	info   host.Info
	host   *host.Host
}

// New crea un registro vacío.
func New(opts Options) *Registry {
	logger := opts.Logger
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	config := opts.Config
	if config == nil {
		config = &configfile.File{Core: configfile.DefaultCore()}
	}
	bus := opts.Bus
	if bus == nil {
		bus = events.NewBus(logger)
	}
	stopWait := opts.StopWait
	if stopWait <= 0 {
		stopWait = defaultStopWait
	}
	r := &Registry{
		config:     config,
		bus:        bus,
		logger:     logger,
		stopWait:   stopWait,
		services:   host.NewServiceStore(),
		fragments:  host.NewFragmentStore(),
		entries:    make(map[string]*entry),
		routers:    make(map[string]*host.Router),
		engineDown: make(map[string]map[string]bool),
	}
	if opts.Monitor != nil {
		r.monitor = opts.Monitor
	} else {
		r.monitor = engines.NewMonitor(nil, engines.DefaultInterval, r.OnEngineChange)
	}
	return r
}

// Register añade un módulo antes de Prepare. El ID debe ser [a-z]+ y no repetirse.
func (r *Registry) Register(m host.Module) error {
	if m == nil {
		return fmt.Errorf("registry: no se puede registrar un módulo nulo")
	}
	info := m.Info()
	if !validModuleID.MatchString(info.ID) {
		return fmt.Errorf("registry: ID de módulo no válido %q; usa solo letras minúsculas de la a a la z", info.ID)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.entries[info.ID]; exists {
		return fmt.Errorf("registry: el módulo %q ya está registrado; cada módulo debe tener un ID único", info.ID)
	}
	h := host.New(host.Deps{
		Info:      info,
		Config:    r.config,
		Bus:       r.bus,
		Monitor:   r.monitor,
		Logger:    r.logger,
		Services:  r.services,
		Fragments: r.fragments,
		Active:    r.moduleActive,
	})
	r.entries[info.ID] = &entry{module: m, info: info, host: h}
	r.order = append(r.order, info.ID)
	return nil
}

// Prepare calcula el orden por servicios, marca los apagados y prepara cada
// módulo aislado de los fallos de los demás.
func (r *Registry) Prepare(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	r.mu.Lock()
	disabled := r.disabledSet()
	r.warnUnknownConfig(disabled)
	for _, id := range r.order {
		if r.entries[id].info.Required && disabled[id] {
			r.mu.Unlock()
			return fmt.Errorf("registry: el módulo obligatorio %s está en disabled de lauds.json; quítalo de la lista para arrancar", id)
		}
	}
	infos := make(map[string]host.Info, len(r.entries))
	for id, e := range r.entries {
		infos[id] = e.info
	}
	order, err := topoOrder(r.order, infos)
	if err != nil {
		r.mu.Unlock()
		return err
	}
	r.bootOrder = order
	r.mu.Unlock()

	for _, id := range order {
		r.mu.Lock()
		e := r.entries[id]
		r.mu.Unlock()
		if disabled[id] {
			e.host.SetPhase(host.PhaseDisabled,
				"módulo apagado en la lista disabled de lauds.json", "core.module_disabled")
			continue
		}
		if reason, missing := r.missingRequired(e.info); missing {
			e.host.SetPhase(host.PhaseFailed, reason, "core.missing_service")
			r.logger.Printf("módulo %s: %s", id, reason)
			if e.info.Required {
				return fmt.Errorf("registry: el módulo obligatorio %s falló al preparar: %s", id, reason)
			}
			continue
		}
		if err := safePrepare(ctx, e.module, e.host); err != nil {
			e.host.SetPhase(host.PhaseFailed, err.Error(), "core.prepare_failed")
			r.logger.Printf("módulo %s: fallo al preparar: %v", id, err)
			if e.info.Required {
				return fmt.Errorf("registry: el módulo obligatorio %s falló al preparar: %w", id, err)
			}
			continue
		}
		e.host.SetPhase(host.PhasePrepared, "", "")
	}
	return nil
}

func (r *Registry) missingRequired(info host.Info) (string, bool) {
	for _, service := range info.Requires {
		provider, ok := r.services.Provider(service)
		if !ok || !r.moduleActive(provider) {
			return fmt.Sprintf("falta el servicio %s que requiere el módulo %s; revisa que su proveedor esté registrado y se prepare antes",
				service, info.ID), true
		}
	}
	return "", false
}

func (r *Registry) disabledSet() map[string]bool {
	disabled := make(map[string]bool, len(r.config.Disabled))
	for _, id := range r.config.Disabled {
		disabled[id] = true
	}
	return disabled
}

func (r *Registry) warnUnknownConfig(disabled map[string]bool) {
	ids := make([]string, 0, len(disabled))
	for id := range disabled {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if _, ok := r.entries[id]; !ok {
			r.logger.Printf("aviso: el módulo %q está en disabled de lauds.json pero no está registrado", id)
		}
	}
	moduleIDs := make([]string, 0, len(r.config.Modules))
	for id := range r.config.Modules {
		moduleIDs = append(moduleIDs, id)
	}
	sort.Strings(moduleIDs)
	for _, id := range moduleIDs {
		if _, ok := r.entries[id]; !ok {
			r.logger.Printf("aviso: lauds.json tiene sección modules.%s pero ese módulo no está registrado", id)
		}
	}
}

func (r *Registry) moduleActive(module string) bool {
	r.mu.Lock()
	e, ok := r.entries[module]
	r.mu.Unlock()
	if !ok {
		return false
	}
	switch e.host.Status().Phase {
	case host.PhasePrepared, host.PhaseActive, host.PhaseDegraded:
		return true
	}
	return false
}

// Mount llama a Mount en cada módulo y monta sus rutas en mux. Las rutas de
// módulos fallidos o apagados también se montan para que respondan 503.
func (r *Registry) Mount(mux *http.ServeMux) {
	order := r.startupOrder()
	legacyModules := r.legacyListenerModules()
	for _, id := range order {
		r.mu.Lock()
		e := r.entries[id]
		r.mu.Unlock()
		router := host.NewRouter(e.host, legacyModules[id])
		if err := safeMount(e.module, router); err != nil {
			r.markMountFailed(e, err)
		}
		r.mu.Lock()
		r.routers[id] = router
		r.mu.Unlock()
		if err := registerRoutes(mux, router.Routes()); err != nil {
			r.markMountFailed(e, err)
		}
	}
}

// markMountFailed deja failed a un módulo cuyo montaje falló, salvo si está
// apagado (disabled): ese conserva su fase.
func (r *Registry) markMountFailed(e *entry, err error) {
	r.logger.Printf("módulo %s: fallo al montar rutas: %v", e.info.ID, err)
	if e.host.Status().Phase == host.PhaseDisabled {
		return
	}
	e.host.SetPhase(host.PhaseFailed, err.Error(), "core.mount_failed")
}

// registerRoutes registra en mux las rutas de la escucha principal. Un patrón
// inválido o repetido (ServeMux entra en pánico) se devuelve como error.
func registerRoutes(mux *http.ServeMux, routes []host.Route) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("ruta inválida o repetida: %v", p)
		}
	}()
	for _, route := range routes {
		if route.Kind == host.RouteOwnListener {
			continue
		}
		mux.Handle(route.Pattern, route.Handler)
	}
	return nil
}

func (r *Registry) legacyListenerModules() map[string]bool {
	out := make(map[string]bool)
	for _, listener := range r.config.Core.LegacyListeners {
		out[listener.Module] = true
	}
	return out
}

// Start arranca los módulos preparados en orden. Un fallo deja failed al
// módulo y a los que lo requieren, sin parar a los demás.
func (r *Registry) Start(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	runCtx, cancel := context.WithCancel(ctx)
	r.mu.Lock()
	r.runCancel = cancel
	r.mu.Unlock()

	for _, id := range r.startupOrder() {
		r.mu.Lock()
		e := r.entries[id]
		r.mu.Unlock()
		// Un módulo degradado entre Prepare y Start (motor caído) también arranca.
		if phase := e.host.Status().Phase; phase != host.PhasePrepared && phase != host.PhaseDegraded {
			continue
		}
		if err := safeStart(runCtx, e.module); err != nil {
			r.failWithDependents(id, err)
			if e.info.Required {
				return fmt.Errorf("registry: el módulo obligatorio %s falló al arrancar: %w", id, err)
			}
			continue
		}
		if e.host.Status().Phase == host.PhasePrepared {
			e.host.SetPhase(host.PhaseActive, "", "")
		}
	}
	return nil
}

func (r *Registry) failWithDependents(id string, err error) {
	r.mu.Lock()
	e := r.entries[id]
	r.mu.Unlock()
	reason := fmt.Sprintf("falló al arrancar: %v", err)
	e.host.SetPhase(host.PhaseFailed, reason, "core.start_failed")
	r.logger.Printf("módulo %s: %s", id, reason)

	queue := []string{id}
	seen := map[string]bool{id: true}
	for len(queue) > 0 {
		failed := queue[0]
		queue = queue[1:]
		services := r.providedBy(failed)
		for _, otherID := range r.startupOrder() {
			if seen[otherID] {
				continue
			}
			r.mu.Lock()
			other := r.entries[otherID]
			r.mu.Unlock()
			if !requiresAny(other.info, services) {
				continue
			}
			seen[otherID] = true
			depReason := fmt.Sprintf("su proveedor %s falló al arrancar: %v", failed, err)
			other.host.SetPhase(host.PhaseFailed, depReason, "core.start_failed")
			r.logger.Printf("módulo %s: %s", otherID, depReason)
			queue = append(queue, otherID)
		}
	}
}

func (r *Registry) providedBy(id string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.entries[id]
	if !ok {
		return nil
	}
	out := make([]string, len(e.info.Provides))
	copy(out, e.info.Provides)
	return out
}

func requiresAny(info host.Info, services []string) bool {
	for _, req := range info.Requires {
		for _, svc := range services {
			if req == svc {
				return true
			}
		}
	}
	return false
}

// Stop cancela el contexto de los módulos y los para en orden inverso,
// respetando el plazo por módulo sin bloquear a los demás.
func (r *Registry) Stop(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}
	r.mu.Lock()
	cancel := r.runCancel
	r.runCancel = nil
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}

	order := r.startupOrder()
	for i := len(order) - 1; i >= 0; i-- {
		id := order[i]
		r.mu.Lock()
		e := r.entries[id]
		r.mu.Unlock()
		switch e.host.Status().Phase {
		case host.PhasePrepared, host.PhaseActive, host.PhaseDegraded:
		default:
			continue
		}
		stopCtx, stopCancel := context.WithTimeout(ctx, r.stopWait)
		done := make(chan error, 1)
		go func() {
			done <- safeStop(stopCtx, e.module)
		}()
		select {
		case err := <-done:
			if err != nil {
				r.logger.Printf("módulo %s: error al parar: %v", id, err)
			}
		case <-stopCtx.Done():
			r.logger.Printf("módulo %s: no paró en el plazo de %s; se continúa con el apagado", id, r.stopWait)
		}
		stopCancel()
		e.host.SetPhase(host.PhaseStopped, "", "")
	}
}

// Statuses devuelve el estado de cada módulo en orden de arranque.
func (r *Registry) Statuses() []host.Status {
	order := r.startupOrder()
	out := make([]host.Status, 0, len(order))
	for _, id := range order {
		r.mu.Lock()
		e := r.entries[id]
		r.mu.Unlock()
		out = append(out, e.host.Status())
	}
	return out
}

// Infos devuelve la información de cada módulo en orden de arranque.
func (r *Registry) Infos() []host.Info {
	order := r.startupOrder()
	out := make([]host.Info, 0, len(order))
	for _, id := range order {
		r.mu.Lock()
		e := r.entries[id]
		r.mu.Unlock()
		out = append(out, e.module.Info())
	}
	return out
}

// Module devuelve el módulo, su Host y si existe.
func (r *Registry) Module(id string) (host.Module, *host.Host, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.entries[id]
	if !ok {
		return nil, nil, false
	}
	return e.module, e.host, true
}

// ModuleRoutes devuelve las rutas registradas por un módulo.
func (r *Registry) ModuleRoutes(id string) []host.Route {
	r.mu.Lock()
	router, ok := r.routers[id]
	r.mu.Unlock()
	if !ok {
		return nil
	}
	return router.Routes()
}

// StatusFragments une los trozos de estado de los módulos no apagados.
func (r *Registry) StatusFragments(ctx context.Context) map[string]any {
	include := func(id string) bool {
		r.mu.Lock()
		e, ok := r.entries[id]
		r.mu.Unlock()
		if !ok {
			return false
		}
		switch e.host.Status().Phase {
		case host.PhasePrepared, host.PhaseActive, host.PhaseDegraded:
			return true
		}
		return false
	}
	return r.fragments.Collect(ctx, include, r.logger)
}

// OnEngineChange aplica al módulo el cambio de salud de un motor. Debe ser el
// onChange del monitor de motores.
func (r *Registry) OnEngineChange(state engines.State) {
	if state.Module == "" {
		return
	}
	r.mu.Lock()
	e, ok := r.entries[state.Module]
	if !ok {
		r.mu.Unlock()
		return
	}
	down := r.engineDown[state.Module]
	if state.OK {
		if down != nil {
			delete(down, state.Engine)
		}
		empty := len(down) == 0
		r.mu.Unlock()
		if empty {
			current := e.host.Status()
			if current.Phase == host.PhaseDegraded && current.Code == "core.engine_down" {
				e.host.Recover()
			}
		}
		return
	}
	if down == nil {
		down = make(map[string]bool)
		r.engineDown[state.Module] = down
	}
	down[state.Engine] = true
	r.mu.Unlock()
	reason := fmt.Sprintf("el motor %s no responde: %s", state.Engine, state.Detail)
	e.host.Degrade(reason, "core.engine_down")
}

func (r *Registry) startupOrder() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.bootOrder) == len(r.order) {
		out := make([]string, len(r.bootOrder))
		copy(out, r.bootOrder)
		return out
	}
	out := make([]string, len(r.order))
	copy(out, r.order)
	return out
}

func topoOrder(order []string, infos map[string]host.Info) ([]string, error) {
	providers := make(map[string]string)
	for _, id := range order {
		for _, service := range infos[id].Provides {
			if _, exists := providers[service]; !exists {
				providers[service] = id
			}
		}
	}
	edges := make(map[string]map[string]bool, len(order))
	indegree := make(map[string]int, len(order))
	for _, id := range order {
		edges[id] = make(map[string]bool)
		indegree[id] = 0
	}
	for _, id := range order {
		info := infos[id]
		needed := append(append([]string{}, info.Requires...), info.Optional...)
		for _, service := range needed {
			provider, ok := providers[service]
			if !ok || provider == id {
				continue
			}
			if !edges[provider][id] {
				edges[provider][id] = true
				indegree[id]++
			}
		}
	}
	remaining := make(map[string]bool, len(order))
	for _, id := range order {
		remaining[id] = true
	}
	result := make([]string, 0, len(order))
	for len(result) < len(order) {
		chosen := ""
		for _, id := range order {
			if remaining[id] && indegree[id] == 0 {
				chosen = id
				break
			}
		}
		if chosen == "" {
			var cyclic []string
			for _, id := range order {
				if remaining[id] {
					cyclic = append(cyclic, id)
				}
			}
			return nil, fmt.Errorf("registry: dependencias circulares entre módulos (%s); revisa Provides y Requires",
				strings.Join(cyclic, ", "))
		}
		delete(remaining, chosen)
		result = append(result, chosen)
		for dependent := range edges[chosen] {
			indegree[dependent]--
		}
	}
	return result, nil
}

func safePrepare(ctx context.Context, m host.Module, h *host.Host) (err error) {
	defer func() {
		if rec := recover(); rec != nil {
			err = fmt.Errorf("pánico al preparar: %v", rec)
		}
	}()
	return m.Prepare(ctx, h)
}

func safeMount(m host.Module, router *host.Router) (err error) {
	defer func() {
		if rec := recover(); rec != nil {
			err = fmt.Errorf("pánico al montar rutas: %v", rec)
		}
	}()
	m.Mount(router)
	return nil
}

func safeStart(ctx context.Context, m host.Module) (err error) {
	defer func() {
		if rec := recover(); rec != nil {
			err = fmt.Errorf("pánico al arrancar: %v", rec)
		}
	}()
	return m.Start(ctx)
}

func safeStop(ctx context.Context, m host.Module) (err error) {
	defer func() {
		if rec := recover(); rec != nil {
			err = fmt.Errorf("pánico al parar: %v", rec)
		}
	}()
	return m.Stop(ctx)
}
