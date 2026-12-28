// Construcción de los paquetes JSON comprimidos y del manifiesto.
package sync

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"time"

	"lauds/common/model"
	"lauds/common/syncpack"
	"lauds/modules/biblioteca/health"
)

type catalogState struct {
	readAt       string
	libraries    []manifestLibrary
	health       *manifestHealth
	hashes       []string
	healthHashes []string
	healthFiles  string
	healthError  string
	chunks       map[string][]byte
	warnings     []string
}

type manifestLibrary struct {
	ID       string              `json:"id"`
	Name     string              `json:"name"`
	Kind     string              `json:"kind"`
	Counts   map[string]int64    `json:"counts"`
	Size     int64               `json:"size"`
	Top      []syncpack.ChunkRef `json:"top"`
	Children []syncpack.ChunkRef `json:"children"`
	Details  []syncpack.ChunkRef `json:"details"`
}

type manifestDoc struct {
	Version    string            `json:"version"`
	ReadAt     string            `json:"read_at"`
	Libraries  []manifestLibrary `json:"libraries"`
	Widths     []int             `json:"widths"`
	Health     *manifestHealth   `json:"health"`
	Extensions map[string]any    `json:"-"`
}

type manifestBase struct {
	Version   string            `json:"version"`
	ReadAt    string            `json:"read_at"`
	Libraries []manifestLibrary `json:"libraries"`
	Widths    []int             `json:"widths"`
	Health    *manifestHealth   `json:"health"`
}

// MarshalJSON escribe los campos base en su orden de siempre y después las
// extensiones por orden alfabético de su clave.
func (d manifestDoc) MarshalJSON() ([]byte, error) {
	raw, err := json.Marshal(manifestBase{
		Version:   d.Version,
		ReadAt:    d.ReadAt,
		Libraries: d.Libraries,
		Widths:    d.Widths,
		Health:    d.Health,
	})
	if err != nil {
		return nil, err
	}
	if len(d.Extensions) == 0 {
		return raw, nil
	}
	names := make([]string, 0, len(d.Extensions))
	for name := range d.Extensions {
		names = append(names, name)
	}
	sort.Strings(names)
	out := append([]byte(nil), raw[:len(raw)-1]...)
	for _, name := range names {
		key, err := json.Marshal(name)
		if err != nil {
			return nil, err
		}
		value, err := json.Marshal(d.Extensions[name])
		if err != nil {
			return nil, err
		}
		out = append(out, ',')
		out = append(out, key...)
		out = append(out, ':')
		out = append(out, value...)
	}
	out = append(out, '}')
	return out, nil
}

type manifestHealth struct {
	CheckedAt string              `json:"checked_at"`
	Files     string              `json:"files"`
	Error     string              `json:"error"`
	Counts    map[string]int      `json:"counts"`
	Chunks    []syncpack.ChunkRef `json:"chunks"`
}

type itemRecord struct {
	it   *model.Item
	root string
}

type rowWithID struct {
	id  string
	row []any
}

func buildCatalog(snap *model.Snapshot, img ImageInfo, h *health.Report, chunkRows int) (*catalogState, error) {
	unique := make([]*model.Item, 0, len(snap.Items))
	byID := make(map[string]*model.Item, len(snap.Items))
	var warnings []string
	for i := range snap.Items {
		it := &snap.Items[i]
		if _, exists := byID[it.ID]; exists {
			warnings = append(warnings, fmt.Sprintf("sync: id duplicado %q en la instantánea; se conserva el primero", it.ID))
			continue
		}
		byID[it.ID] = it
		unique = append(unique, it)
	}

	children := make(map[string][]string)
	for _, it := range unique {
		if it.ParentID != "" {
			children[it.ParentID] = append(children[it.ParentID], it.ID)
		}
	}
	leafMemo := make(map[string]int)

	itemsByLibrary := make(map[string][]*model.Item)
	for _, it := range unique {
		if it.LibraryID == "" || it.Kind == model.KindExtra {
			continue
		}
		itemsByLibrary[it.LibraryID] = append(itemsByLibrary[it.LibraryID], it)
	}

	chunks := make(map[string][]byte)
	var hashes []string
	libraries := make([]manifestLibrary, 0, len(snap.Libraries))
	for _, lib := range snap.Libraries {
		ml, err := buildLibrary(lib, itemsByLibrary[lib.ID], byID, children, leafMemo, img, chunkRows, chunks, &hashes)
		if err != nil {
			return nil, err
		}
		libraries = append(libraries, ml)
	}

	var healthDoc *manifestHealth
	var healthHashes []string
	var healthFiles, healthError string
	if h != nil {
		healthFiles = string(h.Files)
		healthError = h.Error
		refs, err := buildHealthFamily(h.Findings, chunkRows, chunks, &healthHashes)
		if err != nil {
			return nil, err
		}
		counts := make(map[string]int, len(h.Counts))
		for check, count := range h.Counts {
			counts[string(check)] = count
		}
		healthDoc = &manifestHealth{
			CheckedAt: h.CheckedAt.UTC().Format(time.RFC3339),
			Files:     string(h.Files),
			Error:     h.Error,
			Counts:    counts,
			Chunks:    refs,
		}
	}
	readAt := time.Now().UTC()
	if !snap.ReadAt.IsZero() {
		readAt = snap.ReadAt.UTC()
	}
	return &catalogState{
		readAt:       readAt.Format(time.RFC3339),
		libraries:    libraries,
		health:       healthDoc,
		hashes:       hashes,
		healthHashes: healthHashes,
		healthFiles:  healthFiles,
		healthError:  healthError,
		chunks:       chunks,
		warnings:     warnings,
	}, nil
}

func buildLibrary(
	lib model.Library,
	items []*model.Item,
	byID map[string]*model.Item,
	children map[string][]string,
	leafMemo map[string]int,
	img ImageInfo,
	chunkRows int,
	chunks map[string][]byte,
	hashes *[]string,
) (manifestLibrary, error) {
	ml := manifestLibrary{
		ID:       lib.ID,
		Name:     lib.Name,
		Counts:   map[string]int64{},
		Top:      []syncpack.ChunkRef{},
		Children: []syncpack.ChunkRef{},
		Details:  []syncpack.ChunkRef{},
	}
	var topItems []*model.Item
	topRecords := make([]itemRecord, 0, len(items))
	childRecords := make([]itemRecord, 0, len(items))
	detailRecords := make([]itemRecord, 0, len(items))
	for _, it := range items {
		ml.Counts[string(it.Kind)]++
		ml.Size += itemSize(it)
		root := rootID(it, byID)
		detailRecords = append(detailRecords, itemRecord{it: it, root: root})
		if root == it.ID {
			topItems = append(topItems, it)
			topRecords = append(topRecords, itemRecord{it: it, root: it.ID})
		} else {
			childRecords = append(childRecords, itemRecord{it: it, root: root})
		}
	}
	if lib.Kind != "" {
		ml.Kind = string(lib.Kind)
	} else {
		ml.Kind = mostFrequentKind(topItems)
	}

	var err error
	ml.Top, err = buildFamily(
		"top", lib.ID, topRecords, topColumns,
		func(it *model.Item) []any {
			return topRow(it, img, len(children[it.ID]), countLeaves(it.ID, children, byID, leafMemo, map[string]bool{}))
		},
		chunkRows, chunks, hashes,
	)
	if err != nil {
		return ml, err
	}
	ml.Children, err = buildFamily(
		"children", lib.ID, childRecords, topColumns,
		func(it *model.Item) []any {
			return topRow(it, img, len(children[it.ID]), countLeaves(it.ID, children, byID, leafMemo, map[string]bool{}))
		},
		chunkRows, chunks, hashes,
	)
	if err != nil {
		return ml, err
	}
	ml.Details, err = buildFamily(
		"details", lib.ID, detailRecords, detailColumns,
		detailsRow,
		chunkRows, chunks, hashes,
	)
	if err != nil {
		return ml, err
	}
	return ml, nil
}

func buildFamily(
	family string,
	libraryID string,
	records []itemRecord,
	cols []string,
	rowFor func(*model.Item) []any,
	chunkRows int,
	chunks map[string][]byte,
	hashes *[]string,
) ([]syncpack.ChunkRef, error) {
	if len(records) == 0 {
		return []syncpack.ChunkRef{}, nil
	}
	n := syncpack.BucketCount(len(records), chunkRows)
	buckets := make([][]rowWithID, n)
	for _, record := range records {
		bucket := int(syncpack.FNV32a(record.root) % uint32(n))
		buckets[bucket] = append(buckets[bucket], rowWithID{
			id:  record.it.ID,
			row: rowFor(record.it),
		})
	}
	refs := make([]syncpack.ChunkRef, 0, n)
	for k := 0; k < n; k++ {
		rows := buckets[k]
		sort.Slice(rows, func(i, j int) bool {
			return rows[i].id < rows[j].id
		})
		values := make([][]any, 0, len(rows))
		for _, row := range rows {
			values = append(values, row.row)
		}
		ref, err := syncpack.AddPackage(family, libraryID, k, cols, values, chunks, hashes)
		if err != nil {
			return nil, err
		}
		refs = append(refs, ref)
	}
	return refs, nil
}

func buildHealthFamily(
	findings []health.Finding,
	chunkRows int,
	chunks map[string][]byte,
	hashes *[]string,
) ([]syncpack.ChunkRef, error) {
	if len(findings) == 0 {
		return []syncpack.ChunkRef{}, nil
	}
	n := syncpack.BucketCount(len(findings), chunkRows)
	buckets := make([][][]any, n)
	for _, f := range findings {
		key := f.ItemID
		if key == "" && len(f.Paths) > 0 {
			key = f.Paths[0]
		}
		bucket := int(syncpack.FNV32a(key) % uint32(n))
		buckets[bucket] = append(buckets[bucket], healthRow(f))
	}
	refs := make([]syncpack.ChunkRef, 0, n)
	for k := 0; k < n; k++ {
		rows := buckets[k]
		if rows == nil {
			rows = [][]any{}
		}
		ref, err := syncpack.AddPackage("health", "", k, healthColumns, rows, chunks, hashes)
		if err != nil {
			return nil, err
		}
		refs = append(refs, ref)
	}
	return refs, nil
}

func mergeChunks(first, second map[string][]byte) map[string][]byte {
	out := make(map[string][]byte, len(first)+len(second))
	for hash, data := range first {
		out[hash] = data
	}
	for hash, data := range second {
		out[hash] = data
	}
	return out
}

func composeManifest(
	version, readAt string,
	libraries []manifestLibrary,
	widths []int,
	health *manifestHealth,
	extensions map[string]any,
) ([]byte, error) {
	doc := manifestDoc{
		Version:    version,
		ReadAt:     readAt,
		Libraries:  libraries,
		Widths:     widths,
		Health:     health,
		Extensions: extensions,
	}
	manifest, err := json.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("sync: empaquetando manifiesto: %w", err)
	}
	return manifest, nil
}

func rootID(it *model.Item, byID map[string]*model.Item) string {
	current := it
	visited := map[string]bool{current.ID: true}
	for current.ParentID != "" {
		parent := byID[current.ParentID]
		if parent == nil || visited[parent.ID] {
			break
		}
		visited[parent.ID] = true
		current = parent
	}
	return current.ID
}

func countLeaves(
	id string,
	children map[string][]string,
	byID map[string]*model.Item,
	memo map[string]int,
	stack map[string]bool,
) int {
	if value, ok := memo[id]; ok {
		return value
	}
	if stack[id] {
		return 0
	}
	stack[id] = true
	total := 0
	for _, childID := range children[id] {
		child := byID[childID]
		if child != nil && isLeafKind(child.Kind) {
			total++
			continue
		}
		total += countLeaves(childID, children, byID, memo, stack)
	}
	delete(stack, id)
	memo[id] = total
	return total
}

func isLeafKind(kind model.ItemKind) bool {
	switch kind {
	case model.KindEpisode, model.KindTrack, model.KindMovie, model.KindVideo:
		return true
	default:
		return false
	}
}

func mostFrequentKind(items []*model.Item) string {
	counts := map[string]int{}
	for _, it := range items {
		counts[string(it.Kind)]++
	}
	best := ""
	bestCount := 0
	for kind, count := range counts {
		if count > bestCount || (count == bestCount && kind < best) {
			best = kind
			bestCount = count
		}
	}
	return best
}

func computeVersion(libraries []manifestLibrary, hashes, healthHashes []string, files, errMsg string, extensionHashes []string, widths []int) string {
	h := sha256.New()
	for _, hash := range hashes {
		h.Write([]byte(hash))
	}
	for _, lib := range libraries {
		h.Write([]byte(lib.ID))
		h.Write([]byte{'\t'})
		h.Write([]byte(lib.Name))
		h.Write([]byte{'\t'})
		h.Write([]byte(lib.Kind))
		h.Write([]byte{'\n'})
	}
	for _, hash := range healthHashes {
		h.Write([]byte(hash))
	}
	h.Write([]byte(files))
	h.Write([]byte{0})
	h.Write([]byte(errMsg))
	h.Write([]byte{0})
	for _, hash := range extensionHashes {
		h.Write([]byte(hash))
	}
	for _, width := range widths {
		h.Write([]byte(strconv.Itoa(width)))
		h.Write([]byte{','})
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}
