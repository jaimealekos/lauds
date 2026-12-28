package trabajos

import (
	"context"
	"reflect"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/soulseek/descargas"
)

func TestResumirEsperaElegidaLaMasAdelantada(t *testing.T) {
	casos := []struct {
		nombre  string
		ests    []descargas.Instantanea
		detalle string
		puesto  int // -1 = sin puesto
		motivo  string
	}{
		{"sin detalle", []descargas.Instantanea{{Fase: descargas.EnCola}}, "", -1, ""},
		{"solo conectando", []descargas.Instantanea{{Espera: descargas.EsperaConectando}}, "conectando", -1, ""},
		{"desconectado pierde ante indirecta", []descargas.Instantanea{
			{Espera: descargas.EsperaDesconectado}, {Espera: descargas.EsperaIndirecta}}, "indirecta", -1, ""},
		{"cola sin puesto", []descargas.Instantanea{{Espera: descargas.EsperaEnCola, Puesto: -1}}, "cola", -1, ""},
		{"cola con el menor puesto", []descargas.Instantanea{
			{Espera: descargas.EsperaEnCola, Puesto: 9}, {Espera: descargas.EsperaEnCola, Puesto: 3},
			{Espera: descargas.EsperaEnCola, Puesto: -1}}, "cola", 3, ""},
		{"rechazada con motivo", []descargas.Instantanea{
			{Espera: descargas.EsperaRechazada, Motivo: "Too many files"}, {Espera: descargas.EsperaConectando}},
			"rechazada", -1, "Too many files"},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			espera := resumirEspera(c.ests)
			if c.detalle == "" {
				if espera != nil {
					t.Fatalf("espera = %+v, se esperaba nil", espera)
				}
				return
			}
			if espera == nil || espera.Detalle != c.detalle || espera.Motivo != c.motivo {
				t.Fatalf("espera = %+v, se esperaba %s/%q", espera, c.detalle, c.motivo)
			}
			if c.puesto < 0 && espera.Puesto != nil || c.puesto >= 0 && (espera.Puesto == nil || *espera.Puesto != c.puesto) {
				t.Fatalf("puesto = %v, se esperaba %d", espera.Puesto, c.puesto)
			}
		})
	}
}

func TestResumirSoloEsperaSinBytes(t *testing.T) {
	conBytes := []descargas.Instantanea{{Espera: descargas.EsperaEnCola, Puesto: 2}, {Fase: descargas.Descargando, PrimerByte: time.Now()}}
	if f := resumir(conBytes, []int64{1, 1}); f.espera != nil {
		t.Fatalf("con bytes recibidos no hay espera: %+v", f.espera)
	}
	f := resumir([]descargas.Instantanea{{Espera: descargas.EsperaEnCola, Puesto: 2}}, []int64{1})
	if f.espera == nil || f.espera.Detalle != "cola" {
		t.Fatalf("espera = %+v, se esperaba cola", f.espera)
	}
}

// TestActualizarProgresoVuelcaYLimpiaLaEspera: la espera sale con Desde =
// inicio de la fuente y desaparece en cuanto llegan bytes.
func TestActualizarProgresoVuelcaYLimpiaLaEspera(t *testing.T) {
	e := nuevoEntorno(t, nil)
	inicio := time.Date(2026, 10, 9, 12, 0, 0, 0, time.UTC)
	r := &registro{inicioFuente: inicio}
	r.Trabajo.Estado = Esperando

	esperando := resumir([]descargas.Instantanea{{Fase: descargas.EnCola, Espera: descargas.EsperaEnCola, Puesto: 5}}, []int64{10})
	e.g.actualizarProgreso(context.Background(), r, esperando, nil, inicio.Add(time.Minute))
	if r.Trabajo.Espera == nil || r.Trabajo.Espera.Detalle != "cola" || r.Trabajo.Espera.Desde != inicio.Unix() {
		t.Fatalf("Espera = %+v, se esperaba cola con Desde = inicio de la fuente", r.Trabajo.Espera)
	}
	if p := r.Trabajo.Espera.Puesto; p == nil || *p != 5 {
		t.Fatalf("Puesto = %v, se esperaba 5", p)
	}

	conBytes := resumir([]descargas.Instantanea{{Fase: descargas.Descargando, PrimerByte: inicio, Bytes: 4}}, []int64{10})
	e.g.actualizarProgreso(context.Background(), r, conBytes, nil, inicio.Add(2*time.Minute))
	if r.Trabajo.Espera != nil {
		t.Fatalf("Espera = %+v, se esperaba nil con bytes recibidos", r.Trabajo.Espera)
	}
}

// TestFicherosDeEstadoVuelcaLaDescarga (T67): la lista del trabajo se cruza con
// las descargas vivas y cada fichero sale con su estado, bytes y puesto.
func TestFicherosDeEstadoVuelcaLaDescarga(t *testing.T) {
	lista := []ficheroLista{
		{RutaRed: `u\D\01.flac`, Tamano: 1000},
		{RutaRed: `u\D\02.flac`, Tamano: 1000},
		{RutaRed: `u\D\03.flac`, Tamano: 1000},
	}
	ests := []descargas.Instantanea{
		{RutaRed: `u\D\01.flac`, Fase: descargas.Descargando, Bytes: 250, Total: 1000, Puesto: -1},
		{RutaRed: `u\D\02.flac`, Fase: descargas.EnCola, Total: -1, Puesto: 4},
	}
	quiero := []Fichero{
		{Ruta: `u\D\01.flac`, Total: 1000, Bytes: 250, Estado: "descargando", Posicion: 0},
		{Ruta: `u\D\02.flac`, Total: 1000, Bytes: 0, Estado: "en-cola", Posicion: 4},
		{Ruta: `u\D\03.flac`, Total: 1000, Bytes: 0, Estado: "en-cola", Posicion: 0},
	}
	if got := ficherosDeEstado(lista, ests); !reflect.DeepEqual(got, quiero) {
		t.Fatalf("ficherosDeEstado = %+v, quiero %+v", got, quiero)
	}
}

// TestMarcarFicherosNoCompletosSoloPisaLosVivos (T67): al cancelar o fallar el
// trabajo, los ficheros completos o ya rechazados/agotados conservan su estado.
func TestMarcarFicherosNoCompletosSoloPisaLosVivos(t *testing.T) {
	nuevo := func() Trabajo {
		return Trabajo{Ficheros: []Fichero{
			{Ruta: "hecho", Estado: "completa"},
			{Ruta: "vivo", Estado: "descargando"},
			{Ruta: "rechazado", Estado: "rechazada"},
			{Ruta: "agotado", Estado: "agotada"},
		}}
	}
	fallido := nuevo()
	marcarFicherosFallidos(&fallido)
	if fallido.Ficheros[0].Estado != "completa" || fallido.Ficheros[1].Estado != "fallida" ||
		fallido.Ficheros[2].Estado != "rechazada" || fallido.Ficheros[3].Estado != "agotada" {
		t.Fatalf("al fallar: %+v", fallido.Ficheros)
	}
	cancelado := nuevo()
	marcarFicherosCancelados(&cancelado)
	if cancelado.Ficheros[0].Estado != "completa" || cancelado.Ficheros[1].Estado != "cancelada" ||
		cancelado.Ficheros[2].Estado != "rechazada" || cancelado.Ficheros[3].Estado != "agotada" {
		t.Fatalf("al cancelar: %+v", cancelado.Ficheros)
	}
}
