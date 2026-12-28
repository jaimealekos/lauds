// La carátula redimensionada que Plex manda para /api/img.
//
// El navegador pide una imagen por una ruta de Plex; lauds la valida, compone
// la petición de transcodificado con el token en la cabecera y devuelve los
// bytes con caché larga, solo en el navegador de quien la pidió: la imagen sale
// de una sesión autenticada.
package medios

import (
	"io"
	"log"
	"math"
	"mime"
	"net/http"
	"net/url"
	"strings"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/web"
)

// atenderImagen sirve GET /api/img.
func (m *Rutas) atenderImagen(w http.ResponseWriter, r *http.Request, p web.Params) error {
	servidor, err := m.Sesiones.Servidor(r)
	if err != nil {
		return err
	}
	consulta := r.URL.RawQuery
	ruta := parametro(consulta, "p")
	if !web.RutaPlexSegura(ruta) {
		return fallo.Nuevo(400, "Ruta inválida")
	}

	textoW := parametro(consulta, "w")
	if textoW == "" {
		textoW = "160"
	}
	ancho, ok := enteroJS(textoW)
	if !ok || ancho == 0 {
		ancho = ladoPorDefecto
	}
	ancho = math.Min(ancho, ladoMaximo)

	textoH := parametro(consulta, "h")
	if textoH == "" {
		textoH = numeroJS(ancho)
	}
	alto, ok := enteroJS(textoH)
	if !ok || alto == 0 {
		alto = ancho
	}
	alto = math.Min(alto, ladoMaximo)

	valores := url.Values{}
	valores.Set("url", ruta)
	valores.Set("width", numeroJS(ancho))
	valores.Set("height", numeroJS(alto))
	valores.Set("minSize", "1")
	valores.Set("upscale", "1")

	plazo := m.plazoImagen
	if plazo == 0 {
		plazo = PlazoImagen
	}
	resp, err := m.Plex.Pedir(r.Context(), servidor.BaseURI, "/photo/:/transcode?"+valores.Encode(), plex.Opciones{
		Token:        servidor.Token,
		Plazo:        plazo,
		PlazoLectura: plazo,
	})
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fallo.Nuevo(resp.StatusCode, "Imagen no disponible")
	}
	tipo := resp.Header.Get("Content-Type")
	if tipo == "" {
		tipo = "image/jpeg"
	}
	tope := m.topeImagen
	if tope == 0 {
		tope = TopeImagen
	}
	cuerpo, err := io.ReadAll(io.LimitReader(resp.Body, tope+1))
	if err != nil {
		if r.Context().Err() != nil {
			return err
		}
		log.Printf("[img] no se pudo leer la imagen de Plex: %v", causaSinURL(err))
		return fallo.Nuevo(502, "No se pudo conectar con Plex")
	}

	if int64(len(cuerpo)) > tope {
		log.Printf("[img] la imagen de Plex pasa del tope de %d bytes", tope)
		return fallo.Nuevo(502, "Imagen no disponible")
	}
	// Un servidor que no dice qué imagen es: se deduce de los bytes.
	if strings.HasPrefix(tipo, tipoBinario) {
		tipo = http.DetectContentType(cuerpo)
	}
	if !tipoImagenAdmitido(tipo) {
		log.Printf("[img] Plex mandó un tipo que no se admite: %q", tipo)
		return fallo.Nuevo(502, "Imagen no disponible")
	}
	web.Enviar(w, 200, cuerpo, map[string]string{
		"Content-Type":           tipo,
		"Cache-Control":          "private, max-age=604800, immutable",
		"X-Content-Type-Options": "nosniff",
	})
	return nil
}

// tipoImagenAdmitido deja pasar image/* sin SVG: lo que se sirve desde el origen
// de lauds no puede ejecutar nada (HTML o un SVG con scripts).
func tipoImagenAdmitido(tipo string) bool {
	medio, _, err := mime.ParseMediaType(tipo)
	return err == nil && strings.HasPrefix(medio, "image/") && !strings.HasPrefix(medio, "image/svg")
}
