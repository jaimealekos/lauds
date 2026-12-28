// Estado del espejo: valores, nas y notificación por SSE local.
package espejo

import (
	"encoding/json"
	"fmt"
	"time"
)

type thumbProgress struct {
	Done  int `json:"hechas"`
	Total int `json:"total"`
}

type status struct {
	NAS         string        `json:"nas"`
	Version     string        `json:"version"`
	Web         string        `json:"web"`
	LastContact string        `json:"ultimo_contacto"`
	Pending     int           `json:"pendientes"`
	Thumbnails  thumbProgress `json:"miniaturas"`
	Error       string        `json:"error"`
}

func nowRFC3339() string {
	return time.Now().UTC().Format(time.RFC3339)
}

// updateStatus aplica un cambio y avisa por SSE local si el estado cambió.
func (m *Mirror) updateStatus(fn func(*status)) {
	m.mu.Lock()
	before := m.status
	fn(&m.status)
	after := m.status
	m.mu.Unlock()
	if before == after {
		return
	}
	m.broadcastEstado()
}

func (m *Mirror) currentStatus() status {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.status
}

func (m *Mirror) currentCatalogVersion() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.catalog.Version
}

func (m *Mirror) statusJSON() ([]byte, error) {
	st := m.currentStatus()
	return json.Marshal(st)
}

func (m *Mirror) markContactFailed(err error) {
	m.updateStatus(func(s *status) {
		s.NAS = "sin_conexion"
		s.Error = fmt.Sprintf("no se puede llegar al NAS: %v", err)
	})
}

func (m *Mirror) recordContactSuccess() {
	now := nowRFC3339()
	m.updateStatus(func(s *status) {
		s.LastContact = now
		if s.NAS == "sin_conexion" {
			s.NAS = "conectado"
			s.Error = ""
		}
	})
}
