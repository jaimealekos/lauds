package hls

import (
	"encoding/hex"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

// ivDe descifra un IV hexadecimal para comparar en las pruebas.
func ivDe(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatalf("IV de prueba inválido %q: %v", s, err)
	}
	return b
}

// basePrueba parsea la URL base de las listas de prueba.
func basePrueba(t *testing.T, s string) *url.URL {
	t.Helper()
	u, err := url.Parse(s)
	if err != nil {
		t.Fatalf("URL base inválida %q: %v", s, err)
	}
	return u
}

// Criterio 1: la variante de mayor BANDWIDTH gana; con grupo AUDIO y un medio
// DEFAULT, gana la URL del medio.
func TestElegirVarianteCriterio1(t *testing.T) {
	base := basePrueba(t, "https://radio.example/emisora/")

	maestra, media, err := Analizar([]byte(`#EXTM3U
#EXT-X-STREAM-INF:BANDWIDTH=64000,CODECS="mp4a.40.2"
baja.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=128000,CODECS="mp4a.40.2"
alta.m3u8
`), base)
	if err != nil {
		t.Fatalf("Analizar devolvió error: %v", err)
	}
	if media != nil {
		t.Fatalf("Analizar devolvió una media; se esperaba una maestra")
	}
	if maestra == nil || len(maestra.Variantes) != 2 {
		t.Fatalf("variantes = %+v, se esperaban 2", maestra)
	}
	if got, want := ElegirVariante(maestra), "https://radio.example/emisora/alta.m3u8"; got != want {
		t.Errorf("ElegirVariante = %q, se esperaba %q", got, want)
	}

	conAudio, _, err := Analizar([]byte(`#EXTM3U
#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="audio",NAME="Español",DEFAULT=YES,URI="audio_es.m3u8"
#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="audio",NAME="Inglés",URI="audio_en.m3u8"
#EXT-X-STREAM-INF:BANDWIDTH=128000,CODECS="mp4a.40.2",AUDIO="audio"
video_128.m3u8
`), base)
	if err != nil {
		t.Fatalf("Analizar (grupo AUDIO) devolvió error: %v", err)
	}
	if got, want := ElegirVariante(conAudio), "https://radio.example/emisora/audio_es.m3u8"; got != want {
		t.Errorf("ElegirVariante con AUDIO = %q, se esperaba %q", got, want)
	}

	// Sin DEFAULT, el primer medio del grupo.
	sinDefecto, _, err := Analizar([]byte(`#EXTM3U
#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="audio",NAME="Español",URI="audio_es.m3u8"
#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="audio",NAME="Inglés",URI="audio_en.m3u8"
#EXT-X-STREAM-INF:BANDWIDTH=128000,AUDIO="audio"
video_128.m3u8
`), base)
	if err != nil {
		t.Fatalf("Analizar (sin DEFAULT) devolvió error: %v", err)
	}
	if got, want := ElegirVariante(sinDefecto), "https://radio.example/emisora/audio_es.m3u8"; got != want {
		t.Errorf("ElegirVariante sin DEFAULT = %q, se esperaba %q", got, want)
	}

	if got := ElegirVariante(&Maestra{}); got != "" {
		t.Errorf("ElegirVariante sin variantes = %q, se esperaba \"\"", got)
	}
}

// Corrección 5: si hay alguna variante solo de audio, se descartan las de
// vídeo aunque tengan más BANDWIDTH; entre las de audio gana la de mayor.
func TestElegirVarianteDescartaVideo(t *testing.T) {
	base := basePrueba(t, "https://radio.example/emisora/")

	conVideo, _, err := Analizar([]byte(`#EXTM3U
#EXT-X-STREAM-INF:BANDWIDTH=5000000,CODECS="avc1.42c01e,mp4a.40.2"
video.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=64000,CODECS="mp4a.40.2"
audio_baja.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=128000,CODECS="mp4a.40.2"
audio_alta.m3u8
`), base)
	if err != nil {
		t.Fatalf("Analizar devolvió error: %v", err)
	}
	if got, want := ElegirVariante(conVideo), "https://radio.example/emisora/audio_alta.m3u8"; got != want {
		t.Errorf("ElegirVariante = %q, se esperaba %q (sin vídeo y con más bitrate)", got, want)
	}

	// Codecs de vídeo en distintas familias (hvc1) también se descartan.
	hevc, _, err := Analizar([]byte(`#EXTM3U
#EXT-X-STREAM-INF:BANDWIDTH=9000000,CODECS="hvc1.1.6.L93.B0,mp4a.40.2"
video_hevc.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=128000,CODECS="mp4a.40.2"
audio.m3u8
`), base)
	if err != nil {
		t.Fatalf("Analizar (HEVC) devolvió error: %v", err)
	}
	if got, want := ElegirVariante(hevc), "https://radio.example/emisora/audio.m3u8"; got != want {
		t.Errorf("ElegirVariante con HEVC = %q, se esperaba %q", got, want)
	}

	// Si todas llevan vídeo, no se descarta ninguna: gana la de más BANDWIDTH.
	todasVideo, _, err := Analizar([]byte(`#EXTM3U
#EXT-X-STREAM-INF:BANDWIDTH=1000000,CODECS="avc1.42c01e,mp4a.40.2"
video1.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=2000000,CODECS="mp4v.20.8,mp4a.40.2"
video2.m3u8
`), base)
	if err != nil {
		t.Fatalf("Analizar (todo vídeo) devolvió error: %v", err)
	}
	if got, want := ElegirVariante(todasVideo), "https://radio.example/emisora/video2.m3u8"; got != want {
		t.Errorf("ElegirVariante (todo vídeo) = %q, se esperaba %q", got, want)
	}
}

// Criterio 2: MEDIA-SEQUENCE inicial, URIs relativas y una clave en medio se
// aplican a partir del segmento correcto.
func TestAnalizarMediaCriterio2(t *testing.T) {
	base := basePrueba(t, "https://radio.example/emisora/")
	iv := ivDe(t, "000102030405060708090A0B0C0D0E0F")
	_, media, err := Analizar([]byte(`#EXTM3U
#EXT-X-TARGETDURATION:5
#EXT-X-MEDIA-SEQUENCE:171
#EXTINF:5.0,
seg171.ts
#EXT-X-KEY:METHOD=AES-128,URI="clave.bin",IV=0x000102030405060708090A0B0C0D0E0F
#EXTINF:5.0,
seg172.ts
#EXTINF:4.0,
seg173.ts
`), base)
	if err != nil {
		t.Fatalf("Analizar devolvió error: %v", err)
	}
	if media == nil {
		t.Fatalf("Analizar no devolvió media")
	}
	if media.DuracionObjetivo != 5*time.Second {
		t.Errorf("DuracionObjetivo = %v, se esperaba 5s", media.DuracionObjetivo)
	}
	if len(media.Segmentos) != 3 {
		t.Fatalf("segmentos = %d, se esperaban 3", len(media.Segmentos))
	}
	for i, seg := range media.Segmentos {
		if seg.Secuencia != int64(171+i) {
			t.Errorf("segmento %d: secuencia = %d, se esperaba %d", i, seg.Secuencia, 171+i)
		}
		want := "https://radio.example/emisora/seg" + strconv.Itoa(171+i) + ".ts"
		if seg.URL != want {
			t.Errorf("segmento %d: URL = %q, se esperaba %q", i, seg.URL, want)
		}
	}
	if media.Segmentos[0].Clave != nil {
		t.Errorf("el primer segmento no debe llevar clave: %+v", media.Segmentos[0].Clave)
	}
	for i := 1; i < 3; i++ {
		clave := media.Segmentos[i].Clave
		if clave == nil {
			t.Fatalf("el segmento %d debe llevar clave", i)
		}
		if clave.Metodo != "AES-128" {
			t.Errorf("segmento %d: método = %q, se esperaba AES-128", i, clave.Metodo)
		}
		if clave.URL != "https://radio.example/emisora/clave.bin" {
			t.Errorf("segmento %d: URL de clave = %q", i, clave.URL)
		}
		if string(clave.IV) != string(iv) {
			t.Errorf("segmento %d: IV = %x, se esperaba %x", i, clave.IV, iv)
		}
	}
	if media.Segmentos[2].Duracion != 4*time.Second {
		t.Errorf("duración del último segmento = %v, se esperaba 4s", media.Segmentos[2].Duracion)
	}

	// Sin MEDIA-SEQUENCE la secuencia arranca en 0.
	_, sinSeq, err := Analizar([]byte("#EXTM3U\n#EXT-X-TARGETDURATION:3\n#EXTINF:3,\na.ts\n"), base)
	if err != nil {
		t.Fatalf("Analizar (sin secuencia) devolvió error: %v", err)
	}
	if len(sinSeq.Segmentos) != 1 || sinSeq.Segmentos[0].Secuencia != 0 {
		t.Errorf("sin MEDIA-SEQUENCE se esperaba secuencia 0: %+v", sinSeq.Segmentos)
	}
}

// Criterio 3: EsHLS verdadero para la lista de RNE y falso para un .m3u de
// radio normal. También admite BOM y espacios delante.
func TestEsHLSCriterio3(t *testing.T) {
	rne := []byte(`#EXTM3U
#EXT-X-VERSION:3
#EXT-X-TARGETDURATION:5
#EXT-X-MEDIA-SEQUENCE:0
#EXTINF:5.0,
https://rtve.example/seg0.ts
`)
	if !EsHLS(rne) {
		t.Errorf("EsHLS(RNE) = false, se esperaba true")
	}
	normal := []byte("#EXTM3U\n#EXTINF:-1,Radio Clásica\nhttps://rtve.example/radio.mp3\n")
	if EsHLS(normal) {
		t.Errorf("EsHLS(.m3u normal) = true, se esperaba false")
	}
	if EsHLS([]byte("#EXTM3U\nhttps://x.example/a.ts\n")) {
		t.Errorf("EsHLS sin etiquetas propias = true, se esperaba false")
	}
	if EsHLS([]byte("#EXT-X-TARGETDURATION:5\n#EXTM3U\n")) {
		t.Errorf("EsHLS sin #EXTM3U al principio = true, se esperaba false")
	}
	conBOM := append([]byte{0xEF, 0xBB, 0xBF, ' ', '\n'}, rne...)
	if !EsHLS(conBOM) {
		t.Errorf("EsHLS con BOM y espacios = false, se esperaba true")
	}
}

// Las comas dentro de comillas no parten los atributos.
func TestAtributosConComasEntreComillas(t *testing.T) {
	base := basePrueba(t, "https://radio.example/")
	maestra, _, err := Analizar([]byte(`#EXTM3U
#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="audio",NAME="Rock, clásico",DEFAULT=YES,URI="a.m3u8"
#EXT-X-STREAM-INF:BANDWIDTH=128000,CODECS="mp4a.40.2,mp4a.40.5",AUDIO="audio"
v.m3u8
`), base)
	if err != nil {
		t.Fatalf("Analizar devolvió error: %v", err)
	}
	if len(maestra.Variantes) != 1 || maestra.Variantes[0].Codecs != "mp4a.40.2,mp4a.40.5" {
		t.Errorf("CODECS = %+v, se esperaba \"mp4a.40.2,mp4a.40.5\"", maestra.Variantes)
	}
	if len(maestra.Medios) != 1 || maestra.Medios[0].Nombre != "Rock, clásico" {
		t.Errorf("NAME = %+v, se esperaba \"Rock, clásico\"", maestra.Medios)
	}
}

// El IV se descifra en hexadecimal; sin IV queda nil.
func TestClaveIVHexadecimal(t *testing.T) {
	base := basePrueba(t, "https://radio.example/")
	_, media, err := Analizar([]byte(`#EXTM3U
#EXT-X-TARGETDURATION:2
#EXT-X-KEY:METHOD=AES-128,URI="k.bin",IV=0x000102030405060708090A0B0C0D0E0F
#EXTINF:2,
a.ts
#EXT-X-KEY:METHOD=AES-128,URI="k2.bin"
#EXTINF:2,
b.ts
#EXT-X-KEY:METHOD=NONE
#EXTINF:2,
c.ts
`), base)
	if err != nil {
		t.Fatalf("Analizar devolvió error: %v", err)
	}
	if len(media.Segmentos) != 3 {
		t.Fatalf("segmentos = %d, se esperaban 3", len(media.Segmentos))
	}
	iv := ivDe(t, "000102030405060708090A0B0C0D0E0F")
	if got := media.Segmentos[0].Clave.IV; string(got) != string(iv) {
		t.Errorf("IV = %x, se esperaba %x", got, iv)
	}
	if media.Segmentos[1].Clave.IV != nil {
		t.Errorf("IV sin atributo = %x, se esperaba nil", media.Segmentos[1].Clave.IV)
	}
	if media.Segmentos[2].Clave != nil {
		t.Errorf("METHOD=NONE debía quitar la clave: %+v", media.Segmentos[2].Clave)
	}
}

// Una entrada que no empieza por #EXTM3U no es HLS.
func TestAnalizarNoEsHLS(t *testing.T) {
	_, _, err := Analizar([]byte("http://x.example/a.ts\n"), nil)
	if !errors.Is(err, ErrNoEsHLS) {
		t.Fatalf("err = %v, se esperaba ErrNoEsHLS", err)
	}
}

// El IV hexadecimal se rellena a la izquierda con ceros si es más corto que 16
// bytes; uno más largo es un error.
func TestIVHexadecimalLongitud(t *testing.T) {
	iv, err := ivHexadecimal("0x0102")
	if err != nil {
		t.Fatalf("ivHexadecimal corto devolvió %v", err)
	}
	if len(iv) != tamBloque {
		t.Fatalf("IV = %d bytes, se esperaban %d", len(iv), tamBloque)
	}
	if iv[tamBloque-2] != 0x01 || iv[tamBloque-1] != 0x02 {
		t.Errorf("IV = %x, se esperaba 0102 al final", iv)
	}
	for i := 0; i < tamBloque-2; i++ {
		if iv[i] != 0 {
			t.Errorf("IV[%d] = %02x, se esperaba 0", i, iv[i])
		}
	}

	largo := strings.Repeat("0f", tamBloque+1)
	if _, err := ivHexadecimal(largo); err == nil {
		t.Errorf("ivHexadecimal aceptó un IV de %d bytes", tamBloque+1)
	}
}
