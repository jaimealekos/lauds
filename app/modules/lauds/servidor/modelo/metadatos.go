// Estructuras del JSON de Plex, solo con los campos que lee el servidor.
//
// Cada campo lleva el nombre de Plex para reconocerlo al leer server.js, y los
// valores sueltos van con los tipos flexibles. Respuesta es la puerta de
// entrada: un valor con la forma equivocada deja su campo a cero en vez de
// convertir la respuesta entera en un 502.
package modelo

import (
	"encoding/json"
	"errors"
)

// Respuesta es el cuerpo entero de una respuesta de Plex. Toda respuesta se
// descodifica en una Respuesta, nunca en sus piezas sueltas: es la que tolera
// las formas equivocadas.
type Respuesta struct {
	MediaContainer Contenedor `json:"MediaContainer"`
}

// UnmarshalJSON descodifica como encoding/json, que deja sin tocar cada valor
// con una forma equivocada y sigue con el resto, y no devuelve esos errores de
// tipo.
func (r *Respuesta) UnmarshalJSON(datos []byte) error {
	*r = Respuesta{}
	type sinMetodos Respuesta
	err := json.Unmarshal(datos, (*sinMetodos)(r))
	var deTipo *json.UnmarshalTypeError
	if errors.As(err, &deTipo) {
		return nil
	}
	return err
}

// Contenedor es MediaContainer.
type Contenedor struct {
	Size           Numero       `json:"size"`
	TotalSize      Numero       `json:"totalSize"`
	Title          Texto        `json:"title"`
	Duration       Numero       `json:"duration"`
	LeafCount      Numero       `json:"leafCount"`
	LeafCountAdded Numero       `json:"leafCountAdded"`
	Metadata       []Metadatos  `json:"Metadata"`
	Directory      []Directorio `json:"Directory"`
}

// Metadatos es un elemento de MediaContainer.Metadata: una pista, un álbum, un
// artista, una playlist o una colección.
type Metadatos struct {
	RatingKey            Numero             `json:"ratingKey"`
	ParentRatingKey      Numero             `json:"parentRatingKey"`
	GrandparentRatingKey Numero             `json:"grandparentRatingKey"`
	Title                Texto              `json:"title"`
	ParentTitle          Texto              `json:"parentTitle"`
	GrandparentTitle     Texto              `json:"grandparentTitle"`
	OriginalTitle        Texto              `json:"originalTitle"`
	Summary              Texto              `json:"summary"`
	Studio               Texto              `json:"studio"`
	Subtype              Texto              `json:"subtype"`
	Type                 Texto              `json:"type"`
	Smart                Logico             `json:"smart"`
	Index                Numero             `json:"index"`
	ParentIndex          Numero             `json:"parentIndex"`
	Year                 Numero             `json:"year"`
	ParentYear           Numero             `json:"parentYear"`
	MinYear              Numero             `json:"minYear"`
	MaxYear              Numero             `json:"maxYear"`
	Duration             Numero             `json:"duration"`
	LeafCount            Numero             `json:"leafCount"`
	ChildCount           Numero             `json:"childCount"`
	AddedAt              Numero             `json:"addedAt"`
	UpdatedAt            Numero             `json:"updatedAt"`
	UserRating           Numero             `json:"userRating"`
	ViewCount            Numero             `json:"viewCount"`
	LastViewedAt         Numero             `json:"lastViewedAt"`
	LastRatedAt          Numero             `json:"lastRatedAt"`
	PlaylistItemID       Numero             `json:"playlistItemID"`
	Thumb                Texto              `json:"thumb"`
	ParentThumb          Texto              `json:"parentThumb"`
	Art                  Texto              `json:"art"`
	Composite            Texto              `json:"composite"`
	Media                []Medio            `json:"Media"`
	Genre                []Genero           `json:"Genre"`
	UltraBlurColors      ColoresDifuminados `json:"UltraBlurColors"`
}

// Medio es un elemento de Metadata[].Media.
type Medio struct {
	AudioCodec Texto   `json:"audioCodec"`
	Bitrate    Numero  `json:"bitrate"`
	Part       []Parte `json:"Part"`
}

// Parte es un elemento de Media[].Part: el fichero de audio.
type Parte struct {
	Key       Texto  `json:"key"`
	File      Texto  `json:"file"`
	Size      Numero `json:"size"`
	Duration  Numero `json:"duration"`
	Container Texto  `json:"container"`
}

// Genero es un elemento de Metadata[].Genre.
type Genero struct {
	Tag Texto `json:"tag"`
}

// ColoresDifuminados es Metadata[].UltraBlurColors: un color por esquina, en
// hexadecimal y sin almohadilla.
type ColoresDifuminados struct {
	TopLeft     Texto `json:"topLeft"`
	TopRight    Texto `json:"topRight"`
	BottomRight Texto `json:"bottomRight"`
	BottomLeft  Texto `json:"bottomLeft"`
}

// Directorio es un elemento de MediaContainer.Directory en /library/sections:
// una sección de la biblioteca.
type Directorio struct {
	Key      Numero      `json:"key"`
	Title    Texto       `json:"title"`
	Location []Ubicacion `json:"Location"`
}

// Ubicacion es un elemento de Directory[].Location: una carpeta de la sección.
type Ubicacion struct {
	Path Texto `json:"path"`
}
