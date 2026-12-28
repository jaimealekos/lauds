// Decisión de reproducción de una parte de vídeo en un cliente concreto:
// directo, remux propio o conversión de Plex.
package playback

import (
	"errors"
	"fmt"
	"strings"

	"lauds/common/model"
)

// Caps son las capacidades del cliente, medidas por la interfaz con
// MediaSource.isTypeSupported. Video: "h264", "hevc" (8 bits), "hevc10"
// (10 bits), "vp9", "av1". Audio: "aac", "mp3", "opus", "flac", "vorbis",
// "ac3", "eac3". Los valores desconocidos se ignoran.
type Caps struct {
	Video []string `json:"video"`
	Audio []string `json:"audio"`
}

// Choice es la elección del usuario: ids del modelo ("plex:stream:123").
// "" = la de por defecto (audio) o ninguno (subtítulo).
type Choice struct {
	AudioID    string `json:"audio"`
	SubtitleID string `json:"subtitle"`
}

type Mode string

const (
	ModeDirect    Mode = "direct"    // el fichero tal cual, con Range
	ModeRemux     Mode = "remux"     // ffmpeg copia el vídeo a MP4 fragmentado (trabajador reproduccion)
	ModeTranscode Mode = "transcode" // conversión de Plex por HLS
)

type AudioMode string

const (
	AudioCopy AudioMode = "copy" // la pista va tal cual
	AudioAAC  AudioMode = "aac"  // se convierte a AAC (solo en remux)
)

type SubtitleKind string

const (
	SubtitleText  SubtitleKind = "text"  // srt, ass, ssa, mov_text, webvtt, subrip: se sirve como WebVTT aparte
	SubtitleImage SubtitleKind = "image" // pgs, hdmv_pgs_subtitle, vobsub, dvd_subtitle, dvb_subtitle: Plex lo incrusta
)

type Subtitle struct {
	StreamID     string       `json:"stream_id"`
	Kind         SubtitleKind `json:"kind"`
	Index        *int64       `json:"index"`         // índice de la pista dentro del fichero; nil si es externo
	ExternalPath string       `json:"external_path"` // fichero aparte; "" si va dentro
}

type Plan struct {
	Mode       Mode      `json:"mode"`
	Reason     string    `json:"reason"`      // castellano, para el tooltip de la interfaz
	VideoIndex int64     `json:"video_index"` // índice de la pista de vídeo en el fichero
	AudioID    string    `json:"audio_id"`    // pista de audio elegida; "" si el vídeo no tiene audio
	AudioIndex *int64    `json:"audio_index"` // su índice en el fichero; nil si no hay audio
	AudioMode  AudioMode `json:"audio_mode"`  // en direct y transcode siempre "copy" (no significa nada en transcode)
	Channels   int64     `json:"channels"`    // canales de salida en remux con aac: min(canales de la pista, 6); 2 si se desconoce
	Subtitle   *Subtitle `json:"subtitle"`    // nil = sin subtítulos
}

var (
	ErrNoVideo   = errors.New("la parte no tiene pista de vídeo")
	ErrBadStream = errors.New("la pista elegida no es de esta parte") // se envuelve con el id: fmt.Errorf("%w: %s", ErrBadStream, id)
)

// Decide elige cómo reproducir part de v según las capacidades del cliente y
// la elección del usuario.
func Decide(v model.MediaVersion, part model.MediaPart, caps Caps, choice Choice) (Plan, error) {
	videoPos := -1
	for i := range part.Streams {
		st := &part.Streams[i]
		if st.Kind == model.StreamVideo && st.Index != nil {
			videoPos = i
			break
		}
	}
	if videoPos == -1 {
		return Plan{}, ErrNoVideo
	}
	video := &part.Streams[videoPos]
	family := videoFamily(video)
	videoOK := family != "" && stringSet(caps.Video)[family]

	audio, audioPos, err := chooseAudio(part, choice.AudioID)
	if err != nil {
		return Plan{}, err
	}
	firstAudio := true
	if audio != nil {
		firstPos := -1
		for i := range part.Streams {
			st := &part.Streams[i]
			if st.Kind != model.StreamAudio {
				continue
			}
			if firstPos == -1 || audioIndexLess(st, &part.Streams[firstPos]) {
				firstPos = i
			}
		}
		firstAudio = audioPos == firstPos
	}
	audioOK := true
	if audio != nil {
		audioOK = stringSet(caps.Audio)[strings.ToLower(audio.Codec)]
	}

	subtitle, err := chooseSubtitle(part, choice.SubtitleID)
	if err != nil {
		return Plan{}, err
	}

	plan := Plan{
		VideoIndex: *video.Index,
		AudioMode:  AudioCopy,
		Subtitle:   subtitle,
	}
	if audio != nil {
		plan.AudioID = audio.ID
		if audio.Index != nil {
			idx := *audio.Index
			plan.AudioIndex = &idx
		}
	}

	container := strings.ToLower(v.Container)
	switch {
	case subtitle != nil && subtitle.Kind == SubtitleImage:
		plan.Mode = ModeTranscode
		plan.Reason = "el subtítulo elegido es una imagen y hay que incrustarlo"
	case videoOK && isDirectContainer(container) && audioOK && firstAudio:
		plan.Mode = ModeDirect
		plan.Reason = "el navegador reproduce este fichero tal cual"
	case videoOK && isRemuxContainer(container):
		plan.Mode = ModeRemux
		if audioOK {
			plan.AudioMode = AudioCopy
			plan.Reason = "el vídeo va tal cual y solo cambia el envoltorio"
		} else {
			plan.AudioMode = AudioAAC
			plan.Reason = fmt.Sprintf("el vídeo va tal cual; el audio %s se convierte a AAC", strings.ToUpper(audio.Codec))
			if audio.Channels != nil && *audio.Channels > 0 {
				ch := *audio.Channels
				if ch > 6 {
					ch = 6
				}
				plan.Channels = ch
			} else {
				plan.Channels = 2
			}
		}
	default:
		plan.Mode = ModeTranscode
		if !videoOK {
			plan.Reason = fmt.Sprintf("el navegador no reproduce vídeo %s", videoCodecName(family, video.Codec))
		} else {
			plan.Reason = fmt.Sprintf("el contenedor %s no se puede copiar", container)
		}
	}
	return plan, nil
}

func chooseAudio(part model.MediaPart, id string) (*model.Stream, int, error) {
	if id != "" {
		for i := range part.Streams {
			st := &part.Streams[i]
			if st.ID != id {
				continue
			}
			if st.Kind != model.StreamAudio {
				return nil, -1, fmt.Errorf("%w: %s", ErrBadStream, id)
			}
			return st, i, nil
		}
		return nil, -1, fmt.Errorf("%w: %s", ErrBadStream, id)
	}
	for i := range part.Streams {
		st := &part.Streams[i]
		if st.Kind == model.StreamAudio && st.Default {
			return st, i, nil
		}
	}
	var chosen *model.Stream
	pos := -1
	for i := range part.Streams {
		st := &part.Streams[i]
		if st.Kind != model.StreamAudio {
			continue
		}
		if chosen == nil || audioIndexLess(st, chosen) {
			chosen = st
			pos = i
		}
	}
	return chosen, pos, nil
}

func chooseSubtitle(part model.MediaPart, id string) (*Subtitle, error) {
	if id == "" {
		return nil, nil
	}
	var stream *model.Stream
	for i := range part.Streams {
		st := &part.Streams[i]
		if st.ID != id {
			continue
		}
		if st.Kind != model.StreamSubtitle {
			return nil, fmt.Errorf("%w: %s", ErrBadStream, id)
		}
		stream = st
		break
	}
	if stream == nil {
		return nil, fmt.Errorf("%w: %s", ErrBadStream, id)
	}
	codec := strings.ToLower(stream.Codec)
	kind, ok := subtitleKind(codec)
	if !ok {
		return nil, fmt.Errorf("%w: subtítulo con formato desconocido: %s", ErrBadStream, codec)
	}
	sub := &Subtitle{
		StreamID:     stream.ID,
		Kind:         kind,
		ExternalPath: stream.ExternalPath,
	}
	if stream.Index != nil {
		idx := *stream.Index
		sub.Index = &idx
	}
	return sub, nil
}

func videoFamily(st *model.Stream) string {
	switch strings.ToLower(st.Codec) {
	case "h264":
		return "h264"
	case "hevc":
		if st.Details["ma:bitDepth"] == "10" {
			return "hevc10"
		}
		return "hevc"
	case "vp9":
		return "vp9"
	case "av1":
		return "av1"
	default:
		return ""
	}
}

func videoCodecName(family, codec string) string {
	if family == "hevc10" {
		return "HEVC de 10 bits"
	}
	return strings.ToUpper(codec)
}

func subtitleKind(codec string) (SubtitleKind, bool) {
	switch codec {
	case "srt", "ass", "ssa", "mov_text", "webvtt", "subrip":
		return SubtitleText, true
	case "pgs", "hdmv_pgs_subtitle", "vobsub", "dvd_subtitle", "dvb_subtitle":
		return SubtitleImage, true
	default:
		return "", false
	}
}

func audioIndexLess(a, b *model.Stream) bool {
	switch {
	case a.Index != nil && b.Index != nil:
		return *a.Index < *b.Index
	case a.Index != nil:
		return true
	case b.Index != nil:
		return false
	default:
		return false
	}
}

func stringSet(values []string) map[string]bool {
	set := make(map[string]bool, len(values))
	for _, v := range values {
		set[v] = true
	}
	return set
}

func isDirectContainer(container string) bool {
	switch container {
	case "mp4", "mov", "m4v":
		return true
	default:
		return false
	}
}

func isRemuxContainer(container string) bool {
	switch container {
	case "mkv", "mp4", "mov", "m4v", "mpegts", "ts", "avi", "webm":
		return true
	default:
		return false
	}
}
