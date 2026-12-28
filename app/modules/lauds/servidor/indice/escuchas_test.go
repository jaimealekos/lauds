package indice

import (
	"context"
	"testing"

	"lauds/modules/lauds/servidor/modelo"
)

// TestApuntarEscuchaParchea: una escucha anotada desde lauds se aplica a la
// caché sin reconstruir, sube vc y lv y cambia el ETag; repetirla no vuelve a
// sumar porque el parche es idempotente.
func TestApuntarEscuchaParchea(t *testing.T) {
	p := plexFalso(t)
	a, _ := almacenDePrueba(t)
	publicado := construirConPistas(t, a, p, `{"ratingKey":"101","title":"p101"}`)
	peticionesAntes := len(p.peticiones())

	a.ApuntarEscucha(p.servidor, 101, T0)
	a.esperarFondo()

	despues, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
	if err != nil {
		t.Fatalf("Obtener devolvió error: %v", err)
	}
	p101 := pistaDe(t, cargaDe(t, despues.GZ), 101)
	if p101["vc"] != float64(1) || p101["lv"] != float64(T0/1000) {
		t.Errorf("pista 101 = %v, se esperaba vc 1 y lv %d", p101, T0/1000)
	}
	if despues.ETag == publicado.ETag {
		t.Error("el ETag no cambió al parchear la escucha")
	}
	if len(p.peticiones()) != peticionesAntes {
		t.Error("el parche pidió algo a Plex")
	}

	// La misma escucha otra vez no suma: un segundo parche no cambia nada.
	a.ApuntarEscucha(p.servidor, 101, T0)
	a.esperarFondo()
	otra, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
	if err != nil {
		t.Fatalf("Obtener devolvió error: %v", err)
	}
	if otra.ETag != despues.ETag {
		t.Error("el segundo parche volvió a publicar")
	}
	if vc := pistaDe(t, cargaDe(t, otra.GZ), 101)["vc"]; vc != float64(1) {
		t.Errorf("vc tras el segundo parche = %v, se esperaba 1", vc)
	}
}

// TestEscuchaViejaSePoda: una escucha anterior al arranque no se aplica y se
// poda al publicar, como las notas.
func TestEscuchaViejaSePoda(t *testing.T) {
	p := plexFalso(t)
	a, _ := almacenDePrueba(t)
	a.mu.Lock()
	a.escuchasDe("m1")[101] = modelo.EscuchaReciente{En: T0 - 1}
	a.mu.Unlock()

	publicado := construirConPistas(t, a, p, `{"ratingKey":"101","title":"p101"}`)
	if _, hay := pistaDe(t, cargaDe(t, publicado.GZ), 101)["vc"]; hay {
		t.Error("se aplicó una escucha anterior al arranque")
	}
	a.mu.Lock()
	_, existe := a.escuchas["m1"][101]
	a.mu.Unlock()
	if existe {
		t.Error("la escucha vieja no se podó")
	}
}

// TestNotaYEscuchaEnElMismoParche: el parche es uno solo y aplica las dos
// cosas apuntadas.
func TestNotaYEscuchaEnElMismoParche(t *testing.T) {
	p := plexFalso(t)
	a, _ := almacenDePrueba(t)
	construirConPistas(t, a, p, `{"ratingKey":"101","title":"p101"}`)

	a.ApuntarNota(p.servidor, 101, conNota(8))
	a.ApuntarEscucha(p.servidor, 101, T0)
	a.esperarFondo()

	publicado, err := a.Obtener(context.Background(), p.servidor, seccionPrueba(), false)
	if err != nil {
		t.Fatalf("Obtener devolvió error: %v", err)
	}
	p101 := pistaDe(t, cargaDe(t, publicado.GZ), 101)
	if p101["r"] != float64(8) || p101["rt"] != float64(T0/1000) {
		t.Errorf("la nota no se aplicó: %v", p101)
	}
	if p101["vc"] != float64(1) || p101["lv"] != float64(T0/1000) {
		t.Errorf("la escucha no se aplicó: %v", p101)
	}
}
