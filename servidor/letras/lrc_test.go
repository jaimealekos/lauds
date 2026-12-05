package letras

import (
	"encoding/hex"
	"encoding/json"
	"math"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// vectores es el contenido de ../testdata/letras.json, generado de server/ por
// herramientas/vectores.js; no se edita a mano. Las salidas se guardan en crudo
// para compararlas tras un viaje por JSON, que es lo normativo.
type vectores struct {
	ParsearLrc     []vectorParsearLrc     `json:"parsearLrc"`
	ParsearPlano   []vectorParsearPlano   `json:"parsearPlano"`
	EsInstrumental []vectorEsInstrumental `json:"esInstrumental"`
	RespuestaDe    []vectorRespuestaDe    `json:"respuestaDe"`
	LetraDePlex    []vectorLetraDePlex    `json:"letraDePlex"`
	LetraDeFuera   []vectorLetraDeFuera   `json:"letraDeFuera"`
}

type vectorParsearLrc struct {
	Texto  string          `json:"texto"`
	Salida json.RawMessage `json:"salida"`
}

type vectorParsearPlano struct {
	Texto  string          `json:"texto"`
	Salida json.RawMessage `json:"salida"`
}

type vectorEsInstrumental struct {
	Texto  string `json:"texto"`
	Salida bool   `json:"salida"`
}

type vectorRespuestaDe struct {
	Texto        string          `json:"texto"`
	Sincronizada bool            `json:"sincronizada"`
	Fuente       string          `json:"fuente"`
	Salida       json.RawMessage `json:"salida"`
}

// respuestaVector es una respuesta de un Plex de pruebas: ok falso es un 404.
type respuestaVector struct {
	Ok     bool   `json:"ok"`
	Cuerpo string `json:"cuerpo"`
}

type vectorLetraDePlex struct {
	Streams    json.RawMessage            `json:"streams"`
	Respuestas map[string]respuestaVector `json:"respuestas"`
	Pedidas    []string                   `json:"pedidas"`
	Salida     json.RawMessage            `json:"salida"`
}

// respuestaFueraVector es una respuesta de un LRCLIB de pruebas: falla es un
// corte de conexión y ok falso un 404.
type respuestaFueraVector struct {
	Ok     bool   `json:"ok"`
	Cuerpo string `json:"cuerpo"`
	Falla  bool   `json:"falla"`
}

type peticionVector struct {
	URL       string            `json:"url"`
	Consulta  map[string]string `json:"consulta"`
	UserAgent string            `json:"userAgent"`
}

type vectorLetraDeFuera struct {
	Artista   string               `json:"artista"`
	Tema      string               `json:"tema"`
	Album     string               `json:"album"`
	Segundos  float64              `json:"segundos"`
	Respuesta respuestaFueraVector `json:"respuesta"`
	Peticion  *peticionVector      `json:"peticion"`
	Salida    json.RawMessage      `json:"salida"`
}

// leerVectores lee ../testdata/letras.json y falla la prueba si no puede.
func leerVectores(t *testing.T) vectores {
	t.Helper()
	datos, err := os.ReadFile("../testdata/letras.json")
	if err != nil {
		t.Fatalf("no se pudo leer ../testdata/letras.json: %v", err)
	}
	var v vectores
	if err := json.Unmarshal(datos, &v); err != nil {
		t.Fatalf("no se pudo analizar ../testdata/letras.json: %v", err)
	}
	return v
}

// igualQueElVector compara el resultado Go con la salida del vector: los dos
// viajan por JSON y se descodifican a any, como manda el contrato.
func igualQueElVector(t *testing.T, resultado any, esperado json.RawMessage) {
	t.Helper()
	obtenido, err := json.Marshal(resultado)
	if err != nil {
		t.Fatalf("no se pudo codificar el resultado: %v", err)
	}
	var a, b any
	if err := json.Unmarshal(obtenido, &a); err != nil {
		t.Fatalf("el resultado no es JSON: %v", err)
	}
	if err := json.Unmarshal(esperado, &b); err != nil {
		t.Fatalf("el vector no es JSON: %v", err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("resultado = %s; se esperaba %s", obtenido, esperado)
	}
}

// daLosBytes comprueba que json.Marshal(v) es exactamente ese texto.
func daLosBytes(t *testing.T, v any, esperado string) {
	t.Helper()
	datos, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("no se pudo codificar: %v", err)
	}
	if string(datos) != esperado {
		t.Fatalf("bytes = %s; se esperaban %s", datos, esperado)
	}
}

func TestParsearLrcVectores(t *testing.T) {
	for i, v := range leerVectores(t).ParsearLrc {
		t.Run("caso "+strconv.Itoa(i), func(t *testing.T) {
			igualQueElVector(t, parsearLrc(v.Texto), v.Salida)
		})
	}
}

func TestParsearPlanoVectores(t *testing.T) {
	for i, v := range leerVectores(t).ParsearPlano {
		t.Run("caso "+strconv.Itoa(i), func(t *testing.T) {
			igualQueElVector(t, parsearPlano(v.Texto), v.Salida)
		})
	}
}

func TestEsInstrumentalVectores(t *testing.T) {
	for i, v := range leerVectores(t).EsInstrumental {
		t.Run("caso "+strconv.Itoa(i), func(t *testing.T) {
			if got := esInstrumental(v.Texto); got != v.Salida {
				t.Fatalf("esInstrumental(%q) = %v; se esperaba %v", v.Texto, got, v.Salida)
			}
		})
	}
}

func TestRespuestaDeVectores(t *testing.T) {
	for i, v := range leerVectores(t).RespuestaDe {
		t.Run("caso "+strconv.Itoa(i), func(t *testing.T) {
			igualQueElVector(t, respuestaDe(v.Texto, v.Sincronizada, v.Fuente), v.Salida)
		})
	}
}

func TestParsearLrcBytes(t *testing.T) {
	nueves := strings.Repeat("9", 400)
	casos := []struct {
		nombre   string
		texto    string
		esperado string
	}{
		{"desfase", "[OFFSET:+1000]\n[00:01]x", `[{"t":2,"x":"x"}]`},
		{"ese larga no es ese", "[off\u017Fet:+1000]\n[00:01]x", `[{"t":1,"x":"x"}]`},
		{"desfase negativo", "[offset:-1]\n[00:00]x", `[{"t":0,"x":"x"}]`},
		{"desfase y marca en la misma linea", "[offset:+250][00:01]x\n[00:02]y", `[{"t":2.25,"x":"y"}]`},
		{"bom delante del desfase", "\uFEFF[offset:+1000]\n[00:01]x", `[{"t":2,"x":"x"}]`},
		{"espacios y mayusculas", "  [Offset: +250 ] resto\n[00:01]x", `[{"t":1.25,"x":"x"}]`},
		{"signo separado del numero", "[offset:+ 250]\n[00:01]x", `[{"t":1,"x":"x"}]`},
		{"desfase enorme", "[offset:+12345678901234567890]\n[00:01]x", `[{"t":12345678901234568,"x":"x"}]`},
		{"desfase infinito", "[00:02]a\n[offset:+" + nueves + "]\n[00:01]x", `[{"t":2,"x":"a"},{"t":null,"x":"x"}]`},
		{"desfase menos infinito", "[offset:-" + nueves + "]\n[00:01]x", `[{"t":0,"x":"x"}]`},
		{"crs sueltos", "[00:01]a\r\r\n[00:02]b", `[{"t":1,"x":"a"},{"t":2,"x":"b"}]`},
		{"redondeo de la fraccion", "[00:01.125]x\n[00:02.675]y", `[{"t":1.13,"x":"x"},{"t":2.67,"x":"y"}]`},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			daLosBytes(t, parsearLrc(caso.texto), caso.esperado)
		})
	}
}

func TestEsInstrumentalYParsearPlanoCasos(t *testing.T) {
	falsos := []string{"\u0130nstrumental", "\u017Fin letra", "instrumental\u200B"}
	for _, texto := range falsos {
		if esInstrumental(texto) {
			t.Errorf("esInstrumental(%q) = true; se esperaba false", texto)
		}
	}
	verdaderos := []string{"INSTRUMENTAL", "[00:01] no\u2003lyrics ", "\uFEFFinstrumental", "[a]\n[b]"}
	for _, texto := range verdaderos {
		if !esInstrumental(texto) {
			t.Errorf("esInstrumental(%q) = false; se esperaba true", texto)
		}
	}

	daLosBytes(t, parsearPlano("a\r\r\nb"), `[{"x":"a"},{"x":"b"}]`)
	daLosBytes(t, parsearPlano("\u2028a\u2029"), `[{"x":"a"}]`)
	daLosBytes(t, parsearPlano("\n \n"), `[]`)
	daLosBytes(t, parsearPlano("a\n\u200B"), "[{\"x\":\"a\"},{\"x\":\"\u200B\"}]")
}

func TestTextoUTF8YPartirLineas(t *testing.T) {
	casos := []struct {
		hex      string
		esperado string
	}{
		{"EFBBBFEFBBBFEFBBBF61", "\uFEFFa"},
		{"EFBBBF61", "a"},
		{"61FF62", "a\uFFFDb"},
		{"61E28262", "a\uFFFDb"},
		{"61F0808062", "a\uFFFD\uFFFD\uFFFDb"},
		{"EDA080", "\uFFFD\uFFFD\uFFFD"},
		{"F4908080", "\uFFFD\uFFFD\uFFFD\uFFFD"},
		{"C080", "\uFFFD\uFFFD"},
		{"61E0A0", "a\uFFFD"},
		{"F09F98", "\uFFFD"},
		{"F09F9880", "\U0001F600"},
		{"61EFBFBD62", "a\uFFFDb"},
	}
	for _, caso := range casos {
		datos, err := hex.DecodeString(caso.hex)
		if err != nil {
			t.Fatalf("hexadecimal inválido %q: %v", caso.hex, err)
		}
		if got := textoUTF8(datos); got != caso.esperado {
			t.Errorf("textoUTF8(%s) = %q; se esperaba %q", caso.hex, got, caso.esperado)
		}
	}

	lineas := []struct {
		texto string
		got   []string
	}{
		{"a\r\nb\rc\n", []string{"a", "b\rc", ""}},
		{"a\r", []string{"a\r"}},
		{"\r\n", []string{"", ""}},
	}
	for _, caso := range lineas {
		if got := partirLineas(caso.texto); !reflect.DeepEqual(got, caso.got) {
			t.Errorf("partirLineas(%q) = %q; se esperaba %q", caso.texto, got, caso.got)
		}
	}
}

func TestJSONDeLosTipos(t *testing.T) {
	daLosBytes(t, instante(12.34), `12.34`)
	daLosBytes(t, instante(1e21), `1e+21`)
	daLosBytes(t, instante(math.Inf(1)), `null`)
	daLosBytes(t, lineaLetra{X: "a"}, `{"x":"a"}`)
	cero := instante(0)
	daLosBytes(t, lineaLetra{T: &cero, X: "a"}, `{"t":0,"x":"a"}`)
	daLosBytes(t, conLetra{Hay: true, Fuente: "plex", Lineas: []lineaLetra{{X: "a"}}},
		`{"hay":true,"sincronizada":false,"fuente":"plex","lineas":[{"x":"a"}]}`)
	daLosBytes(t, sinLetra{BuscadoFuera: true}, `{"hay":false,"buscadoFuera":true}`)
}
