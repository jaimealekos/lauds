// Package detalle compone la vista «en detalle» del panel: el resumen fino de
// un periodo (día a día, repetidos, reloj, tops y dispositivos), la lista
// paginada de escuchas y el resumen «tu año». Porta detalle y escuchas de
// starsmusic/app/metrics.py:563-625 y _wrapped de app/server.py:118-134,
// reutilizando lauds/servidor/laudstats/metricas para lo que ya calcula.
package detalle

import (
	"sort"
	"strconv"
	"time"

	"lauds/modules/lauds/servidor/laudstats/almacen"
	"lauds/modules/lauds/servidor/laudstats/metricas"
)

// Calculadora compone la vista de detalle sobre una metricas.Calculadora ya
// existente. loc es propio (metricas no lo expone: es privado) y es la zona
// que manda en las fechas locales de este paquete, no la de m.
type Calculadora struct {
	m   *metricas.Calculadora
	loc *time.Location
}

// Nueva devuelve una calculadora que agrupa las fechas locales en loc.
func Nueva(m *metricas.Calculadora, loc *time.Location) *Calculadora {
	return &Calculadora{m: m, loc: loc}
}

// --- detalle (metrics.py:582-625) ---

// PorDia es una fila del desglose diario.
type PorDia struct {
	Dia   string  `json:"dia"`
	Plays int     `json:"plays"`
	Horas float64 `json:"horas"`
}

// Repetido es un tema escuchado más de una vez en el periodo.
type Repetido struct {
	Artista string `json:"artista"`
	Titulo  string `json:"titulo"`
	Plays   int    `json:"plays"`
}

// Detalle es el resumen fino de un periodo.
type Detalle struct {
	Plays         int                    `json:"plays"`
	Temas         int                    `json:"temas"`
	Artistas      int                    `json:"artistas"`
	Albumes       int                    `json:"albumes"`
	Horas         float64                `json:"horas"`
	DiasConMusica int                    `json:"dias_con_musica"`
	HorasPorDia   float64                `json:"horas_por_dia"`
	Primera       int64                  `json:"primera"`
	Ultima        int64                  `json:"ultima"`
	PorDia        []PorDia               `json:"por_dia"`
	Repetidos     []Repetido             `json:"repetidos"`
	Reloj         []int                  `json:"reloj"`
	TopArtistas   []metricas.FilaTop     `json:"top_artistas"`
	TopAlbumes    []metricas.FilaTop     `json:"top_albumes"`
	TopTemas      []metricas.FilaTop     `json:"top_temas"`
	Dispositivos  []metricas.Dispositivo `json:"dispositivos"`
}

// topeTopsDetalle es el tope de cada uno de los tres tops de Detalle
// (metrics.py:582-625).
const topeTopsDetalle = 12

// topeRepetidos es el tope de la lista de repetidos (metrics.py:582-625).
const topeRepetidos = 15

// grupoRepetido acumula una escucha repetida (mismo guid) mientras se recorren
// las escuchas del periodo.
type grupoRepetido struct {
	guid    string
	artista string
	titulo  string
	plays   int
}

// diaAcum acumula un día del desglose mientras se recorren las escuchas.
// sumaMS es la suma de milisegundos sin convertir a horas: convertir y sumar
// no es lo mismo que sumar y convertir (acumula ULP y puede volcar un empate
// decimal al lado contrario), así que se divide una sola vez al final, como
// metricas.Resumen (metricas.go:96,109).
type diaAcum struct {
	dia    string
	plays  int
	sumaMS int64
}

// Detalle calcula el resumen fino del periodo (metrics.py:582-625).
func (c *Calculadora) Detalle(d *almacen.Datos, f metricas.Filtro) Detalle {
	artistas := map[string]bool{}
	albumes := map[string]bool{}
	temas := map[string]bool{}
	dias := map[string]*diaAcum{}
	grupos := map[string]*grupoRepetido{}

	var sumaMS int64
	var primera, ultima int64
	hayAlguna := false
	plays := 0

	for i := range d.Escuchas {
		e := d.Escuchas[i]
		if !pasa(e, f) {
			continue
		}
		plays++
		artistas[e.Artista] = true
		albumes[e.Artista+"|"+e.Album] = true
		temas[e.GUID] = true

		var ms int64
		if e.DuracionMS != nil {
			ms = *e.DuracionMS
		}
		sumaMS += ms

		dia := c.dia(e.EscuchadoEn)
		fila, ok := dias[dia]
		if !ok {
			fila = &diaAcum{dia: dia}
			dias[dia] = fila
		}
		fila.plays++
		fila.sumaMS += ms

		grupo, ok := grupos[e.GUID]
		if !ok {
			grupo = &grupoRepetido{guid: e.GUID, artista: e.Artista, titulo: e.Titulo}
			grupos[e.GUID] = grupo
		}
		grupo.plays++

		if !hayAlguna || e.EscuchadoEn < primera {
			primera = e.EscuchadoEn
		}
		if !hayAlguna || e.EscuchadoEn > ultima {
			ultima = e.EscuchadoEn
		}
		hayAlguna = true
	}

	diasOrden := make([]string, 0, len(dias))
	for dia := range dias {
		diasOrden = append(diasOrden, dia)
	}
	sort.Strings(diasOrden)
	porDia := make([]PorDia, 0, len(diasOrden))
	for _, dia := range diasOrden {
		acum := dias[dia]
		porDia = append(porDia, PorDia{
			Dia:   acum.dia,
			Plays: acum.plays,
			Horas: redondear(float64(acum.sumaMS)/3600000.0, 2),
		})
	}

	repetidosGrupos := make([]*grupoRepetido, 0, len(grupos))
	for _, grupo := range grupos {
		if grupo.plays > 1 {
			repetidosGrupos = append(repetidosGrupos, grupo)
		}
	}
	// El contrato fija el orden: plays desc y, en empate, guid asc.
	sort.Slice(repetidosGrupos, func(i, j int) bool {
		if repetidosGrupos[i].plays != repetidosGrupos[j].plays {
			return repetidosGrupos[i].plays > repetidosGrupos[j].plays
		}
		return repetidosGrupos[i].guid < repetidosGrupos[j].guid
	})
	if len(repetidosGrupos) > topeRepetidos {
		repetidosGrupos = repetidosGrupos[:topeRepetidos]
	}
	repetidos := make([]Repetido, 0, len(repetidosGrupos))
	for _, grupo := range repetidosGrupos {
		repetidos = append(repetidos, Repetido{Artista: grupo.artista, Titulo: grupo.titulo, Plays: grupo.plays})
	}

	horasBrutas := float64(sumaMS) / 3600000.0
	horas := redondear(horasBrutas, 1)
	horasPorDia := 0.0
	if len(dias) > 0 {
		horasPorDia = redondear(horasBrutas/float64(len(dias)), 2)
	}

	return Detalle{
		Plays:         plays,
		Temas:         len(temas),
		Artistas:      len(artistas),
		Albumes:       len(albumes),
		Horas:         horas,
		DiasConMusica: len(dias),
		HorasPorDia:   horasPorDia,
		Primera:       primera,
		Ultima:        ultima,
		PorDia:        porDia,
		Repetidos:     repetidos,
		Reloj:         c.m.Reloj(d, f),
		TopArtistas:   c.m.Tops(d, f, "artistas", topeTopsDetalle),
		TopAlbumes:    c.m.Tops(d, f, "albumes", topeTopsDetalle),
		TopTemas:      c.m.Tops(d, f, "temas", topeTopsDetalle),
		Dispositivos:  c.m.Dispositivos(d, f),
	}
}

// --- escuchas, una a una (metrics.py:563-579) ---

// FilaEscucha es una escucha para la lista paginada.
type FilaEscucha struct {
	EscuchadoEn int64  `json:"escuchado_en"`
	Titulo      string `json:"titulo"`
	Album       string `json:"album"`
	Artista     string `json:"artista"`
	Indice      *int64 `json:"indice"`
	DuracionMS  *int64 `json:"duracion_ms"`
	Dispositivo string `json:"dispositivo"`
	Plataforma  string `json:"plataforma"`
	Anyo        *int64 `json:"anyo"`
}

// Escuchas es una página de la lista, más nueva primero.
type Escuchas struct {
	Total int           `json:"total"`
	Desde int           `json:"desde"`
	Filas []FilaEscucha `json:"filas"`
}

// limiteEscuchasPorDefecto es el límite cuando limite <= 0.
const limiteEscuchasPorDefecto = 200

// Escuchas pagina de más nueva a más vieja. limite <= 0 vale 200.
func (c *Calculadora) Escuchas(d *almacen.Datos, f metricas.Filtro, limite, desdeFila int) Escuchas {
	if limite <= 0 {
		limite = limiteEscuchasPorDefecto
	}

	pistaDe := pistaPorGUID(d)
	albumDe := albumPorID(d)
	dispositivoDe := dispositivoPorID(d)

	coincidencias := make([]almacen.Escucha, 0)
	for i := range d.Escuchas {
		if pasa(d.Escuchas[i], f) {
			coincidencias = append(coincidencias, d.Escuchas[i])
		}
	}
	sort.SliceStable(coincidencias, func(i, j int) bool {
		return coincidencias[i].EscuchadoEn > coincidencias[j].EscuchadoEn
	})

	total := len(coincidencias)
	off := desdeFila
	if off < 0 {
		off = 0
	}
	if off >= total {
		return Escuchas{Total: total, Desde: off, Filas: make([]FilaEscucha, 0)}
	}
	tope := off + limite
	if tope > total {
		tope = total
	}

	filas := make([]FilaEscucha, 0, tope-off)
	for _, e := range coincidencias[off:tope] {
		dispositivo, plataforma := "?", ""
		if e.Dispositivo != nil {
			if disp, ok := dispositivoDe[*e.Dispositivo]; ok {
				dispositivo, plataforma = disp.Nombre, disp.Plataforma
			}
		}
		var anyo *int64
		if pista, ok := pistaDe[e.GUID]; ok && pista.AlbumID != nil {
			if album, ok := albumDe[*pista.AlbumID]; ok {
				anyo = album.Anyo
			}
		}
		filas = append(filas, FilaEscucha{
			EscuchadoEn: e.EscuchadoEn,
			Titulo:      e.Titulo,
			Album:       e.Album,
			Artista:     e.Artista,
			Indice:      e.Indice,
			DuracionMS:  e.DuracionMS,
			Dispositivo: dispositivo,
			Plataforma:  plataforma,
			Anyo:        anyo,
		})
	}
	return Escuchas{Total: total, Desde: off, Filas: filas}
}

// --- tu año (server.py:118-134) ---

// topeTopsWrapped es el tope de cada top de Wrapped (server.py:118-134).
const topeTopsWrapped = 5

// Wrapped es el resumen del año natural.
type Wrapped struct {
	Anyo           int                     `json:"anyo"`
	Resumen        metricas.Resumen        `json:"resumen"`
	TopArtistas    []metricas.FilaTop      `json:"top_artistas"`
	TopAlbumes     []metricas.FilaTop      `json:"top_albumes"`
	TopTemas       []metricas.FilaTop      `json:"top_temas"`
	TopEstilos     []metricas.FilaTop      `json:"top_estilos"`
	TopMoods       []metricas.FilaTop      `json:"top_moods"`
	Reloj          []int                   `json:"reloj"`
	Descubrimiento metricas.Descubrimiento `json:"descubrimiento"`
}

// Wrapped calcula el año natural completo. Conserva Cuenta y Seccion de f; el
// rango [Desde, Hasta) lo fija el año entero en c.loc, no en la zona de m.
func (c *Calculadora) Wrapped(d *almacen.Datos, anyo int, f metricas.Filtro) Wrapped {
	desde := time.Date(anyo, time.January, 1, 0, 0, 0, 0, c.loc).Unix()
	hasta := time.Date(anyo+1, time.January, 1, 0, 0, 0, 0, c.loc).Unix()
	fa := metricas.Filtro{Desde: desde, Hasta: hasta, Cuenta: f.Cuenta, Seccion: f.Seccion}

	return Wrapped{
		Anyo:           anyo,
		Resumen:        c.m.Resumen(d, fa),
		TopArtistas:    c.m.Tops(d, fa, "artistas", topeTopsWrapped),
		TopAlbumes:     c.m.Tops(d, fa, "albumes", topeTopsWrapped),
		TopTemas:       c.m.Tops(d, fa, "temas", topeTopsWrapped),
		TopEstilos:     c.m.Tops(d, fa, "estilos", topeTopsWrapped),
		TopMoods:       c.m.Tops(d, fa, "moods", topeTopsWrapped),
		Reloj:          c.m.Reloj(d, fa),
		Descubrimiento: c.m.Descubrimiento(d, fa),
	}
}

// --- ayudantes ---

// pasa indica si una escucha cumple el filtro, igual que metricas.pasa
// (metrics.py:43-53); metricas no lo expone, así que se repite aquí.
func pasa(e almacen.Escucha, f metricas.Filtro) bool {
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

// dia devuelve la fecha local (YYYY-MM-DD) de un instante.
func (c *Calculadora) dia(t int64) string {
	return time.Unix(t, 0).In(c.loc).Format("2006-01-02")
}

// pistaPorGUID indexa las pistas del catálogo por su guid, la primera si hay
// más de una con el mismo guid.
func pistaPorGUID(d *almacen.Datos) map[string]almacen.Pista {
	porGUID := make(map[string]almacen.Pista, len(d.Pistas))
	for _, pista := range d.Pistas {
		if _, ok := porGUID[pista.GUID]; !ok {
			porGUID[pista.GUID] = pista
		}
	}
	return porGUID
}

// albumPorID indexa los álbumes del catálogo por su item_id.
func albumPorID(d *almacen.Datos) map[int64]almacen.Album {
	porID := make(map[int64]almacen.Album, len(d.Albumes))
	for _, album := range d.Albumes {
		porID[album.ItemID] = album
	}
	return porID
}

// dispositivoPorID indexa los dispositivos por su id.
func dispositivoPorID(d *almacen.Datos) map[int64]almacen.Dispositivo {
	porID := make(map[int64]almacen.Dispositivo, len(d.Dispositivos))
	for _, disp := range d.Dispositivos {
		porID[disp.ID] = disp
	}
	return porID
}

// redondear redondea x a decimales como el round() de Python, aplicado una
// única vez sobre el valor sin redondear. Se redondea sobre la representación
// decimal (igual que metricas.redondear1), no multiplicando por 10^decimales:
// multiplicar primero pierde el sub-ULP y fabrica empates exactos que en el
// valor binario original no existen (0.05*10 da exactamente 0.5 y cae al par,
// 0.0, mientras que Python ve que 0.05 es un pelo mayor que un medio y sube a
// 0.1). El error de ParseFloat se descarta porque no puede darse: ParseFloat
// lee todo lo que FormatFloat escribe.
func redondear(x float64, decimales int) float64 {
	redondeado, _ := strconv.ParseFloat(strconv.FormatFloat(x, 'f', decimales, 64), 64)
	return redondeado
}
