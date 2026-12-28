// Rutas del reproductor de vídeo: ficha, inicio de reproducción, directo,
// remux, subtítulos, proxy HLS de Plex, progreso y mantenimiento de sesiones.
package vigilia

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"lauds/common/model"
	"lauds/common/plexapi"
	"lauds/core/httpx"
	"lauds/modules/vigilia/playback"
)

const (
	playMaxBody             = 64 << 10
	playStateTimeout        = 3 * time.Second
	playPlexTimeout         = 5 * time.Second
	playSubtitleTimeout     = 16 * time.Minute
	playMaintenanceInterval = time.Minute
	playCloseStopTimeout    = 2 * time.Second
)

var errPlayDisabled = "la reproducción está desactivada"

const errPlaySessionMissing = "la sesión de reproducción no existe o ha caducado"

var playResolutionPattern = regexp.MustCompile(`^[0-9]+x[0-9]+$`)

// validatePlayOptions valida las opciones de reproducción cuando está activa y
// devuelve la URL base del servicio de remux.
func validatePlayOptions(p PlayOptions) (*url.URL, error) {
	remuxBase, err := parseBaseURL("Play.RemuxURL", p.RemuxURL)
	if err != nil {
		return nil, err
	}
	if p.MaxSessions < 1 {
		return nil, fmt.Errorf("api: opción Play.MaxSessions debe ser 1 o mayor: %d", p.MaxSessions)
	}
	if p.SessionTTL <= 0 {
		return nil, fmt.Errorf("api: opción Play.SessionTTL debe ser mayor que 0: %s", p.SessionTTL)
	}
	if p.WatchedRatio <= 0 || p.WatchedRatio > 1 {
		return nil, fmt.Errorf("api: opción Play.WatchedRatio debe estar entre 0 y 1: %g", p.WatchedRatio)
	}
	if p.MaxBitrateKbps <= 0 {
		return nil, fmt.Errorf("api: opción Play.MaxBitrateKbps debe ser mayor que 0: %d", p.MaxBitrateKbps)
	}
	if !playResolutionPattern.MatchString(p.Resolution) {
		return nil, fmt.Errorf("api: opción Play.Resolution no válida %q: usa <ancho>x<alto>", p.Resolution)
	}
	return remuxBase, nil
}

func playRequireMethod(w http.ResponseWriter, r *http.Request, allow ...string) bool {
	return httpx.RequireMethod(w, r, allow...)
}

func (m *Module) handlePlayItem(w http.ResponseWriter, r *http.Request) {
	if !playRequireMethod(w, r, http.MethodGet) {
		return
	}
	id := r.PathValue("id")
	detail, ok := m.catalog.Item(id)
	if !ok {
		writeError(w, http.StatusNotFound, "no existe ese elemento")
		return
	}
	detail.Item = withSidecarSubtitlesItem(detail.Item)
	resp, ok := buildPlayItemResponse(detail, m.catalog.Snapshot())
	if !ok {
		writeError(w, http.StatusUnprocessableEntity, "este elemento no tiene vídeo")
		return
	}
	resp.Plex = "off"
	if m.plex != nil {
		ctx, cancel := context.WithTimeout(r.Context(), playStateTimeout)
		state, err := m.plex.State(ctx, nativeID(detail.Item.ID))
		cancel()
		m.recordPlex(err)
		if err != nil {
			resp.Plex = "unreachable"
		} else {
			resp.Plex = "ok"
			resp.ResumeMs = state.ViewOffsetMs
			resp.Watched = state.ViewCount > 0
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

type playStartRequest struct {
	Item     string        `json:"item"`
	Version  string        `json:"version"`
	Part     string        `json:"part"`
	Audio    string        `json:"audio"`
	Subtitle string        `json:"subtitle"`
	Caps     playback.Caps `json:"caps"`
}

type playStartResponse struct {
	Session     string `json:"session"`
	Mode        string `json:"mode"`
	Reason      string `json:"reason"`
	URL         string `json:"url"`
	Seek        string `json:"seek"`
	SubtitleURL string `json:"subtitle_url"`
	DurationMs  int64  `json:"duration_ms"`
}

func decodePlayBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	if r.Body == nil {
		writeError(w, http.StatusBadRequest, "cuerpo JSON no válido: falta el cuerpo")
		return false
	}
	body := http.MaxBytesReader(w, r.Body, playMaxBody)
	dec := json.NewDecoder(body)
	if err := dec.Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusBadRequest, "el cuerpo de la petición supera el máximo de 64 KB")
		} else {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("cuerpo JSON no válido: %v", err))
		}
		return false
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			err = errors.New("datos sobrantes tras el objeto JSON")
		}
		writeError(w, http.StatusBadRequest, fmt.Sprintf("cuerpo JSON no válido: %v", err))
		return false
	}
	return true
}

func findMediaPartIndices(state plexapi.State, versionID, partID string) (int, int, bool) {
	versionNative := nativeID(versionID)
	partNative := nativeID(partID)
	for mediaIndex := range state.Media {
		media := &state.Media[mediaIndex]
		if media.ID != versionNative {
			continue
		}
		for partIndex, partID := range media.Parts {
			if partID == partNative {
				return mediaIndex, partIndex, true
			}
		}
		return 0, 0, false
	}
	return 0, 0, false
}

func (m *Module) handlePlayStart(w http.ResponseWriter, r *http.Request) {
	if !playRequireMethod(w, r, http.MethodPost) {
		return
	}
	var req playStartRequest
	if !decodePlayBody(w, r, &req) {
		return
	}
	detail, ok := m.catalog.Item(req.Item)
	if !ok {
		writeError(w, http.StatusBadRequest, "la versión o la parte no son de este elemento")
		return
	}
	var version *model.MediaVersion
	for i := range detail.Item.Media {
		if detail.Item.Media[i].ID == req.Version {
			version = &detail.Item.Media[i]
			break
		}
	}
	if version == nil {
		writeError(w, http.StatusBadRequest, "la versión o la parte no son de este elemento")
		return
	}
	var part *model.MediaPart
	for i := range version.Parts {
		if version.Parts[i].ID == req.Part {
			part = &version.Parts[i]
			break
		}
	}
	if part == nil {
		writeError(w, http.StatusBadRequest, "la versión o la parte no son de este elemento")
		return
	}
	expanded := withSidecarSubtitles(*part)
	part = &expanded
	plan, err := playback.Decide(*version, *part, req.Caps, playback.Choice{AudioID: req.Audio, SubtitleID: req.Subtitle})
	if err != nil {
		if errors.Is(err, playback.ErrNoVideo) {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	subtitleImage := plan.Subtitle != nil && plan.Subtitle.Kind == playback.SubtitleImage
	var mediaIndex, partIndex int
	if plan.Mode == playback.ModeTranscode {
		if m.plex == nil {
			writeError(w, http.StatusServiceUnavailable, "este vídeo necesita conversión y Plex no está configurado")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), playPlexTimeout)
		state, err := m.plex.State(ctx, nativeID(detail.Item.ID))
		if err != nil {
			cancel()
			m.recordPlex(err)
			switch {
			case errors.Is(err, plexapi.ErrUnreachable):
				writeError(w, http.StatusServiceUnavailable, "Plex no responde y este vídeo necesita conversión")
			case errors.Is(err, plexapi.ErrNotFound):
				writeError(w, http.StatusConflict, "Plex no tiene esta versión; vuelve a leer la biblioteca")
			default:
				writeError(w, http.StatusServiceUnavailable, err.Error())
			}
			return
		}
		var found bool
		mediaIndex, partIndex, found = findMediaPartIndices(state, version.ID, part.ID)
		if !found {
			cancel()
			writeError(w, http.StatusConflict, "Plex no tiene esta versión; vuelve a leer la biblioteca")
			return
		}
		audioID := ""
		if plan.AudioID != "" {
			audioID = nativeID(plan.AudioID)
		}
		subtitleID := ""
		if subtitleImage {
			subtitleID = nativeID(plan.Subtitle.StreamID)
		}
		err = m.plex.SelectStreams(ctx, nativeID(part.ID), audioID, subtitleID)
		cancel()
		m.recordPlex(err)
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
	}
	duration := playItemDuration(detail.Item)
	if part.DurationMs != nil {
		duration = *part.DurationMs
	}
	sess := playback.Session{
		ItemID:     detail.Item.ID,
		RatingKey:  nativeID(detail.Item.ID),
		PartID:     part.ID,
		PartPath:   part.Path,
		DurationMs: duration,
		Plan:       plan,
	}
	stored, expelled := m.addPlaySession(sess)
	if plan.Mode == playback.ModeTranscode {
		m.playRegistry.Update(stored.ID, func(se *playback.Session) { se.PlexSession = stored.ID })
		stored.PlexSession = stored.ID
	}
	for _, old := range expelled {
		m.stopExpelledSession(old)
	}
	seek := "native"
	playBase := "/api/vigilia/play"
	subtitleURL := ""
	if plan.Subtitle != nil && plan.Subtitle.Kind == playback.SubtitleText {
		subtitleURL = playBase + "/subtitle/" + stored.ID
	}
	var targetURL string
	switch plan.Mode {
	case playback.ModeDirect:
		targetURL = playBase + "/direct/" + stored.ID
	case playback.ModeRemux:
		targetURL = playBase + "/remux/" + stored.ID
		seek = "restart"
	case playback.ModeTranscode:
		transcodePath := m.plex.TranscodePath(plexapi.Transcode{
			RatingKey:      nativeID(detail.Item.ID),
			MediaIndex:     mediaIndex,
			PartIndex:      partIndex,
			Session:        stored.ID,
			MaxBitrateKbps: m.play.MaxBitrateKbps,
			Resolution:     m.play.Resolution,
			Burn:           subtitleImage,
		})
		targetURL = playBase + "/plex/" + stored.ID + "/" + transcodePath
	}
	writeJSON(w, http.StatusOK, playStartResponse{
		Session:     stored.ID,
		Mode:        string(plan.Mode),
		Reason:      plan.Reason,
		URL:         targetURL,
		Seek:        seek,
		SubtitleURL: subtitleURL,
		DurationMs:  duration,
	})
}

func (m *Module) handlePlayDirect(w http.ResponseWriter, r *http.Request) {
	if !playRequireMethod(w, r, http.MethodGet, http.MethodHead) {
		return
	}
	sess, ok := m.playRegistry.Get(r.PathValue("session"))
	if !ok || sess.Plan.Mode != playback.ModeDirect {
		writeError(w, http.StatusNotFound, errPlaySessionMissing)
		return
	}
	file, err := os.Open(sess.PartPath)
	if err != nil {
		writeError(w, http.StatusNotFound, "el fichero ya no está en el disco")
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		writeError(w, http.StatusNotFound, "el fichero ya no está en el disco")
		return
	}
	switch strings.ToLower(filepath.Ext(sess.PartPath)) {
	case ".mp4", ".m4v":
		w.Header().Set("Content-Type", "video/mp4")
	case ".mov":
		w.Header().Set("Content-Type", "video/quicktime")
	}
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, filepath.Base(sess.PartPath), info.ModTime(), file)
}

func (m *Module) handlePlayRemux(w http.ResponseWriter, r *http.Request) {
	if !playRequireMethod(w, r, http.MethodGet) {
		return
	}
	sess, ok := m.playRegistry.Get(r.PathValue("session"))
	if !ok || sess.Plan.Mode != playback.ModeRemux {
		writeError(w, http.StatusNotFound, errPlaySessionMissing)
		return
	}
	startMs, err := queryInt(r, "start_ms", 0)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if startMs < 0 {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("parámetro start_ms no válido: %q", r.URL.Query().Get("start_ms")))
		return
	}
	query := url.Values{}
	query.Set("ruta", sess.PartPath)
	query.Set("inicio_ms", strconv.Itoa(startMs))
	query.Set("video", strconv.FormatInt(sess.Plan.VideoIndex, 10))
	if sess.Plan.AudioIndex != nil {
		query.Set("audio", strconv.FormatInt(*sess.Plan.AudioIndex, 10))
	} else {
		query.Set("audio", "")
	}
	query.Set("audio_modo", string(sess.Plan.AudioMode))
	channels := sess.Plan.Channels
	if channels <= 0 {
		channels = 2
	}
	query.Set("canales", strconv.FormatInt(channels, 10))
	m.proxyToPlayWorker(w, r, "/remux", query, 0)
}

func (m *Module) handlePlaySubtitle(w http.ResponseWriter, r *http.Request) {
	if !playRequireMethod(w, r, http.MethodGet) {
		return
	}
	sess, ok := m.playRegistry.Get(r.PathValue("session"))
	if !ok || sess.Plan.Subtitle == nil || sess.Plan.Subtitle.Kind != playback.SubtitleText {
		writeError(w, http.StatusNotFound, errPlaySessionMissing)
		return
	}
	query := url.Values{}
	if sess.Plan.Subtitle.ExternalPath != "" {
		query.Set("ruta", sess.Plan.Subtitle.ExternalPath)
	} else {
		query.Set("ruta", sess.PartPath)
		if sess.Plan.Subtitle.Index != nil {
			query.Set("indice", strconv.FormatInt(*sess.Plan.Subtitle.Index, 10))
		}
	}
	m.proxyToPlayWorker(w, r, "/subtitulo", query, playSubtitleTimeout)
}

func (m *Module) handlePlayPlex(w http.ResponseWriter, r *http.Request) {
	if !playRequireMethod(w, r, http.MethodGet, http.MethodHead) {
		return
	}
	sess, ok := m.playRegistry.Get(r.PathValue("session"))
	if !ok || sess.Plan.Mode != playback.ModeTranscode || m.plex == nil {
		writeError(w, http.StatusNotFound, errPlaySessionMissing)
		return
	}
	prefix := "/api/vigilia/play/plex/"
	if idx := strings.Index(r.URL.Path, "/plex/"); idx >= 0 {
		prefix = r.URL.Path[:idx+len("/plex/")]
	}
	m.plex.Proxy(prefix).ServeHTTP(w, r)
}

type playProgressRequest struct {
	TimeMs int64  `json:"time_ms"`
	State  string `json:"state"`
}

type playProgressResponse struct {
	Saved   bool   `json:"saved"`
	Watched bool   `json:"watched"`
	Error   string `json:"error,omitempty"`
}

func (m *Module) handlePlayProgress(w http.ResponseWriter, r *http.Request) {
	if !playRequireMethod(w, r, http.MethodPost) {
		return
	}
	var req playProgressRequest
	if !decodePlayBody(w, r, &req) {
		return
	}
	if req.TimeMs < 0 {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("time_ms no válido: %d", req.TimeMs))
		return
	}
	switch req.State {
	case "playing", "paused", "stopped":
	default:
		writeError(w, http.StatusBadRequest, fmt.Sprintf("estado de reproducción no válido: %q", req.State))
		return
	}
	sess, ok := m.playRegistry.Get(r.PathValue("session"))
	if !ok {
		writeError(w, http.StatusNotFound, errPlaySessionMissing)
		return
	}
	if m.plex == nil {
		if req.State == "stopped" {
			m.removePlaySession(sess.ID)
		}
		writeJSON(w, http.StatusOK, playProgressResponse{Saved: false, Watched: false})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), playPlexTimeout)
	defer cancel()
	watched := sess.Scrobbled
	var firstErr error
	if err := m.plex.Timeline(ctx, plexapi.Timeline{
		RatingKey:  sess.RatingKey,
		State:      req.State,
		TimeMs:     req.TimeMs,
		DurationMs: sess.DurationMs,
		Session:    sess.ID,
	}); err != nil {
		m.recordPlex(err)
		firstErr = err
	} else {
		m.recordPlex(nil)
		if sess.DurationMs > 0 && float64(req.TimeMs) >= m.play.WatchedRatio*float64(sess.DurationMs) && !watched {
			claimed := false
			m.playRegistry.Update(sess.ID, func(se *playback.Session) {
				if !se.Scrobbled {
					se.Scrobbled = true
					claimed = true
				}
			})
			if claimed {
				if err := m.plex.Scrobble(ctx, sess.RatingKey); err != nil {
					m.recordPlex(err)
					firstErr = err
					m.playRegistry.Update(sess.ID, func(se *playback.Session) {
						if se.Scrobbled {
							se.Scrobbled = false
						}
					})
				} else {
					m.recordPlex(nil)
					watched = true
				}
			}
		}
	}
	if req.State == "stopped" {
		if sess.Plan.Mode == playback.ModeTranscode && sess.PlexSession != "" {
			stopErr := m.plex.StopTranscode(ctx, sess.PlexSession)
			m.recordPlex(stopErr)
			m.removePlayTracked(sess.PlexSession)
		}
		m.removePlaySession(sess.ID)
	}
	resp := playProgressResponse{Saved: firstErr == nil, Watched: watched}
	if firstErr != nil {
		resp.Error = firstErr.Error()
	}
	writeJSON(w, http.StatusOK, resp)
}

func (m *Module) proxyToPlayWorker(w http.ResponseWriter, r *http.Request, endpoint string, query url.Values, timeout time.Duration) {
	if m.playBase == nil {
		writeError(w, http.StatusBadGateway, "el servicio de reproducción del trabajador no responde")
		return
	}
	base := m.playBase
	ctx := r.Context()
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	proxy := &httputil.ReverseProxy{
		Transport: m.transport,
		Director: func(req *http.Request) {
			req.URL.Scheme = base.Scheme
			req.URL.Host = base.Host
			req.URL.Path = joinURLPath(base.Path, endpoint)
			req.URL.RawPath = ""
			req.URL.RawQuery = query.Encode()
			req.Host = base.Host
		},
		FlushInterval: -1,
		ErrorHandler: func(w http.ResponseWriter, req *http.Request, err error) {
			m.logger.Printf("api: servicio de reproducción: %v", err)
			writeError(w, http.StatusBadGateway, "el servicio de reproducción del trabajador no responde")
		},
		ErrorLog: m.logger,
	}
	proxy.ServeHTTP(w, r.WithContext(ctx))
}

func (m *Module) addPlaySession(sess playback.Session) (playback.Session, []playback.Session) {
	stored, expelled := m.playRegistry.Add(sess)
	m.playMu.Lock()
	m.playCount += 1 - len(expelled)
	if m.playCount < 0 {
		m.playCount = 0
	}
	if stored.PlexSession != "" {
		m.playTranscodes[stored.PlexSession] = struct{}{}
	}
	m.playMu.Unlock()
	return stored, expelled
}

func (m *Module) removePlaySession(id string) (playback.Session, bool) {
	sess, ok := m.playRegistry.Remove(id)
	if !ok {
		return playback.Session{}, false
	}
	m.playMu.Lock()
	if m.playCount > 0 {
		m.playCount--
	}
	if sess.PlexSession != "" {
		delete(m.playTranscodes, sess.PlexSession)
	}
	m.playMu.Unlock()
	return sess, true
}

func (m *Module) removePlayTracked(plexSession string) {
	if plexSession == "" {
		return
	}
	m.playMu.Lock()
	delete(m.playTranscodes, plexSession)
	m.playMu.Unlock()
}

func (m *Module) stopExpelledSession(old playback.Session) {
	if old.PlexSession == "" {
		return
	}
	m.removePlayTracked(old.PlexSession)
	if m.plex == nil {
		return
	}
	go func(id string) {
		ctx, cancel := context.WithTimeout(context.Background(), playPlexTimeout)
		defer cancel()
		err := m.plex.StopTranscode(ctx, id)
		m.recordPlex(err)
	}(old.PlexSession)
}

func (m *Module) recordPlex(err error) {
	m.playMu.Lock()
	defer m.playMu.Unlock()
	if err != nil && errors.Is(err, plexapi.ErrUnreachable) {
		m.playPlexStatus = "unreachable"
	} else {
		m.playPlexStatus = "ok"
	}
}

func (m *Module) playStatusSnapshot() (sessions int, plexStatus string) {
	m.playMu.Lock()
	defer m.playMu.Unlock()
	sessions = m.playCount
	if m.plex == nil {
		return sessions, "off"
	}
	plexStatus = m.playPlexStatus
	if plexStatus == "" {
		plexStatus = "ok"
	}
	return sessions, plexStatus
}

func (m *Module) playMaintenance() {
	defer m.bgWG.Done()
	ticker := time.NewTicker(playMaintenanceInterval)
	defer ticker.Stop()
	for {
		select {
		case <-m.rootCtx.Done():
			return
		case <-ticker.C:
			if m.playRegistry == nil {
				continue
			}
			expired := m.playRegistry.Expire()
			if len(expired) == 0 {
				continue
			}
			m.playMu.Lock()
			m.playCount -= len(expired)
			if m.playCount < 0 {
				m.playCount = 0
			}
			m.playMu.Unlock()
			for _, sess := range expired {
				if sess.PlexSession == "" {
					continue
				}
				m.removePlayTracked(sess.PlexSession)
				if m.plex == nil {
					continue
				}
				ctx, cancel := context.WithTimeout(m.rootCtx, playPlexTimeout)
				err := m.plex.StopTranscode(ctx, sess.PlexSession)
				cancel()
				m.recordPlex(err)
			}
		}
	}
}

func (m *Module) stopAllPlayTranscodes() {
	if m.plex == nil || m.playRegistry == nil {
		return
	}
	m.playMu.Lock()
	ids := make([]string, 0, len(m.playTranscodes))
	for id := range m.playTranscodes {
		ids = append(ids, id)
	}
	m.playTranscodes = make(map[string]struct{})
	m.playMu.Unlock()
	if len(ids) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), playCloseStopTimeout)
	defer cancel()
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Add(1)
		go func(session string) {
			defer wg.Done()
			err := m.plex.StopTranscode(ctx, session)
			m.recordPlex(err)
		}(id)
	}
	wg.Wait()
}
