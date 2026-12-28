// Historial de escuchas, etiquetas, similares y ajustes de Plex
// (plexdb.py:143-206).
package plexsql

import (
	"context"
	"fmt"

	"lauds/modules/lauds/servidor/laudstats/almacen"
	"lauds/modules/lauds/servidor/laudstats/sqlite"
)

const (
	sqlVistas = `SELECT account_id, guid, library_section_id seccion,
       grandparent_title artista, parent_title album, title titulo,
       "index" indice, parent_index disco, viewed_at, device_id
  FROM metadata_item_views
 WHERE metadata_type=10 AND library_section_id IN (%s)
   AND viewed_at >= %d ORDER BY viewed_at`

	sqlEtiquetas = `SELECT mi.metadata_type t, tg.metadata_item_id iid,
       tt.tag_type tt, tt.tag valor
  FROM taggings tg
  JOIN tags tt ON tt.id=tg.tag_id
  JOIN metadata_items mi ON mi.id=tg.metadata_item_id
 WHERE mi.library_section_id IN (%s)
   AND mi.metadata_type IN (8,9,10)
   AND tt.tag_type IN (%s)`

	sqlSimilares = `SELECT tg.metadata_item_id iid, tt.tag valor
  FROM taggings tg
  JOIN tags tt ON tt.id=tg.tag_id
  JOIN metadata_items mi ON mi.id=tg.metadata_item_id
 WHERE mi.library_section_id IN (%s) AND mi.metadata_type=8
   AND tt.tag_type=305`

	sqlAjustes = `SELECT s.account_id, s.guid, mi.metadata_type tipo, s.rating,
       s.view_count, s.skip_count, s.last_viewed_at, s.last_skipped_at
  FROM metadata_item_settings s
  JOIN (SELECT guid, MIN(metadata_type) metadata_type, MIN(id)
          FROM metadata_items
         WHERE library_section_id IN (%s)
           AND metadata_type IN (8,9,10) GROUP BY guid) mi
    ON mi.guid=s.guid`
)

// Vistas devuelve las filas crudas de metadata_item_views de pistas musicales
// con viewed_at >= desde, en orden de viewed_at (plexdb.py:143-153). La
// duración, el ItemID y el ArtistaID van nil: los rellena la sincronización.
func (l *Lector) Vistas(ctx context.Context, ids []int64, desde int64) ([]almacen.Escucha, error) {
	if len(ids) == 0 {
		return make([]almacen.Escucha, 0), nil
	}
	filas, err := l.consultador.Filas(ctx, fmt.Sprintf(sqlVistas, formatearIDs(ids), desde))
	if err != nil {
		return nil, err
	}
	escuchas := make([]almacen.Escucha, 0, len(filas))
	for _, f := range filas {
		cuenta, ok := sqlite.Entero(f, "account_id")
		if !ok {
			continue
		}
		guid, ok := sqlite.Texto(f, "guid")
		if !ok {
			continue
		}
		seccion, ok := sqlite.Entero(f, "seccion")
		if !ok {
			continue
		}
		escuchado, ok := sqlite.Entero(f, "viewed_at")
		if !ok {
			continue
		}
		escuchas = append(escuchas, almacen.Escucha{
			Cuenta:      cuenta,
			Seccion:     seccion,
			GUID:        guid,
			Titulo:      texto(f, "titulo"),
			Album:       texto(f, "album"),
			Artista:     texto(f, "artista"),
			Indice:      enteroPuntero(f, "indice"),
			Disco:       enteroPuntero(f, "disco"),
			EscuchadoEn: escuchado,
			Dispositivo: enteroPuntero(f, "device_id"),
		})
	}
	return escuchas, nil
}

// Etiquetas devuelve las etiquetas musicales útiles (plexdb.py:164-179). Una
// fila cuyo tag_type no sea una clase conocida se salta.
func (l *Lector) Etiquetas(ctx context.Context, ids []int64) ([]almacen.Etiqueta, error) {
	if len(ids) == 0 {
		return make([]almacen.Etiqueta, 0), nil
	}
	sql := fmt.Sprintf(sqlEtiquetas, formatearIDs(ids), formatearIDs(tiposClase))
	filas, err := l.consultador.Filas(ctx, sql)
	if err != nil {
		return nil, err
	}
	etiquetas := make([]almacen.Etiqueta, 0, len(filas))
	for _, f := range filas {
		tipoItem, ok := sqlite.Entero(f, "t")
		if !ok {
			continue
		}
		itemID, ok := sqlite.Entero(f, "iid")
		if !ok {
			continue
		}
		tagType, ok := sqlite.Entero(f, "tt")
		if !ok {
			continue
		}
		clase, ok := ClaseTag(tagType)
		if !ok {
			continue
		}
		etiquetas = append(etiquetas, almacen.Etiqueta{
			TipoItem: tipoItem,
			ItemID:   itemID,
			Clase:    clase,
			Valor:    texto(f, "valor"),
		})
	}
	return etiquetas, nil
}

// Similares devuelve los artistas similares según los tags 305, saltando los
// valores vacíos (plexdb.py:182-192).
func (l *Lector) Similares(ctx context.Context, ids []int64) ([]almacen.Similar, error) {
	if len(ids) == 0 {
		return make([]almacen.Similar, 0), nil
	}
	filas, err := l.consultador.Filas(ctx, fmt.Sprintf(sqlSimilares, formatearIDs(ids)))
	if err != nil {
		return nil, err
	}
	similares := make([]almacen.Similar, 0, len(filas))
	for _, f := range filas {
		artistaID, ok := sqlite.Entero(f, "iid")
		if !ok {
			continue
		}
		valor, ok := sqlite.Texto(f, "valor")
		if !ok || valor == "" {
			continue
		}
		similares = append(similares, almacen.Similar{ArtistaID: artistaID, Similar: valor})
	}
	return similares, nil
}

// Ajustes devuelve ratings, conteos y saltos por (cuenta, guid) de items
// musicales (plexdb.py:195-206). Los numéricos anulables van como punteros.
func (l *Lector) Ajustes(ctx context.Context, ids []int64) ([]almacen.Ajuste, error) {
	if len(ids) == 0 {
		return make([]almacen.Ajuste, 0), nil
	}
	filas, err := l.consultador.Filas(ctx, fmt.Sprintf(sqlAjustes, formatearIDs(ids)))
	if err != nil {
		return nil, err
	}
	ajustes := make([]almacen.Ajuste, 0, len(filas))
	for _, f := range filas {
		cuenta, ok := sqlite.Entero(f, "account_id")
		if !ok {
			continue
		}
		guid, ok := sqlite.Texto(f, "guid")
		if !ok {
			continue
		}
		tipo, ok := sqlite.Entero(f, "tipo")
		if !ok {
			continue
		}
		ajustes = append(ajustes, almacen.Ajuste{
			Cuenta:      cuenta,
			GUID:        guid,
			Tipo:        tipo,
			Rating:      realPuntero(f, "rating"),
			VistoN:      enteroPuntero(f, "view_count"),
			Saltos:      enteroPuntero(f, "skip_count"),
			UltimoVisto: enteroPuntero(f, "last_viewed_at"),
			UltimoSalto: enteroPuntero(f, "last_skipped_at"),
		})
	}
	return ajustes, nil
}
