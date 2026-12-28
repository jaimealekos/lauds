// Retratos de TMDb: GET|HEAD /img/{w}/tmdb-<fichero>.jpg.
package cinephotos

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"lauds/core/httpx"
)

// Prefix es el prefijo de fichero con el que se registra este manejador en
// images.Store.
const Prefix = "tmdb-"

const cacheControl = "public, max-age=31536000, immutable"

// Handler sirve los retratos de TMDb desde dir.
type Handler struct {
	dir string
}

// New devuelve un manejador que sirve retratos desde dir; dir vacío devuelve
// 404 «no hay retrato».
func New(dir string) http.Handler {
	return &Handler{dir: dir}
}

// IsPortraitPath indica si path es una ruta de retrato, incluidas las mal
// formadas bajo el prefijo para responderles 404 sin pasarlas a las miniaturas.
func IsPortraitPath(path string) bool {
	_, portrait := parsePath(path)
	return portrait
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	base, _ := parsePath(r.URL.Path)
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		httpx.WriteError(w, http.StatusMethodNotAllowed, "", "método no permitido: "+r.Method)
		return
	}
	if base == "" || h.dir == "" {
		httpx.WriteError(w, http.StatusNotFound, "", "no hay retrato")
		return
	}
	f, err := os.Open(filepath.Join(h.dir, base+".jpg"))
	if err != nil {
		httpx.WriteError(w, http.StatusNotFound, "", "no hay retrato")
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		httpx.WriteError(w, http.StatusNotFound, "", "no hay retrato")
		return
	}
	// ServeContent responde 304 con If-None-Match a partir de este ETag.
	w.Header().Set("ETag", fmt.Sprintf("\"%s-%d-%d\"", base, info.ModTime().UnixNano(), info.Size()))
	w.Header().Set("Cache-Control", cacheControl)
	w.Header().Set("Content-Type", "image/jpeg")
	http.ServeContent(w, r, base+".jpg", info.ModTime(), f)
}

// parsePath reconoce /img/{w}/tmdb-<fichero>.jpg. portrait es true también
// para rutas mal formadas bajo tmdb- para responder 404 sin pasarlas a images;
// base queda "" si no son válidas.
func parsePath(path string) (base string, portrait bool) {
	const imgPrefix = "/img/"
	if !strings.HasPrefix(path, imgPrefix) {
		return "", false
	}
	parts := strings.Split(strings.TrimPrefix(path, imgPrefix), "/")
	if len(parts) < 2 || !strings.HasPrefix(parts[1], Prefix) {
		return "", false
	}
	if len(parts) != 2 {
		return "", true
	}
	width, err := strconv.Atoi(parts[0])
	if err != nil || width <= 0 {
		return "", true
	}
	name := parts[1]
	if !strings.HasSuffix(name, ".jpg") {
		return "", true
	}
	base = strings.TrimSuffix(strings.TrimPrefix(name, Prefix), ".jpg")
	if base == "" || !asciiAlnum(base) {
		return "", true
	}
	return base, true
}

func asciiAlnum(s string) bool {
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			continue
		}
		return false
	}
	return true
}
