// Prueba de la reasignación de claves en laudstats y su efecto en la
// sincronización (criterio 13).
package sincro

import (
	"context"
	"testing"

	"lauds/modules/lauds/servidor/laudstats/almacen"
)

// TestReasignarNoDuplica cubre el criterio 13: tras Reasignar(5→9), una
// sincronización cuya fuente sigue dando la vista con ItemID 5 no duplica la
// escucha.
func TestReasignarNoDuplica(t *testing.T) {
	a := nuevoAlmacen(t)
	d := almacen.DatosVacios()
	d.Escuchas = append(d.Escuchas, almacen.Escucha{
		Cuenta: 1, Seccion: 1, ItemID: pInt(5), EscuchadoEn: instanteBase,
	})
	if err := a.Publicar(d); err != nil {
		t.Fatalf("Publicar devolvió error: %v", err)
	}

	s := nuevoSincro(a, nil)
	if _, err := s.Reasignar([]almacen.Reasignacion{{ItemViejo: 5, ItemNuevo: 9, En: instanteBase}}); err != nil {
		t.Fatalf("Reasignar devolvió error: %v", err)
	}

	s.FijarFuenteAPI(&apiFalsa{
		cuentas: []almacen.Cuenta{{ID: 1}},
		vistas: []almacen.Escucha{
			{Cuenta: 1, Seccion: 1, ItemID: pInt(5), EscuchadoEn: instanteBase},
		},
	})
	if _, err := s.Sincronizar(context.Background(), false); err != nil {
		t.Fatalf("Sincronizar devolvió error: %v", err)
	}

	got := s.almacen.Datos()
	if len(got.Escuchas) != 1 {
		t.Fatalf("escuchas = %d, se esperaba 1", len(got.Escuchas))
	}
	if got.Escuchas[0].ItemID == nil || *got.Escuchas[0].ItemID != 9 {
		t.Errorf("ItemID = %v, se esperaba 9", got.Escuchas[0].ItemID)
	}
}
