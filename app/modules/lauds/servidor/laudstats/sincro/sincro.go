// Sincronización de laudstats con Plex: trae las escuchas nuevas, el espejo
// acumulativo de estadísticas y, cada pocas horas, el catálogo entero.
//
// Porta Almacen._sync de starsmusic/app/store.py (152-292) y bucle_sync de
// starsmusic/app/main.py (24-38): usa la base de Plex cuando está y el
// historial HTTP cuando no, sin duplicar escuchas ni tumbar el servicio si Plex
// no responde. Todo se calcula sobre una copia explícita del almacén y solo se
// publica al final, así que un fallo a medias no deja el conjunto cambiado.
//
// El token de Plex no aparece nunca en un registro ni en un error: los
// *url.Error se quedan en su causa (convención 7 de servidor-base).
package sincro

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	"lauds/modules/lauds/servidor/laudstats/almacen"
	"lauds/modules/lauds/servidor/laudstats/plexsql"
	"lauds/modules/lauds/servidor/plexdb"
)

// Constantes de cadencia, las de main.py:20-21.
const (
	CadaEscuchas = 15 * time.Minute
	CadaCatalogo = 6 * time.Hour
	Margen       = 7 * 86400 // segundos hacia atrás al buscar escuchas nuevas
)

// Claves de Meta que escribe cada pasada.
const (
	claveUltimoSync     = "ultimo_sync"
	claveUltimoCatalogo = "ultimo_catalogo"
)

// ErrSinSecciones: la base de Plex no tiene ninguna sección de música. La ruta
// de sincronización manual lo traduce a {"error":"sin secciones musicales"}.
var ErrSinSecciones = errors.New("sin secciones musicales")

// FuenteBD es lo que se necesita de la base de Plex (la cumple plexsql.Lector).
type FuenteBD interface {
	Secciones(ctx context.Context) ([]almacen.Seccion, error)
	Cuentas(ctx context.Context) ([]almacen.Cuenta, error)
	Dispositivos(ctx context.Context) ([]almacen.Dispositivo, error)
	Catalogo(ctx context.Context, ids []int64) (plexsql.Catalogo, error)
	Vistas(ctx context.Context, ids []int64, desde int64) ([]almacen.Escucha, error)
	Estadisticas(ctx context.Context) ([]almacen.Stat, error)
	Etiquetas(ctx context.Context, ids []int64) ([]almacen.Etiqueta, error)
	Similares(ctx context.Context, ids []int64) ([]almacen.Similar, error)
	Ajustes(ctx context.Context, ids []int64) ([]almacen.Ajuste, error)
}

// FuenteAPI es lo que se necesita del historial HTTP (la cumple plexapi.Lector).
type FuenteAPI interface {
	Vistas(ctx context.Context, ids []int64, desde int64) ([]almacen.Escucha, error)
	Cuentas(ctx context.Context) ([]almacen.Cuenta, error)
	Dispositivos(ctx context.Context) ([]almacen.Dispositivo, error)
}

// Resumen es lo que devuelve cada pasada (claves las de store.py).
type Resumen struct {
	EscuchasNuevas int     `json:"escuchas_nuevas"`
	EscuchasTotal  int     `json:"escuchas_total"`
	StatsFilas     int     `json:"stats_filas"`
	Catalogo       bool    `json:"catalogo"`
	PistasCatalogo int     `json:"pistas_catalogo"`
	Segundos       float64 `json:"segundos"`
	Fuente         string  `json:"fuente"` // "base" o "historial"
}

// Sincronizador trae de Plex lo nuevo al almacén. Solo hay una sincronización a
// la vez; FijarFuenteAPI puede cambiar la fuente HTTP mientras una corre.
type Sincronizador struct {
	almacen *almacen.Almacen
	base    FuenteBD

	// muFuente protege la fuente HTTP, que las rutas pueden fijar en cualquier
	// momento.
	muFuente sync.RWMutex
	api      FuenteAPI

	// Inyectables para las pruebas: ahora devuelve segundos y las cadencias se
	// acortan. Las constantes CadaEscuchas y CadaCatalogo solo son su valor por
	// defecto.
	ahora        func() int64
	cadaEscuchas time.Duration
	cadaCatalogo time.Duration

	// mu serializa las sincronizaciones: la segunda espera a que acabe la
	// primera, no la descarta.
	mu sync.Mutex
}

// Nuevo crea el sincronizador. base puede ser nil (no hay base de Plex en esta
// máquina). Deja ahora, cadaEscuchas y cadaCatalogo en sus valores por defecto.
func Nuevo(a *almacen.Almacen, base FuenteBD) *Sincronizador {
	return &Sincronizador{
		almacen:      a,
		base:         base,
		ahora:        func() int64 { return time.Now().Unix() },
		cadaEscuchas: CadaEscuchas,
		cadaCatalogo: CadaCatalogo,
	}
}

// FijarFuenteAPI guarda la fuente HTTP con la que sincronizar cuando no haya
// base. La llaman las rutas de laudstats al ver una sesión de lauds con
// servidor Plex resuelto.
func (s *Sincronizador) FijarFuenteAPI(f FuenteAPI) {
	s.muFuente.Lock()
	defer s.muFuente.Unlock()
	s.api = f
}

// Reasignar coge s.mu (para no cruzarse con una sincronización que pisaría el
// cambio al publicar lo que leyó antes) y llama a almacen.Reasignar.
func (s *Sincronizador) Reasignar(rs []almacen.Reasignacion) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.almacen.Reasignar(rs)
}

// claveEscucha es la clave de fusión de una escucha: (cuenta, escuchado_en,
// item_id) y, cuando item_id es nil (la base de Plex no lo da en filas viejas),
// (cuenta, escuchado_en, guid).
type claveEscucha struct {
	cuenta    int64
	escuchado int64
	item      int64
	guid      string
}

func claveDeEscucha(e almacen.Escucha) claveEscucha {
	if e.ItemID != nil {
		return claveEscucha{cuenta: e.Cuenta, escuchado: e.EscuchadoEn, item: *e.ItemID}
	}
	return claveEscucha{cuenta: e.Cuenta, escuchado: e.EscuchadoEn, guid: e.GUID}
}

// claveEstadistica es la clave de una fila del espejo de statistics_media.
type claveEstadistica struct {
	cuenta, dispositivo, lapso, en, tipo int64
}

func claveDeStat(st almacen.Stat) claveEstadistica {
	return claveEstadistica{st.Cuenta, st.Dispositivo, st.Lapso, st.En, st.Tipo}
}

// Sincronizar hace una pasada. completo rehace catálogo, etiquetas, similares y
// ajustes. Devuelve ErrSinSecciones si la base no tiene secciones de música.
func (s *Sincronizador) Sincronizar(ctx context.Context, completo bool) (Resumen, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	inicio := s.ahora()
	usaBase, secciones, fuenteAPI, err := s.elegirFuente(ctx)
	if err != nil {
		return Resumen{}, err
	}
	// El catálogo, y con él la reparación de las escuchas que Plex todavía
	// tiene, solo lo da la base: con el historial la pasada completa no rehace
	// nada, así que tampoco lo dice el resumen.
	rehacer := usaBase && completo

	resumen := Resumen{Fuente: "base", Catalogo: rehacer}
	if !usaBase {
		resumen.Fuente = "historial"
	}

	// Copia explícita de todo: lo que sigue modifica nuevo, nunca lo publicado.
	d := s.almacen.Datos()
	nuevo := copiarDatos(d)

	if usaBase {
		if len(secciones) == 0 {
			return Resumen{}, ErrSinSecciones
		}
		nuevo.Secciones = copiarLista(secciones)
		if nuevo.Cuentas, err = s.base.Cuentas(ctx); err != nil {
			return Resumen{}, sinToken(err)
		}
		if nuevo.Dispositivos, err = s.base.Dispositivos(ctx); err != nil {
			return Resumen{}, sinToken(err)
		}
	} else {
		if nuevo.Cuentas, err = fuenteAPI.Cuentas(ctx); err != nil {
			return Resumen{}, sinToken(err)
		}
		if nuevo.Dispositivos, err = fuenteAPI.Dispositivos(ctx); err != nil {
			return Resumen{}, sinToken(err)
		}
		// Con el historial no hay base que dé las secciones: se sacan de las
		// escuchas que ya hubiera, para poder filtrar por sección.
		if len(nuevo.Secciones) == 0 {
			nuevo.Secciones = seccionesDeEscuchas(nuevo.Escuchas)
		}
	}

	ids := idsDeSecciones(nuevo.Secciones)

	// Catálogo completo: solo con base y cada cadaCatalogo (más el arranque).
	if rehacer {
		if err := s.traerCatalogo(ctx, nuevo, ids); err != nil {
			return Resumen{}, err
		}
		resumen.PistasCatalogo = len(nuevo.Pistas)
	}

	// Duraciones por guid con las pistas recién traídas o, si no hubo catálogo,
	// las que ya había.
	durPorGUID := duraciones(nuevo.Pistas)

	// Marca de agua: 0 en el completo o sin escuchas; si no, el máximo menos el
	// margen (store.py:217-221).
	desde := int64(0)
	if !completo && len(nuevo.Escuchas) > 0 {
		desde = maxEscucha(nuevo.Escuchas) - Margen
		if desde < 0 {
			desde = 0
		}
	}

	var vistas []almacen.Escucha
	if usaBase {
		vistas, err = s.base.Vistas(ctx, ids, desde)
	} else {
		vistas, err = fuenteAPI.Vistas(ctx, ids, desde)
	}
	if err != nil {
		return Resumen{}, sinToken(err)
	}

	// Las vistas que Plex sigue dando con la clave o el guid viejos casan con
	// las filas ya reasignadas y no se duplican.
	almacen.AplicarReasignaciones(vistas, nuevo.Reasignaciones)
	resumen.EscuchasNuevas = fusionarEscuchas(nuevo, vistas, rehacer)
	rellenarDuraciones(nuevo.Escuchas, durPorGUID)
	enlazarArtistas(nuevo, rehacer)
	resumen.EscuchasTotal = len(nuevo.Escuchas)

	// Espejo acumulativo de statistics_media: solo con base, porque el
	// historial HTTP no las da.
	if usaBase {
		stats, err := s.base.Estadisticas(ctx)
		if err != nil {
			return Resumen{}, sinToken(err)
		}
		nuevo.Stats = fusionarStats(nuevo.Stats, stats)
		resumen.StatsFilas = len(stats)
	}

	nuevo.Meta[claveUltimoSync] = strconv.FormatInt(inicio, 10)
	if completo {
		nuevo.Meta[claveUltimoCatalogo] = strconv.FormatInt(inicio, 10)
	}

	resumen.Segundos = float64(s.ahora() - inicio)

	// Solo se publica si algo cambió: si no, el puntero de Datos() sigue igual
	// y no se reescribe el fichero.
	if hayCambios(d, nuevo) {
		if err := s.almacen.Publicar(nuevo); err != nil {
			return Resumen{}, err
		}
	}
	return resumen, nil
}

// elegirFuente decide con qué se sincroniza: la base de Plex si se deja leer
// (y devuelve sus secciones, ya leídas) y, si no, el historial HTTP. Sin
// ninguna de las dos devuelve error y el almacén no se toca.
func (s *Sincronizador) elegirFuente(ctx context.Context) (bool, []almacen.Seccion, FuenteAPI, error) {
	var (
		usaBase   bool
		secciones []almacen.Seccion
		errBase   error
	)
	if s.base != nil {
		sec, err := s.base.Secciones(ctx)
		errBase = err
		if err != nil {
			// plexdb ya registró la pausa; cuando Plex vuelva se leerá otra vez.
			if !errors.Is(err, plexdb.ErrSinLectura) {
				log.Printf("[laudstats] base de Plex no legible: %v", sinToken(err))
			}
		} else {
			usaBase = true
			secciones = sec
		}
	}

	s.muFuente.RLock()
	fuenteAPI := s.api
	s.muFuente.RUnlock()

	if !usaBase && fuenteAPI == nil {
		if errors.Is(errBase, plexdb.ErrSinLectura) {
			// La pausa ya está en el registro: el Bucle no la repite cada ciclo.
			return false, nil, nil, fmt.Errorf("Plex no responde: ni base ni historial: %w", errBase)
		}
		return false, nil, nil, errors.New("Plex no responde: ni base ni historial")
	}
	return usaBase, secciones, fuenteAPI, nil
}

// traerCatalogo reemplaza en nuevo el catálogo, las etiquetas, los similares y
// los ajustes por los de la base.
func (s *Sincronizador) traerCatalogo(ctx context.Context, nuevo *almacen.Datos, ids []int64) error {
	cat, err := s.base.Catalogo(ctx, ids)
	if err != nil {
		return sinToken(err)
	}
	nuevo.Artistas = cat.Artistas
	nuevo.Albumes = cat.Albumes
	nuevo.Pistas = cat.Pistas
	if nuevo.Etiquetas, err = s.base.Etiquetas(ctx, ids); err != nil {
		return sinToken(err)
	}
	if nuevo.Similares, err = s.base.Similares(ctx, ids); err != nil {
		return sinToken(err)
	}
	if nuevo.Ajustes, err = s.base.Ajustes(ctx, ids); err != nil {
		return sinToken(err)
	}
	return nil
}

// fusionarEscuchas mete las vistas en nuevo por clave y devuelve cuántas eran
// nuevas.
//
// Con reemplazar (la pasada completa de la base) se REEMPLAZA lo que Plex
// todavía tiene, en vez de ignorarlo: así los campos desnormalizados (título,
// álbum, artista) vuelven a ser los de Plex y la base se repara sola si una
// versión anterior escribió algo mal. Las filas que Plex ya purgó no las toca
// nadie: siguen aquí, que es el motivo de existir de esta tabla.
//
// Con el historial nunca se reemplaza: sus vistas no traen guid, álbum ni
// duración, y pisarían con huecos la fila que escribió la base.
func fusionarEscuchas(nuevo *almacen.Datos, vistas []almacen.Escucha, reemplazar bool) int {
	antes := len(nuevo.Escuchas)
	indice := make(map[claveEscucha]int, antes)
	for i, e := range nuevo.Escuchas {
		k := claveDeEscucha(e)
		if _, ok := indice[k]; !ok {
			indice[k] = i
		}
	}
	for _, v := range vistas {
		k := claveDeEscucha(v)
		if i, ok := indice[k]; ok {
			if reemplazar {
				nuevo.Escuchas[i] = v
			}
			continue
		}
		indice[k] = len(nuevo.Escuchas)
		nuevo.Escuchas = append(nuevo.Escuchas, v)
	}
	return len(nuevo.Escuchas) - antes
}

// rellenarDuraciones pone la duración de las escuchas que no la tengan y cuyo
// guid resuelva ahora el catálogo.
func rellenarDuraciones(escuchas []almacen.Escucha, durPorGUID map[string]int64) {
	for i := range escuchas {
		e := &escuchas[i]
		if e.DuracionMS != nil {
			continue
		}
		if dur, ok := durPorGUID[e.GUID]; ok {
			d := dur
			e.DuracionMS = &d
		}
	}
}

// enlazarArtistas pone el ArtistaID de las escuchas POR NOMBRE, no por la
// jerarquía de Plex. Con rehacer (la pasada completa de la base, la única que
// vuelve a traer los artistas) se borran antes todos los enlaces, para que uno
// que esté mal se rehaga.
//
// Parece al revés de lo razonable, y lo es a propósito: en esta biblioteca el
// item 96751 es un cajón de sastre (guid local://, sin título) del que cuelgan
// 134 álbumes de artistas que no tienen nada que ver -- Chet Baker, St Germain,
// Global Communication, Marcial del Adalid... Resolver por jerarquía los metía
// a todos en el mismo saco. El grandparent_title que Plex guardó en la vista SÍ
// dice el artista correcto.
//
// Se exige nombre no vacío en los dos lados: un nombre vacío hacía de comodín y
// se tragaba 1.054 escuchas ajenas.
func enlazarArtistas(nuevo *almacen.Datos, rehacer bool) {
	if rehacer {
		for i := range nuevo.Escuchas {
			nuevo.Escuchas[i].ArtistaID = nil
		}
	}
	porNombre := make(map[string]int64, len(nuevo.Artistas))
	for _, a := range nuevo.Artistas {
		if _, ok := porNombre[a.Nombre]; !ok {
			porNombre[a.Nombre] = a.ItemID
		}
	}
	for i := range nuevo.Escuchas {
		e := &nuevo.Escuchas[i]
		if e.ArtistaID != nil || strings.TrimSpace(e.Artista) == "" {
			continue
		}
		if id, ok := porNombre[e.Artista]; ok {
			v := id
			e.ArtistaID = &v
		}
	}
}

// Bucle sincroniza al arrancar y después cada cadaEscuchas, con catálogo
// completo cada cadaCatalogo. Cada fallo se registra y no corta el bucle.
// Vuelve cuando ctx termina.
func (s *Sincronizador) Bucle(ctx context.Context) {
	// ultimoCatalogo empieza en 0, así que la primera pasada es completa y main
	// solo tiene que hacer «go sinc.Bucle(ctx)».
	ultimoCatalogo := int64(0)
	for {
		completo := s.ahora()-ultimoCatalogo > int64(s.cadaCatalogo/time.Second)

		r, err := s.Sincronizar(ctx, completo)
		switch {
		case err != nil:
			// Un fallo no corta el bucle: se reintenta en la vuelta siguiente.
			// Los de contexto son el cierre del servicio, no un error de Plex,
			// y ErrSinLectura ya lo dijo plexdb.
			if !esDeContexto(err) && !errors.Is(err, plexdb.ErrSinLectura) {
				log.Printf("[laudstats] no se pudo sincronizar: %v", err)
			}
		case completo:
			ultimoCatalogo = s.ahora()
			log.Printf("[laudstats] sync completo: %+v", r)
		case r.EscuchasNuevas > 0:
			log.Printf("[laudstats] sync: %+v", r)
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(s.cadaEscuchas):
		}
	}
}

// esDeContexto distingue el cierre del servicio de un fallo de Plex.
func esDeContexto(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// copiarDatos devuelve una copia nueva de d, con todas las listas no nil y el
// mapa Meta propio. Los punteros de dentro se comparten: nadie los modifica,
// solo se sustituyen filas enteras.
func copiarDatos(d *almacen.Datos) *almacen.Datos {
	nuevo := &almacen.Datos{
		Version:        d.Version,
		Meta:           make(map[string]string, len(d.Meta)),
		Cuentas:        copiarLista(d.Cuentas),
		Dispositivos:   copiarLista(d.Dispositivos),
		Secciones:      copiarLista(d.Secciones),
		Escuchas:       copiarLista(d.Escuchas),
		Stats:          copiarLista(d.Stats),
		Artistas:       copiarLista(d.Artistas),
		Albumes:        copiarLista(d.Albumes),
		Pistas:         copiarLista(d.Pistas),
		Etiquetas:      copiarLista(d.Etiquetas),
		Similares:      copiarLista(d.Similares),
		Ajustes:        copiarLista(d.Ajustes),
		Reasignaciones: copiarLista(d.Reasignaciones),
	}
	for k, v := range d.Meta {
		nuevo.Meta[k] = v
	}
	return nuevo
}

// copiarLista copia una lista sin compartir el array (append con capacidad
// justa escribiría en el array publicado). Vacía sale no nil.
func copiarLista[T any](s []T) []T {
	copia := make([]T, len(s))
	copy(copia, s)
	return copia
}

// hayCambios dice si nuevo trae algo que merezca reescribir el fichero.
// ultimo_sync no cuenta: cambia en cada pasada, y si contara se comprimiría y
// se escribiría el conjunto entero cada cuarto de hora aunque Plex no hubiera
// traído nada.
func hayCambios(d, nuevo *almacen.Datos) bool {
	antes, despues := *d, *nuevo
	antes.Meta = metaSinUltimoSync(d.Meta)
	despues.Meta = metaSinUltimoSync(nuevo.Meta)
	return !reflect.DeepEqual(&antes, &despues)
}

// metaSinUltimoSync copia meta sin la marca de la última sincronización.
func metaSinUltimoSync(meta map[string]string) map[string]string {
	copia := make(map[string]string, len(meta))
	for k, v := range meta {
		if k != claveUltimoSync {
			copia[k] = v
		}
	}
	return copia
}

// duraciones construye el mapa guid -> duración (ms) con las pistas que la
// tengan.
func duraciones(pistas []almacen.Pista) map[string]int64 {
	dur := make(map[string]int64, len(pistas))
	for _, p := range pistas {
		if p.DuracionMS != nil {
			dur[p.GUID] = *p.DuracionMS
		}
	}
	return dur
}

// maxEscucha devuelve el mayor escuchado_en de la lista, que no puede estar
// vacía.
func maxEscucha(escuchas []almacen.Escucha) int64 {
	max := escuchas[0].EscuchadoEn
	for _, e := range escuchas[1:] {
		if e.EscuchadoEn > max {
			max = e.EscuchadoEn
		}
	}
	return max
}

// idsDeSecciones devuelve los identificadores de las secciones.
func idsDeSecciones(secciones []almacen.Seccion) []int64 {
	ids := make([]int64, 0, len(secciones))
	for _, se := range secciones {
		ids = append(ids, se.ID)
	}
	return ids
}

// seccionesDeEscuchas saca los identificadores distintos de sección que
// aparecen en las escuchas, sin nombre.
func seccionesDeEscuchas(escuchas []almacen.Escucha) []almacen.Seccion {
	secciones := make([]almacen.Seccion, 0)
	vistos := make(map[int64]bool)
	for _, e := range escuchas {
		if e.Seccion == 0 || vistos[e.Seccion] {
			continue
		}
		vistos[e.Seccion] = true
		secciones = append(secciones, almacen.Seccion{ID: e.Seccion})
	}
	return secciones
}

// fusionarStats reemplaza por clave (cuenta, dispositivo, lapso, en, tipo) las
// filas leídas y añade las nuevas; las que Plex ya no manda se conservan.
func fusionarStats(actuales, leidas []almacen.Stat) []almacen.Stat {
	resultado := actuales
	indice := make(map[claveEstadistica]int, len(resultado))
	for i, st := range resultado {
		indice[claveDeStat(st)] = i
	}
	for _, st := range leidas {
		k := claveDeStat(st)
		if i, ok := indice[k]; ok {
			resultado[i] = st
			continue
		}
		indice[k] = len(resultado)
		resultado = append(resultado, st)
	}
	return resultado
}

// sinToken deja el error sin la URL que pueda llevar el token: de un
// *url.Error se queda con su causa (convención 7 de servidor-base).
func sinToken(err error) error {
	var uerr *url.Error
	if errors.As(err, &uerr) && uerr.Err != nil {
		return uerr.Err
	}
	return err
}
