// El historial de radio: los títulos que han sonado, un fichero por día local.
//
// Cada día es un fichero `AAAA-MM-DD.jsonl` dentro de la carpeta del historial,
// con una `Entrada` JSON por línea y `\n` al final. `Ultimos` mantiene en
// memoria hasta 50 entradas por emisora (las de hoy y ayer al arrancar, y las
// nuevas al anotar) para que el reproductor pida lo último sin leer disco.
//
// Los días son del reloj local del proceso, pero la zona se toma del reloj
// inyectado (`ahora`) y no de `time.Local`: así las pruebas fijan la suya.
package historial

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"lauds/modules/lauds/servidor/fallo"
)

// maxUltimos es el tope de entradas que se recuerdan por emisora.
const maxUltimos = 50

// topeDiaBytes es lo máximo que crece el fichero de un día: una emisora hostil
// puede cambiar de título sin parar, y el fichero entero se lee al arrancar.
const topeDiaBytes = 16 << 20

// Entrada es una línea del historial.
type Entrada struct {
	Hora    int64  `json:"h"` // unix s
	Emisora string `json:"e"` // id
	Nombre  string `json:"n"` // nombre de la emisora en ese momento
	Titulo  string `json:"t"`
}

// Historial guarda el historial en disco y las últimas entradas en memoria. El
// mutex protege ambas cosas: dos `Anotar` a la vez no se pisan ni corrompen la
// memoria.
type Historial struct {
	mu      sync.Mutex
	carpeta string
	ahora   func() time.Time
	ultimos map[string][]Entrada // por emisora, del más nuevo al más viejo
	lleno   string               // último día avisado de que llegó a topeDiaBytes
}

// NuevoHistorial usa carpeta (DATA_DIR/radio/historial; la crea) y carga en
// memoria las entradas de hoy y ayer para Ultimos.
func NuevoHistorial(carpeta string, ahora func() time.Time) (*Historial, error) {
	if err := os.MkdirAll(carpeta, 0o755); err != nil {
		return nil, err
	}
	h := &Historial{
		carpeta: carpeta,
		ahora:   ahora,
		ultimos: make(map[string][]Entrada),
	}

	momento := ahora()
	loc := momento.Location()
	base := momento.In(loc)
	todas := make([]Entrada, 0)
	for i := 0; i < 2; i++ {
		dia := base.AddDate(0, 0, -i).Format("2006-01-02")
		entradas, err := h.leerDia(dia)
		if err != nil {
			return nil, err
		}
		todas = append(todas, entradas...)
	}
	sort.SliceStable(todas, func(i, j int) bool { return todas[i].Hora > todas[j].Hora })
	for _, e := range todas {
		if len(h.ultimos[e.Emisora]) >= maxUltimos {
			continue
		}
		h.ultimos[e.Emisora] = append(h.ultimos[e.Emisora], e)
	}
	return h, nil
}

// Anotar añade una línea al fichero del día local de e.Hora. No anota si el
// título está vacío o es igual (sin distinguir mayúsculas, recortado) al
// último anotado de esa emisora, ni si el fichero del día llegó a topeDiaBytes.
func (h *Historial) Anotar(e Entrada) error {
	titulo := strings.TrimSpace(e.Titulo)
	if titulo == "" {
		return nil
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	if ultimos := h.ultimos[e.Emisora]; len(ultimos) > 0 {
		if strings.EqualFold(strings.TrimSpace(ultimos[0].Titulo), titulo) {
			return nil
		}
	}

	loc := h.ahora().Location()
	dia := time.Unix(e.Hora, 0).In(loc).Format("2006-01-02")
	if info, err := os.Stat(h.rutaDia(dia)); err == nil && info.Size() >= topeDiaBytes {
		if h.lleno != dia {
			h.lleno = dia
			log.Printf("historial: %s llegó a %d MiB; no se anotan más títulos ese día", dia, topeDiaBytes>>20)
		}
		return nil
	}
	linea, err := json.Marshal(e)
	if err != nil {
		return err
	}
	fichero, err := os.OpenFile(h.rutaDia(dia), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := fichero.Write(append(linea, '\n')); err != nil {
		fichero.Close()
		return err
	}
	if err := fichero.Close(); err != nil {
		return err
	}

	nuevos := append([]Entrada{e}, h.ultimos[e.Emisora]...)
	if len(nuevos) > maxUltimos {
		nuevos = nuevos[:maxUltimos]
	}
	h.ultimos[e.Emisora] = nuevos
	return nil
}

// Dias devuelve los días con historial ("AAAA-MM-DD"), del más nuevo al más
// viejo. Ignora los ficheros que no tengan ese nombre exacto.
func (h *Historial) Dias() ([]string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	entradas, err := os.ReadDir(h.carpeta)
	if err != nil {
		return nil, err
	}
	dias := make([]string, 0, len(entradas))
	for _, entrada := range entradas {
		if entrada.IsDir() {
			continue
		}
		nombre := entrada.Name()
		if !strings.HasSuffix(nombre, ".jsonl") {
			continue
		}
		dia := strings.TrimSuffix(nombre, ".jsonl")
		if !diaValido(dia) {
			continue
		}
		dias = append(dias, dia)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(dias)))
	return dias, nil
}

// Dia devuelve las entradas de ese día del más nuevo al más viejo. Un formato
// inválido es un fallo 400; sin fichero, lista vacía; las líneas que no son
// JSON válido se saltan dejando constancia en el registro.
func (h *Historial) Dia(dia string) ([]Entrada, error) {
	if !diaValido(dia) {
		return nil, fallo.Nuevo(400, "El día tiene que ir como AAAA-MM-DD")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.leerDia(dia)
}

// Ultimos devuelve, de la memoria, las n entradas más nuevas de una emisora
// (del más nuevo al más viejo). n se recorta a 50.
func (h *Historial) Ultimos(emisora string, n int) []Entrada {
	if n > maxUltimos {
		n = maxUltimos
	}
	if n <= 0 {
		return []Entrada{}
	}
	h.mu.Lock()
	defer h.mu.Unlock()

	ultimos := h.ultimos[emisora]
	if n > len(ultimos) {
		n = len(ultimos)
	}
	resultado := make([]Entrada, n)
	copy(resultado, ultimos[:n])
	return resultado
}

// Podar borra los ficheros de días anteriores a hoy-(dias-1). Con dias < 1 no
// hace nada.
func (h *Historial) Podar(dias int) error {
	if dias < 1 {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()

	loc := h.ahora().Location()
	momento := h.ahora().In(loc)
	limite := time.Date(momento.Year(), momento.Month(), momento.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, -(dias - 1))

	entradas, err := os.ReadDir(h.carpeta)
	if err != nil {
		return err
	}
	for _, entrada := range entradas {
		if entrada.IsDir() {
			continue
		}
		nombre := entrada.Name()
		if !strings.HasSuffix(nombre, ".jsonl") {
			continue
		}
		dia := strings.TrimSuffix(nombre, ".jsonl")
		if !diaValido(dia) {
			continue
		}
		fecha, err := time.ParseInLocation("2006-01-02", dia, loc)
		if err != nil {
			continue
		}
		if fecha.Before(limite) {
			if err := os.Remove(filepath.Join(h.carpeta, nombre)); err != nil {
				return err
			}
		}
	}
	return nil
}

// leerDia lee y ordena el fichero de un día. Da por hecho que se llama con el
// mutex cogido (o antes de publicar el Historial).
func (h *Historial) leerDia(dia string) ([]Entrada, error) {
	ruta := h.rutaDia(dia)
	datos, err := os.ReadFile(ruta)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return []Entrada{}, nil
		}
		return nil, err
	}
	entradas := make([]Entrada, 0)
	for i, linea := range strings.Split(string(datos), "\n") {
		if strings.TrimSpace(linea) == "" {
			continue
		}
		var e Entrada
		if err := json.Unmarshal([]byte(linea), &e); err != nil {
			log.Printf("historial: %s línea %d no es JSON válido (%s)", filepath.Base(ruta), i+1, err.Error())
			continue
		}
		entradas = append(entradas, e)
	}
	sort.SliceStable(entradas, func(i, j int) bool { return entradas[i].Hora > entradas[j].Hora })
	return entradas, nil
}

// rutaDia es el fichero del historial de un día.
func (h *Historial) rutaDia(dia string) string {
	return filepath.Join(h.carpeta, dia+".jsonl")
}

// diaValido indica si el texto es una fecha exacta AAAA-MM-DD.
func diaValido(dia string) bool {
	fecha, err := time.Parse("2006-01-02", dia)
	if err != nil {
		return false
	}
	return fecha.Format("2006-01-02") == dia
}

// renombrarRoto aparta un fichero ilegible o corrupto a <ruta>.roto-<marca> y
// devuelve el nombre nuevo, o "" si no se pudo apartar.
func renombrarRoto(ruta string, marca time.Time) string {
	destino := ruta + ".roto-" + marca.Format("20060102-150405")
	if err := os.Rename(ruta, destino); err != nil {
		return ""
	}
	return filepath.Base(destino)
}
