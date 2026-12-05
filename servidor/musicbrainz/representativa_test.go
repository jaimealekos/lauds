package musicbrainz

import "testing"

// Criterio 7: la representativa es la oficial con el número de pistas más común
// y, entre esas, la más antigua; las fechas vacías van al final; la lista vacía
// no da nada.
func TestRepresentativa(t *testing.T) {
	casos := []struct {
		nombre    string
		ediciones []EdicionBreve
		esperado  string
		hay       bool
	}{
		{
			nombre: "gana la oficial de 1979",
			ediciones: []EdicionBreve{
				{MBID: "a", Estado: "Official", Fecha: "1985", Pistas: 12},
				{MBID: "b", Estado: "Official", Fecha: "1979", Pistas: 10},
				{MBID: "c", Estado: "Official", Fecha: "1980", Pistas: 10},
				{MBID: "d", Estado: "Bootleg", Fecha: "1978", Pistas: 10},
			},
			esperado: "b",
			hay:      true,
		},
		{
			nombre: "sin oficiales elige entre todas",
			ediciones: []EdicionBreve{
				{MBID: "b", Estado: "Bootleg", Fecha: "1980", Pistas: 10},
				{MBID: "a", Estado: "Promo", Fecha: "1975", Pistas: 10},
			},
			esperado: "a",
			hay:      true,
		},
		{
			nombre: "la fecha vacía va al final",
			ediciones: []EdicionBreve{
				{MBID: "a", Estado: "Official", Fecha: "", Pistas: 10},
				{MBID: "b", Estado: "Official", Fecha: "1990", Pistas: 10},
			},
			esperado: "b",
			hay:      true,
		},
		{
			nombre: "empate de fecha y pistas por MBID menor",
			ediciones: []EdicionBreve{
				{MBID: "zz", Estado: "Official", Fecha: "1990", Pistas: 10},
				{MBID: "aa", Estado: "Official", Fecha: "1990", Pistas: 10},
			},
			esperado: "aa",
			hay:      true,
		},
		{
			nombre: "sin ediciones no hay representativa",
			hay:    false,
		},
		{
			nombre: "gana el número de pistas más repetido",
			ediciones: []EdicionBreve{
				{MBID: "a", Estado: "Official", Fecha: "1970", Pistas: 20},
				{MBID: "b", Estado: "Official", Fecha: "1990", Pistas: 12},
				{MBID: "c", Estado: "Official", Fecha: "1991", Pistas: 12},
			},
			esperado: "b",
			hay:      true,
		},
	}

	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			mbid, hay := Representativa(caso.ediciones)
			if hay != caso.hay {
				t.Fatalf("hay = %v, se esperaba %v", hay, caso.hay)
			}
			if mbid != caso.esperado {
				t.Errorf("MBID = %q, se esperaba %q", mbid, caso.esperado)
			}
		})
	}
}
