// Lee transcripciones de Podcasting 2.0: JSON con segmentos, WebVTT y SRT, y
// las convierte a una lista de segmentos uniforme.
//
// Une los segmentos consecutivos del mismo hablante si entre ellos pasa menos
// de un segundo (ver `unionMaxima`). No toca la red: recibe el contenido ya
// descargado.
package transcripciones

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"regexp"
	"strconv"
	"strings"
)

// Segmento es un trozo de transcripción, ya en los nombres de la arquitectura.
type Segmento struct {
	T     float64 `json:"t"`
	Fin   float64 `json:"fin"`
	Texto string  `json:"texto"`
	Quien string  `json:"quien,omitempty"`
}

// ErrTipo es el error que se devuelve con un tipo de transcripción que no
// sabemos leer.
var ErrTipo = errors.New("Tipo de transcripción no admitido")

// unionMaxima es el hueco máximo, en segundos, para pegar dos segmentos
// consecutivos del mismo hablante.
const unionMaxima = 1.0

// topeTranscripcion es lo máximo que se acepta leer de una transcripción JSON.
const topeTranscripcion = 5 << 20

// docJSON es el JSON de transcripción de Podcasting 2.0.
type docJSON struct {
	Segments []segJSON `json:"segments"`
}

// segJSON es un segmento del JSON.
type segJSON struct {
	StartTime float64 `json:"startTime"`
	EndTime   float64 `json:"endTime"`
	Body      string  `json:"body"`
	Speaker   string  `json:"speaker"`
}

// reEtiqueta localiza las etiquetas HTML/XML de un texto.
var reEtiqueta = regexp.MustCompile(`<[^>]*>`)

// reHablante reconoce el `Nombre` de un `<v Nombre>texto` de WebVTT.
var reHablante = regexp.MustCompile(`^<v(?:\.[^ >]+)?\s+([^>]+)>`)

// Leer convierte la transcripción al modelo de la casa según su tipo MIME. Un
// tipo desconocido devuelve ErrTipo.
func Leer(r io.Reader, tipo string) ([]Segmento, error) {
	switch base(tipo) {
	case "application/json":
		return leerJSON(r)
	case "text/vtt":
		return leerCues(r)
	case "application/x-subrip", "application/srt":
		return leerCues(r)
	default:
		return nil, ErrTipo
	}
}

// base deja un MIME sin parámetros y en minúsculas.
func base(tipo string) string {
	if i := strings.IndexByte(tipo, ';'); i >= 0 {
		tipo = tipo[:i]
	}
	return strings.ToLower(strings.TrimSpace(tipo))
}

// leerJSON analiza el JSON de transcripción y une los segmentos.
func leerJSON(r io.Reader) ([]Segmento, error) {
	datos, err := io.ReadAll(io.LimitReader(r, topeTranscripcion+1))
	if err != nil {
		return nil, fmt.Errorf("No se pudo leer el JSON de la transcripción: %s", err)
	}
	if len(datos) > topeTranscripcion {
		return nil, fmt.Errorf("La transcripción pasa de %d MB", topeTranscripcion>>20)
	}
	var doc docJSON
	if err := json.Unmarshal(datos, &doc); err != nil {
		return nil, fmt.Errorf("El JSON de la transcripción no es válido: %s", err)
	}
	segmentos := make([]Segmento, 0, len(doc.Segments))
	for _, s := range doc.Segments {
		segmentos = append(segmentos, Segmento{
			T:     s.StartTime,
			Fin:   s.EndTime,
			Texto: limpiar(s.Body),
			Quien: strings.TrimSpace(s.Speaker),
		})
	}
	return unir(segmentos), nil
}

// leerCues analiza WebVTT o SRT: sirven los renglones `tiempo --> tiempo` y el
// texto que va debajo hasta la línea en blanco.
func leerCues(r io.Reader) ([]Segmento, error) {
	segmentos := []Segmento{}
	lector := bufio.NewScanner(r)
	// Un renglón de texto largo no debe cortar la lectura.
	lector.Buffer(make([]byte, 0, 64<<10), 1<<20)

	for lector.Scan() {
		renglon := strings.TrimSpace(strings.TrimPrefix(lector.Text(), "\uFEFF"))
		inicio, fin, ok := tiempos(renglon)
		if !ok {
			continue
		}
		lineas := []string{}
		for lector.Scan() {
			texto := strings.TrimSpace(lector.Text())
			if texto == "" {
				break
			}
			lineas = append(lineas, texto)
		}
		if len(lineas) == 0 {
			continue
		}
		crudo := strings.Join(lineas, " ")
		segmentos = append(segmentos, Segmento{
			T:     inicio,
			Fin:   fin,
			Texto: limpiar(quitarHablante(crudo)),
			Quien: hablante(crudo),
		})
	}
	if err := lector.Err(); err != nil {
		return nil, fmt.Errorf("No se pudo leer la transcripción: %s", err)
	}
	return unir(segmentos), nil
}

// tiempos reconoce un renglón con `inicio --> fin` y devuelve los segundos. En
// WebVTT el fin puede llevar ajustes detrás, que se ignoran.
func tiempos(renglon string) (float64, float64, bool) {
	i := strings.Index(renglon, "-->")
	if i < 0 {
		return 0, 0, false
	}
	inicio, ok := aSegundos(strings.TrimSpace(renglon[:i]))
	if !ok {
		return 0, 0, false
	}
	derecha := strings.TrimSpace(renglon[i+3:])
	if espacio := strings.IndexAny(derecha, " \t"); espacio >= 0 {
		derecha = derecha[:espacio]
	}
	fin, ok := aSegundos(derecha)
	if !ok {
		return 0, 0, false
	}
	return inicio, fin, true
}

// aSegundos convierte `HH:MM:SS.mmm`, `MM:SS.mmm` o `SS.mmm` (con punto o coma)
// a segundos.
func aSegundos(texto string) (float64, bool) {
	if texto == "" {
		return 0, false
	}
	texto = strings.Replace(texto, ",", ".", 1)
	partes := strings.Split(texto, ":")
	if len(partes) > 3 {
		return 0, false
	}
	total := 0.0
	for _, parte := range partes {
		valor, err := strconv.ParseFloat(strings.TrimSpace(parte), 64)
		if err != nil || valor < 0 {
			return 0, false
		}
		total = total*60 + valor
	}
	return total, true
}

// hablante extrae el nombre de un `<v Nombre>`, o "".
func hablante(texto string) string {
	if m := reHablante.FindStringSubmatch(strings.TrimSpace(texto)); m != nil {
		return strings.TrimSpace(html.UnescapeString(m[1]))
	}
	return ""
}

// quitarHablante quita la etiqueta `<v ...>` del principio.
func quitarHablante(texto string) string {
	return reHablante.ReplaceAllString(strings.TrimSpace(texto), "")
}

// limpiar quita las etiquetas y descodifica las entidades HTML del texto.
func limpiar(texto string) string {
	texto = reEtiqueta.ReplaceAllString(texto, "")
	return strings.TrimSpace(html.UnescapeString(texto))
}

// unir pega los segmentos consecutivos del mismo hablante separados por menos
// de unionMaxima segundos.
func unir(segmentos []Segmento) []Segmento {
	salida := make([]Segmento, 0, len(segmentos))
	for _, segmento := range segmentos {
		if len(salida) == 0 {
			salida = append(salida, segmento)
			continue
		}
		anterior := &salida[len(salida)-1]
		if anterior.Quien == segmento.Quien && segmento.T-anterior.Fin < unionMaxima {
			anterior.Fin = segmento.Fin
			anterior.Texto = strings.TrimSpace(anterior.Texto + " " + segmento.Texto)
			continue
		}
		salida = append(salida, segmento)
	}
	return salida
}
