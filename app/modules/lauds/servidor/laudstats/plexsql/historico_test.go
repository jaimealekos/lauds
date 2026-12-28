package plexsql

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"lauds/modules/lauds/servidor/laudstats/sqlite"
)

func TestVistas(t *testing.T) {
	tab := cargarTablas(t)
	var sqlVista string
	f := &consultadorFalso{responder: func(sql string) []sqlite.Fila {
		sqlVista = sql
		return filtrar(tab.MetadataItemViews, func(f sqlite.Fila) bool {
			seccion, _ := sqlite.Entero(f, "seccion")
			return seccion == 18
		})
	}}
	l := Nuevo(f)

	escuchas, err := l.Vistas(context.Background(), []int64{18}, 0)
	if err != nil {
		t.Fatalf("Vistas: %v", err)
	}
	if len(escuchas) != 6 {
		t.Fatalf("Vistas devolvió %d filas; se esperaban 6 (la peli queda fuera)", len(escuchas))
	}
	if escuchas[0].GUID != "g1" || escuchas[0].EscuchadoEn != 1700000000 {
		t.Fatalf("primera escucha = %+v", escuchas[0])
	}
	if escuchas[0].Indice == nil || *escuchas[0].Indice != 1 || escuchas[0].Disco == nil || *escuchas[0].Disco != 1 {
		t.Fatalf("índice/disco de la primera escucha = %+v", escuchas[0])
	}
	if escuchas[0].Dispositivo == nil || *escuchas[0].Dispositivo != 5 {
		t.Fatalf("dispositivo de la primera escucha = %v", escuchas[0].Dispositivo)
	}

	borrada := escuchas[len(escuchas)-1]
	if borrada.GUID != "g_borrado" || borrada.Titulo != "Sin item" || borrada.Album != "Perdido" || borrada.Artista != "Fantasma" {
		t.Fatalf("escucha sin item = %+v", borrada)
	}
	if borrada.DuracionMS != nil || borrada.ItemID != nil || borrada.ArtistaID != nil {
		t.Fatalf("la escucha sin item debía llevar DuracionMS, ItemID y ArtistaID nil: %+v", borrada)
	}

	for i := 1; i < len(escuchas); i++ {
		if escuchas[i-1].EscuchadoEn > escuchas[i].EscuchadoEn {
			t.Fatalf("las escuchas no salen por viewed_at creciente: %d antes que %d",
				escuchas[i-1].EscuchadoEn, escuchas[i].EscuchadoEn)
		}
	}

	if !strings.Contains(sqlVista, "metadata_type=10") || !strings.Contains(sqlVista, "viewed_at >= 0") {
		t.Fatalf("la SQL de Vistas no filtra la música o el desde: %s", sqlVista)
	}
}

func TestVistasSaltaFilaSinViewedAt(t *testing.T) {
	tab := cargarTablas(t)
	filas := filtrar(tab.MetadataItemViews, func(f sqlite.Fila) bool {
		seccion, _ := sqlite.Entero(f, "seccion")
		return seccion == 18
	})
	filas = append(filas, sqlite.Fila{
		"account_id": json.Number("1"),
		"guid":       "gx",
		"seccion":    json.Number("18"),
		"viewed_at":  nil,
	})
	f := &consultadorFalso{responder: func(string) []sqlite.Fila { return filas }}
	l := Nuevo(f)

	escuchas, err := l.Vistas(context.Background(), []int64{18}, 0)
	if err != nil {
		t.Fatalf("Vistas: %v", err)
	}
	if len(escuchas) != 6 {
		t.Fatalf("Vistas devolvió %d filas; la fila sin viewed_at debía saltarse", len(escuchas))
	}
	for _, e := range escuchas {
		if e.GUID == "gx" {
			t.Fatalf("la fila sin viewed_at no debía aparecer")
		}
	}
}

func TestVistasConDesde(t *testing.T) {
	var sqlVista string
	f := &consultadorFalso{responder: func(sql string) []sqlite.Fila {
		sqlVista = sql
		return nil
	}}
	l := Nuevo(f)

	if _, err := l.Vistas(context.Background(), []int64{18, 2}, 1700000123); err != nil {
		t.Fatalf("Vistas: %v", err)
	}
	if !strings.Contains(sqlVista, "library_section_id IN (18,2)") || !strings.Contains(sqlVista, "viewed_at >= 1700000123") {
		t.Fatalf("SQL de Vistas inesperada: %s", sqlVista)
	}
}

func TestEtiquetas(t *testing.T) {
	tab := cargarTablas(t)
	filas := append([]sqlite.Fila{}, tab.Etiquetas...)
	filas = append(filas, sqlite.Fila{
		"t": json.Number("8"), "iid": json.Number("100"),
		"tt": json.Number("999"), "valor": "clase desconocida",
	})
	f := &consultadorFalso{responder: func(string) []sqlite.Fila { return filas }}
	l := Nuevo(f)

	etiquetas, err := l.Etiquetas(context.Background(), []int64{18})
	if err != nil {
		t.Fatalf("Etiquetas: %v", err)
	}
	if len(etiquetas) != 2 {
		t.Fatalf("Etiquetas devolvió %d filas; se esperaban 2", len(etiquetas))
	}
	esperadas := [2]struct {
		tipoItem, itemID int64
		clase, valor     string
	}{
		{8, 100, "genero", "Jazz"},
		{10, 300, "mood", "Hypnotic"},
	}
	for i, e := range etiquetas {
		if e.TipoItem != esperadas[i].tipoItem || e.ItemID != esperadas[i].itemID || e.Clase != esperadas[i].clase || e.Valor != esperadas[i].valor {
			t.Fatalf("etiqueta %d = %+v; se esperaba %+v", i, e, esperadas[i])
		}
	}

	sql := f.sqls[0]
	if !strings.Contains(sql, "mi.metadata_type IN (8,9,10)") || !strings.Contains(sql, "tt.tag_type IN (1,2,8,300,301,302,303,318)") {
		t.Fatalf("SQL de Etiquetas inesperada: %s", sql)
	}
}

func TestSimilaresSaltaVacios(t *testing.T) {
	tab := cargarTablas(t)
	filas := append([]sqlite.Fila{}, tab.Similares...)
	filas = append(filas, sqlite.Fila{"iid": json.Number("100"), "valor": ""})
	f := &consultadorFalso{responder: func(string) []sqlite.Fila { return filas }}
	l := Nuevo(f)

	similares, err := l.Similares(context.Background(), []int64{18})
	if err != nil {
		t.Fatalf("Similares: %v", err)
	}
	if len(similares) != 1 || similares[0].ArtistaID != 100 || similares[0].Similar != "Otro Astro" {
		t.Fatalf("Similares = %+v; se esperaba [{100 Otro Astro}]", similares)
	}

	sql := f.sqls[0]
	if !strings.Contains(sql, "mi.metadata_type=8") || !strings.Contains(sql, "tt.tag_type=305") {
		t.Fatalf("SQL de Similares inesperada: %s", sql)
	}
}

func TestAjustes(t *testing.T) {
	tab := cargarTablas(t)
	f := &consultadorFalso{responder: func(string) []sqlite.Fila { return tab.Ajustes }}
	l := Nuevo(f)

	ajustes, err := l.Ajustes(context.Background(), []int64{18})
	if err != nil {
		t.Fatalf("Ajustes: %v", err)
	}
	if len(ajustes) != 2 {
		t.Fatalf("Ajustes devolvió %d filas; se esperaban 2", len(ajustes))
	}

	g1 := ajustes[0]
	if g1.GUID != "g1" || g1.Rating == nil || *g1.Rating != 10.0 || g1.VistoN == nil || *g1.VistoN != 4 {
		t.Fatalf("ajuste g1 = %+v", g1)
	}
	if g1.Saltos == nil || *g1.Saltos != 0 || g1.UltimoSalto != nil {
		t.Fatalf("saltos de g1 = %v, último salto = %v; se esperaba 0 y nil", g1.Saltos, g1.UltimoSalto)
	}

	g2 := ajustes[1]
	if g2.GUID != "g2" || g2.Rating != nil || g2.VistoN == nil || *g2.VistoN != 2 || g2.Saltos == nil || *g2.Saltos != 5 {
		t.Fatalf("ajuste g2 = %+v", g2)
	}
	if g2.UltimoVisto == nil || g2.UltimoSalto == nil {
		t.Fatalf("g2 debía traer último visto y último salto: %+v", g2)
	}

	sql := f.sqls[0]
	if !strings.Contains(sql, "metadata_type IN (8,9,10)") || !strings.Contains(sql, "GROUP BY guid") {
		t.Fatalf("SQL de Ajustes inesperada: %s", sql)
	}
}
