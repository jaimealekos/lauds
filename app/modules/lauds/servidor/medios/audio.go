// El audio original de una pista, con soporte de Range.
//
// El cuerpo vive aquí, no en la ruta: las dos formas de llegar (por query o por
// segmentos) acaban en la misma ruta validada y en el mismo streaming. El token
// viaja en la cabecera X-Plex-Token, nunca en la URL que ve el navegador.
package medios

import (
	"io"
	"log"
	"mime"
	"net/http"
	"regexp"
	"strings"
	"time"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/web"
)

// tipoBinario es el Content-Type de lo que no se reconoce como medio.
const tipoBinario = "application/octet-stream"

// reParte es la única forma de ruta de audio que se reenvía a Plex.
var reParte = regexp.MustCompile(`^/library/parts/\d+/\d+/[A-Za-z0-9._-]+$`)

// lectorVigilado deja pasar las lecturas del cuerpo de Plex y recuerda el
// primer error de lectura distinto de io.EOF.
type lectorVigilado struct {
	origen io.Reader
	err    error
}

// Read delega en el origen y guarda su primer error real.
func (l *lectorVigilado) Read(b []byte) (int, error) {
	n, err := l.origen.Read(b)
	if err != nil && err != io.EOF && l.err == nil {
		l.err = err
	}
	return n, err
}

// atenderAudio sirve GET /api/audio, con la ruta en la query.
func (m *Rutas) atenderAudio(w http.ResponseWriter, r *http.Request, p web.Params) error {
	return m.servirAudio(w, r, parametro(r.URL.RawQuery, "p"))
}

// atenderAudioTramos sirve GET /api/audio/:partId/:gen/:nombre, reconstruyendo
// la ruta con los parámetros ya descodificados por el enrutador.
func (m *Rutas) atenderAudioTramos(w http.ResponseWriter, r *http.Request, p web.Params) error {
	return m.servirAudio(w, r, "/library/parts/"+p["partId"]+"/"+p["gen"]+"/"+p["nombre"])
}

// servirAudio valida la ruta, pide el audio a Plex y copia el cuerpo con las
// cabeceras que necesita el reproductor.
func (m *Rutas) servirAudio(w http.ResponseWriter, r *http.Request, ruta string) error {
	servidor, err := m.Sesiones.Servidor(r)
	if err != nil {
		return err
	}
	if !reParte.MatchString(ruta) {
		return fallo.Nuevo(400, "Ruta inválida")
	}
	// La ruta del navegador solo se usa para buscar la parte en el índice: la
	// ruta del disco la da Ficheros y pasa por la guarda de la edición.
	if m.directo(w, r, servidor, ruta) {
		return nil
	}

	o := plex.Opciones{Token: servidor.Token, Plazo: m.plazoAudio}
	rango := strings.Join(r.Header.Values("Range"), ", ")
	if rango != "" {
		o.Cabeceras = map[string]string{"Range": rango}
	}
	resp, intentos, err := m.pedirAudio(r, servidor.BaseURI, ruta, o)
	if err != nil {
		if r.Context().Err() != nil {
			return nil
		}
		return fallo.Nuevo(502, "Audio no disponible")
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		log.Printf("[audio] Plex respondió %d a %s tras %d intentos", resp.StatusCode, ruta, intentos)
		return fallo.Nuevo(resp.StatusCode, "Audio no disponible")
	}

	h := w.Header()
	h.Set("Content-Type", tipoAudioSeguro(unirCabecera(resp.Header, "Content-Type", "audio/mpeg")))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Accept-Ranges", "bytes")
	h.Set("Cache-Control", "no-store")
	if v := unirCabecera(resp.Header, "Content-Length", ""); v != "" {
		h.Set("Content-Length", v)
	}
	if v := unirCabecera(resp.Header, "Content-Range", ""); v != "" {
		h.Set("Content-Range", v)
	}
	w.WriteHeader(resp.StatusCode)
	// Node manda las cabeceras en writeHead, antes de empezar a copiar: sin
	// este volcado, net/http las retiene en el búfer y un corte posterior las
	// descartaría, de modo que el navegador no vería el estado del audio.
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}

	lector := &lectorVigilado{origen: resp.Body}
	if _, err := io.Copy(w, lector); err != nil {
		// No basta con mirar el contexto: con Content-Length, net/http escribe
		// directamente en la conexión y el fallo de escritura puede llegar
		// antes de que se cancele r.Context().
		if r.Context().Err() != nil || lector.err == nil {
			return nil
		}
		log.Printf("[audio] stream cortado: %v", causaSinURL(lector.err))
		return lector.err
	}
	return nil
}

// pedirAudio pide la parte a Plex y, si responde con un estado de error que
// puede ser pasajero, lo vuelve a intentar tras cada pausa de esperas(). Un 416
// (rango fuera del fichero) no cambia esperando y no se reintenta. Devuelve la
// última respuesta, con su cuerpo abierto, y cuántas peticiones se hicieron, o
// el error de red; si el navegador se va durante una pausa, el error de su
// contexto.
func (m *Rutas) pedirAudio(r *http.Request, base, ruta string, o plex.Opciones) (*http.Response, int, error) {
	esperas := m.esperas()
	for intento := 0; ; intento++ {
		resp, err := m.Plex.Pedir(r.Context(), base, ruta, o)
		if err != nil || !reintentable(resp.StatusCode) || intento == len(esperas) {
			return resp, intento + 1, err
		}
		resp.Body.Close()
		log.Printf("[audio] Plex respondió %d a %s; reintento %d", resp.StatusCode, ruta, intento+1)
		pausa := time.NewTimer(esperas[intento])
		select {
		case <-r.Context().Done():
			pausa.Stop()
			return nil, intento + 1, r.Context().Err()
		case <-pausa.C:
		}
	}
}

// reintentable dice si un estado de Plex merece otro intento.
func reintentable(estado int) bool {
	return estado >= 400 && estado != http.StatusRequestedRangeNotSatisfiable
}

// esperas devuelve las pausas entre intentos de audio.
func (m *Rutas) esperas() []time.Duration {
	if m.esperasAudio != nil {
		return m.esperasAudio
	}
	return EsperasAudio
}

// tipoAudioSeguro deja pasar los tipos de medios que manda Plex y cambia los demás
// (HTML servido desde el origen de lauds) por uno que el navegador no ejecuta,
// sin cortar el audio: el reproductor mira los bytes, no el tipo.
func tipoAudioSeguro(tipo string) string {
	medio, _, err := mime.ParseMediaType(tipo)
	if err == nil && (strings.HasPrefix(medio, "audio/") || strings.HasPrefix(medio, "video/") ||
		medio == "application/ogg" || medio == tipoBinario) {
		return tipo
	}
	return tipoBinario
}

// unirCabecera junta los valores repetidos de una cabecera con ", " y devuelve
// el sustituto si no hay ninguno.
func unirCabecera(cabeceras http.Header, nombre, sustituto string) string {
	unido := strings.Join(cabeceras.Values(nombre), ", ")
	if unido == "" {
		return sustituto
	}
	return unido
}
