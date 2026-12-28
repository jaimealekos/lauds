// Montaje de las colecciones de Plex a partir de la etiqueta 2.
package plexreader

import (
	"fmt"

	"lauds/common/model"
)

// populateCollections enlaza cada colección con los elementos de su misma
// biblioteca que llevan una etiqueta 2 igual a su título.
func populateCollections(result *metadataResult, report *model.Report) {
	for _, work := range result.collections {
		coll := work.coll
		coll.ItemIDs = []string{}
		for _, item := range result.items {
			if item.LibraryID != coll.LibraryID {
				continue
			}
			if containsText(item.Collections, coll.Title) {
				coll.ItemIDs = append(coll.ItemIDs, item.ID)
			}
		}
		if len(coll.ItemIDs) == 0 {
			report.AddWarning(fmt.Sprintf("colección %d: sin elementos", work.native))
		}
	}
}
