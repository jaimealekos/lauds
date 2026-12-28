// El registro de operaciones: DATA_DIR/edicion/registro.jsonl, una línea JSON
// por operación terminada. Se lee al arrancar para poder deshacer tras un F5 o
// un reinicio y se poda de líneas viejas.
package edicion

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"sync"
	"time"

	"lauds/modules/lauds/servidor/disco"
)

const (
	// ficheroRegistro es el nombre del fichero del registro.
	ficheroRegistro = "registro.jsonl"
	// vidaRegistro es lo que se conserva una línea del registro.
	vidaRegistro = 30 * 24 * time.Hour
	// topeLinea es el máximo de una línea al leer (una inversa de un disco
	// grande ocupa mucho más que el búfer por defecto).
	topeLinea = 16 << 20
)

// Asiento es una línea de registro.jsonl.
type Asiento struct {
	ID      string          `json:"id"`
	H       int64           `json:"h"`
	Tipo    string          `json:"tipo"`
	Usuario string          `json:"usuario"`
	Detalle json.RawMessage `json:"detalle"`
	Inversa []Paso          `json:"inversa"` // null si no se puede deshacer
	Estado  string          `json:"estado"`  // listo|fallo
	Error   string          `json:"error,omitempty"`
}

// Paso es una escritura que deshace: su tipo y el cuerpo de su ruta.
type Paso struct {
	Tipo   string          `json:"tipo"`            // editar|renombrar|mover|borrarCarpetaVacia
	Clave  int64           `json:"clave,omitempty"` // disco, en editar
	Cuerpo json.RawMessage `json:"cuerpo"`
}

// registro guarda los asientos en memoria y los añade al fichero.
type registro struct {
	mu       sync.Mutex
	ruta     string
	asientos []Asiento
}

// cargarRegistro lee el fichero y quita las líneas de más de vidaRegistro o
// ilegibles (con aviso al log). Si quitó algo reescribe el fichero entero de
// forma atómica. Un fichero que no existe es un registro vacío.
func cargarRegistro(ruta string, ahora time.Time) (*registro, error) {
	g := &registro{ruta: ruta}
	datos, err := os.ReadFile(ruta)
	if err != nil {
		if os.IsNotExist(err) {
			return g, nil
		}
		return nil, fmt.Errorf("no se pudo leer el registro de edición %s: %w", ruta, err)
	}

	limite := ahora.Add(-vidaRegistro).Unix()
	var conservadas bytes.Buffer
	quitadas := 0
	lector := bufio.NewScanner(bytes.NewReader(datos))
	lector.Buffer(make([]byte, 0, 64<<10), topeLinea)
	for lector.Scan() {
		linea := bytes.TrimSpace(lector.Bytes())
		if len(linea) == 0 {
			continue
		}
		var a Asiento
		if err := json.Unmarshal(linea, &a); err != nil {
			log.Printf("[edicion] línea ilegible en %s, se quita: %v", ruta, err)
			quitadas++
			continue
		}
		if a.H < limite {
			quitadas++
			continue
		}
		g.asientos = append(g.asientos, a)
		conservadas.Write(linea)
		conservadas.WriteByte('\n')
	}
	if err := lector.Err(); err != nil {
		return nil, fmt.Errorf("no se pudo leer el registro de edición %s: %w", ruta, err)
	}
	if quitadas > 0 {
		if err := disco.EscribirAtomico(ruta, conservadas.Bytes()); err != nil {
			return nil, fmt.Errorf("no se pudo podar el registro de edición %s: %w", ruta, err)
		}
		log.Printf("[edicion] registro podado: %d líneas quitadas", quitadas)
	}
	return g, nil
}

// agregar guarda el asiento en memoria y lo añade al fichero, quitando antes
// los de más de vidaRegistro (si quita alguno, reescribe el fichero entero). Un
// error de escritura se avisa al log: la operación no falla por eso.
func (g *registro) agregar(a Asiento) {
	g.mu.Lock()
	defer g.mu.Unlock()
	limite := a.H - int64(vidaRegistro/time.Second)
	vivos := make([]Asiento, 0, len(g.asientos)+1)
	for _, v := range g.asientos {
		if v.H >= limite {
			vivos = append(vivos, v)
		}
	}
	podado := len(vivos) != len(g.asientos)
	g.asientos = append(vivos, a)
	if podado {
		g.reescribir()
		return
	}
	linea, err := json.Marshal(a)
	if err != nil {
		log.Printf("[edicion] no se pudo codificar el asiento %s: %v", a.ID, err)
		return
	}
	if err := anexarLinea(g.ruta, linea); err != nil {
		log.Printf("[edicion] no se pudo escribir en el registro %s: %v", g.ruta, err)
	}
}

// reescribir deja el fichero con los asientos que hay en memoria, de forma
// atómica. Con el cerrojo cogido. Un fallo se avisa al log.
func (g *registro) reescribir() {
	var todo bytes.Buffer
	for _, a := range g.asientos {
		linea, err := json.Marshal(a)
		if err != nil {
			log.Printf("[edicion] no se pudo codificar el asiento %s: %v", a.ID, err)
			continue
		}
		todo.Write(linea)
		todo.WriteByte('\n')
	}
	if err := disco.EscribirAtomico(g.ruta, todo.Bytes()); err != nil {
		log.Printf("[edicion] no se pudo podar el registro %s: %v", g.ruta, err)
	}
}

// anexarLinea añade linea y un salto al final del fichero y lo sincroniza.
func anexarLinea(ruta string, linea []byte) error {
	f, err := os.OpenFile(ruta, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(linea, '\n')); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// buscar devuelve el último asiento con ese id: una operación apunta uno al
// acabar el disco («asentando») y otro al cerrarse, y manda el de cierre.
func (g *registro) buscar(id string) (Asiento, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for i := len(g.asientos) - 1; i >= 0; i-- {
		if g.asientos[i].ID == id {
			return g.asientos[i], true
		}
	}
	return Asiento{}, false
}

// deshecha dice si hay un asiento «deshacer» terminado con éxito cuyo
// detalle.de es id.
func (g *registro) deshecha(id string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, a := range g.asientos {
		if a.Tipo != tipoDeshacer || a.Estado != estadoListo {
			continue
		}
		var d struct {
			De string `json:"de"`
		}
		if json.Unmarshal(a.Detalle, &d) == nil && d.De == id {
			return true
		}
	}
	return false
}
