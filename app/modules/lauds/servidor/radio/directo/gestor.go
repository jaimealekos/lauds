// El gestor mantiene un sintonizador por emisora: los crea y reutiliza, aplica
// el tope de emisoras simultáneas y los retira cuando quedan sin oyentes y ha
// pasado el tiempo de búfer. Servir el audio (servir.go) es otra pieza.
package directo

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/radio/tramas"
)

// Valores por defecto de la configuración del gestor.
const (
	maxSintonizadoresPorDefecto = 3
	minutosBuferPorDefecto      = 5
	esperaPrimeraPorDefecto     = 15 * time.Second
)

// vidaCorta es la vida de un sintonizador que nunca llegó a dar audio o que es
// la previa efímera de una emisora del catálogo.
const vidaCorta = 30 * time.Second

// prefijoPreviaVida marca las emisoras de previa del catálogo (radio.go usa el
// mismo prefijo): su sintonizador no debe sobrevivir mucho sin oyentes.
const prefijoPreviaVida = "previa-"

// reintentosPorDefecto es la espera creciente entre reconexiones: 1, 2, 4, 8,
// 15 y 30 s (60 s en total).
var reintentosPorDefecto = []time.Duration{
	1 * time.Second,
	2 * time.Second,
	4 * time.Second,
	8 * time.Second,
	15 * time.Second,
	30 * time.Second,
}

// revisionVida es cada cuánto se revisa la vida de los sintonizadores. Es una
// variable (no constante) para que las pruebas puedan acortarla.
var revisionVida = 10 * time.Second

// Fuente es una conexión abierta a una emisora (radio-origen.Flujo la cumple).
type Fuente interface {
	Siguiente() (tramas.Elemento, error) // bloquea; io.EOF o error al acabar
	Codec() tramas.Codec
	Cerrar()
}

// Opciones configura el gestor. Los campos a cero usan el valor por defecto.
type Opciones struct {
	Abrir             func(ctx context.Context, url string) (Fuente, error)
	MinutosBufer      func() int // lee el ajuste cada vez
	MaxSintonizadores int        // 0 = 3
	Reintentos        []time.Duration
	EsperaPrimera     time.Duration // 0 = 15 s
	AlTitulo          func(id, titulo string, hora time.Time)
	AlCaer            func(id string)
	AlTiempo          func(id string, desde, hasta time.Time)
	Ahora             func() time.Time // nil = time.Now
}

// Estado es la foto pública de un sintonizador.
type Estado struct {
	Conexion   string  `json:"conexion"`   // "conectando" | "sonando" | "reconectando" | "caida"
	Titulo     string  `json:"titulo"`     // el vigente en la posición ahora-retraso
	Disponible float64 `json:"disponible"` // segundos de búfer
	Codec      string  `json:"codec"`
	Bitrate    int     `json:"bitrate"`           // kbps medios de las últimas tramas
	Retraso    float64 `json:"retraso,omitempty"` // segundos reales ya con mínimo y recorte
}

// Gestor reúne los sintonizadores vivos.
type Gestor struct {
	o       Opciones
	mu      sync.Mutex
	sint    map[string]*sintonizador
	cerrado bool
	hecho   chan struct{}
	// vigilanteParado se cierra cuando acaba vigilarVida.
	vigilanteParado chan struct{}
}

// NuevoGestor crea el gestor, rellena los valores por defecto y arranca la
// revisión periódica de la vida de los sintonizadores.
func NuevoGestor(o Opciones) *Gestor {
	if o.MaxSintonizadores <= 0 {
		o.MaxSintonizadores = maxSintonizadoresPorDefecto
	}
	if len(o.Reintentos) == 0 {
		o.Reintentos = reintentosPorDefecto
	}
	if o.EsperaPrimera <= 0 {
		o.EsperaPrimera = esperaPrimeraPorDefecto
	}
	if o.MinutosBufer == nil {
		o.MinutosBufer = func() int { return minutosBuferPorDefecto }
	}
	if o.Ahora == nil {
		o.Ahora = time.Now
	}
	g := &Gestor{o: o, sint: make(map[string]*sintonizador), hecho: make(chan struct{}), vigilanteParado: make(chan struct{})}
	go g.vigilarVida(revisionVida)
	return g
}

// vigilarVida revisa la vida de los sintonizadores cada periodo hasta que el
// gestor se cierra. El periodo se lee al crear el gestor, no en la gorrutina.
func (g *Gestor) vigilarVida(periodo time.Duration) {
	defer close(g.vigilanteParado)
	ticker := time.NewTicker(periodo)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			g.revisarVida()
		case <-g.hecho:
			return
		}
	}
}

// revisarVida retira y para los sintonizadores sin oyentes cuyo último oyente
// se fue hace ya la vida que les toca: MinutosBufer minutos de normal, o
// vidaCorta si es una previa o nunca llegó a dar audio.
func (g *Gestor) revisarVida() {
	limiteLargo := time.Duration(g.o.MinutosBufer()) * time.Minute
	ahora := g.o.Ahora()
	g.mu.Lock()
	var muertos []*sintonizador
	for id, s := range g.sint {
		if !s.sinOyentes() {
			continue
		}
		limite := limiteLargo
		if strings.HasPrefix(id, prefijoPreviaVida) || !s.dioAudio() {
			limite = vidaCorta
		}
		if ahora.Sub(s.momentoSalida()) >= limite {
			delete(g.sint, id)
			muertos = append(muertos, s)
		}
	}
	g.mu.Unlock()
	for _, s := range muertos {
		s.parar()
	}
}

// obtener devuelve el sintonizador de id con el oyente ya apuntado, lo crea si
// no existe o lo reinicia si cambió la url. Aplica el tope, desalojando el más
// antiguo sin oyentes. El oyente se cuenta bajo el mutex del gestor para que
// nadie lo vea sin oyente entre la creación y el uso.
func (g *Gestor) obtener(id, url string) (*sintonizador, error) {
	for {
		g.mu.Lock()
		if g.cerrado {
			g.mu.Unlock()
			return nil, fallo.Nuevo(503, "El servicio de radio está parado")
		}
		if s, ok := g.sint[id]; ok {
			if s.url == url {
				s.entrar()
				g.mu.Unlock()
				return s, nil
			}
			delete(g.sint, id)
			g.mu.Unlock()
			s.parar()
			// Otro puede haber creado el sintonizador o cerrado el gestor
			// mientras se paraba: se vuelve a comprobar desde el principio.
			continue
		}

		if len(g.sint) >= g.o.MaxSintonizadores {
			victima := g.masAntiguoLibre()
			if victima == nil {
				tope := g.o.MaxSintonizadores
				g.mu.Unlock()
				return nil, fallo.Nuevo(503, fmt.Sprintf(
					"Ya hay %d emisoras sonando a la vez en lauds: para alguna antes de poner otra", tope))
			}
			delete(g.sint, victima.id)
			g.mu.Unlock()
			victima.parar()
			continue
		}

		s := nuevoSintonizador(id, url, g)
		g.sint[id] = s
		s.entrar()
		g.mu.Unlock()
		s.arrancar()
		return s, nil
	}
}

// masAntiguoLibre devuelve el sintonizador sin oyentes cuyo último oyente se
// fue antes; nil si todos tienen. Hay que tener el mutex.
func (g *Gestor) masAntiguoLibre() *sintonizador {
	var victima *sintonizador
	for _, s := range g.sint {
		if !s.sinOyentes() {
			continue
		}
		if victima == nil || s.momentoSalida().Before(victima.momentoSalida()) {
			victima = s
		}
	}
	return victima
}

// Estado devuelve la foto del sintonizador de id para el retraso dado; false si
// no existe.
func (g *Gestor) Estado(id string, retraso time.Duration) (Estado, bool) {
	g.mu.Lock()
	s, ok := g.sint[id]
	g.mu.Unlock()
	if !ok {
		return Estado{}, false
	}
	return s.estado(retraso), true
}

// Parar detiene y olvida el sintonizador de id (si existe).
func (g *Gestor) Parar(id string) {
	g.mu.Lock()
	s, ok := g.sint[id]
	if ok {
		delete(g.sint, id)
	}
	g.mu.Unlock()
	if ok {
		s.parar()
	}
}

// Cerrar detiene todos los sintonizadores.
func (g *Gestor) Cerrar() {
	g.mu.Lock()
	if g.cerrado {
		g.mu.Unlock()
		return
	}
	g.cerrado = true
	close(g.hecho)
	vivos := make([]*sintonizador, 0, len(g.sint))
	for _, s := range g.sint {
		vivos = append(vivos, s)
	}
	g.sint = make(map[string]*sintonizador)
	g.mu.Unlock()
	for _, s := range vivos {
		s.parar()
	}
}
