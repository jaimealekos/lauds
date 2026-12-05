package musicbrainz

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// escribirConFecha crea un fichero de n bytes con esa antigüedad en horas.
func escribirConFecha(t *testing.T, carpeta, nombre string, n, horas int) {
	t.Helper()
	ruta := filepath.Join(carpeta, nombre)
	if err := os.WriteFile(ruta, make([]byte, n), 0o644); err != nil {
		t.Fatal(err)
	}
	momento := time.Now().Add(-time.Duration(horas) * time.Hour)
	if err := os.Chtimes(ruta, momento, momento); err != nil {
		t.Fatal(err)
	}
}

// existe dice si el fichero sigue en la carpeta.
func existe(carpeta, nombre string) bool {
	_, err := os.Stat(filepath.Join(carpeta, nombre))
	return err == nil
}

// D11: salen primero las escritas hace más tiempo, hasta cumplir los dos topes, y
// los temporales de una escritura en curso no se tocan.
func TestPurgarPortadas(t *testing.T) {
	t.Run("por número de ficheros", func(t *testing.T) {
		d := t.TempDir()
		escribirConFecha(t, d, "vieja-250.jpg", 1, 3)
		escribirConFecha(t, d, "marca-250.no", 1, 2)
		escribirConFecha(t, d, "nueva-250.png", 1, 1)
		escribirConFecha(t, d, "x-250.jpg.123.tmp", 1, 9)

		purgarPortadas(d, 2, 1000)
		if existe(d, "vieja-250.jpg") {
			t.Error("la más vieja sigue")
		}
		if !existe(d, "marca-250.no") || !existe(d, "nueva-250.png") {
			t.Error("se borró de más")
		}
		if !existe(d, "x-250.jpg.123.tmp") {
			t.Error("se borró un temporal")
		}
	})

	t.Run("por bytes", func(t *testing.T) {
		d := t.TempDir()
		escribirConFecha(t, d, "vieja-250.jpg", 60, 3)
		escribirConFecha(t, d, "media-250.jpg", 30, 2)
		escribirConFecha(t, d, "nueva-250.jpg", 30, 1)

		purgarPortadas(d, 10, 60)
		if existe(d, "vieja-250.jpg") {
			t.Error("la más vieja sigue")
		}
		if !existe(d, "media-250.jpg") || !existe(d, "nueva-250.jpg") {
			t.Error("se borró de más")
		}
	})

	t.Run("dentro de los topes", func(t *testing.T) {
		d := t.TempDir()
		escribirConFecha(t, d, "una-250.jpg", 10, 1)
		purgarPortadas(d, 1, 10)
		if !existe(d, "una-250.jpg") {
			t.Error("se borró sin pasar del tope")
		}
	})
}

// D11: guardar una portada o una marca aplica el tope de la carpeta.
func TestGuardarAplicaElTopeDePortadas(t *testing.T) {
	mbid := "11111111-1111-1111-1111-111111111111"
	for nombre, guardar := range map[string]func(c *Cliente){
		"portada": func(c *Cliente) { c.guardarPortada(mbid, 250, ".jpg", []byte("JPEG")) },
		"marca":   func(c *Cliente) { c.marcarSinPortada(mbid, 250) },
	} {
		t.Run(nombre, func(t *testing.T) {
			c := clientePara(t, servidorMBVacio(t))
			for i := 0; i < topeFicherosPortadas; i++ {
				if err := os.WriteFile(filepath.Join(c.carpetaPortadas, fmt.Sprintf("r%d-250.no", i)), nil, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			guardar(c)
			entradas, err := os.ReadDir(c.carpetaPortadas)
			if err != nil {
				t.Fatal(err)
			}
			if len(entradas) != topeFicherosPortadas {
				t.Errorf("ficheros = %d, quería %d", len(entradas), topeFicherosPortadas)
			}
		})
	}
}
