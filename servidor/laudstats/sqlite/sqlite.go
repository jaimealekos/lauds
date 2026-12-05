// Ejecución de `sqlite3` en modo lectura y análisis de sus filas JSON.
//
// Este paquete es el único sitio de laudstats que ejecuta el programa
// `sqlite3`. Lo usan la lectura de la base de Plex y la de la base propia de
// starsmusic, así que no sabe de ninguna de las dos: solo lanza el programa y
// convierte su salida `-json` en filas.
//
// La salida se descodifica EN STREAMING, sin volcar el texto entero en un
// `[]byte`: la base de starsmusic vuelca 18 MB y no hay razón para tenerlos
// todos en memoria a la vez. Los números se leen con `json.Decoder.UseNumber`
// para poder distinguir «no está» de «vale cero» al consultar una fila.
package sqlite

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// PlazoPorDefecto es lo que se espera a sqlite3 antes de darlo por roto. No es
// fijo: NuevoConPlazo lo cambia (la lectura de la base de starsmusic, de 18 MB,
// necesita más).
const PlazoPorDefecto = 10 * time.Second

// limiteFloat es 2^63, el primer valor que ya no cabe en un int64.
const limiteFloat = 9223372036854775808.0

// Fila es una fila del JSON de sqlite3. Los números llegan como json.Number
// (json.Decoder.UseNumber), los textos como string y los nulos como nil.
type Fila map[string]any

// Proceso es un sqlite3 en marcha. La salida se lee en streaming: Filas la
// descodifica sin volcar el texto entero en un []byte.
type Proceso struct {
	Salida  io.ReadCloser // JSON de stdout
	Esperar func() error  // espera a que el proceso termine y devuelve su error
	Error   func() string // primera línea no vacía de stderr, sin espacios; ""
}

// Ejecutor lanza sqlite3. Se crea uno por base y se comparte entre gorrutinas.
type Ejecutor struct {
	ejecutable string
	plazo      time.Duration
	// ejecutar arranca el programa y devuelve su proceso; las pruebas lo
	// sustituyen.
	ejecutar func(ctx context.Context, ejecutable string, args ...string) (*Proceso, error)
}

// Nuevo crea un Ejecutor con PlazoPorDefecto. ejecutable vacío equivale a
// "sqlite3" (el del PATH).
func Nuevo(ejecutable string) *Ejecutor {
	return NuevoConPlazo(ejecutable, PlazoPorDefecto)
}

// NuevoConPlazo es Nuevo con el plazo dado. Lo usan las pruebas y la lectura
// de la base de starsmusic (18 MB), que pasa un plazo mayor; la inyección del
// plazo es pública a propósito.
func NuevoConPlazo(ejecutable string, plazo time.Duration) *Ejecutor {
	if ejecutable == "" {
		ejecutable = "sqlite3"
	}
	return &Ejecutor{
		ejecutable: ejecutable,
		plazo:      plazo,
		ejecutar:   ejecutarSqlite,
	}
}

// Filas ejecuta la consulta en base y devuelve las filas. Nunca devuelve nil
// con error nil: sin filas, una lista vacía. El JSON se descodifica mientras
// sqlite3 escribe, sin acumular la salida entera en memoria.
func (e *Ejecutor) Filas(ctx context.Context, base, sql string) ([]Fila, error) {
	hijo, cancelar := context.WithTimeout(ctx, e.plazo)
	defer cancelar()

	p, err := e.ejecutar(hijo, e.ejecutable, "-readonly", "-json", base, sql)
	if err != nil {
		if causa := e.errorDeContexto(ctx, hijo); causa != nil {
			return nil, causa
		}
		return nil, err
	}
	defer p.Salida.Close()

	filas := make([]Fila, 0)
	dec := json.NewDecoder(p.Salida)
	dec.UseNumber()
	errDec := dec.Decode(&filas)
	errEspera := p.Esperar()

	if errEspera != nil {
		if causa := e.errorDeContexto(ctx, hijo); causa != nil {
			return nil, causa
		}
		if texto := p.Error(); texto != "" {
			return nil, errors.New(texto)
		}
		return nil, errEspera
	}
	if errors.Is(errDec, io.EOF) {
		// sqlite3 no escribe nada cuando no hay filas: no es un fallo.
		return filas, nil
	}
	if errDec != nil {
		return nil, fmt.Errorf("salida de sqlite3 inesperada: %w", errDec)
	}
	return filas, nil
}

// errorDeContexto traduce la cancelación de quien llama y el plazo agotado;
// devuelve nil si el fallo no viene de ninguno de los dos.
func (e *Ejecutor) errorDeContexto(ctx, hijo context.Context) error {
	if errors.Is(ctx.Err(), context.Canceled) {
		// Se fue el cliente: no es un fallo de la base.
		return ctx.Err()
	}
	if errors.Is(hijo.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("sqlite3 no respondió en %v", e.plazo)
	}
	return nil
}

// Entero devuelve el valor de la clave como entero. false si falta, es null o
// no es un número exacto.
func Entero(f Fila, clave string) (int64, bool) {
	v, ok := f[clave]
	if !ok {
		return 0, false
	}
	switch n := v.(type) {
	case json.Number:
		if entero, err := strconv.ParseInt(n.String(), 10, 64); err == nil {
			return entero, true
		}
		real, err := strconv.ParseFloat(n.String(), 64)
		if err != nil {
			return 0, false
		}
		return enteroExacto(real)
	case float64:
		return enteroExacto(n)
	default:
		return 0, false
	}
}

// Texto devuelve el valor de la clave como texto. false si falta, es null o no
// es un texto.
func Texto(f Fila, clave string) (string, bool) {
	v, ok := f[clave]
	if !ok {
		return "", false
	}
	texto, ok := v.(string)
	return texto, ok
}

// Real devuelve el valor de la clave como número decimal. false si falta, es
// null o no es un número.
func Real(f Fila, clave string) (float64, bool) {
	v, ok := f[clave]
	if !ok {
		return 0, false
	}
	switch n := v.(type) {
	case json.Number:
		real, err := strconv.ParseFloat(n.String(), 64)
		return real, err == nil
	case float64:
		return n, true
	default:
		return 0, false
	}
}

// enteroExacto acepta un float64 solo si es un entero exacto que cabe en
// int64; el rango se comprueba con 2^63 porque math.MaxInt64 redondea hacia
// arriba al convertirlo a float64.
func enteroExacto(v float64) (int64, bool) {
	if math.Trunc(v) != v || v < -limiteFloat || v >= limiteFloat {
		return 0, false
	}
	return int64(v), true
}

// ejecutarSqlite arranca el programa y devuelve su proceso sin leer su salida:
// de la descodificación se encarga Filas, en streaming.
func ejecutarSqlite(ctx context.Context, ejecutable string, args ...string) (*Proceso, error) {
	cmd := exec.CommandContext(ctx, ejecutable, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	salida, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &Proceso{
		Salida:  salida,
		Esperar: cmd.Wait,
		Error:   func() string { return primeraLinea(stderr.Bytes()) },
	}, nil
}

// primeraLinea devuelve la primera línea no vacía de stderr, sin espacios
// alrededor; "" si no hay ninguna.
func primeraLinea(datos []byte) string {
	for _, linea := range strings.Split(string(datos), "\n") {
		if linea = strings.TrimSpace(linea); linea != "" {
			return linea
		}
	}
	return ""
}
