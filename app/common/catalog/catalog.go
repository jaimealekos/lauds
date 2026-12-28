// Catalog guarda en memoria la última lectura de un servidor (`model.Snapshot`)
// y responde consultas sobre ella con un índice inmutable que se sustituye de
// golpe.
package catalog

import (
	"sync"
	"time"

	"lauds/common/model"
)

// Catalog mantiene la lectura vigente y permite reemplazarla mientras otras
// goroutines consultan.
type Catalog struct {
	mu  sync.RWMutex
	idx *index
}

// LibrarySummary resume una biblioteca y sus elementos.
type LibrarySummary struct {
	Library   model.Library    `json:"library"`
	Counts    map[string]int64 `json:"counts"`     // kind → número de elementos de esa biblioteca
	SizeBytes int64            `json:"size_bytes"` // suma de MediaPart.SizeBytes conocidos de sus elementos
}

// New crea un catálogo vacío.
func New() *Catalog {
	return &Catalog{}
}

// Replace construye el índice nuevo fuera del cerrojo y lo cambia de golpe.
func (c *Catalog) Replace(s *model.Snapshot) {
	idx := build(s)
	c.mu.Lock()
	c.idx = idx
	c.mu.Unlock()
}

// Loaded devuelve false hasta el primer Replace con un snapshot no nulo.
func (c *Catalog) Loaded() bool {
	idx := c.current()
	return idx != nil && idx.snap != nil
}

// ReadAt devuelve la fecha de lectura de la lectura vigente, o cero si no hay.
func (c *Catalog) ReadAt() time.Time {
	idx := c.current()
	if idx == nil || idx.snap == nil {
		return time.Time{}
	}
	return idx.snap.ReadAt
}

// Snapshot devuelve la lectura vigente, o nil si no hay. No se debe modificar.
func (c *Catalog) Snapshot() *model.Snapshot {
	idx := c.current()
	if idx == nil {
		return nil
	}
	return idx.snap
}

// Report devuelve el informe de la lectura vigente, o uno vacío si no hay.
func (c *Catalog) Report() model.Report {
	idx := c.current()
	if idx == nil || idx.snap == nil {
		return model.Report{}
	}
	return idx.snap.Report
}

// Libraries devuelve las bibliotecas en el orden de s.Libraries con copias de
// los mapas Counts.
func (c *Catalog) Libraries() []LibrarySummary {
	idx := c.current()
	if idx == nil {
		return []LibrarySummary{}
	}
	out := make([]LibrarySummary, len(idx.libraries))
	for i, lib := range idx.libraries {
		lib.Counts = cloneCounts(lib.Counts)
		out[i] = lib
	}
	return out
}

func cloneCounts(src map[string]int64) map[string]int64 {
	dst := make(map[string]int64, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

// current devuelve el índice vigente al empezar la consulta.
func (c *Catalog) current() *index {
	c.mu.RLock()
	idx := c.idx
	c.mu.RUnlock()
	return idx
}
