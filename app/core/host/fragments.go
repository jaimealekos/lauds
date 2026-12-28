package host

import (
	"context"
	"fmt"
	"log"
	"strings"
	"sync"
)

// Fragment es un trozo del estado común que aporta un módulo.
type Fragment struct {
	Module string
	Path   string
	Fn     func(ctx context.Context) any
}

// FragmentStore guarda los trozos del estado común de todos los módulos.
type FragmentStore struct {
	mu    sync.Mutex
	items []Fragment
	seen  map[string]bool
}

// NewFragmentStore crea un almacén de trozos de estado vacío.
func NewFragmentStore() *FragmentStore {
	return &FragmentStore{seen: make(map[string]bool)}
}

// Register añade un trozo de estado. Un path repetido es un error de
// programación y entra en pánico.
func (s *FragmentStore) Register(module, path string, fn func(ctx context.Context) any) {
	if fn == nil {
		panic(fmt.Sprintf("core/host: el módulo %s registró el trozo de estado %q sin función", module, path))
	}
	validateFragmentPath(module, path)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.seen[path] {
		panic(fmt.Sprintf("core/host: dos módulos registran el mismo trozo de estado %q (módulo %s); usa rutas distintas",
			path, module))
	}
	s.seen[path] = true
	s.items = append(s.items, Fragment{Module: module, Path: path, Fn: fn})
}

func validateFragmentPath(module, path string) {
	if path == "" {
		panic(fmt.Sprintf("core/host: el módulo %s registró un trozo de estado con ruta vacía", module))
	}
	for _, part := range strings.Split(path, ".") {
		if strings.TrimSpace(part) == "" || strings.TrimSpace(part) != part {
			panic(fmt.Sprintf("core/host: el módulo %s registró la ruta de estado %q no válida; usa segmentos separados por puntos sin espacios",
				module, path))
		}
	}
}

// Collect llama a los trozos de los módulos incluidos en paralelo y los une en
// un objeto anidado por los puntos de su ruta. Un trozo que entra en pánico
// queda como null y se registra.
func (s *FragmentStore) Collect(ctx context.Context, include func(module string) bool, logger *log.Logger) map[string]any {
	s.mu.Lock()
	items := make([]Fragment, 0, len(s.items))
	for _, item := range s.items {
		if include == nil || include(item.Module) {
			items = append(items, item)
		}
	}
	s.mu.Unlock()

	results := make([]any, len(items))
	var wg sync.WaitGroup
	for i, item := range items {
		wg.Add(1)
		go func(i int, item Fragment) {
			defer wg.Done()
			defer func() {
				if rec := recover(); rec != nil {
					if logger != nil {
						logger.Printf("estado: pánico en el trozo %q del módulo %s: %v\n%s",
							item.Path, item.Module, rec, stackTrace())
					}
					results[i] = nil
				}
			}()
			results[i] = item.Fn(ctx)
		}(i, item)
	}
	wg.Wait()

	root := make(map[string]any)
	for i, item := range items {
		mergeFragment(root, item.Path, results[i])
	}
	return root
}

func mergeFragment(root map[string]any, path string, value any) {
	parts := strings.Split(path, ".")
	current := root
	for i, part := range parts {
		if i == len(parts)-1 {
			current[part] = value
			return
		}
		next, ok := current[part].(map[string]any)
		if !ok {
			next = make(map[string]any)
			current[part] = next
		}
		current = next
	}
}
