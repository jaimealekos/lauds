// Descubrimiento de artistas nuevos, cobertura de la biblioteca y ficha de un
// artista. Porta starsmusic/app/metrics.py:312-489.
package metricas

import (
	"sort"
	"strconv"

	"lauds/modules/lauds/servidor/laudstats/almacen"
)

// --- descubrimiento (metrics.py:312-373) ---

// MesNuevos son los estrenos de un mes: artistas y álbumes oídos por primera
// vez en la historia dentro de ese mes.
type MesNuevos struct {
	Mes      string `json:"mes"`
	Artistas int    `json:"artistas"`
	Albumes  int    `json:"albumes"`
}

// Decada es la década de lanzamiento de lo escuchado en el periodo.
type Decada struct {
	Decada string `json:"decada"`
	Plays  int    `json:"plays"`
}

// Llegado es un artista que se estrenó en el periodo y se quedó.
type Llegado struct {
	Artista string `json:"artista"`
	Primera int64  `json:"primera"`
	Plays   int    `json:"plays"`
}

// Descubrimiento resume lo nuevo del periodo.
type Descubrimiento struct {
	PorMes           []MesNuevos `json:"por_mes"`
	PctPlaysDeNuevos float64     `json:"pct_plays_de_nuevos"`
	Decadas          []Decada    `json:"decadas"`
	Descubrimientos  []Llegado   `json:"descubrimientos"`
}

// Descubrimiento calcula los estrenos del periodo (metrics.py:312-373).
func (c *Calculadora) Descubrimiento(d *almacen.Datos, f Filtro) Descubrimiento {
	primerasArt, primerasAlb := c.primeras(d, f)

	// Los meses de estreno son los de las primeras escuchas que caen dentro
	// del rango (metrics.py:323-332).
	porMes := func(primeras map[string]int64) map[string]int {
		meses := map[string]int{}
		for _, primera := range primeras {
			if primera >= f.Desde && primera < f.Hasta {
				meses[c.periodo(primera, "mes")]++
			}
		}
		return meses
	}
	artMes, albMes := porMes(primerasArt), porMes(primerasAlb)

	claves := make([]string, 0, len(artMes)+len(albMes))
	for mes := range artMes {
		claves = append(claves, mes)
	}
	for mes := range albMes {
		if _, repetido := artMes[mes]; !repetido {
			claves = append(claves, mes)
		}
	}
	sort.Strings(claves)
	filasMes := make([]MesNuevos, 0, len(claves))
	for _, mes := range claves {
		filasMes = append(filasMes, MesNuevos{Mes: mes, Artistas: artMes[mes], Albumes: albMes[mes]})
	}

	return Descubrimiento{
		PorMes:           filasMes,
		PctPlaysDeNuevos: c.pctDeNuevos(d, f, primerasArt),
		Decadas:          c.decadas(d, f),
		Descubrimientos:  c.llegados(d, f, primerasArt),
	}
}

// primeras devuelve la primera escucha de cada artista y de cada
// «artista — álbum» en TODA la historia, con la misma cuenta y sección que el
// filtro (metrics.py:314-321).
func (c *Calculadora) primeras(d *almacen.Datos, f Filtro) (map[string]int64, map[string]int64) {
	historia := f
	historia.Desde = 0
	artistas, albumes := map[string]int64{}, map[string]int64{}
	anotar := func(m map[string]int64, clave string, en int64) {
		if previa, visto := m[clave]; !visto || en < previa {
			m[clave] = en
		}
	}
	for i := range d.Escuchas {
		e := d.Escuchas[i]
		if !pasa(e, historia) {
			continue
		}
		if e.Artista != "" {
			anotar(artistas, e.Artista, e.EscuchadoEn)
		}
		if e.Album != "" {
			anotar(albumes, e.Artista+" — "+e.Album, e.EscuchadoEn)
		}
	}
	return artistas, albumes
}

// pctDeNuevos es el porcentaje de escuchas del periodo que son de artistas
// estrenados en él (metrics.py:335-342). Un artista sin primera escucha vale 0,
// como el .get(artista, 0) de Python.
func (c *Calculadora) pctDeNuevos(d *almacen.Datos, f Filtro, primerasArt map[string]int64) float64 {
	plays, deNuevos := 0, 0
	for i := range d.Escuchas {
		e := d.Escuchas[i]
		if !pasa(e, f) {
			continue
		}
		plays++
		if primerasArt[e.Artista] >= f.Desde {
			deNuevos++
		}
	}
	if plays == 0 {
		return 0.0
	}
	return redondear1(100.0 * float64(deNuevos) / float64(plays))
}

// decadas cuenta las escuchas del periodo por década del álbum de su pista
// (metrics.py:345-350). Orden década asc.
func (c *Calculadora) decadas(d *almacen.Datos, f Filtro) []Decada {
	pistas := pistasPorGUID(d)
	albumes := albumesPorID(d)
	conteo := map[string]int{}
	for i := range d.Escuchas {
		e := d.Escuchas[i]
		if !pasa(e, f) {
			continue
		}
		for _, pista := range pistas[e.GUID] {
			if pista.AlbumID == nil {
				continue
			}
			album, hay := albumes[*pista.AlbumID]
			if !hay || album.Anyo == nil {
				continue
			}
			conteo[strconv.FormatInt(*album.Anyo/10*10, 10)+"s"]++
		}
	}
	filas := make([]Decada, 0, len(conteo))
	for decada, plays := range conteo {
		filas = append(filas, Decada{Decada: decada, Plays: plays})
	}
	sort.Slice(filas, func(i, j int) bool { return filas[i].Decada < filas[j].Decada })
	return filas
}

// llegados son los artistas estrenados en el periodo con 5 escuchas o más
// desde esa primera, contadas sobre toda la historia (metrics.py:353-364).
func (c *Calculadora) llegados(d *almacen.Datos, f Filtro, primerasArt map[string]int64) []Llegado {
	filas := make([]Llegado, 0, len(primerasArt))
	for artista, primera := range primerasArt {
		if primera < f.Desde || primera >= f.Hasta {
			continue
		}
		n := 0
		for i := range d.Escuchas {
			if d.Escuchas[i].Artista == artista && d.Escuchas[i].EscuchadoEn >= primera {
				n++
			}
		}
		if n >= 5 {
			filas = append(filas, Llegado{Artista: artista, Primera: primera, Plays: n})
		}
	}
	sort.Slice(filas, func(i, j int) bool {
		if filas[i].Plays != filas[j].Plays {
			return filas[i].Plays > filas[j].Plays
		}
		if filas[i].Primera != filas[j].Primera {
			return filas[i].Primera < filas[j].Primera
		}
		return filas[i].Artista < filas[j].Artista
	})
	if len(filas) > 15 {
		filas = filas[:15]
	}
	return filas
}

// --- biblioteca (metrics.py:377-443) ---

// CoberturaPistas es la cobertura de pistas; la clave es «oidas»
// (metrics.py:436).
type CoberturaPistas struct {
	Oidas int `json:"oidas"`
	Total int `json:"total"`
}

// CoberturaOidos es la cobertura de álbumes y artistas; la clave es «oidos»
// (metrics.py:437-438).
type CoberturaOidos struct {
	Oidos int `json:"oidos"`
	Total int `json:"total"`
}

// CoberturaBiblioteca es cuánto de la biblioteca ha sonado alguna vez.
type CoberturaBiblioteca struct {
	Pistas   CoberturaPistas `json:"pistas"`
	Albumes  CoberturaOidos  `json:"albumes"`
	Artistas CoberturaOidos  `json:"artistas"`
}

// ArtistaFrio es un artista con material en la biblioteca y ni una escucha.
type ArtistaFrio struct {
	Artista string `json:"artista"`
	Pistas  int    `json:"pistas"`
}

// Loved es una pista con nota alta.
type Loved struct {
	Titulo  string  `json:"titulo"`
	Album   string  `json:"album"`
	Artista string  `json:"artista"`
	Rating  float64 `json:"rating"`
	Plays   int     `json:"plays"`
	Ultima  *int64  `json:"ultima"`
}

// Saltada es una pista que se salta a menudo.
type Saltada struct {
	Titulo  string `json:"titulo"`
	Artista string `json:"artista"`
	Saltos  int64  `json:"saltos"`
	Plays   int64  `json:"plays"`
}

// Biblioteca es el estado del catálogo frente a lo escuchado.
type Biblioteca struct {
	Totales       map[string]int      `json:"totales"`
	Cobertura     CoberturaBiblioteca `json:"cobertura"`
	ArtistasFrios []ArtistaFrio       `json:"artistas_frios"`
	Loved         []Loved             `json:"loved"`
	Saltadas      []Saltada           `json:"saltadas"`
}

// Biblioteca calcula totales, cobertura y listas del catálogo. Los totales
// filtran por sección; la cobertura es sobre toda la historia
// (metrics.py:377-443).
func (c *Calculadora) Biblioteca(d *almacen.Datos, f Filtro) Biblioteca {
	deLaSeccion := func(seccion int64) bool { return f.Seccion == nil || seccion == *f.Seccion }
	totales := map[string]int{"pistas": 0, "albumes": 0, "artistas": 0}
	for _, pista := range d.Pistas {
		if deLaSeccion(pista.Seccion) {
			totales["pistas"]++
		}
	}
	for _, album := range d.Albumes {
		if deLaSeccion(album.Seccion) {
			totales["albumes"]++
		}
	}
	for _, artista := range d.Artistas {
		if deLaSeccion(artista.Seccion) {
			totales["artistas"]++
		}
	}

	guids, artistasID, nombres := loEscuchado(d)
	oidas, albumesOidos := map[string]bool{}, map[int64]bool{}
	for _, pista := range d.Pistas {
		if !guids[pista.GUID] {
			continue
		}
		oidas[pista.GUID] = true
		if pista.AlbumID != nil {
			albumesOidos[*pista.AlbumID] = true
		}
	}
	artistasOidos := 0
	for _, artista := range d.Artistas {
		if artistasID[artista.ItemID] {
			artistasOidos++
		}
	}

	return Biblioteca{
		Totales: totales,
		Cobertura: CoberturaBiblioteca{
			Pistas:   CoberturaPistas{Oidas: len(oidas), Total: totales["pistas"]},
			Albumes:  CoberturaOidos{Oidos: len(albumesOidos), Total: totales["albumes"]},
			Artistas: CoberturaOidos{Oidos: artistasOidos, Total: totales["artistas"]},
		},
		ArtistasFrios: artistasFrios(d, artistasID, nombres),
		Loved:         loved(d),
		Saltadas:      saltadas(d),
	}
}

// loEscuchado devuelve los guids, los artista_id y los nombres de artista que
// aparecen en las escuchas de toda la historia (metrics.py:384-393).
func loEscuchado(d *almacen.Datos) (map[string]bool, map[int64]bool, map[string]bool) {
	guids, artistasID, nombres := map[string]bool{}, map[int64]bool{}, map[string]bool{}
	for i := range d.Escuchas {
		e := d.Escuchas[i]
		guids[e.GUID] = true
		nombres[e.Artista] = true
		if e.ArtistaID != nil {
			artistasID[*e.ArtistaID] = true
		}
	}
	return guids, artistasID, nombres
}

// artistasFrios son los artistas reales con pistas en la biblioteca de los que
// no hay ni una escucha, ni por id ni por nombre (metrics.py:396-406). Orden
// (-pistas, artista asc), tope 15.
func artistasFrios(d *almacen.Datos, artistasID map[int64]bool, nombres map[string]bool) []ArtistaFrio {
	pistasDeAlbum := map[int64][]int64{}
	for _, pista := range d.Pistas {
		if pista.AlbumID != nil {
			pistasDeAlbum[*pista.AlbumID] = append(pistasDeAlbum[*pista.AlbumID], pista.ItemID)
		}
	}
	albumesDeArtista := map[int64][]int64{}
	for _, album := range d.Albumes {
		if album.ArtistaID != nil {
			albumesDeArtista[*album.ArtistaID] = append(albumesDeArtista[*album.ArtistaID], album.ItemID)
		}
	}

	// El GROUP BY es por nombre: dos filas de artista con el mismo nombre
	// suman sus pistas en una sola.
	porNombre := map[string]map[int64]bool{}
	for _, artista := range d.Artistas {
		if !ArtistaReal(artista.Nombre) || artistasID[artista.ItemID] || nombres[artista.Nombre] {
			continue
		}
		for _, albumID := range albumesDeArtista[artista.ItemID] {
			for _, pistaID := range pistasDeAlbum[albumID] {
				if porNombre[artista.Nombre] == nil {
					porNombre[artista.Nombre] = map[int64]bool{}
				}
				porNombre[artista.Nombre][pistaID] = true
			}
		}
	}

	filas := make([]ArtistaFrio, 0, len(porNombre))
	for nombre, pistas := range porNombre {
		filas = append(filas, ArtistaFrio{Artista: nombre, Pistas: len(pistas)})
	}
	sort.Slice(filas, func(i, j int) bool {
		if filas[i].Pistas != filas[j].Pistas {
			return filas[i].Pistas > filas[j].Pistas
		}
		return filas[i].Artista < filas[j].Artista
	})
	if len(filas) > 15 {
		filas = filas[:15]
	}
	return filas
}

// loved son las pistas con ajuste de tipo 10 y nota 9 o más
// (metrics.py:409-420). Orden (-plays, titulo asc), tope 100.
func loved(d *almacen.Datos) []Loved {
	pistas := pistasPorGUID(d)
	albumes, artistas := albumesPorID(d), artistasPorID(d)
	plays, ultimas := playsPorGUID(d)
	filas := make([]Loved, 0)
	for _, ajuste := range d.Ajustes {
		if ajuste.Tipo != 10 || ajuste.Rating == nil || *ajuste.Rating < 9 {
			continue
		}
		for _, pista := range pistas[ajuste.GUID] {
			album, artista := albumYArtistaDe(pista, albumes, artistas)
			var ultima *int64
			if en, hay := ultimas[pista.GUID]; hay {
				copia := en
				ultima = &copia
			}
			filas = append(filas, Loved{
				Titulo:  pista.Titulo,
				Album:   album,
				Artista: artista,
				Rating:  *ajuste.Rating,
				Plays:   plays[pista.GUID],
				Ultima:  ultima,
			})
		}
	}
	sort.Slice(filas, func(i, j int) bool {
		if filas[i].Plays != filas[j].Plays {
			return filas[i].Plays > filas[j].Plays
		}
		return filas[i].Titulo < filas[j].Titulo
	})
	if len(filas) > 100 {
		filas = filas[:100]
	}
	return filas
}

// saltadas son las pistas con ajuste de tipo 10 y algún salto
// (metrics.py:423-431). Orden (-saltos, titulo asc), tope 15.
func saltadas(d *almacen.Datos) []Saltada {
	pistas := pistasPorGUID(d)
	albumes, artistas := albumesPorID(d), artistasPorID(d)
	filas := make([]Saltada, 0)
	for _, ajuste := range d.Ajustes {
		if ajuste.Tipo != 10 || ajuste.Saltos == nil || *ajuste.Saltos <= 0 {
			continue
		}
		var vistos int64
		if ajuste.VistoN != nil {
			vistos = *ajuste.VistoN
		}
		for _, pista := range pistas[ajuste.GUID] {
			_, artista := albumYArtistaDe(pista, albumes, artistas)
			filas = append(filas, Saltada{
				Titulo:  pista.Titulo,
				Artista: artista,
				Saltos:  *ajuste.Saltos,
				Plays:   vistos,
			})
		}
	}
	sort.Slice(filas, func(i, j int) bool {
		if filas[i].Saltos != filas[j].Saltos {
			return filas[i].Saltos > filas[j].Saltos
		}
		return filas[i].Titulo < filas[j].Titulo
	})
	if len(filas) > 15 {
		filas = filas[:15]
	}
	return filas
}

// --- ficha de artista (metrics.py:447-489) ---

// MesArtista son las escuchas de un artista en un mes.
type MesArtista struct {
	Mes   string `json:"mes"`
	Plays int    `json:"plays"`
}

// TemaArtista es un tema del artista con sus escuchas.
type TemaArtista struct {
	Titulo string `json:"titulo"`
	Album  string `json:"album"`
	Plays  int    `json:"plays"`
}

// AlbumArtista es un álbum del artista en la biblioteca y cuánto se ha oído.
type AlbumArtista struct {
	Titulo string `json:"titulo"`
	Anyo   *int64 `json:"anyo"`
	Pistas int    `json:"pistas"`
	Oidas  int    `json:"oidas"`
}

// ArtistaDetalle es la ficha completa de un artista.
type ArtistaDetalle struct {
	Nombre    string         `json:"nombre"`
	Plays     int            `json:"plays"`
	Horas     float64        `json:"horas"`
	Primera   int64          `json:"primera"`
	Ultima    int64          `json:"ultima"`
	PorMes    []MesArtista   `json:"por_mes"`
	Temas     []TemaArtista  `json:"temas"`
	Albumes   []AlbumArtista `json:"albumes"`
	Similares []string       `json:"similares"`
	Generos   []string       `json:"generos"`
}

// Artista es la ficha de un artista sobre TODA la historia, sin filtro de
// periodo; nil si ese nombre no suena (metrics.py:447-489).
func (c *Calculadora) Artista(d *almacen.Datos, nombre string) *ArtistaDetalle {
	var plays int
	var sumaMS, primera, ultima int64
	meses := map[string]int{}
	temas := map[[2]string]int{}
	for i := range d.Escuchas {
		e := d.Escuchas[i]
		if e.Artista != nombre {
			continue
		}
		if plays == 0 {
			primera, ultima = e.EscuchadoEn, e.EscuchadoEn
		}
		plays++
		if e.EscuchadoEn < primera {
			primera = e.EscuchadoEn
		}
		if e.EscuchadoEn > ultima {
			ultima = e.EscuchadoEn
		}
		if e.DuracionMS != nil {
			sumaMS += *e.DuracionMS
		}
		meses[c.periodo(e.EscuchadoEn, "mes")]++
		temas[[2]string{e.Titulo, e.Album}]++
	}
	if plays == 0 {
		return nil
	}

	filasMes := make([]MesArtista, 0, len(meses))
	for mes, n := range meses {
		filasMes = append(filasMes, MesArtista{Mes: mes, Plays: n})
	}
	sort.Slice(filasMes, func(i, j int) bool { return filasMes[i].Mes < filasMes[j].Mes })

	filasTema := make([]TemaArtista, 0, len(temas))
	for clave, n := range temas {
		filasTema = append(filasTema, TemaArtista{Titulo: clave[0], Album: clave[1], Plays: n})
	}
	sort.Slice(filasTema, func(i, j int) bool {
		if filasTema[i].Plays != filasTema[j].Plays {
			return filasTema[i].Plays > filasTema[j].Plays
		}
		if filasTema[i].Titulo != filasTema[j].Titulo {
			return filasTema[i].Titulo < filasTema[j].Titulo
		}
		return filasTema[i].Album < filasTema[j].Album
	})
	if len(filasTema) > 12 {
		filasTema = filasTema[:12]
	}

	return &ArtistaDetalle{
		Nombre:    nombre,
		Plays:     plays,
		Horas:     redondear1(float64(sumaMS) / 3600000.0),
		Primera:   primera,
		Ultima:    ultima,
		PorMes:    filasMes,
		Temas:     filasTema,
		Albumes:   albumesDelArtista(d, nombre),
		Similares: similaresDe(d, nombre),
		Generos:   generosDe(d, nombre),
	}
}

// albumesDelArtista son los álbumes del artista en la biblioteca, con sus
// pistas y cuántas han sonado (metrics.py:464-473). Orden por año, los sin año
// primero, y el título desempata.
func albumesDelArtista(d *almacen.Datos, nombre string) []AlbumArtista {
	guids, _, _ := loEscuchado(d)
	pistasDeAlbum := map[int64][]almacen.Pista{}
	for _, pista := range d.Pistas {
		if pista.AlbumID != nil {
			pistasDeAlbum[*pista.AlbumID] = append(pistasDeAlbum[*pista.AlbumID], pista)
		}
	}
	suyos := map[int64]bool{}
	for _, artista := range d.Artistas {
		if artista.Nombre != nombre {
			continue
		}
		for _, album := range d.Albumes {
			if album.ArtistaID != nil && *album.ArtistaID == artista.ItemID {
				suyos[album.ItemID] = true
			}
		}
	}

	filas := make([]AlbumArtista, 0, len(suyos))
	for _, album := range d.Albumes {
		if !suyos[album.ItemID] {
			continue
		}
		pistas := map[int64]bool{}
		oidas := map[string]bool{}
		for _, pista := range pistasDeAlbum[album.ItemID] {
			pistas[pista.ItemID] = true
			if guids[pista.GUID] {
				oidas[pista.GUID] = true
			}
		}
		if len(pistas) == 0 {
			continue // el JOIN con pistas exige al menos una
		}
		filas = append(filas, AlbumArtista{
			Titulo: album.Titulo, Anyo: album.Anyo,
			Pistas: len(pistas), Oidas: len(oidas),
		})
	}
	sort.Slice(filas, func(i, j int) bool {
		a, b := filas[i].Anyo, filas[j].Anyo
		if (a == nil) != (b == nil) {
			return a == nil
		}
		if a != nil && *a != *b {
			return *a < *b
		}
		return filas[i].Titulo < filas[j].Titulo
	})
	return filas
}

// similaresDe son los artistas parecidos según Plex, sin repetir y en el orden
// del almacén, tope 20 (metrics.py:474-477).
func similaresDe(d *almacen.Datos, nombre string) []string {
	ids := idsDeArtista(d, nombre)
	vistos := map[string]bool{}
	salida := make([]string, 0)
	for _, similar := range d.Similares {
		if !ids[similar.ArtistaID] || vistos[similar.Similar] {
			continue
		}
		vistos[similar.Similar] = true
		salida = append(salida, similar.Similar)
		if len(salida) == 20 {
			break
		}
	}
	return salida
}

// generosDe son los géneros y estilos del artista, sin repetir y en el orden
// del almacén, tope 8 (metrics.py:478-482).
func generosDe(d *almacen.Datos, nombre string) []string {
	ids := idsDeArtista(d, nombre)
	vistos := map[string]bool{}
	salida := make([]string, 0)
	for _, etiqueta := range d.Etiquetas {
		if etiqueta.TipoItem != 8 || !ids[etiqueta.ItemID] {
			continue
		}
		if etiqueta.Clase != "genero" && etiqueta.Clase != "estilo" {
			continue
		}
		if vistos[etiqueta.Valor] {
			continue
		}
		vistos[etiqueta.Valor] = true
		salida = append(salida, etiqueta.Valor)
		if len(salida) == 8 {
			break
		}
	}
	return salida
}

// --- ayudantes compartidos ---

// idsDeArtista son los item_id del catálogo que llevan ese nombre.
func idsDeArtista(d *almacen.Datos, nombre string) map[int64]bool {
	ids := map[int64]bool{}
	for _, artista := range d.Artistas {
		if artista.Nombre == nombre {
			ids[artista.ItemID] = true
		}
	}
	return ids
}

// pistasPorGUID indexa las pistas del catálogo por su guid.
func pistasPorGUID(d *almacen.Datos) map[string][]almacen.Pista {
	porGUID := map[string][]almacen.Pista{}
	for _, pista := range d.Pistas {
		porGUID[pista.GUID] = append(porGUID[pista.GUID], pista)
	}
	return porGUID
}

// albumesPorID indexa los álbumes del catálogo por su item_id.
func albumesPorID(d *almacen.Datos) map[int64]almacen.Album {
	porID := map[int64]almacen.Album{}
	for _, album := range d.Albumes {
		porID[album.ItemID] = album
	}
	return porID
}

// playsPorGUID cuenta las escuchas de cada guid y guarda la más reciente.
func playsPorGUID(d *almacen.Datos) (map[string]int, map[string]int64) {
	plays, ultimas := map[string]int{}, map[string]int64{}
	for i := range d.Escuchas {
		e := d.Escuchas[i]
		plays[e.GUID]++
		if en, hay := ultimas[e.GUID]; !hay || e.EscuchadoEn > en {
			ultimas[e.GUID] = e.EscuchadoEn
		}
	}
	return plays, ultimas
}

// artistasPorID indexa los artistas del catálogo por su item_id.
func artistasPorID(d *almacen.Datos) map[int64]almacen.Artista {
	porID := map[int64]almacen.Artista{}
	for _, artista := range d.Artistas {
		porID[artista.ItemID] = artista
	}
	return porID
}

// albumYArtistaDe resuelve el título del álbum de una pista y el nombre de su
// artista; cadena vacía si el catálogo no los tiene (metrics.py:417-418).
func albumYArtistaDe(pista almacen.Pista, albumes map[int64]almacen.Album, artistas map[int64]almacen.Artista) (string, string) {
	if pista.AlbumID == nil {
		return "", ""
	}
	album, hay := albumes[*pista.AlbumID]
	if !hay {
		return "", ""
	}
	if album.ArtistaID == nil {
		return album.Titulo, ""
	}
	artista, hayArtista := artistas[*album.ArtistaID]
	if !hayArtista {
		return album.Titulo, ""
	}
	return album.Titulo, artista.Nombre
}
