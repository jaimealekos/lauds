// Cálculo de una versión de medio: metadatos, bitrates, estimación de ahorro
// y coste de codificación.
package compression

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"lauds/common/model"
)

type result struct {
	candidate Candidate
	discard   string // motivo de descarte; "" si es candidato
}

func evaluateVersion(item *model.Item, v *model.MediaVersion, p Params, byID map[string]*model.Item) result {
	if len(v.Parts) == 0 {
		return result{discard: "no_parts"}
	}

	parts := append([]model.MediaPart(nil), v.Parts...)
	sort.SliceStable(parts, func(i, j int) bool {
		return parts[i].Index < parts[j].Index
	})

	durationMs, ok := versionDurationMs(v, parts)
	if !ok {
		return result{discard: "missing_metadata"}
	}
	if v.Width == nil || *v.Width <= 0 || v.Height == nil || *v.Height <= 0 {
		return result{discard: "missing_metadata"}
	}
	if v.FrameRate == nil || *v.FrameRate <= 0 {
		return result{discard: "missing_metadata"}
	}
	size, ok := versionSize(v, parts)
	if !ok {
		return result{discard: "missing_metadata"}
	}

	height := *v.Height
	class := resolutionClass(height)
	target, ok := p.TargetBPP[class]
	if !ok {
		return result{discard: "missing_metadata"}
	}

	if isEfficientCodec(v.VideoCodec, p.EfficientCodecs) {
		return result{discard: "efficient_codec"}
	}
	if size < p.MinSizeBytes {
		return result{discard: "too_small"}
	}

	width := *v.Width
	fps := *v.FrameRate
	durationS := float64(durationMs) / 1000
	audioBits := audioBitsPerS(v, parts[0], p)
	totalBits := int64(math.Round(float64(size) * 8 / durationS))
	videoBits := totalBits - audioBits
	if videoBits <= 0 {
		return result{discard: "inconsistent_bitrate"}
	}

	pixels := width * height
	bpp := float64(videoBits) / (float64(pixels) * fps)
	if bpp <= target {
		return result{discard: "below_target"}
	}

	estimated := int64(math.Round((target*float64(pixels)*fps + float64(audioBits)) * durationS / 8))
	saving := size - estimated
	if saving <= 0 || saving < p.MinSavingBytes {
		return result{discard: "small_saving"}
	}

	paths := make([]string, len(parts))
	for i, part := range parts {
		paths[i] = part.Path
	}
	encodeSeconds := (durationS * fps) * (float64(pixels) / 1e6) / p.FPSPerMegapixel
	score := float64(saving) / encodeSeconds

	return result{candidate: Candidate{
		ItemID:         item.ID,
		MediaID:        v.ID,
		LibraryID:      item.LibraryID,
		Kind:           string(item.Kind),
		Title:          itemTitle(item, byID),
		Year:           item.Year,
		Paths:          paths,
		Codec:          v.VideoCodec,
		Width:          width,
		Height:         height,
		FPS:            fps,
		DurationS:      durationS,
		SizeBytes:      size,
		AudioBitsPerS:  audioBits,
		VideoBitsPerS:  videoBits,
		BPP:            bpp,
		Class:          class,
		TargetBPP:      target,
		EstimatedBytes: estimated,
		SavingBytes:    saving,
		SavingRatio:    float64(saving) / float64(size),
		EncodeSeconds:  encodeSeconds,
		Score:          score,
	}}
}

// versionDurationMs usa la duración de la versión o, si falta, la suma de las
// duraciones de las partes.
func versionDurationMs(v *model.MediaVersion, parts []model.MediaPart) (int64, bool) {
	var durationMs int64
	if v.DurationMs != nil {
		durationMs = *v.DurationMs
	} else {
		for _, part := range parts {
			if part.DurationMs != nil {
				durationMs += *part.DurationMs
			}
		}
	}
	if durationMs <= 0 {
		return 0, false
	}
	return durationMs, true
}

// versionSize suma los tamaños de las partes; si alguna parte no lo tiene, usa
// el tamaño de la versión.
func versionSize(v *model.MediaVersion, parts []model.MediaPart) (int64, bool) {
	var sum int64
	allKnown := true
	for _, part := range parts {
		if part.SizeBytes == nil {
			allKnown = false
			break
		}
		sum += *part.SizeBytes
	}
	if allKnown {
		return sum, true
	}
	if v.SizeBytes == nil {
		return 0, false
	}
	return *v.SizeBytes, true
}

func resolutionClass(height int64) string {
	switch {
	case height >= 1600:
		return "2160p"
	case height >= 900:
		return "1080p"
	case height >= 700:
		return "720p"
	default:
		return "sd"
	}
}

func isEfficientCodec(codec string, efficient []string) bool {
	lower := strings.ToLower(codec)
	for _, e := range efficient {
		if strings.ToLower(e) == lower {
			return true
		}
	}
	return false
}

func audioBitsPerS(v *model.MediaVersion, first model.MediaPart, p Params) int64 {
	var audio int64
	hasAudio := false
	for _, stream := range first.Streams {
		if stream.Kind != model.StreamAudio {
			continue
		}
		hasAudio = true
		if stream.Bitrate != nil {
			audio += *stream.Bitrate
			continue
		}
		channels := int64(2)
		if stream.Channels != nil && *stream.Channels > 0 {
			channels = *stream.Channels
		}
		audio += channels * p.AudioBitsPerChan
	}
	if hasAudio {
		return audio
	}
	channels := int64(2)
	if v.AudioChannels != nil && *v.AudioChannels > 0 {
		channels = *v.AudioChannels
	}
	return channels * p.AudioBitsPerChan
}

func itemTitle(item *model.Item, byID map[string]*model.Item) string {
	if item.Kind != model.KindEpisode {
		return item.Title
	}
	var pieces []string
	var season *model.Item
	if item.ParentID != "" {
		season = byID[item.ParentID]
	}
	if season != nil && season.ParentID != "" {
		if show := byID[season.ParentID]; show != nil && show.Title != "" {
			pieces = append(pieces, show.Title)
		}
	}
	if season != nil && season.Index != nil && item.Index != nil {
		pieces = append(pieces, fmt.Sprintf("T%02dE%02d", *season.Index, *item.Index))
	}
	if item.Title != "" {
		pieces = append(pieces, item.Title)
	}
	return strings.Join(pieces, " · ")
}
