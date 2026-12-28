// Cuenta propietaria de la instalación.
//
// lauds se ata a la primera cuenta de plex.tv que entra. Las demás reciben 403
// aunque plex.tv las autentique: el fichero propietario.json es la única fuente
// de verdad y solo se cambia a mano, con el servidor parado.
package cuenta

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sync"
	"time"

	"lauds/modules/lauds/servidor/disco"
	"lauds/modules/lauds/servidor/fallo"
)

// FicheroPropietario es el nombre del fichero dentro de DATA_DIR.
const FicheroPropietario = "propietario.json"

// mensajeOtraCuenta es el 403 literal de Admitir con otro uuid.
const mensajeOtraCuenta = "Esta instalación de lauds pertenece a otra cuenta de Plex. " +
	"Entra con esa cuenta (si plex.tv tiene abierta otra, cierra allí la sesión antes), " +
	"o borra propietario.json para empezar de cero"

// propietarioJSON es el contenido de propietario.json.
type propietarioJSON struct {
	UUID     string `json:"uuid"`
	Nombre   string `json:"nombre"`
	FijadoEn int64  `json:"fijadoEn"`
}

// Propietario guarda la cuenta dueña de la instalación. El mutex hace que dos
// entradas a la vez no fijen dos dueños distintos.
type Propietario struct {
	mu       sync.Mutex
	ruta     string
	uuid     string
	nombre   string
	fijadoEn int64
}

// CargarPropietario lee propietario.json. Un fichero ausente es una instalación
// sin dueño todavía; uno ilegible es un error de arranque y el servidor no debe
// seguir, porque quien entrara después se quedaría como dueño.
func CargarPropietario(ruta string) (*Propietario, error) {
	p := &Propietario{ruta: ruta}
	datos, err := os.ReadFile(ruta)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return p, nil
		}
		return nil, fmt.Errorf("no se pudo leer %s: %v; arréglalo o bórralo con el servidor parado", ruta, err)
	}
	var guardado propietarioJSON
	if err := json.Unmarshal(datos, &guardado); err != nil {
		return nil, fmt.Errorf("no se pudo leer %s: %v; arréglalo o bórralo con el servidor parado", ruta, err)
	}
	if guardado.UUID == "" {
		return nil, fmt.Errorf("no se pudo leer %s: falta el uuid; arréglalo o bórralo con el servidor parado", ruta)
	}
	p.uuid = guardado.UUID
	p.nombre = guardado.Nombre
	p.fijadoEn = guardado.FijadoEn
	return p, nil
}

// Admitir deja entrar a la cuenta uuid. Con la instalación sin dueño la fija y
// escribe propietario.json; con el mismo uuid no hace nada; con otro devuelve
// 403. Un uuid vacío no puede ser dueño de nada.
func (p *Propietario) Admitir(uuid, nombre string) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if uuid == "" {
		return fallo.Nuevo(502, "plex.tv no dio un identificador para tu cuenta")
	}
	if p.uuid != "" {
		if p.uuid == uuid {
			return nil
		}
		return fallo.Nuevo(403, mensajeOtraCuenta)
	}

	fijadoEn := time.Now().UnixMilli()
	datos, err := json.Marshal(propietarioJSON{UUID: uuid, Nombre: nombre, FijadoEn: fijadoEn})
	if err != nil {
		return fallo.Nuevo(500, fmt.Sprintf("no se pudo guardar la cuenta propietaria: %v", err))
	}
	if err := disco.EscribirAtomico(p.ruta, datos); err != nil {
		return fallo.Nuevo(500, fmt.Sprintf("no se pudo guardar la cuenta propietaria: %v", err))
	}
	p.uuid = uuid
	p.nombre = nombre
	p.fijadoEn = fijadoEn
	return nil
}

// EsDueno dice si uuid es la cuenta fijada. Sin dueño todavía, nadie lo es.
func (p *Propietario) EsDueno(uuid string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.uuid != "" && p.uuid == uuid
}

// UUID devuelve el identificador de la cuenta dueña, o vacío si todavía no hay
// dueño.
func (p *Propietario) UUID() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.uuid
}
