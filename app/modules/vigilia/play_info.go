// Respuesta de GET /api/vigilia/play/item/{id}: datos del elemento y sus versiones
// reproducibles.
package vigilia

import (
	"fmt"
	"strconv"
	"strings"

	"lauds/common/catalog"
	"lauds/common/model"
)

type playItemResponse struct {
	ID         string            `json:"id"`
	Title      string            `json:"title"`
	Subtitle   string            `json:"subtitle"`
	DurationMs int64             `json:"duration_ms"`
	ResumeMs   int64             `json:"resume_ms"`
	Watched    bool              `json:"watched"`
	Plex       string            `json:"plex"`
	Next       string            `json:"next"`
	Versions   []playVersionJSON `json:"versions"`
}

type playVersionJSON struct {
	ID        string         `json:"id"`
	Label     string         `json:"label"`
	Container string         `json:"container"`
	Parts     []playPartJSON `json:"parts"`
}

type playPartJSON struct {
	ID         string             `json:"id"`
	DurationMs int64              `json:"duration_ms"`
	Audio      []playAudioJSON    `json:"audio"`
	Subtitles  []playSubtitleJSON `json:"subtitles"`
}

type playAudioJSON struct {
	ID       string `json:"id"`
	Language string `json:"language"`
	Codec    string `json:"codec"`
	Channels int64  `json:"channels"`
	Default  bool   `json:"default"`
}

type playSubtitleJSON struct {
	ID       string `json:"id"`
	Language string `json:"language"`
	Codec    string `json:"codec"`
	Forced   bool   `json:"forced"`
	Default  bool   `json:"default"`
	Kind     string `json:"kind"`
	External bool   `json:"external"`
}

// nativeID devuelve la parte final de un id del modelo tras el último ":".
func nativeID(id string) string {
	if i := strings.LastIndexByte(id, ':'); i >= 0 {
		return id[i+1:]
	}
	return id
}

func snapshotItemsByID(snap *model.Snapshot) map[string]*model.Item {
	byID := make(map[string]*model.Item)
	if snap == nil {
		return byID
	}
	for i := range snap.Items {
		it := &snap.Items[i]
		if _, exists := byID[it.ID]; !exists {
			byID[it.ID] = it
		}
	}
	return byID
}

func playItemDuration(item model.Item) int64 {
	if item.DurationMs != nil {
		return *item.DurationMs
	}
	for i := range item.Media {
		if item.Media[i].DurationMs != nil {
			return *item.Media[i].DurationMs
		}
		for j := range item.Media[i].Parts {
			if item.Media[i].Parts[j].DurationMs != nil {
				return *item.Media[i].Parts[j].DurationMs
			}
		}
	}
	return 0
}

func playPartDuration(version model.MediaVersion, part model.MediaPart, item model.Item) int64 {
	if part.DurationMs != nil {
		return *part.DurationMs
	}
	if version.DurationMs != nil {
		return *version.DurationMs
	}
	return playItemDuration(item)
}

func versionHasVideo(version model.MediaVersion) bool {
	for i := range version.Parts {
		for j := range version.Parts[i].Streams {
			if version.Parts[i].Streams[j].Kind == model.StreamVideo {
				return true
			}
		}
	}
	return false
}

func playItemSubtitle(item model.Item, byID map[string]*model.Item) string {
	if item.Kind == model.KindEpisode {
		var pieces []string
		var season, show *model.Item
		if item.ParentID != "" {
			season = byID[item.ParentID]
		}
		if season != nil && season.ParentID != "" {
			show = byID[season.ParentID]
		}
		if show != nil && show.Title != "" {
			pieces = append(pieces, show.Title)
		}
		if season != nil && season.Index != nil {
			pieces = append(pieces, fmt.Sprintf("T%d", *season.Index))
		}
		if item.Index != nil {
			pieces = append(pieces, fmt.Sprintf("E%d", *item.Index))
		}
		return strings.Join(pieces, " · ")
	}
	if item.Year != nil {
		return strconv.FormatInt(*item.Year, 10)
	}
	return ""
}

// playNextEpisodeID devuelve el siguiente episodio de una serie: el de menor
// índice mayor en la misma temporada o, si no hay, el primero de la siguiente.
func playNextEpisodeID(item model.Item, snap *model.Snapshot) string {
	if item.Kind != model.KindEpisode || snap == nil || item.Index == nil {
		return ""
	}
	var currentSeason *model.Item
	if item.ParentID != "" {
		currentSeason = byIDLookup(snap, item.ParentID)
	}
	// Episodio siguiente en la misma temporada.
	var nextEpIndex int64
	hasNextEp := false
	result := ""
	for i := range snap.Items {
		other := &snap.Items[i]
		if other.Kind != model.KindEpisode || other.ParentID != item.ParentID || other.Index == nil {
			continue
		}
		if *other.Index <= *item.Index {
			continue
		}
		if !hasNextEp || *other.Index < nextEpIndex {
			nextEpIndex = *other.Index
			result = other.ID
			hasNextEp = true
		}
	}
	if result != "" {
		return result
	}
	if currentSeason == nil || currentSeason.Index == nil || currentSeason.ParentID == "" {
		return ""
	}
	// Primera temporada posterior de la misma serie.
	var nextSeason *model.Item
	for i := range snap.Items {
		other := &snap.Items[i]
		if other.Kind != model.KindSeason || other.Index == nil || *other.Index <= *currentSeason.Index {
			continue
		}
		if other.ParentID != currentSeason.ParentID {
			continue
		}
		if nextSeason == nil || *other.Index < *nextSeason.Index {
			nextSeason = other
		}
	}
	if nextSeason == nil {
		return ""
	}
	// Primer episodio de esa temporada.
	var epIndex int64
	hasEp := false
	for i := range snap.Items {
		other := &snap.Items[i]
		if other.Kind != model.KindEpisode || other.ParentID != nextSeason.ID || other.Index == nil {
			continue
		}
		if !hasEp || *other.Index < epIndex {
			epIndex = *other.Index
			result = other.ID
			hasEp = true
		}
	}
	return result
}

func byIDLookup(snap *model.Snapshot, id string) *model.Item {
	if snap == nil || id == "" {
		return nil
	}
	for i := range snap.Items {
		if snap.Items[i].ID == id {
			return &snap.Items[i]
		}
	}
	return nil
}

func playSubtitleKind(codec string) (string, bool) {
	switch strings.ToLower(codec) {
	case "srt", "ass", "ssa", "mov_text", "webvtt", "subrip":
		return "text", true
	case "pgs", "hdmv_pgs_subtitle", "vobsub", "dvd_subtitle", "dvb_subtitle":
		return "image", true
	default:
		return "", false
	}
}

func playVersionLabel(version model.MediaVersion) string {
	parts := make([]string, 0, 3)
	if version.Width != nil {
		width := *version.Width
		switch {
		case width >= 3200:
			parts = append(parts, "4K")
		case width >= 1800:
			parts = append(parts, "1080p")
		case width >= 1200:
			parts = append(parts, "720p")
		case version.Height != nil:
			parts = append(parts, fmt.Sprintf("%dp", *version.Height))
		}
	}
	if version.VideoCodec != "" {
		codec := strings.ToUpper(version.VideoCodec)
		if strings.EqualFold(version.VideoCodec, "hevc") && version.Details["ma:bitDepth"] == "10" {
			codec = "HEVC 10 bits"
		}
		parts = append(parts, codec)
	}
	if version.Bitrate != nil {
		mbps := strconv.FormatFloat(float64(*version.Bitrate)/1_000_000, 'f', 1, 64)
		mbps = strings.Replace(mbps, ".", ",", 1)
		parts = append(parts, mbps+" Mb/s")
	}
	return strings.Join(parts, " · ")
}

// buildPlayItemResponse construye la respuesta de /api/vigilia/play/item sin los
// campos que dependen de Plex. Devuelve false si no hay ninguna versión con
// pista de vídeo.
func buildPlayItemResponse(detail catalog.ItemDetail, snap *model.Snapshot) (playItemResponse, bool) {
	item := detail.Item
	byID := snapshotItemsByID(snap)
	versions := make([]playVersionJSON, 0, len(item.Media))
	for i := range item.Media {
		version := item.Media[i]
		if !versionHasVideo(version) {
			continue
		}
		parts := make([]playPartJSON, 0, len(version.Parts))
		for j := range version.Parts {
			part := version.Parts[j]
			audio := make([]playAudioJSON, 0)
			subtitles := make([]playSubtitleJSON, 0)
			for k := range part.Streams {
				st := &part.Streams[k]
				switch st.Kind {
				case model.StreamAudio:
					var channels int64
					if st.Channels != nil {
						channels = *st.Channels
					}
					audio = append(audio, playAudioJSON{
						ID:       st.ID,
						Language: st.Language,
						Codec:    st.Codec,
						Channels: channels,
						Default:  st.Default,
					})
				case model.StreamSubtitle:
					kind, ok := playSubtitleKind(st.Codec)
					if !ok {
						continue
					}
					subtitles = append(subtitles, playSubtitleJSON{
						ID:       st.ID,
						Language: st.Language,
						Codec:    st.Codec,
						Forced:   st.Forced,
						Default:  st.Default,
						Kind:     kind,
						External: st.ExternalPath != "",
					})
				}
			}
			parts = append(parts, playPartJSON{
				ID:         part.ID,
				DurationMs: playPartDuration(version, part, item),
				Audio:      audio,
				Subtitles:  subtitles,
			})
		}
		versions = append(versions, playVersionJSON{
			ID:        version.ID,
			Label:     playVersionLabel(version),
			Container: version.Container,
			Parts:     parts,
		})
	}
	if len(versions) == 0 {
		return playItemResponse{}, false
	}
	return playItemResponse{
		ID:         item.ID,
		Title:      item.Title,
		Subtitle:   playItemSubtitle(item, byID),
		DurationMs: playItemDuration(item),
		Next:       playNextEpisodeID(item, snap),
		Versions:   versions,
	}, true
}
