package periodos

import (
	"strings"
	"testing"
	"time"
)

// madrid carga la zona que usan las pruebas, igual que tests/test_starsmusic.py.
func madrid(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		t.Fatalf("no se pudo cargar Europe/Madrid: %v", err)
	}
	return loc
}

// fecha construye un instante Unix con la hora pedida en loc (minutos 0).
func fecha(t *testing.T, loc *time.Location, anyo int, mes time.Month, dia, hora int) int64 {
	t.Helper()
	return time.Date(anyo, mes, dia, hora, 0, 0, 0, loc).Unix()
}

func TestTodosEnOrden(t *testing.T) {
	esperado := []string{SemanaCurso, SemanaNatural, MesCurso, MesNatural,
		AnyoCurso, AnyoNatural}
	if len(Todos) != len(esperado) {
		t.Fatalf("Todos tiene %d periodos, se esperaban %d", len(Todos), len(esperado))
	}
	for i, p := range esperado {
		if Todos[i] != p {
			t.Errorf("Todos[%d] = %q, se esperaba %q", i, Todos[i], p)
		}
	}
}

func TestMesNaturalEncajaSinHuecos(t *testing.T) {
	loc := madrid(t)
	c := Nueva(loc)
	ahora := fecha(t, loc, 2026, time.August, 26, 12)

	d, h, etq, ok := c.Rango(MesNatural, 0, ahora)
	if !ok {
		t.Fatal("mes_natural con desplazamiento 0 no dio ok")
	}
	if dl := time.Unix(d, 0).In(loc); dl.Day() != 1 || dl.Month() != time.August {
		t.Errorf("desde = %v, se esperaba el 1 de agosto", dl)
	}
	if m := time.Unix(h-1, 0).In(loc).Month(); m != time.August {
		t.Errorf("hasta-1 cae en %v, seguía en agosto", m)
	}
	if !strings.Contains(etq, "agosto") {
		t.Errorf("etiqueta %q, se esperaba que contuviera agosto", etq)
	}

	d2, h2, _, ok := c.Rango(MesNatural, 1, ahora)
	if !ok {
		t.Fatal("mes_natural con desplazamiento 1 no dio ok")
	}
	if m := time.Unix(d2, 0).In(loc).Month(); m != time.July {
		t.Errorf("desde del mes anterior cae en %v, se esperaba julio", m)
	}
	if h2 != d {
		t.Errorf("hasta del mes anterior = %d, se esperaba %d (contiguos)", h2, d)
	}
}

func TestMesNaturalCruzaElAnyo(t *testing.T) {
	loc := madrid(t)
	c := Nueva(loc)
	ahora := fecha(t, loc, 2026, time.August, 26, 12)

	d, _, etq, ok := c.Rango(MesNatural, 8, ahora)
	if !ok {
		t.Fatal("mes_natural con desplazamiento 8 no dio ok")
	}
	dl := time.Unix(d, 0).In(loc)
	if dl.Year() != 2025 || dl.Month() != time.December {
		t.Errorf("desde = %v, se esperaba diciembre de 2025", dl)
	}
	if !strings.Contains(etq, "2025") {
		t.Errorf("etiqueta %q, se esperaba que contuviera 2025", etq)
	}
}

func TestSemanaEmpiezaEnLunes(t *testing.T) {
	loc := madrid(t)
	c := Nueva(loc)
	ahora := fecha(t, loc, 2026, time.August, 26, 12)

	d, h, _, ok := c.Rango(SemanaNatural, 0, ahora)
	if !ok {
		t.Fatal("semana_natural con desplazamiento 0 no dio ok")
	}
	dl := time.Unix(d, 0).In(loc)
	if dl.Weekday() != time.Monday {
		t.Errorf("desde cae en %v, se esperaba lunes", dl.Weekday())
	}
	if dl.Day() != 24 {
		t.Errorf("día del desde = %d, se esperaba 24", dl.Day())
	}
	if h-d != 7*86400 {
		t.Errorf("la semana dura %d segundos, se esperaban %d", h-d, 7*86400)
	}
}

func TestAnyoCursoAcabaAhora(t *testing.T) {
	loc := madrid(t)
	c := Nueva(loc)
	ahora := fecha(t, loc, 2026, time.August, 26, 12)

	d, h, etq, ok := c.Rango(AnyoCurso, 0, ahora)
	if !ok {
		t.Fatal("anyo_curso con desplazamiento 0 no dio ok")
	}
	if yd := time.Unix(d, 0).In(loc).YearDay(); yd != 1 {
		t.Errorf("día del año del desde = %d, se esperaba 1", yd)
	}
	if h != ahora+1 {
		t.Errorf("hasta = %d, se esperaba ahora+1 = %d", h, ahora+1)
	}
	if etq != "año en curso" {
		t.Errorf("etiqueta %q, se esperaba «año en curso»", etq)
	}

	// anyo_natural: el año entero, y el anterior contiguo con el actual.
	dan, hn, _, ok := c.Rango(AnyoNatural, 0, ahora)
	if !ok {
		t.Fatal("anyo_natural con desplazamiento 0 no dio ok")
	}
	fin := time.Date(2027, time.January, 1, 0, 0, 0, 0, loc).Unix()
	if hn != fin {
		t.Errorf("hasta de anyo_natural = %d, se esperaba el 1 de enero de 2027 = %d", hn, fin)
	}
	_, han, _, ok := c.Rango(AnyoNatural, 1, ahora)
	if !ok {
		t.Fatal("anyo_natural con desplazamiento 1 no dio ok")
	}
	if han != dan {
		t.Errorf("hasta de anyo_natural anterior = %d, se esperaba %d (contiguos)", han, dan)
	}
}

func TestMesNaturalConTotalNegativo(t *testing.T) {
	loc := madrid(t)
	c := Nueva(loc)
	ahora := fecha(t, loc, 2026, time.August, 26, 12)

	// 24320 meses hacia atrás dejan el total de meses en -1; con la división
	// truncada de Go el mes salía 0 y el índice de meses entraba en pánico.
	d, _, etq, ok := c.Rango(MesNatural, 24320, ahora)
	if !ok {
		t.Fatal("mes_natural con un desplazamiento enorme no dio ok")
	}
	dl := time.Unix(d, 0).In(loc)
	if dl.Year() != -1 || dl.Month() != time.December {
		t.Errorf("desde = %v, se esperaba diciembre del año -1", dl)
	}
	if etq != "diciembre de -1" {
		t.Errorf("etiqueta %q, se esperaba «diciembre de -1»", etq)
	}
}

func TestCursoConDesplazamiento(t *testing.T) {
	loc := madrid(t)
	c := Nueva(loc)
	ahora := fecha(t, loc, 2026, time.August, 26, 12)

	// Un periodo «curso» con desplazamiento > 0 cae en el rango y la etiqueta
	// naturales del periodo completo anterior.
	casos := []struct {
		curso   string
		natural string
		despl   int
		etq     string
	}{
		{SemanaCurso, SemanaNatural, 1, "semana del 17 de agosto de 2026"},
		{MesCurso, MesNatural, 1, "julio de 2026"},
		{AnyoCurso, AnyoNatural, 1, "2025"},
	}
	for _, caso := range casos {
		d, h, etq, ok := c.Rango(caso.curso, caso.despl, ahora)
		if !ok {
			t.Errorf("%s con desplazamiento %d no dio ok", caso.curso, caso.despl)
			continue
		}
		dn, hn, en, ok := c.Rango(caso.natural, caso.despl, ahora)
		if !ok {
			t.Errorf("%s con desplazamiento %d no dio ok", caso.natural, caso.despl)
			continue
		}
		if d != dn || h != hn || etq != en {
			t.Errorf("%s %d = (%d, %d, %q), %s %d = (%d, %d, %q)",
				caso.curso, caso.despl, d, h, etq, caso.natural, caso.despl, dn, hn, en)
		}
		if etq != caso.etq {
			t.Errorf("%s etiqueta %q, se esperaba %q", caso.curso, etq, caso.etq)
		}
	}

	// Con desplazamiento 0, el «curso» de semana y mes termina en ahora+1.
	for _, periodo := range []string{SemanaCurso, MesCurso} {
		_, h, _, ok := c.Rango(periodo, 0, ahora)
		if !ok {
			t.Errorf("%s con desplazamiento 0 no dio ok", periodo)
			continue
		}
		if h != ahora+1 {
			t.Errorf("hasta de %s = %d, se esperaba ahora+1 = %d", periodo, h, ahora+1)
		}
	}
}

func TestPeriodoDesconocido(t *testing.T) {
	loc := madrid(t)
	c := Nueva(loc)
	d, h, etq, ok := c.Rango("trimestre", 0, fecha(t, loc, 2026, time.August, 26, 12))
	if ok {
		t.Fatalf("«trimestre» dio ok con (%d, %d, %q)", d, h, etq)
	}
	if d != 0 || h != 0 || etq != "" {
		t.Errorf("periodo desconocido devolvió (%d, %d, %q), se esperaban ceros", d, h, etq)
	}
}

func TestSemanaDePrimavera(t *testing.T) {
	loc := madrid(t)
	c := Nueva(loc)
	ahora := fecha(t, loc, 2026, time.March, 25, 12)

	d, h, _, ok := c.Rango(SemanaNatural, 0, ahora)
	if !ok {
		t.Fatal("semana_natural de primavera no dio ok")
	}
	dl := time.Unix(d, 0).In(loc)
	if dl.Weekday() != time.Monday || dl.Day() != 23 {
		t.Errorf("desde = %v, se esperaba el lunes 23", dl)
	}
	hl := time.Unix(h, 0).In(loc)
	if hl.Weekday() != time.Monday || hl.Day() != 30 {
		t.Errorf("hasta = %v, se esperaba el lunes 30", hl)
	}
	if h-d != 7*86400-3600 {
		t.Errorf("la semana dura %d segundos, se esperaban %d", h-d, 7*86400-3600)
	}
}

func TestSemanaDeOtonyo(t *testing.T) {
	loc := madrid(t)
	c := Nueva(loc)
	ahora := fecha(t, loc, 2026, time.October, 21, 12)

	d, h, _, ok := c.Rango(SemanaNatural, 0, ahora)
	if !ok {
		t.Fatal("semana_natural de otoño no dio ok")
	}
	if h-d != 7*86400+3600 {
		t.Errorf("la semana dura %d segundos, se esperaban %d", h-d, 7*86400+3600)
	}
}

func TestSemanasConsecutivas(t *testing.T) {
	loc := madrid(t)
	c := Nueva(loc)
	ahora := fecha(t, loc, 2026, time.March, 25, 12)

	d0, _, _, ok := c.Rango(SemanaNatural, 0, ahora)
	if !ok {
		t.Fatal("semana_natural con desplazamiento 0 no dio ok")
	}
	_, h1, _, ok := c.Rango(SemanaNatural, 1, ahora)
	if !ok {
		t.Fatal("semana_natural con desplazamiento 1 no dio ok")
	}
	if h1 != d0 {
		t.Errorf("hasta de la semana anterior = %d, se esperaba %d", h1, d0)
	}
}

func TestSemanaConDesplazamientoGrande(t *testing.T) {
	loc := madrid(t)
	c := Nueva(loc)
	ahora := fecha(t, loc, 2026, time.August, 26, 12)

	// 22 semanas atrás caen en la semana del 23 de marzo, que cruza el cambio
	// de hora de primavera; 23 en la del 16, que no lo cruza. En ambos casos el
	// desde tiene que ser lunes a las 00:00, no domingo a las 23:00.
	casos := []struct {
		despl int
		etq   string
		dur   int64
	}{
		{22, "semana del 23 de marzo de 2026", 7*86400 - 3600},
		{23, "semana del 16 de marzo de 2026", 7 * 86400},
	}
	for _, caso := range casos {
		d, h, etq, ok := c.Rango(SemanaNatural, caso.despl, ahora)
		if !ok {
			t.Errorf("semana_natural con desplazamiento %d no dio ok", caso.despl)
			continue
		}
		dl := time.Unix(d, 0).In(loc)
		if dl.Weekday() != time.Monday || dl.Hour() != 0 || dl.Minute() != 0 || dl.Second() != 0 {
			t.Errorf("desplazamiento %d: desde = %v, se esperaba lunes a las 00:00", caso.despl, dl)
		}
		if etq != caso.etq {
			t.Errorf("desplazamiento %d: etiqueta %q, se esperaba %q", caso.despl, etq, caso.etq)
		}
		if h-d != caso.dur {
			t.Errorf("desplazamiento %d: la semana dura %d segundos, se esperaban %d", caso.despl, h-d, caso.dur)
		}
	}
}

func TestDesplazamientoNegativoCuentaComoCero(t *testing.T) {
	loc := madrid(t)
	c := Nueva(loc)
	ahora := fecha(t, loc, 2026, time.August, 26, 12)

	for _, periodo := range []string{SemanaNatural, MesNatural, AnyoNatural} {
		d0, h0, e0, ok0 := c.Rango(periodo, 0, ahora)
		d, h, e, ok := c.Rango(periodo, -3, ahora)
		if !ok0 || !ok {
			t.Fatalf("%s: ok 0 = %v, ok -3 = %v", periodo, ok0, ok)
		}
		if d != d0 || h != h0 || e != e0 {
			t.Errorf("%s con -3 = (%d, %d, %q), con 0 = (%d, %d, %q)",
				periodo, d, h, e, d0, h0, e0)
		}
	}
}

func TestEtiquetasLiterales(t *testing.T) {
	loc := madrid(t)
	c := Nueva(loc)
	agosto := fecha(t, loc, 2026, time.August, 26, 12)

	casos := []struct {
		periodo string
		despl   int
		ahora   int64
		etq     string
	}{
		{SemanaCurso, 0, agosto, "semana en curso"},
		{MesCurso, 0, agosto, "mes en curso"},
		{AnyoCurso, 0, agosto, "año en curso"},
		{SemanaNatural, 0, agosto, "semana del 24 de agosto de 2026"},
		{MesNatural, 0, agosto, "agosto de 2026"},
		{AnyoNatural, 0, agosto, "2026"},
	}
	for _, caso := range casos {
		_, _, etq, ok := c.Rango(caso.periodo, caso.despl, caso.ahora)
		if !ok {
			t.Errorf("%s no dio ok", caso.periodo)
			continue
		}
		if etq != caso.etq {
			t.Errorf("%s etiqueta %q, se esperaba %q", caso.periodo, etq, caso.etq)
		}
	}
}

func TestInicioDia(t *testing.T) {
	loc := madrid(t)
	c := Nueva(loc)
	tarde := time.Date(2026, time.August, 26, 23, 59, 59, 0, loc).Unix()
	esperado := time.Date(2026, time.August, 26, 0, 0, 0, 0, loc).Unix()
	if got := c.InicioDia(tarde); got != esperado {
		t.Errorf("InicioDia(23:59:59) = %d, se esperaba %d (mismo día a las 00:00)", got, esperado)
	}
}
