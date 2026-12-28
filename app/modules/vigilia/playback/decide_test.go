package playback_test

import (
	"errors"
	"strings"
	"testing"

	"lauds/common/model"
	"lauds/modules/vigilia/playback"
)

func i64(v int64) *int64 { return &v }

func videoStream(id, codec string, index int64) model.Stream {
	return model.Stream{ID: id, Kind: model.StreamVideo, Index: i64(index), Codec: codec}
}

func audioStream(id, codec string, index int64, def bool) model.Stream {
	return model.Stream{ID: id, Kind: model.StreamAudio, Index: i64(index), Codec: codec, Default: def}
}

func subtitleStream(id, codec string, index *int64, externalPath string) model.Stream {
	return model.Stream{
		ID:           id,
		Kind:         model.StreamSubtitle,
		Index:        index,
		Codec:        codec,
		ExternalPath: externalPath,
	}
}

func caps(video []string, audio []string) playback.Caps {
	return playback.Caps{Video: video, Audio: audio}
}

func TestDirectMP4H264AAC(t *testing.T) {
	v := model.MediaVersion{Container: "mp4"}
	part := model.MediaPart{Streams: []model.Stream{
		videoStream("v0", "h264", 0),
		audioStream("a0", "aac", 1, true),
	}}

	plan, err := playback.Decide(v, part, caps([]string{"h264"}, []string{"aac"}), playback.Choice{})
	if err != nil {
		t.Fatalf("Decide error = %v", err)
	}
	if plan.Mode != playback.ModeDirect {
		t.Errorf("Mode = %q, se esperaba %q", plan.Mode, playback.ModeDirect)
	}
	if plan.AudioMode != playback.AudioCopy {
		t.Errorf("AudioMode = %q, se esperaba %q", plan.AudioMode, playback.AudioCopy)
	}
	if plan.VideoIndex != 0 {
		t.Errorf("VideoIndex = %d, se esperaba 0", plan.VideoIndex)
	}
	if plan.AudioID != "a0" {
		t.Errorf("AudioID = %q, se esperaba a0", plan.AudioID)
	}
	if plan.AudioIndex == nil || *plan.AudioIndex != 1 {
		t.Errorf("AudioIndex = %v, se esperaba 1", plan.AudioIndex)
	}
	if plan.Channels != 0 {
		t.Errorf("Channels = %d, se esperaba 0", plan.Channels)
	}
	if plan.Subtitle != nil {
		t.Errorf("Subtitle = %+v, se esperaba nil", plan.Subtitle)
	}
	if plan.Reason != "el navegador reproduce este fichero tal cual" {
		t.Errorf("Reason = %q", plan.Reason)
	}
}

func TestHEVC10Bits(t *testing.T) {
	v := model.MediaVersion{Container: "mp4"}
	video := videoStream("v0", "hevc", 0)
	video.Details = map[string]string{"ma:bitDepth": "10"}
	part := model.MediaPart{Streams: []model.Stream{
		video,
		audioStream("a0", "aac", 1, true),
	}}

	plan, err := playback.Decide(v, part, caps([]string{"h264"}, []string{"aac"}), playback.Choice{})
	if err != nil {
		t.Fatalf("Decide error = %v", err)
	}
	if plan.Mode != playback.ModeTranscode {
		t.Errorf("Mode = %q, se esperaba %q", plan.Mode, playback.ModeTranscode)
	}
	if !strings.Contains(plan.Reason, "HEVC de 10 bits") {
		t.Errorf("Reason = %q, debe mencionar HEVC de 10 bits", plan.Reason)
	}

	plan, err = playback.Decide(v, part, caps([]string{"h264", "hevc10"}, []string{"aac"}), playback.Choice{})
	if err != nil {
		t.Fatalf("Decide (con hevc10) error = %v", err)
	}
	if plan.Mode != playback.ModeDirect {
		t.Errorf("Mode con hevc10 = %q, se esperaba %q", plan.Mode, playback.ModeDirect)
	}

	t.Run("hevc 8 bits sin bitDepth", func(t *testing.T) {
		video8 := videoStream("v0", "hevc", 0)
		part8 := model.MediaPart{Streams: []model.Stream{
			video8,
			audioStream("a0", "aac", 1, true),
		}}
		plan8, err := playback.Decide(v, part8, caps([]string{"hevc"}, []string{"aac"}), playback.Choice{})
		if err != nil {
			t.Fatalf("Decide error = %v", err)
		}
		if plan8.Mode != playback.ModeDirect {
			t.Errorf("Mode = %q, se esperaba %q", plan8.Mode, playback.ModeDirect)
		}
	})
}

func TestRemuxAudioCodecAndChannels(t *testing.T) {
	v := model.MediaVersion{Container: "mkv"}
	audio := audioStream("a0", "ac3", 1, true)
	audio.Channels = i64(6)
	part := model.MediaPart{Streams: []model.Stream{
		videoStream("v0", "h264", 0),
		audio,
	}}

	plan, err := playback.Decide(v, part, caps([]string{"h264"}, []string{"aac", "mp3"}), playback.Choice{})
	if err != nil {
		t.Fatalf("Decide error = %v", err)
	}
	if plan.Mode != playback.ModeRemux {
		t.Errorf("Mode = %q, se esperaba %q", plan.Mode, playback.ModeRemux)
	}
	if plan.AudioMode != playback.AudioAAC {
		t.Errorf("AudioMode = %q, se esperaba %q", plan.AudioMode, playback.AudioAAC)
	}
	if plan.Channels != 6 {
		t.Errorf("Channels = %d, se esperaba 6", plan.Channels)
	}
	if plan.Reason != "el vídeo va tal cual; el audio AC3 se convierte a AAC" {
		t.Errorf("Reason = %q", plan.Reason)
	}

	plan, err = playback.Decide(v, part, caps([]string{"h264"}, []string{"aac", "ac3"}), playback.Choice{})
	if err != nil {
		t.Fatalf("Decide (con ac3) error = %v", err)
	}
	if plan.Mode != playback.ModeRemux {
		t.Errorf("Mode = %q, se esperaba %q", plan.Mode, playback.ModeRemux)
	}
	if plan.AudioMode != playback.AudioCopy {
		t.Errorf("AudioMode = %q, se esperaba %q", plan.AudioMode, playback.AudioCopy)
	}
	if plan.Channels != 0 {
		t.Errorf("Channels = %d, se esperaba 0", plan.Channels)
	}
	if plan.Reason != "el vídeo va tal cual y solo cambia el envoltorio" {
		t.Errorf("Reason = %q", plan.Reason)
	}
}

func TestAudioTrackChoiceFirst(t *testing.T) {
	v := model.MediaVersion{Container: "mp4"}
	part := model.MediaPart{Streams: []model.Stream{
		videoStream("v0", "h264", 0),
		audioStream("a1", "aac", 1, true),
		audioStream("a2", "aac", 2, false),
	}}
	c := caps([]string{"h264"}, []string{"aac"})

	plan, err := playback.Decide(v, part, c, playback.Choice{AudioID: "a2"})
	if err != nil {
		t.Fatalf("Decide (a2) error = %v", err)
	}
	if plan.Mode != playback.ModeRemux {
		t.Errorf("Mode con índice 2 = %q, se esperaba %q", plan.Mode, playback.ModeRemux)
	}
	if plan.AudioMode != playback.AudioCopy {
		t.Errorf("AudioMode con índice 2 = %q, se esperaba %q", plan.AudioMode, playback.AudioCopy)
	}
	if plan.AudioID != "a2" || plan.AudioIndex == nil || *plan.AudioIndex != 2 {
		t.Errorf("Audio elegido = %q / %v, se esperaba a2 / 2", plan.AudioID, plan.AudioIndex)
	}

	plan, err = playback.Decide(v, part, c, playback.Choice{AudioID: "a1"})
	if err != nil {
		t.Fatalf("Decide (a1) error = %v", err)
	}
	if plan.Mode != playback.ModeDirect {
		t.Errorf("Mode con índice 1 = %q, se esperaba %q", plan.Mode, playback.ModeDirect)
	}
}

func TestRemuxChannelsTrueHD(t *testing.T) {
	v := model.MediaVersion{Container: "mkv"}
	audio := audioStream("a0", "truehd", 1, true)
	audio.Channels = i64(8)
	part := model.MediaPart{Streams: []model.Stream{
		videoStream("v0", "h264", 0),
		audio,
	}}
	c := caps([]string{"h264"}, []string{"aac"})

	plan, err := playback.Decide(v, part, c, playback.Choice{})
	if err != nil {
		t.Fatalf("Decide error = %v", err)
	}
	if plan.Mode != playback.ModeRemux || plan.AudioMode != playback.AudioAAC {
		t.Errorf("Mode/AudioMode = %q/%q, se esperaba remux/aac", plan.Mode, plan.AudioMode)
	}
	if plan.Channels != 6 {
		t.Errorf("Channels = %d, se esperaba 6", plan.Channels)
	}

	part.Streams[1].Channels = nil
	plan, err = playback.Decide(v, part, c, playback.Choice{})
	if err != nil {
		t.Fatalf("Decide (sin Channels) error = %v", err)
	}
	if plan.Channels != 2 {
		t.Errorf("Channels sin pista = %d, se esperaba 2", plan.Channels)
	}
}

func TestImageSubtitleTranscodeAndExternalSRT(t *testing.T) {
	v := model.MediaVersion{Container: "mp4"}
	part := model.MediaPart{Streams: []model.Stream{
		videoStream("v0", "h264", 0),
		audioStream("a0", "aac", 1, true),
		subtitleStream("s-img", "pgs", i64(2), ""),
		subtitleStream("s-ext", "srt", nil, "/subs/pelicula.srt"),
	}}
	c := caps([]string{"h264"}, []string{"aac"})

	plan, err := playback.Decide(v, part, c, playback.Choice{SubtitleID: "s-img"})
	if err != nil {
		t.Fatalf("Decide (pgs) error = %v", err)
	}
	if plan.Mode != playback.ModeTranscode {
		t.Errorf("Mode con PGS = %q, se esperaba %q", plan.Mode, playback.ModeTranscode)
	}
	if plan.Reason != "el subtítulo elegido es una imagen y hay que incrustarlo" {
		t.Errorf("Reason con PGS = %q", plan.Reason)
	}
	if plan.Subtitle == nil || plan.Subtitle.Kind != playback.SubtitleImage ||
		plan.Subtitle.StreamID != "s-img" || plan.Subtitle.Index == nil || *plan.Subtitle.Index != 2 {
		t.Errorf("Subtitle con PGS = %+v", plan.Subtitle)
	}

	plan, err = playback.Decide(v, part, c, playback.Choice{SubtitleID: "s-ext"})
	if err != nil {
		t.Fatalf("Decide (srt externo) error = %v", err)
	}
	if plan.Mode != playback.ModeDirect {
		t.Errorf("Mode con SRT externo = %q, se esperaba %q", plan.Mode, playback.ModeDirect)
	}
	if plan.Subtitle == nil || plan.Subtitle.Kind != playback.SubtitleText ||
		plan.Subtitle.Index != nil || plan.Subtitle.ExternalPath != "/subs/pelicula.srt" {
		t.Errorf("Subtitle con SRT externo = %+v", plan.Subtitle)
	}

	t.Run("formato desconocido", func(t *testing.T) {
		badPart := model.MediaPart{Streams: []model.Stream{
			videoStream("v0", "h264", 0),
			audioStream("a0", "aac", 1, true),
			subtitleStream("s-bad", "rarito", i64(2), ""),
		}}
		_, err := playback.Decide(v, badPart, c, playback.Choice{SubtitleID: "s-bad"})
		if !errors.Is(err, playback.ErrBadStream) {
			t.Fatalf("err = %v, se esperaba ErrBadStream", err)
		}
		if !strings.Contains(err.Error(), "subtítulo con formato desconocido: rarito") {
			t.Errorf("err = %q, debe explicar el formato desconocido", err.Error())
		}
	})
}

func TestUnsupportedVideoAndContainer(t *testing.T) {
	c := caps([]string{"h264"}, []string{"aac"})

	avi := model.MediaPart{Streams: []model.Stream{
		videoStream("v0", "mpeg4", 0),
		audioStream("a0", "mp3", 1, true),
	}}
	plan, err := playback.Decide(model.MediaVersion{Container: "avi"}, avi, c, playback.Choice{})
	if err != nil {
		t.Fatalf("Decide (avi) error = %v", err)
	}
	if plan.Mode != playback.ModeTranscode {
		t.Errorf("Mode (avi) = %q, se esperaba %q", plan.Mode, playback.ModeTranscode)
	}
	if plan.Reason != "el navegador no reproduce vídeo MPEG4" {
		t.Errorf("Reason (avi) = %q", plan.Reason)
	}

	wmv := model.MediaPart{Streams: []model.Stream{
		videoStream("v0", "h264", 0),
		audioStream("a0", "aac", 1, true),
	}}
	plan, err = playback.Decide(model.MediaVersion{Container: "wmv"}, wmv, c, playback.Choice{})
	if err != nil {
		t.Fatalf("Decide (wmv) error = %v", err)
	}
	if plan.Mode != playback.ModeTranscode {
		t.Errorf("Mode (wmv) = %q, se esperaba %q", plan.Mode, playback.ModeTranscode)
	}
	if plan.Reason != "el contenedor wmv no se puede copiar" {
		t.Errorf("Reason (wmv) = %q", plan.Reason)
	}
}

func TestDecideErrorsAndNoAudio(t *testing.T) {
	v := model.MediaVersion{Container: "mp4"}
	part := model.MediaPart{Streams: []model.Stream{
		videoStream("v0", "h264", 0),
		audioStream("a0", "aac", 1, true),
	}}
	c := caps([]string{"h264"}, []string{"aac"})

	if _, err := playback.Decide(v, part, c, playback.Choice{AudioID: "de-otra-parte"}); !errors.Is(err, playback.ErrBadStream) {
		t.Errorf("audio de otra parte: err = %v, se esperaba ErrBadStream", err)
	}
	if _, err := playback.Decide(v, part, c, playback.Choice{AudioID: "v0"}); !errors.Is(err, playback.ErrBadStream) {
		t.Errorf("audio que es vídeo: err = %v, se esperaba ErrBadStream", err)
	}

	noVideo := model.MediaPart{Streams: []model.Stream{
		audioStream("a0", "aac", 1, true),
	}}
	if _, err := playback.Decide(v, noVideo, c, playback.Choice{}); !errors.Is(err, playback.ErrNoVideo) {
		t.Errorf("sin vídeo: err = %v, se esperaba ErrNoVideo", err)
	}

	nilIndexVideo := model.MediaPart{Streams: []model.Stream{
		{ID: "v0", Kind: model.StreamVideo, Index: nil, Codec: "h264"},
	}}
	if _, err := playback.Decide(v, nilIndexVideo, c, playback.Choice{}); !errors.Is(err, playback.ErrNoVideo) {
		t.Errorf("vídeo con índice nil: err = %v, se esperaba ErrNoVideo", err)
	}

	noAudio := model.MediaPart{Streams: []model.Stream{
		videoStream("v0", "h264", 0),
	}}
	plan, err := playback.Decide(v, noAudio, c, playback.Choice{})
	if err != nil {
		t.Fatalf("Decide (sin audio) error = %v", err)
	}
	if plan.AudioID != "" || plan.AudioIndex != nil {
		t.Errorf("Audio sin pistas = %q / %v, se esperaba vacío / nil", plan.AudioID, plan.AudioIndex)
	}
	if plan.AudioMode != playback.AudioCopy {
		t.Errorf("AudioMode sin audio = %q, se esperaba %q", plan.AudioMode, playback.AudioCopy)
	}
	if plan.Mode != playback.ModeDirect {
		t.Errorf("Mode sin audio = %q, se esperaba %q", plan.Mode, playback.ModeDirect)
	}
}

func TestDefaultAudioFallbackLowestIndex(t *testing.T) {
	v := model.MediaVersion{Container: "mp4"}
	part := model.MediaPart{Streams: []model.Stream{
		videoStream("v0", "h264", 0),
		audioStream("a3", "aac", 3, false),
		audioStream("a1", "aac", 1, false),
	}}
	c := caps([]string{"h264"}, []string{"aac"})

	plan, err := playback.Decide(v, part, c, playback.Choice{})
	if err != nil {
		t.Fatalf("Decide error = %v", err)
	}
	if plan.AudioID != "a1" || plan.AudioIndex == nil || *plan.AudioIndex != 1 {
		t.Errorf("Audio elegido = %q / %v, se esperaba a1 / 1", plan.AudioID, plan.AudioIndex)
	}
	if plan.Mode != playback.ModeDirect {
		t.Errorf("Mode = %q, se esperaba %q", plan.Mode, playback.ModeDirect)
	}

	t.Run("Default manda sobre el índice", func(t *testing.T) {
		withDefault := model.MediaPart{Streams: []model.Stream{
			videoStream("v0", "h264", 0),
			audioStream("a1", "aac", 1, false),
			audioStream("a2", "aac", 2, true),
		}}
		p, err := playback.Decide(v, withDefault, c, playback.Choice{})
		if err != nil {
			t.Fatalf("Decide error = %v", err)
		}
		if p.AudioID != "a2" {
			t.Errorf("AudioID = %q, se esperaba a2", p.AudioID)
		}
		if p.Mode != playback.ModeRemux {
			t.Errorf("Mode = %q, se esperaba %q (no es la primera pista)", p.Mode, playback.ModeRemux)
		}
	})
}

func TestDecideNilFields(t *testing.T) {
	v := model.MediaVersion{Container: "mkv"}
	audio := model.Stream{ID: "a0", Kind: model.StreamAudio, Codec: "ac3", Index: nil, Channels: nil}
	video := model.Stream{ID: "v0", Kind: model.StreamVideo, Index: i64(0), Codec: "h264", Details: nil}
	part := model.MediaPart{Streams: []model.Stream{video, audio}}

	plan, err := playback.Decide(v, part, caps([]string{"h264"}, []string{"aac"}), playback.Choice{})
	if err != nil {
		t.Fatalf("Decide error = %v", err)
	}
	if plan.AudioID != "a0" || plan.AudioIndex != nil {
		t.Errorf("Audio = %q / %v, se esperaba a0 / nil", plan.AudioID, plan.AudioIndex)
	}
	if plan.Mode != playback.ModeRemux || plan.AudioMode != playback.AudioAAC || plan.Channels != 2 {
		t.Errorf("Plan = %q/%q/%d, se esperaba remux/aac/2", plan.Mode, plan.AudioMode, plan.Channels)
	}
}
