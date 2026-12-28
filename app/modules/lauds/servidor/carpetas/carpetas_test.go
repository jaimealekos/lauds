package carpetas

import (
	"fmt"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

// TestTraductorCero comprueba el valor cero: no tiene pares y no falla.
func TestTraductorCero(t *testing.T) {
	var traductor Traductor
	if traductor.Hay() {
		t.Errorf("Hay() = true en el valor cero")
	}
	if locales := traductor.Locales(); locales == nil || len(locales) != 0 {
		t.Errorf("Locales() = %#v, se esperaba lista vacía no nil", locales)
	}
	if local, ok := traductor.ALocal("/m/a"); ok || local != "" {
		t.Errorf("ALocal = %q, %v; se esperaba \"\", false", local, ok)
	}
	if plex, ok := traductor.APlex("/m/a"); ok || plex != "" {
		t.Errorf("APlex = %q, %v; se esperaba \"\", false", plex, ok)
	}
	if huella := traductor.Huella(); huella != "" {
		t.Errorf("Huella() = %q, se esperaba vacío", huella)
	}
	if ruta := traductor.LocalOIgual("/m/a"); ruta != "/m/a" {
		t.Errorf("LocalOIgual = %q, se esperaba la ruta tal cual", ruta)
	}
}

// TestALocalFronteraComponente cubre el criterio 2: /musica2 no cae dentro de
// /musica.
func TestALocalFronteraComponente(t *testing.T) {
	traductor := Nuevo([]Par{{Plex: "/datos/musica", Local: "/destino/musica"}})
	if local, ok := traductor.ALocal("/datos/musica2/x"); ok {
		t.Errorf("ALocal = %q, true; se esperaba false", local)
	}
	local, ok := traductor.ALocal("/datos/musica")
	if !ok {
		t.Fatal("ALocal de la raíz del par devolvió false")
	}
	if esperado := filepath.Join("/destino/musica", ""); local != esperado {
		t.Errorf("ALocal = %q, se esperaba %q", local, esperado)
	}
}

// TestALocalNoEscapa cubre el criterio 3: limpiar antes de comparar impide
// salir de la carpeta con ..
func TestALocalNoEscapa(t *testing.T) {
	traductor := Nuevo([]Par{{Plex: "/datos/musica", Local: "/destino/musica"}})
	if local, ok := traductor.ALocal("/datos/musica/../../etc/passwd"); ok {
		t.Errorf("ALocal = %q, true; se esperaba false", local)
	}
}

// TestALocalPrefijoMasLargo cubre el criterio 4: gana el par más específico.
func TestALocalPrefijoMasLargo(t *testing.T) {
	traductor := Nuevo([]Par{
		{Plex: "/m", Local: "/local/m"},
		{Plex: "/m/flac", Local: "/local/flac"},
	})
	local, ok := traductor.ALocal("/m/flac/x")
	if !ok {
		t.Fatal("ALocal devolvió false")
	}
	if esperado := filepath.Join("/local/flac", "x"); local != esperado {
		t.Errorf("ALocal = %q, se esperaba %q", local, esperado)
	}
	local, ok = traductor.ALocal("/m/otra/x")
	if !ok {
		t.Fatal("ALocal del par corto devolvió false")
	}
	if esperado := filepath.Join("/local/m", "otra", "x"); local != esperado {
		t.Errorf("ALocal = %q, se esperaba %q", local, esperado)
	}
}

// TestALocalPrefijoNormalizadoMasLargo comprueba que el orden usa el Plex ya
// normalizado, no su longitud cruda.
func TestALocalPrefijoNormalizadoMasLargo(t *testing.T) {
	traductor := Nuevo([]Par{
		{Plex: "/x/../m", Local: "/local/m"},
		{Plex: "/m/sub", Local: "/local/sub"},
	})
	local, ok := traductor.ALocal("/m/sub/y")
	if !ok {
		t.Fatal("ALocal devolvió false")
	}
	if esperado := filepath.Join("/local/sub", "y"); local != esperado {
		t.Errorf("ALocal = %q, se esperaba %q", local, esperado)
	}
}

// TestAPlexCarpetaLocalMasLarga comprueba que APlex gana por la carpeta local
// más específica, no por la longitud de Plex.
func TestAPlexCarpetaLocalMasLarga(t *testing.T) {
	var pares []Par
	var entrada, esperado string
	if runtime.GOOS == "windows" {
		pares = []Par{
			{Plex: `C:\largo\largo`, Local: `Z:\m`},
			{Plex: `C:\c`, Local: `Z:\m\sub`},
		}
		entrada, esperado = `Z:\m\sub\x`, `C:\c\x`
	} else {
		pares = []Par{
			{Plex: "/largo/largo", Local: "/m"},
			{Plex: "/c", Local: "/m/sub"},
		}
		entrada, esperado = "/m/sub/x", "/c/x"
	}
	plex, ok := Nuevo(pares).APlex(entrada)
	if !ok {
		t.Fatal("APlex devolvió false")
	}
	if plex != esperado {
		t.Errorf("APlex = %q, se esperaba %q", plex, esperado)
	}
}

// TestIdentidad cubre el criterio 7: con Plex y Local iguales la traducción de
// ida y vuelta devuelve la misma ruta y la huella es vacía.
func TestIdentidad(t *testing.T) {
	traductor := Nuevo([]Par{{Plex: "/m", Local: "/m"}})
	local, ok := traductor.ALocal("/m/x")
	if !ok {
		t.Fatal("ALocal devolvió false")
	}
	if local != filepath.Join("/m", "x") {
		t.Errorf("ALocal = %q, se esperaba %q", local, filepath.Join("/m", "x"))
	}
	plex, ok := traductor.APlex(local)
	if !ok {
		t.Fatal("APlex devolvió false")
	}
	if plex != "/m/x" {
		t.Errorf("APlex = %q, se esperaba /m/x", plex)
	}
	if huella := traductor.Huella(); huella != "" {
		t.Errorf("Huella() = %q, se esperaba vacío", huella)
	}
}

// TestHuella cubre el criterio 8: no depende del orden y cambia al cambiar un
// par no identidad.
func TestHuella(t *testing.T) {
	pares := []Par{
		{Plex: "/m", Local: "/local/m"},
		{Plex: "/x", Local: "/local/x"},
	}
	invertidos := []Par{pares[1], pares[0]}
	if Nuevo(pares).Huella() != Nuevo(invertidos).Huella() {
		t.Errorf("Huella depende del orden: %q y %q", Nuevo(pares).Huella(), Nuevo(invertidos).Huella())
	}
	cambiado := []Par{
		{Plex: "/m", Local: "/local/m"},
		{Plex: "/x", Local: "/local/otra"},
	}
	if Nuevo(pares).Huella() == Nuevo(cambiado).Huella() {
		t.Errorf("Huella no cambia al cambiar un par")
	}
	if huella := Nuevo(nil).Huella(); huella != "" {
		t.Errorf("Huella sin pares = %q, se esperaba vacío", huella)
	}
	if huella := Nuevo([]Par{{Plex: "/m", Local: "/m"}}).Huella(); huella != "" {
		t.Errorf("Huella de un par identidad = %q, se esperaba vacío", huella)
	}
}

// TestLocales cubre el orden original, sin repetir y nunca nil.
func TestLocales(t *testing.T) {
	traductor := Nuevo([]Par{
		{Plex: "/largo/plex", Local: "/b"},
		{Plex: "/m", Local: "/a"},
		{Plex: "/x", Local: "/b"},
	})
	obtenido := traductor.Locales()
	esperado := []string{"/b", "/a"}
	if !reflect.DeepEqual(obtenido, esperado) {
		t.Errorf("Locales() = %v, se esperaba %v", obtenido, esperado)
	}
}

// TestAPlexSinPar y LocalOIgual.
func TestAPlexYLocalOIgual(t *testing.T) {
	traductor := Nuevo([]Par{{Plex: "/m", Local: "/local"}})
	if plex, ok := traductor.APlex(filepath.Join("/otra", "x")); ok {
		t.Errorf("APlex = %q, true; se esperaba false", plex)
	}
	if plex, ok := traductor.APlex(filepath.Join("/local", "x")); !ok || plex != "/m/x" {
		t.Errorf("APlex = %q, %v; se esperaba /m/x, true", plex, ok)
	}
	if ruta := traductor.LocalOIgual("/m/x"); ruta != filepath.Join("/local", "x") {
		t.Errorf("LocalOIgual = %q", ruta)
	}
	if ruta := traductor.LocalOIgual("/otra/x"); ruta != "/otra/x" {
		t.Errorf("LocalOIgual = %q, se esperaba la ruta tal cual", ruta)
	}
}

// plataformas devuelve un Plex y dos Locales absolutos de este sistema, para
// los casos que exigen que el Local sea absoluto.
func plataformas() (plex, local, otro string) {
	if runtime.GOOS == "windows" {
		return `C:\m`, `C:\m\sub`, `D:\otra`
	}
	return "/m", "/m/sub", "/otra"
}

// TestValidarErrores cubre el criterio 9: cada error con su texto literal.
func TestValidarErrores(t *testing.T) {
	dir := t.TempDir()
	plex, localDentro, _ := plataformas()

	type casoValidar struct {
		nombre  string
		pares   []Par
		mensaje string
	}
	casos := []casoValidar{
		{
			nombre:  "sin plex",
			pares:   []Par{{Plex: "", Local: dir}},
			mensaje: "Cada carpeta necesita su ruta en Plex y su ruta en este equipo",
		},
		{
			nombre:  "sin local",
			pares:   []Par{{Plex: "/m", Local: "   "}},
			mensaje: "Cada carpeta necesita su ruta en Plex y su ruta en este equipo",
		},
		{
			nombre:  "plex relativa",
			pares:   []Par{{Plex: "m", Local: dir}},
			mensaje: "La ruta de Plex «m» no es absoluta",
		},
		{
			nombre:  "local relativa",
			pares:   []Par{{Plex: "/m", Local: "relativa"}},
			mensaje: "La ruta de este equipo «relativa» no es absoluta",
		},
		{
			nombre:  "plex repetida",
			pares:   []Par{{Plex: "/m/", Local: dir}, {Plex: "/m", Local: t.TempDir()}},
			mensaje: "La ruta de Plex «/m» está repetida",
		},
		{
			nombre:  "local dentro de su plex",
			pares:   []Par{{Plex: plex, Local: localDentro}},
			mensaje: "La ruta de este equipo «" + localDentro + "» se pisa con una ruta de Plex",
		},
	}

	// El caso de dos pares necesita un Plex distinto del primero, pero el Local
	// del segundo tiene que caer dentro del Plex del primero.
	if runtime.GOOS == "windows" {
		casos = append(casos, casoValidar{
			nombre:  "local dentro del plex de otro par",
			pares:   []Par{{Plex: `C:\a`, Local: `C:\b`}, {Plex: `C:\x`, Local: `C:\a\y`}},
			mensaje: "La ruta de este equipo «C:\\a\\y» se pisa con una ruta de Plex",
		})
	} else {
		casos = append(casos, casoValidar{
			nombre:  "local dentro del plex de otro par",
			pares:   []Par{{Plex: "/a", Local: "/b"}, {Plex: "/x", Local: "/a/y"}},
			mensaje: "La ruta de este equipo «/a/y» se pisa con una ruta de Plex",
		})
	}

	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			_, err := Validar(caso.pares)
			if err == nil {
				t.Fatalf("Validar devolvió nil, se esperaba %q", caso.mensaje)
			}
			if err.Error() != caso.mensaje {
				t.Errorf("err = %q, se esperaba %q", err.Error(), caso.mensaje)
			}
		})
	}
}

// TestValidarMaximo cubre el tope de pares.
func TestValidarMaximo(t *testing.T) {
	pares := make([]Par, 0, MaximoPares+1)
	for i := 0; i <= MaximoPares; i++ {
		pares = append(pares, Par{Plex: fmt.Sprintf("/p%d", i), Local: t.TempDir()})
	}
	_, err := Validar(pares)
	if err == nil {
		t.Fatal("Validar devolvió nil con demasiados pares")
	}
	if esperado := fmt.Sprintf("Solo se admiten %d carpetas de música", MaximoPares); err.Error() != esperado {
		t.Errorf("err = %q, se esperaba %q", err.Error(), esperado)
	}
}

// TestValidarLimpia cubre la limpieza y que no toca el disco.
func TestValidarLimpia(t *testing.T) {
	dir := t.TempDir()
	noExiste := filepath.Join(t.TempDir(), "no-existe")
	limpios, err := Validar([]Par{
		{Plex: "  /m/  ", Local: " " + dir + " "},
		{Plex: "/x", Local: noExiste},
	})
	if err != nil {
		t.Fatalf("Validar devolvió error: %v", err)
	}
	esperado := []Par{{Plex: "/m", Local: dir}, {Plex: "/x", Local: noExiste}}
	if !reflect.DeepEqual(limpios, esperado) {
		t.Errorf("Validar = %v, se esperaba %v", limpios, esperado)
	}
}

// TestValidarIdentidadNoCuenta cubre que los pares identidad no disparan la
// regla de pisarse.
func TestValidarIdentidadNoCuenta(t *testing.T) {
	var pares []Par
	if runtime.GOOS == "windows" {
		pares = []Par{{Plex: `C:\m`, Local: `C:\m`}, {Plex: `C:\x`, Local: `C:\m\y`}}
	} else {
		pares = []Par{{Plex: "/m", Local: "/m"}, {Plex: "/x", Local: "/m/y"}}
	}
	if _, err := Validar(pares); err != nil {
		t.Errorf("Validar devolvió error: %v", err)
	}
}

// TestAPlexSeparadores comprueba que el separador sigue al Plex.
func TestAPlexSeparadores(t *testing.T) {
	traductor := Nuevo([]Par{{Plex: "//nas/musica", Local: "/local"}})
	plex, ok := traductor.APlex(filepath.Join("/local", "a", "b.flac"))
	if !ok {
		t.Fatal("APlex devolvió false")
	}
	if plex != "//nas/musica/a/b.flac" {
		t.Errorf("APlex = %q", plex)
	}
}
