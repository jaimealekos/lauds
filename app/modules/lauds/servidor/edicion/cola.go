// La cola de la edición instantánea: el disco manda y Plex se pone al día
// detrás. Mover y renombrar solo retienen el turno mientras tocan el disco;
// después la operación queda «asentando» y un único trabajador junta todas las
// que esperan en un lote para confirmarlas por datos.
//
// Lo que no se puede confirmar ahora se aparta (ver apartarGrupo): conserva capa
// y foto, se ve en su operación y no retiene ni al trabajador ni a las escrituras.
// Una operación que reutiliza rutas de lo pendiente de forma no lineal espera a
// que se asiente antes de tocar el disco (ver choque), de modo que el trabajador
// solo ve cadenas que se pueden componer.
//
// Las operaciones sin confirmar se guardan en DATA_DIR/edicion/pendientes.json,
// con su foto de identidad y su mapa viejo → nuevo, para poder retomarlas tras
// un reinicio. Un fichero ilegible se aparta con sufijo y no se arranca a
// ciegas. `decidir` es el único sitio que juzga lo guardado contra el disco.
package edicion

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"lauds/modules/lauds/servidor/disco"
	"lauds/modules/lauds/servidor/edicion/identidad"
	"lauds/modules/lauds/servidor/edicion/plexed"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/indice"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/web"
)

const (
	// ficheroPendientes es donde se guardan las operaciones sin confirmar.
	ficheroPendientes = "pendientes.json"
	// mensajeDescartada es el error con que cierra una operación descartada a mano.
	mensajeDescartada = "Descartada a mano: el disco se queda como está, pero las estrellas y listas que Plex hubiera perdido no se han devuelto"
	// intervaloConfirmar es lo que se espera entre dos comprobaciones de Plex
	// en el camino rápido.
	intervaloConfirmar = time.Second
	// plazoConfirmar es el tope del camino rápido: si Plex no ha asentado el
	// cambio en este tiempo, se sigue el camino lento.
	plazoConfirmar = 30 * time.Second
	// topeDiscosConfirmar es el máximo de discos de un lote para intentar el
	// camino rápido; por encima se va directo al lento.
	topeDiscosConfirmar = 200
	// esperaReindexar es lo que se agrupan las reconstrucciones de la cola: se
	// espera a que no llegue otra y se hace una sola construcción.
	esperaReindexar = 5 * time.Second
)

// reintentosPlex es la espera entre intentos cuando Plex no responde: 5 s,
// 30 s, 2 min y luego cada 10 min.
var reintentosPlex = []time.Duration{5 * time.Second, 30 * time.Second, 2 * time.Minute, 10 * time.Minute}

// capaRutas es lo que la cola usa del índice para apuntar, confirmar o
// descartar cambios de ruta. Lo cumple *indice.Almacen; las pruebas lo
// sustituyen por un doble.
type capaRutas interface {
	ApuntarRutas(s plex.Servidor, seccion int64, cambios []indice.CambioRuta) error
	ConfirmarRutas(s plex.Servidor, seccion int64, operaciones []string) error
	DescartarRutas(s plex.Servidor, seccion int64, operaciones []string) error
}

// pendiente es una operación que ya tocó el disco y aún no está confirmada. Se
// guarda tal cual (menos los campos privados) para poder retomarla al arrancar.
type pendiente struct {
	ID        string            `json:"id"`
	Tipo      string            `json:"tipo"`
	Usuario   string            `json:"usuario"`
	Seccion   int64             `json:"seccion"`
	Maquina   string            `json:"maquina"`
	Foto      *identidad.Foto   `json:"foto,omitempty"`
	Mapa      map[string]string `json:"mapa"`
	Carpetas  []string          `json:"carpetas,omitempty"`
	Detalle   json.RawMessage   `json:"detalle,omitempty"`
	Inversa   []Paso            `json:"inversa,omitempty"`
	Causa     string            `json:"causa,omitempty"` // fallo a medias del disco
	Secuencia int64             `json:"secuencia"`       // orden de llegada persistido
	// Descartar marca una operación que no llegó al disco y cuya capa no se
	// pudo retirar: se vuelve a intentar en cada arranque.
	Descartar bool `json:"descartar,omitempty"`

	// cobrado dice si esta operación ya sumó uno a r.fondo.
	cobrado bool
	// apartada: está en cola.apartadas. No se persiste: al arrancar todo se vuelve
	// a juzgar. proximo es cuándo vuelve sola (cero: solo con una sesión nueva de
	// su máquina) e intentos, cuántas veces se apartó con vuelta.
	apartada bool
	proximo  time.Time
	intentos int
	// sinDecidir: no se sabe si llegó al disco; al volver se juzga, no va al lote.
	sinDecidir bool
}

// cola es el único trabajador de confirmación y la lista de lo que espera.
type cola struct {
	r    *Rutas
	ruta string

	mu         sync.Mutex
	escribirMu sync.Mutex
	todos      map[string]*pendiente // por id, también las que están en disco
	esperando  []*pendiente          // ya en disco, pendientes de confirmar, por secuencia
	apartadas  []*pendiente          // sin confirmar por ahora; no retienen a nadie
	procesando bool
	enDisco    int // operaciones con el turno cogido y aún sin pasar a esperando
	// gruposSinProcesar son los grupos del lote en curso que aún no han pasado
	// por la reasignación.
	gruposSinProcesar int
	secuencia         int64
	cambio            chan struct{} // se cierra y se cambia con cada cambio de estado
	srv               plex.Servidor
	haySrv            bool
	aviso             chan struct{}
	hecho             chan struct{}
}

// nuevaCola crea la cola con su fichero de pendientes.
func nuevaCola(r *Rutas) *cola {
	return &cola{
		r:      r,
		ruta:   filepath.Join(r.carpeta, ficheroPendientes),
		todos:  make(map[string]*pendiente),
		cambio: make(chan struct{}),
		aviso:  make(chan struct{}, 1),
		hecho:  make(chan struct{}),
	}
}

// cargarPendientes lee el fichero y deja a decidir qué hacer con cada operación.
func (c *cola) cargarPendientes() {
	lista, secuencia, ok := c.leerPendientes()
	if !ok {
		return
	}
	c.mu.Lock()
	c.todos = make(map[string]*pendiente, len(lista))
	for _, p := range lista {
		c.todos[p.ID] = p
	}
	c.esperando, c.apartadas = nil, nil
	c.secuencia = secuencia
	c.mu.Unlock()
	c.decidir(lista)
	c.avisar()
}

// leerPendientes devuelve las operaciones guardadas, por orden de llegada, y la
// última secuencia. Un fichero ilegible se aparta y devuelve ok=false.
func (c *cola) leerPendientes() ([]*pendiente, int64, bool) {
	datos, err := os.ReadFile(c.ruta)
	if err != nil {
		if !os.IsNotExist(err) {
			c.apartarFichero(err)
		}
		return nil, 0, false
	}
	var leida []*pendiente
	if err := json.Unmarshal(datos, &leida); err != nil {
		c.apartarFichero(err)
		return nil, 0, false
	}
	lista := make([]*pendiente, 0, len(leida))
	for _, p := range leida {
		if p == nil || p.ID == "" {
			log.Printf("[edicion] se descarta una operación pendiente sin id")
			continue
		}
		lista = append(lista, p)
	}
	ordenarPorSecuencia(lista)
	secuencia := int64(0)
	for _, p := range lista {
		if p.Secuencia == 0 {
			secuencia++
			p.Secuencia = secuencia
		}
		if p.Secuencia > secuencia {
			secuencia = p.Secuencia
		}
	}
	return lista, secuencia, true
}

// ordenarPorSecuencia deja las operaciones por orden de llegada.
func ordenarPorSecuencia(lista []*pendiente) {
	sort.SliceStable(lista, func(i, j int) bool { return lista[i].Secuencia < lista[j].Secuencia })
}

// decidir es el único sitio que juzga las operaciones guardadas contra el disco,
// en orden de llegada y par a par: lo que llegó al disco vuelve a la cola; lo que
// no, sale de la operación y de la capa. Si no se puede comprobar el disco no se
// decide nada: la operación se aparta tal cual, y con ella las que encadenan con
// ella, que no pueden confirmarse antes.
func (c *cola) decidir(lista []*pendiente) {
	// La capa exige confirmar en orden de llegada y solo sabe retirar operaciones
	// enteras: tras recortar una, también se reponen las que van detrás.
	reponer := map[claveLote]bool{}
	var aplazadas []*pendiente
	aplazar := func(p *pendiente, causa error) {
		c.aplazar(p, causa)
		aplazadas = append(aplazadas, p)
	}
	for _, p := range lista {
		if p.Descartar {
			c.retirar(p, "quedó sin descartar en la ejecución anterior")
			continue
		}
		if previa := primeraQueSolapa(p, aplazadas); previa != nil {
			aplazar(p, fmt.Errorf("encadena con %s, que tampoco se ha podido comprobar", previa.ID))
			continue
		}
		hechos, conOrigen, err := c.repasar(p, c.posterioresDe(p))
		switch {
		case err != nil:
			aplazar(p, err)
		case len(hechos) == 0 && conOrigen && p.sinDecidir:
			// Ya se veía como apartada: no basta con olvidarla, hay que cerrarla.
			c.fallar(p, "ya no existe su destino")
		case len(hechos) == 0 && conOrigen:
			c.retirar(p, "ya no existe su destino")
		case len(hechos) == 0:
			c.fallar(p, "ni su carpeta de origen ni la de destino existen")
		default:
			clave := loteDe(p)
			if len(hechos) < len(p.Mapa) || reponer[clave] {
				reponer[clave] = true
				if err := c.reponerEnCapa(p, hechos); err != nil {
					aplazar(p, err)
					continue
				}
			} else if err := c.apuntarHechos(p, hechos); err != nil {
				aplazar(p, err)
				continue
			}
			c.reencolar(p)
		}
	}
	c.mu.Lock()
	guardar := c.instantaneaLocked()
	c.mu.Unlock()
	if err := c.escribirLista(guardar); err != nil {
		log.Printf("[edicion] no se pudo guardar la cola al arrancar: %v", err)
	}
}

// loteDe es el lote al que pertenece la operación.
func loteDe(p *pendiente) claveLote {
	return claveLote{maquina: p.Maquina, seccion: p.Seccion}
}

// primeraQueSolapa devuelve la primera de la lista de su mismo lote con la que
// comparte alguna ruta.
func primeraQueSolapa(p *pendiente, lista []*pendiente) *pendiente {
	for _, q := range lista {
		if loteDe(q) == loteDe(p) && mapasSolapan(p.Mapa, q.Mapa) {
			return q
		}
	}
	return nil
}

// posterioresDe devuelve las operaciones que llegaron después de p, en orden.
func (c *cola) posterioresDe(p *pendiente) []*pendiente {
	c.mu.Lock()
	defer c.mu.Unlock()
	var posteriores []*pendiente
	for _, q := range c.listaLocked() {
		if q.Secuencia > p.Secuencia && !q.Descartar {
			posteriores = append(posteriores, q)
		}
	}
	return posteriores
}

// repasar devuelve los pares de la operación que llegaron al disco y si existe
// el origen de alguno de los que no. Un par llegó si existe su destino o
// cualquier destino intermedio de las operaciones posteriores: A→A2 está hecha
// tanto si el disco quedó en A2 como en A3. Origen y destino a la vez no se sabe
// qué es (una copia entre volúmenes cortada al borrar el origen, o un origen
// recreado por fuera): da error para que la operación quede apartada.
func (c *cola) repasar(p *pendiente, posteriores []*pendiente) (hechos map[string]string, conOrigen bool, err error) {
	hechos = make(map[string]string, len(p.Mapa))
	for de, a := range p.Mapa {
		hecho, err := c.destinoEnCadena(a, posteriores)
		if err != nil {
			return nil, false, err
		}
		origen, err := c.existeEnDisco(de)
		if err != nil {
			return nil, false, err
		}
		if hecho {
			if origen && existeRuta(a) && !mismaRuta(de, a) {
				return nil, false, fmt.Errorf("existen a la vez %s y %s", de, a)
			}
			hechos[de] = a
			continue
		}
		conOrigen = conOrigen || origen
	}
	return hechos, conOrigen, nil
}

// destinoEnCadena sigue la ruta por las operaciones posteriores, una a una, y
// dice si existe en alguno de sus pasos.
func (c *cola) destinoEnCadena(ruta string, posteriores []*pendiente) (bool, error) {
	for i := 0; ; i++ {
		existe, err := c.existeEnDisco(ruta)
		if err != nil || existe {
			return existe, err
		}
		if i == len(posteriores) {
			return false, nil
		}
		ruta = aplicarMapa(posteriores[i].Mapa, ruta)
	}
}

// reponerEnCapa deja la operación con los pares que llegaron al disco y la vuelve
// a poner al final de la capa. Si el proceso cae entre medias, el próximo arranque
// vuelve a apuntar lo que llegó (ver apuntarHechos).
func (c *cola) reponerEnCapa(p *pendiente, hechos map[string]string) error {
	if len(hechos) < len(p.Mapa) {
		log.Printf("[edicion] la operación %s (%s) solo hizo %d de %d cambios: se descarta el resto", p.ID, p.Tipo, len(hechos), len(p.Mapa))
	}
	if c.r.capa != nil && p.Seccion != 0 {
		srv := plex.Servidor{MachineID: p.Maquina}
		if err := c.r.capa.DescartarRutas(srv, p.Seccion, []string{p.ID}); err != nil {
			return fmt.Errorf("no se pudo descartar la capa de %s: %w", p.ID, err)
		}
	}
	if err := c.apuntarHechos(p, hechos); err != nil {
		return err
	}
	c.mu.Lock()
	p.Mapa = hechos
	c.mu.Unlock()
	return nil
}

// apuntarHechos pone en la capa lo que llegó al disco. La capa ignora lo que ya
// conoce, así que repetirlo siempre recupera una caída entre descartar y apuntar.
func (c *cola) apuntarHechos(p *pendiente, hechos map[string]string) error {
	if c.r.capa == nil || p.Seccion == 0 {
		return nil
	}
	cambios := make([]indice.CambioRuta, 0, len(hechos))
	for de, a := range hechos {
		cambios = append(cambios, indice.CambioRuta{Operacion: p.ID, De: de, A: a})
	}
	if err := c.r.capa.ApuntarRutas(plex.Servidor{MachineID: p.Maquina}, p.Seccion, cambios); err != nil {
		return fmt.Errorf("no se pudo volver a apuntar la capa de %s: %w", p.ID, err)
	}
	return nil
}

// aplazar aparta una operación sin decidir, con su capa y su fichero intactos.
func (c *cola) aplazar(p *pendiente, causa error) {
	log.Printf("[edicion] la operación %s queda sin decidir: %v", p.ID, causa)
	c.r.ops.restaurar(p.ID, p.Tipo)
	c.r.ops.mapaRutas(p.ID, p.Mapa)
	c.r.ops.deshacible(p.ID, false)
	c.mu.Lock()
	p.sinDecidir = true
	c.mu.Unlock()
	c.apartarGrupo([]*pendiente{p}, "No se puede comprobar el disco; se reintentará: "+causa.Error(), true)
}

// existeRuta dice si la ruta existe en el disco.
func existeRuta(ruta string) bool {
	if ruta == "" {
		return false
	}
	_, err := os.Stat(ruta)
	return err == nil
}

// existeEnDisco dice si la ruta existe, con error cuando no se puede saber: un
// fallo que no sea «no existe», o la raíz de la ruta sin montar.
func (c *cola) existeEnDisco(ruta string) (bool, error) {
	_, err := os.Stat(ruta)
	if err == nil {
		return true, nil
	}
	if !os.IsNotExist(err) && !errors.Is(err, syscall.ENOTDIR) {
		return false, fmt.Errorf("no se pudo comprobar %s: %w", ruta, err)
	}
	for _, raiz := range c.r.ajustes().Traductor().Locales() {
		if dentroDe(raiz, ruta) {
			if err := raizMontada(raiz); err != nil {
				return false, err
			}
		}
	}
	return false, nil
}

// raizMontada da error si la raíz no se puede leer o está vacía: una raíz de
// música vacía es un punto de montaje sin su volumen.
func raizMontada(raiz string) error {
	f, err := os.Open(raiz)
	if err != nil {
		return fmt.Errorf("la carpeta %s no está disponible: %w", raiz, err)
	}
	defer f.Close()
	if _, err := f.Readdirnames(1); err != nil {
		if err == io.EOF {
			return fmt.Errorf("la carpeta %s está vacía: ¿está montado el volumen?", raiz)
		}
		return fmt.Errorf("no se pudo leer la carpeta %s: %w", raiz, err)
	}
	return nil
}

// apartarFichero mueve el fichero ilegible a un lado, con sufijo y hora, y lo avisa.
func (c *cola) apartarFichero(causa error) {
	apartada := fmt.Sprintf("%s.roto-%s", c.ruta, time.Now().Format("20060102-150405.000000000"))
	if err := os.Rename(c.ruta, apartada); err != nil {
		log.Printf("[edicion] no se pudo apartar la cola ilegible %s: %v", c.ruta, err)
		return
	}
	log.Printf("[edicion] la cola de pendientes %s estaba ilegible y se apartó en %s: %v", c.ruta, apartada, causa)
}

// reencolar vuelve a poner en marcha una operación que ya tocó el disco.
func (c *cola) reencolar(p *pendiente) {
	c.mu.Lock()
	c.todos[p.ID] = p
	p.sinDecidir = false
	c.ponerEnEsperaLocked(p)
	c.mu.Unlock()
	c.r.ops.restaurar(p.ID, p.Tipo)
	c.r.ops.apartada(p.ID, false)
	c.r.ops.mapaRutas(p.ID, p.Mapa)
	c.r.ops.reconstruido(p.ID, false)
	c.r.ops.deshacible(p.ID, len(p.Inversa) > 0)
	c.r.ops.estado(p.ID, estadoAsentando)
}

// ponerEnEsperaLocked mete la operación en esperando, siempre por secuencia, y
// la cuenta en r.fondo. Con el cerrojo cogido.
func (c *cola) ponerEnEsperaLocked(p *pendiente) {
	c.esperando = append(c.esperando, p)
	ordenarPorSecuencia(c.esperando)
	c.cobrarLocked(p)
	c.notificarLocked()
}

// cobrarLocked cuenta la operación en r.fondo si aún no lo estaba.
func (c *cola) cobrarLocked(p *pendiente) {
	if !p.cobrado {
		p.cobrado = true
		c.r.fondo.Add(1)
	}
}

// olvidar quita una operación de la lista en memoria sin tocar su contador.
func (c *cola) olvidar(id string) {
	c.mu.Lock()
	delete(c.todos, id)
	c.mu.Unlock()
}

// retirar quita de la capa una operación que no llegó al disco y la olvida. Si
// la capa no deja, la operación se conserva marcada para el próximo arranque: el
// cambio no puede quedar en la capa sin nadie que lo recuerde.
func (c *cola) retirar(p *pendiente, motivo string) {
	log.Printf("[edicion] se descarta la operación %s (%s): %s", p.ID, p.Tipo, motivo)
	if c.r.capa != nil && p.Seccion != 0 {
		if err := c.r.capa.DescartarRutas(plex.Servidor{MachineID: p.Maquina}, p.Seccion, []string{p.ID}); err != nil {
			log.Printf("[edicion] no se pudo descartar la capa de %s; se reintentará al arrancar: %v", p.ID, err)
			c.mu.Lock()
			p.Descartar = true
			c.mu.Unlock()
			return
		}
	}
	c.olvidar(p.ID)
}

// marcarDescartar conserva en el fichero una operación cuyo disco falló y cuya
// capa no se pudo retirar.
func (c *cola) marcarDescartar(id string) error {
	c.mu.Lock()
	if p, ok := c.todos[id]; ok {
		p.Descartar = true
	}
	lista := c.instantaneaLocked()
	c.mu.Unlock()
	return c.escribirLista(lista)
}

// paraDescartar dice si la operación está en la cola y si su capa se puede
// retirar. Una operación viva nunca se trata como huérfana.
func (c *cola) paraDescartar(id string) (esta, descartable bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, esta := c.todos[id]
	return esta, esta && p.Descartar
}

// pasarDetras pone al final de la capa una operación apartada que está delante de
// las que se van a confirmar, y detrás de ella las que encadenan con ella, para
// que no frene al resto. Devuelve false si esa operación no está apartada: está
// en marcha y basta con reintentar.
func (c *cola) pasarDetras(id string, confirmando []string) (bool, error) {
	c.mu.Lock()
	p, ok := c.todos[id]
	if !ok || !p.apartada {
		c.mu.Unlock()
		return false, nil
	}
	excluidas := make(map[string]bool, len(confirmando))
	for _, otra := range confirmando {
		excluidas[otra] = true
	}
	cadena := []*pendiente{p}
	for _, q := range c.listaLocked() {
		if q != p && !excluidas[q.ID] && q.Secuencia > p.Secuencia && primeraQueSolapa(q, cadena) != nil {
			cadena = append(cadena, q)
		}
	}
	c.mu.Unlock()
	for _, q := range cadena {
		if err := c.reponerEnCapa(q, q.Mapa); err != nil {
			return true, err
		}
	}
	return true, nil
}

// fallar deja en fallo una operación que no está ni en el origen ni en el destino.
func (c *cola) fallar(p *pendiente, motivo string) {
	c.retirar(p, motivo)
	c.r.ops.restaurar(p.ID, p.Tipo)
	c.r.ops.terminar(p.ID, estadoFallo, motivo, false)
	c.r.registro.agregar(Asiento{
		ID: p.ID, H: c.r.ahora().Unix(), Tipo: p.Tipo, Usuario: p.Usuario,
		Detalle: aCrudo(map[string]any{}), Estado: estadoFallo, Error: motivo,
	})
}

// avisar despierta al trabajador sin bloquear.
func (c *cola) avisar() {
	select {
	case c.aviso <- struct{}{}:
	default:
	}
}

// notificarLocked despierta a todas las esperas de la cola. Con el cerrojo
// cogido.
func (c *cola) notificarLocked() {
	close(c.cambio)
	c.cambio = make(chan struct{})
}

// absorber saca lo que hay que juntar con el grupo en marcha: lo que espera en su
// lote y las apartadas que encadenan con él, sin las que aún no se han decidido.
func (c *cola) absorber(clave claveLote, grupo []*pendiente) []*pendiente {
	c.mu.Lock()
	defer c.mu.Unlock()
	var nuevos []*pendiente
	resto := make([]*pendiente, 0, len(c.esperando))
	for _, p := range c.esperando {
		if loteDe(p) == clave {
			nuevos = append(nuevos, p)
			continue
		}
		resto = append(resto, p)
	}
	c.esperando = resto
	cadena := append(append([]*pendiente(nil), grupo...), nuevos...)
	for cambio := true; cambio; {
		cambio = false
		for _, p := range c.apartadas {
			if !p.apartada || p.sinDecidir || loteDe(p) != clave || primeraQueSolapa(p, cadena) == nil {
				continue
			}
			c.reactivarLocked(p)
			c.cobrarLocked(p)
			cadena = append(cadena, p)
			nuevos = append(nuevos, p)
			cambio = true
		}
	}
	c.apartadas = sinVueltas(c.apartadas)
	if len(nuevos) > 0 {
		c.notificarLocked()
	}
	return nuevos
}

// sinVueltas deja en la lista solo lo que sigue apartado.
func sinVueltas(lista []*pendiente) []*pendiente {
	resto := make([]*pendiente, 0, len(lista))
	for _, p := range lista {
		if p.apartada {
			resto = append(resto, p)
		}
	}
	return resto
}

// reactivarLocked marca que la operación deja de estar apartada; quien la tuviera
// en c.apartadas la quita con sinVueltas.
func (c *cola) reactivarLocked(p *pendiente) {
	p.apartada = false
	p.proximo = time.Time{}
	c.r.ops.apartada(p.ID, false)
}

// apartarGrupo es la única forma de dejar una operación sin confirmar por ahora:
// un 4xx de Plex, Plex caído, sin sesión de su máquina o sin poder comprobar el
// disco. Conserva capa, foto y fichero, se ve en la operación (estado asentando,
// apartada y aviso) y no retiene al trabajador ni a las escrituras. Con vuelve,
// regresa sola tras la espera de reintentosPlex; en cualquier caso regresa con una
// sesión nueva de su máquina, y la salida manual es deshacer o descartar.
func (c *cola) apartarGrupo(grupo []*pendiente, aviso string, vuelve bool) {
	ahora := time.Now()
	pagar := 0
	c.mu.Lock()
	for _, p := range grupo {
		if p.cobrado {
			p.cobrado = false
			pagar++
		}
		p.apartada = true
		p.proximo = time.Time{}
		if vuelve {
			p.proximo = ahora.Add(c.r.esperaReintento(p.intentos))
			p.intentos++
		}
		c.apartadas = append(c.apartadas, p)
	}
	c.notificarLocked()
	c.mu.Unlock()
	for _, p := range grupo {
		c.r.ops.estado(p.ID, estadoAsentando)
		c.r.ops.apartada(p.ID, true)
		c.r.ops.avisos(p.ID, []string{aviso})
	}
	for i := 0; i < pagar; i++ {
		c.r.fondo.Done()
	}
	c.avisar()
}

// sacarVencidasLocked devuelve a la marcha lo apartado cuyo plazo ya pasó. Devuelve
// lo que hay que volver a juzgar (todo lo que esté sin decidir, junto, para ver las
// cadenas enteras) y la espera hasta el siguiente plazo.
func (c *cola) sacarVencidasLocked(ahora time.Time) (juzgar []*pendiente, espera time.Duration) {
	vencida := func(p *pendiente) bool { return !p.proximo.IsZero() && !p.proximo.After(ahora) }
	juzgarTodas := false
	for _, p := range c.apartadas {
		juzgarTodas = juzgarTodas || (p.sinDecidir && vencida(p))
	}
	for _, p := range c.apartadas {
		switch {
		case p.sinDecidir && juzgarTodas:
			c.reactivarLocked(p)
			juzgar = append(juzgar, p)
		case !p.sinDecidir && vencida(p):
			c.reactivarLocked(p)
			c.ponerEnEsperaLocked(p)
		case !p.proximo.IsZero() && (espera == 0 || p.proximo.Sub(ahora) < espera):
			espera = p.proximo.Sub(ahora)
		}
	}
	c.apartadas = sinVueltas(c.apartadas)
	ordenarPorSecuencia(juzgar)
	return juzgar, espera
}

// hayPendientes dice si queda otra operación sin reasignar: en disco, esperando,
// en otro grupo del lote en curso, apartada o juzgándose otra vez. Mientras la haya,
// la papelera no se vacía: guarda lo que esa operación aún no ha casado.
func (c *cola) hayPendientes() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.hayPendientesLocked()
}

// hayTrabajoEnCola es hayPendientes para quien escribe fuera del trabajador: el lote
// en curso tampoco ha acabado de casar. El trabajador no lo usa porque ese lote es
// el suyo.
func (c *cola) hayTrabajoEnCola() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.procesando || c.hayPendientesLocked()
}

// hayPendientesLocked es hayPendientes con el cerrojo cogido.
func (c *cola) hayPendientesLocked() bool {
	if len(c.esperando) > 0 || c.enDisco > 0 || c.gruposSinProcesar > 0 || len(c.apartadas) > 0 {
		return true
	}
	for _, p := range c.todos {
		if p.sinDecidir {
			return true
		}
	}
	return false
}

// fijarGruposSinProcesar apunta cuántos grupos del lote quedan por procesar.
func (c *cola) fijarGruposSinProcesar(n int) {
	c.mu.Lock()
	c.gruposSinProcesar = n
	c.mu.Unlock()
}

// arrancar le da a la cola la sesión de una petición. Sin ella no se puede
// confirmar nada. Si es nueva (otra máquina, otro token), lo apartado de esa
// máquina vuelve al momento: un 401 puede haberse arreglado iniciando sesión.
func (c *cola) arrancar(srv plex.Servidor) {
	c.mu.Lock()
	nueva := !c.haySrv || c.srv != srv
	c.srv = srv
	c.haySrv = true
	if nueva {
		ahora := time.Now()
		for _, p := range c.apartadas {
			if p.Maquina == "" || p.Maquina == srv.MachineID {
				p.proximo = ahora
			}
		}
	}
	despertar := nueva || len(c.esperando) > 0
	c.mu.Unlock()
	if despertar {
		c.avisar()
	}
}

// bucle es el único trabajador: toma todo lo que espera, lo junta en un lote y
// lo confirma.
func (c *cola) bucle() {
	defer close(c.hecho)
	for {
		lote := c.siguiente()
		if lote == nil {
			return
		}
		c.r.procesarLote(lote)
		c.mu.Lock()
		c.procesando = false
		c.notificarLocked()
		c.mu.Unlock()
		c.avisar()
	}
}

// siguiente espera a tener servidor y operaciones y devuelve el lote entero. Entre
// tanto atiende los plazos de lo apartado.
func (c *cola) siguiente() []*pendiente {
	for !c.r.parando() {
		c.mu.Lock()
		juzgar, espera := c.sacarVencidasLocked(time.Now())
		if len(juzgar) > 0 {
			c.mu.Unlock()
			c.decidir(juzgar)
			c.mu.Lock()
		}
		if c.haySrv && len(c.esperando) > 0 {
			lote := append([]*pendiente(nil), c.esperando...)
			c.esperando = nil
			c.procesando = true
			c.notificarLocked()
			c.mu.Unlock()
			return lote
		}
		c.mu.Unlock()
		if !c.esperarAviso(espera) {
			return nil
		}
	}
	return nil
}

// esperarAviso espera un aviso o que pase la espera (cero: sin plazo). Devuelve
// false si el servidor se apaga.
func (c *cola) esperarAviso(espera time.Duration) bool {
	var vence <-chan time.Time
	if espera > 0 {
		t := time.NewTimer(espera)
		defer t.Stop()
		vence = t.C
	}
	select {
	case <-c.aviso:
	case <-vence:
	case <-c.r.cerrar:
		return false
	}
	return true
}

// anotar guarda o actualiza una operación, sin ponerla todavía en la lista de
// espera. El fichero se escribe de forma atómica: si no se puede guardar, no se
// toca ni la capa ni el disco, y una operación nueva no se queda en memoria.
func (c *cola) anotar(p *pendiente) error {
	c.mu.Lock()
	anterior, conocida := c.todos[p.ID]
	if conocida {
		unirPendiente(anterior, p)
	} else {
		if p.Secuencia == 0 {
			c.secuencia++
			p.Secuencia = c.secuencia
		}
		c.todos[p.ID] = p
	}
	lista := c.instantaneaLocked()
	c.notificarLocked()
	c.mu.Unlock()
	err := c.escribirLista(lista)
	if err != nil && !conocida {
		c.mu.Lock()
		delete(c.todos, p.ID)
		c.notificarLocked()
		c.mu.Unlock()
	}
	return err
}

// fotoDe devuelve la foto de una operación aún sin confirmar, o nil.
func (c *cola) fotoDe(id string) *identidad.Foto {
	c.mu.Lock()
	defer c.mu.Unlock()
	if p, ok := c.todos[id]; ok {
		return p.Foto
	}
	return nil
}

// publicarListo pone la operación en la lista de espera y despierta al
// trabajador. Se hace después de publicar el estado «asentando».
//
// La operación sale del trabajo de disco (enDisco) y suelta el turno en la misma
// sección crítica en que entra en espera: el trabajador solo la ve con el cerrojo,
// y entonces ya no hay turno cogido ni disco a medias que le impidan vaciar la
// papelera (antes se soltaba después y, con la máquina cargada, el trabajador
// podía adelantarse).
func (c *cola) publicarListo(p *pendiente, soltarTurno func()) {
	c.mu.Lock()
	if guardada, ok := c.todos[p.ID]; ok {
		p = guardada
	} else {
		c.todos[p.ID] = p
	}
	c.ponerEnEsperaLocked(p)
	if c.enDisco > 0 {
		c.enDisco--
	}
	soltarTurno()
	c.mu.Unlock()
	c.avisar()
}

// quitar olvida una operación y su asiento en disco.
func (c *cola) quitar(id string) {
	cobrado, err := c.borrarArchivo(id)
	if err != nil {
		log.Printf("[edicion] no se pudo quitar %s de la cola persistida: %v", id, err)
	}
	if cobrado {
		c.r.fondo.Done()
	}
}

// borrarArchivo quita la operación de la lista persistida y devuelve si
// contaba en r.fondo. El Done se hace aparte para que la operación pueda quedar
// cerrada antes de que terminen las esperas.
func (c *cola) borrarArchivo(id string) (bool, error) {
	c.mu.Lock()
	p, ok := c.todos[id]
	if ok {
		delete(c.todos, id)
		c.esperando = sinOperacion(c.esperando, id)
		c.apartadas = sinOperacion(c.apartadas, id)
	}
	lista := c.instantaneaLocked()
	c.notificarLocked()
	c.mu.Unlock()
	err := c.escribirLista(lista)
	if ok && p.cobrado {
		p.cobrado = false
		return true, err
	}
	return false, err
}

// sinOperacion quita una operación de la lista, si está.
func sinOperacion(lista []*pendiente, id string) []*pendiente {
	for i, p := range lista {
		if p.ID == id {
			return append(lista[:i:i], lista[i+1:]...)
		}
	}
	return lista
}

// listaLocked devuelve las operaciones que hay que persistir. Con el cerrojo
// cogido.
func (c *cola) listaLocked() []*pendiente {
	lista := make([]*pendiente, 0, len(c.todos))
	for _, p := range c.todos {
		lista = append(lista, p)
	}
	sort.Slice(lista, func(i, j int) bool { return lista[i].ID < lista[j].ID })
	ordenarPorSecuencia(lista)
	return lista
}

// instantanea es la cola codificada con el cerrojo cogido. Las operaciones son
// punteros que anotar y el trabajador cambian con el cerrojo: codificarlas
// después, sin él, era una carrera.
type instantanea struct {
	vacia bool
	datos []byte
	err   error
}

// instantaneaLocked codifica la cola. Con el cerrojo cogido.
func (c *cola) instantaneaLocked() instantanea {
	lista := c.listaLocked()
	if len(lista) == 0 {
		return instantanea{vacia: true}
	}
	datos, err := json.Marshal(lista)
	return instantanea{datos: datos, err: err}
}

// escribirLista guarda la instantánea de forma atómica.
func (c *cola) escribirLista(lista instantanea) error {
	c.escribirMu.Lock()
	defer c.escribirMu.Unlock()
	if lista.vacia {
		if err := os.Remove(c.ruta); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("no se pudo borrar la cola de pendientes %s: %w", c.ruta, err)
		}
		return nil
	}
	if lista.err != nil {
		return fmt.Errorf("no se pudo codificar la cola de pendientes: %w", lista.err)
	}
	datos := lista.datos
	if err := os.MkdirAll(filepath.Dir(c.ruta), 0o755); err != nil {
		return fmt.Errorf("no se pudo crear la carpeta de la cola %s: %w", filepath.Dir(c.ruta), err)
	}
	if err := disco.EscribirAtomico(c.ruta, datos); err != nil {
		return fmt.Errorf("no se pudo guardar la cola de pendientes %s: %w", c.ruta, err)
	}
	return nil
}

// unirPendiente suma a `a` lo que trae `b` (pasos de un deshacer, por ejemplo).
func unirPendiente(a, b *pendiente) {
	if b.Foto != nil {
		a.Foto = unirFotos(a.Foto, b.Foto)
	}
	if a.Mapa == nil && len(b.Mapa) > 0 {
		a.Mapa = make(map[string]string)
	}
	for de, hacia := range b.Mapa {
		a.Mapa[de] = hacia
	}
	a.Carpetas = append(a.Carpetas, b.Carpetas...)
	if len(b.Detalle) > 0 {
		a.Detalle = b.Detalle
	}
	if len(b.Inversa) > 0 {
		a.Inversa = b.Inversa
	}
	if b.Causa != "" {
		a.Causa = b.Causa
	}
	if b.Seccion != 0 {
		a.Seccion = b.Seccion
	}
	if b.Maquina != "" {
		a.Maquina = b.Maquina
	}
	if b.Usuario != "" {
		a.Usuario = b.Usuario
	}
	if b.Tipo != "" {
		a.Tipo = b.Tipo
	}
	a.Descartar = b.Descartar
}

// vaciaLocked dice si no queda ningún lote pendiente ni en curso; lo apartado no
// cuenta porque no retiene a nadie.
func (c *cola) vaciaLocked() bool {
	return !c.procesando && c.enDisco == 0 && len(c.esperando) == 0
}

// esperarVacia espera a que no quede ningún lote pendiente ni en curso. La usan
// las escrituras que no son mover ni renombrar para conservar su orden.
func (c *cola) esperarVacia(ctx context.Context) error {
	for {
		c.mu.Lock()
		vacia := c.vaciaLocked()
		cambio := c.cambio
		c.mu.Unlock()
		if vacia {
			return nil
		}
		select {
		case <-cambio:
		case <-ctx.Done():
			return ctx.Err()
		case <-c.r.cerrar:
			return context.Canceled
		}
	}
}

// choque dice con qué operación pendiente tropieza un mapa nuevo y si ésta está
// apartada. No tropieza lo independiente ni lo que continúa una cadena de su mismo
// lote (ver componible); el resto no se puede componer: A→B, C→A, A/s→D. Lo que
// roza una operación sin decidir siempre tropieza: aún no se sabe dónde está.
func (c *cola) choque(clave claveLote, mapa map[string]string) (id string, apartada bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	grupos := map[claveLote][]*pendiente{}
	for _, p := range c.listaLocked() {
		if !p.Descartar {
			grupos[loteDe(p)] = append(grupos[loteDe(p)], p)
		}
	}
	for k, grupo := range grupos {
		compuesto := componerMapa(grupo)
		choca := mapasSolapan(compuesto, mapa)
		if k == clave {
			choca = !componible(compuesto, mapa)
		}
		for _, p := range grupo {
			if mapasSolapan(p.Mapa, mapa) && (p.sinDecidir || (choca && p.apartada)) {
				return p.ID, true
			}
		}
		if choca {
			id = grupo[0].ID
		}
	}
	return id, false
}

// errChocaConApartada es el 409 de una operación que tropieza con otra apartada.
func errChocaConApartada(id string) error {
	return fallo.Nuevo(http.StatusConflict, fmt.Sprintf(
		"La operación %s sigue sin asentarse sobre esas carpetas: deshazla o descártala primero", id))
}

// esperarSinChoque espera, sin el turno, a que lo pendiente deje libres las rutas
// de la operación. Si lo que estorba queda apartado mientras espera no sigue
// esperando: podría no volver nunca, así que falla sin tocar nada y lo dice.
func (c *cola) esperarSinChoque(clave claveLote, mapa map[string]string) error {
	for {
		c.mu.Lock()
		cambio := c.cambio
		c.mu.Unlock()
		id, apartada := c.choque(clave, mapa)
		if apartada {
			return errChocaConApartada(id)
		}
		if id == "" {
			return nil
		}
		select {
		case <-cambio:
		case <-c.r.cerrar:
			return fmt.Errorf("El servidor se está apagando")
		}
	}
}

// turnoSinChoque coge el turno cuando la operación ya no tropieza con nada, para
// no retener el turno que necesitan las de delante. Lo recomprueba al cogerlo.
func (r *Rutas) turnoSinChoque(clave claveLote, mapa map[string]string) error {
	for {
		if err := r.cola.esperarSinChoque(clave, mapa); err != nil {
			return err
		}
		select {
		case r.turno <- struct{}{}:
		case <-r.cerrar:
			return fmt.Errorf("El servidor se está apagando")
		}
		if id, _ := r.cola.choque(clave, mapa); id == "" {
			return nil
		}
		<-r.turno
	}
}

// turnoConColaVacia coge el turno cuando no hay lote delante. Espera sin él, para
// no frenar el deshacer de lo que está en la cola, y lo recomprueba al cogerlo.
func (r *Rutas) turnoConColaVacia(ctx context.Context) error {
	for {
		if err := r.cola.esperarVacia(ctx); err != nil {
			return err
		}
		select {
		case r.turno <- struct{}{}:
		case <-ctx.Done():
			return ctx.Err()
		case <-r.cerrar:
			return context.Canceled
		}
		r.cola.mu.Lock()
		vacia := r.cola.vaciaLocked()
		r.cola.mu.Unlock()
		if vacia {
			return nil
		}
		<-r.turno
	}
}

// escribirEnCola es el flujo de mover y renombrar: crea la operación, responde
// al momento y hace el trabajo de disco en segundo plano. Al acabar el disco,
// suelta el turno, apunta el asiento «asentando» y deja la operación a la cola.
func (r *Rutas) escribirEnCola(w http.ResponseWriter, c contexto, tipo string, respuesta map[string]any, hacer func(context.Context, contexto) (efecto, error)) error {
	clave := r.claveDeMapa(c, c.mapaInmediato)
	if estorba, apartada := r.cola.choque(clave, c.mapaInmediato); apartada {
		return errChocaConApartada(estorba)
	}
	id := r.ops.crear(tipo)
	c.id = id
	c.tipo = tipo
	r.fondo.Add(1)
	r.disco.Add(1)
	go func() {
		defer r.fondo.Done()
		defer r.disco.Done()
		if err := r.turnoSinChoque(clave, c.mapaInmediato); err != nil {
			r.registrarFallo(id, tipo, c, err)
			return
		}
		r.cola.entrarDisco()
		salir := func() {
			r.cola.salirDisco()
			<-r.turno
		}
		r.ops.estado(id, estadoDisco)
		ctx, cancelar := context.WithTimeout(r.ctxBase, topeAsentar)
		defer cancelar()
		ef, err := hacer(ctx, c)
		if err != nil {
			salir()
			r.registrarFallo(id, tipo, c, err)
			return
		}
		// Un deshacer a medias descartó toda la capa de la operación: se
		// vuelven a apuntar los pasos que sí llegaron al disco. Si tampoco se
		// puede, la operación acaba en fallo y no se calla.
		if ef.causa != nil && len(ef.mapa) > 0 && r.capa != nil && ef.seccion != 0 {
			cambios := make([]indice.CambioRuta, 0, len(ef.mapa))
			for de, a := range ef.mapa {
				cambios = append(cambios, indice.CambioRuta{Operacion: id, De: de, A: a})
			}
			if err := r.capa.ApuntarRutas(c.srv, ef.seccion, cambios); err != nil {
				ef.causa = errors.Join(ef.causa, fmt.Errorf("No se pudo re-apuntar lo deshecho: %w", err))
			}
		}
		// Se apunta en la cola antes de soltar el turno para que el orden de
		// llegada a la capa y a la cola sea el mismo.
		r.registrarAsentando(id, tipo, c, ef)
		p := &pendiente{
			ID: id, Tipo: tipo, Usuario: c.usuario, Seccion: ef.seccion,
			Maquina: c.srv.MachineID, Foto: ef.foto, Mapa: ef.mapa,
			Carpetas: ef.carpetas, Detalle: aCrudo(ef.detalle), Inversa: ef.inversa,
			Causa: causaDe(ef),
		}
		errLista := r.cola.anotar(p)
		if errLista != nil {
			r.ops.avisos(id, []string{"No se pudo guardar la cola de pendientes: " + errLista.Error()})
		}
		// El estado «asentando» se publica con la cola ya guardada, y solo
		// entonces se despierta al trabajador.
		r.ops.deshacible(id, ef.inversa != nil)
		r.ops.estado(id, estadoAsentando)
		r.cola.publicarListo(p, func() { <-r.turno })
	}()
	cuerpo := map[string]any{"operacion": id, "reconstruido": false}
	for clave, valor := range respuesta {
		cuerpo[clave] = valor
	}
	if len(c.mapaInmediato) > 0 {
		cuerpo["mapa"] = c.mapaInmediato
	}
	web.EnviarJSON(w, http.StatusAccepted, cuerpo, nil)
	return nil
}

// claveDeMapa es el lote en el que caerá una operación con ese mapa, con la misma
// regla que usa el trabajo de disco para elegir su sección.
func (r *Rutas) claveDeMapa(c contexto, mapa map[string]string) claveLote {
	rutas := make([]string, 0, 2*len(mapa))
	for de, a := range mapa {
		rutas = append(rutas, de, a)
	}
	sort.Strings(rutas)
	_, seccion := r.rutasConCapa(c, rutas)
	return claveLote{maquina: c.srv.MachineID, seccion: seccion}
}

// entrarDisco cuenta una operación que ya tiene el turno y aún no está en la
// lista de espera: otra escritura no puede adelantarla.
func (c *cola) entrarDisco() {
	c.mu.Lock()
	c.enDisco++
	c.notificarLocked()
	c.mu.Unlock()
}

// salirDisco descuenta la operación al pasar a esperando (o fallar).
func (c *cola) salirDisco() {
	c.mu.Lock()
	if c.enDisco > 0 {
		c.enDisco--
	}
	c.notificarLocked()
	c.mu.Unlock()
}

// registrarAsentando apunta el asiento del final del disco, con la inversa y
// el mapa viejo → nuevo. El cierre volverá a añadir el mismo ID.
func (r *Rutas) registrarAsentando(id, tipo string, c contexto, ef efecto) {
	detalle := ef.detalle
	if detalle == nil {
		detalle = map[string]any{}
	}
	r.ops.mapaRutas(id, ef.mapa)
	r.registro.agregar(Asiento{
		ID: id, H: r.ahora().Unix(), Tipo: tipo, Usuario: c.usuario,
		Detalle: aCrudo(detalle), Inversa: ef.inversa, Estado: estadoAsentando,
	})
}

// causaDe pasa a texto el fallo a medias que dejó el trabajo de disco.
func causaDe(ef efecto) string {
	if ef.causa == nil {
		return ""
	}
	return ef.causa.Error()
}

// descartarRuta atiende POST /api/edicion/operaciones/:id/descartar: la salida
// manual de una operación apartada y de las que encadenan con ella. El disco manda:
// el cambio se da por bueno aunque no se hayan devuelto estrellas y listas, y por
// eso cierra en fallo. Lo que no se pudo comprobar en el disco se retira de la capa.
func (r *Rutas) descartarRuta(w http.ResponseWriter, req *http.Request, params web.Params) error {
	srv, err := r.comprobarModulo(req)
	if err != nil {
		return err
	}
	grupo, plazos, err := r.cola.sacarApartadas(params["id"], srv)
	if err != nil {
		return err
	}
	if err := r.cerrarDescartadas(srv, grupo); err != nil {
		r.cola.devolverApartadas(grupo, plazos, "No se pudo descartar: "+err.Error())
		return err
	}
	web.EnviarJSON(w, http.StatusOK, map[string]any{"operaciones": idsDe(grupo)}, nil)
	return nil
}

// cerrarDescartadas saca el grupo de la capa y lo cierra, y programa una
// reconstrucción para que la base se ponga al día con lo que Plex tenga.
func (r *Rutas) cerrarDescartadas(srv plex.Servidor, grupo []*pendiente) error {
	seccion := grupo[0].Seccion
	var confirmar, retirar []string
	for _, p := range grupo {
		if p.sinDecidir {
			retirar = append(retirar, p.ID)
		} else {
			confirmar = append(confirmar, p.ID)
		}
	}
	if r.capa != nil && seccion != 0 && len(retirar) > 0 {
		if err := r.capa.DescartarRutas(srv, seccion, retirar); err != nil {
			return err
		}
	}
	if len(confirmar) > 0 {
		if _, err := r.confirmarCapa(srv, seccion, confirmar); err != nil {
			return err
		}
	}
	for _, p := range grupo {
		r.cerrarPendiente(p, nil, nil, false, errors.New(mensajeDescartada))
	}
	secciones, err := r.seccionesDe(r.ctxBase, srv)
	if err != nil {
		log.Printf("[edicion] tras descartar %v no se pudo reconstruir: %v", idsDe(grupo), err)
		return nil
	}
	r.programarReindexado(seccionesTocadas(secciones, seccion, grupo), srv)
	return nil
}

// seccionesTocadas son las secciones por reconstruir tras descartar: la de la capa,
// si tiene, y las de sus carpetas. Un mover entre secciones no tiene capa y el disco
// ya está en la otra.
func seccionesTocadas(secciones []plexed.Seccion, seccion int64, grupo []*pendiente) []plexed.Seccion {
	var tocadas []plexed.Seccion
	if s, ok := seccionPorID(secciones, seccion); ok {
		tocadas = append(tocadas, s)
	}
	for _, carpeta := range carpetasDelLote(grupo) {
		if s, ok := plexed.SeccionDeRuta(secciones, carpeta); ok {
			tocadas = unirSecciones(tocadas, []plexed.Seccion{s})
		}
	}
	return tocadas
}

// sacarApartadas saca la operación apartada y las que encadenan con ella, y devuelve
// sus plazos por si hay que devolverlas. Solo con sesión de su máquina, que es la de
// su capa.
func (c *cola) sacarApartadas(id string, srv plex.Servidor) ([]*pendiente, map[*pendiente]time.Time, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, ok := c.todos[id]
	if !ok {
		return nil, nil, fallo.Nuevo(http.StatusNotFound, mensajeOperacionNoExiste)
	}
	if !p.apartada {
		return nil, nil, fallo.Nuevo(http.StatusConflict, "Esa operación no está apartada")
	}
	if p.Maquina != "" && p.Maquina != srv.MachineID {
		return nil, nil, fallo.Nuevo(http.StatusConflict, "Esa operación es de otro servidor Plex: entra en él para descartarla")
	}
	grupo := []*pendiente{p}
	for cambio := true; cambio; {
		cambio = false
		for _, q := range c.apartadas {
			if !contiene(grupo, q) && primeraQueSolapa(q, grupo) != nil {
				grupo = append(grupo, q)
				cambio = true
			}
		}
	}
	plazos := make(map[*pendiente]time.Time, len(grupo))
	for _, q := range grupo {
		plazos[q] = q.proximo
		c.reactivarLocked(q)
	}
	c.apartadas = sinVueltas(c.apartadas)
	ordenarPorSecuencia(grupo)
	c.notificarLocked()
	return grupo, plazos, nil
}

// devolverApartadas deja como estaban, con su plazo y sus intentos, las que no se
// pudieron descartar.
func (c *cola) devolverApartadas(grupo []*pendiente, plazos map[*pendiente]time.Time, aviso string) {
	c.apartarGrupo(grupo, aviso, false)
	c.mu.Lock()
	for _, p := range grupo {
		p.proximo = plazos[p]
	}
	c.mu.Unlock()
	c.avisar()
}

// contiene dice si la operación está en la lista.
func contiene(lista []*pendiente, p *pendiente) bool {
	for _, q := range lista {
		if q == p {
			return true
		}
	}
	return false
}

// mismaRuta compara dos rutas limpias; en Windows no distingue mayúsculas.
func mismaRuta(a, b string) bool {
	limpiaA, limpiaB := filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(limpiaA, limpiaB)
	}
	return limpiaA == limpiaB
}

// seccionDeRutas devuelve la sección común de todas las rutas, si la hay.
func seccionDeRutas(secciones []plexed.Seccion, rutas []string) (plexed.Seccion, bool) {
	var comun plexed.Seccion
	for i, ruta := range rutas {
		s, ok := plexed.SeccionDeRuta(secciones, ruta)
		if !ok {
			return plexed.Seccion{}, false
		}
		if i == 0 {
			comun = s
			continue
		}
		if s.ID != comun.ID {
			return plexed.Seccion{}, false
		}
	}
	return comun, len(rutas) > 0
}
