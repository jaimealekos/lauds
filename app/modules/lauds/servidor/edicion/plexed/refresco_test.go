// Pruebas del refresco de un disco con espera a que se asiente.
package plexed

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/fallo"
)

// TestRefrescarCambia cubre el criterio 8: updatedAt 1,1,2,2 → (true,nil).
func TestRefrescarCambia(t *testing.T) {
	p := nuevoPlexFalso(t)
	n := 0
	p.responder(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			w.WriteHeader(http.StatusOK)
			io.WriteString(w, `{}`)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/children") {
			io.WriteString(w, `{"MediaContainer":{"Metadata":[]}}`)
			return
		}
		n++
		v := 1
		if n >= 3 {
			v = 2
		}
		io.WriteString(w, `{"MediaContainer":{"Metadata":[{"updatedAt":`+strconv.Itoa(v)+`}]}}`)
	})

	pl := p.nuevo()
	cambiado, err := pl.Refrescar(context.Background(), p.servidor, 10)
	if err != nil || !cambiado {
		t.Fatalf("se esperaba (true,nil), salió (%v,%v)", cambiado, err)
	}
	if !contiene(p.peticiones(), "PUT /library/metadata/10/refresh?force=1") {
		t.Fatalf("no se pidió el refresco: %v", p.peticiones())
	}
}

// TestRefrescarSinCambio cubre el tope del criterio 8.
func TestRefrescarSinCambio(t *testing.T) {
	p := nuevoPlexFalso(t)
	p.responder(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			w.WriteHeader(http.StatusOK)
			io.WriteString(w, `{}`)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/children") {
			io.WriteString(w, `{"MediaContainer":{"Metadata":[]}}`)
			return
		}
		io.WriteString(w, `{"MediaContainer":{"Metadata":[{"updatedAt":1}]}}`)
	})

	pl := p.nuevo()
	pl.intervalo = time.Millisecond
	pl.topeRefresco = 20 * time.Millisecond
	cambiado, err := pl.Refrescar(context.Background(), p.servidor, 10)
	if err != nil || cambiado {
		t.Fatalf("se esperaba (false,nil) al vencer el tope, salió (%v,%v)", cambiado, err)
	}
	if !contiene(p.peticiones(), "PUT /library/metadata/10/refresh?force=1") {
		t.Fatalf("no se pidió el refresco: %v", p.peticiones())
	}
}

// contiene dice si la lista tiene esa petición exacta.
func contiene(lista []string, buscada string) bool {
	for _, p := range lista {
		if p == buscada {
			return true
		}
	}
	return false
}

// TestRefrescarNoExiste traduce el 404 de la marca inicial.
func TestRefrescarNoExiste(t *testing.T) {
	p := nuevoPlexFalso(t)
	p.responder(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	_, err := p.nuevo().Refrescar(context.Background(), p.servidor, 10)
	var f *fallo.Error
	if !errors.As(err, &f) || f.Estado != 404 || f.Mensaje != "Ese elemento no existe en Plex" {
		t.Fatalf("se esperaba el 404 traducido, salió %v", err)
	}
}
