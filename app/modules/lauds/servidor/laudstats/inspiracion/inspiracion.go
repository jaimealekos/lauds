// Package inspiracion genera las doce tarjetas de «inspiración»: cruces de
// datos que ningún top cuenta por sí solo. Porta starsmusic/app/insights.py
// sobre los datos en memoria de laudstats-almacen; no hay SQL, cada consulta
// es un recorrido de almacen.Datos.
//
// La gracia de tener la BD entera de Plex (y no solo el historial, como
// Last.fm o stats.fm) es que aquí se ve TODO a la vez: lo que suena, lo que
// no suena, las notas de quien escucha, sus saltos y el grafo de artistas
// similares que Plex ya trae. Cada función devuelve una «tarjeta»: tipo,
// título, texto y datos para pintar.
//
// Todas las tarjetas son deterministas y salen de reglas explicables: nada de
// cajas negras. El texto dice siempre POR QUÉ se recomienda algo. Donde el SQL
// de Python dejaba el orden indefinido (empates, GROUP BY con columnas
// sueltas), aquí se desempata siempre por un criterio explícito: un mapa de Go
// se recorre en orden aleatorio y dos ejecuciones tienen que dar lo mismo.
package inspiracion

import (
	"sort"
	"strings"
	"time"

	"lauds/modules/lauds/servidor/laudstats/almacen"
	"lauds/modules/lauds/servidor/laudstats/metricas"
)

// Constantes de insights.py:21-29 y 79.
const (
	SEISMeses = 182 * 86400 // segundos
	UnAnyo    = 365 * 86400
	// Limite es cuántas filas trae cada tarjeta. El panel pinta 24 de entrada
	// y despliega el resto por tandas: la caja scrollea por dentro y la
	// retícula no crece.
	Limite = 120
	// MinPlaysProfundiza son las escuchas mínimas para que un artista merezca
	// la tarjeta «Profundiza».
	MinPlaysProfundiza = 15
)

// Tarjeta es una de las doce. Datos son filas de la tarjeta, con la forma que
// le toca a su Tipo.
type Tarjeta struct {
	Tipo   string `json:"tipo"`
	Titulo string `json:"titulo"`
	Texto  string `json:"texto"`
	Datos  []any  `json:"datos"`
}

// Calculadora calcula en la zona horaria que recibe Nueva. loc no se lee de
// metricas (es privado): detalle e inspiracion reciben la suya. Las tarjetas
// recorren almacen.Datos por su cuenta y no llaman a metricas, así que aquí no
// hay una metricas.Calculadora que guardar.
type Calculadora struct {
	loc *time.Location
}

// Nueva devuelve una calculadora que trabaja en loc.
func Nueva(loc *time.Location) *Calculadora {
	return &Calculadora{loc: loc}
}

// Todas devuelve las tarjetas con datos suficientes, en orden de gracia
// (insights.py:40-42). Las que no tienen datos se omiten. Python envolvía cada
// llamada en un try/except para que una tarjeta rota no tumbase el panel; aquí
// no hay consultas que puedan fallar a mitad, así que no hay tarjetas de error.
func (c *Calculadora) Todas(d *almacen.Datos, f metricas.Filtro) []Tarjeta {
	funciones := []func(*almacen.Datos, metricas.Filtro) *Tarjeta{
		c.Redescubre, c.Profundiza, c.Puentes, c.LovedOlvidados,
		c.CandidatosLoved, c.QuizaSobran, c.Franjas, c.Estacional,
		c.Apertura, c.OneHit, c.FidelidadAlbum, c.SelloPaisDecada,
	}
	tarjetas := make([]Tarjeta, 0, len(funciones))
	for _, fn := range funciones {
		if t := fn(d, f); t != nil {
			tarjetas = append(tarjetas, *t)
		}
	}
	return tarjetas
}

// QuienFirma decide de quién es un disco (insights.py:82-103). Dos fuentes, y
// en este orden:
//
//  1. las ETIQUETAS de sus pistas (albumes.artista_nombre), pero solo si ese
//     nombre ha sonado alguna vez: así un nombre inventado no cuela;
//  2. la JERARQUÍA de Plex (álbum -> artista), si ese artista es de verdad.
//
// El orden no es el intuitivo, y es a propósito. En esta biblioteca el item
// 96751 es un fantasma —sin título, guid local://— del que cuelgan 134 álbumes
// de gente que no tiene nada que ver: Chet Baker, Keith Jarrett, St Germain.
// Como Plex le dejó un title_sort, la jerarquía parece buena y no lo es. Las
// etiquetas de las pistas sí dicen quién toca.
//
// Un recopilatorio no tiene etiqueta única (sus pistas nombran a varios) y se
// queda sin firma: es justo lo que se quiere, un «Various Artists» no es un
// artista al que profundizar. Devuelve "" si ninguna fuente vale.
func QuienFirma(etiqueta, jerarquia string, plays map[string]int) string {
	if etiqueta != "" && !metricas.EsCajon(etiqueta) {
		if _, ok := plays[etiqueta]; ok {
			return etiqueta
		}
	}
	if jerarquia != "" && !metricas.EsCajon(jerarquia) {
		return jerarquia
	}
	return ""
}

// --- ayudantes ---

// tarjeta arma una tarjeta con sus datos, nunca nil (insights.py:32-34).
func tarjeta(tipo, titulo, texto string, datos []any) *Tarjeta {
	if datos == nil {
		datos = make([]any, 0)
	}
	return &Tarjeta{Tipo: tipo, Titulo: titulo, Texto: texto, Datos: datos}
}

// pasa indica si una escucha cumple el filtro común. Repite el ayudante
// privado de metricas (metrics.py:43-53), que no se exporta.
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

// hora devuelve la hora local (0-23) de un instante.
func (c *Calculadora) hora(t int64) int {
	return time.Unix(t, 0).In(c.loc).Hour()
}

// mes devuelve el mes local con año (YYYY-MM) de un instante.
func (c *Calculadora) mes(t int64) string {
	return time.Unix(t, 0).In(c.loc).Format("2006-01")
}

// mesNumero devuelve el mes local con dos cifras (01-12), el %m de Python.
func (c *Calculadora) mesNumero(t int64) string {
	return time.Unix(t, 0).In(c.loc).Format("01")
}

// playsPorArtista cuenta las escuchas de cada nombre de artista no vacío, en
// toda la historia (insights.py:116-118).
func playsPorArtista(d *almacen.Datos) map[string]int {
	plays := map[string]int{}
	for i := range d.Escuchas {
		nombre := d.Escuchas[i].Artista
		if strings.TrimSpace(nombre) == "" {
			continue
		}
		plays[nombre]++
	}
	return plays
}

// artistasPorID indexa las fichas de artista por su item_id.
func artistasPorID(d *almacen.Datos) map[int64]almacen.Artista {
	porID := make(map[int64]almacen.Artista, len(d.Artistas))
	for _, a := range d.Artistas {
		porID[a.ItemID] = a
	}
	return porID
}

// albumesPorID indexa los álbumes por su item_id.
func albumesPorID(d *almacen.Datos) map[int64]almacen.Album {
	porID := make(map[int64]almacen.Album, len(d.Albumes))
	for _, al := range d.Albumes {
		porID[al.ItemID] = al
	}
	return porID
}

// pistasPorGUID agrupa las pistas por guid: es la clave con la que casan las
// escuchas, y Plex puede repetirla.
func pistasPorGUID(d *almacen.Datos) map[string][]almacen.Pista {
	porGUID := map[string][]almacen.Pista{}
	for _, p := range d.Pistas {
		porGUID[p.GUID] = append(porGUID[p.GUID], p)
	}
	return porGUID
}

// etiquetasPorItem devuelve los valores de las etiquetas de un tipo y una
// clase, agrupados por item.
func etiquetasPorItem(d *almacen.Datos, tipo int64, clase string) map[int64][]string {
	porItem := map[int64][]string{}
	for _, t := range d.Etiquetas {
		if t.TipoItem == tipo && t.Clase == clase {
			porItem[t.ItemID] = append(porItem[t.ItemID], t.Valor)
		}
	}
	return porItem
}

// artistaDelAlbum devuelve el nombre del artista al que Plex cuelga un álbum,
// o "" si el álbum no existe o no tiene ficha de artista.
func artistaDelAlbum(albumID *int64, albumes map[int64]almacen.Album, artistas map[int64]almacen.Artista) string {
	if albumID == nil {
		return ""
	}
	al, ok := albumes[*albumID]
	if !ok || al.ArtistaID == nil {
		return ""
	}
	return artistas[*al.ArtistaID].Nombre
}

// cortar recorta una lista de filas al tope de la tarjeta.
func cortar[T any](filas []T, tope int) []T {
	if len(filas) > tope {
		return filas[:tope]
	}
	return filas
}

// aDatos convierte las filas tipadas en el []any de la tarjeta.
func aDatos[T any](filas []T) []any {
	datos := make([]any, len(filas))
	for i := range filas {
		datos[i] = filas[i]
	}
	return datos
}

// clavesOrdenadas devuelve las claves de un mapa en orden, para que la suma en
// coma flotante y los recorridos sean reproducibles.
func clavesOrdenadas[T any](m map[string]T) []string {
	claves := make([]string, 0, len(m))
	for k := range m {
		claves = append(claves, k)
	}
	sort.Strings(claves)
	return claves
}
