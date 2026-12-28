package trabajos

import (
	"context"

	"lauds/modules/lauds/servidor/edicion/etiquetas"
	"lauds/modules/lauds/servidor/edicion/plexed"
	"lauds/modules/lauds/servidor/indice"
	"lauds/modules/lauds/servidor/modelo"
	"lauds/modules/lauds/servidor/musicbrainz"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/soulseek/busqueda"
	"lauds/modules/lauds/servidor/soulseek/descargas"
	"lauds/modules/lauds/servidor/soulseek/procesado"
	"lauds/modules/lauds/servidor/soulseek/protocolo"
)

// Descarga es lo que se usa de *descargas.Descarga.
type Descarga interface {
	Estado() descargas.Instantanea
	Cambios() <-chan struct{}
	Hecho() <-chan struct{}
	Cancelar()
}

// Descargas es *descargas.Gestor envuelto: su Encolar devuelve *Descarga y el
// adaptador vive en soulseek-rutas.
type Descargas interface {
	Encolar(ctx context.Context, usuario, rutaRed, rutaLocal string, tamano int64) (Descarga, error)
	FolderContents(ctx context.Context, usuario, carpeta string) ([]protocolo.Carpeta, error)
}

// Buscador lo cumple *busqueda.Buscador.
type Buscador interface {
	Lanzar(consulta string) (string, error)
	Ver(id string) (busqueda.Instantanea, error)
	Esperar(ctx context.Context, id string) (busqueda.Instantanea, error)
}

// MusicBrainz lo cumple *musicbrainz.Cliente.
type MusicBrainz interface {
	Disco(ctx context.Context, rgmbid string) (musicbrainz.DiscoMB, error)
	Portada(ctx context.Context, rgmbid string, tamano int) ([]byte, string, error)
}

// Etiquetas lee y escribe las etiquetas de un fichero de audio.
type Etiquetas interface {
	Leer(ruta string) (etiquetas.Etiquetas, error)
	Escribir(ruta string, c etiquetas.Cambios) error
}

// EtiquetasReales llama a etiquetas.Leer y etiquetas.Escribir.
type EtiquetasReales struct{}

// Leer cumple Etiquetas.
func (EtiquetasReales) Leer(ruta string) (etiquetas.Etiquetas, error) { return etiquetas.Leer(ruta) }

// Escribir cumple Etiquetas.
func (EtiquetasReales) Escribir(ruta string, c etiquetas.Cambios) error {
	return etiquetas.Escribir(ruta, c)
}

// Caratulas resuelve la carátula que el usuario eligió a mano en la pestaña
// Procesar (T41): de Cover Art Archive (origen musicbrainz) o de iTunes. La
// implementa soulseek-rutas con su cliente de MusicBrainz y su cliente HTTP;
// nil = no se puede forzar ninguna carátula.
type Caratulas interface {
	ResolverCaratula(ctx context.Context, c CaratulaForzada) (procesado.Elegida, error)
}

// Plex lo cumple *plexed.Plex.
type Plex interface {
	Secciones(ctx context.Context, srv plex.Servidor) ([]plexed.Seccion, error)
	EscanearCarpeta(ctx context.Context, srv plex.Servidor, seccion int64, carpeta string) (bool, error)
}

// Indice lo cumple *indice.Almacen.
type Indice interface {
	Reconstruir(ctx context.Context, srv plex.Servidor, seccion indice.Seccion) error
	PistasDe(ctx context.Context, srv plex.Servidor, seccion indice.Seccion) ([]modelo.Pista, error)
}
