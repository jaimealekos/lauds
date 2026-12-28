// Paquete carpetas traduce entre las rutas que dice Plex y las que ve este
// equipo.
//
// Plex conoce las carpetas con sus propias rutas (por ejemplo
// /datos/musica); el equipo que ejecuta lauds puede verlas en otro sitio
// (por ejemplo Z:\musica). Los pares `{plex, local}` guardan esa equivalencia
// y aquí se convierten rutas en los dos sentidos sin tocar el disco.
package carpetas

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"lauds/modules/lauds/servidor/fallo"
)

// Par asocia una carpeta tal como la dice Plex con la misma carpeta vista desde
// este equipo.
type Par struct {
	Plex  string `json:"plex"`
	Local string `json:"local"`
}

// MaximoPares es lo máximo que admite el ajuste.
const MaximoPares = 16

// Mensajes exactos de Validar (los ve quien usa lauds).
const (
	mensajeParIncompleto = "Cada carpeta necesita su ruta en Plex y su ruta en este equipo"
)

// Fuente da el traductor con los ajustes del momento.
type Fuente func() Traductor

// Actual es nil-segura: una Fuente nil da un Traductor sin pares.
func (f Fuente) Actual() Traductor {
	if f == nil {
		return Traductor{}
	}
	return f()
}

// Traductor aplica los pares. Es inmutable, vale para uso concurrente.
type Traductor struct {
	// pares va ordenado por longitud de Plex normalizado descendente: gana el
	// prefijo más largo.
	pares []Par
	// porLocal va ordenado por longitud de Local limpio descendente: APlex
	// necesita que gane la carpeta local más específica, no la de Plex.
	porLocal []Par
	// originales conserva el orden en que llegaron, para Locales.
	originales []Par
}

// Nuevo crea un traductor con los pares dados, ordenados por longitud de Plex
// normalizado descendente. El valor cero no tiene pares.
func Nuevo(pares []Par) Traductor {
	originales := make([]Par, len(pares))
	copy(originales, pares)
	ordenados := make([]Par, len(pares))
	copy(ordenados, pares)
	sort.SliceStable(ordenados, func(i, j int) bool {
		return len(normalizar(ordenados[i].Plex)) > len(normalizar(ordenados[j].Plex))
	})
	porLocal := make([]Par, len(pares))
	copy(porLocal, pares)
	sort.SliceStable(porLocal, func(i, j int) bool {
		return len(filepath.Clean(porLocal[i].Local)) > len(filepath.Clean(porLocal[j].Local))
	})
	return Traductor{pares: ordenados, porLocal: porLocal, originales: originales}
}

// ALocal traduce una ruta de Plex a la de este equipo. Devuelve false si
// ninguna carpeta de Plex la contiene.
func (t Traductor) ALocal(rutaPlex string) (string, bool) {
	ruta := normalizar(rutaPlex)
	for _, par := range t.pares {
		plex := normalizar(par.Plex)
		resto, ok := restoBajo(ruta, plex, ignoraMayusculas(plex))
		if !ok {
			continue
		}
		return filepath.Join(par.Local, filepath.FromSlash(resto)), true
	}
	return "", false
}

// LocalOIgual es ALocal pero, sin par, devuelve la ruta tal cual. Solo para
// datos que se enseñan, nunca para abrir ficheros.
func (t Traductor) LocalOIgual(rutaPlex string) string {
	if local, ok := t.ALocal(rutaPlex); ok {
		return local
	}
	return rutaPlex
}

// APlex traduce una ruta local a la de Plex. Devuelve false si ninguna carpeta
// local la contiene.
func (t Traductor) APlex(rutaLocal string) (string, bool) {
	limpia := filepath.Clean(rutaLocal)
	for _, par := range t.porLocal {
		base := filepath.Clean(par.Local)
		rel, err := filepath.Rel(base, limpia)
		if err != nil {
			continue
		}
		if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		return unirPlex(par.Plex, rel), true
	}
	return "", false
}

// Locales devuelve los Local en el orden de Plex original, sin repetir. Nunca
// es nil. En Windows la comparación no distingue mayúsculas, como el sistema de
// ficheros.
func (t Traductor) Locales() []string {
	salida := make([]string, 0, len(t.originales))
	vistos := make(map[string]bool, len(t.originales))
	for _, par := range t.originales {
		clave := par.Local
		if runtime.GOOS == "windows" {
			clave = strings.ToLower(clave)
		}
		if vistos[clave] {
			continue
		}
		vistos[clave] = true
		salida = append(salida, par.Local)
	}
	return salida
}

// Hay dice si hay al menos un par.
func (t Traductor) Hay() bool {
	return len(t.pares) > 0
}

// Huella resume los pares no identidad para que `indice` sepa si su caché
// vale. Devuelve "" si no hay pares o todos son identidad, para que el NAS no
// tenga que reindexar.
func (t Traductor) Huella() string {
	lineas := make([]string, 0, len(t.pares))
	for _, par := range t.pares {
		if esIdentidad(par) {
			continue
		}
		lineas = append(lineas, normalizar(par.Plex)+"\n"+normalizar(par.Local))
	}
	if len(lineas) == 0 {
		return ""
	}
	sort.Strings(lineas)
	suma := sha256.Sum256([]byte(strings.Join(lineas, "\n")))
	return hex.EncodeToString(suma[:])[:16]
}

// Validar limpia los pares y comprueba que se pueden usar. No toca el disco.
func Validar(pares []Par) ([]Par, error) {
	limpios := make([]Par, 0, len(pares))
	for _, par := range pares {
		plex := strings.TrimSpace(par.Plex)
		local := strings.TrimSpace(par.Local)
		if plex == "" || local == "" {
			return nil, fallo.Nuevo(400, mensajeParIncompleto)
		}
		plex = sinBarraFinal(plex)
		if !plexAbsoluta(plex) {
			return nil, fallo.Nuevo(400, fmt.Sprintf("La ruta de Plex «%s» no es absoluta", plex))
		}
		local = filepath.Clean(local)
		if !filepath.IsAbs(local) {
			return nil, fallo.Nuevo(400, fmt.Sprintf("La ruta de este equipo «%s» no es absoluta", local))
		}
		limpios = append(limpios, Par{Plex: plex, Local: local})
	}

	if len(limpios) > MaximoPares {
		return nil, fallo.Nuevo(400, fmt.Sprintf("Solo se admiten %d carpetas de música", MaximoPares))
	}

	vistos := make(map[string]bool, len(limpios))
	for _, par := range limpios {
		clave := normalizar(par.Plex)
		if ignoraMayusculas(clave) {
			clave = strings.ToLower(clave)
		}
		if vistos[clave] {
			return nil, fallo.Nuevo(400, fmt.Sprintf("La ruta de Plex «%s» está repetida", par.Plex))
		}
		vistos[clave] = true
	}

	// Un Local no puede caer dentro del Plex de un par no identidad: así
	// traducir dos veces da lo mismo que traducir una.
	for _, local := range limpios {
		if esIdentidad(local) {
			continue
		}
		for _, plex := range limpios {
			if esIdentidad(plex) {
				continue
			}
			if dentroDe(local.Local, plex.Plex) {
				return nil, fallo.Nuevo(400, fmt.Sprintf("La ruta de este equipo «%s» se pisa con una ruta de Plex", local.Local))
			}
		}
	}

	return limpios, nil
}

// normalizar pasa los separadores a /, limpia . y .. y conserva el prefijo
// UNC //, que path.Clean perdería.
func normalizar(ruta string) string {
	ruta = strings.ReplaceAll(ruta, `\`, "/")
	if strings.HasPrefix(ruta, "//") {
		resto := strings.TrimLeft(ruta, "/")
		if resto == "" {
			return "//"
		}
		return "/" + path.Clean("/"+resto)
	}
	return path.Clean(ruta)
}

// restoBajo dice si ruta está bajo base (o es base) y devuelve lo que sobra.
// ignora distingue mayúsculas cuando la ruta de Plex es de unidad o UNC.
func restoBajo(ruta, base string, ignora bool) (string, bool) {
	igual := func(a, b string) bool {
		if ignora {
			return strings.EqualFold(a, b)
		}
		return a == b
	}
	if base == "/" {
		if strings.HasPrefix(ruta, "/") {
			return strings.TrimPrefix(ruta, "/"), true
		}
		return "", false
	}
	if igual(ruta, base) {
		return "", true
	}
	if len(ruta) > len(base) && ruta[len(base)] == '/' && igual(ruta[:len(base)], base) {
		return ruta[len(base)+1:], true
	}
	return "", false
}

// unirPlex pega el resto a la ruta de Plex con el separador que ya usa (\, si
// lleva barras invertidas; / si no).
func unirPlex(plex, rel string) string {
	if rel == "." || rel == "" {
		return plex
	}
	sep := "/"
	if strings.Contains(plex, `\`) {
		sep = `\`
	}
	resto := strings.ReplaceAll(rel, "/", sep)
	resto = strings.ReplaceAll(resto, `\`, sep)
	if strings.HasSuffix(plex, "/") || strings.HasSuffix(plex, `\`) {
		return plex + resto
	}
	return plex + sep + resto
}

// ignoraMayusculas dice si una ruta de Plex normalizada se compara sin
// distinguir mayúsculas: letra de unidad (C:) o UNC (//).
func ignoraMayusculas(plex string) bool {
	if strings.HasPrefix(plex, "//") {
		return true
	}
	return len(plex) >= 2 && esLetra(plex[0]) && plex[1] == ':'
}

// esLetra dice si el byte es una letra ASCII.
func esLetra(c byte) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z'
}

// esIdentidad dice si el par no cambia nada: Plex y Local son la misma ruta
// tras limpiar.
func esIdentidad(par Par) bool {
	plex := normalizar(par.Plex)
	local := normalizar(par.Local)
	if ignoraMayusculas(plex) {
		return strings.EqualFold(plex, local)
	}
	return plex == local
}

// dentroDe dice si local es plex o está dentro de plex, comparando por
// componentes y sin distinguir mayúsculas cuando plex es de unidad o UNC.
func dentroDe(local, plex string) bool {
	ruta := normalizar(local)
	base := normalizar(plex)
	if base == "/" {
		return strings.HasPrefix(ruta, "/")
	}
	if ignoraMayusculas(base) {
		if strings.EqualFold(ruta, base) {
			return true
		}
		return len(ruta) > len(base) && ruta[len(base)] == '/' && strings.EqualFold(ruta[:len(base)], base)
	}
	if ruta == base {
		return true
	}
	return len(ruta) > len(base) && ruta[len(base)] == '/' && ruta[:len(base)] == base
}

// plexAbsoluta dice si la ruta de Plex empieza por /, por \\ (UNC) o por letra
// de unidad seguida de :\ o :/.
func plexAbsoluta(plex string) bool {
	if strings.HasPrefix(plex, "/") || strings.HasPrefix(plex, `\\`) {
		return true
	}
	return len(plex) >= 3 && esLetra(plex[0]) && plex[1] == ':' && (plex[2] == '\\' || plex[2] == '/')
}

// sinBarraFinal quita las barras finales sobrantes, salvo en la raíz: /, // y
// la raíz de una unidad (C:\ o C:/).
func sinBarraFinal(plex string) string {
	for len(plex) > 1 && (plex[len(plex)-1] == '/' || plex[len(plex)-1] == '\\') {
		if plex == "//" || esRaizDeUnidad(plex) {
			break
		}
		plex = plex[:len(plex)-1]
	}
	return plex
}

// esRaizDeUnidad dice si plex es una letra de unidad con su barra (C:\ o C:/).
func esRaizDeUnidad(plex string) bool {
	return len(plex) == 3 && esLetra(plex[0]) && plex[1] == ':' && (plex[2] == '\\' || plex[2] == '/')
}
