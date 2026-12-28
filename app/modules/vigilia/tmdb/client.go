// Cliente HTTP de TMDb: token, límite de ritmo, concurrencia y reintentos.
package tmdb

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var (
	ErrNoToken  = errors.New("no hay token de TMDb")  // el fichero del token no existe o está vacío
	ErrBadToken = errors.New("TMDb rechaza el token") // 401 de TMDb
)

// Options configura una pasada de Update.
type Options struct {
	BaseURL   string           // "https://api.themoviedb.org/3"
	ImageURL  string           // "https://image.tmdb.org/t/p/w185"
	TokenPath string           // fichero con el «API Read Access Token» (v4); se lee al empezar Update, recortando espacios
	Dir       string           // <cine.dir>/tmdb: caché y salida
	RPS       float64          // peticiones por segundo como máximo (API e imágenes juntas); > 0
	Refresh   time.Duration    // antigüedad a partir de la cual se vuelve a pedir el reparto de una película; > 0
	Limit     int              // 0 = todas; N > 0 = solo las N primeras películas (para pruebas a mano)
	Client    *http.Client     // nil = cliente con plazo de 30 s por petición
	Progress  func(string)     // puede ser nil; una línea cada 1.000 peticiones y al acabar cada fase
	Now       func() time.Time // nil = time.Now
}

const (
	maxConcurrent = 4
	maxRetries    = 3
	defaultRPS    = 40
)

func noTokenError(path string) error {
	return fmt.Errorf("%w: falta el token de TMDb en %s: pon allí el API Read Access Token de https://www.themoviedb.org/settings/api", ErrNoToken, path)
}

func badTokenError(path string) error {
	return fmt.Errorf("%w de %s: cámbialo por uno válido", ErrBadToken, path)
}

func readToken(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", noTokenError(path)
		}
		return "", fmt.Errorf("no se pudo leer el token de TMDb en %s: %w", path, err)
	}
	token := strings.TrimSpace(string(data))
	if token == "" {
		return "", noTokenError(path)
	}
	return token, nil
}

func redactToken(text, token string) string {
	if token == "" {
		return text
	}
	return strings.ReplaceAll(text, token, "[oculto]")
}

// limiter espacia las peticiones a lo sumo una cada 1/RPS.
type limiter struct {
	mu       sync.Mutex
	next     time.Time
	interval time.Duration
}

func newLimiter(rps float64) *limiter {
	interval := time.Duration(float64(time.Second) / rps)
	if interval <= 0 {
		interval = time.Nanosecond
	}
	return &limiter{interval: interval, next: time.Now().Add(interval)}
}

func (l *limiter) wait(ctx context.Context) error {
	l.mu.Lock()
	now := time.Now()
	if l.next.Before(now) {
		l.next = now
	}
	target := l.next
	l.next = l.next.Add(l.interval)
	l.mu.Unlock()

	delay := time.Until(target)
	if delay <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

type httpResponse struct {
	StatusCode int
	Header     http.Header
	Body       []byte
}

type tmdbClient struct {
	baseURL   string
	imageURL  string
	tokenPath string
	token     string
	http      *http.Client
	limiter   *limiter
	sem       chan struct{}
	progress  func(string)
	requests  atomic.Int64
	progMu    sync.Mutex
	backoff   time.Duration // primera espera de reintento; se dobla en cada uno
}

// retryBackoff es la primera espera de reintento de los clientes nuevos. Las
// pruebas la bajan para no esperar segundos reales.
var retryBackoff = time.Second

func newClient(opts Options, token string) *tmdbClient {
	httpClient := opts.Client
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	return &tmdbClient{
		baseURL:   strings.TrimRight(opts.BaseURL, "/"),
		imageURL:  strings.TrimRight(opts.ImageURL, "/"),
		tokenPath: opts.TokenPath,
		token:     token,
		http:      httpClient,
		limiter:   newLimiter(opts.RPS),
		backoff:   retryBackoff,
		sem:       make(chan struct{}, maxConcurrent),
		progress:  opts.Progress,
	}
}

func (c *tmdbClient) countRequest() {
	n := c.requests.Add(1)
	if n%1000 == 0 && c.progress != nil {
		c.progMu.Lock()
		c.progress(fmt.Sprintf("tmdb: %d peticiones", n))
		c.progMu.Unlock()
	}
}

func (c *tmdbClient) attempt(ctx context.Context, target string, withToken bool) (*httpResponse, error) {
	if err := c.limiter.wait(ctx); err != nil {
		return nil, err
	}
	select {
	case c.sem <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-c.sem }()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, fmt.Errorf("no se pudo preparar la petición a TMDb: %w", err)
	}
	if withToken {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	req.Header.Set("Accept", "application/json")

	c.countRequest()
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New(redactToken(err.Error(), c.token))
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New(redactToken(err.Error(), c.token))
	}
	return &httpResponse{StatusCode: resp.StatusCode, Header: resp.Header, Body: body}, nil
}

// get hace una petición GET con límite de ritmo y reintentos. 429 espera
// Retry-After y repite sin gastar intento; red, plazo y 5xx tienen hasta tres
// reintentos (con retryBackoff = 1 s: 1, 2 y 4 s).
func (c *tmdbClient) get(ctx context.Context, target string, withToken bool) (*httpResponse, error) {
	retries := 0
	for {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("petición a TMDb interrumpida: %w", err)
		}
		resp, err := c.attempt(ctx, target, withToken)
		if err != nil {
			if ctx.Err() != nil {
				return nil, fmt.Errorf("petición a TMDb interrumpida: %w", ctx.Err())
			}
			if retries >= maxRetries {
				return nil, fmt.Errorf("petición a TMDb falló tras %d intentos: %w", retries+1, err)
			}
			delay := c.backoff << retries
			retries++
			if werr := sleepCtx(ctx, delay); werr != nil {
				return nil, fmt.Errorf("petición a TMDb interrumpida: %w", werr)
			}
			continue
		}

		if resp.StatusCode == http.StatusTooManyRequests {
			delay := 10 * time.Second
			if raw := strings.TrimSpace(resp.Header.Get("Retry-After")); raw != "" {
				if secs, perr := parseSeconds(raw); perr == nil {
					delay = secs
				}
			}
			if werr := sleepCtx(ctx, delay); werr != nil {
				return nil, fmt.Errorf("petición a TMDb interrumpida: %w", werr)
			}
			continue
		}

		if resp.StatusCode >= 500 && resp.StatusCode <= 599 {
			if retries >= maxRetries {
				return nil, fmt.Errorf("TMDb respondió %d tras %d intentos", resp.StatusCode, retries+1)
			}
			delay := c.backoff << retries
			retries++
			if werr := sleepCtx(ctx, delay); werr != nil {
				return nil, fmt.Errorf("petición a TMDb interrumpida: %w", werr)
			}
			continue
		}
		return resp, nil
	}
}

func parseSeconds(raw string) (time.Duration, error) {
	var secs int
	if _, err := fmt.Sscanf(raw, "%d", &secs); err != nil || secs < 0 {
		return 0, fmt.Errorf("Retry-After no válido: %q", raw)
	}
	return time.Duration(secs) * time.Second, nil
}
