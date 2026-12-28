// Contenido entero de una carpeta de un par (tarea 49): la respuesta de
// búsqueda de Soulseek solo trae los ficheros que casan, así que para desplegar
// la carpeta completa se pide con FolderContentsRequest (36/37), la misma
// petición que usa «Descargar carpeta». La respuesta tiene la misma forma de
// fichero que los resultados de búsqueda (puntuacion.Fichero).
package soulseek

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/soulseek/descargas"
	"lauds/modules/lauds/servidor/soulseek/protocolo"
	"lauds/modules/lauds/servidor/soulseek/puntuacion"
	"lauds/modules/lauds/servidor/web"
)

// ContenidoCarpeta es la lista entera de una carpeta de un par.
type ContenidoCarpeta struct {
	Usuario  string               `json:"usuario"`
	Carpeta  string               `json:"carpeta"`  // ruta de red de la carpeta
	Ficheros []puntuacion.Fichero `json:"ficheros"` // nunca nil
}

// contenidoCarpetaRuta atiende GET /api/soulseek/carpetas?usuario=&carpeta=.
func (r *Rutas) contenidoCarpetaRuta(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if _, err := r.comprobarModulo(req); err != nil {
		return err
	}
	usuario := strings.TrimSpace(req.URL.Query().Get("usuario"))
	carpeta := strings.TrimSpace(req.URL.Query().Get("carpeta"))
	if usuario == "" || carpeta == "" {
		return fallo.Nuevo(http.StatusBadRequest, mensajeCarpetaInvalida)
	}
	m := r.motorActual()
	if m == nil {
		return fallo.Nuevo(http.StatusConflict, mensajeNoConectado)
	}
	if err := r.asegurar(req.Context(), req.Method, req.URL.Path); err != nil {
		return err
	}
	carpetas, err := m.contenido.FolderContents(req.Context(), usuario, carpeta)
	if err != nil {
		return errorDeCarpeta(usuario, err)
	}
	web.EnviarJSON(w, http.StatusOK, contenidoDeCarpeta(usuario, carpeta, carpetas), nil)
	return nil
}

// errorDeCarpeta distingue el par que no responde (504) del que no se puede
// alcanzar (502), y nombra al usuario en los dos.
func errorDeCarpeta(usuario string, err error) error {
	switch {
	case errors.Is(err, descargas.ErrSinRespuesta):
		return fallo.Nuevo(http.StatusGatewayTimeout,
			fmt.Sprintf("El par %s no mandó la lista de la carpeta a tiempo: vuelve a intentarlo", usuario))
	case errors.Is(err, descargas.ErrCerrado):
		return fallo.Nuevo(http.StatusServiceUnavailable, mensajeCarpetaCerrada)
	default:
		return fallo.Nuevo(http.StatusBadGateway, mensajeContacto(usuario, err))
	}
}

// mensajeContacto nombra al usuario sin repetir el prefijo si el error de
// descargas ya trae un mensaje completo (p. ej. «No se pudo pedir la carpeta a
// ana: …»).
func mensajeContacto(usuario string, err error) string {
	texto := err.Error()
	if strings.HasPrefix(texto, "No se pudo ") {
		return texto
	}
	return fmt.Sprintf("No se pudo contactar con %s: %s", usuario, texto)
}

// contenidoDeCarpeta aplana las carpetas de la respuesta en una lista de
// ficheros con la ruta de red completa; las subcarpetas se incluyen.
func contenidoDeCarpeta(usuario, carpeta string, carpetas []protocolo.Carpeta) ContenidoCarpeta {
	ficheros := []puntuacion.Fichero{}
	for _, c := range carpetas {
		if c.Nombre != carpeta && !strings.HasPrefix(c.Nombre, carpeta+`\`) {
			continue
		}
		for _, f := range c.Ficheros {
			ficheros = append(ficheros, puntuacion.Fichero{
				Nombre:   f.Ruta,
				Ruta:     c.Nombre + `\` + f.Ruta,
				Tamano:   f.Tamano,
				Bitrate:  f.Atributos.Bitrate,
				Duracion: f.Atributos.Duracion,
				Bits:     f.Atributos.Bits,
				Muestreo: f.Atributos.Muestreo,
				VBR:      f.Atributos.VBR,
			})
		}
	}
	return ContenidoCarpeta{Usuario: usuario, Carpeta: carpeta, Ficheros: ficheros}
}
