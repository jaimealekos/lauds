// Las doce tarjetas, una función por tarjeta, en el orden de insights.py:40-42.
// Cada una devuelve nil si no hay datos suficientes. Solo Franjas, Apertura y
// SelloPaisDecada aplican el Filtro entero; Redescubre, LovedOlvidados y
// Estacional usan solo Hasta como referencia temporal, y las otras seis miran
// toda la historia.
package inspiracion

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"lauds/servidor/laudstats/almacen"
	"lauds/servidor/laudstats/metricas"
)

// --- redescubre (insights.py:55-74) ---

type filaRedescubre struct {
	Artista  string `json:"artista"`
	Plays    int    `json:"plays"`
	Ultima   int64  `json:"ultima"`
	MesesSin int    `json:"meses_sin"`
}

// Redescubre es el top histórico abandonado: mucho amor entonces, silencio
// ahora.
func (c *Calculadora) Redescubre(d *almacen.Datos, f metricas.Filtro) *Tarjeta {
	ahora := f.Hasta
	acum := map[string]*filaRedescubre{}
	for i := range d.Escuchas {
		e := d.Escuchas[i]
		if !metricas.ArtistaReal(e.Artista) {
			continue
		}
		fila, ok := acum[e.Artista]
		if !ok {
			fila = &filaRedescubre{Artista: e.Artista, Ultima: e.EscuchadoEn}
			acum[e.Artista] = fila
		}
		fila.Plays++
		if e.EscuchadoEn > fila.Ultima {
			fila.Ultima = e.EscuchadoEn
		}
	}

	filas := make([]filaRedescubre, 0, len(acum))
	for _, fila := range acum {
		if fila.Plays < 20 || fila.Ultima >= ahora-SEISMeses {
			continue
		}
		fila.MesesSin = int((ahora - fila.Ultima) / (30 * 86400))
		filas = append(filas, *fila)
	}
	if len(filas) == 0 {
		return nil
	}
	// Cuantas más escuchas y más tiempo callado, más arriba.
	peso := func(fila filaRedescubre) int64 {
		return int64(fila.Plays) * (ahora - fila.Ultima)
	}
	sort.Slice(filas, func(i, j int) bool {
		if peso(filas[i]) != peso(filas[j]) {
			return peso(filas[i]) > peso(filas[j])
		}
		return filas[i].Artista < filas[j].Artista
	})
	filas = cortar(filas, Limite)

	return tarjeta("redescubre", "Redescubre",
		fmt.Sprintf("Artistas que fueron parte de tu vida y llevan meses en "+
			"silencio. El que más: %s, %d escuchas y %d meses sin sonar.",
			filas[0].Artista, filas[0].Plays, filas[0].MesesSin),
		aDatos(filas))
}

// --- profundiza (insights.py:106-165) ---

type filaProfundiza struct {
	Artista     string   `json:"artista"`
	Plays       int      `json:"plays"`
	Albumes     int      `json:"albumes"`
	SinOir      int      `json:"sin_oir"`
	Corroborado int      `json:"corroborado"`
	Ejemplos    []string `json:"ejemplos"`
}

// Profundiza son los artistas muy escuchados con álbumes enteros aún vírgenes.
//
// Se agrupa por NOMBRE y no por item: dos fichas del mismo artista (Plex las
// duplica con facilidad) cuentan como una, y un disco huérfano vuelve con los
// suyos. Además se exige CORROBORACIÓN: al menos un disco del grupo tiene que
// haber sonado a nombre de ese mismo artista. Sin esa prueba la jerarquía no se
// cree, y un cajón de sastre no arrastra los discos de media biblioteca.
func (c *Calculadora) Profundiza(d *almacen.Datos, f metricas.Filtro) *Tarjeta {
	plays := playsPorArtista(d)
	if len(plays) == 0 {
		return nil
	}

	grupos := agruparProfundiza(d, plays, artistasQueSonaron(d))
	filas := make([]filaProfundiza, 0, len(grupos))
	for _, g := range grupos {
		if g.SinOir >= 2 && g.Corroborado >= 1 {
			filas = append(filas, *g)
		}
	}
	if len(filas) == 0 {
		return nil
	}
	sort.Slice(filas, func(i, j int) bool {
		if filas[i].Plays != filas[j].Plays {
			return filas[i].Plays > filas[j].Plays
		}
		if filas[i].SinOir != filas[j].SinOir {
			return filas[i].SinOir > filas[j].SinOir
		}
		return filas[i].Artista < filas[j].Artista
	})
	filas = cortar(filas, Limite)

	return tarjeta("profundiza", "Profundiza",
		fmt.Sprintf("Te encantan y aún así tienen discos que jamás has "+
			"abierto. %s tiene %d álbumes sin estrenar en tu propia "+
			"biblioteca.", filas[0].Artista, filas[0].SinOir),
		aDatos(filas))
}

// artistasQueSonaron devuelve, por álbum, los nombres de artista con los que ha
// sonado alguna de sus pistas. Un álbum ausente del mapa es un disco virgen.
func artistasQueSonaron(d *almacen.Datos) map[int64]map[string]bool {
	oidos := map[int64]map[string]bool{}
	porGUID := pistasPorGUID(d)
	for i := range d.Escuchas {
		e := d.Escuchas[i]
		for _, p := range porGUID[e.GUID] {
			if p.AlbumID == nil {
				continue
			}
			if oidos[*p.AlbumID] == nil {
				oidos[*p.AlbumID] = map[string]bool{}
			}
			oidos[*p.AlbumID][e.Artista] = true
		}
	}
	return oidos
}

// agruparProfundiza reparte los álbumes por el nombre que los firma y cuenta,
// para cada grupo, los discos vírgenes y los que corroboran la jerarquía.
func agruparProfundiza(d *almacen.Datos, plays map[string]int, oidos map[int64]map[string]bool) map[string]*filaProfundiza {
	artistas := artistasPorID(d)
	grupos := map[string]*filaProfundiza{}
	for _, al := range albumesOrdenados(d) {
		etiqueta := ""
		if al.ArtistaNombre != nil {
			etiqueta = strings.TrimSpace(*al.ArtistaNombre)
		}
		jerarquia := ""
		if al.ArtistaID != nil {
			jerarquia = strings.TrimSpace(artistas[*al.ArtistaID].Nombre)
		}
		nombre := QuienFirma(etiqueta, jerarquia, plays)
		if nombre == "" || plays[nombre] < MinPlaysProfundiza {
			continue
		}
		g, ok := grupos[nombre]
		if !ok {
			g = &filaProfundiza{
				Artista:  nombre,
				Plays:    plays[nombre],
				Ejemplos: make([]string, 0, 3),
			}
			grupos[nombre] = g
		}
		g.Albumes++
		sonados := oidos[al.ItemID]
		if len(sonados) > 0 {
			if sonados[nombre] {
				g.Corroborado++
			}
			continue
		}
		g.SinOir++
		if len(g.Ejemplos) < 3 {
			g.Ejemplos = append(g.Ejemplos, al.Titulo)
		}
	}
	return grupos
}

// albumesOrdenados devuelve los álbumes por año y título, el ORDER BY con el
// que Python escoge los tres ejemplos (insights.py:137). Un año ausente va
// primero, como el NULL de SQLite.
func albumesOrdenados(d *almacen.Datos) []almacen.Album {
	albumes := make([]almacen.Album, len(d.Albumes))
	copy(albumes, d.Albumes)
	sort.SliceStable(albumes, func(i, j int) bool {
		a, b := albumes[i], albumes[j]
		if (a.Anyo == nil) != (b.Anyo == nil) {
			return a.Anyo == nil
		}
		if a.Anyo != nil && *a.Anyo != *b.Anyo {
			return *a.Anyo < *b.Anyo
		}
		return a.Titulo < b.Titulo
	})
	return albumes
}

// --- puentes (insights.py:169-205) ---

type filaPuentes struct {
	Artista string   `json:"artista"`
	Puentes int      `json:"puentes"`
	Desde   []string `json:"desde"`
	Plays   int      `json:"plays"`
}

// Puentes es el grafo de similares de Plex, apuntando a lo que ya tienes sin
// oír.
//
// Para cada artista de tu biblioteca apenas escuchado, se suma cuántos de tus
// 30 más escuchados lo consideran «similar» (tags 305 de Plex). Más puentes
// desde tus favoritos = más probable que te guste.
func (c *Calculadora) Puentes(d *almacen.Datos, f metricas.Filtro) *Tarjeta {
	artistas := artistasPorID(d)
	top := topArtistas(d, artistas, 30)
	if len(top) == 0 {
		return nil
	}

	orden, grupos := agruparPuentes(d, artistas, top)
	filas := make([]filaPuentes, 0, len(grupos))
	for _, nombre := range orden {
		g := grupos[nombre]
		if g.Plays >= 5 {
			continue
		}
		g.Desde = cortar(g.Desde, 4)
		filas = append(filas, *g)
	}
	if len(filas) == 0 {
		return nil
	}
	sort.Slice(filas, func(i, j int) bool {
		if filas[i].Puentes != filas[j].Puentes {
			return filas[i].Puentes > filas[j].Puentes
		}
		if filas[i].Plays != filas[j].Plays {
			return filas[i].Plays < filas[j].Plays
		}
		return filas[i].Artista < filas[j].Artista
	})
	filas = cortar(filas, Limite)

	return tarjeta("puentes", "Puentes",
		fmt.Sprintf("Artistas de tu biblioteca que casi no has tocado, pero "+
			"que Plex emparenta con tus favoritos. %s conecta con %d de tus "+
			"más escuchados y solo lo has puesto %d veces.",
			filas[0].Artista, filas[0].Puentes, filas[0].Plays),
		aDatos(filas))
}

// agruparPuentes reúne, por nombre de similar con ficha en la biblioteca, los
// artistas del top que apuntan a él. Devuelve los nombres en el orden en que
// aparecen en d.Similares y sus grupos.
func agruparPuentes(d *almacen.Datos, artistas map[int64]almacen.Artista, top map[int64]bool) ([]string, map[string]*filaPuentes) {
	// Escuchas de cada nombre de artista con ficha, para el HAVING plays < 5.
	playsPorNombre := map[string]int{}
	existe := map[string]bool{}
	for _, a := range d.Artistas {
		existe[a.Nombre] = true
	}
	for i := range d.Escuchas {
		if id := d.Escuchas[i].ArtistaID; id != nil {
			if a, ok := artistas[*id]; ok {
				playsPorNombre[a.Nombre]++
			}
		}
	}

	orden := make([]string, 0)
	grupos := map[string]*filaPuentes{}
	fuentes := map[string]map[int64]bool{}
	nombres := map[string]map[string]bool{}
	for _, s := range d.Similares {
		if !top[s.ArtistaID] || metricas.EsCajon(s.Similar) || !existe[s.Similar] {
			continue
		}
		g, ok := grupos[s.Similar]
		if !ok {
			g = &filaPuentes{
				Artista: s.Similar,
				Desde:   make([]string, 0, 4),
				Plays:   playsPorNombre[s.Similar],
			}
			grupos[s.Similar] = g
			fuentes[s.Similar] = map[int64]bool{}
			nombres[s.Similar] = map[string]bool{}
			orden = append(orden, s.Similar)
		}
		// Los dos contadores de Python deduplican por cosas distintas
		// (insights.py:184): `puentes` es COUNT(DISTINCT a.item_id), por ficha,
		// y `desde` es GROUP_CONCAT(DISTINCT a.nombre), por nombre. Con dos
		// fichas homónimas entre las 30 más oídas, el puente cuenta dos veces y
		// el nombre sale una.
		if !fuentes[s.Similar][s.ArtistaID] {
			fuentes[s.Similar][s.ArtistaID] = true
			g.Puentes++
		}
		nombre := artistas[s.ArtistaID].Nombre
		if !nombres[s.Similar][nombre] {
			nombres[s.Similar][nombre] = true
			g.Desde = append(g.Desde, nombre)
		}
	}
	return orden, grupos
}

// topArtistas devuelve los item_id de los artistas de verdad más escuchados,
// hasta tope (insights.py:176-178).
func topArtistas(d *almacen.Datos, artistas map[int64]almacen.Artista, tope int) map[int64]bool {
	plays := map[int64]int{}
	for i := range d.Escuchas {
		id := d.Escuchas[i].ArtistaID
		if id == nil {
			continue
		}
		a, ok := artistas[*id]
		if !ok || !metricas.ArtistaReal(a.Nombre) {
			continue
		}
		plays[*id]++
	}
	ids := make([]int64, 0, len(plays))
	for id := range plays {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		if plays[ids[i]] != plays[ids[j]] {
			return plays[ids[i]] > plays[ids[j]]
		}
		return ids[i] < ids[j]
	})
	top := map[int64]bool{}
	for _, id := range cortar(ids, tope) {
		top[id] = true
	}
	return top
}

// --- loved olvidados (insights.py:209-230) ---

type filaLoved struct {
	Titulo  string  `json:"titulo"`
	Artista string  `json:"artista"`
	Rating  float64 `json:"rating"`
	Ultima  int64   `json:"ultima"`
}

// LovedOlvidados son los temas con nota máxima que llevan medio año mudos. De
// f solo usa Hasta.
func (c *Calculadora) LovedOlvidados(d *almacen.Datos, f metricas.Filtro) *Tarjeta {
	ultimas, artistaDeGUID := ultimaEscuchaPorGUID(d)
	porGUID := pistasPorGUID(d)
	albumes, artistas := albumesPorID(d), artistasPorID(d)

	vistos := map[string]bool{}
	filas := make([]filaLoved, 0)
	for _, aj := range d.Ajustes {
		if aj.Tipo != 10 || aj.Rating == nil || *aj.Rating < 9 || vistos[aj.GUID] {
			continue
		}
		ultima, hay := ultimas[aj.GUID]
		if !hay || ultima >= f.Hasta-SEISMeses {
			continue
		}
		for _, p := range porGUID[aj.GUID] {
			artista := artistaDelAlbum(p.AlbumID, albumes, artistas)
			if artista == "" {
				artista = artistaDeGUID[aj.GUID]
			}
			filas = append(filas, filaLoved{
				Titulo:  p.Titulo,
				Artista: artista,
				Rating:  *aj.Rating,
				Ultima:  ultima,
			})
			vistos[aj.GUID] = true
			break
		}
	}
	if len(filas) == 0 {
		return nil
	}
	// El más abandonado primero.
	sort.Slice(filas, func(i, j int) bool {
		if filas[i].Ultima != filas[j].Ultima {
			return filas[i].Ultima < filas[j].Ultima
		}
		return filas[i].Titulo < filas[j].Titulo
	})
	filas = cortar(filas, Limite)

	return tarjeta("loved_olvidados", "Amados y olvidados",
		"Temas a los que les pusiste nota máxima y llevan más de seis meses "+
			"mudos. Empezando por el más abandonado.",
		aDatos(filas))
}

// ultimaEscuchaPorGUID devuelve la escucha más reciente de cada guid y el
// nombre de artista con el que sonó la primera vez.
func ultimaEscuchaPorGUID(d *almacen.Datos) (map[string]int64, map[string]string) {
	ultimas := map[string]int64{}
	artistas := map[string]string{}
	for i := range d.Escuchas {
		e := d.Escuchas[i]
		if anterior, hay := ultimas[e.GUID]; !hay || e.EscuchadoEn > anterior {
			ultimas[e.GUID] = e.EscuchadoEn
		}
		if _, hay := artistas[e.GUID]; !hay {
			artistas[e.GUID] = e.Artista
		}
	}
	return ultimas, artistas
}

// --- candidatos loved (insights.py:234-250) ---

type filaCandidatos struct {
	Titulo  string `json:"titulo"`
	Artista string `json:"artista"`
	Plays   int    `json:"plays"`
}

// CandidatosLoved son los temas que suenan una y otra vez y nunca recibieron
// nota.
func (c *Calculadora) CandidatosLoved(d *almacen.Datos, f metricas.Filtro) *Tarjeta {
	conNota := map[string]bool{}
	for _, aj := range d.Ajustes {
		if aj.Rating != nil {
			conNota[aj.GUID] = true
		}
	}
	porGUID := pistasPorGUID(d)

	orden := make([]string, 0)
	grupos := map[string]*filaCandidatos{}
	for i := range d.Escuchas {
		e := d.Escuchas[i]
		if conNota[e.GUID] || len(porGUID[e.GUID]) == 0 {
			continue
		}
		g, ok := grupos[e.GUID]
		if !ok {
			g = &filaCandidatos{Titulo: e.Titulo, Artista: e.Artista}
			grupos[e.GUID] = g
			orden = append(orden, e.GUID)
		}
		g.Plays += len(porGUID[e.GUID])
	}

	filas := make([]filaCandidatos, 0, len(grupos))
	for _, guid := range orden {
		if grupos[guid].Plays >= 10 {
			filas = append(filas, *grupos[guid])
		}
	}
	if len(filas) == 0 {
		return nil
	}
	sort.Slice(filas, func(i, j int) bool {
		if filas[i].Plays != filas[j].Plays {
			return filas[i].Plays > filas[j].Plays
		}
		return filas[i].Titulo < filas[j].Titulo
	})
	filas = cortar(filas, Limite)

	return tarjeta("candidatos", "Se te ha olvidado decírselo",
		fmt.Sprintf("Los pones una y otra vez pero nunca les diste nota. "+
			"%s — %s lleva %d escuchas sin su estrella.",
			filas[0].Artista, filas[0].Titulo, filas[0].Plays),
		aDatos(filas))
}

// --- quizá sobran (insights.py:254-271) ---

type filaSobran struct {
	Titulo  string `json:"titulo"`
	Artista string `json:"artista"`
	Saltos  int64  `json:"saltos"`
	Plays   int64  `json:"plays"`
}

// QuizaSobran son los temas con más saltos que escuchas completas.
func (c *Calculadora) QuizaSobran(d *almacen.Datos, f metricas.Filtro) *Tarjeta {
	porGUID := pistasPorGUID(d)
	albumes, artistas := albumesPorID(d), artistasPorID(d)

	filas := make([]filaSobran, 0)
	for _, aj := range d.Ajustes {
		if aj.Tipo != 10 || aj.Saltos == nil {
			continue
		}
		var vistoN int64
		if aj.VistoN != nil {
			vistoN = *aj.VistoN
		}
		if *aj.Saltos < 3 || *aj.Saltos <= vistoN {
			continue
		}
		for _, p := range porGUID[aj.GUID] {
			filas = append(filas, filaSobran{
				Titulo:  p.Titulo,
				Artista: artistaDelAlbum(p.AlbumID, albumes, artistas),
				Saltos:  *aj.Saltos,
				Plays:   vistoN,
			})
		}
	}
	if len(filas) == 0 {
		return nil
	}
	sort.Slice(filas, func(i, j int) bool {
		if filas[i].Saltos != filas[j].Saltos {
			return filas[i].Saltos > filas[j].Saltos
		}
		return filas[i].Titulo < filas[j].Titulo
	})
	filas = cortar(filas, Limite)

	return tarjeta("sobran", "Los saltas más que los oyes",
		"Temas con más saltos que escuchas completas. Tu dedo ya ha votado: "+
			"quizá sobran de las listas.",
		aDatos(filas))
}

// --- franjas (insights.py:275-306) ---

type estiloFranja struct {
	Genero string `json:"genero"`
	N      int    `json:"n"`
}

type filaFranja struct {
	Franja  string         `json:"franja"`
	Plays   int            `json:"plays"`
	Estilos []estiloFranja `json:"estilos"`
}

// Franjas dice qué caracteriza tu madrugada, mañana, tarde y noche. Aplica el
// filtro entero.
func (c *Calculadora) Franjas(d *almacen.Datos, f metricas.Filtro) *Tarjeta {
	estilos := etiquetasPorItem(d, 8, "estilo")

	filas := make([]filaFranja, 0, len(metricas.Franjas()))
	for _, franja := range metricas.Franjas() {
		cuenta := map[string]int{}
		total := 0
		for i := range d.Escuchas {
			e := d.Escuchas[i]
			if !pasa(e, f) {
				continue
			}
			h := c.hora(e.EscuchadoEn)
			if h < franja.H0 || h > franja.H1-1 {
				continue
			}
			total++
			if e.ArtistaID == nil {
				continue
			}
			for _, valor := range estilos[*e.ArtistaID] {
				cuenta[valor]++
			}
		}
		filas = append(filas, filaFranja{
			Franja:  franja.Nombre,
			Plays:   total,
			Estilos: cortar(topEstilos(cuenta), 3),
		})
	}

	// La franja fuerte es la de más escuchas; en un empate manda la primera
	// del día, como el max() de Python.
	top := -1
	for i := range filas {
		if filas[i].Plays > 0 && (top < 0 || filas[i].Plays > filas[top].Plays) {
			top = i
		}
	}
	if top < 0 {
		return nil
	}
	detalle := "?"
	if len(filas[top].Estilos) > 0 {
		detalle = filas[top].Estilos[0].Genero
	}

	return tarjeta("franjas", "Tu día, por franjas",
		fmt.Sprintf("Tu franja fuerte es la %s (%d escuchas), y allí manda "+
			"el %s.", filas[top].Franja, filas[top].Plays, detalle),
		aDatos(filas))
}

// topEstilos ordena los estilos contados por frecuencia descendente.
func topEstilos(cuenta map[string]int) []estiloFranja {
	filas := make([]estiloFranja, 0, len(cuenta))
	for _, valor := range clavesOrdenadas(cuenta) {
		filas = append(filas, estiloFranja{Genero: valor, N: cuenta[valor]})
	}
	sort.SliceStable(filas, func(i, j int) bool { return filas[i].N > filas[j].N })
	return filas
}

// --- estacional (insights.py:310-338) ---

type filaHaceUnAnyo struct {
	Artista string `json:"artista"`
	Plays   int    `json:"plays"`
}

type estiloEstacion struct {
	Estilo string `json:"estilo"`
	N      int    `json:"n"`
}

type filaEstacion struct {
	Estacion string           `json:"estacion"`
	Estilos  []estiloEstacion `json:"estilos"`
}

type filaEstacional struct {
	HaceUnAnyo []filaHaceUnAnyo `json:"hace_un_anyo"`
	Estaciones []filaEstacion   `json:"estaciones"`
}

// Estacional es hace un año por estas fechas + verano contra invierno. De f
// solo usa Hasta.
func (c *Calculadora) Estacional(d *almacen.Datos, f metricas.Filtro) *Tarjeta {
	ahora := f.Hasta
	hace1 := artistasDeHaceUnAnyo(d, ahora-UnAnyo-15*86400, ahora-UnAnyo+15*86400)

	estilos := etiquetasPorItem(d, 8, "estilo")
	estaciones := make([]filaEstacion, 0, 2)
	hayEstilos := false
	for _, e := range []struct {
		nombre string
		meses  [3]string
	}{
		{"verano", [3]string{"06", "07", "08"}},
		{"invierno", [3]string{"12", "01", "02"}},
	} {
		filas := c.estilosDeLosMeses(d, estilos, e.meses)
		if len(filas) > 0 {
			hayEstilos = true
		}
		estaciones = append(estaciones, filaEstacion{Estacion: e.nombre, Estilos: filas})
	}

	if len(hace1) == 0 && !hayEstilos {
		return nil
	}
	texto := "Un espejo a doce meses vista"
	if len(hace1) > 0 {
		texto = fmt.Sprintf("Hace un año por estas fechas sonaba %s.", hace1[0].Artista)
	}
	return tarjeta("estacional", "Estaciones", texto,
		[]any{filaEstacional{HaceUnAnyo: hace1, Estaciones: estaciones}})
}

// artistasDeHaceUnAnyo cuenta los artistas reales escuchados en la ventana de
// quince días a cada lado del mismo día del año pasado, ambos extremos dentro
// (el BETWEEN de insights.py:314). Devuelve los cinco más oídos.
func artistasDeHaceUnAnyo(d *almacen.Datos, desde, hasta int64) []filaHaceUnAnyo {
	cuenta := map[string]int{}
	for i := range d.Escuchas {
		e := d.Escuchas[i]
		if e.EscuchadoEn < desde || e.EscuchadoEn > hasta {
			continue
		}
		if !metricas.ArtistaReal(e.Artista) {
			continue
		}
		cuenta[e.Artista]++
	}
	filas := make([]filaHaceUnAnyo, 0, len(cuenta))
	for _, nombre := range clavesOrdenadas(cuenta) {
		filas = append(filas, filaHaceUnAnyo{Artista: nombre, Plays: cuenta[nombre]})
	}
	sort.SliceStable(filas, func(i, j int) bool { return filas[i].Plays > filas[j].Plays })
	return cortar(filas, 5)
}

// estilosDeLosMeses cuenta los estilos de los artistas escuchados en esos tres
// meses, de cualquier año, y devuelve los tres más frecuentes.
func (c *Calculadora) estilosDeLosMeses(d *almacen.Datos, estilos map[int64][]string, meses [3]string) []estiloEstacion {
	cuenta := map[string]int{}
	for i := range d.Escuchas {
		esc := d.Escuchas[i]
		if esc.ArtistaID == nil {
			continue
		}
		mes := c.mesNumero(esc.EscuchadoEn)
		if mes != meses[0] && mes != meses[1] && mes != meses[2] {
			continue
		}
		for _, valor := range estilos[*esc.ArtistaID] {
			cuenta[valor]++
		}
	}
	filas := make([]estiloEstacion, 0, len(cuenta))
	for _, valor := range clavesOrdenadas(cuenta) {
		filas = append(filas, estiloEstacion{Estilo: valor, N: cuenta[valor]})
	}
	sort.SliceStable(filas, func(i, j int) bool { return filas[i].N > filas[j].N })
	return cortar(filas, 3)
}

// --- apertura (insights.py:342-374) ---

type filaApertura struct {
	Mes      string  `json:"mes"`
	Bits     float64 `json:"bits"`
	Artistas int     `json:"artistas"`
	Plays    int     `json:"plays"`
}

// Apertura es la entropía de Shannon sobre artistas, mes a mes: variedad real.
//
// Un mes de un solo artista da 0 bits; repartir escuchas entre muchos sube el
// índice. La tendencia dice si tu oído se abre o se encierra. Aplica el filtro
// entero.
func (c *Calculadora) Apertura(d *almacen.Datos, f metricas.Filtro) *Tarjeta {
	meses := map[string]map[string]int{}
	for i := range d.Escuchas {
		e := d.Escuchas[i]
		if !pasa(e, f) || e.Artista == "" {
			continue
		}
		mes := c.mes(e.EscuchadoEn)
		if meses[mes] == nil {
			meses[mes] = map[string]int{}
		}
		meses[mes][e.Artista]++
	}

	serie := make([]filaApertura, 0, len(meses))
	for _, mes := range clavesOrdenadas(meses) {
		artistas := meses[mes]
		total := 0
		for _, n := range artistas {
			total += n
		}
		// Un mes flojo no dice nada de la variedad: se descarta.
		if total < 10 {
			continue
		}
		h := 0.0
		for _, nombre := range clavesOrdenadas(artistas) {
			parte := float64(artistas[nombre]) / float64(total)
			h -= parte * math.Log2(parte)
		}
		serie = append(serie, filaApertura{
			Mes:      mes,
			Bits:     redondear2(h),
			Artistas: len(artistas),
			Plays:    total,
		})
	}
	if len(serie) < 3 {
		return nil
	}

	media := func(filas []filaApertura) float64 {
		suma := 0.0
		for _, fila := range filas {
			suma += fila.Bits
		}
		return suma / float64(len(filas))
	}
	reciente, antigua := media(serie[len(serie)-3:]), media(serie[:3])
	rumbo := "se mantiene"
	switch {
	case reciente > antigua+0.3:
		rumbo = "se abre"
	case reciente < antigua-0.3:
		rumbo = "se concentra"
	}

	return tarjeta("apertura", "Apertura musical",
		fmt.Sprintf("Tu variedad %s: %.1f bits de entropía ahora frente a "+
			"%.1f al principio. Más bits, más mundos.",
			rumbo, reciente, antigua),
		aDatos(serie))
}

// redondear2 redondea a dos decimales como el round(x, 2) de Python: se
// redondea sobre la representación decimal del valor, no multiplicando por 100.
// Multiplicar primero pierde el sub-ULP y se inventa empates que en el doble
// original no existen: 0.005*100 da exactamente 0.5 y cae al par (0.0),
// mientras que Python ve que 0.005 es un pelo mayor que un medio y sube a 0.01.
// El error de ParseFloat se descarta porque no puede darse: ParseFloat lee todo
// lo que FormatFloat escribe, incluidos «NaN» y «+Inf».
func redondear2(x float64) float64 {
	redondeado, _ := strconv.ParseFloat(strconv.FormatFloat(x, 'f', 2, 64), 64)
	return redondeado
}

// --- one hit (insights.py:383-402) ---

type filaOneHit struct {
	Artista string `json:"artista"`
	Total   int    `json:"total"`
	Maximo  int    `json:"maximo"`
	Titulo  string `json:"titulo"`
}

// OneHit son los artistas de los que un solo tema acapara casi todo.
func (c *Calculadora) OneHit(d *almacen.Datos, f metricas.Filtro) *Tarjeta {
	temas := map[string]map[string]int{}
	for i := range d.Escuchas {
		e := d.Escuchas[i]
		if !metricas.ArtistaReal(e.Artista) {
			continue
		}
		if temas[e.Artista] == nil {
			temas[e.Artista] = map[string]int{}
		}
		temas[e.Artista][e.Titulo]++
	}

	filas := make([]filaOneHit, 0, len(temas))
	for _, artista := range clavesOrdenadas(temas) {
		cuenta := temas[artista]
		fila := filaOneHit{Artista: artista, Total: len(cuenta)}
		for _, titulo := range clavesOrdenadas(cuenta) {
			if cuenta[titulo] > fila.Maximo {
				fila.Maximo, fila.Titulo = cuenta[titulo], titulo
			}
		}
		// total son los temas distintos del artista, como el COUNT(*) sobre
		// la subconsulta agrupada por (artista, título) de insights.py:392.
		if fila.Total < 12 || fila.Maximo*100 < fila.Total*70 {
			continue
		}
		filas = append(filas, fila)
	}
	if len(filas) == 0 {
		return nil
	}
	sort.SliceStable(filas, func(i, j int) bool { return filas[i].Total > filas[j].Total })
	filas = cortar(filas, Limite)

	return tarjeta("one_hit", "Artistas de un solo tema",
		fmt.Sprintf("Para ti, %s ES '%s': un solo tema acapara casi todas "+
			"sus escuchas. Quizá el resto de su obra esconda otro igual.",
			filas[0].Artista, filas[0].Titulo),
		aDatos(filas))
}

// --- fidelidad álbum (insights.py:406-422) ---

type filaFidelidad struct {
	Artista        string `json:"artista"`
	Album          string `json:"album"`
	Plays          int    `json:"plays"`
	TemasDistintos int    `json:"temas_distintos"`
}

// FidelidadAlbum son los discos que suenan enteros y muchas veces.
func (c *Calculadora) FidelidadAlbum(d *almacen.Datos, f metricas.Filtro) *Tarjeta {
	grupos := map[[2]string]*filaFidelidad{}
	distintos := map[[2]string]map[string]bool{}
	for i := range d.Escuchas {
		e := d.Escuchas[i]
		if strings.TrimSpace(e.Album) == "" || metricas.EsCajon(e.Artista) {
			continue
		}
		clave := [2]string{e.Artista, e.Album}
		g, ok := grupos[clave]
		if !ok {
			g = &filaFidelidad{Artista: e.Artista, Album: e.Album}
			grupos[clave] = g
			distintos[clave] = map[string]bool{}
		}
		g.Plays++
		distintos[clave][e.GUID] = true
	}

	filas := make([]filaFidelidad, 0, len(grupos))
	for clave, g := range grupos {
		g.TemasDistintos = len(distintos[clave])
		if g.TemasDistintos >= 6 {
			filas = append(filas, *g)
		}
	}
	if len(filas) == 0 {
		return nil
	}
	sort.Slice(filas, func(i, j int) bool {
		if filas[i].Plays != filas[j].Plays {
			return filas[i].Plays > filas[j].Plays
		}
		if filas[i].Artista != filas[j].Artista {
			return filas[i].Artista < filas[j].Artista
		}
		return filas[i].Album < filas[j].Album
	})
	filas = cortar(filas, Limite)

	return tarjeta("fidelidad", "Discos de cabecera",
		fmt.Sprintf("Los álbumes que escuchas como se escuchaba antes: "+
			"enteros y muchas veces. %s — %s encabeza la lista.",
			filas[0].Artista, filas[0].Album),
		aDatos(filas))
}

// --- sello / país / década (insights.py:426-452) ---

type claveN struct {
	Clave string `json:"clave"`
	N     int    `json:"n"`
}

type filaRaices struct {
	Clase string   `json:"clase"`
	Top   []claveN `json:"top"`
}

// SelloPaisDecada dice de dónde viene lo que suena. Aplica el filtro entero.
func (c *Calculadora) SelloPaisDecada(d *almacen.Datos, f metricas.Filtro) *Tarjeta {
	salida := make([]filaRaices, 0, 2)
	for _, clase := range []string{"sello", "pais"} {
		var cuenta map[string]int
		if clase == "sello" {
			cuenta = cuentaSellos(d, f)
		} else {
			cuenta = cuentaPaises(d, f)
		}
		top := make([]claveN, 0, len(cuenta))
		for _, valor := range clavesOrdenadas(cuenta) {
			top = append(top, claveN{Clave: valor, N: cuenta[valor]})
		}
		sort.SliceStable(top, func(i, j int) bool { return top[i].N > top[j].N })
		if len(top) > 0 {
			salida = append(salida, filaRaices{Clase: clase, Top: cortar(top, 5)})
		}
	}
	if len(salida) == 0 {
		return nil
	}

	frases := make([]string, 0, len(salida))
	for _, s := range salida {
		frases = append(frases, fmt.Sprintf("%s (%s)", s.Top[0].Clave, s.Clase))
	}
	return tarjeta("raices", "Raíces",
		"De dónde viene lo que suena: "+strings.Join(frases, " y ")+".",
		aDatos(salida))
}

// cuentaSellos cuenta las escuchas por sello del álbum de su pista.
func cuentaSellos(d *almacen.Datos, f metricas.Filtro) map[string]int {
	sellos := etiquetasPorItem(d, 9, "sello")
	porGUID := pistasPorGUID(d)
	cuenta := map[string]int{}
	for i := range d.Escuchas {
		e := d.Escuchas[i]
		if !pasa(e, f) {
			continue
		}
		for _, p := range porGUID[e.GUID] {
			if p.AlbumID == nil {
				continue
			}
			for _, valor := range sellos[*p.AlbumID] {
				cuenta[valor]++
			}
		}
	}
	return cuenta
}

// cuentaPaises cuenta las escuchas por país del artista.
func cuentaPaises(d *almacen.Datos, f metricas.Filtro) map[string]int {
	paises := etiquetasPorItem(d, 8, "pais")
	cuenta := map[string]int{}
	for i := range d.Escuchas {
		e := d.Escuchas[i]
		if !pasa(e, f) || e.ArtistaID == nil {
			continue
		}
		for _, valor := range paises[*e.ArtistaID] {
			cuenta[valor]++
		}
	}
	return cuenta
}
