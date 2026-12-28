package podcasts

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"lauds/modules/lauds/servidor/disco"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/podcasts/almacen"
	"lauds/modules/lauds/servidor/podcasts/capitulos"
	"lauds/modules/lauds/servidor/podcasts/transcripciones"
	"lauds/modules/lauds/servidor/web"
)

// audio es GET /api/podcasts/episodio/:eid/audio: sirve el fichero descargado
// si lo hay y, si no, hace de proxy del enlace reenviando el Range.
func (r *Rutas) audio(w http.ResponseWriter, req *http.Request, p web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	estado, _, ok := r.almacen.Episodio(p["eid"])
	if !ok {
		return fallo.Nuevo(http.StatusNotFound, mensajeSinEpisodio)
	}
	if descarga, ok := r.almacen.Descarga(estado.ID); ok && descarga.Estado == almacen.DescargaLista {
		if fichero, err := os.Open(descarga.Ruta); err == nil {
			defer fichero.Close()
			if info, err := fichero.Stat(); err == nil {
				w.Header().Set("Accept-Ranges", "bytes")
				w.Header().Set("Content-Type", tipoDeDescarga(estado.Tipo, descarga.Ruta))
				w.Header().Set("X-Content-Type-Options", "nosniff")
				http.ServeContent(w, req, filepath.Base(descarga.Ruta), info.ModTime(), fichero)
				return nil
			}
		}
	}
	return r.proxyAudio(w, req, estado.Audio)
}

// proxyAudio reenvía el audio remoto con las cabeceras de la arquitectura.
func (r *Rutas) proxyAudio(w http.ResponseWriter, req *http.Request, url string) error {
	peticion, err := http.NewRequestWithContext(req.Context(), http.MethodGet, url, nil)
	if err != nil {
		return fallo.Nuevo(http.StatusBadGateway, "La dirección del audio no es válida")
	}
	peticion.Header.Set("User-Agent", agentePorDefecto)
	if rango := req.Header.Get("Range"); rango != "" {
		peticion.Header.Set("Range", rango)
	}
	if ifRange := req.Header.Get("If-Range"); ifRange != "" {
		peticion.Header.Set("If-Range", ifRange)
	}

	respuesta, err := r.clienteAudio.Do(peticion)
	if err != nil {
		return fallo.Nuevo(http.StatusBadGateway, "No se pudo abrir el audio: "+mensajeRed(err))
	}
	defer respuesta.Body.Close()

	for _, cabecera := range []string{"Content-Length", "Content-Range", "Accept-Ranges"} {
		if valor := respuesta.Header.Get(cabecera); valor != "" {
			w.Header().Set(cabecera, valor)
		}
	}
	w.Header().Set("Content-Type", tipoAudio(respuesta.Header.Get("Content-Type")))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if w.Header().Get("Accept-Ranges") == "" {
		w.Header().Set("Accept-Ranges", "bytes")
	}
	w.WriteHeader(respuesta.StatusCode)
	if _, err := io.Copy(w, respuesta.Body); err != nil {
		log.Printf("[podcasts] se cortó el envío del audio al cliente: %v", err)
	}
	return nil
}

// tipoBinario es el tipo de lo que el navegador no debe interpretar.
const tipoBinario = "application/octet-stream"

// tipoAudio deja pasar solo los tipos de audio y vídeo; cualquier otra cosa se
// sirve como binario para que el navegador no lo interprete.
func tipoAudio(tipo string) string {
	base := strings.ToLower(strings.TrimSpace(tipo))
	if strings.HasPrefix(base, "audio/") || strings.HasPrefix(base, "video/") {
		return tipo
	}
	return tipoBinario
}

// tiposPorExtension da el tipo de un audio descargado cuyo feed no lo declaró.
var tiposPorExtension = map[string]string{
	".mp3": "audio/mpeg", ".m4a": "audio/mp4", ".aac": "audio/aac",
	".ogg": "audio/ogg", ".opus": "audio/opus", ".wav": "audio/wav",
	".flac": "audio/flac", ".webm": "audio/webm", ".aiff": "audio/aiff",
}

// tipoDeDescarga es el Content-Type de un audio descargado: el del feed si es de
// audio o vídeo y, si no, el de su extensión.
func tipoDeDescarga(tipo, ruta string) string {
	if declarado := tipoAudio(tipo); declarado != tipoBinario {
		return declarado
	}
	if porExtension, ok := tiposPorExtension[strings.ToLower(filepath.Ext(ruta))]; ok {
		return porExtension
	}
	return tipoBinario
}

// portada es GET /api/podcasts/:id/portada.
func (r *Rutas) portada(w http.ResponseWriter, req *http.Request, p web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	podcast, ok := r.almacen.Podcast(p["id"])
	if !ok {
		return fallo.Nuevo(http.StatusNotFound, mensajeSinPodcast)
	}
	ruta, err := r.portadaLocal(req.Context(), podcast)
	if err != nil || ruta == "" {
		return fallo.Nuevo(http.StatusNotFound, mensajeSinPortada)
	}
	fichero, err := os.Open(ruta)
	if err != nil {
		return fallo.Nuevo(http.StatusNotFound, mensajeSinPortada)
	}
	defer fichero.Close()
	info, err := fichero.Stat()
	if err != nil {
		return fallo.Nuevo(http.StatusNotFound, mensajeSinPortada)
	}
	w.Header().Set("Content-Type", tipoDeImagen(ruta))
	w.Header().Set("Cache-Control", fmt.Sprintf("private, max-age=%d", segundosCachePortada))
	http.ServeContent(w, req, filepath.Base(ruta), info.ModTime(), fichero)
	return nil
}

// portadaLocal devuelve la ruta de la portada cacheada y, si no la hay, la baja
// a portadas/<id>.<ext> y la devuelve. Sin portada en el feed, "".
func (r *Rutas) portadaLocal(ctx context.Context, podcast almacen.Podcast) (string, error) {
	if ruta := r.portadaCacheada(podcast.ID); ruta != "" {
		return ruta, nil
	}
	if strings.TrimSpace(podcast.Portada) == "" {
		return "", nil
	}

	contexto, cancelar := context.WithTimeout(ctx, plazoPortada)
	defer cancelar()
	peticion, err := http.NewRequestWithContext(contexto, http.MethodGet, podcast.Portada, nil)
	if err != nil {
		return "", err
	}
	peticion.Header.Set("User-Agent", agentePorDefecto)
	respuesta, err := r.cliente.Do(peticion)
	if err != nil {
		return "", err
	}
	defer respuesta.Body.Close()
	if respuesta.StatusCode < 200 || respuesta.StatusCode > 299 {
		return "", fmt.Errorf("la portada respondió %d", respuesta.StatusCode)
	}
	datos, err := io.ReadAll(io.LimitReader(respuesta.Body, topePortadaBytes+1))
	if err != nil {
		return "", err
	}
	if len(datos) > topePortadaBytes {
		return "", fmt.Errorf("la portada pasa de %d MB", topePortadaBytes>>20)
	}

	ruta := filepath.Join(r.carpeta, almacen.CarpetaPortadas, podcast.ID+"."+extensionDeImagen(respuesta.Header.Get("Content-Type"), podcast.Portada))
	if err := disco.EscribirAtomico(ruta, datos); err != nil {
		return "", err
	}
	return ruta, nil
}

// portadaCacheada busca en portadas/ un fichero del podcast.
func (r *Rutas) portadaCacheada(podcastID string) string {
	coincidencias, err := filepath.Glob(filepath.Join(r.carpeta, almacen.CarpetaPortadas, podcastID+".*"))
	if err != nil || len(coincidencias) == 0 {
		return ""
	}
	return coincidencias[0]
}

// borrarPortada quita la portada cacheada de un podcast.
func (r *Rutas) borrarPortada(podcastID string) {
	coincidencias, err := filepath.Glob(filepath.Join(r.carpeta, almacen.CarpetaPortadas, podcastID+".*"))
	if err != nil {
		return
	}
	for _, ruta := range coincidencias {
		if err := os.Remove(ruta); err != nil {
			log.Printf("[podcasts] no se pudo borrar la portada %s: %v", ruta, err)
		}
	}
}

// capitulosRuta es GET /api/podcasts/episodio/:eid/capitulos.
func (r *Rutas) capitulosRuta(w http.ResponseWriter, req *http.Request, p web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	eid := p["eid"]
	estado, _, ok := r.almacen.Episodio(eid)
	if !ok {
		return fallo.Nuevo(http.StatusNotFound, mensajeSinEpisodio)
	}

	r.capitulosMu.Lock()
	if cache, ok := r.capitulosCache[eid]; ok {
		r.capitulosMu.Unlock()
		web.EnviarJSON(w, http.StatusOK, cache, nil)
		return nil
	}
	r.capitulosMu.Unlock()

	var capitulosEpisodio []capitulos.Capitulo
	if estado.Capitulos != "" {
		leidos, err := r.capitulosJSON(req.Context(), estado.Capitulos)
		if err != nil {
			return fallo.Nuevo(http.StatusBadGateway, "No se pudieron leer los capítulos: "+err.Error())
		}
		capitulosEpisodio = leidos
	} else {
		leidos, err := r.capitulosID3(req.Context(), eid, estado.Audio)
		if err != nil {
			return fallo.Nuevo(http.StatusBadGateway, "No se pudieron leer los capítulos: "+err.Error())
		}
		capitulosEpisodio = leidos
	}
	if capitulosEpisodio == nil {
		capitulosEpisodio = []capitulos.Capitulo{}
	}

	r.capitulosMu.Lock()
	guardarEnCache(r.capitulosCache, eid, capitulosEpisodio)
	r.capitulosMu.Unlock()
	web.EnviarJSON(w, http.StatusOK, capitulosEpisodio, nil)
	return nil
}

// guardarEnCache guarda valor y, si la caché está en su tope, echa antes una
// entrada cualquiera: lo perdido solo se vuelve a bajar. Hay que tener su mutex.
func guardarEnCache[T any](cache map[string]T, clave string, valor T) {
	if _, ok := cache[clave]; !ok && len(cache) >= topeCacheEpisodios {
		for vieja := range cache {
			delete(cache, vieja)
			break
		}
	}
	cache[clave] = valor
}

// capitulosJSON baja y analiza el JSON de capítulos.
func (r *Rutas) capitulosJSON(ctx context.Context, url string) ([]capitulos.Capitulo, error) {
	contexto, cancelar := context.WithTimeout(ctx, plazoCapitulos)
	defer cancelar()
	peticion, err := http.NewRequestWithContext(contexto, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("la dirección de los capítulos no es válida")
	}
	peticion.Header.Set("User-Agent", agentePorDefecto)
	respuesta, err := r.cliente.Do(peticion)
	if err != nil {
		return nil, fmt.Errorf("no se pudo leer el JSON de capítulos")
	}
	defer respuesta.Body.Close()
	if respuesta.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("el JSON de capítulos respondió %d", respuesta.StatusCode)
	}
	return capitulos.LeerJSON(respuesta.Body)
}

// capitulosID3 lee los capítulos ID3 del audio: del fichero descargado si lo
// hay, o por Range del audio remoto.
func (r *Rutas) capitulosID3(ctx context.Context, eid, audio string) ([]capitulos.Capitulo, error) {
	if descarga, ok := r.almacen.Descarga(eid); ok && descarga.Estado == almacen.DescargaLista {
		if fichero, err := os.Open(descarga.Ruta); err == nil {
			defer fichero.Close()
			if info, err := fichero.Stat(); err == nil {
				return capitulos.LeerID3(fichero, info.Size())
			}
		}
	}

	contexto, cancelar := context.WithTimeout(ctx, plazoCapitulos)
	defer cancelar()
	peticion, err := http.NewRequestWithContext(contexto, http.MethodGet, audio, nil)
	if err != nil {
		return nil, fmt.Errorf("la dirección del audio no es válida")
	}
	peticion.Header.Set("User-Agent", agentePorDefecto)
	peticion.Header.Set("Range", fmt.Sprintf("bytes=0-%d", topeAudioRange-1))
	respuesta, err := r.cliente.Do(peticion)
	if err != nil {
		return nil, fmt.Errorf("no se pudo leer el audio")
	}
	defer respuesta.Body.Close()
	if respuesta.StatusCode != http.StatusOK && respuesta.StatusCode != http.StatusPartialContent {
		return nil, fmt.Errorf("el audio respondió %d", respuesta.StatusCode)
	}
	datos, err := io.ReadAll(io.LimitReader(respuesta.Body, topeAudioRange))
	if err != nil {
		return nil, fmt.Errorf("no se pudo leer el audio")
	}
	return capitulos.LeerID3(bytes.NewReader(datos), int64(len(datos)))
}

// transcripcionRuta es GET /api/podcasts/episodio/:eid/transcripcion.
func (r *Rutas) transcripcionRuta(w http.ResponseWriter, req *http.Request, p web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	eid := p["eid"]
	estado, _, ok := r.almacen.Episodio(eid)
	if !ok {
		return fallo.Nuevo(http.StatusNotFound, mensajeSinEpisodio)
	}
	if estado.Transcripcion == nil {
		return fallo.Nuevo(http.StatusNotFound, mensajeSinTranscripcion)
	}

	r.transcripcionMu.Lock()
	if cache, ok := r.transcripcionCache[eid]; ok {
		r.transcripcionMu.Unlock()
		web.EnviarJSON(w, http.StatusOK, cache, nil)
		return nil
	}
	r.transcripcionMu.Unlock()

	segmentos, err := r.transcripcionDescargar(req.Context(), estado.Transcripcion.URL, estado.Transcripcion.Tipo)
	if err != nil {
		return fallo.Nuevo(http.StatusNotFound, mensajeSinTranscripcion)
	}
	if segmentos == nil {
		segmentos = []transcripciones.Segmento{}
	}
	r.transcripcionMu.Lock()
	guardarEnCache(r.transcripcionCache, eid, segmentos)
	r.transcripcionMu.Unlock()
	web.EnviarJSON(w, http.StatusOK, segmentos, nil)
	return nil
}

// transcripcionDescargar baja y convierte una transcripción.
func (r *Rutas) transcripcionDescargar(ctx context.Context, url, tipo string) ([]transcripciones.Segmento, error) {
	contexto, cancelar := context.WithTimeout(ctx, plazoTranscripcion)
	defer cancelar()
	peticion, err := http.NewRequestWithContext(contexto, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	peticion.Header.Set("User-Agent", agentePorDefecto)
	respuesta, err := r.cliente.Do(peticion)
	if err != nil {
		return nil, err
	}
	defer respuesta.Body.Close()
	if respuesta.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("la transcripción respondió %d", respuesta.StatusCode)
	}
	return transcripciones.Leer(respuesta.Body, tipo)
}

// tipoDeImagen devuelve el Content-Type de una portada por su extensión.
func tipoDeImagen(nombre string) string {
	switch strings.ToLower(filepath.Ext(nombre)) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	default:
		return "application/octet-stream"
	}
}

// extensionDeImagen elige la extensión de una portada por su Content-Type y, si
// no, por la URL.
func extensionDeImagen(tipo, url string) string {
	base := strings.TrimSpace(tipo)
	if i := strings.IndexByte(base, ';'); i >= 0 {
		base = base[:i]
	}
	switch strings.ToLower(base) {
	case "image/png":
		return "png"
	case "image/jpeg", "image/jpg":
		return "jpg"
	case "image/gif":
		return "gif"
	case "image/webp":
		return "webp"
	}
	ruta := url
	if i := strings.IndexAny(ruta, "?#"); i >= 0 {
		ruta = ruta[:i]
	}
	if i := strings.LastIndexByte(ruta, '.'); i >= 0 {
		ext := strings.ToLower(ruta[i+1:])
		switch ext {
		case "png", "jpg", "jpeg", "gif", "webp":
			if ext == "jpeg" {
				return "jpg"
			}
			return ext
		}
	}
	return "jpg"
}
