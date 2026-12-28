package core

import (
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// temporaryExceptions son las importaciones prohibidas que aún se toleran.
// La lista está vacía tras la partición P1.
var temporaryExceptions = []boundaryException{}

type boundaryException struct {
	fromDir    string
	importPath string
}

func TestBoundaries(t *testing.T) {
	violations, err := findBoundaryViolations("..")
	if err != nil {
		t.Fatalf("no se pudieron comprobar las fronteras: %v", err)
	}
	if len(violations) > 0 {
		t.Fatalf("importaciones prohibidas:\n%s", strings.Join(violations, "\n"))
	}
}

func TestBoundariesDetectsForbiddenImportsInTempTree(t *testing.T) {
	root := t.TempDir()
	writeGoFile(t, root, "modules/alfa/uno.go", `package alfa
import (
	"lauds/modules/beta/otro"
	"lauds/modules/alfa/propio"
	"lauds/core/events"
)
`)
	writeGoFile(t, root, "common/util/uso.go", `package util
import (
	"lauds/core/events"
	"lauds/modules/alfa/uno"
)
`)
	writeGoFile(t, root, "core/malo/malo.go", `package malo
import (
	"lauds/modules/alfa/uno"
	"lauds/internal/api"
)
`)

	violations, err := findBoundaryViolations(root)
	if err != nil {
		t.Fatalf("findBoundaryViolations: %v", err)
	}
	joined := strings.Join(violations, "\n")
	expected := []string{
		`modules/alfa/uno.go importa "lauds/modules/beta/otro"`,
		`common/util/uso.go importa "lauds/core/events"`,
		`common/util/uso.go importa "lauds/modules/alfa/uno"`,
		`core/malo/malo.go importa "lauds/modules/alfa/uno"`,
		`core/malo/malo.go importa "lauds/internal/api"`,
	}
	for _, want := range expected {
		if !strings.Contains(joined, want) {
			t.Errorf("faltaba la violación %q en:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, `modules/alfa/uno.go importa "lauds/modules/alfa/propio"`) {
		t.Errorf("la importación dentro del mismo módulo no es una violación:\n%s", joined)
	}
	if strings.Contains(joined, `modules/alfa/uno.go importa "lauds/core/events"`) {
		t.Errorf("un módulo sí puede importar core/:\n%s", joined)
	}
	if len(violations) != len(expected) {
		t.Errorf("violaciones = %d; se esperaban %d:\n%s", len(violations), len(expected), joined)
	}
}

func TestBoundariesAllowsDeclaredTemporaryException(t *testing.T) {
	previous := temporaryExceptions
	temporaryExceptions = []boundaryException{
		{fromDir: "modules/biblioteca/sync", importPath: "lauds/modules/vigilia/cine"},
	}
	defer func() { temporaryExceptions = previous }()
	root := t.TempDir()
	writeGoFile(t, root, "modules/biblioteca/sync/uso.go", `package sync
import "lauds/modules/vigilia/cine"
`)
	violations, err := findBoundaryViolations(root)
	if err != nil {
		t.Fatalf("findBoundaryViolations: %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("la excepción declarada debía permitirse: %v", violations)
	}
}

func writeGoFile(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile %s: %v", path, err)
	}
}

// findBoundaryViolations recorre core/, common/ y modules/ bajo root y
// devuelve cada importación prohibida como "<fichero> importa \"<paquete>\"".
func findBoundaryViolations(root string) ([]string, error) {
	roots := []string{"core", "common", "modules"}
	var violations []string
	for _, top := range roots {
		base := filepath.Join(root, top)
		info, err := os.Stat(base)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		if !info.IsDir() {
			continue
		}
		err = filepath.WalkDir(base, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
			if err != nil {
				return fmt.Errorf("no se pudo analizar %s: %w", rel, err)
			}
			for _, spec := range file.Imports {
				importPath, err := strconv.Unquote(spec.Path.Value)
				if err != nil {
					return fmt.Errorf("importación no válida en %s: %w", rel, err)
				}
				if !forbiddenImport(rel, importPath) || isTemporaryException(rel, importPath) {
					continue
				}
				violations = append(violations, fmt.Sprintf("%s importa %q", rel, importPath))
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	sort.Strings(violations)
	return violations, nil
}

func forbiddenImport(rel, importPath string) bool {
	if moduleDir, ok := strings.CutPrefix(rel, "modules/"); ok {
		fromModule, _, _ := strings.Cut(moduleDir, "/")
		if imported, ok := strings.CutPrefix(importPath, "lauds/modules/"); ok {
			toModule, _, _ := strings.Cut(imported, "/")
			if fromModule != "" && toModule != "" && fromModule != toModule {
				return true
			}
		}
		return false
	}
	if strings.HasPrefix(rel, "common/") {
		return strings.HasPrefix(importPath, "lauds/core/") ||
			strings.HasPrefix(importPath, "lauds/modules/")
	}
	if strings.HasPrefix(rel, "core/") {
		return strings.HasPrefix(importPath, "lauds/modules/") ||
			strings.HasPrefix(importPath, "lauds/internal/")
	}
	return false
}

func isTemporaryException(rel, importPath string) bool {
	for _, exception := range temporaryExceptions {
		fromMatches := rel == exception.fromDir || strings.HasPrefix(rel, exception.fromDir+"/")
		importMatches := importPath == exception.importPath ||
			strings.HasPrefix(importPath, exception.importPath+"/")
		if fromMatches && importMatches {
			return true
		}
	}
	return false
}
