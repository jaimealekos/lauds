package transcripciones_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"lauds/modules/lauds/servidor/podcasts/transcripciones"
)

// TestLeerJSON cubre el JSON de Podcasting 2.0, la unión de segmentos del mismo
// hablante con menos de un segundo de hueco, el cambio de hablante y las
// etiquetas del texto.
func TestLeerJSON(t *testing.T) {
	const documento = `{"version":"1.0.0","segments":[
		{"startTime":0,"endTime":1,"body":"Hola","speaker":"Ana"},
		{"startTime":1.2,"endTime":2,"body":"qué tal","speaker":"Ana"},
		{"startTime":5,"endTime":6,"body":"Adiós","speaker":"Luis"},
		{"startTime":6.2,"endTime":7,"body":"<b>Fin</b>"}
	]}`
	obtenidos, err := transcripciones.Leer(strings.NewReader(documento), "application/json")
	if err != nil {
		t.Fatalf("Leer devolvió error: %v", err)
	}
	esperados := []transcripciones.Segmento{
		{T: 0, Fin: 2, Texto: "Hola qué tal", Quien: "Ana"},
		{T: 5, Fin: 6, Texto: "Adiós", Quien: "Luis"},
		{T: 6.2, Fin: 7, Texto: "Fin"},
	}
	if !reflect.DeepEqual(obtenidos, esperados) {
		t.Errorf("segmentos = %+v, se esperaban %+v", obtenidos, esperados)
	}
}

// TestLeerJSONHuecoGrande cubre que un hueco de un segundo o más no une.
func TestLeerJSONHuecoGrande(t *testing.T) {
	const documento = `{"segments":[
		{"startTime":0,"endTime":1,"body":"Uno","speaker":"Ana"},
		{"startTime":2,"endTime":3,"body":"Dos","speaker":"Ana"}
	]}`
	obtenidos, err := transcripciones.Leer(strings.NewReader(documento), "application/json")
	if err != nil {
		t.Fatalf("Leer devolvió error: %v", err)
	}
	if len(obtenidos) != 2 {
		t.Fatalf("segmentos = %+v, se esperaban 2 (hueco de 1 s)", obtenidos)
	}
}

// TestLeerJSONVacio cubre un JSON sin segmentos.
func TestLeerJSONVacio(t *testing.T) {
	obtenidos, err := transcripciones.Leer(strings.NewReader(`{"segments":[]}`), "application/json")
	if err != nil {
		t.Fatalf("Leer devolvió error: %v", err)
	}
	if len(obtenidos) != 0 {
		t.Errorf("segmentos = %+v, se esperaba vacío", obtenidos)
	}
}

// TestLeerJSONRoto cubre un JSON inválido.
func TestLeerJSONRoto(t *testing.T) {
	if _, err := transcripciones.Leer(strings.NewReader("no es json"), "application/json"); err == nil {
		t.Fatal("se esperaba error")
	}
}

// TestLeerVTT cubre WebVTT con cabecera, un NOTE y voces `<v Nombre>`.
func TestLeerVTT(t *testing.T) {
	const documento = `WEBVTT

NOTE esto es una nota

00:00:00.000 --> 00:00:02.000
<v Ana>Hola a todos</v>

00:00:03.500 --> 00:00:04.000
<v Luis>Buenas</v>
`
	obtenidos, err := transcripciones.Leer(strings.NewReader(documento), "text/vtt")
	if err != nil {
		t.Fatalf("Leer devolvió error: %v", err)
	}
	esperados := []transcripciones.Segmento{
		{T: 0, Fin: 2, Texto: "Hola a todos", Quien: "Ana"},
		{T: 3.5, Fin: 4, Texto: "Buenas", Quien: "Luis"},
	}
	if !reflect.DeepEqual(obtenidos, esperados) {
		t.Errorf("segmentos = %+v, se esperaban %+v", obtenidos, esperados)
	}
}

// TestLeerVTTConAjustes cubre el fin con ajustes detrás (position, align…).
func TestLeerVTTConAjustes(t *testing.T) {
	const documento = `WEBVTT

00:00:01.000 --> 00:00:02.500 align:start position:10%
Texto
`
	obtenidos, err := transcripciones.Leer(strings.NewReader(documento), "text/vtt")
	if err != nil {
		t.Fatalf("Leer devolvió error: %v", err)
	}
	if len(obtenidos) != 1 || obtenidos[0].T != 1 || obtenidos[0].Fin != 2.5 {
		t.Errorf("segmentos = %+v", obtenidos)
	}
}

// TestLeerSRT cubre subtítulos SRT con comas, numeración y varias líneas.
func TestLeerSRT(t *testing.T) {
	const documento = "1\r\n00:00:00,000 --> 00:00:02,500\r\nPrimera línea\r\ny segunda\r\n\r\n" +
		"2\r\n00:00:04,000 --> 00:00:05,000\r\nOtra\r\n"
	obtenidos, err := transcripciones.Leer(strings.NewReader(documento), "application/x-subrip")
	if err != nil {
		t.Fatalf("Leer devolvió error: %v", err)
	}
	esperados := []transcripciones.Segmento{
		{T: 0, Fin: 2.5, Texto: "Primera línea y segunda"},
		{T: 4, Fin: 5, Texto: "Otra"},
	}
	if !reflect.DeepEqual(obtenidos, esperados) {
		t.Errorf("segmentos = %+v, se esperaban %+v", obtenidos, esperados)
	}
}

// TestTipoDesconocido cubre que un MIME que no sabemos leer devuelve ErrTipo.
func TestTipoDesconocido(t *testing.T) {
	for _, tipo := range []string{"application/pdf", "text/plain", ""} {
		_, err := transcripciones.Leer(strings.NewReader("x"), tipo)
		if !errors.Is(err, transcripciones.ErrTipo) {
			t.Errorf("tipo %q: err = %v, se esperaba ErrTipo", tipo, err)
		}
	}
}

// TestTipoConParametros cubre que un MIME con parámetros se reconoce igual.
func TestTipoConParametros(t *testing.T) {
	_, err := transcripciones.Leer(strings.NewReader(`{"segments":[]}`), "application/json; charset=utf-8")
	if err != nil {
		t.Fatalf("Leer devolvió error: %v", err)
	}
}

// TestTopeJSON cubre que una transcripción JSON que pasa de 5 MB da error.
func TestTopeJSON(t *testing.T) {
	_, err := transcripciones.Leer(strings.NewReader(strings.Repeat("a", 5<<20+1)), "application/json")
	if err == nil || !strings.Contains(err.Error(), "pasa de 5 MB") {
		t.Fatalf("err = %v, se esperaba el error del tope de 5 MB", err)
	}
}

// TestCueConTiempoRoto cubre que un renglón de tiempo inválido no crea segmento.
func TestCueConTiempoRoto(t *testing.T) {
	const documento = `WEBVTT

00:00:malo --> 00:00:02.000
No debe salir
`
	obtenidos, err := transcripciones.Leer(strings.NewReader(documento), "text/vtt")
	if err != nil {
		t.Fatalf("Leer devolvió error: %v", err)
	}
	if len(obtenidos) != 0 {
		t.Errorf("segmentos = %+v, se esperaba vacío", obtenidos)
	}
}
