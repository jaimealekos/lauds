// Ejecución de `sqlite3` en modo solo lectura y entrega de sus filas JSON en
// streaming.
//
// El paquete no sabe qué bases consulta: solo lanza el programa `sqlite3` y
// descodifica su salida `-json` fila a fila, sin cargarla entera en memoria.
// Los números se leen con `json.Decoder.UseNumber` para distinguir un valor
// ausente o nulo de un cero.
package sqlitecli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// DefaultTimeout es el plazo por consulta si no se da otro.
const DefaultTimeout = 10 * time.Minute

// ErrNotFound indica que no se encontró el ejecutable de sqlite3.
var ErrNotFound = errors.New("no se encuentra el programa sqlite3")

// floatLimit es 2^63, el primer valor que ya no cabe en un int64.
const floatLimit = 9223372036854775808.0

// Row es una fila de la salida -json de sqlite3: números como json.Number
// (Decoder.UseNumber), textos como string, NULL como nil.
type Row map[string]any

// Runner lanza sqlite3 con un ejecutable y un plazo determinados.
type Runner struct {
	executable string
	timeout    time.Duration
}

// New crea un Runner con DefaultTimeout. Un ejecutable vacío equivale a
// "sqlite3" (el del PATH).
func New(executable string) *Runner {
	return NewWithTimeout(executable, DefaultTimeout)
}

// NewWithTimeout es New con el plazo dado. Un plazo menor o igual que cero
// equivale a DefaultTimeout.
func NewWithTimeout(executable string, timeout time.Duration) *Runner {
	if executable == "" {
		executable = "sqlite3"
	}
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	return &Runner{
		executable: executable,
		timeout:    timeout,
	}
}

// Query lanza `<executable> -readonly -json <db>` con la consulta por la
// entrada estándar y llama a fn con cada fila en el orden en que sqlite3 las
// escribe. Si fn devuelve error, mata el proceso y devuelve ese error tal cual.
func (r *Runner) Query(ctx context.Context, db string, query string, fn func(Row) error) error {
	child, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	cmd := exec.CommandContext(child, r.executable, "-readonly", "-json", db)
	cmd.Stdin = strings.NewReader(query)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("no se pudo abrir la salida de sqlite3 con %s: %w", db, err)
	}
	if err := cmd.Start(); err != nil {
		if isNotFound(err) {
			return &notFoundError{path: r.executable}
		}
		if cause := r.contextError(ctx, child, db); cause != nil {
			return cause
		}
		return fmt.Errorf("no se pudo lanzar sqlite3 con %s: %w", db, err)
	}

	dec := json.NewDecoder(stdout)
	dec.UseNumber()
	result := decodeRows(dec, fn)
	if result.fnErr != nil {
		killAndWait(cmd)
		return result.fnErr
	}
	if result.decodeErr != nil {
		killAndWait(cmd)
		if cause := r.contextError(ctx, child, db); cause != nil {
			return cause
		}
		if stderrText := firstLine(stderr.Bytes()); stderrText != "" {
			return fmt.Errorf("salida de sqlite3 no válida: %v: %s", result.decodeErr, stderrText)
		}
		return fmt.Errorf("salida de sqlite3 no válida: %w", result.decodeErr)
	}

	if err := cmd.Wait(); err != nil {
		if cause := r.contextError(ctx, child, db); cause != nil {
			return cause
		}
		if stderrText := firstLine(stderr.Bytes()); stderrText != "" {
			return fmt.Errorf("sqlite3 falló con %s: %s", db, stderrText)
		}
		return fmt.Errorf("sqlite3 falló con %s: %w", db, err)
	}
	return nil
}

// Exec lanza `<executable> -readonly <db> <args...>` y espera a que acabe. No
// interpreta la salida.
func (r *Runner) Exec(ctx context.Context, db string, args ...string) error {
	child, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	cmdArgs := append([]string{"-readonly", db}, args...)
	cmd := exec.CommandContext(child, r.executable, cmdArgs...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	cmd.Stdout = io.Discard
	if err := cmd.Start(); err != nil {
		if isNotFound(err) {
			return &notFoundError{path: r.executable}
		}
		if cause := r.contextError(ctx, child, db); cause != nil {
			return cause
		}
		return fmt.Errorf("no se pudo lanzar sqlite3 con %s: %w", db, err)
	}
	if err := cmd.Wait(); err != nil {
		if cause := r.contextError(ctx, child, db); cause != nil {
			return cause
		}
		if stderrText := firstLine(stderr.Bytes()); stderrText != "" {
			return fmt.Errorf("sqlite3 falló con %s: %s", db, stderrText)
		}
		return fmt.Errorf("sqlite3 falló con %s: %w", db, err)
	}
	return nil
}

// Int devuelve el valor de la clave como entero. false si falta, es NULL o no
// es un entero exacto.
func (r Row) Int(key string) (int64, bool) {
	v, ok := r[key]
	if !ok {
		return 0, false
	}
	switch n := v.(type) {
	case json.Number:
		if integer, err := strconv.ParseInt(n.String(), 10, 64); err == nil {
			return integer, true
		}
		number, err := strconv.ParseFloat(n.String(), 64)
		if err != nil {
			return 0, false
		}
		return exactInt(number)
	case float64:
		return exactInt(n)
	default:
		return 0, false
	}
}

// Float devuelve el valor de la clave como número decimal. false si falta, es
// NULL o no es un número.
func (r Row) Float(key string) (float64, bool) {
	v, ok := r[key]
	if !ok {
		return 0, false
	}
	switch n := v.(type) {
	case json.Number:
		number, err := strconv.ParseFloat(n.String(), 64)
		return number, err == nil
	case float64:
		return n, true
	default:
		return 0, false
	}
}

// String devuelve el valor de la clave como texto. false si falta, es NULL o no
// es un texto.
func (r Row) String(key string) (string, bool) {
	v, ok := r[key]
	if !ok {
		return "", false
	}
	text, ok := v.(string)
	return text, ok
}

// decodeResult separa el error de fn (que debe propagarse tal cual) del error
// de la salida JSON.
type decodeResult struct {
	fnErr     error
	decodeErr error
}

// decodeRows descodifica el array JSON de sqlite3 fila a fila.
func decodeRows(dec *json.Decoder, fn func(Row) error) decodeResult {
	tok, err := dec.Token()
	if errors.Is(err, io.EOF) {
		// sqlite3 no escribe nada cuando no hay filas: no es un fallo.
		return decodeResult{}
	}
	if err != nil {
		return decodeResult{decodeErr: err}
	}
	delim, ok := tok.(json.Delim)
	if !ok || delim != '[' {
		return decodeResult{decodeErr: fmt.Errorf("se esperaba «[» al inicio y llegó %v", tok)}
	}
	for dec.More() {
		var row Row
		if err := dec.Decode(&row); err != nil {
			return decodeResult{decodeErr: err}
		}
		if err := fn(row); err != nil {
			return decodeResult{fnErr: err}
		}
	}
	tok, err = dec.Token()
	if err != nil {
		return decodeResult{decodeErr: err}
	}
	if delim, ok := tok.(json.Delim); !ok || delim != ']' {
		return decodeResult{decodeErr: fmt.Errorf("se esperaba «]» al final y llegó %v", tok)}
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		if err != nil {
			return decodeResult{decodeErr: err}
		}
		return decodeResult{decodeErr: errors.New("la consulta devolvió más de un resultado: usa una sola sentencia")}
	}
	return decodeResult{}
}

// contextError traduce la cancelación de quien llama y el plazo agotado;
// devuelve nil si el fallo no viene de ninguno de los dos.
func (r *Runner) contextError(parent, child context.Context, db string) error {
	if parent.Err() != nil {
		return fmt.Errorf("consulta a sqlite3 interrumpida con %s: %w", db, parent.Err())
	}
	if errors.Is(child.Err(), context.DeadlineExceeded) {
		return &timeoutError{timeout: r.timeout, db: db}
	}
	return nil
}

// isNotFound reconoce el fallo de arranque cuando el ejecutable no existe.
func isNotFound(err error) bool {
	return errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist)
}

// killAndWait mata el proceso hijo y lo recoge para no dejar zombis.
func killAndWait(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	_ = cmd.Wait()
}

// firstLine devuelve la primera línea no vacía de stderr, sin espacios
// alrededor; "" si no hay ninguna.
func firstLine(data []byte) string {
	for _, line := range strings.Split(string(data), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}

// exactInt acepta un float64 solo si es un entero exacto que cabe en int64; el
// rango se comprueba con 2^63 porque math.MaxInt64 redondea hacia arriba al
// convertirlo a float64.
func exactInt(v float64) (int64, bool) {
	if math.Trunc(v) != v || v < -floatLimit || v >= floatLimit {
		return 0, false
	}
	return int64(v), true
}

// notFoundError conserva el mensaje exacto del contrato y envuelve ErrNotFound.
type notFoundError struct {
	path string
}

func (e *notFoundError) Error() string {
	return fmt.Sprintf(`no se encuentra el programa sqlite3 en %q: instálalo o indica su ruta con -sqlite`, e.path)
}

func (e *notFoundError) Unwrap() error { return ErrNotFound }

// timeoutError conserva el mensaje exacto del contrato y envuelve el plazo
// vencido.
type timeoutError struct {
	timeout time.Duration
	db      string
}

func (e *timeoutError) Error() string {
	return fmt.Sprintf("sqlite3 no terminó en %v con %s", e.timeout, e.db)
}

func (e *timeoutError) Unwrap() error { return context.DeadlineExceeded }
