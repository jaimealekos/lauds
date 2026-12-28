package i18n_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"lauds/core/i18n"
)

func testWeb() string { return filepath.Join("testdata", "web") }

func loadCatalog(t *testing.T, community string, modules []string) *i18n.Catalog {
	t.Helper()
	c, err := i18n.Load(testWeb(), community, modules)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return c
}

func writeCommunityFile(t *testing.T, root, code, name, content string) {
	t.Helper()
	dir := filepath.Join(root, code)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
}

func languageByCode(langs []i18n.Language, code string) (i18n.Language, bool) {
	for _, lang := range langs {
		if lang.Code == code {
			return lang, true
		}
	}
	return i18n.Language{}, false
}

func TestLanguagesBuiltinComplete(t *testing.T) {
	c := loadCatalog(t, "", []string{"biblioteca", "vigilia"})
	langs := c.Languages()
	if len(langs) != 2 {
		t.Fatalf("se esperaban 2 idiomas, hay %d: %+v", len(langs), langs)
	}
	for _, code := range []string{"es", "en"} {
		lang, ok := languageByCode(langs, code)
		if !ok {
			t.Fatalf("falta el idioma %q", code)
		}
		if lang.Complete != 1 {
			t.Errorf("%s: Complete = %v, se esperaba 1", code, lang.Complete)
		}
		if !lang.Builtin {
			t.Errorf("%s: Builtin = false, se esperaba true", code)
		}
	}
	texts, err := c.Texts("es", "core")
	if err != nil {
		t.Fatalf("Texts: %v", err)
	}
	if got := texts["core.saludo"]; got != "Hola, {nombre}" {
		t.Errorf("core.saludo = %v", got)
	}
}

func TestCommunityPartialLanguage(t *testing.T) {
	community := t.TempDir()
	writeCommunityFile(t, community, "ca", "language.json",
		`{"code":"ca","name":"Català","dir":"ltr","version":"1.0.0","author":"comunidad"}`)
	writeCommunityFile(t, community, "ca", "core.json",
		`{"core.app":"Lauds","core.saludo":"Hola, {nombre}"}`)

	c := loadCatalog(t, community, []string{"biblioteca", "vigilia"})
	lang, ok := languageByCode(c.Languages(), "ca")
	if !ok {
		t.Fatal("el idioma ca no aparece en Languages")
	}
	if lang.Builtin {
		t.Error("ca no debería ser Builtin")
	}
	if lang.Complete >= 1 || lang.Complete <= 0 {
		t.Errorf("Complete de ca = %v, se esperaba entre 0 y 1", lang.Complete)
	}
	texts, err := c.Texts("ca", "biblioteca")
	if err != nil {
		t.Fatalf("Texts: %v", err)
	}
	if len(texts) != 0 {
		t.Errorf("Texts de un módulo sin traducir = %v, se esperaba vacío", texts)
	}
}

func TestCommunityOverridesOneKey(t *testing.T) {
	community := t.TempDir()
	writeCommunityFile(t, community, "es", "language.json",
		`{"code":"es","name":"Español","dir":"ltr","version":"1.0.0","author":"comunidad"}`)
	writeCommunityFile(t, community, "es", "core.json",
		`{"core.app":"Lauds comunidad"}`)

	c := loadCatalog(t, community, []string{"biblioteca"})
	texts, err := c.Texts("es", "core")
	if err != nil {
		t.Fatalf("Texts: %v", err)
	}
	if got := texts["core.app"]; got != "Lauds comunidad" {
		t.Errorf("core.app = %v, se esperaba la versión de la comunidad", got)
	}
	if got := texts["core.saludo"]; got != "Hola, {nombre}" {
		t.Errorf("core.saludo = %v, se esperaba la versión de lauds", got)
	}
	bib, err := c.Texts("es", "biblioteca")
	if err != nil {
		t.Fatalf("Texts: %v", err)
	}
	if got := bib["biblioteca.reanudar"]; got != "Reanudar" {
		t.Errorf("biblioteca.reanudar = %v, se esperaba la versión de lauds", got)
	}
	lang, ok := languageByCode(c.Languages(), "es")
	if !ok || !lang.Builtin {
		t.Errorf("es debería seguir siendo Builtin: %+v", lang)
	}
}

func TestBrokenCommunityPackDiscarded(t *testing.T) {
	community := t.TempDir()
	writeCommunityFile(t, community, "ca", "language.json",
		`{"code":"ca","name":"Català","dir":"ltr","version":"1.0.0","author":"comunidad"}`)
	writeCommunityFile(t, community, "ca", "core.json", `{"core.app": "roto"`)

	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(old)

	c := loadCatalog(t, community, []string{"biblioteca"})
	if _, ok := languageByCode(c.Languages(), "ca"); ok {
		t.Error("el paquete ca roto no debería aparecer")
	}
	for _, code := range []string{"es", "en"} {
		if _, ok := languageByCode(c.Languages(), code); !ok {
			t.Errorf("falta el idioma %q", code)
		}
		if _, err := c.Texts(code, "core"); err != nil {
			t.Errorf("Texts(%q): %v", code, err)
		}
	}
	aviso := buf.String()
	if !strings.Contains(aviso, "ca") || !strings.Contains(aviso, "descartado") {
		t.Errorf("aviso de descarte ausente o incompleto: %q", aviso)
	}
}

func TestCheckDetectsProblems(t *testing.T) {
	community := t.TempDir()
	writeCommunityFile(t, community, "ca", "language.json",
		`{"code":"ca","name":"Català","dir":"ltr","version":"1.0.0","author":"comunidad"}`)
	writeCommunityFile(t, community, "ca", "core.json", `{
		"core.saludo": "Hola, {titulo}",
		"core.titulos": {"one": "{n} títol", "other": "{n} títols"},
		"core.extra": "extra"
	}`)

	c := loadCatalog(t, community, nil)
	problems := c.Check("ca")
	got := make(map[string]string, len(problems))
	for _, p := range problems {
		got[p.Key] = p.Kind
	}
	want := map[string]string{
		"core.app":    "missing",
		"core.extra":  "extra",
		"core.saludo": "placeholder",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("problemas = %v, se esperaba %v", got, want)
	}
}

func TestCheckPluralWithoutOther(t *testing.T) {
	community := t.TempDir()
	writeCommunityFile(t, community, "ca", "language.json",
		`{"code":"ca","name":"Català","dir":"ltr","version":"1.0.0","author":"comunidad"}`)
	writeCommunityFile(t, community, "ca", "core.json", `{
		"core.app": "Lauds",
		"core.saludo": "Hola, {nombre}",
		"core.titulos": {"one": "{n} títol"}
	}`)

	c := loadCatalog(t, community, nil)
	problems := c.Check("ca")
	if len(problems) != 1 || problems[0].Kind != "plural" || problems[0].Key != "core.titulos" {
		t.Fatalf("problemas = %+v, se esperaba un problema plural en core.titulos", problems)
	}
}

func TestParityClean(t *testing.T) {
	if problems := i18n.CheckParity(testWeb()); len(problems) != 0 {
		t.Fatalf("paridad rota en testdata/web: %+v", problems)
	}
}

func TestParityDetectsMismatch(t *testing.T) {
	problems := i18n.CheckParity(filepath.Join("testdata", "parity-broken"))
	got := make(map[string]string, len(problems))
	for _, p := range problems {
		if p.Module != "biblioteca" {
			t.Errorf("módulo inesperado: %q", p.Module)
		}
		got[p.Key] = p.Kind
	}
	want := map[string]string{
		"biblioteca.b": "missing",
		"biblioteca.c": "extra",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("problemas = %v, se esperaba %v", got, want)
	}
}

func TestTextsUnknownLanguage(t *testing.T) {
	c := loadCatalog(t, "", nil)
	if _, err := c.Texts("xx", "core"); !errors.Is(err, i18n.ErrUnknownLanguage) {
		t.Fatalf("err = %v, se esperaba ErrUnknownLanguage", err)
	}
}

func TestTemplate(t *testing.T) {
	c := loadCatalog(t, "", []string{"biblioteca"})
	dest := t.TempDir()
	if err := i18n.Template(c, "ca", dest); err != nil {
		t.Fatalf("Template: %v", err)
	}
	dir := filepath.Join(dest, "ca")
	langData, err := os.ReadFile(filepath.Join(dir, "language.json"))
	if err != nil {
		t.Fatalf("language.json: %v", err)
	}
	var lang i18n.Language
	if err := json.Unmarshal(langData, &lang); err != nil {
		t.Fatalf("language.json: %v", err)
	}
	if lang.Code != "ca" || lang.Name == "" || lang.Dir != "ltr" {
		t.Errorf("language.json = %+v", lang)
	}
	for _, module := range []string{"core", "biblioteca"} {
		en, err := c.Texts("en", module)
		if err != nil {
			t.Fatalf("Texts: %v", err)
		}
		data, err := os.ReadFile(filepath.Join(dir, module+".json"))
		if err != nil {
			t.Fatalf("%s.json: %v", module, err)
		}
		var got map[string]any
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatalf("%s.json: %v", module, err)
		}
		if !reflect.DeepEqual(got, en) {
			t.Errorf("%s.json = %v, se esperaba %v", module, got, en)
		}
	}
	if err := i18n.Template(c, "no_válido", dest); !errors.Is(err, i18n.ErrInvalidCode) {
		t.Errorf("err = %v, se esperaba ErrInvalidCode", err)
	}
}

func TestETagChangesOnReload(t *testing.T) {
	community := t.TempDir()
	c := loadCatalog(t, community, []string{"biblioteca"})
	first := c.ETag("es", "core")
	if first == "" {
		t.Fatal("ETag vacío")
	}
	if again := c.ETag("es", "core"); again != first {
		t.Fatalf("ETag inestable: %q != %q", again, first)
	}
	if unknown := c.ETag("xx", "core"); unknown != "" {
		t.Errorf("ETag de idioma desconocido = %q, se esperaba vacío", unknown)
	}
	writeCommunityFile(t, community, "es", "language.json",
		`{"code":"es","name":"Español","dir":"ltr","version":"1.0.0","author":"comunidad"}`)
	writeCommunityFile(t, community, "es", "core.json", `{"core.app":"Lauds nuevo"}`)
	if err := c.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	if changed := c.ETag("es", "core"); changed == first || changed == "" {
		t.Errorf("ETag tras Reload = %q, debía cambiar respecto a %q", changed, first)
	}
}

// Los catálogos que trae el programa (incluido el módulo lauds) tienen las mismas claves en
// español y en inglés. CheckParity recorre cada carpeta i18n publicada.
func TestParityLaudsModule(t *testing.T) {
	web := filepath.Join("..", "..", "modules", "lauds", "web")
	if problems := i18n.CheckParity(web); len(problems) != 0 {
		t.Fatalf("paridad rota en el módulo lauds: %+v", problems)
	}
}
