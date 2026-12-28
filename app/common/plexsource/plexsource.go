// Obtención de una copia consistente de la base de Plex para que plexreader
// pueda leerla sin tocar la base viva.
//
// La base de Plex va en modo WAL. Si Plex está parado, sus ficheros -wal y
// -shm no existen, y cualquier proceso que abra la base, aunque sea en solo
// lectura, los crea con su usuario. Entonces Plex (PlexMediaServer) no puede
// escribirlos y no arranca. Por eso solo se abre la base viva si existen los
// dos ficheros y son del mismo dueño que la base, y después se comprueba que
// siguen así.
package plexsource

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"lauds/common/sqlitecli"
)

// ErrPlexStopped indica que falta el -wal o el -shm de la base viva.
var ErrPlexStopped = errors.New("falta -wal o -shm: Plex parece parado")

// ErrForeignOwner indica que el -wal o el -shm son de otro uid que la base.
var ErrForeignOwner = errors.New("el -wal o el -shm son de otro uid que la base")

// ErrRace indica que, tras copiar, un fichero del WAL quedó con el uid del
// proceso actual y no con el de la base.
var ErrRace = errors.New("tras copiar, el -wal o el -shm quedaron con el uid del proceso")

// ownerOf devuelve el uid del dueño de un fichero. Es una variable de paquete
// para que las pruebas puedan sustituirla.
var ownerOf = ownerReal

// Options configura cómo se obtiene la copia.
type Options struct {
	LivePath     string // base viva de Plex; se usa si SnapshotPath == ""
	SnapshotPath string // copia ya hecha; si no está vacío, no se toca LivePath
	WorkDir      string // directorio donde se crea la copia de la base viva (se crea si falta)
	Keep         bool   // no borrar la copia al cerrar
}

// Copy es una copia lista para leer con sqlitecli.Runner.Query.
type Copy struct {
	path   string
	origin string
	temp   string // copia temporal que hay que borrar al cerrar; "" si no se borra
}

// Prepare devuelve la copia lista para leer.
func Prepare(ctx context.Context, r *sqlitecli.Runner, opts Options) (*Copy, error) {
	if opts.SnapshotPath != "" {
		return prepareSnapshot(opts.SnapshotPath)
	}
	return prepareLive(ctx, r, opts)
}

// prepareSnapshot valida una copia ya hecha y devuelve su URI inmutable.
func prepareSnapshot(path string) (*Copy, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("no existe la base de Plex %s: revisa -base o -copia: %w", path, err)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("la base de Plex %s no es un fichero: revisa -copia", path)
	}
	uri, err := fileURI(path, "immutable=1")
	if err != nil {
		return nil, err
	}
	return &Copy{path: uri, origin: path}, nil
}

// prepareLive copia la base viva protegiendo antes y después sus ficheros WAL.
func prepareLive(ctx context.Context, r *sqlitecli.Runner, opts Options) (*Copy, error) {
	livePath, err := filepath.EvalSymlinks(opts.LivePath)
	if err != nil {
		return nil, fmt.Errorf("no existe la base de Plex %s: revisa -base o -copia: %w", opts.LivePath, err)
	}
	opts.LivePath = livePath

	baseUID, err := checkWALBefore(opts.LivePath)
	if err != nil {
		return nil, err
	}

	if err := os.MkdirAll(opts.WorkDir, 0o755); err != nil {
		return nil, fmt.Errorf("no se puede crear el directorio de trabajo %s: %w", opts.WorkDir, err)
	}

	copyFile, err := os.CreateTemp(opts.WorkDir, "plex-"+time.Now().Format("20060102-150405")+"-*.db")
	if err != nil {
		return nil, fmt.Errorf("no se pudo crear la copia temporal en %s: %w", opts.WorkDir, err)
	}
	copyPath := copyFile.Name()
	if err := copyFile.Close(); err != nil {
		return nil, errors.Join(fmt.Errorf("no se pudo cerrar la copia temporal %s: %w", copyPath, err), removeCopy(copyPath))
	}

	sourceURI, err := fileURI(opts.LivePath, "mode=ro")
	if err != nil {
		return nil, err
	}
	if err := r.Exec(ctx, sourceURI, ".backup "+backupArg(copyPath)); err != nil {
		copyErr := fmt.Errorf("no se pudo copiar la base de Plex %s: %w", opts.LivePath, err)
		return nil, errors.Join(copyErr, removeCopy(copyPath))
	}

	if err := checkWALAfter(opts.LivePath, baseUID); err != nil {
		return nil, errors.Join(err, removeCopy(copyPath))
	}

	uri, err := fileURI(copyPath, "immutable=1")
	if err != nil {
		return nil, errors.Join(err, removeCopy(copyPath))
	}

	result := &Copy{path: uri, origin: opts.LivePath}
	if !opts.Keep {
		result.temp = copyPath
	}
	return result, nil
}

// checkWALBefore exige que existan -wal y -shm, con el mismo uid que la base,
// y devuelve el uid de la base.
func checkWALBefore(livePath string) (int, error) {
	baseUID, err := ownerOf(livePath)
	if err != nil {
		return 0, fmt.Errorf("no se pudo comprobar el dueño de %s: %w", livePath, err)
	}

	wal := livePath + "-wal"
	shm := livePath + "-shm"
	uids := make(map[string]int, 2)
	for _, file := range []string{wal, shm} {
		uid, err := ownerOf(file)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return 0, &plexStoppedError{file: file}
			}
			return 0, fmt.Errorf("no se pudo comprobar el dueño de %s: %w", file, err)
		}
		uids[file] = uid
	}
	for _, file := range []string{wal, shm} {
		if uids[file] != baseUID {
			return 0, &foreignOwnerError{
				livePath: livePath,
				file:     file,
				uid:      uids[file],
				baseUID:  baseUID,
			}
		}
	}
	return baseUID, nil
}

// checkWALAfter comprueba que tras la copia ningún fichero del WAL quedó con
// el uid del proceso actual en lugar del de la base.
func checkWALAfter(livePath string, baseUID int) error {
	wal := livePath + "-wal"
	shm := livePath + "-shm"
	for _, file := range []string{wal, shm} {
		uid, err := ownerOf(file)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return fmt.Errorf("no se pudo comprobar el dueño de %s: %w", file, err)
		}
		if uid == currentUID() && uid != baseUID {
			return &raceError{
				livePath: livePath,
				file:     file,
				uid:      uid,
				baseUID:  baseUID,
			}
		}
	}
	return nil
}

// Path es lo que se pasa como db a sqlitecli.Runner.Query.
func (c *Copy) Path() string {
	return c.path
}

// Origin es la ruta de la base de la que sale la copia (LivePath o
// SnapshotPath), para el informe.
func (c *Copy) Origin() string {
	return c.origin
}

// Close borra la copia temporal si la hizo Prepare y Keep es false. Se puede
// llamar más de una vez.
func (c *Copy) Close() error {
	if c.temp == "" {
		return nil
	}
	err := os.Remove(c.temp)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("no se pudo borrar la copia temporal %s: %w", c.temp, err)
	}
	c.temp = ""
	return nil
}

// fileURI construye una URI de SQLite con la ruta escapada por segmentos.
func fileURI(path, query string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("no se pudo resolver la ruta %s: %w", path, err)
	}
	return "file:" + escapePath(filepath.ToSlash(abs)) + "?" + query, nil
}

// escapePath escapa cada segmento de la ruta conservando las barras.
func escapePath(path string) string {
	parts := strings.Split(path, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

// backupArg entrecomilla siempre la ruta de destino y escapa \ y " para
// sqlite3.
func backupArg(path string) string {
	path = strings.ReplaceAll(path, `\`, `\\`)
	path = strings.ReplaceAll(path, `"`, `\"`)
	return `"` + path + `"`
}

// removeCopy borra la copia a medias y devuelve el fallo si no es por
// inexistencia.
func removeCopy(path string) error {
	err := os.Remove(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("no se pudo borrar la copia a medias %s: %w", path, err)
	}
	return nil
}

// plexStoppedError conserva el mensaje del contrato y envuelve ErrPlexStopped.
type plexStoppedError struct {
	file string
}

func (e *plexStoppedError) Error() string {
	return fmt.Sprintf("falta %s: Plex parece parado. No se abre la base para no crear ese fichero con otro usuario (Plex no arrancaría). Arranca Plex o usa -copia",
		filepath.Base(e.file))
}

func (e *plexStoppedError) Unwrap() error { return ErrPlexStopped }

// foreignOwnerError conserva el mensaje del contrato y envuelve
// ErrForeignOwner.
type foreignOwnerError struct {
	livePath string
	file     string
	uid      int
	baseUID  int
}

func (e *foreignOwnerError) Error() string {
	return foreignOwnerMessage(e.livePath, e.file, e.uid, e.baseUID)
}

func (e *foreignOwnerError) Unwrap() error { return ErrForeignOwner }

// raceError conserva el mensaje del contrato y envuelve ErrRace.
type raceError struct {
	livePath string
	file     string
	uid      int
	baseUID  int
}

func (e *raceError) Error() string {
	return "tras copiar, " + foreignOwnerMessage(e.livePath, e.file, e.uid, e.baseUID)
}

func (e *raceError) Unwrap() error { return ErrRace }

// foreignOwnerMessage arma el aviso de dueño ajeno con el arreglo concreto.
func foreignOwnerMessage(livePath, file string, uid, baseUID int) string {
	dir := filepath.Dir(livePath)
	base := filepath.Base(livePath)
	return fmt.Sprintf(`%s es del uid %d y la base del uid %d: Plex no podrá escribirlo. NO lo borres (puede llevar transacciones). Arreglo: cd "%s" && sudo chown PlexMediaServer:PlexMediaServer %s-wal %s-shm, y reinicia Plex`,
		filepath.Base(file), uid, baseUID, dir, base, base)
}
