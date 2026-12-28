// Rutas HTTP de estadísticas de vídeo y caché del Dataset.
package vigilia

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"lauds/common/model"
	"lauds/core/host"
	"lauds/core/httpx"
	"lauds/modules/vigilia/stats"
)

var statsNow = time.Now

type statsCacheEntry struct {
	snap *model.Snapshot
	data *stats.Dataset
}

func (m *Module) statsDataset() (*stats.Dataset, bool) {
	if m.catalog == nil || !m.catalog.Loaded() {
		return nil, false
	}
	snap := m.catalog.Snapshot()
	if snap == nil {
		return nil, false
	}
	m.statsMu.Lock()
	defer m.statsMu.Unlock()
	if m.statsCache.snap == snap && m.statsCache.data != nil {
		return m.statsCache.data, true
	}
	data := stats.New(snap, time.Local)
	m.statsCache = statsCacheEntry{snap: snap, data: data}
	return data, true
}

func validStatsPeriod(period string) bool {
	switch period {
	case "", "7d", "30d", "90d", "365d", "all":
		return true
	default:
		return false
	}
}

func parseStatsFilter(r *http.Request) stats.Filter {
	q := r.URL.Query()
	return stats.Filter{
		Period:    q.Get("period"),
		LibraryID: q.Get("library"),
		AccountID: q.Get("account"),
	}
}

func writeStatsError(w http.ResponseWriter, err error) {
	if errors.Is(err, stats.ErrBadFilter) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeError(w, http.StatusInternalServerError, err.Error())
}

func (m *Module) statsHandler(fn func(w http.ResponseWriter, r *http.Request, d *stats.Dataset, f stats.Filter, now time.Time)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !httpx.RequireMethod(w, r, http.MethodGet) {
			return
		}
		d, ok := m.statsDataset()
		if !ok {
			writeError(w, http.StatusServiceUnavailable, "el catálogo aún no está cargado")
			return
		}
		f := parseStatsFilter(r)
		if !validStatsPeriod(f.Period) {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("periodo no válido: %q", f.Period))
			return
		}
		fn(w, r, d, f, statsNow())
	}
}

type statsRouteFunc func(w http.ResponseWriter, r *http.Request, d *stats.Dataset, f stats.Filter, now time.Time)

func (m *Module) mountStatsRoutes(r *host.Router) {
	m.mountStatsOverviewRoutes(r)
	m.mountStatsHabitRoutes(r)
	m.mountStatsDiscoveryRoutes(r)
}

func (m *Module) addStatsRoute(r *host.Router, suffix string, fn statsRouteFunc) {
	r.Handle("/stats/"+suffix, httpx.GzipJSON(m.statsHandler(fn)))
}

func (m *Module) mountStatsOverviewRoutes(r *host.Router) {
	m.addStatsRoute(r, "status", func(w http.ResponseWriter, _ *http.Request, d *stats.Dataset, _ stats.Filter, _ time.Time) {
		writeJSON(w, http.StatusOK, d.Status())
	})
	m.addStatsRoute(r, "summary", func(w http.ResponseWriter, _ *http.Request, d *stats.Dataset, f stats.Filter, now time.Time) {
		resp, err := d.Summary(f, now)
		if err != nil {
			writeStatsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, resp)
	})
	m.addStatsRoute(r, "detail", func(w http.ResponseWriter, r *http.Request, d *stats.Dataset, f stats.Filter, now time.Time) {
		back, err := queryInt(r, "back", 0)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		resp, err := d.Detail(f, r.URL.Query().Get("mode"), back, now)
		if err != nil {
			writeStatsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, resp)
	})
	m.addStatsRoute(r, "plays", func(w http.ResponseWriter, r *http.Request, d *stats.Dataset, f stats.Filter, now time.Time) {
		m.statsPlaysHandler(w, r, d, f, now)
	})
	m.addStatsRoute(r, "tops", func(w http.ResponseWriter, r *http.Request, d *stats.Dataset, f stats.Filter, now time.Time) {
		limit, err := queryInt(r, "limit", 25)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		resp, err := d.Tops(f, r.URL.Query().Get("dim"), limit, now)
		if err != nil {
			writeStatsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, resp)
	})
}

func (m *Module) statsPlaysHandler(w http.ResponseWriter, r *http.Request, d *stats.Dataset, f stats.Filter, now time.Time) {
	back, err := queryInt(r, "back", 0)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	limit, err := queryInt(r, "limit", 200)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	offset, err := queryInt(r, "offset", 0)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	resp, err := d.Plays(f, r.URL.Query().Get("mode"), back, limit, offset, now)
	if err != nil {
		writeStatsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (m *Module) mountStatsHabitRoutes(r *host.Router) {
	m.addStatsRoute(r, "rhythms", func(w http.ResponseWriter, _ *http.Request, d *stats.Dataset, f stats.Filter, now time.Time) {
		resp, err := d.Rhythms(f, now)
		if err != nil {
			writeStatsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, resp)
	})
	m.addStatsRoute(r, "sessions", func(w http.ResponseWriter, _ *http.Request, d *stats.Dataset, f stats.Filter, now time.Time) {
		resp, err := d.Sessions(f, now)
		if err != nil {
			writeStatsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, resp)
	})
	m.addStatsRoute(r, "library", func(w http.ResponseWriter, _ *http.Request, d *stats.Dataset, f stats.Filter, now time.Time) {
		resp, err := d.Library(f, now)
		if err != nil {
			writeStatsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, resp)
	})
	m.addStatsRoute(r, "ideas", func(w http.ResponseWriter, _ *http.Request, d *stats.Dataset, f stats.Filter, now time.Time) {
		resp, err := d.Ideas(f, now)
		if err != nil {
			writeStatsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, resp)
	})
}

func (m *Module) mountStatsDiscoveryRoutes(r *host.Router) {
	m.addStatsRoute(r, "findings", func(w http.ResponseWriter, _ *http.Request, d *stats.Dataset, f stats.Filter, now time.Time) {
		resp, err := d.Findings(f, now)
		if err != nil {
			writeStatsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, resp)
	})
	m.addStatsRoute(r, "year", func(w http.ResponseWriter, r *http.Request, d *stats.Dataset, f stats.Filter, now time.Time) {
		year, err := queryInt(r, "year", now.In(time.Local).Year())
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		resp, err := d.Year(f, year, now)
		if err != nil {
			writeStatsError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, resp)
	})
	m.addStatsRoute(r, "person", func(w http.ResponseWriter, r *http.Request, d *stats.Dataset, f stats.Filter, now time.Time) {
		name := r.URL.Query().Get("name")
		resp, found, err := d.Person(f, name, now)
		if err != nil {
			writeStatsError(w, err)
			return
		}
		if !found {
			writeError(w, http.StatusNotFound, "persona no encontrada")
			return
		}
		writeJSON(w, http.StatusOK, resp)
	})
}
