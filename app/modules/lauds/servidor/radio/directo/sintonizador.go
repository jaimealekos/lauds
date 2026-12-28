// El sintonizador es una gorrutina por emisora: abre la fuente, mete las
// tramas en el búfer y, si algo falla, espera y vuelve a intentarlo hasta que
// le queda algún oyente o dentro de su vida.
package directo

import (
	"context"
	"math"
	"sync"
	"time"

	"lauds/modules/lauds/servidor/radio/tramas"
)

// maxKbps es cuántos bitrates recientes se guardan para calcular la media.
const maxKbps = 50

// tiempoEstable es cuánto tiene que sonar seguido la fuente para considerar que
// se ha recuperado de verdad y reiniciar el contador de reintentos.
const tiempoEstable = 30 * time.Second

// Estados posibles de conexión.
const (
	estadoConectando   = "conectando"
	estadoSonando      = "sonando"
	estadoReconectando = "reconectando"
	estadoCaida        = "caida"
)

// sintonizador mantiene viva una emisora: su fuente, su búfer y su estado.
type sintonizador struct {
	id       string
	url      string
	g        *Gestor
	buf      *bufer
	ctx      context.Context
	cancelar context.CancelFunc

	mu           sync.Mutex
	conexion     string
	ultimoError  error
	codec        tramas.Codec
	kbps         []int
	oyentes      int
	ultimaSalida time.Time
	creado       time.Time
	desdeEstable time.Time
	caido        bool
	listoHecho   bool
	generacion   uint64

	// listo se cierra con la primera trama; terminado, al acabar el bucle.
	listo     chan struct{}
	terminado chan struct{}
}

// nuevoSintonizador crea el sintonizador todavía sin arrancar.
func nuevoSintonizador(id, url string, g *Gestor) *sintonizador {
	ctx, cancelar := context.WithCancel(context.Background())
	ahora := g.o.Ahora()
	return &sintonizador{
		id:           id,
		url:          url,
		g:            g,
		buf:          nuevoBufer(time.Duration(g.o.MinutosBufer()) * time.Minute),
		ctx:          ctx,
		cancelar:     cancelar,
		conexion:     estadoConectando,
		creado:       ahora,
		ultimaSalida: ahora,
		listo:        make(chan struct{}),
		terminado:    make(chan struct{}),
	}
}

// arrancar lanza el bucle de lectura en su propia gorrutina.
func (s *sintonizador) arrancar() {
	go s.bucle()
}

// bucle abre la fuente y la lee; ante cualquier fallo aplica la espera del
// reintento que toca y vuelve a empezar mientras el contexto siga vivo.
func (s *sintonizador) bucle() {
	defer close(s.terminado)
	ctx := s.ctx
	intento := 0
	for ctx.Err() == nil {
		f, err := s.g.o.Abrir(ctx, s.url)
		if err != nil {
			s.registrarError(err)
			if !s.fallo(ctx, intento) {
				return
			}
			intento++
			continue
		}
		intento = s.leer(ctx, f, intento)
		if ctx.Err() != nil {
			return
		}
		if !s.fallo(ctx, intento) {
			return
		}
		intento++
	}
}

// leer consume elementos de la fuente hasta que falla o se cancela el
// contexto. Devuelve el número de reintento, que solo vuelve a cero tras
// tiempoEstable sonando seguido.
func (s *sintonizador) leer(ctx context.Context, f Fuente, intento int) int {
	defer f.Cerrar()
	codec := f.Codec()
	for ctx.Err() == nil {
		e, err := f.Siguiente()
		if err != nil {
			s.registrarError(err)
			return intento
		}
		if ctx.Err() != nil {
			return intento
		}
		if e.Titulo != "" {
			s.buf.anadirTitulo(e.Titulo)
			if s.g.o.AlTitulo != nil {
				s.g.o.AlTitulo(s.id, e.Titulo, s.g.o.Ahora())
			}
			continue
		}
		if e.Trama != nil {
			s.buf.anotarLlegada(s.g.o.Ahora())
			s.anadirTrama(codec, e.Trama)
			intento = s.actualizarEstable(intento)
		}
	}
	return intento
}

// actualizarEstable devuelve el reintento que toca: cero si la fuente lleva
// tiempoEstable sonando seguido, o el mismo de antes en caso contrario.
func (s *sintonizador) actualizarEstable(intento int) int {
	ahora := s.g.o.Ahora()
	s.mu.Lock()
	if s.desdeEstable.IsZero() {
		s.desdeEstable = ahora
	}
	estable := ahora.Sub(s.desdeEstable) >= tiempoEstable
	s.mu.Unlock()
	if estable {
		return 0
	}
	return intento
}

// fallo pasa a «reconectando» y, cuando se han agotado los reintentos sin oír
// una trama, a «caida», avisando una sola vez por caída. Espera el intervalo
// que toca. Devuelve false si el contexto se canceló durante la espera.
func (s *sintonizador) fallo(ctx context.Context, intento int) bool {
	s.mu.Lock()
	s.desdeEstable = time.Time{}
	avisarCaida := false
	if intento >= len(s.g.o.Reintentos) {
		if !s.caido {
			s.caido = true
			s.conexion = estadoCaida
			avisarCaida = true
		}
	} else {
		s.conexion = estadoReconectando
	}
	s.mu.Unlock()
	if avisarCaida && s.g.o.AlCaer != nil {
		s.g.o.AlCaer(s.id)
	}

	reintentos := s.g.o.Reintentos
	espera := reintentos[len(reintentos)-1]
	if intento < len(reintentos) {
		espera = reintentos[intento]
	}
	temporizador := time.NewTimer(espera)
	defer temporizador.Stop()
	select {
	case <-temporizador.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// anadirTrama guarda una trama y actualiza el estado de conexión; si el codec
// cambió respecto al audio que había, vacía el búfer.
func (s *sintonizador) anadirTrama(codec tramas.Codec, t *tramas.Trama) {
	s.mu.Lock()
	cambio := s.codec != "" && s.codec != codec
	if cambio {
		s.generacion++
	}
	s.codec = codec
	s.conexion = estadoSonando
	s.caido = false
	s.ultimoError = nil
	s.kbps = append(s.kbps, bitrateDeTrama(t))
	if len(s.kbps) > maxKbps {
		n := copy(s.kbps, s.kbps[len(s.kbps)-maxKbps:])
		s.kbps = s.kbps[:n]
	}
	primera := !s.listoHecho
	s.listoHecho = true
	capacidad := time.Duration(s.g.o.MinutosBufer()) * time.Minute
	s.mu.Unlock()

	if cambio {
		s.buf.vaciar()
	}
	s.buf.fijarCapacidad(capacidad)
	s.buf.anadirTrama(t.Datos, t.Duracion)
	if primera {
		close(s.listo)
	}
}

// estado devuelve la foto del sintonizador para un retraso dado. El retraso
// publicado es el efectivo: con el mínimo y el recorte al búfer ya aplicados.
func (s *sintonizador) estado(retraso time.Duration) Estado {
	s.mu.Lock()
	conexion := s.conexion
	codec := s.codec
	kbps := bitrateMedio(s.kbps)
	s.mu.Unlock()
	titulo, disponible, retrasoReal, ok := s.buf.foto(retraso)
	if !ok {
		titulo, disponible, retrasoReal = "", 0, 0
	}
	return Estado{
		Conexion:   conexion,
		Titulo:     titulo,
		Disponible: disponible.Seconds(),
		Codec:      string(codec),
		Bitrate:    kbps,
		Retraso:    retrasoReal.Seconds(),
	}
}

// generacionCodec identifica el codec vigente: cambia al reconectar con otro
// codec, y los oyentes del anterior deben terminar.
func (s *sintonizador) generacionCodec() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.generacion
}

// entrar suma un oyente, con lo que el sintonizador deja de contar para la vida.
func (s *sintonizador) entrar() {
	s.mu.Lock()
	s.oyentes++
	s.mu.Unlock()
}

// salir resta un oyente y anota cuándo se fue el último.
func (s *sintonizador) salir() {
	s.mu.Lock()
	s.oyentes--
	s.ultimaSalida = s.g.o.Ahora()
	s.mu.Unlock()
}

// sinOyentes indica si ahora mismo nadie escucha esta emisora.
func (s *sintonizador) sinOyentes() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.oyentes == 0
}

// momentoSalida es cuándo se fue el último oyente.
func (s *sintonizador) momentoSalida() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ultimaSalida
}

// dioAudio indica si el sintonizador llegó a recibir alguna trama.
func (s *sintonizador) dioAudio() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listoHecho
}

// parar cancela el bucle y espera a que termine.
func (s *sintonizador) parar() {
	s.cancelar()
	<-s.terminado
}

// registrarError guarda el último error de la fuente (lo usa Servir).
func (s *sintonizador) registrarError(err error) {
	s.mu.Lock()
	s.ultimoError = err
	s.mu.Unlock()
}

// bitrateDeTrama calcula los kbps de una trama a partir de sus bytes y duración.
func bitrateDeTrama(t *tramas.Trama) int {
	if t.Duracion <= 0 {
		return 0
	}
	return int(math.Round(float64(len(t.Datos)*8) / (float64(t.Duracion) / float64(time.Second)) / 1000))
}

// bitrateMedio es la media entera de los bitrates dados; 0 si no hay ninguno.
func bitrateMedio(kbps []int) int {
	if len(kbps) == 0 {
		return 0
	}
	suma := 0
	for _, k := range kbps {
		suma += k
	}
	return suma / len(kbps)
}
