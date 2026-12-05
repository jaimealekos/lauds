package fallo

import (
	"errors"
	"testing"
)

func TestNuevo(t *testing.T) {
	e := Nuevo(404, "x")
	if e.Estado != 404 {
		t.Fatalf("Estado = %d, se esperaba 404", e.Estado)
	}
	if e.Error() != "x" {
		t.Fatalf("Error() = %q, se esperaba %q", e.Error(), "x")
	}
	if e.Necesita2FA {
		t.Fatalf("Necesita2FA = true, se esperaba false")
	}
}

func TestErrorComoSentencia(t *testing.T) {
	var err error = Nuevo(500, "boom")
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("errors.As no reconoció un *Error envuelto en error")
	}
	if e.Mensaje != "boom" {
		t.Fatalf("Mensaje = %q, se esperaba %q", e.Mensaje, "boom")
	}
}
