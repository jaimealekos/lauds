package musicbrainz

import (
	"context"
	"errors"
	"net/http"
	"os"
	"sync"
	"testing"
	"time"
)

// Criterio 10: la portada se guarda y a la segunda no se pide; un 404 marca el
// disco y devuelve ErrSinPortada; un tamaño que no toca es 400.
func TestPortada(t *testing.T) {
	mbid := "11111111-1111-1111-1111-111111111111"
	imagen := []byte("JPEGFALSO")

	t.Run("se cachea", func(t *testing.T) {
		var mu sync.Mutex
		peticiones := 0
		srv, captura := servidorMB(t, func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			peticiones++
			mu.Unlock()
			w.Header().Set("Content-Type", "image/jpeg")
			w.Write(imagen)
		})
		cliente := clientePara(t, srv)
		cliente.BasePortadas = srv.URL

		datos, tipo, err := cliente.Portada(context.Background(), mbid, 500)
		if err != nil {
			t.Fatalf("Portada: %v", err)
		}
		if string(datos) != string(imagen) || tipo != "image/jpeg" {
			t.Errorf("datos = %q, tipo = %q", datos, tipo)
		}

		if _, _, err := cliente.Portada(context.Background(), mbid, 500); err != nil {
			t.Fatalf("Portada (caché): %v", err)
		}
		if captura.total() != 1 {
			t.Errorf("peticiones = %d, se esperaba 1", captura.total())
		}

		_, _, err = cliente.Portada(context.Background(), mbid, 300)
		comprobarFallo(t, err, http.StatusBadRequest, "Tamaño de carátula")
	})

	t.Run("sin portada", func(t *testing.T) {
		srv, captura := servidorMB(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		})
		cliente := clientePara(t, srv)
		cliente.BasePortadas = srv.URL

		_, _, err := cliente.Portada(context.Background(), mbid, 250)
		if !errors.Is(err, ErrSinPortada) {
			t.Fatalf("error = %v, se esperaba ErrSinPortada", err)
		}
		if captura.total() != 1 {
			t.Errorf("peticiones = %d, se esperaba 1", captura.total())
		}
		if _, err := os.Stat(cliente.rutaMarcaSinPortada(mbid, 250)); err != nil {
			t.Errorf("no se escribió la marca .no: %v", err)
		}

		// La segunda llamada ya no pregunta: vale la marca.
		_, _, err = cliente.Portada(context.Background(), mbid, 250)
		if !errors.Is(err, ErrSinPortada) {
			t.Fatalf("segunda llamada: %v", err)
		}
		if captura.total() != 1 {
			t.Errorf("peticiones = %d, se esperaba 1", captura.total())
		}
	})

	t.Run("png se cachea", func(t *testing.T) {
		srv, captura := servidorMB(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "image/png")
			w.Write([]byte("PNGFALSO"))
		})
		cliente := clientePara(t, srv)
		cliente.BasePortadas = srv.URL

		datos, tipo, err := cliente.Portada(context.Background(), mbid, 1200)
		if err != nil {
			t.Fatalf("Portada: %v", err)
		}
		if string(datos) != "PNGFALSO" || tipo != "image/png" {
			t.Errorf("datos = %q, tipo = %q", datos, tipo)
		}
		if _, err := os.Stat(cliente.rutaPortada(mbid, 1200, ".png")); err != nil {
			t.Errorf("no se guardó el PNG: %v", err)
		}
		if _, _, err := cliente.Portada(context.Background(), mbid, 1200); err != nil {
			t.Fatalf("Portada (caché): %v", err)
		}
		if captura.total() != 1 {
			t.Errorf("peticiones = %d, se esperaba 1", captura.total())
		}
	})

	t.Run("la marca .no caduca", func(t *testing.T) {
		var mu sync.Mutex
		hayPortada := false
		srv, captura := servidorMB(t, func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			tiene := hayPortada
			mu.Unlock()
			if !tiene {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "image/png")
			w.Write([]byte("PNG"))
		})
		cliente := clientePara(t, srv)
		cliente.BasePortadas = srv.URL
		reloj := time.Now()
		cliente.ahora = func() time.Time { return reloj }

		if _, _, err := cliente.Portada(context.Background(), mbid, 250); !errors.Is(err, ErrSinPortada) {
			t.Fatalf("primera llamada: %v", err)
		}
		if _, _, err := cliente.Portada(context.Background(), mbid, 250); !errors.Is(err, ErrSinPortada) {
			t.Fatalf("con la marca vigente: %v", err)
		}
		if captura.total() != 1 {
			t.Fatalf("peticiones = %d, se esperaba 1", captura.total())
		}

		reloj = reloj.Add(VidaSinPortada + time.Hour)
		mu.Lock()
		hayPortada = true
		mu.Unlock()
		datos, tipo, err := cliente.Portada(context.Background(), mbid, 250)
		if err != nil {
			t.Fatalf("con la marca caducada: %v", err)
		}
		if string(datos) != "PNG" || tipo != "image/png" {
			t.Errorf("datos = %q, tipo = %q", datos, tipo)
		}
		if captura.total() != 2 {
			t.Errorf("peticiones = %d, se esperaban 2", captura.total())
		}
	})
}
