package trabajos

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/soulseek/descargas"
)

// ventanaTraficoPrueba es el umbral que usan las pruebas para decidir si los
// bytes recibidos son recientes.
const ventanaTraficoPrueba = time.Minute

// TestHayTraficoConDescargaEnMarcha: un trabajo que baja sin puesto de cola
// cuenta como actividad.
func TestHayTraficoConDescargaEnMarcha(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.crear(e.peticion(fuente("a", `a\D`, 100, "01.flac")))
	e.arrancar()
	e.primeraViva("a").fijar(func(i *descargas.Instantanea) {
		i.Fase, i.Bytes, i.PrimerByte = descargas.Descargando, 50, e.reloj.Ahora()
	})
	esperar(t, "descargando sin cola", func() bool {
		x := e.trabajo(tr.ID)
		return x.Estado == Descargando && x.PosicionCola == nil
	})
	if !e.g.HayTrafico(ventanaTraficoPrueba) {
		t.Fatal("una descarga en marcha debe contar como tráfico")
	}
}

// TestHayTraficoFalsoEnColaAjena: un trabajo que espera en la cola de otro
// usuario solo cuenta mientras los bytes sean recientes.
func TestHayTraficoFalsoEnColaAjena(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.crear(e.peticion(fuente("a", `a\D`, 100, "01.flac", "02.flac")))
	e.arrancar()
	e.esperarEncoladas(2)
	vivas := e.desc.copiaVivas()
	vivas[0].fijar(func(i *descargas.Instantanea) {
		i.Fase, i.Bytes, i.PrimerByte = descargas.Completa, 100, e.reloj.Ahora()
	})
	vivas[1].fijar(func(i *descargas.Instantanea) { i.Fase, i.Puesto = descargas.EnCola, 1043 })
	esperar(t, "descargando con cola ajena", func() bool {
		x := e.trabajo(tr.ID)
		return x.Estado == Descargando && x.PosicionCola != nil && *x.PosicionCola == 1043
	})
	if !e.g.HayTrafico(ventanaTraficoPrueba) {
		t.Fatal("los bytes recién recibidos deben contar como tráfico")
	}
	e.reloj.Avanzar(ventanaTraficoPrueba)
	time.Sleep(20 * time.Millisecond)
	if e.g.HayTrafico(ventanaTraficoPrueba) {
		t.Fatal("sin bytes recientes, esperar en una cola ajena no debe contar")
	}
}

// TestHayTraficoFalsoConDescargandoSinColaNiBytes: el estado «descargando» se
// queda pegado con el primer byte de cualquier fichero. Sin bytes recientes y
// sin ninguna descarga en Fase Descargando, no es tráfico.
func TestHayTraficoFalsoConDescargandoSinColaNiBytes(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.crear(e.peticion(fuente("a", `a\D`, 100, "01.flac", "02.flac")))
	e.arrancar()
	e.esperarEncoladas(2)
	vivas := e.desc.copiaVivas()
	vivas[0].fijar(func(i *descargas.Instantanea) {
		i.Fase, i.Bytes, i.PrimerByte = descargas.Completa, 100, e.reloj.Ahora()
	})
	vivas[1].fijar(func(i *descargas.Instantanea) { i.Fase, i.Puesto = descargas.EnCola, -1 })
	esperar(t, "descargando sin puesto", func() bool {
		x := e.trabajo(tr.ID)
		return x.Estado == Descargando && x.PosicionCola == nil
	})
	e.reloj.Avanzar(ventanaTraficoPrueba)
	time.Sleep(20 * time.Millisecond)
	if e.g.HayTrafico(ventanaTraficoPrueba) {
		t.Fatal("el estado «descargando» pegado no debe contar sin bytes recientes")
	}
}

// TestEsperaRedEnElResumen: la API marca los trabajos pendientes mientras la
// red está parada y lo desmarca al reanudarla.
func TestEsperaRedEnElResumen(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.crear(e.peticion(fuente("a", `a\D`, 100, "01.flac")))
	if e.trabajo(tr.ID).EsperaRed {
		t.Fatal("sin la red parada, EsperaRed debe ser false")
	}
	e.g.PausarRed()
	x := e.trabajo(tr.ID)
	if !x.EsperaRed {
		t.Fatalf("con la red parada, EsperaRed debe ser true: %+v", x)
	}
	datos, err := json.Marshal(x)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(datos), `"esperaRed":true`) {
		t.Fatalf("el JSON no lleva esperaRed: %s", datos)
	}
	e.g.ReanudarRed()
	if e.trabajo(tr.ID).EsperaRed {
		t.Fatal("al reanudar la red, EsperaRed debe volver a false")
	}
}

// TestPausarRedNoFallaYReanuda: al cortar la red, el trabajo en cola no queda
// fallido ni se relanza; al reanudar, se vuelve a pedir.
func TestPausarRedNoFallaYReanuda(t *testing.T) {
	e := nuevoEntorno(t, nil)
	tr := e.crear(e.peticion(fuente("a", `a\D`, 100, "01.flac")))
	e.arrancar()
	d := e.primeraViva("a")
	d.fijar(func(i *descargas.Instantanea) { i.Espera, i.Puesto = descargas.EsperaEnCola, 3 })
	esperar(t, "en cola ajena", func() bool {
		x := e.trabajo(tr.ID)
		return x.Estado == Esperando && x.PosicionCola != nil && *x.PosicionCola == 3
	})

	e.g.PausarRed()
	esperar(t, "descarga cancelada al pausar", func() bool {
		select {
		case <-d.Hecho():
			return true
		default:
			return false
		}
	})

	// Mucho más que el tope de «sin empezar»: parado, no falla ni reencola.
	e.reloj.Avanzar(TopeSinEmpezar + time.Minute)
	time.Sleep(30 * time.Millisecond)
	if x := e.trabajo(tr.ID); x.Estado == Fallido {
		t.Fatalf("el trabajo en cola no debe quedar fallido: %+v", x)
	}
	if n := e.desc.numEncoladas(); n != 1 {
		t.Fatalf("con la red parada no debe reencolar: %d encoladas", n)
	}

	e.g.ReanudarRed()
	e.esperarEncoladas(2)
	if x := e.trabajo(tr.ID); x.Estado == Fallido || x.Intento != 1 {
		t.Fatalf("al reanudar debe retomarse sin fallar: %+v", x)
	}
}
