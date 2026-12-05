// Funciones y constantes compartidas sobre los nombres de artista y las horas
// del día. Porta las constantes y los ayudantes de starsmusic/app/metrics.py:18-40.
package metricas

import "strings"

// NO_SON_ARTISTA devuelve los nombres que Plex usa como cajón de sastre
// (metrics.py:24-27): no son un artista al que profundizar, ni al que
// parecerse, ni que quepa llamar «sin estrenar». Es una función y no una
// variable global por la convención 14 de servidor-base.
func NO_SON_ARTISTA() []string {
	return []string{
		"various artists", "various", "varios artistas", "va",
		"soundtrack", "original soundtrack", "unknown artist",
		"[unknown artist]",
	}
}

// EsCajon es True si el nombre es un cajón de sastre y no un artista real
// (metrics.py:38-40). Se compara en minúsculas y sin espacios de sobra.
func EsCajon(nombre string) bool {
	limpio := strings.ToLower(strings.TrimSpace(nombre))
	for _, cajon := range NO_SON_ARTISTA() {
		if limpio == cajon {
			return true
		}
	}
	return false
}

// ArtistaReal es True si el nombre no está vacío y no es un cajón de sastre,
// el ES_ARTISTA_REAL de SQL (metrics.py:32-35).
func ArtistaReal(nombre string) bool {
	return strings.TrimSpace(nombre) != "" && !EsCajon(nombre)
}

// Franja es una de las cuatro franjas del día.
type Franja struct {
	Nombre string
	H0, H1 int
}

// Franjas devuelve las cuatro franjas de metrics.py:18-19. Es una función y no
// una variable global: la convención 14 de servidor-base prohíbe las globales
// mutables exportadas.
func Franjas() []Franja {
	return []Franja{
		{"madrugada", 0, 6}, {"mañana", 6, 12},
		{"tarde", 12, 19}, {"noche", 19, 24},
	}
}

// GAP_SESION es el hueco máximo, en segundos, entre escuchas de una sesión
// (metrics.py:21).
const GAP_SESION = 30 * 60
