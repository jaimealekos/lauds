package webstatic_test

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	"lauds/common/webstatic"
)

func writeFile(t *testing.T, root, rel, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("crear carpeta para %s: %v", rel, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("escribir %s: %v", rel, err)
	}
}

func serve(h http.Handler, method, target string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func shaHex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func newSite(t *testing.T, files map[string]string) (*webstatic.Site, string) {
	t.Helper()
	dir := t.TempDir()
	for rel, content := range files {
		writeFile(t, dir, rel, content)
	}
	site, err := webstatic.New(dir)
	if err != nil {
		t.Fatalf("New(%q): %v", dir, err)
	}
	return site, dir
}

func baseFiles() map[string]string {
	return map[string]string{
		"index.html":    "<h1>hola</h1>",
		"js/a.js":       "console.log('hola');\n",
		"css/b.css":     "body{color:red}\n",
		"fonts/c.woff2": "\x00\x01woff2",
		".oculto":       "secreto",
	}
}

func TestServeFileCacheAndGzip(t *testing.T) {
	files := baseFiles()
	site, _ := newSite(t, files)
	h := site.Handler()
	js := files["js/a.js"]

	resp := serve(h, http.MethodGet, "/js/a.js", nil)
	if resp.Code != http.StatusOK {
		t.Fatalf("GET /js/a.js = %d; quiero 200", resp.Code)
	}
	if got := resp.Header().Get("Content-Type"); got != "text/javascript; charset=utf-8" {
		t.Errorf("Content-Type = %q", got)
	}
	wantETag := `"` + shaHex(js)[:16] + `"`
	wantGzipETag := `"` + shaHex(js)[:16] + `-gzip"`
	if got := resp.Header().Get("ETag"); got != wantETag {
		t.Errorf("ETag = %q; quiero %q", got, wantETag)
	}
	if got := resp.Header().Get("Cache-Control"); got != "no-cache" {
		t.Errorf("Cache-Control = %q; quiero no-cache", got)
	}
	if got := resp.Header().Get("Vary"); got != "Accept-Encoding" {
		t.Errorf("Vary = %q; quiero Accept-Encoding", got)
	}
	if got := resp.Body.String(); got != js {
		t.Errorf("cuerpo = %q; quiero %q", got, js)
	}

	gz := serve(h, http.MethodGet, "/js/a.js", map[string]string{"Accept-Encoding": "gzip"})
	if gz.Code != http.StatusOK {
		t.Fatalf("GET gzip = %d; quiero 200", gz.Code)
	}
	if got := gz.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q; quiero gzip", got)
	}
	if got := gz.Header().Get("ETag"); got != wantGzipETag {
		t.Errorf("ETag gzip = %q; quiero %q", got, wantGzipETag)
	}
	if got := gz.Header().Get("Vary"); got != "Accept-Encoding" {
		t.Errorf("Vary gzip = %q; quiero Accept-Encoding", got)
	}
	zr, err := gzip.NewReader(bytes.NewReader(gz.Body.Bytes()))
	if err != nil {
		t.Fatalf("abrir gzip: %v", err)
	}
	plain, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("descomprimir: %v", err)
	}
	_ = zr.Close()
	if string(plain) != js {
		t.Errorf("gzip descomprimido = %q; quiero %q", plain, js)
	}

	notModified := serve(h, http.MethodGet, "/js/a.js", map[string]string{"If-None-Match": wantETag})
	if notModified.Code != http.StatusNotModified {
		t.Fatalf("If-None-Match = %d; quiero 304", notModified.Code)
	}
	if notModified.Body.Len() != 0 {
		t.Errorf("304 con cuerpo %d", notModified.Body.Len())
	}

	gzNotModified := serve(h, http.MethodGet, "/js/a.js", map[string]string{
		"Accept-Encoding": "gzip",
		"If-None-Match":   wantGzipETag,
	})
	if gzNotModified.Code != http.StatusNotModified {
		t.Fatalf("If-None-Match gzip = %d; quiero 304", gzNotModified.Code)
	}

	wrongVariant := serve(h, http.MethodGet, "/js/a.js", map[string]string{
		"Accept-Encoding": "gzip",
		"If-None-Match":   wantETag,
	})
	if wrongVariant.Code != http.StatusOK || wrongVariant.Header().Get("Content-Encoding") != "gzip" {
		t.Errorf("ETag sin -gzip con gzip = %d %q; quiero 200 gzip", wrongVariant.Code, wrongVariant.Header().Get("Content-Encoding"))
	}

	woff := serve(h, http.MethodGet, "/fonts/c.woff2", map[string]string{"Accept-Encoding": "gzip"})
	if woff.Code != http.StatusOK {
		t.Fatalf("GET woff2 = %d; quiero 200", woff.Code)
	}
	if got := woff.Header().Get("Content-Type"); got != "font/woff2" {
		t.Errorf("Content-Type woff2 = %q", got)
	}
	if got := woff.Header().Get("Content-Encoding"); got != "" {
		t.Errorf("woff2 con Content-Encoding = %q; no es de texto", got)
	}
	if got := woff.Header().Get("Vary"); got != "" {
		t.Errorf("Vary woff2 = %q; no es comprimible", got)
	}
	if got := woff.Body.String(); got != files["fonts/c.woff2"] {
		t.Errorf("woff2 = %q", got)
	}
}

func TestRoutesFallbackHiddenAndTraversal(t *testing.T) {
	files := baseFiles()
	site, _ := newSite(t, files)
	h := site.Handler()
	index := files["index.html"]

	for _, target := range []string{"/", "/index.html", "/biblioteca/x", "/biblioteca/plex:library:2"} {
		resp := serve(h, http.MethodGet, target, nil)
		if resp.Code != http.StatusOK {
			t.Errorf("GET %s = %d; quiero 200", target, resp.Code)
			continue
		}
		if resp.Body.String() != index {
			t.Errorf("GET %s devolvió %q; quiero index.html", target, resp.Body.String())
		}
	}

	if resp := serve(h, http.MethodGet, "/no.js", nil); resp.Code != http.StatusNotFound {
		t.Errorf("GET /no.js = %d; quiero 404", resp.Code)
	}
	if resp := serve(h, http.MethodGet, "/../etc/passwd", nil); resp.Code != http.StatusNotFound {
		t.Errorf("GET traversal = %d; quiero 404", resp.Code)
	}
	if resp := serve(h, http.MethodGet, "/.oculto", nil); resp.Code != http.StatusNotFound {
		t.Errorf("GET /.oculto = %d; quiero 404", resp.Code)
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.URL.Path = `/js\a.js`
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Errorf("GET con barra invertida = %d; quiero 404", rec.Code)
	}

	manifest := serve(h, http.MethodGet, "/web/manifest.json", nil)
	var doc struct {
		Version string            `json:"version"`
		Files   map[string]string `json:"files"`
	}
	if err := json.Unmarshal(manifest.Body.Bytes(), &doc); err != nil {
		t.Fatalf("manifiesto inválido: %v", err)
	}
	if _, ok := doc.Files[".oculto"]; ok {
		t.Errorf("el fichero oculto salió en el manifiesto")
	}
}

func TestManifestAndHashedFile(t *testing.T) {
	files := baseFiles()
	site, _ := newSite(t, files)
	h := site.Handler()

	resp := serve(h, http.MethodGet, "/web/manifest.json", nil)
	if resp.Code != http.StatusOK {
		t.Fatalf("GET manifest = %d; quiero 200", resp.Code)
	}
	if got := resp.Header().Get("Cache-Control"); got != "no-cache" {
		t.Errorf("Cache-Control manifiesto = %q", got)
	}
	var doc struct {
		Version string            `json:"version"`
		Files   map[string]string `json:"files"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &doc); err != nil {
		t.Fatalf("manifiesto inválido: %v", err)
	}
	wantFiles := map[string]string{
		"index.html":    shaHex(files["index.html"]),
		"js/a.js":       shaHex(files["js/a.js"]),
		"css/b.css":     shaHex(files["css/b.css"]),
		"fonts/c.woff2": shaHex(files["fonts/c.woff2"]),
	}
	if len(doc.Files) != len(wantFiles) {
		t.Fatalf("manifiesto con %d ficheros; quiero %d: %v", len(doc.Files), len(wantFiles), doc.Files)
	}
	for rel, want := range wantFiles {
		if got := doc.Files[rel]; got != want {
			t.Errorf("sha de %s = %q; quiero %q", rel, got, want)
		}
	}

	keys := make([]string, 0, len(wantFiles))
	for rel := range wantFiles {
		keys = append(keys, rel)
	}
	sort.Strings(keys)
	var lines strings.Builder
	for _, rel := range keys {
		lines.WriteString(rel)
		lines.WriteByte('\t')
		lines.WriteString(wantFiles[rel])
		lines.WriteByte('\n')
	}
	wantVersion := shaHex(lines.String())[:16]
	if doc.Version != wantVersion {
		t.Errorf("version = %q; quiero %q", doc.Version, wantVersion)
	}
	if got := resp.Header().Get("ETag"); got != `"`+wantVersion+`"` {
		t.Errorf("ETag manifiesto = %q", got)
	}
	if n := serve(h, http.MethodGet, "/web/manifest.json", map[string]string{"If-None-Match": `"` + wantVersion + `"`}); n.Code != http.StatusNotModified {
		t.Errorf("manifiesto If-None-Match = %d; quiero 304", n.Code)
	}

	jsHash := wantFiles["js/a.js"]
	byHash := serve(h, http.MethodGet, "/web/file/"+jsHash, nil)
	if byHash.Code != http.StatusOK {
		t.Fatalf("GET /web/file/hash = %d; quiero 200", byHash.Code)
	}
	if got := byHash.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Errorf("Cache-Control fichero = %q", got)
	}
	if got := byHash.Header().Get("Content-Type"); got != "text/javascript; charset=utf-8" {
		t.Errorf("Content-Type fichero = %q", got)
	}
	if got := byHash.Body.String(); got != files["js/a.js"] {
		t.Errorf("cuerpo por hash = %q", got)
	}

	byHashGz := serve(h, http.MethodGet, "/web/file/"+jsHash, map[string]string{"Accept-Encoding": "gzip"})
	if got := byHashGz.Header().Get("Content-Encoding"); got != "gzip" {
		t.Errorf("Content-Encoding por hash = %q; quiero gzip", got)
	}
	if resp := serve(h, http.MethodGet, "/web/file/"+strings.Repeat("0", 64), nil); resp.Code != http.StatusNotFound {
		t.Errorf("hash desconocido = %d; quiero 404", resp.Code)
	}
}

func TestReloadChangesVersionAtomically(t *testing.T) {
	files := baseFiles()
	site, dir := newSite(t, files)
	h := site.Handler()

	version := func() string {
		resp := serve(h, http.MethodGet, "/web/manifest.json", nil)
		if resp.Code != http.StatusOK {
			t.Fatalf("GET manifest = %d", resp.Code)
		}
		var doc struct {
			Version string `json:"version"`
		}
		if err := json.Unmarshal(resp.Body.Bytes(), &doc); err != nil {
			t.Fatalf("manifiesto inválido: %v", err)
		}
		return doc.Version
	}

	v1 := version()
	if err := site.Reload(); err != nil {
		t.Fatalf("Reload sin cambios: %v", err)
	}
	if v2 := version(); v2 != v1 {
		t.Errorf("Reload sin cambios cambió version: %q -> %q", v1, v2)
	}

	writeFile(t, dir, "js/a.js", "console.log('adios');\n")
	if err := site.Reload(); err != nil {
		t.Fatalf("Reload con cambio: %v", err)
	}
	if v3 := version(); v3 == v1 {
		t.Errorf("cambiar un fichero no cambió version: %q", v3)
	}
	if got := serve(h, http.MethodGet, "/js/a.js", nil).Body.String(); got != "console.log('adios');\n" {
		t.Errorf("tras Reload /js/a.js = %q", got)
	}
}

func TestReloadFailureKeepsOldContent(t *testing.T) {
	files := baseFiles()
	site, dir := newSite(t, files)
	h := site.Handler()
	if err := os.RemoveAll(dir); err != nil {
		t.Fatalf("borrar carpeta: %v", err)
	}
	err := site.Reload()
	if err == nil {
		t.Fatal("Reload sobre carpeta borrada no dio error")
	}
	if !strings.Contains(err.Error(), dir) {
		t.Errorf("error sin la ruta %q: %v", dir, err)
	}
	resp := serve(h, http.MethodGet, "/", nil)
	if resp.Code != http.StatusOK || resp.Body.String() != files["index.html"] {
		t.Errorf("tras Reload fallido: %d %q", resp.Code, resp.Body.String())
	}
}

func TestNewErrors(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no-existe")
	if _, err := webstatic.New(missing); err == nil {
		t.Error("New sobre carpeta inexistente no dio error")
	} else if !strings.Contains(err.Error(), missing) {
		t.Errorf("error sin la ruta %q: %v", missing, err)
	}

	noIndex := t.TempDir()
	writeFile(t, noIndex, "js/a.js", "x")
	if _, err := webstatic.New(noIndex); err == nil {
		t.Error("New sin index.html no dio error")
	} else if !strings.Contains(err.Error(), noIndex) {
		t.Errorf("error sin la ruta %q: %v", noIndex, err)
	}

	big := t.TempDir()
	writeFile(t, big, "index.html", "x")
	writeFile(t, big, "descargas/bibliotecario.exe", "")
	exe := filepath.Join(big, "descargas", "bibliotecario.exe")
	f, err := os.OpenFile(exe, os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatalf("abrir exe: %v", err)
	}
	if err := f.Truncate(64*1024*1024 + 1); err != nil {
		t.Fatalf("truncar exe: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("cerrar exe: %v", err)
	}
	total := int64(1 + 64*1024*1024 + 1)
	if _, err := webstatic.New(big); err == nil {
		t.Error("New con carpeta de más de 64 MiB no dio error")
	} else {
		if !strings.Contains(err.Error(), big) {
			t.Errorf("error sin la ruta %q: %v", big, err)
		}
		if !strings.Contains(err.Error(), fmt.Sprintf("%d", total)) {
			t.Errorf("error sin cuánto ocupa (%d): %v", total, err)
		}
	}
}

func TestMethodNotAllowed(t *testing.T) {
	site, _ := newSite(t, baseFiles())
	h := site.Handler()
	for _, target := range []string{"/", "/js/a.js", "/web/manifest.json"} {
		if resp := serve(h, http.MethodPost, target, nil); resp.Code != http.StatusMethodNotAllowed {
			t.Errorf("POST %s = %d; quiero 405", target, resp.Code)
		}
	}
}

func TestExcludedDownloadExecutable(t *testing.T) {
	files := baseFiles()
	files["descargas/bibliotecario.exe"] = "MZejecutable"
	site, _ := newSite(t, files)
	h := site.Handler()

	resp := serve(h, http.MethodGet, "/web/manifest.json", nil)
	var doc struct {
		Files map[string]string `json:"files"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &doc); err != nil {
		t.Fatalf("manifiesto inválido: %v", err)
	}
	if _, ok := doc.Files["descargas/bibliotecario.exe"]; ok {
		t.Error("descargas/ no debe entrar en el manifiesto")
	}
	exe := serve(h, http.MethodGet, "/descargas/bibliotecario.exe", nil)
	if exe.Code != http.StatusOK || exe.Body.String() != "MZejecutable" {
		t.Errorf("GET exe = %d %q", exe.Code, exe.Body.String())
	}
}

func TestReloadWithoutIndexKeepsOldContent(t *testing.T) {
	files := baseFiles()
	site, dir := newSite(t, files)
	h := site.Handler()
	if err := os.Remove(filepath.Join(dir, "index.html")); err != nil {
		t.Fatalf("borrar index.html: %v", err)
	}
	if err := site.Reload(); err == nil {
		t.Fatal("Reload sin index.html no dio error")
	} else if !strings.Contains(err.Error(), dir) || !strings.Contains(err.Error(), "index.html") {
		t.Errorf("error sin ruta o index.html: %v", err)
	}
	resp := serve(h, http.MethodGet, "/", nil)
	if resp.Code != http.StatusOK || resp.Body.String() != files["index.html"] {
		t.Errorf("tras Reload sin index.html: %d %q", resp.Code, resp.Body.String())
	}
}

func TestHeadRequests(t *testing.T) {
	files := baseFiles()
	site, _ := newSite(t, files)
	h := site.Handler()
	js := files["js/a.js"]
	wantETag := `"` + shaHex(js)[:16] + `"`
	wantGzipETag := `"` + shaHex(js)[:16] + `-gzip"`

	head := serve(h, http.MethodHead, "/js/a.js", nil)
	if head.Code != http.StatusOK || head.Body.Len() != 0 {
		t.Fatalf("HEAD /js/a.js = %d con %d bytes", head.Code, head.Body.Len())
	}
	if got := head.Header().Get("Content-Type"); got != "text/javascript; charset=utf-8" {
		t.Errorf("HEAD Content-Type = %q", got)
	}
	if got := head.Header().Get("ETag"); got != wantETag {
		t.Errorf("HEAD ETag = %q; quiero %q", got, wantETag)
	}
	if got := head.Header().Get("Cache-Control"); got != "no-cache" {
		t.Errorf("HEAD Cache-Control = %q", got)
	}
	if got := head.Header().Get("Vary"); got != "Accept-Encoding" {
		t.Errorf("HEAD Vary = %q", got)
	}
	if got := head.Header().Get("Content-Length"); got != fmt.Sprintf("%d", len(js)) {
		t.Errorf("HEAD Content-Length = %q; quiero %d", got, len(js))
	}

	gzHead := serve(h, http.MethodHead, "/js/a.js", map[string]string{"Accept-Encoding": "gzip"})
	gzGet := serve(h, http.MethodGet, "/js/a.js", map[string]string{"Accept-Encoding": "gzip"})
	if gzHead.Code != http.StatusOK || gzHead.Body.Len() != 0 {
		t.Fatalf("HEAD gzip = %d con %d bytes", gzHead.Code, gzHead.Body.Len())
	}
	if got := gzHead.Header().Get("ETag"); got != wantGzipETag {
		t.Errorf("HEAD gzip ETag = %q; quiero %q", got, wantGzipETag)
	}
	if got := gzHead.Header().Get("Content-Encoding"); got != "gzip" {
		t.Errorf("HEAD gzip Content-Encoding = %q", got)
	}
	if got := gzHead.Header().Get("Content-Length"); got != fmt.Sprintf("%d", gzGet.Body.Len()) {
		t.Errorf("HEAD gzip Content-Length = %q; quiero %d", got, gzGet.Body.Len())
	}

	manifest := serve(h, http.MethodHead, "/web/manifest.json", nil)
	if manifest.Code != http.StatusOK || manifest.Body.Len() != 0 {
		t.Errorf("HEAD manifest = %d con %d bytes", manifest.Code, manifest.Body.Len())
	}
	if manifest.Header().Get("ETag") == "" || manifest.Header().Get("Cache-Control") != "no-cache" {
		t.Errorf("HEAD manifest sin ETag o Cache-Control: %v", manifest.Header())
	}

	hashed := serve(h, http.MethodHead, "/web/file/"+shaHex(js), nil)
	if hashed.Code != http.StatusOK || hashed.Body.Len() != 0 {
		t.Errorf("HEAD por hash = %d con %d bytes", hashed.Code, hashed.Body.Len())
	}
	if hashed.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Errorf("HEAD por hash Cache-Control = %q", hashed.Header().Get("Cache-Control"))
	}
}

func TestDuplicateHashKeepsDeterministicContentType(t *testing.T) {
	// Dos rutas con el mismo contenido y distinto Content-Type: cada ruta usa
	// el suyo y /web/file/{sha} conserva el primero por ruta ordenada.
	files := map[string]string{
		"index.html": "<h1>x</h1>",
		"a.js":       "compartido",
		"b.css":      "compartido",
	}
	site, _ := newSite(t, files)
	h := site.Handler()
	if got := serve(h, http.MethodGet, "/a.js", nil).Header().Get("Content-Type"); got != "text/javascript; charset=utf-8" {
		t.Errorf("/a.js Content-Type = %q", got)
	}
	if got := serve(h, http.MethodGet, "/b.css", nil).Header().Get("Content-Type"); !strings.HasPrefix(got, "text/css") {
		t.Errorf("/b.css Content-Type = %q; quiero text/css", got)
	}
	byHash := serve(h, http.MethodGet, "/web/file/"+shaHex("compartido"), nil)
	if byHash.Code != http.StatusOK {
		t.Fatalf("/web/file/hash = %d", byHash.Code)
	}
	if got := byHash.Header().Get("Content-Type"); got != "text/javascript; charset=utf-8" {
		t.Errorf("Content-Type por hash = %q; quiero el de a.js", got)
	}
	if got := byHash.Body.String(); got != "compartido" {
		t.Errorf("cuerpo por hash = %q", got)
	}
}

func TestHandlerConcurrentWithReload(t *testing.T) {
	files := baseFiles()
	site, _ := newSite(t, files)
	h := site.Handler()
	js := files["js/a.js"]
	errs := make(chan error, 16)
	var wg sync.WaitGroup

	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 40; j++ {
				resp := serve(h, http.MethodGet, "/js/a.js", nil)
				if resp.Code != http.StatusOK || resp.Body.String() != js {
					errs <- fmt.Errorf("GET concurrente = %d %q", resp.Code, resp.Body.String())
					return
				}
				manifest := serve(h, http.MethodGet, "/web/manifest.json", nil)
				if manifest.Code != http.StatusOK {
					errs <- fmt.Errorf("manifest concurrente = %d", manifest.Code)
					return
				}
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for j := 0; j < 40; j++ {
			if err := site.Reload(); err != nil {
				errs <- fmt.Errorf("Reload concurrente: %w", err)
				return
			}
		}
	}()
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

func TestSubfoldersAndSpaCollision(t *testing.T) {
	files := baseFiles()
	files["modulo/index.html"] = "<h1>modulo</h1>"
	files["modulo/js/entrada.js"] = "console.log('modulo');\n"
	files["biblioteca/modulo.js"] = "export default {};\n"
	files["biblioteca/js/publico.js"] = "export const x = 1;\n"
	site, _ := newSite(t, files)
	h := site.Handler()

	for _, target := range []string{"/modulo/", "/modulo"} {
		resp := serve(h, http.MethodGet, target, nil)
		if resp.Code != http.StatusOK || resp.Body.String() != files["modulo/index.html"] {
			t.Errorf("GET %s = %d %q; quiero el index de la subcarpeta", target, resp.Code, resp.Body.String())
		}
	}
	js := serve(h, http.MethodGet, "/modulo/js/entrada.js", nil)
	if js.Code != http.StatusOK || js.Body.String() != files["modulo/js/entrada.js"] {
		t.Errorf("GET /modulo/js/entrada.js = %d %q", js.Code, js.Body.String())
	}
	if got := js.Header().Get("Content-Type"); got != "text/javascript; charset=utf-8" {
		t.Errorf("Content-Type subcarpeta = %q", got)
	}
	publico := serve(h, http.MethodGet, "/biblioteca/js/publico.js", nil)
	if publico.Code != http.StatusOK || publico.Body.String() != files["biblioteca/js/publico.js"] {
		t.Errorf("GET /biblioteca/js/publico.js = %d %q", publico.Code, publico.Body.String())
	}
	// Una ruta de la SPA que coincide con el nombre de una carpeta de módulo cae en el index raíz.
	for _, target := range []string{"/biblioteca/3", "/biblioteca/", "/biblioteca"} {
		resp := serve(h, http.MethodGet, target, nil)
		if resp.Code != http.StatusOK || resp.Body.String() != files["index.html"] {
			t.Errorf("GET %s = %d %q; quiero index.html de la SPA", target, resp.Code, resp.Body.String())
		}
	}
	manifest := serve(h, http.MethodGet, "/web/manifest.json", nil)
	var doc struct {
		Files map[string]string `json:"files"`
	}
	if err := json.Unmarshal(manifest.Body.Bytes(), &doc); err != nil {
		t.Fatalf("manifiesto inválido: %v", err)
	}
	if _, ok := doc.Files["modulo/index.html"]; !ok {
		t.Error("falta modulo/index.html en el manifiesto")
	}
	if _, ok := doc.Files["biblioteca/modulo.js"]; !ok {
		t.Error("falta biblioteca/modulo.js en el manifiesto")
	}
}
