// Vigila la salud de los motores externos (servicios HTTP en 127.0.0.1).
package engines

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

// DefaultInterval es el intervalo de comprobación por defecto.
const DefaultInterval = 30 * time.Second

// maxHealthBody limita cuánto se lee del cuerpo de una respuesta de salud.
const maxHealthBody = 4 << 10

// Engine describe un motor externo que vigilar.
type Engine struct {
	Module     string
	Name       string
	BaseURL    *url.URL
	HealthPath string // p. ej. "/health"
}

// State es el último estado conocido de un motor.
type State struct {
	Engine  string    `json:"engine"`
	Module  string    `json:"module"`
	OK      bool      `json:"ok"`
	Detail  string    `json:"detail,omitempty"`
	Checked time.Time `json:"checked"`
}

// Monitor comprueba periódicamente los motores registrados.
type Monitor struct {
	client   *http.Client
	interval time.Duration
	onChange func(State)

	checkMu sync.Mutex // serializa CheckNow
	mu      sync.Mutex
	engines []*engineState
	byKey   map[string]*engineState
}

type engineState struct {
	engine  Engine
	state   State
	checked bool
}

// DefaultTimeout es el plazo de cada comprobación cuando NewMonitor recibe un
// cliente nil: un motor colgado no debe bloquear la vigilancia de los demás.
const DefaultTimeout = 5 * time.Second

// NewMonitor crea un monitor. Un cliente nil usa uno con DefaultTimeout; un
// intervalo menor o igual que cero usa DefaultInterval.
func NewMonitor(client *http.Client, interval time.Duration, onChange func(State)) *Monitor {
	if client == nil {
		client = &http.Client{Timeout: DefaultTimeout}
	}
	if interval <= 0 {
		interval = DefaultInterval
	}
	return &Monitor{
		client:   client,
		interval: interval,
		onChange: onChange,
		byKey:    make(map[string]*engineState),
	}
}

// Add registra un motor para vigilarlo.
func (m *Monitor) Add(e Engine) {
	key := keyOf(e)
	m.mu.Lock()
	defer m.mu.Unlock()
	if existing, ok := m.byKey[key]; ok {
		existing.engine = e
		return
	}
	entry := &engineState{
		engine: e,
		state:  State{Engine: e.Name, Module: e.Module},
	}
	m.byKey[key] = entry
	m.engines = append(m.engines, entry)
}

// Run comprueba todos los motores al empezar y luego cada intervalo hasta que
// se cancele ctx.
func (m *Monitor) Run(ctx context.Context) {
	m.CheckNow(ctx)
	ticker := time.NewTicker(m.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.CheckNow(ctx)
		}
	}
}

// States devuelve el último estado de cada motor, ordenado por módulo y nombre.
func (m *Monitor) States() []State {
	m.mu.Lock()
	defer m.mu.Unlock()
	states := make([]State, 0, len(m.engines))
	for _, entry := range m.engines {
		states = append(states, entry.state)
	}
	sort.Slice(states, func(i, j int) bool {
		if states[i].Module != states[j].Module {
			return states[i].Module < states[j].Module
		}
		return states[i].Engine < states[j].Engine
	})
	return states
}

// CheckNow comprueba todos los motores una vez y avisa de los cambios de OK.
// Las comprobaciones se serializan (checkMu) para que una vieja no pise a una
// nueva, y una comprobación cortada por ctx no cambia ningún estado: al apagar
// no se dan por caídos motores que siguen vivos.
func (m *Monitor) CheckNow(ctx context.Context) {
	m.checkMu.Lock()
	defer m.checkMu.Unlock()
	m.mu.Lock()
	engines := make([]Engine, len(m.engines))
	for i, entry := range m.engines {
		engines[i] = entry.engine
	}
	client := m.client
	onChange := m.onChange
	m.mu.Unlock()

	results := make([]State, len(engines))
	var wg sync.WaitGroup
	for i, eng := range engines {
		wg.Add(1)
		go func(i int, eng Engine) {
			defer wg.Done()
			results[i] = check(ctx, client, eng)
		}(i, eng)
	}
	wg.Wait()
	if ctx.Err() != nil {
		return
	}

	var changed []State
	m.mu.Lock()
	for i, eng := range engines {
		entry, ok := m.byKey[keyOf(eng)]
		if !ok {
			continue
		}
		state := results[i]
		state.Module = entry.engine.Module
		state.Engine = entry.engine.Name
		previous := entry.state
		wasChecked := entry.checked
		entry.state = state
		entry.checked = true
		if !wasChecked || previous.OK != state.OK {
			changed = append(changed, state)
		}
	}
	m.mu.Unlock()

	if onChange != nil {
		for _, state := range changed {
			onChange(state)
		}
	}
}

func check(ctx context.Context, client *http.Client, eng Engine) State {
	state := State{Engine: eng.Name, Module: eng.Module}
	if eng.BaseURL == nil {
		state.Checked = time.Now()
		state.Detail = "no responde: la URL base está vacía"
		return state
	}
	target := strings.TrimSuffix(eng.BaseURL.String(), "/") + eng.HealthPath
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		state.Checked = time.Now()
		state.Detail = "no responde: " + err.Error()
		return state
	}
	resp, err := client.Do(req)
	if err != nil {
		state.Checked = time.Now()
		state.Detail = "no responde: " + err.Error()
		return state
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxHealthBody))
	state.Checked = time.Now()
	if resp.StatusCode >= http.StatusOK && resp.StatusCode < http.StatusMultipleChoices {
		state.OK = true
		return state
	}
	state.Detail = fmt.Sprintf("HTTP %d", resp.StatusCode)
	return state
}

func keyOf(e Engine) string {
	return e.Module + "\x00" + e.Name
}
