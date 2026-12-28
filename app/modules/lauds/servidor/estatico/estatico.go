// Paquete estatico sirve los ficheros de la carpeta pública como el
// serveStatic del servidor Node: tipo MIME por extensión, gzip cuando el
// cliente lo acepta, ETag con revalidación 304, una caché en memoria que se
// renueva cuando cambia la fecha del fichero y la variante de index.html
// marcada para la app de Windows.
//
// Además calcula el camino de una petición igual que
// new URL(req.url, 'http://x').pathname, que es con el que el manejador
// principal de Node repartía entre /stars, /api/ y los estáticos. Ese es el
// camino que main le pasa a Servir.
//
// No registra rutas ni mira el método: los estáticos son lo que queda al
// final, y el 405 y el 404 JSON de la API son de main.
package estatico

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"lauds/modules/lauds/servidor/carcasa"
	"lauds/modules/lauds/servidor/web"
)

const (
	nivelGzip      = 8              // el de zlib.gzipSync en server.js
	marcaCache     = "?app=windows" // sufijo de la clave de la variante marcada
	marcaETag      = "-appwindows"  // sufijo del ETag de la variante marcada
	textoProhibido = "no"           // cuerpo del 403
	textoNoExiste  = "No existe"    // cuerpo del 404
)

// aceptaGzip es /\bgzip\b/ de server.js: casa `gzip` entre límites de palabra,
// distingue mayúsculas y no mira los `q`.
var aceptaGzip = regexp.MustCompile(`\bgzip\b`)

// entrada es un fichero ya leído, como las de staticCache.
type entrada struct {
	modificado time.Time // info.ModTime() cuando se leyó
	crudo      []byte    // contenido; en la variante marcada, ya marcado
	comprimido []byte    // crudo con gzip de nivel nivelGzip
	etag       string    // con sus comillas
}

// Estaticos sirve los ficheros de una carpeta con una caché en memoria. Es
// seguro entre peticiones concurrentes.
type Estaticos struct {
	carpeta string
	cerrojo sync.Mutex
	cache   map[string]entrada // por clave de caché (ver «Caché»)
}

// Nuevo prepara el servicio de la carpeta pública. Guarda carpeta tal cual,
// sin hacerla absoluta: una relativa se resuelve contra el directorio de
// trabajo en cada petición, como en Node. No abre ni comprueba nada: mientras
// la carpeta no exista, cada petición da 404.
func Nuevo(carpeta string) *Estaticos {
	return &Estaticos{carpeta: carpeta, cache: make(map[string]entrada)}
}

// Servir responde con el fichero que corresponde a camino, como serveStatic de
// server.js: 200 con el contenido, 304 si If-None-Match coincide con el ETag,
// 403 «no» si el camino sale de la carpeta y 404 «No existe» si no es un
// fichero regular. No mira el método (main solo la llama con GET y HEAD); con
// HEAD no escribe el cuerpo. Devuelve error, sin haber escrito nada, si no
// puede leer, marcar o comprimir el fichero, y el de Write si falla al
// escribir el cuerpo. main la llama dentro de web.Proteger.
func (e *Estaticos) Servir(w http.ResponseWriter, r *http.Request, camino string) error {
	if camino == "/" {
		camino = "/index.html"
	}

	// path.normalize(path.join(PUBLIC_DIR, pathname)): path.join ignora los
	// trozos vacíos, así que un camino vacío deja la carpeta tal cual.
	var fichero string
	if camino == "" {
		fichero = normalizar(e.carpeta)
	} else {
		fichero = normalizar(e.carpeta + "/" + camino)
	}

	if !strings.HasPrefix(fichero, normalizar(e.carpeta)) {
		web.Enviar(w, http.StatusForbidden, []byte(textoProhibido), nil)
		return nil
	}

	// Cierra la salida a una carpeta hermana cuyo nombre empieza igual
	// («public-x» junto a «public»), que la comparación de arriba deja pasar.
	relativo, err := filepath.Rel(filepath.Clean(e.carpeta), fichero)
	if err != nil || relativo == ".." || strings.HasPrefix(relativo, ".."+string(filepath.Separator)) {
		web.Enviar(w, http.StatusForbidden, []byte(textoProhibido), nil)
		return nil
	}

	// En Linux, stat de una ruta con barra final nunca da un fichero regular y
	// Node respondía 404; se decide antes de tocar el disco para que Windows,
	// que ignora esa barra, dé lo mismo.
	if strings.HasSuffix(camino, "/") {
		web.Enviar(w, http.StatusNotFound, []byte(textoNoExiste), nil)
		return nil
	}

	info, err := os.Stat(fichero)
	if err != nil || !info.Mode().IsRegular() {
		web.Enviar(w, http.StatusNotFound, []byte(textoNoExiste), nil)
		return nil
	}

	tipo := tipoMIME(extension(fichero))

	// La consulta sale de trocear y no de r.URL.RawQuery: con un «#» en el
	// destino, net/http lo deja dentro de RawQuery y Node lo quita.
	_, consulta := trocear(destino(r))
	marca := camino == "/index.html" && carcasa.EsAppWindows(consulta)

	ent, err := e.obtener(fichero, info, marca)
	if err != nil {
		return err
	}

	if strings.Join(r.Header.Values("If-None-Match"), ", ") == ent.etag {
		// Sin Cache-Control, sin Content-Type y sin cuerpo: por eso no se usa
		// web.Enviar, que pondría Cache-Control: no-store.
		w.Header().Set("ETag", ent.etag)
		w.WriteHeader(http.StatusNotModified)
		return nil
	}

	gz := aceptaGzip.MatchString(strings.Join(r.Header.Values("Accept-Encoding"), ", "))
	cuerpo := ent.crudo
	if gz {
		cuerpo = ent.comprimido
	}
	h := w.Header()
	h.Set("Content-Type", tipo)
	h.Set("Cache-Control", "no-cache")
	h.Set("ETag", ent.etag)
	if gz {
		h.Set("Content-Encoding", "gzip")
	}
	h.Set("Content-Length", strconv.Itoa(len(cuerpo)))
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return nil
	}
	_, err = w.Write(cuerpo)
	return err
}

// obtener porta staticCache: si la entrada existe y la fecha del fichero no
// cambió, la devuelve; si no, lo lee, calcula su ETag, lo marca si toca y lo
// comprime, todo sin el cerrojo cogido (convención 10), y guarda la entrada.
func (e *Estaticos) obtener(fichero string, info os.FileInfo, marca bool) (entrada, error) {
	clave := fichero
	if marca {
		clave += marcaCache
	}

	e.cerrojo.Lock()
	ent, ok := e.cache[clave]
	e.cerrojo.Unlock()
	if ok && ent.modificado.Equal(info.ModTime()) {
		return ent, nil
	}

	crudo, err := os.ReadFile(fichero)
	if err != nil {
		return entrada{}, err
	}
	etag := "\"" + strconv.FormatInt(info.ModTime().UnixNano(), 36) + "-" +
		strconv.FormatInt(info.Size(), 36)
	if marca {
		html, err := carcasa.MarcarHtml(string(crudo))
		if err != nil {
			return entrada{}, err
		}
		crudo = []byte(html)
		etag += marcaETag
	}
	etag += "\""

	var buf bytes.Buffer
	compresor, err := gzip.NewWriterLevel(&buf, nivelGzip)
	if err != nil {
		return entrada{}, err
	}
	if _, err := compresor.Write(crudo); err != nil {
		return entrada{}, err
	}
	if err := compresor.Close(); err != nil {
		return entrada{}, err
	}

	ent = entrada{modificado: info.ModTime(), crudo: crudo, comprimido: buf.Bytes(), etag: etag}
	e.cerrojo.Lock()
	e.cache[clave] = ent
	e.cerrojo.Unlock()
	return ent, nil
}

// normalizar es path.normalize de Node: limpia la ruta y conserva la barra
// final, que filepath.Clean quita.
func normalizar(ruta string) string {
	limpia := filepath.Clean(ruta)
	if ruta != "" && os.IsPathSeparator(ruta[len(ruta)-1]) && !os.IsPathSeparator(limpia[len(limpia)-1]) {
		limpia += string(filepath.Separator)
	}
	return limpia
}

// extension es path.extname(fichero).toLowerCase(): la extensión del nombre
// base, con el punto, en minúsculas. Sin punto, o con él al principio
// (.htaccess), no hay extensión.
func extension(fichero string) string {
	base := filepath.Base(fichero)
	i := strings.LastIndexByte(base, '.')
	if i <= 0 {
		return ""
	}
	return strings.ToLower(base[i:])
}

// tipoMIME es el MIME de server.js: un tipo por extensión y
// application/octet-stream para el resto.
func tipoMIME(ext string) string {
	switch ext {
	case ".html":
		return "text/html; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".js":
		return "text/javascript; charset=utf-8"
	case ".json":
		return "application/json; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".ico":
		return "image/x-icon"
	case ".webmanifest":
		return "application/manifest+json"
	case ".woff2":
		return "font/woff2"
	default:
		return "application/octet-stream"
	}
}
