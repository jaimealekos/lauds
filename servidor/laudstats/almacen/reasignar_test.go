// Pruebas de la reasignación de escuchas por cambio de clave en Plex.
package almacen

import (
	"path/filepath"
	"testing"
)

// TestAplicarReasignaciones cubre el criterio 11.
func TestAplicarReasignaciones(t *testing.T) {
	t.Run("item y guid", func(t *testing.T) {
		escuchas := []Escucha{
			{ItemID: i64(5)},
			{GUID: "local://5"},
			{ItemID: i64(7), GUID: "local://7"},
		}
		rs := []Reasignacion{{ItemViejo: 5, ItemNuevo: 9, GUIDViejo: "local://5", GUIDNuevo: "local://9"}}
		n := AplicarReasignaciones(escuchas, rs)
		if n != 2 {
			t.Fatalf("cambiadas = %d, se esperaban 2", n)
		}
		if escuchas[0].ItemID == nil || *escuchas[0].ItemID != 9 {
			t.Errorf("ItemID = %v, se esperaba 9", escuchas[0].ItemID)
		}
		if escuchas[1].GUID != "local://9" {
			t.Errorf("GUID = %q, se esperaba local://9", escuchas[1].GUID)
		}
		if escuchas[2].ItemID == nil || *escuchas[2].ItemID != 7 || escuchas[2].GUID != "local://7" {
			t.Errorf("la escucha ajena cambió: %+v", escuchas[2])
		}
	})

	t.Run("cadena 5→9→12", func(t *testing.T) {
		escuchas := []Escucha{{ItemID: i64(5)}}
		rs := []Reasignacion{
			{ItemViejo: 5, ItemNuevo: 9},
			{ItemViejo: 9, ItemNuevo: 12},
		}
		n := AplicarReasignaciones(escuchas, rs)
		if n != 1 {
			t.Fatalf("cambiadas = %d, se esperaba 1", n)
		}
		if *escuchas[0].ItemID != 12 {
			t.Errorf("ItemID = %d, se esperaba 12", *escuchas[0].ItemID)
		}
	})
}

// TestAlmacenReasignar cubre el criterio 12.
func TestAlmacenReasignar(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), "laudstats.json.gz")
	a, err := Cargar(ruta)
	if err != nil {
		t.Fatalf("Cargar devolvió error: %v", err)
	}
	original := DatosVacios()
	original.Escuchas = append(original.Escuchas, Escucha{ItemID: i64(5), GUID: "local://5"})
	if err := a.Publicar(original); err != nil {
		t.Fatalf("Publicar devolvió error: %v", err)
	}

	n, err := a.Reasignar([]Reasignacion{{ItemViejo: 5, ItemNuevo: 9, GUIDViejo: "local://5", GUIDNuevo: "local://9", En: 1700000000}})
	if err != nil {
		t.Fatalf("Reasignar devolvió error: %v", err)
	}
	if n != 1 {
		t.Errorf("cambiadas = %d, se esperaba 1", n)
	}

	nuevo := a.Datos()
	if nuevo == original {
		t.Fatal("Reasignar no publicó un Datos nuevo")
	}
	// El puntero anterior no cambia de contenido.
	if *original.Escuchas[0].ItemID != 5 || original.Escuchas[0].GUID != "local://5" {
		t.Errorf("el Datos anterior cambió: %+v", original.Escuchas[0])
	}
	if len(nuevo.Reasignaciones) != 1 || nuevo.Reasignaciones[0].ItemNuevo != 9 {
		t.Fatalf("Reasignaciones inesperadas: %+v", nuevo.Reasignaciones)
	}
	if *nuevo.Escuchas[0].ItemID != 9 || nuevo.Escuchas[0].GUID != "local://9" {
		t.Errorf("escucha nueva inesperada: %+v", nuevo.Escuchas[0])
	}

	// Sobrevive a Cargar.
	cargado, err := Cargar(ruta)
	if err != nil {
		t.Fatalf("Cargar tras Reasignar devolvió error: %v", err)
	}
	got := cargado.Datos()
	if len(got.Reasignaciones) != 1 || got.Reasignaciones[0].ItemNuevo != 9 {
		t.Errorf("Reasignaciones tras Cargar: %+v", got.Reasignaciones)
	}
	if got.Escuchas[0].ItemID == nil || *got.Escuchas[0].ItemID != 9 {
		t.Errorf("escucha tras Cargar: %+v", got.Escuchas[0])
	}
}
