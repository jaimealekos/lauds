// Interfaces que un módulo pide a otro por Host.Lookup. Solo tipos, sin estado.
package services

import (
	"context"
	"net/http"

	"lauds/common/catalog"
	"lauds/common/model"
	"lauds/common/syncpack"
)

// Catalog es lo que ofrece biblioteca como "biblioteca.catalog".
type Catalog interface {
	Loaded() bool
	Snapshot() *model.Snapshot // instantánea vigente (nil hasta la primera lectura)
	Item(id string) (catalog.ItemDetail, bool)
	Deleted() (map[string]bool, error) // rutas borradas por el borrado de salud (removal.Deleted)
	Generation() uint64                // sube con cada instantánea nueva y con cada borrado
}

// Sync es lo que ofrece biblioteca como "biblioteca.sync": un módulo publica
// sus familias en los paquetes de sincronización.
type Sync interface {
	SetExtension(name string, ext *syncpack.Extension) (changed bool) // ext nil = "<name>": null
	ChunkRows() int                                                   // filas objetivo por paquete, para construir familias propias
}

// Images es lo que ofrece biblioteca como "biblioteca.images": un módulo sirve
// imágenes propias bajo /api/biblioteca/img/{w}/<prefix>...
type Images interface {
	AddSource(prefix string, h http.Handler)
}

// Refresher es lo que ofrece biblioteca como "biblioteca.refresh": pedir una
// relectura de Plex.
type Refresher interface {
	Refresh(ctx context.Context) error // síncrona (la de POST /api/plex/refresh)
	RefreshInBackground() bool         // false si ya hay una en marcha
}
