// Fuentes de letra de una pista: el fichero del disco, los flujos de Plex y
// LRCLIB.
//
// Porta las tres fuentes en cascada de server.js (líneas 1737-1805): la más
// cercana primero y la única que sale a internet al final. Ninguna falla hacia
// fuera: un error de una fuente es simplemente «no hay letra aquí» y se prueba
// la siguiente.
package letras

import (
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"lauds/modules/lauds/servidor/js"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/version"
)

// flujoPlex es un Stream de una parte de la pista.
type flujoPlex struct {
	StreamType any `json:"streamType"`
	Key        any `json:"key"`
	Format     any `json:"format"`
	Codec      any `json:"codec"`
}

// Tipos del cuerpo JSON de un flujo de letra de Plex.
type cuerpoLetraPlex struct {
	MediaContainer *contenedorLetra `json:"MediaContainer"`
}

type contenedorLetra struct {
	Lyrics []*letraPlex `json:"Lyrics"`
}

type letraPlex struct {
	Line []*lineaPlex `json:"Line"`
}

type lineaPlex struct {
	StartOffset any          `json:"startOffset"`
	Span        []*tramoPlex `json:"Span"`
	Text        any          `json:"text"`
}

type tramoPlex struct {
	Text any `json:"text"`
}

// respuestaLRCLIB es lo que se lee de /api/get de LRCLIB.
type respuestaLRCLIB struct {
	Instrumental any `json:"instrumental"`
	SyncedLyrics any `json:"syncedLyrics"`
	PlainLyrics  any `json:"plainLyrics"`
}

var (
	reLrc         = regexp.MustCompile(`[lL][rR][cC]`)
	reMarcaSuelta = regexp.MustCompile(`\[[0-9]{1,3}:[0-9]{2}`)
)

// extensionesLetra son las que se buscan junto al audio, en este orden.
var extensionesLetra = [...]string{".lrc", ".LRC", ".txt", ".TXT"}

// topeLetraBytes es lo máximo que se acepta de una letra, venga de donde venga.
const topeLetraBytes = 1 << 20

// extensionesAudio son las de los ficheros junto a los que se busca letra.
var extensionesAudio = map[string]bool{
	".mp3": true, ".flac": true, ".m4a": true, ".m4b": true, ".mp4": true,
	".aac": true, ".ogg": true, ".oga": true, ".opus": true, ".wav": true,
	".aif": true, ".aiff": true, ".wma": true, ".ape": true, ".wv": true,
	".alac": true, ".dsf": true, ".dff": true, ".mka": true, ".mpc": true,
}

// letraDeDisco busca la letra en el fichero .lrc o .txt junto al audio. La ruta
// la dicta el Plex de la sesión, así que solo se lee junto a un audio que exista
// de verdad en este disco.
func letraDeDisco(rutaAudio string) *conLetra {
	if rutaAudio == "" {
		return nil
	}
	rutaAudio = filepath.Clean(rutaAudio)
	if !esAudioEnDisco(rutaAudio) {
		return nil
	}
	base := strings.TrimSuffix(rutaAudio, filepath.Ext(rutaAudio))
	for _, ext := range extensionesLetra {
		datos, ok := leerLetra(base + ext)
		if !ok {
			continue
		}
		if letra := respuestaDe(textoUTF8(datos), strings.ToLower(ext) == ".lrc", "fichero"); letra != nil {
			return letra
		}
	}
	return nil
}

// esAudioEnDisco dice si la ruta es absoluta, de audio y un fichero regular que
// existe.
func esAudioEnDisco(ruta string) bool {
	if !filepath.IsAbs(ruta) || !extensionesAudio[strings.ToLower(filepath.Ext(ruta))] {
		return false
	}
	info, err := os.Stat(ruta)
	return err == nil && info.Mode().IsRegular()
}

// leerLetra lee un fichero regular de letra; false si no se puede o pasa del
// tope.
func leerLetra(ruta string) ([]byte, bool) {
	info, err := os.Stat(ruta)
	if err != nil || !info.Mode().IsRegular() {
		return nil, false
	}
	fichero, err := os.Open(ruta)
	if err != nil {
		return nil, false
	}
	defer fichero.Close()
	return leerConTope(fichero)
}

// leerConTope lee hasta topeLetraBytes; false si falla la lectura o hay más.
func leerConTope(r io.Reader) ([]byte, bool) {
	datos, err := io.ReadAll(io.LimitReader(r, topeLetraBytes+1))
	if err != nil || len(datos) > topeLetraBytes {
		return nil, false
	}
	return datos, true
}

// esFalloPasajero dice si un estado HTTP habla del servicio y no de la letra:
// volver a preguntar más tarde puede dar otra respuesta.
func esFalloPasajero(estado int) bool {
	return estado >= http.StatusInternalServerError || estado == http.StatusTooManyRequests
}

// leerFlujo baja un flujo de letra de Plex. El plazo cubre también el cuerpo.
// Devuelve los datos, si los hay, y si hubo un fallo de red o del servicio.
func (l *Letras) leerFlujo(ctx context.Context, servidor plex.Servidor, f flujoPlex) ([]byte, bool) {
	ctx, cancelar := context.WithTimeout(ctx, l.plazoFlujo)
	defer cancelar()
	respuesta, err := l.Plex.Pedir(ctx, servidor.BaseURI, textoDe(f.Key),
		plex.Opciones{Token: servidor.Token, Plazo: l.plazoFlujo})
	if err != nil {
		return nil, true
	}
	defer respuesta.Body.Close()
	if respuesta.StatusCode < 200 || respuesta.StatusCode > 299 {
		return nil, esFalloPasajero(respuesta.StatusCode)
	}
	datos, ok := leerConTope(respuesta.Body)
	return datos, !ok
}

// letraDePlex prueba los flujos de letra de Plex, los lrc primero. El segundo
// valor dice si algún flujo falló por la red o el servicio.
func (l *Letras) letraDePlex(ctx context.Context, servidor plex.Servidor, flujos []flujoPlex) (*conLetra, bool) {
	ordenados := append([]flujoPlex(nil), flujos...)
	sort.SliceStable(ordenados, func(i, j int) bool {
		return esLrc(ordenados[i]) && !esLrc(ordenados[j])
	})
	falloRed := false
	for _, f := range ordenados {
		datos, falloFlujo := l.leerFlujo(ctx, servidor, f)
		if falloFlujo {
			falloRed = true
		}
		if datos == nil {
			continue
		}
		texto := textoUTF8(datos)
		if strings.HasPrefix(js.Recortar(texto), "{") {
			var ok bool
			texto, ok = lrcDeJSONPlex(texto)
			if !ok {
				continue
			}
		}
		sincronizada := esLrc(f) || reMarcaSuelta.MatchString(texto)
		if letra := respuestaDe(texto, sincronizada, "plex"); letra != nil {
			return letra, falloRed
		}
	}
	return nil, falloRed
}

// esLrc dice si un flujo es de formato lrc.
func esLrc(f flujoPlex) bool {
	s := textoDe(f.Format)
	if s == "" {
		s = textoDe(f.Codec)
	}
	return reLrc.MatchString(s)
}

// lrcDeJSONPlex convierte el JSON de letra de Plex en texto .lrc; false
// donde el JavaScript pasaba al flujo siguiente.
func lrcDeJSONPlex(cuerpo string) (string, bool) {
	var j cuerpoLetraPlex
	if err := json.Unmarshal([]byte(cuerpo), &j); err != nil {
		return "", false
	}
	if j.MediaContainer == nil || len(j.MediaContainer.Lyrics) == 0 || j.MediaContainer.Lyrics[0] == nil {
		return "", false
	}
	lineas := make([]string, 0)
	for _, linea := range j.MediaContainer.Lyrics[0].Line {
		if linea == nil {
			return "", false
		}
		x := ""
		for _, tramo := range linea.Span {
			if tramo == nil {
				return "", false
			}
			x += textoDe(tramo.Text)
		}
		if x == "" {
			x = textoDe(linea.Text)
		}
		if ms, ok := numeroDe(linea.StartOffset); ok {
			t := ms / 1000
			minutos := completarIzquierda(textoEntero(math.Floor(t/60)), 2, '0')
			segundos := completarIzquierda(js.FijarDecimales(math.Mod(t, 60), 2), 5, '0')
			lineas = append(lineas, "["+minutos+":"+segundos+"]"+x)
			continue
		}
		lineas = append(lineas, x)
	}
	return strings.Join(lineas, "\n"), true
}

// completarIzquierda es padStart: repite relleno por la izquierda hasta
// longitud. Si ya es más largo, se queda igual.
func completarIzquierda(s string, longitud int, relleno byte) string {
	for len(s) < longitud {
		s = string(relleno) + s
	}
	return s
}

// letraDeFuera consulta LRCLIB. El segundo valor dice si no se pudo saber por un
// fallo de la red o del servicio; un 404 es la respuesta «no la tengo».
func (l *Letras) letraDeFuera(ctx context.Context, artista, tema, album string, segundos float64) (*conLetra, bool) {
	if !l.LetrasFuera || artista == "" || tema == "" {
		return nil, false
	}
	consulta := "artist_name=" + codificarFormulario(artista) +
		"&track_name=" + codificarFormulario(tema) +
		"&album_name=" + codificarFormulario(album) +
		"&duration=" + codificarFormulario(textoEntero(js.Redondear(segundos)))

	ctx, cancelar := context.WithTimeout(ctx, l.plazoLRCLIB)
	defer cancelar()

	peticion, err := http.NewRequestWithContext(ctx, http.MethodGet, l.BaseLRCLIB+"/api/get?"+consulta, nil)
	if err != nil {
		return nil, true
	}
	peticion.Header.Set("User-Agent",
		version.Nombre+"/"+version.Numero+" (reproductor personal de Plex)")

	respuesta, err := l.HTTP.Do(peticion)
	if err != nil {
		return nil, true
	}
	defer respuesta.Body.Close()
	if respuesta.StatusCode < 200 || respuesta.StatusCode > 299 {
		return nil, esFalloPasajero(respuesta.StatusCode)
	}
	datos, ok := leerConTope(respuesta.Body)
	if !ok {
		return nil, true
	}
	var d respuestaLRCLIB
	if err := json.Unmarshal([]byte(textoUTF8(datos)), &d); err != nil {
		return nil, true
	}
	if esVerdadero(d.Instrumental) {
		return nil, false
	}
	if letra := respuestaDe(textoDe(d.SyncedLyrics), true, "lrclib"); letra != nil {
		return letra, false
	}
	return respuestaDe(textoDe(d.PlainLyrics), false, "lrclib"), false
}

// textoDe devuelve v si es un texto de JSON y "" si no.
func textoDe(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// numeroDe devuelve v y true si es un número de JSON, y 0 y false si no.
func numeroDe(v any) (float64, bool) {
	if n, ok := v.(float64); ok {
		return n, true
	}
	return 0, false
}

// esVerdadero es la conversión a booleano de JavaScript de un valor de JSON.
func esVerdadero(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case float64:
		return x != 0
	case string:
		return x != ""
	default:
		return true
	}
}

// textoEntero es String(x) de JavaScript para un entero finito.
func textoEntero(x float64) string {
	if x == 0 {
		return "0"
	}
	if math.Abs(x) < 1e21 {
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return strconv.FormatFloat(x, 'e', -1, 64)
}

// codificarFormulario codifica un valor como lo serializa URLSearchParams.
func codificarFormulario(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' ||
			c == '*' || c == '-' || c == '.' || c == '_' {
			b.WriteByte(c)
			continue
		}
		if c == ' ' {
			b.WriteByte('+')
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&0x0F])
	}
	return b.String()
}
