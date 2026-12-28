// Acceso a la base de datos de Plex con una guarda que protege su -wal y su
// -shm.
//
// La base de Plex va en modo WAL. Al cerrarse limpio, Plex se lleva
// `<base>-wal` y `<base>-shm`; el siguiente proceso que abre la base los vuelve
// a crear A SU NOMBRE, aunque la abra en solo lectura. Si quien los crea es
// lauds (con su propio usuario), Plex (PlexMediaServer) no puede escribirlos y no
// arranca: «attempt to write a readonly database». Por eso, cuando falta
// cualquiera de los dos, aquí no se lee: no hay nada nuevo que leer con Plex
// parado y la guarda se reanuda sola cuando Plex arranque.
//
// Este paquete es el ÚNICO punto por el que lauds lee la base de Plex. No
// escribe, no borra y no cambia de dueño ningún fichero.
package plexdb

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"path/filepath"
	"sync"
	"time"

	"lauds/modules/lauds/servidor/laudstats/sqlite"
)

// ErrSinLectura envuelve todo error de Filas por el que NO se leyó la base a
// propósito (guarda). Quien llama lo distingue con errors.Is y no lo registra:
// plexdb ya lo ha dicho en el registro una vez por cambio de estado.
var ErrSinLectura = errors.New("lectura de la base de Plex en pausa")

// Motivo dice por qué están en pausa las lecturas. "" = se lee.
type Motivo string

const (
	MotivoNinguno    Motivo = ""
	MotivoSinBase    Motivo = "sin-base"    // ruta vacía o la base no existe
	MotivoPlexParado Motivo = "plex-parado" // falta <base>-wal o <base>-shm
	MotivoDuenoAjeno Motivo = "dueno-ajeno" // -wal o -shm de otro uid que la base
	MotivoCarrera    Motivo = "carrera"     // tras leer, -wal o -shm quedaron del uid de lauds
	// MotivoSinComprobar: os.Stat de la base, el -wal o el -shm falló por algo
	// que no es «no existe» (permisos, E/S). Sin saber de quién son, no se lee.
	MotivoSinComprobar Motivo = "sin-comprobar"
)

// Estado es lo que enseña /api/laudstats/estado en «base_plex».
type Estado struct {
	Pausa   bool      `json:"pausa"`
	Motivo  Motivo    `json:"motivo,omitempty"`
	Detalle string    `json:"detalle,omitempty"` // frase en castellano para una persona
	Desde   time.Time `json:"desde"`             // cuándo entró en este estado; cero si nunca se comprobó
}

// Consultador es lo que Base necesita de sqlite.Ejecutor.
type Consultador interface {
	Filas(ctx context.Context, base, sql string) ([]sqlite.Fila, error)
}

// Base es la base de Plex con su guarda. Se crea una al arrancar y se comparte
// entre gorrutinas (estado protegido con un sync.Mutex).
type Base struct {
	consultador Consultador
	ruta        string

	// Costuras para las pruebas.
	dueno     func(ruta string) (uid int, err error)
	uidPropio int
	registrar func(formato string, args ...any)
	ahora     func() time.Time

	mu      sync.Mutex
	motivo  Motivo
	detalle string
	desde   time.Time
}

// Nueva crea la Base. ruta puede ser "" (sin GB_PLEX_DB): entonces toda
// lectura devuelve ErrSinLectura con MotivoSinBase.
func Nueva(c Consultador, ruta string) *Base {
	return &Base{
		consultador: c,
		ruta:        ruta,
		dueno:       duenoReal,
		uidPropio:   uidActual(),
		registrar:   log.Printf,
		ahora:       time.Now,
	}
}

// Filas lee con la guarda. Nunca lee si la guarda lo impide.
func (b *Base) Filas(ctx context.Context, sql string) ([]sqlite.Fila, error) {
	ruta := b.ruta
	if ruta == "" {
		return nil, b.pausa(MotivoSinBase, "lecturas de la base de Plex en pausa: GB_PLEX_DB sin poner")
	}

	uidBase, err := b.dueno(ruta)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, b.pausa(MotivoSinBase, fmt.Sprintf("lecturas de la base de Plex en pausa: no hay base en «%s» (GB_PLEX_DB)", ruta))
		}
		return nil, b.pausa(MotivoSinComprobar, b.detalleSinComprobar(ruta, err))
	}

	// Primero que existan los dos (Plex en marcha) y después sus dueños.
	wal := ruta + "-wal"
	shm := ruta + "-shm"
	uids := make(map[string]int, 2)
	for _, fichero := range []string{wal, shm} {
		uid, err := b.dueno(fichero)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil, b.pausa(MotivoPlexParado, b.detallePlexParado(fichero))
			}
			return nil, b.pausa(MotivoSinComprobar, b.detalleSinComprobar(fichero, err))
		}
		uids[fichero] = uid
	}
	for _, fichero := range []string{wal, shm} {
		if uids[fichero] != uidBase {
			return nil, b.pausa(MotivoDuenoAjeno, b.detalleDuenoAjeno(fichero, uids[fichero], uidBase))
		}
	}

	filas, errLeer := b.consultador.Filas(ctx, ruta, sql)

	// La comprobación posterior se hace SIEMPRE que se haya llamado al
	// consultador, también si devolvió error: Plex pudo cerrarse entre la
	// comprobación previa y la apertura.
	for _, fichero := range []string{wal, shm} {
		uid, err := b.dueno(fichero)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return nil, b.pausa(MotivoSinComprobar, b.detalleSinComprobar(fichero, err))
		}
		if uid == b.uidPropio && b.uidPropio != uidBase {
			return nil, b.pausa(MotivoCarrera, b.detalleCarrera(fichero, uid))
		}
	}

	b.fijarEstado(MotivoNinguno, "")
	return filas, errLeer
}

// Estado devuelve el estado actual de la guarda (copia).
func (b *Base) Estado() Estado {
	b.mu.Lock()
	defer b.mu.Unlock()
	return Estado{
		Pausa:   b.motivo != MotivoNinguno,
		Motivo:  b.motivo,
		Detalle: b.detalle,
		Desde:   b.desde,
	}
}

// pausa fija el motivo, escribe su línea si toca y devuelve el error de guarda.
func (b *Base) pausa(motivo Motivo, detalle string) error {
	b.fijarEstado(motivo, detalle)
	return fmt.Errorf("%w: %s", ErrSinLectura, detalle)
}

// fijarEstado guarda el motivo y, solo si CAMBIA, escribe una línea. El paso de
// carrera a dueño ajeno no escribe: tras una carrera la comprobación previa
// siguiente lo vería y repetiría el ERROR.
func (b *Base) fijarEstado(motivo Motivo, detalle string) {
	b.mu.Lock()
	anterior := b.motivo
	primera := b.desde.IsZero()
	cambio := primera || motivo != anterior
	var linea string
	if !cambio {
		// Mismo motivo, quizá otro fichero: el detalle se pone al día sin línea.
		b.detalle = detalle
	}
	if cambio {
		b.motivo = motivo
		b.detalle = detalle
		b.desde = b.ahora()
		switch {
		case primera && motivo == MotivoNinguno:
			// El primer «se lee» tras arrancar no escribe nada.
		case anterior == MotivoCarrera && motivo == MotivoDuenoAjeno:
			// Ya se avisó del ERROR en la carrera.
		case motivo == MotivoNinguno:
			linea = "[plexdb] lecturas de la base de Plex reanudadas"
		default:
			linea = "[plexdb] " + detalle
		}
	}
	b.mu.Unlock()

	if linea != "" {
		b.registrar("%s", linea)
	}
}

// detalleSinComprobar es la frase del estado cuando no se pudo mirar un fichero.
func (b *Base) detalleSinComprobar(fichero string, err error) string {
	return fmt.Sprintf("lecturas de la base de Plex en pausa: no se pudo comprobar %s: %v", filepath.Base(fichero), err)
}

// detallePlexParado es la frase del estado cuando falta uno de los dos ficheros
// del WAL.
func (b *Base) detallePlexParado(fichero string) string {
	return fmt.Sprintf("lecturas de la base de Plex en pausa: falta %s (Plex parado); se reanudan solas cuando Plex arranque", filepath.Base(fichero))
}

// detalleDuenoAjeno es la frase del estado cuando el -wal o el -shm son de otro
// uid: Plex no podrá escribirlos.
func (b *Base) detalleDuenoAjeno(fichero string, uid, uidBase int) string {
	return fmt.Sprintf("ERROR: %s es del uid %d y la base del uid %d; Plex no podrá escribirlo y no arrancará. NO lo borres (un -wal con datos lleva transacciones). Arreglo: %s. lauds no lee la base hasta entonces",
		filepath.Base(fichero), uid, uidBase, b.arregloChown())
}

// detalleCarrera es la frase del estado cuando, tras leer, un fichero del WAL
// quedó a nombre de lauds.
func (b *Base) detalleCarrera(fichero string, uid int) string {
	return fmt.Sprintf("ERROR: Plex se cerró mientras lauds leía y %s quedó a nombre de lauds (uid %d); Plex no arrancará así. NO lo borres. Arreglo: %s",
		filepath.Base(fichero), uid, b.arregloChown())
}

// arregloChown es el arreglo que se repite en los avisos de dueño.
func (b *Base) arregloChown() string {
	directorio := filepath.Dir(b.ruta)
	nombre := filepath.Base(b.ruta)
	return fmt.Sprintf(`cd "%s" && sudo -n chown PlexMediaServer:PlexMediaServer %s-wal %s-shm && sudo -n /usr/syno/bin/synopkg restart PlexMediaServer`,
		directorio, nombre, nombre)
}
