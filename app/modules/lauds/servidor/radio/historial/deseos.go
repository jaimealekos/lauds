// La lista de deseos de radio: las canciones que alguien ha apuntado para no
// olvidarlas.
//
// El fichero `deseos.json` guarda la lista entera y se reescribe con
// `disco.GuardarJSON` bajo el mutex. `CargarDeseos`: si el fichero no está,
// empieza vacío; si el JSON está roto, lo aparta y avisa; si falla la lectura,
// devuelve el error sin tocar el fichero.
package historial

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"lauds/modules/lauds/servidor/disco"
	"lauds/modules/lauds/servidor/fallo"
)

const (
	// maxDeseos es el tope de canciones apuntadas.
	maxDeseos = 2000
	// maxTituloDeseo es el número máximo de runas del título.
	maxTituloDeseo = 300
	// maxNombreDeseo es el número máximo de runas del nombre de la emisora.
	maxNombreDeseo = 120
	// maxEmisoraDeseo es el número máximo de runas del id de la emisora.
	maxEmisoraDeseo = 40
)

// Deseo es una canción apuntada.
type Deseo struct {
	ID       string `json:"id"` // 8 cifras hex al azar
	Hora     int64  `json:"h"`
	Emisora  string `json:"e"`
	Nombre   string `json:"n"`
	Titulo   string `json:"t"`
	Repetido bool   `json:"repetido,omitempty"` // solo en la respuesta de Anadir; nunca se guarda
}

// Deseos guarda la lista en disco y en memoria. El mutex protege ambas: dos
// `Anadir` a la vez no se pisan.
type Deseos struct {
	mu    sync.Mutex
	ruta  string
	ahora func() time.Time
	lista []Deseo // del más nuevo al más viejo
}

// CargarDeseos lee ruta. Sin fichero → lista vacía y aviso "". Si el JSON no se
// puede interpretar, la aparta a <ruta>.roto-<marca> y avisa como emisoras. Un
// error de E/S no es corrupción: se devuelve el error sin apartar el fichero ni
// arrancar en vacío.
func CargarDeseos(ruta string, ahora func() time.Time) (*Deseos, string, error) {
	d := &Deseos{ruta: ruta, ahora: ahora, lista: []Deseo{}}
	datos, err := os.ReadFile(ruta)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return d, "", nil
		}
		return nil, "", err
	}
	var lista []Deseo
	if err := json.Unmarshal(datos, &lista); err != nil {
		return d, avisoDeseos(ruta, ahora(), fmt.Sprintf("no es JSON válido (%s)", err.Error())), nil
	}
	if lista != nil {
		d.lista = lista
	}
	return d, "", nil
}

// Lista devuelve una copia de los deseos, del más nuevo al más viejo.
func (d *Deseos) Lista() []Deseo {
	d.mu.Lock()
	defer d.mu.Unlock()
	copia := make([]Deseo, len(d.lista))
	copy(copia, d.lista)
	return copia
}

// Anadir apunta una canción. El título tiene que ser recortado y no vacío
// (400). Si ya hay uno con el mismo título (sin distinguir mayúsculas), lo
// devuelve con Repetido=true y no guarda. Tope 2000 (409).
func (d *Deseos) Anadir(emisora, nombre, titulo string) (Deseo, error) {
	titulo = truncar(strings.TrimSpace(titulo), maxTituloDeseo)
	if titulo == "" {
		return Deseo{}, fallo.Nuevo(400, "Falta el título de la canción")
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	for _, existente := range d.lista {
		if strings.EqualFold(strings.TrimSpace(existente.Titulo), titulo) {
			existente.Repetido = true
			return existente, nil
		}
	}
	if len(d.lista) >= maxDeseos {
		return Deseo{}, fallo.Nuevo(409, fmt.Sprintf("La lista de deseos está llena (%d): quita alguna", maxDeseos))
	}

	id, err := nuevoID()
	if err != nil {
		return Deseo{}, err
	}
	deseo := Deseo{
		ID:      id,
		Hora:    d.ahora().Unix(),
		Emisora: truncar(emisora, maxEmisoraDeseo),
		Nombre:  truncar(nombre, maxNombreDeseo),
		Titulo:  titulo,
	}
	nueva := append([]Deseo{deseo}, d.lista...)
	if err := disco.GuardarJSON(d.ruta, nueva); err != nil {
		return Deseo{}, err
	}
	d.lista = nueva
	return deseo, nil
}

// Quitar saca de la lista la canción con ese id (404 si ya no está).
func (d *Deseos) Quitar(id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	nueva := make([]Deseo, 0, len(d.lista))
	encontrado := false
	for _, deseo := range d.lista {
		if deseo.ID == id {
			encontrado = true
			continue
		}
		nueva = append(nueva, deseo)
	}
	if !encontrado {
		return fallo.Nuevo(404, "Esa canción ya no está en la lista de deseos")
	}
	if err := disco.GuardarJSON(d.ruta, nueva); err != nil {
		return err
	}
	d.lista = nueva
	return nil
}

// truncar recorta texto a max runas, sin partir ninguna por la mitad.
func truncar(texto string, max int) string {
	runas := []rune(texto)
	if len(runas) <= max {
		return texto
	}
	return string(runas[:max])
}

// nuevoID genera un id de 8 cifras hex al azar.
func nuevoID() (string, error) {
	var crudo [4]byte
	if _, err := rand.Read(crudo[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(crudo[:]), nil
}

// avisoDeseos aparta el fichero roto y compone el aviso de carga.
func avisoDeseos(ruta string, marca time.Time, motivo string) string {
	base := filepath.Base(ruta)
	if apartado := renombrarRoto(ruta, marca); apartado != "" {
		return fmt.Sprintf("%s: %s; se ha apartado como %s y se empieza con la lista vacía", base, motivo, apartado)
	}
	return fmt.Sprintf("%s: %s; se empieza con la lista vacía", base, motivo)
}
