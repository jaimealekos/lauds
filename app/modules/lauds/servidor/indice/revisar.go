// Comprobación barata de si el índice sigue valiendo.
//
// Contar pistas no basta: la música no crece, así que un índice validado solo
// por el total no se reconstruye nunca y las notas se quedan viejas. La señal
// que sí se mueve es lastRatedAt, la última valoración de la biblioteca, que
// sale de la misma petición ordenada por ella.
package indice

import (
	"context"
	"strconv"
	"time"

	"lauds/modules/lauds/servidor/modelo"
	"lauds/modules/lauds/servidor/plex"
)

// revisarCaducado envuelve la comprobación barata para que una sola
// gorrutina la haga a la vez por entrada: Obtener y Version pueden coincidir y
// no tiene sentido preguntar dos veces a Plex. Quien llega mientras otra
// revisa se queda con lo que ya hay.
func (a *Almacen) revisarCaducado(ctx context.Context, servidor plex.Servidor, seccionID int64, e *entrada, ttl time.Duration) bool {
	a.mu.Lock()
	if e.revisando {
		a.mu.Unlock()
		return false
	}
	e.revisando = true
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		e.revisando = false
		a.mu.Unlock()
	}()
	return a.caducado(ctx, servidor, seccionID, e, ttl)
}

// caducado es indexIsStale: dice si el índice de la sección hay que
// reconstruirlo. Un fallo de la consulta barata nunca caduca el índice: es
// mejor servir lo que hay que tumbar la petición.
func (a *Almacen) caducado(ctx context.Context, servidor plex.Servidor, seccionID int64, e *entrada, ttl time.Duration) bool {
	a.mu.Lock()
	construidoEn := e.construidoReal
	revisadoEn := e.revisadoEn
	a.mu.Unlock()
	if construidoEn == 0 {
		return true
	}

	ahora := a.ahora()
	ultima := revisadoEn
	if ultima == 0 {
		ultima = construidoEn
	}
	if ahora-ultima < ttl.Milliseconds() {
		return false
	}

	var respuesta modelo.Respuesta
	if err := a.cliente.JSON(ctx, servidor.BaseURI,
		"/library/sections/"+strconv.FormatInt(seccionID, 10)+
			"/all?type=10&sort=lastRatedAt:desc&X-Plex-Container-Start=0&X-Plex-Container-Size=1",
		plex.Opciones{Token: servidor.Token, Plazo: PlazoRevision}, &respuesta); err != nil {
		// plex ya registra los fallos de red y los plazos.
		return false
	}

	mc := respuesta.MediaContainer
	ultimaNota := int64(0)
	if len(mc.Metadata) > 0 {
		ultimaNota = mc.Metadata[0].LastRatedAt.Entero()
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	// Una construcción pudo publicar mientras se preguntaba.
	if !mc.TotalSize.Presente() || mc.TotalSize.Entero() != e.totalSize {
		return true
	}
	if ultimaNota != 0 && ultimaNota*1000 > e.construidoReal {
		return true
	}
	if ahora-e.construidoReal > EdadMaxima.Milliseconds() {
		return true
	}
	e.revisadoEn = ahora // la hora de antes de preguntar, como Node
	return false
}
