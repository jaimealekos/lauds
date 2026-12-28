// La confirmación por datos de la edición instantánea: el lote compone sus
// mapas y pregunta a Plex por las pistas de la foto. Si todas siguen con su
// clave y ya están en la ruta esperada, se confirma sin reasignar ni
// reconstruir. Si alguna desaparece, el lote pasa de tope o se agota el plazo,
// se sigue el camino lento de siempre.
package edicion

import (
	"context"
	"errors"
	"fmt"
	"log"
	"regexp"
	"sort"
	"strings"
	"time"

	"lauds/modules/lauds/servidor/edicion/identidad"
	"lauds/modules/lauds/servidor/edicion/plexed"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/plex"
)

// maxIntentosCapa acota cuántas operaciones de delante se apartan de la capa en un
// intento de confirmar un lote.
const maxIntentosCapa = 8

// claveLote identifica un lote: cada servidor Plex tiene su capa y su sección.
type claveLote struct {
	maquina string
	seccion int64
}

// procesarLote reparte el lote por servidor y sección y lo confirma. Cada
// sección tiene su propia capa, así que se confirma por separado conservando
// el orden.
func (r *Rutas) procesarLote(lote []*pendiente) {
	grupos := map[claveLote][]*pendiente{}
	for _, p := range lote {
		clave := claveLote{maquina: p.Maquina, seccion: p.Seccion}
		grupos[clave] = append(grupos[clave], p)
	}
	claves := make([]claveLote, 0, len(grupos))
	for clave := range grupos {
		claves = append(claves, clave)
	}
	sort.Slice(claves, func(i, j int) bool {
		if claves[i].maquina != claves[j].maquina {
			return claves[i].maquina < claves[j].maquina
		}
		return claves[i].seccion < claves[j].seccion
	})
	for i, clave := range claves {
		r.cola.fijarGruposSinProcesar(len(claves) - i - 1)
		r.procesarGrupo(clave, grupos[clave])
	}
}

// procesarGrupo confirma un grupo de la misma máquina y sección, junto con lo que
// espera en su lote y lo apartado que encadena con él. Lo que no se pueda confirmar
// ahora se aparta: el trabajador nunca espera a Plex entre intentos.
func (r *Rutas) procesarGrupo(clave claveLote, grupo []*pendiente) {
	grupo = append(grupo, r.cola.absorber(clave, grupo)...)
	ordenarPorSecuencia(grupo)
	srv, err := r.servidorDe(clave)
	if err != nil {
		r.cola.apartarGrupo(grupo, fmt.Sprintf("Sin confirmar hasta que haya una sesión de ese Plex: %v", err), false)
		return
	}
	grupo, err = r.intentarGrupo(srv, clave, grupo)
	if err == nil || r.parando() {
		return
	}
	aviso, vuelve := avisoDeApartada(err)
	log.Printf("[edicion] lote %v: %s", idsDe(grupo), aviso)
	r.cola.apartarGrupo(grupo, aviso, vuelve)
}

// avisoDeApartada da el aviso de un intento fallido y si tiene sentido reintentar:
// un 4xx es una respuesta y repetir no la cambia hasta que cambie la sesión.
func avisoDeApartada(err error) (string, bool) {
	var f *fallo.Error
	if errors.As(err, &f) {
		if f.Estado < 500 {
			return fmt.Sprintf("Plex rechaza la confirmación; no se reintentará hasta una sesión nueva. Se puede deshacer o descartar: %v", err), false
		}
		return fmt.Sprintf("Plex no responde; se reintentará la confirmación: %v", err), true
	}
	return fmt.Sprintf("Sin confirmar; se reintentará. Se puede deshacer o descartar: %v", err), true
}

// intento es un intento completo de confirmar un grupo. Un error de sus pasos
// significa que nada se ha cerrado: capa y foto siguen como estaban.
type intento struct {
	r       *Rutas
	c       contexto
	clave   claveLote
	conCapa bool
	grupo   []*pendiente
	tocadas []plexed.Seccion
	avisos  []string
	errScan error
	// sinAcabar: algún escaneo no acabó a tiempo, así que lo que aún no esté casado
	// puede ser solo que Plex no ha llegado.
	sinAcabar bool
}

// intentarGrupo hace un intento y devuelve el grupo, quizá crecido.
func (r *Rutas) intentarGrupo(srv plex.Servidor, clave claveLote, grupo []*pendiente) ([]*pendiente, error) {
	ctx, cancelar := context.WithTimeout(r.ctxBase, topeAsentar)
	defer cancelar()
	secciones, err := r.seccionesDe(ctx, srv)
	if err != nil {
		return grupo, err
	}
	in := &intento{
		r: r, c: contexto{srv: srv, secciones: secciones}, clave: clave,
		conCapa: clave.seccion != 0 && r.capa != nil, grupo: grupo,
	}
	// Si el escaneo falla y hay capa, el lote se reintenta entero. Sin capa se
	// conserva el flujo de siempre y el fallo de escaneo cierra la operación.
	in.escanear(ctx, carpetasDelLote(grupo))
	if in.errScan != nil && in.conCapa {
		return in.grupo, in.errScan
	}
	if in.conCapa {
		confirmado, err := in.caminoRapido(ctx)
		if err != nil || confirmado {
			return in.grupo, err
		}
	}
	return in.grupo, in.caminoLento(ctx)
}

// escanear pide el escaneo de las carpetas y acumula lo que devuelve.
func (in *intento) escanear(ctx context.Context, carpetas []string) {
	anotar := func(paso string, causa error) {
		log.Printf("[edicion] lote %v: %s: %v", idsDe(in.grupo), paso, causa)
		if in.errScan == nil {
			in.errScan = fmt.Errorf("No se pudo %s: %w", paso, causa)
		}
	}
	tocadas, avisos := in.r.escanear(ctx, in.c, carpetas, anotar)
	in.tocadas = unirSecciones(in.tocadas, tocadas)
	in.avisos = append(in.avisos, avisos...)
	in.sinAcabar = in.sinAcabar || len(avisos) > 0
}

// caminoRapido sondea Plex y, si todo está donde debe, confirma y cierra. Lo que
// llegue mientras se sondea puede dejar la ruta final donde Plex ya está, así que
// se prueba otra vez antes de pasar al camino lento.
func (in *intento) caminoRapido(ctx context.Context) (bool, error) {
	r := in.r
	for !necesitaCaminoLento(fotoDelLote(in.grupo), r.topeDiscos()) {
		r.estadoDe(in.grupo, estadoAsentando)
		confirmado, err := r.confirmarPorDatos(ctx, in.c.srv, fotoDelLote(in.grupo), componerMapa(in.grupo))
		if err != nil {
			return false, err
		}
		if confirmado {
			reconstruido, err := in.confirmar()
			if err != nil {
				return false, err
			}
			in.cerrar(nil, reconstruido)
			return true, nil
		}
		mas := r.cola.absorber(in.clave, in.grupo)
		if len(mas) == 0 {
			return false, nil
		}
		in.grupo = append(in.grupo, mas...)
		ordenarPorSecuencia(in.grupo)
		in.escanear(ctx, carpetasDelLote(mas))
		if in.errScan != nil {
			return false, in.errScan
		}
	}
	return false, nil
}

// caminoLento reasigna, vacía la papelera si procede, reconstruye agrupando y solo
// entonces confirma la capa y cierra. Un fallo de escaneo sin capa deja la operación
// en fallo, como el flujo de siempre.
func (in *intento) caminoLento(ctx context.Context) error {
	r := in.r
	r.estadoDe(in.grupo, estadoEscaneando)
	claves, err := in.reasignar(ctx)
	if err != nil {
		return err
	}
	if len(in.tocadas) > 0 {
		in.vaciarPapelera(ctx)
		if err := r.esperarReindexado(in.tocadas, in.c.srv); err != nil {
			return err
		}
	}
	reconstruido, err := in.confirmar()
	if err != nil {
		return err
	}
	in.cerrar(claves, reconstruido || len(in.tocadas) > 0)
	return nil
}

// reasignar devuelve a Plex lo que perdió. Si algo no se pudo devolver, da error:
// la foto sigue guardada y repetir completa lo que faltó. Lo que sigue sin casar con
// el escaneo acabado no es un fallo: Plex no tiene esos ficheros, y queda en aviso.
func (in *intento) reasignar(ctx context.Context) (map[int64]int64, error) {
	foto := fotoDelLote(in.grupo)
	if foto == nil || len(foto.Pistas) == 0 {
		return map[int64]int64{}, nil
	}
	in.r.estadoDe(in.grupo, estadoReasignando)
	informe, err := in.r.identidad.Reasignar(ctx, in.c.srv, *foto, componerMapa(in.grupo))
	if err != nil {
		return nil, err
	}
	if informe.Fallo != nil {
		return nil, fmt.Errorf("no se pudo devolver la identidad: %s: %w", strings.Join(informe.Avisos, "; "), informe.Fallo)
	}
	if len(informe.SinCasar) > 0 && in.sinAcabar {
		return nil, fmt.Errorf("Plex aún no tiene %d pistas, entre ellas %s", len(informe.SinCasar), informe.SinCasar[0])
	}
	in.avisos = append(in.avisos, avisosDeInforme(informe)...)
	return informe.ClavesNuevas, nil
}

// vaciarPapelera la vacía si el escaneo acabó, nada quedó sin casar y no hay otra
// operación esperando su reasignación ni otra escritura con el turno, que aún puede
// estar casando lo suyo: la papelera conserva sus datos.
func (in *intento) vaciarPapelera(ctx context.Context) {
	causaMedia := false
	for _, p := range in.grupo {
		causaMedia = causaMedia || p.Causa != ""
	}
	if in.errScan != nil || causaMedia || len(in.avisos) > 0 || in.r.cola.hayPendientes() || len(in.r.turno) > 0 {
		in.avisos = append(in.avisos, mensajeSinVaciar)
		return
	}
	for _, s := range in.tocadas {
		if err := in.r.plex.VaciarPapelera(ctx, in.c.srv, s.ID); err != nil {
			in.avisos = append(in.avisos, fmt.Sprintf("No se pudo vaciar la papelera de Plex: %v", err))
		}
	}
}

// confirmar confirma la capa del grupo. Si tuvo que descartar un huérfano, su
// cambio ya no se publica y la base puede estar vieja: reconstruye y dice si pudo.
func (in *intento) confirmar() (bool, error) {
	if !in.conCapa {
		return false, nil
	}
	huerfano, err := in.r.confirmarCapa(in.c.srv, in.clave.seccion, idsDe(in.grupo))
	if err != nil || !huerfano {
		return false, err
	}
	s, ok := seccionPorID(in.c.secciones, in.clave.seccion)
	if !ok {
		in.avisos = append(in.avisos, fmt.Sprintf("Plex ya no tiene la sección %d: no se pudo reconstruir tras descartar un cambio huérfano", in.clave.seccion))
		return false, nil
	}
	if err := in.r.esperarReindexado([]plexed.Seccion{s}, in.c.srv); err != nil {
		in.avisos = append(in.avisos, fmt.Sprintf("Se descartó un cambio huérfano y no se pudo reconstruir el índice: %v", err))
		return false, nil
	}
	return true, nil
}

// cerrar cierra todas las operaciones del grupo.
func (in *intento) cerrar(claves map[int64]int64, reconstruido bool) {
	for _, p := range in.grupo {
		in.r.cerrarPendiente(p, claves, in.avisos, reconstruido, in.errScan)
	}
}

// esperarReindexado programa la reconstrucción y devuelve su resultado.
func (r *Rutas) esperarReindexado(tocadas []plexed.Seccion, srv plex.Servidor) error {
	hecho := r.programarReindexado(tocadas, srv)
	if hecho == nil {
		return nil
	}
	select {
	case err := <-hecho:
		return err
	case <-r.cerrar:
		return context.Canceled
	}
}

// seccionPorID busca una sección por su clave.
func seccionPorID(secciones []plexed.Seccion, id int64) (plexed.Seccion, bool) {
	for _, s := range secciones {
		if s.ID == id {
			return s, true
		}
	}
	return plexed.Seccion{}, false
}

// servidorDe devuelve la sesión actual si es de la máquina del grupo. Es siempre la
// última: tras iniciar sesión de nuevo no vale el token con el que se hizo la
// operación.
func (r *Rutas) servidorDe(clave claveLote) (plex.Servidor, error) {
	srv, ok := r.cola.servidor()
	if !ok {
		return plex.Servidor{}, fmt.Errorf("no hay sesión con la máquina %q", clave.maquina)
	}
	if clave.maquina != "" && srv.MachineID != clave.maquina {
		return plex.Servidor{}, fmt.Errorf("la sesión es de la máquina %q, no de %q", srv.MachineID, clave.maquina)
	}
	return srv, nil
}

// esNoEncontradoPlex dice si el error es el 404 de una pista o disco que Plex
// ya no tiene: eso no es «Plex no responde», hay que ir al camino lento.
func esNoEncontradoPlex(err error) bool {
	var f *fallo.Error
	return errors.As(err, &f) && f.Estado == 404
}

// confirmarCapa confirma los cambios del lote en la capa de su sección y dice si
// tuvo que descartar un huérfano. Lo que estorbe delante se resuelve según qué sea:
// un huérfano o algo marcado se descarta, una apartada pasa detrás y una operación
// en marcha obliga a reintentar.
func (r *Rutas) confirmarCapa(srv plex.Servidor, seccion int64, ids []string) (bool, error) {
	if r.capa == nil || seccion == 0 {
		return false, nil
	}
	huerfano := false
	for intento := 0; intento < maxIntentosCapa; intento++ {
		err := r.capa.ConfirmarRutas(srv, seccion, ids)
		if err == nil {
			return huerfano, nil
		}
		delante, ok := huerfanoDeError(err)
		if !ok {
			return huerfano, err
		}
		esta, descartable := r.cola.paraDescartar(delante)
		if esta && !descartable {
			detras, errDetras := r.cola.pasarDetras(delante, ids)
			if errDetras != nil {
				return huerfano, errDetras
			}
			if !detras {
				return huerfano, err
			}
			continue
		}
		log.Printf("[edicion] se descarta el huérfano %s de la capa: %v", delante, err)
		if errDescartar := r.capa.DescartarRutas(srv, seccion, []string{delante}); errDescartar != nil {
			return huerfano, errDescartar
		}
		if esta {
			r.cola.quitar(delante)
		} else {
			huerfano = true
		}
	}
	return huerfano, fmt.Errorf("la capa de la sección %d no deja confirmar el lote", seccion)
}

// reHuerfano saca el id de la operación que ConfirmarRutas nombra como
// anterior.
var reHuerfano = regexp.MustCompile(`antes que "([^"]+)"`)

// huerfanoDeError devuelve la operación anterior que impide confirmar.
func huerfanoDeError(err error) (string, bool) {
	m := reHuerfano.FindStringSubmatch(err.Error())
	if len(m) != 2 {
		return "", false
	}
	return m[1], true
}

// confirmarPorDatos sondea las pistas de los discos de la foto hasta que todas
// estén en la ruta esperada. Devuelve false para pasar al camino lento: falta
// alguna clave o se agotó el plazo.
func (r *Rutas) confirmarPorDatos(ctx context.Context, srv plex.Servidor, foto *identidad.Foto, mapa map[string]string) (bool, error) {
	if foto == nil || len(foto.Pistas) == 0 {
		return true, nil
	}
	discos := discosDeFoto(foto)
	if len(discos) == 0 {
		return false, nil
	}
	limite := time.Now().Add(r.plazo())
	traductor := r.ajustes().Traductor()
	for {
		actuales := make(map[int64]plexed.Pista, len(foto.Pistas))
		for _, clave := range discos {
			pistas, err := r.plex.PistasDeDisco(ctx, srv, clave)
			if err != nil {
				if esNoEncontradoPlex(err) {
					return false, nil
				}
				return false, err
			}
			for _, p := range pistas {
				actuales[p.Clave] = p
			}
		}
		todas := true
		for _, fp := range foto.Pistas {
			actual, ok := actuales[fp.Clave]
			if !ok {
				return false, nil
			}
			local := traductor.LocalOIgual(actual.Fichero)
			if !mismaRuta(local, aplicarMapa(mapa, fp.Fichero)) {
				todas = false
				break
			}
		}
		if todas {
			return true, nil
		}
		if !time.Now().Before(limite) {
			log.Printf("[edicion] el camino rápido agotó su plazo con los discos %v", discos)
			return false, nil
		}
		if !r.esperarOParar(r.intervalo()) {
			return false, context.Canceled
		}
	}
}

// necesitaCaminoLento dice si el lote no debe intentar el camino rápido.
func necesitaCaminoLento(foto *identidad.Foto, tope int) bool {
	if foto == nil {
		return false
	}
	if len(discosDeFoto(foto)) > tope {
		return true
	}
	return false
}

// discosDeFoto devuelve las claves de disco de la foto, sin repetir.
func discosDeFoto(foto *identidad.Foto) []int64 {
	if foto == nil {
		return nil
	}
	vistos := map[int64]bool{}
	var discos []int64
	for _, d := range foto.Discos {
		if d.Clave != 0 && !vistos[d.Clave] {
			vistos[d.Clave] = true
			discos = append(discos, d.Clave)
		}
	}
	for _, p := range foto.Pistas {
		if p.ClaveDisco != 0 && !vistos[p.ClaveDisco] {
			vistos[p.ClaveDisco] = true
			discos = append(discos, p.ClaveDisco)
		}
	}
	return discos
}

// fotoDelLote junta las fotos quedándose, por pista, disco y lista, con la más
// antigua.
func fotoDelLote(grupo []*pendiente) *identidad.Foto {
	var salida *identidad.Foto
	for _, p := range grupo {
		if p.Foto == nil {
			continue
		}
		if salida == nil {
			copia := *p.Foto
			salida = &copia
			continue
		}
		if p.Foto.Hora < salida.Hora {
			salida.Hora = p.Foto.Hora
		}
		salida.Carpetas = append(salida.Carpetas, p.Foto.Carpetas...)
		for _, fp := range p.Foto.Pistas {
			if !tieneFotoPista(salida.Pistas, fp.Clave) {
				salida.Pistas = append(salida.Pistas, fp)
			}
		}
		for _, fd := range p.Foto.Discos {
			if !tieneDisco(salida.Discos, fd.Clave) {
				salida.Discos = append(salida.Discos, fd)
			}
		}
		for _, fl := range p.Foto.Listas {
			if !tieneLista(salida.Listas, fl.Clave) {
				salida.Listas = append(salida.Listas, fl)
			}
		}
	}
	return salida
}

// tieneFotoPista dice si la foto ya trae esa pista.
func tieneFotoPista(pistas []identidad.FotoPista, clave int64) bool {
	for _, p := range pistas {
		if p.Clave == clave {
			return true
		}
	}
	return false
}

// componerMapa compone los mapas del lote en orden de llegada. Solo ve cadenas
// lineales, porque choque retiene antes del disco lo que no lo es. Las claves son
// rutas de origen y los valores, destinos finales: una sola pasada de aplicarMapa
// da dónde acaba una ruta tras todo el lote.
func componerMapa(grupo []*pendiente) map[string]string {
	resultado := map[string]string{}
	for _, p := range grupo {
		compuesto := make(map[string]string, len(resultado)+len(p.Mapa))
		for de, a := range resultado {
			compuesto[de] = aplicarMapa(p.Mapa, a)
		}
		for de, a := range p.Mapa {
			if _, ya := resultado[de]; !ya {
				compuesto[de] = a
			}
		}
		resultado = compuesto
	}
	return resultado
}

// componible dice si un mapa nuevo continúa lo compuesto sin ambigüedad. Enlaza si
// su origen es un destino pendiente o una carpeta que lo contiene (A→B y B→C, X→A/X
// y A→B), y entonces puede volver a su origen (A→B y B→A). Cualquier otro roce con
// un origen o un destino reutiliza una ruta y no se sabe de qué habla: A→B, C→A,
// A/s→D.
func componible(previo, nuevo map[string]string) bool {
	for de, a := range nuevo {
		for origen, destino := range previo {
			if dentroDe(de, destino) {
				if rutasSolapan(a, origen) && !mismaRuta(a, origen) {
					return false
				}
				continue
			}
			if rutasSolapan(de, destino) || rutasSolapan(de, origen) || rutasSolapan(a, destino) || rutasSolapan(a, origen) {
				return false
			}
		}
	}
	return true
}

// rutasSolapan dice si una ruta es la otra o contiene a la otra.
func rutasSolapan(a, b string) bool {
	return dentroDe(a, b) || dentroDe(b, a)
}

// mapasSolapan dice si dos mapas comparten alguna ruta, de origen o de destino.
func mapasSolapan(m1, m2 map[string]string) bool {
	for de1, a1 := range m1 {
		for de2, a2 := range m2 {
			if rutasSolapan(de1, de2) || rutasSolapan(de1, a2) || rutasSolapan(a1, de2) || rutasSolapan(a1, a2) {
				return true
			}
		}
	}
	return false
}

// aplicarMapa pasa una ruta por un mapa viejo → nuevo con la misma función
// que usa la identidad para casar (una sola pasada, prefijo más largo).
func aplicarMapa(mapa map[string]string, ruta string) string {
	if len(mapa) == 0 {
		return ruta
	}
	if nueva, ok := identidad.RutaNueva(ruta, mapa); ok {
		return nueva
	}
	return ruta
}

// carpetasDelLote junta las carpetas que Plex tiene que escanear.
func carpetasDelLote(grupo []*pendiente) []string {
	var carpetas []string
	for _, p := range grupo {
		carpetas = append(carpetas, p.Carpetas...)
	}
	return carpetas
}

// idsDe devuelve los ids del lote.
func idsDe(grupo []*pendiente) []string {
	ids := make([]string, 0, len(grupo))
	for _, p := range grupo {
		ids = append(ids, p.ID)
	}
	return ids
}

// estadoDe pone el mismo estado a todo el lote.
func (r *Rutas) estadoDe(grupo []*pendiente, estado string) {
	for _, p := range grupo {
		r.ops.estado(p.ID, estado)
	}
}

// cerrarPendiente apunta el asiento final con el mismo ID, cierra la operación
// y la quita de la cola persistida.
func (r *Rutas) cerrarPendiente(p *pendiente, claves map[int64]int64, avisos []string, reconstruido bool, causa error) {
	inversa := reescribirInversa(p.Inversa, claves)
	estado, mensaje := estadoListo, ""
	if causa == nil && p.Causa != "" {
		causa = fmt.Errorf("%s", p.Causa)
	}
	if causa != nil {
		estado, mensaje = estadoFallo, causa.Error()
	}
	detalle := p.Detalle
	if len(detalle) == 0 {
		detalle = aCrudo(map[string]any{})
	}
	r.ops.claves(p.ID, claves)
	r.ops.avisos(p.ID, avisos)
	r.ops.reconstruido(p.ID, reconstruido)
	r.registro.agregar(Asiento{
		ID: p.ID, H: r.ahora().Unix(), Tipo: p.Tipo, Usuario: p.Usuario,
		Detalle: detalle, Inversa: inversa, Estado: estado, Error: mensaje,
	})
	cobrado, errPersistir := r.cola.borrarArchivo(p.ID)
	if errPersistir != nil {
		avisos = append(avisos, "No se pudo guardar la cola de pendientes: "+errPersistir.Error())
		r.ops.avisos(p.ID, avisos)
	}
	r.ops.terminar(p.ID, estado, mensaje, inversa != nil)
	if cobrado {
		r.fondo.Done()
	}
}

// programarReindexado acumula por máquina las secciones que hay que reconstruir y
// lanza una sola construcción tras esperaReindexar sin que llegue otra. El canal
// devuelto da el resultado; quien no lo espere puede ignorarlo.
func (r *Rutas) programarReindexado(tocadas []plexed.Seccion, srv plex.Servidor) <-chan error {
	if len(tocadas) == 0 || r.reconstruir == nil {
		return nil
	}
	r.reindexMu.Lock()
	defer r.reindexMu.Unlock()
	if r.reindexPendientes == nil {
		r.reindexPendientes = map[string]*reindexMaquina{}
	}
	pendiente := r.reindexPendientes[srv.MachineID]
	if pendiente == nil {
		pendiente = &reindexMaquina{}
		r.reindexPendientes[srv.MachineID] = pendiente
	}
	pendiente.srv = srv
	pendiente.secciones = unirSecciones(pendiente.secciones, tocadas)
	hecho := make(chan error, 1)
	r.reindexEsperas = append(r.reindexEsperas, hecho)
	espera := r.esperaReindexarActual()
	if r.capa == nil {
		// Sin índice (pruebas o instalación sin analizar) no hay nada que
		// agrupar: se reconstruye como el flujo de siempre.
		espera = 0
	}
	// Si Stop devuelve false el temporizador ya saltó: reindexarAgrupado está
	// esperando este cerrojo y se llevará también estas secciones.
	if r.reindexTimer == nil {
		r.fondo.Add(1)
		r.reindexTimer = time.AfterFunc(espera, r.reindexarAgrupado)
	} else if r.reindexTimer.Stop() {
		r.reindexTimer.Reset(espera)
	}
	return hecho
}

// reindexarAgrupado hace una sola construcción por sección de cada máquina, con
// la sesión de esa máquina, y da el resultado a quien lo espere.
func (r *Rutas) reindexarAgrupado() {
	defer r.fondo.Done()
	r.reindexMu.Lock()
	pendientes := r.reindexPendientes
	esperas := r.reindexEsperas
	r.reindexPendientes = nil
	r.reindexEsperas = nil
	r.reindexTimer = nil
	r.reindexMu.Unlock()

	ctx, cancelar := context.WithTimeout(r.ctxBase, topeAsentar)
	defer cancelar()
	var errs []error
	for _, m := range pendientes {
		for _, s := range m.secciones {
			if err := r.reconstruir(ctx, m.srv, seccionIndice(s)); err != nil {
				log.Printf("[edicion] reindexar la sección %d: %v", s.ID, err)
				errs = append(errs, fmt.Errorf("reindexar la sección %d: %w", s.ID, err))
			}
		}
	}
	err := errors.Join(errs...)
	for _, hecho := range esperas {
		hecho <- err
	}
}

// unirSecciones junta dos listas de secciones sin repetir.
func unirSecciones(a, b []plexed.Seccion) []plexed.Seccion {
	vistas := make(map[int64]bool, len(a)+len(b))
	salida := make([]plexed.Seccion, 0, len(a)+len(b))
	for _, lista := range [][]plexed.Seccion{a, b} {
		for _, s := range lista {
			if vistas[s.ID] {
				continue
			}
			vistas[s.ID] = true
			salida = append(salida, s)
		}
	}
	return salida
}

// intervalo es el intervalo de confirmación (inyectable en pruebas).
func (r *Rutas) intervalo() time.Duration {
	if r.intervaloConfirmar <= 0 {
		return intervaloConfirmar
	}
	return r.intervaloConfirmar
}

// plazo es el plazo del camino rápido (inyectable en pruebas).
func (r *Rutas) plazo() time.Duration {
	if r.plazoConfirmar <= 0 {
		return plazoConfirmar
	}
	return r.plazoConfirmar
}

// topeDiscos es el tope de discos para el camino rápido (inyectable).
func (r *Rutas) topeDiscos() int {
	if r.topeDiscosConfirmar <= 0 {
		return topeDiscosConfirmar
	}
	return r.topeDiscosConfirmar
}

// esperaReindexarActual devuelve la espera de agrupación (inyectable).
func (r *Rutas) esperaReindexarActual() time.Duration {
	if r.esperaReindexarRetraso <= 0 {
		return esperaReindexar
	}
	return r.esperaReindexarRetraso
}

// esperaReintento devuelve la espera n de la lista de reintentos.
func (r *Rutas) esperaReintento(n int) time.Duration {
	reintentos := r.reintentosPlex
	if len(reintentos) == 0 {
		reintentos = reintentosPlex
	}
	if n >= len(reintentos) {
		return reintentos[len(reintentos)-1]
	}
	return reintentos[n]
}

// esperarOParar duerme d salvo que el servidor se esté apagando.
func (r *Rutas) esperarOParar(d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-r.cerrar:
		return false
	}
}

// servidor devuelve el Plex que dio una petición.
func (c *cola) servidor() (plex.Servidor, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.srv, c.haySrv
}
