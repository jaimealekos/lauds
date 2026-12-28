// Catálogo de las secciones musicales: artistas, álbumes y pistas con la
// duración real de media_items y el dedupe por guid (plexdb.py:78-140).
package plexsql

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"lauds/modules/lauds/servidor/laudstats/almacen"
	"lauds/modules/lauds/servidor/laudstats/sqlite"
)

// Catalogo es lo que devuelve Catalogo(): artistas, álbumes y pistas ya
// deduplicados por guid.
type Catalogo struct {
	Artistas []almacen.Artista
	Albumes  []almacen.Album
	Pistas   []almacen.Pista
}

const (
	sqlCatalogo = `SELECT id, guid, library_section_id s, metadata_type t, title, title_sort,
       original_title, parent_id, "index" idx, year
  FROM metadata_items
 WHERE library_section_id IN (%s) AND metadata_type IN (8,9,10)
 ORDER BY id`

	sqlDuraciones = `SELECT metadata_item_id mid, MIN(duration) d
  FROM media_items WHERE duration IS NOT NULL GROUP BY 1`
)

// Catalogo vuelca artistas, álbumes y pistas de las secciones ids, resuelve el
// artista del álbum por las firmas de sus pistas y deduplica por guid
// (plexdb.py:78-140). Con ids vacía no consulta y devuelve listas vacías.
func (l *Lector) Catalogo(ctx context.Context, ids []int64) (Catalogo, error) {
	vacio := Catalogo{
		Artistas: make([]almacen.Artista, 0),
		Albumes:  make([]almacen.Album, 0),
		Pistas:   make([]almacen.Pista, 0),
	}
	if len(ids) == 0 {
		return vacio, nil
	}

	filas, err := l.consultador.Filas(ctx, fmt.Sprintf(sqlCatalogo, formatearIDs(ids)))
	if err != nil {
		return Catalogo{}, err
	}

	artistas := make([]almacen.Artista, 0)
	albumes := make([]almacen.Album, 0)
	pistas := make([]almacen.Pista, 0)
	indicesAlbum := make(map[int64]int)
	firmas := make(map[int64]map[string]bool)

	for _, f := range filas {
		id, ok := sqlite.Entero(f, "id")
		if !ok {
			continue
		}
		guid, ok := sqlite.Texto(f, "guid")
		if !ok {
			continue
		}
		seccion, ok := sqlite.Entero(f, "s")
		if !ok {
			continue
		}
		tipo, ok := sqlite.Entero(f, "t")
		if !ok {
			continue
		}
		switch tipo {
		case TipoArtista:
			artistas = append(artistas, almacen.Artista{
				ItemID:  id,
				GUID:    guid,
				Seccion: seccion,
				Nombre:  nombreArtista(f),
			})
		case TipoAlbum:
			albumes = append(albumes, almacen.Album{
				ItemID:    id,
				GUID:      guid,
				Seccion:   seccion,
				Titulo:    texto(f, "title"),
				ArtistaID: enteroPuntero(f, "parent_id"),
				Anyo:      enteroPuntero(f, "year"),
			})
			indicesAlbum[id] = len(albumes) - 1
		case TipoPista:
			albumID := enteroPuntero(f, "parent_id")
			pistas = append(pistas, almacen.Pista{
				ItemID:  id,
				GUID:    guid,
				Seccion: seccion,
				Titulo:  texto(f, "title"),
				AlbumID: albumID,
				Indice:  enteroPuntero(f, "idx"),
			})
			if firma := strings.TrimSpace(texto(f, "original_title")); firma != "" && albumID != nil {
				if firmas[*albumID] == nil {
					firmas[*albumID] = make(map[string]bool)
				}
				firmas[*albumID][firma] = true
			}
		}
	}

	// Un solo intérprete entre las pistas del disco -> es el artista del álbum.
	// Con varios es un recopilatorio y no se le pone nombre (plexdb.py:120-125).
	for albumID, nombres := range firmas {
		nombre, ok := firmaUnica(nombres)
		if !ok {
			continue
		}
		indice, ok := indicesAlbum[albumID]
		if !ok {
			continue
		}
		albumes[indice].ArtistaNombre = &nombre
	}

	// La duración real vive en media_items; los duplicados son el mismo fichero
	// re-escaneado y gana el item de menor id (plexdb.py:127-139).
	var durPorItem map[int64]int64
	if len(pistas) > 0 {
		filasDur, err := l.consultador.Filas(ctx, sqlDuraciones)
		if err != nil {
			return Catalogo{}, err
		}
		durPorItem = make(map[int64]int64, len(filasDur))
		for _, f := range filasDur {
			mid, ok := sqlite.Entero(f, "mid")
			if !ok {
				continue
			}
			d, ok := sqlite.Entero(f, "d")
			if !ok {
				continue
			}
			durPorItem[mid] = d
		}
	}

	sort.Slice(pistas, func(i, j int) bool { return pistas[i].ItemID < pistas[j].ItemID })
	return Catalogo{
		Artistas: artistas,
		Albumes:  albumes,
		Pistas:   deduplicarPorGUID(pistas, durPorItem),
	}, nil
}

// nombreArtista resuelve el nombre de un artista: title, si no title_sort, si no
// original_title, recortado (plexdb.py:102-109).
func nombreArtista(f sqlite.Fila) string {
	nombre := texto(f, "title")
	if nombre == "" {
		nombre = texto(f, "title_sort")
	}
	if nombre == "" {
		nombre = texto(f, "original_title")
	}
	return strings.TrimSpace(nombre)
}

// firmaUnica elige el intérprete de un álbum a partir de las firmas de sus
// pistas: devuelve el nombre solo si todas coinciden en uno; false con cero
// firmas o con varias (recopilatorio) (plexdb.py:120-125).
func firmaUnica(nombres map[string]bool) (string, bool) {
	if len(nombres) != 1 {
		return "", false
	}
	for nombre := range nombres {
		return nombre, true
	}
	return "", false
}

// deduplicarPorGUID deja la primera pista de cada guid, en orden de item_id
// creciente, y le pone la duración del item de menor id que la tenga
// (plexdb.py:136-139).
func deduplicarPorGUID(pistas []almacen.Pista, durPorItem map[int64]int64) []almacen.Pista {
	durPorGUID := make(map[string]int64)
	for _, pista := range pistas {
		if _, hay := durPorGUID[pista.GUID]; hay {
			continue
		}
		if d, ok := durPorItem[pista.ItemID]; ok {
			durPorGUID[pista.GUID] = d
		}
	}

	vistos := make(map[string]bool)
	resultado := make([]almacen.Pista, 0, len(pistas))
	for _, pista := range pistas {
		if vistos[pista.GUID] {
			continue
		}
		vistos[pista.GUID] = true
		if d, ok := durPorGUID[pista.GUID]; ok {
			duracion := d
			pista.DuracionMS = &duracion
		}
		resultado = append(resultado, pista)
	}
	return resultado
}
