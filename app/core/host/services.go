package host

import (
	"fmt"
	"sync"
)

// ServiceStore guarda las implementaciones de servicios que ofrecen los
// módulos, compartidas por todos los Host del registro.
type ServiceStore struct {
	mu    sync.Mutex
	impls map[string]serviceEntry
}

type serviceEntry struct {
	module string
	impl   any
}

// NewServiceStore crea un almacén de servicios vacío.
func NewServiceStore() *ServiceStore {
	return &ServiceStore{impls: make(map[string]serviceEntry)}
}

func (s *ServiceStore) provide(module, name string, impl any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.impls[name]; exists {
		return fmt.Errorf("servicio duplicado")
	}
	s.impls[name] = serviceEntry{module: module, impl: impl}
	return nil
}

func (s *ServiceStore) get(name string) (impl any, module string, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, exists := s.impls[name]
	if !exists {
		return nil, "", false
	}
	return entry.impl, entry.module, true
}

// Provider devuelve el módulo que ofrece el servicio, si alguno lo hace.
func (s *ServiceStore) Provider(name string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, exists := s.impls[name]
	if !exists {
		return "", false
	}
	return entry.module, true
}
