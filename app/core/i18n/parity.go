package i18n

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// CheckParity comprueba que es y en tienen las mismas claves en cada módulo
// publicado en webDir.
func CheckParity(webDir string) []Problem {
	var problems []Problem
	err := filepath.WalkDir(webDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !d.IsDir() || d.Name() != "i18n" {
			return nil
		}
		module := moduleForI18nDir(webDir, path)
		problems = append(problems, checkParityDir(module, path)...)
		return filepath.SkipDir
	})
	if err != nil {
		problems = append(problems, Problem{
			Kind:   "invalid",
			Detail: fmt.Sprintf("no se pudo recorrer %s: %v", webDir, err),
		})
	}
	return problems
}

func moduleForI18nDir(webDir, i18nDir string) string {
	rel, err := filepath.Rel(webDir, filepath.Dir(i18nDir))
	if err != nil || rel == "." {
		return "core"
	}
	return filepath.ToSlash(rel)
}

func checkParityDir(module, dir string) []Problem {
	es, esExists, err := loadOptionalPack(filepath.Join(dir, "es.json"))
	if err != nil {
		return []Problem{{Module: module, Kind: "invalid", Detail: err.Error()}}
	}
	en, enExists, err := loadOptionalPack(filepath.Join(dir, "en.json"))
	if err != nil {
		return []Problem{{Module: module, Kind: "invalid", Detail: err.Error()}}
	}
	if !esExists && !enExists {
		return nil
	}
	var problems []Problem
	for _, key := range sortedKeys(es) {
		if _, ok := en[key]; !ok {
			problems = append(problems, Problem{
				Module: module, Key: key, Kind: "missing",
				Detail: "falta la clave en inglés (en.json)",
			})
		}
	}
	for _, key := range sortedKeys(en) {
		if _, ok := es[key]; !ok {
			problems = append(problems, Problem{
				Module: module, Key: key, Kind: "extra",
				Detail: "sobra en inglés (en.json): no está en español (es.json)",
			})
		}
	}
	return problems
}

func loadOptionalPack(path string) (map[string]any, bool, error) {
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]any{}, false, nil
		}
		return nil, false, fmt.Errorf("%w: %s: %v", ErrBadPack, path, err)
	}
	pack, err := readTextPack(path)
	if err != nil {
		return nil, false, err
	}
	return pack, true, nil
}
