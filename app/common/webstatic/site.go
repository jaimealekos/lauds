// Sirve desde memoria la carpeta de la web con ETag por contenido y gzip,
// y publica el manifiesto de sus ficheros para el espejo del .exe.
package webstatic

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
)

const maxTotalBytes = 64 << 20

// Site mantiene una copia en memoria de la carpeta web.
type Site struct {
	dir   string
	state atomic.Pointer[siteState]
}

type siteState struct {
	files    map[string]*asset
	byHash   map[string]*asset
	manifest []byte
	version  string
}

type asset struct {
	body        []byte
	gzipped     []byte
	sha         string
	contentType string
}

type manifestDoc struct {
	Version string            `json:"version"`
	Files   map[string]string `json:"files"`
}

type fileEntry struct {
	rel  string
	full string
}

// New lee la carpeta entera a memoria y falla si no existe, no tiene
// index.html o supera el límite total.
func New(dir string) (*Site, error) {
	st, err := load(dir)
	if err != nil {
		return nil, err
	}
	s := &Site{dir: dir}
	s.state.Store(st)
	return s, nil
}

// Reload vuelve a leer la carpeta y sustituye el contenido de golpe. Si falla,
// se sigue sirviendo el contenido anterior.
func (s *Site) Reload() error {
	st, err := load(s.dir)
	if err != nil {
		return err
	}
	s.state.Store(st)
	return nil
}

// Handler devuelve el servidor HTTP de la web y del manifiesto.
func (s *Site) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "método no permitido", http.StatusMethodNotAllowed)
			return
		}
		p := r.URL.Path
		if strings.Contains(p, "..") || strings.Contains(p, "\\") {
			http.Error(w, "no encontrado", http.StatusNotFound)
			return
		}
		st := s.state.Load()
		switch {
		case p == "/web/manifest.json":
			serveManifest(w, r, st)
		case strings.HasPrefix(p, "/web/file/"):
			hash := strings.TrimPrefix(p, "/web/file/")
			if a, ok := st.byHash[hash]; ok {
				serveAsset(w, r, a, "public, max-age=31536000, immutable", "")
			} else {
				http.Error(w, "no encontrado", http.StatusNotFound)
			}
		default:
			servePath(w, r, st)
		}
	})
}

func load(dir string) (*siteState, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("webstatic: no se puede leer la carpeta %s: %w", dir, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("webstatic: %s no es una carpeta", dir)
	}

	var entries []fileEntry
	var total int64
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return fmt.Errorf("webstatic: error al leer %s: %w", p, walkErr)
		}
		if p == dir {
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, ".") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return fmt.Errorf("webstatic: error al calcular la ruta de %s: %w", p, err)
		}
		fi, err := d.Info()
		if err != nil {
			return fmt.Errorf("webstatic: error al leer %s: %w", p, err)
		}
		total += fi.Size()
		entries = append(entries, fileEntry{rel: filepath.ToSlash(rel), full: p})
		return nil
	})
	if err != nil {
		return nil, err
	}
	if total > maxTotalBytes {
		return nil, fmt.Errorf("webstatic: la carpeta %s ocupa %d bytes y supera el límite de %d", dir, total, maxTotalBytes)
	}

	sort.Slice(entries, func(i, j int) bool { return entries[i].rel < entries[j].rel })

	files := make(map[string]*asset, len(entries))
	byHash := make(map[string]*asset, len(entries))
	for _, e := range entries {
		data, err := os.ReadFile(e.full)
		if err != nil {
			return nil, fmt.Errorf("webstatic: error al leer %s: %w", e.full, err)
		}
		sum := sha256.Sum256(data)
		sha := hex.EncodeToString(sum[:])
		a := &asset{
			body:        data,
			sha:         sha,
			contentType: contentType(e.rel),
		}
		if isText(e.rel) {
			gz, err := gzipBytes(data)
			if err != nil {
				return nil, fmt.Errorf("webstatic: error al comprimir %s: %w", e.full, err)
			}
			a.gzipped = gz
		}
		files[e.rel] = a
		// Si dos ficheros comparten contenido pero cambian de Content-Type,
		// se conserva el primero por ruta para que /web/file/{sha} sea
		// determinista; cada ruta mantiene su propio Content-Type.
		if _, exists := byHash[sha]; !exists {
			byHash[sha] = a
		}
	}
	if _, ok := files["index.html"]; !ok {
		return nil, fmt.Errorf("webstatic: la carpeta %s no tiene index.html", dir)
	}

	manifestFiles := make(map[string]string, len(files))
	keys := make([]string, 0, len(files))
	for rel, a := range files {
		if strings.HasPrefix(rel, "descargas/") {
			continue
		}
		manifestFiles[rel] = a.sha
		keys = append(keys, rel)
	}
	sort.Strings(keys)
	var lines bytes.Buffer
	for _, rel := range keys {
		lines.WriteString(rel)
		lines.WriteByte('\t')
		lines.WriteString(manifestFiles[rel])
		lines.WriteByte('\n')
	}
	sum := sha256.Sum256(lines.Bytes())
	version := hex.EncodeToString(sum[:])[:16]
	manifest, err := json.Marshal(manifestDoc{Version: version, Files: manifestFiles})
	if err != nil {
		return nil, fmt.Errorf("webstatic: error al crear el manifiesto: %w", err)
	}
	return &siteState{
		files:    files,
		byHash:   byHash,
		manifest: manifest,
		version:  version,
	}, nil
}

func serveManifest(w http.ResponseWriter, r *http.Request, st *siteState) {
	etag := `"` + st.version + `"`
	h := w.Header()
	h.Set("Cache-Control", "no-cache")
	h.Set("ETag", etag)
	h.Set("Content-Type", "application/json; charset=utf-8")
	if matchesIfNoneMatch(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	h.Set("Content-Length", strconv.Itoa(len(st.manifest)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(st.manifest)
	}
}

func servePath(w http.ResponseWriter, r *http.Request, st *siteState) {
	p := r.URL.Path
	rel := strings.TrimPrefix(p, "/")
	if p == "/" || rel == "" {
		rel = "index.html"
	}
	if a, ok := st.files[rel]; ok {
		serveAsset(w, r, a, "no-cache", a.sha[:16])
		return
	}
	// Las subcarpetas con index.html (las webs de cada módulo) se sirven como
	// una carpeta normal; si no tienen index, la ruta sigue siendo de la SPA.
	if path.Ext(rel) == "" {
		indexRel := strings.TrimSuffix(rel, "/") + "/index.html"
		if a, ok := st.files[indexRel]; ok {
			serveAsset(w, r, a, "no-cache", a.sha[:16])
			return
		}
	}
	if path.Ext(rel) == "" {
		index := st.files["index.html"]
		serveAsset(w, r, index, "no-cache", index.sha[:16])
		return
	}
	http.Error(w, "no encontrado", http.StatusNotFound)
}

func serveAsset(w http.ResponseWriter, r *http.Request, a *asset, cacheControl, etagBase string) {
	useGzip := a.gzipped != nil && acceptsGzip(r.Header.Get("Accept-Encoding"))
	h := w.Header()
	h.Set("Content-Type", a.contentType)
	h.Set("Cache-Control", cacheControl)
	if a.gzipped != nil {
		h.Set("Vary", "Accept-Encoding")
	}
	if etagBase != "" {
		etag := `"` + etagBase + `"`
		if useGzip {
			etag = `"` + etagBase + `-gzip"`
		}
		h.Set("ETag", etag)
		if matchesIfNoneMatch(r.Header.Get("If-None-Match"), etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	body := a.body
	if useGzip {
		body = a.gzipped
		h.Set("Content-Encoding", "gzip")
	}
	h.Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(body)
	}
}

func matchesIfNoneMatch(header, etag string) bool {
	if header == "" {
		return false
	}
	for _, part := range strings.Split(header, ",") {
		token := strings.TrimSpace(part)
		if token == "*" {
			return true
		}
		token = strings.TrimPrefix(token, "W/")
		if token == etag {
			return true
		}
	}
	return false
}

func acceptsGzip(header string) bool {
	if header == "" {
		return false
	}
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		token := part
		q := 1.0
		if i := strings.IndexByte(part, ';'); i >= 0 {
			token = strings.TrimSpace(part[:i])
			for _, param := range strings.Split(part[i+1:], ";") {
				param = strings.TrimSpace(param)
				if strings.HasPrefix(strings.ToLower(param), "q=") {
					if v, err := strconv.ParseFloat(strings.TrimSpace(param[2:]), 64); err == nil {
						q = v
					}
				}
			}
		}
		if strings.EqualFold(token, "gzip") && q > 0 {
			return true
		}
	}
	return false
}

func contentType(rel string) string {
	ext := strings.ToLower(path.Ext(rel))
	switch ext {
	case ".js":
		return "text/javascript; charset=utf-8"
	case ".woff2":
		return "font/woff2"
	case ".webmanifest":
		return "application/manifest+json"
	}
	if ct := mime.TypeByExtension(ext); ct != "" {
		return ct
	}
	return "application/octet-stream"
}

func isText(rel string) bool {
	switch strings.ToLower(path.Ext(rel)) {
	case ".html", ".css", ".js", ".json", ".svg", ".webmanifest", ".txt":
		return true
	}
	return false
}

func gzipBytes(data []byte) ([]byte, error) {
	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := zw.Write(data); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
