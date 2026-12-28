// Descubrimiento, validación y servicio de los paquetes de idioma de lauds
// (los que trae cada módulo y los que añade la comunidad).
package i18n

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// Language describe un idioma disponible y su grado de traducción.
type Language struct {
	Code     string  `json:"code"`
	Name     string  `json:"name"`
	Dir      string  `json:"dir"`
	Version  string  `json:"version"`
	Author   string  `json:"author"`
	Complete float64 `json:"complete"` // claves presentes / claves del inglés, de 0 a 1
	Builtin  bool    `json:"builtin"`
}

// Problem describe un problema de traducción de un módulo y una clave.
type Problem struct {
	Module string
	Key    string
	Kind   string // missing, extra, placeholder, plural, invalid
	Detail string
}

var (
	// ErrInvalidCode indica que un nombre de carpeta no es un código BCP 47 válido.
	ErrInvalidCode = errors.New("código de idioma no válido")
	// ErrBadPack indica que un paquete tiene un JSON ilegible o un valor no válido.
	ErrBadPack = errors.New("paquete de idioma no válido")
	// ErrUnknownLanguage indica que el código pedido no existe en el catálogo.
	ErrUnknownLanguage = errors.New("idioma desconocido")
)

// invalidCodeError lleva el código concreto en el mensaje y responde a errors.Is.
type invalidCodeError struct{ code string }

func (e invalidCodeError) Error() string {
	return fmt.Sprintf("el idioma %q no es un código válido (ejemplos: es, en, pt-BR); renombra la carpeta", e.code)
}

func (e invalidCodeError) Is(target error) bool { return target == ErrInvalidCode }

// Código BCP 47 simplificado: 2 o 3 letras iniciales y subetiquetas opcionales
// de 2 a 8 caracteres alfanuméricos (p. ej. es, en, pt-BR, es-419).
var languageCodeRE = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8})*$`)

var placeholderRE = regexp.MustCompile(`\{([A-Za-z0-9_]+)\}`)

var pluralForms = map[string]bool{
	"zero": true, "one": true, "two": true, "few": true, "many": true, "other": true,
}

const (
	filePerm        = 0o644
	dirPerm         = 0o755
	etagHashBytes   = 16
	templateDir     = "ltr"
	templateVersion = "1.0.0"
)

// Catalog contiene los paquetes de idioma cargados.
type Catalog struct {
	mu             sync.RWMutex
	webDir         string
	communityDir   string
	modules        []string
	builtinOrder   []string
	builtinMeta    map[string]Language
	builtinTexts   map[string]map[string]map[string]any
	communityMeta  map[string]Language
	communityTexts map[string]map[string]map[string]any
}

// Load lee los paquetes que trae lauds y los de la comunidad. Un paquete de la
// comunidad defectuoso se descarta con un aviso en el registro.
func Load(webDir, communityDir string, modules []string) (*Catalog, error) {
	c := &Catalog{
		webDir:       webDir,
		communityDir: communityDir,
		modules:      normalizeModules(modules),
	}
	if err := c.loadBuiltin(); err != nil {
		return nil, err
	}
	meta, texts, err := readCommunity(communityDir, c.modules)
	if err != nil {
		return nil, err
	}
	c.communityMeta = meta
	c.communityTexts = texts
	return c, nil
}

func normalizeModules(modules []string) []string {
	out := []string{"core"}
	seen := map[string]bool{"core": true}
	for _, m := range modules {
		m = strings.TrimSpace(m)
		if m == "" || seen[m] {
			continue
		}
		seen[m] = true
		out = append(out, m)
	}
	return out
}

func (c *Catalog) loadBuiltin() error {
	listPath := filepath.Join(c.webDir, "core", "i18n", "languages.json")
	data, err := os.ReadFile(listPath)
	if err != nil {
		return fmt.Errorf("%w: %s: %v", ErrBadPack, listPath, err)
	}
	var list []Language
	if err := json.Unmarshal(data, &list); err != nil {
		return fmt.Errorf("%w: %s: JSON no válido: %v", ErrBadPack, listPath, err)
	}
	c.builtinMeta = make(map[string]Language, len(list))
	c.builtinTexts = make(map[string]map[string]map[string]any, len(list))
	for _, lang := range list {
		code := lang.Code
		if !validLanguageCode(code) {
			return invalidCodeError{code: code}
		}
		if _, exists := c.builtinMeta[code]; exists {
			continue
		}
		lang.Complete = 0
		lang.Builtin = true
		c.builtinMeta[code] = lang
		c.builtinOrder = append(c.builtinOrder, code)
		texts, err := readBuiltinTexts(c.webDir, code, c.modules)
		if err != nil {
			return err
		}
		c.builtinTexts[code] = texts
	}
	return nil
}

func readBuiltinTexts(webDir, code string, modules []string) (map[string]map[string]any, error) {
	texts := make(map[string]map[string]any, len(modules))
	for _, mod := range modules {
		path := builtinTextPath(webDir, code, mod)
		if _, err := os.Stat(path); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("%w: %s: %v", ErrBadPack, path, err)
		}
		pack, err := readTextPack(path)
		if err != nil {
			return nil, err
		}
		texts[mod] = pack
	}
	return texts, nil
}

func builtinTextPath(webDir, code, module string) string {
	if module == "core" {
		return filepath.Join(webDir, "core", "i18n", code+".json")
	}
	return filepath.Join(webDir, module, "i18n", code+".json")
}

func readCommunity(communityDir string, modules []string) (map[string]Language, map[string]map[string]map[string]any, error) {
	meta := make(map[string]Language)
	texts := make(map[string]map[string]map[string]any)
	if communityDir == "" {
		return meta, texts, nil
	}
	entries, err := os.ReadDir(communityDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return meta, texts, nil
		}
		return nil, nil, fmt.Errorf("no se pudo leer la carpeta de idiomas de la comunidad %s: %w", communityDir, err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		code := entry.Name()
		if strings.HasPrefix(code, ".") {
			continue
		}
		if !validLanguageCode(code) {
			warnDiscard(code, invalidCodeError{code: code})
			continue
		}
		lang, pack, err := readCommunityPack(filepath.Join(communityDir, code), code, modules)
		if err != nil {
			warnDiscard(code, err)
			continue
		}
		meta[code] = lang
		texts[code] = pack
	}
	return meta, texts, nil
}

func readCommunityPack(dir, code string, modules []string) (Language, map[string]map[string]any, error) {
	langPath := filepath.Join(dir, "language.json")
	data, err := os.ReadFile(langPath)
	if err != nil {
		return Language{}, nil, fmt.Errorf("%w: %s: %v", ErrBadPack, langPath, err)
	}
	var lang Language
	if err := json.Unmarshal(data, &lang); err != nil {
		return Language{}, nil, fmt.Errorf("%w: %s: JSON no válido: %v", ErrBadPack, langPath, err)
	}
	lang.Code = code
	lang.Complete = 0
	lang.Builtin = false
	texts := make(map[string]map[string]any, len(modules))
	for _, mod := range modules {
		path := filepath.Join(dir, mod+".json")
		if _, err := os.Stat(path); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return Language{}, nil, fmt.Errorf("%w: %s: %v", ErrBadPack, path, err)
		}
		pack, err := readTextPack(path)
		if err != nil {
			return Language{}, nil, err
		}
		texts[mod] = pack
	}
	return lang, texts, nil
}

func warnDiscard(code string, err error) {
	log.Printf("aviso: paquete de idioma de la comunidad %q descartado: %v", code, err)
}

func readTextPack(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %v", ErrBadPack, path, err)
	}
	var raw any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("%w: %s: JSON no válido: %v", ErrBadPack, path, err)
	}
	obj, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%w: %s: el contenido debe ser un objeto JSON", ErrBadPack, path)
	}
	out := make(map[string]any, len(obj))
	for key, value := range obj {
		switch v := value.(type) {
		case string:
			out[key] = v
		case map[string]any:
			forms := make(map[string]any, len(v))
			for form, text := range v {
				if !pluralForms[form] {
					return nil, fmt.Errorf("%w: %s: clave %q: forma de plural desconocida %q", ErrBadPack, path, key, form)
				}
				s, ok := text.(string)
				if !ok {
					return nil, fmt.Errorf("%w: %s: clave %q: la forma de plural %q debe ser texto", ErrBadPack, path, key, form)
				}
				forms[form] = s
			}
			out[key] = forms
		default:
			return nil, fmt.Errorf("%w: %s: clave %q: el valor debe ser texto o un objeto de plurales", ErrBadPack, path, key)
		}
	}
	return out, nil
}

func validLanguageCode(code string) bool {
	return languageCodeRE.MatchString(code)
}

// Languages devuelve los idiomas que tienen al menos core.json.
func (c *Catalog) Languages() []Language {
	c.mu.RLock()
	defer c.mu.RUnlock()
	codes := make([]string, 0, len(c.builtinMeta)+len(c.communityMeta))
	seen := make(map[string]bool, len(c.builtinMeta)+len(c.communityMeta))
	for _, code := range c.builtinOrder {
		if !seen[code] {
			seen[code] = true
			codes = append(codes, code)
		}
	}
	var communityCodes []string
	for code := range c.communityMeta {
		if !seen[code] {
			communityCodes = append(communityCodes, code)
		}
	}
	sort.Strings(communityCodes)
	codes = append(codes, communityCodes...)

	out := make([]Language, 0, len(codes))
	for _, code := range codes {
		if !c.hasCoreLocked(code) {
			continue
		}
		var lang Language
		if meta, ok := c.builtinMeta[code]; ok {
			lang = meta
			lang.Builtin = true
		} else {
			lang = c.communityMeta[code]
			lang.Builtin = false
		}
		lang.Code = code
		lang.Complete = c.completeLocked(code)
		out = append(out, lang)
	}
	return out
}

func (c *Catalog) hasLanguageLocked(code string) bool {
	if _, ok := c.builtinMeta[code]; ok {
		return true
	}
	_, ok := c.communityMeta[code]
	return ok
}

func (c *Catalog) hasCoreLocked(code string) bool {
	if packs, ok := c.builtinTexts[code]; ok {
		if _, ok := packs["core"]; ok {
			return true
		}
	}
	if packs, ok := c.communityTexts[code]; ok {
		if _, ok := packs["core"]; ok {
			return true
		}
	}
	return false
}

func (c *Catalog) completeLocked(code string) float64 {
	total := 0
	present := 0
	for _, mod := range c.modules {
		en := c.combinedTextsLocked("en", mod)
		total += len(en)
		tgt := c.combinedTextsLocked(code, mod)
		for key := range en {
			if _, ok := tgt[key]; ok {
				present++
			}
		}
	}
	if total == 0 {
		return 1
	}
	return float64(present) / float64(total)
}

func (c *Catalog) combinedTextsLocked(code, module string) map[string]any {
	out := make(map[string]any)
	if packs, ok := c.builtinTexts[code]; ok {
		if texts, ok := packs[module]; ok {
			for key, value := range texts {
				out[key] = value
			}
		}
	}
	if packs, ok := c.communityTexts[code]; ok {
		if texts, ok := packs[module]; ok {
			for key, value := range texts {
				out[key] = value
			}
		}
	}
	return out
}

// Texts devuelve las claves de un módulo en ese idioma ya combinadas (lauds y
// comunidad), sin respaldo. Si el código no existe devuelve ErrUnknownLanguage.
func (c *Catalog) Texts(code, module string) (map[string]any, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if !c.hasLanguageLocked(code) {
		return nil, fmt.Errorf("%w: %q", ErrUnknownLanguage, code)
	}
	return cloneTextMap(c.combinedTextsLocked(code, module)), nil
}

func cloneTextMap(src map[string]any) map[string]any {
	out := make(map[string]any, len(src))
	for key, value := range src {
		switch v := value.(type) {
		case map[string]any:
			forms := make(map[string]any, len(v))
			for form, text := range v {
				forms[form] = text
			}
			out[key] = forms
		default:
			out[key] = v
		}
	}
	return out
}

// ETag devuelve una etiqueta estable del contenido combinado de un módulo.
func (c *Catalog) ETag(code, module string) string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if !c.hasLanguageLocked(code) {
		return ""
	}
	data, err := json.Marshal(c.combinedTextsLocked(code, module))
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return `"` + hex.EncodeToString(sum[:etagHashBytes]) + `"`
}

// Check revisa un idioma contra el inglés y devuelve los problemas hallados.
func (c *Catalog) Check(code string) []Problem {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if !c.hasLanguageLocked(code) {
		return []Problem{{Kind: "invalid", Detail: fmt.Sprintf("el idioma %q no existe", code)}}
	}
	var problems []Problem
	for _, mod := range c.modules {
		en := c.combinedTextsLocked("en", mod)
		tgt := c.combinedTextsLocked(code, mod)
		for _, key := range sortedKeys(en) {
			enVal := en[key]
			tgtVal, ok := tgt[key]
			if !ok {
				problems = append(problems, Problem{
					Module: mod, Key: key, Kind: "missing",
					Detail: "falta la clave en este idioma",
				})
				continue
			}
			if forms, ok := tgtVal.(map[string]any); ok {
				if _, hasOther := forms["other"]; !hasOther {
					problems = append(problems, Problem{
						Module: mod, Key: key, Kind: "plural",
						Detail: `el objeto de plurales no tiene la forma obligatoria "other"`,
					})
				}
			}
			if detail, mismatch := placeholderDiff(enVal, tgtVal); mismatch {
				problems = append(problems, Problem{
					Module: mod, Key: key, Kind: "placeholder", Detail: detail,
				})
			}
		}
		for _, key := range sortedKeys(tgt) {
			if _, ok := en[key]; !ok {
				problems = append(problems, Problem{
					Module: mod, Key: key, Kind: "extra",
					Detail: "la clave no existe en el inglés",
				})
			}
		}
	}
	return problems
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func placeholderDiff(en, tgt any) (string, bool) {
	enSet := collectPlaceholders(en)
	tgtSet := collectPlaceholders(tgt)
	var missing, extra []string
	for name := range enSet {
		if !tgtSet[name] {
			missing = append(missing, name)
		}
	}
	for name := range tgtSet {
		if !enSet[name] {
			extra = append(extra, name)
		}
	}
	if len(missing) == 0 && len(extra) == 0 {
		return "", false
	}
	sort.Strings(missing)
	sort.Strings(extra)
	var parts []string
	if len(missing) > 0 {
		parts = append(parts, "faltan "+formatMarkers(missing))
	}
	if len(extra) > 0 {
		parts = append(parts, "sobran "+formatMarkers(extra))
	}
	return "marcadores distintos respecto al inglés: " + strings.Join(parts, "; "), true
}

func collectPlaceholders(value any) map[string]bool {
	set := make(map[string]bool)
	collectPlaceholdersInto(value, set)
	return set
}

func collectPlaceholdersInto(value any, set map[string]bool) {
	switch v := value.(type) {
	case string:
		for _, match := range placeholderRE.FindAllStringSubmatch(v, -1) {
			set[match[1]] = true
		}
	case map[string]any:
		for _, form := range v {
			collectPlaceholdersInto(form, set)
		}
	}
}

func formatMarkers(names []string) string {
	parts := make([]string, len(names))
	for i, name := range names {
		parts[i] = "{" + name + "}"
	}
	return strings.Join(parts, ", ")
}

// Reload vuelve a leer los paquetes de la comunidad sin tocar los de lauds.
func (c *Catalog) Reload() error {
	meta, texts, err := readCommunity(c.communityDir, c.modules)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.communityMeta = meta
	c.communityTexts = texts
	c.mu.Unlock()
	return nil
}

// Template crea dest/<code>/ con language.json y un fichero por módulo con los
// textos ingleses como valor.
func Template(c *Catalog, code, dest string) error {
	if c == nil {
		return errors.New("no se puede crear la plantilla con un catálogo nulo")
	}
	if !validLanguageCode(code) {
		return invalidCodeError{code: code}
	}
	if _, err := c.Texts("en", "core"); err != nil {
		return fmt.Errorf("no se puede crear la plantilla sin el idioma inglés: %w", err)
	}
	dir := filepath.Join(dest, code)
	if _, err := os.Stat(filepath.Join(dir, "language.json")); err == nil {
		return fmt.Errorf("ya existe el idioma %s en %s: no se pisa el trabajo de un traductor; bórralo o elige otra carpeta", code, dir)
	}
	if err := os.MkdirAll(dir, dirPerm); err != nil {
		return fmt.Errorf("no se pudo crear la carpeta %s: %w", dir, err)
	}
	lang := Language{
		Code:    code,
		Name:    code,
		Dir:     templateDir,
		Version: templateVersion,
	}
	if err := writeJSONFile(filepath.Join(dir, "language.json"), lang); err != nil {
		return err
	}
	for _, mod := range c.moduleList() {
		texts, err := c.Texts("en", mod)
		if err != nil {
			return fmt.Errorf("no se pudieron leer los textos ingleses del módulo %q: %w", mod, err)
		}
		if err := writeJSONFile(filepath.Join(dir, mod+".json"), texts); err != nil {
			return err
		}
	}
	return nil
}

func (c *Catalog) moduleList() []string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]string, len(c.modules))
	copy(out, c.modules)
	return out
}

func writeJSONFile(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("no se pudo serializar %s: %w", path, err)
	}
	data = append(data, '\n')
	if err := os.WriteFile(path, data, filePerm); err != nil {
		return fmt.Errorf("no se pudo escribir %s: %w", path, err)
	}
	return nil
}
