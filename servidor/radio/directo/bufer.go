// El búfer guarda en memoria los últimos minutos de audio de un sintonizador,
// medidos en tiempo de audio, junto con los títulos que fueron sonando. Es
// puro: sin red, sin disco ni gorrutinas propias; solo un canal que avisa a
// los oyentes de que se ha cerrado un bloque nuevo.
package directo

import (
	"sync"
	"time"
)

// duracionBloque es el audio que se acumula en el bloque abierto antes de
// cerrarlo y hacerlo visible a los oyentes.
const duracionBloque = 500 * time.Millisecond

// retrasoMinimo es el retraso que se aplica como poco a un oyente: así el
// navegador llena su colchón al arrancar sin esperar a ponerse al día.
const retrasoMinimo = 3 * time.Second

// retrasoMinimoTope acota el mínimo dinámico: una fuente muy a ráfagas no debe
// retrasar al oyente sin límite.
const retrasoMinimoTope = 30 * time.Second

// factorHueco multiplica el mayor hueco reciente entre llegadas de datos para
// deducir el retraso mínimo que hace falta con fuentes a ráfagas.
const factorHueco = 1.5

// ventanaHuecos es cuánto tiempo duran las observaciones de huecos.
const ventanaHuecos = time.Minute

// maxBytesBufer es el tope de bytes que retiene un sintonizador, además del
// tope en tiempo.
const maxBytesBufer = 64 << 20

// bloque es un tramo de audio consecutivo y ya visible del búfer.
type bloque struct {
	seq    int64
	inicio time.Duration
	dur    time.Duration
	datos  []byte
}

// hueco es un hueco observado entre dos llegadas de datos, con el instante en
// que se cerró (el de la llegada que lo reveló).
type hueco struct {
	cuando time.Time
	dur    time.Duration
}

// marcaTitulo asocia un título con el instante de audio en que empezó.
type marcaTitulo struct {
	inicio time.Duration
	titulo string
}

// topeTitulos es el máximo de marcas de título que se guardan: una emisora hostil
// puede cambiarlo sin parar entre un recorte del búfer y el siguiente.
const topeTitulos = 256

// bufer acumula el audio de un sintonizador. El bloque abierto todavía no se
// ve: se cierra al llegar a duracionBloque y pasa a bloques.
type bufer struct {
	mu            sync.Mutex
	bloques       []bloque
	abierto       bloque
	titulos       []marcaTitulo
	fin           time.Duration
	siguienteSeq  int64
	capacidad     time.Duration
	bytes         int64
	minRetraso    time.Duration
	ultimaLlegada time.Time
	hayLlegada    bool
	huecos        []hueco
	aviso         chan struct{}
}

// nuevoBufer crea un búfer vacío que retiene hasta `capacidad` de audio.
func nuevoBufer(capacidad time.Duration) *bufer {
	return &bufer{capacidad: capacidad, minRetraso: retrasoMinimo, aviso: make(chan struct{})}
}

// anotarLlegada registra que han llegado datos y recalcula el retraso mínimo a
// partir del mayor hueco reciente entre llegadas. Con una fuente continua los
// huecos son mínimos y el retraso se queda en retrasoMinimo; con una fuente a
// ráfagas (HLS) el mínimo sube hasta retrasoMinimoTope.
func (b *bufer) anotarLlegada(ahora time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.hayLlegada {
		if g := ahora.Sub(b.ultimaLlegada); g > 0 {
			b.huecos = append(b.huecos, hueco{cuando: ahora, dur: g})
		}
	}
	b.ultimaLlegada = ahora
	b.hayLlegada = true
	b.recalcularMinimo(ahora)
}

// recalcularMinimo descarta los huecos fuera de la ventana y fija el mínimo al
// mayor hueco reciente multiplicado por factorHueco, acotado entre retrasoMinimo
// y retrasoMinimoTope. Hay que tener el mutex.
func (b *bufer) recalcularMinimo(ahora time.Time) {
	limite := ahora.Add(-ventanaHuecos)
	viejos := 0
	for viejos < len(b.huecos) && b.huecos[viejos].cuando.Before(limite) {
		viejos++
	}
	if viejos > 0 {
		n := copy(b.huecos, b.huecos[viejos:])
		b.huecos = b.huecos[:n]
	}
	var mayor time.Duration
	for _, h := range b.huecos {
		if h.dur > mayor {
			mayor = h.dur
		}
	}
	minimo := time.Duration(float64(mayor) * factorHueco)
	if minimo < retrasoMinimo {
		minimo = retrasoMinimo
	}
	if minimo > retrasoMinimoTope {
		minimo = retrasoMinimoTope
	}
	b.minRetraso = minimo
}

// fijarCapacidad cambia la capacidad de retención y aplica el recorte.
func (b *bufer) fijarCapacidad(capacidad time.Duration) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.capacidad = capacidad
	b.recortar()
}

// anadirTrama suma audio al bloque abierto y lo cierra al llegar a
// duracionBloque.
func (b *bufer) anadirTrama(datos []byte, dur time.Duration) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.abierto.datos = append(b.abierto.datos, datos...)
	b.abierto.dur += dur
	if b.abierto.dur >= duracionBloque {
		b.cerrar()
	}
}

// anadirTitulo guarda un título en el tiempo de audio actual, que incluye lo
// acumulado en el bloque abierto.
func (b *bufer) anadirTitulo(titulo string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.titulos = append(b.titulos, marcaTitulo{
		inicio: b.abierto.inicio + b.abierto.dur,
		titulo: titulo,
	})
	if len(b.titulos) > topeTitulos {
		b.titulos = b.titulos[len(b.titulos)-topeTitulos:]
	}
}

// disponible es el audio total que hay ahora mismo en los bloques visibles.
func (b *bufer) disponible() time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.disponibleBloqueado()
}

// disponibleBloqueado es disponible con el mutex ya tomado.
func (b *bufer) disponibleBloqueado() time.Duration {
	if len(b.bloques) == 0 {
		return 0
	}
	return b.fin - b.bloques[0].inicio
}

// posicion devuelve el bloque por el que debe empezar un oyente con `retraso`
// y el retraso real resultante. Aplica el mínimo de retrasoMinimo. Sin audio,
// ok es false.
func (b *bufer) posicion(retraso time.Duration) (seq int64, retrasoReal time.Duration, ok bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.posicionBloqueada(retraso)
}

// posicionBloqueada es posicion con el mutex ya tomado.
func (b *bufer) posicionBloqueada(retraso time.Duration) (int64, time.Duration, bool) {
	if len(b.bloques) == 0 {
		return 0, 0, false
	}
	if retraso < b.minRetraso {
		retraso = b.minRetraso
	}
	if retraso >= b.fin-b.bloques[0].inicio {
		primero := b.bloques[0]
		return primero.seq, b.fin - primero.inicio, true
	}
	objetivo := b.fin - retraso
	for i := range b.bloques {
		if b.bloques[i].inicio >= objetivo {
			return b.bloques[i].seq, b.fin - b.bloques[i].inicio, true
		}
	}
	// El objetivo nunca es anterior al primer bloque, así que no se llega aquí.
	ultimo := b.bloques[len(b.bloques)-1]
	return ultimo.seq, b.fin - ultimo.inicio, true
}

// foto devuelve, con una sola lectura, el título, lo disponible y el retraso
// real (con el mínimo ya aplicado) para un oyente con ese retraso. Sin audio,
// ok es false.
func (b *bufer) foto(retraso time.Duration) (titulo string, disponible, retrasoReal time.Duration, ok bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.bloques) == 0 {
		return "", 0, 0, false
	}
	_, retrasoReal, _ = b.posicionBloqueada(retraso)
	pos := b.fin - retrasoReal
	for _, m := range b.titulos {
		if m.inicio > pos {
			break
		}
		titulo = m.titulo
	}
	return titulo, b.disponibleBloqueado(), retrasoReal, true
}

// bloqueDesde devuelve el bloque con ese seq y el seq del siguiente. Si el seq
// ya se recortó, devuelve el primero disponible. Sin audio, ok es false.
func (b *bufer) bloqueDesde(seq int64) (bloque, int64, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.bloques) == 0 {
		return bloque{}, 0, false
	}
	primero := b.bloques[0].seq
	if seq >= primero {
		if i := seq - primero; i < int64(len(b.bloques)) {
			return b.bloques[i], seq + 1, true
		}
	}
	return b.bloques[0], primero + 1, true
}

// esperar devuelve el canal que se cierra al cerrar el próximo bloque. Hay que
// volver a llamarlo tras cada cierre.
func (b *bufer) esperar() <-chan struct{} {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.aviso
}

// tituloEn devuelve el último título que empezó en o antes de `fin - retraso`;
// vacío si ninguno.
func (b *bufer) tituloEn(retraso time.Duration) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	pos := b.fin - retraso
	titulo := ""
	for _, m := range b.titulos {
		if m.inicio > pos {
			break
		}
		titulo = m.titulo
	}
	return titulo
}

// vaciar deja el búfer como recién creado (cambio de codec al reconectar).
func (b *bufer) vaciar() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.bloques = nil
	b.abierto = bloque{}
	b.titulos = nil
	b.fin = 0
	b.bytes = 0
}

// cerrar hace visible el bloque abierto, anota su fin, avisa a los oyentes y
// empieza uno nuevo. Hay que tener el mutex.
func (b *bufer) cerrar() {
	b.abierto.seq = b.siguienteSeq
	b.siguienteSeq++
	b.fin = b.abierto.inicio + b.abierto.dur
	b.bloques = append(b.bloques, b.abierto)
	b.bytes += int64(len(b.abierto.datos))
	close(b.aviso)
	b.aviso = make(chan struct{})
	b.abierto = bloque{inicio: b.fin}
	b.recortar()
}

// recortar quita los bloques más viejos mientras el audio retenido pase de la
// capacidad en tiempo o de maxBytesBufer en bytes. Pone a cero el bloque que
// descarta para no retener sus datos. Hay que tener el mutex.
func (b *bufer) recortar() {
	for len(b.bloques) > 1 &&
		(b.fin-b.bloques[0].inicio > b.capacidad || b.bytes > maxBytesBufer) {
		b.bytes -= int64(len(b.bloques[0].datos))
		b.bloques[0] = bloque{}
		b.bloques = b.bloques[1:]
	}
	b.recortarTitulos()
}

// recortarTitulos descarta las marcas anteriores a la vigente en el primer
// bloque, que se conserva aunque empezara antes. Hay que tener el mutex.
func (b *bufer) recortarTitulos() {
	if len(b.bloques) == 0 {
		return
	}
	inicio := b.bloques[0].inicio
	conservar := -1
	for i, m := range b.titulos {
		if m.inicio > inicio {
			break
		}
		conservar = i
	}
	if conservar > 0 {
		b.titulos = b.titulos[conservar:]
	}
}
