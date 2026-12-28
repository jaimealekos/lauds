package espejo

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// transportFallosImagen falla solo las peticiones de miniaturas cuando
// failImage está puesto; el resto van al transporte real.
type transportFallosImagen struct {
	base      http.RoundTripper
	failImage atomic.Bool
}

func (t *transportFallosImagen) RoundTrip(req *http.Request) (*http.Response, error) {
	if t.failImage.Load() && strings.HasPrefix(req.URL.Path, "/api/biblioteca/img/") {
		return nil, errors.New("red caída simulada")
	}
	return t.base.RoundTrip(req)
}

func TestPasarelaRechazaHostYOrigenAjenos(t *testing.T) {
	f := newFakeNAS(t)
	f.setCatalog("v1", []fakeLibrary{}, []int{240, 480})
	f.setWeb("w1", map[string][]byte{"index.html": []byte("<html>web</html>")})
	_, addr := startMirror(t, Options{NASURL: f.URL(), DataDir: t.TempDir(), Listen: "127.0.0.1:0", Poll: 5 * time.Second, Logger: testLogger()})

	req, err := http.NewRequest(http.MethodGet, addr+"/api/local/status", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "evil.example:32519"
	resp, err := testHTTP.Do(req)
	if err != nil {
		t.Fatalf("GET con Host ajeno: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("Host ajeno debe dar 403 y dio HTTP %d", resp.StatusCode)
	}

	casos := []struct {
		nombre   string
		origin   string
		secFetch string
	}{
		{"Origin ajeno", "http://evil.example", ""},
		{"Sec-Fetch-Site cross-site", "", "cross-site"},
	}
	for _, caso := range casos {
		req, err := http.NewRequest(http.MethodPost, addr+"/api/biblioteca/health/delete", strings.NewReader(`{"path":"/x/a.mkv"}`))
		if err != nil {
			t.Fatal(err)
		}
		if caso.origin != "" {
			req.Header.Set("Origin", caso.origin)
		}
		if caso.secFetch != "" {
			req.Header.Set("Sec-Fetch-Site", caso.secFetch)
		}
		resp, err := testHTTP.Do(req)
		if err != nil {
			t.Fatalf("%s: %v", caso.nombre, err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("%s en POST debe dar 403 y dio HTTP %d", caso.nombre, resp.StatusCode)
		}
	}

	req, err = http.NewRequest(http.MethodPost, addr+"/api/biblioteca/health/delete", strings.NewReader(`{"path":"/x/a.mkv"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", addr)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	resp, err = testHTTP.Do(req)
	if err != nil {
		t.Fatalf("POST propio: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST del propio origen debe pasar y dio HTTP %d", resp.StatusCode)
	}
	origins, secSite := f.gatewaySecuritySnapshot()
	if len(origins) != 1 || origins[0] != "" || secSite[0] != "" {
		t.Fatalf("la pasarela no debe reenviar Origin ni Sec-Fetch-Site al NAS: origins=%v sec-site=%v", origins, secSite)
	}
}

func TestPrecargaSeReanudaTrasReinicio(t *testing.T) {
	f := newFakeNAS(t)
	f.setImageDelay(40 * time.Millisecond)
	const total = 6
	keys := make([]string, total)
	rows := make([][]any, total)
	for i := range keys {
		keys[i] = fmt.Sprintf("%020x", i+1)
		rows[i] = []any{fmt.Sprintf("m%d", i), keys[i]}
	}
	top := f.addChunk(makePackage("top", "plex:library:1", []string{"id", "img"}, rows))
	f.setCatalog("v1", []fakeLibrary{{
		ID: "plex:library:1", Name: "PELIS", Kind: "movie",
		Top: []chunkRef{{Hash: top, Rows: total}},
	}}, []int{240, 480})
	f.setWeb("w1", map[string][]byte{"index.html": []byte("<html>web</html>")})
	dataDir := t.TempDir()
	thumbPath := func(key string) string {
		return filepath.Join(dataDir, "img", "240", key[:2], key+".jpg")
	}

	m1, addr1 := startMirror(t, Options{NASURL: f.URL(), DataDir: dataDir, Listen: "127.0.0.1:0", Poll: 100 * time.Millisecond, Logger: testLogger()})
	waitLocalVersion(t, addr1, "v1", 2*time.Second)
	waitFor(t, 2*time.Second, "alguna miniatura antes de cerrar", func() bool {
		return len(keys) > 0 && m1 != nil && fileExists(thumbPath(keys[0]))
	})
	if err := m1.Close(); err != nil {
		t.Fatalf("Close 1: %v", err)
	}
	hechas := make(map[string]int)
	for _, key := range keys {
		if fileExists(thumbPath(key)) {
			hechas[key] = f.imgCount(key)
		}
	}
	if len(hechas) == 0 || len(hechas) == total {
		t.Fatalf("el corte debe pillar la precarga a medias, no %d de %d", len(hechas), total)
	}

	_, addr2 := startMirror(t, Options{NASURL: f.URL(), DataDir: dataDir, Listen: "127.0.0.1:0", Poll: 100 * time.Millisecond, Logger: testLogger()})
	waitFor(t, 4*time.Second, "todas las miniaturas tras reiniciar", func() bool {
		for _, key := range keys {
			if !fileExists(thumbPath(key)) {
				return false
			}
		}
		return true
	})
	waitLocalVersion(t, addr2, "v1", 2*time.Second)
	for key, count := range hechas {
		if got := f.imgCount(key); got != count {
			t.Fatalf("la miniatura %s ya bajada se volvió a pedir: %d → %d", key, count, got)
		}
	}
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TestPrecargaFallidaPorRedSeReanuda(t *testing.T) {
	f := newFakeNAS(t)
	const total = 3
	keys := make([]string, total)
	rows := make([][]any, total)
	for i := range keys {
		keys[i] = fmt.Sprintf("%020x", i+1)
		rows[i] = []any{fmt.Sprintf("m%d", i), keys[i]}
	}
	top := f.addChunk(makePackage("top", "plex:library:1", []string{"id", "img"}, rows))
	f.setCatalog("v1", []fakeLibrary{{
		ID: "plex:library:1", Name: "PELIS", Kind: "movie",
		Top: []chunkRef{{Hash: top, Rows: total}},
	}}, []int{240, 480})
	f.setWeb("w1", map[string][]byte{"index.html": []byte("<html>web</html>")})
	transporte := &transportFallosImagen{base: http.DefaultTransport}
	transporte.failImage.Store(true)
	cliente := &http.Client{Timeout: 3 * time.Second, Transport: transporte}
	dataDir := t.TempDir()
	_, addr := startMirror(t, Options{
		NASURL: f.URL(), DataDir: dataDir, Listen: "127.0.0.1:0",
		Poll: 80 * time.Millisecond, HTTPClient: cliente, Logger: testLogger(),
	})
	waitLocalVersion(t, addr, "v1", 2*time.Second)
	time.Sleep(150 * time.Millisecond)
	transporte.failImage.Store(false)
	waitFor(t, 4*time.Second, "miniaturas tras volver la red", func() bool {
		for _, key := range keys {
			if !fileExists(filepath.Join(dataDir, "img", "240", key[:2], key+".jpg")) {
				return false
			}
		}
		return true
	})
}

func TestMiniaturaSinDiscoSeSirveIgual(t *testing.T) {
	skipIfChmodCannotBlockWrites(t)
	f := newFakeNAS(t)
	f.setCatalog("v1", []fakeLibrary{}, []int{240, 480})
	f.setWeb("w1", map[string][]byte{"index.html": []byte("<html>web</html>")})
	dataDir := t.TempDir()
	_, addr := startMirror(t, Options{NASURL: f.URL(), DataDir: dataDir, Listen: "127.0.0.1:0", Poll: 5 * time.Second, Logger: testLogger()})
	waitLocalVersion(t, addr, "v1", 2*time.Second)

	imgRoot := filepath.Join(dataDir, "img")
	if err := os.MkdirAll(imgRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(imgRoot, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(imgRoot, 0o755) })

	key := "000000000000000000aa"
	status, _, body := httpGet(t, addr+"/api/biblioteca/img/240/"+key+".jpg")
	if status != http.StatusOK || string(body) != "JPEG:"+key {
		t.Fatalf("con disco lleno la miniatura bajada debe servirse: HTTP %d %q", status, string(body))
	}
	if st := localStatus(t, addr); !strings.Contains(st.Error, "error de disco") {
		t.Fatalf("el estado debe llevar el error de disco: %+v", st)
	}
}

func TestPrecargaSeCortaSiNoPuedeEscribir(t *testing.T) {
	skipIfChmodCannotBlockWrites(t)
	f := newFakeNAS(t)
	const total = 3
	keys := make([]string, total)
	rows := make([][]any, total)
	for i := range keys {
		keys[i] = fmt.Sprintf("%020x", i+1)
		rows[i] = []any{fmt.Sprintf("m%d", i), keys[i]}
	}
	top := f.addChunk(makePackage("top", "plex:library:1", []string{"id", "img"}, rows))
	f.setCatalog("v1", []fakeLibrary{{
		ID: "plex:library:1", Name: "PELIS", Kind: "movie",
		Top: []chunkRef{{Hash: top, Rows: total}},
	}}, []int{240, 480})
	f.setWeb("w1", map[string][]byte{"index.html": []byte("<html>web</html>")})
	dataDir := t.TempDir()
	imgRoot := filepath.Join(dataDir, "img")
	if err := os.MkdirAll(imgRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(imgRoot, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(imgRoot, 0o755) })

	_, addr := startMirror(t, Options{NASURL: f.URL(), DataDir: dataDir, Listen: "127.0.0.1:0", Poll: 100 * time.Millisecond, Logger: testLogger()})
	waitLocalVersion(t, addr, "v1", 2*time.Second)
	waitFor(t, 2*time.Second, "primer intento de miniatura", func() bool {
		return f.imgCount(keys[0]) >= 1
	})
	time.Sleep(150 * time.Millisecond)
	for _, key := range keys[1:] {
		if got := f.imgCount(key); got != 0 {
			t.Fatalf("la precarga debe cortarse al fallar el disco y pidió %s %d veces", key, got)
		}
	}
}

func TestCambioSoloWebConservaPaqueteAnterior(t *testing.T) {
	f := newFakeNAS(t)
	chunk1 := f.addChunk(makePackage("top", "plex:library:1", []string{"id"}, [][]any{{"v1"}}))
	chunk2 := f.addChunk(makePackage("top", "plex:library:1", []string{"id"}, [][]any{{"v2"}}))
	f.setCatalog("v1", []fakeLibrary{{
		ID: "plex:library:1", Name: "PELIS", Kind: "movie",
		Top: []chunkRef{{Hash: chunk1, Rows: 1}},
	}}, []int{240, 480})
	f.setWeb("w1", map[string][]byte{"index.html": []byte("<html>web v1</html>")})
	dataDir := t.TempDir()
	_, addr := startMirror(t, Options{NASURL: f.URL(), DataDir: dataDir, Listen: "127.0.0.1:0", Poll: 100 * time.Millisecond, Logger: testLogger()})
	waitLocalVersion(t, addr, "v1", 2*time.Second)

	f.setCatalog("v2", []fakeLibrary{{
		ID: "plex:library:1", Name: "PELIS", Kind: "movie",
		Top: []chunkRef{{Hash: chunk2, Rows: 1}},
	}}, []int{240, 480})
	waitLocalVersion(t, addr, "v2", 3*time.Second)

	f.setWeb("w2", map[string][]byte{"index.html": []byte("<html>web v2</html>")})
	waitFor(t, 3*time.Second, "web v2 aplicada", func() bool {
		return localStatus(t, addr).Web == "w2"
	})
	status, _, _ := httpGet(t, addr+"/api/biblioteca/sync/chunk/"+chunk1)
	if status != http.StatusOK {
		t.Fatalf("un cambio solo de web no debe perder el paquete de la versión anterior: HTTP %d", status)
	}
	if !fileExists(filepath.Join(dataDir, "objetos", chunk1[:2], chunk1)) {
		t.Fatalf("el objeto %s de la versión anterior se borró al cambiar solo la web", chunk1)
	}
}

func TestEstadoSSELlevaElVigente(t *testing.T) {
	f := newFakeNAS(t)
	f.setCatalog("v1", []fakeLibrary{}, []int{240, 480})
	f.setWeb("w1", map[string][]byte{"index.html": []byte("<html>web</html>")})
	m, addr := startMirror(t, Options{NASURL: f.URL(), DataDir: t.TempDir(), Listen: "127.0.0.1:0", Poll: 5 * time.Second, Logger: testLogger()})
	waitLocalVersion(t, addr, "v1", 2*time.Second)
	sse := openSSE(t, addr+"/api/local/events")

	m.mu.Lock()
	m.status.Error = "estado vigente"
	m.mu.Unlock()
	m.broadcastEstado()

	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	for {
		select {
		case msg, ok := <-sse.ch:
			if !ok {
				t.Fatal("SSE local cerrado esperando el estado vigente")
			}
			if msg.event == "estado" && strings.Contains(msg.data, "estado vigente") {
				return
			}
		case <-timer.C:
			t.Fatal("no llegó por SSE el estado vigente")
		}
	}
}

func TestFalloMiniaturaNoMarcaSinConexion(t *testing.T) {
	f := newFakeNAS(t)
	f.setCatalog("v1", []fakeLibrary{}, []int{240, 480})
	f.setWeb("w1", map[string][]byte{"index.html": []byte("<html>web</html>")})
	transporte := &transportFallosImagen{base: http.DefaultTransport}
	cliente := &http.Client{Timeout: 3 * time.Second, Transport: transporte}
	_, addr := startMirror(t, Options{
		NASURL: f.URL(), DataDir: t.TempDir(), Listen: "127.0.0.1:0",
		Poll: 5 * time.Second, HTTPClient: cliente, Logger: testLogger(),
	})
	waitLocalVersion(t, addr, "v1", 2*time.Second)
	waitFor(t, 2*time.Second, "estado conectado", func() bool {
		return localStatus(t, addr).NAS == "conectado"
	})

	transporte.failImage.Store(true)
	status, _, _ := httpGet(t, addr+"/api/biblioteca/img/240/000000000000000000aa.jpg")
	if status != http.StatusNotFound {
		t.Fatalf("miniatura sin red debe dar 404 y dio HTTP %d", status)
	}
	st := localStatus(t, addr)
	if st.NAS != "conectado" || st.Error != "" {
		t.Fatalf("un fallo de miniatura no debe tocar el estado de contacto: %+v", st)
	}
}

func TestRecordContactSuccessLimpiaError(t *testing.T) {
	m, err := New(Options{NASURL: "http://127.0.0.1:1", DataDir: t.TempDir(), Logger: testLogger()})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	m.updateStatus(func(s *status) {
		s.NAS = "sin_conexion"
		s.Error = "no se puede llegar al NAS"
	})
	m.recordContactSuccess()
	st := m.currentStatus()
	if st.NAS != "conectado" || st.Error != "" {
		t.Fatalf("tras recuperar el contacto debe quedar conectado y sin error: %+v", st)
	}
}

func TestObjetoAusenteNoReintenta(t *testing.T) {
	f := newFakeNAS(t)
	m, err := New(Options{NASURL: f.URL(), DataDir: t.TempDir(), Listen: "127.0.0.1:0", Logger: testLogger()})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	missing := strings.Repeat("cd", 32)
	start := time.Now()
	err = m.fetchObject(context.Background(), missing, false)
	elapsed := time.Since(start)
	var gone *objectGoneError
	if !errors.As(err, &gone) {
		t.Fatalf("un 404 debe ser objectGoneError y llegó %v", err)
	}
	if elapsed >= time.Second {
		t.Fatalf("un 404 no debe esperar reintentos; tardó %v", elapsed)
	}
	if got := f.chunkCount(missing); got != 1 {
		t.Fatalf("un 404 debe pedirse una sola vez y se pidió %d", got)
	}
}

func TestSSECaidoNoMarcaSinConexionSiSondea(t *testing.T) {
	f := newFakeNAS(t)
	f.setSSEDown(true)
	top := f.addChunk(makePackage("top", "plex:library:1", []string{"id"}, [][]any{{"m1"}}))
	f.setCatalog("v1", []fakeLibrary{{
		ID: "plex:library:1", Name: "PELIS", Kind: "movie",
		Top: []chunkRef{{Hash: top, Rows: 1}},
	}}, []int{240, 480})
	f.setWeb("w1", map[string][]byte{"index.html": []byte("<html>web</html>")})
	_, addr := startMirror(t, Options{NASURL: f.URL(), DataDir: t.TempDir(), Listen: "127.0.0.1:0", Poll: 5 * time.Second, Logger: testLogger()})
	waitLocalVersion(t, addr, "v1", 2*time.Second)
	time.Sleep(1500 * time.Millisecond)
	st := localStatus(t, addr)
	if st.NAS != "conectado" || st.Error != "" {
		t.Fatalf("con el SSE caído pero el sondeo funcionando debe seguir conectado: %+v", st)
	}
}

func TestEstadoInicialSincronizando(t *testing.T) {
	m, err := New(Options{NASURL: "http://127.0.0.1:1", DataDir: t.TempDir(), Logger: testLogger()})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if st := m.currentStatus(); st.NAS != "sincronizando" {
		t.Fatalf("el estado inicial debe ser sincronizando y fue %q", st.NAS)
	}
}

func TestReponeObjetosQueFaltanEnDisco(t *testing.T) {
	f := newFakeNAS(t)
	top := f.addChunk(makePackage("top", "plex:library:1", []string{"id"}, [][]any{{"m1"}}))
	f.setCatalog("v1", []fakeLibrary{{
		ID: "plex:library:1", Name: "PELIS", Kind: "movie",
		Top: []chunkRef{{Hash: top, Rows: 1}},
	}}, []int{240, 480})
	f.setWeb("w1", map[string][]byte{"index.html": []byte("<html>web</html>")})
	dataDir := t.TempDir()
	m1, addr1 := startMirror(t, Options{NASURL: f.URL(), DataDir: dataDir, Listen: "127.0.0.1:0", Poll: 100 * time.Millisecond, Logger: testLogger()})
	waitLocalVersion(t, addr1, "v1", 2*time.Second)
	objPath := filepath.Join(dataDir, "objetos", top[:2], top)
	waitFor(t, 2*time.Second, "objeto inicial en disco", func() bool { return fileExists(objPath) })
	antes := f.chunkCount(top)
	if err := m1.Close(); err != nil {
		t.Fatalf("Close 1: %v", err)
	}
	if err := os.Remove(objPath); err != nil {
		t.Fatal(err)
	}

	_, addr2 := startMirror(t, Options{NASURL: f.URL(), DataDir: dataDir, Listen: "127.0.0.1:0", Poll: 100 * time.Millisecond, Logger: testLogger()})
	waitLocalVersion(t, addr2, "v1", 2*time.Second)
	waitFor(t, 3*time.Second, "objeto repuesto en disco", func() bool { return fileExists(objPath) })
	if got := f.chunkCount(top); got != antes+1 {
		t.Fatalf("el objeto que faltaba debe bajarse una vez al arrancar: %d → %d", antes, got)
	}
}

func TestCleanTempsConservaLosTemporalesRecientes(t *testing.T) {
	dir := t.TempDir()
	viejo := filepath.Join(dir, "viejo.tmp")
	nuevo := filepath.Join(dir, "nuevo.tmp")
	if err := os.WriteFile(viejo, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(nuevo, []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}
	ahora := time.Now()
	arton := ahora.Add(-time.Hour)
	if err := os.Chtimes(viejo, arton, arton); err != nil {
		t.Fatal(err)
	}
	futuro := ahora.Add(time.Minute)
	if err := os.Chtimes(nuevo, futuro, futuro); err != nil {
		t.Fatal(err)
	}
	m := &Mirror{opts: Options{DataDir: dir}, logger: testLogger(), startedAt: ahora}
	m.cleanTemps()
	if _, err := os.Stat(viejo); !os.IsNotExist(err) {
		t.Fatalf("el temporal viejo debe borrarse: %v", err)
	}
	if _, err := os.Stat(nuevo); err != nil {
		t.Fatalf("el temporal posterior al arranque no debe borrarse: %v", err)
	}
}

// skipIfChmodCannotBlockWrites salta las pruebas que simulan un disco sin
// escritura con chmod 0555: en Windows chmod no quita el permiso de escribir
// en una carpeta, así que la simulación no fallaría.
func skipIfChmodCannotBlockWrites(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("chmod 0555 no impide escribir en una carpeta de Windows")
	}
}

func TestIndiceDiceSuVersionDeWeb(t *testing.T) {
	f := newFakeNAS(t)
	f.setCatalog("v1", nil, nil)
	f.setWeb("w1", map[string][]byte{"index.html": []byte("<html></html>"), "app.js": []byte("1")})
	_, addr := startMirror(t, Options{NASURL: f.URL(), DataDir: t.TempDir(), Listen: "127.0.0.1:0", Poll: 100 * time.Millisecond, Logger: testLogger()})
	waitFor(t, 3*time.Second, "web w1 aplicada", func() bool { return localStatus(t, addr).Web == "w1" })
	for ruta, esperada := range map[string]string{"/": `web;desc="w1"`, "/ajustes": `web;desc="w1"`, "/app.js": ""} {
		resp, err := http.Get(addr + ruta)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if obtenida := resp.Header.Get("Server-Timing"); obtenida != esperada {
			t.Errorf("Server-Timing de %s = %q, se esperaba %q", ruta, obtenida, esperada)
		}
	}
}
