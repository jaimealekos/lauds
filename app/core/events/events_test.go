package events_test

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"lauds/core/events"
)

func newTestBus() *events.Bus {
	return events.NewBus(log.New(io.Discard, "", 0))
}

func receive(t *testing.T, ch <-chan events.Event) events.Event {
	t.Helper()
	select {
	case ev, ok := <-ch:
		if !ok {
			t.Fatalf("el canal se cerró antes de recibir el evento")
		}
		return ev
	case <-time.After(2 * time.Second):
		t.Fatalf("no llegó el evento a tiempo")
		return events.Event{}
	}
}

func expectNoEvent(t *testing.T, ch <-chan events.Event) {
	t.Helper()
	select {
	case ev, ok := <-ch:
		if ok {
			t.Fatalf("no debía llegar el evento %+v", ev)
		}
	case <-time.After(80 * time.Millisecond):
	}
}

func TestBusSubscribersReceiveMatchingTopics(t *testing.T) {
	bus := newTestBus()
	defer bus.Close()

	wild, cancelWild := bus.Subscribe("a.*", 4)
	defer cancelWild()
	exact, cancelExact := bus.Subscribe("a.b", 4)
	defer cancelExact()

	bus.Publish("a.b", map[string]string{"v": "1"})
	gotWild := receive(t, wild)
	gotExact := receive(t, exact)
	if gotWild.Topic != "a.b" || gotExact.Topic != "a.b" {
		t.Fatalf("temas recibidos: %q y %q", gotWild.Topic, gotExact.Topic)
	}
	if string(gotWild.Data) != `{"v":"1"}` || string(gotExact.Data) != `{"v":"1"}` {
		t.Fatalf("datos: %s y %s", gotWild.Data, gotExact.Data)
	}

	bus.Publish("x.y", nil)
	expectNoEvent(t, wild)
	expectNoEvent(t, exact)
}

func TestBusBoundedQueueDropsOldest(t *testing.T) {
	bus := newTestBus()
	defer bus.Close()

	ch, cancel := bus.Subscribe("a.b", 1)
	defer cancel()

	bus.Publish("a.b", 1)
	bus.Publish("a.b", 2)
	bus.Publish("a.b", 3)

	got := receive(t, ch)
	if string(got.Data) != "3" {
		t.Fatalf("quedó el evento %s; se esperaba el último (3)", got.Data)
	}
	if dropped := bus.Dropped(); dropped != 2 {
		t.Fatalf("Dropped = %d; se esperaba 2", dropped)
	}
}

func TestBusPublishNeverBlocksWithoutReaders(t *testing.T) {
	bus := newTestBus()
	defer bus.Close()

	_, cancel := bus.Subscribe("a.b", 1)
	defer cancel()

	done := make(chan struct{})
	go func() {
		for i := 0; i < 100; i++ {
			bus.Publish("a.b", i)
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("Publish se quedó bloqueado sin lectores")
	}
	if dropped := bus.Dropped(); dropped != 99 {
		t.Fatalf("Dropped = %d; se esperaba 99", dropped)
	}
}

func TestBusPublishInvalidTopicPanics(t *testing.T) {
	bus := newTestBus()
	defer bus.Close()

	for _, topic := range []string{"", "sinpunto", ".empieza", "acaba."} {
		topic := topic
		t.Run(topic, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatalf("Publish(%q) debía entrar en pánico", topic)
				}
			}()
			bus.Publish(topic, nil)
		})
	}
}

func TestBusCancelTwiceAndClose(t *testing.T) {
	bus := newTestBus()
	ch, cancel := bus.Subscribe("a.b", 1)
	cancel()
	cancel()
	if _, ok := <-ch; ok {
		t.Fatalf("el canal debía estar cerrado tras cancelar")
	}

	ch2, cancel2 := bus.Subscribe("a.b", 1)
	bus.Close()
	if _, ok := <-ch2; ok {
		t.Fatalf("el canal debía cerrarse al cerrar el bus")
	}
	cancel2()
	bus.Publish("a.b", 1)
	if dropped := bus.Dropped(); dropped != 0 {
		t.Fatalf("Publish tras Close no debía contar descartes: %d", dropped)
	}
	bus.Close()
}

func TestBusSSEHeadersAndMissingTopics(t *testing.T) {
	bus := newTestBus()
	defer bus.Close()
	srv := httptest.NewServer(bus.SSEHandler())
	defer srv.Close()

	resp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatalf("GET sin topics: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("estado = %d; se esperaba 400", resp.StatusCode)
	}
	var body map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("JSON de error no válido: %v", err)
	}
	if body["error"] == "" {
		t.Fatalf("falta el campo error: %v", body)
	}
}

type sseMessage struct {
	event string
	data  string
}

func nextSSEMessage(t *testing.T, reader *bufio.Reader) sseMessage {
	t.Helper()
	type result struct {
		msg sseMessage
		err error
	}
	done := make(chan result, 1)
	go func() {
		var msg sseMessage
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				done <- result{err: err}
				return
			}
			line = strings.TrimRight(line, "\r\n")
			if line == "" {
				done <- result{msg: msg}
				return
			}
			if strings.HasPrefix(line, "event: ") {
				msg.event = strings.TrimPrefix(line, "event: ")
			}
			if strings.HasPrefix(line, "data: ") {
				msg.data = strings.TrimPrefix(line, "data: ")
			}
		}
	}()
	select {
	case res := <-done:
		if res.err != nil {
			t.Fatalf("leyendo SSE: %v", res.err)
		}
		return res.msg
	case <-time.After(2 * time.Second):
		t.Fatalf("no llegó el mensaje SSE a tiempo")
		return sseMessage{}
	}
}

func TestBusSSEDeliversInOrderAndEndsOnCancel(t *testing.T) {
	bus := newTestBus()
	defer bus.Close()
	srv := httptest.NewServer(bus.SSEHandler())
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/?topics=a.*,b.c", nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET SSE: %v", err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("Content-Type = %q", ct)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("Cache-Control = %q", cc)
	}

	reader := bufio.NewReader(resp.Body)
	bus.Publish("c.ignorado", 0)
	bus.Publish("a.uno", 1)
	bus.Publish("b.c", 2)

	first := nextSSEMessage(t, reader)
	second := nextSSEMessage(t, reader)
	if first.event != "a.uno" || second.event != "b.c" {
		t.Fatalf("eventos = %q, %q; se esperaban a.uno y b.c", first.event, second.event)
	}
	var ev events.Event
	if err := json.Unmarshal([]byte(first.data), &ev); err != nil {
		t.Fatalf("data no es un Event: %v", err)
	}
	if ev.Topic != "a.uno" || string(ev.Data) != "1" {
		t.Fatalf("evento = %+v", ev)
	}

	cancel()
	type readResult struct{ err error }
	ended := make(chan readResult, 1)
	go func() {
		_, err := reader.ReadByte()
		ended <- readResult{err: err}
	}()
	select {
	case res := <-ended:
		if res.err == nil {
			t.Fatalf("la conexión debía terminar al cancelar la petición")
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("la conexión no terminó al cancelar la petición")
	}
}

func TestBusSSEEndsWhenBusCloses(t *testing.T) {
	bus := newTestBus()
	srv := httptest.NewServer(bus.SSEHandler())
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/?topics=a.*")
	if err != nil {
		t.Fatalf("GET SSE: %v", err)
	}
	defer resp.Body.Close()
	reader := bufio.NewReader(resp.Body)

	bus.Close()
	ended := make(chan error, 1)
	go func() {
		_, err := reader.ReadByte()
		ended <- err
	}()
	select {
	case err := <-ended:
		if err == nil {
			t.Fatalf("la conexión debía terminar al cerrar el bus")
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("la conexión no terminó al cerrar el bus")
	}
}
