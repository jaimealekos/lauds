package medios

import (
	"encoding/json"
	"math"
	"testing"
)

// TestClaseDeVerdadero comprueba el tipo y la verdad de JavaScript de cada
// forma JSON.
func TestClaseDeVerdadero(t *testing.T) {
	casos := []struct {
		v      json.RawMessage
		clase  claseJSON
		verdad bool
	}{
		{nil, indefinido, false},
		{json.RawMessage("null"), nulo, false},
		{json.RawMessage("true"), booleano, true},
		{json.RawMessage("false"), booleano, false},
		{json.RawMessage("0"), numero, false},
		{json.RawMessage("-0"), numero, false},
		{json.RawMessage("0.0"), numero, false},
		{json.RawMessage("1e-400"), numero, false},
		{json.RawMessage("1"), numero, true},
		{json.RawMessage("-1"), numero, true},
		{json.RawMessage("0.5"), numero, true},
		{json.RawMessage("1e400"), numero, true},
		{json.RawMessage(`""`), texto, false},
		{json.RawMessage(`"0"`), texto, true},
		{json.RawMessage(`" "`), texto, true},
		{json.RawMessage("[]"), lista, true},
		{json.RawMessage("{}"), objeto, true},
		{json.RawMessage(`{"a":1}`), objeto, true},
		{json.RawMessage(" \t\r\n{\"a\":1}"), objeto, true},
	}
	for _, caso := range casos {
		if obtenido := claseDe(caso.v); obtenido != caso.clase {
			t.Errorf("claseDe(%q) = %v, se esperaba %v", caso.v, obtenido, caso.clase)
		}
		if obtenido := verdadero(caso.v); obtenido != caso.verdad {
			t.Errorf("verdadero(%q) = %v, se esperaba %v", caso.v, obtenido, caso.verdad)
		}
	}
}

// TestPrimerVerdadero comprueba a || b.
func TestPrimerVerdadero(t *testing.T) {
	if v := primerVerdadero(nil, json.RawMessage(`""`), json.RawMessage("0"), json.RawMessage(`"x"`), json.RawMessage("5")); string(v) != `"x"` {
		t.Errorf("primerVerdadero = %q, se esperaba %q", v, `"x"`)
	}
	if v := primerVerdadero(nil, json.RawMessage("null"), json.RawMessage("false")); v != nil {
		t.Errorf("primerVerdadero = %q, se esperaba nil", v)
	}
	if v := primerVerdadero(); v != nil {
		t.Errorf("primerVerdadero() = %q, se esperaba nil", v)
	}
}

// TestPropiedades comprueba la lectura de propiedades y sus TypeError.
func TestPropiedades(t *testing.T) {
	casos := []struct {
		v       json.RawMessage
		mensaje string
	}{
		{nil, "Cannot read properties of undefined (reading 'X')"},
		{json.RawMessage("null"), "Cannot read properties of null (reading 'X')"},
	}
	for _, caso := range casos {
		m, err := propiedades(caso.v, "X")
		if err == nil || err.Error() != caso.mensaje {
			t.Errorf("propiedades(%q, X) error = %v, se esperaba %q", caso.v, err, caso.mensaje)
		}
		if m != nil {
			t.Errorf("propiedades(%q, X) = %v, se esperaba nil", caso.v, m)
		}
	}
	for _, v := range []json.RawMessage{json.RawMessage("5"), json.RawMessage(`"a"`), json.RawMessage("true"), json.RawMessage("[1]")} {
		m, err := propiedades(v, "X")
		if err != nil || m != nil {
			t.Errorf("propiedades(%q, X) = (%v, %v), se esperaba (nil, nil)", v, m, err)
		}
	}
	m, err := propiedades(json.RawMessage(`{"X":1,"X":2,"x":3}`), "X")
	if err != nil {
		t.Fatalf("propiedades del objeto devolvió error: %v", err)
	}
	if string(m["X"]) != "2" || string(m["x"]) != "3" {
		t.Errorf("mapa = %q, se esperaba X=2 y x=3", m)
	}
}

// TestPrimero comprueba (v || [])[0] comparando bytes.
func TestPrimero(t *testing.T) {
	vacios := []json.RawMessage{nil, json.RawMessage("null"), json.RawMessage("false"), json.RawMessage("0"), json.RawMessage(`""`), json.RawMessage("[]"), json.RawMessage("5"), json.RawMessage("true")}
	for _, v := range vacios {
		obtenido, err := primero(v)
		if err != nil {
			t.Errorf("primero(%q) devolvió error: %v", v, err)
		}
		if obtenido != nil {
			t.Errorf("primero(%q) = %q, se esperaba nil", v, obtenido)
		}
	}
	casos := []struct {
		v        json.RawMessage
		esperado string
	}{
		{json.RawMessage("[7,8]"), "7"},
		{json.RawMessage("[null]"), "null"},
		{json.RawMessage(`{"0":{"a":1}}`), `{"a":1}`},
		{json.RawMessage(`{"1":2}`), ""},
		{json.RawMessage(`"abc"`), `"a"`},
		{json.RawMessage(`"\ud83d\ude00x"`), `"\ud83d"`},
		{json.RawMessage(`"\u00e9x"`), `"\u00e9"`},
		{json.RawMessage(`"\nx"`), `"\n"`},
		{json.RawMessage(`"\"x"`), `"\""`},
		{json.RawMessage(`"éx"`), `"é"`},
	}
	for _, caso := range casos {
		obtenido, err := primero(caso.v)
		if err != nil {
			t.Errorf("primero(%q) devolvió error: %v", caso.v, err)
			continue
		}
		if string(obtenido) != caso.esperado {
			t.Errorf("primero(%q) = %q, se esperaba %q", caso.v, obtenido, caso.esperado)
		}
	}
	// Una runa por encima de U+FFFF da su sustituto alto.
	emoji := json.RawMessage("\"" + "😀" + "x\"")
	if obtenido, _ := primero(emoji); string(obtenido) != `"\ud83d"` {
		t.Errorf("primero(emoji) = %q, se esperaba %q", obtenido, `"\ud83d"`)
	}
	// Un byte inválido ya llegó a Node como U+FFFD.
	invalido := json.RawMessage("\"" + string([]byte{0xFF}) + "a\"")
	if obtenido, _ := primero(invalido); string(obtenido) != `"\ufffd"` {
		t.Errorf("primero(byte inválido) = %q, se esperaba %q", obtenido, `"\ufffd"`)
	}
}

// TestElementos comprueba for…of y sus TypeError.
func TestElementos(t *testing.T) {
	sinElementos := []json.RawMessage{nil, json.RawMessage("null"), json.RawMessage("false"), json.RawMessage("0"), json.RawMessage(`""`), json.RawMessage(`"abc"`)}
	for _, v := range sinElementos {
		elementosLista, err := elementos(v)
		if err != nil || len(elementosLista) != 0 {
			t.Errorf("elementos(%q) = (%v, %v), se esperaban ninguno sin error", v, elementosLista, err)
		}
	}
	elementosLista, err := elementos(json.RawMessage(`[1, "a", null]`))
	if err != nil {
		t.Fatalf("elementos([1, \"a\", null]) devolvió error: %v", err)
	}
	if len(elementosLista) != 3 || string(elementosLista[0]) != "1" || string(elementosLista[1]) != `"a"` || string(elementosLista[2]) != "null" {
		t.Errorf("elementos = %q, se esperaban 1, \"a\" y null", elementosLista)
	}

	const cola = " is not iterable (cannot read property Symbol(Symbol.iterator))"
	errores := []struct {
		v       json.RawMessage
		mensaje string
	}{
		{json.RawMessage("5"), "number 5" + cola},
		{json.RawMessage("1.5"), "number 1.5" + cola},
		{json.RawMessage("-2"), "number -2" + cola},
		{json.RawMessage("1e21"), "number 1e+21" + cola},
		{json.RawMessage("1e400"), "number Infinity" + cola},
		{json.RawMessage("0.000001"), "number 0.000001" + cola},
		{json.RawMessage("1e-7"), "number 1e-7" + cola},
		{json.RawMessage("123456789012345678901"), "number 123456789012345680000" + cola},
		{json.RawMessage("true"), "boolean true" + cola},
		{json.RawMessage("{}"), "object" + cola},
	}
	for _, caso := range errores {
		_, err := elementos(caso.v)
		if err == nil || err.Error() != caso.mensaje {
			t.Errorf("elementos(%q) error = %v, se esperaba %q", caso.v, err, caso.mensaje)
		}
	}
}

// TestEnteroJS comprueba parseInt(s, 10) con resultado float64.
func TestEnteroJS(t *testing.T) {
	sinNumero := []string{"", "abc", "+", "-", "+-5", "\u00857"}
	for _, s := range sinNumero {
		f, ok := enteroJS(s)
		if ok || f != 0 {
			t.Errorf("enteroJS(%q) = (%v, %v), se esperaba (0, false)", s, f, ok)
		}
	}
	casos := []struct {
		s        string
		esperado float64
	}{
		{"12.9", 12},
		{" \t\n+7", 7},
		{"\u20287", 7},
		{"\u30008", 8},
		{"\uFEFF9", 9},
		{"0x10", 0},
		{"1e3", 1},
		{"1_000", 1},
		{"99999999999999999999", 1e20},
		{"-9007199254740993", -9007199254740992},
	}
	for _, caso := range casos {
		f, ok := enteroJS(caso.s)
		if !ok || f != caso.esperado {
			t.Errorf("enteroJS(%q) = (%v, %v), se esperaba (%v, true)", caso.s, f, ok, caso.esperado)
		}
	}
	f, ok := enteroJS("-0")
	if !ok || !math.Signbit(f) {
		t.Errorf("enteroJS(\"-0\") = (%v, %v), se esperaba -0", f, ok)
	}
	enorme := "1"
	for i := 0; i < 400; i++ {
		enorme += "0"
	}
	if f, ok := enteroJS(enorme); !ok || !math.IsInf(f, 1) {
		t.Errorf("enteroJS(1 seguido de 400 ceros) = (%v, %v), se esperaba +Inf", f, ok)
	}
}

// TestNumeroJS comprueba String(f).
func TestNumeroJS(t *testing.T) {
	casos := []struct {
		f        float64
		esperado string
	}{
		{0, "0"},
		{math.Copysign(0, -1), "0"},
		{160, "160"},
		{-5, "-5"},
		{1.5, "1.5"},
		{1e20, "100000000000000000000"},
		{1e21, "1e+21"},
		{-1e21, "-1e+21"},
		{0.000001, "0.000001"},
		{1e-7, "1e-7"},
		{-9007199254740992, "-9007199254740992"},
		{math.Inf(1), "Infinity"},
		{math.Inf(-1), "-Infinity"},
	}
	for _, caso := range casos {
		if obtenido := numeroJS(caso.f); obtenido != caso.esperado {
			t.Errorf("numeroJS(%v) = %q, se esperaba %q", caso.f, obtenido, caso.esperado)
		}
	}
}
