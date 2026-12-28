package metricas

import (
	"reflect"
	"testing"

	"lauds/modules/lauds/servidor/laudstats/almacen"
)

// resumenSesiones ejecuta Sesiones y exige que haya salido el resumen.
func resumenSesiones(t *testing.T, d *almacen.Datos, f Filtro) *ResumenSesiones {
	t.Helper()
	salida := Nueva(madrid(t)).Sesiones(d, f)
	r, vale := salida.(*ResumenSesiones)
	if !vale {
		t.Fatalf("Sesiones devolvió %#v, se esperaba un *ResumenSesiones", salida)
	}
	return r
}

// escucha construye una escucha del fixture sintético.
func escucha(artista, album, titulo string, indice int64, en int64, ms *int64) almacen.Escucha {
	return almacen.Escucha{
		Cuenta: 1, Seccion: 18, GUID: titulo, Titulo: titulo,
		Album: album, Artista: artista, Indice: p(indice),
		EscuchadoEn: en, DuracionMS: ms,
	}
}

// Portado de tests/test_starsmusic.py:265-269 (test_sesiones_separa_por_gap).
func TestSesionesSeparaPorGap(t *testing.T) {
	d := cargarDatos(t)
	r := resumenSesiones(t, d, filtro())
	if r.N != 3 {
		t.Errorf("N = %d, se esperaban 3 (día 1 tres juntas, día 2 una, día 3 dos)", r.N)
	}
}

func TestSesionesResumenDelFixture(t *testing.T) {
	d := cargarDatos(t)
	r := resumenSesiones(t, d, filtro())

	// Sesión 1: 620000 ms -> 10.3 min; sesión 3: 240000 -> 4.0; sesión 2: 3.0.
	esperados := []Maraton{
		{Inicio: BASE, Temas: 3, Minutos: 10.3, Album: false, ArtistaTop: "Astro"},
		{Inicio: BASE + 2*DIA, Temas: 2, Minutos: 4, Album: false, ArtistaTop: "Astro"},
		{Inicio: BASE + DIA, Temas: 1, Minutos: 3, Album: false, ArtistaTop: "Astro"},
	}
	if !reflect.DeepEqual(r.Maratones, esperados) {
		t.Errorf("Maratones = %+v, se esperaba %+v", r.Maratones, esperados)
	}
	if r.TemasMediana != 2 {
		t.Errorf("TemasMediana = %d, se esperaban 2 (elemento 1 de [1 2 3])", r.TemasMediana)
	}
	if r.MinutosMediana != 4 {
		t.Errorf("MinutosMediana = %v, se esperaban 4 (elemento 1 de [3 4 10.3])", r.MinutosMediana)
	}
	if r.PctAlbumCompleto != 0 {
		t.Errorf("PctAlbumCompleto = %v, se esperaba 0: ninguna sesión es un álbum", r.PctAlbumCompleto)
	}
}

func TestSesionesMaratonesOrdenadosPorMinutos(t *testing.T) {
	d := cargarDatos(t)
	r := resumenSesiones(t, d, filtro())
	if len(r.Maratones) == 0 {
		t.Fatal("Maratones salió vacío")
	}
	for i := 1; i < len(r.Maratones); i++ {
		if r.Maratones[i-1].Minutos < r.Maratones[i].Minutos {
			t.Errorf("Maratones no va de más a menos minutos: %+v", r.Maratones)
			break
		}
	}
}

func TestSesionesSinDatos(t *testing.T) {
	c := Nueva(madrid(t))
	casos := map[string]struct {
		d *almacen.Datos
		f Filtro
	}{
		"almacén vacío":  {almacen.DatosVacios(), filtro()},
		"periodo vacío":  {cargarDatos(t), Filtro{Desde: BASE + 300*DIA, Hasta: BASE + 301*DIA}},
		"cuenta sin uso": {cargarDatos(t), Filtro{Desde: 0, Hasta: BASE + 30*DIA, Cuenta: p(7)}},
	}
	for nombre, caso := range casos {
		salida := c.Sesiones(caso.d, caso.f)
		if !reflect.DeepEqual(salida, map[string]any{"n": 0}) {
			t.Errorf("Sesiones con %s = %#v, se esperaba map[n:0]", nombre, salida)
		}
	}
}

func TestSesionesCorteJustoEnElGap(t *testing.T) {
	casos := []struct {
		nombre string
		hueco  int64
		n      int
	}{
		{"hueco exacto de GAP_SESION", GAP_SESION, 1},
		{"un segundo más que GAP_SESION", GAP_SESION + 1, 2},
	}
	for _, caso := range casos {
		d := almacen.DatosVacios()
		d.Escuchas = []almacen.Escucha{
			escucha("Astro", "Nebulosa", "Cometa", 1, BASE, p(60000)),
			escucha("Astro", "Nebulosa", "Meteoro", 2, BASE+caso.hueco, p(60000)),
		}
		r := resumenSesiones(t, d, Filtro{Desde: 0, Hasta: BASE + DIA})
		if r.N != caso.n {
			t.Errorf("con %s, N = %d, se esperaban %d", caso.nombre, r.N, caso.n)
		}
	}
}

func TestSesionesAlbumDelTiron(t *testing.T) {
	casos := []struct {
		nombre  string
		indices []int64
		albumes []string
		album   bool
		pct     float64
	}{
		{"cinco seguidas del mismo álbum", []int64{1, 2, 3, 4, 5}, nil, true, 100},
		{"índice repetido sigue valiendo", []int64{1, 2, 2, 3, 4}, nil, true, 100},
		{"cuatro seguidas no bastan", []int64{1, 2, 3, 4}, nil, false, 0},
		{"un índice que retrocede corta", []int64{1, 2, 9, 3, 4}, nil, false, 0},
		{"cambiar de álbum corta", []int64{1, 2, 3, 4, 5}, []string{"A", "A", "B", "A", "A"}, false, 0},
	}
	for _, caso := range casos {
		d := almacen.DatosVacios()
		for i, indice := range caso.indices {
			album := "Nebulosa"
			if caso.albumes != nil {
				album = caso.albumes[i]
			}
			d.Escuchas = append(d.Escuchas, escucha(
				"Astro", album, "t"+string(rune('a'+i)), indice,
				BASE+int64(i)*60, p(60000)))
		}
		r := resumenSesiones(t, d, Filtro{Desde: 0, Hasta: BASE + DIA})
		if r.N != 1 {
			t.Fatalf("con %s, N = %d, se esperaba 1 sola sesión", caso.nombre, r.N)
		}
		if r.Maratones[0].Album != caso.album {
			t.Errorf("con %s, Album = %v, se esperaba %v", caso.nombre, r.Maratones[0].Album, caso.album)
		}
		if r.PctAlbumCompleto != caso.pct {
			t.Errorf("con %s, PctAlbumCompleto = %v, se esperaba %v", caso.nombre, r.PctAlbumCompleto, caso.pct)
		}
	}
}

func TestSesionesArtistaTopConEmpate(t *testing.T) {
	d := almacen.DatosVacios()
	d.Escuchas = []almacen.Escucha{
		escucha("Zeta", "Uno", "a", 1, BASE, p(60000)),
		escucha("Alfa", "Dos", "b", 1, BASE+60, p(60000)),
	}
	r := resumenSesiones(t, d, Filtro{Desde: 0, Hasta: BASE + DIA})
	if r.Maratones[0].ArtistaTop != "Zeta" {
		t.Errorf("ArtistaTop = %q, con empate manda el primero en sonar (Zeta)", r.Maratones[0].ArtistaTop)
	}
}

func TestSesionesSoloOchoMaratones(t *testing.T) {
	d := almacen.DatosVacios()
	// Nueve sesiones separadas por un día, cada una con un minuto distinto:
	// una más que el tope, para que se note el recorte.
	for i := 0; i < 9; i++ {
		d.Escuchas = append(d.Escuchas, escucha(
			"Astro", "Nebulosa", "t"+string(rune('a'+i)), 1,
			BASE+int64(i)*DIA, p(int64(60000*(i+1)))))
	}
	r := resumenSesiones(t, d, Filtro{Desde: 0, Hasta: BASE + 30*DIA})
	if r.N != 9 {
		t.Fatalf("N = %d, se esperaban 9", r.N)
	}
	if len(r.Maratones) != 8 {
		t.Fatalf("Maratones tiene %d filas, el tope son 8", len(r.Maratones))
	}
	if r.Maratones[0].Minutos != 9 || r.Maratones[7].Minutos != 2 {
		t.Errorf("Maratones = %+v, se esperaba de 9 a 2 minutos", r.Maratones)
	}
	// Medianas sobre las nueve, no sobre las ocho publicadas.
	if r.TemasMediana != 1 || r.MinutosMediana != 5 {
		t.Errorf("medianas = (%d, %v), se esperaba (1, 5)", r.TemasMediana, r.MinutosMediana)
	}
}

func TestSesionesIndiceNilCuentaComoCero(t *testing.T) {
	d := almacen.DatosVacios()
	// Índices 1, nil, 2, 3, 4: el nil vale 0 (metrics.py:283), así que la
	// racha se corta en el segundo tema y no llega a las cinco del tirón.
	indices := []*int64{p(1), nil, p(2), p(3), p(4)}
	for i, indice := range indices {
		e := escucha("Astro", "Nebulosa", "t"+string(rune('a'+i)), 0, BASE+int64(i)*60, p(60000))
		e.Indice = indice
		d.Escuchas = append(d.Escuchas, e)
	}
	r := resumenSesiones(t, d, Filtro{Desde: 0, Hasta: BASE + DIA})
	if r.Maratones[0].Album {
		t.Errorf("con un índice nil en medio no hay álbum del tirón: %+v", r.Maratones[0])
	}
}

func TestSesionesNoDependeDelOrdenDeEntrada(t *testing.T) {
	d := almacen.DatosVacios()
	// Las escuchas llegan desordenadas: Sesiones las ordena antes de cortar.
	d.Escuchas = []almacen.Escucha{
		escucha("Astro", "Nebulosa", "c", 3, BASE+2*GAP_SESION, p(60000)),
		escucha("Astro", "Nebulosa", "a", 1, BASE, p(60000)),
		escucha("Astro", "Nebulosa", "b", 2, BASE+60, p(60000)),
	}
	r := resumenSesiones(t, d, Filtro{Desde: 0, Hasta: BASE + DIA})
	if r.N != 2 {
		t.Errorf("N = %d, se esperaban 2 sesiones", r.N)
	}
	if r.Maratones[0].Inicio != BASE || r.Maratones[0].Temas != 2 {
		t.Errorf("la sesión más larga = %+v, se esperaba la de BASE con 2 temas", r.Maratones[0])
	}
}

func TestSesionesEsDeterminista(t *testing.T) {
	d := cargarDatos(t)
	c := Nueva(madrid(t))
	a, b := c.Sesiones(d, filtro()), c.Sesiones(d, filtro())
	if !reflect.DeepEqual(a, b) {
		t.Errorf("Sesiones no es determinista:\n%+v\n%+v", a, b)
	}
}
