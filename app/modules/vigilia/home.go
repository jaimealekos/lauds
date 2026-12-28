// Inicio de vídeo: estanterías de estrenos, reproducciones en curso y
// películas antiguas sin ver.
package vigilia

import (
	"context"
	"fmt"
	"math/rand/v2"
	"net/http"
	"sort"
	"strconv"
	"time"

	"lauds/common/model"
	"lauds/core/httpx"
)

const (
	homeListMax             = 60
	homePlexTimeout         = 2 * time.Second
	homeClosetAge           = 365 * 24 * time.Hour
	homeResumeMinPercent    = 5
	homeResumeMaxPercent    = 90
	homeOwnerUserID         = "plex:user:1"
	homeReleaseDateLayout   = "2006-01-02"
	homeReleaseDateLen      = 10
	homeResumeSourcePlex    = "plex"
	homeResumeSourceCatalog = "catalog"
	homeShuffleSalt         = 0x9e3779b97f4a7c15
)

// homeNow se puede sustituir en las pruebas para fijar el reloj.
var homeNow = time.Now

type homeResumeEntry struct {
	ID         string `json:"id"`
	PositionMs int64  `json:"position_ms"`
	DurationMs int64  `json:"duration_ms"`
}

type homeResponse struct {
	Premieres    []string          `json:"premieres"`
	Resume       []homeResumeEntry `json:"resume"`
	ResumeSource string            `json:"resume_source"`
	Closet       []string          `json:"closet"`
}

type homeData struct {
	movies      []*model.Item
	byNative    map[string]*model.Item
	ownerStates map[string]model.UserState
	sections    []string
}

type homeResumeCandidate struct {
	entry    homeResumeEntry
	viewedAt time.Time
}

func parseHomeSeed(r *http.Request) (int64, bool, error) {
	values, ok := r.URL.Query()["seed"]
	if !ok {
		return 0, false, nil
	}
	raw := values[0]
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, false, fmt.Errorf("parámetro seed no válido: %q", raw)
	}
	return n, true, nil
}

func homeDateSeed(now time.Time) int64 {
	return int64(now.Year()*10000 + int(now.Month())*100 + now.Day())
}

func newHomeData(snap *model.Snapshot) homeData {
	movieLibs := make(map[string]struct{})
	sections := make([]string, 0)
	for _, lib := range snap.Libraries {
		if lib.Kind != model.LibraryMovies {
			continue
		}
		movieLibs[lib.ID] = struct{}{}
		isPlex := lib.Source.Server == "" || lib.Source.Server == model.ServerPlex
		if isPlex && lib.Source.NativeID != "" {
			sections = append(sections, lib.Source.NativeID)
		}
	}
	data := homeData{
		movies:      make([]*model.Item, 0, len(snap.Items)),
		byNative:    make(map[string]*model.Item),
		ownerStates: make(map[string]model.UserState),
		sections:    sections,
	}
	for i := range snap.Items {
		item := &snap.Items[i]
		if item.Kind != model.KindMovie {
			continue
		}
		if _, ok := movieLibs[item.LibraryID]; !ok {
			continue
		}
		data.movies = append(data.movies, item)
		key := item.Source.NativeID
		if key == "" {
			key = nativeID(item.ID)
		}
		if _, exists := data.byNative[key]; !exists {
			data.byNative[key] = item
		}
	}
	for _, state := range snap.UserStates {
		if state.UserID != homeOwnerUserID {
			continue
		}
		data.ownerStates[state.ItemID] = state
	}
	return data
}

func parseHomeReleaseDate(value string) (time.Time, bool) {
	if len(value) != homeReleaseDateLen {
		return time.Time{}, false
	}
	date, err := time.Parse(homeReleaseDateLayout, value)
	if err != nil || date.Format(homeReleaseDateLayout) != value {
		return time.Time{}, false
	}
	return date, true
}

func homePremieres(movies []*model.Item, now time.Time) []string {
	type premiere struct {
		id   string
		date time.Time
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	items := make([]premiere, 0)
	for _, item := range movies {
		date, ok := parseHomeReleaseDate(item.ReleaseDate)
		if !ok || date.After(today) {
			continue
		}
		items = append(items, premiere{id: item.ID, date: date})
	}
	sort.Slice(items, func(i, j int) bool {
		if !items[i].date.Equal(items[j].date) {
			return items[i].date.After(items[j].date)
		}
		return items[i].id < items[j].id
	})
	if len(items) > homeListMax {
		items = items[:homeListMax]
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, item.id)
	}
	return out
}

func homeResumeInRange(positionMs, durationMs int64) bool {
	if durationMs <= 0 {
		return false
	}
	return positionMs*100 >= durationMs*homeResumeMinPercent &&
		positionMs*100 <= durationMs*homeResumeMaxPercent
}

func homeResumeResult(candidates []homeResumeCandidate) []homeResumeEntry {
	sort.Slice(candidates, func(i, j int) bool {
		if !candidates[i].viewedAt.Equal(candidates[j].viewedAt) {
			return candidates[i].viewedAt.After(candidates[j].viewedAt)
		}
		return candidates[i].entry.ID < candidates[j].entry.ID
	})
	if len(candidates) > homeListMax {
		candidates = candidates[:homeListMax]
	}
	out := make([]homeResumeEntry, 0, len(candidates))
	for _, candidate := range candidates {
		out = append(out, candidate.entry)
	}
	return out
}

func homeResumeFromCatalog(data homeData) []homeResumeEntry {
	candidates := make([]homeResumeCandidate, 0)
	for _, item := range data.movies {
		state, ok := data.ownerStates[item.ID]
		if !ok || state.PositionMs == nil {
			continue
		}
		duration := int64(0)
		if item.DurationMs != nil {
			duration = *item.DurationMs
		}
		if !homeResumeInRange(*state.PositionMs, duration) {
			continue
		}
		var viewedAt time.Time
		if state.LastPlayedAt != nil {
			viewedAt = *state.LastPlayedAt
		}
		candidates = append(candidates, homeResumeCandidate{
			entry: homeResumeEntry{
				ID:         item.ID,
				PositionMs: *state.PositionMs,
				DurationMs: duration,
			},
			viewedAt: viewedAt,
		})
	}
	return homeResumeResult(candidates)
}

func (m *Module) homeResumeFromPlex(ctx context.Context, data homeData) ([]homeResumeEntry, error) {
	ctx, cancel := context.WithTimeout(ctx, homePlexTimeout)
	defer cancel()
	candidates := make([]homeResumeCandidate, 0)
	for _, section := range data.sections {
		progress, err := m.plex.InProgress(ctx, section, homeListMax)
		if err != nil {
			return nil, err
		}
		for _, p := range progress {
			item, ok := data.byNative[p.RatingKey]
			if !ok {
				continue
			}
			if !homeResumeInRange(p.ViewOffsetMs, p.DurationMs) {
				continue
			}
			candidates = append(candidates, homeResumeCandidate{
				entry: homeResumeEntry{
					ID:         item.ID,
					PositionMs: p.ViewOffsetMs,
					DurationMs: p.DurationMs,
				},
				viewedAt: p.LastViewedAt,
			})
		}
	}
	return homeResumeResult(candidates), nil
}

func (m *Module) homeResume(ctx context.Context, data homeData) ([]homeResumeEntry, string) {
	if m.plex != nil {
		entries, err := m.homeResumeFromPlex(ctx, data)
		if err == nil {
			m.recordPlex(nil)
			return entries, homeResumeSourcePlex
		}
		// Si es el navegador quien se ha ido, Plex no tiene la culpa.
		if ctx.Err() == nil {
			m.recordPlex(err)
			m.logger.Printf("vigilia: Plex no da lo empezado, se usa el catálogo: %v", err)
		}
	}
	return homeResumeFromCatalog(data), homeResumeSourceCatalog
}

func homeCloset(data homeData, now time.Time, seed int64, premieres []string, resume []homeResumeEntry) []string {
	excluded := make(map[string]struct{}, len(premieres)+len(resume))
	for _, id := range premieres {
		excluded[id] = struct{}{}
	}
	for _, entry := range resume {
		excluded[entry.ID] = struct{}{}
	}
	candidates := make([]string, 0, len(data.movies))
	for _, item := range data.movies {
		if item.AddedAt == nil || now.Sub(*item.AddedAt) <= homeClosetAge {
			continue
		}
		if data.ownerStates[item.ID].PlayCount != 0 {
			continue
		}
		if _, skip := excluded[item.ID]; skip {
			continue
		}
		candidates = append(candidates, item.ID)
	}
	sort.Strings(candidates)
	rng := rand.New(rand.NewPCG(uint64(seed), homeShuffleSalt))
	rng.Shuffle(len(candidates), func(i, j int) {
		candidates[i], candidates[j] = candidates[j], candidates[i]
	})
	if len(candidates) > homeListMax {
		candidates = candidates[:homeListMax]
	}
	return candidates
}

func (m *Module) handleHome(w http.ResponseWriter, r *http.Request) {
	if !httpx.RequireMethod(w, r, http.MethodGet) {
		return
	}
	seed, given, err := parseHomeSeed(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if m.catalog == nil || !m.catalog.Loaded() {
		writeError(w, http.StatusServiceUnavailable, "el catálogo aún no está cargado")
		return
	}
	snap := m.catalog.Snapshot()
	if snap == nil {
		writeError(w, http.StatusServiceUnavailable, "el catálogo aún no está cargado")
		return
	}
	now := homeNow()
	if !given {
		seed = homeDateSeed(now)
	}
	data := newHomeData(snap)
	premieres := homePremieres(data.movies, now)
	resume, source := m.homeResume(r.Context(), data)
	closet := homeCloset(data, now, seed, premieres, resume)
	writeJSON(w, http.StatusOK, homeResponse{
		Premieres:    premieres,
		Resume:       resume,
		ResumeSource: source,
		Closet:       closet,
	})
}
