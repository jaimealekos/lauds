// Cliente HTTP para hablar con el servidor de Plex del propio NAS.
package plexapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	// ErrUnreachable indica un fallo de red o plazo agotado contra Plex.
	ErrUnreachable = errors.New("Plex no responde")
	// ErrNotFound indica un 404 de Plex.
	ErrNotFound = errors.New("Plex no conoce este elemento")
	// ErrPlex indica otro estado de error de Plex.
	ErrPlex = errors.New("Plex ha respondido con error")
)

// Options configura el cliente de Plex.
type Options struct {
	BaseURL   string       // "http://127.0.0.1:32400"
	PrefsPath string       // ".../Plex Media Server/Preferences.xml"
	ClientID  string       // X-Plex-Client-Identifier fijo, p. ej. "bibliotecario-nas"
	HTTP      *http.Client // nil = cliente con Timeout de 10 s
	Logger    *log.Logger  // nil = log.Default()
}

// Client habla con la API HTTP de Plex.
type Client struct {
	baseURL   string
	prefsPath string
	clientID  string
	http      *http.Client
	logger    *log.Logger

	mu    sync.Mutex
	token string
}

// Media es una versión de un elemento y sus partes.
type Media struct {
	ID    string   // id nativo de Plex de la versión ("2516")
	Parts []string // ids nativos de las partes, en el orden de Plex
}

// State es el estado de visionado de un elemento.
type State struct {
	ViewOffsetMs int64 // 0 si Plex no lo da
	ViewCount    int64 // 0 si Plex no lo da
	DurationMs   int64
	Media        []Media // en el orden de Plex (de ahí salen mediaIndex y partIndex)
}

// Timeline es una actualización del progreso en vivo.
type Timeline struct {
	RatingKey  string
	State      string // "playing", "paused" o "stopped"
	TimeMs     int64
	DurationMs int64
	Session    string // id de la sesión de bibliotecario
}

// Transcode describe una sesión de conversión HLS.
type Transcode struct {
	RatingKey      string
	MediaIndex     int
	PartIndex      int
	Session        string
	MaxBitrateKbps int    // 20000
	Resolution     string // "1920x1080"
	Burn           bool   // true = incrusta el subtítulo elegido con SelectStreams
}

// New valida las opciones y crea el cliente sin leer todavía el token.
func New(opts Options) (*Client, error) {
	if opts.PrefsPath == "" {
		return nil, errors.New("falta PrefsPath: indica el Preferences.xml de Plex")
	}
	u, err := url.Parse(opts.BaseURL)
	if err != nil {
		return nil, fmt.Errorf("BaseURL no válida %q: %w", opts.BaseURL, err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("BaseURL no válida %q: usa http(s)://host[:puerto]", opts.BaseURL)
	}
	if u.Host == "" {
		return nil, fmt.Errorf("BaseURL no válida %q: falta el host", opts.BaseURL)
	}
	if u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("BaseURL no válida %q: usa http(s)://host[:puerto] sin ruta ni consulta", opts.BaseURL)
	}
	httpClient := opts.HTTP
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}
	logger := opts.Logger
	if logger == nil {
		logger = log.Default()
	}
	return &Client{
		baseURL:   u.Scheme + "://" + u.Host,
		prefsPath: opts.PrefsPath,
		clientID:  opts.ClientID,
		http:      httpClient,
		logger:    logger,
	}, nil
}

func (c *Client) currentToken() (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" {
		return c.token, nil
	}
	token, err := ReadToken(c.prefsPath)
	if err != nil {
		return "", err
	}
	c.token = token
	return token, nil
}

// invalidateToken borra el token guardado solo si es el que se acaba de usar;
// así una petición que llega tarde no pisa uno más nuevo.
func (c *Client) invalidateToken(used string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token == used {
		c.token = ""
	}
}

func (c *Client) setPlexHeaders(req *http.Request, token string) {
	req.Header.Set("X-Plex-Token", token)
	req.Header.Set("X-Plex-Client-Identifier", c.clientID)
	req.Header.Set("X-Plex-Product", "bibliotecario")
	req.Header.Set("X-Plex-Version", "1")
	req.Header.Set("X-Plex-Platform", "Chrome")
	req.Header.Set("X-Plex-Device", "Windows")
	req.Header.Set("Accept", "application/json")
}

func redactToken(text, token string) string {
	if token == "" {
		return text
	}
	return strings.ReplaceAll(text, token, "[oculto]")
}

// do lanza la petición y, si recibe un 401, relee el token y lo intenta una
// vez más.
func (c *Client) do(ctx context.Context, method, pathAndQuery string, extra map[string]string) (*http.Response, error) {
	for attempt := 0; ; attempt++ {
		token, err := c.currentToken()
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, method, c.baseURL+pathAndQuery, nil)
		if err != nil {
			return nil, fmt.Errorf("no se pudo preparar la petición a Plex: %v", err)
		}
		c.setPlexHeaders(req, token)
		for key, value := range extra {
			req.Header.Set(key, value)
		}
		resp, err := c.http.Do(req)
		if err != nil {
			return nil, fmt.Errorf("%w: %s", ErrUnreachable, redactToken(err.Error(), token))
		}
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			resp.Body.Close()
			c.invalidateToken(token)
			continue
		}
		return resp, nil
	}
}

func statusError(resp *http.Response, notFoundIsNotFound bool) error {
	if resp.StatusCode < 400 {
		return nil
	}
	if notFoundIsNotFound && resp.StatusCode == http.StatusNotFound {
		return ErrNotFound
	}
	return fmt.Errorf("%w: %d", ErrPlex, resp.StatusCode)
}

func (c *Client) finish(resp *http.Response, notFoundIsNotFound bool) error {
	defer resp.Body.Close()
	return statusError(resp, notFoundIsNotFound)
}

type stateResponse struct {
	MediaContainer struct {
		Metadata []struct {
			ViewOffset int64 `json:"viewOffset"`
			ViewCount  int64 `json:"viewCount"`
			Duration   int64 `json:"duration"`
			Media      []struct {
				ID   json.Number `json:"id"`
				Part []struct {
					ID json.Number `json:"id"`
				} `json:"Part"`
			} `json:"Media"`
		} `json:"Metadata"`
	} `json:"MediaContainer"`
}

// State pide el estado de visionado de un elemento.
func (c *Client) State(ctx context.Context, ratingKey string) (State, error) {
	resp, err := c.do(ctx, http.MethodGet, "/library/metadata/"+url.PathEscape(ratingKey), nil)
	if err != nil {
		return State{}, err
	}
	defer resp.Body.Close()
	if err := statusError(resp, true); err != nil {
		return State{}, err
	}
	var payload stateResponse
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return State{}, fmt.Errorf("respuesta de Plex no válida: %w", err)
	}
	metadata := payload.MediaContainer.Metadata
	if len(metadata) == 0 {
		return State{}, ErrNotFound
	}
	item := metadata[0]
	media := make([]Media, 0, len(item.Media))
	for _, m := range item.Media {
		parts := make([]string, 0, len(m.Part))
		for _, part := range m.Part {
			parts = append(parts, part.ID.String())
		}
		media = append(media, Media{ID: m.ID.String(), Parts: parts})
	}
	return State{
		ViewOffsetMs: item.ViewOffset,
		ViewCount:    item.ViewCount,
		DurationMs:   item.Duration,
		Media:        media,
	}, nil
}

// Progress es un elemento empezado y sin terminar según Plex.
type Progress struct {
	RatingKey    string
	ViewOffsetMs int64
	DurationMs   int64
	LastViewedAt time.Time
}

type inProgressResponse struct {
	MediaContainer struct {
		Metadata []struct {
			RatingKey    string `json:"ratingKey"`
			ViewOffset   int64  `json:"viewOffset"`
			Duration     int64  `json:"duration"`
			LastViewedAt int64  `json:"lastViewedAt"`
		} `json:"Metadata"`
	} `json:"MediaContainer"`
}

// InProgress pide a Plex los elementos en curso de una biblioteca. Descarta
// los que vengan sin posición de reproducción.
func (c *Client) InProgress(ctx context.Context, sectionID string, limit int) ([]Progress, error) {
	path := "/library/sections/" + url.PathEscape(sectionID) +
		"/all?type=1&inProgress=1&sort=lastViewedAt:desc" +
		"&X-Plex-Container-Start=0&X-Plex-Container-Size=" + strconv.Itoa(limit)
	resp, err := c.do(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if err := statusError(resp, false); err != nil {
		return nil, err
	}
	var payload inProgressResponse
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, fmt.Errorf("respuesta de Plex no válida: %w", err)
	}
	metadata := payload.MediaContainer.Metadata
	progress := make([]Progress, 0, len(metadata))
	for _, item := range metadata {
		if item.ViewOffset <= 0 {
			continue
		}
		p := Progress{
			RatingKey:    item.RatingKey,
			ViewOffsetMs: item.ViewOffset,
			DurationMs:   item.Duration,
		}
		if item.LastViewedAt > 0 {
			p.LastViewedAt = time.Unix(item.LastViewedAt, 0)
		}
		progress = append(progress, p)
	}
	return progress, nil
}

func queryEscape(s string) string {
	return url.QueryEscape(s)
}

// Timeline envía el estado y la posición de reproducción en vivo.
func (c *Client) Timeline(ctx context.Context, t Timeline) error {
	switch t.State {
	case "playing", "paused", "stopped":
	default:
		return fmt.Errorf("estado de reproducción no válido %q: usa playing, paused o stopped", t.State)
	}
	query := "ratingKey=" + queryEscape(t.RatingKey) +
		"&key=" + queryEscape("/library/metadata/"+t.RatingKey) +
		"&identifier=" + queryEscape("com.plexapp.plugins.library") +
		"&state=" + queryEscape(t.State) +
		"&time=" + strconv.FormatInt(t.TimeMs, 10) +
		"&duration=" + strconv.FormatInt(t.DurationMs, 10) +
		"&playbackTime=" + strconv.FormatInt(t.TimeMs, 10)
	resp, err := c.do(ctx, http.MethodGet, "/:/timeline?"+query, map[string]string{
		"X-Plex-Session-Identifier": t.Session,
	})
	if err != nil {
		return err
	}
	return c.finish(resp, false)
}

// Scrobble marca un elemento como visto.
func (c *Client) Scrobble(ctx context.Context, ratingKey string) error {
	query := "key=" + queryEscape(ratingKey) +
		"&identifier=" + queryEscape("com.plexapp.plugins.library")
	resp, err := c.do(ctx, http.MethodGet, "/:/scrobble?"+query, nil)
	if err != nil {
		return err
	}
	return c.finish(resp, false)
}

// SelectStreams fija las pistas de audio y subtítulo de una parte.
func (c *Client) SelectStreams(ctx context.Context, partID, audioID, subtitleID string) error {
	path := "/library/parts/" + url.PathEscape(partID) + "?allParts=1"
	if audioID != "" {
		path += "&audioStreamID=" + queryEscape(audioID)
	}
	if subtitleID == "" {
		subtitleID = "0"
	}
	path += "&subtitleStreamID=" + queryEscape(subtitleID)
	resp, err := c.do(ctx, http.MethodPut, path, nil)
	if err != nil {
		return err
	}
	return c.finish(resp, false)
}

// TranscodePath devuelve el camino relativo de la conversión HLS, sin token
// ni barra inicial.
func (c *Client) TranscodePath(p Transcode) string {
	subtitles := "none"
	if p.Burn {
		subtitles = "burn"
	}
	params := [][2]string{
		{"path", "/library/metadata/" + p.RatingKey},
		{"mediaIndex", strconv.Itoa(p.MediaIndex)},
		{"partIndex", strconv.Itoa(p.PartIndex)},
		{"protocol", "hls"},
		{"directPlay", "0"},
		{"directStream", "1"},
		{"fastSeek", "1"},
		{"offset", "0"},
		{"videoQuality", "100"},
		{"maxVideoBitrate", strconv.Itoa(p.MaxBitrateKbps)},
		{"videoResolution", p.Resolution},
		{"subtitles", subtitles},
		{"session", p.Session},
		{"X-Plex-Session-Identifier", p.Session},
		{"X-Plex-Client-Identifier", c.clientID},
		{"X-Plex-Product", "bibliotecario"},
		{"X-Plex-Platform", "Chrome"},
	}
	pairs := make([]string, len(params))
	for i, param := range params {
		pairs[i] = param[0] + "=" + queryEscape(param[1])
	}
	return "start.m3u8?" + strings.Join(pairs, "&")
}

// StopTranscode para una sesión de conversión; un 404 no es error.
func (c *Client) StopTranscode(ctx context.Context, session string) error {
	resp, err := c.do(ctx, http.MethodGet, "/video/:/transcode/universal/stop?session="+queryEscape(session), nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	return statusError(resp, false)
}
