//go:build windows

package carpetas

import (
	"reflect"
	"testing"
)

// TestALocalWindows cubre los criterios 1, 2 y 5: rutas de Plex con Local de
// Windows, frontera de componente y comparación sin distinguir mayúsculas.
func TestALocalWindows(t *testing.T) {
	traductor := Nuevo([]Par{{Plex: "/datos/musica", Local: `Z:\musica`}})
	local, ok := traductor.ALocal("/datos/musica/a/b.flac")
	if !ok {
		t.Fatal("ALocal devolvió false")
	}
	if local != `Z:\musica\a\b.flac` {
		t.Errorf("ALocal = %q, se esperaba %q", local, `Z:\musica\a\b.flac`)
	}
	if local, ok := traductor.ALocal("/datos/musica2/x"); ok {
		t.Errorf("ALocal = %q, true; se esperaba false", local)
	}

	drive := Nuevo([]Par{{Plex: `C:\Musica`, Local: `D:\M`}})
	local, ok = drive.ALocal(`c:\musica\a`)
	if !ok {
		t.Fatal("ALocal con unidad devolvió false")
	}
	if local != `D:\M\a` {
		t.Errorf("ALocal = %q, se esperaba %q", local, `D:\M\a`)
	}
}

// TestAPlexWindows cubre el criterio 6: vuelta a la ruta de Plex, sin par para
// otra carpeta y con los separadores del Plex.
func TestAPlexWindows(t *testing.T) {
	traductor := Nuevo([]Par{{Plex: "/datos/musica", Local: `Z:\musica`}})
	plex, ok := traductor.APlex(`Z:\musica\a\b.flac`)
	if !ok {
		t.Fatal("APlex devolvió false")
	}
	if plex != "/datos/musica/a/b.flac" {
		t.Errorf("APlex = %q, se esperaba /datos/musica/a/b.flac", plex)
	}
	if plex, ok := traductor.APlex(`Z:\otra`); ok {
		t.Errorf("APlex = %q, true; se esperaba false", plex)
	}

	drive := Nuevo([]Par{{Plex: `C:\Musica`, Local: `D:\M`}})
	plex, ok = drive.APlex(`D:\M\a`)
	if !ok {
		t.Fatal("APlex con unidad devolvió false")
	}
	if plex != `C:\Musica\a` {
		t.Errorf("APlex = %q, se esperaba %q", plex, `C:\Musica\a`)
	}
}

// TestUNCWindows cubre la comparación sin mayúsculas de una ruta UNC y que la
// vuelta conserve sus separadores.
func TestUNCWindows(t *testing.T) {
	traductor := Nuevo([]Par{{Plex: `\\nas\Musica`, Local: `Z:\musica`}})
	local, ok := traductor.ALocal(`\\NAS\musica\a`)
	if !ok {
		t.Fatal("ALocal UNC devolvió false")
	}
	if local != `Z:\musica\a` {
		t.Errorf("ALocal = %q, se esperaba %q", local, `Z:\musica\a`)
	}
	plex, ok := traductor.APlex(`Z:\musica\a`)
	if !ok {
		t.Fatal("APlex UNC devolvió false")
	}
	if plex != `\\nas\Musica\a` {
		t.Errorf("APlex = %q, se esperaba %q", plex, `\\nas\Musica\a`)
	}
}

// TestIdentidadWindows cubre el criterio 7 con una ruta de unidad.
func TestIdentidadWindows(t *testing.T) {
	traductor := Nuevo([]Par{{Plex: `C:\Musica`, Local: `C:\Musica`}})
	local, ok := traductor.ALocal(`C:\Musica\a`)
	if !ok {
		t.Fatal("ALocal devolvió false")
	}
	if local != `C:\Musica\a` {
		t.Errorf("ALocal = %q", local)
	}
	plex, ok := traductor.APlex(local)
	if !ok {
		t.Fatal("APlex devolvió false")
	}
	if plex != `C:\Musica\a` {
		t.Errorf("APlex = %q", plex)
	}
	if huella := traductor.Huella(); huella != "" {
		t.Errorf("Huella() = %q, se esperaba vacío", huella)
	}
}

// TestLocalesSinMayusculas cubre que en Windows dos rutas que solo cambian de
// mayúsculas son la misma carpeta.
func TestLocalesSinMayusculas(t *testing.T) {
	traductor := Nuevo([]Par{
		{Plex: "/a", Local: `Z:\m`},
		{Plex: "/b", Local: `z:\M`},
	})
	obtenido := traductor.Locales()
	esperado := []string{`Z:\m`}
	if !reflect.DeepEqual(obtenido, esperado) {
		t.Errorf("Locales() = %v, se esperaba %v", obtenido, esperado)
	}
}

// TestValidarDuplicadoSinMayusculas cubre que la unidad no distingue
// mayúsculas al buscar Plex repetidas.
func TestValidarDuplicadoSinMayusculas(t *testing.T) {
	_, err := Validar([]Par{
		{Plex: `C:\Musica`, Local: `Z:\a`},
		{Plex: `c:\musica`, Local: `Z:\b`},
	})
	if err == nil {
		t.Fatal("Validar devolvió nil")
	}
	esperado := "La ruta de Plex «" + `c:\musica` + "» está repetida"
	if err.Error() != esperado {
		t.Errorf("err = %q, se esperaba %q", err.Error(), esperado)
	}
}
