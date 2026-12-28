// Portadas cuyo fichero de origen ya no existe en disco (Plex apunta a un
// bundle borrado). Se recuerdan (clave → ruta) en un índice que sobrevive a
// los reinicios: no se reintentan ni se registran una a una. Cuando Plex
// vuelve a bajar la portada la ruta cambia, la clave también, y la entrada
// vieja se borra en la siguiente Update. Si el fichero reaparece en la misma
// ruta, la siguiente pregeneración borra la marca.
package images

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

const missingFileName = "faltan.json"

// sourceIsGone dice si el fallo err al generar key es definitivo: en un origen
// local, que el fichero ya no existe (si falta la carpeta de Plex, disco
// desmontado, es transitorio); en una URL, una respuesta 4xx. Los errores de
// red y los 5xx no cuentan.
func (s *Store) sourceIsGone(o origin, err error) bool {
	if o.isURL {
		return errors.Is(err, errGone)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	if _, statErr := os.Stat(o.src); !os.IsNotExist(statErr) {
		return false
	}
	_, rootErr := os.Stat(s.plexDataDir)
	return rootErr == nil
}

func (s *Store) loadMissing() {
	path := filepath.Join(s.cacheDir, missingFileName)
	data, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			s.logger.Printf("images: no se pudo leer %s: %v", path, err)
		}
		return
	}
	var missing map[string]string
	if err := json.Unmarshal(data, &missing); err != nil {
		s.logger.Printf("images: índice de portadas que faltan %s corrupto: %v; se empieza vacío", path, err)
		return
	}
	if missing != nil {
		s.missing = missing
	}
}

func (s *Store) writeMissing() {
	s.missingWriteMu.Lock()
	defer s.missingWriteMu.Unlock()
	s.mu.RLock()
	data, err := json.Marshal(s.missing)
	s.mu.RUnlock()
	if err != nil {
		s.logger.Printf("images: no se pudo serializar el índice de portadas que faltan: %v", err)
		return
	}
	path := filepath.Join(s.cacheDir, missingFileName)
	if err := atomicWrite(path, 0o644, func(f *os.File) error {
		_, err := f.Write(data)
		return err
	}); err != nil {
		s.logger.Printf("images: no se pudo escribir %s: %v", path, err)
	}
}

// markMissing apunta que el origen src de key no existe.
func (s *Store) markMissing(key, src string) {
	s.mu.Lock()
	changed := s.missing[key] != src
	s.missing[key] = src
	s.mu.Unlock()
	if changed {
		s.writeMissing()
	}
}

// isMissing dice si key está apuntada como sin origen. La clave incluye la
// ruta de origen, así que una ruta nueva de Plex es otra clave y se prueba.
func (s *Store) isMissing(key string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, ok := s.missing[key]
	return ok
}

// forgetIfBack borra la marca de key si su fichero local ha vuelto a su ruta y
// dice si lo hizo. Las URL no se repiten: solo cambian de dirección.
func (s *Store) forgetIfBack(key string, o origin) bool {
	if o.isURL {
		return false
	}
	if _, err := os.Stat(o.src); err != nil {
		return false
	}
	s.mu.Lock()
	delete(s.missing, key)
	s.mu.Unlock()
	s.writeMissing()
	return true
}

// pruneMissingLocked borra las claves que ya no están en la snapshot y dice si
// quitó alguna. Con una snapshot vacía no poda (catálogo aún sin cargar). Se
// llama con s.mu tomado para escribir.
func (s *Store) pruneMissingLocked() bool {
	pruned := false
	if len(s.known) == 0 {
		return false
	}
	for key := range s.missing {
		if _, ok := s.known[key]; !ok {
			delete(s.missing, key)
			pruned = true
		}
	}
	return pruned
}
