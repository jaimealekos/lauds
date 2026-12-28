// Base de cine: ciclo de actualización y exportación, estado y rutas HTTP.
package vigilia

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"lauds/common/model"
	"lauds/core/httpx"
	"lauds/modules/vigilia/cine"
	"lauds/modules/vigilia/cinesync"
)

const (
	cineQueryTimeout = 20 * time.Second
	cineHourInterval = time.Hour
)

// errCineDisabled se responde en todas las rutas /api/vigilia/cine/* cuando no hay base.
var errCineDisabled = "la base de cine está desactivada"

// cineStatusResponse es el cuerpo de GET /api/vigilia/cine/status.
type cineStatusResponse struct {
	State         string     `json:"state"`
	Error         string     `json:"error"`
	Info          *cine.Info `json:"info"`
	LastAttempt   *time.Time `json:"last_attempt"`
	LibraryTitles int        `json:"library_titles"`
	Missing       int        `json:"missing"`
}

type cineRefreshResponse struct {
	State string `json:"state"`
}

type cineSearchResponse struct {
	People []cine.PersonBrief `json:"people"`
}

// cineManager atiende las peticiones del ciclo de cine en segundo plano.
func (m *Module) cineManager() {
	defer m.bgWG.Done()
	ticker := time.NewTicker(cineHourInterval)
	defer ticker.Stop()
	for {
		select {
		case <-m.rootCtx.Done():
			return
		case <-m.cineWake:
			for {
				m.cineMu.Lock()
				if !m.cinePending {
					m.cineMu.Unlock()
					break
				}
				ids := append([]string(nil), m.cinePendingIDs...)
				tmdbIDs := append([]string(nil), m.cinePendingTMDbIDs...)
				force := m.cinePendingForce
				m.cinePending = false
				m.cinePendingForce = false
				m.cinePendingIDs = nil
				m.cinePendingTMDbIDs = nil
				m.cineMu.Unlock()
				m.runCineCycle(m.rootCtx, ids, tmdbIDs, force)
				if m.rootCtx.Err() != nil {
					return
				}
			}
		case <-ticker.C:
			m.requestCineCycle(false)
		}
	}
}

// setCineIDs guarda los ids de IMDb de la última snapshot leída de Plex y los
// de las películas con id de TMDb para comprobar su reparto.
func (m *Module) setCineIDs(ids, tmdbIDs []string) {
	m.cineMu.Lock()
	m.cineLatestIDs = append([]string(nil), ids...)
	m.cineLatestTMDbIDs = append([]string(nil), tmdbIDs...)
	m.cineMu.Unlock()
}

// requestCineCycle encola un ciclo de cine; si ya hay uno en marcha, queda
// pendiente y se ejecuta al acabar el actual. Los pedidos se funden en uno.
func (m *Module) requestCineCycle(force bool) {
	if m.cine == nil {
		return
	}
	m.cineMu.Lock()
	if m.rootCtx.Err() != nil {
		m.cineMu.Unlock()
		return
	}
	m.cinePending = true
	m.cinePendingIDs = append([]string(nil), m.cineLatestIDs...)
	m.cinePendingTMDbIDs = append([]string(nil), m.cineLatestTMDbIDs...)
	if force {
		m.cinePendingForce = true
	}
	m.cineMu.Unlock()
	select {
	case m.cineWake <- struct{}{}:
	default:
	}
}

// cineKinds son las clases de elemento cuyo id de IMDb puede estar en la base
// de cine. Los episodios no: la base no guarda episodios (tvEpisode), y
// contarlos haría que siempre faltaran ids y se reconstruyera cada día.
var cineKinds = map[model.ItemKind]bool{
	model.KindMovie: true,
	model.KindShow:  true,
	model.KindVideo: true,
}

// cineIDsOf extrae los ids de IMDb distintos de películas, series y vídeos de
// la snapshot, ordenados.
func cineIDsOf(snap *model.Snapshot) []string {
	if snap == nil {
		return nil
	}
	seen := make(map[string]struct{})
	for _, item := range snap.Items {
		if !cineKinds[item.Kind] {
			continue
		}
		id := strings.TrimSpace(item.ExternalIDs["imdb"])
		if id != "" {
			seen[id] = struct{}{}
		}
	}
	ids := make([]string, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// cineTMDbIDsOf extrae los ids de IMDb distintos de las películas de la
// biblioteca que tienen id de TMDb, ordenados.
func cineTMDbIDsOf(snap *model.Snapshot) []string {
	if snap == nil {
		return nil
	}
	seen := make(map[string]struct{})
	for _, item := range snap.Items {
		if item.Kind != model.KindMovie || item.LibraryID == "" {
			continue
		}
		tmdbRaw := strings.TrimSpace(item.ExternalIDs["tmdb"])
		tmdbID, err := strconv.Atoi(tmdbRaw)
		if err != nil || tmdbID <= 0 {
			continue
		}
		id := strings.TrimSpace(item.ExternalIDs["imdb"])
		if id != "" {
			seen[id] = struct{}{}
		}
	}
	ids := make([]string, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// requestCineAfterRefresh guarda los ids de la snapshot y lanza el ciclo.
func (m *Module) requestCineAfterRefresh(snap *model.Snapshot) {
	if m.cine == nil {
		return
	}
	m.setCineIDs(cineIDsOf(snap), cineTMDbIDsOf(snap))
	m.requestCineCycle(false)
}

// cineBaseCheck es el resultado de consultar Info y Missing de la base.
type cineBaseCheck struct {
	info           cine.Info
	infoErr        error
	missing        []string
	missingErr     error
	tmdbMissing    []string
	tmdbMissingErr error
}

// checkCineBase consulta Info y, si hay base, los ids que faltan de IMDb y de
// TMDb. Devuelve ok=false si el contexto se canceló durante las consultas.
func (m *Module) checkCineBase(ctx context.Context, ids, tmdbIDs []string) (cineBaseCheck, bool) {
	var check cineBaseCheck
	check.info, check.infoErr = m.cine.Info(ctx)
	if ctx.Err() != nil {
		return check, false
	}
	if check.infoErr != nil {
		if errors.Is(check.infoErr, cine.ErrNoDB) {
			check.missing = append([]string(nil), ids...)
		}
		return check, true
	}
	found, err := m.cine.Missing(ctx, ids)
	if ctx.Err() != nil {
		return check, false
	}
	if err != nil {
		check.missingErr = err
		if errors.Is(err, cine.ErrNoDB) {
			check.missing = append([]string(nil), ids...)
			return check, true
		}
	}
	check.missing = found
	if check.info.Schema != cine.SchemaVersion {
		// La base vieja no tiene tmdb_titles; runCineCycle ya la reconstruye.
		return check, true
	}
	tmdbFound, tmdbErr := m.cine.MissingTMDb(ctx, tmdbIDs)
	if ctx.Err() != nil {
		return check, false
	}
	check.tmdbMissing = tmdbFound
	check.tmdbMissingErr = tmdbErr
	return check, true
}

// exportIfChanged exporta y publica la biblioteca de cine si los ids o la base
// cambiaron desde la última exportación. Devuelve si se llegó a exportar.
func (m *Module) exportIfChanged(ctx context.Context, info cine.Info, ids []string) (bool, error) {
	m.cineMu.Lock()
	changed := !m.cineExported ||
		!equalStringSlices(ids, m.cineExportedIDs) ||
		!m.cineExportedBuiltAt.Equal(info.BuiltAt)
	m.cineMu.Unlock()
	if !changed {
		return false, nil
	}
	m.cineMu.Lock()
	m.cineState = "exporting"
	m.cineMu.Unlock()
	lib, err := m.exportCine(ctx, ids)
	if err != nil {
		return true, err
	}
	m.publishCine(lib, &info)
	m.cineMu.Lock()
	m.cineExported = true
	m.cineExportedIDs = append([]string(nil), ids...)
	m.cineExportedBuiltAt = info.BuiltAt
	m.cineMu.Unlock()
	return true, nil
}

func (m *Module) publishCine(lib *cine.Library, info *cine.Info) {
	m.applyMu.Lock()
	defer m.applyMu.Unlock()
	if m.sync == nil {
		return
	}
	ext, err := cinesync.Build(lib, info, m.sync.ChunkRows())
	if err != nil {
		m.logger.Printf("api: no se pudo construir la base de cine: %v", err)
		return
	}
	m.sync.SetExtension(cinesync.ExtensionName, ext)
}

// hasNewMissing dice si alguno de los ids que faltan en la base no seguía
// faltando tras la última actualización buena. Los que IMDb no tiene (ids
// borrados o fusionados) faltan siempre: si contaran, se reconstruiría la base
// cada día para nada.
func (m *Module) hasNewMissing(missing []string) bool {
	m.cineMu.Lock()
	defer m.cineMu.Unlock()
	for _, id := range missing {
		if _, known := m.cineKnownMissing[id]; !known {
			return true
		}
	}
	return false
}

// hasNewTMDbMissing es hasNewMissing para las películas sin reparto de TMDb:
// las que TMDb no tiene siguen faltando tras actualizar y no deben disparar
// otra actualización en cada lectura de Plex.
func (m *Module) hasNewTMDbMissing(missing []string) bool {
	m.cineMu.Lock()
	defer m.cineMu.Unlock()
	for _, id := range missing {
		if _, known := m.cineKnownTMDbMissing[id]; !known {
			return true
		}
	}
	return false
}

// rememberTMDbMissing anota las películas que siguen sin reparto de TMDb tras
// una actualización buena.
func (m *Module) rememberTMDbMissing(missing []string) {
	known := make(map[string]struct{}, len(missing))
	for _, id := range missing {
		known[id] = struct{}{}
	}
	m.cineMu.Lock()
	m.cineKnownTMDbMissing = known
	m.cineMu.Unlock()
}

// rememberMissing anota los ids que siguen faltando tras una actualización buena.
func (m *Module) rememberMissing(missing []string) {
	known := make(map[string]struct{}, len(missing))
	for _, id := range missing {
		known[id] = struct{}{}
	}
	m.cineMu.Lock()
	m.cineKnownMissing = known
	m.cineMu.Unlock()
}

// runCineCycle ejecuta un ciclo completo de la base de cine.
func (m *Module) runCineCycle(ctx context.Context, ids, tmdbIDs []string, force bool) {
	if m.cine == nil {
		return
	}
	var cycleErr error

	check, ok := m.checkCineBase(ctx, ids, tmdbIDs)
	if !ok {
		return
	}
	info, infoErr, missing := check.info, check.infoErr, check.missing
	needUpdate := force
	if infoErr != nil {
		needUpdate = true
		if !errors.Is(infoErr, cine.ErrNoDB) {
			cycleErr = infoErr
			missing = nil
		}
	} else {
		if info.Schema != cine.SchemaVersion {
			needUpdate = true
		}
		if m.cineRefreshInterval > 0 && time.Since(info.BuiltAt) > m.cineRefreshInterval {
			needUpdate = true
		}
		if check.missingErr != nil {
			if errors.Is(check.missingErr, cine.ErrNoDB) {
				needUpdate = true
			} else if cycleErr == nil {
				cycleErr = check.missingErr
			}
		} else if m.hasNewMissing(missing) {
			needUpdate = true
		}
		if check.tmdbMissingErr != nil {
			if errors.Is(check.tmdbMissingErr, cine.ErrNoDB) {
				needUpdate = true
			} else if cycleErr == nil {
				cycleErr = check.tmdbMissingErr
			}
		} else if m.hasNewTMDbMissing(check.tmdbMissing) {
			needUpdate = true
		}
	}

	if needUpdate && len(ids) == 0 && !force {
		// Aún no se ha leído la biblioteca (arranque): una actualización larga
		// ahora haría esperar a la lectura de Plex y a la exportación. Se lanza
		// en el ciclo que trae la biblioteca.
		needUpdate = false
	}
	if needUpdate && m.cineUpdate != nil && (force || m.cineAttemptAllowed()) {
		// La actualización puede durar horas (primera pasada de TMDb): se
		// publica antes la base que ya vale para que la web y el PC la tengan.
		if infoErr == nil && info.Schema == cine.SchemaVersion {
			if _, err := m.exportIfChanged(ctx, info, ids); err != nil {
				if ctx.Err() != nil {
					return
				}
				m.logger.Printf("api: exportación de la base de cine antes de actualizar fallida: %v", err)
			}
		}
		now := time.Now()
		m.cineMu.Lock()
		m.cineState = "updating"
		m.cineErr = ""
		m.cineLastAttempt = now
		m.cineLibraryTitles = len(ids)
		m.cineMissing = len(missing)
		m.cineMu.Unlock()

		err := m.cineUpdate(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			cycleErr = err
			m.logger.Printf("api: actualización de la base de cine fallida: %v", err)
		} else {
			cycleErr = nil
		}

		check, ok = m.checkCineBase(ctx, ids, tmdbIDs)
		if !ok {
			return
		}
		info, infoErr = check.info, check.infoErr
		if infoErr == nil {
			if check.missingErr != nil {
				if errors.Is(check.missingErr, cine.ErrNoDB) {
					missing = check.missing
				} else if cycleErr == nil {
					cycleErr = check.missingErr
				}
			} else {
				missing = check.missing
				if err == nil {
					m.rememberMissing(missing)
				}
			}
		} else if errors.Is(infoErr, cine.ErrNoDB) {
			missing = check.missing
		} else if cycleErr == nil {
			cycleErr = infoErr
		}
		if check.tmdbMissingErr != nil && !errors.Is(check.tmdbMissingErr, cine.ErrNoDB) && cycleErr == nil {
			cycleErr = check.tmdbMissingErr
		} else if check.tmdbMissingErr == nil && err == nil {
			m.rememberTMDbMissing(check.tmdbMissing)
		}
	}

	var infoPtr *cine.Info
	if infoErr == nil {
		copyInfo := info
		infoPtr = &copyInfo
	}

	if infoErr == nil && info.Schema != cine.SchemaVersion {
		if cycleErr == nil {
			cycleErr = fmt.Errorf("la base de cine tiene el esquema %d y esta versión necesita el %d; se reconstruirá en la próxima actualización (o con cine-actualizar)", info.Schema, cine.SchemaVersion)
		}
	} else if infoErr == nil {
		exported, err := m.exportIfChanged(ctx, info, ids)
		if exported && ctx.Err() != nil {
			return
		}
		if err != nil {
			cycleErr = err
		}
	}

	m.cineMu.Lock()
	m.cineInfo = infoPtr
	m.cineLibraryTitles = len(ids)
	m.cineMissing = len(missing)
	if cycleErr != nil {
		m.cineState = "error"
		m.cineErr = cycleErr.Error()
	} else {
		m.cineState = "idle"
		m.cineErr = ""
	}
	m.cineCycles++
	m.cineMu.Unlock()
}

// cineAttemptAllowed indica si se puede intentar actualizar la base mirando
// el tiempo mínimo entre intentos.
func (m *Module) cineAttemptAllowed() bool {
	m.cineMu.Lock()
	defer m.cineMu.Unlock()
	if m.cineLastAttempt.IsZero() || m.cineMinInterval <= 0 {
		return true
	}
	return time.Since(m.cineLastAttempt) >= m.cineMinInterval
}

// exportCine llama a Export, con gancho para pruebas internas si está puesto.
func (m *Module) exportCine(ctx context.Context, ids []string) (*cine.Library, error) {
	m.cineMu.Lock()
	fn := m.cineExportFn
	m.cineMu.Unlock()
	if fn != nil {
		return fn(ctx, ids)
	}
	return m.cine.Export(ctx, ids)
}

func equalStringSlices(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (m *Module) cineStatus() cineStatusResponse {
	m.cineMu.Lock()
	defer m.cineMu.Unlock()
	var info *cine.Info
	if m.cineInfo != nil {
		copyInfo := *m.cineInfo
		info = &copyInfo
	}
	return cineStatusResponse{
		State:         m.cineState,
		Error:         m.cineErr,
		Info:          info,
		LastAttempt:   timePointer(m.cineLastAttempt),
		LibraryTitles: m.cineLibraryTitles,
		Missing:       m.cineMissing,
	}
}

func (m *Module) handleCineStatus(w http.ResponseWriter, r *http.Request) {
	if m.cine == nil {
		writeError(w, http.StatusNotFound, errCineDisabled)
		return
	}
	if !requireMethod(w, r, http.MethodGet) {
		return
	}
	writeJSON(w, http.StatusOK, m.cineStatus())
}

func (m *Module) handleCineRefresh(w http.ResponseWriter, r *http.Request) {
	if m.cine == nil {
		writeError(w, http.StatusNotFound, errCineDisabled)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeError(w, http.StatusMethodNotAllowed, fmt.Sprintf("método no permitido: %s", r.Method))
		return
	}
	m.cineMu.Lock()
	busy := m.cineState == "updating" || (m.cinePending && m.cinePendingForce)
	m.cineMu.Unlock()
	if busy {
		writeError(w, http.StatusConflict, "ya se está actualizando la base de cine")
		return
	}
	m.requestCineCycle(true)
	m.cineMu.Lock()
	state := m.cineState
	m.cineMu.Unlock()
	writeJSON(w, http.StatusAccepted, cineRefreshResponse{State: state})
}

func (m *Module) handleCinePerson(w http.ResponseWriter, r *http.Request) {
	if m.cine == nil {
		writeError(w, http.StatusNotFound, errCineDisabled)
		return
	}
	if !requireMethod(w, r, http.MethodGet) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), cineQueryTimeout)
	defer cancel()
	person, err := m.cine.Person(ctx, r.PathValue("id"))
	if err != nil {
		writeCineQueryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, person)
}

func (m *Module) handleCineTitle(w http.ResponseWriter, r *http.Request) {
	if m.cine == nil {
		writeError(w, http.StatusNotFound, errCineDisabled)
		return
	}
	if !requireMethod(w, r, http.MethodGet) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), cineQueryTimeout)
	defer cancel()
	card, err := m.cine.Title(ctx, r.PathValue("id"))
	if err != nil {
		writeCineQueryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, card)
}

func (m *Module) handleCineSearch(w http.ResponseWriter, r *http.Request) {
	if m.cine == nil {
		writeError(w, http.StatusNotFound, errCineDisabled)
		return
	}
	if !requireMethod(w, r, http.MethodGet) {
		return
	}
	limit, err := queryInt(r, "limit", 30)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if limit < 1 || limit > 100 {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("parámetro limit fuera de rango 1..100: %d", limit))
		return
	}
	q := r.URL.Query().Get("q")
	if q == "" {
		writeJSON(w, http.StatusOK, cineSearchResponse{People: []cine.PersonBrief{}})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), cineQueryTimeout)
	defer cancel()
	people, err := m.cine.Search(ctx, q, limit)
	if err != nil {
		writeCineQueryError(w, err)
		return
	}
	if people == nil {
		people = []cine.PersonBrief{}
	}
	writeJSON(w, http.StatusOK, cineSearchResponse{People: people})
}

func requireMethod(w http.ResponseWriter, r *http.Request, method string) bool {
	return httpx.RequireMethod(w, r, method)
}

func writeCineQueryError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, cine.ErrBadID):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, cine.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, cine.ErrNoDB):
		writeError(w, http.StatusServiceUnavailable, "aún no hay base de cine")
	default:
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("error en la base de cine: %v", err))
	}
}
