// Package periodos resuelve los rangos «en detalle» del panel de estadísticas.
//
// Porta rango_detalle de starsmusic/app/metrics.py: dado un periodo y un
// desplazamiento hacia atrás devuelve su rango [desde, hasta) en segundos Unix
// y su etiqueta en castellano, todo en hora local y respetando los cambios de
// hora. Importa time/tzdata para que time.LoadLocation("Europe/Madrid")
// funcione en una máquina Windows sin base de zonas horarias; es biblioteca
// estándar, no una dependencia.
package periodos

import (
	"fmt"
	"strconv"
	"time"
	_ "time/tzdata"
)

// Los seis periodos que ofrece «en detalle» (metrics.py:497-498).
const (
	SemanaCurso   = "semana_curso"
	SemanaNatural = "semana_natural"
	MesCurso      = "mes_curso"
	MesNatural    = "mes_natural"
	AnyoCurso     = "anyo_curso"
	AnyoNatural   = "anyo_natural"
)

// Todos es la lista de los seis, en el orden en que los ofrece el panel.
var Todos = []string{SemanaCurso, SemanaNatural, MesCurso, MesNatural,
	AnyoCurso, AnyoNatural}

// meses son los nombres en castellano, escritos aquí para que la etiqueta salga
// igual pase lo que pase con el idioma del sistema (metrics.py:502-503).
var meses = [...]string{"enero", "febrero", "marzo", "abril", "mayo", "junio",
	"julio", "agosto", "septiembre", "octubre", "noviembre", "diciembre"}

// Calculadora resuelve rangos en una zona horaria (main le pasa time.Local; las
// pruebas, Europe/Madrid).
type Calculadora struct {
	loc *time.Location
}

// Nueva devuelve una calculadora que trabaja en loc.
func Nueva(loc *time.Location) *Calculadora {
	return &Calculadora{loc: loc}
}

// Rango devuelve (desde, hasta, etiqueta, ok). ok es false para un periodo
// desconocido. hasta es exclusivo. desplazamiento negativo cuenta como 0.
func (c *Calculadora) Rango(periodo string, desplazamiento int, ahora int64) (int64, int64, string, bool) {
	d := desplazamiento
	if d < 0 {
		d = 0
	}
	hoy := time.Unix(ahora, 0).In(c.loc)

	switch periodo {
	case SemanaCurso, SemanaNatural:
		// La semana empieza el lunes: diasDesdeLunes va de 0 a 6.
		lunes := c.InicioDia(ahora) - int64(diasDesdeLunes(hoy))*86400
		// El desplazamiento también pasa por InicioDia: restar días fijos
		// cruzaría un cambio de hora y dejaría el lunes una hora antes.
		lunes = c.InicioDia(lunes - int64(d)*7*86400 + 43200)
		if periodo == SemanaCurso && d == 0 {
			return lunes, ahora + 1, "semana en curso", true
		}
		// 7 días más medio día, y de ahí al arranque del día: cae en el lunes
		// siguiente aunque por medio haya un cambio de hora (una hora no lo
		// mueve respecto al mediodía).
		finSemana := c.InicioDia(lunes + 7*86400 + 43200)
		t := time.Unix(lunes, 0).In(c.loc)
		return lunes, finSemana, fmt.Sprintf("semana del %d de %s de %d",
			t.Day(), meses[t.Month()-1], t.Year()), true

	case MesCurso, MesNatural:
		anyo, mes := sumaMeses(hoy.Year(), int(hoy.Month()), -d)
		ini := time.Date(anyo, time.Month(mes), 1, 0, 0, 0, 0, c.loc).Unix()
		a2, m2 := sumaMeses(anyo, mes, 1)
		fin := time.Date(a2, time.Month(m2), 1, 0, 0, 0, 0, c.loc).Unix()
		if periodo == MesCurso && d == 0 {
			return ini, ahora + 1, "mes en curso", true
		}
		return ini, fin, fmt.Sprintf("%s de %d", meses[mes-1], anyo), true

	case AnyoCurso, AnyoNatural:
		anyo := hoy.Year() - d
		ini := time.Date(anyo, time.January, 1, 0, 0, 0, 0, c.loc).Unix()
		fin := time.Date(anyo+1, time.January, 1, 0, 0, 0, 0, c.loc).Unix()
		if periodo == AnyoCurso && d == 0 {
			return ini, ahora + 1, "año en curso", true
		}
		return ini, fin, strconv.Itoa(anyo), true
	}
	return 0, 0, "", false
}

// InicioDia devuelve el instante del comienzo del día local que contiene t.
func (c *Calculadora) InicioDia(t int64) int64 {
	local := time.Unix(t, 0).In(c.loc)
	return time.Date(local.Year(), local.Month(), local.Day(),
		0, 0, 0, 0, c.loc).Unix()
}

// diasDesdeLunes va de 0 (lunes) a 6 (domingo), como tm_wday en Python.
func diasDesdeLunes(t time.Time) int {
	return (int(t.Weekday()) + 6) % 7
}

// sumaMeses devuelve el año y el mes (1-12) resultantes de sumar n meses.
// Usa división floor y módulo positivo, como el // y el % de Python: con total
// negativo, la división truncada de Go daría un mes fuera de 1-12.
func sumaMeses(anyo, mes, n int) (int, int) {
	total := anyo*12 + (mes - 1) + n
	resultado := total / 12
	if total%12 < 0 {
		resultado--
	}
	return resultado, total - resultado*12 + 1
}
