package podcasts

import (
	"context"
	"errors"
	"log"
	"time"

	"lauds/modules/lauds/servidor/ajustes"
)

// Arrancar pone en marcha la cola de descargas y el actualizador de feeds. No
// bloquea; el actualizador solo refresca cuando el módulo está encendido.
func (r *Rutas) Arrancar(ctx context.Context) {
	r.descargas.Arrancar(ctx)
	go r.bucleRefresco(ctx)
}

// bucleRefresco repite cada PodcastsMinutosRefresco: si el módulo está apagado
// no hace nada; si está encendido, refresca los feeds uno a uno.
func (r *Rutas) bucleRefresco(ctx context.Context) {
	for {
		minutos := r.ajustes().PodcastsMinutosRefresco
		if minutos < ajustes.PodcastsMinutosRefrescoMinimo {
			minutos = ajustes.PodcastsMinutosRefrescoMinimo
		}
		temporizador := time.NewTimer(time.Duration(minutos) * time.Minute)
		select {
		case <-ctx.Done():
			temporizador.Stop()
			return
		case <-temporizador.C:
		}
		if !r.ajustes().PodcastsActivo {
			continue
		}
		r.refrescarTodos(ctx)
	}
}

// refrescarTodos refresca los feeds de uno en uno: un podcast caído no para a
// los demás (queda anotado en el registro). Después dispara la auto-descarga.
func (r *Rutas) refrescarTodos(ctx context.Context) {
	for _, podcast := range r.almacen.Podcasts() {
		if ctx.Err() != nil {
			return
		}
		if err := r.refrescarPodcast(ctx, podcast.ID); err != nil {
			log.Printf("[podcasts] no se pudo refrescar %s (%s): %v", podcast.ID, podcast.Titulo, err)
		}
	}
	r.descargas.AutoDescargar()
}

// refrescarPodcast lee un feed con If-None-Match/If-Modified-Since y fusiona
// sus episodios. Un 304 no es error. Los avisos de favoritos no se anotan: se
// derivan de los episodios nuevos cada vez que el navegador pide /avisos.
func (r *Rutas) refrescarPodcast(ctx context.Context, id string) error {
	podcast, ok := r.almacen.Podcast(id)
	if !ok {
		return nil
	}
	etag, modificado := r.almacen.Cabeceras(id)
	canal, nuevoETag, nuevoModificado, err := r.leerFeed(ctx, podcast.Feed, etag, modificado)
	if errors.Is(err, errSinCambios) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = r.almacen.FusionarEpisodios(id, nuevoETag, nuevoModificado, canal.Episodios)
	return err
}
