// Almacén de laudstats: un único fichero JSON comprimido dentro de DATA_DIR,
// en memoria y con escritura atómica.
//
// Las consultas leen el conjunto actual sin cerrojos: Publicar comprime y
// escribe el fichero entero y solo al final, si la escritura fue bien, lo
// sustituye de golpe con un atomic.Pointer. A cambio, lo publicado es inmutable:
// quien vaya a cambiar un Datos publicado construye copias nuevas de las listas
// que toque y publica un Datos nuevo.
package almacen

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"sync"
	"sync/atomic"

	"lauds/modules/lauds/servidor/disco"
)

// Almacen guarda los datos en memoria y sabe volcarlos al fichero comprimido.
type Almacen struct {
	ruta   string
	actual atomic.Pointer[Datos]
	// mu serializa Publicar: dos sincronizaciones a la vez no comprimen ni
	// escriben a la vez, y la segunda deja como actual el último d que pase.
	mu sync.Mutex
}

// Cargar lee <ruta> (laudstats.json.gz). Fichero ausente: almacén con datos
// vacíos y nil. Cualquier otro fallo de lectura, de gzip o de análisis, o una
// versión mayor que VersionActual: nil y error.
func Cargar(ruta string) (*Almacen, error) {
	comprimido, err := os.ReadFile(ruta)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			a := &Almacen{ruta: ruta}
			a.actual.Store(DatosVacios())
			return a, nil
		}
		return nil, err
	}

	lector, err := gzip.NewReader(bytes.NewReader(comprimido))
	if err != nil {
		return nil, fmt.Errorf("laudstats.json.gz ilegible: %w", err)
	}
	crudo, err := io.ReadAll(lector)
	if errCerrar := lector.Close(); err == nil {
		err = errCerrar
	}
	if err != nil {
		return nil, fmt.Errorf("laudstats.json.gz ilegible: %w", err)
	}

	var d Datos
	if err := json.Unmarshal(crudo, &d); err != nil {
		return nil, fmt.Errorf("laudstats.json.gz corrupto: %w", err)
	}
	if d.Version > VersionActual {
		return nil, fmt.Errorf("laudstats.json.gz es de una versión más nueva (%d)", d.Version)
	}
	normalizar(&d)

	a := &Almacen{ruta: ruta}
	a.actual.Store(&d)
	return a, nil
}

// Datos devuelve el conjunto actual. Nunca es nil. El puntero es de solo
// lectura: quien lo recibe no modifica nada de lo que cuelga de él.
func (a *Almacen) Datos() *Datos {
	return a.actual.Load()
}

// Publicar comprime y escribe d con disco.EscribirAtomico y, solo si la
// escritura va bien, lo deja como el conjunto actual. Con error, el conjunto
// actual no cambia.
func (a *Almacen) Publicar(d *Datos) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.publicar(d)
}

// Guardar es Publicar(a.Datos()), para el cierre y las pruebas. Lee el conjunto
// actual con el mismo cerrojo con el que escribe: si lo leyera antes de
// cogerlo, una sincronización que publique en medio quedaría pisada por el
// conjunto viejo.
func (a *Almacen) Guardar() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.publicar(a.actual.Load())
}

// AplicarReasignaciones cambia en sitio ItemID (si ItemID==ItemViejo) y GUID
// (si GUIDViejo!="" y GUID==GUIDViejo) de cada escucha, siguiendo cadenas
// (a→b y luego b→c deja c). Devuelve cuántas escuchas cambió.
func AplicarReasignaciones(escuchas []Escucha, rs []Reasignacion) int {
	if len(rs) == 0 {
		return 0
	}
	porItem := make(map[int64]int64, len(rs))
	porGUID := make(map[string]string, len(rs))
	for _, r := range rs {
		porItem[r.ItemViejo] = r.ItemNuevo
		if r.GUIDViejo != "" {
			porGUID[r.GUIDViejo] = r.GUIDNuevo
		}
	}
	cambiadas := 0
	for i := range escuchas {
		e := &escuchas[i]
		cambio := false
		if e.ItemID != nil {
			if nuevo, ok := seguir(*e.ItemID, porItem); ok {
				v := nuevo
				e.ItemID = &v
				cambio = true
			}
		}
		if e.GUID != "" {
			if nuevo, ok := seguir(e.GUID, porGUID); ok {
				e.GUID = nuevo
				cambio = true
			}
		}
		if cambio {
			cambiadas++
		}
	}
	return cambiadas
}

// seguir recorre la cadena de reasignaciones de una clave hasta el final.
// El segundo valor es false si la clave no está en el mapa o si la cadena la
// deja igual.
func seguir[K comparable](inicio K, m map[K]K) (K, bool) {
	actual := inicio
	vistos := map[K]bool{}
	for {
		siguiente, ok := m[actual]
		if !ok || siguiente == actual || vistos[actual] {
			break
		}
		vistos[actual] = true
		actual = siguiente
	}
	if actual == inicio {
		var cero K
		return cero, false
	}
	return actual, true
}

// Reasignar añade rs a Datos.Reasignaciones, aplica a una COPIA de Escuchas y
// publica un Datos nuevo (lo publicado es inmutable). Devuelve las escuchas
// cambiadas.
func (a *Almacen) Reasignar(rs []Reasignacion) (int, error) {
	if len(rs) == 0 {
		return 0, nil
	}
	d := a.Datos()
	nuevo := *d
	nuevo.Escuchas = append([]Escucha(nil), d.Escuchas...)
	nuevo.Reasignaciones = append(append([]Reasignacion(nil), d.Reasignaciones...), rs...)
	cambiadas := AplicarReasignaciones(nuevo.Escuchas, rs)
	if err := a.Publicar(&nuevo); err != nil {
		return 0, err
	}
	return cambiadas, nil
}

// publicar escribe d y lo deja como actual. Se llama con a.mu cogido. Sella
// siempre VersionActual: un Datos armado fuera de DatosVacios, o leído de un
// fichero sin versión, no puede acabar en un fichero que no identifique su
// formato. Codifica directamente sobre el gzip para no tener a la vez el JSON
// entero y su comprimido en memoria.
func (a *Almacen) publicar(d *Datos) error {
	d.Version = VersionActual

	var comprimido bytes.Buffer
	compresor := gzip.NewWriter(&comprimido)
	if err := json.NewEncoder(compresor).Encode(d); err != nil {
		return err
	}
	if err := compresor.Close(); err != nil {
		return err
	}
	if err := disco.EscribirAtomico(a.ruta, comprimido.Bytes()); err != nil {
		return err
	}
	a.actual.Store(d)
	return nil
}

// normalizar sube a VersionActual una versión 0 o menor (fichero legado sin
// clave version) y deja Meta y todas las listas de d no nil, para que un JSON
// sin esas claves se comporte como un conjunto vacío y no como nil.
func normalizar(d *Datos) {
	if d.Version <= 0 {
		d.Version = VersionActual
	}
	if d.Meta == nil {
		d.Meta = make(map[string]string)
	}
	if d.Cuentas == nil {
		d.Cuentas = make([]Cuenta, 0)
	}
	if d.Dispositivos == nil {
		d.Dispositivos = make([]Dispositivo, 0)
	}
	if d.Secciones == nil {
		d.Secciones = make([]Seccion, 0)
	}
	if d.Escuchas == nil {
		d.Escuchas = make([]Escucha, 0)
	}
	if d.Stats == nil {
		d.Stats = make([]Stat, 0)
	}
	if d.Artistas == nil {
		d.Artistas = make([]Artista, 0)
	}
	if d.Albumes == nil {
		d.Albumes = make([]Album, 0)
	}
	if d.Pistas == nil {
		d.Pistas = make([]Pista, 0)
	}
	if d.Etiquetas == nil {
		d.Etiquetas = make([]Etiqueta, 0)
	}
	if d.Similares == nil {
		d.Similares = make([]Similar, 0)
	}
	if d.Ajustes == nil {
		d.Ajustes = make([]Ajuste, 0)
	}
	if d.Reasignaciones == nil {
		d.Reasignaciones = make([]Reasignacion, 0)
	}
}
