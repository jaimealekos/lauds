// Tipos de los datos que laudstats acumula: las escuchas, el espejo de las
// estadísticas de Plex, el catálogo, las etiquetas, los similares y los ajustes.
//
// No hay SQLite: Go sin cgo no la trae en la biblioteca estándar y el proyecto
// no admite dependencias. El conjunto entero cabe de sobra en memoria (medido
// el 17-09: 17.582 escuchas, 35.370 pistas, 91.204 etiquetas, 14.277 similares
// y 11.226 ajustes), así que se guarda en memoria y se persiste en un JSON
// comprimido. Los nombres de campo son los de las tablas de starsmusic.db.
package almacen

// Los campos que en SQLite admiten NULL son punteros: nil = ausente. Los que no
// lo admiten son valores. Los identificadores de Plex son >= 1, así que un
// puntero a cero no aparece.

// Cuenta es una fila de cuentas.
type Cuenta struct {
	ID     int64  `json:"id"`
	Nombre string `json:"nombre"`
}

// Dispositivo es una fila de dispositivos.
type Dispositivo struct {
	ID            int64  `json:"id"`
	Identificador string `json:"identificador"`
	Nombre        string `json:"nombre"`
	Plataforma    string `json:"plataforma"`
}

// Seccion es una fila de secciones.
type Seccion struct {
	ID     int64  `json:"id"`
	Nombre string `json:"nombre"`
}

// Escucha es una fila de metadata_item_views ya resuelta (o una del historial
// HTTP en modo degradado). GUID es el guid de Plex, disponible solo en modo
// sqlite; en modo HTTP queda vacío y la clave de fusión es ItemID.
type Escucha struct {
	Cuenta      int64  `json:"cuenta"`
	Seccion     int64  `json:"seccion"`
	GUID        string `json:"guid"`
	Titulo      string `json:"titulo"`
	Album       string `json:"album"`
	Artista     string `json:"artista"`
	Indice      *int64 `json:"indice,omitempty"`
	Disco       *int64 `json:"disco,omitempty"`
	EscuchadoEn int64  `json:"escuchado_en"`
	Dispositivo *int64 `json:"dispositivo,omitempty"`
	DuracionMS  *int64 `json:"duracion_ms,omitempty"`
	ItemID      *int64 `json:"item_id,omitempty"`
	ArtistaID   *int64 `json:"artista_id,omitempty"`
}

// Stat es una fila de statistics_media (espejo acumulativo).
type Stat struct {
	Cuenta      int64  `json:"cuenta"`
	Dispositivo int64  `json:"dispositivo"`
	Lapso       int64  `json:"lapso"`
	En          int64  `json:"en"`
	Tipo        int64  `json:"tipo"`
	Conteo      *int64 `json:"conteo,omitempty"`
	DuracionS   *int64 `json:"duracion_s,omitempty"`
}

// Artista es una fila de artistas.
type Artista struct {
	ItemID  int64  `json:"item_id"`
	GUID    string `json:"guid"`
	Seccion int64  `json:"seccion"`
	Nombre  string `json:"nombre"`
}

// Album es una fila de albumes.
type Album struct {
	ItemID        int64   `json:"item_id"`
	GUID          string  `json:"guid"`
	Seccion       int64   `json:"seccion"`
	Titulo        string  `json:"titulo"`
	ArtistaID     *int64  `json:"artista_id,omitempty"`
	Anyo          *int64  `json:"anyo,omitempty"`
	ArtistaNombre *string `json:"artista_nombre,omitempty"`
}

// Pista es una fila de pistas.
type Pista struct {
	ItemID     int64  `json:"item_id"`
	GUID       string `json:"guid"`
	Seccion    int64  `json:"seccion"`
	Titulo     string `json:"titulo"`
	AlbumID    *int64 `json:"album_id,omitempty"`
	Indice     *int64 `json:"indice,omitempty"`
	DuracionMS *int64 `json:"duracion_ms,omitempty"`
}

// Etiqueta es una fila de etiquetas.
type Etiqueta struct {
	TipoItem int64  `json:"tipo_item"`
	ItemID   int64  `json:"item_id"`
	Clase    string `json:"clase"`
	Valor    string `json:"valor"`
}

// Similar es una fila de similares.
type Similar struct {
	ArtistaID int64  `json:"artista_id"`
	Similar   string `json:"similar"`
}

// Ajuste es una fila de ajustes.
type Ajuste struct {
	Cuenta      int64    `json:"cuenta"`
	GUID        string   `json:"guid"`
	Tipo        int64    `json:"tipo"`
	Rating      *float64 `json:"rating,omitempty"`
	VistoN      *int64   `json:"visto_n,omitempty"`
	Saltos      *int64   `json:"saltos,omitempty"`
	UltimoVisto *int64   `json:"ultimo_visto,omitempty"`
	UltimoSalto *int64   `json:"ultimo_salto,omitempty"`
}

// Reasignacion es una pista de Plex que cambió de clave (y quizá de guid).
type Reasignacion struct {
	ItemViejo int64  `json:"item_viejo"`
	ItemNuevo int64  `json:"item_nuevo"`
	GUIDViejo string `json:"guid_viejo,omitempty"`
	GUIDNuevo string `json:"guid_nuevo,omitempty"`
	En        int64  `json:"en"` // unix s
}

// Datos es todo lo guardado. Quien lo recibe de Datos() NO lo modifica.
type Datos struct {
	Version        int               `json:"version"`
	Meta           map[string]string `json:"meta"`
	Cuentas        []Cuenta          `json:"cuentas"`
	Dispositivos   []Dispositivo     `json:"dispositivos"`
	Secciones      []Seccion         `json:"secciones"`
	Escuchas       []Escucha         `json:"escuchas"`
	Stats          []Stat            `json:"stats_plex"`
	Artistas       []Artista         `json:"artistas"`
	Albumes        []Album           `json:"albumes"`
	Pistas         []Pista           `json:"pistas"`
	Etiquetas      []Etiqueta        `json:"etiquetas"`
	Similares      []Similar         `json:"similares"`
	Ajustes        []Ajuste          `json:"ajustes"`
	Reasignaciones []Reasignacion    `json:"reasignaciones"`
}

// VersionActual es la versión del fichero que escribe esta versión del código.
const VersionActual = 1

// DatosVacios devuelve Datos con Meta no nil y todas las listas vacías, nunca
// nil (una lista vacía sale []).
func DatosVacios() *Datos {
	d := &Datos{Version: VersionActual}
	normalizar(d)
	return d
}

// Vacio es true si no hay ni una escucha ni una pista.
func (d *Datos) Vacio() bool {
	return len(d.Escuchas) == 0 && len(d.Pistas) == 0
}
