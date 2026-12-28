package trabajos

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"lauds/modules/lauds/servidor/soulseek/descargas"
	"lauds/modules/lauds/servidor/soulseek/puntuacion"
)

// abandono es el error de un paso que condena a la fuente actual: se prueba
// la siguiente, si queda alguna.
type abandono struct{ motivo string }

func (a *abandono) Error() string { return a.motivo }

// ver devuelve una copia del registro para leerlo sin el cerrojo. Las listas
// se comparten, pero nunca se modifican en el sitio.
func (g *Gestor) ver(r *registro) registro {
	g.mu.Lock()
	defer g.mu.Unlock()
	v := *r
	v.Trabajo = copiaTrabajo(r.Trabajo)
	return v
}

// cambiar aplica f al registro y guarda al momento. No hace nada (y devuelve
// false) si ctx ya está cancelado: el trabajo se queda como estaba (G3).
func (g *Gestor) cambiar(ctx context.Context, r *registro, f func(*registro)) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if ctx.Err() != nil {
		return false
	}
	f(r)
	g.guardarTrabajos()
	return true
}

// registrar aplica f al registro y guarda aunque ctx esté cancelado: es para
// apuntar un hecho ya ocurrido en disco (el movimiento a la biblioteca).
func (g *Gestor) registrar(r *registro, f func(*registro)) {
	g.mu.Lock()
	defer g.mu.Unlock()
	f(r)
	g.guardarTrabajos()
}

// correr es la gorrutina de un trabajo: de su paso inicial hasta listo o fallido.
func (g *Gestor) correr(ctx context.Context, r *registro, red Red) {
	defer g.wg.Done()
	defer func() {
		g.mu.Lock()
		r.corriendo = false
		if r.cancelar != nil {
			r.cancelar()
			r.cancelar = nil
		}
		if r.hecho != nil {
			close(r.hecho)
			r.hecho = nil
		}
		g.mu.Unlock()
		g.avisar()
	}()

	inicial := g.ver(r)
	paso := pasoInicial(inicial)
	procesado, suelto := inicial.Proceso != nil, inicial.Trabajo.Suelto
	for ctx.Err() == nil {
		var err error
		switch paso {
		case Conectando:
			err = g.descargar(ctx, r, red)
		case Verificando:
			err = g.verificar(ctx, r)
		case Moviendo:
			err = g.mover(ctx, r)
		case Etiquetando:
			if procesado {
				err = g.procesarCarpeta(ctx, r)
			} else {
				err = g.etiquetar(ctx, r)
			}
		case Escaneando:
			err = g.escanear(ctx, r)
		}
		if ctx.Err() != nil {
			return
		}
		var ab *abandono
		switch {
		case err == nil:
			if paso == Escaneando {
				g.terminarListo(ctx, r, red)
				return
			}
			if paso == Verificando && suelto {
				g.dejarPorProcesar(ctx, r, red)
				return
			}
			paso = siguientePaso(paso, procesado)
		case errors.As(err, &ab):
			if !g.cambiarFuente(ctx, r, red, ab.motivo) {
				return
			}
			paso = Conectando
		default:
			g.fallar(ctx, r, err.Error())
			return
		}
	}
}

// pasoInicial es el paso en que arranca (o reanuda) el trabajo (P5, P7).
func pasoInicial(v registro) string {
	if v.Proceso != nil {
		return pasoInicialProcesado(v)
	}
	switch v.Trabajo.Estado {
	case Verificando, Moviendo, Etiquetando, Escaneando:
		return v.Trabajo.Estado
	case EnCola:
		if v.Trabajo.RutaFinal != "" && (v.PasoFallido == Etiquetando || v.PasoFallido == Escaneando) {
			return v.PasoFallido
		}
	}
	return Conectando
}

// siguientePaso es el paso que sigue a paso. Un trabajo procesado ya etiquetó
// antes de mover, así que va de Etiquetando a Moviendo y de ahí a Escaneando.
func siguientePaso(paso string, procesado bool) string {
	switch paso {
	case Conectando:
		return Verificando
	case Verificando:
		return Moviendo
	case Etiquetando:
		if procesado {
			return Moviendo
		}
		return Escaneando
	case Moviendo:
		if procesado {
			return Escaneando
		}
		return Etiquetando
	default:
		return Escaneando
	}
}

// terminarListo cierra el trabajo con éxito.
func (g *Gestor) terminarListo(ctx context.Context, r *registro, red Red) {
	if g.cambiar(ctx, r, func(r *registro) {
		r.Trabajo.Estado = Listo
		r.Trabajo.Progreso = 1
		r.Trabajo.Terminado = g.ahora().Unix()
		r.Trabajo.Error = ""
		r.Trabajo.Velocidad = 0
		r.Trabajo.PosicionCola = nil
		r.Trabajo.Espera = nil
		r.PasoFallido = ""
	}) {
		g.anotarPropuesta(red, r.Trabajo.ID)
	}
}

// fallar cierra el trabajo con error; recuerda el paso en que falló (P7).
func (g *Gestor) fallar(ctx context.Context, r *registro, mensaje string) {
	g.cambiar(ctx, r, func(r *registro) { marcarFallido(r, mensaje, g.ahora()) })
	log.Printf("soulseek: el trabajo %s falló: %s", r.Trabajo.ID, mensaje)
}

func marcarFallido(r *registro, mensaje string, ahora time.Time) {
	r.PasoFallido = r.Trabajo.Estado
	r.Trabajo.Estado = Fallido
	r.Trabajo.Error = mensaje
	r.Trabajo.Terminado = ahora.Unix()
	r.Trabajo.Velocidad = 0
	r.Trabajo.PosicionCola = nil
	r.Trabajo.Espera = nil
	marcarFicherosFallidos(&r.Trabajo)
}

// estadoDePaso pone el estado del paso que empieza.
func (g *Gestor) estadoDePaso(ctx context.Context, r *registro, estado string) bool {
	return g.cambiar(ctx, r, func(r *registro) { r.Trabajo.Estado = estado })
}

// descargar es el paso «conectando» hasta que todas las descargas están completas.
func (g *Gestor) descargar(ctx context.Context, r *registro, red Red) (err error) {
	v := g.ver(r)
	if len(v.Ficheros) == 0 {
		if !g.estadoDePaso(ctx, r, Conectando) {
			return ctx.Err()
		}
		lista, errLista := g.listarFuente(ctx, v, red)
		if errLista != nil {
			return errLista
		}
		if !g.cambiar(ctx, r, func(r *registro) { r.Ficheros = lista }) {
			return ctx.Err()
		}
		v.Ficheros = lista
	}
	descs, pendientes, err := g.encolar(ctx, v, red)
	defer func() {
		if err != nil {
			cancelarTodas(descs)
		}
	}()
	if err != nil {
		return err
	}
	if len(descs) == 0 && len(pendientes) == 0 {
		err = fmt.Errorf("No se pudo encolar ningún fichero de %s: todos se estaban descargando ya", v.Fuente.Usuario)
		return err
	}
	descs, err = g.vigilar(ctx, r, v, red, descs, pendientes)
	return err
}

// seguida es una descarga encolada con el tamaño anunciado de su fichero.
type seguida struct {
	d      Descarga
	tamano int64
}

// encolar pide cada fichero de la lista. Un ErrRepetida deja el fichero
// pendiente (ya lo está bajando otro trabajo de este mismo gestor) y se
// reintenta hasta que se libere; así la carpeta no queda incompleta ni la
// pista sola falla por un fichero que ya viaja.
func (g *Gestor) encolar(ctx context.Context, v registro, red Red) (descs []seguida, pendientes []ficheroLista, err error) {
	descs = make([]seguida, 0, len(v.Ficheros))
	for _, f := range v.Ficheros {
		d, e := red.Descargas.Encolar(ctx, v.Fuente.Usuario, f.RutaRed, f.RutaLocal, f.Tamano)
		switch {
		case errors.Is(e, descargas.ErrRepetida):
			log.Printf("soulseek: %s ya se estaba descargando: se engancha cuando acabe", f.RutaRed)
			pendientes = append(pendientes, f)
		case e != nil:
			if ctx.Err() != nil {
				return descs, pendientes, ctx.Err()
			}
			return descs, pendientes, fmt.Errorf("No se pudo encolar %s de %s: %w", f.RutaRed, v.Fuente.Usuario, e)
		default:
			descs = append(descs, seguida{d: d, tamano: f.Tamano})
		}
	}
	return descs, pendientes, nil
}

// reenganchar reintenta encolar los ficheros que ya bajaba otro trabajo; los
// que siguen repetidos se quedan pendientes para la siguiente vuelta.
func (g *Gestor) reenganchar(ctx context.Context, red Red, v registro, descs []seguida, pendientes []ficheroLista) ([]seguida, []ficheroLista) {
	if len(pendientes) == 0 {
		return descs, pendientes
	}
	quedan := make([]ficheroLista, 0, len(pendientes))
	for _, f := range pendientes {
		d, err := red.Descargas.Encolar(ctx, v.Fuente.Usuario, f.RutaRed, f.RutaLocal, f.Tamano)
		if err == nil {
			descs = append(descs, seguida{d: d, tamano: f.Tamano})
			continue
		}
		quedan = append(quedan, f)
	}
	return descs, quedan
}

// cancelarTodas cancela las descargas y espera a que acaben.
func cancelarTodas(descs []seguida) {
	for _, s := range descs {
		s.d.Cancelar()
	}
	for _, s := range descs {
		<-s.d.Hecho()
	}
}

// vigilar mira las descargas cada Revision hasta que todas acaben (paso 4) o
// la fuente se abandone (paso 5). Los ficheros que baja el propio gestor se
// reintentan hasta que se liberan.
func (g *Gestor) vigilar(ctx context.Context, r *registro, v registro, red Red, descs []seguida, pendientes []ficheroLista) ([]seguida, error) {
	tic := time.NewTicker(g.o.Revision)
	defer tic.Stop()
	cambio, parar := avisosDeCambios(descs)
	defer close(parar)
	for {
		descs, pendientes = g.reenganchar(ctx, red, v, descs, pendientes)
		completo, err := g.revisar(ctx, r, v, descs, pendientes)
		if err != nil || completo {
			return descs, err
		}
		select {
		case <-ctx.Done():
			return descs, ctx.Err()
		case <-tic.C:
		case <-cambio:
		}
	}
}

// avisosDeCambios junta los Cambios() de todas las descargas en un solo canal.
// Cerrar parar detiene las gorrutinas que lo alimentan.
func avisosDeCambios(descs []seguida) (<-chan struct{}, chan struct{}) {
	cambio := make(chan struct{}, 1)
	parar := make(chan struct{})
	for _, s := range descs {
		go func(c <-chan struct{}) {
			for {
				select {
				case _, abierto := <-c:
					if !abierto {
						return
					}
					select {
					case cambio <- struct{}{}:
					default:
					}
				case <-parar:
					return
				}
			}
		}(s.d.Cambios())
	}
	return cambio, parar
}

// foto es el resumen del estado de todas las descargas de un trabajo.
type foto struct {
	estado    string
	bytes     int64
	total     int64
	velocidad int64
	puesto    *int
	espera    *Espera // sin Desde: lo pone actualizarProgreso
	completas bool
	conByte   bool
	enMarcha  bool // alguna descarga en Fase Descargando de verdad
}

// resumir calcula la foto (paso 4). tamanos da el tamaño anunciado de cada
// descarga, en el mismo orden que ests.
func resumir(ests []descargas.Instantanea, tamanos []int64) foto {
	f := foto{estado: Esperando, completas: len(ests) > 0}
	for i, e := range ests {
		if !e.PrimerByte.IsZero() {
			f.conByte = true
			f.estado = Descargando
		}
		f.bytes += e.Bytes
		f.velocidad += e.Velocidad
		switch {
		case e.Total >= 0:
			f.total += e.Total
		case tamanos[i] >= 0:
			f.total += tamanos[i]
		}
		if e.Fase != descargas.Completa {
			f.completas = false
		}
		if e.Fase == descargas.Descargando {
			f.enMarcha = true
		}
		if e.Fase == descargas.EnCola && e.Puesto >= 0 && (f.puesto == nil || e.Puesto < *f.puesto) {
			p := e.Puesto
			f.puesto = &p
		}
	}
	if !f.conByte && !f.completas {
		f.espera = resumirEspera(ests)
	}
	return f
}

// resumirEspera elige el detalle de la descarga más adelantada: en la cola del
// par (con el puesto menor), rechazada, vía indirecta, conectando, sin
// respuesta y, la última, par desconectado. Nil si ninguna tiene detalle.
func resumirEspera(ests []descargas.Instantanea) *Espera {
	var mejor *Espera
	rangoMejor := len(rangosEspera)
	for _, e := range ests {
		if e.Espera == descargas.EsperaNinguna {
			continue
		}
		rango, ok := rangosEspera[e.Espera]
		if !ok {
			continue
		}
		if e.Espera == descargas.EsperaEnCola && e.Puesto >= 0 {
			rango = 0
		}
		if rango > rangoMejor {
			continue
		}
		if rango == rangoMejor && mejor != nil && (rango != 0 || e.Puesto >= *mejor.Puesto) {
			continue
		}
		rangoMejor = rango
		mejor = &Espera{Detalle: string(e.Espera), Motivo: e.Motivo}
		if e.Espera == descargas.EsperaEnCola && e.Puesto >= 0 {
			puesto := e.Puesto
			mejor.Puesto = &puesto
		}
	}
	return mejor
}

// rangosEspera ordena los detalles de más a menos avanzado; la cola con puesto
// conocido va aún antes (rango 0).
var rangosEspera = map[descargas.Espera]int{
	descargas.EsperaEnCola:       1,
	descargas.EsperaRechazada:    2,
	descargas.EsperaIndirecta:    3,
	descargas.EsperaConectando:   4,
	descargas.EsperaSinRespuesta: 5,
	descargas.EsperaDesconectado: 6,
}

// revisar actualiza el progreso y decide si hay que abandonar la fuente.
// completo=true cuando todas las descargas están completas y no queda ningún
// fichero pendiente de que otro trabajo lo libere.
func (g *Gestor) revisar(ctx context.Context, r *registro, v registro, descs []seguida, pendientes []ficheroLista) (bool, error) {
	if len(descs) == 0 {
		// Todo lo pide otro trabajo de este gestor: se espera sin contar los
		// relojes de abandono de la fuente (el par no es el culpable).
		return false, nil
	}
	ests := make([]descargas.Instantanea, len(descs))
	tamanos := make([]int64, len(descs))
	for i, s := range descs {
		ests[i] = s.d.Estado()
		tamanos[i] = s.tamano
	}
	ahora := g.ahora()
	f := resumir(ests, tamanos)
	g.actualizarProgreso(ctx, r, f, ficherosDeEstado(v.Ficheros, ests), ahora)
	if f.completas && len(pendientes) == 0 {
		return true, nil
	}
	return false, g.motivoDeAbandono(ests, f, ahora, g.inicioFuente(r), v.Fuente.Usuario)
}

func (g *Gestor) inicioFuente(r *registro) time.Time {
	g.mu.Lock()
	defer g.mu.Unlock()
	return r.inicioFuente
}

// actualizarProgreso vuelca la foto en el trabajo. Guarda al cambiar de estado
// y, si no, como mucho cada GuardadoProgreso (P4). `ficheros` es el estado por
// fichero que sale en la API (T67).
func (g *Gestor) actualizarProgreso(ctx context.Context, r *registro, f foto, ficheros []Fichero, ahora time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if ctx.Err() != nil {
		return
	}
	t := &r.Trabajo
	cambio := t.Estado != f.estado
	if f.bytes > t.Bytes {
		r.ultimoByte = ahora
	}
	r.descargaEnMarcha = f.enMarcha
	t.Estado = f.estado
	t.Bytes, t.Total, t.Velocidad = f.bytes, f.total, f.velocidad
	t.PosicionCola = f.puesto
	t.Espera = f.espera
	if t.Espera != nil {
		t.Espera.Desde = r.inicioFuente.Unix()
	}
	t.Ficheros = mezclarFicheros(t.Ficheros, ficheros)
	t.Progreso = 0
	if f.total > 0 {
		t.Progreso = min(float64(f.bytes)/float64(f.total), 1)
	}
	if cambio || ahora.Sub(r.ultimoProgreso) >= g.o.GuardadoProgreso {
		r.ultimoProgreso = ahora
		g.guardarTrabajos()
	}
}

// ficherosDeEstado cruza la lista de ficheros del trabajo con la foto de sus
// descargas y saca el estado por fichero que viaja en la API (T67). Un fichero
// que baja otro trabajo de este gestor se queda «en-cola» sin bytes.
func ficherosDeEstado(lista []ficheroLista, ests []descargas.Instantanea) []Fichero {
	porRuta := make(map[string]descargas.Instantanea, len(ests))
	for _, e := range ests {
		porRuta[e.RutaRed] = e
	}
	salida := make([]Fichero, 0, len(lista))
	for _, f := range lista {
		fi := Fichero{Ruta: f.RutaRed, Total: f.Tamano, Estado: string(descargas.EnCola)}
		if e, ok := porRuta[f.RutaRed]; ok {
			if e.Total >= 0 {
				fi.Total = e.Total
			}
			fi.Bytes = e.Bytes
			fi.Estado = string(e.Fase)
			if e.Puesto > 0 {
				fi.Posicion = e.Puesto
			}
		}
		salida = append(salida, fi)
	}
	return salida
}

// estadosVivosFichero son los estados de una descarga que todavía puede
// cambiar; los finales (completa, rechazada, agotada, fallida, cancelada) no se
// pisan (T67).
var estadosVivosFichero = map[string]bool{
	string(descargas.EnCola):       true,
	string(descargas.Conectando):   true,
	string(descargas.Descargando):  true,
	string(descargas.Reintentando): true,
}

// marcarFicherosNoCompletos apunta a `estado` (cancelada o fallida) los
// ficheros que siguen vivos, para que la lista desplegada no se quede con un
// estado viejo cuando el trabajo se cancela o falla (T67). Un fichero que ya
// quedó rechazado o agotado conserva su estado.
func marcarFicherosNoCompletos(t *Trabajo, estado string) {
	for i := range t.Ficheros {
		if estadosVivosFichero[t.Ficheros[i].Estado] {
			t.Ficheros[i].Estado = estado
		}
	}
}

func marcarFicherosCancelados(t *Trabajo) { marcarFicherosNoCompletos(t, string(descargas.Cancelada)) }
func marcarFicherosFallidos(t *Trabajo)   { marcarFicherosNoCompletos(t, string(descargas.Fallida)) }

// mezclarFicheros refresca con `nuevos` los ficheros del intento actual y
// conserva los del par abandonado (ya marcados como fallidos), que no vuelven
// a venir en la lista de la nueva fuente (T67, T72).
func mezclarFicheros(viejos, nuevos []Fichero) []Fichero {
	if len(viejos) == 0 {
		return nuevos
	}
	actuales := make(map[string]bool, len(nuevos))
	for _, f := range nuevos {
		actuales[f.Ruta] = true
	}
	salida := append([]Fichero{}, nuevos...)
	for _, f := range viejos {
		if !actuales[f.Ruta] {
			salida = append(salida, f)
		}
	}
	return salida
}

// ficherosResumen deja cada fichero de un trabajo terminado en ruta y estado,
// sin bytes ni totales: la celda no necesita más (T67). Si el trabajo no trae
// la lista viva (recién cargado del disco), la reconstruye desde registro con
// el estado final (completa si acabó bien; cancelada o fallida si no), sin
// perder los ficheros de un par abandonado (T72).
func ficherosResumen(t *Trabajo, lista []ficheroLista) []Fichero {
	if len(t.Ficheros) > 0 {
		salida := make([]Fichero, 0, len(t.Ficheros))
		for _, f := range t.Ficheros {
			salida = append(salida, Fichero{Ruta: f.Ruta, Estado: f.Estado})
		}
		return salida
	}
	final := string(descargas.Fallida)
	switch t.Estado {
	case Listo, PorProcesar:
		final = string(descargas.Completa)
	case Cancelado:
		final = string(descargas.Cancelada)
	}
	salida := make([]Fichero, 0, len(lista))
	for _, f := range lista {
		salida = append(salida, Fichero{Ruta: f.RutaRed, Estado: final})
	}
	return salida
}

// motivoDeAbandono aplica los criterios del paso 5, por orden. Un fallo local
// (Fallida) no es un abandono: es un error del trabajo.
func (g *Gestor) motivoDeAbandono(ests []descargas.Instantanea, f foto, ahora, inicio time.Time, usuario string) error {
	for _, e := range ests {
		if e.Fase == descargas.Fallida {
			if e.Error != "" {
				return errors.New(e.Error)
			}
			return fmt.Errorf("No se pudo escribir %s en el disco", e.RutaLocal)
		}
	}
	for _, e := range ests {
		if e.Fase == descargas.Rechazada || e.Fase == descargas.Agotada {
			if e.Error != "" {
				return &abandono{e.Error}
			}
			return &abandono{fmt.Sprintf("%s no quiso enviar %s", usuario, e.RutaRed)}
		}
	}
	for _, e := range ests {
		if !e.SinConexionDesde.IsZero() && ahora.Sub(e.SinConexionDesde) >= g.o.TopeDesconexion {
			return &abandono{fmt.Sprintf("%s lleva %s sin conexión", usuario, minutos(g.o.TopeDesconexion))}
		}
	}
	for _, e := range ests {
		if e.Fase == descargas.Reintentando && e.Causa == descargas.Atasco {
			if e.Error != "" {
				return &abandono{e.Error}
			}
			return &abandono{fmt.Sprintf("Sin datos de %s durante 90 s", usuario)}
		}
	}
	if !f.conByte && ahora.Sub(inicio) >= g.o.TopeSinEmpezar {
		return &abandono{fmt.Sprintf("%s no empezó a enviar en %s", usuario, minutos(g.o.TopeSinEmpezar))}
	}
	return nil
}

// minutos escribe una duración como «10 min» (o en segundos si es menor).
func minutos(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%d s", int(d/time.Second))
	}
	return fmt.Sprintf("%d min", int(d/time.Minute))
}

// cambiarFuente apunta el fallo, busca la siguiente fuente y reinicia el
// trabajo con ella. Devuelve false si el trabajo ha terminado (fallido) o ha
// sido cancelado.
func (g *Gestor) cambiarFuente(ctx context.Context, r *registro, red Red, motivo string) bool {
	g.mu.Lock()
	if ctx.Err() != nil {
		g.mu.Unlock()
		return false
	}
	g.apuntarFallo(r.Fuente.Usuario)
	r.Descartadas = append(r.Descartadas, r.Fuente.ID)
	g.guardarTrabajos()
	v := *r
	hist := make(map[string]puntuacion.Historial, len(g.historial))
	for u, h := range g.historial {
		hist[u] = h
	}
	g.mu.Unlock()

	candidatas := g.candidatas(v, red, hist)
	if v.Trabajo.Intento >= MaxIntentos || len(candidatas) == 0 {
		borrarCarpeta(carpetaTrabajo(&v))
		g.cambiar(ctx, r, func(r *registro) { marcarFallido(r, motivo, g.ahora()) })
		log.Printf("soulseek: el trabajo %s falló: %s", v.Trabajo.ID, motivo)
		return false
	}
	log.Printf("soulseek: el trabajo %s cambia de fuente (%s)", v.Trabajo.ID, motivo)
	return g.cambiar(ctx, r, func(r *registro) {
		nueva := candidatas[0]
		r.Trabajo.Intento++
		r.Fuente = nueva
		r.Trabajo.Fuente = FuenteBreve{Usuario: nueva.Usuario, Carpeta: nueva.Carpeta}
		r.Ficheros = []ficheroLista{}
		// Los ficheros del par abandonado se conservan marcados como fallidos:
		// la ficha los pinta en rojo para no repetirlo (T72).
		marcarFicherosFallidos(&r.Trabajo)
		r.Trabajo.Error = ""
		r.Trabajo.Progreso, r.Trabajo.Bytes, r.Trabajo.Total = 0, 0, 0
		r.Trabajo.Velocidad = 0
		r.Trabajo.PosicionCola = nil
		r.Trabajo.Espera = nil
		r.inicioFuente = g.ahora()
	})
}
