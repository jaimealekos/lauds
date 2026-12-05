package almacen

import (
	"reflect"
	"testing"
)

// TestDatosVacios comprueba la convención de la casa: nada es nil y un conjunto
// recién creado está vacío.
func TestDatosVacios(t *testing.T) {
	d := DatosVacios()
	if d == nil {
		t.Fatal("DatosVacios() devolvió nil")
	}
	if d.Version != VersionActual {
		t.Errorf("Version = %d, se esperaba %d", d.Version, VersionActual)
	}
	comprobarListasNoNil(t, d)
	if !d.Vacio() {
		t.Error("DatosVacios().Vacio() = false, se esperaba true")
	}
}

// TestVacio cubre la definición: solo escuchas y pistas cuentan.
func TestVacio(t *testing.T) {
	d := DatosVacios()
	d.Escuchas = append(d.Escuchas, Escucha{GUID: "plex://track/1"})
	if d.Vacio() {
		t.Error("con una escucha, Vacio() = true")
	}

	d = DatosVacios()
	d.Pistas = append(d.Pistas, Pista{GUID: "plex://track/2"})
	if d.Vacio() {
		t.Error("con una pista, Vacio() = true")
	}

	d = DatosVacios()
	d.Escuchas = append(d.Escuchas, Escucha{GUID: "plex://track/1"})
	d.Pistas = append(d.Pistas, Pista{GUID: "plex://track/2"})
	if d.Vacio() {
		t.Error("con escucha y pista, Vacio() = true")
	}
}

// comprobarListasNoNil falla por cada lista o Meta que sea nil, que rompería la
// salida JSON (null en vez de []).
func comprobarListasNoNil(t *testing.T, d *Datos) {
	t.Helper()
	if d.Meta == nil {
		t.Error("Meta es nil")
	}
	listas := []struct {
		nombre string
		valor  any
	}{
		{"Cuentas", d.Cuentas},
		{"Dispositivos", d.Dispositivos},
		{"Secciones", d.Secciones},
		{"Escuchas", d.Escuchas},
		{"Stats", d.Stats},
		{"Artistas", d.Artistas},
		{"Albumes", d.Albumes},
		{"Pistas", d.Pistas},
		{"Etiquetas", d.Etiquetas},
		{"Similares", d.Similares},
		{"Ajustes", d.Ajustes},
		{"Reasignaciones", d.Reasignaciones},
	}
	for _, lista := range listas {
		if reflect.ValueOf(lista.valor).IsNil() {
			t.Errorf("%s es nil", lista.nombre)
		}
	}
}
