package soulseek

import (
	"path/filepath"
	"testing"

	"lauds/modules/lauds/servidor/ajustes"
	carpetasrutas "lauds/modules/lauds/servidor/carpetas"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/sesiones"
)

// TestNuevoCableaElTraductorDePlex cubre que Nuevo pone el traductor de los
// ajustes en el acceso real a Plex que usan los trabajos al escanear.
func TestNuevoCableaElTraductorDePlex(t *testing.T) {
	datos := t.TempDir()
	local := t.TempDir()
	almacen := ajustes.NuevoAlmacen(filepath.Join(datos, "ajustes.json"), ajustes.Ajustes{
		EdicionCarpetas: []carpetasrutas.Par{{Plex: "/plex/m", Local: local}},
	})
	rutas, err := Nuevo(Dependencias{
		Sesiones:     sesiones.Cargar(filepath.Join(datos, "sessions.json")),
		Ajustes:      almacen.Leer,
		CarpetaDatos: datos,
		Plex:         plex.Nuevo("prueba"),
	})
	if err != nil {
		t.Fatalf("Nuevo: %v", err)
	}
	if rutas.plex == nil {
		t.Fatal("Nuevo no guardó el acceso a Plex")
	}
	if got, ok := rutas.plex.Traductor.Actual().ALocal("/plex/m/a"); !ok || got != filepath.Join(local, "a") {
		t.Errorf("traducción = %q, %v; se esperaba %q", got, ok, filepath.Join(local, "a"))
	}
}
