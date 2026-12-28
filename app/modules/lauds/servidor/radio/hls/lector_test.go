package hls

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"lauds/modules/lauds/servidor/radio/tramas"
)

// Corrección 6: Abrir puede retomar por la secuencia siguiente a la última
// entregada, si sigue en la lista; si no, vuelve al punto de entrada de directo.
func TestLectorRetomaUltimaSecuencia(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/lista.m3u8", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "#EXTM3U\n#EXT-X-TARGETDURATION:15\n#EXT-X-MEDIA-SEQUENCE:0\n")
		for i := 0; i < 6; i++ {
			fmt.Fprintf(w, "#EXTINF:15.0,\nseg%d.ts\n", i)
		}
		fmt.Fprint(w, "#EXT-X-ENDLIST\n")
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/seg"), ".ts"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Write(tsDeSecuencia(n))
	})
	servidor := httptest.NewServer(mux)
	defer servidor.Close()

	// Con la última entregada en 4, retoma en 5 (existe).
	lector, _, err := Abrir(context.Background(), servidor.Client(), servidor.URL+"/lista.m3u8", nil, 4)
	if err != nil {
		t.Fatalf("Abrir devolvió %v", err)
	}
	leido := leerTodo(t, lector)
	lector.Close()
	if esperado := audioDeSecuencia(5); !bytes.Equal(leido, esperado) {
		t.Errorf("con ultima=4 se leyó audio de otra secuencia (no la 5)")
	}

	// Sin indicación, entra en directo: 3 segmentos antes del final (3).
	lector, _, err = Abrir(context.Background(), servidor.Client(), servidor.URL+"/lista.m3u8", nil)
	if err != nil {
		t.Fatalf("Abrir devolvió %v", err)
	}
	if got := lector.UltimaSecuencia(); got != 3 {
		t.Errorf("UltimaSecuencia = %d, se esperaba 3 (entrada de directo)", got)
	}
	lector.Close()

	// Si la siguiente ya no está, cae al punto de entrada de directo.
	lector, _, err = Abrir(context.Background(), servidor.Client(), servidor.URL+"/lista.m3u8", nil, 100)
	if err != nil {
		t.Fatalf("Abrir devolvió %v", err)
	}
	if got := lector.UltimaSecuencia(); got != 3 {
		t.Errorf("con ultima fuera de lista, UltimaSecuencia = %d, se esperaba 3", got)
	}
	lector.Close()

	if got := lector.Objetivo(); got != 15*time.Second {
		t.Errorf("Objetivo = %v, se esperaba 15s", got)
	}
}

// leerTodo lee el lector hasta el EOF.
func leerTodo(t *testing.T, lector *Lector) []byte {
	t.Helper()
	var leido []byte
	buf := make([]byte, 1024)
	for {
		n, err := lector.Read(buf)
		if n > 0 {
			leido = append(leido, buf[:n]...)
		}
		if err != nil {
			return leido
		}
	}
}

// Criterio 7: contra una lista que avanza, el lector entrega audio continuo de
// al menos cinco segmentos consecutivos, sin repetir ni saltar ninguno.
func TestLectorDirectoCriterio7(t *testing.T) {
	anterior := intervaloMinimoRecarga
	intervaloMinimoRecarga = 50 * time.Millisecond
	defer func() { intervaloMinimoRecarga = anterior }()

	emisora := nuevaEmisoraDirecta(300*time.Millisecond, 8)
	defer emisora.Close()

	lector, codec, err := Abrir(context.Background(), emisora.Client(), emisora.URL+"/directo.m3u8", nil)
	if err != nil {
		t.Fatalf("Abrir devolvió %v", err)
	}
	defer lector.Close()
	if codec != tramas.AAC {
		t.Errorf("codec = %q, se esperaba AAC", codec)
	}

	largo := len(audioDeSecuencia(0))
	objetivo := 6 * largo
	var leido []byte
	buf := make([]byte, 1024)
	tope := time.Now().Add(15 * time.Second)
	for len(leido) < objetivo && time.Now().Before(tope) {
		n, err := lector.Read(buf)
		if n > 0 {
			leido = append(leido, buf[:n]...)
		}
		if err != nil {
			t.Fatalf("Read devolvió %v tras %d bytes", err, len(leido))
		}
	}
	segmentos := len(leido) / largo
	if segmentos < 5 {
		t.Fatalf("solo se leyeron %d segmentos completos", segmentos)
	}

	pedidos := emisora.pedidosHasta()
	if len(pedidos) < segmentos {
		t.Fatalf("el servidor sirvió %d segmentos y se leyeron %d", len(pedidos), segmentos)
	}
	var esperado []byte
	for i := 0; i < segmentos; i++ {
		if i > 0 && pedidos[i] != pedidos[i-1]+1 {
			t.Errorf("secuencias pedidas no consecutivas: %v", pedidos[:segmentos])
			break
		}
		esperado = append(esperado, audioDeSecuencia(int(pedidos[i]))...)
	}
	if !bytes.Equal(leido[:segmentos*largo], esperado) {
		t.Errorf("el audio leído (%d bytes) no es la concatenación de los segmentos pedidos", segmentos*largo)
	}
}

// Criterio 6: un segmento cifrado con AES-128 e IV implícito da el mismo audio
// que el mismo segmento en claro.
func TestLectorDescifradoAES128Criterio6(t *testing.T) {
	clave := []byte("0123456789abcdef")
	secuencia := int64(7)
	audio := tsDeSecuencia(int(secuencia))
	cifrado := cifrarAES128(t, clave, audio, ivImplicito(secuencia))

	mux := http.NewServeMux()
	mux.HandleFunc("/claro.m3u8", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXT-X-MEDIA-SEQUENCE:%d\n#EXTINF:4.0,\nclaro.ts\n#EXT-X-ENDLIST\n", secuencia)
	})
	mux.HandleFunc("/claro.ts", func(w http.ResponseWriter, r *http.Request) { w.Write(audio) })
	mux.HandleFunc("/clave.bin", func(w http.ResponseWriter, r *http.Request) { w.Write(clave) })
	mux.HandleFunc("/cifrado.m3u8", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXT-X-MEDIA-SEQUENCE:%d\n#EXT-X-KEY:METHOD=AES-128,URI=\"clave.bin\"\n#EXTINF:4.0,\ncifrado.ts\n#EXT-X-ENDLIST\n", secuencia)
	})
	mux.HandleFunc("/cifrado.ts", func(w http.ResponseWriter, r *http.Request) { w.Write(cifrado) })
	servidor := httptest.NewServer(mux)
	defer servidor.Close()

	esperado := audioDeSecuencia(int(secuencia))
	if claro := abrirYLeer(t, servidor, servidor.URL+"/claro.m3u8"); !bytes.Equal(claro, esperado) {
		t.Errorf("audio en claro de %d bytes, se esperaban %d", len(claro), len(esperado))
	}
	if descifrado := abrirYLeer(t, servidor, servidor.URL+"/cifrado.m3u8"); !bytes.Equal(descifrado, esperado) {
		t.Errorf("audio descifrado de %d bytes, se esperaban %d", len(descifrado), len(esperado))
	}
}

// Criterio 8: un trozo fMP4 da ErrFMP4, lo anuncie la caja o la lista.
func TestLectorFMP4Criterio8(t *testing.T) {
	fmp4 := append([]byte{0x00, 0x00, 0x00, 0x18}, []byte("ftypmp42")...)
	mux := http.NewServeMux()
	mux.HandleFunc("/caja.m3u8", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXTINF:4.0,\ninit.mp4\n#EXT-X-ENDLIST\n")
	})
	mux.HandleFunc("/mapa.m3u8", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXT-X-MAP:URI=\"init.mp4\"\n#EXTINF:4.0,\nseg1.ts\n#EXT-X-ENDLIST\n")
	})
	mux.HandleFunc("/init.mp4", func(w http.ResponseWriter, r *http.Request) { w.Write(fmp4) })
	// La lista con Mapa manda aunque el trozo no lo parezca por sus bytes.
	mux.HandleFunc("/seg1.ts", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08})
	})
	servidor := httptest.NewServer(mux)
	defer servidor.Close()

	for _, ruta := range []string{"/caja.m3u8", "/mapa.m3u8"} {
		_, _, err := Abrir(context.Background(), servidor.Client(), servidor.URL+ruta, nil)
		if !errors.Is(err, ErrFMP4) {
			t.Errorf("Abrir(%s) devolvió %v, se esperaba ErrFMP4", ruta, err)
		}
	}
}

// Criterio 8: un Read bloqueado se desbloquea con error al cerrar el lector.
func TestLectorCloseDesbloqueaCriterio8(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/lista.m3u8", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXT-X-MEDIA-SEQUENCE:0\n#EXTINF:1.0,\nseg0.ts\n")
	})
	mux.HandleFunc("/seg0.ts", func(w http.ResponseWriter, r *http.Request) { w.Write(tsDeSecuencia(0)) })
	servidor := httptest.NewServer(mux)
	defer servidor.Close()

	lector, _, err := Abrir(context.Background(), servidor.Client(), servidor.URL+"/lista.m3u8", nil)
	if err != nil {
		t.Fatalf("Abrir devolvió %v", err)
	}
	defer lector.Close()

	largo := len(audioDeSecuencia(0))
	leido := 0
	buf := make([]byte, 256)
	for leido < largo {
		n, err := lector.Read(buf)
		if err != nil {
			t.Fatalf("Read devolvió %v con %d/%d bytes", err, leido, largo)
		}
		leido += n
	}

	cerrado := make(chan struct{})
	go func() {
		time.Sleep(100 * time.Millisecond)
		lector.Close()
		close(cerrado)
	}()
	if _, err := lector.Read(buf); err == nil {
		t.Errorf("Read no devolvió error tras Close")
	}
	<-cerrado
}

// Criterio 9: audio empaquetado con ID3 delante entrega el título y el audio
// sin la etiqueta.
func TestLectorAudioEmpaquetadoCriterio9(t *testing.T) {
	const titulo = "Cancion de prueba"
	tramasADTS := [][]byte{tramaADTSLectura(), tramaADTSLectura(), tramaADTSLectura()}
	paquete := append(etiquetaID3v23(titulo), concatenar(tramasADTS)...)
	esperado := concatenar(tramasADTS)

	mux := http.NewServeMux()
	mux.HandleFunc("/lista.m3u8", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXTINF:4.0,\naudio.aac\n#EXT-X-ENDLIST\n")
	})
	mux.HandleFunc("/audio.aac", func(w http.ResponseWriter, r *http.Request) { w.Write(paquete) })
	servidor := httptest.NewServer(mux)
	defer servidor.Close()

	var titulos []string
	lector, codec, err := Abrir(context.Background(), servidor.Client(), servidor.URL+"/lista.m3u8", func(t string) {
		titulos = append(titulos, t)
	})
	if err != nil {
		t.Fatalf("Abrir devolvió %v", err)
	}
	defer lector.Close()
	if codec != tramas.AAC {
		t.Errorf("codec = %q, se esperaba AAC", codec)
	}

	var leido []byte
	buf := make([]byte, 128)
	for {
		n, err := lector.Read(buf)
		if n > 0 {
			leido = append(leido, buf[:n]...)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("Read devolvió %v", err)
		}
	}
	if !bytes.Equal(leido, esperado) {
		t.Errorf("audio de %d bytes, se esperaban %d sin la etiqueta ID3", len(leido), len(esperado))
	}
	if len(titulos) != 1 || titulos[0] != titulo {
		t.Errorf("títulos = %q, se esperaba [%q]", titulos, titulo)
	}
}

// Un IV de longitud distinta de 16 bytes da error en vez de entrar en pánico.
func TestDescifrarIVLongitud(t *testing.T) {
	l := &Lector{claves: map[string][]byte{"clave": make([]byte, tamBloque)}}
	seg := Segmento{
		URL:   "seg.ts",
		Clave: &Clave{Metodo: metodoAES128, URL: "clave", IV: make([]byte, 8)},
	}
	if _, err := l.descifrar(context.Background(), seg, make([]byte, tamBloque)); err == nil {
		t.Errorf("descifrar aceptó un IV de 8 bytes")
	}
}

// Si la lista reinicia su MEDIA-SEQUENCE por debajo, el lector salta al punto
// de directo en vez de esperar una secuencia ya inexistente.
func TestLectorSaltoReinicioSecuencia(t *testing.T) {
	anterior := intervaloMinimoRecarga
	intervaloMinimoRecarga = 10 * time.Millisecond
	defer func() { intervaloMinimoRecarga = anterior }()

	var peticiones int32
	mux := http.NewServeMux()
	mux.HandleFunc("/lista.m3u8", func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&peticiones, 1) == 1 {
			fmt.Fprint(w, "#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXT-X-MEDIA-SEQUENCE:1000\n#EXTINF:1.0,\nseg1000.ts\n")
			return
		}
		fmt.Fprint(w, "#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXT-X-MEDIA-SEQUENCE:0\n")
		for i := 0; i < 6; i++ {
			fmt.Fprintf(w, "#EXTINF:1.0,\nseg%d.ts\n", i)
		}
		fmt.Fprint(w, "#EXT-X-ENDLIST\n")
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/seg"), ".ts"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Write(tsDeSecuencia(n))
	})
	servidor := httptest.NewServer(mux)
	defer servidor.Close()

	leido := abrirYLeer(t, servidor, servidor.URL+"/lista.m3u8")
	if !bytes.Contains(leido, audioDeSecuencia(3)) {
		t.Errorf("el audio no incluye el punto de directo tras el reinicio")
	}
}

// Las URIs relativas de la lista se resuelven contra la URL final tras las
// redirecciones, no contra la pedida.
func TestLectorBaseTrasRedireccion(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/inicio.m3u8", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/real/lista.m3u8", http.StatusFound)
	})
	mux.HandleFunc("/real/lista.m3u8", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXTINF:4.0,\nseg0.ts\n#EXT-X-ENDLIST\n")
	})
	mux.HandleFunc("/real/seg0.ts", func(w http.ResponseWriter, r *http.Request) { w.Write(tsDeSecuencia(0)) })
	servidor := httptest.NewServer(mux)
	defer servidor.Close()

	leido := abrirYLeer(t, servidor, servidor.URL+"/inicio.m3u8")
	if esperado := audioDeSecuencia(0); !bytes.Equal(leido, esperado) {
		t.Errorf("audio de %d bytes, se esperaban %d", len(leido), len(esperado))
	}
}

// El error final se conserva en todos los Read posteriores, no se consume.
func TestLectorErrorFinalPersistente(t *testing.T) {
	anterior := intervaloMinimoRecarga
	intervaloMinimoRecarga = 5 * time.Millisecond
	defer func() { intervaloMinimoRecarga = anterior }()

	mux := http.NewServeMux()
	mux.HandleFunc("/lista.m3u8", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXT-X-MEDIA-SEQUENCE:0\n#EXTINF:1.0,\nseg0.ts\n#EXTINF:1.0,\nseg1.ts\n")
	})
	mux.HandleFunc("/seg0.ts", func(w http.ResponseWriter, r *http.Request) { w.Write(tsDeSecuencia(0)) })
	mux.HandleFunc("/seg1.ts", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	})
	servidor := httptest.NewServer(mux)
	defer servidor.Close()

	lector, _, err := Abrir(context.Background(), servidor.Client(), servidor.URL+"/lista.m3u8", nil)
	if err != nil {
		t.Fatalf("Abrir devolvió %v", err)
	}
	defer lector.Close()

	buf := make([]byte, 256)
	var primero error
	for primero == nil {
		if _, err := lector.Read(buf); err != nil {
			primero = err
		}
	}
	if errors.Is(primero, io.EOF) {
		t.Fatalf("el primer error fue io.EOF, se esperaba el fallo de red")
	}
	if _, err := lector.Read(buf); !errors.Is(err, primero) {
		t.Errorf("segundo Read devolvió %v, se esperaba %v", err, primero)
	}
}

// abrirYLeer abre un lector y devuelve todo su audio hasta el EOF.
func abrirYLeer(t *testing.T, servidor *httptest.Server, direccion string) []byte {
	t.Helper()
	lector, _, err := Abrir(context.Background(), servidor.Client(), direccion, nil)
	if err != nil {
		t.Fatalf("Abrir(%s) devolvió %v", direccion, err)
	}
	defer lector.Close()
	var leido []byte
	buf := make([]byte, 1024)
	for {
		n, err := lector.Read(buf)
		if n > 0 {
			leido = append(leido, buf[:n]...)
		}
		if err == io.EOF {
			return leido
		}
		if err != nil {
			t.Fatalf("Read devolvió %v", err)
		}
	}
}

// emisoraDirecta es un servidor de prueba cuya lista va avanzando: cada
// cadencia aparece un segmento nuevo y el más viejo sale de la ventana.
type emisoraDirecta struct {
	*httptest.Server
	mu       sync.Mutex
	inicio   time.Time
	cadencia time.Duration
	ventana  int
	pedidos  []int64
}

// nuevaEmisoraDirecta arranca el servidor con la cadencia y ventana dadas.
func nuevaEmisoraDirecta(cadencia time.Duration, ventana int) *emisoraDirecta {
	e := &emisoraDirecta{inicio: time.Now(), cadencia: cadencia, ventana: ventana}
	mux := http.NewServeMux()
	mux.HandleFunc("/directo.m3u8", e.lista)
	mux.HandleFunc("/", e.segmento)
	e.Server = httptest.NewServer(mux)
	return e
}

// lista sirve la ventana de segmentos publicados hasta ahora.
func (e *emisoraDirecta) lista(w http.ResponseWriter, r *http.Request) {
	total := int(time.Since(e.inicio)/e.cadencia) + 1
	desde := total - e.ventana
	if desde < 0 {
		desde = 0
	}
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	fmt.Fprintf(w, "#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXT-X-MEDIA-SEQUENCE:%d\n", desde)
	for i := desde; i < total; i++ {
		fmt.Fprintf(w, "#EXTINF:1.0,\nseg%d.ts\n", i)
	}
}

// segmento sirve el TS de la secuencia pedida y la apunta.
func (e *emisoraDirecta) segmento(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(r.URL.Path, "/seg") || !strings.HasSuffix(r.URL.Path, ".ts") {
		http.NotFound(w, r)
		return
	}
	n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/seg"), ".ts"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	e.mu.Lock()
	e.pedidos = append(e.pedidos, int64(n))
	e.mu.Unlock()
	w.Header().Set("Content-Type", "video/mp2t")
	w.Write(tsDeSecuencia(n))
}

// pedidosHasta copia las secuencias servidas hasta el momento.
func (e *emisoraDirecta) pedidosHasta() []int64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	copia := make([]int64, len(e.pedidos))
	copy(copia, e.pedidos)
	return copia
}

// flujoDeSecuencia arma unas tramas ADTS diferentes para cada secuencia.
func flujoDeSecuencia(n int) [][]byte {
	flujo := tramasPrueba(3)
	for i := range flujo {
		flujo[i][2] = byte(n)
	}
	return flujo
}

// audioDeSecuencia es el audio elemental que el demux saca de la secuencia n.
func audioDeSecuencia(n int) []byte {
	return concatenar(flujoDeSecuencia(n))
}

// tsDeSecuencia arma el trozo TS de la secuencia n.
func tsDeSecuencia(n int) []byte {
	return construirTS(flujoDeSecuencia(n), "")
}

// Longitud de las tramas ADTS de prueba del lector.
const longitudADTSLectura = 100

// tramaADTSLectura arma una trama ADTS válida de 48 kHz sin protección.
func tramaADTSLectura() []byte {
	cab := make([]byte, 7)
	cab[0] = 0xFF
	cab[1] = 0xF1
	cab[2] = 0x40 | (3 << 2) // perfil AAC LC, índice de frecuencia 3 = 48 kHz
	cab[3] = byte((longitudADTSLectura >> 11) & 3)
	cab[4] = byte((longitudADTSLectura >> 3) & 0xFF)
	cab[5] = byte((longitudADTSLectura & 7) << 5)
	cab[6] = 0
	trama := make([]byte, longitudADTSLectura)
	copy(trama, cab)
	return trama
}

// ivImplicito deriva el IV de la secuencia, en big-endian y 16 bytes.
func ivImplicito(secuencia int64) []byte {
	iv := make([]byte, tamBloque)
	binary.BigEndian.PutUint64(iv[tamBloque-8:], uint64(secuencia))
	return iv
}

// cifrarAES128 cifra un texto con AES-128-CBC y relleno PKCS#7.
func cifrarAES128(t *testing.T, clave, texto, iv []byte) []byte {
	t.Helper()
	bloque, err := aes.NewCipher(clave)
	if err != nil {
		t.Fatalf("cifrado de prueba: %v", err)
	}
	conRelleno := rellenarPKCS7(append([]byte(nil), texto...), aes.BlockSize)
	salida := make([]byte, len(conRelleno))
	cipher.NewCBCEncrypter(bloque, iv).CryptBlocks(salida, conRelleno)
	return salida
}

// rellenarPKCS7 añade el relleno PKCS#7 a un texto.
func rellenarPKCS7(b []byte, tam int) []byte {
	falta := tam - len(b)%tam
	for i := 0; i < falta; i++ {
		b = append(b, byte(falta))
	}
	return b
}
