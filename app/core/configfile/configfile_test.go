package configfile_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lauds/core/configfile"
)

const exampleJSON = `{
  "core": {
    "listen": ":8097",
    "trusted_networks": ["127.0.0.1/32", "::1/128", "192.168.1.0/24", "100.64.0.0/10"],
    "data_dir": "/volume1/apps/lauds/datos",
    "tmp_dir": "/volume1/apps/lauds/tmp",
    "web_dir": "/volume1/apps/lauds/web",
    "legacy_listeners": [{"listen": ":32500", "module": "lauds"}]
  },
  "modules": { "biblioteca": {"ruta": "/datos"}, "vigilia": {} },
  "disabled": ["vespers"]
}`

func TestLoadMissingFileUsesDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "no-existe.json")
	file, err := configfile.Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := configfile.DefaultCore()
	if file.Core.Listen != want.Listen ||
		file.Core.DataDir != want.DataDir ||
		file.Core.TmpDir != want.TmpDir ||
		file.Core.WebDir != want.WebDir ||
		len(file.Core.LegacyListeners) != 0 ||
		len(file.Core.TrustedNetworks) != len(want.TrustedNetworks) {
		t.Fatalf("Core por defecto incorrecto: %+v", file.Core)
	}
	if len(file.Modules) != 0 || len(file.Disabled) != 0 {
		t.Fatalf("Modules/Disabled deberían estar vacíos: %+v", file)
	}
}

func TestLoadExampleFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lauds.json")
	if err := os.WriteFile(path, []byte(exampleJSON), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	file, err := configfile.Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if file.Core.Listen != ":8097" || file.Core.DataDir != "/volume1/apps/lauds/datos" ||
		file.Core.TmpDir != "/volume1/apps/lauds/tmp" || file.Core.WebDir != "/volume1/apps/lauds/web" {
		t.Fatalf("Core = %+v", file.Core)
	}
	if len(file.Core.TrustedNetworks) != 4 {
		t.Fatalf("TrustedNetworks = %v", file.Core.TrustedNetworks)
	}
	if len(file.Core.LegacyListeners) != 1 ||
		file.Core.LegacyListeners[0].Listen != ":32500" ||
		file.Core.LegacyListeners[0].Module != "lauds" {
		t.Fatalf("LegacyListeners = %+v", file.Core.LegacyListeners)
	}
	nets, err := file.TrustedNets()
	if err != nil {
		t.Fatalf("TrustedNets: %v", err)
	}
	if len(nets) != 4 {
		t.Fatalf("TrustedNets = %d redes", len(nets))
	}
	if _, ok := file.Modules["biblioteca"]; !ok {
		t.Fatalf("falta la sección de biblioteca: %v", file.Modules)
	}
	var section map[string]string
	if err := configfile.DecodeSection("biblioteca", file.Modules["biblioteca"], &section); err != nil {
		t.Fatalf("DecodeSection: %v", err)
	}
	if section["ruta"] != "/datos" {
		t.Fatalf("sección biblioteca = %v", section)
	}
	if len(file.Disabled) != 1 || file.Disabled[0] != "vespers" {
		t.Fatalf("Disabled = %v", file.Disabled)
	}
}

func TestParseUnknownKeyReportsPath(t *testing.T) {
	_, err := configfile.Parse([]byte(`{"core":{"listne":":8097"}}`))
	if err == nil {
		t.Fatalf("se esperaba error por clave desconocida")
	}
	want := "lauds.json: core.listne: clave desconocida; corrígelo y vuelve a arrancar"
	if err.Error() != want {
		t.Fatalf("error = %q; se esperaba %q", err.Error(), want)
	}

	_, err = configfile.Parse([]byte(`{"sobrante":1}`))
	if err == nil || !strings.Contains(err.Error(), "lauds.json: sobrante: clave desconocida") {
		t.Fatalf("error de clave raíz = %v", err)
	}
}

func TestParseTrailingData(t *testing.T) {
	_, err := configfile.Parse([]byte(`{} {}`))
	if err == nil || !strings.Contains(err.Error(), "datos sobrantes") {
		t.Fatalf("error = %v; se esperaba error por datos sobrantes", err)
	}
}

func TestParseBadCIDR(t *testing.T) {
	_, err := configfile.Parse([]byte(`{"core":{"trusted_networks":["192.168.1.0/24","no-es-cidr"]}}`))
	if err == nil {
		t.Fatalf("se esperaba error por CIDR malo")
	}
	if !strings.Contains(err.Error(), "core.trusted_networks[1]") || !strings.Contains(err.Error(), "CIDR") {
		t.Fatalf("error = %v", err)
	}
}

func TestParseDuplicateListenPorts(t *testing.T) {
	_, err := configfile.Parse([]byte(`{
		"core": {
			"listen": ":8097",
			"legacy_listeners": [{"listen": "127.0.0.1:8097", "module": "lauds"}]
		}
	}`))
	if err == nil || !strings.Contains(err.Error(), "puerto 8097 repetido") ||
		!strings.Contains(err.Error(), "core.legacy_listeners[0].listen") {
		t.Fatalf("error = %v", err)
	}
}

func TestParseCoreValidation(t *testing.T) {
	cases := []struct {
		name    string
		body    string
		wantSub string
	}{
		{name: "listen vacío", body: `{"core":{"listen":""}}`, wantSub: "core.listen"},
		{name: "listen sin puerto", body: `{"core":{"listen":"localhost"}}`, wantSub: "core.listen"},
		{name: "data_dir relativa", body: `{"core":{"data_dir":"datos"}}`, wantSub: "core.data_dir"},
		{name: "tmp_dir relativa", body: `{"core":{"tmp_dir":"tmp"}}`, wantSub: "core.tmp_dir"},
		{name: "legacy sin módulo", body: `{"core":{"legacy_listeners":[{"listen":":32500"}]}}`, wantSub: "core.legacy_listeners[0].module"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := configfile.Parse([]byte(tc.body))
			if err == nil {
				t.Fatalf("se esperaba error")
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("error = %v; se esperaba que mencione %q", err, tc.wantSub)
			}
			if !strings.HasPrefix(err.Error(), "lauds.json: ") ||
				!strings.HasSuffix(err.Error(), "; corrígelo y vuelve a arrancar") {
				t.Fatalf("formato de error inesperado: %v", err)
			}
		})
	}
}

type sectionConfig struct {
	Threshold int    `json:"threshold"`
	Name      string `json:"name"`
}

func TestDecodeSection(t *testing.T) {
	dst := sectionConfig{Threshold: 10, Name: "por defecto"}
	raw := json.RawMessage(`{"threshold": 99}`)
	if err := configfile.DecodeSection("cine", raw, &dst); err != nil {
		t.Fatalf("DecodeSection: %v", err)
	}
	if dst.Threshold != 99 || dst.Name != "por defecto" {
		t.Fatalf("dst = %+v", dst)
	}

	for _, empty := range []json.RawMessage{nil, json.RawMessage(""), json.RawMessage("null")} {
		unchanged := sectionConfig{Threshold: 10, Name: "por defecto"}
		if err := configfile.DecodeSection("cine", empty, &unchanged); err != nil {
			t.Fatalf("DecodeSection(%q): %v", empty, err)
		}
		if unchanged != (sectionConfig{Threshold: 10, Name: "por defecto"}) {
			t.Fatalf("dst cambió con raw %q: %+v", empty, unchanged)
		}
	}
}

func TestDecodeSectionUnknownFieldPrefix(t *testing.T) {
	dst := sectionConfig{}
	err := configfile.DecodeSection("cine", json.RawMessage(`{"umbral": 3}`), &dst)
	if err == nil {
		t.Fatalf("se esperaba error por clave desconocida")
	}
	if !strings.HasPrefix(err.Error(), "lauds.json: modules.cine.") {
		t.Fatalf("error = %q; debe empezar por modules.cine.", err)
	}
	if !strings.Contains(err.Error(), "umbral") {
		t.Fatalf("error = %q; debe mencionar la clave", err)
	}
}

func TestDecodeSectionTrailingData(t *testing.T) {
	dst := sectionConfig{}
	err := configfile.DecodeSection("cine", json.RawMessage(`{"threshold": 1} {"threshold": 2}`), &dst)
	if err == nil || !strings.HasPrefix(err.Error(), "lauds.json: modules.cine") {
		t.Fatalf("error = %v; se esperaba prefijo modules.cine.", err)
	}
}
