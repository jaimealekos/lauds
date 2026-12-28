// Bus de eventos en memoria y su salida SSE.
package events

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"lauds/core/httpx"
)

const (
	// ssePingInterval es cada cuánto se envía el comentario de latido SSE.
	ssePingInterval = 25 * time.Second
	// sseBuffer es la cola por suscriptor de una conexión SSE.
	sseBuffer = 64
	// minSubscriberBuffer es el mínimo de la cola de un suscriptor.
	minSubscriberBuffer = 1
)

// Event es un evento publicado en el bus.
type Event struct {
	Topic string          `json:"topic"` // "<módulo>.<asunto>", p. ej. "biblioteca.catalog.published"
	Time  time.Time       `json:"time"`
	Data  json.RawMessage `json:"data,omitempty"`
}

// Bus reparte eventos entre suscriptores sin bloquear a quien publica.
type Bus struct {
	logger  *log.Logger
	mu      sync.Mutex
	closed  bool
	subs    map[*subscriber]struct{}
	dropped atomic.Uint64
}

type subscriber struct {
	patterns []string
	ch       chan Event
	closed   bool
}

// NewBus crea un bus vacío. Un logger nil escribe en io.Discard.
func NewBus(logger *log.Logger) *Bus {
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	return &Bus{
		logger: logger,
		subs:   make(map[*subscriber]struct{}),
	}
}

// Publish serializa data y reparte el evento entre los suscriptores que
// encajan con el tema. Nunca bloquea: si la cola de un suscriptor está llena
// descarta su evento más antiguo. Entra en pánico si el tema no tiene la forma
// "<módulo>.<asunto>".
func (b *Bus) Publish(topic string, data any) {
	validateTopic(topic)

	var raw json.RawMessage
	if data != nil {
		encoded, err := json.Marshal(data)
		if err != nil {
			b.logger.Printf("events: no se pudo serializar el evento %s: %v", topic, err)
			return
		}
		raw = encoded
	}
	event := Event{Topic: topic, Time: time.Now(), Data: raw}

	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	for sub := range b.subs {
		if !matchesAny(sub.patterns, topic) {
			continue
		}
		b.deliver(sub, event)
	}
}

// deliver entrega el evento a un suscriptor; debe llamarse con b.mu tomado.
func (b *Bus) deliver(sub *subscriber, event Event) {
	select {
	case sub.ch <- event:
		return
	default:
	}
	select {
	case <-sub.ch:
		b.dropped.Add(1)
	default:
	}
	select {
	case sub.ch <- event:
	default:
		// No debería ocurrir con el mutex del bus tomado; se cuenta por si acaso.
		b.dropped.Add(1)
	}
}

// Subscribe devuelve un canal de eventos que encajan con pattern y una función
// para cancelar la suscripción. pattern puede ser un tema exacto, un prefijo
// con ".*" o "*" para todo. El canal se cierra al cancelar o al cerrar el bus.
func (b *Bus) Subscribe(pattern string, buffer int) (<-chan Event, func()) {
	return b.subscribe([]string{pattern}, buffer)
}

// subscribe es Subscribe con varios patrones: el evento llega si encaja con
// alguno. La salida SSE lo usa para que la cola solo reciba lo pedido.
func (b *Bus) subscribe(patterns []string, buffer int) (<-chan Event, func()) {
	if buffer < minSubscriberBuffer {
		buffer = minSubscriberBuffer
	}
	sub := &subscriber{patterns: patterns, ch: make(chan Event, buffer)}

	b.mu.Lock()
	if b.closed {
		close(sub.ch)
		b.mu.Unlock()
		return sub.ch, func() {}
	}
	b.subs[sub] = struct{}{}
	b.mu.Unlock()

	var once sync.Once
	cancel := func() {
		once.Do(func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			if sub.closed {
				return
			}
			sub.closed = true
			delete(b.subs, sub)
			close(sub.ch)
		})
	}
	return sub.ch, cancel
}

// Dropped devuelve cuántos eventos se descartaron por colas llenas.
func (b *Bus) Dropped() uint64 {
	return b.dropped.Load()
}

// Close cierra todos los canales de suscriptores y hace que Publish deje de
// repartir eventos.
func (b *Bus) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	b.closed = true
	for sub := range b.subs {
		sub.closed = true
		delete(b.subs, sub)
		close(sub.ch)
	}
}

// SSEHandler sirve los eventos como Server-Sent Events. Requiere el parámetro
// topics con una lista de patrones separados por comas.
func (b *Bus) SSEHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		patterns := parseTopics(r)
		if len(patterns) == 0 {
			httpx.WriteError(w, http.StatusBadRequest, "core.events.missing_topics",
				"falta el parámetro topics (p. ej. ?topics=a.*,b.c)")
			return
		}
		flusher, ok := w.(http.Flusher)
		if !ok {
			httpx.WriteError(w, http.StatusInternalServerError, "core.events.no_flush",
				"la conexión no permite SSE (no implementa http.Flusher)")
			return
		}

		eventsCh, cancel := b.subscribe(patterns, sseBuffer)
		defer cancel()

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		flusher.Flush()

		ticker := time.NewTicker(ssePingInterval)
		defer ticker.Stop()

		for {
			select {
			case <-r.Context().Done():
				return
			case ev, open := <-eventsCh:
				if !open {
					return
				}
				data, err := json.Marshal(ev)
				if err != nil {
					b.logger.Printf("events: no se pudo serializar el evento %s para SSE: %v", ev.Topic, err)
					continue
				}
				if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Topic, data); err != nil {
					return
				}
				flusher.Flush()
			case <-ticker.C:
				if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
					return
				}
				flusher.Flush()
			}
		}
	})
}

// validateTopic entra en pánico si el tema no tiene "<módulo>.<asunto>".
func validateTopic(topic string) {
	if topic == "" || !strings.Contains(topic, ".") ||
		strings.HasPrefix(topic, ".") || strings.HasSuffix(topic, ".") ||
		strings.ContainsAny(topic, " \t\r\n") {
		panic(fmt.Sprintf("events: tema no válido %q; debe ser \"<módulo>.<asunto>\"", topic))
	}
}

// matches indica si un tema encaja con un patrón de suscripción.
func matches(pattern, topic string) bool {
	if pattern == "*" {
		return true
	}
	if strings.HasSuffix(pattern, ".*") {
		prefix := strings.TrimSuffix(pattern, ".*")
		return strings.HasPrefix(topic, prefix+".")
	}
	return pattern == topic
}

func matchesAny(patterns []string, topic string) bool {
	for _, pattern := range patterns {
		if matches(pattern, topic) {
			return true
		}
	}
	return false
}

func parseTopics(r *http.Request) []string {
	var patterns []string
	for _, raw := range r.URL.Query()["topics"] {
		for _, part := range strings.Split(raw, ",") {
			part = strings.TrimSpace(part)
			if part != "" {
				patterns = append(patterns, part)
			}
		}
	}
	return patterns
}
