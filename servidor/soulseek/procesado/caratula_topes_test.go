package procesado

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// ponerImagenDe deja un PNG válido de ese lado estirado hasta tamano bytes.
func ponerImagenDe(t *testing.T, carpeta, nombre string, lado int, tamano int64) {
	t.Helper()
	ponerImagen(t, carpeta, nombre, lado)
	if err := os.Truncate(filepath.Join(carpeta, nombre), tamano); err != nil {
		t.Fatal(err)
	}
}

func TestCaratulaConHTMLSeSalta(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "cover.jpg"), []byte("<html><script>x</script></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := mejorImagenDeCarpeta(dir); ok {
		t.Fatal("un HTML no es una carátula")
	}
	ponerImagen(t, dir, "folder.png", 100)
	e, ok := mejorImagenDeCarpeta(dir)
	if !ok || e.Caratula.Ruta != "folder.png" || e.Mime != "image/png" {
		t.Fatalf("elegida = %+v, %v", e.Caratula, ok)
	}
}

func TestCaratulaIncrustadaConHTMLSeSalta(t *testing.T) {
	l := lectorFalso{incrustada: map[string][]byte{"01.flac": []byte("<html></html>")}}
	e := ElegirCaratula(context.Background(), t.TempDir(), []string{"01.flac"}, "", Opciones{Lector: l})
	if e.Caratula.Origen != OrigenNinguna {
		t.Fatalf("elegida = %+v", e.Caratula)
	}
}

func TestCaratulaPropiaConHTMLSeSalta(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, NombreCaratulaPropia+".jpg"), []byte("<html></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if e, ok := caratulaPropiaDeCarpeta(dir); ok {
		t.Fatalf("elegida = %+v", e.Caratula)
	}
}

func TestCaratulaPasadaDelTopeSeSalta(t *testing.T) {
	dir := t.TempDir()
	ponerImagenDe(t, dir, "cover.png", 1200, topeImagenCaratula+1)
	ponerImagen(t, dir, "folder.png", 100)
	e, ok := mejorImagenDeCarpeta(dir)
	if !ok || e.Caratula.Ruta != "folder.png" {
		t.Fatalf("elegida = %+v, %v", e.Caratula, ok)
	}
}

// TestCaratulaEnElTopeSigueValiendo: el tope no recorta una imagen legítima.
func TestCaratulaEnElTopeSigueValiendo(t *testing.T) {
	dir := t.TempDir()
	ponerImagenDe(t, dir, "cover.png", 1200, topeImagenCaratula)
	e, ok := mejorImagenDeCarpeta(dir)
	if !ok || e.Caratula.Ancho != 1200 || len(e.Datos) != topeImagenCaratula {
		t.Fatalf("elegida = %+v, %d bytes, %v", e.Caratula, len(e.Datos), ok)
	}
}

// TestCaratulaLeeSoloLaGanadora: de cinco candidatas solo entra en memoria una.
func TestCaratulaLeeSoloLaGanadora(t *testing.T) {
	const tamano = 8 << 20
	dir := t.TempDir()
	for i, nombre := range []string{"a.png", "b.png", "c.png", "d.png", "e.png"} {
		ponerImagenDe(t, dir, nombre, 100+i, tamano)
	}
	var antes, despues runtime.MemStats
	runtime.ReadMemStats(&antes)
	e, ok := mejorImagenDeCarpeta(dir)
	runtime.ReadMemStats(&despues)
	if !ok || e.Caratula.Ruta != "e.png" || len(e.Datos) != tamano {
		t.Fatalf("elegida = %+v, %d bytes, %v", e.Caratula, len(e.Datos), ok)
	}
	if reservado := despues.TotalAlloc - antes.TotalAlloc; reservado > 2*tamano {
		t.Fatalf("se reservaron %d bytes para una imagen de %d", reservado, tamano)
	}
}
