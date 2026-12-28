package metricas

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/laudstats/almacen"
)

// --- descubrimiento ---

func TestDescubrimiento(t *testing.T) {
	d := cargarDatos(t)
	c := Nueva(madrid(t))
	r := c.Descubrimiento(d, filtro())

	esperadoMes := []MesNuevos{{Mes: "2023-11", Artistas: 2, Albumes: 2}}
	if !reflect.DeepEqual(r.PorMes, esperadoMes) {
		t.Errorf("PorMes = %+v, se esperaba %+v", r.PorMes, esperadoMes)
	}
	if r.PctPlaysDeNuevos != 100 {
		t.Errorf("PctPlaysDeNuevos = %v, se esperaba 100: los dos artistas son nuevos", r.PctPlaysDeNuevos)
	}
	esperadasDecadas := []Decada{{Decada: "1990s", Plays: 5}}
	if !reflect.DeepEqual(r.Decadas, esperadasDecadas) {
		t.Errorf("Decadas = %+v, se esperaba %+v", r.Decadas, esperadasDecadas)
	}
	// Fantasma se estrena en el periodo pero solo tiene 1 escucha: no llega
	// a las 5 que exige metrics.py:361.
	esperadosLlegados := []Llegado{{Artista: "Astro", Primera: BASE, Plays: 5}}
	if !reflect.DeepEqual(r.Descubrimientos, esperadosLlegados) {
		t.Errorf("Descubrimientos = %+v, se esperaba %+v", r.Descubrimientos, esperadosLlegados)
	}
}

func TestDescubrimientoUsaLaZonaDeLaCalculadora(t *testing.T) {
	loc := madrid(t)
	// 23:30 UTC del 30 de noviembre son las 00:30 del 1 de diciembre en
	// Madrid: el mes de estreno es diciembre, no noviembre.
	en := time.Date(2023, time.November, 30, 23, 30, 0, 0, time.UTC).Unix()
	d := almacen.DatosVacios()
	d.Escuchas = []almacen.Escucha{escucha("Astro", "Nebulosa", "a", 1, en, p(60000))}
	r := Nueva(loc).Descubrimiento(d, Filtro{Desde: 0, Hasta: en + DIA})
	if len(r.PorMes) != 1 || r.PorMes[0].Mes != "2023-12" {
		t.Errorf("PorMes = %+v, se esperaba 2023-12 (hora de Madrid)", r.PorMes)
	}
}

func TestDescubrimientoSoloCuentaLosEstrenosDelPeriodo(t *testing.T) {
	d := almacen.DatosVacios()
	// Astro se estrena antes del periodo; Beta, dentro.
	for i := 0; i < 5; i++ {
		d.Escuchas = append(d.Escuchas, escucha("Astro", "Nebulosa", "a", 1, BASE+int64(i)*60, p(60000)))
		d.Escuchas = append(d.Escuchas, escucha("Beta", "Otro", "b", 1, BASE+10*DIA+int64(i)*60, p(60000)))
	}
	c := Nueva(madrid(t))
	r := c.Descubrimiento(d, Filtro{Desde: BASE + 5*DIA, Hasta: BASE + 30*DIA})

	esperados := []Llegado{{Artista: "Beta", Primera: BASE + 10*DIA, Plays: 5}}
	if !reflect.DeepEqual(r.Descubrimientos, esperados) {
		t.Errorf("Descubrimientos = %+v, se esperaba solo Beta", r.Descubrimientos)
	}
	if r.PctPlaysDeNuevos != 100 {
		t.Errorf("PctPlaysDeNuevos = %v, se esperaba 100: en el periodo solo suena Beta", r.PctPlaysDeNuevos)
	}
	if len(r.PorMes) != 1 || r.PorMes[0].Artistas != 1 {
		t.Errorf("PorMes = %+v, se esperaba un solo mes con un artista", r.PorMes)
	}
}

func TestDescubrimientoPorcentajeAMedias(t *testing.T) {
	d := almacen.DatosVacios()
	// Astro es viejo (2 escuchas en el periodo), Beta es nuevo (1).
	d.Escuchas = append(d.Escuchas, escucha("Astro", "Nebulosa", "a", 1, BASE, p(60000)))
	d.Escuchas = append(d.Escuchas,
		escucha("Astro", "Nebulosa", "a", 1, BASE+10*DIA, p(60000)),
		escucha("Astro", "Nebulosa", "a", 1, BASE+11*DIA, p(60000)),
		escucha("Beta", "Otro", "b", 1, BASE+12*DIA, p(60000)))
	c := Nueva(madrid(t))
	r := c.Descubrimiento(d, Filtro{Desde: BASE + 5*DIA, Hasta: BASE + 30*DIA})
	if r.PctPlaysDeNuevos != 33.3 {
		t.Errorf("PctPlaysDeNuevos = %v, se esperaba 33.3 (1 de 3)", r.PctPlaysDeNuevos)
	}
}

func TestDescubrimientoOrdenConEmpates(t *testing.T) {
	d := almacen.DatosVacios()
	// Tres artistas con 5 escuchas: Beta y Zeta empatan en la primera.
	for i := 0; i < 5; i++ {
		d.Escuchas = append(d.Escuchas,
			escucha("Zeta", "Uno", "z", 1, BASE+DIA+int64(i)*60, p(60000)),
			escucha("Beta", "Dos", "b", 1, BASE+DIA+int64(i)*60, p(60000)),
			escucha("Alfa", "Tres", "a", 1, BASE+int64(i)*60, p(60000)))
	}
	c := Nueva(madrid(t))
	r := c.Descubrimiento(d, Filtro{Desde: 0, Hasta: BASE + 30*DIA})
	nombres := []string{}
	for _, l := range r.Descubrimientos {
		nombres = append(nombres, l.Artista)
	}
	if !reflect.DeepEqual(nombres, []string{"Alfa", "Beta", "Zeta"}) {
		t.Errorf("orden = %v, se esperaba (-plays, primera asc, artista asc)", nombres)
	}
}

func TestDescubrimientoPctIncluyeElBordeDelPeriodo(t *testing.T) {
	d := almacen.DatosVacios()
	// La primera escucha de Astro cae justo en Desde: cuenta como nueva
	// (metrics.py:341 compara con >=).
	d.Escuchas = []almacen.Escucha{
		escucha("Astro", "Nebulosa", "a", 1, BASE, p(60000)),
		escucha("Astro", "Nebulosa", "b", 2, BASE+60, p(60000)),
	}
	r := Nueva(madrid(t)).Descubrimiento(d, Filtro{Desde: BASE, Hasta: BASE + DIA})
	if r.PctPlaysDeNuevos != 100 {
		t.Errorf("PctPlaysDeNuevos = %v, se esperaba 100: Astro se estrena en Desde", r.PctPlaysDeNuevos)
	}
}

func TestDescubrimientoMesesOrdenados(t *testing.T) {
	loc := madrid(t)
	d := almacen.DatosVacios()
	for mes := 7; mes <= 12; mes++ {
		en := time.Date(2023, time.Month(mes), 15, 12, 0, 0, 0, loc).Unix()
		artista := "A" + string(rune('a'+mes))
		d.Escuchas = append(d.Escuchas, escucha(artista, "Alb"+artista, "t"+artista, 1, en, p(60000)))
	}
	hasta := time.Date(2024, time.January, 1, 0, 0, 0, 0, loc).Unix()
	r := Nueva(loc).Descubrimiento(d, Filtro{Desde: 0, Hasta: hasta})

	esperados := []MesNuevos{}
	for _, mes := range []string{"2023-07", "2023-08", "2023-09", "2023-10", "2023-11", "2023-12"} {
		esperados = append(esperados, MesNuevos{Mes: mes, Artistas: 1, Albumes: 1})
	}
	if !reflect.DeepEqual(r.PorMes, esperados) {
		t.Errorf("PorMes = %+v, se esperaba %+v en orden ascendente", r.PorMes, esperados)
	}
}

func TestDescubrimientoTopeDeQuince(t *testing.T) {
	d := almacen.DatosVacios()
	// Dieciséis artistas estrenados en el periodo con 5 escuchas cada uno.
	for n := 0; n < 16; n++ {
		artista := "Artista" + string(rune('a'+n))
		for i := 0; i < 5; i++ {
			d.Escuchas = append(d.Escuchas, escucha(
				artista, "Alb", "t", 1, BASE+int64(n)*DIA+int64(i)*60, p(60000)))
		}
	}
	r := Nueva(madrid(t)).Descubrimiento(d, Filtro{Desde: 0, Hasta: BASE + 30*DIA})
	if len(r.Descubrimientos) != 15 {
		t.Fatalf("Descubrimientos tiene %d filas, el tope son 15", len(r.Descubrimientos))
	}
	if r.Descubrimientos[0].Artista != "Artistaa" || r.Descubrimientos[14].Artista != "Artistao" {
		t.Errorf("Descubrimientos = %+v, se esperaban los 15 de primera más temprana", r.Descubrimientos)
	}
}

func TestDescubrimientoVacioNoRevienta(t *testing.T) {
	c := Nueva(madrid(t))
	r := c.Descubrimiento(almacen.DatosVacios(), filtro())
	if r.PorMes == nil || len(r.PorMes) != 0 {
		t.Errorf("PorMes = %#v, se esperaba lista vacía no nil", r.PorMes)
	}
	if r.Decadas == nil || len(r.Decadas) != 0 {
		t.Errorf("Decadas = %#v, se esperaba lista vacía no nil", r.Decadas)
	}
	if r.Descubrimientos == nil || len(r.Descubrimientos) != 0 {
		t.Errorf("Descubrimientos = %#v, se esperaba lista vacía no nil", r.Descubrimientos)
	}
	if r.PctPlaysDeNuevos != 0 {
		t.Errorf("PctPlaysDeNuevos = %v, se esperaba 0 sin escuchas", r.PctPlaysDeNuevos)
	}
}

// --- biblioteca ---

func TestBiblioteca(t *testing.T) {
	d := cargarDatos(t)
	c := Nueva(madrid(t))
	b := c.Biblioteca(d, filtro())

	esperadosTotales := map[string]int{"pistas": 5, "albumes": 3, "artistas": 3}
	if !reflect.DeepEqual(b.Totales, esperadosTotales) {
		t.Errorf("Totales = %+v, se esperaba %+v", b.Totales, esperadosTotales)
	}
	esperadaCobertura := CoberturaBiblioteca{
		Pistas:   CoberturaPistas{Oidas: 3, Total: 5},
		Albumes:  CoberturaOidos{Oidos: 1, Total: 3},
		Artistas: CoberturaOidos{Oidos: 1, Total: 3},
	}
	if !reflect.DeepEqual(b.Cobertura, esperadaCobertura) {
		t.Errorf("Cobertura = %+v, se esperaba %+v", b.Cobertura, esperadaCobertura)
	}

	esperadosFrios := []ArtistaFrio{{Artista: "Fantasma Sort", Pistas: 1}}
	if !reflect.DeepEqual(b.ArtistasFrios, esperadosFrios) {
		t.Errorf("ArtistasFrios = %+v, se esperaba %+v", b.ArtistasFrios, esperadosFrios)
	}

	if len(b.Loved) != 1 {
		t.Fatalf("Loved tiene %d filas, se esperaba 1 (solo g1 llega a 9)", len(b.Loved))
	}
	ultima := int64(BASE + DIA)
	esperadoLoved := Loved{Titulo: "Cometa", Album: "Nebulosa", Artista: "Astro",
		Rating: 10, Plays: 2, Ultima: &ultima}
	if !reflect.DeepEqual(b.Loved[0], esperadoLoved) {
		t.Errorf("Loved[0] = %+v, se esperaba %+v", b.Loved[0], esperadoLoved)
	}

	esperadasSaltadas := []Saltada{{Titulo: "Meteoro", Artista: "Astro", Saltos: 5, Plays: 2}}
	if !reflect.DeepEqual(b.Saltadas, esperadasSaltadas) {
		t.Errorf("Saltadas = %+v, se esperaba %+v", b.Saltadas, esperadasSaltadas)
	}
}

func TestBibliotecaArtistasFriosDejaFueraLosCajones(t *testing.T) {
	d := cargarDatos(t)
	// Un artista de nombre vacío con material: tampoco puede salir.
	d.Artistas = append(d.Artistas, almacen.Artista{ItemID: 700, GUID: "gvac", Seccion: 18, Nombre: ""})
	d.Albumes = append(d.Albumes, almacen.Album{ItemID: 710, GUID: "gvacal", Seccion: 18, Titulo: "Anónimo", ArtistaID: p(700)})
	d.Pistas = append(d.Pistas, almacen.Pista{ItemID: 711, GUID: "gvac1", Seccion: 18, Titulo: "Anónima", AlbumID: p(710)})

	b := Nueva(madrid(t)).Biblioteca(d, filtro())
	for _, frio := range b.ArtistasFrios {
		if frio.Artista == "" || EsCajon(frio.Artista) {
			t.Errorf("ArtistasFrios no debería traer %q: %+v", frio.Artista, b.ArtistasFrios)
		}
	}
}

func TestBibliotecaArtistasFriosNoIncluyenLosOidosPorNombre(t *testing.T) {
	d := cargarDatos(t)
	// Una ficha de catálogo llamada «Fantasma», con material y sin ninguna
	// escucha que la apunte por artista_id: suena por nombre, no es fría
	// (metrics.py:404-405).
	d.Artistas = append(d.Artistas, almacen.Artista{ItemID: 800, GUID: "gfan2", Seccion: 18, Nombre: "Fantasma"})
	d.Albumes = append(d.Albumes, almacen.Album{ItemID: 810, GUID: "gfan2al", Seccion: 18, Titulo: "Otro disco", ArtistaID: p(800)})
	d.Pistas = append(d.Pistas, almacen.Pista{ItemID: 811, GUID: "gfan21", Seccion: 18, Titulo: "Otro tema", AlbumID: p(810)})

	b := Nueva(madrid(t)).Biblioteca(d, filtro())
	esperados := []ArtistaFrio{{Artista: "Fantasma Sort", Pistas: 1}}
	if !reflect.DeepEqual(b.ArtistasFrios, esperados) {
		t.Errorf("ArtistasFrios = %+v, se esperaba %+v", b.ArtistasFrios, esperados)
	}
}

func TestBibliotecaLovedExigeNueve(t *testing.T) {
	d := cargarDatos(t)
	// Un 8 se queda fuera: el corte es 9 (metrics.py:419).
	d.Ajustes = append(d.Ajustes, almacen.Ajuste{Cuenta: 1, GUID: "g3", Tipo: 10, Rating: f(8), VistoN: p(1)})
	b := Nueva(madrid(t)).Biblioteca(d, filtro())
	if len(b.Loved) != 1 || b.Loved[0].Titulo != "Cometa" {
		t.Errorf("Loved = %+v, se esperaba solo Cometa", b.Loved)
	}
}

func TestBibliotecaClavesJSONDeLaCobertura(t *testing.T) {
	d := cargarDatos(t)
	crudo, err := json.Marshal(Nueva(madrid(t)).Biblioteca(d, filtro()).Cobertura)
	if err != nil {
		t.Fatalf("no se pudo serializar la cobertura: %v", err)
	}
	texto := string(crudo)
	for _, trozo := range []string{`"pistas":{"oidas":3,"total":5}`, `"albumes":{"oidos":1,"total":3}`, `"artistas":{"oidos":1,"total":3}`} {
		if !strings.Contains(texto, trozo) {
			t.Errorf("la cobertura serializada no trae %s: %s", trozo, texto)
		}
	}
}

func TestBibliotecaTotalesFiltranPorSeccion(t *testing.T) {
	d := cargarDatos(t)
	b := Nueva(madrid(t)).Biblioteca(d, Filtro{Desde: 0, Hasta: BASE + 30*DIA, Seccion: p(2)})
	esperados := map[string]int{"pistas": 0, "albumes": 0, "artistas": 0}
	if !reflect.DeepEqual(b.Totales, esperados) {
		t.Errorf("Totales de la sección 2 = %+v, se esperaban ceros", b.Totales)
	}
	// La cobertura mira toda la historia: las oídas no dependen de la sección.
	if b.Cobertura.Pistas.Oidas != 3 || b.Cobertura.Pistas.Total != 0 {
		t.Errorf("Cobertura de pistas = %+v, se esperaba {3 0}", b.Cobertura.Pistas)
	}
}

func TestBibliotecaVaciaNoRevienta(t *testing.T) {
	b := Nueva(madrid(t)).Biblioteca(almacen.DatosVacios(), filtro())
	esperados := map[string]int{"pistas": 0, "albumes": 0, "artistas": 0}
	if !reflect.DeepEqual(b.Totales, esperados) {
		t.Errorf("Totales = %+v, se esperaban los tres ceros", b.Totales)
	}
	if b.ArtistasFrios == nil || b.Loved == nil || b.Saltadas == nil {
		t.Errorf("las listas de una biblioteca vacía no pueden ser nil: %+v", b)
	}
	if len(b.ArtistasFrios) != 0 || len(b.Loved) != 0 || len(b.Saltadas) != 0 {
		t.Errorf("las listas de una biblioteca vacía deberían estar vacías: %+v", b)
	}
}

// --- ficha de artista ---

func TestArtista(t *testing.T) {
	d := cargarDatos(t)
	a := Nueva(madrid(t)).Artista(d, "Astro")
	if a == nil {
		t.Fatal("Artista(\"Astro\") dio nil")
	}
	if a.Nombre != "Astro" || a.Plays != 5 || a.Horas != 0.3 {
		t.Errorf("cabecera = {%s %d %v}, se esperaba {Astro 5 0.3}", a.Nombre, a.Plays, a.Horas)
	}
	if a.Primera != BASE || a.Ultima != BASE+2*DIA {
		t.Errorf("rango = (%d, %d), se esperaba (%d, %d)", a.Primera, a.Ultima, BASE, BASE+2*DIA)
	}
	if !reflect.DeepEqual(a.PorMes, []MesArtista{{Mes: "2023-11", Plays: 5}}) {
		t.Errorf("PorMes = %+v, se esperaba [{2023-11 5}]", a.PorMes)
	}
	esperadosTemas := []TemaArtista{
		{Titulo: "Cometa", Album: "Nebulosa", Plays: 2},
		{Titulo: "Meteoro", Album: "Nebulosa", Plays: 2},
		{Titulo: "Eclipse", Album: "Nebulosa", Plays: 1},
	}
	if !reflect.DeepEqual(a.Temas, esperadosTemas) {
		t.Errorf("Temas = %+v, se esperaba %+v", a.Temas, esperadosTemas)
	}
	if len(a.Albumes) != 1 {
		t.Fatalf("Albumes tiene %d filas, se esperaba 1", len(a.Albumes))
	}
	if a.Albumes[0].Titulo != "Nebulosa" || a.Albumes[0].Pistas != 3 || a.Albumes[0].Oidas != 3 ||
		a.Albumes[0].Anyo == nil || *a.Albumes[0].Anyo != 1998 {
		t.Errorf("Albumes[0] = %+v, se esperaba {Nebulosa 1998 3 3}", a.Albumes[0])
	}
	if !reflect.DeepEqual(a.Similares, []string{"Otro Astro"}) {
		t.Errorf("Similares = %v, se esperaba [Otro Astro]", a.Similares)
	}
	if !reflect.DeepEqual(a.Generos, []string{"Jazz"}) {
		t.Errorf("Generos = %v, se esperaba [Jazz]", a.Generos)
	}
}

func TestArtistaGenerosSoloGeneroYEstilo(t *testing.T) {
	d := cargarDatos(t)
	// Una etiqueta de país del mismo artista no es un género (metrics.py:481).
	d.Etiquetas = append(d.Etiquetas,
		almacen.Etiqueta{TipoItem: 8, ItemID: 100, Clase: "pais", Valor: "Islandia"},
		almacen.Etiqueta{TipoItem: 8, ItemID: 100, Clase: "estilo", Valor: "Cool"})
	a := Nueva(madrid(t)).Artista(d, "Astro")
	if a == nil {
		t.Fatal("Artista(\"Astro\") dio nil")
	}
	if !reflect.DeepEqual(a.Generos, []string{"Jazz", "Cool"}) {
		t.Errorf("Generos = %v, se esperaba [Jazz Cool] sin el país", a.Generos)
	}
}

func TestArtistaDesconocido(t *testing.T) {
	d := cargarDatos(t)
	if a := Nueva(madrid(t)).Artista(d, "Nadie"); a != nil {
		t.Errorf("Artista(\"Nadie\") = %+v, se esperaba nil", a)
	}
	if a := Nueva(madrid(t)).Artista(almacen.DatosVacios(), "Astro"); a != nil {
		t.Errorf("Artista sobre un almacén vacío = %+v, se esperaba nil", a)
	}
}

func TestArtistaSinCatalogo(t *testing.T) {
	d := cargarDatos(t)
	// Fantasma suena una vez pero en el catálogo se llama «Fantasma Sort»:
	// la ficha existe y sus listas de catálogo salen vacías, nunca nil.
	a := Nueva(madrid(t)).Artista(d, "Fantasma")
	if a == nil {
		t.Fatal("Artista(\"Fantasma\") dio nil, pero tiene una escucha")
	}
	if a.Plays != 1 || a.Horas != 0 {
		t.Errorf("cabecera = (%d, %v), se esperaba (1, 0)", a.Plays, a.Horas)
	}
	if a.Albumes == nil || len(a.Albumes) != 0 {
		t.Errorf("Albumes = %#v, se esperaba lista vacía no nil", a.Albumes)
	}
	if a.Similares == nil || len(a.Similares) != 0 {
		t.Errorf("Similares = %#v, se esperaba lista vacía no nil", a.Similares)
	}
	if a.Generos == nil || len(a.Generos) != 0 {
		t.Errorf("Generos = %#v, se esperaba lista vacía no nil", a.Generos)
	}
}

func TestArtistaNoUsaElFiltroDePeriodo(t *testing.T) {
	d := cargarDatos(t)
	// Artista no recibe Filtro: cuenta toda la historia (metrics.py:447-452).
	a := Nueva(madrid(t)).Artista(d, "Astro")
	if a == nil || a.Plays != 5 {
		t.Fatalf("Artista(\"Astro\") = %+v, se esperaban las 5 escuchas de siempre", a)
	}
}

func TestArtistaYBibliotecaSonDeterministas(t *testing.T) {
	d := cargarDatos(t)
	c := Nueva(madrid(t))
	if x, y := c.Descubrimiento(d, filtro()), c.Descubrimiento(d, filtro()); !reflect.DeepEqual(x, y) {
		t.Errorf("Descubrimiento no es determinista:\n%+v\n%+v", x, y)
	}
	if x, y := c.Biblioteca(d, filtro()), c.Biblioteca(d, filtro()); !reflect.DeepEqual(x, y) {
		t.Errorf("Biblioteca no es determinista:\n%+v\n%+v", x, y)
	}
	if x, y := c.Artista(d, "Astro"), c.Artista(d, "Astro"); !reflect.DeepEqual(x, y) {
		t.Errorf("Artista no es determinista:\n%+v\n%+v", x, y)
	}
}
