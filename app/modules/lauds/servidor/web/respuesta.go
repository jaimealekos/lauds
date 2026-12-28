// Paquete web reúne las utilidades HTTP del servidor: cómo se envían las
// respuestas y los errores, cómo se leen los cuerpos, el enrutador de la API y
// la comprobación de rutas de Plex.
//
// Todo porta el comportamiento del servidor Node (commit 37ba733) para que
// quien usa lauds no note el cambio de motor: mismos estados, mismos textos y
// las mismas cabeceras.
package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"

	"lauds/modules/lauds/servidor/fallo"
)

// Enviar escribe una respuesta con un cuerpo de bytes, al estilo de send del
// servidor Node. Pone siempre Cache-Control: no-store, deja que cabeceras lo
// sobrescriba y, si nadie fijó un Content-Type, lo anula para que Go no lo
// adivine del cuerpo (Node no lo adivinaba). Con 204 o 304 no hay cuerpo ni
// Content-Length.
func Enviar(w http.ResponseWriter, estado int, cuerpo []byte, cabeceras map[string]string) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	for nombre, valor := range cabeceras {
		h.Set(nombre, valor)
	}
	// Fijar la clave a nil hace que la biblioteca estándar no deduzca el tipo
	// del contenido, pero tampoco escribe una cabecera vacía.
	if h.Get("Content-Type") == "" {
		h["Content-Type"] = nil
	}
	sinCuerpo := estado == http.StatusNoContent || estado == http.StatusNotModified
	if !sinCuerpo {
		h.Set("Content-Length", strconv.Itoa(len(cuerpo)))
	}
	w.WriteHeader(estado)
	if !sinCuerpo {
		w.Write(cuerpo)
	}
}

// EnviarJSON escribe v como JSON, sin escapar HTML y sin el salto de línea que
// añade el codificador, con Content-Type de JSON que manda sobre el que traiga
// cabeceras. Si v no se puede codificar, registra el fallo y responde 500.
func EnviarJSON(w http.ResponseWriter, estado int, v any, cabeceras map[string]string) {
	var buffer bytes.Buffer
	codificador := json.NewEncoder(&buffer)
	codificador.SetEscapeHTML(false)
	if err := codificador.Encode(v); err != nil {
		log.Printf("[web] no se pudo codificar la respuesta: %v", err)
		EnviarError(w, fallo.Nuevo(http.StatusInternalServerError, "Error interno"))
		return
	}
	cuerpo := bytes.TrimSuffix(buffer.Bytes(), []byte("\n"))
	h := make(map[string]string, len(cabeceras)+1)
	for nombre, valor := range cabeceras {
		h[nombre] = valor
	}
	h["Content-Type"] = "application/json; charset=utf-8"
	Enviar(w, estado, cuerpo, h)
}

// EnviarError traduce un error a la respuesta JSON de siempre, como sendError
// del servidor Node. Un *fallo.Error manda con su estado y su mensaje; el resto
// se registra y sale como 500 sin su texto, que puede llevar rutas o detalles
// internos. El estado se limita al rango que tiene sentido en HTTP y un mensaje
// vacío se sustituye por «Error interno».
func EnviarError(w http.ResponseWriter, err error) {
	estado := http.StatusInternalServerError
	mensaje := ""
	necesita2FA := false
	var propio *fallo.Error
	if errors.As(err, &propio) {
		estado = propio.Estado
		mensaje = propio.Mensaje
		necesita2FA = propio.Necesita2FA
	} else {
		log.Print(err)
	}
	if mensaje == "" {
		mensaje = "Error interno"
	}
	if estado < 400 || estado >= 600 {
		estado = http.StatusInternalServerError
	}
	cuerpo := map[string]any{"error": mensaje}
	if necesita2FA {
		cuerpo["needs2fa"] = true
	}
	EnviarJSON(w, estado, cuerpo, nil)
}

// escritorConMemoria recuerda si el manejador ya empezó a escribir, para saber
// si un error posterior todavía se puede convertir en una respuesta.
type escritorConMemoria struct {
	http.ResponseWriter
	escrito bool
}

func (e *escritorConMemoria) WriteHeader(estado int) {
	e.escrito = true
	e.ResponseWriter.WriteHeader(estado)
}

func (e *escritorConMemoria) Write(datos []byte) (int, error) {
	e.escrito = true
	return e.ResponseWriter.Write(datos)
}

// Unwrap deja que http.ResponseController llegue al escritor original.
func (e *escritorConMemoria) Unwrap() http.ResponseWriter {
	return e.ResponseWriter
}

// ReadFrom delega en el escritor original para no perder la vía rápida de
// io.Copy; si no la tiene, copia a través de un envoltorio que solo expone
// Write, para no volver a entrar en este mismo método. Solo cuenta como
// escritura si se copió algún byte: con cero, net/http todavía no ha mandado
// la cabecera.
func (e *escritorConMemoria) ReadFrom(origen io.Reader) (int64, error) {
	if lector, ok := e.ResponseWriter.(io.ReaderFrom); ok {
		n, err := lector.ReadFrom(origen)
		if n > 0 {
			e.escrito = true
		}
		return n, err
	}
	n, err := io.Copy(soloEscritura{e.ResponseWriter}, origen)
	if n > 0 {
		e.escrito = true
	}
	return n, err
}

// soloEscritura oculta todo menos Write, para que io.Copy no encuentre un
// ReadFrom y vuelva a llamar al del envoltorio.
type soloEscritura struct {
	io.Writer
}

// escritorConFlusher añade Flush solo cuando el escritor original lo soporta,
// para no prometer una capacidad que no existe.
type escritorConFlusher struct {
	*escritorConMemoria
}

func (e *escritorConFlusher) Flush() {
	// Un Flush sin escritura previa ya manda la cabecera 200: a partir de aquí
	// el error del manejador ya no se puede convertir en respuesta.
	e.escritorConMemoria.escrito = true
	e.escritorConMemoria.ResponseWriter.(http.Flusher).Flush()
}

// Proteger ejecuta un manejador y decide qué hacer con su error: si el cliente
// se fue, no escribe ni registra nada; si aún no se había escrito, manda la
// respuesta de error; y si ya se había empezado a escribir, corta la conexión
// con panic(http.ErrAbortHandler), que net/http recoge sin registrar. Equivale
// al catch del manejador principal del servidor Node.
func Proteger(w http.ResponseWriter, r *http.Request, f func(http.ResponseWriter, *http.Request) error) {
	base := &escritorConMemoria{ResponseWriter: w}
	var salida http.ResponseWriter = base
	if _, ok := w.(http.Flusher); ok {
		salida = &escritorConFlusher{escritorConMemoria: base}
	}
	err := f(salida, r)
	if err == nil {
		return
	}
	if r.Context().Err() != nil {
		return
	}
	if !base.escrito {
		EnviarError(w, err)
		return
	}
	panic(http.ErrAbortHandler)
}
