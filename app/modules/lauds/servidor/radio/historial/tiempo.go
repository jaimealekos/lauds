// El tiempo escuchado de radio, por emisora y día.
//
// `tiempo.json` guarda, por día local, los segundos y el nombre de cada
// emisora: `{"AAAA-MM-DD": {"<id>": {"nombre":"...","segundos":n}}}`. Se
// reescribe entero con `disco.GuardarJSON` bajo el mutex. `Sumar` reparte un
// intervalo entre los días locales que toca, cortando a medianoche, y solo
// sustituye la memoria si el guardado fue bien.
package historial

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"lauds/modules/lauds/servidor/disco"
)

// maxIntervalo es el mayor intervalo admitido por Sumar (24 h).
const maxIntervalo = 24 * time.Hour

// Fila de tiempo escuchado.
type Fila struct {
	Dia      string `json:"dia"`
	Emisora  string `json:"emisora"`
	Nombre   string `json:"nombre,omitempty"`
	Segundos int64  `json:"segundos"`
}

// entradaTiempo es lo que se guarda por emisora y día: los segundos y el nombre
// de la emisora en ese momento, para poder mostrarlo aunque ya no esté en la
// lista.
type entradaTiempo struct {
	Nombre   string `json:"nombre,omitempty"`
	Segundos int64  `json:"segundos"`
}

// UnmarshalJSON admite el formato nuevo `{"nombre":…,"segundos":…}` y el
// antiguo, que era solo el número de segundos.
func (e *entradaTiempo) UnmarshalJSON(datos []byte) error {
	var segundos int64
	if err := json.Unmarshal(datos, &segundos); err == nil {
		e.Nombre = ""
		e.Segundos = segundos
		return nil
	}
	type sinMetodos entradaTiempo
	var entrada sinMetodos
	if err := json.Unmarshal(datos, &entrada); err != nil {
		return err
	}
	*e = entradaTiempo(entrada)
	return nil
}

// Tiempo guarda los segundos por día y emisora, en disco y en memoria. El mutex
// protege el mapa y la escritura.
type Tiempo struct {
	mu    sync.Mutex
	ruta  string
	dias  map[string]map[string]entradaTiempo
	ahora func() time.Time
}

// CargarTiempo lee ruta. Sin fichero → vacío y aviso "". Si el JSON no es un
// objeto, lo aparta a <ruta>.roto-<marca> y avisa. Un error de E/S no es
// corrupción: se devuelve el error sin apartar el fichero ni arrancar en vacío.
func CargarTiempo(ruta string) (*Tiempo, string, error) {
	tiempos := &Tiempo{ruta: ruta, dias: make(map[string]map[string]entradaTiempo), ahora: time.Now}
	datos, err := os.ReadFile(ruta)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return tiempos, "", nil
		}
		return nil, "", err
	}
	dias := make(map[string]map[string]entradaTiempo)
	if err := json.Unmarshal(datos, &dias); err != nil {
		return tiempos, avisoTiempo(ruta, time.Now(), fmt.Sprintf("no es JSON válido (%s)", err.Error())), nil
	}
	tiempos.dias = dias
	return tiempos, "", nil
}

// Sumar reparte el intervalo [desde, hasta) entre los días locales que toca
// (corta a medianoche), suma segundos enteros (redondeo hacia abajo de cada
// tramo) y guarda junto al nombre de la emisora. Intervalos vacíos o al revés no
// hacen nada. La memoria solo se sustituye si el guardado fue bien.
func (t *Tiempo) Sumar(emisora, nombre string, desde, hasta time.Time) error {
	if !hasta.After(desde) {
		return nil
	}
	if hasta.Sub(desde) > maxIntervalo {
		return fmt.Errorf("el intervalo a sumar supera el máximo de %s", maxIntervalo)
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	nuevo := copiaDias(t.dias)
	loc := desde.Location()
	cambiado := false
	for cursor := desde; cursor.Before(hasta); {
		fin := inicioDelDiaSiguiente(cursor, loc)
		if fin.After(hasta) {
			fin = hasta
		}
		segundos := int64(fin.Sub(cursor).Seconds())
		if segundos > 0 {
			dia := cursor.In(loc).Format("2006-01-02")
			if nuevo[dia] == nil {
				nuevo[dia] = make(map[string]entradaTiempo)
			}
			entrada := nuevo[dia][emisora]
			entrada.Segundos += segundos
			if nombre != "" {
				entrada.Nombre = nombre
			}
			nuevo[dia][emisora] = entrada
			cambiado = true
		}
		cursor = fin
	}
	if !cambiado {
		return nil
	}
	// Se guarda la copia y solo entonces se sustituye la memoria: si el guardado
	// falla, el mapa en memoria no cambia.
	if err := disco.GuardarJSON(t.ruta, nuevo); err != nil {
		return err
	}
	t.dias = nuevo
	return nil
}

// Podar borra los días anteriores a hoy-(dias-1), igual que el historial. Con
// dias < 1 no hace nada.
func (t *Tiempo) Podar(dias int) error {
	if dias < 1 {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	loc := t.ahora().Location()
	momento := t.ahora().In(loc)
	limite := time.Date(momento.Year(), momento.Month(), momento.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, -(dias - 1))

	nuevo := copiaDias(t.dias)
	cambiado := false
	for dia := range nuevo {
		fecha, err := time.ParseInLocation("2006-01-02", dia, loc)
		if err != nil {
			continue
		}
		if fecha.Before(limite) {
			delete(nuevo, dia)
			cambiado = true
		}
	}
	if !cambiado {
		return nil
	}
	if err := disco.GuardarJSON(t.ruta, nuevo); err != nil {
		return err
	}
	t.dias = nuevo
	return nil
}

// Periodo devuelve las filas con desde ≤ dia ≤ hasta (fechas "AAAA-MM-DD";
// vacías = sin límite), ordenadas por día y luego por segundos desc. A igualdad
// de día y segundos, ordena por emisora para que sea determinista.
func (t *Tiempo) Periodo(desde, hasta string) ([]Fila, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	filas := make([]Fila, 0)
	for dia, emisoras := range t.dias {
		if desde != "" && dia < desde {
			continue
		}
		if hasta != "" && dia > hasta {
			continue
		}
		for emisora, entrada := range emisoras {
			filas = append(filas, Fila{Dia: dia, Emisora: emisora, Nombre: entrada.Nombre, Segundos: entrada.Segundos})
		}
	}
	sort.Slice(filas, func(i, j int) bool {
		if filas[i].Dia != filas[j].Dia {
			return filas[i].Dia < filas[j].Dia
		}
		if filas[i].Segundos != filas[j].Segundos {
			return filas[i].Segundos > filas[j].Segundos
		}
		return filas[i].Emisora < filas[j].Emisora
	})
	return filas, nil
}

// copiaDias devuelve una copia profunda del mapa, para aplicar cambios sobre
// ella y no sobre la memoria publicada.
func copiaDias(dias map[string]map[string]entradaTiempo) map[string]map[string]entradaTiempo {
	copia := make(map[string]map[string]entradaTiempo, len(dias))
	for dia, emisoras := range dias {
		interior := make(map[string]entradaTiempo, len(emisoras))
		for id, entrada := range emisoras {
			interior[id] = entrada
		}
		copia[dia] = interior
	}
	return copia
}

// inicioDelDiaSiguiente es la medianoche local que sigue a t.
func inicioDelDiaSiguiente(t time.Time, loc *time.Location) time.Time {
	local := t.In(loc)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, 1)
}

// avisoTiempo aparta el fichero roto y compone el aviso de carga.
func avisoTiempo(ruta string, marca time.Time, motivo string) string {
	base := filepath.Base(ruta)
	if apartado := renombrarRoto(ruta, marca); apartado != "" {
		return fmt.Sprintf("%s: %s; se ha apartado como %s y se empieza con el tiempo vacío", base, motivo, apartado)
	}
	return fmt.Sprintf("%s: %s; se empieza con el tiempo vacío", base, motivo)
}
