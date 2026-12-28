// Tipos, constantes y errores del módulo cine.
package cine

import (
	"errors"
	"time"
)

var (
	// ErrNoDB indica que todavía no existe la base de cine.
	ErrNoDB = errors.New("aún no hay base de cine")
	// ErrNotFound indica que el título o la persona no están en la base.
	ErrNotFound = errors.New("no está en la base de cine")
	// ErrBadID indica un id de IMDb con formato inválido.
	ErrBadID = errors.New("id de IMDb no válido")
	// ErrShrunk indica que la base nueva sería demasiado pequeña.
	ErrShrunk = errors.New("la base nueva es demasiado pequeña")
	// ErrNoMeta indica que faltan los intermedios (meta.json).
	ErrNoMeta = errors.New("intermedios incompletos: falta meta.json")
)

// BuildOptions configura la construcción de cine.db.
type BuildOptions struct {
	SQLite    string        // programa sqlite3
	DBPath    string        // ruta de cine.db
	SourceDir string        // carpeta de los intermedios de imdb.Convert
	TMDbDir   string        // carpeta salida/ de tmdb ("" = sin TMDb)
	MinRatio  float64       // 0 = 0.9: la base nueva no puede tener menos de MinRatio × títulos, personas o créditos de la actual
	Timeout   time.Duration // 0 = 3 h para todo el proceso sqlite3
	Progress  func(string)  // puede ser nil
}

// Info es el resumen de una base de cine.
type Info struct {
	BuiltAt         time.Time `json:"built_at"`
	SourceAt        time.Time `json:"source_at"` // fecha de los ficheros de IMDb
	Titles          int64     `json:"titles"`
	People          int64     `json:"people"`
	Credits         int64     `json:"credits"`
	TMDbUpdatedAt   time.Time `json:"tmdb_updated_at"`
	TMDbFingerprint string    `json:"tmdb_fingerprint"`
	Photos          int64     `json:"photos"`
	Schema          int64     `json:"schema"` // versión de esquema (SchemaVersion); 1 si meta no la tiene
}

// Title es la ficha resumida de un título.
type Title struct {
	ID       string   `json:"id"`       // "tt0133093"
	Type     string   `json:"type"`     // movie, short, tvSeries… (titleType de IMDb)
	Name     string   `json:"name"`     // título en España si lo hay; si no, el principal
	Original string   `json:"original"` // título original si es distinto de Name; "" si no
	Year     int      `json:"year"`     // 0 = sin dato
	Runtime  int      `json:"runtime"`  // minutos; 0 = sin dato
	Genres   []string `json:"genres"`   // [] si no hay
	Rating   float64  `json:"rating"`   // 0 = sin nota
	Votes    int      `json:"votes"`
}

// PersonBrief es la ficha mínima de una persona.
type PersonBrief struct {
	ID          string   `json:"id"` // "nm0000206"
	Name        string   `json:"name"`
	Birth       int      `json:"birth"`        // 0 = sin dato
	Death       int      `json:"death"`        // 0 = sin dato o viva
	Professions []string `json:"professions"`  // primaryProfession de IMDb, [] si no hay
	CreditCount int      `json:"credit_count"` // credits_n
	Photo       string   `json:"photo"`        // clave de miniatura tmdb-<fichero> o ""
}

// Credit es un crédito de una persona con los datos del título.
type Credit struct {
	Person string `json:"person"` // id de la persona
	Role   string `json:"role"`   // director, writer, actor, cinematographer, editor, composer, producer, production_designer, casting_director
	Order  int    `json:"order"`  // ord
	Part   string `json:"part"`   // personaje o tarea; "" si no hay
	Title  Title  `json:"title"`
}

// Person es una persona con toda su filmografía.
type Person struct {
	PersonBrief
	Credits []Credit `json:"credits"` // por año descendente (sin año al final), luego Name, luego Role
}

// CastMember es un crédito dentro de la ficha de un título.
type CastMember struct {
	Person PersonBrief `json:"person"`
	Role   string      `json:"role"`
	Order  int         `json:"order"`
	Part   string      `json:"part"`
	Extra  bool        `json:"extra"`
}

// TitleCard es la ficha de un título con su reparto y equipo.
type TitleCard struct {
	Title   Title        `json:"title"`
	Credits []CastMember `json:"credits"` // por rol en el orden de RoleOrder, luego Order
}

// RoleOrder es el orden de los roles en una ficha de título.
var RoleOrder = []string{"director", "writer", "actor", "producer", "cinematographer", "editor", "composer", "production_designer", "casting_director", "visual_effects", "sound_department"}

// Library es lo que se precarga en el PC para los títulos de la biblioteca.
type Library struct {
	People    []LibraryPerson   // personas con algún crédito no figurante en un título de la biblioteca, por ID (orden de bytes)
	Casts     []Cast            // créditos de IMDb de los títulos de la biblioteca, por Title y luego Order
	FullCasts []FullCast        // créditos de TMDb de los títulos de la biblioteca, por Title y luego Order
	Credits   []LibraryCredit   // todos los créditos de esas personas, por Person y luego como Person.Credits
	Titles    map[string]*Title // cada título que sale en Credits, una sola vez (los créditos solo llevan su id)
}

// LibraryCredit es un crédito de Library.Credits; los datos del título están en Library.Titles[Title].
type LibraryCredit struct {
	Person string
	Title  string
	Role   string
	Order  int
	Part   string
}

// LibraryPerson es una persona de la biblioteca con el número de títulos
// de la biblioteca en los que tiene crédito.
type LibraryPerson struct {
	PersonBrief
	Owned int // títulos distintos de la biblioteca en los que tiene crédito
}

// Cast es un crédito de un título de la biblioteca.
type Cast struct {
	Title  string
	Person string
	Role   string
	Order  int
	Part   string
	Extra  bool `json:"extra"`
}

// FullCast es un crédito de TMDb de un título de la biblioteca con el nombre y
// el retrato de la persona.
type FullCast struct {
	Cast
	Name  string
	Photo string
}
