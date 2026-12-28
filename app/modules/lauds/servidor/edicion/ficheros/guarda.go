// Guarda de rutas de la biblioteca de música.
//
// Todo lo que edita el Explorador (renombrar, mover, crear, borrar, listar)
// pasa por `Guarda`: comprueba que la ruta es absoluta, la limpia, resuelve los
// enlaces simbólicos y exige que quede dentro de una de las raíces de Plex.
// Nunca se toca nada cuyo nombre empiece por punto ni `@eaDir`.
package ficheros

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"lauds/modules/lauds/servidor/fallo"
)

// Mensajes exactos de la guarda (los ve quien usa lauds).
const (
	mensajeSinRaices = "No hay carpetas de música: indícalas en Ajustes › Sonido › Módulos › Edición"
	mensajeAbsoluta  = "La ruta tiene que ser absoluta"
	mensajeFuera     = "Esa carpeta está fuera de la biblioteca de música"
	mensajeRaiz      = "No se puede cambiar una carpeta raíz de la biblioteca"
	mensajeOculta    = "Esa carpeta está oculta y lauds no la toca"
)

// Mensajes exactos de ComprobarNombre, en el orden en que se comprueban.
const (
	mensajeNombreVacio   = "El nombre no puede estar vacío"
	mensajeNombrePuntos  = "El nombre no puede ser «.» ni «..»"
	mensajeNombreControl = "El nombre lleva un carácter de control"
	mensajeNombreFinal   = "El nombre no puede acabar en punto ni en espacio"
	mensajeNombreLargo   = "El nombre es demasiado largo (máximo 200 bytes)"
	mensajeNombreOculto  = "El nombre no puede empezar por punto ni ser @eaDir"
)

// caracteresProhibidos son los que no admite un nombre nuevo: los separadores
// y los reservados de Windows, porque la carpeta se abre también por SMB.
const caracteresProhibidos = `/\\:*?"<>|`

// maxNombreBytes es el tope del nombre de una carpeta nueva.
const maxNombreBytes = 200

// Guarda conoce las raíces (ya limpias y con enlaces resueltos). Es inmutable,
// vale para uso concurrente.
type Guarda struct {
	raices []string
}

// NuevaGuarda limpia cada raíz (filepath.Clean + EvalSymlinks si existe). Sin
// raíces devuelve el error que pide edicion-rutas al montar.
func NuevaGuarda(raices []string) (*Guarda, error) {
	if len(raices) == 0 {
		return nil, fallo.Nuevo(400, mensajeSinRaices)
	}
	limpias := make([]string, 0, len(raices))
	for _, raiz := range raices {
		limpia := filepath.Clean(raiz)
		if resuelta, err := filepath.EvalSymlinks(limpia); err == nil {
			limpia = resuelta
		}
		limpias = append(limpias, limpia)
	}
	return &Guarda{raices: limpias}, nil
}

// Raices devuelve una copia de las raíces ya resueltas.
func (g *Guarda) Raices() []string {
	copia := make([]string, len(g.raices))
	copy(copia, g.raices)
	return copia
}

// Dentro limpia ruta y exige que esté dentro de una raíz o sea una raíz (sirve
// para padres, destinos y listados). Devuelve la ruta limpia.
func (g *Guarda) Dentro(ruta string) (string, error) {
	return g.comprobar(ruta, false)
}

// Interior es Dentro pero rechaza la raíz misma (lo que se renombra, mueve o
// borra).
func (g *Guarda) Interior(ruta string) (string, error) {
	return g.comprobar(ruta, true)
}

// RaizDe devuelve la raíz que contiene ruta ("" si ninguna).
func (g *Guarda) RaizDe(ruta string) string {
	limpia := filepath.Clean(ruta)
	if filepath.IsAbs(limpia) {
		resuelta, ok := resolverSymlinks(limpia)
		if !ok {
			return ""
		}
		limpia = resuelta
	}
	raiz, _, ok := g.raizDe(limpia)
	if !ok {
		return ""
	}
	return raiz
}

// comprobar aplica la guarda entera. `interior` rechaza la raíz misma.
func (g *Guarda) comprobar(ruta string, interior bool) (string, error) {
	if ruta == "" || !filepath.IsAbs(ruta) {
		return "", fallo.Nuevo(400, mensajeAbsoluta)
	}
	limpia := filepath.Clean(ruta)
	// La ruta tal cual ya tiene que caer dentro: un enlace de fuera hacia
	// dentro no vale, aunque al resolverlo acabe en la biblioteca.
	_, relLimpia, ok := g.raizDe(limpia)
	if !ok {
		return "", fallo.Nuevo(400, mensajeFuera)
	}
	resuelta, resoluble := resolverSymlinks(limpia)
	if !resoluble {
		// Existe pero no se puede resolver (enlace roto): fuera.
		return "", fallo.Nuevo(400, mensajeFuera)
	}
	_, rel, ok := g.raizDe(resuelta)
	if !ok {
		return "", fallo.Nuevo(400, mensajeFuera)
	}
	if interior && rel == "." {
		return "", fallo.Nuevo(400, mensajeRaiz)
	}
	if tieneOculto(relLimpia) || tieneOculto(rel) {
		return "", fallo.Nuevo(400, mensajeOculta)
	}
	return limpia, nil
}

// raizDe busca la raíz que contiene `ruta` y devuelve también la ruta relativa
// (`.` si es la raíz misma).
func (g *Guarda) raizDe(ruta string) (raiz string, rel string, ok bool) {
	for _, r := range g.raices {
		if dentro, ok := dentroDeRuta(r, ruta); ok {
			return r, dentro, true
		}
	}
	return "", "", false
}

// esRaiz dice si `ruta` es exactamente una de las raíces.
func (g *Guarda) esRaiz(ruta string) bool {
	resuelta, ok := resolverSymlinks(ruta)
	if !ok {
		return false
	}
	_, rel, ok := g.raizDe(resuelta)
	return ok && rel == "."
}

// dentroDeRuta compara por componentes: devuelve la ruta relativa si `objetivo`
// está dentro de `base` o es `base`, y ok. `/x/MUSICA-FLACX` no cae dentro de
// `/x/MUSICA-FLAC`.
func dentroDeRuta(base, objetivo string) (string, bool) {
	rel, err := filepath.Rel(base, objetivo)
	if err != nil {
		return "", false
	}
	if rel == "." {
		return ".", true
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return rel, true
}

// resolverSymlinks resuelve la ruta aunque no exista: resuelve su padre más
// cercano que exista y vuelve a pegar los componentes que faltan. Devuelve
// false si algo existe pero no se puede resolver (un enlace roto): eso se trata
// como fuera de la biblioteca.
func resolverSymlinks(ruta string) (string, bool) {
	if _, err := os.Lstat(ruta); err == nil {
		resuelta, err := filepath.EvalSymlinks(ruta)
		if err != nil {
			return "", false
		}
		return resuelta, true
	}
	padre := filepath.Dir(ruta)
	if padre == ruta {
		return ruta, true
	}
	resuelto, ok := resolverSymlinks(padre)
	if !ok {
		return "", false
	}
	return resuelto + strings.TrimPrefix(ruta, padre), true
}

// tieneOculto dice si algún componente de la ruta relativa está oculto.
func tieneOculto(rel string) bool {
	if rel == "." || rel == "" {
		return false
	}
	for _, parte := range strings.Split(rel, string(filepath.Separator)) {
		if Oculto(parte) {
			return true
		}
	}
	return false
}

// ComprobarNombreOriginal valida un nombre que la carpeta ya tuvo y se le va a
// devolver: solo que sea un nombre dentro de su padre. El resto de reglas son
// para nombres nuevos; este pudo crearse fuera de lauds (`R.E.M.`).
func ComprobarNombreOriginal(nombre string) error {
	if nombre == "" {
		return fallo.Nuevo(400, mensajeNombreVacio)
	}
	if nombre == "." || nombre == ".." || nombre != filepath.Base(nombre) {
		return fallo.Nuevo(400, mensajeNombrePuntos)
	}
	return nil
}

// ComprobarNombre valida un nombre nuevo de carpeta. No recorta: un nombre en
// blanco no está vacío y cae por el final en punto o espacio.
func ComprobarNombre(nombre string) error {
	if nombre == "" {
		return fallo.Nuevo(400, mensajeNombreVacio)
	}
	if nombre == "." || nombre == ".." {
		return fallo.Nuevo(400, mensajeNombrePuntos)
	}
	for _, r := range nombre {
		if unicode.IsControl(r) {
			return fallo.Nuevo(400, mensajeNombreControl)
		}
	}
	if prohibido := primerProhibido(nombre); prohibido != 0 {
		return fallo.Nuevo(400, fmt.Sprintf("El nombre no puede llevar «%c»", prohibido))
	}
	if strings.HasSuffix(nombre, ".") || strings.HasSuffix(nombre, " ") {
		return fallo.Nuevo(400, mensajeNombreFinal)
	}
	if len(nombre) > maxNombreBytes {
		return fallo.Nuevo(400, mensajeNombreLargo)
	}
	if Oculto(nombre) {
		return fallo.Nuevo(400, mensajeNombreOculto)
	}
	return nil
}

// primerProhibido devuelve el primer carácter prohibido del nombre, o 0 si no
// hay ninguno.
func primerProhibido(nombre string) rune {
	for _, r := range nombre {
		if strings.ContainsRune(caracteresProhibidos, r) {
			return r
		}
	}
	return 0
}

// Oculto dice si un nombre se ignora: empieza por "." o es "@eaDir".
func Oculto(nombre string) bool {
	return strings.HasPrefix(nombre, ".") || nombre == "@eaDir"
}
