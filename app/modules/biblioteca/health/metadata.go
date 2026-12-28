package health

import (
	"fmt"
	"strconv"
	"strings"

	"lauds/common/model"
)

var (
	defaultLanguages = []string{"es", "spa", "esp", "es-es", "es-419", "es-mx", "spanish", "español", "espanol", "castellano"}
	defaultVideoExts = []string{".mkv", ".mp4", ".avi", ".m4v", ".mov", ".wmv", ".mpg", ".mpeg", ".ts", ".m2ts", ".webm", ".flv", ".divx", ".ogm", ".vob", ".iso"}
	stopWords        = map[string]bool{
		"the": true, "and": true, "los": true, "las": true, "del": true,
		"una": true, "uno": true, "con": true, "por": true, "para": true,
		"des": true, "les": true, "der": true, "die": true, "das": true, "und": true,
	}
)

type config struct {
	lowW      int64
	lowH      int64
	languages map[string]bool
	videoExts map[string]bool
	yearTol   int64
	deleted   map[string]bool
}

func resolveOptions(opts Options) config {
	cfg := config{
		lowW:      opts.LowResWidth,
		lowH:      opts.LowResHeight,
		yearTol:   opts.YearTolerance,
		languages: map[string]bool{},
		videoExts: map[string]bool{},
		deleted:   map[string]bool{},
	}
	if cfg.lowW == 0 {
		cfg.lowW = 1200
	}
	if cfg.lowH == 0 {
		cfg.lowH = 700
	}
	if cfg.yearTol == 0 {
		cfg.yearTol = 1
	}
	languages := opts.Languages
	if languages == nil {
		languages = defaultLanguages
	}
	for _, lang := range languages {
		cfg.languages[strings.ToLower(strings.TrimSpace(lang))] = true
	}
	exts := opts.VideoExts
	if exts == nil {
		exts = defaultVideoExts
	}
	for _, ext := range exts {
		cfg.videoExts[strings.ToLower(strings.TrimSpace(ext))] = true
	}
	for _, path := range opts.Deleted {
		cfg.deleted[path] = true
	}
	return cfg
}

func isSpanish(language string, cfg config) bool {
	lang := strings.ToLower(strings.TrimSpace(language))
	if lang == "" {
		return false
	}
	if strings.HasPrefix(lang, "es-") {
		return true
	}
	return cfg.languages[lang]
}

func libraryScope(lib model.Library) int {
	switch lib.Kind {
	case model.LibraryMovies, model.LibraryShows:
		return 1
	case model.LibraryVideos:
		return 2
	}
	return 0
}

func itemScope(item *model.Item, libs map[string]model.Library) int {
	if item.Kind == model.KindExtra {
		return 0
	}
	lib, ok := libs[item.LibraryID]
	if !ok {
		return 0
	}
	return libraryScope(lib)
}

func isTopLevelForChecks(item *model.Item, libs map[string]model.Library) bool {
	lib, ok := libs[item.LibraryID]
	if !ok {
		return false
	}
	return (item.Kind == model.KindMovie && lib.Kind == model.LibraryMovies) ||
		(item.Kind == model.KindShow && lib.Kind == model.LibraryShows)
}

func isEpisodeForChecks(item *model.Item, libs map[string]model.Library) bool {
	lib, ok := libs[item.LibraryID]
	return ok && item.Kind == model.KindEpisode && lib.Kind == model.LibraryShows
}

func checkUnidentified(snap *model.Snapshot, libs map[string]model.Library) []Finding {
	var findings []Finding
	for i := range snap.Items {
		item := &snap.Items[i]
		if !isTopLevelForChecks(item, libs) {
			continue
		}
		reason := unidentifiedReason(item, libs)
		if reason == "" {
			continue
		}
		detail := "La ficha tiene agente nulo"
		if reason == "sin_id" {
			detail = "La ficha no tiene identificador externo"
		}
		findings = append(findings, Finding{
			Check:     CheckUnidentified,
			Reason:    reason,
			ItemID:    item.ID,
			LibraryID: item.LibraryID,
			Detail:    detail,
		})
	}
	return findings
}

func unidentifiedReason(item *model.Item, libs map[string]model.Library) string {
	guid := item.Details["guid"]
	rawAgentNull := strings.HasPrefix(guid, "local://") || strings.Contains(guid, "agents.none")
	if rawAgentNull {
		lib := libs[item.LibraryID]
		if strings.Contains(strings.ToLower(lib.Details["agent"]), "none") {
			return ""
		}
		return "agente_nulo"
	}
	if !hasExternalID(item) {
		return "sin_id"
	}
	return ""
}

func hasExternalID(item *model.Item) bool {
	for _, key := range []string{"imdb", "tmdb", "tvdb"} {
		if strings.TrimSpace(item.ExternalIDs[key]) != "" {
			return true
		}
	}
	return false
}

func checkDoubtful(snap *model.Snapshot, libs map[string]model.Library, cfg config) []Finding {
	var findings []Finding
	for i := range snap.Items {
		item := &snap.Items[i]
		if !isMovieForChecks(item, libs) {
			continue
		}
		if len(item.Media) == 0 || len(item.Media[0].Parts) == 0 {
			continue
		}
		path := item.Media[0].Parts[0].Path
		if path == "" {
			continue
		}
		parsed := ParsePath(path)
		reason, detail := doubtfulIssue(item, parsed, cfg)
		if reason == "" {
			continue
		}
		check := CheckDoubtful
		if reason == "titulo" {
			check = CheckTitle
		}
		findings = append(findings, Finding{
			Check:     check,
			Reason:    reason,
			ItemID:    item.ID,
			LibraryID: item.LibraryID,
			Detail:    detail,
			Paths:     []string{path},
		})
	}
	return findings
}

func doubtfulIssue(item *model.Item, parsed Parsed, cfg config) (string, string) {
	if parsed.TMDB != "" {
		if got := strings.TrimSpace(item.ExternalIDs["tmdb"]); got != "" && got != parsed.TMDB {
			return "id", fmt.Sprintf("El fichero dice tmdb %s y la ficha tmdb %s", parsed.TMDB, got)
		}
	}
	if parsed.IMDB != "" {
		if got := strings.TrimSpace(item.ExternalIDs["imdb"]); got != "" && !strings.EqualFold(got, parsed.IMDB) {
			return "id", fmt.Sprintf("El fichero dice imdb %s y la ficha imdb %s", parsed.IMDB, got)
		}
	}
	if parsed.Year != 0 && item.Year != nil {
		diff := parsed.Year - *item.Year
		if diff < 0 {
			diff = -diff
		}
		if diff > cfg.yearTol {
			return "anio", fmt.Sprintf("El fichero dice %d y la ficha %d", parsed.Year, *item.Year)
		}
	}
	if titleMismatch(parsed.Title, item) {
		return "titulo", fmt.Sprintf("El fichero dice «%s» y no coincide con la ficha", parsed.Title)
	}
	return "", ""
}

func titleMismatch(pathTitle string, item *model.Item) bool {
	words := significantWords(pathTitle)
	if len(words) < 2 {
		return false
	}
	ficha := map[string]bool{}
	for _, text := range []string{item.Title, item.OriginalTitle, item.SortTitle} {
		for _, token := range strings.Fields(normalizeTitle(text)) {
			ficha[token] = true
		}
	}
	for _, word := range words {
		if ficha[word] {
			return false
		}
	}
	return true
}

func significantWords(title string) []string {
	var words []string
	for _, token := range strings.Fields(normalizeTitle(title)) {
		if stopWords[token] {
			continue
		}
		letters := 0
		for _, r := range token {
			if r >= 'a' && r <= 'z' {
				letters++
			}
		}
		if letters >= 3 {
			words = append(words, token)
		}
	}
	return words
}

func checkBroken(snap *model.Snapshot, libs map[string]model.Library) []Finding {
	var findings []Finding
	for i := range snap.Items {
		item := &snap.Items[i]
		if itemScope(item, libs) == 0 {
			continue
		}
		switch item.Kind {
		case model.KindMovie, model.KindEpisode, model.KindVideo:
		default:
			continue
		}
		for _, media := range item.Media {
			paths := mediaPartPaths(media)
			hasVideo := strings.TrimSpace(media.VideoCodec) != ""
			if !hasVideo {
				for _, part := range media.Parts {
					for _, stream := range part.Streams {
						if stream.Kind == model.StreamVideo {
							hasVideo = true
							break
						}
					}
					if hasVideo {
						break
					}
				}
			}
			if !hasVideo {
				findings = append(findings, Finding{
					Check:     CheckBroken,
					Reason:    "sin_video",
					ItemID:    item.ID,
					LibraryID: item.LibraryID,
					Detail:    "La versión no tiene vídeo",
					Paths:     paths,
				})
			}
			hasDuration := media.DurationMs != nil && *media.DurationMs != 0
			if !hasDuration {
				for _, part := range media.Parts {
					if part.DurationMs != nil && *part.DurationMs != 0 {
						hasDuration = true
						break
					}
				}
			}
			if !hasDuration {
				findings = append(findings, Finding{
					Check:     CheckBroken,
					Reason:    "sin_duracion",
					ItemID:    item.ID,
					LibraryID: item.LibraryID,
					Detail:    "La versión no tiene duración",
					Paths:     paths,
				})
			}
		}
	}
	return findings
}

func checkLowRes(snap *model.Snapshot, libs map[string]model.Library, byID map[string]*model.Item, cfg config) []Finding {
	type seriesStat struct {
		libraryID string
		total     int
		low       int
	}
	stats := map[string]*seriesStat{}
	var seriesOrder []string
	var findings []Finding

	for i := range snap.Items {
		item := &snap.Items[i]
		if itemScope(item, libs) == 0 {
			continue
		}
		switch item.Kind {
		case model.KindMovie, model.KindVideo:
			if low, paths, detail := itemBelowLowRes(item, cfg); low {
				findings = append(findings, Finding{
					Check:     CheckLowRes,
					Reason:    "sd",
					ItemID:    item.ID,
					LibraryID: item.LibraryID,
					Detail:    detail,
					Paths:     paths,
				})
			}
		case model.KindEpisode:
			if !isEpisodeForChecks(item, libs) {
				continue
			}
			seriesID, libraryID := seriesRoot(item, byID)
			st := stats[seriesID]
			if st == nil {
				st = &seriesStat{libraryID: libraryID}
				stats[seriesID] = st
				seriesOrder = append(seriesOrder, seriesID)
			}
			st.total++
			if low, _, _ := itemBelowLowRes(item, cfg); low {
				st.low++
			}
		}
	}

	for _, seriesID := range seriesOrder {
		st := stats[seriesID]
		if st.low == 0 {
			continue
		}
		findings = append(findings, Finding{
			Check:     CheckLowRes,
			Reason:    "episodios",
			ItemID:    seriesID,
			LibraryID: st.libraryID,
			Detail:    fmt.Sprintf("%d de %d episodios por debajo de 720p", st.low, st.total),
		})
	}
	return findings
}

func bestItemResolution(item *model.Item) (bestMedia model.MediaVersion, w, h int64, wOK, hOK bool, found bool) {
	bestHeight := int64(0)
	for _, media := range item.Media {
		mw, mh, mwOK, mhOK := mediaResolution(media)
		if !mhOK {
			continue
		}
		if !found || mh > bestHeight {
			found = true
			bestHeight = mh
			bestMedia = media
			w, h, wOK, hOK = mw, mh, mwOK, mhOK
		}
	}
	return bestMedia, w, h, wOK, hOK, found
}

func itemBelowLowRes(item *model.Item, cfg config) (bool, []string, string) {
	bestMedia, w, h, wOK, hOK, found := bestItemResolution(item)
	if !found || !wOK || !hOK {
		return false, nil, ""
	}
	if w < cfg.lowW && h < cfg.lowH {
		return true, mediaPartPaths(bestMedia), fmt.Sprintf("%d×%d", w, h)
	}
	return false, nil, ""
}

func mediaResolution(media model.MediaVersion) (w, h int64, wOK, hOK bool) {
	if media.Width != nil {
		w, wOK = *media.Width, true
	}
	if media.Height != nil {
		h, hOK = *media.Height, true
	}
	if (!wOK || !hOK) && len(media.Parts) > 0 {
		var videoStream *model.Stream
		for j := range media.Parts[0].Streams {
			if media.Parts[0].Streams[j].Kind == model.StreamVideo {
				videoStream = &media.Parts[0].Streams[j]
				break
			}
		}
		if videoStream != nil {
			if !wOK {
				if v, err := strconv.ParseInt(strings.TrimSpace(videoStream.Details["width"]), 10, 64); err == nil {
					w, wOK = v, true
				}
			}
			if !hOK {
				if v, err := strconv.ParseInt(strings.TrimSpace(videoStream.Details["height"]), 10, 64); err == nil {
					h, hOK = v, true
				}
			}
		}
	}
	return w, h, wOK, hOK
}

func seriesRoot(item *model.Item, byID map[string]*model.Item) (seriesID, libraryID string) {
	cur := item
	seen := map[string]bool{}
	for steps := 0; steps < len(byID)+1; steps++ {
		if cur.Kind == model.KindShow {
			return cur.ID, cur.LibraryID
		}
		if cur.ParentID == "" {
			return cur.ID, cur.LibraryID
		}
		if seen[cur.ID] {
			break
		}
		seen[cur.ID] = true
		next, ok := byID[cur.ParentID]
		if !ok {
			return cur.ParentID, item.LibraryID
		}
		cur = next
	}
	return cur.ID, item.LibraryID
}

func checkLanguage(snap *model.Snapshot, libs map[string]model.Library, byID map[string]*model.Item, cfg config) []Finding {
	type seriesStat struct {
		libraryID   string
		total       int
		affected    int
		allUnmarked bool
	}
	stats := map[string]*seriesStat{}
	var seriesOrder []string
	var findings []Finding

	for i := range snap.Items {
		item := &snap.Items[i]
		if isMovieForChecks(item, libs) {
			reason := itemLanguageIssue(item, cfg)
			if reason == "" {
				continue
			}
			detail := "Sin audio ni subtítulos en español"
			if reason == "sin_marcar" {
				detail = "Ningún audio tiene idioma marcado"
			}
			findings = append(findings, Finding{
				Check:     CheckLanguage,
				Reason:    reason,
				ItemID:    item.ID,
				LibraryID: item.LibraryID,
				Detail:    detail,
				Paths:     allMediaPaths(item),
			})
			continue
		}
		if !isEpisodeForChecks(item, libs) {
			continue
		}
		seriesID, libraryID := seriesRoot(item, byID)
		st := stats[seriesID]
		if st == nil {
			st = &seriesStat{libraryID: libraryID, allUnmarked: true}
			stats[seriesID] = st
			seriesOrder = append(seriesOrder, seriesID)
		}
		st.total++
		reason := itemLanguageIssue(item, cfg)
		if reason != "" {
			st.affected++
			if reason != "sin_marcar" {
				st.allUnmarked = false
			}
		}
	}

	for _, seriesID := range seriesOrder {
		st := stats[seriesID]
		if st.affected == 0 {
			continue
		}
		reason := "episodios_sin_espanol"
		detail := fmt.Sprintf("%d de %d episodios sin español", st.affected, st.total)
		if st.allUnmarked {
			reason = "episodios_sin_marcar"
			detail = fmt.Sprintf("%d de %d episodios sin idioma marcado", st.affected, st.total)
		}
		findings = append(findings, Finding{
			Check:     CheckLanguage,
			Reason:    reason,
			ItemID:    seriesID,
			LibraryID: st.libraryID,
			Detail:    detail,
		})
	}
	return findings
}

func itemLanguageIssue(item *model.Item, cfg config) string {
	anyMarkedAudio := false
	for _, media := range item.Media {
		for _, part := range media.Parts {
			for _, stream := range part.Streams {
				switch stream.Kind {
				case model.StreamAudio:
					if strings.TrimSpace(stream.Language) != "" {
						anyMarkedAudio = true
					}
					if isSpanish(stream.Language, cfg) {
						return ""
					}
				case model.StreamSubtitle:
					if isSpanish(stream.Language, cfg) {
						return ""
					}
				}
			}
		}
	}
	if !anyMarkedAudio {
		return "sin_marcar"
	}
	return "sin_espanol"
}

func checkIncomplete(snap *model.Snapshot, libs map[string]model.Library) []Finding {
	var findings []Finding
	for i := range snap.Items {
		item := &snap.Items[i]
		if !isTopLevelForChecks(item, libs) {
			continue
		}
		if unidentifiedReason(item, libs) != "" {
			continue
		}
		var missing []string
		if strings.TrimSpace(item.Images.Poster) == "" {
			missing = append(missing, "portada")
		}
		if item.Year == nil {
			missing = append(missing, "año")
		}
		if strings.TrimSpace(item.Summary) == "" {
			missing = append(missing, "sinopsis")
		}
		if len(missing) == 0 {
			continue
		}
		findings = append(findings, Finding{
			Check:     CheckIncomplete,
			Reason:    "incompleta",
			ItemID:    item.ID,
			LibraryID: item.LibraryID,
			Detail:    "Falta " + strings.Join(missing, ", "),
		})
	}
	return findings
}

func mediaPartPaths(media model.MediaVersion) []string {
	var paths []string
	for _, part := range media.Parts {
		paths = append(paths, part.Path)
	}
	return paths
}

func allMediaPaths(item *model.Item) []string {
	var paths []string
	for _, media := range item.Media {
		paths = append(paths, mediaPartPaths(media)...)
	}
	return paths
}
