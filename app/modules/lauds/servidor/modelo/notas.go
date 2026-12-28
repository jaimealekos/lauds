// Las notas recién puestas, aplicadas al índice sin reconstruirlo.
//
// Poner una estrella en lauds lanza un PUT a Plex que sí se guarda, pero el
// índice completo de la biblioteca se sirve de una caché comprimida que solo se
// reconstruye cada cierto tiempo. Estas dos operaciones puras aplican las notas
// al índice en memoria o podan las que ya son viejas, sin tocar red, disco ni
// reloj. `desde` y `antesDe` separan las notas que Plex ya trae de las que
// todavía no. Es la versión Go de server/notas.js.
package modelo

import "math"

// NotaReciente es una nota puesta desde lauds que el índice en caché puede no
// tener todavía.
type NotaReciente struct {
	Nota *float64 `json:"r"`  // de 0 a 10; nil quita la nota
	En   int64    `json:"at"` // cuándo se puso, en milisegundos
}

// AplicarNotas aplica a pistas las notas con En >= desde y devuelve cuántas
// pistas cambiaron de verdad.
func AplicarNotas(pistas []Pista, notas map[int64]NotaReciente, desde int64) int {
	cambiadas := 0
	for i := range pistas {
		p := &pistas[i]
		nota, ok := notas[p.Clave]
		if !ok || nota.En < desde {
			continue
		}
		antesNota := p.Nota
		antesNotaEn := p.NotaEn
		if nota.Nota == nil {
			// Quitar la nota no toca la fecha de la última valoración.
			p.Nota = nil
		} else {
			valor := *nota.Nota // variable nueva: ni el mapa ni otra pista
			p.Nota = &valor
			p.NotaEn = int64(math.Floor(float64(nota.En) / 1000))
		}
		if cambiaNota(antesNota, p.Nota) || antesNotaEn != p.NotaEn {
			cambiadas++
		}
	}
	return cambiadas
}

// cambiaNota dice si la nota pasó de nil a un valor, al revés, o a un valor
// distinto.
func cambiaNota(antes, despues *float64) bool {
	if (antes == nil) != (despues == nil) {
		return true
	}
	if antes == nil {
		return false
	}
	return *antes != *despues
}

// PodarNotas borra de notas las que tienen En < antesDe y devuelve cuántas ha
// borrado.
func PodarNotas(notas map[int64]NotaReciente, antesDe int64) int {
	borradas := 0
	for clave, nota := range notas {
		if nota.En < antesDe {
			delete(notas, clave)
			borradas++
		}
	}
	return borradas
}
