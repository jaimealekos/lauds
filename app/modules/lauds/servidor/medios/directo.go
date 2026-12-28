// Reproducción directa del audio desde el fichero local.
//
// Plex tarda en ver una carpeta que se acaba de mover; mientras tanto, la pista
// que ya sonaba se corta. Si lauds puede leer esa misma pista en el disco, la
// sirve él con el mismo contrato HTTP y solo cae al reenvío a Plex cuando no hay
// forma de leerla. El lector abre, lee como mucho un trozo y cierra en cada
// lectura, para no retener la carpeta que se quiere renombrar.
package medios

import (
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"lauds/modules/lauds/servidor/carpetas"
	"lauds/modules/lauds/servidor/edicion/ficheros"
	"lauds/modules/lauds/servidor/plex"
)

// trozoLectura es lo máximo que se lee del fichero de una vez.
const trozoLectura = 1 << 20

// errSinFichero marca que no hay fichero que servir (no está, no es regular o
// el índice no conoce la parte). No se registra: se reenvía a Plex sin ruido.
var errSinFichero = errors.New("no hay un fichero regular que servir")

// Ficheros resuelve la ruta local de una parte. Lo cumple índice.Almacen, pero
// se pide con esta interfaz pequeña para no importarlo.
type Ficheros interface {
	FicheroDeParteEnServidor(servidor plex.Servidor, rutaParte string) (string, bool)
}

// Traductor da los pares de rutas del momento. Lo cumple carpetas.Fuente.
type Traductor interface {
	Actual() carpetas.Traductor
}

// directo intenta servir el audio desde el fichero local. Devuelve true si ya
// respondió; false deja que servirAudio se lo pida a Plex.
func (m *Rutas) directo(w http.ResponseWriter, r *http.Request, servidor plex.Servidor, ruta string) bool {
	if m.Ficheros == nil || m.Traductor == nil {
		return false
	}
	traductor := m.Traductor.Actual()
	if !traductor.Hay() {
		return false
	}
	guarda, err := ficheros.NuevaGuarda(traductor.Locales())
	if err != nil {
		registrarDirecto(ruta, err)
		return false
	}

	resolver := func() (string, int64, error) {
		return resolverDirecto(guarda, m.Ficheros, servidor, ruta)
	}
	local, tamano, err := resolver()
	if err != nil {
		if !errors.Is(err, errSinFichero) {
			registrarDirecto(ruta, err)
		}
		return false
	}

	lector := &lectorDirecto{
		ruta:   local,
		tamano: tamano,
		resolver: func() (string, error) {
			resuelta, _, err := resolver()
			return resuelta, err
		},
	}
	h := w.Header()
	h.Set("Content-Type", tipoDirecto(local))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Accept-Ranges", "bytes")
	h.Set("Cache-Control", "no-store")
	// Límite conocido: ServeContent manda las cabeceras antes de leer. Si el
	// fichero desaparece justo después del Stat y no se encuentra de nuevo, el
	// navegador recibe la respuesta cortada en vez del reenvío a Plex.
	http.ServeContent(w, r, filepath.Base(local), time.Time{}, lector)
	if lector.err != nil && r.Context().Err() == nil {
		log.Printf("[audio] directo cortado en %s: %v", ruta, lector.err)
	}
	return true
}

// resolverDirecto busca la parte en el índice, pasa la guarda de rutas y exige
// un fichero regular. Devuelve su ruta y su tamaño.
func resolverDirecto(guarda *ficheros.Guarda, fuente Ficheros, servidor plex.Servidor, ruta string) (string, int64, error) {
	local, ok := fuente.FicheroDeParteEnServidor(servidor, ruta)
	if !ok {
		return "", 0, errSinFichero
	}
	limpia, err := guarda.Dentro(local)
	if err != nil {
		return "", 0, err
	}
	info, err := os.Stat(limpia)
	if err != nil {
		if os.IsNotExist(err) {
			return "", 0, errSinFichero
		}
		return "", 0, err
	}
	if !info.Mode().IsRegular() {
		return "", 0, errSinFichero
	}
	return limpia, info.Size(), nil
}

// tiposAudio da el Content-Type de cada extensión de audio. Es propia porque la
// tabla de mime de Go no trae las de audio y la del sistema puede faltar (el
// NAS no garantiza /etc/mime.types).
var tiposAudio = map[string]string{
	".flac": "audio/flac",
	".mp3":  "audio/mpeg",
	".m4a":  "audio/mp4",
	".mp4":  "audio/mp4",
	".aac":  "audio/aac",
	".ogg":  "audio/ogg",
	".oga":  "audio/ogg",
	".opus": "audio/ogg",
	".wav":  "audio/wav",
	".aif":  "audio/aiff",
	".aiff": "audio/aiff",
	".wma":  "audio/x-ms-wma",
}

// tipoDirecto da el Content-Type por la extensión del fichero y lo pasa por el
// mismo filtro que lo que manda Plex.
func tipoDirecto(ruta string) string {
	extension := strings.ToLower(filepath.Ext(ruta))
	tipo, ok := tiposAudio[extension]
	if !ok {
		tipo = mime.TypeByExtension(extension)
	}
	if tipo == "" {
		tipo = "audio/mpeg"
	}
	return tipoAudioSeguro(tipo)
}

// registrarDirecto apunta por qué no se pudo servir desde el fichero. No lleva
// la ruta local: basta la de la parte, que es la de la petición.
func registrarDirecto(ruta string, causa error) {
	log.Printf("[audio] directo no disponible para %s: %v; se pide a Plex", ruta, causa)
}

// lectorDirecto es un io.ReadSeeker sobre un fichero que no retiene el asa: cada
// vez que se le acaba el búfer abre, lee como mucho trozoLectura y cierra.
// ServeContent pide de 32 KB en 32 KB; sin el búfer se abriría el fichero
// cientos de veces por pista.
type lectorDirecto struct {
	ruta     string
	tamano   int64
	pos      int64
	resolver func() (string, error)
	err      error
	bufer    []byte // datos leídos desde buferIni; se descarta al buscar fuera
	buferIni int64
}

// Seek coloca el desplazamiento sin abrir el fichero.
func (l *lectorDirecto) Seek(desplazamiento int64, origen int) (int64, error) {
	base := int64(0)
	switch origen {
	case io.SeekCurrent:
		base = l.pos
	case io.SeekEnd:
		base = l.tamano
	case io.SeekStart:
	default:
		return 0, fmt.Errorf("origen de búsqueda inválido: %d", origen)
	}
	if base+desplazamiento < 0 {
		return 0, errors.New("no se puede buscar antes del principio del fichero")
	}
	l.pos = base + desplazamiento
	return l.pos, nil
}

// Read lee un trozo y cierra el fichero antes de volver. Si el fichero ya no
// está en esa ruta, la vuelve a resolver por si se movió mientras sonaba.
func (l *lectorDirecto) Read(p []byte) (int, error) {
	if l.pos >= l.tamano {
		return 0, io.EOF
	}
	if len(p) == 0 {
		return 0, nil
	}
	if l.pos < l.buferIni || l.pos >= l.buferIni+int64(len(l.bufer)) {
		if err := l.llenar(); err != nil {
			return 0, err
		}
	}
	n := copy(p, l.bufer[l.pos-l.buferIni:])
	l.pos += int64(n)
	return n, nil
}

// llenar lee en el búfer hasta trozoLectura bytes desde pos, abriendo y
// cerrando el fichero.
func (l *lectorDirecto) llenar() error {
	n := int64(trozoLectura)
	if resto := l.tamano - l.pos; n > resto {
		n = resto
	}
	if int64(cap(l.bufer)) < n {
		l.bufer = make([]byte, trozoLectura)
	}
	f, err := l.abrir()
	if err != nil {
		return l.fallar(err)
	}
	leidos, err := f.ReadAt(l.bufer[:n], l.pos)
	if cerrar := f.Close(); err == nil {
		err = cerrar
	}
	if err == io.EOF && leidos > 0 {
		// El fichero encogió desde que se midió: se sirve lo que hay.
		err = nil
	}
	if err != nil {
		l.bufer = l.bufer[:0]
		return l.fallar(err)
	}
	l.bufer = l.bufer[:leidos]
	l.buferIni = l.pos
	return nil
}

// abrir abre la ruta actual y, si ya no está, la vuelve a resolver una vez.
func (l *lectorDirecto) abrir() (*os.File, error) {
	f, err := os.Open(l.ruta)
	if err == nil {
		return f, nil
	}
	if !os.IsNotExist(err) {
		return nil, err
	}
	ruta, errRes := l.resolver()
	if errRes != nil {
		return nil, err
	}
	l.ruta = ruta
	return os.Open(ruta)
}

// fallar recuerda el primer error real de lectura para apuntarlo al terminar.
func (l *lectorDirecto) fallar(err error) error {
	if l.err == nil {
		l.err = err
	}
	return err
}
