// Utilidades HTTP comunes para el núcleo y los módulos.
package httpx

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
)

const (
	jsonContentType    = "application/json; charset=utf-8"
	gzipJSONMinBytes   = 1 << 10
	acceptEncoding     = "Accept-Encoding"
	contentEncodingKey = "Content-Encoding"
	contentTypeKey     = "Content-Type"
	varyHeader         = "Vary"
)

// WriteJSON escribe v como JSON con el estado y el salto de línea habituales.
// Si v no se puede serializar responde 500 con un error JSON.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		msg, _ := json.Marshal(map[string]string{"error": "error interno: " + err.Error()})
		w.Header().Set(contentTypeKey, jsonContentType)
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write(append(msg, '\n'))
		return
	}
	w.Header().Set(contentTypeKey, jsonContentType)
	w.WriteHeader(status)
	_, _ = w.Write(append(data, '\n'))
}

// WriteError responde con {"error": msg} y, si code no está vacío, también
// con {"code": code}.
func WriteError(w http.ResponseWriter, status int, code, msg string) {
	if code == "" {
		WriteJSON(w, status, map[string]string{"error": msg})
		return
	}
	WriteJSON(w, status, map[string]string{"error": msg, "code": code})
}

// GzipJSON envuelve un manejador JSON y comprime la respuesta cuando el
// cliente acepta gzip y el cuerpo pasa de 1 KiB.
func GzipJSON(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !acceptsGzip(r.Header.Get(acceptEncoding)) {
			w.Header().Add(varyHeader, acceptEncoding)
			next.ServeHTTP(w, r)
			return
		}
		buf := &bufferedResponse{header: make(http.Header), status: http.StatusOK}
		next.ServeHTTP(buf, r)
		body := buf.body.Bytes()
		compressed := strings.HasPrefix(buf.header.Get(contentTypeKey), "application/json") &&
			buf.header.Get(contentEncodingKey) == "" && len(body) > gzipJSONMinBytes
		dst := w.Header()
		for key, values := range buf.header {
			dst[key] = values
		}
		dst.Add(varyHeader, acceptEncoding)
		if !compressed {
			w.WriteHeader(buf.status)
			if len(body) > 0 {
				_, _ = w.Write(body)
			}
			return
		}
		var out bytes.Buffer
		zw := gzip.NewWriter(&out)
		_, writeErr := zw.Write(body)
		closeErr := zw.Close()
		if writeErr != nil || closeErr != nil {
			log.Printf("httpx: no se pudo comprimir la respuesta de %s; se envía sin comprimir: %v",
				r.URL.Path, errors.Join(writeErr, closeErr))
			dst.Del(contentEncodingKey)
			w.WriteHeader(buf.status)
			_, _ = w.Write(body)
			return
		}
		dst.Set(contentEncodingKey, "gzip")
		dst.Set("Content-Length", strconv.Itoa(out.Len()))
		w.WriteHeader(buf.status)
		_, _ = w.Write(out.Bytes())
	})
}

type bufferedResponse struct {
	header http.Header
	status int
	wrote  bool
	body   bytes.Buffer
}

func (b *bufferedResponse) Header() http.Header { return b.header }

func (b *bufferedResponse) WriteHeader(status int) {
	if b.wrote {
		return
	}
	b.status = status
	b.wrote = true
}

func (b *bufferedResponse) Write(p []byte) (int, error) {
	if !b.wrote {
		b.WriteHeader(http.StatusOK)
	}
	return b.body.Write(p)
}

// acceptsGzip indica si el cliente acepta gzip con calidad mayor que cero.
func acceptsGzip(header string) bool {
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		token := part
		q := 1.0
		if i := strings.IndexByte(part, ';'); i >= 0 {
			token = strings.TrimSpace(part[:i])
			for _, param := range strings.Split(part[i+1:], ";") {
				param = strings.TrimSpace(param)
				if strings.HasPrefix(strings.ToLower(param), "q=") {
					if v, err := strconv.ParseFloat(strings.TrimSpace(param[2:]), 64); err == nil {
						q = v
					}
				}
			}
		}
		if strings.EqualFold(token, "gzip") && q > 0 {
			return true
		}
	}
	return false
}

// RequireMethod comprueba que r.Method esté entre allow. Si no lo está,
// escribe 405 con la cabecera Allow y un error JSON, y devuelve false.
func RequireMethod(w http.ResponseWriter, r *http.Request, allow ...string) bool {
	for _, method := range allow {
		if r.Method == method {
			return true
		}
	}
	w.Header().Set("Allow", strings.Join(allow, ", "))
	WriteError(w, http.StatusMethodNotAllowed, "", fmt.Sprintf("método no permitido: %s", r.Method))
	return false
}
