package ficheros

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// Criterio 14: solo subcarpetas no ocultas, en orden plegado, con Hijas y Padre.
func TestListarCarpetasOrden(t *testing.T) {
	g, raiz := guardaDePrueba(t)
	if err := os.Mkdir(filepath.Join(raiz, "Zeta"), 0o755); err != nil {
		t.Fatalf("mkdir Zeta: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(raiz, "álbum", "sub"), 0o755); err != nil {
		t.Fatalf("mkdir álbum/sub: %v", err)
	}
	if err := os.Mkdir(filepath.Join(raiz, "Alfa"), 0o755); err != nil {
		t.Fatalf("mkdir Alfa: %v", err)
	}
	if err := os.Mkdir(filepath.Join(raiz, ".oculta"), 0o755); err != nil {
		t.Fatalf("mkdir .oculta: %v", err)
	}
	if err := os.Mkdir(filepath.Join(raiz, "@eaDir"), 0o755); err != nil {
		t.Fatalf("mkdir @eaDir: %v", err)
	}
	escribir(t, filepath.Join(raiz, "fichero.txt"), "x")

	l, err := g.ListarCarpetas(raiz)
	if err != nil {
		t.Fatalf("ListarCarpetas: %v", err)
	}
	if l.Ruta != raiz {
		t.Fatalf("Ruta = %q, se esperaba %q", l.Ruta, raiz)
	}
	if l.Padre != "" {
		t.Fatalf("Padre = %q, se esperaba vacío en la raíz", l.Padre)
	}
	nombres := make([]string, len(l.Carpetas))
	hijas := map[string]bool{}
	for i, c := range l.Carpetas {
		nombres[i] = c.Nombre
		hijas[c.Nombre] = c.Hijas
	}
	if !reflect.DeepEqual(nombres, []string{"álbum", "Alfa", "Zeta"}) {
		t.Fatalf("orden = %v", nombres)
	}
	if !hijas["álbum"] || hijas["Alfa"] || hijas["Zeta"] {
		t.Fatalf("Hijas = %v", hijas)
	}

	sub, err := g.ListarCarpetas(filepath.Join(raiz, "álbum"))
	if err != nil {
		t.Fatalf("ListarCarpetas sub: %v", err)
	}
	if sub.Padre != raiz {
		t.Fatalf("Padre de sub = %q, se esperaba %q", sub.Padre, raiz)
	}
}

// ListarCarpetas falla con 404 si no existe o no es carpeta, y Carpetas nunca
// es nil.
func TestListarCarpetasNotFound(t *testing.T) {
	g, raiz := guardaDePrueba(t)
	exigirFallo(t, soloErr(g.ListarCarpetas(filepath.Join(raiz, "nada"))), 404)

	escribir(t, filepath.Join(raiz, "f.txt"), "x")
	exigirFallo(t, soloErr(g.ListarCarpetas(filepath.Join(raiz, "f.txt"))), 404)

	l, err := g.ListarCarpetas(raiz)
	if err != nil {
		t.Fatalf("ListarCarpetas: %v", err)
	}
	if l.Carpetas == nil {
		t.Fatal("Carpetas no debería ser nil")
	}
}

// A igualdad de clave plegada desempata el nombre crudo, y la ñ pliega a n.
func TestListarCarpetasDesempateYEnie(t *testing.T) {
	g, raiz := guardaDePrueba(t)
	for _, n := range []string{"Nube", "Núbe", "ñu"} {
		if err := os.Mkdir(filepath.Join(raiz, n), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", n, err)
		}
	}
	l, err := g.ListarCarpetas(raiz)
	if err != nil {
		t.Fatalf("ListarCarpetas: %v", err)
	}
	nombres := make([]string, len(l.Carpetas))
	for i, c := range l.Carpetas {
		nombres[i] = c.Nombre
	}
	if !reflect.DeepEqual(nombres, []string{"ñu", "Nube", "Núbe"}) {
		t.Fatalf("orden = %v", nombres)
	}
}

// Criterio 15: sin ruta, una carpeta por raíz con su Ruta.
func TestListarRaices(t *testing.T) {
	base := t.TempDir()
	raiz1 := filepath.Join(base, "MUSICA-FLAC")
	raiz2 := filepath.Join(base, "MUSICA-MP3")
	for _, r := range []string{raiz1, raiz2} {
		if err := os.Mkdir(r, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", r, err)
		}
	}
	g, err := NuevaGuarda([]string{raiz1, raiz2})
	if err != nil {
		t.Fatalf("NuevaGuarda: %v", err)
	}

	l := g.ListarRaices()
	if l.Ruta != "" || l.Padre != "" {
		t.Fatalf("Ruta/Padre = %q/%q", l.Ruta, l.Padre)
	}
	if len(l.Carpetas) != 2 {
		t.Fatalf("carpetas = %+v", l.Carpetas)
	}
	raices := g.Raices()
	for i, c := range l.Carpetas {
		if c.Ruta != raices[i] {
			t.Fatalf("Ruta[%d] = %q, se esperaba %q", i, c.Ruta, raices[i])
		}
		if c.Nombre != filepath.Base(raices[i]) {
			t.Fatalf("Nombre[%d] = %q", i, c.Nombre)
		}
	}
}
