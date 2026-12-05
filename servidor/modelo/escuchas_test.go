package modelo

import "testing"

func TestAplicarEscuchas(t *testing.T) {
	pistas := []Pista{{Clave: 5}, {Clave: 5}, {Clave: 6}}
	escuchas := map[int64]EscuchaReciente{5: {En: 1700000000999}}

	if cambiadas := AplicarEscuchas(pistas, escuchas, 0); cambiadas != 2 {
		t.Errorf("AplicarEscuchas = %d, se esperaba 2", cambiadas)
	}
	for i := 0; i < 2; i++ {
		if pistas[i].Escuchas != 1 {
			t.Errorf("pistas[%d].Escuchas = %d, se esperaba 1", i, pistas[i].Escuchas)
		}
		if pistas[i].EscuchadaEn != 1700000000 {
			t.Errorf("pistas[%d].EscuchadaEn = %d, se esperaba 1700000000", i, pistas[i].EscuchadaEn)
		}
	}
	if pistas[2].Escuchas != 0 || pistas[2].EscuchadaEn != 0 {
		t.Errorf("pistas[2] cambió sin escucha: vc=%d lv=%d", pistas[2].Escuchas, pistas[2].EscuchadaEn)
	}

	// Aplicarla otra vez sobre la misma base no suma: es idempotente.
	if cambiadas := AplicarEscuchas(pistas, escuchas, 0); cambiadas != 0 {
		t.Errorf("AplicarEscuchas (segunda vez) = %d, se esperaba 0", cambiadas)
	}
	if pistas[0].Escuchas != 1 {
		t.Errorf("pistas[0].Escuchas tras repetir = %d, se esperaba 1", pistas[0].Escuchas)
	}
}

func TestAplicarEscuchasNoTocaLasQueYaEstanAlDia(t *testing.T) {
	// Plex ya trae la escucha (mismo segundo o posterior): no se toca.
	pistas := []Pista{
		{Clave: 5, Escuchas: 3, EscuchadaEn: 1700000000},
		{Clave: 6, Escuchas: 2, EscuchadaEn: 1700000001},
	}
	escuchas := map[int64]EscuchaReciente{
		5: {En: 1700000000999}, // floor = 1700000000, igual que lv
		6: {En: 1700000000999}, // floor < lv
	}
	if cambiadas := AplicarEscuchas(pistas, escuchas, 0); cambiadas != 0 {
		t.Errorf("AplicarEscuchas = %d, se esperaba 0", cambiadas)
	}
	if pistas[0].Escuchas != 3 || pistas[1].Escuchas != 2 {
		t.Errorf("las escuchas al día cambiaron: %+v", pistas)
	}
}

func TestAplicarEscuchasDesde(t *testing.T) {
	// Una escucha anterior a `desde` se salta.
	pistas := []Pista{{Clave: 1}}
	escuchas := map[int64]EscuchaReciente{1: {En: 500}}
	if cambiadas := AplicarEscuchas(pistas, escuchas, 1000); cambiadas != 0 {
		t.Errorf("AplicarEscuchas (desde) = %d, se esperaba 0", cambiadas)
	}
	if pistas[0].Escuchas != 0 {
		t.Errorf("pistas[0].Escuchas = %d, se esperaba 0", pistas[0].Escuchas)
	}
}

func TestPodarEscuchas(t *testing.T) {
	if borradas := PodarEscuchas(map[int64]EscuchaReciente{}, 5); borradas != 0 {
		t.Errorf("PodarEscuchas(vacío) = %d, se esperaba 0", borradas)
	}
	escuchas := map[int64]EscuchaReciente{
		1: {En: 5},
		2: {En: 1},
		3: {En: 7},
		4: {En: 3},
	}
	if borradas := PodarEscuchas(escuchas, 5); borradas != 2 {
		t.Errorf("PodarEscuchas = %d, se esperaba 2", borradas)
	}
	esperado := map[int64]EscuchaReciente{1: {En: 5}, 3: {En: 7}}
	if len(escuchas) != len(esperado) || escuchas[1].En != 5 || escuchas[3].En != 7 {
		t.Errorf("escuchas tras podar = %v, se esperaba %v", escuchas, esperado)
	}
}
