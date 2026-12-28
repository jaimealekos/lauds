package directo

import (
	"testing"
	"time"
)

// tramaDur es la duración de una trama AAC ADTS a 48 kHz (1024 muestras).
const tramaDur = 1024 * time.Second / 48000

// llenar añade tramas de `dur` hasta que el tiempo de audio (incluido el
// bloque abierto) llegue a `hasta`.
func llenar(b *bufer, hasta, dur time.Duration) {
	for b.fin+b.abierto.dur < hasta {
		b.anadirTrama([]byte{0}, dur)
	}
}

// Criterio 1: 10 min de tramas de 21,333 ms con capacidad de 5 min dejan entre
// 299,5 y 300 s disponibles y el primer bloque empieza pasados los 5 min.
func TestBuferCriterio1DiezMinutos(t *testing.T) {
	b := nuevoBufer(5 * time.Minute)
	llenar(b, 10*time.Minute, tramaDur)

	disp := b.disponible()
	if disp < 2995*time.Second/10 || disp > 300*time.Second {
		t.Fatalf("disponible = %v, se esperaba entre 299,5 y 300 s", disp)
	}
	if b.bloques[0].inicio < 5*time.Minute {
		t.Fatalf("el primer bloque empieza en %v, se esperaba ≥ 5 min", b.bloques[0].inicio)
	}
}

// Criterio 2: el retraso 0 se sube a 3 s, el de 60 s se respeta (± un bloque) y
// uno mayor que lo disponible cae al primer bloque.
func TestBuferCriterio2Posicion(t *testing.T) {
	b := nuevoBufer(5 * time.Minute)
	llenar(b, 10*time.Minute, tramaDur)
	bloque := b.bloques[0].dur

	if _, real, ok := b.posicion(0); !ok || real <= retrasoMinimo-bloque || real > retrasoMinimo {
		t.Fatalf("retraso real con 0 = %v, se esperaba ≈ 3 s", real)
	}
	if _, real, ok := b.posicion(60 * time.Second); !ok || real < 60*time.Second-bloque || real > 60*time.Second {
		t.Fatalf("retraso real con 60 s = %v, se esperaba ≈ 60 s", real)
	}
	seq, _, ok := b.posicion(999 * time.Second)
	if !ok || seq != b.bloques[0].seq {
		t.Fatalf("posicion(999 s) = %d, se esperaba el primero %d", seq, b.bloques[0].seq)
	}
}

// Criterio 3: con títulos «A» a 10 s y «B» a 70 s y fin a 100 s, el retraso
// 50 s ve «A» y el de 10 s ve «B».
func TestBuferCriterio3Titulos(t *testing.T) {
	b := nuevoBufer(time.Hour)
	const trama = 250 * time.Millisecond // dos por bloque: fin en múltiplos de 500 ms

	llenar(b, 10*time.Second, trama)
	b.anadirTitulo("A")
	llenar(b, 70*time.Second, trama)
	b.anadirTitulo("B")
	llenar(b, 100*time.Second, trama)

	if got := b.tituloEn(50 * time.Second); got != "A" {
		t.Errorf("título con retraso 50 s = %q, se esperaba «A»", got)
	}
	if got := b.tituloEn(10 * time.Second); got != "B" {
		t.Errorf("título con retraso 10 s = %q, se esperaba «B»", got)
	}
}

// El retraso mínimo sube con el mayor hueco reciente entre llegadas: una fuente
// continua lo deja en 3 s y una a ráfagas de 10 s lo sube a 15 s, con tope.
func TestBuferRetrasoMinimoPorHuecos(t *testing.T) {
	continua := nuevoBufer(time.Hour)
	base := time.Unix(1000, 0)
	t0 := base
	for i := 0; i < 100; i++ {
		continua.anotarLlegada(t0)
		t0 = t0.Add(tramaDur)
	}
	if got := continua.minRetraso; got != retrasoMinimo {
		t.Fatalf("fuente continua: minRetraso = %v, se esperaba %v", got, retrasoMinimo)
	}

	rafagas := nuevoBufer(time.Hour)
	t1 := base
	for i := 0; i < 50; i++ {
		rafagas.anotarLlegada(t1)
		t1 = t1.Add(tramaDur)
	}
	t1 = t1.Add(10*time.Second - tramaDur)
	rafagas.anotarLlegada(t1)
	if got := rafagas.minRetraso; got != 15*time.Second {
		t.Fatalf("fuente a ráfagas de 10 s: minRetraso = %v, se esperaba 15 s", got)
	}

	t1 = t1.Add(25 * time.Second)
	rafagas.anotarLlegada(t1)
	if got := rafagas.minRetraso; got != retrasoMinimoTope {
		t.Fatalf("hueco enorme: minRetraso = %v, se esperaba el tope %v", got, retrasoMinimoTope)
	}
}

// El tope en bytes recorta aunque no se pase la capacidad en tiempo.
func TestBuferRecortePorBytes(t *testing.T) {
	b := nuevoBufer(time.Hour)
	relleno := make([]byte, 8<<20)
	for i := 0; i < 9; i++ {
		b.anadirTrama(relleno, duracionBloque)
	}

	if b.bytes > int64(maxBytesBufer) {
		t.Fatalf("bytes retenidos = %d, se esperaba ≤ %d", b.bytes, maxBytesBufer)
	}
	if len(b.bloques) != 8 {
		t.Fatalf("bloques retenidos = %d, se esperaban 8 tras el tope de bytes", len(b.bloques))
	}
}

// Al recortar, el bloque que se descarta se pone a cero para no retener sus
// datos en el array subyacente.
func TestBuferRecortePoneACero(t *testing.T) {
	b := nuevoBufer(0)
	b.bloques = make([]bloque, 0, 8)
	b.anadirTrama([]byte{1, 2, 3}, duracionBloque)
	fondo := b.bloques[:cap(b.bloques)]
	b.anadirTrama([]byte{4, 5, 6}, duracionBloque)

	if fondo[0].datos != nil || fondo[0].seq != 0 || fondo[0].inicio != 0 || fondo[0].dur != 0 {
		t.Fatalf("el bloque recortado no se puso a cero: %+v", fondo[0])
	}
}

// bloqueDesde indexa por seq - bloques[0].seq: un seq futuro no debe confundirse
// con un bloque real.
func TestBuferBloqueDesdeIndexado(t *testing.T) {
	b := nuevoBufer(time.Hour)
	for i := 0; i < 3; i++ {
		b.anadirTrama([]byte{byte(i)}, duracionBloque)
	}

	for _, seq := range []int64{0, 1, 2} {
		bl, sig, ok := b.bloqueDesde(seq)
		if !ok || bl.seq != seq || sig != seq+1 {
			t.Fatalf("bloqueDesde(%d) = %d/%d/%v", seq, bl.seq, sig, ok)
		}
	}
	bl, sig, ok := b.bloqueDesde(99)
	if !ok || bl.seq != 0 || sig != 1 {
		t.Fatalf("bloqueDesde(99) = %d/%d/%v, se esperaba el primero", bl.seq, sig, ok)
	}
}

// Un seq ya recortado salta al primer bloque disponible y el título vigente de
// ese primer bloque sobrevive al recorte.
func TestBuferRecorte(t *testing.T) {
	b := nuevoBufer(2 * time.Second)
	b.anadirTrama([]byte{0}, time.Second)
	b.anadirTitulo("A")
	for i := 0; i < 10; i++ {
		b.anadirTrama([]byte{0}, time.Second)
	}

	bl, sig, ok := b.bloqueDesde(0)
	if !ok {
		t.Fatal("bloqueDesde(0) no devolvió bloque")
	}
	if bl.seq != b.bloques[0].seq {
		t.Fatalf("bloqueDesde(0) = seq %d, se esperaba el primero %d", bl.seq, b.bloques[0].seq)
	}
	if sig != bl.seq+1 {
		t.Fatalf("siguienteSeq = %d, se esperaba %d", sig, bl.seq+1)
	}
	if got := b.tituloEn(0); got != "A" {
		t.Errorf("título vigente tras el recorte = %q, se esperaba «A»", got)
	}
}

// esperar avisa justo al cerrar un bloque y entrega un canal nuevo y abierto.
func TestBuferEsperar(t *testing.T) {
	b := nuevoBufer(time.Hour)
	ch := b.esperar()
	select {
	case <-ch:
		t.Fatal("el canal se cerró antes de cerrar ningún bloque")
	default:
	}

	b.anadirTrama([]byte{0}, duracionBloque)
	select {
	case <-ch:
	default:
		t.Fatal("el canal no se cerró al cerrar un bloque")
	}

	nuevo := b.esperar()
	select {
	case <-nuevo:
		t.Fatal("el canal nuevo ya estaba cerrado")
	default:
	}
}

// vaciar no reinicia la secuencia: los bloques nuevos siguen la numeración
// para que los oyentes viejos no confundan un bloque nuevo con uno ya leído.
func TestBuferVaciarConservaSeq(t *testing.T) {
	b := nuevoBufer(time.Hour)
	b.anadirTrama([]byte{0}, duracionBloque) // bloque seq 0
	b.anadirTrama([]byte{0}, duracionBloque) // bloque seq 1
	b.vaciar()
	b.anadirTrama([]byte{0}, duracionBloque) // debe ser seq 2

	if got := b.bloques[0].seq; got != 2 {
		t.Fatalf("seq tras vaciar = %d, se esperaba 2", got)
	}
}

// vaciar deja el búfer sin audio, sin posición ni títulos.
func TestBuferVaciar(t *testing.T) {
	b := nuevoBufer(time.Hour)
	b.anadirTrama([]byte{1, 2, 3}, duracionBloque)
	b.anadirTitulo("A")
	b.vaciar()

	if disp := b.disponible(); disp != 0 {
		t.Errorf("disponible tras vaciar = %v, se esperaba 0", disp)
	}
	if _, _, ok := b.posicion(0); ok {
		t.Error("posicion devolvió ok con el búfer vacío")
	}
	if _, _, ok := b.bloqueDesde(0); ok {
		t.Error("bloqueDesde devolvió ok con el búfer vacío")
	}
	if got := b.tituloEn(0); got != "" {
		t.Errorf("título tras vaciar = %q, se esperaba vacío", got)
	}
}

// D6: una emisora que cambia de título sin parar no hace crecer las marcas; se
// quedan las más nuevas.
func TestTitulosConTope(t *testing.T) {
	b := &bufer{}
	b.anadirTitulo("primero")
	for i := 0; i < topeTitulos; i++ {
		b.anadirTitulo("relleno")
	}
	b.anadirTitulo("último")
	if len(b.titulos) != topeTitulos {
		t.Fatalf("marcas = %d, quería %d", len(b.titulos), topeTitulos)
	}
	if b.titulos[0].titulo == "primero" {
		t.Error("la marca más vieja no se descartó")
	}
	if got := b.tituloEn(0); got != "último" {
		t.Errorf("título vigente = %q", got)
	}
}
