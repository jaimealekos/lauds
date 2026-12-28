package medios

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"lauds/modules/lauds/servidor/carpetas"
	"lauds/modules/lauds/servidor/plex"
)

// ficherosDePrueba resuelve la parte con la función que diga la prueba y cuenta
// las llamadas, para comprobar la re-resolución.
type ficherosDePrueba struct {
	mu       sync.Mutex
	resolver func() (string, bool)
	llamadas int
}

// FicheroDeParteEnServidor delega en la resolución de la prueba.
func (f *ficherosDePrueba) FicheroDeParteEnServidor(plex.Servidor, string) (string, bool) {
	f.mu.Lock()
	f.llamadas++
	f.mu.Unlock()
	return f.resolver()
}

// contar devuelve cuántas veces se pidió la parte.
func (f *ficherosDePrueba) contar() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.llamadas
}

// fuenteDePares arma el traductor que usará la reproducción directa.
func fuenteDePares(pares ...carpetas.Par) carpetas.Fuente {
	return carpetas.Fuente(func() carpetas.Traductor { return carpetas.Nuevo(pares) })
}

// entornoDirecto monta el entorno con reproducción directa: el Plex falso, la
// resolución de la parte y los pares de rutas.
func entornoDirecto(t *testing.T, manejador func(http.ResponseWriter, *http.Request), resolver func() (string, bool), pares ...carpetas.Par) (*entorno, *ficherosDePrueba) {
	t.Helper()
	e := nuevoEntorno(t, manejador)
	f := &ficherosDePrueba{resolver: resolver}
	e.rutas.Ficheros = f
	e.rutas.Traductor = fuenteDePares(pares...)
	return e, f
}

// servirPlex responde a cualquier petición con ese cuerpo, como el reenvío.
func servirPlex(cuerpo string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		io.WriteString(w, cuerpo)
	}
}

// crearFichero escribe el contenido en la ruta, creando su carpeta.
func crearFichero(t *testing.T, ruta string, contenido []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(ruta), 0o755); err != nil {
		t.Fatalf("no se pudo crear la carpeta de %s: %v", ruta, err)
	}
	if err := os.WriteFile(ruta, contenido, 0o600); err != nil {
		t.Fatalf("no se pudo escribir %s: %v", ruta, err)
	}
}

// escritorConGancho es un ResponseWriter que guarda el cuerpo y llama a gancho
// una sola vez, antes de la primera escritura.
type escritorConGancho struct {
	cabeceras http.Header
	cuerpo    bytes.Buffer
	estado    int
	gancho    func()
}

func (e *escritorConGancho) Header() http.Header { return e.cabeceras }

func (e *escritorConGancho) WriteHeader(estado int) {
	if e.estado == 0 {
		e.estado = estado
	}
}

func (e *escritorConGancho) Write(p []byte) (int, error) {
	if e.estado == 0 {
		e.estado = http.StatusOK
	}
	if e.gancho != nil {
		gancho := e.gancho
		e.gancho = nil
		gancho()
	}
	return e.cuerpo.Write(p)
}

// peticionDeAudio arma la petición con la sesión de prueba.
func peticionDeAudio() *http.Request {
	req := httptest.NewRequest("GET", queryAudio, nil)
	req.Header.Set("Cookie", "gbsid=sesion-de-prueba")
	return req
}

// TestDirectoRangos comprueba el rango inicial, el medio, el final y el
// inválido (416) servidos desde el fichero, sin tocar Plex.
func TestDirectoRangos(t *testing.T) {
	contenido := make([]byte, 1000)
	for i := range contenido {
		contenido[i] = byte(i)
	}
	casos := []struct {
		nombre       string
		rango        string
		estado       int
		inicio       int
		fin          int
		contentRange string
	}{
		{"inicial", "bytes=0-9", http.StatusPartialContent, 0, 10, "bytes 0-9/1000"},
		{"medio", "bytes=100-199", http.StatusPartialContent, 100, 200, "bytes 100-199/1000"},
		{"final", "bytes=-10", http.StatusPartialContent, 990, 1000, "bytes 990-999/1000"},
		{"inválido", "bytes=2000-3000", http.StatusRequestedRangeNotSatisfiable, 0, 0, "bytes */1000"},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			biblioteca := t.TempDir()
			ruta := filepath.Join(biblioteca, "Disco", "pista.flac")
			crearFichero(t, ruta, contenido)
			e, _ := entornoDirecto(t, servirPlex("plex"), func() (string, bool) { return ruta, true },
				carpetas.Par{Plex: "/m", Local: biblioteca})

			rec := pedirConCabeceras(e, queryAudio, map[string][]string{"Range": {caso.rango}})
			if rec.Code != caso.estado {
				t.Fatalf("estado = %d, se esperaba %d (cuerpo %q)", rec.Code, caso.estado, rec.Body.String())
			}
			if caso.estado == http.StatusPartialContent {
				if obtenido := rec.Body.Bytes(); !bytes.Equal(obtenido, contenido[caso.inicio:caso.fin]) {
					t.Errorf("cuerpo = %v, se esperaban los bytes %d-%d", obtenido, caso.inicio, caso.fin)
				}
				if cr := rec.Header().Get("Content-Range"); cr != caso.contentRange {
					t.Errorf("Content-Range = %q, se esperaba %q", cr, caso.contentRange)
				}
				if ar := rec.Header().Get("Accept-Ranges"); ar != "bytes" {
					t.Errorf("Accept-Ranges = %q", ar)
				}
				if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
					t.Errorf("Cache-Control = %q", cc)
				}
				if v := rec.Header().Get("X-Content-Type-Options"); v != "nosniff" {
					t.Errorf("X-Content-Type-Options = %q", v)
				}
				tipo := rec.Header().Get("Content-Type")
				if !strings.HasPrefix(tipo, "audio/") && tipo != tipoBinario {
					t.Errorf("Content-Type = %q", tipo)
				}
			} else if cr := rec.Header().Get("Content-Range"); cr != caso.contentRange {
				t.Errorf("Content-Range = %q, se esperaba %q", cr, caso.contentRange)
			}
			if n := e.plex.contar(); n != 0 {
				t.Errorf("peticiones a Plex = %d, se esperaban 0", n)
			}
		})
	}
}

// TestDirectoFueraDePares comprueba que una ruta fuera de los pares se reenvía
// a Plex y se apunta el fallo de la guarda.
func TestDirectoFueraDePares(t *testing.T) {
	biblioteca := t.TempDir()
	fuera := filepath.Join(t.TempDir(), "fuera.flac")
	crearFichero(t, fuera, []byte("no debería servirse"))
	e, _ := entornoDirecto(t, servirPlex("plex"), func() (string, bool) { return fuera, true },
		carpetas.Par{Plex: "/m", Local: biblioteca})

	rec := e.pedir("GET", queryAudio, "sesion-de-prueba")
	if rec.Code != http.StatusOK || rec.Body.String() != "plex" {
		t.Fatalf("estado = %d, cuerpo = %q; se esperaba el reenvío a Plex", rec.Code, rec.Body.String())
	}
	if n := e.plex.contar(); n != 1 {
		t.Errorf("peticiones a Plex = %d, se esperaba 1", n)
	}
	linea := "[audio] directo no disponible para " + rutaAudio + ": "
	if registro := e.registro.String(); !strings.Contains(registro, linea) || !strings.Contains(registro, "se pide a Plex") {
		t.Errorf("falta el registro del fallo de guarda: %q", registro)
	}
}

// TestDirectoEnlaceSimbólico comprueba que un enlace que sale de la biblioteca
// se reenvía a Plex, aunque su nombre esté dentro.
func TestDirectoEnlaceSimbólico(t *testing.T) {
	biblioteca := t.TempDir()
	fuera := filepath.Join(t.TempDir(), "fuera.flac")
	crearFichero(t, fuera, []byte("no debería servirse"))
	enlace := filepath.Join(biblioteca, "Disco", "enlace.flac")
	if err := os.MkdirAll(filepath.Dir(enlace), 0o755); err != nil {
		t.Fatalf("no se pudo crear la carpeta del enlace: %v", err)
	}
	if err := os.Symlink(fuera, enlace); err != nil {
		t.Skipf("no se pueden crear enlaces simbólicos aquí: %v", err)
	}
	e, _ := entornoDirecto(t, servirPlex("plex"), func() (string, bool) { return enlace, true },
		carpetas.Par{Plex: "/m", Local: biblioteca})

	rec := e.pedir("GET", queryAudio, "sesion-de-prueba")
	if rec.Code != http.StatusOK || rec.Body.String() != "plex" {
		t.Fatalf("estado = %d, cuerpo = %q; se esperaba el reenvío a Plex", rec.Code, rec.Body.String())
	}
	if registro := e.registro.String(); !strings.Contains(registro, "[audio] directo no disponible para "+rutaAudio+": ") {
		t.Errorf("falta el registro del fallo de guarda: %q", registro)
	}
}

// TestDirectoParteDesconocida comprueba que una parte que el índice no conoce se
// reenvía a Plex sin ruido en el registro.
func TestDirectoParteDesconocida(t *testing.T) {
	e, f := entornoDirecto(t, servirPlex("plex"), func() (string, bool) { return "", false },
		carpetas.Par{Plex: "/m", Local: t.TempDir()})

	rec := e.pedir("GET", queryAudio, "sesion-de-prueba")
	if rec.Code != http.StatusOK || rec.Body.String() != "plex" {
		t.Fatalf("estado = %d, cuerpo = %q; se esperaba el reenvío a Plex", rec.Code, rec.Body.String())
	}
	if n := e.plex.contar(); n != 1 {
		t.Errorf("peticiones a Plex = %d, se esperaba 1", n)
	}
	if registro := e.registro.String(); strings.Contains(registro, "[audio]") {
		t.Errorf("no debería registrarse nada: %q", registro)
	}
	if f.contar() != 1 {
		t.Errorf("llamadas al índice = %d, se esperaba 1", f.contar())
	}
}

// TestDirectoSinPares comprueba que sin pares configurados se reenvía a Plex sin
// consultar siquiera al índice.
func TestDirectoSinPares(t *testing.T) {
	e, f := entornoDirecto(t, servirPlex("plex"), func() (string, bool) {
		t.Error("no se debería resolver la parte sin pares")
		return "", false
	})

	rec := e.pedir("GET", queryAudio, "sesion-de-prueba")
	if rec.Code != http.StatusOK || rec.Body.String() != "plex" {
		t.Fatalf("estado = %d, cuerpo = %q; se esperaba el reenvío a Plex", rec.Code, rec.Body.String())
	}
	if f.contar() != 0 {
		t.Errorf("llamadas al índice = %d, se esperaban 0", f.contar())
	}
	if registro := e.registro.String(); strings.Contains(registro, "[audio]") {
		t.Errorf("no debería registrarse nada: %q", registro)
	}
}

// TestDirectoReResuelveAlMoverse comprueba que, si la carpeta se mueve a mitad
// de la lectura, la ruta se vuelve a resolver y el audio sigue entero.
func TestDirectoReResuelveAlMoverse(t *testing.T) {
	biblioteca := t.TempDir()
	disco := filepath.Join(biblioteca, "Disco")
	nuevo := filepath.Join(biblioteca, "Nuevo")
	contenido := bytes.Repeat([]byte("0123456789abcdef"), 160000) // 2,5 MiB: más de un búfer
	crearFichero(t, filepath.Join(disco, "pista.flac"), contenido)

	var mu sync.Mutex
	carpeta := disco
	resolver := func() (string, bool) {
		mu.Lock()
		defer mu.Unlock()
		return filepath.Join(carpeta, "pista.flac"), true
	}
	e, f := entornoDirecto(t, servirPlex("plex"), resolver,
		carpetas.Par{Plex: "/m", Local: biblioteca})

	escritor := &escritorConGancho{cabeceras: make(http.Header), gancho: func() {
		if err := os.Rename(disco, nuevo); err != nil {
			t.Fatalf("no se pudo mover la carpeta a mitad de la lectura: %v", err)
		}
		mu.Lock()
		carpeta = nuevo
		mu.Unlock()
	}}
	if err := e.rutas.servirAudio(escritor, peticionDeAudio(), rutaAudio); err != nil {
		t.Fatalf("servirAudio devolvió error: %v", err)
	}
	if escritor.estado != http.StatusOK {
		t.Fatalf("estado = %d, cuerpo = %q", escritor.estado, escritor.cuerpo.String())
	}
	if !bytes.Equal(escritor.cuerpo.Bytes(), contenido) {
		t.Errorf("cuerpo de %d bytes, se esperaban %d", escritor.cuerpo.Len(), len(contenido))
	}
	if f.contar() < 2 {
		t.Errorf("llamadas al índice = %d, se esperaba volver a resolver", f.contar())
	}
	if registro := e.registro.String(); strings.Contains(registro, "[audio]") {
		t.Errorf("no debería registrarse nada: %q", registro)
	}
}

// TestDirectoNoRetieneLaCarpeta comprueba que el lector cierra el fichero tras
// cada lectura: la carpeta se puede renombrar a mitad.
func TestDirectoNoRetieneLaCarpeta(t *testing.T) {
	biblioteca := t.TempDir()
	disco := filepath.Join(biblioteca, "Disco")
	nuevo := filepath.Join(biblioteca, "Nuevo")
	contenido := []byte("0123456789")
	crearFichero(t, filepath.Join(disco, "pista.flac"), contenido)
	e, _ := entornoDirecto(t, servirPlex("plex"), func() (string, bool) {
		return filepath.Join(disco, "pista.flac"), true
	}, carpetas.Par{Plex: "/m", Local: biblioteca})

	escritor := &escritorConGancho{cabeceras: make(http.Header), gancho: func() {
		if err := os.Rename(disco, nuevo); err != nil {
			t.Errorf("la carpeta sigue retenida por el lector: %v", err)
		}
	}}
	if err := e.rutas.servirAudio(escritor, peticionDeAudio(), rutaAudio); err != nil {
		t.Fatalf("servirAudio devolvió error: %v", err)
	}
	if escritor.estado != http.StatusOK || !bytes.Equal(escritor.cuerpo.Bytes(), contenido) {
		t.Errorf("estado = %d, cuerpo = %q", escritor.estado, escritor.cuerpo.String())
	}
}

// TestDirectoTipo comprueba que el tipo sale de la extensión y pasa por el mismo
// filtro que lo que manda Plex.
func TestDirectoTipo(t *testing.T) {
	if tipo := tipoDirecto("/m/pista.html"); tipo != tipoBinario {
		t.Errorf("tipo de .html = %q, se esperaba %q", tipo, tipoBinario)
	}
	tipo := tipoDirecto("/m/pista.flac")
	if !strings.HasPrefix(tipo, "audio/") && tipo != tipoBinario {
		t.Errorf("tipo de .flac = %q", tipo)
	}
	if tipo := tipoDirecto("/m/sin-extension"); tipo != tipoBinario && !strings.HasPrefix(tipo, "audio/") {
		t.Errorf("tipo sin extensión = %q", tipo)
	}
}

// TestDirectoSinFicheros comprueba que sin resolver ni traductor (el montaje de
// antes) todo sigue el reenvío a Plex.
func TestDirectoSinFicheros(t *testing.T) {
	e := nuevoEntorno(t, servirPlex("plex"))
	rec := e.pedir("GET", queryAudio, "sesion-de-prueba")
	if rec.Code != http.StatusOK || rec.Body.String() != "plex" {
		t.Fatalf("estado = %d, cuerpo = %q", rec.Code, rec.Body.String())
	}
	if registro := e.registro.String(); strings.Contains(registro, "[audio]") {
		t.Errorf("no debería registrarse nada: %q", registro)
	}
}

// TestDirectoRangoMultiple comprueba que un rango múltiple también se sirve
// desde el fichero (multipart/byteranges).
func TestDirectoRangoMultiple(t *testing.T) {
	contenido := make([]byte, 1000)
	for i := range contenido {
		contenido[i] = byte(i)
	}
	biblioteca := t.TempDir()
	ruta := filepath.Join(biblioteca, "pista.flac")
	crearFichero(t, ruta, contenido)
	e, _ := entornoDirecto(t, servirPlex("plex"), func() (string, bool) { return ruta, true },
		carpetas.Par{Plex: "/m", Local: biblioteca})

	rec := pedirConCabeceras(e, queryAudio, map[string][]string{"Range": {"bytes=0-1, 5-6"}})
	if rec.Code != http.StatusPartialContent {
		t.Fatalf("estado = %d (%q)", rec.Code, rec.Body.String())
	}
	if tipo := rec.Header().Get("Content-Type"); !strings.HasPrefix(tipo, "multipart/byteranges") {
		t.Errorf("Content-Type = %q, se esperaba multipart/byteranges", tipo)
	}
	cuerpo := rec.Body.String()
	if !strings.Contains(cuerpo, "\x00\x01") || !strings.Contains(cuerpo, "\x05\x06") {
		t.Errorf("el cuerpo no trae los dos rangos: %q", cuerpo)
	}
	if n := e.plex.contar(); n != 0 {
		t.Errorf("peticiones a Plex = %d, se esperaban 0", n)
	}
}

// contenidoGrande da 2,5 MiB distinguibles byte a byte: más de un búfer.
func contenidoGrande() []byte {
	contenido := make([]byte, 5*trozoLectura/2)
	for i := range contenido {
		contenido[i] = byte(i * 7 % 251)
	}
	return contenido
}

// TestDirectoRangoQueCruzaElBufer pide un rango que empieza en un trozo y acaba
// en el siguiente.
func TestDirectoRangoQueCruzaElBufer(t *testing.T) {
	biblioteca := t.TempDir()
	fichero := filepath.Join(biblioteca, "Disco", "pista.flac")
	contenido := contenidoGrande()
	crearFichero(t, fichero, contenido)
	e, _ := entornoDirecto(t, servirPlex("plex"), func() (string, bool) { return fichero, true },
		carpetas.Par{Plex: "/m", Local: biblioteca})

	inicio, fin := trozoLectura-1000, trozoLectura+999
	req := peticionDeAudio()
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", inicio, fin))
	w := httptest.NewRecorder()
	if err := e.rutas.servirAudio(w, req, rutaAudio); err != nil {
		t.Fatalf("servirAudio devolvió error: %v", err)
	}
	if w.Code != http.StatusPartialContent {
		t.Fatalf("estado = %d, se esperaba 206", w.Code)
	}
	if !bytes.Equal(w.Body.Bytes(), contenido[inicio:fin+1]) {
		t.Errorf("el rango que cruza el búfer no coincide con el fichero (%d bytes)", w.Body.Len())
	}
}

// TestLectorDirectoBuscaAtras lee más allá del primer trozo y vuelve atrás: el
// búfer no debe servir datos de otro desplazamiento.
func TestLectorDirectoBuscaAtras(t *testing.T) {
	fichero := filepath.Join(t.TempDir(), "pista.flac")
	contenido := contenidoGrande()
	crearFichero(t, fichero, contenido)
	l := &lectorDirecto{ruta: fichero, tamano: int64(len(contenido)),
		resolver: func() (string, error) { return fichero, nil }}

	for _, desde := range []int64{2 * trozoLectura, 10, trozoLectura + 5, 0} {
		if _, err := l.Seek(desde, io.SeekStart); err != nil {
			t.Fatalf("Seek(%d): %v", desde, err)
		}
		datos := make([]byte, 100)
		if _, err := io.ReadFull(l, datos); err != nil {
			t.Fatalf("lectura desde %d: %v", desde, err)
		}
		if !bytes.Equal(datos, contenido[desde:desde+100]) {
			t.Errorf("lectura desde %d no coincide con el fichero", desde)
		}
	}
}

// TestLectorDirectoFicheroQueEncoge sirve lo que queda si el fichero se acorta
// después de medirlo y apunta el corte.
func TestLectorDirectoFicheroQueEncoge(t *testing.T) {
	fichero := filepath.Join(t.TempDir(), "pista.flac")
	contenido := contenidoGrande()
	crearFichero(t, fichero, contenido[:trozoLectura+10])
	l := &lectorDirecto{ruta: fichero, tamano: int64(len(contenido)),
		resolver: func() (string, error) { return fichero, nil }}

	leido, err := io.ReadAll(l)
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	if !bytes.Equal(leido, contenido[:trozoLectura+10]) {
		t.Errorf("leídos %d bytes, se esperaban los %d que quedan", len(leido), trozoLectura+10)
	}
	if l.err != io.EOF {
		t.Errorf("error apuntado = %v, se esperaba io.EOF", l.err)
	}
}

// TestDirectoCarpetaVaAPlex: si la parte resuelve a una carpeta, no es un
// fichero regular y se reenvía a Plex sin ruido.
func TestDirectoCarpetaVaAPlex(t *testing.T) {
	biblioteca := t.TempDir()
	carpeta := filepath.Join(biblioteca, "Disco")
	if err := os.MkdirAll(carpeta, 0o755); err != nil {
		t.Fatal(err)
	}
	e, _ := entornoDirecto(t, servirPlex("plex"), func() (string, bool) { return carpeta, true },
		carpetas.Par{Plex: "/m", Local: biblioteca})
	w := httptest.NewRecorder()
	if err := e.rutas.servirAudio(w, peticionDeAudio(), rutaAudio); err != nil {
		t.Fatalf("servirAudio devolvió error: %v", err)
	}
	if w.Body.String() != "plex" {
		t.Errorf("cuerpo = %q, se esperaba el reenvío a Plex", w.Body.String())
	}
	if registro := e.registro.String(); strings.Contains(registro, "[audio]") {
		t.Errorf("no debería registrarse nada: %q", registro)
	}
}
