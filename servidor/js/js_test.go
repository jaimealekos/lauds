package js

import (
	"math"
	"regexp"
	"testing"
)

// runasEspacio son las 25 runas de \s en JavaScript, tal cual las lista el
// contrato.
func runasEspacio() []rune {
	runas := []rune{'\t', '\n', '\v', '\f', '\r', ' ', '\u00A0', '\u1680'}
	for r := rune('\u2000'); r <= '\u200A'; r++ {
		runas = append(runas, r)
	}
	return append(runas, '\u2028', '\u2029', '\u202F', '\u205F', '\u3000', '\uFEFF')
}

func TestEsEspacio(t *testing.T) {
	for _, r := range runasEspacio() {
		if !EsEspacio(r) {
			t.Errorf("EsEspacio(%U) = false, se esperaba true", r)
		}
	}
	for _, r := range []rune{'\u0085', '\u200B', '\u180E', 'a'} {
		if EsEspacio(r) {
			t.Errorf("EsEspacio(%U) = true, se esperaba false", r)
		}
	}
}

func TestClaseEspacio(t *testing.T) {
	re := regexp.MustCompile("^" + ClaseEspacio + "$")
	for r := rune(0); r <= 0xFFFF; r++ {
		if r >= 0xD800 && r <= 0xDFFF {
			continue
		}
		casa := re.MatchString(string(r))
		if casa != EsEspacio(r) {
			t.Errorf("%U: ClaseEspacio casa = %v, EsEspacio = %v", r, casa, EsEspacio(r))
		}
	}
}

func TestRecortar(t *testing.T) {
	if obtenido := Recortar("\uFEFF\u00A0 hola \u3000\n"); obtenido != "hola" {
		t.Errorf("Recortar = %q, se esperaba %q", obtenido, "hola")
	}
}

func TestEntero(t *testing.T) {
	casos := []struct {
		texto    string
		esperado int64
		valido   bool
	}{
		{"12", 12, true},
		{"  -7px", -7, true},
		{"+3", 3, true},
		{"abc", 0, false},
		{"", 0, false},
		{"-", 0, false},
		{"0x1A", 0, true},
		{"1e3", 1, true},
		{"\u00A012", 12, true},
		{"12.9", 12, true},
		{"\u200B5", 0, false},
		{"\u00855", 0, false},
	}
	for _, caso := range casos {
		obtenido, valido := Entero(caso.texto)
		if obtenido != caso.esperado || valido != caso.valido {
			t.Errorf("Entero(%q) = (%d, %v), se esperaba (%d, %v)",
				caso.texto, obtenido, valido, caso.esperado, caso.valido)
		}
	}
}

func TestEnteroSatura(t *testing.T) {
	if obtenido, valido := Entero("999999999999999999999"); obtenido != math.MaxInt64 || !valido {
		t.Errorf("Entero desbordado = (%d, %v), se esperaba (%d, true)", obtenido, valido, int64(math.MaxInt64))
	}
	if obtenido, valido := Entero("-999999999999999999999"); obtenido != math.MinInt64 || !valido {
		t.Errorf("Entero desbordado negativo = (%d, %v), se esperaba (%d, true)", obtenido, valido, int64(math.MinInt64))
	}
}

func TestCodificarComponente(t *testing.T) {
	entrada := "a b/ñ?&=+#%é~*()!'-_."
	esperado := "a%20b%2F%C3%B1%3F%26%3D%2B%23%25%C3%A9~*()!'-_."
	if obtenido := CodificarComponente(entrada); obtenido != esperado {
		t.Errorf("CodificarComponente = %q, se esperaba %q", obtenido, esperado)
	}
}

func TestFijarDecimales(t *testing.T) {
	casos := []struct {
		valor     float64
		decimales int
		esperado  string
	}{
		{1.005, 2, "1.00"},
		{0.125, 2, "0.13"},
		{2.5, 0, "3"},
		{-0.5, 0, "-1"},
		{-1.5, 0, "-2"},
		{math.Copysign(0, -1), 2, "0.00"},
		{65.555, 2, "65.56"},
		{12.3456, 2, "12.35"},
		{0.000001, 2, "0.00"},
		{1e21, 2, "1e+21"},
		{math.NaN(), 2, "NaN"},
		{1.45, 1, "1.4"},
		{8.345, 2, "8.35"},
		{-1e21, 2, "-1e+21"},
		{1e21, 0, "1e+21"},
		{math.Inf(1), 2, "Infinity"},
		{math.Inf(-1), 0, "-Infinity"},
		{-0.0001, 2, "-0.00"},
		{2.5, 0, "3"},
		{-2.5, 0, "-3"},
	}
	for _, caso := range casos {
		if obtenido := FijarDecimales(caso.valor, caso.decimales); obtenido != caso.esperado {
			t.Errorf("FijarDecimales(%v, %d) = %q, se esperaba %q",
				caso.valor, caso.decimales, obtenido, caso.esperado)
		}
	}
}

func TestRedondear(t *testing.T) {
	casos := []struct {
		valor    float64
		esperado float64
	}{
		{2.5, 3},
		{-2.5, -2},
		{0.49999999999999994, 0},
		{1.4999, 1},
	}
	for _, caso := range casos {
		if obtenido := Redondear(caso.valor); obtenido != caso.esperado {
			t.Errorf("Redondear(%v) = %v, se esperaba %v", caso.valor, obtenido, caso.esperado)
		}
	}
	if obtenido := Redondear(-0.5); obtenido != 0 || math.Signbit(obtenido) {
		t.Errorf("Redondear(-0.5) = %v (signbit %v), se esperaba +0", obtenido, math.Signbit(obtenido))
	}
	if obtenido := Redondear(math.NaN()); !math.IsNaN(obtenido) {
		t.Errorf("Redondear(NaN) = %v, se esperaba NaN", obtenido)
	}
	if obtenido := Redondear(math.Inf(1)); !math.IsInf(obtenido, 1) {
		t.Errorf("Redondear(+Inf) = %v, se esperaba +Inf", obtenido)
	}
}
