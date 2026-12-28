package health

import (
	"context"
	"errors"
	"fmt"
	iofs "io/fs"
	"os"
	"path/filepath"
	"strings"

	"lauds/common/model"
)

// OSFS implementa FS sobre el sistema de ficheros real.
type OSFS struct{}

func (OSFS) Stat(path string) (int64, bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, false, err
	}
	return info.Size(), info.IsDir(), nil
}

func (OSFS) Walk(root string, fn func(path string, size int64) error) error {
	var errs []error
	err := filepath.WalkDir(root, func(path string, d iofs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() && path != root {
				errs = append(errs, err)
				return iofs.SkipDir
			}
			return err
		}
		if d.IsDir() {
			if path != root && isIgnoredName(d.Name()) {
				return iofs.SkipDir
			}
			return nil
		}
		if d.Type()&iofs.ModeSymlink != 0 {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		return fn(path, info.Size())
	})
	if err != nil {
		return err
	}
	return errors.Join(errs...)
}

// AnalyzeFiles añade al informe base las comprobaciones que necesitan disco:
// perdido, huerfano y roto por tamaño. No modifica base.
func AnalyzeFiles(ctx context.Context, snap *model.Snapshot, base *Report, fsys FS, opts Options) (*Report, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cfg := resolveOptions(opts)
	rep := emptyReport()
	if base != nil {
		rep.Findings = cloneFindings(base.Findings)
	}
	errs := &diskErrors{}
	if snap != nil {
		view := filterDeletedVersions(snap, cfg)
		libs := librariesByID(view)
		knownPaths := snapshotPaths(snap)
		diskFindings, err := checkDiskParts(ctx, view, libs, fsys, cfg, errs)
		if err != nil {
			return nil, err
		}
		rep.Findings = append(rep.Findings, diskFindings...)
		orphanFindings, err := findOrphans(ctx, view, fsys, cfg, knownPaths, errs)
		if err != nil {
			return nil, err
		}
		rep.Findings = append(rep.Findings, orphanFindings...)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	finishDiskReport(rep, errs)
	return rep, nil
}

func checkDiskParts(ctx context.Context, snap *model.Snapshot, libs map[string]model.Library, fsys FS, cfg config, errs *diskErrors) ([]Finding, error) {
	var findings []Finding
	for i := range snap.Items {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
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
			mediaFindings, err := checkDiskMedia(ctx, item, media, fsys, cfg, errs)
			if err != nil {
				return nil, err
			}
			findings = append(findings, mediaFindings...)
		}
	}
	return findings, nil
}

func checkDiskMedia(ctx context.Context, item *model.Item, media model.MediaVersion, fsys FS, cfg config, errs *diskErrors) ([]Finding, error) {
	var missingPaths, emptyPaths, cutPaths []string
	for _, part := range media.Parts {
		if part.Path == "" || cfg.deleted[part.Path] {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		size, isDir, err := fsys.Stat(part.Path)
		if err != nil {
			if errors.Is(err, iofs.ErrNotExist) {
				missingPaths = append(missingPaths, part.Path)
				continue
			}
			errs.addStat(part.Path, err)
			continue
		}
		if isDir {
			continue
		}
		if size == 0 {
			emptyPaths = append(emptyPaths, part.Path)
		}
		if part.SizeBytes != nil && *part.SizeBytes != 0 && size*2 < *part.SizeBytes {
			cutPaths = append(cutPaths, part.Path)
		}
	}
	var findings []Finding
	if len(missingPaths) > 0 {
		findings = append(findings, Finding{
			Check:     CheckMissing,
			Reason:    "no_existe",
			ItemID:    item.ID,
			LibraryID: item.LibraryID,
			Detail:    "El fichero no está en el disco",
			Paths:     missingPaths,
		})
	}
	if len(emptyPaths) > 0 {
		findings = append(findings, Finding{
			Check:     CheckBroken,
			Reason:    "vacio",
			ItemID:    item.ID,
			LibraryID: item.LibraryID,
			Detail:    "El fichero está vacío",
			Paths:     emptyPaths,
		})
	}
	if len(cutPaths) > 0 {
		findings = append(findings, Finding{
			Check:     CheckBroken,
			Reason:    "tamano",
			ItemID:    item.ID,
			LibraryID: item.LibraryID,
			Detail:    "El fichero ocupa menos de la mitad de lo esperado",
			Paths:     cutPaths,
		})
	}
	return findings, nil
}

func findOrphans(ctx context.Context, snap *model.Snapshot, fsys FS, cfg config, knownPaths map[string]bool, errs *diskErrors) ([]Finding, error) {
	var findings []Finding
	orphanSeen := map[string]bool{}
	for _, lib := range snap.Libraries {
		if libraryScope(lib) == 0 {
			continue
		}
		for _, root := range lib.Paths {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			err := fsys.Walk(root, func(path string, size int64) error {
				if err := ctx.Err(); err != nil {
					return err
				}
				if isIgnoredOrphanPath(path) {
					return nil
				}
				if !cfg.videoExts[strings.ToLower(filepath.Ext(path))] {
					return nil
				}
				if knownPaths[path] || orphanSeen[path] {
					return nil
				}
				orphanSeen[path] = true
				findings = append(findings, Finding{
					Check:     CheckOrphan,
					Reason:    "sin_ficha",
					ItemID:    "",
					LibraryID: lib.ID,
					Detail:    "El fichero no corresponde a ninguna ficha",
					Paths:     []string{path},
				})
				return nil
			})
			if err != nil {
				if ctxErr := ctx.Err(); ctxErr != nil {
					return nil, ctxErr
				}
				errs.addWalk(root, err)
			}
		}
	}
	return findings, nil
}

func snapshotPaths(snap *model.Snapshot) map[string]bool {
	known := map[string]bool{}
	for i := range snap.Items {
		for _, media := range snap.Items[i].Media {
			for _, part := range media.Parts {
				if part.Path != "" {
					known[part.Path] = true
				}
			}
		}
	}
	return known
}

type diskErrors struct {
	walkLines    []string
	statTotal    int
	statPaths    []string
	statFirstErr error
}

func (e *diskErrors) addWalk(root string, err error) {
	e.walkLines = append(e.walkLines, fmt.Sprintf("No se pudo recorrer %s: %v", root, err))
}

func (e *diskErrors) addStat(path string, err error) {
	e.statTotal++
	if len(e.statPaths) < 3 {
		e.statPaths = append(e.statPaths, path)
	}
	if e.statFirstErr == nil {
		e.statFirstErr = err
	}
}

func (e *diskErrors) message() string {
	parts := append([]string(nil), e.walkLines...)
	if e.statTotal > 0 {
		parts = append(parts, statErrorMessage(e.statTotal, e.statPaths, e.statFirstErr))
	}
	return strings.Join(parts, "; ")
}

func finishDiskReport(rep *Report, errs *diskErrors) {
	if msg := errs.message(); msg != "" {
		rep.Files = FilesError
		rep.Error = msg
	} else {
		rep.Files = FilesOK
		rep.Error = ""
	}
	finishReport(rep, rep.Findings)
}

func statErrorMessage(total int, paths []string, firstErr error) string {
	list := strings.Join(paths, ", ")
	extra := ""
	if total > len(paths) {
		extra = fmt.Sprintf(" y %d más", total-len(paths))
	}
	prefix := fmt.Sprintf("No se pudieron comprobar %d rutas", total)
	if total == 1 {
		prefix = "No se pudo comprobar 1 ruta"
	}
	if firstErr != nil {
		return fmt.Sprintf("%s: %s%s: %v", prefix, list, extra, firstErr)
	}
	return fmt.Sprintf("%s: %s%s", prefix, list, extra)
}

func isIgnoredOrphanPath(path string) bool {
	slashed := filepath.ToSlash(path)
	for _, component := range strings.Split(slashed, "/") {
		if component == "" {
			continue
		}
		if isIgnoredName(component) {
			return true
		}
	}
	return false
}

func isIgnoredName(name string) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	switch name {
	case "@eaDir", "#recycle", "#snapshot", "Plex Versions":
		return true
	}
	return false
}

func cloneFindings(src []Finding) []Finding {
	if src == nil {
		return nil
	}
	out := make([]Finding, len(src))
	for i, f := range src {
		out[i] = f
		out[i].Paths = cloneStrings(f.Paths)
		if f.Group != nil {
			g := *f.Group
			g.Versions = make([]Version, len(f.Group.Versions))
			for j, v := range f.Group.Versions {
				g.Versions[j] = v
				g.Versions[j].Audio = cloneStrings(v.Audio)
				g.Versions[j].Subs = cloneStrings(v.Subs)
				g.Versions[j].Paths = cloneStrings(v.Paths)
			}
			out[i].Group = &g
		}
	}
	return out
}

func cloneStrings(src []string) []string {
	if src == nil {
		return nil
	}
	out := make([]string, len(src))
	copy(out, src)
	return out
}
