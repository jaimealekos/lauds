// Columnas, normalización y filas de cada familia de paquetes.
package sync

import (
	"math"
	"sort"
	"strings"
	"unicode"

	"lauds/common/model"
	"lauds/modules/biblioteca/health"
)

var topColumns = []string{
	"id", "kind", "title", "sort", "parent", "index", "year", "added",
	"size", "dur", "vcodec", "height", "img", "color", "nchild", "nleaf", "imdb",
}

var detailColumns = []string{
	"id", "summary", "tagline", "genres", "people", "rating",
	"content_rating", "studio", "release", "media",
}

var healthColumns = []string{
	"check", "reason", "item", "library", "detail", "paths", "group",
}

func healthRow(f health.Finding) []any {
	paths := f.Paths
	if len(paths) == 0 {
		paths = []string{}
	}
	var group any
	if f.Group != nil {
		group = f.Group
	}
	return []any{
		string(f.Check),
		f.Reason,
		f.ItemID,
		f.LibraryID,
		f.Detail,
		paths,
		group,
	}
}

const (
	maxSummaryRunes = 1200
	maxPeople       = 12
	maxMedia        = 3
)

func topRow(it *model.Item, img ImageInfo, nchild, nleaf int) []any {
	var imgKey, color string
	if img != nil {
		imgKey = img.Key(it.ID)
		if imgKey != "" {
			color = img.Color(imgKey)
		}
	}
	var added any
	if it.AddedAt != nil {
		added = it.AddedAt.Unix()
	}
	var vcodec string
	var height any
	if len(it.Media) > 0 {
		vcodec = it.Media[0].VideoCodec
		height = optionalInt64(it.Media[0].Height)
	}
	return []any{
		it.ID,
		string(it.Kind),
		it.Title,
		sortKey(it),
		it.ParentID,
		optionalInt64(it.Index),
		optionalInt64(it.Year),
		added,
		itemSize(it),
		optionalInt64(it.DurationMs),
		vcodec,
		height,
		imgKey,
		color,
		nchild,
		nleaf,
		it.ExternalIDs["imdb"],
	}
}

func detailsRow(it *model.Item) []any {
	genres := it.Genres
	if genres == nil {
		genres = []string{}
	}
	rating := optionalFloat(it.CriticRating)
	if it.AudienceRating != nil {
		rating = optionalFloat(it.AudienceRating)
	}
	return []any{
		it.ID,
		truncateRunes(it.Summary, maxSummaryRunes),
		it.Tagline,
		genres,
		detailPeople(it),
		rating,
		it.ContentRating,
		firstStudio(it),
		it.ReleaseDate,
		detailMedia(it),
	}
}

func sortKey(it *model.Item) string {
	raw := it.SortTitle
	if raw == "" {
		raw = it.Title
	}
	s := normalizeText(raw)
	for _, article := range []string{"el ", "la ", "los ", "las ", "the ", "a ", "an "} {
		if strings.HasPrefix(s, article) {
			return s[len(article):]
		}
	}
	return s
}

func normalizeText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		r = unicode.ToLower(r)
		switch r {
		case 'á', 'à', 'â':
			r = 'a'
		case 'é', 'è', 'ê':
			r = 'e'
		case 'í', 'ì', 'î':
			r = 'i'
		case 'ó', 'ò', 'ô':
			r = 'o'
		case 'ú', 'ù', 'û', 'ü':
			r = 'u'
		case 'ñ':
			r = 'n'
		case 'ç':
			r = 'c'
		}
		b.WriteRune(r)
	}
	return b.String()
}

func detailPeople(it *model.Item) [][3]string {
	var directors []model.Person
	var actors []model.Person
	for _, person := range it.People {
		switch person.Role {
		case model.RoleDirector:
			directors = append(directors, person)
		case model.RoleActor:
			actors = append(actors, person)
		}
	}
	sort.SliceStable(actors, func(i, j int) bool {
		return actors[i].Order < actors[j].Order
	})
	people := make([][3]string, 0, min(len(directors)+len(actors), maxPeople))
	appendPerson := func(person model.Person) {
		if len(people) >= maxPeople {
			return
		}
		people = append(people, [3]string{
			person.Name,
			string(person.Role),
			person.Part,
		})
	}
	for _, person := range directors {
		appendPerson(person)
	}
	for _, person := range actors {
		appendPerson(person)
	}
	return people
}

func detailMedia(it *model.Item) []any {
	count := len(it.Media)
	if count > maxMedia {
		count = maxMedia
	}
	media := make([]any, 0, count)
	for i := 0; i < count; i++ {
		version := &it.Media[i]
		var size int64
		var path string
		if len(version.Parts) > 0 {
			path = version.Parts[0].Path
		}
		audio := []string{}
		subtitles := []string{}
		seenAudio := map[string]bool{}
		seenSubtitles := map[string]bool{}
		for pi := range version.Parts {
			part := &version.Parts[pi]
			if part.SizeBytes != nil {
				size += *part.SizeBytes
			}
			for _, stream := range part.Streams {
				language := stream.Language
				if language == "" {
					continue
				}
				switch stream.Kind {
				case model.StreamAudio:
					if !seenAudio[language] {
						seenAudio[language] = true
						audio = append(audio, language)
					}
				case model.StreamSubtitle:
					if !seenSubtitles[language] {
						seenSubtitles[language] = true
						subtitles = append(subtitles, language)
					}
				}
			}
		}
		media = append(media, []any{
			optionalInt64(version.Width),
			optionalInt64(version.Height),
			version.VideoCodec,
			version.Container,
			bitrateKbps(version.Bitrate),
			audio,
			subtitles,
			size,
			path,
			len(version.Parts),
		})
	}
	return media
}

func firstStudio(it *model.Item) string {
	if len(it.Studios) > 0 {
		return it.Studios[0]
	}
	if len(it.Networks) > 0 {
		return it.Networks[0]
	}
	return ""
}

func truncateRunes(s string, limit int) string {
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return string(runes[:limit])
}

func itemSize(it *model.Item) int64 {
	var total int64
	for _, version := range it.Media {
		for _, part := range version.Parts {
			if part.SizeBytes != nil {
				total += *part.SizeBytes
			}
		}
	}
	return total
}

func optionalInt64(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}

func optionalFloat(p *float64) any {
	if p == nil || math.IsNaN(*p) || math.IsInf(*p, 0) {
		return nil
	}
	return *p
}

func bitrateKbps(p *int64) any {
	if p == nil {
		return nil
	}
	return *p / 1000
}
