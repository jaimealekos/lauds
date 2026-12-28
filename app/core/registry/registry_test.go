package registry_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"lauds/core/configfile"
	"lauds/core/engines"
	"lauds/core/host"
	"lauds/core/registry"
)

type testModule struct {
	info    host.Info
	prepare func(ctx context.Context, h *host.Host) error
	mount   func(r *host.Router)
	start   func(ctx context.Context) error
	stop    func(ctx context.Context) error
}

func (m *testModule) Info() host.Info { return m.info }
func (m *testModule) Prepare(ctx context.Context, h *host.Host) error {
	if m.prepare != nil {
		return m.prepare(ctx, h)
	}
	return nil
}
func (m *testModule) Mount(r *host.Router) {
	if m.mount != nil {
		m.mount(r)
	}
}
func (m *testModule) Start(ctx context.Context) error {
	if m.start != nil {
		return m.start(ctx)
	}
	return nil
}
func (m *testModule) Stop(ctx context.Context) error {
	if m.stop != nil {
		return m.stop(ctx)
	}
	return nil
}

func newModule(id string, provides, requires []string) *testModule {
	return &testModule{info: host.Info{ID: id, Name: id, Provides: provides, Requires: requires}}
}

func testConfig(t *testing.T, disabled ...string) *configfile.File {
	t.Helper()
	return &configfile.File{
		Core: configfile.Core{
			Listen:          ":8097",
			TrustedNetworks: []string{"127.0.0.1/32"},
			DataDir:         t.TempDir(),
			TmpDir:          t.TempDir(),
			WebDir:          t.TempDir(),
		},
		Modules:  map[string]json.RawMessage{},
		Disabled: disabled,
	}
}

func quietLogger(buf *bytes.Buffer) *log.Logger {
	return log.New(buf, "", 0)
}

func TestPrepareOrdersByServicesAndRejectsCycles(t *testing.T) {
	var order []string
	newReg := func(t *testing.T) *registry.Registry {
		return registry.New(registry.Options{Config: testConfig(t), Logger: quietLogger(&bytes.Buffer{})})
	}
	r := newReg(t)
	b := newModule("b", nil, []string{"a.x"})
	b.prepare = func(context.Context, *host.Host) error { order = append(order, "b"); return nil }
	a := newModule("a", []string{"a.x"}, nil)
	a.prepare = func(_ context.Context, h *host.Host) error {
		order = append(order, "a")
		return h.Provide("a.x", struct{}{})
	}
	c := newModule("c", nil, nil)
	c.prepare = func(context.Context, *host.Host) error { order = append(order, "c"); return nil }
	for _, m := range []host.Module{b, a, c} {
		if err := r.Register(m); err != nil {
			t.Fatalf("Register: %v", err)
		}
	}
	if err := r.Prepare(context.Background()); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	if strings.Join(order, ",") != "a,b,c" {
		t.Errorf("orden de prepare = %v; se esperaba a,b,c", order)
	}

	cyclic := newReg(t)
	ca := newModule("a", []string{"a.x"}, []string{"b.y"})
	cb := newModule("b", []string{"b.y"}, []string{"a.x"})
	prepared := 0
	ca.prepare = func(context.Context, *host.Host) error { prepared++; return nil }
	cb.prepare = func(context.Context, *host.Host) error { prepared++; return nil }
	if err := cyclic.Register(ca); err != nil {
		t.Fatalf("Register a: %v", err)
	}
	if err := cyclic.Register(cb); err != nil {
		t.Fatalf("Register b: %v", err)
	}
	if err := cyclic.Prepare(context.Background()); err == nil {
		t.Fatal("Prepare con ciclo debía devolver error")
	}
	if prepared != 0 {
		t.Errorf("con ciclo no se debía preparar nada; se prepararon %d módulos", prepared)
	}
	for _, status := range cyclic.Statuses() {
		if status.Phase != host.PhaseRegistered {
			t.Errorf("módulo %s: fase %s tras ciclo, se esperaba registered", status.Module, status.Phase)
		}
	}
}

func TestPrepareFailureIsolatesModules(t *testing.T) {
	r := registry.New(registry.Options{Config: testConfig(t), Logger: quietLogger(&bytes.Buffer{})})
	a := newModule("a", []string{"a.x"}, nil)
	a.prepare = func(context.Context, *host.Host) error { return errors.New("puerto ocupado") }
	b := newModule("b", nil, []string{"a.x"})
	c := newModule("c", nil, nil)
	preparedC := false
	c.prepare = func(context.Context, *host.Host) error { preparedC = true; return nil }
	for _, m := range []host.Module{a, b, c} {
		if err := r.Register(m); err != nil {
			t.Fatalf("Register: %v", err)
		}
	}
	if err := r.Prepare(context.Background()); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	statuses := statusMap(r.Statuses())
	if statuses["a"].Phase != host.PhaseFailed {
		t.Errorf("a: fase %s, se esperaba failed", statuses["a"].Phase)
	}
	if statuses["b"].Phase != host.PhaseFailed {
		t.Errorf("b: fase %s, se esperaba failed", statuses["b"].Phase)
	}
	if !strings.Contains(statuses["b"].Reason, "falta el servicio a.x") {
		t.Errorf("b: motivo = %q, se esperaba que faltara a.x", statuses["b"].Reason)
	}
	if statuses["c"].Phase != host.PhasePrepared || !preparedC {
		t.Errorf("c: fase %s, prepare=%v; se esperaba prepared", statuses["c"].Phase, preparedC)
	}
	if err := r.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	statuses = statusMap(r.Statuses())
	if statuses["c"].Phase != host.PhaseActive {
		t.Errorf("c: fase %s tras Start, se esperaba active", statuses["c"].Phase)
	}
}

func TestDisabledModulesAndRequiredDisabled(t *testing.T) {
	r := registry.New(registry.Options{Config: testConfig(t, "c"), Logger: quietLogger(&bytes.Buffer{})})
	c := newModule("c", nil, nil)
	wantPrepare := false
	c.prepare = func(context.Context, *host.Host) error { wantPrepare = true; return nil }
	if err := r.Register(c); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := r.Prepare(context.Background()); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	if wantPrepare {
		t.Error("el módulo apagado c no debía prepararse")
	}
	if statuses := statusMap(r.Statuses()); statuses["c"].Phase != host.PhaseDisabled {
		t.Errorf("c: fase %s, se esperaba disabled", statuses["c"].Phase)
	}

	required := registry.New(registry.Options{Config: testConfig(t, "b"), Logger: quietLogger(&bytes.Buffer{})})
	b := newModule("b", nil, nil)
	b.info.Required = true
	if err := required.Register(b); err != nil {
		t.Fatalf("Register required: %v", err)
	}
	if err := required.Prepare(context.Background()); err == nil {
		t.Fatal("Prepare con un módulo Required en disabled debía devolver error")
	}
}

func TestStartFailureMarksDependentsOnly(t *testing.T) {
	r := registry.New(registry.Options{Config: testConfig(t), Logger: quietLogger(&bytes.Buffer{})})
	a := newModule("a", []string{"a.x"}, nil)
	a.start = func(context.Context) error { return errors.New("no arranca") }
	b := newModule("b", nil, []string{"a.x"})
	c := newModule("c", nil, nil)
	for _, m := range []host.Module{a, b, c} {
		if err := r.Register(m); err != nil {
			t.Fatalf("Register: %v", err)
		}
	}
	if err := r.Prepare(context.Background()); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	if err := r.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	statuses := statusMap(r.Statuses())
	if statuses["a"].Phase != host.PhaseFailed || statuses["b"].Phase != host.PhaseFailed {
		t.Errorf("a=%s b=%s; se esperaban failed", statuses["a"].Phase, statuses["b"].Phase)
	}
	if statuses["c"].Phase != host.PhaseActive {
		t.Errorf("c=%s; se esperaba active", statuses["c"].Phase)
	}
}

func TestStopReverseOrderAndTimeout(t *testing.T) {
	var (
		mu        sync.Mutex
		stopOrder []string
		startCtxA context.Context
	)
	block := make(chan struct{})

	a := newModule("a", nil, nil)
	a.start = func(ctx context.Context) error { startCtxA = ctx; return nil }
	a.stop = func(context.Context) error {
		mu.Lock()
		stopOrder = append(stopOrder, "a")
		mu.Unlock()
		return nil
	}
	b := newModule("b", nil, nil)
	b.stop = func(context.Context) error {
		mu.Lock()
		stopOrder = append(stopOrder, "b")
		mu.Unlock()
		return nil
	}
	c := newModule("c", nil, nil)
	c.stop = func(context.Context) error {
		mu.Lock()
		stopOrder = append(stopOrder, "c")
		mu.Unlock()
		<-block
		return nil
	}
	var logBuf bytes.Buffer
	r := registry.New(registry.Options{
		Config:   testConfig(t),
		Logger:   quietLogger(&logBuf),
		StopWait: 30 * time.Millisecond,
	})
	for _, m := range []host.Module{a, b, c} {
		if err := r.Register(m); err != nil {
			t.Fatalf("Register: %v", err)
		}
	}
	if err := r.Prepare(context.Background()); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	if err := r.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	started := time.Now()
	r.Stop(context.Background())
	elapsed := time.Since(started)
	close(block)
	if elapsed > time.Second {
		t.Errorf("Stop tardó %s; no debe bloquearse con el módulo que no para", elapsed)
	}
	mu.Lock()
	got := append([]string(nil), stopOrder...)
	mu.Unlock()
	if strings.Join(got, ",") != "c,b,a" {
		t.Errorf("orden de parada = %v; se esperaba c,b,a", got)
	}
	if startCtxA == nil || startCtxA.Err() == nil {
		t.Error("el contexto de Start debía cancelarse al parar")
	}
	if !strings.Contains(logBuf.String(), "no paró en el plazo") {
		t.Errorf("no se registró el plazo agotado: %q", logBuf.String())
	}
	for _, status := range r.Statuses() {
		if status.Phase != host.PhaseStopped {
			t.Errorf("%s: fase %s, se esperaba stopped", status.Module, status.Phase)
		}
	}
}

func TestEngineChangeDegradesAndRecovers(t *testing.T) {
	r := registry.New(registry.Options{Config: testConfig(t), Logger: quietLogger(&bytes.Buffer{})})
	m := newModule("a", nil, nil)
	if err := r.Register(m); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := r.Prepare(context.Background()); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	if err := r.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	r.OnEngineChange(engines.State{Module: "a", Engine: "motor", OK: false, Detail: "HTTP 503"})
	status := statusMap(r.Statuses())["a"]
	if status.Phase != host.PhaseDegraded || status.Code != "core.engine_down" {
		t.Errorf("tras caer el motor: %+v, se esperaba degraded/core.engine_down", status)
	}
	if !strings.Contains(status.Reason, "motor") {
		t.Errorf("motivo = %q, se esperaba nombrar el motor", status.Reason)
	}
	r.OnEngineChange(engines.State{Module: "a", Engine: "motor", OK: true})
	status = statusMap(r.Statuses())["a"]
	if status.Phase != host.PhaseActive || status.Code != "" {
		t.Errorf("tras volver el motor: %+v, se esperaba active", status)
	}
}

func TestServiceErrorsThroughModules(t *testing.T) {
	var lookupErr error
	cfg := testConfig(t)
	r := registry.New(registry.Options{Config: cfg, Logger: quietLogger(&bytes.Buffer{})})
	a := newModule("a", []string{"a.x"}, nil)
	a.prepare = func(_ context.Context, h *host.Host) error {
		if err := h.Provide("b.x", struct{}{}); !errors.Is(err, host.ErrServiceName) {
			return fmt.Errorf("Provide con prefijo ajeno: %v", err)
		}
		return h.Provide("a.x", struct{}{})
	}
	b := newModule("b", nil, []string{"a.x"})
	b.prepare = func(_ context.Context, h *host.Host) error {
		var target string
		lookupErr = h.Lookup("a.x", &target)
		return nil
	}
	if err := r.Register(a); err != nil {
		t.Fatalf("Register a: %v", err)
	}
	if err := r.Register(b); err != nil {
		t.Fatalf("Register b: %v", err)
	}
	if err := r.Prepare(context.Background()); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	if !errors.Is(lookupErr, host.ErrServiceType) {
		t.Errorf("Lookup con destino que no es interfaz: error = %v, se esperaba ErrServiceType", lookupErr)
	}
}

func statusMap(statuses []host.Status) map[string]host.Status {
	out := make(map[string]host.Status, len(statuses))
	for _, status := range statuses {
		out[status.Module] = status
	}
	return out
}

func TestMountDuplicateRouteFailsOnlyThatModule(t *testing.T) {
	r := registry.New(registry.Options{Config: testConfig(t), Logger: quietLogger(&bytes.Buffer{})})
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {})
	a := newModule("a", nil, nil)
	a.mount = func(rt *host.Router) {
		rt.Handle("GET /x", ok)
		rt.Handle("GET /x", ok)
	}
	b := newModule("b", nil, nil)
	b.mount = func(rt *host.Router) { rt.Handle("GET /y", ok) }
	for _, m := range []host.Module{a, b} {
		if err := r.Register(m); err != nil {
			t.Fatalf("Register: %v", err)
		}
	}
	if err := r.Prepare(context.Background()); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	r.Mount(http.NewServeMux())
	statuses := statusMap(r.Statuses())
	if statuses["a"].Phase != host.PhaseFailed {
		t.Errorf("a: fase %s, se esperaba failed por la ruta repetida", statuses["a"].Phase)
	}
	if statuses["b"].Phase != host.PhasePrepared {
		t.Errorf("b: fase %s, se esperaba prepared", statuses["b"].Phase)
	}
}
