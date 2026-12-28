// Exentos del análisis de compresión: bibliotecas, carpetas y nombres que el
// usuario deja fuera de la lista de candidatos y de los totales.
package compression

import (
	"fmt"
	"path"
	"strings"
	"unicode"

	"lauds/common/catalog"
	"lauds/common/model"
)

// Exclusions es lo que el usuario deja fuera del análisis.
type Exclusions struct {
	Libraries []string `json:"libraries"` // ids de biblioteca ("plex:library:3")
	Folders   []string `json:"folders"`   // rutas absolutas del servidor
	Names     []string `json:"names"`     // palabras de un título, serie o fichero
}

// Clean recorta espacios, quita vacíos y repetidos (conserva el orden), limpia
// las carpetas con path.Clean y nunca deja una lista nil. Error si una carpeta no
// es absoluta o es "/", o si un nombre no tiene ninguna letra ni cifra.
func (e Exclusions) Clean() (Exclusions, error) {
	out := Exclusions{
		Libraries: cleanValues(e.Libraries),
		Folders:   []string{},
		Names:     []string{},
	}

	seenFolders := map[string]bool{}
	for _, raw := range e.Folders {
		folder := strings.TrimSpace(raw)
		if folder == "" {
			continue
		}
		if !strings.HasPrefix(folder, "/") {
			return Exclusions{}, fmt.Errorf("carpeta %q: debe ser una ruta absoluta", raw)
		}
		folder = path.Clean(folder)
		if folder == "/" {
			return Exclusions{}, fmt.Errorf("carpeta %q: no puede ser la raíz /", raw)
		}
		if seenFolders[folder] {
			continue
		}
		seenFolders[folder] = true
		out.Folders = append(out.Folders, folder)
	}

	seenNames := map[string]bool{}
	for _, raw := range e.Names {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		if !hasLetterOrDigit(name) {
			return Exclusions{}, fmt.Errorf("nombre %q: debe tener al menos una letra o una cifra", raw)
		}
		if seenNames[name] {
			continue
		}
		seenNames[name] = true
		out.Names = append(out.Names, name)
	}
	return out, nil
}

func cleanValues(values []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, raw := range values {
		value := strings.TrimSpace(raw)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

func hasLetterOrDigit(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

// exclusionRules son las exenciones ya preparadas para un análisis: un mapa de
// bibliotecas, carpetas limpias y nombres partidos en palabras.
type exclusionRules struct {
	libraries map[string]bool
	folders   []string
	names     [][]string
}

func prepareExclusions(e Exclusions) exclusionRules {
	rules := exclusionRules{libraries: map[string]bool{}}
	for _, raw := range e.Libraries {
		if value := strings.TrimSpace(raw); value != "" {
			rules.libraries[value] = true
		}
	}

	seenFolders := map[string]bool{}
	for _, raw := range e.Folders {
		folder := strings.TrimSpace(raw)
		if folder == "" || !strings.HasPrefix(folder, "/") {
			continue
		}
		folder = path.Clean(folder)
		if folder == "/" || seenFolders[folder] {
			continue
		}
		seenFolders[folder] = true
		rules.folders = append(rules.folders, folder)
	}

	seenNames := map[string]bool{}
	for _, raw := range e.Names {
		name := strings.TrimSpace(raw)
		if name == "" || seenNames[name] {
			continue
		}
		words := splitWords(name)
		if len(words) == 0 {
			continue
		}
		seenNames[name] = true
		rules.names = append(rules.names, words)
	}
	return rules
}

func splitWords(s string) []string {
	return strings.FieldsFunc(catalog.Normalize(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

func (r exclusionRules) excludes(item *model.Item, v *model.MediaVersion, byID map[string]*model.Item) bool {
	if r.libraries[item.LibraryID] {
		return true
	}
	for _, part := range v.Parts {
		for _, folder := range r.folders {
			if pathWithinFolder(part.Path, folder) {
				return true
			}
		}
	}
	if len(r.names) == 0 {
		return false
	}
	texts := make([]string, 0, 2+len(v.Parts))
	if item.Title != "" {
		texts = append(texts, item.Title)
	}
	if item.Kind == model.KindEpisode {
		if title := seriesTitle(item, byID); title != "" {
			texts = append(texts, title)
		}
	}
	for _, part := range v.Parts {
		base := path.Base(part.Path)
		if base != "" && base != "." && base != "/" {
			texts = append(texts, base)
		}
	}
	for _, text := range texts {
		words := splitWords(text)
		for _, name := range r.names {
			if containsWords(words, name) {
				return true
			}
		}
	}
	return false
}

func pathWithinFolder(partPath, folder string) bool {
	if partPath == folder {
		return true
	}
	return strings.HasPrefix(partPath, folder+"/")
}

func containsWords(words, phrase []string) bool {
	for i := 0; i+len(phrase) <= len(words); i++ {
		match := true
		for j := range phrase {
			if words[i+j] != phrase[j] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

func seriesTitle(item *model.Item, byID map[string]*model.Item) string {
	node := byID[item.ParentID]
	for steps := 0; node != nil && steps < 4; steps++ {
		if node.Kind == model.KindShow {
			return node.Title
		}
		if node.ParentID == "" {
			break
		}
		node = byID[node.ParentID]
	}
	return ""
}
