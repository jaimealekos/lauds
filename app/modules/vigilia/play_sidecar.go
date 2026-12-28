// Subtítulos que acompañan al vídeo en su carpeta y que Plex no lista.
package vigilia

import (
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"lauds/common/model"
)

var sidecarLanguagePattern = regexp.MustCompile(`^[a-z]{2,3}(-[a-z0-9]+)*$`)

var sidecarCodecs = map[string]string{
	".srt": "srt",
	".ass": "ass",
	".ssa": "ssa",
	".vtt": "webvtt",
}

// withSidecarSubtitles devuelve una copia de part con las pistas de subtítulos
// externas de su carpeta añadidas al final de Streams. Nunca modifica part ni
// su slice, que es del catálogo compartido.
func withSidecarSubtitles(part model.MediaPart) model.MediaPart {
	if part.Path == "" {
		return part
	}
	dir := filepath.Dir(part.Path)
	entries, err := os.ReadDir(dir) // ReadDir ya ordena por nombre.
	if err != nil {
		log.Printf("vigilia: no se puede leer la carpeta de subtítulos %s: %v", dir, err)
		return part
	}
	base := filepath.Base(part.Path)
	videoKey := strings.ToLower(strings.TrimSuffix(base, filepath.Ext(base)))
	known := knownExternalNames(part.Streams)

	streams := append([]model.Stream(nil), part.Streams...)
	for _, entry := range entries {
		if !entry.Type().IsRegular() || known[strings.ToLower(entry.Name())] {
			continue
		}
		if stream, ok := sidecarStream(dir, entry.Name(), videoKey); ok {
			streams = append(streams, stream)
		}
	}
	if len(streams) == len(part.Streams) {
		return part
	}
	part.Streams = streams
	return part
}

// knownExternalNames da, en minúsculas, los ficheros externos que Plex ya lista.
func knownExternalNames(streams []model.Stream) map[string]bool {
	known := make(map[string]bool)
	for i := range streams {
		if path := streams[i].ExternalPath; path != "" {
			known[strings.ToLower(filepath.Base(path))] = true
		}
	}
	return known
}

// sidecarStream convierte un fichero en pista si es un subtítulo de ese vídeo:
// mismo nombre, con marcas opcionales detrás (`.es`, `.forced`). Las copias
// `.bak` no cuentan.
func sidecarStream(dir, name, videoKey string) (model.Stream, bool) {
	ext := filepath.Ext(name)
	codec, ok := sidecarCodecs[strings.ToLower(ext)]
	if !ok {
		return model.Stream{}, false
	}
	marks, ok := strings.CutPrefix(strings.ToLower(strings.TrimSuffix(name, ext)), videoKey)
	if !ok || (marks != "" && marks[0] != '.') {
		return model.Stream{}, false
	}
	stream := model.Stream{
		ID:           "ext:" + name,
		Kind:         model.StreamSubtitle,
		Codec:        codec,
		ExternalPath: filepath.Join(dir, name),
	}
	for _, mark := range strings.Split(marks, ".") {
		switch mark {
		case "bak":
			return model.Stream{}, false
		case "forced", "forzado", "forzados":
			stream.Forced = true
		case "sdh", "cc", "hi", "default":
		default:
			if stream.Language == "" && sidecarLanguagePattern.MatchString(mark) {
				stream.Language, _, _ = strings.Cut(mark, "-")
			}
		}
	}
	return stream, true
}

// withSidecarSubtitlesItem aplica withSidecarSubtitles a todas las partes del
// elemento sin compartir los slices de Media y de Parts del catálogo.
func withSidecarSubtitlesItem(item model.Item) model.Item {
	if len(item.Media) == 0 {
		return item
	}
	media := make([]model.MediaVersion, len(item.Media))
	copy(media, item.Media)
	for i := range media {
		if len(media[i].Parts) == 0 {
			continue
		}
		parts := make([]model.MediaPart, len(media[i].Parts))
		for j := range media[i].Parts {
			parts[j] = withSidecarSubtitles(media[i].Parts[j])
		}
		media[i].Parts = parts
	}
	item.Media = media
	return item
}
