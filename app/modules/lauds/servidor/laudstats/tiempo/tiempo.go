// El tiempo oído en lauds, por usuario y hora UTC.
//
// Plex rellena statistics_media cuando sirve él el audio, pero lauds sirve los
// ficheros directamente y solo avisa con /:/scrobble: lo que suena en lauds no
// suma ni un segundo a las horas reales de laudstats. Este almacén lleva esa
// cuenta aparte, en un fichero propio junto al de laudstats.
package tiempo

import (
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"sync"
	"time"

	"lauds/modules/lauds/servidor/disco"
)

// segundosPorHora es la duración de la hora en la que se agrupan las filas.
const segundosPorHora int64 = 3600

// Fila es lo oído por un usuario durante una hora. Hora es el inicio de esa
// hora UTC en unix s (en - en%3600), y hay una fila por (usuario, hora).
type Fila struct {
	Usuario  string `json:"usuario"`
	Hora     int64  `json:"hora"`
	Segundos int64  `json:"segundos"`
}

// Almacen guarda las filas en memoria y las persiste en su fichero.
type Almacen struct {
	ruta string

	mu    sync.Mutex
	filas []Fila
}

// Cargar lee el fichero del tiempo oído. Un fichero ausente es un almacén
// vacío; uno ilegible o corrupto devuelve un error que dice qué hacer.
func Cargar(ruta string) (*Almacen, error) {
	a := &Almacen{ruta: ruta, filas: []Fila{}}
	filas := []Fila{}
	if err := disco.LeerJSON(ruta, &filas); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return a, nil
		}
		return nil, fmt.Errorf("no se pudo leer el tiempo de escucha de %s: %w; arréglalo o borra el fichero para empezar de cero", ruta, err)
	}
	a.filas = filas
	return a, nil
}

// Sumar suma segundos a la fila de (usuario, hora de en), la crea si falta y
// escribe el fichero. Si la escritura falla, la memoria no cambia.
func (a *Almacen) Sumar(usuario string, en time.Time, segundos int64) error {
	hora := en.Unix()
	hora -= hora % segundosPorHora

	a.mu.Lock()
	defer a.mu.Unlock()

	// Se trabaja sobre una copia: así un fallo de escritura deja intacto lo
	// que ya había en memoria.
	nuevas := make([]Fila, len(a.filas), len(a.filas)+1)
	copy(nuevas, a.filas)
	encontrada := false
	for i := range nuevas {
		if nuevas[i].Usuario == usuario && nuevas[i].Hora == hora {
			nuevas[i].Segundos += segundos
			encontrada = true
			break
		}
	}
	if !encontrada {
		nuevas = append(nuevas, Fila{Usuario: usuario, Hora: hora, Segundos: segundos})
	}
	if err := disco.GuardarJSON(a.ruta, nuevas); err != nil {
		return fmt.Errorf("no se pudo guardar el tiempo de escucha en %s: %w", a.ruta, err)
	}
	a.filas = nuevas
	return nil
}

// Filas devuelve una copia ordenada por (hora, usuario).
func (a *Almacen) Filas() []Fila {
	a.mu.Lock()
	defer a.mu.Unlock()
	copia := make([]Fila, len(a.filas))
	copy(copia, a.filas)
	sort.Slice(copia, func(i, j int) bool {
		if copia[i].Hora != copia[j].Hora {
			return copia[i].Hora < copia[j].Hora
		}
		return copia[i].Usuario < copia[j].Usuario
	})
	return copia
}
