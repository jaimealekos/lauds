// Package metricas calcula los resúmenes del panel sobre los datos en memoria
// de laudstats-almacen. Porta starsmusic/app/metrics.py: no hay SQL; cada
// consulta es un recorrido de almacen.Datos. La zona horaria llega en Nueva y
// es la que usan todas las fechas y horas locales (viewed_at es UTC).
package metricas

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"lauds/modules/lauds/servidor/laudstats/almacen"
	"lauds/modules/lauds/servidor/laudstats/tiempo"
)

// Filtro es el filtro común (metrics.py:43-53): rango [Desde, Hasta) y, si no
// son nil, cuenta y sección.
type Filtro struct {
	Desde, Hasta int64
	Cuenta       *int64
	Seccion      *int64
}

// Calculadora resuelve todo en la zona horaria que recibe Nueva. loc es
// privado: los paquetes que necesiten la misma zona (detalle, inspiracion)
// reciben la suya propia en su Nueva, no la leen de aquí. ahora es el reloj,
// inyectable por la convención 5 de servidor-base: solo lo usa RachaActual y
// las pruebas lo fijan para no depender del día en que se ejecuten.
type Calculadora struct {
	loc   *time.Location
	ahora func() int64

	// TiempoLauds devuelve las filas del tiempo oído en lauds. nil = sin
	// tiempo de lauds, que es lo que deja el resultado de solo Plex.
	TiempoLauds func() []tiempo.Fila
}

// Nueva devuelve una calculadora que trabaja en loc, con el reloj del sistema.
func Nueva(loc *time.Location) *Calculadora {
	return &Calculadora{loc: loc, ahora: func() int64 { return time.Now().Unix() }}
}

// --- resumen (metrics.py:61-124) ---

// DiaPico es el día local con más escuchas del periodo.
type DiaPico struct {
	Dia string `json:"dia"`
	N   int    `json:"n"`
}

// Ultima es la escucha más reciente del periodo.
type Ultima struct {
	Titulo      string `json:"titulo"`
	Artista     string `json:"artista"`
	Album       string `json:"album"`
	EscuchadoEn int64  `json:"escuchado_en"`
}

// Resumen son los totales del periodo.
type Resumen struct {
	Plays                int      `json:"plays"`
	Artistas             int      `json:"artistas"`
	Albumes              int      `json:"albumes"`
	Temas                int      `json:"temas"`
	DiasConMusica        int      `json:"dias_con_musica"`
	HorasEstimadas       float64  `json:"horas_estimadas"`
	HorasReales          float64  `json:"horas_reales"`
	PlaysPeriodoAnterior int      `json:"plays_periodo_anterior"`
	DiaPico              *DiaPico `json:"dia_pico"`
	RachaMejor           int      `json:"racha_mejor"`
	RachaActual          int      `json:"racha_actual"`
	Ultima               *Ultima  `json:"ultima"`
}

// Resumen calcula los totales del periodo (metrics.py:61-124).
func (c *Calculadora) Resumen(d *almacen.Datos, f Filtro) Resumen {
	var r Resumen
	artistas := map[string]bool{}
	albumes := map[string]bool{}
	temas := map[string]bool{}
	dias := map[string]int{}

	var sumaMS int64
	var ultima *almacen.Escucha
	var maxEn int64
	hayUltima := false

	for i := range d.Escuchas {
		e := d.Escuchas[i]
		if !pasa(e, f) {
			continue
		}
		r.Plays++
		artistas[e.Artista] = true
		albumes[e.Artista+"|"+e.Album] = true
		temas[e.GUID] = true
		dias[c.dia(e.EscuchadoEn)]++
		if e.DuracionMS != nil {
			sumaMS += *e.DuracionMS
		}
		if !hayUltima || e.EscuchadoEn > maxEn {
			copia := e
			ultima = &copia
			maxEn = e.EscuchadoEn
			hayUltima = true
		}
	}
	r.Artistas = len(artistas)
	r.Albumes = len(albumes)
	r.Temas = len(temas)
	r.DiasConMusica = len(dias)
	r.HorasEstimadas = redondear1(float64(sumaMS) / 3600000.0)

	// Horas reales: stats diarias de Plex acumuladas por nosotros (lapso 3).
	var sumaS int64
	for i := range d.Stats {
		s := d.Stats[i]
		if s.Lapso != 3 || s.En < f.Desde || s.En >= f.Hasta {
			continue
		}
		if f.Cuenta != nil && s.Cuenta != *f.Cuenta {
			continue
		}
		if s.DuracionS != nil {
			sumaS += *s.DuracionS
		}
	}
	// Y lo oído en lauds, que Plex no apunta (ver laudstats-tiempo-lauds).
	sumaS += c.segundosLauds(d, f)
	r.HorasReales = redondear1(float64(sumaS) / 3600.0)

	// Periodo anterior de la misma longitud, para la comparativa.
	anterior := f
	anterior.Desde, anterior.Hasta = f.Desde-(f.Hasta-f.Desde), f.Desde
	r.PlaysPeriodoAnterior = contar(d, anterior)

	// Día pico: total y determinista (n desc, día asc).
	mejorDia, mejorN := "", 0
	for dia, n := range dias {
		if n > mejorN || (n == mejorN && (mejorDia == "" || dia < mejorDia)) {
			mejorDia, mejorN = dia, n
		}
	}
	if mejorN > 0 {
		r.DiaPico = &DiaPico{Dia: mejorDia, N: mejorN}
	}

	// Rachas de días consecutivos con música (metrics.py:93-108).
	diasOrden := make([]string, 0, len(dias))
	for dia := range dias {
		diasOrden = append(diasOrden, dia)
	}
	sort.Strings(diasOrden)
	if len(diasOrden) > 0 {
		racha, mejor := 1, 1
		for i := 1; i < len(diasOrden); i++ {
			if diasEntre(diasOrden[i-1], diasOrden[i]) == 1 {
				racha++
			} else {
				racha = 1
			}
			if racha > mejor {
				mejor = racha
			}
		}
		hoy := c.dia(minInt64(f.Hasta, c.ahora()) - 1)
		actual := 0
		if diasEntre(diasOrden[len(diasOrden)-1], hoy) <= 1 {
			actual = racha
		}
		r.RachaMejor, r.RachaActual = mejor, actual
	}

	if ultima != nil && ultima.Titulo != "" {
		r.Ultima = &Ultima{
			Titulo:      ultima.Titulo,
			Artista:     ultima.Artista,
			Album:       ultima.Album,
			EscuchadoEn: ultima.EscuchadoEn,
		}
	}
	return r
}

// segundosLauds suma las filas de tiempo oído en lauds dentro del rango. Con
// cuenta, solo las de usuarios que pertenecen a ella (por nombre, sin
// distinguir mayúsculas); un usuario sin cuenta solo cuenta sin filtro.
func (c *Calculadora) segundosLauds(d *almacen.Datos, f Filtro) int64 {
	if c.TiempoLauds == nil {
		return 0
	}
	var usuarios map[string]bool
	if f.Cuenta != nil {
		usuarios = map[string]bool{}
		for _, cuenta := range d.Cuentas {
			if cuenta.ID == *f.Cuenta {
				usuarios[strings.ToLower(cuenta.Nombre)] = true
			}
		}
	}
	var suma int64
	for _, fila := range c.TiempoLauds() {
		if fila.Hora < f.Desde || fila.Hora >= f.Hasta {
			continue
		}
		if usuarios != nil && !usuarios[strings.ToLower(fila.Usuario)] {
			continue
		}
		suma += fila.Segundos
	}
	return suma
}

// --- tops (metrics.py:128-177) ---

// FilaTop es una fila de los tops, con clave, totales y rango temporal.
type FilaTop struct {
	Clave   string  `json:"clave"`
	Plays   int     `json:"plays"`
	Minutos float64 `json:"minutos"`
	Primera int64   `json:"primera"`
	Ultima  int64   `json:"ultima"`
}

// Tops con la dimensión pedida; nil si la dimensión no existe.
func (c *Calculadora) Tops(d *almacen.Datos, f Filtro, dim string, limite int) []FilaTop {
	acum := map[string]*FilaTop{}
	add := func(clave string, e almacen.Escucha) {
		if clave == "" {
			return
		}
		fila, ok := acum[clave]
		if !ok {
			fila = &FilaTop{Clave: clave, Primera: e.EscuchadoEn, Ultima: e.EscuchadoEn}
			acum[clave] = fila
		}
		fila.Plays++
		if e.DuracionMS != nil {
			fila.Minutos += float64(*e.DuracionMS) / 60000.0
		}
		if e.EscuchadoEn < fila.Primera {
			fila.Primera = e.EscuchadoEn
		}
		if e.EscuchadoEn > fila.Ultima {
			fila.Ultima = e.EscuchadoEn
		}
	}

	switch dim {
	case "artistas", "albumes", "temas":
		for i := range d.Escuchas {
			e := d.Escuchas[i]
			if !pasa(e, f) {
				continue
			}
			switch dim {
			case "artistas":
				add(e.Artista, e)
			case "albumes":
				add(e.Artista+" — "+e.Album, e)
			case "temas":
				add(e.Artista+" — "+e.Titulo, e)
			}
		}
	case "generos", "estilos", "paises":
		clase := map[string]string{"generos": "genero", "estilos": "estilo", "paises": "pais"}[dim]
		porArtista := map[int64][]string{}
		for _, t := range d.Etiquetas {
			if t.TipoItem == 8 && t.Clase == clase {
				porArtista[t.ItemID] = append(porArtista[t.ItemID], t.Valor)
			}
		}
		for i := range d.Escuchas {
			e := d.Escuchas[i]
			if !pasa(e, f) || e.ArtistaID == nil {
				continue
			}
			for _, v := range porArtista[*e.ArtistaID] {
				add(v, e)
			}
		}
	case "moods", "sellos":
		clase := map[string]string{"moods": "mood", "sellos": "sello"}[dim]
		tipo := map[string]int64{"moods": 10, "sellos": 9}[dim]
		porItem := map[int64][]string{}
		for _, t := range d.Etiquetas {
			if t.TipoItem == tipo && t.Clase == clase {
				porItem[t.ItemID] = append(porItem[t.ItemID], t.Valor)
			}
		}
		porGUID := pistasPorGUID(d)
		for i := range d.Escuchas {
			e := d.Escuchas[i]
			if !pasa(e, f) {
				continue
			}
			for _, p := range porGUID[e.GUID] {
				clave := p.ItemID
				if dim == "sellos" {
					if p.AlbumID == nil {
						continue
					}
					clave = *p.AlbumID
				}
				for _, v := range porItem[clave] {
					add(v, e)
				}
			}
		}
	case "decadas":
		porGUID := pistasPorGUID(d)
		porAlbum := albumesPorID(d)
		for i := range d.Escuchas {
			e := d.Escuchas[i]
			if !pasa(e, f) {
				continue
			}
			for _, p := range porGUID[e.GUID] {
				if p.AlbumID == nil {
					continue
				}
				al, ok := porAlbum[*p.AlbumID]
				if !ok || al.Anyo == nil {
					continue
				}
				add(strconv.FormatInt(*al.Anyo/10*10, 10)+"s", e)
			}
		}
	default:
		return nil
	}

	filas := make([]FilaTop, 0, len(acum))
	for _, fila := range acum {
		filas = append(filas, *fila)
	}
	sort.Slice(filas, func(i, j int) bool {
		if filas[i].Plays != filas[j].Plays {
			return filas[i].Plays > filas[j].Plays
		}
		if filas[i].Minutos != filas[j].Minutos {
			return filas[i].Minutos > filas[j].Minutos
		}
		return filas[i].Clave < filas[j].Clave
	})
	if limite >= 0 && len(filas) > limite {
		filas = filas[:limite]
	}
	for i := range filas {
		filas[i].Minutos = redondear1(filas[i].Minutos)
	}
	return filas
}

// --- serie temporal (metrics.py:181-205) ---

// FilaLinea es un tramo de la serie temporal.
type FilaLinea struct {
	Periodo        string  `json:"periodo"`
	Plays          int     `json:"plays"`
	Horas          float64 `json:"horas"`
	Artistas       int     `json:"artistas"`
	ArtistasNuevos int     `json:"artistas_nuevos"`
}

// LineaTiempo con gran "mes", "semana" o "dia"; nil si gran no vale.
func (c *Calculadora) LineaTiempo(d *almacen.Datos, f Filtro, gran string) []FilaLinea {
	switch gran {
	case "mes", "semana", "dia":
	default:
		return nil
	}

	tramos := map[string]*FilaLinea{}
	artistas := map[string]map[string]bool{}
	for i := range d.Escuchas {
		e := d.Escuchas[i]
		if !pasa(e, f) {
			continue
		}
		p := c.periodo(e.EscuchadoEn, gran)
		fila, ok := tramos[p]
		if !ok {
			fila = &FilaLinea{Periodo: p}
			tramos[p] = fila
			artistas[p] = map[string]bool{}
		}
		fila.Plays++
		if e.DuracionMS != nil {
			fila.Horas += float64(*e.DuracionMS) / 3600000.0
		}
		artistas[p][e.Artista] = true
	}
	for p, m := range artistas {
		tramos[p].Artistas = len(m)
	}

	// Artistas nuevos: primera escucha DE LA HISTORIA (desde=0) en el tramo.
	primera := map[string]int64{}
	for i := range d.Escuchas {
		e := d.Escuchas[i]
		if e.EscuchadoEn < 0 || e.EscuchadoEn >= f.Hasta {
			continue
		}
		if f.Cuenta != nil && e.Cuenta != *f.Cuenta {
			continue
		}
		if f.Seccion != nil && e.Seccion != *f.Seccion {
			continue
		}
		if p, ok := primera[e.Artista]; !ok || e.EscuchadoEn < p {
			primera[e.Artista] = e.EscuchadoEn
		}
	}
	nuevos := map[string]int{}
	for _, p := range primera {
		if p >= f.Desde && p < f.Hasta {
			nuevos[c.periodo(p, gran)]++
		}
	}
	for p, fila := range tramos {
		fila.ArtistasNuevos = nuevos[p]
	}

	filas := make([]FilaLinea, 0, len(tramos))
	for _, fila := range tramos {
		filas = append(filas, *fila)
	}
	sort.Slice(filas, func(i, j int) bool { return filas[i].Periodo < filas[j].Periodo })
	for i := range filas {
		filas[i].Horas = redondear1(filas[i].Horas)
	}
	return filas
}

// Reloj devuelve los plays por hora local, 24 posiciones (metrics.py:208-214).
func (c *Calculadora) Reloj(d *almacen.Datos, f Filtro) []int {
	horas := make([]int, 24)
	for i := range d.Escuchas {
		e := d.Escuchas[i]
		if !pasa(e, f) {
			continue
		}
		horas[time.Unix(e.EscuchadoEn, 0).In(c.loc).Hour()]++
	}
	return horas
}

// Calor devuelve la matriz 7x24, lunes primero, de plays por día y hora
// (metrics.py:217-227).
func (c *Calculadora) Calor(d *almacen.Datos, f Filtro) [][]int {
	m := make([][]int, 7)
	for i := range m {
		m[i] = make([]int, 24)
	}
	for i := range d.Escuchas {
		e := d.Escuchas[i]
		if !pasa(e, f) {
			continue
		}
		lt := time.Unix(e.EscuchadoEn, 0).In(c.loc)
		dia := (int(lt.Weekday()) + 6) % 7 // domingo=0 -> lunes=0
		m[dia][lt.Hour()]++
	}
	return m
}

// --- dispositivos (metrics.py:230-249) ---

// Dispositivo es una fila del reparto por dispositivo.
type Dispositivo struct {
	Nombre     string  `json:"nombre"`
	Plataforma string  `json:"plataforma"`
	Plays      int     `json:"plays"`
	Horas      float64 `json:"horas"`
}

// Dispositivos agrupa por (nombre, plataforma normalizada) y ordena por plays.
func (c *Calculadora) Dispositivos(d *almacen.Datos, f Filtro) []Dispositivo {
	porID := map[int64]almacen.Dispositivo{}
	for _, disp := range d.Dispositivos {
		porID[disp.ID] = disp
	}
	acum := map[[2]string]*Dispositivo{}
	for i := range d.Escuchas {
		e := d.Escuchas[i]
		if !pasa(e, f) {
			continue
		}
		nombre, plataforma := "desconocido", ""
		if e.Dispositivo != nil {
			if disp, ok := porID[*e.Dispositivo]; ok {
				nombre, plataforma = disp.Nombre, disp.Plataforma
			}
		}
		// El equipo sale con plataforma "Windows" y "windows": se normaliza aquí.
		plataforma = capitalizar(plataforma)
		clave := [2]string{nombre, plataforma}
		fila, ok := acum[clave]
		if !ok {
			fila = &Dispositivo{Nombre: nombre, Plataforma: plataforma}
			acum[clave] = fila
		}
		fila.Plays++
		if e.DuracionMS != nil {
			fila.Horas += float64(*e.DuracionMS) / 3600000.0
		}
	}

	filas := make([]Dispositivo, 0, len(acum))
	for _, fila := range acum {
		filas = append(filas, *fila)
	}
	sort.Slice(filas, func(i, j int) bool {
		if filas[i].Plays != filas[j].Plays {
			return filas[i].Plays > filas[j].Plays
		}
		if filas[i].Nombre != filas[j].Nombre {
			return filas[i].Nombre < filas[j].Nombre
		}
		return filas[i].Plataforma < filas[j].Plataforma
	})
	for i := range filas {
		filas[i].Horas = redondear1(filas[i].Horas)
	}
	return filas
}

// --- ayudantes ---

// pasa indica si una escucha cumple el filtro (metrics.py:43-53).
func pasa(e almacen.Escucha, f Filtro) bool {
	if e.EscuchadoEn < f.Desde || e.EscuchadoEn >= f.Hasta {
		return false
	}
	if f.Cuenta != nil && e.Cuenta != *f.Cuenta {
		return false
	}
	if f.Seccion != nil && e.Seccion != *f.Seccion {
		return false
	}
	return true
}

// contar cuenta las escuchas que pasan el filtro.
func contar(d *almacen.Datos, f Filtro) int {
	n := 0
	for i := range d.Escuchas {
		if pasa(d.Escuchas[i], f) {
			n++
		}
	}
	return n
}

// redondear1 redondea a un decimal como el round(x, 1) de Python: se redondea
// sobre la representación decimal del valor, no multiplicando por 10.
// Multiplicar primero pierde el sub-ULP y se inventa empates que en el doble
// original no existen: 0.05*10 da exactamente 0.5 y cae al par (0.0), mientras
// que Python ve que 0.05 es un pelo mayor que un medio y sube a 0.1.
// El error de ParseFloat se descarta porque no puede darse: ParseFloat lee
// todo lo que FormatFloat escribe, incluidos «NaN» y «+Inf».
func redondear1(x float64) float64 {
	redondeado, _ := strconv.ParseFloat(strconv.FormatFloat(x, 'f', 1, 64), 64)
	return redondeado
}

// dia devuelve la fecha local (YYYY-MM-DD) de un instante.
func (c *Calculadora) dia(t int64) string {
	return time.Unix(t, 0).In(c.loc).Format("2006-01-02")
}

// periodo formatea el tramo temporal local según la granularidad.
func (c *Calculadora) periodo(t int64, gran string) string {
	lt := time.Unix(t, 0).In(c.loc)
	switch gran {
	case "mes":
		return lt.Format("2006-01")
	case "dia":
		return lt.Format("2006-01-02")
	case "semana":
		// %W de Python: lunes=0, los días antes del primer lunes son la
		// semana 0, y siempre con dos cifras (metrics.py:182).
		wday := (int(lt.Weekday()) + 6) % 7
		semana := (lt.YearDay() - 1 + 7 - wday) / 7
		return fmt.Sprintf("%d-W%02d", lt.Year(), semana)
	}
	return ""
}

// diasEntre devuelve los días de calendario de a hasta b (puede ser negativo).
// Se parsean en UTC para que el cambio de hora no altere la cuenta.
func diasEntre(a, b string) int {
	ta, errA := time.Parse("2006-01-02", a)
	tb, errB := time.Parse("2006-01-02", b)
	if errA != nil || errB != nil {
		return 0
	}
	return int(tb.Sub(ta).Hours() / 24)
}

// capitalizar imita str.capitalize() de Python: primera letra en mayúscula y
// el resto en minúscula.
func capitalizar(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return ""
	}
	r[0] = unicode.ToUpper(r[0])
	for i := 1; i < len(r); i++ {
		r[i] = unicode.ToLower(r[i])
	}
	return string(r)
}

// minInt64 devuelve el menor de dos enteros.
func minInt64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}
