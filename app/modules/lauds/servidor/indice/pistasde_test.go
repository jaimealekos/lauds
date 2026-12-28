// Prueba de PistasDe: devuelve las pistas de "tracks" del índice publicado.
package indice

import (
	"context"
	"testing"
)

// TestPistasDe cubre el criterio 10: con un índice construido contra el Plex
// falso, PistasDe devuelve solo la lista "tracks".
func TestPistasDe(t *testing.T) {
	p := plexFalso(t)
	p.paginas("10",
		pagina(3, pistaJSON(1), pistaJSON(2)),
		pagina(3, pistaJSON(3)))
	p.paginas("9", pagina(0))
	p.paginas("8", pagina(0))
	a, _ := almacenDePrueba(t)

	pistas, err := a.PistasDe(context.Background(), p.servidor, seccionPrueba())
	if err != nil {
		t.Fatalf("PistasDe devolvió error: %v", err)
	}
	if len(pistas) != 3 {
		t.Fatalf("se esperaban 3 pistas, salieron %d", len(pistas))
	}
	if pistas[0].Clave != 1 || pistas[1].Clave != 2 || pistas[2].Clave != 3 {
		t.Errorf("claves inesperadas: %d, %d, %d", pistas[0].Clave, pistas[1].Clave, pistas[2].Clave)
	}
	if pistas[0].Titulo != "p1" {
		t.Errorf("Titulo = %q, se esperaba p1", pistas[0].Titulo)
	}
}
