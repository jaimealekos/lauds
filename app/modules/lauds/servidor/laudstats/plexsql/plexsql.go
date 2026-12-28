// Lectura en solo lectura de la base de datos de Plex con `sqlite3`.
//
// Porta entero `starsmusic/app/plexdb.py` a los tipos de laudstats: convierte
// las filas que devuelve el programa sqlite3 en el catálogo, las escuchas, el
// espejo de estadísticas, las etiquetas, los similares y los ajustes,
// resolviendo en Go las trampas del esquema (guids duplicados, duración que
// vive en media_items y artista que miente). La base se lee siempre en modo
// lectura y nada de este paquete escribe.
//
// Las consultas van sin parámetros `?`: el sqlite3 de línea de órdenes no los
// admite, así que los ids de sección se formatean con strconv.FormatInt y se
// separan por comas, igual que la `marca` de plexdb.py:92.
package plexsql

import (
	"context"
	"strconv"
	"strings"

	"lauds/modules/lauds/servidor/laudstats/almacen"
	"lauds/modules/lauds/servidor/laudstats/sqlite"
)

// metadata_type de Plex (plexdb.py:33).
const (
	TipoArtista = 8
	TipoAlbum   = 9
	TipoPista   = 10
)

// TagSimilar es el tag_type de «artista similar» (plexdb.py:46).
const TagSimilar = 305

// clasesTag traduce un tag_type musical de Plex al nombre de clase que guarda
// laudstats (plexdb.py:36-45). Va privado para que nadie de fuera lo pueda
// mutar; la traducción se consulta con ClaseTag.
var clasesTag = map[int64]string{
	1:   "genero",
	300: "mood",
	301: "estilo",
	8:   "pais",
	318: "sello",
	302: "formato",
	303: "subformato",
	2:   "coleccion",
}

// tiposClase es la lista de tag_type musicales, en el orden del contrato.
var tiposClase = []int64{1, 2, 8, 300, 301, 302, 303, 318}

// ClaseTag traduce un tag_type musical de Plex al nombre de clase que guarda
// laudstats. false si no es uno de los tipos musicales conocidos.
func ClaseTag(tagType int64) (string, bool) {
	clase, ok := clasesTag[tagType]
	return clase, ok
}

// Consultador es lo que el Lector necesita de la base de Plex; las pruebas lo
// sustituyen por una función falsa.
type Consultador interface {
	Filas(ctx context.Context, sql string) ([]sqlite.Fila, error)
}

// Lector lee la base de Plex en solo lectura.
type Lector struct {
	consultador Consultador
}

// Nuevo crea un Lector que consulta por c.
func Nuevo(c Consultador) *Lector {
	return &Lector{consultador: c}
}

// formatearIDs convierte los ids de sección en la lista separada por comas que
// esperan las consultas (el `marca` de plexdb.py:92).
func formatearIDs(ids []int64) string {
	partes := make([]string, len(ids))
	for i, id := range ids {
		partes[i] = strconv.FormatInt(id, 10)
	}
	return strings.Join(partes, ",")
}

// texto devuelve el valor de la clave como texto, o "" si falta o es nulo.
func texto(f sqlite.Fila, clave string) string {
	v, _ := sqlite.Texto(f, clave)
	return v
}

// enteroPuntero devuelve el valor de la clave como *int64, o nil si falta o es
// nulo. Los campos anulables de almacen van como punteros.
func enteroPuntero(f sqlite.Fila, clave string) *int64 {
	v, ok := sqlite.Entero(f, clave)
	if !ok {
		return nil
	}
	return &v
}

// realPuntero devuelve el valor de la clave como *float64, o nil si falta o es
// nulo.
func realPuntero(f sqlite.Fila, clave string) *float64 {
	v, ok := sqlite.Real(f, clave)
	if !ok {
		return nil
	}
	return &v
}

// Consultas literales de plexdb.py.
const (
	sqlSecciones = `SELECT id, name FROM library_sections WHERE section_type=8 ORDER BY id`

	sqlCuentas = `SELECT id, name FROM accounts ORDER BY id`

	sqlDispositivos = `SELECT id, identifier, name, platform FROM devices ORDER BY id`

	sqlEstadisticas = `SELECT account_id, device_id, timespan, at, metadata_type, count, duration
  FROM statistics_media WHERE metadata_type=10`
)

// Secciones devuelve las secciones musicales (plexdb.py:61-65).
func (l *Lector) Secciones(ctx context.Context) ([]almacen.Seccion, error) {
	filas, err := l.consultador.Filas(ctx, sqlSecciones)
	if err != nil {
		return nil, err
	}
	secciones := make([]almacen.Seccion, 0, len(filas))
	for _, f := range filas {
		id, ok := sqlite.Entero(f, "id")
		if !ok {
			continue
		}
		secciones = append(secciones, almacen.Seccion{ID: id, Nombre: texto(f, "name")})
	}
	return secciones, nil
}

// Cuentas devuelve las cuentas de Plex; el nombre nulo queda como ""
// (plexdb.py:67-69).
func (l *Lector) Cuentas(ctx context.Context) ([]almacen.Cuenta, error) {
	filas, err := l.consultador.Filas(ctx, sqlCuentas)
	if err != nil {
		return nil, err
	}
	cuentas := make([]almacen.Cuenta, 0, len(filas))
	for _, f := range filas {
		id, ok := sqlite.Entero(f, "id")
		if !ok {
			continue
		}
		cuentas = append(cuentas, almacen.Cuenta{ID: id, Nombre: texto(f, "name")})
	}
	return cuentas, nil
}

// Dispositivos devuelve los dispositivos; identifier, name y platform nulos
// quedan como "" (plexdb.py:72-75).
func (l *Lector) Dispositivos(ctx context.Context) ([]almacen.Dispositivo, error) {
	filas, err := l.consultador.Filas(ctx, sqlDispositivos)
	if err != nil {
		return nil, err
	}
	dispositivos := make([]almacen.Dispositivo, 0, len(filas))
	for _, f := range filas {
		id, ok := sqlite.Entero(f, "id")
		if !ok {
			continue
		}
		dispositivos = append(dispositivos, almacen.Dispositivo{
			ID:            id,
			Identificador: texto(f, "identifier"),
			Nombre:        texto(f, "name"),
			Plataforma:    texto(f, "platform"),
		})
	}
	return dispositivos, nil
}

// Estadisticas devuelve el espejo de statistics_media de música (plexdb.py:156-161).
func (l *Lector) Estadisticas(ctx context.Context) ([]almacen.Stat, error) {
	filas, err := l.consultador.Filas(ctx, sqlEstadisticas)
	if err != nil {
		return nil, err
	}
	stats := make([]almacen.Stat, 0, len(filas))
	for _, f := range filas {
		cuenta, ok := sqlite.Entero(f, "account_id")
		if !ok {
			continue
		}
		dispositivo, ok := sqlite.Entero(f, "device_id")
		if !ok {
			continue
		}
		lapso, ok := sqlite.Entero(f, "timespan")
		if !ok {
			continue
		}
		en, ok := sqlite.Entero(f, "at")
		if !ok {
			continue
		}
		tipo, ok := sqlite.Entero(f, "metadata_type")
		if !ok {
			continue
		}
		stats = append(stats, almacen.Stat{
			Cuenta:      cuenta,
			Dispositivo: dispositivo,
			Lapso:       lapso,
			En:          en,
			Tipo:        tipo,
			Conteo:      enteroPuntero(f, "count"),
			DuracionS:   enteroPuntero(f, "duration"),
		})
	}
	return stats, nil
}
