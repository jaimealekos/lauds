package ficheros

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lauds/modules/lauds/servidor/fallo"
)

// guardaDePrueba crea una raíz dentro del temporal y devuelve la guarda con la
// raíz ya resuelta (la que guarda por dentro).
func guardaDePrueba(t *testing.T) (*Guarda, string) {
	t.Helper()
	base := t.TempDir()
	raiz := filepath.Join(base, "MUSICA-FLAC")
	if err := os.Mkdir(raiz, 0o755); err != nil {
		t.Fatalf("no se pudo crear la raíz: %v", err)
	}
	g, err := NuevaGuarda([]string{raiz})
	if err != nil {
		t.Fatalf("NuevaGuarda: %v", err)
	}
	return g, g.Raices()[0]
}

// exigirFallo comprueba que err es un *fallo.Error con ese estado y devuelve el
// mensaje para revisarlo.
func exigirFallo(t *testing.T, err error, estado int) string {
	t.Helper()
	if err == nil {
		t.Fatalf("se esperaba un fallo %d y no hubo error", estado)
	}
	var f *fallo.Error
	if !errors.As(err, &f) {
		t.Fatalf("error sin estado (%T): %v", err, err)
	}
	if f.Estado != estado {
		t.Fatalf("estado %d, se esperaba %d (%v)", f.Estado, estado, err)
	}
	return f.Mensaje
}

// Sin raíces la guarda no se puede crear.
func TestNuevaGuardaSinRaices(t *testing.T) {
	g, err := NuevaGuarda(nil)
	if g != nil {
		t.Fatalf("NuevaGuarda sin raíces devolvió guarda: %+v", g)
	}
	if msg := exigirFallo(t, err, 400); msg != mensajeSinRaices {
		t.Fatalf("mensaje = %q", msg)
	}
}

// Criterio 1: dentro, hermana con prefijo común, escape con `..`, ruta relativa
// y raíz misma.
func TestDentroFueraRaizYRelativa(t *testing.T) {
	g, raiz := guardaDePrueba(t)

	if got, err := g.Dentro(raiz); err != nil || got != raiz {
		t.Fatalf("Dentro(raíz) = %q, %v", got, err)
	}
	if got, err := g.Dentro(filepath.Join(raiz, "nueva", "sub")); err != nil || got == "" {
		t.Fatalf("Dentro de ruta inexistente dentro = %q, %v", got, err)
	}

	if msg := exigirFallo(t, soloErr(g.Dentro(raiz+"X")), 400); msg != mensajeFuera {
		t.Fatalf("mensaje hermana = %q", msg)
	}

	escape := filepath.Join(raiz, "a", "..", "..", "b")
	if msg := exigirFallo(t, soloErr(g.Dentro(escape)), 400); msg != mensajeFuera {
		t.Fatalf("mensaje escape = %q", msg)
	}

	if msg := exigirFallo(t, soloErr(g.Dentro("carpeta")), 400); msg != mensajeAbsoluta {
		t.Fatalf("mensaje relativa = %q", msg)
	}

	if msg := exigirFallo(t, soloErr(g.Interior(raiz)), 400); msg != mensajeRaiz {
		t.Fatalf("mensaje raíz = %q", msg)
	}
}

// Criterio 2: un enlace dentro de la raíz que apunta fuera se rechaza.
func TestEnlaceFuera(t *testing.T) {
	g, raiz := guardaDePrueba(t)
	fuera := t.TempDir()
	enlace := filepath.Join(raiz, "enlace")
	if err := os.Symlink(fuera, enlace); err != nil {
		t.Skipf("sin enlaces simbólicos: %v", err)
	}
	if msg := exigirFallo(t, soloErr(g.Interior(enlace)), 400); msg != mensajeFuera {
		t.Fatalf("mensaje enlace = %q", msg)
	}
	roto := filepath.Join(raiz, "roto")
	if err := os.Symlink(filepath.Join(fuera, "noexiste"), roto); err != nil {
		t.Skipf("sin enlaces simbólicos: %v", err)
	}
	if msg := exigirFallo(t, soloErr(g.Interior(roto)), 400); msg != mensajeFuera {
		t.Fatalf("el enlace roto debía quedar fuera: %q", msg)
	}
}

// Criterio 3: las carpetas ocultas y @eaDir no se tocan.
func TestOcultas(t *testing.T) {
	g, raiz := guardaDePrueba(t)
	oculta := filepath.Join(raiz, ".oculta")
	if err := os.Mkdir(oculta, 0o755); err != nil {
		t.Fatalf("mkdir .oculta: %v", err)
	}
	if msg := exigirFallo(t, soloErr(g.Dentro(filepath.Join(oculta, "x"))), 400); msg != mensajeOculta {
		t.Fatalf("mensaje .oculta = %q", msg)
	}
	eaDir := filepath.Join(raiz, "@eaDir")
	if err := os.Mkdir(eaDir, 0o755); err != nil {
		t.Fatalf("mkdir @eaDir: %v", err)
	}
	if msg := exigirFallo(t, soloErr(g.Dentro(eaDir)), 400); msg != mensajeOculta {
		t.Fatalf("mensaje @eaDir = %q", msg)
	}
}

// Criterio 4: los nombres nuevos y sus mensajes, en el orden del contrato.
func TestComprobarNombre(t *testing.T) {
	casos := []struct{ nombre, mensaje string }{
		{"", mensajeNombreVacio},
		{".", mensajeNombrePuntos},
		{"..", mensajeNombrePuntos},
		{"a/b", "El nombre no puede llevar «/»"},
		{"a:b", "El nombre no puede llevar «:»"},
		{"a.", mensajeNombreFinal},
		{"a ", mensajeNombreFinal},
		{strings.Repeat("a", 201), mensajeNombreLargo},
		{".x", mensajeNombreOculto},
		{"a\tb", mensajeNombreControl},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			if msg := exigirFallo(t, ComprobarNombre(caso.nombre), 400); msg != caso.mensaje {
				t.Fatalf("mensaje = %q, se esperaba %q", msg, caso.mensaje)
			}
		})
	}
	if err := ComprobarNombre("Artista - 1979 - Título [FLAC]"); err != nil {
		t.Fatalf("nombre válido rechazado: %v", err)
	}
}

// Oculto y RaizDe, los dos ayudantes públicos.
func TestOcultoYRaizDe(t *testing.T) {
	if !Oculto(".x") || !Oculto("@eaDir") || Oculto("x") || Oculto("a@eaDir") {
		t.Fatal("Oculto no clasifica como se espera")
	}
	g, raiz := guardaDePrueba(t)
	dentro := filepath.Join(raiz, "disco")
	if err := os.Mkdir(dentro, 0o755); err != nil {
		t.Fatalf("mkdir disco: %v", err)
	}
	if got := g.RaizDe(dentro); got != raiz {
		t.Fatalf("RaizDe = %q, se esperaba %q", got, raiz)
	}
	if got := g.RaizDe(filepath.Join(raiz, "..", "fuera")); got != "" {
		t.Fatalf("RaizDe de fuera = %q", got)
	}
}

// soloErr devuelve solo el error de un par para encadenarlo al ayudante.
func soloErr[T any](_ T, err error) error {
	return err
}
