package logos

import "testing"

func TestCoincideNombreEjemplosDelContrato(t *testing.T) {
	variantesRNE := VariantesNombre("RNE - Radio Clásica")
	casos := []struct {
		url       string
		variantes []string
		quiero    int
	}{
		{"https://emisora.example/Cadena_Ser_logo.svg", []string{"Cadena SER"}, 9},
		{"https://emisora.example/Ana_Pastor_en_iRedes_2013.jpg", []string{"Cadena SER"}, 0},
		{
			"https://commons.wikimedia.org/wiki/Special:FilePath/Radio_Cl%C3%A1sica_2026.svg?width=512",
			variantesRNE,
			12,
		},
		{"https://commons.wikimedia.org/wiki/Special:FilePath/Logo_RNE.svg", variantesRNE, 0},
		{"https://commons.wikimedia.org/wiki/Special:FilePath/Internet_radio.svg", variantesRNE, 0},
	}
	for _, caso := range casos {
		if got := CoincideNombre(caso.url, caso.variantes); got != caso.quiero {
			t.Errorf("CoincideNombre(%q, %v) = %d, quería %d", caso.url, caso.variantes, got, caso.quiero)
		}
	}
}

func TestCoincideNombreNormalizaRuta(t *testing.T) {
	if got := CoincideNombre("https://x/LOS_40_CLASSIC_logo.png?v=3", []string{"Los 40 Classic"}); got != 12 {
		t.Errorf("CoincideNombre = %d, quería 12", got)
	}
	if got := CoincideNombre("https://x/", []string{"Cadena SER"}); got != 0 {
		t.Errorf("CoincideNombre sin fichero = %d, quería 0", got)
	}
}
