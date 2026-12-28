// Fechas de alta de las pistas en una playlist.
//
// El `addedAt` que devuelve la API de Plex en los elementos de una playlist es
// el de la BIBLIOTECA —cuándo entró el fichero en el NAS—, no el de la lista:
// de un disco importado de golpe, sus doce pistas traen la misma fecha aunque
// se hayan ido metiendo en la playlist a lo largo de un año. Enseñar ese dato
// sería una columna que miente, así que o se saca el bueno o no se pone.
//
// El bueno está en la base de datos de Plex, en
// `play_queue_generators.created_at`, una fila por pista y por lista. El `id`
// de esa tabla ES el `playlistItemID` que la API pone en cada elemento, así que
// se pueden juntar sin adivinar nada.
//
// La consulta la hace `plexdb`, el único punto por el que lauds lee la base de
// Plex, con su guarda del -wal y el -shm. SQLite en WAL admite lectores
// mientras Plex escribe; la guarda impide que lauds cree o haga suyos esos
// ficheros cuando Plex está parado.
//
// DEGRADA SOLA, y esto es lo importante. Lo que puede romper esto es que Plex
// cambie el esquema en una actualización, o que la base no esté donde se
// espera —otra instalación, otro NAS—. Si plexdb dice que no hay lectura, no
// se marca roto: cuando Plex vuelva, se lee otra vez. Cualquier otro fallo sí
// marca el lector como roto y deja un solo aviso. En ambos casos se devuelve un
// mapa vacío, las pistas salen sin fecha y la lista se pinta igual. Una columna
// de adorno no puede tumbar una playlist.
package fechas

import (
	"context"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strconv"
	"sync/atomic"

	"lauds/modules/lauds/servidor/laudstats/sqlite"
	"lauds/modules/lauds/servidor/plexdb"
)

// claveValida admite de 1 a 18 cifras ASCII: una clave rara no puede romper la
// consulta de las demás, y 18 cifras siempre caben en un int64.
var claveValida = regexp.MustCompile(`^[0-9]{1,18}$`)

// Consultador es lo que el Lector necesita para consultar la base de Plex.
type Consultador interface {
	Filas(ctx context.Context, sql string) ([]sqlite.Fila, error)
}

// Lector consulta la base de Plex. Se crea uno al arrancar y se comparte entre
// peticiones: es seguro usarlo desde varias gorrutinas.
type Lector struct {
	consultador Consultador
	roto        atomic.Bool // true tras el primer fallo: ya no se consulta más
}

// Nuevo crea un Lector que consulta por c.
func Nuevo(c Consultador) *Lector {
	return &Lector{consultador: c}
}

// DeAlta devuelve playlistItemID → instante de alta en la playlist (segundos
// Unix). Nunca devuelve nil ni error: sin datos, mapa vacío.
func (l *Lector) DeAlta(ctx context.Context, playlistKey string) map[int64]int64 {
	sinDatos := map[int64]int64{}
	if !claveValida.MatchString(playlistKey) {
		return sinDatos
	}
	if l.roto.Load() {
		return sinDatos
	}
	// Se vuelve a escribir en decimal (`007` → `7`); solo así entra en el SQL,
	// que por eso puede ir interpolado sin riesgo.
	clave, err := strconv.ParseInt(playlistKey, 10, 64)
	if err != nil {
		return sinDatos
	}
	sql := fmt.Sprintf("SELECT id, created_at FROM play_queue_generators WHERE playlist_id = %d", clave)

	filas, err := l.consultador.Filas(ctx, sql)
	if ctx.Err() != nil {
		// Quien pidió la playlist se fue; no es un fallo de la base.
		return sinDatos
	}
	if err != nil {
		if errors.Is(err, plexdb.ErrSinLectura) {
			// plexdb ya avisó: cuando Plex vuelva, se leerá otra vez.
			return sinDatos
		}
		l.fallar(err.Error())
		return sinDatos
	}

	fechas := map[int64]int64{}
	for _, fila := range filas {
		id, okID := sqlite.Entero(fila, "id")
		createdAt, okFecha := sqlite.Entero(fila, "created_at")
		if !okID || !okFecha || id == 0 || createdAt == 0 {
			continue
		}
		fechas[id] = createdAt
	}
	return fechas
}

// fallar marca el lector como roto y deja un único aviso en el registro: si no
// está o no se entiende, no va a arreglarse solo en la siguiente petición, y no
// merece un error por cada playlist que se abra.
func (l *Lector) fallar(mensaje string) {
	if l.roto.CompareAndSwap(false, true) {
		log.Printf("[fechas] sin fechas de alta en playlists: %s", mensaje)
	}
}
