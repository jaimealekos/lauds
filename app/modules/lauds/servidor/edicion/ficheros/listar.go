// Listado de carpetas de la biblioteca para el selector del Explorador.
package ficheros

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"lauds/modules/lauds/servidor/fallo"
)

// Carpeta es una subcarpeta en un listado. `Hijas` dice si tiene al menos una
// subcarpeta no oculta.
type Carpeta struct {
	Nombre string `json:"nombre"`
	Ruta   string `json:"ruta"`
	Hijas  bool   `json:"hijas"`
}

// Listado es la respuesta de listar una carpeta. `Padre` va vacío si `Ruta` es
// una raíz. `Carpetas` nunca es nil.
type Listado struct {
	Ruta     string    `json:"ruta"`
	Padre    string    `json:"padre"`
	Carpetas []Carpeta `json:"carpetas"`
}

// ListarCarpetas devuelve las subcarpetas no ocultas de `ruta`, ordenadas por
// clave plegada y, a igualdad, por nombre crudo.
func (g *Guarda) ListarCarpetas(ruta string) (Listado, error) {
	limpia, err := g.Dentro(ruta)
	if err != nil {
		return Listado{}, err
	}
	info, err := os.Stat(limpia)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Listado{}, fallo.Nuevo(404, mensajeNoExiste)
		}
		return Listado{}, fallo.Nuevo(500, fmt.Sprintf("No se pudo leer «%s»: %s", filepath.Base(limpia), err.Error()))
	}
	if !info.IsDir() {
		return Listado{}, fallo.Nuevo(404, mensajeNoExiste)
	}
	entradas, err := os.ReadDir(limpia)
	if err != nil {
		return Listado{}, fallo.Nuevo(500, fmt.Sprintf("No se pudo leer «%s»: %s", filepath.Base(limpia), err.Error()))
	}

	carpetas := make([]Carpeta, 0, len(entradas))
	for _, entrada := range entradas {
		if !entrada.IsDir() || Oculto(entrada.Name()) {
			continue
		}
		subruta := filepath.Join(limpia, entrada.Name())
		carpetas = append(carpetas, Carpeta{
			Nombre: entrada.Name(),
			Ruta:   subruta,
			Hijas:  tieneHijas(subruta),
		})
	}
	ordenarCarpetas(carpetas)

	padre := ""
	if !g.esRaiz(limpia) {
		padre = filepath.Dir(limpia)
	}
	return Listado{Ruta: limpia, Padre: padre, Carpetas: carpetas}, nil
}

// ListarRaices es el listado sin ruta: una carpeta por raíz.
func (g *Guarda) ListarRaices() Listado {
	carpetas := make([]Carpeta, 0, len(g.raices))
	for _, raiz := range g.raices {
		carpetas = append(carpetas, Carpeta{
			Nombre: filepath.Base(raiz),
			Ruta:   raiz,
			Hijas:  tieneHijas(raiz),
		})
	}
	return Listado{Ruta: "", Padre: "", Carpetas: carpetas}
}

// tieneHijas dice si la carpeta tiene al menos una subcarpeta no oculta. Si no
// se puede leer, se asume que no.
func tieneHijas(ruta string) bool {
	entradas, err := os.ReadDir(ruta)
	if err != nil {
		return false
	}
	for _, entrada := range entradas {
		if entrada.IsDir() && !Oculto(entrada.Name()) {
			return true
		}
	}
	return false
}

// ordenarCarpetas ordena por clave plegada y, a igualdad, por nombre crudo.
func ordenarCarpetas(carpetas []Carpeta) {
	sort.Slice(carpetas, func(i, j int) bool {
		claveI, claveJ := clavePlegada(carpetas[i].Nombre), clavePlegada(carpetas[j].Nombre)
		if claveI != claveJ {
			return claveI < claveJ
		}
		return carpetas[i].Nombre < carpetas[j].Nombre
	})
}

// clavePlegada pasa el nombre a minúsculas y quita acentos, `ñ`→`n`, `ç`→`c`
// y `ü`→`u`, para que el orden no dependa de la tilde.
func clavePlegada(nombre string) string {
	plegado := make([]rune, 0, len(nombre))
	for _, r := range strings.ToLower(nombre) {
		plegado = append(plegado, plegarRuna(r))
	}
	return string(plegado)
}

// plegarRuna quita la tilde o diéresis de las vocales, y la cedilla y la eñe.
func plegarRuna(r rune) rune {
	switch r {
	case 'á', 'à', 'ä', 'â', 'ã', 'å':
		return 'a'
	case 'é', 'è', 'ë', 'ê':
		return 'e'
	case 'í', 'ì', 'ï', 'î':
		return 'i'
	case 'ó', 'ò', 'ö', 'ô', 'õ':
		return 'o'
	case 'ú', 'ù', 'ü', 'û':
		return 'u'
	case 'ñ':
		return 'n'
	case 'ç':
		return 'c'
	}
	return r
}
