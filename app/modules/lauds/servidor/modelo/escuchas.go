// Las escuchas recién anotadas, aplicadas al índice sin reconstruirlo.
//
// El navegador avisa en cuanto una pista cuenta como escuchada y el servidor la
// apunta en Plex, pero el índice completo de la biblioteca se sirve de una caché
// comprimida que solo se reconstruye cada cierto tiempo. Estas dos operaciones
// puras aplican las escuchas al índice en memoria o podan las que ya son viejas,
// sin tocar red, disco ni reloj. `desde` y `antesDe` separan las escuchas que
// Plex ya trae de las que todavía no. Es la versión Go del parche de notas,
// hermano de notas.go.
package modelo

import "math"

// EscuchaReciente es una escucha anotada desde lauds que el índice en caché
// puede no tener todavía.
type EscuchaReciente struct {
	En int64 // cuándo se anotó, en milisegundos
}

// AplicarEscuchas aplica a pistas las escuchas con En >= desde que sean más
// recientes que su EscuchadaEn, y devuelve cuántas pistas cambiaron de verdad.
// La condición sobre EscuchadaEn la hace IDEMPOTENTE: aplicarla dos veces a la
// misma base no suma dos, y un índice que Plex ya trae con esa escucha
// (lastViewedAt >= En) no se toca. Dos escuchas de la misma pista entre dos
// parches suman una sola; la cuenta exacta llega con la siguiente
// reconstrucción.
func AplicarEscuchas(pistas []Pista, escuchas map[int64]EscuchaReciente, desde int64) int {
	cambiadas := 0
	for i := range pistas {
		p := &pistas[i]
		escucha, ok := escuchas[p.Clave]
		if !ok || escucha.En < desde {
			continue
		}
		segundos := int64(math.Floor(float64(escucha.En) / 1000))
		if p.EscuchadaEn >= segundos {
			continue
		}
		p.Escuchas++
		p.EscuchadaEn = segundos
		cambiadas++
	}
	return cambiadas
}

// PodarEscuchas borra de escuchas las que tienen En < antesDe y devuelve cuántas
// ha borrado.
func PodarEscuchas(escuchas map[int64]EscuchaReciente, antesDe int64) int {
	borradas := 0
	for clave, escucha := range escuchas {
		if escucha.En < antesDe {
			delete(escuchas, clave)
			borradas++
		}
	}
	return borradas
}
