// El refresco de un disco desde la edición.
//
// Es el algoritmo de `biblioteca.esperarRefresco`/`marcaUpdatedAt`, reescrito
// aquí igual porque esos son métodos privados de otra ruta: pide a Plex que
// vuelva a buscar los metadatos del disco y espera a que la marca de updatedAt
// (la mayor del disco y sus hijos) se asiente.
package plexed

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/js"
	"lauds/modules/lauds/servidor/modelo"
	"lauds/modules/lauds/servidor/plex"
)

// Refrescar pide refresh?force=1 del disco y espera a que su marca se asiente.
// cambiado=false si venció TopeRefresco sin que Plex tocara nada (no es error).
func (p *Plex) Refrescar(ctx context.Context, srv plex.Servidor, disco int64) (bool, error) {
	antes, err := p.marcaActual(ctx, srv, disco)
	if err != nil {
		return false, err
	}

	respuesta, err := p.Cliente.Pedir(ctx, srv.BaseURI,
		"/library/metadata/"+js.CodificarComponente(strconv.FormatInt(disco, 10))+"/refresh?force=1",
		plex.Opciones{Token: srv.Token, Metodo: "PUT", Plazo: PlazoPeticion})
	if err != nil {
		return false, err
	}
	estado := respuesta.StatusCode
	respuesta.Body.Close()
	if estado < 200 || estado > 299 {
		return false, fallo.Nuevo(estado, fmt.Sprintf("Plex rechazó el cambio (%d)", estado))
	}

	return p.esperarRefresco(ctx, srv, disco, antes)
}

// marcaActual es el mayor updatedAt entre el disco y sus hijos: el del disco
// solo puede cambiar antes de que Plex acabe con los hijos, así que la marca
// que se sondea los incluye.
func (p *Plex) marcaActual(ctx context.Context, srv plex.Servidor, disco int64) (modelo.Numero, error) {
	clave := js.CodificarComponente(strconv.FormatInt(disco, 10))
	marca, err := p.updatedAtDe(ctx, srv, "/library/metadata/"+clave, true)
	if err != nil {
		return modelo.Numero{}, err
	}
	hijos, err := p.updatedAtDe(ctx, srv, "/library/metadata/"+clave+"/children", false)
	if err != nil {
		return modelo.Numero{}, err
	}
	if hijos.Valor() > marca.Valor() {
		return hijos, nil
	}
	return marca, nil
}

// updatedAtDe pide el elemento y devuelve el mayor updatedAt de su Metadata.
// Un elemento que Plex no conoce es el 404 del contrato; exigir lo aplica
// también a una Metadata vacía (el disco, no sus hijos).
func (p *Plex) updatedAtDe(ctx context.Context, srv plex.Servidor, ruta string, exigir bool) (modelo.Numero, error) {
	var respuesta respuestaPlex
	if err := p.Cliente.JSON(ctx, srv.BaseURI, ruta, p.opciones(srv), &respuesta); err != nil {
		return modelo.Numero{}, errorElemento(err)
	}
	if exigir && len(respuesta.MediaContainer.Metadata) == 0 {
		return modelo.Numero{}, fallo.Nuevo(404, "Ese elemento no existe en Plex")
	}
	var mayor modelo.Numero
	for _, e := range respuesta.MediaContainer.Metadata {
		if e.UpdatedAt.Valor() > mayor.Valor() {
			mayor = e.UpdatedAt
		}
	}
	return mayor, nil
}

// esperarRefresco sondea la marca cada p.intervalo hasta que haya cambiado
// respecto a la inicial y dos lecturas seguidas den lo mismo (Plex se ha
// asentado), o hasta que venza p.topeRefresco. Cada sondeo se acota con lo que
// queda de tope. Que venza el tope no es error, porque Plex puede no tocar nada
// si ya estaba al día. Un error de Plex corta y se devuelve; si el navegador
// corta, se deja de sondear y se devuelve su error.
func (p *Plex) esperarRefresco(ctx context.Context, srv plex.Servidor, disco int64, antes modelo.Numero) (bool, error) {
	fin := time.Now().Add(p.topeRefresco)
	sondeo := time.NewTicker(p.intervalo)
	defer sondeo.Stop()

	cambiado := false
	var anterior modelo.Numero
	hayAnterior := false
	for {
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-sondeo.C:
			restante := time.Until(fin)
			if restante <= 0 {
				return cambiado, nil
			}
			ctxSondeo, cancelar := context.WithTimeout(ctx, restante)
			ahora, err := p.marcaActual(ctxSondeo, srv, disco)
			agotado := ctxSondeo.Err() != nil
			cancelar()
			if err != nil {
				if ctx.Err() != nil {
					return false, ctx.Err()
				}
				if agotado {
					return cambiado, nil // venció el tope acotado
				}
				return false, err
			}
			if hayAnterior && cambiado && ahora == anterior {
				return true, nil
			}
			if ahora != antes {
				cambiado = true
			}
			anterior = ahora
			hayAnterior = true
		}
	}
}
