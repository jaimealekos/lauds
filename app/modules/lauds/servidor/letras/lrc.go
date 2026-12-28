// Análisis de letras: de un texto .lrc o plano a las líneas de la respuesta.
//
// Porta el bloque «letras» de server.js (líneas 1684-1735 y 1721-1725): el
// formato .lrc, el texto plano, la detección de instrumentales y la forma de la
// respuesta con letra. Todo lo que aquí se decide es lo que verá el reproductor
// cuando pida la letra de una pista.
package letras

import (
	"encoding/json"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"lauds/modules/lauds/servidor/js"
)

// conLetra es la respuesta con letra, con las claves en el orden del
// JavaScript.
type conLetra struct {
	Hay          bool         `json:"hay"` // siempre true
	Sincronizada bool         `json:"sincronizada"`
	Fuente       string       `json:"fuente"` // "fichero", "plex" o "lrclib"
	Lineas       []lineaLetra `json:"lineas"` // nunca vacía
}

// lineaLetra es una línea de letra. T solo existe en las sincronizadas, y
// cada línea tiene su propio puntero.
type lineaLetra struct {
	T *instante `json:"t,omitempty"`
	X string    `json:"x"`
}

// instante es el segundo de entrada de una línea sincronizada.
type instante float64

// MarshalJSON escribe el número como JSON.stringify: null si es infinito o
// NaN y json.Marshal(float64(i)) en otro caso.
func (i instante) MarshalJSON() ([]byte, error) {
	v := float64(i)
	if math.IsInf(v, 0) || math.IsNaN(v) {
		return []byte("null"), nil
	}
	return json.Marshal(v)
}

// Expresiones de parsearLrc y esInstrumental. El \s de JavaScript es
// js.ClaseEspacio y \d es [0-9]; la bandera i sin u solo iguala letras ASCII,
// así que se escribe con clases y nunca con (?i).
var (
	reDesfase   = regexp.MustCompile(`^` + js.ClaseEspacio + `*\[[oO][fF][fF][sS][eE][tT]:` + js.ClaseEspacio + `*([+-]?[0-9]+)` + js.ClaseEspacio + `*\]`)
	reMarca     = regexp.MustCompile(`\[([0-9]{1,3}):([0-9]{1,2})(?:[.:]([0-9]{1,3}))?\]`)
	reCorchetes = regexp.MustCompile(`\[[^\]]*\]`)
	reEspacios  = regexp.MustCompile(js.ClaseEspacio + `+`)
)

// textoUTF8 convierte bytes en texto como Response.text() de Node.
func textoUTF8(datos []byte) string {
	// undici quita un BOM y el TextDecoder que usa después, otro. fs.readFileSync
	// no quitaba ninguno, pero el resultado no cambia: los análisis ignoran los
	// U+FEFF del principio.
	for i := 0; i < 2; i++ {
		if len(datos) >= 3 && datos[0] == 0xEF && datos[1] == 0xBB && datos[2] == 0xBF {
			datos = datos[3:]
			continue
		}
		break
	}
	if utf8.Valid(datos) {
		return string(datos)
	}
	var b strings.Builder
	b.Grow(len(datos))
	for i := 0; i < len(datos); {
		r, tam := utf8.DecodeRune(datos[i:])
		if r != utf8.RuneError || tam != 1 {
			b.Write(datos[i : i+tam])
			i += tam
			continue
		}
		// Byte inválido: un U+FFFD y se salta su subparte máxima (WHATWG).
		b.WriteRune(utf8.RuneError)
		i += subparteMaxima(datos[i:])
	}
	return b.String()
}

// subparteMaxima devuelve cuántos bytes ocupa la subparte máxima del primer
// byte inválido de datos, como TextDecoder de WHATWG: 1 si no es una cabecera
// UTF-8 válida y, si lo es, la cabecera más las continuaciones que encajen en
// su rango.
func subparteMaxima(datos []byte) int {
	var rangos [][2]byte
	switch b := datos[0]; {
	case b >= 0xC2 && b <= 0xDF:
		rangos = [][2]byte{{0x80, 0xBF}}
	case b == 0xE0:
		rangos = [][2]byte{{0xA0, 0xBF}, {0x80, 0xBF}}
	case b >= 0xE1 && b <= 0xEC, b >= 0xEE && b <= 0xEF:
		rangos = [][2]byte{{0x80, 0xBF}, {0x80, 0xBF}}
	case b == 0xED:
		rangos = [][2]byte{{0x80, 0x9F}, {0x80, 0xBF}}
	case b == 0xF0:
		rangos = [][2]byte{{0x90, 0xBF}, {0x80, 0xBF}, {0x80, 0xBF}}
	case b >= 0xF1 && b <= 0xF3:
		rangos = [][2]byte{{0x80, 0xBF}, {0x80, 0xBF}, {0x80, 0xBF}}
	case b == 0xF4:
		rangos = [][2]byte{{0x80, 0x8F}, {0x80, 0xBF}, {0x80, 0xBF}}
	default:
		return 1
	}
	n := 1
	for _, r := range rangos {
		if n >= len(datos) || datos[n] < r[0] || datos[n] > r[1] {
			break
		}
		n++
	}
	return n
}

// partirLineas es texto.split(/\r?\n/).
func partirLineas(texto string) []string {
	trozos := strings.Split(texto, "\n")
	for i := 0; i < len(trozos)-1; i++ {
		trozos[i] = strings.TrimSuffix(trozos[i], "\r")
	}
	return trozos
}

// parsearLrc convierte un .lrc en líneas con su segundo de entrada.
func parsearLrc(texto string) []lineaLetra {
	lineas := make([]lineaLetra, 0)
	desfase := 0.0
	for _, cruda := range partirLineas(texto) {
		if g := reDesfase.FindStringSubmatch(cruda); g != nil {
			n, _ := strconv.ParseFloat(g[1], 64)
			desfase = n / 1000
			continue
		}
		marcas := reMarca.FindAllStringSubmatch(cruda, -1)
		if len(marcas) == 0 {
			continue
		}
		resto := js.Recortar(reMarca.ReplaceAllLiteralString(cruda, ""))
		for _, m := range marcas {
			minutos, _ := strconv.Atoi(m[1])
			segundos, _ := strconv.Atoi(m[2])
			frac := 0.0
			if m[3] != "" {
				cifras := m[3]
				for len(cifras) < 3 {
					cifras += "0"
				}
				entero, _ := strconv.Atoi(cifras)
				frac = float64(entero) / 1000
			}
			t := float64(minutos*60+segundos) + frac + desfase
			v, _ := strconv.ParseFloat(js.FijarDecimales(t, 2), 64)
			v = math.Max(0, v)
			i := instante(v)
			lineas = append(lineas, lineaLetra{T: &i, X: resto})
		}
	}
	sort.SliceStable(lineas, func(i, j int) bool { return *lineas[i].T < *lineas[j].T })
	for _, linea := range lineas {
		if linea.X != "" {
			return lineas
		}
	}
	return make([]lineaLetra, 0)
}

// parsearPlano convierte un texto en líneas sin tiempo.
func parsearPlano(texto string) []lineaLetra {
	trozos := partirLineas(texto)
	for i := range trozos {
		trozos[i] = js.Recortar(trozos[i])
	}
	for len(trozos) > 0 && trozos[0] == "" {
		trozos = trozos[1:]
	}
	for len(trozos) > 0 && trozos[len(trozos)-1] == "" {
		trozos = trozos[:len(trozos)-1]
	}
	lineas := make([]lineaLetra, 0, len(trozos))
	for _, trozo := range trozos {
		lineas = append(lineas, lineaLetra{X: trozo})
	}
	return lineas
}

// esInstrumental dice si el texto solo dice que la pista es instrumental.
func esInstrumental(texto string) bool {
	limpio := reCorchetes.ReplaceAllLiteralString(texto, "")
	limpio = reEspacios.ReplaceAllLiteralString(limpio, " ")
	limpio = js.Recortar(limpio)
	// toLowerCase convierte İ en i más un punto combinante; strings.ToLower en i
	// a secas, que haría pasar İnstrumental por instrumental.
	limpio = strings.ToLower(strings.ReplaceAll(limpio, "\u0130", "i\u0307"))
	return limpio == "" || limpio == "instrumental" || limpio == "sin letra" || limpio == "no lyrics"
}

// respuestaDe construye la respuesta con letra o nil si no hay letra.
func respuestaDe(texto string, sincronizada bool, fuente string) *conLetra {
	if texto == "" || esInstrumental(texto) {
		return nil
	}
	if sincronizada {
		if lineas := parsearLrc(texto); len(lineas) > 0 {
			return &conLetra{Hay: true, Sincronizada: true, Fuente: fuente, Lineas: lineas}
		}
	}
	if lineas := parsearPlano(texto); len(lineas) > 0 {
		return &conLetra{Hay: true, Sincronizada: false, Fuente: fuente, Lineas: lineas}
	}
	return nil
}
