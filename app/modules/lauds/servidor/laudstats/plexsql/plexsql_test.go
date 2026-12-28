package plexsql

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"lauds/modules/lauds/servidor/laudstats/almacen"
	"lauds/modules/lauds/servidor/laudstats/sqlite"
)

// consultadorFalso sustituye a sqlite.Ejecutor: recibe la consulta, la
// registra y devuelve las filas que le diga responder. Con err devuelve error.
type consultadorFalso struct {
	responder func(sql string) []sqlite.Fila
	err       error
	llamadas  int
	sqls      []string
}

func (c *consultadorFalso) Filas(_ context.Context, sql string) ([]sqlite.Fila, error) {
	c.llamadas++
	c.sqls = append(c.sqls, sql)
	if c.err != nil {
		return nil, c.err
	}
	if c.responder == nil {
		return nil, nil
	}
	return c.responder(sql), nil
}

// tablas son las tablas sintéticas de testdata/tablas.json.
type tablas struct {
	LibrarySections   []sqlite.Fila `json:"library_sections"`
	Accounts          []sqlite.Fila `json:"accounts"`
	Devices           []sqlite.Fila `json:"devices"`
	MetadataItems     []sqlite.Fila `json:"metadata_items"`
	MediaItems        []sqlite.Fila `json:"media_items"`
	MetadataItemViews []sqlite.Fila `json:"metadata_item_views"`
	StatisticsMedia   []sqlite.Fila `json:"statistics_media"`
	Etiquetas         []sqlite.Fila `json:"etiquetas"`
	Similares         []sqlite.Fila `json:"similares"`
	Ajustes           []sqlite.Fila `json:"ajustes"`
}

// cargarTablas lee testdata/tablas.json con UseNumber, como la salida real de
// sqlite3 -json.
func cargarTablas(t *testing.T) tablas {
	t.Helper()
	datos, err := os.ReadFile("testdata/tablas.json")
	if err != nil {
		t.Fatalf("no se pudo leer testdata/tablas.json: %v", err)
	}
	var ts tablas
	dec := json.NewDecoder(bytes.NewReader(datos))
	dec.UseNumber()
	if err := dec.Decode(&ts); err != nil {
		t.Fatalf("tablas.json inválido: %v", err)
	}
	return ts
}

// filtrar devuelve las filas que cumplen incluir.
func filtrar(filas []sqlite.Fila, incluir func(sqlite.Fila) bool) []sqlite.Fila {
	resultado := make([]sqlite.Fila, 0, len(filas))
	for _, f := range filas {
		if incluir(f) {
			resultado = append(resultado, f)
		}
	}
	return resultado
}

func TestClaseTag(t *testing.T) {
	casos := map[int64]string{
		1:   "genero",
		2:   "coleccion",
		8:   "pais",
		300: "mood",
		301: "estilo",
		302: "formato",
		303: "subformato",
		318: "sello",
	}
	for tagType, clase := range casos {
		got, ok := ClaseTag(tagType)
		if !ok || got != clase {
			t.Errorf("ClaseTag(%d) = %q, %v; se esperaba %q, true", tagType, got, ok, clase)
		}
	}
	for _, tagType := range []int64{0, TagSimilar, 999} {
		if _, ok := ClaseTag(tagType); ok {
			t.Errorf("ClaseTag(%d) devolvió true; se esperaba false", tagType)
		}
	}
}

func TestNuevoGuardaConsultador(t *testing.T) {
	f := &consultadorFalso{}
	l := Nuevo(f)
	if l.consultador != f {
		t.Fatal("l.consultador no es el consultador recibido")
	}
}

func TestIDsVaciosNoConsultan(t *testing.T) {
	f := &consultadorFalso{}
	l := Nuevo(f)
	ctx := context.Background()

	catalogo, err := l.Catalogo(ctx, nil)
	if err != nil {
		t.Fatalf("Catalogo con ids vacía: %v", err)
	}
	if len(catalogo.Artistas) != 0 || len(catalogo.Albumes) != 0 || len(catalogo.Pistas) != 0 {
		t.Fatalf("Catalogo con ids vacía devolvió %+v; se esperaba todo vacío", catalogo)
	}

	vistas, err := l.Vistas(ctx, []int64{}, 0)
	if err != nil || len(vistas) != 0 {
		t.Fatalf("Vistas con ids vacía = %d filas, %v; se esperaba 0, nil", len(vistas), err)
	}
	etiquetas, err := l.Etiquetas(ctx, nil)
	if err != nil || len(etiquetas) != 0 {
		t.Fatalf("Etiquetas con ids vacía = %d filas, %v; se esperaba 0, nil", len(etiquetas), err)
	}
	similares, err := l.Similares(ctx, nil)
	if err != nil || len(similares) != 0 {
		t.Fatalf("Similares con ids vacía = %d filas, %v; se esperaba 0, nil", len(similares), err)
	}
	ajustes, err := l.Ajustes(ctx, nil)
	if err != nil || len(ajustes) != 0 {
		t.Fatalf("Ajustes con ids vacía = %d filas, %v; se esperaba 0, nil", len(ajustes), err)
	}

	if f.llamadas != 0 {
		t.Fatalf("se consultó la base %d veces con ids vacía; se esperaba 0", f.llamadas)
	}
}

func TestSecciones(t *testing.T) {
	f := &consultadorFalso{responder: func(string) []sqlite.Fila {
		return []sqlite.Fila{{"id": json.Number("18"), "name": "MUSICA"}}
	}}
	l := Nuevo(f)

	secciones, err := l.Secciones(context.Background())
	if err != nil {
		t.Fatalf("Secciones: %v", err)
	}
	if len(secciones) != 1 || secciones[0] != (almacen.Seccion{ID: 18, Nombre: "MUSICA"}) {
		t.Fatalf("Secciones = %+v; se esperaba [{18 MUSICA}]", secciones)
	}
}

func TestCuentasNombreNulo(t *testing.T) {
	f := &consultadorFalso{responder: func(string) []sqlite.Fila {
		return []sqlite.Fila{
			{"id": json.Number("1"), "name": "duenyo"},
			{"id": json.Number("7"), "name": nil},
		}
	}}
	l := Nuevo(f)

	cuentas, err := l.Cuentas(context.Background())
	if err != nil {
		t.Fatalf("Cuentas: %v", err)
	}
	if len(cuentas) != 2 || cuentas[0] != (almacen.Cuenta{ID: 1, Nombre: "duenyo"}) || cuentas[1] != (almacen.Cuenta{ID: 7, Nombre: ""}) {
		t.Fatalf("Cuentas = %+v; se esperaba [{1 duenyo} {7 }]", cuentas)
	}
}

func TestDispositivosNulos(t *testing.T) {
	f := &consultadorFalso{responder: func(string) []sqlite.Fila {
		return []sqlite.Fila{
			{"id": json.Number("5"), "identifier": "aa", "name": "PORTATIL", "platform": "Windows"},
			{"id": json.Number("6"), "identifier": nil, "name": nil, "platform": nil},
		}
	}}
	l := Nuevo(f)

	dispositivos, err := l.Dispositivos(context.Background())
	if err != nil {
		t.Fatalf("Dispositivos: %v", err)
	}
	if len(dispositivos) != 2 {
		t.Fatalf("Dispositivos = %+v; se esperaban 2", dispositivos)
	}
	if dispositivos[1] != (almacen.Dispositivo{ID: 6}) {
		t.Fatalf("dispositivo nulo = %+v; se esperaba {6 \"\" \"\" \"\"}", dispositivos[1])
	}
}

func TestEstadisticas(t *testing.T) {
	tab := cargarTablas(t)
	musica := filtrar(tab.StatisticsMedia, func(f sqlite.Fila) bool {
		tipo, _ := sqlite.Entero(f, "metadata_type")
		return tipo == TipoPista
	})
	f := &consultadorFalso{responder: func(string) []sqlite.Fila { return musica }}
	l := Nuevo(f)

	stats, err := l.Estadisticas(context.Background())
	if err != nil {
		t.Fatalf("Estadisticas: %v", err)
	}
	if len(stats) != 2 {
		t.Fatalf("Estadisticas devolvió %d filas; se esperaban 2 (el vídeo queda fuera)", len(stats))
	}
	primera := stats[0]
	if primera.Cuenta != 1 || primera.Dispositivo != 5 || primera.Lapso != 3 || primera.En != 1699920000 || primera.Tipo != TipoPista {
		t.Fatalf("primera estadística = %+v", primera)
	}
	if primera.Conteo == nil || *primera.Conteo != 3 {
		t.Fatalf("Conteo = %v; se esperaba 3", primera.Conteo)
	}
	if primera.DuracionS == nil || *primera.DuracionS != 700 {
		t.Fatalf("DuracionS = %v; se esperaba 700", primera.DuracionS)
	}
	if !strings.Contains(f.sqls[0], "metadata_type=10") {
		t.Fatalf("la SQL de Estadisticas no filtra la música: %s", f.sqls[0])
	}
}

func TestErrorDeFilasSeDevuelve(t *testing.T) {
	fallo := errors.New("la base no responde")
	f := &consultadorFalso{err: fallo}
	l := Nuevo(f)
	ctx := context.Background()

	if _, err := l.Secciones(ctx); !errors.Is(err, fallo) {
		t.Fatalf("Secciones devolvió %v; se esperaba el error del consultador", err)
	}
	if _, err := l.Catalogo(ctx, []int64{18}); !errors.Is(err, fallo) {
		t.Fatalf("Catalogo devolvió %v; se esperaba el error del consultador", err)
	}
	if _, err := l.Vistas(ctx, []int64{18}, 0); !errors.Is(err, fallo) {
		t.Fatalf("Vistas devolvió %v; se esperaba el error del consultador", err)
	}
}
