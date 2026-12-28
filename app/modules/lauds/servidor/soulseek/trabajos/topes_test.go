package trabajos

import (
	"math"
	"strings"
	"testing"
)

func TestDemasiadosFicherosAbandonaLaFuente(t *testing.T) {
	e := nuevoEntorno(t, func(o *Opciones) { o.MaxFicherosCarpeta = 2 })
	tr := e.crear(e.peticion(fuente("u", `u\Disco`, 100, "01.flac", "02.flac", "03.flac")))
	e.arrancar()
	fin := e.esperarEstado(tr.ID, Fallido)
	if !strings.Contains(fin.Error, "el tope es 2") || e.g.Historial()["u"].Fallos != 1 {
		t.Fatalf("fin = %+v, historial = %+v", fin, e.g.Historial())
	}
}

func TestEnElTopeDeFicherosSeBaja(t *testing.T) {
	e := nuevoEntorno(t, func(o *Opciones) { o.MaxFicherosCarpeta = 2 })
	e.crear(e.peticion(fuente("u", `u\Disco`, 100, "01.flac", "02.flac")))
	e.arrancar()
	e.esperarEncoladas(2)
}

func TestTamanoFueraDelTopeAbandonaLaFuente(t *testing.T) {
	casos := map[string]int64{
		"pasa del tope":   1001,
		"u64 que no cabe": -1,
		"anuncio enorme":  math.MaxInt64,
	}
	for nombre, tamano := range casos {
		t.Run(nombre, func(t *testing.T) {
			e := nuevoEntorno(t, func(o *Opciones) { o.MaxTamanoFichero = 1000 })
			tr := e.crear(e.peticion(fuente("u", `u\Disco`, tamano, "01.flac")))
			e.arrancar()
			fin := e.esperarEstado(tr.ID, Fallido)
			if !strings.Contains(fin.Error, "fuera del tope") || e.g.Historial()["u"].Fallos != 1 {
				t.Fatalf("fin = %+v, historial = %+v", fin, e.g.Historial())
			}
		})
	}
}

// TestSinEspacioFallaSinCulparALaFuente: otra fuente no arreglaría el disco.
func TestSinEspacioFallaSinCulparALaFuente(t *testing.T) {
	e := nuevoEntorno(t, func(o *Opciones) {
		o.EspacioLibre = func(string) (uint64, error) { return 199, nil }
	})
	tr := e.crear(e.peticion(fuente("u", `u\Disco`, 100, "01.flac", "02.flac")))
	e.arrancar()
	fin := e.esperarEstado(tr.ID, Fallido)
	if !strings.Contains(fin.Error, "No hay espacio") || e.g.Historial()["u"].Fallos != 0 {
		t.Fatalf("fin = %+v, historial = %+v", fin, e.g.Historial())
	}
}
