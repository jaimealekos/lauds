// Resolución de la carátula elegida a mano en Procesar (T41). La descarga y
// la validación de la URL viven en el paquete carátulas (T102); aquí solo se
// convierte lo que devuelve en la Elegida que entiende procesado.
package soulseek

import (
	"context"
	"net/http"
	"strings"

	"lauds/modules/lauds/servidor/caratulas"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/soulseek/procesado"
	"lauds/modules/lauds/servidor/soulseek/trabajos"
)

// mensajeCaratulasNoDisponibles es el 503 si falta la búsqueda de carátulas.
const mensajeCaratulasNoDisponibles = "La búsqueda de carátulas por internet no está disponible"

// ResolverCaratula resuelve la carátula elegida a mano (T41) a sus datos.
func (r *Rutas) ResolverCaratula(ctx context.Context, c trabajos.CaratulaForzada) (procesado.Elegida, error) {
	if r.bajarCaratula == nil {
		return procesado.Elegida{}, fallo.Nuevo(http.StatusServiceUnavailable, mensajeCaratulasNoDisponibles)
	}
	datos, tipo, err := r.bajarCaratula(ctx, caratulas.Eleccion{Origen: c.Origen, RGMBID: c.RGMBID, URL: c.URL})
	if err != nil {
		return procesado.Elegida{}, err
	}
	return elegidaDeCaratula(datos, tipo, c.Origen), nil
}

// elegidaDeCaratula arma una Elegida midiendo la imagen.
func elegidaDeCaratula(datos []byte, mime, origen string) procesado.Elegida {
	ancho, alto := caratulas.MedirCaratula(datos)
	return procesado.Elegida{
		Caratula: procesado.Caratula{Origen: origen, Ancho: ancho, Alto: alto},
		Datos:    datos, Mime: mime, Ext: extensionDeCaratula(mime, datos),
	}
}

// extensionDeCaratula da «png» o «jpg» según el tipo de la imagen.
func extensionDeCaratula(mime string, datos []byte) string {
	if mime == "" {
		mime = http.DetectContentType(datos)
	}
	if strings.Contains(mime, "png") {
		return "png"
	}
	return "jpg"
}
