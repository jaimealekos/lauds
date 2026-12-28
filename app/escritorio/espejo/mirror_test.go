package espejo

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestPrimerArranque(t *testing.T) {
	f := newFakeNAS(t)
	key := "00000000000000000001"
	top := f.addChunk(makePackage("top", "plex:library:1", []string{"id", "img"}, [][]any{{"m1", key}}))
	f.setCatalog("v1", []fakeLibrary{{
		ID: "plex:library:1", Name: "PELIS", Kind: "movie",
		Top: []chunkRef{{Hash: top, Rows: 1}},
	}}, []int{240, 480})
	f.setWeb("w1", map[string][]byte{
		"index.html": []byte("<html>web v1</html>"),
		"app.js":     []byte("console.log(1)"),
	})
	hold := make(chan struct{})
	f.holdChunk(top, hold)

	dataDir := t.TempDir()
	mir, err := New(Options{NASURL: f.URL(), DataDir: dataDir, Listen: "127.0.0.1:0", Logger: testLogger()})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	start := time.Now()
	addr, err := mir.Start(context.Background())
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = mir.Close() })
	if elapsed >= 100*time.Millisecond {
		t.Fatalf("Start tardó %v (debe ser <100ms)", elapsed)
	}

	status, _, body := httpGet(t, addr+"/")
	if status != http.StatusOK {
		t.Fatalf("GET / inicial: HTTP %d", status)
	}
	if !strings.Contains(string(body), "Preparando lauds…") {
		t.Fatalf("GET / inicial no es la página de arranque: %q", string(body))
	}

	sse := openSSE(t, addr+"/api/local/events")
	waitFor(t, 2*time.Second, "petición del primer paquete", func() bool {
		return f.chunkCount(top) >= 1
	})
	close(hold)

	sse.waitSeen(t, map[string]string{"version": "v1", "web": "w1"}, 2*time.Second)

	status, _, body = httpGet(t, addr+"/")
	if status != http.StatusOK || !strings.Contains(string(body), "web v1") {
		t.Fatalf("GET / tras sincronizar: HTTP %d, cuerpo %q", status, string(body))
	}
	status, _, body = httpGet(t, addr+"/biblioteca/plex:library:1")
	if status != http.StatusOK || !strings.Contains(string(body), "web v1") {
		t.Fatalf("ruta sin extensión debe servir index.html: HTTP %d %q", status, string(body))
	}
	status, _, body = httpGet(t, addr+"/app.js")
	if status != http.StatusOK || string(body) != "console.log(1)" {
		t.Fatalf("app.js: HTTP %d %q", status, string(body))
	}
	raw, err := os.ReadFile(filepath.Join(dataDir, "actual.json"))
	if err != nil {
		t.Fatalf("leyendo actual.json: %v", err)
	}
	var rec actualRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		t.Fatalf("actual.json no es JSON: %v", err)
	}
	var cat catalogManifest
	if err := json.Unmarshal(rec.Catalog, &cat); err != nil || cat.Version != "v1" {
		t.Fatalf("actual.json no tiene v1: %v %+v", err, cat)
	}
}

func TestRutasLocalesHeredadasSiguenFuncionando(t *testing.T) {
	f := newFakeNAS(t)
	key := "00000000000000000001"
	top := f.addChunk(makePackage("top", "plex:library:1", []string{"id", "img"}, [][]any{{"m1", key}}))
	f.setCatalog("v1", []fakeLibrary{{
		ID: "plex:library:1", Name: "PELIS", Kind: "movie",
		Top: []chunkRef{{Hash: top, Rows: 1}},
	}}, []int{240, 480})
	f.setWeb("w1", map[string][]byte{"index.html": []byte("<html>web</html>")})

	_, addr := startMirror(t, Options{NASURL: f.URL(), DataDir: t.TempDir(), Listen: "127.0.0.1:0", Poll: 100 * time.Millisecond, Logger: testLogger()})
	waitLocalVersion(t, addr, "v1", 2*time.Second)

	if status, _, _ := httpGet(t, addr+"/api/sync/manifest"); status != http.StatusOK {
		t.Fatalf("manifiesto en ruta heredada: HTTP %d", status)
	}
	if status, _, _ := httpGet(t, addr+"/api/sync/chunk/"+top); status != http.StatusOK {
		t.Fatalf("paquete en ruta heredada: HTTP %d", status)
	}
	if status, _, body := httpGet(t, addr+"/img/240/"+key+".jpg"); status != http.StatusOK || string(body) != "JPEG:"+key {
		t.Fatalf("miniatura en ruta heredada: HTTP %d %q", status, string(body))
	}
	sse := openSSE(t, addr+"/api/sync/events")
	sse.waitEvent(t, "version", "v1", 2*time.Second)
}

func TestSegundoArranqueSinNAS(t *testing.T) {
	f := newFakeNAS(t)
	keyA := "0000000000000000000a"
	keyB := "0000000000000000000b"
	f.markImageMissing(keyB)
	top := f.addChunk(makePackage("top", "plex:library:1", []string{"id", "img"}, [][]any{
		{"m1", keyA}, {"m2", keyB},
	}))
	f.setCatalog("v1", []fakeLibrary{{
		ID: "plex:library:1", Name: "PELIS", Kind: "movie",
		Top: []chunkRef{{Hash: top, Rows: 2}},
	}}, []int{240, 480})
	f.setWeb("w1", map[string][]byte{"index.html": []byte("<html>web en caché</html>")})

	dataDir := t.TempDir()
	m1, err := New(Options{NASURL: f.URL(), DataDir: dataDir, Listen: "127.0.0.1:0", Poll: 100 * time.Millisecond, Logger: testLogger()})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	addr1, err := m1.Start(context.Background())
	if err != nil {
		t.Fatalf("Start 1: %v", err)
	}
	waitLocalVersion(t, addr1, "v1", 2*time.Second)
	status, _, body := httpGet(t, addr1+"/api/biblioteca/img/240/"+keyA+".jpg")
	if status != http.StatusOK || string(body) != "JPEG:"+keyA {
		t.Fatalf("miniatura en caliente: HTTP %d %q", status, string(body))
	}
	waitFor(t, 2*time.Second, "miniatura en disco", func() bool {
		_, err := os.Stat(filepath.Join(dataDir, "img", "240", keyA[:2], keyA+".jpg"))
		return err == nil
	})
	if err := m1.Close(); err != nil {
		t.Fatalf("Close 1: %v", err)
	}
	f.close()

	m2, err := New(Options{NASURL: f.URL(), DataDir: dataDir, Listen: "127.0.0.1:0", Poll: 50 * time.Millisecond, Logger: testLogger()})
	if err != nil {
		t.Fatalf("New 2: %v", err)
	}
	addr2, err := m2.Start(context.Background())
	if err != nil {
		t.Fatalf("Start 2: %v", err)
	}
	t.Cleanup(func() { _ = m2.Close() })

	waitFor(t, 2*time.Second, "estado sin_conexion", func() bool {
		return localStatus(t, addr2).NAS == "sin_conexion"
	})
	status, _, body = httpGet(t, addr2+"/")
	if status != http.StatusOK || !strings.Contains(string(body), "web en caché") {
		t.Fatalf("web desde disco: HTTP %d %q", status, string(body))
	}
	version, status := localManifest(t, addr2)
	if status != http.StatusOK || version != "v1" {
		t.Fatalf("manifiesto desde disco: HTTP %d versión %q", status, version)
	}
	status, headers, body := httpGet(t, addr2+"/api/biblioteca/sync/chunk/"+top)
	if status != http.StatusOK {
		t.Fatalf("paquete desde disco: HTTP %d", status)
	}
	if !strings.Contains(headers.Get("Cache-Control"), "immutable") {
		t.Fatalf("paquete sin immutable: %q", headers.Get("Cache-Control"))
	}
	var pkg map[string]any
	if err := json.Unmarshal(body, &pkg); err != nil {
		t.Fatalf("paquete desde disco no es JSON: %v", err)
	}
	status, _, body = httpGet(t, addr2+"/api/biblioteca/img/240/"+keyA+".jpg")
	if status != http.StatusOK || string(body) != "JPEG:"+keyA {
		t.Fatalf("miniatura en disco: HTTP %d %q", status, string(body))
	}
	start := time.Now()
	status, headers, _ = httpGet(t, addr2+"/api/biblioteca/img/240/"+keyB+".jpg")
	if status != http.StatusNotFound {
		t.Fatalf("miniatura ausente debe dar 404: HTTP %d", status)
	}
	if time.Since(start) >= 9*time.Second {
		t.Fatalf("404 de miniatura tardó %v", time.Since(start))
	}
	if headers.Get("Cache-Control") != "no-store" {
		t.Fatalf("404 de miniatura sin no-store: %q", headers.Get("Cache-Control"))
	}
	st := localStatus(t, addr2)
	if st.Version != "v1" || st.Web != "w1" {
		t.Fatalf("estado sin versiones de disco: %+v", st)
	}
}

func TestVersionNuevaSoloBajaCambiado(t *testing.T) {
	f := newFakeNAS(t)
	chunkA1 := f.addChunk(makePackage("top", "plex:library:1", []string{"id"}, [][]any{{"a1"}}))
	chunkB := f.addChunk(makePackage("top", "plex:library:1", []string{"id"}, [][]any{{"b"}}))
	f.setCatalog("v1", []fakeLibrary{{
		ID: "plex:library:1", Name: "PELIS", Kind: "movie",
		Top: []chunkRef{{Hash: chunkA1, Rows: 1}, {Hash: chunkB, Rows: 1}},
	}}, []int{240, 480})
	webHashes := f.setWeb("w1", map[string][]byte{"index.html": []byte("<html>web</html>")})

	_, addr := startMirror(t, Options{NASURL: f.URL(), DataDir: t.TempDir(), Listen: "127.0.0.1:0", Poll: 5 * time.Second, Logger: testLogger()})
	waitLocalVersion(t, addr, "v1", 2*time.Second)
	waitFor(t, 2*time.Second, "SSE del NAS conectado", func() bool { return f.sseSubCount() >= 1 })

	sse := openSSE(t, addr+"/api/local/events")
	chunkA2 := f.addChunk(makePackage("top", "plex:library:1", []string{"id"}, [][]any{{"a2"}}))
	f.setCatalog("v2", []fakeLibrary{{
		ID: "plex:library:1", Name: "PELIS", Kind: "movie",
		Top: []chunkRef{{Hash: chunkA2, Rows: 1}, {Hash: chunkB, Rows: 1}},
	}}, []int{240, 480})

	beforeA1 := f.chunkCount(chunkA1)
	beforeB := f.chunkCount(chunkB)
	beforeWeb := f.webCount(webHashes["index.html"])
	beforeA2 := f.chunkCount(chunkA2)

	pushed := time.Now()
	f.pushVersion("v2")
	sse.waitEvent(t, "version", "v2", time.Second)
	if time.Since(pushed) >= time.Second {
		t.Fatalf("evento version local tardó %v desde el aviso del NAS", time.Since(pushed))
	}
	if f.chunkCount(chunkA2) != beforeA2+1 {
		t.Fatalf("paquete nuevo pedido %d veces (esperado 1)", f.chunkCount(chunkA2)-beforeA2)
	}
	if f.chunkCount(chunkA1) != beforeA1 {
		t.Fatalf("paquete viejo rehecho: %d → %d", beforeA1, f.chunkCount(chunkA1))
	}
	if f.chunkCount(chunkB) != beforeB {
		t.Fatalf("paquete sin cambios rehecho: %d → %d", beforeB, f.chunkCount(chunkB))
	}
	if f.webCount(webHashes["index.html"]) != beforeWeb {
		t.Fatalf("fichero web sin cambios rehecho")
	}
	version, status := localManifest(t, addr)
	if status != http.StatusOK || version != "v2" {
		t.Fatalf("manifiesto local tras v2: HTTP %d versión %q", status, version)
	}
}

func TestManifiestoAnteriorDuranteBajada(t *testing.T) {
	f := newFakeNAS(t)
	chunkA1 := f.addChunk(makePackage("top", "plex:library:1", []string{"id"}, [][]any{{"a1"}}))
	f.setCatalog("v1", []fakeLibrary{{
		ID: "plex:library:1", Name: "PELIS", Kind: "movie",
		Top: []chunkRef{{Hash: chunkA1, Rows: 1}},
	}}, []int{240, 480})
	f.setWeb("w1", map[string][]byte{"index.html": []byte("<html>web</html>")})

	_, addr := startMirror(t, Options{NASURL: f.URL(), DataDir: t.TempDir(), Listen: "127.0.0.1:0", Poll: 5 * time.Second, Logger: testLogger()})
	waitLocalVersion(t, addr, "v1", 2*time.Second)
	waitFor(t, 2*time.Second, "SSE del NAS conectado", func() bool { return f.sseSubCount() >= 1 })

	chunkA2 := f.addChunk(makePackage("top", "plex:library:1", []string{"id"}, [][]any{{"a2"}}))
	hold := make(chan struct{})
	f.holdChunk(chunkA2, hold)
	f.setCatalog("v2", []fakeLibrary{{
		ID: "plex:library:1", Name: "PELIS", Kind: "movie",
		Top: []chunkRef{{Hash: chunkA2, Rows: 1}},
	}}, []int{240, 480})
	f.pushVersion("v2")
	waitFor(t, 2*time.Second, "petición del paquete retenido", func() bool {
		return f.chunkCount(chunkA2) >= 1
	})

	version, status := localManifest(t, addr)
	if status != http.StatusOK || version != "v1" {
		t.Fatalf("mientras se baja v2 el manifiesto local debe ser v1: HTTP %d %q", status, version)
	}
	if st := localStatus(t, addr); st.Version != "v1" || st.NAS != "sincronizando" {
		t.Fatalf("estado durante la bajada: %+v", st)
	}
	close(hold)
	waitLocalVersion(t, addr, "v2", 2*time.Second)
	version, status = localManifest(t, addr)
	if status != http.StatusOK || version != "v2" {
		t.Fatalf("tras soltar el paquete debe aplicarse v2: HTTP %d %q", status, version)
	}
	status, _, _ = httpGet(t, addr+"/api/biblioteca/sync/chunk/"+chunkA1)
	if status != http.StatusOK {
		t.Fatalf("el paquete de la versión anterior debe seguir disponible: HTTP %d", status)
	}
}

func TestHashNoCuadra(t *testing.T) {
	f := newFakeNAS(t)
	chunkA1 := f.addChunk(makePackage("top", "plex:library:1", []string{"id"}, [][]any{{"a1"}}))
	f.setCatalog("v1", []fakeLibrary{{
		ID: "plex:library:1", Name: "PELIS", Kind: "movie",
		Top: []chunkRef{{Hash: chunkA1, Rows: 1}},
	}}, []int{240, 480})
	f.setWeb("w1", map[string][]byte{"index.html": []byte("<html>web</html>")})

	_, addr := startMirror(t, Options{NASURL: f.URL(), DataDir: t.TempDir(), Listen: "127.0.0.1:0", Poll: 10 * time.Second, Logger: testLogger()})
	waitLocalVersion(t, addr, "v1", 2*time.Second)
	waitFor(t, 2*time.Second, "SSE del NAS conectado", func() bool { return f.sseSubCount() >= 1 })

	chunkA2 := f.addChunk(makePackage("top", "plex:library:1", []string{"id"}, [][]any{{"a2"}}))
	f.corruptChunk(chunkA2)
	f.setCatalog("v2", []fakeLibrary{{
		ID: "plex:library:1", Name: "PELIS", Kind: "movie",
		Top: []chunkRef{{Hash: chunkA2, Rows: 1}},
	}}, []int{240, 480})
	f.pushVersion("v2")
	waitFor(t, 3*time.Second, "error de hash en el estado", func() bool {
		return strings.Contains(localStatus(t, addr).Error, "hash")
	})
	if got := f.chunkCount(chunkA2); got != 2 {
		t.Fatalf("paquete con hash roto pedido %d veces (esperado 2: intento + 1 reintento)", got)
	}
	version, status := localManifest(t, addr)
	if status != http.StatusOK || version != "v1" {
		t.Fatalf("la versión rota no se debe aplicar: HTTP %d versión %q", status, version)
	}
	if st := localStatus(t, addr); st.Version != "v1" || st.Error == "" {
		t.Fatalf("estado tras hash roto: %+v", st)
	}
}

func TestSondeoConSSECaido(t *testing.T) {
	f := newFakeNAS(t)
	chunkA1 := f.addChunk(makePackage("top", "plex:library:1", []string{"id"}, [][]any{{"a1"}}))
	f.setSSEDown(true)
	f.setCatalog("v1", []fakeLibrary{{
		ID: "plex:library:1", Name: "PELIS", Kind: "movie",
		Top: []chunkRef{{Hash: chunkA1, Rows: 1}},
	}}, []int{240, 480})
	f.setWeb("w1", map[string][]byte{"index.html": []byte("<html>web</html>")})

	_, addr := startMirror(t, Options{NASURL: f.URL(), DataDir: t.TempDir(), Listen: "127.0.0.1:0", Poll: 100 * time.Millisecond, Logger: testLogger()})
	waitLocalVersion(t, addr, "v1", 2*time.Second)

	chunkA2 := f.addChunk(makePackage("top", "plex:library:1", []string{"id"}, [][]any{{"a2"}}))
	f.setCatalog("v2", []fakeLibrary{{
		ID: "plex:library:1", Name: "PELIS", Kind: "movie",
		Top: []chunkRef{{Hash: chunkA2, Rows: 1}},
	}}, []int{240, 480})
	start := time.Now()
	waitLocalVersion(t, addr, "v2", 3*time.Second)
	if time.Since(start) >= 3*time.Second {
		t.Fatalf("el sondeo tardó %v", time.Since(start))
	}
}

func TestCorteYSeguir(t *testing.T) {
	f := newFakeNAS(t)
	var hashes [4]string
	for i := 0; i < 4; i++ {
		hashes[i] = f.addChunk(makePackage("top", "plex:library:1", []string{"id"}, [][]any{{fmt.Sprintf("v%d", i)}}))
	}
	f.setCatalog("v1", []fakeLibrary{{
		ID: "plex:library:1", Name: "PELIS", Kind: "movie",
		Top: []chunkRef{{Hash: hashes[0], Rows: 1}, {Hash: hashes[1], Rows: 1}, {Hash: hashes[2], Rows: 1}, {Hash: hashes[3], Rows: 1}},
	}}, []int{240, 480})
	f.setWeb("w1", map[string][]byte{"index.html": []byte("<html>web</html>")})

	holdC := make(chan struct{})
	holdD := make(chan struct{})
	f.holdChunk(hashes[2], holdC)
	f.holdChunk(hashes[3], holdD)

	dataDir := t.TempDir()
	m1, err := New(Options{NASURL: f.URL(), DataDir: dataDir, Listen: "127.0.0.1:0", Poll: 100 * time.Millisecond, Logger: testLogger()})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := m1.Start(context.Background()); err != nil {
		t.Fatalf("Start 1: %v", err)
	}
	waitFor(t, 2*time.Second, "mitad de paquetes en disco", func() bool {
		for _, h := range hashes[:2] {
			if _, err := os.Stat(filepath.Join(dataDir, "objetos", h[:2], h)); err != nil {
				return false
			}
		}
		return true
	})
	waitFor(t, 2*time.Second, "peticiones retenidas", func() bool {
		return f.chunkCount(hashes[2]) >= 1 && f.chunkCount(hashes[3]) >= 1
	})
	if err := m1.Close(); err != nil {
		t.Fatalf("Close 1: %v", err)
	}
	f.releaseHold(hashes[2])
	f.releaseHold(hashes[3])
	close(holdC)
	close(holdD)

	beforeA := f.chunkCount(hashes[0])
	beforeB := f.chunkCount(hashes[1])
	beforeC := f.chunkCount(hashes[2])
	beforeD := f.chunkCount(hashes[3])

	m2, err := New(Options{NASURL: f.URL(), DataDir: dataDir, Listen: "127.0.0.1:0", Poll: 100 * time.Millisecond, Logger: testLogger()})
	if err != nil {
		t.Fatalf("New 2: %v", err)
	}
	addr2, err := m2.Start(context.Background())
	if err != nil {
		t.Fatalf("Start 2: %v", err)
	}
	t.Cleanup(func() { _ = m2.Close() })
	waitLocalVersion(t, addr2, "v1", 2*time.Second)
	if f.chunkCount(hashes[0]) != beforeA || f.chunkCount(hashes[1]) != beforeB {
		t.Fatalf("se volvieron a pedir paquetes ya bajados: A %d→%d B %d→%d",
			beforeA, f.chunkCount(hashes[0]), beforeB, f.chunkCount(hashes[1]))
	}
	if f.chunkCount(hashes[2]) != beforeC+1 || f.chunkCount(hashes[3]) != beforeD+1 {
		t.Fatalf("no se pidieron exactamente los que faltaban: C %d→%d D %d→%d",
			beforeC, f.chunkCount(hashes[2]), beforeD, f.chunkCount(hashes[3]))
	}
}

func TestLimpiezaVersiones(t *testing.T) {
	f := newFakeNAS(t)
	chunk1 := f.addChunk(makePackage("top", "plex:library:1", []string{"id"}, [][]any{{"v1"}}))
	f.setCatalog("v1", []fakeLibrary{{
		ID: "plex:library:1", Name: "PELIS", Kind: "movie",
		Top: []chunkRef{{Hash: chunk1, Rows: 1}},
	}}, []int{240, 480})
	f.setWeb("w1", map[string][]byte{"index.html": []byte("<html>web</html>")})

	dataDir := t.TempDir()
	_, addr := startMirror(t, Options{NASURL: f.URL(), DataDir: dataDir, Listen: "127.0.0.1:0", Poll: 100 * time.Millisecond, Logger: testLogger()})
	waitLocalVersion(t, addr, "v1", 2*time.Second)
	waitFor(t, 2*time.Second, "SSE del NAS conectado", func() bool { return f.sseSubCount() >= 1 })

	chunk2 := f.addChunk(makePackage("top", "plex:library:1", []string{"id"}, [][]any{{"v2"}}))
	f.setCatalog("v2", []fakeLibrary{{
		ID: "plex:library:1", Name: "PELIS", Kind: "movie",
		Top: []chunkRef{{Hash: chunk2, Rows: 1}},
	}}, []int{240, 480})
	f.pushVersion("v2")
	waitLocalVersion(t, addr, "v2", 2*time.Second)

	chunk3 := f.addChunk(makePackage("top", "plex:library:1", []string{"id"}, [][]any{{"v3"}}))
	f.setCatalog("v3", []fakeLibrary{{
		ID: "plex:library:1", Name: "PELIS", Kind: "movie",
		Top: []chunkRef{{Hash: chunk3, Rows: 1}},
	}}, []int{240, 480})
	f.pushVersion("v3")
	waitLocalVersion(t, addr, "v3", 2*time.Second)

	objPath := func(h string) string { return filepath.Join(dataDir, "objetos", h[:2], h) }
	if _, err := os.Stat(objPath(chunk1)); !os.IsNotExist(err) {
		t.Fatalf("el objeto de v1 debe haberse borrado tras v3 (err=%v)", err)
	}
	for _, h := range []string{chunk2, chunk3} {
		if _, err := os.Stat(objPath(h)); err != nil {
			t.Fatalf("el objeto %s de v2/v3 debe seguir: %v", h, err)
		}
	}
	status, _, _ := httpGet(t, addr+"/api/biblioteca/sync/chunk/"+chunk2)
	if status != http.StatusOK {
		t.Fatalf("paquete de la versión anterior debe dar 200: HTTP %d", status)
	}
	status, _, _ = httpGet(t, addr+"/api/biblioteca/sync/chunk/"+chunk1)
	if status != http.StatusNotFound {
		t.Fatalf("paquete de dos versiones atrás debe dar 404: HTTP %d", status)
	}
}

func TestPasarela(t *testing.T) {
	f := newFakeNAS(t)
	f.setCatalog("v1", []fakeLibrary{}, []int{240, 480})
	f.setWeb("w1", map[string][]byte{"index.html": []byte("<html>web</html>")})
	_, addr := startMirror(t, Options{NASURL: f.URL(), DataDir: t.TempDir(), Listen: "127.0.0.1:0", Poll: 100 * time.Millisecond, Logger: testLogger()})

	req, err := http.NewRequest(http.MethodGet, addr+"/api/scriptorium/candidates", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Forwarded-For", "203.0.113.9")
	resp, err := testHTTP.Do(req)
	if err != nil {
		t.Fatalf("pasarela: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"ok":true`) {
		t.Fatalf("pasarela respondió HTTP %d %q", resp.StatusCode, string(body))
	}
	paths, xff := f.gatewaySnapshot()
	if len(paths) != 1 || paths[0] != "/api/scriptorium/candidates" {
		t.Fatalf("la pasarela no llegó al NAS con la ruta correcta: %v", paths)
	}
	if len(xff) != 1 || len(xff[0]) != 0 {
		t.Fatalf("la pasarela reenvió X-Forwarded-For: %v", xff)
	}

	f.close()
	status, _, body := httpGet(t, addr+"/api/otra")
	if status != http.StatusBadGateway {
		t.Fatalf("con el NAS caído la pasarela debe dar 502: HTTP %d %q", status, string(body))
	}
	var payload map[string]string
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("502 no es JSON: %v (%q)", err, string(body))
	}
	if !strings.HasPrefix(payload["error"], "no se puede llegar al NAS (") {
		t.Fatalf("error de pasarela inesperado: %q", payload["error"])
	}
}

func TestSaludChunksSeBajanYSirvenSinNAS(t *testing.T) {
	f := newFakeNAS(t)
	top := f.addChunk(makePackage("top", "plex:library:1", []string{"id"}, [][]any{{"m1"}}))
	health1 := f.addChunk(makePackage("health", "", []string{"check"}, [][]any{{"sin_identificar"}}))
	health2 := f.addChunk(makePackage("health", "", []string{"check"}, [][]any{{"dudosa"}}))
	f.setCatalogWithHealth("v1", []fakeLibrary{{
		ID: "plex:library:1", Name: "PELIS", Kind: "movie",
		Top: []chunkRef{{Hash: top, Rows: 1}},
	}}, []int{240, 480}, map[string]any{
		"checked_at": "2026-12-18T00:00:00Z",
		"files":      "ok",
		"chunks":     []chunkRef{{Hash: health1, Rows: 1}, {Hash: health2, Rows: 1}},
	})
	f.setWeb("w1", map[string][]byte{"index.html": []byte("<html>web</html>")})
	dataDir := t.TempDir()

	m1, addr1 := startMirror(t, Options{NASURL: f.URL(), DataDir: dataDir, Listen: "127.0.0.1:0", Poll: 100 * time.Millisecond, Logger: testLogger()})
	waitLocalVersion(t, addr1, "v1", 2*time.Second)
	if f.chunkCount(health1) != 1 || f.chunkCount(health2) != 1 {
		t.Fatalf("chunks de salud pedidos %d y %d veces (esperado 1)", f.chunkCount(health1), f.chunkCount(health2))
	}
	for _, h := range []string{health1, health2} {
		if _, err := os.Stat(filepath.Join(dataDir, "objetos", h[:2], h)); err != nil {
			t.Fatalf("chunk de salud %s no está en disco: %v", h, err)
		}
	}
	if err := m1.Close(); err != nil {
		t.Fatalf("Close 1: %v", err)
	}
	f.close()

	_, addr2 := startMirror(t, Options{NASURL: f.URL(), DataDir: dataDir, Listen: "127.0.0.1:0", Poll: 50 * time.Millisecond, Logger: testLogger()})
	waitFor(t, 2*time.Second, "estado sin_conexion", func() bool {
		return localStatus(t, addr2).NAS == "sin_conexion"
	})
	for _, h := range []string{health1, health2} {
		status, headers, body := httpGet(t, addr2+"/api/biblioteca/sync/chunk/"+h)
		if status != http.StatusOK {
			t.Fatalf("chunk de salud %s con el NAS caído: HTTP %d", h, status)
		}
		if !strings.Contains(headers.Get("Cache-Control"), "immutable") {
			t.Fatalf("chunk de salud %s sin immutable: %q", h, headers.Get("Cache-Control"))
		}
		var pkg map[string]any
		if err := json.Unmarshal(body, &pkg); err != nil || pkg["family"] != "health" {
			t.Fatalf("chunk de salud %s servido mal: %v (%q)", h, err, string(body))
		}
	}
	status, _, body := httpGet(t, addr2+"/api/biblioteca/sync/manifest")
	if status != http.StatusOK {
		t.Fatalf("manifiesto local con salud: HTTP %d", status)
	}
	var man catalogManifest
	if err := json.Unmarshal(body, &man); err != nil || man.Version != "v1" || man.Health == nil || len(man.Health.Chunks) != 2 {
		t.Fatalf("manifiesto local sin los chunks de salud: %v %+v", err, man)
	}
}

func TestSaludChunkFaltaNoCambiaVersion(t *testing.T) {
	f := newFakeNAS(t)
	top := f.addChunk(makePackage("top", "plex:library:1", []string{"id"}, [][]any{{"m1"}}))
	oldHealth := f.addChunk(makePackage("health", "", []string{"check"}, [][]any{{"dudosa"}}))
	f.setCatalogWithHealth("v1", []fakeLibrary{{
		ID: "plex:library:1", Name: "PELIS", Kind: "movie",
		Top: []chunkRef{{Hash: top, Rows: 1}},
	}}, []int{240, 480}, map[string]any{"chunks": []chunkRef{{Hash: oldHealth, Rows: 1}}})
	f.setWeb("w1", map[string][]byte{"index.html": []byte("<html>web</html>")})

	_, addr := startMirror(t, Options{NASURL: f.URL(), DataDir: t.TempDir(), Listen: "127.0.0.1:0", Poll: 5 * time.Second, Logger: testLogger()})
	waitLocalVersion(t, addr, "v1", 2*time.Second)
	waitFor(t, 2*time.Second, "SSE del NAS conectado", func() bool { return f.sseSubCount() >= 1 })

	newHealth := f.addChunk(makePackage("health", "", []string{"check"}, [][]any{{"roto"}}))
	hold := make(chan struct{})
	f.holdChunk(newHealth, hold)
	f.setCatalogWithHealth("v2", []fakeLibrary{{
		ID: "plex:library:1", Name: "PELIS", Kind: "movie",
		Top: []chunkRef{{Hash: top, Rows: 1}},
	}}, []int{240, 480}, map[string]any{"chunks": []chunkRef{{Hash: newHealth, Rows: 1}}})
	f.pushVersion("v2")
	waitFor(t, 2*time.Second, "petición del chunk de salud retenido", func() bool {
		return f.chunkCount(newHealth) >= 1
	})
	version, status := localManifest(t, addr)
	if status != http.StatusOK || version != "v1" {
		t.Fatalf("mientras falta un chunk de salud debe seguir v1: HTTP %d %q", status, version)
	}
	if st := localStatus(t, addr); st.Version != "v1" || st.NAS != "sincronizando" {
		t.Fatalf("estado mientras falta el chunk de salud: %+v", st)
	}
	close(hold)
	waitLocalVersion(t, addr, "v2", 2*time.Second)
	status, _, body := httpGet(t, addr+"/api/biblioteca/sync/chunk/"+newHealth)
	if status != http.StatusOK {
		t.Fatalf("chunk de salud de v2 tras soltarlo: HTTP %d %q", status, string(body))
	}
}

// Un paquete de salud que el NAS no sirve (404) mantiene la versión anterior.
func TestSaludChunkAusenteMantieneVersion(t *testing.T) {
	f := newFakeNAS(t)
	top := f.addChunk(makePackage("top", "plex:library:1", []string{"id"}, [][]any{{"m1"}}))
	oldHealth := f.addChunk(makePackage("health", "", []string{"check"}, [][]any{{"dudosa"}}))
	libs := []fakeLibrary{{ID: "plex:library:1", Name: "PELIS", Kind: "movie", Top: []chunkRef{{Hash: top, Rows: 1}}}}
	f.setCatalogWithHealth("v1", libs, []int{240, 480}, map[string]any{"chunks": []chunkRef{{Hash: oldHealth, Rows: 1}}})
	f.setWeb("w1", map[string][]byte{"index.html": []byte("<html>web</html>")})

	_, addr := startMirror(t, Options{NASURL: f.URL(), DataDir: t.TempDir(), Listen: "127.0.0.1:0", Poll: 50 * time.Millisecond, Logger: testLogger()})
	waitLocalVersion(t, addr, "v1", 2*time.Second)

	missing := strings.Repeat("ab", 32)
	f.setCatalogWithHealth("v2", libs, []int{240, 480}, map[string]any{"chunks": []chunkRef{{Hash: missing, Rows: 1}}})
	f.pushVersion("v2")
	waitFor(t, 2*time.Second, "petición del chunk de salud ausente", func() bool { return f.chunkCount(missing) >= 1 })
	waitFor(t, 2*time.Second, "error de chunk ausente con NAS conectado", func() bool {
		st := localStatus(t, addr)
		return st.NAS == "conectado" && strings.Contains(st.Error, "respondió 404")
	})
	if version, status := localManifest(t, addr); status != http.StatusOK || version != "v1" {
		t.Fatalf("con un chunk de salud ausente debe seguir v1: HTTP %d %q", status, version)
	}
}

func TestSaludOrdenDescargaTrasDetailsAntesDeChildren(t *testing.T) {
	f := newFakeNAS(t)
	details := f.addChunk(makePackage("details", "plex:library:1", []string{"id"}, [][]any{{"m1"}}))
	health := f.addChunk(makePackage("health", "", []string{"check"}, [][]any{{"idioma"}}))
	children := f.addChunk(makePackage("children", "plex:library:1", []string{"id"}, [][]any{{"e1"}}))
	f.setCatalogWithHealth("v1", []fakeLibrary{{
		ID: "plex:library:1", Name: "PELIS", Kind: "movie",
		Details:  []chunkRef{{Hash: details, Rows: 1}},
		Children: []chunkRef{{Hash: children, Rows: 1}},
	}}, []int{240, 480}, map[string]any{"chunks": []chunkRef{{Hash: health, Rows: 1}}})
	f.setWeb("w1", map[string][]byte{"index.html": []byte("<html>web</html>")})
	holdDetails := make(chan struct{})
	holdHealth := make(chan struct{})
	f.holdChunk(details, holdDetails)
	f.holdChunk(health, holdHealth)

	_, addr := startMirror(t, Options{NASURL: f.URL(), DataDir: t.TempDir(), Listen: "127.0.0.1:0", Poll: 100 * time.Millisecond, Logger: testLogger()})
	waitFor(t, 2*time.Second, "petición de details", func() bool { return f.chunkCount(details) >= 1 })
	if f.chunkCount(health) != 0 || f.chunkCount(children) != 0 {
		t.Fatalf("health/children se pidieron antes de details: health %d, children %d", f.chunkCount(health), f.chunkCount(children))
	}
	close(holdDetails)
	waitFor(t, 2*time.Second, "petición de health", func() bool { return f.chunkCount(health) >= 1 })
	if f.chunkCount(children) != 0 {
		t.Fatalf("children se pidió antes de health: %d", f.chunkCount(children))
	}
	close(holdHealth)
	waitLocalVersion(t, addr, "v1", 2*time.Second)
	if f.chunkCount(children) != 1 {
		t.Fatalf("children tras health: pedido %d veces (esperado 1)", f.chunkCount(children))
	}
}

func TestSaludNulaComoAntes(t *testing.T) {
	f := newFakeNAS(t)
	top := f.addChunk(makePackage("top", "plex:library:1", []string{"id"}, [][]any{{"m1"}}))
	f.setCatalogWithHealth("v1", []fakeLibrary{{
		ID: "plex:library:1", Name: "PELIS", Kind: "movie",
		Top: []chunkRef{{Hash: top, Rows: 1}},
	}}, []int{240, 480}, nil)
	f.setWeb("w1", map[string][]byte{"index.html": []byte("<html>web</html>")})

	_, addr := startMirror(t, Options{NASURL: f.URL(), DataDir: t.TempDir(), Listen: "127.0.0.1:0", Poll: 100 * time.Millisecond, Logger: testLogger()})
	waitLocalVersion(t, addr, "v1", 2*time.Second)
	status, _, body := httpGet(t, addr+"/api/biblioteca/sync/manifest")
	if status != http.StatusOK {
		t.Fatalf("manifiesto local con health null: HTTP %d", status)
	}
	var man catalogManifest
	if err := json.Unmarshal(body, &man); err != nil || man.Version != "v1" || man.Health != nil {
		t.Fatalf("manifiesto local con health null: %v %+v", err, man)
	}
	status, _, _ = httpGet(t, addr+"/api/biblioteca/sync/chunk/"+top)
	if status != http.StatusOK {
		t.Fatalf("paquete normal con health null: HTTP %d", status)
	}
	if st := localStatus(t, addr); st.Error != "" || st.Version != "v1" {
		t.Fatalf("estado con health null: %+v", st)
	}
}

func TestSaludLimpieza(t *testing.T) {
	f := newFakeNAS(t)
	health1 := f.addChunk(makePackage("health", "", []string{"check"}, [][]any{{"v1"}}))
	health2 := f.addChunk(makePackage("health", "", []string{"check"}, [][]any{{"v2"}}))
	health3 := f.addChunk(makePackage("health", "", []string{"check"}, [][]any{{"v3"}}))
	setVersion := func(ver, hash string) {
		f.setCatalogWithHealth(ver, []fakeLibrary{}, []int{240, 480}, map[string]any{
			"chunks": []chunkRef{{Hash: hash, Rows: 1}},
		})
	}
	setVersion("v1", health1)
	f.setWeb("w1", map[string][]byte{"index.html": []byte("<html>web</html>")})
	dataDir := t.TempDir()

	_, addr := startMirror(t, Options{NASURL: f.URL(), DataDir: dataDir, Listen: "127.0.0.1:0", Poll: 100 * time.Millisecond, Logger: testLogger()})
	waitLocalVersion(t, addr, "v1", 2*time.Second)
	waitFor(t, 2*time.Second, "SSE del NAS conectado", func() bool { return f.sseSubCount() >= 1 })
	setVersion("v2", health2)
	f.pushVersion("v2")
	waitLocalVersion(t, addr, "v2", 2*time.Second)
	setVersion("v3", health3)
	f.pushVersion("v3")
	waitLocalVersion(t, addr, "v3", 2*time.Second)

	objPath := func(h string) string { return filepath.Join(dataDir, "objetos", h[:2], h) }
	if _, err := os.Stat(objPath(health1)); !os.IsNotExist(err) {
		t.Fatalf("el chunk de salud de v1 debe borrarse tras v3 (err=%v)", err)
	}
	for _, h := range []string{health2, health3} {
		if _, err := os.Stat(objPath(h)); err != nil {
			t.Fatalf("el chunk de salud %s de v2/v3 debe seguir: %v", h, err)
		}
	}
	if status, _, _ := httpGet(t, addr+"/api/biblioteca/sync/chunk/"+health1); status != http.StatusNotFound {
		t.Fatalf("chunk de salud de dos versiones atrás debe dar 404: HTTP %d", status)
	}
	if status, _, _ := httpGet(t, addr+"/api/biblioteca/sync/chunk/"+health2); status != http.StatusOK {
		t.Fatalf("chunk de salud de la versión anterior debe dar 200: HTTP %d", status)
	}
}

func TestPasarelaSaludSinCache(t *testing.T) {
	f := newFakeNAS(t)
	f.setCatalog("v1", []fakeLibrary{}, []int{240, 480})
	f.setWeb("w1", map[string][]byte{"index.html": []byte("<html>web</html>")})
	_, addr := startMirror(t, Options{NASURL: f.URL(), DataDir: t.TempDir(), Listen: "127.0.0.1:0", Poll: 100 * time.Millisecond, Logger: testLogger()})

	body := `{"path":"/x/peli.mkv"}`
	req, err := http.NewRequest(http.MethodPost, addr+"/api/biblioteca/health/delete", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := testHTTP.Do(req)
	if err != nil {
		t.Fatalf("POST /api/biblioteca/health/delete: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/biblioteca/health/delete: HTTP %d", resp.StatusCode)
	}
	for i := 0; i < 2; i++ {
		status, _, resBody := httpGet(t, addr+"/api/biblioteca/health/deletions")
		if status != http.StatusOK || !strings.Contains(string(resBody), `"ok":true`) {
			t.Fatalf("GET /api/biblioteca/health/deletions %d: HTTP %d %q", i+1, status, string(resBody))
		}
	}

	paths, methods, bodies := f.gatewayFullSnapshot()
	wantPaths := []string{"/api/biblioteca/health/delete", "/api/biblioteca/health/deletions", "/api/biblioteca/health/deletions"}
	wantMethods := []string{http.MethodPost, http.MethodGet, http.MethodGet}
	if fmt.Sprint(paths) != fmt.Sprint(wantPaths) {
		t.Fatalf("rutas en la pasarela: %v (esperado %v)", paths, wantPaths)
	}
	if fmt.Sprint(methods) != fmt.Sprint(wantMethods) {
		t.Fatalf("métodos en la pasarela: %v (esperado %v)", methods, wantMethods)
	}
	if len(bodies) != 3 || bodies[0] != body {
		t.Fatalf("cuerpo del POST no llegó al NAS: %q", bodies)
	}
}

func TestCineChunksSeBajanYSirvenSinNAS(t *testing.T) {
	f := newFakeNAS(t)
	top := f.addChunk(makePackage("top", "plex:library:1", []string{"id"}, [][]any{{"m1"}}))
	people := f.addChunk(makePackage("people", "", []string{"id"}, [][]any{{"p1"}}))
	casts := f.addChunk(makePackage("casts", "", []string{"title"}, [][]any{{"m1"}}))
	credits := f.addChunk(makePackage("credits", "", []string{"person"}, [][]any{{"p1"}}))
	f.setCatalogWithCine("v1", []fakeLibrary{{
		ID: "plex:library:1", Name: "PELIS", Kind: "movie",
		Top: []chunkRef{{Hash: top, Rows: 1}},
	}}, []int{240, 480}, map[string]any{
		"built_at":     "2026-12-18T00:00:00Z",
		"source_at":    "2026-12-18T00:00:00Z",
		"titles":       1,
		"people_total": 1,
		"people":       []chunkRef{{Hash: people, Rows: 1}},
		"casts":        []chunkRef{{Hash: casts, Rows: 1}},
		"credits":      []chunkRef{{Hash: credits, Rows: 1}},
	})
	f.setWeb("w1", map[string][]byte{"index.html": []byte("<html>web</html>")})
	dataDir := t.TempDir()

	m1, addr1 := startMirror(t, Options{NASURL: f.URL(), DataDir: dataDir, Listen: "127.0.0.1:0", Poll: 100 * time.Millisecond, Logger: testLogger()})
	waitLocalVersion(t, addr1, "v1", 2*time.Second)
	for _, h := range []string{people, casts, credits} {
		if f.chunkCount(h) != 1 {
			t.Fatalf("chunk de cine %s pedido %d veces (esperado 1)", h, f.chunkCount(h))
		}
		if _, err := os.Stat(filepath.Join(dataDir, "objetos", h[:2], h)); err != nil {
			t.Fatalf("chunk de cine %s no está en disco: %v", h, err)
		}
	}
	if err := m1.Close(); err != nil {
		t.Fatalf("Close 1: %v", err)
	}
	f.close()

	_, addr2 := startMirror(t, Options{NASURL: f.URL(), DataDir: dataDir, Listen: "127.0.0.1:0", Poll: 50 * time.Millisecond, Logger: testLogger()})
	waitFor(t, 2*time.Second, "estado sin_conexion", func() bool {
		return localStatus(t, addr2).NAS == "sin_conexion"
	})
	for _, h := range []string{people, casts, credits} {
		status, headers, body := httpGet(t, addr2+"/api/biblioteca/sync/chunk/"+h)
		if status != http.StatusOK {
			t.Fatalf("chunk de cine %s con el NAS caído: HTTP %d", h, status)
		}
		if !strings.Contains(headers.Get("Cache-Control"), "immutable") {
			t.Fatalf("chunk de cine %s sin immutable: %q", h, headers.Get("Cache-Control"))
		}
		var pkg map[string]any
		if err := json.Unmarshal(body, &pkg); err != nil || pkg["family"] == "" {
			t.Fatalf("chunk de cine %s servido mal: %v (%q)", h, err, string(body))
		}
	}
	status, _, body := httpGet(t, addr2+"/api/biblioteca/sync/manifest")
	if status != http.StatusOK {
		t.Fatalf("manifiesto local con cine: HTTP %d", status)
	}
	var man catalogManifest
	if err := json.Unmarshal(body, &man); err != nil || man.Version != "v1" || man.Cine == nil ||
		len(man.Cine.People) != 1 || len(man.Cine.Casts) != 1 || len(man.Cine.Credits) != 1 {
		t.Fatalf("manifiesto local sin los chunks de cine: %v %+v", err, man)
	}
}

func TestCineCreditsFaltaNoCambiaVersion(t *testing.T) {
	f := newFakeNAS(t)
	top := f.addChunk(makePackage("top", "plex:library:1", []string{"id"}, [][]any{{"m1"}}))
	oldCredits := f.addChunk(makePackage("credits", "", []string{"person"}, [][]any{{"p1"}}))
	libs := []fakeLibrary{{ID: "plex:library:1", Name: "PELIS", Kind: "movie", Top: []chunkRef{{Hash: top, Rows: 1}}}}
	f.setCatalogWithCine("v1", libs, []int{240, 480}, map[string]any{
		"people":  []chunkRef{},
		"casts":   []chunkRef{},
		"credits": []chunkRef{{Hash: oldCredits, Rows: 1}},
	})
	f.setWeb("w1", map[string][]byte{"index.html": []byte("<html>web</html>")})

	_, addr := startMirror(t, Options{NASURL: f.URL(), DataDir: t.TempDir(), Listen: "127.0.0.1:0", Poll: 5 * time.Second, Logger: testLogger()})
	waitLocalVersion(t, addr, "v1", 2*time.Second)
	waitFor(t, 2*time.Second, "SSE del NAS conectado", func() bool { return f.sseSubCount() >= 1 })

	newCredits := f.addChunk(makePackage("credits", "", []string{"person"}, [][]any{{"p2"}}))
	hold := make(chan struct{})
	f.holdChunk(newCredits, hold)
	f.setCatalogWithCine("v2", libs, []int{240, 480}, map[string]any{
		"people":  []chunkRef{},
		"casts":   []chunkRef{},
		"credits": []chunkRef{{Hash: newCredits, Rows: 1}},
	})
	f.pushVersion("v2")
	waitFor(t, 2*time.Second, "petición del chunk de credits retenido", func() bool {
		return f.chunkCount(newCredits) >= 1
	})
	version, status := localManifest(t, addr)
	if status != http.StatusOK || version != "v1" {
		t.Fatalf("mientras falta un chunk de credits debe seguir v1: HTTP %d %q", status, version)
	}
	if st := localStatus(t, addr); st.Version != "v1" || st.NAS != "sincronizando" {
		t.Fatalf("estado mientras falta el chunk de credits: %+v", st)
	}
	close(hold)
	waitLocalVersion(t, addr, "v2", 2*time.Second)
	status, _, body := httpGet(t, addr+"/api/biblioteca/sync/chunk/"+newCredits)
	if status != http.StatusOK {
		t.Fatalf("chunk de credits de v2 tras soltarlo: HTTP %d %q", status, string(body))
	}
}

func TestCineFullcastsSeBajanAntesDeVersionYSirvenSinNAS(t *testing.T) {
	f := newFakeNAS(t)
	top := f.addChunk(makePackage("top", "plex:library:1", []string{"id"}, [][]any{{"m1"}}))
	oldFullcasts := f.addChunk(makePackage("fullcasts", "", []string{"person"}, [][]any{{"p1"}}))
	libs := []fakeLibrary{{ID: "plex:library:1", Name: "PELIS", Kind: "movie", Top: []chunkRef{{Hash: top, Rows: 1}}}}
	f.setCatalogWithCine("v1", libs, []int{240, 480}, map[string]any{
		"people":    []chunkRef{},
		"casts":     []chunkRef{},
		"credits":   []chunkRef{},
		"fullcasts": []chunkRef{{Hash: oldFullcasts, Rows: 1}},
	})
	f.setWeb("w1", map[string][]byte{"index.html": []byte("<html>web</html>")})
	dataDir := t.TempDir()

	_, addr := startMirror(t, Options{NASURL: f.URL(), DataDir: dataDir, Listen: "127.0.0.1:0", Poll: 5 * time.Second, Logger: testLogger()})
	waitLocalVersion(t, addr, "v1", 2*time.Second)
	if f.chunkCount(oldFullcasts) != 1 {
		t.Fatalf("chunk de fullcasts de v1 pedido %d veces (esperado 1)", f.chunkCount(oldFullcasts))
	}
	var man catalogManifest
	status, _, body := httpGet(t, addr+"/api/biblioteca/sync/manifest")
	if status != http.StatusOK || json.Unmarshal(body, &man) != nil || man.Cine == nil || len(man.Cine.Fullcasts) != 1 {
		t.Fatalf("manifiesto local sin fullcasts: HTTP %d %+v", status, man)
	}
	waitFor(t, 2*time.Second, "SSE del NAS conectado", func() bool { return f.sseSubCount() >= 1 })

	newFullcasts := f.addChunk(makePackage("fullcasts", "", []string{"person"}, [][]any{{"p2"}}))
	hold := make(chan struct{})
	f.holdChunk(newFullcasts, hold)
	f.setCatalogWithCine("v2", libs, []int{240, 480}, map[string]any{
		"people":    []chunkRef{},
		"casts":     []chunkRef{},
		"credits":   []chunkRef{},
		"fullcasts": []chunkRef{{Hash: newFullcasts, Rows: 1}},
	})
	f.pushVersion("v2")
	waitFor(t, 2*time.Second, "petición del chunk de fullcasts retenido", func() bool {
		return f.chunkCount(newFullcasts) >= 1
	})
	version, status := localManifest(t, addr)
	if status != http.StatusOK || version != "v1" {
		t.Fatalf("mientras falta un chunk de fullcasts debe seguir v1: HTTP %d %q", status, version)
	}
	if st := localStatus(t, addr); st.Version != "v1" || st.NAS != "sincronizando" {
		t.Fatalf("estado mientras falta el chunk de fullcasts: %+v", st)
	}
	close(hold)
	waitLocalVersion(t, addr, "v2", 2*time.Second)
	f.close()

	status, headers, body := httpGet(t, addr+"/api/biblioteca/sync/chunk/"+newFullcasts)
	if status != http.StatusOK {
		t.Fatalf("chunk de fullcasts de v2 sin NAS: HTTP %d %q", status, string(body))
	}
	if !strings.Contains(headers.Get("Cache-Control"), "immutable") {
		t.Fatalf("chunk de fullcasts sin immutable: %q", headers.Get("Cache-Control"))
	}
	var pkg map[string]any
	if err := json.Unmarshal(body, &pkg); err != nil || pkg["family"] != "fullcasts" {
		t.Fatalf("chunk de fullcasts servido mal: %v (%q)", err, string(body))
	}
}

func TestCineNulaComoAntes(t *testing.T) {
	f := newFakeNAS(t)
	top := f.addChunk(makePackage("top", "plex:library:1", []string{"id"}, [][]any{{"m1"}}))
	f.setCatalogWithCine("v1", []fakeLibrary{{
		ID: "plex:library:1", Name: "PELIS", Kind: "movie",
		Top: []chunkRef{{Hash: top, Rows: 1}},
	}}, []int{240, 480}, nil)
	f.setWeb("w1", map[string][]byte{"index.html": []byte("<html>web</html>")})

	_, addr := startMirror(t, Options{NASURL: f.URL(), DataDir: t.TempDir(), Listen: "127.0.0.1:0", Poll: 100 * time.Millisecond, Logger: testLogger()})
	waitLocalVersion(t, addr, "v1", 2*time.Second)
	status, _, body := httpGet(t, addr+"/api/biblioteca/sync/manifest")
	if status != http.StatusOK {
		t.Fatalf("manifiesto local con cine null: HTTP %d", status)
	}
	var man catalogManifest
	if err := json.Unmarshal(body, &man); err != nil || man.Version != "v1" || man.Cine != nil {
		t.Fatalf("manifiesto local con cine null: %v %+v", err, man)
	}
	status, _, _ = httpGet(t, addr+"/api/biblioteca/sync/chunk/"+top)
	if status != http.StatusOK {
		t.Fatalf("paquete normal con cine null: HTTP %d", status)
	}
	if st := localStatus(t, addr); st.Error != "" || st.Version != "v1" {
		t.Fatalf("estado con cine null: %+v", st)
	}
}

func TestPrecargaMiniaturas(t *testing.T) {
	f := newFakeNAS(t)
	f.setImageDelay(25 * time.Millisecond)
	keys := make([]string, 10)
	rows := make([][]any, 10)
	for i := range keys {
		keys[i] = fmt.Sprintf("%020x", i+1)
		rows[i] = []any{fmt.Sprintf("m%d", i), keys[i]}
	}
	top := f.addChunk(makePackage("top", "plex:library:1", []string{"id", "img"}, rows))
	f.setCatalog("v1", []fakeLibrary{{
		ID: "plex:library:1", Name: "PELIS", Kind: "movie",
		Top: []chunkRef{{Hash: top, Rows: 10}},
	}}, []int{240, 480})
	f.setWeb("w1", map[string][]byte{"index.html": []byte("<html>web</html>")})

	dataDir := t.TempDir()
	_, addr := startMirror(t, Options{NASURL: f.URL(), DataDir: dataDir, Listen: "127.0.0.1:0", Poll: 100 * time.Millisecond, Logger: testLogger()})
	waitLocalVersion(t, addr, "v1", 2*time.Second)
	waitFor(t, 4*time.Second, "las 10 miniaturas en disco", func() bool {
		for _, key := range keys {
			if _, err := os.Stat(filepath.Join(dataDir, "img", "240", key[:2], key+".jpg")); err != nil {
				return false
			}
		}
		return true
	})
	if max := f.maxImgConcurrency(); max > 1 {
		t.Fatalf("la precarga debe ir de una en una; hubo %d peticiones a la vez", max)
	}
	for _, key := range keys {
		if got := f.imgCount(key); got != 1 {
			t.Fatalf("miniatura %s pedida %d veces (esperado 1)", key, got)
		}
		data, err := os.ReadFile(filepath.Join(dataDir, "img", "240", key[:2], key+".jpg"))
		if err != nil || string(data) != "JPEG:"+key {
			t.Fatalf("miniatura %s guardada mal: %q %v", key, string(data), err)
		}
	}
	waitFor(t, 2*time.Second, "progreso de miniaturas en estado", func() bool {
		st := localStatus(t, addr)
		return st.Thumbnails.Done == 10 && st.Thumbnails.Total == 10
	})
}

func TestLectoresConcurrentes(t *testing.T) {
	f := newFakeNAS(t)
	makeChunk := func(name string) []byte {
		return makePackage("top", "plex:library:1", []string{"id"}, [][]any{{name}})
	}
	versions := []string{"v1", "v2", "v3", "v4"}
	hashes := make([]string, len(versions))
	for i, ver := range versions {
		hashes[i] = f.addChunk(makeChunk(ver))
	}
	lib := func(hash string) []fakeLibrary {
		return []fakeLibrary{{
			ID: "plex:library:1", Name: "PELIS", Kind: "movie",
			Top: []chunkRef{{Hash: hash, Rows: 1}},
		}}
	}
	verHash := make(map[string]string, len(versions))
	for i, ver := range versions {
		verHash[ver] = hashes[i]
	}
	f.setCatalog("v1", lib(hashes[0]), []int{240, 480})
	f.setWeb("w1", map[string][]byte{"index.html": []byte("<html>web</html>")})

	_, addr := startMirror(t, Options{NASURL: f.URL(), DataDir: t.TempDir(), Listen: "127.0.0.1:0", Poll: 100 * time.Millisecond, Logger: testLogger()})
	waitLocalVersion(t, addr, "v1", 2*time.Second)
	waitFor(t, 2*time.Second, "SSE del NAS conectado", func() bool { return f.sseSubCount() >= 1 })

	stop := make(chan struct{})
	errCh := make(chan error, 64)
	var wg sync.WaitGroup
	for r := 0; r < 20; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			client := &http.Client{Timeout: 3 * time.Second}
			for {
				select {
				case <-stop:
					return
				default:
				}
				resp, err := client.Get(addr + "/api/biblioteca/sync/manifest")
				if err != nil {
					select {
					case errCh <- err:
					default:
					}
					return
				}
				body, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				if resp.StatusCode != http.StatusOK {
					select {
					case errCh <- fmt.Errorf("manifiesto HTTP %d", resp.StatusCode):
					default:
					}
					return
				}
				var man struct {
					Version string `json:"version"`
				}
				if err := json.Unmarshal(body, &man); err != nil {
					select {
					case errCh <- fmt.Errorf("manifiesto ilegible: %w", err):
					default:
					}
					return
				}
				hash, ok := verHash[man.Version]
				if !ok {
					select {
					case errCh <- fmt.Errorf("versión desconocida %q", man.Version):
					default:
					}
					return
				}
				resp2, err := client.Get(addr + "/api/biblioteca/sync/chunk/" + hash)
				if err != nil {
					select {
					case errCh <- err:
					default:
					}
					return
				}
				_, _ = io.Copy(io.Discard, resp2.Body)
				resp2.Body.Close()
				if resp2.StatusCode != http.StatusOK {
					select {
					case errCh <- fmt.Errorf("paquete %s de la versión %s: HTTP %d", hash, man.Version, resp2.StatusCode):
					default:
					}
					return
				}
				resp3, err := client.Get(addr + "/")
				if err != nil {
					select {
					case errCh <- err:
					default:
					}
					return
				}
				_, _ = io.Copy(io.Discard, resp3.Body)
				resp3.Body.Close()
				if resp3.StatusCode != http.StatusOK {
					select {
					case errCh <- fmt.Errorf("web HTTP %d", resp3.StatusCode):
					default:
					}
					return
				}
				time.Sleep(time.Millisecond)
			}
		}()
	}
	for i := 1; i < len(versions); i++ {
		f.setCatalog(versions[i], lib(hashes[i]), []int{240, 480})
		f.pushVersion(versions[i])
		waitLocalVersion(t, addr, versions[i], 3*time.Second)
	}
	close(stop)
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("lector concurrente: %v", err)
	}
}

func TestSSECaeYVuelveASondear(t *testing.T) {
	f := newFakeNAS(t)
	chunk1 := f.addChunk(makePackage("top", "plex:library:1", []string{"id"}, [][]any{{"v1"}}))
	f.setCatalog("v1", []fakeLibrary{{
		ID: "plex:library:1", Name: "PELIS", Kind: "movie",
		Top: []chunkRef{{Hash: chunk1, Rows: 1}},
	}}, []int{240, 480})
	f.setWeb("w1", map[string][]byte{"index.html": []byte("<html>web</html>")})

	mir, addr := startMirror(t, Options{NASURL: f.URL(), DataDir: t.TempDir(), Listen: "127.0.0.1:0", Poll: 200 * time.Millisecond, Logger: testLogger()})
	waitLocalVersion(t, addr, "v1", 2*time.Second)
	waitFor(t, 2*time.Second, "SSE del NAS conectado", func() bool { return f.sseSubCount() >= 1 })

	f.setSSEDown(true)
	waitFor(t, 2*time.Second, "SSE del NAS marcado como caído", func() bool {
		return atomic.LoadInt32(&mir.sseConnected) == 0
	})

	chunk2 := f.addChunk(makePackage("top", "plex:library:1", []string{"id"}, [][]any{{"v2"}}))
	f.setCatalog("v2", []fakeLibrary{{
		ID: "plex:library:1", Name: "PELIS", Kind: "movie",
		Top: []chunkRef{{Hash: chunk2, Rows: 1}},
	}}, []int{240, 480})
	start := time.Now()
	waitLocalVersion(t, addr, "v2", 1500*time.Millisecond)
	if elapsed := time.Since(start); elapsed >= time.Second {
		t.Fatalf("tras caer el SSE el sondeo tardó %v (debe usar Poll, no 10×Poll)", elapsed)
	}
}

func TestWebETagGzipYLista(t *testing.T) {
	f := newFakeNAS(t)
	f.setCatalog("v1", []fakeLibrary{}, []int{240, 480})
	index := []byte("<html>hola</html>")
	f.setWeb("w1", map[string][]byte{"index.html": index})

	_, addr := startMirror(t, Options{NASURL: f.URL(), DataDir: t.TempDir(), Listen: "127.0.0.1:0", Poll: 100 * time.Millisecond, Logger: testLogger()})
	waitLocalVersion(t, addr, "v1", 2*time.Second)

	base := sha256Hex(index)[:16]
	identityETag := `"` + base + `"`
	gzipETag := `"` + base + `-gzip"`

	req, _ := http.NewRequest(http.MethodGet, addr+"/", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	resp, err := testHTTP.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("ETag") != gzipETag ||
		resp.Header.Get("Content-Encoding") != "gzip" {
		t.Fatalf("ETag gzip incoherente: HTTP %d ETag %q CE %q", resp.StatusCode, resp.Header.Get("ETag"), resp.Header.Get("Content-Encoding"))
	}

	req, _ = http.NewRequest(http.MethodGet, addr+"/", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	req.Header.Set("If-None-Match", `"otro", W/`+gzipETag)
	resp, err = testHTTP.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotModified {
		t.Fatalf("If-None-Match con lista y W/ en gzip: HTTP %d", resp.StatusCode)
	}

	req, _ = http.NewRequest(http.MethodGet, addr+"/", nil)
	req.Header.Set("Accept-Encoding", "identity")
	req.Header.Set("If-None-Match", `"otro", `+identityETag)
	resp, err = testHTTP.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotModified {
		t.Fatalf("If-None-Match con lista en identidad: HTTP %d", resp.StatusCode)
	}
}

func TestOchoImagenesSimultaneasDurantePrecarga(t *testing.T) {
	f := newFakeNAS(t)
	f.setImageDelay(30 * time.Millisecond)
	const totalKeys = 18
	keys := make([]string, totalKeys)
	rows := make([][]any, totalKeys)
	for i := range keys {
		keys[i] = fmt.Sprintf("%020x", i+1)
		rows[i] = []any{fmt.Sprintf("m%d", i), keys[i]}
	}
	top := f.addChunk(makePackage("top", "plex:library:1", []string{"id", "img"}, rows))
	f.setCatalog("v1", []fakeLibrary{{
		ID: "plex:library:1", Name: "PELIS", Kind: "movie",
		Top: []chunkRef{{Hash: top, Rows: totalKeys}},
	}}, []int{240, 480})
	f.setWeb("w1", map[string][]byte{"index.html": []byte("<html>web</html>")})

	dataDir := t.TempDir()
	_, addr := startMirror(t, Options{NASURL: f.URL(), DataDir: dataDir, Listen: "127.0.0.1:0", Poll: 100 * time.Millisecond, Logger: testLogger()})
	waitLocalVersion(t, addr, "v1", 2*time.Second)
	waitFor(t, 2*time.Second, "precarga en marcha", func() bool {
		return f.imgCount(keys[0]) >= 1
	})

	const onDemand = 8
	statuses := make(chan int, onDemand)
	for i := 0; i < onDemand; i++ {
		key := keys[totalKeys-1-i]
		go func() {
			resp, err := testHTTP.Get(addr + "/api/biblioteca/img/240/" + key + ".jpg")
			if err != nil {
				statuses <- -1
				return
			}
			_, _ = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			statuses <- resp.StatusCode
		}()
	}
	for i := 0; i < onDemand; i++ {
		if code := <-statuses; code != http.StatusOK {
			t.Fatalf("petición al vuelo durante la precarga: HTTP %d", code)
		}
	}
	if max := f.maxImgConcurrency(); max > 4 {
		t.Fatalf("hubo %d peticiones de miniaturas simultáneas al NAS (máximo 4)", max)
	}
}

func TestNewValidaYActualRoto(t *testing.T) {
	if _, err := New(Options{NASURL: "ftp://ejemplo", DataDir: t.TempDir()}); err == nil || !strings.Contains(err.Error(), "NASURL") {
		t.Fatalf("NASURL inválido debe dar error con el campo: %v", err)
	}
	file := filepath.Join(t.TempDir(), "no-carpeta")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := New(Options{NASURL: "http://127.0.0.1:1", DataDir: file}); err == nil || !strings.Contains(err.Error(), "DataDir") {
		t.Fatalf("DataDir inválido debe dar error con el campo: %v", err)
	}

	f := newFakeNAS(t)
	f.setCatalog("v1", []fakeLibrary{}, []int{240, 480})
	f.setWeb("w1", map[string][]byte{"index.html": []byte("<html>ok</html>")})
	dataDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dataDir, "actual.json"), []byte("{roto"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, addr := startMirror(t, Options{NASURL: f.URL(), DataDir: dataDir, Listen: "127.0.0.1:0", Poll: 100 * time.Millisecond, Logger: testLogger()})
	if _, err := os.Stat(filepath.Join(dataDir, "actual.json.roto")); err != nil {
		t.Fatalf("actual.json roto debe renombrarse a actual.json.roto: %v", err)
	}
	waitLocalVersion(t, addr, "v1", 2*time.Second)
}
