package main

import (
	"encoding/json"
	"slices"
	"testing"

	"lauds/core/configfile"
)

func TestOptionalModulesNeedTheirSection(t *testing.T) {
	cases := []struct {
		name     string
		sections []string
		want     []string
	}{
		{"sin secciones no entra ninguno", nil, nil},
		{"descargas con su sección", []string{"vespers"}, []string{"vespers"}},
		{"música con su sección", []string{"lauds"}, []string{"lauds"}},
		{"los dos", []string{"lauds", "vespers"}, []string{"vespers", "lauds"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			file := &configfile.File{Modules: map[string]json.RawMessage{}}
			for _, id := range tc.sections {
				file.Modules[id] = json.RawMessage("{}")
			}
			var got []string
			for _, mod := range optionalModules(file) {
				got = append(got, mod.Info().ID)
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("módulos = %v; se esperaba %v", got, tc.want)
			}
		})
	}
}
