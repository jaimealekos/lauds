package model

import "time"

type Server string

const (
	ServerPlex     Server = "plex"
	ServerJellyfin Server = "jellyfin"
)

// Source dice de dónde sale una entidad.
type Source struct {
	Server   Server `json:"server"`
	NativeID string `json:"native_id"`
}

type LibraryKind string

const (
	LibraryMovies LibraryKind = "movies"
	LibraryShows  LibraryKind = "shows"
	LibraryMusic  LibraryKind = "music"
	LibraryVideos LibraryKind = "videos" // vídeos sin agente de metadatos (vídeos caseros)
	LibraryPhotos LibraryKind = "photos"
	LibraryOther  LibraryKind = "other"
)

type Library struct {
	ID       string            `json:"id"`
	Source   Source            `json:"source"`
	Name     string            `json:"name"`
	Kind     LibraryKind       `json:"kind"`
	Language string            `json:"language"`
	Paths    []string          `json:"paths"`   // carpetas raíz, tal cual en disco
	Details  map[string]string `json:"details"` // agente, escáner, tipo nativo…
}

type ItemKind string

const (
	KindMovie   ItemKind = "movie"
	KindShow    ItemKind = "show"
	KindSeason  ItemKind = "season"
	KindEpisode ItemKind = "episode"
	KindArtist  ItemKind = "artist"
	KindAlbum   ItemKind = "album"
	KindTrack   ItemKind = "track"
	KindVideo   ItemKind = "video" // elemento de una biblioteca LibraryVideos
	KindExtra   ItemKind = "extra" // tráiler, escena eliminada… asociado a otros elementos
)

type Item struct {
	ID             string            `json:"id"`
	Source         Source            `json:"source"`
	LibraryID      string            `json:"library_id"` // "" en extras sin biblioteca
	Kind           ItemKind          `json:"kind"`
	ParentID       string            `json:"parent_id"` // temporada→serie, episodio→temporada, álbum→artista, pista→álbum; "" si no hay
	ExtraOf        []string          `json:"extra_of"`  // solo extras: elementos a los que acompaña
	Title          string            `json:"title"`
	SortTitle      string            `json:"sort_title"`
	OriginalTitle  string            `json:"original_title"`
	Edition        string            `json:"edition"`
	Summary        string            `json:"summary"`
	Tagline        string            `json:"tagline"`
	ContentRating  string            `json:"content_rating"`
	Year           *int64            `json:"year"`
	ReleaseDate    string            `json:"release_date"` // AAAA-MM-DD o ""
	Index          *int64            `json:"index"`        // número de temporada, episodio, pista…
	AbsoluteIndex  *int64            `json:"absolute_index"`
	DurationMs     *int64            `json:"duration_ms"`
	CriticRating   *float64          `json:"critic_rating"`   // 0–10
	AudienceRating *float64          `json:"audience_rating"` // 0–10
	ExternalIDs    map[string]string `json:"external_ids"`
	Genres         []string          `json:"genres"`
	Countries      []string          `json:"countries"`
	Studios        []string          `json:"studios"`
	Networks       []string          `json:"networks"`
	Collections    []string          `json:"collections"` // nombres; la entidad está en Snapshot.Collections
	Labels         []string          `json:"labels"`
	Moods          []string          `json:"moods"`
	Styles         []string          `json:"styles"`
	Similar        []string          `json:"similar"`
	People         []Person          `json:"people"`
	Images         Images            `json:"images"`
	Markers        []Marker          `json:"markers"`
	Chapters       []Chapter         `json:"chapters"`
	Media          []MediaVersion    `json:"media"`
	OtherTags      []Tag             `json:"other_tags"`
	AddedAt        *time.Time        `json:"added_at"`
	UpdatedAt      *time.Time        `json:"updated_at"`
	Details        map[string]string `json:"details"`
}

type PersonRole string

const (
	RoleActor    PersonRole = "actor"
	RoleDirector PersonRole = "director"
	RoleWriter   PersonRole = "writer"
	RoleProducer PersonRole = "producer"
)

type Person struct {
	Name  string     `json:"name"`
	Role  PersonRole `json:"role"`
	Part  string     `json:"part"` // personaje (actor) o tarea concreta (writer: "Novel", "Screenplay")
	Order int64      `json:"order"`
	Thumb string     `json:"thumb"`
}

// Images guarda referencias tal cual las da el servidor (URL, metadata://, upload://…).
type Images struct {
	Poster    string `json:"poster"`
	Art       string `json:"art"`
	Banner    string `json:"banner"`
	Logo      string `json:"logo"`
	SquareArt string `json:"square_art"`
	Theme     string `json:"theme"`
}

type Marker struct {
	Kind    string `json:"kind"`
	StartMs int64  `json:"start_ms"`
	EndMs   int64  `json:"end_ms"`
}

type Chapter struct {
	Title   string `json:"title"`
	Index   int64  `json:"index"`
	StartMs int64  `json:"start_ms"`
	EndMs   int64  `json:"end_ms"`
}

// Tag es una etiqueta sin campo propio en Item, guardada en crudo.
type Tag struct {
	Type  string `json:"type"`
	Tag   string `json:"tag"`
	Text  string `json:"text"`
	Index int64  `json:"index"`
}

type MediaVersion struct {
	ID            string            `json:"id"`
	Container     string            `json:"container"`
	DurationMs    *int64            `json:"duration_ms"`
	Bitrate       *int64            `json:"bitrate"`
	Width         *int64            `json:"width"`
	Height        *int64            `json:"height"`
	AspectRatio   *float64          `json:"aspect_ratio"`
	FrameRate     *float64          `json:"frame_rate"`
	VideoCodec    string            `json:"video_codec"`
	AudioCodec    string            `json:"audio_codec"`
	AudioChannels *int64            `json:"audio_channels"`
	SizeBytes     *int64            `json:"size_bytes"`
	Parts         []MediaPart       `json:"parts"`
	Details       map[string]string `json:"details"`
}

type MediaPart struct {
	ID         string            `json:"id"`
	Path       string            `json:"path"`
	SizeBytes  *int64            `json:"size_bytes"`
	DurationMs *int64            `json:"duration_ms"`
	Index      int64             `json:"index"`
	Streams    []Stream          `json:"streams"`
	Details    map[string]string `json:"details"`
}

type StreamKind string

const (
	StreamVideo    StreamKind = "video"
	StreamAudio    StreamKind = "audio"
	StreamSubtitle StreamKind = "subtitle"
	StreamLyrics   StreamKind = "lyrics"
	StreamOther    StreamKind = "other"
)

type Stream struct {
	ID           string            `json:"id"`
	Kind         StreamKind        `json:"kind"`
	Index        *int64            `json:"index"`
	Codec        string            `json:"codec"`
	Language     string            `json:"language"`
	Channels     *int64            `json:"channels"`
	Bitrate      *int64            `json:"bitrate"`
	Default      bool              `json:"default"`
	Forced       bool              `json:"forced"`
	ExternalPath string            `json:"external_path"` // fichero aparte (subtítulo .srt…); "" si va dentro
	Details      map[string]string `json:"details"`       // perfil, profundidad de bits, espacio de color…
}

type Collection struct {
	ID        string            `json:"id"`
	Source    Source            `json:"source"`
	LibraryID string            `json:"library_id"`
	Title     string            `json:"title"`
	SortTitle string            `json:"sort_title"`
	Summary   string            `json:"summary"`
	Images    Images            `json:"images"`
	ItemIDs   []string          `json:"item_ids"`
	AddedAt   *time.Time        `json:"added_at"`
	Details   map[string]string `json:"details"`
}

type Playlist struct {
	ID      string            `json:"id"`
	Source  Source            `json:"source"`
	Title   string            `json:"title"`
	OwnerID string            `json:"owner_id"` // User.ID o ""
	ItemIDs []string          `json:"item_ids"` // en orden
	Smart   bool              `json:"smart"`    // lista inteligente: definida por una consulta (va en Details["uri"])
	AddedAt *time.Time        `json:"added_at"`
	Details map[string]string `json:"details"`
}

type User struct {
	ID     string `json:"id"`
	Source Source `json:"source"`
	Name   string `json:"name"`
}

type UserState struct {
	UserID       string     `json:"user_id"`
	ItemID       string     `json:"item_id"`
	PlayCount    int64      `json:"play_count"`
	LastPlayedAt *time.Time `json:"last_played_at"`
	PositionMs   *int64     `json:"position_ms"`
	Rating       *float64   `json:"rating"` // 0–10
	SkipCount    int64      `json:"skip_count"`
}

type HistoryEntry struct {
	UserID           string            `json:"user_id"`
	ItemID           string            `json:"item_id"` // "" si el elemento ya no está en la biblioteca
	Kind             ItemKind          `json:"kind"`    // "" si no se puede traducir
	Title            string            `json:"title"`
	ParentTitle      string            `json:"parent_title"`
	GrandparentTitle string            `json:"grandparent_title"`
	ViewedAt         *time.Time        `json:"viewed_at"`
	Details          map[string]string `json:"details"`
}

// Snapshot es una lectura completa de un servidor.
type Snapshot struct {
	Server      Server         `json:"server"`
	ReadAt      time.Time      `json:"read_at"`
	Libraries   []Library      `json:"libraries"`
	Items       []Item         `json:"items"`
	Collections []Collection   `json:"collections"`
	Playlists   []Playlist     `json:"playlists"`
	Users       []User         `json:"users"`
	UserStates  []UserState    `json:"user_states"`
	History     []HistoryEntry `json:"history"`
	Report      Report         `json:"report"`
}

// Report cuenta lo leído y lo que no encajó. Las claves de los mapas son textos
// (id de biblioteca, tipo de elemento, tipo nativo…).
type Report struct {
	SourcePath     string                      `json:"source_path"`
	SchemaVersion  string                      `json:"schema_version"`
	ItemsByLibrary map[string]map[string]int64 `json:"items_by_library"` // library_id ("" = sin biblioteca) → kind → número
	Totals         map[string]int64            `json:"totals"`           // "libraries", "items", "media", "parts", "streams", "collections", "playlists", "users", "user_states", "history"
	Skipped        map[string]int64            `json:"skipped"`          // motivo → número de filas no traducidas
	OtherTagTypes  map[string]int64            `json:"other_tag_types"`  // tipo nativo → número de etiquetas en OtherTags
	Warnings       []string                    `json:"warnings"`         // como mucho 200; el resto se cuenta en Skipped["warnings_truncated"]
}

// MaxWarnings es el tope de Report.Warnings.
const MaxWarnings = 200

// AddWarning añade un aviso respetando MaxWarnings.
func (r *Report) AddWarning(msg string) {
	if len(r.Warnings) < MaxWarnings {
		r.Warnings = append(r.Warnings, msg)
		return
	}
	r.Skip("warnings_truncated", 1)
}

// Skip suma n a Skipped[reason] (crea el mapa si hace falta).
func (r *Report) Skip(reason string, n int64) {
	if r.Skipped == nil {
		r.Skipped = map[string]int64{}
	}
	r.Skipped[reason] += n
}
