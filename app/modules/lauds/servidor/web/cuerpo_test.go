package web

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"lauds/modules/lauds/servidor/fallo"
)

func TestLeerCuerpoPasaDelTope(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("0123456789"))
	_, err := LeerCuerpo(r, 5)
	var fe *fallo.Error
	if !errors.As(err, &fe) {
		t.Fatalf("error = %v, se esperaba un *fallo.Error", err)
	}
	if fe.Estado != http.StatusRequestEntityTooLarge || fe.Mensaje != "Cuerpo demasiado grande" {
		t.Fatalf("fallo = %d %q", fe.Estado, fe.Mensaje)
	}
}

func TestLeerCuerpoTopePorDefecto(t *testing.T) {
	const quinceMB = 15 * 1024 * 1024

	demasiado := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(bytes.Repeat([]byte("a"), quinceMB+1)))
	if _, err := LeerCuerpo(demasiado, 0); err == nil {
		t.Fatalf("un cuerpo de 15 MB + 1 byte debía dar 413")
	}

	justo := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(bytes.Repeat([]byte("a"), quinceMB)))
	datos, err := LeerCuerpo(justo, 0)
	if err != nil {
		t.Fatalf("un cuerpo de 15 MB exactos no debía fallar: %v", err)
	}
	if len(datos) != quinceMB {
		t.Fatalf("leídos %d bytes, se esperaban %d", len(datos), quinceMB)
	}
}

func TestLeerJSON(t *testing.T) {
	t.Run("vacío no toca el destino", func(t *testing.T) {
		destino := struct{ A int }{A: 5}
		r := httptest.NewRequest(http.MethodPost, "/", http.NoBody)
		if err := LeerJSON(r, &destino); err != nil {
			t.Fatalf("error = %v, se esperaba nil", err)
		}
		if destino.A != 5 {
			t.Fatalf("destino cambiado: A = %d", destino.A)
		}
	})

	t.Run("rellena el destino", func(t *testing.T) {
		var destino struct{ A int }
		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"A":1}`))
		if err := LeerJSON(r, &destino); err != nil {
			t.Fatalf("error = %v", err)
		}
		if destino.A != 1 {
			t.Fatalf("A = %d, se esperaba 1", destino.A)
		}
	})

	casosMalos := []struct {
		nombre  string
		cuerpo  string
		destino any
	}{
		{"mal formado", `{mal`, &struct{ A int }{}},
		{"tipo equivocado", `{"A":"x"}`, &struct{ A int }{}},
	}
	for _, caso := range casosMalos {
		t.Run(caso.nombre, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(caso.cuerpo))
			err := LeerJSON(r, caso.destino)
			var fe *fallo.Error
			if !errors.As(err, &fe) || fe.Estado != http.StatusBadRequest || fe.Mensaje != "JSON inválido" {
				t.Fatalf("error = %v, se esperaba un fallo 400 «JSON inválido»", err)
			}
		})
	}

	t.Run("demasiado grande", func(t *testing.T) {
		grande := bytes.Repeat([]byte(" "), 5*1024*1024+1)
		r := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(grande))
		var destino any
		err := LeerJSON(r, &destino)
		var fe *fallo.Error
		if !errors.As(err, &fe) || fe.Estado != http.StatusRequestEntityTooLarge {
			t.Fatalf("error = %v, se esperaba un fallo 413", err)
		}
	})
}
