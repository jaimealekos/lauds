// El refresco de metadatos de un disco desde la vista del álbum.
//
// El botón «Refrescar metadatos» es nuevo en 0.2: pide a Plex que vuelva a
// buscar los metadatos del elemento (agente y ficheros locales) y espera a que
// la marca de updatedAt se asiente para que el navegador reindexe después. Los
// campos bloqueados por una edición de lauds (.locked=1) Plex no los pisa: es
// lo buscado.
package biblioteca

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/js"
	"lauds/modules/lauds/servidor/modelo"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/web"
)

const (
	// intervaloRefresco es lo que se espera entre dos sondeos de la marca
	// mientras Plex busca los metadatos.
	intervaloRefresco = 2 * time.Second
	// topeRefresco es lo máximo que se espera a que Plex termine el refresco.
	topeRefresco = 60 * time.Second
)

// respuestaRefresco es el cuerpo 200 de POST /api/meta/:key/refresh.
type respuestaRefresco struct {
	OK       bool `json:"ok"`
	Cambiado bool `json:"cambiado"`
}

// refrescar equivale a POST /api/meta/:key/refresh: ordena a Plex el refresco
// del elemento y espera a que su marca de updatedAt se asiente.
func (b *Rutas) refrescar(w http.ResponseWriter, r *http.Request, p web.Params) error {
	servidor, err := b.Sesiones.Servidor(r)
	if err != nil {
		return err
	}

	clave := p["key"]
	if n, err := strconv.ParseInt(clave, 10, 64); err != nil || n <= 0 ||
		strconv.FormatInt(n, 10) != clave {
		return fallo.Nuevo(400, "Clave inválida")
	}

	antes, err := b.marcaUpdatedAt(r.Context(), servidor, clave)
	if err != nil {
		return err
	}

	respuesta, err := b.Plex.Pedir(r.Context(), servidor.BaseURI,
		"/library/metadata/"+js.CodificarComponente(clave)+"/refresh?force=1",
		plex.Opciones{Token: servidor.Token, Metodo: "PUT", Plazo: plazoEdicion})
	if err != nil {
		return err
	}
	estado := respuesta.StatusCode
	respuesta.Body.Close()
	if estado < 200 || estado > 299 {
		return fallo.Nuevo(estado, fmt.Sprintf("Plex rechazó el refresco (%d)", estado))
	}

	cambiado, err := b.esperarRefresco(r.Context(), servidor, clave, antes)
	if err != nil {
		return err
	}
	web.EnviarJSON(w, 200, respuestaRefresco{OK: true, Cambiado: cambiado}, nil)
	return nil
}

// marcaUpdatedAt es el mayor updatedAt entre el disco y sus pistas: el del
// disco solo puede cambiar antes de que Plex acabe con los hijos, así que la
// marca que se sondea los incluye.
func (b *Rutas) marcaUpdatedAt(ctx context.Context, servidor plex.Servidor, clave string) (modelo.Numero, error) {
	disco, err := b.discoUpdatedAt(ctx, servidor, clave)
	if err != nil {
		return modelo.Numero{}, err
	}
	pistas, err := b.pistasUpdatedAt(ctx, servidor, clave)
	if err != nil {
		return modelo.Numero{}, err
	}
	if pistas.Valor() > disco.Valor() {
		return pistas, nil
	}
	return disco, nil
}

// discoUpdatedAt pide el elemento y devuelve su updatedAt. Un elemento que Plex
// no conoce (ni por un 404 ni por una lista vacía) es el 404 de la ruta.
func (b *Rutas) discoUpdatedAt(ctx context.Context, servidor plex.Servidor, clave string) (modelo.Numero, error) {
	var respuesta modelo.Respuesta
	err := b.Plex.JSON(ctx, servidor.BaseURI,
		"/library/metadata/"+js.CodificarComponente(clave),
		plex.Opciones{Token: servidor.Token, Plazo: plazoEdicion}, &respuesta)
	if err != nil {
		var falloPlex *fallo.Error
		if errors.As(err, &falloPlex) && falloPlex.Estado == 404 {
			return modelo.Numero{}, fallo.Nuevo(404, "No existe ese disco en Plex")
		}
		return modelo.Numero{}, err
	}
	if len(respuesta.MediaContainer.Metadata) == 0 {
		return modelo.Numero{}, fallo.Nuevo(404, "No existe ese disco en Plex")
	}
	return respuesta.MediaContainer.Metadata[0].UpdatedAt, nil
}

// pistasUpdatedAt pide los hijos del elemento y devuelve el mayor updatedAt de
// sus pistas, o el cero si no hay ninguna.
func (b *Rutas) pistasUpdatedAt(ctx context.Context, servidor plex.Servidor, clave string) (modelo.Numero, error) {
	var respuesta modelo.Respuesta
	err := b.Plex.JSON(ctx, servidor.BaseURI,
		"/library/metadata/"+js.CodificarComponente(clave)+"/children",
		plex.Opciones{Token: servidor.Token, Plazo: plazoEdicion}, &respuesta)
	if err != nil {
		return modelo.Numero{}, err
	}
	var mayor modelo.Numero
	for _, pista := range respuesta.MediaContainer.Metadata {
		if pista.UpdatedAt.Valor() > mayor.Valor() {
			mayor = pista.UpdatedAt
		}
	}
	return mayor, nil
}

// esperarRefresco sondea la marca cada b.intervaloRefresco hasta que haya
// cambiado respecto a la inicial y dos lecturas seguidas den lo mismo (Plex se
// ha asentado), o hasta que venza b.topeRefresco. Cada sondeo se acota con lo
// que queda de tope, para no pasarse de él. Que venza el tope no es error,
// porque Plex puede no tocar nada si ya estaba al día. Un error de Plex corta
// y se devuelve; si el navegador corta, se deja de sondear y se devuelve su
// error.
func (b *Rutas) esperarRefresco(ctx context.Context, servidor plex.Servidor, clave string, antes modelo.Numero) (bool, error) {
	fin := time.Now().Add(b.topeRefresco)
	sondeo := time.NewTicker(b.intervaloRefresco)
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
			ahora, err := b.marcaUpdatedAt(ctxSondeo, servidor, clave)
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
			// Se ha asentado cuando ya había cambiado y esta lectura repite
			// la anterior.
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
