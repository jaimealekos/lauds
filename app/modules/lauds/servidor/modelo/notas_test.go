package modelo

import "testing"

func TestAplicarNotas(t *testing.T) {
	ocho := 8.0
	pistas := []Pista{{Clave: 5}, {Clave: 5}, {Clave: 6}}
	notas := map[int64]NotaReciente{5: {Nota: &ocho, En: 1600000000999}}

	if cambiadas := AplicarNotas(pistas, notas, 0); cambiadas != 2 {
		t.Errorf("AplicarNotas = %d, se esperaba 2", cambiadas)
	}
	for i := 0; i < 2; i++ {
		if pistas[i].Nota == nil || *pistas[i].Nota != 8 {
			t.Errorf("pistas[%d].Nota = %v, se esperaba 8", i, pistas[i].Nota)
		}
		if pistas[i].NotaEn != 1600000000 {
			t.Errorf("pistas[%d].NotaEn = %d, se esperaba 1600000000", i, pistas[i].NotaEn)
		}
	}
	if pistas[2].Nota != nil {
		t.Errorf("pistas[2].Nota = %v, se esperaba nil", pistas[2].Nota)
	}

	// Cambiar el valor del mapa no toca las pistas ya aplicadas, y cada una
	// tiene su propio puntero.
	ocho = 3
	if *pistas[0].Nota != 8 {
		t.Errorf("pistas[0].Nota cambió al cambiar el mapa: %v", *pistas[0].Nota)
	}
	if pistas[0].Nota == pistas[1].Nota {
		t.Error("las dos primeras pistas comparten puntero de nota")
	}
}

func TestAplicarNotasQuitarYDesde(t *testing.T) {
	siete := 7.0
	var marcar *float64 // nil quita la nota
	pistas := []Pista{
		{Clave: 1, Nota: &siete, NotaEn: 5},
		{Clave: 1},
	}
	notas := map[int64]NotaReciente{
		1: {Nota: marcar, En: 2000},
	}
	if cambiadas := AplicarNotas(pistas, notas, 0); cambiadas != 1 {
		t.Errorf("AplicarNotas (quitar) = %d, se esperaba 1", cambiadas)
	}
	if pistas[0].Nota != nil {
		t.Errorf("pistas[0].Nota = %v, se esperaba nil", pistas[0].Nota)
	}
	if pistas[0].NotaEn != 5 {
		t.Errorf("pistas[0].NotaEn = %d, se esperaba 5 (no se toca al quitar)", pistas[0].NotaEn)
	}
	if pistas[1].Nota != nil || pistas[1].NotaEn != 0 {
		t.Errorf("pistas[1] cambió sin nota previa: Nota=%v NotaEn=%d", pistas[1].Nota, pistas[1].NotaEn)
	}

	// Una nota anterior a `desde` se salta.
	siete = 7
	notas = map[int64]NotaReciente{1: {Nota: &siete, En: 500}}
	if cambiadas := AplicarNotas(pistas, notas, 1000); cambiadas != 0 {
		t.Errorf("AplicarNotas (desde) = %d, se esperaba 0", cambiadas)
	}
}

func TestPodarNotas(t *testing.T) {
	if borradas := PodarNotas(map[int64]NotaReciente{}, 5); borradas != 0 {
		t.Errorf("PodarNotas(vacío) = %d, se esperaba 0", borradas)
	}
	notas := map[int64]NotaReciente{
		1: {En: 5},
		2: {En: 1},
		3: {En: 7},
		4: {En: 3},
	}
	if borradas := PodarNotas(notas, 5); borradas != 2 {
		t.Errorf("PodarNotas = %d, se esperaba 2", borradas)
	}
	esperado := map[int64]NotaReciente{1: {En: 5}, 3: {En: 7}}
	if len(notas) != len(esperado) || notas[1].En != 5 || notas[3].En != 7 {
		t.Errorf("notas tras podar = %v, se esperaba %v", notas, esperado)
	}
}
