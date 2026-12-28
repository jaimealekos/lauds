package logos

import (
	"reflect"
	"testing"
)

func TestVariantesNombreEjemplosDelContrato(t *testing.T) {
	casos := []struct {
		nombre string
		quiero []string
	}{
		{
			"Cadena SER España",
			[]string{"Cadena SER España", "Cadena SER"},
		},
		{
			"Radio Nacional de España - Radio 5 Todo noticias",
			[]string{
				"Radio Nacional de España - Radio 5 Todo noticias",
				"Radio Nacional de España",
				"Radio 5 Todo noticias",
			},
		},
		{"Radio", []string{"Radio"}},
		{"", []string{}},
		{"   ", []string{}},
	}
	for _, caso := range casos {
		got := VariantesNombre(caso.nombre)
		if !reflect.DeepEqual(got, caso.quiero) {
			t.Errorf("VariantesNombre(%q) = %v, quería %v", caso.nombre, got, caso.quiero)
		}
	}
}

func TestVariantesNombreSeparadoresYGenericos(t *testing.T) {
	casos := []struct {
		nombre string
		quiero []string
	}{
		{"Radio Uno | 102.5", []string{"Radio Uno | 102.5", "Radio Uno"}},
		{"Radio Uno (España)", []string{"Radio Uno (España)", "Radio Uno"}},
		{"Radio Uno FM 102.5", []string{"Radio Uno FM 102.5", "Radio Uno"}},
		{"Radio Uno En vivo", []string{"Radio Uno En vivo", "Radio Uno"}},
		{"Radio Uno - España", []string{"Radio Uno - España", "Radio Uno"}},
	}
	for _, caso := range casos {
		got := VariantesNombre(caso.nombre)
		if !reflect.DeepEqual(got, caso.quiero) {
			t.Errorf("VariantesNombre(%q) = %v, quería %v", caso.nombre, got, caso.quiero)
		}
	}
}
