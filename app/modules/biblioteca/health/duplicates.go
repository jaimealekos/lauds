package health

import (
	"fmt"
	"sort"
	"strings"

	"lauds/common/model"
)

func checkDuplicates(snap *model.Snapshot, libs map[string]model.Library, byID map[string]*model.Item, cfg config) []Finding {
	findings, covered := groupByExternalID(snap, libs, byID, cfg)
	findings = append(findings, versionGroups(snap, libs, cfg, covered)...)
	return findings
}

type externalIDGroup struct {
	key   string
	value string
	items []*model.Item
}

func groupByExternalID(snap *model.Snapshot, libs map[string]model.Library, byID map[string]*model.Item, cfg config) ([]Finding, map[string]bool) {
	var groups []*externalIDGroup
	byKey := map[string]*externalIDGroup{}

	for i := range snap.Items {
		item := &snap.Items[i]
		if !isMovieForChecks(item, libs) {
			continue
		}
		imdb := strings.TrimSpace(item.ExternalIDs["imdb"])
		tmdb := strings.TrimSpace(item.ExternalIDs["tmdb"])
		kind, value := "", ""
		if imdb != "" {
			kind, value = "imdb", imdb
		} else if tmdb != "" {
			kind, value = "tmdb", tmdb
		}
		if kind == "" {
			continue
		}
		key := kind + ":" + value
		g := byKey[key]
		if g == nil {
			g = &externalIDGroup{key: key, value: value}
			byKey[key] = g
			groups = append(groups, g)
		}
		g.items = append(g.items, item)
	}

	var findings []Finding
	covered := make(map[string]bool)
	for _, g := range groups {
		if len(g.items) < 2 {
			continue
		}
		versions := make([]Version, 0)
		for _, item := range g.items {
			covered[item.ID] = true
			for _, media := range item.Media {
				versions = append(versions, makeVersion(item, media, cfg))
			}
		}
		sortVersions(versions)
		itemID, libraryID, keep := "", "", ""
		paths := versionPathsAll(versions)
		if len(versions) > 0 {
			itemID = versions[0].ItemID
			keep = versions[0].MediaID
			if item, ok := byID[itemID]; ok {
				libraryID = item.LibraryID
			}
		} else {
			itemID = g.items[0].ID
			libraryID = g.items[0].LibraryID
		}
		group := &Group{
			ID:       g.key,
			Versions: versions,
			Keep:     keep,
		}
		findings = append(findings, Finding{
			Check:     CheckDuplicate,
			Reason:    "mismo_id",
			ItemID:    itemID,
			LibraryID: libraryID,
			Detail:    fmt.Sprintf("El mismo id %s está en %d películas", g.value, len(g.items)),
			Paths:     paths,
			Group:     group,
		})
	}
	return findings, covered
}

func versionGroups(snap *model.Snapshot, libs map[string]model.Library, cfg config, covered map[string]bool) []Finding {
	var findings []Finding
	for i := range snap.Items {
		item := &snap.Items[i]
		if !isMovieForChecks(item, libs) || covered[item.ID] || len(item.Media) < 2 {
			continue
		}
		versions := make([]Version, 0, len(item.Media))
		for _, media := range item.Media {
			versions = append(versions, makeVersion(item, media, cfg))
		}
		sortVersions(versions)
		keep := ""
		if len(versions) > 0 {
			keep = versions[0].MediaID
		}
		group := &Group{
			ID:       "versiones:" + item.ID,
			Versions: versions,
			Keep:     keep,
		}
		findings = append(findings, Finding{
			Check:     CheckDuplicate,
			Reason:    "versiones",
			ItemID:    item.ID,
			LibraryID: item.LibraryID,
			Detail:    fmt.Sprintf("La película tiene %d versiones", len(versions)),
			Paths:     versionPathsAll(versions),
			Group:     group,
		})
	}
	return findings
}

func isMovieForChecks(item *model.Item, libs map[string]model.Library) bool {
	lib, ok := libs[item.LibraryID]
	return ok && item.Kind == model.KindMovie && lib.Kind == model.LibraryMovies
}

func makeVersion(item *model.Item, media model.MediaVersion, cfg config) Version {
	v := Version{
		ItemID:    item.ID,
		MediaID:   media.ID,
		Width:     int64PtrValue(media.Width),
		Height:    int64PtrValue(media.Height),
		Codec:     media.VideoCodec,
		Bitrate:   int64PtrValue(media.Bitrate),
		SizeBytes: int64PtrValue(media.SizeBytes),
	}
	for _, part := range media.Parts {
		v.Paths = append(v.Paths, part.Path)
		for _, stream := range part.Streams {
			switch stream.Kind {
			case model.StreamAudio:
				v.Audio = append(v.Audio, stream.Language)
				if isSpanish(stream.Language, cfg) {
					v.Spanish = true
				}
			case model.StreamSubtitle:
				v.Subs = append(v.Subs, stream.Language)
				if isSpanish(stream.Language, cfg) {
					v.Spanish = true
				}
			}
		}
	}
	return v
}

func sortVersions(versions []Version) {
	sort.SliceStable(versions, func(i, j int) bool {
		return versionBetter(versions[i], versions[j])
	})
}

func versionBetter(a, b Version) bool {
	if a.Spanish != b.Spanish {
		return a.Spanish
	}
	if a.Height != b.Height {
		return a.Height > b.Height
	}
	ea, eb := efficientCodec(a.Codec), efficientCodec(b.Codec)
	if ea != eb {
		return ea
	}
	if a.Bitrate != b.Bitrate {
		return a.Bitrate > b.Bitrate
	}
	if a.SizeBytes != b.SizeBytes {
		return a.SizeBytes > b.SizeBytes
	}
	return a.MediaID < b.MediaID
}

func efficientCodec(codec string) bool {
	switch strings.ToLower(strings.TrimSpace(codec)) {
	case "hevc", "h265", "av1", "vp9":
		return true
	}
	return false
}

func versionPathsAll(versions []Version) []string {
	var paths []string
	for _, v := range versions {
		paths = append(paths, v.Paths...)
	}
	return paths
}

func int64PtrValue(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}
