package detalle

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
	_ "time/tzdata"

	"lauds/modules/lauds/servidor/laudstats/almacen"
	"lauds/modules/lauds/servidor/laudstats/metricas"
)

// BASE y DIA son los del fixture de metricas (metricas_test.go), que es el
// mismo almacén sintético que exige el criterio de aceptación.
const (
	BASE = 1700000000
	DIA  = 86400
)

func p(v int64) *int64 { return &v }

// cargarDatos carga el almacén compartido con laudstats-metricas.
func cargarDatos(t *testing.T) *almacen.Datos {
	t.Helper()
	crudo, err := os.ReadFile(filepath.Join("..", "metricas", "testdata", "datos.json"))
	if err != nil {
		t.Fatalf("no se pudo leer testdata/datos.json: %v", err)
	}
	var d almacen.Datos
	if err := json.Unmarshal(crudo, &d); err != nil {
		t.Fatalf("testdata/datos.json no es un almacen.Datos válido: %v", err)
	}
	return &d
}

func madrid(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		t.Fatalf("no se pudo cargar Europe/Madrid: %v", err)
	}
	return loc
}

// filtro es el filtro del criterio de aceptación: todo el fixture hasta
// BASE+30*DIA.
func filtro() metricas.Filtro { return metricas.Filtro{Desde: 0, Hasta: BASE + 30*DIA} }

func nueva(t *testing.T) (*Calculadora, *time.Location) {
	t.Helper()
	loc := madrid(t)
	return Nueva(metricas.Nueva(loc), loc), loc
}

// --- criterio 1: Detalle sobre el fixture ---

func TestDetalle(t *testing.T) {
	d := cargarDatos(t)
	c, _ := nueva(t)
	det := c.Detalle(d, filtro())

	if det.Plays != 6 {
		t.Errorf("Plays = %d, se esperaban 6", det.Plays)
	}
	if det.DiasConMusica != 3 {
		t.Errorf("DiasConMusica = %d, se esperaban 3", det.DiasConMusica)
	}
	if len(det.PorDia) != 3 {
		t.Fatalf("PorDia tiene %d filas, se esperaban 3", len(det.PorDia))
	}

	// Constantes literales, no recalculadas con la fórmula del código: con
	// este fixture Horas y HorasPorDia coinciden en 0.1 si decimales se
	// confunde entre las dos llamadas a redondear, así que además hay un
	// fixture dedicado (TestDetalleHorasPorDiaConAcumulacionSensible) que
	// distingue 1 y 2 decimales y la suma por ms de la suma por horas.
	if det.HorasPorDia != 0.1 {
		t.Errorf("HorasPorDia = %v, se esperaba 0.1 (1040000 ms sobre 3 días)", det.HorasPorDia)
	}
	if det.Horas != 0.3 {
		t.Errorf("Horas = %v, se esperaba 0.3", det.Horas)
	}
	if det.Artistas != 2 {
		t.Errorf("Artistas = %d, se esperaban 2", det.Artistas)
	}
	if det.Albumes != 2 {
		t.Errorf("Albumes = %d, se esperaban 2", det.Albumes)
	}
	if det.Temas != 4 {
		t.Errorf("Temas = %d, se esperaban 4", det.Temas)
	}

	if len(det.TopArtistas) == 0 || det.TopArtistas[0].Clave != "Astro" || det.TopArtistas[0].Plays != 5 {
		t.Errorf("TopArtistas[0] = %+v, se esperaba {Astro 5 …}", det.TopArtistas)
	}
	if len(det.TopAlbumes) == 0 {
		t.Error("TopAlbumes salió vacío")
	}
	if len(det.TopTemas) == 0 {
		t.Error("TopTemas salió vacío")
	}

	if len(det.Reloj) != 24 {
		t.Fatalf("Reloj tiene %d posiciones, se esperaban 24", len(det.Reloj))
	}
	sumaReloj := 0
	for _, n := range det.Reloj {
		sumaReloj += n
	}
	if sumaReloj != 6 {
		t.Errorf("la suma de Reloj es %d, se esperaban 6", sumaReloj)
	}

	sumaDispositivos := 0
	for _, disp := range det.Dispositivos {
		sumaDispositivos += disp.Plays
	}
	if sumaDispositivos != 6 {
		t.Errorf("la suma de plays de Dispositivos es %d, se esperaban 6", sumaDispositivos)
	}
}

func TestDetallePorDiaFilas(t *testing.T) {
	d := cargarDatos(t)
	c, _ := nueva(t)
	det := c.Detalle(d, filtro())

	esperados := []PorDia{
		{Dia: "2023-11-14", Plays: 3, Horas: 0.17},
		{Dia: "2023-11-15", Plays: 1, Horas: 0.05},
		{Dia: "2023-11-16", Plays: 2, Horas: 0.07},
	}
	if len(det.PorDia) != len(esperados) {
		t.Fatalf("PorDia = %+v, se esperaban %+v", det.PorDia, esperados)
	}
	for i, esperado := range esperados {
		if det.PorDia[i] != esperado {
			t.Errorf("PorDia[%d] = %+v, se esperaba %+v", i, det.PorDia[i], esperado)
		}
	}
}

// TestDetalleHorasPorDiaConAcumulacionSensible usa un fixture con tres
// escuchas de 90000 ms (0.025 h) cada una, todas el mismo día: sumar 0.025 h
// tres veces en punto flotante da 0.07500000000000001 (acumula ULP), que
// redondea a 0.08; sumar los milisegundos como int64 y dividir una sola vez
// da exactamente 0.075, que redondea a 0.07 (el round() de Python). También
// distingue Horas (1 decimal, 0.1 en los dos casos) de HorasPorDia y
// PorDia[0].Horas (2 decimales, 0.07 solo si se acumula bien): una mutación
// que confunda 1 y 2 decimales, o que sume horas en vez de milisegundos, se
// ve aquí.
func TestDetalleHorasPorDiaConAcumulacionSensible(t *testing.T) {
	loc := madrid(t)
	c := Nueva(metricas.Nueva(loc), loc)
	d := almacen.DatosVacios()
	for i := 0; i < 3; i++ {
		d.Escuchas = append(d.Escuchas, almacen.Escucha{
			Cuenta: 1, Seccion: 18, GUID: "g", Artista: "A",
			EscuchadoEn: BASE + int64(i)*10, DuracionMS: p(90000),
		})
	}
	det := c.Detalle(d, metricas.Filtro{Desde: 0, Hasta: BASE + DIA})

	if det.Horas != 0.1 {
		t.Errorf("Horas = %v, se esperaba 0.1", det.Horas)
	}
	if det.HorasPorDia != 0.07 {
		t.Errorf("HorasPorDia = %v, se esperaba 0.07 (0.075 exacto, no 0.075...01 por sumar horas)", det.HorasPorDia)
	}
	if len(det.PorDia) != 1 || det.PorDia[0].Horas != 0.07 {
		t.Errorf("PorDia = %+v, se esperaba una fila con Horas 0.07", det.PorDia)
	}
}

func TestDetalleContadoresDistinguenArtistaDeAlbum(t *testing.T) {
	// Dos artistas distintos con un álbum del mismo título: si Albumes se
	// agrupase solo por título de álbum (sin el artista), esto daría 1 en vez
	// de 2.
	loc := madrid(t)
	c := Nueva(metricas.Nueva(loc), loc)
	d := almacen.DatosVacios()
	d.Escuchas = []almacen.Escucha{
		{Cuenta: 1, Seccion: 18, GUID: "g1", Artista: "Uno", Album: "Compartido", Titulo: "T1", EscuchadoEn: BASE},
		{Cuenta: 1, Seccion: 18, GUID: "g2", Artista: "Dos", Album: "Compartido", Titulo: "T2", EscuchadoEn: BASE + 10},
	}
	det := c.Detalle(d, metricas.Filtro{Desde: 0, Hasta: BASE + DIA})

	if det.Artistas != 2 {
		t.Errorf("Artistas = %d, se esperaban 2", det.Artistas)
	}
	if det.Albumes != 2 {
		t.Errorf("Albumes = %d, se esperaban 2: el álbum se agrupa por artista y título, no solo por título", det.Albumes)
	}
	if det.Temas != 2 {
		t.Errorf("Temas = %d, se esperaban 2", det.Temas)
	}
}

func TestDetalleRepetidos(t *testing.T) {
	// Fixture propio, sin empates, para probar el caso general (agrupación y
	// tope); el desempate por guid en caso de empate lo prueba
	// TestDetalleRepetidosDesempatePorGuid.
	loc := madrid(t)
	c := Nueva(metricas.Nueva(loc), loc)
	d := almacen.DatosVacios()
	d.Escuchas = []almacen.Escucha{
		{Cuenta: 1, Seccion: 18, GUID: "rep", Titulo: "Machacona", Artista: "A", EscuchadoEn: BASE},
		{Cuenta: 1, Seccion: 18, GUID: "rep", Titulo: "Machacona", Artista: "A", EscuchadoEn: BASE + 10},
		{Cuenta: 1, Seccion: 18, GUID: "rep", Titulo: "Machacona", Artista: "A", EscuchadoEn: BASE + 20},
		{Cuenta: 1, Seccion: 18, GUID: "doble", Titulo: "Otra", Artista: "B", EscuchadoEn: BASE + 30},
		{Cuenta: 1, Seccion: 18, GUID: "doble", Titulo: "Otra", Artista: "B", EscuchadoEn: BASE + 40},
		{Cuenta: 1, Seccion: 18, GUID: "unica", Titulo: "Sola", Artista: "C", EscuchadoEn: BASE + 50},
	}
	det := c.Detalle(d, metricas.Filtro{Desde: 0, Hasta: BASE + DIA})

	esperado := []Repetido{
		{Artista: "A", Titulo: "Machacona", Plays: 3},
		{Artista: "B", Titulo: "Otra", Plays: 2},
	}
	if len(det.Repetidos) != len(esperado) {
		t.Fatalf("Repetidos = %+v, se esperaban %+v", det.Repetidos, esperado)
	}
	for i, e := range esperado {
		if det.Repetidos[i] != e {
			t.Errorf("Repetidos[%d] = %+v, se esperaba %+v", i, det.Repetidos[i], e)
		}
	}
}

// TestDetalleRepetidosDesempatePorGuid fija el desempate que manda el
// contrato cuando dos grupos tienen los mismos plays: guid ascendente. Los
// guids «alfa» y «zeta» están elegidos para que el orden alfabético no
// coincida con el orden de inserción ni con el de los campos visibles.
func TestDetalleRepetidosDesempatePorGuid(t *testing.T) {
	loc := madrid(t)
	c := Nueva(metricas.Nueva(loc), loc)
	d := almacen.DatosVacios()
	d.Escuchas = []almacen.Escucha{
		{Cuenta: 1, Seccion: 18, GUID: "zeta", Titulo: "Cancion zeta", Artista: "Z", EscuchadoEn: BASE},
		{Cuenta: 1, Seccion: 18, GUID: "zeta", Titulo: "Cancion zeta", Artista: "Z", EscuchadoEn: BASE + 10},
		{Cuenta: 1, Seccion: 18, GUID: "alfa", Titulo: "Cancion alfa", Artista: "A", EscuchadoEn: BASE + 20},
		{Cuenta: 1, Seccion: 18, GUID: "alfa", Titulo: "Cancion alfa", Artista: "A", EscuchadoEn: BASE + 30},
	}
	det := c.Detalle(d, metricas.Filtro{Desde: 0, Hasta: BASE + DIA})

	if len(det.Repetidos) != 2 {
		t.Fatalf("Repetidos = %+v, se esperaban 2 filas", det.Repetidos)
	}
	if det.Repetidos[0].Titulo != "Cancion alfa" || det.Repetidos[1].Titulo != "Cancion zeta" {
		t.Errorf("Repetidos = %+v, se esperaba alfa antes que zeta (guid asc en empate de plays)", det.Repetidos)
	}
}

// TestFiltroRangoSemiabiertoExcluyeHasta fija el borde del rango [Desde,
// Hasta): una escucha justo en Hasta queda fuera, una un segundo antes entra.
func TestFiltroRangoSemiabiertoExcluyeHasta(t *testing.T) {
	loc := madrid(t)
	c := Nueva(metricas.Nueva(loc), loc)
	d := almacen.DatosVacios()
	d.Escuchas = []almacen.Escucha{
		{Cuenta: 1, Seccion: 18, GUID: "dentro", Artista: "A", EscuchadoEn: BASE + DIA - 1},
		{Cuenta: 1, Seccion: 18, GUID: "fuera", Artista: "A", EscuchadoEn: BASE + DIA},
	}
	pag := c.Escuchas(d, metricas.Filtro{Desde: BASE, Hasta: BASE + DIA}, 10, 0)

	if pag.Total != 1 {
		t.Fatalf("Total = %d, se esperaba 1: la escucha en Hasta debe quedar fuera", pag.Total)
	}
	if pag.Filas[0].EscuchadoEn != BASE+DIA-1 {
		t.Errorf("EscuchadoEn = %d, se esperaba %d (la que queda dentro)", pag.Filas[0].EscuchadoEn, BASE+DIA-1)
	}
}

func TestDetalleFiltraPorCuenta(t *testing.T) {
	d := cargarDatos(t)
	c, _ := nueva(t)
	cuentaInvitado := int64(7)
	det := c.Detalle(d, metricas.Filtro{Desde: 0, Hasta: BASE + 30*DIA, Cuenta: &cuentaInvitado})

	if det.Plays != 0 {
		t.Errorf("Plays con la cuenta 7 = %d, se esperaban 0: todas las escuchas son de la cuenta 1", det.Plays)
	}
}

func TestEscuchasFiltraPorCuenta(t *testing.T) {
	d := cargarDatos(t)
	c, _ := nueva(t)
	cuentaInvitado := int64(7)
	pag := c.Escuchas(d, metricas.Filtro{Desde: 0, Hasta: BASE + 30*DIA, Cuenta: &cuentaInvitado}, 10, 0)

	if pag.Total != 0 {
		t.Errorf("Total con la cuenta 7 = %d, se esperaban 0", pag.Total)
	}
}

// --- criterio 2: periodo vacío ---

func TestDetallePeriodoVacio(t *testing.T) {
	d := cargarDatos(t)
	c, _ := nueva(t)
	det := c.Detalle(d, metricas.Filtro{Desde: BASE + 300*DIA, Hasta: BASE + 330*DIA})

	if det.Plays != 0 {
		t.Errorf("Plays = %d, se esperaban 0", det.Plays)
	}
	if det.HorasPorDia != 0 {
		t.Errorf("HorasPorDia = %v, se esperaba 0", det.HorasPorDia)
	}
	if det.PorDia == nil || len(det.PorDia) != 0 {
		t.Errorf("PorDia = %#v, se esperaba lista vacía no nil", det.PorDia)
	}
	if det.TopArtistas == nil || len(det.TopArtistas) != 0 {
		t.Errorf("TopArtistas = %#v, se esperaba lista vacía no nil", det.TopArtistas)
	}
	if det.Repetidos == nil || len(det.Repetidos) != 0 {
		t.Errorf("Repetidos = %#v, se esperaba lista vacía no nil", det.Repetidos)
	}
}

// --- criterio 3 y 4: paginación de Escuchas ---

func TestEscuchasPrimeraPagina(t *testing.T) {
	d := cargarDatos(t)
	c, _ := nueva(t)
	pag := c.Escuchas(d, filtro(), 2, 0)

	if pag.Total != 6 {
		t.Errorf("Total = %d, se esperaban 6", pag.Total)
	}
	if pag.Desde != 0 {
		t.Errorf("Desde = %d, se esperaba 0", pag.Desde)
	}
	if len(pag.Filas) != 2 {
		t.Fatalf("Filas tiene %d elementos, se esperaban 2", len(pag.Filas))
	}
	if pag.Filas[0].EscuchadoEn <= pag.Filas[1].EscuchadoEn {
		t.Errorf("la primera fila debería ser más nueva que la segunda: %+v", pag.Filas)
	}
}

func TestEscuchasSegundaPagina(t *testing.T) {
	d := cargarDatos(t)
	c, _ := nueva(t)
	primera := c.Escuchas(d, filtro(), 2, 0)
	segunda := c.Escuchas(d, filtro(), 2, 4)

	if segunda.Desde != 4 {
		t.Errorf("Desde = %d, se esperaba 4", segunda.Desde)
	}
	if len(segunda.Filas) != 2 {
		t.Fatalf("Filas tiene %d elementos, se esperaban 2", len(segunda.Filas))
	}
	if segunda.Filas[0].EscuchadoEn <= segunda.Filas[1].EscuchadoEn {
		t.Errorf("dentro de la página, la primera fila debería ser más nueva: %+v", segunda.Filas)
	}
	ultimaFilaAnterior := primera.Filas[len(primera.Filas)-1]
	if segunda.Filas[0].EscuchadoEn >= ultimaFilaAnterior.EscuchadoEn {
		t.Errorf("la primera fila de la segunda página (%+v) debería ser más vieja que la última de la anterior (%+v)",
			segunda.Filas[0], ultimaFilaAnterior)
	}
}

func TestEscuchasOffNegativoSeTrataComoCero(t *testing.T) {
	d := cargarDatos(t)
	c, _ := nueva(t)
	conCero := c.Escuchas(d, filtro(), 2, 0)
	conNegativo := c.Escuchas(d, filtro(), 2, -3)

	if conNegativo.Desde != 0 {
		t.Errorf("Desde = %d, se esperaba 0 con desdeFila negativo", conNegativo.Desde)
	}
	if len(conNegativo.Filas) != len(conCero.Filas) {
		t.Fatalf("Filas = %+v, se esperaban las mismas que con desdeFila 0: %+v", conNegativo.Filas, conCero.Filas)
	}
	for i := range conCero.Filas {
		if conNegativo.Filas[i] != conCero.Filas[i] {
			t.Errorf("fila %d = %+v, se esperaba %+v", i, conNegativo.Filas[i], conCero.Filas[i])
		}
	}
}

func TestEscuchasOffFueraDeRango(t *testing.T) {
	d := cargarDatos(t)
	c, _ := nueva(t)
	pag := c.Escuchas(d, filtro(), 2, 99)

	if pag.Total != 6 {
		t.Errorf("Total = %d, se esperaban 6", pag.Total)
	}
	if pag.Desde != 99 {
		t.Errorf("Desde = %d, se esperaba 99", pag.Desde)
	}
	if pag.Filas == nil || len(pag.Filas) != 0 {
		t.Errorf("Filas = %#v, se esperaba lista vacía no nil, sin pánico", pag.Filas)
	}
}

func TestEscuchasLimiteCeroValeDoscientos(t *testing.T) {
	d := cargarDatos(t)
	c, _ := nueva(t)
	pag := c.Escuchas(d, filtro(), 0, 0)

	if len(pag.Filas) != 6 {
		t.Errorf("Filas tiene %d elementos, se esperaban las 6 del fixture (limite 0 vale 200)", len(pag.Filas))
	}
}

func TestEscuchasUltimaPaginaParcial(t *testing.T) {
	d := cargarDatos(t)
	c, _ := nueva(t)
	pag := c.Escuchas(d, filtro(), 2, 5)

	if pag.Desde != 5 {
		t.Errorf("Desde = %d, se esperaba 5", pag.Desde)
	}
	if len(pag.Filas) != 1 {
		t.Fatalf("Filas tiene %d elementos, se esperaba 1", len(pag.Filas))
	}
}

// --- criterio 5: Escuchas sin datos ---

func TestEscuchasPeriodoSinEscuchas(t *testing.T) {
	d := cargarDatos(t)
	c, _ := nueva(t)
	pag := c.Escuchas(d, metricas.Filtro{Desde: BASE + 300*DIA, Hasta: BASE + 330*DIA}, 10, 0)

	if pag.Total != 0 {
		t.Errorf("Total = %d, se esperaban 0", pag.Total)
	}
	if pag.Filas == nil || len(pag.Filas) != 0 {
		t.Errorf("Filas = %#v, se esperaba lista vacía no nil", pag.Filas)
	}
}

// --- campos de FilaEscucha: dispositivo y año ---

func TestEscuchasDispositivoYAnyo(t *testing.T) {
	d := cargarDatos(t)
	c, _ := nueva(t)
	pag := c.Escuchas(d, filtro(), 200, 0)

	porGUID := map[string]FilaEscucha{}
	for _, fila := range pag.Filas {
		porGUID[fila.Titulo] = fila
	}

	conPista := porGUID["Cometa"]
	if conPista.Dispositivo != "PORTATIL" {
		t.Errorf("Dispositivo = %q, se esperaba PORTATIL", conPista.Dispositivo)
	}
	if conPista.Plataforma != "Windows" {
		t.Errorf("Plataforma = %q, se esperaba Windows (dispositivo 5 del fixture)", conPista.Plataforma)
	}
	if conPista.Anyo == nil || *conPista.Anyo != 1998 {
		t.Errorf("Anyo = %v, se esperaba 1998 (álbum Nebulosa)", conPista.Anyo)
	}

	sinPista := porGUID["Sin item"]
	if sinPista.Anyo != nil {
		t.Errorf("Anyo = %v, se esperaba nil: la escucha no tiene pista en el catálogo", sinPista.Anyo)
	}
	if sinPista.Dispositivo != "PORTATIL" {
		t.Errorf("Dispositivo = %q, se esperaba PORTATIL (dispositivo 5 sí existe)", sinPista.Dispositivo)
	}
}

func TestEscuchasDispositivoAusente(t *testing.T) {
	loc := madrid(t)
	c := Nueva(metricas.Nueva(loc), loc)
	d := almacen.DatosVacios()
	d.Escuchas = []almacen.Escucha{
		{Cuenta: 1, Seccion: 18, GUID: "x", Titulo: "Sin dispositivo", Artista: "A", EscuchadoEn: BASE},
	}
	pag := c.Escuchas(d, metricas.Filtro{Desde: 0, Hasta: BASE + DIA}, 10, 0)
	if len(pag.Filas) != 1 {
		t.Fatalf("Filas = %+v, se esperaba 1", pag.Filas)
	}
	if pag.Filas[0].Dispositivo != "?" {
		t.Errorf("Dispositivo = %q, se esperaba «?» sin dispositivo", pag.Filas[0].Dispositivo)
	}
	if pag.Filas[0].Plataforma != "" {
		t.Errorf("Plataforma = %q, se esperaba cadena vacía sin dispositivo", pag.Filas[0].Plataforma)
	}
}

// --- criterio 6: Wrapped ---

func TestWrapped(t *testing.T) {
	d := cargarDatos(t)
	c, _ := nueva(t)

	w := c.Wrapped(d, 2023, metricas.Filtro{})
	if w.Anyo != 2023 {
		t.Errorf("Anyo = %d, se esperaba 2023", w.Anyo)
	}
	if w.Resumen.Plays != 6 {
		t.Errorf("Resumen.Plays = %d, se esperaban 6", w.Resumen.Plays)
	}

	vacio := c.Wrapped(d, 1999, metricas.Filtro{})
	if vacio.Resumen.Plays != 0 {
		t.Errorf("Resumen.Plays de un año sin datos = %d, se esperaban 0", vacio.Resumen.Plays)
	}
}

func TestWrappedConservaCuentaYSeccion(t *testing.T) {
	d := cargarDatos(t)
	c, _ := nueva(t)
	cuentaInvitado := int64(7)

	w := c.Wrapped(d, 2023, metricas.Filtro{Cuenta: &cuentaInvitado})
	if w.Resumen.Plays != 0 {
		t.Errorf("Resumen.Plays = %d, se esperaban 0: todas las escuchas son de la cuenta 1", w.Resumen.Plays)
	}
}

// TestWrappedCorteDeAnyoUsaSuPropiaZona demuestra que el corte del año natural
// usa c.loc (el de detalle), no una zona sacada de metricas.
func TestWrappedCorteDeAnyoUsaSuPropiaZona(t *testing.T) {
	loc := madrid(t)
	// 2023-12-31 23:30 UTC es 2024-01-01 00:30 en Madrid (CET, sin verano en
	// enero): cae en años distintos según la zona que corte.
	limite := time.Date(2023, time.December, 31, 23, 30, 0, 0, time.UTC).Unix()

	d := almacen.DatosVacios()
	d.Escuchas = []almacen.Escucha{
		{Cuenta: 1, Seccion: 18, GUID: "x", Artista: "A", EscuchadoEn: limite},
	}

	cMadrid := Nueva(metricas.Nueva(loc), loc)
	cUTC := Nueva(metricas.Nueva(loc), time.UTC)

	enMadrid := cMadrid.Wrapped(d, 2024, metricas.Filtro{})
	enUTC := cUTC.Wrapped(d, 2024, metricas.Filtro{})

	if enMadrid.Resumen.Plays != 1 {
		t.Errorf("con loc Madrid, Resumen.Plays = %d, se esperaba 1 (ya es 1 de enero local)", enMadrid.Resumen.Plays)
	}
	if enUTC.Resumen.Plays != 0 {
		t.Errorf("con loc UTC, Resumen.Plays = %d, se esperaba 0 (todavía es 31 de diciembre)", enUTC.Resumen.Plays)
	}
}

// --- criterio 7: redondeo al par ---

func TestRedondearAlPar(t *testing.T) {
	if got := redondear(2.125, 2); got != 2.12 {
		t.Errorf("redondear(2.125, 2) = %v, se esperaba 2.12 (empate al par)", got)
	}
}

// TestRedondearReproduceElRoundDePython fija los empates aparentes que
// delatan la multiplicación por 10^decimales: en binario ninguna de estas
// cifras es un medio decimal exacto salvo 0.25, así que multiplicar primero
// fabrica un 0.5 que no existe en el valor original y cae al par equivocado.
// Valores verificados contra el intérprete de Python (round(x, 1)).
func TestRedondearReproduceElRoundDePython(t *testing.T) {
	casosUnDecimal := []struct{ x, esperado float64 }{
		{0.05, 0.1}, {0.15, 0.1}, {0.25, 0.2}, {0.35, 0.3}, {0.45, 0.5},
	}
	for _, caso := range casosUnDecimal {
		if got := redondear(caso.x, 1); got != caso.esperado {
			t.Errorf("redondear(%v, 1) = %v, Python da %v", caso.x, got, caso.esperado)
		}
	}
	// Y a dos decimales, un orden más abajo: round(0.005, 2) = 0.01 en Python
	// (0.005 en binario es un pelo mayor que el medio), round(0.015, 2) = 0.01.
	casosDosDecimales := []struct{ x, esperado float64 }{
		{0.005, 0.01}, {0.015, 0.01},
	}
	for _, caso := range casosDosDecimales {
		if got := redondear(caso.x, 2); got != caso.esperado {
			t.Errorf("redondear(%v, 2) = %v, Python da %v", caso.x, got, caso.esperado)
		}
	}
}

// --- criterio 8: sin pánico con almacén vacío ---

func TestCalculadoraConAlmacenVacio(t *testing.T) {
	loc := madrid(t)
	c := Nueva(metricas.Nueva(loc), loc)
	d := almacen.DatosVacios()
	f := metricas.Filtro{Desde: 0, Hasta: BASE + DIA}

	det := c.Detalle(d, f)
	if det.Plays != 0 || det.PorDia == nil || len(det.PorDia) != 0 {
		t.Errorf("Detalle de un almacén vacío = %+v, se esperaban ceros y listas vacías", det)
	}

	pag := c.Escuchas(d, f, 10, 0)
	if pag.Total != 0 || pag.Filas == nil || len(pag.Filas) != 0 {
		t.Errorf("Escuchas de un almacén vacío = %+v, se esperaban ceros y listas vacías", pag)
	}

	w := c.Wrapped(d, 2023, metricas.Filtro{})
	if w.Resumen.Plays != 0 {
		t.Errorf("Wrapped de un almacén vacío = %+v, se esperaban ceros", w)
	}
}
