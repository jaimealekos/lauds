package id3

import (
	"strconv"
	"strings"
)

// generosID3v1 es la tabla de géneros ID3v1 (0–79).
var generosID3v1 = []string{
	"Blues", "Classic Rock", "Country", "Dance", "Disco", "Funk", "Grunge",
	"Hip-Hop", "Jazz", "Metal", "New Age", "Oldies", "Other", "Pop", "R&B",
	"Rap", "Reggae", "Rock", "Techno", "Industrial", "Alternative", "Ska",
	"Death Metal", "Pranks", "Soundtrack", "Euro-Techno", "Ambient", "Trip-Hop",
	"Vocal", "Jazz+Funk", "Fusion", "Trance", "Classical", "Instrumental",
	"Acid", "House", "Game", "Sound Clip", "Gospel", "Noise", "AlternRock",
	"Bass", "Soul", "Punk", "Space", "Meditative", "Instrumental Pop",
	"Instrumental Rock", "Ethnic", "Gothic", "Darkwave", "Techno-Industrial",
	"Electronic", "Pop-Folk", "Eurodance", "Dream", "Southern Rock", "Comedy",
	"Cult", "Gangsta", "Top 40", "Christian Rap", "Pop/Funk", "Jungle",
	"Native American", "Cabaret", "New Wave", "Psychadelic", "Rave",
	"Showtunes", "Trailer", "Lo-Fi", "Tribal", "Acid Punk", "Acid Jazz",
	"Polka", "Retro", "Musical", "Rock & Roll", "Hard Rock",
}

// nombreGenero traduce un número de género ID3v1 a su nombre; fuera de la
// tabla, devuelve el número en texto.
func nombreGenero(n int) string {
	if n >= 0 && n < len(generosID3v1) {
		return generosID3v1[n]
	}
	return strconv.Itoa(n)
}

// Genero traduce el contenido de un TCON a su nombre: "(17)" / "17" /
// "(17)Rock" dan "Rock", "(RX)" da "Remix", "(CR)" da "Cover" y un número
// fuera de tabla, su número. El resto se devuelve tal cual.
func Genero(tcon string) string {
	t := strings.TrimSpace(tcon)
	if strings.HasPrefix(t, "(") {
		if fin := strings.IndexByte(t, ')'); fin >= 0 {
			contenido := t[1:fin]
			if resto := strings.TrimSpace(t[fin+1:]); resto != "" {
				return resto
			}
			return traducirGenero(contenido)
		}
	}
	if n, err := strconv.Atoi(t); err == nil {
		return nombreGenero(n)
	}
	return t
}

// traducirGenero traduce el contenido de un paréntesis de TCON.
func traducirGenero(contenido string) string {
	contenido = strings.TrimSpace(contenido)
	switch strings.ToUpper(contenido) {
	case "RX":
		return "Remix"
	case "CR":
		return "Cover"
	}
	if n, err := strconv.Atoi(contenido); err == nil {
		return nombreGenero(n)
	}
	return contenido
}
