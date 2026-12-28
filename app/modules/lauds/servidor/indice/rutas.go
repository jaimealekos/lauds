// La capa de rutas de la edición instantánea.
//
// Cada entrada guarda dos índices: la base, que es lo que dio Plex más los
// cambios ya confirmados, y el publicado, que es la base con la capa aplicada.
// Nunca se invierte nada: si la capa está vacía, base y publicado comparten los
// mismos bytes y en disco solo se guarda la base. Los cambios se aplican en
// orden de llegada y solo por prefijo de carpeta completo.
//
// La capa se guarda en <carpetaDatos>/edicion/rutas-pendientes.json. Un fallo al
// guardarla se devuelve y no se toca el índice. Si el fichero está ilegible se
// aparta con sufijo y hora y no se vuelve a escribir hasta reiniciar.
package indice

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"lauds/modules/lauds/servidor/disco"
	"lauds/modules/lauds/servidor/modelo"
	"lauds/modules/lauds/servidor/plex"
)

// maxHechas es cuántos cambios confirmados recuerda cada sección para no
// readmitir sus reintentos. Un reintento llega poco después de la confirmación;
// mil operaciones de margen acotan la memoria de un servidor siempre encendido.
const maxHechas = 1000

// CambioRuta es una carpeta que cambió en el disco y que Plex aún puede no conocer.
type CambioRuta struct {
	Operacion string `json:"operacion"`
	De        string `json:"de"` // ruta de este equipo, limpia
	A         string `json:"a"`
}

// claveRutas identifica la capa de una sección. No lleva la huella de los
// pares: el cambio es del disco de este equipo y vale para cualquier forma de
// traducir las rutas de Plex.
type claveRutas struct {
	maquina string
	seccion int64
}

// cambioRuta es un cambio de la capa con su orden de llegada.
type cambioRuta struct {
	CambioRuta
	id int64
}

// cambioConfirmado es un cambio que ya salió de la capa. Las construcciones
// que empezaron antes de la confirmación todavía tienen que aplicarlo a su base.
type cambioConfirmado struct {
	cambioRuta
	confirmadaEn int64
}

// ficheroRutas es el JSON de la capa persistida.
type ficheroRutas struct {
	Secciones []seccionRutas `json:"secciones"`
}

// seccionRutas es la capa pendiente de una sección.
type seccionRutas struct {
	Maquina string       `json:"maquina"`
	Seccion int64        `json:"seccion"`
	Cambios []CambioRuta `json:"cambios"`
}

// rutaRutas es el fichero de la capa.
func (a *Almacen) rutaRutas() string {
	return filepath.Join(a.carpeta, "edicion", "rutas-pendientes.json")
}

// cargarRutas recarga la capa al arrancar. Un fichero que no está no es un
// error; uno ilegible se aparta y deja el almacén marcado para no pisarlo.
func (a *Almacen) cargarRutas() {
	ruta := a.rutaRutas()
	datos, err := os.ReadFile(ruta)
	if err != nil {
		if os.IsNotExist(err) {
			return
		}
		a.apartarCapa(ruta, err)
		return
	}
	var f ficheroRutas
	if err := json.Unmarshal(datos, &f); err != nil {
		a.apartarCapa(ruta, err)
		return
	}
	for _, s := range f.Secciones {
		if err := validarCambios(s.Cambios); err != nil {
			a.apartarCapa(ruta, err)
			return
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, s := range f.Secciones {
		kr := claveRutas{maquina: s.Maquina, seccion: s.Seccion}
		for _, c := range s.Cambios {
			a.secuencia++
			a.rutas[kr] = append(a.rutas[kr], cambioRuta{CambioRuta: c, id: a.secuencia})
		}
	}
}

// apartarCapa mueve a un lado el fichero ilegible, con sufijo y hora, para no
// perder lo que hubiera dentro. El almacén queda bloqueado para escrituras de
// capa hasta el siguiente arranque.
func (a *Almacen) apartarCapa(ruta string, causa error) {
	apartada := fmt.Sprintf("%s.roto-%s", ruta, time.Now().Format("20060102-150405.000000000"))
	err := os.Rename(ruta, apartada)
	a.mu.Lock()
	defer a.mu.Unlock()
	if err != nil {
		log.Printf("[index] no se pudo apartar la capa ilegible %s: %v", ruta, err)
		a.rutasRotas = fmt.Errorf("la capa de rutas %s está ilegible: %w", ruta, causa)
		return
	}
	log.Printf("[index] la capa de rutas %s está ilegible y se apartó en %s: %v", ruta, apartada, causa)
	a.rutasRotas = fmt.Errorf("la capa de rutas %s está ilegible y se apartó en %s: %w", ruta, apartada, causa)
}

// guardarRutas escribe la capa entera de forma atómica. Crea DATA_DIR/edicion
// si no existe.
func (a *Almacen) guardarRutas(rutas map[claveRutas][]cambioRuta) error {
	f := ficheroRutas{Secciones: make([]seccionRutas, 0, len(rutas))}
	claves := make([]claveRutas, 0, len(rutas))
	for k, cambios := range rutas {
		if len(cambios) > 0 {
			claves = append(claves, k)
		}
	}
	sort.Slice(claves, func(i, j int) bool {
		if claves[i].maquina != claves[j].maquina {
			return claves[i].maquina < claves[j].maquina
		}
		return claves[i].seccion < claves[j].seccion
	})
	for _, k := range claves {
		cambios := rutas[k]
		guardados := make([]CambioRuta, len(cambios))
		for i, c := range cambios {
			guardados[i] = c.CambioRuta
		}
		f.Secciones = append(f.Secciones, seccionRutas{
			Maquina: k.maquina,
			Seccion: k.seccion,
			Cambios: guardados,
		})
	}
	datos, err := json.Marshal(f)
	if err != nil {
		return err
	}
	ruta := a.rutaRutas()
	if err := os.MkdirAll(filepath.Dir(ruta), 0o755); err != nil {
		return fmt.Errorf("no se pudo crear la carpeta de edición %s: %w", filepath.Dir(ruta), err)
	}
	return disco.EscribirAtomico(ruta, datos)
}

// copiaRutas devuelve una copia profunda de la capa: los borradores se cambian
// fuera del cerrojo y solo se publican cuando el disco los ha aceptado.
func copiaRutas(origen map[claveRutas][]cambioRuta) map[claveRutas][]cambioRuta {
	copia := make(map[claveRutas][]cambioRuta, len(origen))
	for k, cambios := range origen {
		copia[k] = append([]cambioRuta(nil), cambios...)
	}
	return copia
}

// separarOperaciones quita de cambios los que llevan una de esas operaciones.
func separarOperaciones(cambios []cambioRuta, quitar map[string]bool) (resto, quitados []cambioRuta) {
	resto = make([]cambioRuta, 0, len(cambios))
	for _, c := range cambios {
		if quitar[c.Operacion] {
			quitados = append(quitados, c)
			continue
		}
		resto = append(resto, c)
	}
	return resto, quitados
}

// conjunto pasa una lista de operaciones a un mapa para las búsquedas.
func conjunto(operaciones []string) map[string]bool {
	m := make(map[string]bool, len(operaciones))
	for _, op := range operaciones {
		m[op] = true
	}
	return m
}

// claveCambio identifica un reintento del mismo cambio.
func claveCambio(c CambioRuta) string {
	return c.Operacion + "\x00" + c.De + "\x00" + c.A
}

// validarCambios rechaza cambios incompletos antes de tocar la capa.
func validarCambios(cambios []CambioRuta) error {
	for _, c := range cambios {
		if c.Operacion == "" || c.De == "" || c.A == "" {
			return fmt.Errorf("el cambio de ruta de %q a %q necesita operación, origen y destino no vacíos", c.De, c.A)
		}
	}
	return nil
}

// yaConocido dice si ese cambio ya está en la capa o se confirmó hace poco. Se
// llama con a.mu cogido.
func (a *Almacen) yaConocido(kr claveRutas, c CambioRuta) bool {
	k := claveCambio(c)
	for _, x := range a.rutas[kr] {
		if claveCambio(x.CambioRuta) == k {
			return true
		}
	}
	return slices.Contains(a.hechas[kr], k)
}

// recordarHechas apunta los cambios confirmados para no readmitir sus reintentos
// y olvida los más antiguos pasado maxHechas. Se llama con a.mu cogido.
func (a *Almacen) recordarHechas(kr claveRutas, cambios []cambioRuta) {
	lista := a.hechas[kr]
	for _, c := range cambios {
		lista = append(lista, claveCambio(c.CambioRuta))
	}
	if len(lista) > maxHechas {
		lista = slices.Clone(lista[len(lista)-maxHechas:])
	}
	a.hechas[kr] = lista
}

// entradaEnCache es una entrada de la caché con su clave.
type entradaEnCache struct {
	k clave
	e *entrada
}

// publicadoNuevo es el publicado calculado para una entrada a partir de su base
// en cierta generación. Solo vale si la generación sigue siendo esa.
type publicadoNuevo struct {
	entradaEnCache
	generacion  uint64
	base        []byte
	real        int64
	gz          []byte
	etag        string
	publicadoEn int64
}

// horaPublicada es el builtAt publicado de una base con esa capa: la hora de la
// construcción real sin capa; con capa, la de ahora, para que el resto de
// ventanas recojan el cambio con su sondeo de versión.
func (a *Almacen) horaPublicada(capa []cambioRuta, construidoReal int64) int64 {
	if len(capa) == 0 {
		return construidoReal
	}
	return a.ahora()
}

// calcularPublicados calcula, fuera de a.mu, el publicado de las entradas de la
// sección con la capa dada, sin dejarlo aún en ninguna.
func (a *Almacen) calcularPublicados(kr claveRutas, capa []cambioRuta) ([]publicadoNuevo, error) {
	a.mu.Lock()
	var nuevos []publicadoNuevo
	for k, e := range a.entradas {
		if k.maquina == kr.maquina && k.seccion == kr.seccion && e.base != nil {
			nuevos = append(nuevos, publicadoNuevo{
				entradaEnCache: entradaEnCache{k: k, e: e},
				generacion:     e.generacion,
				base:           e.base,
				real:           e.construidoReal,
			})
		}
	}
	a.mu.Unlock()
	for i := range nuevos {
		n := &nuevos[i]
		n.publicadoEn = a.horaPublicada(capa, n.real)
		gz, err := a.publicar(n.base, capa, n.publicadoEn, a.windows)
		if err != nil {
			return nil, fmt.Errorf("no se pudo aplicar la capa de rutas al índice: %w", err)
		}
		n.gz = gz
		n.etag = etagDe(gz)
	}
	return nuevos, nil
}

// cambiarCapa calcula el publicado con el borrador, guarda el borrador en disco
// y deja capa y publicado a la vez. Si el cálculo o el guardado fallan, no ha
// cambiado nada. Devuelve las entradas cuya base cambió mientras se calculaba
// (un parche o una construcción que publicaron): hay que recalcularlas. Se llama
// con a.rutasEscritura cogido; no necesita a.escritura porque la generación
// descubre cualquier base que cambie entre medias.
func (a *Almacen) cambiarCapa(kr claveRutas, borrador map[claveRutas][]cambioRuta, secuencia int64) ([]entradaEnCache, error) {
	nuevos, err := a.calcularPublicados(kr, borrador[kr])
	if err != nil {
		return nil, err
	}
	a.enCostura(costuraCapa)
	if err := a.guardarRutas(borrador); err != nil {
		return nil, err
	}

	calculados := make(map[*entrada]publicadoNuevo, len(nuevos))
	for _, n := range nuevos {
		calculados[n.e] = n
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.rutas = borrador
	a.secuencia = secuencia
	var repetir []entradaEnCache
	for k, e := range a.entradas {
		if k.maquina != kr.maquina || k.seccion != kr.seccion {
			continue
		}
		if n, ok := calculados[e]; ok && n.generacion == e.generacion {
			e.gz = n.gz
			e.etag = n.etag
			e.construidoEn = n.publicadoEn
		} else if e.base != nil {
			repetir = append(repetir, entradaEnCache{k: k, e: e})
		}
		e.partes = nil
		e.generacion++
	}
	return repetir, nil
}

// ApuntarRutas añade los cambios a la capa, los guarda en disco antes de volver
// y recalcula el índice publicado desde la base. Son rutas de carpeta o fichero.
// Si la base no admite la capa se devuelve el error sin haber cambiado nada.
func (a *Almacen) ApuntarRutas(s plex.Servidor, seccion int64, cambios []CambioRuta) error {
	if len(cambios) == 0 {
		return nil
	}
	if err := validarCambios(cambios); err != nil {
		return err
	}
	repetir, err := a.apuntarEnCapa(claveRutas{maquina: s.MachineID, seccion: seccion}, cambios)
	if err != nil {
		return err
	}
	return a.recalcular(repetir)
}

// apuntarEnCapa es la parte de ApuntarRutas con la capa cerrada a otros cambios.
func (a *Almacen) apuntarEnCapa(kr claveRutas, cambios []CambioRuta) ([]entradaEnCache, error) {
	a.rutasEscritura.Lock()
	defer a.rutasEscritura.Unlock()
	borrador, secuencia, err := a.borradorConCambios(kr, cambios)
	if err != nil || borrador == nil {
		return nil, err
	}
	return a.cambiarCapa(kr, borrador, secuencia)
}

// borradorConCambios copia la capa y le añade los cambios que no conocía.
// Devuelve un borrador nil si no hay nada nuevo.
func (a *Almacen) borradorConCambios(kr claveRutas, cambios []CambioRuta) (map[claveRutas][]cambioRuta, int64, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.rutasRotas != nil {
		return nil, 0, a.rutasRotas
	}
	borrador := copiaRutas(a.rutas)
	secuencia := a.secuencia
	vistos := map[string]bool{}
	for _, c := range cambios {
		k := claveCambio(c)
		if vistos[k] || a.yaConocido(kr, c) {
			continue
		}
		vistos[k] = true
		secuencia++
		borrador[kr] = append(borrador[kr], cambioRuta{CambioRuta: c, id: secuencia})
	}
	if secuencia == a.secuencia {
		return nil, 0, nil
	}
	return borrador, secuencia, nil
}

// asegurarEntrada carga del disco el índice de la sección si aún no está en
// memoria. Así una confirmación también actualiza la base guardada.
func (a *Almacen) asegurarEntrada(s plex.Servidor, seccion int64) {
	k := clave{maquina: s.MachineID, seccion: seccion, huella: a.huella()}
	a.mu.Lock()
	e := a.entradas[k]
	a.mu.Unlock()
	if e == nil {
		a.cargarDeDisco(s, seccion, k.huella)
	}
}

// baseConfirmada es lo que ConfirmarRutas tiene que cambiar en una entrada. Una
// entrada sin base en memoria (reconstrucción de cero en marcha) solo cambia su
// fichero: gz queda nil.
type baseConfirmada struct {
	entradaEnCache
	ruta        string
	vieja       []byte
	nueva       []byte
	gz          []byte
	etag        string
	publicadoEn int64
}

// ConfirmarRutas aplica esos cambios a la base y los retira de la capa. Solo
// admite un prefijo de la capa de la sección, para que la base nunca quede por
// delante de un cambio anterior de la misma cadena; si no lo es, devuelve un
// error y no cambia nada. La capa no se mueve mientras dura: rutasEscritura lo
// impide, y a.escritura impide que otra base o publicación cambie a la vez.
func (a *Almacen) ConfirmarRutas(s plex.Servidor, seccion int64, operaciones []string) error {
	if len(operaciones) == 0 {
		return nil
	}
	kr := claveRutas{maquina: s.MachineID, seccion: seccion}

	a.rutasEscritura.Lock()
	defer a.rutasEscritura.Unlock()
	quitados, resto, err := a.separarPrefijo(kr, conjunto(operaciones))
	if err != nil || len(quitados) == 0 {
		return err
	}
	a.asegurarEntrada(s, seccion)
	a.escritura.Lock()
	defer a.escritura.Unlock()

	bases, err := a.calcularConfirmacion(s, kr, quitados, resto)
	if err != nil {
		return err
	}
	a.mu.Lock()
	borrador := copiaRutas(a.rutas)
	secuencia := a.secuencia + 1
	a.mu.Unlock()
	if len(resto) == 0 {
		delete(borrador, kr)
	} else {
		borrador[kr] = resto
	}
	if err := a.escribirConfirmacion(bases, borrador); err != nil {
		return err
	}
	a.publicarConfirmacion(kr, bases, quitados, borrador, secuencia)
	return nil
}

// separarPrefijo parte la capa de la sección en los cambios por confirmar y el
// resto. Da error si alguna operación por confirmar está detrás de otra que no
// se confirma.
func (a *Almacen) separarPrefijo(kr claveRutas, quitar map[string]bool) (quitados, resto []cambioRuta, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.rutasRotas != nil {
		return nil, nil, a.rutasRotas
	}
	capa := a.rutas[kr]
	n := 0
	for n < len(capa) && quitar[capa[n].Operacion] {
		n++
	}
	for _, c := range capa[n:] {
		if quitar[c.Operacion] {
			return nil, nil, fmt.Errorf("no se puede confirmar la operación %q antes que %q, que llegó primero: confirma el lote en orden de llegada", c.Operacion, capa[n].Operacion)
		}
	}
	return slices.Clone(capa[:n]), slices.Clone(capa[n:]), nil
}

// calcularConfirmacion calcula, sin cambiar nada, la base nueva y el publicado
// de cada entrada de la sección. Se llama con a.escritura y a.rutasEscritura
// cogidos: ni las bases ni la capa cambian mientras tanto.
func (a *Almacen) calcularConfirmacion(s plex.Servidor, kr claveRutas, quitados, resto []cambioRuta) ([]baseConfirmada, error) {
	type instantanea struct {
		entradaEnCache
		base []byte
		real int64
	}
	a.mu.Lock()
	var entradas []instantanea
	for k, e := range a.entradas {
		if k.maquina == kr.maquina && k.seccion == kr.seccion {
			entradas = append(entradas, instantanea{entradaEnCache{k: k, e: e}, e.base, e.construidoReal})
		}
	}
	a.mu.Unlock()

	var bases []baseConfirmada
	for _, i := range entradas {
		b := baseConfirmada{entradaEnCache: i.entradaEnCache, ruta: a.rutaFichero(s, i.k.seccion, i.k.huella), vieja: i.base}
		real := i.real
		if i.base == nil {
			var err error
			if b.vieja, real, err = leerBaseDeDisco(b.ruta); err != nil {
				return nil, err
			}
			if b.vieja == nil {
				continue
			}
		}
		nueva, err := a.publicar(b.vieja, quitados, real, a.windows)
		if err != nil {
			return nil, fmt.Errorf("no se pudo aplicar a la base lo confirmado: %w", err)
		}
		b.nueva = nueva
		if i.base != nil {
			b.publicadoEn = a.horaPublicada(resto, real)
			if b.gz, err = a.publicar(nueva, resto, b.publicadoEn, a.windows); err != nil {
				return nil, fmt.Errorf("no se pudo aplicar la capa de rutas al índice: %w", err)
			}
			b.etag = etagDe(b.gz)
		}
		bases = append(bases, b)
	}
	return bases, nil
}

// leerBaseDeDisco lee un índice guardado y su builtAt. Si no está, devuelve nil
// sin error.
func leerBaseDeDisco(ruta string) ([]byte, int64, error) {
	base, err := os.ReadFile(ruta)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, 0, nil
		}
		return nil, 0, fmt.Errorf("no se pudo leer el índice %s: %w", ruta, err)
	}
	construidoEn, _, _, err := leerCabecera(base)
	if err != nil {
		return nil, 0, fmt.Errorf("no se pudo leer el índice %s: %w", ruta, err)
	}
	return base, construidoEn, nil
}

// escribirConfirmacion escribe primero las bases y luego la capa. Si algo falla,
// deja las bases como estaban.
func (a *Almacen) escribirConfirmacion(bases []baseConfirmada, borrador map[claveRutas][]cambioRuta) error {
	for i := range bases {
		if err := disco.EscribirAtomico(bases[i].ruta, bases[i].nueva); err != nil {
			restaurarBases(bases[:i])
			return err
		}
	}
	if err := a.guardarRutas(borrador); err != nil {
		restaurarBases(bases)
		return err
	}
	return nil
}

// restaurarBases devuelve al disco las bases de antes de una confirmación fallida.
func restaurarBases(bases []baseConfirmada) {
	for _, b := range bases {
		if err := disco.EscribirAtomico(b.ruta, b.vieja); err != nil {
			log.Printf("[index] no se pudo restaurar %s: %v", b.ruta, err)
		}
	}
}

// publicarConfirmacion deja en memoria lo que ya está en disco, de una vez.
func (a *Almacen) publicarConfirmacion(kr claveRutas, bases []baseConfirmada, quitados []cambioRuta, borrador map[claveRutas][]cambioRuta, secuencia int64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.rutas = borrador
	a.secuencia = secuencia
	for _, b := range bases {
		if b.gz != nil {
			b.e.base = b.nueva
			b.e.gz = b.gz
			b.e.etag = b.etag
			b.e.construidoEn = b.publicadoEn
		}
		b.e.generacion++
		b.e.partes = nil
	}
	a.recordarHechas(kr, quitados)
	for _, c := range quitados {
		a.confirmadas[kr] = append(a.confirmadas[kr], cambioConfirmado{cambioRuta: c, confirmadaEn: secuencia})
	}
	a.podarConfirmadasLocked()
}

// DescartarRutas retira esos cambios de la capa y recalcula el publicado desde
// la base. La base no cambia: nunca se invierte lo ya aplicado. Si la base no
// admite la capa que queda se devuelve el error sin haber cambiado nada.
func (a *Almacen) DescartarRutas(s plex.Servidor, seccion int64, operaciones []string) error {
	if len(operaciones) == 0 {
		return nil
	}
	repetir, err := a.descartarDeCapa(claveRutas{maquina: s.MachineID, seccion: seccion}, conjunto(operaciones))
	if err != nil {
		return err
	}
	return a.recalcular(repetir)
}

// descartarDeCapa es la parte de DescartarRutas con la capa cerrada a otros cambios.
func (a *Almacen) descartarDeCapa(kr claveRutas, quitar map[string]bool) ([]entradaEnCache, error) {
	a.rutasEscritura.Lock()
	defer a.rutasEscritura.Unlock()
	borrador, secuencia, err := a.borradorSinOperaciones(kr, quitar)
	if err != nil || borrador == nil {
		return nil, err
	}
	return a.cambiarCapa(kr, borrador, secuencia)
}

// borradorSinOperaciones copia la capa sin esas operaciones. Devuelve un
// borrador nil si no había ninguna.
func (a *Almacen) borradorSinOperaciones(kr claveRutas, quitar map[string]bool) (map[claveRutas][]cambioRuta, int64, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.rutasRotas != nil {
		return nil, 0, a.rutasRotas
	}
	borrador := copiaRutas(a.rutas)
	resto, quitados := separarOperaciones(borrador[kr], quitar)
	if len(quitados) == 0 {
		return nil, 0, nil
	}
	if len(resto) == 0 {
		delete(borrador, kr)
	} else {
		borrador[kr] = resto
	}
	return borrador, a.secuencia + 1, nil
}

// recalcular recalcula el publicado de esas entradas.
func (a *Almacen) recalcular(entradas []entradaEnCache) error {
	for _, x := range entradas {
		if err := a.recalcularPublicado(x.k, x.e); err != nil {
			return err
		}
	}
	return nil
}

// FicheroDeParte da la ruta de hoy de una parte, con la capa aplicada. Busca la
// parte por su RutaParte (Part.key de Plex) en la base y le aplica la capa. El
// mapa RutaParte -> Fichero se construye una vez por generación: abrir un audio
// no descomprime el índice entero.
func (a *Almacen) FicheroDeParte(s plex.Servidor, seccion int64, rutaParte string) (string, bool) {
	if rutaParte == "" {
		return "", false
	}
	k := clave{maquina: s.MachineID, seccion: seccion, huella: a.huella()}
	a.mu.Lock()
	e := a.entradas[k]
	a.mu.Unlock()
	if e == nil {
		e = a.cargarDeDisco(s, seccion, k.huella)
	}
	if e == nil {
		return "", false
	}
	return a.ficheroDeParteEn(s, k, e, rutaParte)
}

// FicheroDeParteEnServidor da la ruta de hoy de una parte buscándola en todas
// las secciones ya cargadas de ese servidor con la huella actual. La petición de
// audio no trae la sección. Solo mira las secciones con entrada en memoria (no
// carga índices del disco; si una se está reconstruyendo de cero, su mapa de
// partes sí se lee de su fichero).
func (a *Almacen) FicheroDeParteEnServidor(s plex.Servidor, rutaParte string) (string, bool) {
	if rutaParte == "" {
		return "", false
	}
	huella := a.huella()
	a.mu.Lock()
	claves := make([]clave, 0, len(a.entradas))
	for k := range a.entradas {
		if k.maquina == s.MachineID && k.huella == huella {
			claves = append(claves, k)
		}
	}
	a.mu.Unlock()
	sort.Slice(claves, func(i, j int) bool { return claves[i].seccion < claves[j].seccion })
	for _, k := range claves {
		a.mu.Lock()
		e := a.entradas[k]
		a.mu.Unlock()
		if e == nil {
			continue
		}
		if fichero, ok := a.ficheroDeParteEn(s, k, e, rutaParte); ok {
			return fichero, true
		}
	}
	return "", false
}

// ficheroDeParteEn busca la parte en una entrada ya cargada, con su capa.
func (a *Almacen) ficheroDeParteEn(s plex.Servidor, k clave, e *entrada, rutaParte string) (string, bool) {
	mapa, err := a.mapaDePartes(s, k, e)
	if err != nil {
		log.Printf("[index] no se pudieron leer las partes del índice: %v", err)
		return "", false
	}
	fichero, ok := mapa[rutaParte]
	return fichero, ok
}

// mapaDePartes construye y cachea RutaParte -> Fichero de hoy. Durante una
// reconstrucción de cero no hay base en memoria y se lee la del disco. Se apoya
// en la generación: si la base o la capa cambiaron mientras se calculaba, no
// guarda el mapa y repite.
func (a *Almacen) mapaDePartes(s plex.Servidor, k clave, e *entrada) (map[string]string, error) {
	kr := claveRutas{maquina: k.maquina, seccion: k.seccion}
	for {
		a.mu.Lock()
		if e.partes != nil && e.partesGeneracion == e.generacion {
			mapa := e.partes
			a.mu.Unlock()
			return mapa, nil
		}
		base := e.base
		capa := append([]cambioRuta(nil), a.rutas[kr]...)
		generacion := e.generacion
		a.mu.Unlock()
		if base == nil {
			var err error
			if base, _, err = leerBaseDeDisco(a.rutaFichero(s, k.seccion, k.huella)); err != nil {
				return nil, err
			}
			if base == nil {
				return nil, nil
			}
		}
		a.enCostura(costuraPartes)

		pistas, err := pistasDeGZ(base)
		if err != nil {
			return nil, err
		}
		mapa := make(map[string]string, len(pistas))
		for i := range pistas {
			if pistas[i].RutaParte == "" {
				continue
			}
			mapa[pistas[i].RutaParte] = aplicarCambios(capa, pistas[i].Fichero, a.windows)
		}

		a.mu.Lock()
		if e.generacion == generacion {
			e.partes = mapa
			e.partesGeneracion = generacion
			a.mu.Unlock()
			return mapa, nil
		}
		a.mu.Unlock()
	}
}

// podarConfirmadasLocked tira las confirmaciones que ya no puede necesitar
// ninguna construcción en marcha: solo valen las posteriores al arranque de la
// más antigua. Se llama con a.mu cogido.
func (a *Almacen) podarConfirmadasLocked() {
	var inicio int64
	hay := false
	for _, e := range a.entradas {
		if e.construccion == nil {
			continue
		}
		if !hay || e.construccion.inicio < inicio {
			inicio = e.construccion.inicio
			hay = true
		}
	}
	for kr, lista := range a.confirmadas {
		if !hay {
			delete(a.confirmadas, kr)
			continue
		}
		resto := lista[:0]
		for _, c := range lista {
			if c.confirmadaEn > inicio {
				resto = append(resto, c)
			}
		}
		if len(resto) == 0 {
			delete(a.confirmadas, kr)
		} else {
			a.confirmadas[kr] = resto
		}
	}
}

// cambiosConfirmadosPara devuelve los confirmados posteriores al arranque de
// una construcción, en orden de llegada. Coge a.mu: ConfirmarRutas puede estar
// añadiendo mientras una construcción publica.
func (a *Almacen) cambiosConfirmadosPara(kr claveRutas, inicio int64) []cambioRuta {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cambiosConfirmadosParaLocked(kr, inicio)
}

// cambiosConfirmadosParaLocked es cambiosConfirmadosPara con a.mu cogido.
func (a *Almacen) cambiosConfirmadosParaLocked(kr claveRutas, inicio int64) []cambioRuta {
	var salida []cambioRuta
	for _, c := range a.confirmadas[kr] {
		if c.confirmadaEn > inicio {
			salida = append(salida, c.cambioRuta)
		}
	}
	sort.Slice(salida, func(i, j int) bool { return salida[i].id < salida[j].id })
	return salida
}

// mismosCambios dice si dos listas de cambios son la misma. Los ids no se
// reutilizan, así que basta con comparar la longitud y los ids.
func mismosCambios(a, b []cambioRuta) bool {
	return slices.EqualFunc(a, b, func(x, y cambioRuta) bool { return x.id == y.id })
}

// recalcularPublicado deja e.gz = aplicar(e.base, capa). Coge a.escritura, así
// que la base no cambia; la capa, sí. Hace el trabajo pesado fuera de a.mu y
// comprueba la generación al volver: si cambió, descarta el resultado y repite.
// Sin -race disponible, esta es la garantía de que no se publica una ruta vieja.
func (a *Almacen) recalcularPublicado(k clave, e *entrada) error {
	a.escritura.Lock()
	defer a.escritura.Unlock()
	kr := claveRutas{maquina: k.maquina, seccion: k.seccion}
	for {
		a.mu.Lock()
		if a.entradas[k] != e || e.base == nil {
			a.mu.Unlock()
			return nil
		}
		base := e.base
		capa := append([]cambioRuta(nil), a.rutas[kr]...)
		generacion := e.generacion
		construidoReal := e.construidoReal
		a.mu.Unlock()
		a.enCostura(costuraRecalculo)

		publicadoEn := a.horaPublicada(capa, construidoReal)
		gz, err := a.publicar(base, capa, publicadoEn, a.windows)
		if err != nil {
			return err
		}
		etag := etagDe(gz)

		a.mu.Lock()
		if a.entradas[k] == e && e.generacion == generacion {
			e.gz = gz
			e.etag = etag
			e.construidoEn = publicadoEn
			a.mu.Unlock()
			return nil
		}
		a.mu.Unlock()
	}
}

// publicarDesdeBase aplica los cambios a un índice y le pone ese builtAt. Con la
// lista vacía devuelve el mismo índice, sin duplicar bytes. Sirve para el
// publicado (base y capa) y para la base (base y confirmados).
func publicarDesdeBase(base []byte, cambios []cambioRuta, publicadoEn int64, windows bool) ([]byte, error) {
	if len(cambios) == 0 {
		return base, nil
	}
	datos, err := descomprimirGZ(base)
	if err != nil {
		return nil, err
	}
	var c cargaParche
	if err := json.Unmarshal(datos, &c); err != nil {
		return nil, err
	}
	aplicarCapa(c.Pistas, cambios, windows)
	c.ConstruidoEn = jsonBuiltAt(publicadoEn)
	return comprimir(c)
}

// aplicarCapa reescribe Pista.Fichero con los cambios, en orden.
func aplicarCapa(pistas []modelo.Pista, cambios []cambioRuta, windows bool) {
	for i := range pistas {
		pistas[i].Fichero = aplicarCambios(cambios, pistas[i].Fichero, windows)
	}
}

// aplicarCambios pasa una ruta por todos los cambios, en orden.
func aplicarCambios(cambios []cambioRuta, fichero string, windows bool) string {
	for _, c := range cambios {
		fichero = c.aplicar(fichero, windows)
	}
	return fichero
}

// aplicar reescribe una ruta si está bajo el origen del cambio. El prefijo es
// completo: /m/Disco no toca /m/Disco 2. En Windows no distingue mayúsculas y
// acepta / y \ como separadores; en Linux solo / es separador.
func (c cambioRuta) aplicar(fichero string, windows bool) string {
	resto, ok := bajoRuta(fichero, c.De, windows)
	if !ok {
		return fichero
	}
	return unirRuta(c.A, resto, windows)
}

// bajoRuta dice si ruta está bajo base (o es base) y devuelve lo que sobra.
// En Windows compara sin mayúsculas, pero mide sobre la ruta original para que
// un cambio de longitud al plegar mayúsculas no corte mal.
func bajoRuta(ruta, base string, windows bool) (string, bool) {
	if windows {
		ruta = strings.ReplaceAll(ruta, "/", `\`)
		base = strings.ReplaceAll(base, "/", `\`)
		base = strings.TrimRight(base, `/\`)
	} else {
		base = strings.TrimRight(base, "/")
	}
	if base == "" {
		if windows {
			return strings.TrimPrefix(ruta, `\`), true
		}
		if strings.HasPrefix(ruta, "/") {
			return strings.TrimPrefix(ruta, "/"), true
		}
		return "", false
	}
	if windows {
		if len(ruta) < len(base) {
			return "", false
		}
		if strings.EqualFold(ruta[:len(base)], base) {
			if len(ruta) == len(base) {
				return "", true
			}
			if ruta[len(base)] == '\\' {
				return ruta[len(base)+1:], true
			}
		}
		return "", false
	}
	if ruta == base {
		return "", true
	}
	if strings.HasPrefix(ruta, base+"/") {
		return ruta[len(base)+1:], true
	}
	return "", false
}

// unirRuta pega el resto a la ruta de destino con su mismo separador. Solo en
// Windows se cambia la barra invertida; en Linux puede ser parte del nombre.
func unirRuta(base, resto string, windows bool) string {
	if resto == "" {
		return base
	}
	sep := "/"
	if windows {
		sep = `\`
		if i := strings.LastIndexAny(base, `/\`); i >= 0 {
			if base[i] == '\\' {
				sep = `\`
			} else {
				sep = "/"
			}
		}
		resto = strings.ReplaceAll(resto, `\`, sep)
		resto = strings.ReplaceAll(resto, "/", sep)
	}
	if windows {
		base = strings.TrimRight(base, `/\`)
	} else {
		base = strings.TrimRight(base, "/")
	}
	return base + sep + resto
}

// descomprimirGZ descomprime un índice. La comparten el servidor, la capa y las
// pruebas, para no repetir el manejo del lector.
func descomprimirGZ(gz []byte) ([]byte, error) {
	lector, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return nil, err
	}
	datos, err := io.ReadAll(lector)
	if errCerrar := lector.Close(); err == nil {
		err = errCerrar
	}
	if err != nil {
		return nil, err
	}
	return datos, nil
}

// pistasDeGZ descomprime un índice y devuelve solo sus pistas.
func pistasDeGZ(gz []byte) ([]modelo.Pista, error) {
	datos, err := descomprimirGZ(gz)
	if err != nil {
		return nil, err
	}
	var c soloPistas
	if err := json.Unmarshal(datos, &c); err != nil {
		return nil, err
	}
	if c.Pistas == nil {
		return []modelo.Pista{}, nil
	}
	return c.Pistas, nil
}

// jsonBuiltAt formatea un instante para el builtAt crudo de cargaParche.
func jsonBuiltAt(ms int64) json.RawMessage {
	return json.RawMessage(strconv.FormatInt(ms, 10))
}
