// La cola de operaciones: una escritura cada vez, con su estado consultable.
//
// Cada escritura crea una Operacion en «en-cola», espera su turno, hace el
// trabajo de disco dentro de la petición y deja el resto (escaneo, identidad,
// Plex, índice) a asentar, en segundo plano.
package edicion

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log"
	"net/http"
	"sort"
	"strconv"
	"sync"
	"time"

	"lauds/modules/lauds/servidor/edicion/identidad"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/web"
)

// Estados de una operación.
const (
	estadoEnCola      = "en-cola"
	estadoDisco       = "disco"
	estadoAsentando   = "asentando"
	estadoEscaneando  = "escaneando"
	estadoReasignando = "reasignando"
	estadoListo       = "listo"
	estadoFallo       = "fallo"
)

// mensajeOperacionNoExiste es el 404 de una operación desconocida.
const mensajeOperacionNoExiste = "Esa operación ya no existe"

// Operacion es lo que el navegador consulta de una escritura.
type Operacion struct {
	ID         string `json:"id"`
	Tipo       string `json:"tipo"`
	Estado     string `json:"estado"` // en-cola|disco|asentando|escaneando|reasignando|listo|fallo
	Error      string `json:"error,omitempty"`
	Deshacible bool   `json:"deshacible"`
	Creada     int64  `json:"creada"`
	// Claves es el mapa clave vieja → nueva de las pistas y discos que Plex
	// reasignó (la misma que reescribe la inversa); vacío si no cambió ninguna.
	// La usa el navegador para remapear la cola, lo que suena y las vistas.
	Claves map[string]int64 `json:"claves"`
	// Avisos son los fallos parciales que no impiden acabar: escaneos sin
	// terminar, ficheros sin casar, la papelera sin vaciar.
	Avisos []string `json:"avisos,omitempty"`
	// Apartada: sigue en asentando, con aviso, pero no se está intentando confirmar
	// ni retiene nada; la salida manual es deshacer o POST .../descartar.
	Apartada bool `json:"apartada,omitempty"`
	// Mapa es la ruta vieja → nueva de la operación, también al deshacer.
	Mapa map[string]string `json:"mapa,omitempty"`
	// Reconstruido dice si el lote tuvo que pasar por el camino lento y
	// reconstruir el índice. Viaja siempre, también cuando es false.
	Reconstruido bool `json:"reconstruido"`
}

// entradaOperacion es una operación en memoria; fin es cero mientras no
// termina.
type entradaOperacion struct {
	op  Operacion
	fin time.Time
}

// operaciones guarda en memoria las operaciones en curso y las terminadas hace
// menos de vidaOperacion.
type operaciones struct {
	mu    sync.Mutex
	mapa  map[string]*entradaOperacion
	ahora func() time.Time
}

// nuevasOperaciones crea el almacén con su reloj.
func nuevasOperaciones(ahora func() time.Time) *operaciones {
	return &operaciones{mapa: make(map[string]*entradaOperacion), ahora: ahora}
}

// nuevoID devuelve un id de operación al azar.
func nuevoID() string {
	octetos := make([]byte, largoIDOperacion/2)
	if _, err := rand.Read(octetos); err != nil {
		panic("edicion: sin fuente de azar para el id de operación: " + err.Error())
	}
	return hex.EncodeToString(octetos)
}

// purgar quita las terminadas hace más de vidaOperacion. Con el cerrojo
// cogido.
func (o *operaciones) purgar() {
	limite := o.ahora().Add(-vidaOperacion)
	for id, e := range o.mapa {
		if !e.fin.IsZero() && e.fin.Before(limite) {
			delete(o.mapa, id)
		}
	}
}

// crear apunta una operación nueva en cola y devuelve su id.
func (o *operaciones) crear(tipo string) string {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.purgar()
	id := nuevoID()
	o.mapa[id] = &entradaOperacion{op: Operacion{
		ID: id, Tipo: tipo, Estado: estadoEnCola, Creada: o.ahora().Unix(),
		Claves: map[string]int64{},
	}}
	return id
}

// mapaRutas apunta el mapa viejo → nuevo de rutas de una operación.
func (o *operaciones) mapaRutas(id string, mapa map[string]string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if e, ok := o.mapa[id]; ok {
		e.op.Mapa = mapa
	}
}

// reconstruido apunta si la operación necesitó una reconstrucción.
func (o *operaciones) reconstruido(id string, reconstruido bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if e, ok := o.mapa[id]; ok {
		e.op.Reconstruido = reconstruido
	}
}

// apartada apunta si la operación está apartada de la cola.
func (o *operaciones) apartada(id string, apartada bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if e, ok := o.mapa[id]; ok {
		e.op.Apartada = apartada
	}
}

// deshacible deja la operación deshacible sin cerrarla (al pasar a asentando).
func (o *operaciones) deshacible(id string, deshacible bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if e, ok := o.mapa[id]; ok {
		e.op.Deshacible = deshacible
	}
}

// restaurar vuelve a poner en memoria una operación que ya existía (al
// arrancar con la cola pendiente).
func (o *operaciones) restaurar(id, tipo string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if _, ok := o.mapa[id]; ok {
		return
	}
	o.mapa[id] = &entradaOperacion{op: Operacion{
		ID: id, Tipo: tipo, Estado: estadoAsentando, Creada: o.ahora().Unix(),
		Claves: map[string]int64{},
	}}
}

// claves apunta el mapa vieja → nueva de una operación (claves de Plex como
// texto, que es como lo espera el navegador).
func (o *operaciones) claves(id string, claves map[int64]int64) {
	o.mu.Lock()
	defer o.mu.Unlock()
	e, ok := o.mapa[id]
	if !ok {
		return
	}
	m := make(map[string]int64, len(claves))
	for vieja, nueva := range claves {
		m[strconv.FormatInt(vieja, 10)] = nueva
	}
	e.op.Claves = m
}

// avisos apunta los avisos de una operación.
func (o *operaciones) avisos(id string, avisos []string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if e, ok := o.mapa[id]; ok {
		e.op.Avisos = avisos
	}
}

// estado cambia el estado de una operación en curso.
func (o *operaciones) estado(id, estado string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if e, ok := o.mapa[id]; ok {
		e.op.Estado = estado
	}
}

// terminar deja la operación en listo o fallo.
func (o *operaciones) terminar(id, estado, mensaje string, deshacible bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if e, ok := o.mapa[id]; ok {
		e.op.Estado = estado
		e.op.Error = mensaje
		e.op.Deshacible = deshacible
		e.op.Apartada = false
		e.fin = o.ahora()
	}
}

// borrar olvida una operación (la petición se cortó antes de su turno).
func (o *operaciones) borrar(id string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.mapa, id)
}

// enCurso dice si la operación sigue en memoria y no ha terminado.
func (o *operaciones) enCurso(id string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	e, ok := o.mapa[id]
	return ok && e.fin.IsZero()
}

// obtener devuelve una copia de la operación si sigue en memoria.
func (o *operaciones) obtener(id string) (Operacion, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.purgar()
	e, ok := o.mapa[id]
	if !ok {
		return Operacion{}, false
	}
	return e.op, true
}

// noFinales devuelve copia de las operaciones sin terminar, por orden de llegada.
func (o *operaciones) noFinales() []Operacion {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.purgar()
	vivas := []Operacion{}
	for _, e := range o.mapa {
		if e.fin.IsZero() {
			vivas = append(vivas, e.op)
		}
	}
	sort.Slice(vivas, func(i, j int) bool {
		if vivas[i].Creada != vivas[j].Creada {
			return vivas[i].Creada < vivas[j].Creada
		}
		return vivas[i].ID < vivas[j].ID
	})
	return vivas
}

// operacionesRuta atiende GET /api/edicion/operaciones: lo que sigue sin terminar,
// para que el navegador lo retome tras recargar.
func (r *Rutas) operacionesRuta(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if _, err := r.comprobarModulo(req); err != nil {
		return err
	}
	web.EnviarJSON(w, http.StatusOK, map[string]any{"operaciones": r.ops.noFinales()}, nil)
	return nil
}

// operacionRuta atiende GET /api/edicion/operaciones/:id.
func (r *Rutas) operacionRuta(w http.ResponseWriter, req *http.Request, p web.Params) error {
	if _, err := r.comprobarModulo(req); err != nil {
		return err
	}
	id := p["id"]
	if !reIDOperacion.MatchString(id) {
		return fallo.Nuevo(http.StatusNotFound, mensajeOperacionNoExiste)
	}
	op, ok := r.ops.obtener(id)
	if !ok {
		return fallo.Nuevo(http.StatusNotFound, mensajeOperacionNoExiste)
	}
	web.EnviarJSON(w, http.StatusOK, op, nil)
	return nil
}

// efecto es lo que deja el trabajo de disco de una escritura: lo que hay que
// responder, registrar y asentar después.
type efecto struct {
	detalle    map[string]any    // al registro
	respuesta  map[string]any    // al cuerpo de la respuesta, junto a «operacion»
	inversa    []Paso            // nil si no se puede deshacer
	carpetas   []string          // las que Plex tiene que escanear
	vaciar     bool              // vaciar la papelera de las secciones tocadas
	foto       *identidad.Foto   // tomada antes del trabajo de disco
	mapa       map[string]string // ruta vieja → nueva, para la identidad
	seccion    int64             // sección de la capa, si se usó
	ediciones  []planEditar      // el paso Plex de cada edición de etiquetas
	refrescar  []int64           // discos que Plex tiene que releer
	sinAsentar bool              // nada que hacer en segundo plano
	causa      error             // el trabajo quedó a medias: se asienta lo hecho y acaba en fallo
	avisos     []string          // lo que el usuario debe saber aunque la operación salga bien
}

// unir suma a e lo que dejó otro paso (para deshacer, que encadena varios).
func (e *efecto) unir(otro efecto) {
	e.carpetas = append(e.carpetas, otro.carpetas...)
	e.vaciar = e.vaciar || otro.vaciar
	e.ediciones = append(e.ediciones, otro.ediciones...)
	e.refrescar = append(e.refrescar, otro.refrescar...)
	e.foto = unirFotos(e.foto, otro.foto)
	if e.seccion == 0 {
		e.seccion = otro.seccion
	}
	if len(otro.mapa) > 0 && e.mapa == nil {
		e.mapa = make(map[string]string)
	}
	for de, a := range otro.mapa {
		e.mapa[de] = a
	}
}

// unirFotos junta dos fotos de la misma sección sin repetir discos ni listas.
func unirFotos(a, b *identidad.Foto) *identidad.Foto {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	unida := *a
	unida.Carpetas = append(append([]string{}, a.Carpetas...), b.Carpetas...)
	unida.Pistas = append([]identidad.FotoPista{}, a.Pistas...)
	for _, p := range b.Pistas {
		if !tieneFotoPista(unida.Pistas, p.Clave) {
			unida.Pistas = append(unida.Pistas, p)
		}
	}
	unida.Discos = append([]identidad.FotoDisco{}, a.Discos...)
	for _, d := range b.Discos {
		if !tieneDisco(unida.Discos, d.Clave) {
			unida.Discos = append(unida.Discos, d)
		}
	}
	unida.Listas = append([]identidad.FotoLista{}, a.Listas...)
	for _, l := range b.Listas {
		if !tieneLista(unida.Listas, l.Clave) {
			unida.Listas = append(unida.Listas, l)
		}
	}
	return &unida
}

// tieneDisco dice si la lista ya trae el disco clave.
func tieneDisco(discos []identidad.FotoDisco, clave int64) bool {
	for _, d := range discos {
		if d.Clave == clave {
			return true
		}
	}
	return false
}

// tieneLista dice si la lista ya trae la playlist clave.
func tieneLista(listas []identidad.FotoLista, clave int64) bool {
	for _, l := range listas {
		if l.Clave == clave {
			return true
		}
	}
	return false
}

// trabajoDeDisco es la parte de una escritura que se hace dentro de la
// petición, cuando le llega el turno.
type trabajoDeDisco func(ctx context.Context) (efecto, error)

// escribir es el flujo común de toda escritura: crea la operación, espera el
// turno, hace el trabajo de disco y, si va bien, responde con estadoOK y lanza
// asentar en segundo plano (que suelta el turno al acabar).
func (r *Rutas) escribir(w http.ResponseWriter, req *http.Request, c contexto, tipo string, hacer trabajoDeDisco, estadoOK int) error {
	id := r.ops.crear(tipo)
	// Si delante hay un lote de rutas sin confirmar, esta escritura espera a que la
	// cola quede vacía.
	if err := r.turnoConColaVacia(req.Context()); err != nil {
		r.ops.borrar(id)
		return err
	}
	soltar := true
	defer func() {
		if soltar {
			<-r.turno
		}
	}()
	r.ops.estado(id, estadoDisco)

	ef, err := hacer(req.Context())
	if err != nil {
		r.registrarFallo(id, tipo, c, err)
		return err
	}
	respuesta := map[string]any{"operacion": id}
	for clave, valor := range ef.respuesta {
		respuesta[clave] = valor
	}
	if ef.sinAsentar {
		r.registrarFin(id, tipo, c, ef, nil, nil)
		web.EnviarJSON(w, estadoOK, respuesta, nil)
		return nil
	}
	soltar = false
	r.fondo.Add(1)
	go func() {
		defer r.fondo.Done()
		defer func() { <-r.turno }()
		r.asentar(id, tipo, c, ef)
	}()
	web.EnviarJSON(w, estadoOK, respuesta, nil)
	return nil
}

// escribirEnFondo es el flujo de un borrado: la petición encola la operación y
// responde estadoOK al momento, y una gorrutina con contexto propio (no el de la
// petición, que puede cortarse con una recarga) espera el turno, hace el trabajo
// de disco y asienta. Mientras espera turno, la operación está «en cola». Así
// una recarga a mitad no cancela el borrado, y el navegador no se queda
// esperando a que se suelte el turno (que el asentar de la operación anterior
// retiene durante su escaneo de Plex).
func (r *Rutas) escribirEnFondo(w http.ResponseWriter, c contexto, tipo string, hacer trabajoDeDisco, estadoOK int) error {
	id := r.ops.crear(tipo)
	r.fondo.Add(1)
	go func() {
		defer r.fondo.Done()
		if err := r.turnoConColaVacia(context.Background()); err != nil {
			r.registrarFallo(id, tipo, c, err)
			return
		}
		defer func() { <-r.turno }()
		r.ops.estado(id, estadoDisco)
		ctx, cancelar := context.WithTimeout(context.Background(), topeAsentar)
		defer cancelar()
		ef, err := hacer(ctx)
		if err != nil {
			r.registrarFallo(id, tipo, c, err)
			return
		}
		if ef.sinAsentar {
			r.registrarFin(id, tipo, c, ef, nil, nil)
			return
		}
		r.asentar(id, tipo, c, ef)
	}()
	web.EnviarJSON(w, estadoOK, map[string]any{"operacion": id}, nil)
	return nil
}

// registrarFallo cierra una operación que falló en el disco: sin inversa.
func (r *Rutas) registrarFallo(id, tipo string, c contexto, causa error) {
	log.Printf("[edicion] %s %s falló: %v", tipo, id, causa)
	r.ops.terminar(id, estadoFallo, causa.Error(), false)
	r.registro.agregar(Asiento{
		ID: id, H: r.ahora().Unix(), Tipo: tipo, Usuario: c.usuario,
		Detalle: json.RawMessage("{}"), Estado: estadoFallo, Error: causa.Error(),
	})
}
