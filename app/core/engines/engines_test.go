package engines_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"lauds/core/engines"
)

type stateRecorder struct {
	mu     sync.Mutex
	states []engines.State
}

func (r *stateRecorder) add(s engines.State) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.states = append(r.states, s)
}

func (r *stateRecorder) snapshot() []engines.State {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]engines.State, len(r.states))
	copy(out, r.states)
	return out
}

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("url.Parse(%q): %v", raw, err)
	}
	return u
}

func TestMonitorHealthyThenDownReportsOncePerChange(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	rec := &stateRecorder{}
	monitor := engines.NewMonitor(&http.Client{Timeout: 2 * time.Second}, time.Hour, rec.add)
	monitor.Add(engines.Engine{
		Module:     "biblioteca",
		Name:       "servicio",
		BaseURL:    mustURL(t, srv.URL),
		HealthPath: "/health",
	})

	monitor.CheckNow(context.Background())
	states := monitor.States()
	if len(states) != 1 || !states[0].OK || states[0].Detail != "" {
		t.Fatalf("estado sano inesperado: %+v", states)
	}
	if states[0].Engine != "servicio" || states[0].Module != "biblioteca" || states[0].Checked.IsZero() {
		t.Fatalf("estado incompleto: %+v", states[0])
	}
	if got := rec.snapshot(); len(got) != 1 || !got[0].OK {
		t.Fatalf("onChange tras sano = %+v", got)
	}

	srv.Close()
	monitor.CheckNow(context.Background())
	states = monitor.States()
	if states[0].OK || !strings.HasPrefix(states[0].Detail, "no responde:") {
		t.Fatalf("estado caído inesperado: %+v", states[0])
	}
	if got := rec.snapshot(); len(got) != 2 || got[1].OK {
		t.Fatalf("onChange tras caída = %+v", got)
	}

	monitor.CheckNow(context.Background())
	if got := rec.snapshot(); len(got) != 2 {
		t.Fatalf("no debía avisar otra vez sin cambio: %+v", got)
	}
}

func TestMonitorNon2xxDetail(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	rec := &stateRecorder{}
	monitor := engines.NewMonitor(&http.Client{Timeout: 2 * time.Second}, time.Hour, rec.add)
	monitor.Add(engines.Engine{
		Module:     "vigilia",
		Name:       "cine",
		BaseURL:    mustURL(t, srv.URL),
		HealthPath: "/health",
	})
	monitor.CheckNow(context.Background())
	states := monitor.States()
	if states[0].OK || states[0].Detail != "HTTP 503" {
		t.Fatalf("estado = %+v", states[0])
	}
	if got := rec.snapshot(); len(got) != 1 || got[0].OK {
		t.Fatalf("la primera comprobación debe avisar aunque sea fallo: %+v", got)
	}
}

func TestMonitorStatesSorted(t *testing.T) {
	monitor := engines.NewMonitor(nil, time.Hour, nil)
	monitor.Add(engines.Engine{Module: "z", Name: "b", BaseURL: mustURL(t, "http://127.0.0.1:1"), HealthPath: "/"})
	monitor.Add(engines.Engine{Module: "a", Name: "z", BaseURL: mustURL(t, "http://127.0.0.1:1"), HealthPath: "/"})
	monitor.Add(engines.Engine{Module: "a", Name: "a", BaseURL: mustURL(t, "http://127.0.0.1:1"), HealthPath: "/"})

	states := monitor.States()
	if len(states) != 3 {
		t.Fatalf("estados = %d", len(states))
	}
	if states[0].Module != "a" || states[0].Engine != "a" ||
		states[1].Module != "a" || states[1].Engine != "z" ||
		states[2].Module != "z" || states[2].Engine != "b" {
		t.Fatalf("orden = %+v", states)
	}
}

func TestMonitorRunChecksImmediatelyAndStops(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	called := make(chan engines.State, 1)
	monitor := engines.NewMonitor(&http.Client{Timeout: 2 * time.Second}, time.Hour, func(s engines.State) {
		select {
		case called <- s:
		default:
		}
	})
	monitor.Add(engines.Engine{
		Module:     "biblioteca",
		Name:       "servicio",
		BaseURL:    mustURL(t, srv.URL),
		HealthPath: "/health",
	})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		monitor.Run(ctx)
		close(done)
	}()

	select {
	case state := <-called:
		if !state.OK {
			t.Fatalf("estado inicial = %+v", state)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("Run no comprobó al empezar")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("Run no terminó al cancelar ctx")
	}
}

func TestDefaultInterval(t *testing.T) {
	if engines.DefaultInterval != 30*time.Second {
		t.Fatalf("DefaultInterval = %v", engines.DefaultInterval)
	}
}
