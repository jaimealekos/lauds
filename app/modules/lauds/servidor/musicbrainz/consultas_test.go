package musicbrainz

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
)

// Criterio 6: DiscosDeArtista pagina hasta el contador, trae los 150 y los deja
// ordenados por año (y título), con Secundarios nunca nil.
func TestDiscosDeArtistaPaginado(t *testing.T) {
	mbid := "11111111-1111-1111-1111-111111111111"
	grupo := func(i int, anio string) map[string]any {
		return map[string]any{
			"id":                 fmt.Sprintf("22222222-2222-2222-2222-%012d", i),
			"title":              fmt.Sprintf("T%03d", i),
			"primary-type":       "Album",
			"first-release-date": anio,
		}
	}
	srv, captura := servidorMB(t, func(w http.ResponseWriter, r *http.Request) {
		offset := r.URL.Query().Get("offset")
		grupos := make([]map[string]any, 0, 100)
		switch offset {
		case "0":
			for i := 0; i < 100; i++ {
				grupos = append(grupos, grupo(i, "2000"))
			}
		case "100":
			for i := 100; i < 150; i++ {
				grupos = append(grupos, grupo(i, "1999"))
			}
		default:
			t.Errorf("offset inesperado %q", offset)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{
			"release-group-count": 150,
			"release-groups":      grupos,
		})
	})
	cliente := clientePara(t, srv)

	discos, err := cliente.DiscosDeArtista(context.Background(), mbid)
	if err != nil {
		t.Fatalf("DiscosDeArtista: %v", err)
	}
	if captura.total() != 2 {
		t.Errorf("peticiones = %d, se esperaban 2 (offset 0 y 100)", captura.total())
	}
	if len(discos) != 150 {
		t.Fatalf("discos = %d, se esperaban 150", len(discos))
	}
	if discos[0].Anio != 1999 || discos[0].Titulo != "T100" {
		t.Errorf("primero = %+v, se esperaba T100 de 1999", discos[0])
	}
	if discos[49].Titulo != "T149" {
		t.Errorf("disco 49 = %q, se esperaba T149", discos[49].Titulo)
	}
	if discos[149].Anio != 2000 {
		t.Errorf("último año = %d, se esperaba 2000", discos[149].Anio)
	}
	for i, d := range discos {
		if d.Secundarios == nil {
			t.Fatalf("Secundarios nil en el disco %d", i)
		}
	}
}

// Artista pide genres y tags y los ordena de más votos a menos.
func TestArtistaGenerosYEtiquetas(t *testing.T) {
	mbid := "11111111-1111-1111-1111-111111111111"
	var inc string
	srv, _ := servidorMB(t, func(w http.ResponseWriter, r *http.Request) {
		inc = r.URL.Query().Get("inc")
		responderJSON(w, []byte(`{
			"id":"`+mbid+`","name":"X","sort-name":"X","type":"Group","country":"GB",
			"disambiguation":"la banda","life-span":{"begin":"1980","end":"1999"},"score":0,
			"genres":[{"name":"rock","count":5},{"name":"pop","count":9}],
			"tags":[{"name":"brit","count":1}]
		}`))
	})
	cliente := clientePara(t, srv)

	artista, err := cliente.Artista(context.Background(), mbid)
	if err != nil {
		t.Fatalf("Artista: %v", err)
	}
	if inc != "tags genres" {
		t.Errorf("inc = %q, se esperaba tags genres", inc)
	}
	if len(artista.Generos) != 2 || artista.Generos[0] != "pop" || artista.Generos[1] != "rock" {
		t.Errorf("generos = %v, se esperaba [pop rock]", artista.Generos)
	}
	if len(artista.Etiquetas) != 1 || artista.Etiquetas[0] != "brit" {
		t.Errorf("etiquetas = %v", artista.Etiquetas)
	}
	if artista.Inicio != "1980" || artista.Fin != "1999" {
		t.Errorf("inicio/fin = %q/%q", artista.Inicio, artista.Fin)
	}
}

// La búsqueda de artistas escapa la barra invertida y las comillas, y una
// consulta vacía no llama a MusicBrainz.
func TestBuscarArtistasEscapa(t *testing.T) {
	var consulta string
	srv, captura := servidorMB(t, func(w http.ResponseWriter, r *http.Request) {
		consulta = r.URL.Query().Get("query")
		responderJSON(w, []byte(`{"artists":[]}`))
	})
	cliente := clientePara(t, srv)

	if _, err := cliente.BuscarArtistas(context.Background(), `A "B" \ C`); err != nil {
		t.Fatalf("BuscarArtistas: %v", err)
	}
	esperado := `artist:"A \"B\" \\ C" OR A "B" \ C`
	if consulta != esperado {
		t.Errorf("query = %q\nse esperaba %q", consulta, esperado)
	}

	vacio, err := cliente.BuscarArtistas(context.Background(), "   ")
	if err != nil {
		t.Fatalf("BuscarArtistas vacío: %v", err)
	}
	if len(vacio) != 0 {
		t.Errorf("resultado = %v, se esperaba vacío", vacio)
	}
	if captura.total() != 1 {
		t.Errorf("peticiones = %d, se esperaba 1", captura.total())
	}
}

// Criterio 8: una edición con dos medios trae las pistas ordenadas, con la
// duración de la pista o de la grabación y los créditos unidos.
func TestEdicionDosMedios(t *testing.T) {
	mbid := "11111111-1111-1111-1111-111111111111"
	cuerpo := `{
		"id":"` + mbid + `",
		"title":"Disco","date":"1980-05-01","country":"ES","status":"Official",
		"artist-credit":[
			{"name":"A","joinphrase":" feat. ","artist":{"id":"ar1","name":"A"}},
			{"name":"B","joinphrase":"","artist":{"id":"ar2","name":"B"}}
		],
		"release-group":{"id":"22222222-2222-2222-2222-222222222222","primary-type":"Album","secondary-types":["Live"],"first-release-date":"1979"},
		"media":[
			{"position":1,"format":"CD","track-count":2,"tracks":[
				{"id":"t1","position":1,"title":"Uno","length":1000,"artist-credit":[{"name":"A","joinphrase":" feat. ","artist":{"id":"ar1"}},{"name":"B","joinphrase":"","artist":{"id":"ar2"}}],"recording":{"id":"r1","length":2000}},
				{"id":"t2","position":2,"title":"Dos","length":0,"artist-credit":[{"name":"A","joinphrase":"","artist":{"id":"ar1"}}],"recording":{"id":"r2","length":3000}}
			]},
			{"position":2,"format":"CD","track-count":1,"tracks":[
				{"id":"t3","position":1,"title":"Tres","length":1500,"artist-credit":[{"name":"A","joinphrase":"","artist":{"id":"ar1"}}],"recording":{"id":"r3","length":1500}}
			]}
		]
	}`
	srv, _ := servidorMB(t, func(w http.ResponseWriter, r *http.Request) {
		responderJSON(w, []byte(cuerpo))
	})
	cliente := clientePara(t, srv)

	disco, err := cliente.Edicion(context.Background(), mbid)
	if err != nil {
		t.Fatalf("Edicion: %v", err)
	}
	if disco.Artista != "A feat. B" {
		t.Errorf("artista = %q, se esperaba %q", disco.Artista, "A feat. B")
	}
	if disco.MBIDArtistaDisco != "ar1" {
		t.Errorf("MBIDArtistaDisco = %q", disco.MBIDArtistaDisco)
	}
	if disco.RGMBID != "22222222-2222-2222-2222-222222222222" || disco.Tipo != "Album" {
		t.Errorf("grupo = %q/%q", disco.RGMBID, disco.Tipo)
	}
	if len(disco.Pistas) != 3 {
		t.Fatalf("pistas = %d, se esperaban 3", len(disco.Pistas))
	}
	if disco.Pistas[0].Disco != 1 || disco.Pistas[0].Numero != 1 || disco.Pistas[0].Duracion != 1000 {
		t.Errorf("pista 0 = %+v", disco.Pistas[0])
	}
	if disco.Pistas[1].Duracion != 3000 {
		t.Errorf("pista 1 duración = %d, se esperaba la de la grabación (3000)", disco.Pistas[1].Duracion)
	}
	if disco.Pistas[1].Artista != "A" {
		t.Errorf("pista 1 artista = %q", disco.Pistas[1].Artista)
	}
	if disco.Pistas[2].Disco != 2 || disco.Pistas[2].Numero != 1 || disco.Pistas[2].Duracion != 1500 {
		t.Errorf("pista 2 = %+v", disco.Pistas[2])
	}
}

// Criterio 9: Disco usa la edición representativa y pone encima la fecha del
// grupo.
func TestDiscoUsaRepresentativa(t *testing.T) {
	rg := "22222222-2222-2222-2222-222222222222"
	ed := "11111111-1111-1111-1111-111111111111"
	srv, captura := servidorMB(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/release":
			if r.URL.Query().Get("release-group") != rg {
				t.Errorf("release-group = %q", r.URL.Query().Get("release-group"))
			}
			responderJSON(w, []byte(`{"releases":[
				{"id":"`+ed+`","status":"Official","date":"1979","media":[{"track-count":10}]},
				{"id":"33333333-3333-3333-3333-333333333333","status":"Official","date":"1985","media":[{"track-count":12}]}
			]}`))
		case "/release/" + ed:
			responderJSON(w, []byte(`{"id":"`+ed+`","title":"D","date":"1979-04-01","status":"Official",
				"artist-credit":[{"name":"A","joinphrase":"","artist":{"id":"ar1"}}],
				"release-group":{"id":"`+rg+`","primary-type":"Album"},
				"media":[{"position":1,"track-count":10,"tracks":[{"id":"t1","position":1,"title":"Uno","length":100,"artist-credit":[{"name":"A","joinphrase":"","artist":{"id":"ar1"}}],"recording":{"id":"r1"}}]}]}`))
		case "/release-group/" + rg:
			responderJSON(w, []byte(`{"id":"`+rg+`","primary-type":"Album","secondary-types":["Compilation"],"first-release-date":"1978-03"}`))
		default:
			t.Errorf("camino inesperado %q", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	cliente := clientePara(t, srv)

	disco, err := cliente.Disco(context.Background(), rg)
	if err != nil {
		t.Fatalf("Disco: %v", err)
	}
	if captura.total() != 3 {
		t.Errorf("peticiones = %d, se esperaban 3", captura.total())
	}
	if disco.MBIDEdicion != ed {
		t.Errorf("edición = %q, se esperaba la representativa %q", disco.MBIDEdicion, ed)
	}
	if disco.Fecha != "1978-03" || disco.Anio != 1978 {
		t.Errorf("fecha = %q (año %d), se esperaba la del grupo", disco.Fecha, disco.Anio)
	}
	if disco.Tipo != "Album" || len(disco.Secundarios) != 1 || disco.Secundarios[0] != "Compilation" {
		t.Errorf("grupo = %q %v", disco.Tipo, disco.Secundarios)
	}
}

// BuscarEdiciones une los formatos con + y suma las pistas; con artista y
// título vacíos no llama a MusicBrainz.
func TestBuscarEdiciones(t *testing.T) {
	srv, captura := servidorMB(t, func(w http.ResponseWriter, r *http.Request) {
		responderJSON(w, []byte(`{"releases":[
			{"id":"e1","title":"D","date":"1990","country":"ES","status":"Official","score":95,
			 "artist-credit":[{"name":"A","joinphrase":"","artist":{"id":"a"}}],
			 "release-group":{"id":"rg1"},
			 "media":[{"format":"CD","track-count":10},{"format":"CD","track-count":12}]}
		]}`))
	})
	cliente := clientePara(t, srv)

	ediciones, err := cliente.BuscarEdiciones(context.Background(), "A", "D")
	if err != nil {
		t.Fatalf("BuscarEdiciones: %v", err)
	}
	if len(ediciones) != 1 {
		t.Fatalf("ediciones = %d, se esperaba 1", len(ediciones))
	}
	if ediciones[0].Formato != "CD+CD" || ediciones[0].Pistas != 22 {
		t.Errorf("formato/pistas = %q/%d", ediciones[0].Formato, ediciones[0].Pistas)
	}
	if ediciones[0].Puntos != 95 || ediciones[0].RGMBID != "rg1" {
		t.Errorf("puntos/rgmbid = %d/%q", ediciones[0].Puntos, ediciones[0].RGMBID)
	}

	vacio, err := cliente.BuscarEdiciones(context.Background(), "  ", "")
	if err != nil {
		t.Fatalf("BuscarEdiciones vacío: %v", err)
	}
	if len(vacio) != 0 {
		t.Errorf("resultado = %v, se esperaba vacío", vacio)
	}
	if captura.total() != 1 {
		t.Errorf("peticiones = %d, se esperaba 1", captura.total())
	}
}

// DiscosDeArtista pide los créditos y marca como colaboración el disco con
// varios artistas o con un único artista distinto del pedido.
func TestDiscosDeArtistaMarcaColaboraciones(t *testing.T) {
	mbid := "11111111-1111-1111-1111-111111111111"
	otro := "33333333-3333-3333-3333-333333333333"
	credito := func(ids ...string) []map[string]any {
		tramos := make([]map[string]any, 0, len(ids))
		for _, id := range ids {
			tramos = append(tramos, map[string]any{
				"name": "N", "joinphrase": " & ", "artist": map[string]any{"id": id, "name": "N"},
			})
		}
		return tramos
	}
	grupo := func(titulo string, tramos []map[string]any) map[string]any {
		return map[string]any{
			"id": "22222222-2222-2222-2222-222222222222", "title": titulo,
			"primary-type": "Album", "first-release-date": "2000", "artist-credit": tramos,
		}
	}
	srv, _ := servidorMB(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("inc") != "artist-credits" {
			t.Errorf("inc = %q, se esperaba artist-credits", r.URL.Query().Get("inc"))
		}
		json.NewEncoder(w).Encode(map[string]any{
			"release-group-count": 5,
			"release-groups": []map[string]any{
				grupo("A solo", credito(mbid)),
				grupo("B dueto", credito(mbid, otro)),
				grupo("C ajeno", credito(otro)),
				grupo("D sin credito", nil),
				grupo("E sin id", credito("")),
			},
		})
	})
	discos, err := clientePara(t, srv).DiscosDeArtista(context.Background(), mbid)
	if err != nil {
		t.Fatalf("DiscosDeArtista: %v", err)
	}
	esperado := map[string]bool{"A solo": false, "B dueto": true, "C ajeno": true, "D sin credito": false, "E sin id": false}
	if len(discos) != len(esperado) {
		t.Fatalf("discos = %d, se esperaban %d", len(discos), len(esperado))
	}
	for _, d := range discos {
		if d.Colaboracion != esperado[d.Titulo] {
			t.Errorf("%s: Colaboracion = %v, se esperaba %v", d.Titulo, d.Colaboracion, esperado[d.Titulo])
		}
	}
}
