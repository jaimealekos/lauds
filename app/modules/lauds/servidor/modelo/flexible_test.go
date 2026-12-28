package modelo

import (
	"encoding/json"
	"math"
	"testing"
)

// campoNumero es el envoltorio con el que el contrato prueba Numero como campo
// de un struct, no suelto.
type campoNumero struct {
	X Numero `json:"x"`
}

func TestNumero(t *testing.T) {
	casos := []struct {
		entrada  string
		valor    float64
		entero   int64
		presente bool
	}{
		{`{"x":5}`, 5, 5, true},
		{`{"x":"5"}`, 5, 5, true},
		{`{"x":" 12 "}`, 12, 12, true},
		{`{"x":"1e3"}`, 1000, 1000, true},
		{`{"x":".5"}`, 0.5, 0, true},
		{`{"x":"5."}`, 5, 5, true},
		{`{"x":"-7.9"}`, -7.9, -7, true},
		{`{"x":true}`, 1, 1, true},

		{`{"x":"12abc"}`, 0, 0, true},
		{`{"x":""}`, 0, 0, true},
		{`{"x":"0x1A"}`, 0, 0, true},
		{`{"x":"Infinity"}`, 0, 0, true},
		{`{"x":"1e400"}`, 0, 0, true},
		{`{"x":"-0"}`, 0, 0, true},
		{`{"x":-0}`, 0, 0, true},
		{`{"x":1e400}`, 0, 0, true},
		{`{"x":1e-400}`, 0, 0, true},
		{`{"x":false}`, 0, 0, true},
		{`{"x":{}}`, 0, 0, true},
		{`{"x":[5]}`, 0, 0, true},

		{`{"x":1e19}`, 1e19, math.MaxInt64, true},
		{`{"x":-1e19}`, -1e19, math.MinInt64, true},
		{`{"x":9223372036854775807}`, float64(math.MaxInt64), math.MaxInt64, true},

		{`{"x":null}`, 0, 0, false},
		{`{}`, 0, 0, false},
		{`{"x":5,"x":null}`, 0, 0, false},
		{`{"x":null,"x":"7"}`, 7, 7, true},
	}
	for _, caso := range casos {
		var c campoNumero
		if err := json.Unmarshal([]byte(caso.entrada), &c); err != nil {
			t.Errorf("json.Unmarshal(%s) devolvió error: %v", caso.entrada, err)
			continue
		}
		valor := c.X.Valor()
		if valor != caso.valor {
			t.Errorf("%s: Valor() = %v, se esperaba %v", caso.entrada, valor, caso.valor)
		}
		if valor == 0 && math.Signbit(valor) {
			t.Errorf("%s: Valor() = -0", caso.entrada)
		}
		if obtenido := c.X.Entero(); obtenido != caso.entero {
			t.Errorf("%s: Entero() = %d, se esperaba %d", caso.entrada, obtenido, caso.entero)
		}
		if obtenido := c.X.Presente(); obtenido != caso.presente {
			t.Errorf("%s: Presente() = %v, se esperaba %v", caso.entrada, obtenido, caso.presente)
		}
	}
}

func TestNumeroDeTexto(t *testing.T) {
	casos := []struct {
		texto    string
		esperado float64
	}{
		{"\u00A012\uFEFF", 12},
		{"1e3", 1000},
		{".5", 0.5},
		{"5.", 5},
		{"+5", 5},
		{"-7.9", -7.9},

		{"0x1A", 0},
		{"0b1", 0},
		{"0o7", 0},
		{"Infinity", 0},
		{"1e400", 0},
		{"1e-400", 0},
		{"1_000", 0},
		{"- 5", 0},
		{"12abc", 0},
		{"", 0},
		{"   ", 0},
		{"-0", 0},
	}
	for _, caso := range casos {
		obtenido := NumeroDeTexto(caso.texto)
		if obtenido != caso.esperado {
			t.Errorf("NumeroDeTexto(%q) = %v, se esperaba %v", caso.texto, obtenido, caso.esperado)
		}
		if obtenido == 0 && math.Signbit(obtenido) {
			t.Errorf("NumeroDeTexto(%q) = -0", caso.texto)
		}
	}
}

type campoTexto struct {
	T Texto `json:"t"`
}

func TestTexto(t *testing.T) {
	casos := []struct {
		entrada  string
		esperado string
	}{
		{`{"t":"a"}`, "a"},
		{`{"t":5}`, ""},
		{`{"t":true}`, ""},
		{`{"t":null}`, ""},
		{`{"t":{}}`, ""},
		{`{"t":[]}`, ""},
		{`{}`, ""},
		{`{"t":"a","t":1}`, ""},
	}
	for _, caso := range casos {
		var c campoTexto
		if err := json.Unmarshal([]byte(caso.entrada), &c); err != nil {
			t.Errorf("json.Unmarshal(%s) devolvió error: %v", caso.entrada, err)
			continue
		}
		if string(c.T) != caso.esperado {
			t.Errorf("%s: Texto = %q, se esperaba %q", caso.entrada, c.T, caso.esperado)
		}
	}
}

type campoLogico struct {
	L Logico `json:"l"`
}

func TestLogico(t *testing.T) {
	casos := []struct {
		entrada  string
		esperado bool
	}{
		{`{"l":true}`, true},
		{`{"l":"0"}`, true},
		{`{"l":1}`, true},
		{`{"l":0.1}`, true},
		{`{"l":1e400}`, true},
		{`{"l":{}}`, true},
		{`{"l":[]}`, true},

		{`{"l":false}`, false},
		{`{"l":null}`, false},
		{`{"l":""}`, false},
		{`{"l":0}`, false},
		{`{"l":-0.0}`, false},
		{`{}`, false},
	}
	for _, caso := range casos {
		var c campoLogico
		if err := json.Unmarshal([]byte(caso.entrada), &c); err != nil {
			t.Errorf("json.Unmarshal(%s) devolvió error: %v", caso.entrada, err)
			continue
		}
		if bool(c.L) != caso.esperado {
			t.Errorf("%s: Logico = %v, se esperaba %v", caso.entrada, c.L, caso.esperado)
		}
	}
}
