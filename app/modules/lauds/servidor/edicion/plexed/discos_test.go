// Pruebas de la lectura de discos y pistas, FijarCampos y Valorar.
package plexed

import (
	"context"
	"errors"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"lauds/modules/lauds/servidor/fallo"
)

// consultaDe devuelve la query de la petición n.ª, ya descodificada.
func consultaDe(t *testing.T, p *plexFalso, n int) url.Values {
	t.Helper()
	peticiones := p.peticiones()
	if n >= len(peticiones) {
		t.Fatalf("solo hubo %d peticiones, se pedía la %d", len(peticiones), n)
	}
	i := strings.IndexByte(peticiones[n], '?')
	if i < 0 {
		return url.Values{}
	}
	valores, err := url.ParseQuery(peticiones[n][i+1:])
	if err != nil {
		t.Fatalf("la query no se pudo descodificar: %v", err)
	}
	return valores
}

// TestTitulosDeCarpeta: el título probable se saca del nombre de la carpeta.
func TestTitulosDeCarpeta(t *testing.T) {
	casos := []struct {
		nombre string
		quiere []string
	}{
		{"Elio Toffana - 2020 - Oceánica EP [FLAC]", []string{"Elio Toffana - 2020 - Oceánica EP [FLAC]", "Elio Toffana - 2020 - Oceánica EP", "Oceánica EP"}},
		{"Rock", []string{"Rock"}},
		{"Artista - Título", []string{"Artista - Título", "Título"}},
	}
	for _, caso := range casos {
		obtenidos := titulosDeCarpeta(caso.nombre)
		if strings.Join(obtenidos, "|") != strings.Join(caso.quiere, "|") {
			t.Errorf("titulosDeCarpeta(%q) = %v, se esperaba %v", caso.nombre, obtenidos, caso.quiere)
		}
	}
}

// TestDisco cubre el criterio 5.
func TestDisco(t *testing.T) {
	p := nuevoPlexFalso(t)
	p.responder(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"MediaContainer":{"Metadata":[{
			"ratingKey":10,"librarySectionID":3,"title":"Álbum","parentTitle":"Artista",
			"parentRatingKey":7,"year":1979,"userRating":8,"summary":"un resumen",
			"Genre":[{"tag":"Rock"},{"tag":"Pop"}],
			"Field":[{"name":"title","locked":true},{"name":"genre","locked":"1"},{"name":"year","locked":false}]
		}]}}`)
	})
	disco, err := p.nuevo().Disco(context.Background(), p.servidor, 10)
	if err != nil {
		t.Fatalf("Disco devolvió error: %v", err)
	}
	if disco.Clave != 10 || disco.Seccion != 3 || disco.Titulo != "Álbum" ||
		disco.Artista != "Artista" || disco.ClaveArtista != 7 || disco.Anio != 1979 ||
		disco.Estrellas != 8 || disco.Resumen != "un resumen" {
		t.Fatalf("disco inesperado: %+v", disco)
	}
	if len(disco.Generos) != 2 || disco.Generos[0] != "Rock" || disco.Generos[1] != "Pop" {
		t.Fatalf("géneros inesperados: %v", disco.Generos)
	}
	if len(disco.Bloqueados) != 2 || disco.Bloqueados[0] != "title" || disco.Bloqueados[1] != "genre" {
		t.Fatalf("bloqueados inesperados: %v", disco.Bloqueados)
	}

	if disco.Generos == nil {
		t.Fatal("Generos nunca debe ser nil")
	}
}

// TestDiscoNoExiste cubre el 404 del criterio 5.
func TestDiscoNoExiste(t *testing.T) {
	casos := []struct {
		nombre string
		hacer  func(w http.ResponseWriter, r *http.Request)
	}{
		{"404 de Plex", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		}},
		{"Metadata vacío", func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, `{"MediaContainer":{"Metadata":[]}}`)
		}},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			p := nuevoPlexFalso(t)
			p.responder(caso.hacer)
			_, err := p.nuevo().Disco(context.Background(), p.servidor, 10)
			var f *fallo.Error
			if !errors.As(err, &f) || f.Estado != 404 || f.Mensaje != "Ese elemento no existe en Plex" {
				t.Fatalf("se esperaba el 404 traducido, salió %v", err)
			}
		})
	}
}

// TestPistasDeDisco cubre el criterio 6.
func TestPistasDeDisco(t *testing.T) {
	p := nuevoPlexFalso(t)
	p.responder(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"MediaContainer":{"Metadata":[
			{"ratingKey":2,"title":"B","index":2,"parentIndex":1,"grandparentTitle":"Abuelo",
			 "userRating":5,"summary":"s","guid":"plex://track/2","Media":[{"Part":[{"file":"/m/b.flac"}]}]},
			{"ratingKey":3,"title":"Z","index":1,"parentIndex":1,
			 "Media":[{"Part":[{"file":"/m/z.flac"}]}]},
			{"ratingKey":4,"title":"A","index":1,"originalTitle":"Propio",
			 "Media":[{"Part":[{"file":"/m/a.flac"}]}]}
		]}}`)
	})
	pistas, err := p.nuevo().PistasDeDisco(context.Background(), p.servidor, 10)
	if err != nil {
		t.Fatalf("PistasDeDisco devolvió error: %v", err)
	}
	if len(pistas) != 3 {
		t.Fatalf("se esperaban 3 pistas, salieron %d", len(pistas))
	}
	// Orden: (1,1,a), (1,1,z), (1,2,b).
	if pistas[0].Clave != 4 || pistas[1].Clave != 3 || pistas[2].Clave != 2 {
		t.Fatalf("orden inesperado: %+v", pistas)
	}
	if pistas[0].Artista != "Propio" || !pistas[0].ArtistaPropio {
		t.Fatalf("la pista con originalTitle debe usarlo: %+v", pistas[0])
	}
	if pistas[0].Disco != 1 {
		t.Fatalf("disco por defecto debe ser 1, salió %d", pistas[0].Disco)
	}
	if pistas[1].Artista != "" || pistas[1].ArtistaPropio {
		t.Fatalf("sin originalTitle ni abuelo el artista queda vacío: %+v", pistas[1])
	}
	if pistas[2].Fichero != "/m/b.flac" || pistas[2].Numero != 2 ||
		pistas[2].Estrellas != 5 || pistas[2].Guid != "plex://track/2" {
		t.Fatalf("pista inesperada: %+v", pistas[2])
	}
	if pistas[2].Artista != "Abuelo" || pistas[2].ArtistaPropio {
		t.Fatalf("sin originalTitle el artista viene del abuelo: %+v", pistas[2])
	}
}

// TestFijarCampos cubre el criterio 7.
func TestFijarCampos(t *testing.T) {
	p := nuevoPlexFalso(t)
	p.responder(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, `{}`)
	})
	err := p.nuevo().FijarCampos(context.Background(), p.servidor, 5,
		map[string]string{"title": "X", "year": "1979"}, true)
	if err != nil {
		t.Fatalf("FijarCampos devolvió error: %v", err)
	}
	q := consultaDe(t, p, 0)
	if q.Get("title.value") != "X" || q.Get("title.locked") != "1" ||
		q.Get("year.value") != "1979" || q.Get("year.locked") != "1" {
		t.Fatalf("query inesperada: %v", q)
	}
}

// TestFijarCamposGenero cubre el género del criterio 7.
func TestFijarCamposGenero(t *testing.T) {
	p := nuevoPlexFalso(t)
	p.responder(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			io.WriteString(w, `{"MediaContainer":{"Metadata":[{"ratingKey":5,"Genre":[{"tag":"Pop"},{"tag":"Jazz"}]}]}}`)
			return
		}
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, `{}`)
	})
	err := p.nuevo().FijarCampos(context.Background(), p.servidor, 5,
		map[string]string{"genre": "Rock"}, true)
	if err != nil {
		t.Fatalf("FijarCampos devolvió error: %v", err)
	}
	peticiones := p.peticiones()
	if len(peticiones) != 2 {
		t.Fatalf("se esperaban dos peticiones (GET viejos y PUT), hubo %d: %v", len(peticiones), peticiones)
	}
	q := consultaDe(t, p, 1)
	if q.Get("genre[0].tag.tag") != "Rock" || q.Get("genre.locked") != "1" {
		t.Fatalf("query sin el género nuevo: %v", q)
	}
	if q.Get("genre[].tag.tag-") != "Pop,Jazz" {
		t.Fatalf("query sin los géneros viejos que quitar: %v", q)
	}
}

// TestFijarCamposDesconocido cubre el campo inválido del criterio 7.
func TestFijarCamposDesconocido(t *testing.T) {
	p := nuevoPlexFalso(t)
	err := p.nuevo().FijarCampos(context.Background(), p.servidor, 5,
		map[string]string{"foo": "x"}, true)
	var f *fallo.Error
	if !errors.As(err, &f) || f.Estado != 500 {
		t.Fatalf("se esperaba un 500, salió %v", err)
	}
	if len(p.peticiones()) != 0 {
		t.Fatalf("no debía haber peticiones: %v", p.peticiones())
	}
}

// TestFijarCamposVacio no debe hacer petición.
func TestFijarCamposVacio(t *testing.T) {
	p := nuevoPlexFalso(t)
	if err := p.nuevo().FijarCampos(context.Background(), p.servidor, 5, nil, true); err != nil {
		t.Fatalf("mapa vacío no debe fallar: %v", err)
	}
	if len(p.peticiones()) != 0 {
		t.Fatalf("mapa vacío no debe hacer petición: %v", p.peticiones())
	}
}

// TestDesbloquearVacio no debe hacer petición.
func TestDesbloquearVacio(t *testing.T) {
	p := nuevoPlexFalso(t)
	if err := p.nuevo().Desbloquear(context.Background(), p.servidor, 5, nil); err != nil {
		t.Fatalf("lista vacía no debe fallar: %v", err)
	}
	if len(p.peticiones()) != 0 {
		t.Fatalf("lista vacía no debe hacer petición: %v", p.peticiones())
	}
}

// TestDesbloquear escribe .locked=0 por campo en un único PUT.
func TestDesbloquear(t *testing.T) {
	p := nuevoPlexFalso(t)
	p.responder(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, `{}`)
	})
	err := p.nuevo().Desbloquear(context.Background(), p.servidor, 5, []string{"title", "year"})
	if err != nil {
		t.Fatalf("Desbloquear devolvió error: %v", err)
	}
	peticiones := p.peticiones()
	if len(peticiones) != 1 || !strings.HasPrefix(peticiones[0], "PUT /library/metadata/5?") {
		t.Fatalf("se esperaba un solo PUT: %v", peticiones)
	}
	q := consultaDe(t, p, 0)
	if q.Get("title.locked") != "0" || q.Get("year.locked") != "0" {
		t.Fatalf("query inesperada: %v", q)
	}
}

// TestDesbloquearDesconocido rechaza un campo que no está en camposValidos.
func TestDesbloquearDesconocido(t *testing.T) {
	p := nuevoPlexFalso(t)
	err := p.nuevo().Desbloquear(context.Background(), p.servidor, 5, []string{"foo"})
	var f *fallo.Error
	if !errors.As(err, &f) || f.Estado != 500 {
		t.Fatalf("se esperaba un 500, salió %v", err)
	}
	if len(p.peticiones()) != 0 {
		t.Fatalf("no debía haber peticiones: %v", p.peticiones())
	}
}

// TestFijarResumen escribe summary bloqueado.
func TestFijarResumen(t *testing.T) {
	p := nuevoPlexFalso(t)
	p.responder(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, `{}`)
	})
	err := p.nuevo().FijarResumen(context.Background(), p.servidor, 5, "un resumen")
	if err != nil {
		t.Fatalf("FijarResumen devolvió error: %v", err)
	}
	q := consultaDe(t, p, 0)
	if q.Get("summary.value") != "un resumen" || q.Get("summary.locked") != "1" {
		t.Fatalf("query inesperada: %v", q)
	}
}

// TestPistasDeDiscoNoExiste traduce el 404 de Plex.
func TestPistasDeDiscoNoExiste(t *testing.T) {
	p := nuevoPlexFalso(t)
	p.responder(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	_, err := p.nuevo().PistasDeDisco(context.Background(), p.servidor, 10)
	var f *fallo.Error
	if !errors.As(err, &f) || f.Estado != 404 || f.Mensaje != "Ese elemento no existe en Plex" {
		t.Fatalf("se esperaba el 404 traducido, salió %v", err)
	}
}

// TestValorar cubre el criterio 9.
func TestValorar(t *testing.T) {
	p := nuevoPlexFalso(t)
	p.responder(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, `{}`)
	})
	pl := p.nuevo()
	if err := pl.Valorar(context.Background(), p.servidor, 5, 0); err != nil {
		t.Fatalf("Valorar(0) devolvió error: %v", err)
	}
	if err := pl.Valorar(context.Background(), p.servidor, 5, 8); err != nil {
		t.Fatalf("Valorar(8) devolvió error: %v", err)
	}
	if q := consultaDe(t, p, 0); q.Get("rating") != "-1" || q.Get("key") != "5" ||
		q.Get("identifier") != "com.plexapp.plugins.library" {
		t.Fatalf("query de Valorar(0) inesperada: %v", q)
	}
	if q := consultaDe(t, p, 1); q.Get("rating") != "8" {
		t.Fatalf("query de Valorar(8) inesperada: %v", q)
	}
}

// TestDiscoPorCarpetaNoCasaElAjeno: DiscoPorCarpeta saca el título del nombre
// de la carpeta y confirma por la ruta de las pistas; con dos discos del mismo
// título, devuelve solo el que tiene la carpeta pedida y no el ajeno.
func TestDiscoPorCarpetaNoCasaElAjeno(t *testing.T) {
	p := nuevoPlexFalso(t)
	p.responder(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/library/sections/3/all":
			io.WriteString(w, `{"MediaContainer":{"Metadata":[{"ratingKey":11},{"ratingKey":22}]}}`)
		case "/library/metadata/11/children":
			io.WriteString(w, `{"MediaContainer":{"Metadata":[{"ratingKey":111,"Media":[{"Part":[{"file":"/m/OTRA/Artista - 1979 - X [FLAC]/01.flac"}]}]}]}}`)
		case "/library/metadata/22/children":
			io.WriteString(w, `{"MediaContainer":{"Metadata":[{"ratingKey":222,"Media":[{"Part":[{"file":"/m/MUSICA/Artista - 1979 - X [FLAC]/01.flac"}]}]}]}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	pl := p.nuevo()

	clave, ok, err := pl.DiscoPorCarpeta(context.Background(), p.servidor, 3, "/m/MUSICA/Artista - 1979 - X [FLAC]")
	if err != nil {
		t.Fatalf("DiscoPorCarpeta devolvió error: %v", err)
	}
	if !ok || clave != 22 {
		t.Fatalf("se esperaba la clave 22 (la carpeta que coincide), salió (%d, %v)", clave, ok)
	}

	// Ninguna de las dos trae esa carpeta: no casa (ni el disco ajeno).
	if _, ok, err := pl.DiscoPorCarpeta(context.Background(), p.servidor, 3, "/m/OTRA/Artista - 1979 - Y [FLAC]"); err != nil || ok {
		t.Fatalf("no debía casar ninguna carpeta, salió (ok=%v, err=%v)", ok, err)
	}
}

// TestValorarFueraDeRango rechaza NaN y valores fuera de 0–10 sin petición.
func TestValorarFueraDeRango(t *testing.T) {
	p := nuevoPlexFalso(t)
	pl := p.nuevo()
	for _, estrellas := range []float64{math.NaN(), -1, 11} {
		err := pl.Valorar(context.Background(), p.servidor, 5, estrellas)
		var f *fallo.Error
		if !errors.As(err, &f) || f.Estado != 500 {
			t.Fatalf("Valorar(%v) debía dar 500, salió %v", estrellas, err)
		}
	}
	if len(p.peticiones()) != 0 {
		t.Fatalf("no debía haber peticiones: %v", p.peticiones())
	}
}
