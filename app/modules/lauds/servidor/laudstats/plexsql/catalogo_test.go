package plexsql

import (
	"context"
	"strings"
	"testing"

	"lauds/modules/lauds/servidor/laudstats/almacen"
	"lauds/modules/lauds/servidor/laudstats/sqlite"
)

// catalogoFalso devuelve las tablas sintéticas: la consulta de duraciones
// (media_items) recibe su tabla y el resto, los metadata_items.
func catalogoFalso(tab tablas) *consultadorFalso {
	return &consultadorFalso{responder: func(sql string) []sqlite.Fila {
		if strings.Contains(sql, "media_items") {
			return tab.MediaItems
		}
		return tab.MetadataItems
	}}
}

func buscarArtista(catalogo Catalogo, itemID int64) (almacen.Artista, bool) {
	for _, a := range catalogo.Artistas {
		if a.ItemID == itemID {
			return a, true
		}
	}
	return almacen.Artista{}, false
}

func buscarAlbum(catalogo Catalogo, itemID int64) (almacen.Album, bool) {
	for _, a := range catalogo.Albumes {
		if a.ItemID == itemID {
			return a, true
		}
	}
	return almacen.Album{}, false
}

func TestCatalogoArtistasYFirmas(t *testing.T) {
	tab := cargarTablas(t)
	l := Nuevo(catalogoFalso(tab))

	catalogo, err := l.Catalogo(context.Background(), []int64{18})
	if err != nil {
		t.Fatalf("Catalogo: %v", err)
	}

	nombre, ok := buscarArtista(catalogo, 100)
	if !ok || nombre.Nombre != "Astro" {
		t.Fatalf("artista 100 = %+v; se esperaba Astro", nombre)
	}
	if fantasma, ok := buscarArtista(catalogo, 500); !ok || fantasma.Nombre != "Fantasma Sort" {
		t.Fatalf("artista 500 = %+v; se esperaba Fantasma Sort (title_sort)", fantasma)
	}
	if varios, ok := buscarArtista(catalogo, 600); !ok || varios.Nombre != "Various Artists" {
		t.Fatalf("artista 600 = %+v; se esperaba Various Artists", varios)
	}

	album, ok := buscarAlbum(catalogo, 200)
	if !ok {
		t.Fatalf("no está el álbum 200")
	}
	if album.Anyo == nil || *album.Anyo != 1998 {
		t.Fatalf("Anyo del álbum 200 = %v; se esperaba 1998", album.Anyo)
	}
	if album.ArtistaID == nil || *album.ArtistaID != 100 {
		t.Fatalf("ArtistaID del álbum 200 = %v; se esperaba 100", album.ArtistaID)
	}

	if recopilatorio, ok := buscarAlbum(catalogo, 550); !ok || recopilatorio.ArtistaNombre != nil {
		t.Fatalf("álbum 550 (dos intérpretes) = %+v; ArtistaNombre debía ser nil", recopilatorio)
	}
	if jarrett, ok := buscarAlbum(catalogo, 520); !ok || jarrett.ArtistaNombre == nil || *jarrett.ArtistaNombre != "Keith Jarrett" {
		t.Fatalf("álbum 520 = %+v; se esperaba ArtistaNombre Keith Jarrett", jarrett)
	}
}

func TestCatalogoDedupeYDuraciones(t *testing.T) {
	tab := cargarTablas(t)
	l := Nuevo(catalogoFalso(tab))

	catalogo, err := l.Catalogo(context.Background(), []int64{18})
	if err != nil {
		t.Fatalf("Catalogo: %v", err)
	}

	veces := map[string]int{}
	for _, p := range catalogo.Pistas {
		veces[p.GUID]++
	}
	if veces["g1"] != 1 {
		t.Fatalf("el guid g1 aparece %d veces; se esperaba 1", veces["g1"])
	}

	for _, p := range catalogo.Pistas {
		if p.ItemID == 350 {
			t.Fatalf("el duplicado 350 no debía estar en el catálogo")
		}
		if p.ItemID == 400 {
			t.Fatalf("la peli 400 no debía estar en el catálogo")
		}
	}
	if veces["g_borrado"] != 0 {
		t.Fatalf("g_borrado no debía estar en el catálogo")
	}

	var g1 *almacen.Pista
	for i := range catalogo.Pistas {
		if catalogo.Pistas[i].ItemID == 300 {
			g1 = &catalogo.Pistas[i]
		}
	}
	if g1 == nil {
		t.Fatalf("no está la pista 300")
	}
	if g1.DuracionMS == nil || *g1.DuracionMS != 180000 {
		t.Fatalf("duración de g1 = %v; se esperaba 180000 (no 999999)", g1.DuracionMS)
	}

	// El fixture tiene 11 filas t=10 y 10 guids distintos: g1 deduplica 350.
	esperados := []int64{300, 301, 302, 511, 521, 531, 541, 551, 552, 611}
	if len(catalogo.Pistas) != len(esperados) {
		t.Fatalf("Catalogo devolvió %d pistas; se esperaban %d (%v)", len(catalogo.Pistas), len(esperados), esperados)
	}
	for i, p := range catalogo.Pistas {
		if p.ItemID != esperados[i] {
			t.Fatalf("pista %d = item %d; se esperaba %d (orden creciente)", i, p.ItemID, esperados[i])
		}
	}
}

func TestFirmaUnica(t *testing.T) {
	// Varias pistas con la misma firma: el conjunto resultante tiene un nombre.
	nombres := map[string]bool{}
	for _, firma := range []string{"Keith Jarrett", "Keith Jarrett", "Keith Jarrett"} {
		nombres[firma] = true
	}
	if nombre, ok := firmaUnica(nombres); !ok || nombre != "Keith Jarrett" {
		t.Fatalf("firmaUnica con una firma = %q, %v; se esperaba Keith Jarrett, true", nombre, ok)
	}

	// Recopilatorio: dos firmas distintas -> sin artista.
	if _, ok := firmaUnica(map[string]bool{"MC Uno": true, "MC Dos": true}); ok {
		t.Fatalf("firmaUnica con dos firmas devolvió true; se esperaba false")
	}

	// Sin firmas -> sin artista.
	if _, ok := firmaUnica(map[string]bool{}); ok {
		t.Fatalf("firmaUnica sin firmas devolvió true; se esperaba false")
	}
}

func TestCatalogoSQL(t *testing.T) {
	tab := cargarTablas(t)
	f := catalogoFalso(tab)
	l := Nuevo(f)

	if _, err := l.Catalogo(context.Background(), []int64{18}); err != nil {
		t.Fatalf("Catalogo: %v", err)
	}
	if len(f.sqls) != 2 {
		t.Fatalf("Catalogo hizo %d consultas; se esperaban 2", len(f.sqls))
	}
	if !strings.Contains(f.sqls[0], "metadata_type IN (8,9,10)") || !strings.Contains(f.sqls[0], "ORDER BY id") {
		t.Fatalf("SQL del catálogo inesperada: %s", f.sqls[0])
	}
	if !strings.Contains(f.sqls[0], "library_section_id IN (18)") {
		t.Fatalf("la SQL del catálogo no filtra la sección: %s", f.sqls[0])
	}
	if !strings.Contains(f.sqls[1], "FROM media_items") || !strings.Contains(f.sqls[1], "MIN(duration)") {
		t.Fatalf("SQL de duraciones inesperada: %s", f.sqls[1])
	}
}
