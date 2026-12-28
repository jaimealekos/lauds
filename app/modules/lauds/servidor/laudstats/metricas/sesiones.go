// Sesiones de escucha: agrupa las escuchas del periodo por huecos de tiempo y
// resume cada tramo. Porta starsmusic/app/metrics.py:253-308.
package metricas

import (
	"sort"

	"lauds/modules/lauds/servidor/laudstats/almacen"
)

// Maraton es una sesión de escucha con su resumen.
type Maraton struct {
	Inicio     int64   `json:"inicio"`
	Temas      int     `json:"temas"`
	Minutos    float64 `json:"minutos"`
	Album      bool    `json:"album"`
	ArtistaTop string  `json:"artista_top"`
}

// ResumenSesiones es el resumen de las sesiones del periodo.
type ResumenSesiones struct {
	N                int       `json:"n"`
	TemasMediana     int       `json:"temas_mediana"`
	MinutosMediana   float64   `json:"minutos_mediana"`
	PctAlbumCompleto float64   `json:"pct_album_completo"`
	Maratones        []Maraton `json:"maratones"`
}

// Sesiones devuelve map[string]any{"n":0} cuando no hay ninguna (metrics.py:273),
// y un *ResumenSesiones si las hay.
func (c *Calculadora) Sesiones(d *almacen.Datos, f Filtro) any {
	sesiones := c.sesionesCrudas(d, f)
	if len(sesiones) == 0 {
		return map[string]any{"n": 0}
	}

	stats := make([]Maraton, 0, len(sesiones))
	albumesCompletos := 0
	for _, s := range sesiones {
		var ms int64
		for _, e := range s {
			if e.DuracionMS != nil {
				ms += *e.DuracionMS
			}
		}
		esAlbum := albumDelTiron(s)
		if esAlbum {
			albumesCompletos++
		}
		stats = append(stats, Maraton{
			Inicio:  s[0].EscuchadoEn,
			Temas:   len(s),
			Minutos: redondear1(float64(ms) / 60000.0),
			Album:   esAlbum,
		})
	}

	// Las 8 de más minutos. El orden es estable, así que los empates conservan
	// el orden cronológico, como el sort() de Python (metrics.py:290).
	sort.SliceStable(stats, func(i, j int) bool { return stats[i].Minutos > stats[j].Minutos })
	n := len(stats)
	maratones := stats
	if len(maratones) > 8 {
		maratones = maratones[:8]
	}
	for i := range maratones {
		maratones[i].ArtistaTop = artistaTop(sesionDe(sesiones, maratones[i].Inicio))
	}

	temas := make([]int, 0, n)
	minutos := make([]float64, 0, n)
	for _, s := range stats {
		temas = append(temas, s.Temas)
		minutos = append(minutos, s.Minutos)
	}
	sort.Ints(temas)
	sort.Float64s(minutos)

	return &ResumenSesiones{
		N:                n,
		TemasMediana:     temas[n/2],
		MinutosMediana:   minutos[n/2],
		PctAlbumCompleto: redondear1(100.0 * float64(albumesCompletos) / float64(n)),
		Maratones:        maratones,
	}
}

// sesionesCrudas parte las escuchas del periodo al pasar de GAP_SESION
// (metrics.py:253-267).
func (c *Calculadora) sesionesCrudas(d *almacen.Datos, f Filtro) [][]almacen.Escucha {
	filas := make([]almacen.Escucha, 0, len(d.Escuchas))
	for i := range d.Escuchas {
		if pasa(d.Escuchas[i], f) {
			filas = append(filas, d.Escuchas[i])
		}
	}
	// La consulta iba ORDER BY escuchado_en; entre empates se conserva el orden
	// de entrada para que el recorte sea reproducible.
	sort.SliceStable(filas, func(i, j int) bool { return filas[i].EscuchadoEn < filas[j].EscuchadoEn })

	sesiones := make([][]almacen.Escucha, 0)
	var actual []almacen.Escucha
	for _, e := range filas {
		if len(actual) > 0 && e.EscuchadoEn-actual[len(actual)-1].EscuchadoEn > GAP_SESION {
			sesiones = append(sesiones, actual)
			actual = nil
		}
		actual = append(actual, e)
	}
	if len(actual) > 0 {
		sesiones = append(sesiones, actual)
	}
	return sesiones
}

// albumDelTiron es true con 5 o más pistas seguidas del mismo álbum y artista
// con índice no decreciente (metrics.py:278-286).
func albumDelTiron(s []almacen.Escucha) bool {
	seguidas, mejor := 1, 1
	for i := 1; i < len(s); i++ {
		mismo := s[i].Album == s[i-1].Album && s[i].Artista == s[i-1].Artista
		orden := indiceEscucha(s[i]) >= indiceEscucha(s[i-1])
		if mismo && orden {
			seguidas++
		} else {
			seguidas = 1
		}
		if seguidas > mejor {
			mejor = seguidas
		}
	}
	return mejor >= 5
}

// sesionDe devuelve la sesión que arranca en ese instante.
func sesionDe(sesiones [][]almacen.Escucha, inicio int64) []almacen.Escucha {
	for _, s := range sesiones {
		if len(s) > 0 && s[0].EscuchadoEn == inicio {
			return s
		}
	}
	return nil
}

// artistaTop es el artista más repetido de la sesión; con empate, el primero
// en aparecer, como el max(key=…) de Python sobre un dict ordenado.
func artistaTop(s []almacen.Escucha) string {
	conteo := map[string]int{}
	orden := make([]string, 0)
	for _, e := range s {
		if _, visto := conteo[e.Artista]; !visto {
			orden = append(orden, e.Artista)
		}
		conteo[e.Artista]++
	}
	mejor, maximo := "", 0
	for _, artista := range orden {
		if conteo[artista] > maximo {
			mejor, maximo = artista, conteo[artista]
		}
	}
	return mejor
}

// indiceEscucha es el índice de la pista; nil cuenta como 0 (metrics.py:283).
func indiceEscucha(e almacen.Escucha) int64 {
	if e.Indice == nil {
		return 0
	}
	return *e.Indice
}
