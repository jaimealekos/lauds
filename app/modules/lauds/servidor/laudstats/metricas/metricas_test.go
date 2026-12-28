package metricas

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
	_ "time/tzdata"

	"lauds/modules/lauds/servidor/laudstats/almacen"
	"lauds/modules/lauds/servidor/laudstats/tiempo"
)

// BASE y DIA son los del fixture, iguales que tests/test_starsmusic.py:30-31.
const (
	BASE = 1700000000
	DIA  = 86400
)

// p y f devuelven punteros; p(0) es un cero legítimo.
func p(v int64) *int64     { return &v }
func f(v float64) *float64 { return &v }

// cargarDatos carga el almacén serializado que comparten las pruebas.
func cargarDatos(t *testing.T) *almacen.Datos {
	t.Helper()
	crudo, err := os.ReadFile(filepath.Join("testdata", "datos.json"))
	if err != nil {
		t.Fatalf("no se pudo leer testdata/datos.json: %v", err)
	}
	var d almacen.Datos
	if err := json.Unmarshal(crudo, &d); err != nil {
		t.Fatalf("testdata/datos.json no es un almacen.Datos válido: %v", err)
	}
	return &d
}

// madrid carga la zona horaria de las pruebas; ninguna prueba depende de la
// zona de la máquina.
func madrid(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		t.Fatalf("no se pudo cargar Europe/Madrid: %v", err)
	}
	return loc
}

// filtro es el Filtro de los casos: todo el fixture.
func filtro() Filtro { return Filtro{Desde: 0, Hasta: BASE + 30*DIA} }

func TestEsCajonYArtistaReal(t *testing.T) {
	if !EsCajon("Various Artists") {
		t.Error("«Various Artists» debería ser cajón")
	}
	if !EsCajon("  VARIOUS ARTISTS  ") {
		t.Error("«  VARIOUS ARTISTS  » debería ser cajón")
	}
	if EsCajon("Keith Jarrett") {
		t.Error("«Keith Jarrett» no es cajón")
	}
	for _, cajon := range []string{"va", "soundtrack", "unknown artist", "[unknown artist]", "varios artistas"} {
		if !EsCajon(cajon) {
			t.Errorf("«%s» debería ser cajón", cajon)
		}
	}

	if !ArtistaReal("Astro") {
		t.Error("«Astro» es un artista real")
	}
	if ArtistaReal("") || ArtistaReal("   ") {
		t.Error("un nombre vacío no es un artista real")
	}
	if ArtistaReal("Various Artists") {
		t.Error("un cajón no es un artista real")
	}
}

func TestFranjasYGapSesion(t *testing.T) {
	franjas := Franjas()
	esperadas := []Franja{
		{"madrugada", 0, 6}, {"mañana", 6, 12},
		{"tarde", 12, 19}, {"noche", 19, 24},
	}
	if !reflect.DeepEqual(franjas, esperadas) {
		t.Errorf("Franjas() = %+v, se esperaban %+v", franjas, esperadas)
	}
	if GAP_SESION != 30*60 {
		t.Errorf("GAP_SESION = %d, se esperaban %d", GAP_SESION, 30*60)
	}
}

func TestRedondear1EsElRoundDePython(t *testing.T) {
	// Las cifras que delatan el multiplicar-por-diez: en binario ninguna de
	// ellas es medio decimal exacto salvo 0.25, y Python las reparte así.
	casos := []struct {
		x, esperado float64
	}{
		{0.05, 0.1}, {0.15, 0.1}, {0.25, 0.2}, {0.35, 0.3}, {0.45, 0.5},
	}
	for _, caso := range casos {
		if got := redondear1(caso.x); got != caso.esperado {
			t.Errorf("redondear1(%v) = %v, Python da %v", caso.x, got, caso.esperado)
		}
	}
	// Y los casos corrientes, que ningún arreglo puede estropear.
	for _, caso := range []struct{ x, esperado float64 }{
		{0, 0}, {0.28888888888888886, 0.3}, {0.19444444444444445, 0.2},
		{10.333333333333334, 10.3}, {33.333333333333336, 33.3}, {-0.05, -0.1},
	} {
		if got := redondear1(caso.x); got != caso.esperado {
			t.Errorf("redondear1(%v) = %v, se esperaba %v", caso.x, got, caso.esperado)
		}
	}
}

func TestResumen(t *testing.T) {
	d := cargarDatos(t)
	c := Nueva(madrid(t))
	r := c.Resumen(d, filtro())

	if r.Plays != 6 {
		t.Errorf("Plays = %d, se esperaban 6", r.Plays)
	}
	if r.Artistas != 2 {
		t.Errorf("Artistas = %d, se esperaban 2", r.Artistas)
	}
	if r.Albumes != 2 {
		t.Errorf("Albumes = %d, se esperaban 2", r.Albumes)
	}
	if r.Temas != 4 {
		t.Errorf("Temas = %d, se esperaban 4", r.Temas)
	}
	if r.DiasConMusica != 3 {
		t.Errorf("DiasConMusica = %d, se esperaban 3", r.DiasConMusica)
	}
	if r.HorasEstimadas != 0.3 {
		t.Errorf("HorasEstimadas = %v, se esperaba 0.3 (1040 s)", r.HorasEstimadas)
	}
	if r.HorasReales != 0.2 {
		t.Errorf("HorasReales = %v, se esperaba 0.2 (700 s)", r.HorasReales)
	}
	if r.PlaysPeriodoAnterior != 0 {
		t.Errorf("PlaysPeriodoAnterior = %d, se esperaba 0", r.PlaysPeriodoAnterior)
	}
	if r.RachaMejor != 3 {
		t.Errorf("RachaMejor = %d, se esperaban 3", r.RachaMejor)
	}
	if r.RachaActual != 0 {
		t.Errorf("RachaActual = %d, se esperaba 0", r.RachaActual)
	}
	if r.DiaPico == nil || r.DiaPico.Dia != "2023-11-14" || r.DiaPico.N != 3 {
		t.Errorf("DiaPico = %+v, se esperaba {2023-11-14 3}", r.DiaPico)
	}
	if r.Ultima == nil {
		t.Fatal("Ultima es nil, se esperaba la escucha del día 3")
	}
	if r.Ultima.Titulo != "Sin item" || r.Ultima.Artista != "Fantasma" ||
		r.Ultima.Album != "Perdido" || r.Ultima.EscuchadoEn != BASE+2*DIA+100 {
		t.Errorf("Ultima = %+v, no es la escucha del día 3", r.Ultima)
	}
}

func TestResumenRachaActualViva(t *testing.T) {
	d := cargarDatos(t)
	c := Nueva(madrid(t))
	// El periodo acaba justo después de la última escucha, aunque el reloj vaya
	// mucho más allá: manda el menor de los dos (metrics.py:104), así que la
	// racha de tres días sigue viva y RachaActual la recoge.
	ultima := int64(BASE + 2*DIA + 100)
	c.ahora = func() int64 { return BASE + 400*DIA }
	r := c.Resumen(d, Filtro{Desde: 0, Hasta: ultima + 1})
	if r.RachaActual != 3 {
		t.Errorf("RachaActual = %d, se esperaban 3: la racha llega a hoy", r.RachaActual)
	}
	if r.RachaMejor != 3 {
		t.Errorf("RachaMejor = %d, se esperaban 3", r.RachaMejor)
	}

	// Un día después sin música y la racha ya está muerta.
	c.ahora = func() int64 { return ultima + 2*DIA }
	muerta := c.Resumen(d, Filtro{Desde: 0, Hasta: ultima + 2*DIA})
	if muerta.RachaActual != 0 {
		t.Errorf("RachaActual = %d, se esperaba 0: hace dos días que no suena nada", muerta.RachaActual)
	}
}

func TestResumenUsaElRelojInyectado(t *testing.T) {
	d := cargarDatos(t)
	c := Nueva(madrid(t))
	// Con Hasta muy por delante manda el reloj, no el filtro: si Resumen
	// mirase time.Now() esta prueba daría cosas distintas cada día.
	c.ahora = func() int64 { return BASE + 2*DIA + 200 }
	if r := c.Resumen(d, filtro()); r.RachaActual != 3 {
		t.Errorf("RachaActual = %d, se esperaban 3 con el reloj parado en el día 3", r.RachaActual)
	}
	c.ahora = func() int64 { return BASE + 20*DIA }
	if r := c.Resumen(d, filtro()); r.RachaActual != 0 {
		t.Errorf("RachaActual = %d, se esperaba 0 con el reloj veinte días después", r.RachaActual)
	}
}

func TestResumenConCuentaSinEscuchas(t *testing.T) {
	d := cargarDatos(t)
	c := Nueva(madrid(t))
	cuenta := int64(7)
	r := c.Resumen(d, Filtro{Desde: 0, Hasta: BASE + 30*DIA, Cuenta: &cuenta})
	if r.Plays != 0 {
		t.Errorf("Plays con la cuenta 7 = %d, se esperaban 0", r.Plays)
	}
	if r.DiaPico != nil || r.Ultima != nil {
		t.Errorf("con la cuenta 7 no debería haber pico ni última: %+v / %+v", r.DiaPico, r.Ultima)
	}
}

func TestFiltroRangoSemiabierto(t *testing.T) {
	d := cargarDatos(t)
	c := Nueva(madrid(t))
	// [Desde, Hasta): entra la escucha de BASE+300, no la de BASE ni la de
	// BASE+600 (metrics.py:43-53).
	r := c.Resumen(d, Filtro{Desde: BASE + 300, Hasta: BASE + 600})
	if r.Plays != 1 {
		t.Errorf("Plays = %d, se esperaba 1: Desde entra y Hasta no", r.Plays)
	}
	if r.Ultima == nil || r.Ultima.EscuchadoEn != BASE+300 {
		t.Errorf("Ultima = %+v, se esperaba la escucha de BASE+300", r.Ultima)
	}
}

func TestTopsArtistas(t *testing.T) {
	d := cargarDatos(t)
	c := Nueva(madrid(t))
	filas := c.Tops(d, filtro(), "artistas", 5)
	if len(filas) == 0 {
		t.Fatal("Tops(\"artistas\") salió vacío")
	}
	if filas[0].Clave != "Astro" || filas[0].Plays != 5 {
		t.Errorf("primera fila = %+v, se esperaba {Astro 5 …}", filas[0])
	}
}

func TestTopsGenerosMoodsYDecadas(t *testing.T) {
	d := cargarDatos(t)
	c := Nueva(madrid(t))
	casos := []struct {
		dim   string
		clave string
		plays int
	}{
		{"generos", "Jazz", 5},
		{"moods", "Hypnotic", 2},
		{"decadas", "1990s", 5},
	}
	for _, caso := range casos {
		filas := c.Tops(d, filtro(), caso.dim, 5)
		if len(filas) == 0 {
			t.Errorf("Tops(%q) salió vacío", caso.dim)
			continue
		}
		if filas[0].Clave != caso.clave || filas[0].Plays != caso.plays {
			t.Errorf("Tops(%q)[0] = %+v, se esperaba {%s %d …}", caso.dim, filas[0], caso.clave, caso.plays)
		}
	}
}

func TestTopsDimensionDesconocida(t *testing.T) {
	d := cargarDatos(t)
	c := Nueva(madrid(t))
	if filas := c.Tops(d, filtro(), "instrumentos", 5); filas != nil {
		t.Errorf("una dimensión desconocida debería dar nil, dio %+v", filas)
	}
}

func TestLineaTiempoMes(t *testing.T) {
	d := cargarDatos(t)
	c := Nueva(madrid(t))
	filas := c.LineaTiempo(d, filtro(), "mes")
	if len(filas) != 1 {
		t.Fatalf("LineaTiempo(\"mes\") tiene %d filas, se esperaba 1", len(filas))
	}
	fila := filas[0]
	if fila.Periodo != "2023-11" || fila.Plays != 6 || fila.Artistas != 2 ||
		fila.ArtistasNuevos != 2 || fila.Horas != 0.3 {
		t.Errorf("fila = %+v, se esperaba {2023-11 6 0.3 2 2}", fila)
	}
}

func TestLineaTiempoDia(t *testing.T) {
	d := cargarDatos(t)
	c := Nueva(madrid(t))
	filas := c.LineaTiempo(d, filtro(), "dia")
	// El 15 son 180000 ms = 0.05 h, que en binario es un pelo más de medio
	// decimal: round() de Python sube a 0.1 y redondear1 tiene que igualarlo.
	esperados := []FilaLinea{
		{Periodo: "2023-11-14", Plays: 3, Horas: 0.2, Artistas: 1, ArtistasNuevos: 1},
		{Periodo: "2023-11-15", Plays: 1, Horas: 0.1, Artistas: 1, ArtistasNuevos: 0},
		{Periodo: "2023-11-16", Plays: 2, Horas: 0.1, Artistas: 2, ArtistasNuevos: 1},
	}
	if !reflect.DeepEqual(filas, esperados) {
		t.Errorf("LineaTiempo(\"dia\") = %+v, se esperaba %+v", filas, esperados)
	}
}

func TestLineaTiempoSemana(t *testing.T) {
	d := cargarDatos(t)
	c := Nueva(madrid(t))
	filas := c.LineaTiempo(d, filtro(), "semana")
	if len(filas) != 1 {
		t.Fatalf("LineaTiempo(\"semana\") tiene %d filas, se esperaba 1", len(filas))
	}
	if filas[0].Periodo != "2023-W46" || filas[0].Plays != 6 || filas[0].ArtistasNuevos != 2 {
		t.Errorf("fila = %+v, se esperaba {2023-W46 6 … 2}", filas[0])
	}
}

func TestSemanaRellenaConCeros(t *testing.T) {
	loc := madrid(t)
	c := Nueva(loc)
	d := almacen.DatosVacios()
	for _, dia := range []time.Time{
		time.Date(2023, time.January, 1, 12, 0, 0, 0, loc), // domingo: semana 0
		time.Date(2023, time.January, 2, 12, 0, 0, 0, loc), // lunes: semana 1
	} {
		d.Escuchas = append(d.Escuchas, almacen.Escucha{
			Cuenta: 1, Seccion: 18, GUID: "x", Artista: "A", EscuchadoEn: dia.Unix(),
		})
	}
	f := Filtro{Desde: 0, Hasta: time.Date(2024, time.January, 1, 0, 0, 0, 0, loc).Unix()}
	filas := c.LineaTiempo(d, f, "semana")
	if len(filas) != 2 || filas[0].Periodo != "2023-W00" || filas[1].Periodo != "2023-W01" {
		t.Errorf("semanas = %+v, se esperaban 2023-W00 y 2023-W01", filas)
	}
}

func TestLineaTiempoGranInvalida(t *testing.T) {
	d := cargarDatos(t)
	c := Nueva(madrid(t))
	if filas := c.LineaTiempo(d, filtro(), "trimestre"); filas != nil {
		t.Errorf("una granularidad inválida debería dar nil, dio %+v", filas)
	}
}

func TestReloj(t *testing.T) {
	d := cargarDatos(t)
	c := Nueva(madrid(t))
	reloj := c.Reloj(d, filtro())
	if len(reloj) != 24 {
		t.Fatalf("Reloj tiene %d posiciones, se esperaban 24", len(reloj))
	}
	suma := 0
	for _, n := range reloj {
		suma += n
	}
	if suma != 6 {
		t.Errorf("la suma del Reloj es %d, se esperaban 6", suma)
	}
	if reloj[23] != 6 {
		t.Errorf("Reloj[23] = %d, se esperaban 6", reloj[23])
	}
}

func TestCalor(t *testing.T) {
	d := cargarDatos(t)
	c := Nueva(madrid(t))
	calor := c.Calor(d, filtro())
	if len(calor) != 7 {
		t.Fatalf("Calor tiene %d días, se esperaban 7", len(calor))
	}
	suma := 0
	for _, dia := range calor {
		if len(dia) != 24 {
			t.Fatalf("un día de Calor tiene %d horas, se esperaban 24", len(dia))
		}
		for _, n := range dia {
			suma += n
		}
	}
	if suma != 6 {
		t.Errorf("la suma de Calor es %d, se esperaban 6", suma)
	}
	esperado := map[[2]int]int{{1, 23}: 3, {2, 23}: 1, {3, 23}: 2}
	for pos, n := range esperado {
		if calor[pos[0]][pos[1]] != n {
			t.Errorf("Calor[%d][%d] = %d, se esperaban %d", pos[0], pos[1], calor[pos[0]][pos[1]], n)
		}
	}
}

func TestDispositivos(t *testing.T) {
	d := cargarDatos(t)
	c := Nueva(madrid(t))
	filas := c.Dispositivos(d, filtro())
	if len(filas) != 1 {
		t.Fatalf("Dispositivos tiene %d filas, se esperaba 1 (Windows y windows se funden)", len(filas))
	}
	if filas[0].Nombre != "PORTATIL" || filas[0].Plataforma != "Windows" ||
		filas[0].Plays != 6 || filas[0].Horas != 0.3 {
		t.Errorf("fila = %+v, se esperaba {PORTATIL Windows 6 0.3}", filas[0])
	}
}

func TestOrdenConEmpates(t *testing.T) {
	d := almacen.DatosVacios()
	d.Dispositivos = []almacen.Dispositivo{
		{ID: 1, Nombre: "Bravo", Plataforma: "Windows"},
		{ID: 2, Nombre: "Alfa", Plataforma: "Windows"},
	}
	d.Escuchas = []almacen.Escucha{
		{Cuenta: 1, Seccion: 18, GUID: "z", Artista: "Zeta", Dispositivo: p(1), DuracionMS: p(60000), EscuchadoEn: BASE},
		{Cuenta: 1, Seccion: 18, GUID: "a", Artista: "Alfa", Dispositivo: p(2), DuracionMS: p(60000), EscuchadoEn: BASE + 10},
	}
	c := Nueva(madrid(t))
	f := Filtro{Desde: 0, Hasta: BASE + DIA}

	artistas := c.Tops(d, f, "artistas", 5)
	if len(artistas) != 2 || artistas[0].Clave != "Alfa" || artistas[1].Clave != "Zeta" {
		t.Errorf("con empate manda la clave asc: %+v", artistas)
	}
	dispositivos := c.Dispositivos(d, f)
	if len(dispositivos) != 2 || dispositivos[0].Nombre != "Alfa" || dispositivos[1].Nombre != "Bravo" {
		t.Errorf("con empate manda el nombre asc: %+v", dispositivos)
	}
}

func TestDatosVacioNoRevienta(t *testing.T) {
	d := almacen.DatosVacios()
	c := Nueva(madrid(t))
	f := filtro()

	r := c.Resumen(d, f)
	if r.Plays != 0 || r.Artistas != 0 || r.Albumes != 0 || r.Temas != 0 ||
		r.DiasConMusica != 0 || r.HorasEstimadas != 0 || r.HorasReales != 0 ||
		r.RachaMejor != 0 || r.RachaActual != 0 || r.PlaysPeriodoAnterior != 0 {
		t.Errorf("Resumen de un almacén vacío = %+v, se esperaban ceros", r)
	}
	if r.DiaPico != nil || r.Ultima != nil {
		t.Errorf("un almacén vacío no tiene pico ni última: %+v / %+v", r.DiaPico, r.Ultima)
	}
	if filas := c.Tops(d, f, "artistas", 5); filas == nil || len(filas) != 0 {
		t.Errorf("Tops vacío = %#v, se esperaba lista vacía no nil", filas)
	}
	if filas := c.LineaTiempo(d, f, "mes"); filas == nil || len(filas) != 0 {
		t.Errorf("LineaTiempo vacío = %#v, se esperaba lista vacía no nil", filas)
	}
	reloj := c.Reloj(d, f)
	if len(reloj) != 24 {
		t.Fatalf("Reloj de un almacén vacío tiene %d posiciones", len(reloj))
	}
	for h, n := range reloj {
		if n != 0 {
			t.Errorf("Reloj[%d] = %d, se esperaba 0", h, n)
		}
	}
	calor := c.Calor(d, f)
	if len(calor) != 7 {
		t.Fatalf("Calor de un almacén vacío tiene %d días", len(calor))
	}
	for dia, horas := range calor {
		if len(horas) != 24 {
			t.Fatalf("Calor[%d] tiene %d horas", dia, len(horas))
		}
		for _, n := range horas {
			if n != 0 {
				t.Errorf("Calor[%d] = %d, se esperaba 0", dia, n)
				break
			}
		}
	}
	if filas := c.Dispositivos(d, f); filas == nil || len(filas) != 0 {
		t.Errorf("Dispositivos vacío = %#v, se esperaba lista vacía no nil", filas)
	}
}

func TestDeterminismo(t *testing.T) {
	d := cargarDatos(t)
	c := Nueva(madrid(t))
	f := filtro()

	if a, b := c.Tops(d, f, "artistas", 25), c.Tops(d, f, "artistas", 25); !reflect.DeepEqual(a, b) {
		t.Errorf("Tops no es determinista:\n%+v\n%+v", a, b)
	}
	if a, b := c.LineaTiempo(d, f, "semana"), c.LineaTiempo(d, f, "semana"); !reflect.DeepEqual(a, b) {
		t.Errorf("LineaTiempo no es determinista:\n%+v\n%+v", a, b)
	}
	if a, b := c.Dispositivos(d, f), c.Dispositivos(d, f); !reflect.DeepEqual(a, b) {
		t.Errorf("Dispositivos no es determinista:\n%+v\n%+v", a, b)
	}
	if a, b := c.Reloj(d, f), c.Reloj(d, f); !reflect.DeepEqual(a, b) {
		t.Errorf("Reloj no es determinista:\n%+v\n%+v", a, b)
	}
	if a, b := c.Calor(d, f), c.Calor(d, f); !reflect.DeepEqual(a, b) {
		t.Errorf("Calor no es determinista:\n%+v\n%+v", a, b)
	}
}

// conTiempo devuelve la calculadora con un tiempo de lauds fijo.
func conTiempo(t *testing.T, filas ...tiempo.Fila) *Calculadora {
	t.Helper()
	c := Nueva(madrid(t))
	c.TiempoLauds = func() []tiempo.Fila { return filas }
	return c
}

// TestHorasRealesSumaPlexYLauds: las horas reales son las de Plex más las de
// lauds, y una fila fuera del rango no cuenta.
func TestHorasRealesSumaPlexYLauds(t *testing.T) {
	d := &almacen.Datos{
		Stats: []almacen.Stat{{Lapso: 3, En: BASE, DuracionS: p(3600)}},
	}
	c := conTiempo(t,
		tiempo.Fila{Usuario: "ana", Hora: BASE, Segundos: 1800},
		tiempo.Fila{Usuario: "ana", Hora: BASE + DIA, Segundos: 900},
		tiempo.Fila{Usuario: "ana", Hora: BASE - DIA, Segundos: 900},
	)
	r := c.Resumen(d, Filtro{Desde: BASE, Hasta: BASE + DIA})
	if r.HorasReales != 1.5 {
		t.Errorf("HorasReales = %v, se esperaba 1.5 (1 h de Plex y 0.5 h de lauds)", r.HorasReales)
	}
}

// TestTiempoLaudsFiltraPorCuenta: con cuenta solo cuentan los usuarios cuyo
// nombre coincide sin distinguir mayúsculas.
func TestTiempoLaudsFiltraPorCuenta(t *testing.T) {
	d := &almacen.Datos{Cuentas: []almacen.Cuenta{{ID: 7, Nombre: "Ana"}}}
	c := conTiempo(t,
		tiempo.Fila{Usuario: "ana", Hora: BASE, Segundos: 1800},
		tiempo.Fila{Usuario: "otro", Hora: BASE, Segundos: 3600},
	)
	cuenta := int64(7)
	f := Filtro{Desde: BASE, Hasta: BASE + DIA, Cuenta: &cuenta}
	if r := c.Resumen(d, f); r.HorasReales != 0.5 {
		t.Errorf("HorasReales = %v, se esperaba 0.5 (solo ana)", r.HorasReales)
	}

	// Un usuario sin cuenta solo cuenta sin filtro de cuenta.
	if r := c.Resumen(d, Filtro{Desde: BASE, Hasta: BASE + DIA}); r.HorasReales != 1.5 {
		t.Errorf("HorasReales sin filtro = %v, se esperaba 1.5", r.HorasReales)
	}
}

// TestSinTiempoLauds deja el resultado de solo Plex.
func TestSinTiempoLauds(t *testing.T) {
	d := &almacen.Datos{
		Stats: []almacen.Stat{{Lapso: 3, En: BASE, DuracionS: p(3600)}},
	}
	r := Nueva(madrid(t)).Resumen(d, Filtro{Desde: BASE, Hasta: BASE + DIA})
	if r.HorasReales != 1 {
		t.Errorf("HorasReales = %v, se esperaba 1 (sin tiempo de lauds)", r.HorasReales)
	}
}
