// Pruebas del artista padre de un disco: discos, búsqueda, fusión y renombrado,
// contra el Plex falso de plexed_test.go.
package plexed

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"lauds/modules/lauds/servidor/fallo"
)

// TestDiscosDeArtista lee los discos que cuelgan del artista.
func TestDiscosDeArtista(t *testing.T) {
	p := nuevoPlexFalso(t)
	p.responder(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"MediaContainer":{"Metadata":[
			{"ratingKey":10,"title":"Uno","parentTitle":"Artista","parentRatingKey":7},
			{"ratingKey":11,"title":"Dos","parentTitle":"Artista","parentRatingKey":7}
		]}}`)
	})
	discos, err := p.nuevo().DiscosDeArtista(context.Background(), p.servidor, 7)
	if err != nil {
		t.Fatalf("DiscosDeArtista devolvió error: %v", err)
	}
	if len(discos) != 2 || discos[0].Clave != 10 || discos[1].Titulo != "Dos" || discos[1].ClaveArtista != 7 {
		t.Fatalf("discos inesperados: %+v", discos)
	}
	if peticiones := p.peticiones(); len(peticiones) != 1 || peticiones[0] != "GET /library/metadata/7/children" {
		t.Fatalf("petición inesperada: %v", peticiones)
	}
}

// TestDiscosDeArtistaNoExiste traduce el 404 de Plex.
func TestDiscosDeArtistaNoExiste(t *testing.T) {
	p := nuevoPlexFalso(t)
	p.responder(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNotFound) })
	_, err := p.nuevo().DiscosDeArtista(context.Background(), p.servidor, 7)
	var f *fallo.Error
	if !errors.As(err, &f) || f.Estado != 404 {
		t.Fatalf("se esperaba el 404 traducido, salió %v", err)
	}
}

// TestBuscarArtista acepta el título sin distinguir mayúsculas y descarta los
// parecidos que Plex devuelva de más.
func TestBuscarArtista(t *testing.T) {
	p := nuevoPlexFalso(t)
	p.responder(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"MediaContainer":{"Metadata":[
			{"ratingKey":4,"title":"Pink Floyd Tribute"},
			{"ratingKey":5,"title":"pink floyd"}
		]}}`)
	})
	artista, ok, err := p.nuevo().BuscarArtista(context.Background(), p.servidor, 3, "Pink Floyd")
	if err != nil || !ok || artista.Clave != 5 || artista.Titulo != "pink floyd" {
		t.Fatalf("artista inesperado: %+v ok=%v err=%v", artista, ok, err)
	}
	q := consultaDe(t, p, 0)
	if q.Get("type") != "8" || q.Get("title") != "Pink Floyd" {
		t.Fatalf("query inesperada: %v", q)
	}
	if !strings.HasPrefix(p.peticiones()[0], "GET /library/sections/3/all?") {
		t.Fatalf("petición inesperada: %v", p.peticiones())
	}
}

// TestBuscarArtistaNoHay devuelve false si ninguno coincide.
func TestBuscarArtistaNoHay(t *testing.T) {
	p := nuevoPlexFalso(t)
	p.responder(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"MediaContainer":{"Metadata":[{"ratingKey":4,"title":"Pink Floyd Tribute"}]}}`)
	})
	_, ok, err := p.nuevo().BuscarArtista(context.Background(), p.servidor, 3, "Pink Floyd")
	if err != nil || ok {
		t.Fatalf("no debía haber artista: ok=%v err=%v", ok, err)
	}
}

// TestFusionarArtistas pide el merge del origen sobre el destino.
func TestFusionarArtistas(t *testing.T) {
	p := nuevoPlexFalso(t)
	if err := p.nuevo().FusionarArtistas(context.Background(), p.servidor, 5, 9); err != nil {
		t.Fatalf("FusionarArtistas devolvió error: %v", err)
	}
	if peticiones := p.peticiones(); len(peticiones) != 1 || peticiones[0] != "PUT /library/metadata/5/merge?ids=9" {
		t.Fatalf("petición inesperada: %v", peticiones)
	}
}

// TestRenombrarArtista fija el título con bloqueo y suelta el orden.
func TestRenombrarArtista(t *testing.T) {
	p := nuevoPlexFalso(t)
	if err := p.nuevo().RenombrarArtista(context.Background(), p.servidor, 3, 9, "Nuevo & Co"); err != nil {
		t.Fatalf("RenombrarArtista devolvió error: %v", err)
	}
	if !strings.HasPrefix(p.peticiones()[0], "PUT /library/sections/3/all?") {
		t.Fatalf("petición inesperada: %v", p.peticiones())
	}
	q := consultaDe(t, p, 0)
	esperado := map[string]string{
		"type": "8", "id": "9", "title.value": "Nuevo & Co", "title.locked": "1",
		"titleSort.value": "Nuevo & Co", "titleSort.locked": "0",
	}
	for campo, valor := range esperado {
		if q.Get(campo) != valor {
			t.Fatalf("%s = %q, quería %q (query %v)", campo, q.Get(campo), valor, q)
		}
	}
}

// TestArtistaRechazadoPorPlex devuelve el estado de Plex en un fallo.
func TestArtistaRechazadoPorPlex(t *testing.T) {
	p := nuevoPlexFalso(t)
	p.responder(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusBadRequest) })
	pl := p.nuevo()
	for nombre, err := range map[string]error{
		"fusionar":  pl.FusionarArtistas(context.Background(), p.servidor, 5, 9),
		"renombrar": pl.RenombrarArtista(context.Background(), p.servidor, 3, 9, "X"),
	} {
		var f *fallo.Error
		if !errors.As(err, &f) || f.Estado != 400 {
			t.Fatalf("%s: se esperaba el 400 de Plex, salió %v", nombre, err)
		}
	}
}
