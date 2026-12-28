package host

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"sync"
	"testing"

	"lauds/core/configfile"
)

type greeter interface {
	Greet() string
}

type otherService interface {
	Other() string
}

type greeterImpl struct{}

func (greeterImpl) Greet() string { return "hola" }

func newTestHost(id string, provides []string, services *ServiceStore, active func(string) bool) *Host {
	cfg := &configfile.File{
		Core:    configfile.DefaultCore(),
		Modules: map[string]json.RawMessage{},
	}
	return New(Deps{
		Info:     Info{ID: id, Name: id, Provides: provides},
		Config:   cfg,
		Services: services,
		Logger:   log.New(&bytes.Buffer{}, "", 0),
		Active:   active,
	})
}

func TestProvideRejectsForeignAndUndeclaredNames(t *testing.T) {
	h := newTestHost("a", []string{"a.x"}, NewServiceStore(), nil)

	if err := h.Provide("b.x", greeterImpl{}); !errors.Is(err, ErrServiceName) {
		t.Errorf("prefijo ajeno: error = %v, se esperaba ErrServiceName", err)
	}
	if err := h.Provide("a.y", greeterImpl{}); !errors.Is(err, ErrServiceName) {
		t.Errorf("no declarado: error = %v, se esperaba ErrServiceName", err)
	}
	if err := h.Provide("a.x", greeterImpl{}); err != nil {
		t.Fatalf("Provide válido: %v", err)
	}
	if err := h.Provide("a.x", greeterImpl{}); !errors.Is(err, ErrServiceName) {
		t.Errorf("duplicado: error = %v, se esperaba ErrServiceName", err)
	}
}

func TestLookupValidatesTypeAndAvailability(t *testing.T) {
	store := NewServiceStore()
	active := true
	provider := newTestHost("a", []string{"a.x"}, store, func(string) bool { return active })
	if err := provider.Provide("a.x", greeterImpl{}); err != nil {
		t.Fatalf("Provide: %v", err)
	}
	consumer := newTestHost("b", nil, store, func(id string) bool { return id == "a" && active })

	var notInterface string
	if err := consumer.Lookup("a.x", &notInterface); !errors.Is(err, ErrServiceType) {
		t.Errorf("destino que no es puntero a interfaz: error = %v, se esperaba ErrServiceType", err)
	}
	if err := consumer.Lookup("a.x", new(greeterImpl)); !errors.Is(err, ErrServiceType) {
		t.Errorf("destino que no es interfaz: error = %v, se esperaba ErrServiceType", err)
	}

	var other otherService
	if err := consumer.Lookup("a.x", &other); !errors.Is(err, ErrServiceType) {
		t.Errorf("implementación que no cumple la interfaz: error = %v, se esperaba ErrServiceType", err)
	}

	var target greeter
	if err := consumer.Lookup("a.x", &target); err != nil {
		t.Fatalf("Lookup válido: %v", err)
	}
	if target == nil || target.Greet() != "hola" {
		t.Errorf("Lookup no rellenó la interfaz: %#v", target)
	}

	var missing greeter
	if err := consumer.Lookup("a.inexistente", &missing); !errors.Is(err, ErrUnknownService) {
		t.Errorf("servicio inexistente: error = %v, se esperaba ErrUnknownService", err)
	}
	active = false
	if err := consumer.Lookup("a.x", &target); !errors.Is(err, ErrUnknownService) {
		t.Errorf("proveedor no activo: error = %v, se esperaba ErrUnknownService", err)
	}
}

func TestStatusFragmentsMergeInParallelAndRecoverPanics(t *testing.T) {
	store := NewFragmentStore()
	var logBuf bytes.Buffer
	logger := log.New(&logBuf, "", 0)
	cfg := &configfile.File{Core: configfile.DefaultCore(), Modules: map[string]json.RawMessage{}}

	hA := New(Deps{Info: Info{ID: "a"}, Config: cfg, Fragments: store})
	hB := New(Deps{Info: Info{ID: "b"}, Config: cfg, Fragments: store})
	hA.StatusFragment("workers.compression", func(context.Context) any { return "ok" })
	hB.StatusFragment("workers.downloads", func(context.Context) any { return "running" })
	hB.StatusFragment("catalog", func(context.Context) any { return map[string]any{"loaded": true} })
	hB.StatusFragment("boom", func(context.Context) any { panic("fallo de prueba") })

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_ = hA.Status()
	}()

	result := store.Collect(context.Background(), nil, logger)
	wg.Wait()

	workers, ok := result["workers"].(map[string]any)
	if !ok {
		t.Fatalf("workers no es un objeto: %#v", result["workers"])
	}
	if workers["compression"] != "ok" || workers["downloads"] != "running" {
		t.Errorf("workers = %#v", workers)
	}
	catalog, ok := result["catalog"].(map[string]any)
	if !ok || catalog["loaded"] != true {
		t.Errorf("catalog = %#v", result["catalog"])
	}
	value, exists := result["boom"]
	if !exists || value != nil {
		t.Errorf("boom = %#v, exists=%v; se esperaba null", value, exists)
	}
	if !bytes.Contains(logBuf.Bytes(), []byte("pánico")) {
		t.Errorf("no se registró el pánico: %q", logBuf.String())
	}
}

func TestStatusFragmentDuplicatePanics(t *testing.T) {
	store := NewFragmentStore()
	cfg := &configfile.File{Core: configfile.DefaultCore(), Modules: map[string]json.RawMessage{}}
	hA := New(Deps{Info: Info{ID: "a"}, Config: cfg, Fragments: store})
	hB := New(Deps{Info: Info{ID: "b"}, Config: cfg, Fragments: store})
	hA.StatusFragment("same", func(context.Context) any { return 1 })

	defer func() {
		if rec := recover(); rec == nil {
			t.Fatal("se esperaba pánico al registrar dos veces la misma ruta")
		}
	}()
	hB.StatusFragment("same", func(context.Context) any { return 2 })
}
