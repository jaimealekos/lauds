package origen

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/radio/tramas"
)

// Longitudes y metaint de los flujos de prueba.
const (
	longitudMP3   = 417
	longitudAAC   = 100
	metaintPrueba = 16000
)

// Criterio 1: MP3 con icy-metaint, icy-name, icy-br y un título. Abrir da
// Nombre y Kbps; Siguiente entrega el título y tramas MP3 sin metadatos.
func TestAbrirMP3ConICY(t *testing.T) {
	audio := audioMP3(2 * metaintPrueba)
	flujo := append(append([]byte{}, audio[:metaintPrueba]...), metadatosICY("Grupo - Tema")...)
	flujo = append(flujo, audio[metaintPrueba:]...)

	meta := make(chan string, 1)
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		meta <- r.Header.Get("Icy-MetaData")
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Header().Set("icy-metaint", "16000")
		w.Header().Set("icy-name", "Radio Prueba")
		w.Header().Set("icy-br", "128")
		w.Write(flujo)
	}))
	defer servidor.Close()

	f, err := Abrir(context.Background(), servidor.Client(), servidor.URL+"/directo")
	if err != nil {
		t.Fatalf("Abrir devolvió %v", err)
	}
	defer f.Cerrar()

	if got := <-meta; got != "1" {
		t.Errorf("Icy-MetaData = %q, se esperaba 1", got)
	}
	if f.Nombre != "Radio Prueba" {
		t.Errorf("Nombre = %q, se esperaba Radio Prueba", f.Nombre)
	}
	if f.Kbps != 128 {
		t.Errorf("Kbps = %d, se esperaba 128", f.Kbps)
	}
	if f.Codec() != tramas.MP3 {
		t.Errorf("Codec = %q, se esperaba MP3", f.Codec())
	}
	if f.HLS {
		t.Errorf("HLS = true en un flujo directo")
	}

	var titulos []string
	var audioLeido []byte
	tramasLeidas := 0
	for _, el := range leerFlujo(t, f, 5*time.Second) {
		if el.Titulo != "" {
			titulos = append(titulos, el.Titulo)
		}
		if el.Trama != nil {
			tramasLeidas++
			audioLeido = append(audioLeido, el.Trama.Datos...)
		}
	}
	if tramasLeidas == 0 {
		t.Fatalf("no se entregó ninguna trama MP3")
	}
	if len(titulos) == 0 || titulos[0] != "Grupo - Tema" {
		t.Errorf("títulos = %q, se esperaba [Grupo - Tema]", titulos)
	}
	if bytes.Contains(audioLeido, []byte("StreamTitle")) {
		t.Errorf("el audio entregado lleva bytes de metadatos ICY")
	}
}

// Criterio 2: un .pls abre el stream al que apunta.
func TestAbrirPLS(t *testing.T) {
	servidor := servidorListas(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "[playlist]\nNumberOfEntries=1\nFile1=http://%s/stream\n", r.Host)
	})
	defer servidor.Close()

	f, err := Abrir(context.Background(), servidor.Client(), servidor.URL+"/lista.pls")
	if err != nil {
		t.Fatalf("Abrir devolvió %v", err)
	}
	defer f.Cerrar()
	if f.Codec() != tramas.MP3 {
		t.Errorf("Codec = %q, se esperaba MP3", f.Codec())
	}
}

// Criterio 2: un .m3u con la primera URL 404 abre la segunda.
func TestAbrirM3USaltaLaPrimera(t *testing.T) {
	servidor := servidorListas(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "http://%s/noexiste\nhttp://%s/stream\n", r.Host, r.Host)
	})
	defer servidor.Close()

	f, err := Abrir(context.Background(), servidor.Client(), servidor.URL+"/lista.m3u")
	if err != nil {
		t.Fatalf("Abrir devolvió %v", err)
	}
	defer f.Cerrar()
	if f.Codec() != tramas.MP3 {
		t.Errorf("Codec = %q, se esperaba MP3", f.Codec())
	}
}

// Criterio 3: una lista HLS da HLS=true, codec AAC y tramas.
func TestAbrirHLS(t *testing.T) {
	aac := audioAAC(4)
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/lista.m3u8":
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			fmt.Fprint(w, "#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXTINF:4.0,\naudio.aac\n#EXT-X-ENDLIST\n")
		case "/audio.aac":
			w.Write(aac)
		default:
			http.NotFound(w, r)
		}
	}))
	defer servidor.Close()

	f, err := Abrir(context.Background(), servidor.Client(), servidor.URL+"/lista.m3u8")
	if err != nil {
		t.Fatalf("Abrir devolvió %v", err)
	}
	defer f.Cerrar()
	if !f.HLS {
		t.Errorf("HLS = false en una lista HLS")
	}
	if f.Codec() != tramas.AAC {
		t.Errorf("Codec = %q, se esperaba AAC", f.Codec())
	}

	tramasLeidas := 0
	for _, el := range leerFlujo(t, f, 5*time.Second) {
		if el.Trama != nil {
			tramasLeidas++
		}
	}
	if tramasLeidas == 0 {
		t.Errorf("no se entregó ninguna trama HLS")
	}
}

// Criterio 4: audio/ogg da un error que envuelve ErrCodec y nombra el tipo.
func TestAbrirCodecNoAdmitido(t *testing.T) {
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/ogg")
		w.Write(make([]byte, 64))
	}))
	defer servidor.Close()

	_, err := Abrir(context.Background(), servidor.Client(), servidor.URL+"/x")
	if !errors.Is(err, ErrCodec) {
		t.Fatalf("error = %v, se esperaba envolver ErrCodec", err)
	}
	if !strings.Contains(err.Error(), "audio/ogg") {
		t.Errorf("error = %v, se esperaba nombrar audio/ogg", err)
	}
}

// Criterio 5: un 404 da un error con el código y la URL.
func TestAbrirError404(t *testing.T) {
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer servidor.Close()

	direccion := servidor.URL + "/noexiste"
	_, err := Abrir(context.Background(), servidor.Client(), direccion)
	if err == nil {
		t.Fatal("Abrir no devolvió error con un 404")
	}
	if !strings.Contains(err.Error(), "404") || !strings.Contains(err.Error(), direccion) {
		t.Errorf("error = %v, se esperaba el código 404 y %s", err, direccion)
	}
}

// Criterio 6: una redirección 302 a un stream funciona.
func TestAbrirRedireccion(t *testing.T) {
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redir":
			http.Redirect(w, r, "/stream", http.StatusFound)
		case "/stream":
			w.Header().Set("Content-Type", "audio/mpeg")
			w.Write(audioMP3(5000))
		default:
			http.NotFound(w, r)
		}
	}))
	defer servidor.Close()

	f, err := Abrir(context.Background(), servidor.Client(), servidor.URL+"/redir")
	if err != nil {
		t.Fatalf("Abrir devolvió %v", err)
	}
	defer f.Cerrar()
	if f.Codec() != tramas.MP3 {
		t.Errorf("Codec = %q, se esperaba MP3", f.Codec())
	}
}

// Criterio 7: un servidor que acepta y no manda bytes dispara el vigilante
// (con el plazo acortado) en lugar de esperar los 20 s.
func TestAbrirSinDatosVigilante(t *testing.T) {
	anterior := plazoSinDatos
	plazoSinDatos = 200 * time.Millisecond
	defer func() { plazoSinDatos = anterior }()

	hecho := make(chan struct{})
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		w.WriteHeader(http.StatusOK)
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()
		}
		<-hecho
	}))
	defer servidor.Close()
	defer close(hecho)

	inicio := time.Now()
	_, err := Abrir(context.Background(), servidor.Client(), servidor.URL+"/mudo")
	if !errors.Is(err, errSinDatos) {
		t.Fatalf("error = %v, se esperaba errSinDatos", err)
	}
	if tardanza := time.Since(inicio); tardanza > 3*time.Second {
		t.Errorf("tardó %v, se esperaba cerca del plazo del vigilante", tardanza)
	}
}

// Criterio 8: Probar un MP3 de 128 kbps sin icy-br calcula el bitrate medio.
func TestProbarMP3SinIcyBr(t *testing.T) {
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Write(audioMP3(20 * longitudMP3))
	}))
	defer servidor.Close()

	sonda, err := Probar(context.Background(), servidor.Client(), servidor.URL+"/mp3")
	if err != nil {
		t.Fatalf("Probar devolvió %v", err)
	}
	if sonda.Codec != "mp3" {
		t.Errorf("Codec = %q, se esperaba mp3", sonda.Codec)
	}
	if sonda.Bitrate != 128 {
		t.Errorf("Bitrate = %d, se esperaba 128", sonda.Bitrate)
	}
}

// Criterio 9: una lista que se apunta a sí misma da error de listas encadenadas.
func TestAbrirListaEnlazadaASiMisma(t *testing.T) {
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/x-scpls")
		fmt.Fprintf(w, "[playlist]\nNumberOfEntries=1\nFile1=http://%s/lista.pls\n", r.Host)
	}))
	defer servidor.Close()

	_, err := Abrir(context.Background(), servidor.Client(), servidor.URL+"/lista.pls")
	if err == nil || !strings.Contains(err.Error(), "Demasiadas listas encadenadas") {
		t.Fatalf("error = %v, se esperaba el aviso de listas encadenadas", err)
	}
}

// servidorListas monta un servidor con la lista que sirve el manejador dado y
// un stream MP3 de verdad en /stream.
func servidorListas(t *testing.T, lista http.HandlerFunc) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/stream", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Write(audioMP3(5000))
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/lista.pls" && r.URL.Path != "/lista.m3u" {
			http.NotFound(w, r)
			return
		}
		lista(w, r)
	})
	return httptest.NewServer(mux)
}

// leerFlujo consume Siguiente hasta io.EOF, con un tope de tiempo de guarda.
func leerFlujo(t *testing.T, f *Flujo, limite time.Duration) []tramas.Elemento {
	t.Helper()
	tope := time.Now().Add(limite)
	var elementos []tramas.Elemento
	for {
		if time.Now().After(tope) {
			t.Fatalf("el flujo no terminó en %v", limite)
		}
		el, err := f.Siguiente()
		if errors.Is(err, io.EOF) {
			return elementos
		}
		if err != nil {
			t.Fatalf("Siguiente devolvió %v", err)
		}
		elementos = append(elementos, el)
	}
}

// tramaMP3 arma una trama MPEG1 capa III 128 kbps 44,1 kHz.
func tramaMP3() []byte {
	t := make([]byte, longitudMP3)
	copy(t, []byte{0xFF, 0xFB, 0x90, 0x00})
	return t
}

// audioMP3 genera al menos n bytes de tramas MP3.
func audioMP3(n int) []byte {
	var b []byte
	for len(b) < n {
		b = append(b, tramaMP3()...)
	}
	return b[:n]
}

// tramaAAC arma una trama ADTS de 48 kHz sin protección.
func tramaAAC() []byte {
	cab := make([]byte, 7)
	cab[0] = 0xFF
	cab[1] = 0xF1
	cab[2] = 0x40 | (3 << 2) // perfil AAC LC, frecuencia 3 = 48 kHz
	cab[3] = byte((longitudAAC >> 11) & 3)
	cab[4] = byte((longitudAAC >> 3) & 0xFF)
	cab[5] = byte((longitudAAC & 7) << 5)
	t := make([]byte, longitudAAC)
	copy(t, cab)
	return t
}

// audioAAC genera n tramas ADTS seguidas.
func audioAAC(n int) []byte {
	var b []byte
	for i := 0; i < n; i++ {
		b = append(b, tramaAAC()...)
	}
	return b
}

// metadatosICY arma un bloque ICY con un StreamTitle y su byte de longitud.
func metadatosICY(titulo string) []byte {
	crudo := []byte("StreamTitle='" + titulo + "';")
	relleno := (16 - len(crudo)%16) % 16
	crudo = append(crudo, make([]byte, relleno)...)
	return append([]byte{byte(len(crudo) / 16)}, crudo...)
}

// Un único cliente de paquete comparte conexiones, con los plazos de conexión,
// cabeceras, idle y TLS.
func TestClienteCompartidoReutilizaConexion(t *testing.T) {
	tr, ok := clienteCompartido.Transport.(*http.Transport)
	if !ok {
		t.Fatal("el cliente compartido no usa *http.Transport")
	}
	if tr.ResponseHeaderTimeout != 10*time.Second {
		t.Errorf("ResponseHeaderTimeout = %v, se esperaba 10s", tr.ResponseHeaderTimeout)
	}
	if tr.IdleConnTimeout != 90*time.Second {
		t.Errorf("IdleConnTimeout = %v, se esperaba 90s", tr.IdleConnTimeout)
	}
	if tr.TLSHandshakeTimeout != 10*time.Second {
		t.Errorf("TLSHandshakeTimeout = %v, se esperaba 10s", tr.TLSHandshakeTimeout)
	}

	var conexiones atomic.Int32
	servidor := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Write(audioMP3(5000))
	}))
	servidor.Config.ConnState = func(_ net.Conn, estado http.ConnState) {
		if estado == http.StateNew {
			conexiones.Add(1)
		}
	}
	servidor.Start()
	defer servidor.Close()

	for _, ruta := range []string{"/a", "/b"} {
		f, err := Abrir(context.Background(), nil, servidor.URL+ruta)
		if err != nil {
			t.Fatalf("Abrir %s devolvió %v", ruta, err)
		}
		f.Cerrar()
	}
	if n := conexiones.Load(); n != 1 {
		t.Fatalf("conexiones = %d, se esperaba reutilizar una sola", n)
	}
}

// Una lista que acepta la petición pero no manda cuerpo no cuelga: la lectura
// se acota con plazoApertura.
func TestAbrirListaSinCuerpoSeCorta(t *testing.T) {
	anterior := plazoApertura
	plazoApertura = 200 * time.Millisecond
	defer func() { plazoApertura = anterior }()

	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/x-scpls")
		w.WriteHeader(http.StatusOK)
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()
		}
		<-r.Context().Done()
	}))
	defer servidor.Close()

	inicio := time.Now()
	_, err := Abrir(context.Background(), servidor.Client(), servidor.URL+"/lista.pls")
	if err == nil {
		t.Fatal("Abrir no devolvió error con una lista que no manda cuerpo")
	}
	if tardanza := time.Since(inicio); tardanza > 3*time.Second {
		t.Errorf("tardó %v, se esperaba cerca de plazoApertura", tardanza)
	}
}

// Un HLS cuya carga inicial no termina tampoco cuelga: la apertura de hls se
// acota con plazoApertura.
func TestAbrirHLSSeCorta(t *testing.T) {
	anterior := plazoApertura
	plazoApertura = 200 * time.Millisecond
	defer func() { plazoApertura = anterior }()

	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".m3u8") {
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			fmt.Fprint(w, "#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXTINF:4.0,\nsegmento.aac\n")
			return
		}
		w.Header().Set("Content-Type", "audio/aac")
		w.WriteHeader(http.StatusOK)
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()
		}
		<-r.Context().Done()
	}))
	defer servidor.Close()

	inicio := time.Now()
	_, err := Abrir(context.Background(), servidor.Client(), servidor.URL+"/lista.m3u8")
	if err == nil {
		t.Fatal("Abrir no devolvió error con un HLS que no carga")
	}
	if tardanza := time.Since(inicio); tardanza > 3*time.Second {
		t.Errorf("tardó %v, se esperaba cerca de plazoApertura", tardanza)
	}
}

// Las URL relativas de una lista HLS se resuelven contra la respuesta final,
// no contra la dirección original cuando hubo redirección.
func TestAbrirHLSBaseTrasRedireccion(t *testing.T) {
	aac := audioAAC(4)
	mux := http.NewServeMux()
	mux.HandleFunc("/hls/lista.m3u8", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		fmt.Fprint(w, "#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXTINF:4.0,\nseg.aac\n#EXT-X-ENDLIST\n")
	})
	mux.HandleFunc("/hls/seg.aac", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/aac")
		w.Write(aac)
	})
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/lista.m3u8" {
			http.Redirect(w, r, "/hls/lista.m3u8", http.StatusFound)
			return
		}
		mux.ServeHTTP(w, r)
	}))
	defer servidor.Close()

	f, err := Abrir(context.Background(), servidor.Client(), servidor.URL+"/lista.m3u8")
	if err != nil {
		t.Fatalf("Abrir devolvió %v", err)
	}
	defer f.Cerrar()
	if !f.HLS {
		t.Fatal("HLS = false tras la redirección")
	}
	if f.Codec() != tramas.AAC {
		t.Errorf("Codec = %q, se esperaba AAC", f.Codec())
	}
}

// Corrección 2: una emisora Shoutcast v1 responde «ICY 200 OK»; el transporte
// la reescribe y el flujo se abre con normalidad, sin red externa.
func TestAbrirShoutcastICYV1(t *testing.T) {
	audio := audioMP3(20 * longitudMP3)
	oyente, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("no se pudo abrir el servidor de prueba: %v", err)
	}
	defer oyente.Close()
	go func() {
		for {
			conn, err := oyente.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				lector := bufio.NewReader(c)
				for {
					linea, err := lector.ReadString('\n')
					if err != nil || linea == "\r\n" {
						break
					}
				}
				fmt.Fprint(c, "ICY 200 OK\r\nContent-Type: audio/mpeg\r\nicy-name: Shoutcast\r\n\r\n")
				_, _ = c.Write(audio)
			}(conn)
		}
	}()

	f, err := Abrir(context.Background(), nil, "http://"+oyente.Addr().String()+"/stream")
	if err != nil {
		t.Fatalf("Abrir devolvió %v", err)
	}
	defer f.Cerrar()
	if f.Codec() != tramas.MP3 {
		t.Errorf("Codec = %q, se esperaba MP3", f.Codec())
	}
	if f.Nombre != "Shoutcast" {
		t.Errorf("Nombre = %q, se esperaba Shoutcast", f.Nombre)
	}
}

// Corrección 3: el codec se decide por los bytes; un Content-Type que miente
// no gana. Aquí un AAC anunciado como audio/aac pero con bytes MP3.
func TestAbrirCodecPorBytesGana(t *testing.T) {
	casos := []struct {
		nombre      string
		contentType string
		cuerpo      []byte
		codec       tramas.Codec
	}{
		{"bytes MP3 con Content-Type AAC", "audio/aac", audioMP3(20 * longitudMP3), tramas.MP3},
		{"bytes ADTS sin Content-Type útil", "application/octet-stream", audioAAC(4), tramas.AAC},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", caso.contentType)
				w.Write(caso.cuerpo)
			}))
			defer servidor.Close()

			f, err := Abrir(context.Background(), servidor.Client(), servidor.URL+"/x")
			if err != nil {
				t.Fatalf("Abrir devolvió %v", err)
			}
			defer f.Cerrar()
			if f.Codec() != caso.codec {
				t.Errorf("Codec = %q, se esperaba %q", f.Codec(), caso.codec)
			}
		})
	}
}

// Corrección 3: si la emisora manda bytes que no son audio reconocible, se
// corta con un error claro en vez de esperar indefinidamente.
func TestAbrirSinTramasValidas(t *testing.T) {
	anterior := plazoCodec
	plazoCodec = 200 * time.Millisecond
	defer func() { plazoCodec = anterior }()

	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		flusher, _ := w.(http.Flusher)
		for {
			select {
			case <-r.Context().Done():
				return
			default:
			}
			_, _ = w.Write(make([]byte, 4096))
			if flusher != nil {
				flusher.Flush()
			}
			time.Sleep(20 * time.Millisecond)
		}
	}))
	defer servidor.Close()

	f, err := Abrir(context.Background(), servidor.Client(), servidor.URL+"/ruido")
	if err != nil {
		t.Fatalf("Abrir devolvió %v", err)
	}
	defer f.Cerrar()

	inicio := time.Now()
	var ultimo error
	for time.Since(inicio) < 3*time.Second {
		if _, ultimo = f.Siguiente(); ultimo != nil {
			break
		}
	}
	if !errors.Is(ultimo, errSinTramas) {
		t.Fatalf("error = %v, se esperaba errSinTramas", ultimo)
	}
}

// Corrección 4: en HLS el vigilante da margen a tres TARGETDURATION si pasa de
// los 20 s del flujo directo.
func TestHLSVigilanteSegunTarget(t *testing.T) {
	aac := audioAAC(4)
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".m3u8") {
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			fmt.Fprint(w, "#EXTM3U\n#EXT-X-TARGETDURATION:15\n#EXTINF:15.0,\naudio.aac\n#EXT-X-ENDLIST\n")
			return
		}
		w.Header().Set("Content-Type", "audio/aac")
		w.Write(aac)
	}))
	defer servidor.Close()

	f, err := Abrir(context.Background(), servidor.Client(), servidor.URL+"/lista.m3u8")
	if err != nil {
		t.Fatalf("Abrir devolvió %v", err)
	}
	defer f.Cerrar()
	if f.plazoVigilante != 45*time.Second {
		t.Errorf("plazoVigilante = %v, se esperaba 45s (3 × 15s)", f.plazoVigilante)
	}
}

// Corrección 6: el título se entrega antes que las tramas del mismo Read.
func TestTituloAntesDeLasTramasDelMismoRead(t *testing.T) {
	audio := audioMP3(2 * longitudMP3)
	flujo := append(append([]byte{}, audio[:longitudMP3]...), metadatosICY("Tema")...)
	flujo = append(flujo, audio[longitudMP3:]...)

	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Header().Set("icy-metaint", strconv.Itoa(longitudMP3))
		w.Write(flujo)
	}))
	defer servidor.Close()

	f, err := Abrir(context.Background(), servidor.Client(), servidor.URL+"/directo")
	if err != nil {
		t.Fatalf("Abrir devolvió %v", err)
	}
	defer f.Cerrar()

	var elementos []tramas.Elemento
	for {
		el, err := f.Siguiente()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("Siguiente devolvió %v", err)
		}
		elementos = append(elementos, el)
	}
	if len(elementos) == 0 || elementos[0].Titulo != "Tema" {
		t.Fatalf("primer elemento = %+v, se esperaba el título Tema", elementos)
	}
	if elementos[1].Trama == nil || elementos[2].Trama == nil {
		t.Fatalf("tras el título se esperaban dos tramas: %+v", elementos)
	}
}

// Corrección 9: el intento de las URLs de una lista está acotado por un plazo
// global; con muchos destinos lentos no se encadenan sin fin.
func TestListaConPlazoGlobal(t *testing.T) {
	anterior := plazoLista
	plazoLista = 100 * time.Millisecond
	defer func() { plazoLista = anterior }()

	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/lista.pls" {
			w.Header().Set("Content-Type", "audio/x-scpls")
			fmt.Fprintln(w, "[playlist]")
			for i := 0; i < 50; i++ {
				fmt.Fprintf(w, "File%d=http://%s/lento%d\n", i+1, r.Host, i)
			}
			return
		}
		time.Sleep(30 * time.Millisecond)
		http.NotFound(w, r)
	}))
	defer servidor.Close()

	inicio := time.Now()
	_, err := Abrir(context.Background(), servidor.Client(), servidor.URL+"/lista.pls")
	if err == nil {
		t.Fatal("Abrir no devolvió error con una lista de destinos lentos")
	}
	if tardanza := time.Since(inicio); tardanza > 500*time.Millisecond {
		t.Errorf("la lista tardó %v; el plazo global debía cortarla", tardanza)
	}
}
