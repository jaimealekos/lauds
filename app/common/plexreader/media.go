// Lectura de medios de Plex (media_items, media_parts y media_streams).
package plexreader

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"lauds/common/model"
	"lauds/common/sqlitecli"
)

type mediaPartWork struct {
	native      int64
	mediaNative int64
	part        *model.MediaPart
}

type mediaVersionWork struct {
	native             int64
	metadataItemNative int64
	version            *model.MediaVersion
	parts              []*mediaPartWork
}

type mediaBuilder struct {
	result          *metadataResult
	report          *model.Report
	versions        []*mediaVersionWork
	versionByNative map[int64]*mediaVersionWork
	partByNative    map[int64]*mediaPartWork
}

// readMedia lee versiones, partes y pistas y las monta dentro de los elementos.
func readMedia(ctx context.Context, r *sqlitecli.Runner, dbPath string, result *metadataResult, report *model.Report) error {
	builder := &mediaBuilder{
		result:          result,
		report:          report,
		versions:        []*mediaVersionWork{},
		versionByNative: map[int64]*mediaVersionWork{},
		partByNative:    map[int64]*mediaPartWork{},
	}
	if err := builder.readVersions(ctx, r, dbPath); err != nil {
		return err
	}
	if err := builder.readParts(ctx, r, dbPath); err != nil {
		return err
	}
	if err := builder.readStreams(ctx, r, dbPath); err != nil {
		return err
	}
	builder.attachVersions()
	return nil
}

// readVersions lee media_items y crea las versiones de cada elemento.
func (m *mediaBuilder) readVersions(ctx context.Context, r *sqlitecli.Runner, dbPath string) error {
	query := `select id, metadata_item_id, container, duration, bitrate, width, height,
		display_aspect_ratio, frames_per_second, video_codec, audio_codec, audio_channels, size,
		source, hints, settings, sample_aspect_ratio, color_trc, proxy_type,
		optimized_for_streaming, interlaced, media_analysis_version, deleted_at, extra_data
		from media_items order by id`
	if err := r.Query(ctx, dbPath, query, func(row sqlitecli.Row) error {
		id, ok := row.Int("id")
		if !ok {
			return nil
		}
		metaNative, hasMeta := row.Int("metadata_item_id")
		if !hasMeta || m.result.itemsByNative[metaNative] == nil {
			m.report.Skip("media_without_item", 1)
			return nil
		}
		version := buildMediaVersion(row, id, fmt.Sprintf("media %d", id), m.report)
		work := &mediaVersionWork{native: id, metadataItemNative: metaNative, version: version}
		m.versions = append(m.versions, work)
		m.versionByNative[id] = work
		return nil
	}); err != nil {
		return fmt.Errorf("leyendo versiones de medios de Plex: %w", err)
	}
	return nil
}

// buildMediaVersion construye una MediaVersion a partir de su fila.
func buildMediaVersion(row sqlitecli.Row, id int64, owner string, report *model.Report) *model.MediaVersion {
	details := map[string]string{}
	detailsText(details, row, "source")
	detailsText(details, row, "hints")
	detailsText(details, row, "settings")
	detailsFloat(details, row, "sample_aspect_ratio")
	detailsText(details, row, "color_trc")
	detailsInt(details, row, "proxy_type")
	detailsBool(details, row, "optimized_for_streaming")
	detailsBool(details, row, "interlaced")
	detailsInt(details, row, "media_analysis_version")
	detailsInstant(details, row, "deleted_at", owner, report)
	addExtraData(details, text(row, "extra_data"), owner, report)
	return &model.MediaVersion{
		ID:            plexID("media", id),
		Container:     text(row, "container"),
		DurationMs:    intPtr(row, "duration"),
		Bitrate:       intPtr(row, "bitrate"),
		Width:         intPtr(row, "width"),
		Height:        intPtr(row, "height"),
		AspectRatio:   floatPtr(row, "display_aspect_ratio"),
		FrameRate:     floatPtr(row, "frames_per_second"),
		VideoCodec:    text(row, "video_codec"),
		AudioCodec:    text(row, "audio_codec"),
		AudioChannels: intPtr(row, "audio_channels"),
		SizeBytes:     intPtr(row, "size"),
		Parts:         []model.MediaPart{},
		Details:       details,
	}
}

// readParts lee media_parts y las cuelga de su versión.
func (m *mediaBuilder) readParts(ctx context.Context, r *sqlitecli.Runner, dbPath string) error {
	query := `select id, media_item_id, hash, open_subtitle_hash, file, "index", size,
		duration, deleted_at, extra_data from media_parts order by id`
	if err := r.Query(ctx, dbPath, query, func(row sqlitecli.Row) error {
		id, ok := row.Int("id")
		if !ok {
			return nil
		}
		mediaNative, hasMedia := row.Int("media_item_id")
		var version *mediaVersionWork
		if hasMedia {
			version = m.versionByNative[mediaNative]
		}
		if version == nil {
			m.report.Skip("part_without_media", 1)
			return nil
		}
		part := buildMediaPart(row, id, fmt.Sprintf("parte %d", id), m.report)
		work := &mediaPartWork{native: id, mediaNative: mediaNative, part: part}
		version.parts = append(version.parts, work)
		m.partByNative[id] = work
		return nil
	}); err != nil {
		return fmt.Errorf("leyendo partes de medios de Plex: %w", err)
	}
	return nil
}

// buildMediaPart construye una MediaPart a partir de su fila.
func buildMediaPart(row sqlitecli.Row, id int64, owner string, report *model.Report) *model.MediaPart {
	details := map[string]string{}
	detailsText(details, row, "hash")
	detailsText(details, row, "open_subtitle_hash")
	detailsInstant(details, row, "deleted_at", owner, report)
	addExtraData(details, text(row, "extra_data"), owner, report)
	return &model.MediaPart{
		ID:         plexID("part", id),
		Path:       text(row, "file"),
		SizeBytes:  intPtr(row, "size"),
		DurationMs: intPtr(row, "duration"),
		Index:      intOrZero(row, "index"),
		Streams:    []model.Stream{},
		Details:    details,
	}
}

// readStreams lee media_streams y las coloca en su parte.
func (m *mediaBuilder) readStreams(ctx context.Context, r *sqlitecli.Runner, dbPath string) error {
	query := `select id, stream_type_id, media_item_id, media_part_id, "index", codec,
		language, channels, bitrate, "default", forced, url, extra_data
		from media_streams order by id`
	if err := r.Query(ctx, dbPath, query, func(row sqlitecli.Row) error {
		id, ok := row.Int("id")
		if !ok {
			return nil
		}
		stream := buildStream(row, id, fmt.Sprintf("stream %d", id), m.report)
		target := m.streamTarget(row)
		if target == nil {
			m.report.Skip("stream_without_part", 1)
			return nil
		}
		target.part.Streams = append(target.part.Streams, stream)
		return nil
	}); err != nil {
		return fmt.Errorf("leyendo pistas de medios de Plex: %w", err)
	}
	return nil
}

// buildStream construye un Stream a partir de su fila.
func buildStream(row sqlitecli.Row, id int64, owner string, report *model.Report) model.Stream {
	details := map[string]string{}
	streamType, hasType := row.Int("stream_type_id")
	kind := model.StreamOther
	if hasType {
		switch streamType {
		case 1:
			kind = model.StreamVideo
		case 2:
			kind = model.StreamAudio
		case 3:
			kind = model.StreamSubtitle
		case 4:
			kind = model.StreamLyrics
		default:
			details["stream_type"] = strconv.FormatInt(streamType, 10)
		}
	}
	rawURL := text(row, "url")
	externalPath := ""
	if strings.HasPrefix(rawURL, "file://") {
		parsed, err := url.Parse(rawURL)
		if err != nil {
			report.AddWarning(fmt.Sprintf("%s: url ilegible: %q", owner, rawURL))
		} else {
			externalPath = parsed.Path
		}
	} else if rawURL != "" {
		details["url"] = rawURL
	}
	addExtraData(details, text(row, "extra_data"), owner, report)

	def, _ := row.Int("default")
	forced, _ := row.Int("forced")
	return model.Stream{
		ID:           plexID("stream", id),
		Kind:         kind,
		Index:        intPtr(row, "index"),
		Codec:        text(row, "codec"),
		Language:     text(row, "language"),
		Channels:     intPtr(row, "channels"),
		Bitrate:      intPtr(row, "bitrate"),
		Default:      def != 0,
		Forced:       forced != 0,
		ExternalPath: externalPath,
		Details:      details,
	}
}

// streamTarget resuelve la parte donde va una pista: la indicada o la primera
// de su versión.
func (m *mediaBuilder) streamTarget(row sqlitecli.Row) *mediaPartWork {
	if partNative, ok := row.Int("media_part_id"); ok {
		if target := m.partByNative[partNative]; target != nil {
			return target
		}
	}
	if mediaNative, ok := row.Int("media_item_id"); ok {
		if version := m.versionByNative[mediaNative]; version != nil && len(version.parts) > 0 {
			return version.parts[0]
		}
	}
	return nil
}

// attachVersions cuelga cada versión montada del elemento que la contiene.
func (m *mediaBuilder) attachVersions() {
	for _, work := range m.versions {
		version := work.version
		for _, partWork := range work.parts {
			version.Parts = append(version.Parts, *partWork.part)
		}
		item := m.result.itemsByNative[work.metadataItemNative]
		item.Media = append(item.Media, *version)
	}
}
