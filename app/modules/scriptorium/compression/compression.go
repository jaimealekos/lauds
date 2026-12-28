// Primer filtro del análisis de compresión: decide qué versiones de medio
// merecen recomprimirse, cuánto se ganaría, cuánto costaría y en qué orden.
package compression

import (
	"sort"

	"lauds/common/model"
)

type Params struct {
	EfficientCodecs  []string           `json:"efficient_codecs"` // en minúsculas; se comparan en minúsculas
	TargetBPP        map[string]float64 `json:"target_bpp"`       // claves "2160p", "1080p", "720p", "sd"
	MinSizeBytes     int64              `json:"min_size_bytes"`
	MinSavingBytes   int64              `json:"min_saving_bytes"`
	AudioBitsPerChan int64              `json:"audio_bits_per_channel"`
	FPSPerMegapixel  float64            `json:"fps_per_megapixel"`
}

type Candidate struct {
	ItemID         string   `json:"item_id"`
	MediaID        string   `json:"media_id"` // MediaVersion.ID
	LibraryID      string   `json:"library_id"`
	Kind           string   `json:"kind"`
	Title          string   `json:"title"` // ver «Título»
	Year           *int64   `json:"year"`
	Paths          []string `json:"paths"` // rutas de las partes, en orden
	Codec          string   `json:"codec"`
	Width          int64    `json:"width"`
	Height         int64    `json:"height"`
	FPS            float64  `json:"fps"`
	DurationS      float64  `json:"duration_s"`
	SizeBytes      int64    `json:"size_bytes"`
	AudioBitsPerS  int64    `json:"audio_bits_per_s"`
	VideoBitsPerS  int64    `json:"video_bits_per_s"`
	BPP            float64  `json:"bpp"`
	Class          string   `json:"class"` // "2160p", "1080p", "720p", "sd"
	TargetBPP      float64  `json:"target_bpp"`
	EstimatedBytes int64    `json:"estimated_bytes"`
	SavingBytes    int64    `json:"saving_bytes"`
	SavingRatio    float64  `json:"saving_ratio"`
	EncodeSeconds  float64  `json:"encode_seconds"`
	Score          float64  `json:"score"`
}

type Analysis struct {
	Candidates         []Candidate      `json:"candidates"`
	Discarded          map[string]int64 `json:"discarded"`
	Examined           int64            `json:"examined"`
	TotalSavingBytes   int64            `json:"total_saving_bytes"`
	TotalEncodeSeconds float64          `json:"total_encode_seconds"`
}

// Analyze examina las versiones de medio de los elementos de tipo movie,
// episode o video del snapshot, dejando fuera las que caen en las exenciones.
// No devuelve errores: lo descartable se cuenta en Discarded.
func Analyze(s *model.Snapshot, p Params, e Exclusions) Analysis {
	a := Analysis{Candidates: []Candidate{}, Discarded: map[string]int64{}}
	if s == nil {
		return a
	}

	rules := prepareExclusions(e)
	byID := make(map[string]*model.Item, len(s.Items))
	for i := range s.Items {
		byID[s.Items[i].ID] = &s.Items[i]
	}

	for i := range s.Items {
		item := &s.Items[i]
		switch item.Kind {
		case model.KindMovie, model.KindEpisode, model.KindVideo:
		default:
			continue
		}
		for j := range item.Media {
			a.Examined++
			version := &item.Media[j]
			if rules.excludes(item, version, byID) {
				a.Discarded["excluded"]++
				continue
			}
			res := evaluateVersion(item, version, p, byID)
			if res.discard != "" {
				a.Discarded[res.discard]++
				continue
			}
			a.Candidates = append(a.Candidates, res.candidate)
		}
	}

	sort.SliceStable(a.Candidates, func(i, j int) bool {
		ci, cj := a.Candidates[i], a.Candidates[j]
		if ci.Score != cj.Score {
			return ci.Score > cj.Score
		}
		if ci.SavingBytes != cj.SavingBytes {
			return ci.SavingBytes > cj.SavingBytes
		}
		return ci.ItemID < cj.ItemID
	})
	for _, c := range a.Candidates {
		a.TotalSavingBytes += c.SavingBytes
		a.TotalEncodeSeconds += c.EncodeSeconds
	}
	return a
}

// ItemTitle devuelve el título del candidato según la fórmula de compression:
// el título del elemento o, en episodios, «Serie · T01E05 · Episodio».
func ItemTitle(item *model.Item, byID map[string]*model.Item) string {
	return itemTitle(item, byID)
}
