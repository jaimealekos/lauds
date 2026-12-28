// Pasada de Update: películas, personas, retratos y salida.
package tmdb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	defaultBaseURL  = "https://api.themoviedb.org/3"
	defaultImageURL = "https://image.tmdb.org/t/p/w185"
	maxConsecutive  = 50
)

// Report cuenta lo hecho en una pasada de Update.
type Report struct {
	Movies        int  // películas recibidas (tras Limit)
	MoviesFetched int  // pedidas a TMDb en esta pasada
	MoviesMissing int  // TMDb respondió 404
	People        int  // personas no figurantes en los créditos
	PeopleFetched int  // ids de IMDb pedidos en esta pasada
	PeopleIMDb    int  // personas con id de IMDb
	Photos        int  // personas no figurantes con retrato
	PhotosFetched int  // retratos bajados en esta pasada
	Errors        int  // peticiones que fallaron tras los reintentos (no paran la pasada)
	Changed       bool // la salida es distinta de la anterior (huella de meta.json)
}

type castEntry struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	Character string `json:"character"`
	Order     int    `json:"order"`
	Profile   string `json:"profile"`
}

type crewEntry struct {
	ID         int    `json:"id"`
	Name       string `json:"name"`
	Job        string `json:"job"`
	Department string `json:"department"`
	Profile    string `json:"profile"`
}

type movieCache struct {
	FetchedAt string      `json:"fetched_at"`
	IMDb      string      `json:"imdb"`
	Status    string      `json:"status"`
	Cast      []castEntry `json:"cast"`
	Crew      []crewEntry `json:"crew"`
}

type creditsResponse struct {
	Cast []struct {
		ID          int    `json:"id"`
		Name        string `json:"name"`
		Character   string `json:"character"`
		Order       int    `json:"order"`
		ProfilePath string `json:"profile_path"`
	} `json:"cast"`
	Crew []struct {
		ID          int    `json:"id"`
		Name        string `json:"name"`
		Job         string `json:"job"`
		Department  string `json:"department"`
		ProfilePath string `json:"profile_path"`
	} `json:"crew"`
}

type externalIDsResponse struct {
	IMDbID string `json:"imdb_id"`
}

// Update pone al día la caché y reescribe la salida.
func Update(ctx context.Context, opts Options, movies []Movie) (Report, error) {
	if opts.Dir == "" {
		return Report{}, errors.New("falta Dir: indica la carpeta de caché de tmdb")
	}
	if opts.RPS <= 0 {
		return Report{}, errors.New("RPS debe ser mayor que 0")
	}
	if opts.Refresh <= 0 {
		return Report{}, errors.New("Refresh debe ser mayor que 0")
	}
	if opts.TokenPath == "" {
		return Report{}, errors.New("falta TokenPath: indica el fichero del token de TMDb")
	}
	if opts.BaseURL == "" {
		opts.BaseURL = defaultBaseURL
	}
	if opts.ImageURL == "" {
		opts.ImageURL = defaultImageURL
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}

	token, err := readToken(opts.TokenPath)
	if err != nil {
		return Report{}, err
	}

	pelisDir := filepath.Join(opts.Dir, "peliculas")
	fotosDir := filepath.Join(opts.Dir, "fotos")
	dirs := []string{opts.Dir, pelisDir, fotosDir}
	if opts.Limit == 0 {
		dirs = append(dirs, filepath.Join(opts.Dir, "salida"))
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return Report{}, fmt.Errorf("no se pudo crear %s: %w", d, err)
		}
	}
	client := newClient(opts, token)
	progress := func(msg string) {
		if opts.Progress != nil {
			opts.Progress(msg)
		}
	}

	if opts.Limit > 0 && len(movies) > opts.Limit {
		movies = movies[:opts.Limit]
	}
	report := Report{Movies: len(movies)}

	movieCaches := make(map[int]*movieCache)
	consecutive := 0
	lastErr := error(nil)
	failRequest := func(err error) error {
		report.Errors++
		consecutive++
		lastErr = err
		if consecutive >= maxConsecutive {
			return fmt.Errorf("TMDb no responde: %w", lastErr)
		}
		return nil
	}

	// 2. Películas.
	for _, m := range movies {
		if err := ctx.Err(); err != nil {
			return report, fmt.Errorf("tmdb interrumpido: %w", err)
		}
		cache, err := loadMovieCache(pelisDir, m.TMDb)
		if err != nil {
			if errors.Is(err, errDamagedMovieCache) {
				progress(fmt.Sprintf("caché dañada de %d: se vuelve a pedir", m.TMDb))
				cache = nil
			} else {
				return report, err
			}
		}
		now := nowFn()
		need := cache == nil
		if cache != nil {
			fetchedAt, perr := time.Parse(time.RFC3339, cache.FetchedAt)
			if perr != nil || now.Sub(fetchedAt) > opts.Refresh || cache.IMDb != m.IMDb {
				need = true
			}
		}
		if need {
			report.MoviesFetched++
			target := fmt.Sprintf("%s/movie/%d/credits", client.baseURL, m.TMDb)
			resp, err := client.get(ctx, target, true)
			if err != nil {
				if ctx.Err() != nil {
					return report, fmt.Errorf("tmdb interrumpido: %w", ctx.Err())
				}
				if ferr := failRequest(err); ferr != nil {
					return report, ferr
				}
				if cache != nil {
					movieCaches[m.TMDb] = cache
					if cache.Status == "missing" {
						report.MoviesMissing++
					}
				}
				continue
			}
			switch resp.StatusCode {
			case http.StatusUnauthorized:
				return report, badTokenError(opts.TokenPath)
			case http.StatusNotFound:
				cache = &movieCache{
					FetchedAt: now.Format(time.RFC3339),
					IMDb:      m.IMDb,
					Status:    "missing",
					Cast:      []castEntry{},
					Crew:      []crewEntry{},
				}
				if err := saveMovieCache(pelisDir, m.TMDb, cache); err != nil {
					return report, err
				}
				consecutive = 0
			case http.StatusOK:
				var payload creditsResponse
				if err := json.Unmarshal(resp.Body, &payload); err != nil {
					if ferr := failRequest(fmt.Errorf("respuesta de créditos no válida: %w", err)); ferr != nil {
						return report, ferr
					}
					if cache != nil {
						movieCaches[m.TMDb] = cache
						if cache.Status == "missing" {
							report.MoviesMissing++
						}
					}
					continue
				}
				cache = convertCredits(&payload, m.IMDb, now)
				if err := saveMovieCache(pelisDir, m.TMDb, cache); err != nil {
					return report, err
				}
				consecutive = 0
			default:
				if ferr := failRequest(fmt.Errorf("TMDb respondió %d al pedir los créditos de %d", resp.StatusCode, m.TMDb)); ferr != nil {
					return report, ferr
				}
				if cache != nil {
					movieCaches[m.TMDb] = cache
					if cache.Status == "missing" {
						report.MoviesMissing++
					}
				}
				continue
			}
		}
		if cache != nil {
			movieCaches[m.TMDb] = cache
			if cache.Status == "missing" {
				report.MoviesMissing++
			}
		}
	}
	progress(fmt.Sprintf("tmdb: películas %d, pedidas %d, sin datos %d, errores %d",
		report.Movies, report.MoviesFetched, report.MoviesMissing, report.Errors))

	// Carga de personas ya pedidas y datos de créditos para las fases siguientes.
	personas, err := loadPersonas(filepath.Join(opts.Dir, "personas.tsv"), progress)
	if err != nil {
		return report, err
	}
	nonExtra := map[int]bool{}
	personNames := map[int]string{}
	photoProfile := map[int]string{}
	photoBase := map[int]string{}
	for _, m := range movies {
		cache := movieCaches[m.TMDb]
		if cache == nil || cache.Status != "ok" {
			continue
		}
		for _, c := range cache.Cast {
			if c.Name != "" {
				if personNames[c.ID] == "" {
					personNames[c.ID] = c.Name
				}
			}
			if base, ok := profileFile(c.Profile); ok {
				if photoBase[c.ID] == "" {
					photoBase[c.ID] = base
					photoProfile[c.ID] = c.Profile
				}
			}
			if !IsExtra(c.Character) {
				nonExtra[c.ID] = true
			}
		}
		for _, c := range cache.Crew {
			if c.Name != "" {
				if personNames[c.ID] == "" {
					personNames[c.ID] = c.Name
				}
			}
			if base, ok := profileFile(c.Profile); ok {
				if photoBase[c.ID] == "" {
					photoBase[c.ID] = base
					photoProfile[c.ID] = c.Profile
				}
			}
			nonExtra[c.ID] = true
		}
	}
	nonExtraIDs := make([]int, 0, len(nonExtra))
	for id := range nonExtra {
		nonExtraIDs = append(nonExtraIDs, id)
	}
	sort.Ints(nonExtraIDs)
	report.People = len(nonExtraIDs)

	// 3. Personas.
	var peopleFile *os.File
	var appended int
	openPeople := func() error {
		if peopleFile != nil {
			return nil
		}
		path := filepath.Join(opts.Dir, "personas.tsv")
		f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o644)
		if err != nil {
			return fmt.Errorf("no se pudo abrir personas.tsv: %w", err)
		}
		info, err := f.Stat()
		if err != nil {
			_ = f.Close()
			return fmt.Errorf("no se pudo consultar personas.tsv: %w", err)
		}
		if info.Size() > 0 {
			var last [1]byte
			if _, err := f.ReadAt(last[:], info.Size()-1); err != nil {
				_ = f.Close()
				return fmt.Errorf("no se pudo leer personas.tsv: %w", err)
			}
			if last[0] != '\n' {
				// La línea final puede estar cortada: se cierra con salto para
				// que la siguiente línea quede separada y loadPersonas la valide.
				if _, err := f.WriteString("\n"); err != nil {
					_ = f.Close()
					return fmt.Errorf("no se pudo escribir en personas.tsv: %w", err)
				}
			}
		}
		peopleFile = f
		return nil
	}
	closePeople := func() error {
		if peopleFile == nil {
			return nil
		}
		f := peopleFile
		peopleFile = nil
		var errs []error
		if err := f.Sync(); err != nil {
			errs = append(errs, fmt.Errorf("no se pudo sincronizar personas.tsv: %w", err))
		}
		if err := f.Close(); err != nil {
			errs = append(errs, fmt.Errorf("no se pudo cerrar personas.tsv: %w", err))
		}
		return errors.Join(errs...)
	}
	consecutive = 0
	for _, id := range nonExtraIDs {
		if _, done := personas[id]; done {
			continue
		}
		if err := ctx.Err(); err != nil {
			_ = closePeople()
			return report, fmt.Errorf("tmdb interrumpido: %w", err)
		}
		report.PeopleFetched++
		target := fmt.Sprintf("%s/person/%d/external_ids", client.baseURL, id)
		resp, err := client.get(ctx, target, true)
		if err != nil {
			if ctx.Err() != nil {
				_ = closePeople()
				return report, fmt.Errorf("tmdb interrumpido: %w", ctx.Err())
			}
			if ferr := failRequest(err); ferr != nil {
				_ = closePeople()
				return report, ferr
			}
			continue
		}
		var imdb string
		switch resp.StatusCode {
		case http.StatusUnauthorized:
			_ = closePeople()
			return report, badTokenError(opts.TokenPath)
		case http.StatusOK:
			var payload externalIDsResponse
			if err := json.Unmarshal(resp.Body, &payload); err != nil {
				if ferr := failRequest(fmt.Errorf("respuesta no válida de TMDb a los ids de IMDb de %d: %w", id, err)); ferr != nil {
					_ = closePeople()
					return report, ferr
				}
				continue
			}
			if validIMDbPerson(payload.IMDbID) {
				imdb = payload.IMDbID
			}
		case http.StatusNotFound:
			imdb = ""
		default:
			if ferr := failRequest(fmt.Errorf("TMDb respondió %d al pedir los ids de IMDb de %d", resp.StatusCode, id)); ferr != nil {
				_ = closePeople()
				return report, ferr
			}
			continue
		}
		if err := openPeople(); err != nil {
			return report, err
		}
		line := fmt.Sprintf("%d\t%s\t%d\n", id, imdb, nowFn().Unix())
		if _, err := peopleFile.WriteString(line); err != nil {
			_ = closePeople()
			return report, fmt.Errorf("no se pudo escribir en personas.tsv: %w", err)
		}
		personas[id] = imdb
		appended++
		if appended%1000 == 0 {
			if err := peopleFile.Sync(); err != nil {
				_ = closePeople()
				return report, fmt.Errorf("no se pudo sincronizar personas.tsv: %w", err)
			}
		}
		consecutive = 0
	}
	if err := closePeople(); err != nil {
		return report, err
	}
	for _, id := range nonExtraIDs {
		if personas[id] != "" {
			report.PeopleIMDb++
		}
	}
	progress(fmt.Sprintf("tmdb: personas %d, pedidas %d, con IMDb %d, errores %d",
		report.People, report.PeopleFetched, report.PeopleIMDb, report.Errors))

	// 4. Retratos.
	consecutive = 0
	withPhotoProfile := make([]int, 0)
	for _, id := range nonExtraIDs {
		if photoBase[id] != "" {
			withPhotoProfile = append(withPhotoProfile, id)
		}
	}
	for _, id := range withPhotoProfile {
		if err := ctx.Err(); err != nil {
			return report, fmt.Errorf("tmdb interrumpido: %w", err)
		}
		base := photoBase[id]
		dest := filepath.Join(fotosDir, base+".jpg")
		exists, err := photoFileExists(dest)
		if err != nil {
			return report, fmt.Errorf("no se pudo consultar %s: %w", dest, err)
		}
		if exists {
			continue
		}
		profile := photoProfile[id]
		target := client.imageURL + "/" + strings.TrimLeft(profile, "/")
		resp, err := client.get(ctx, target, false)
		if err != nil {
			if ctx.Err() != nil {
				return report, fmt.Errorf("tmdb interrumpido: %w", ctx.Err())
			}
			if ferr := failRequest(err); ferr != nil {
				return report, ferr
			}
			continue
		}
		consecutive = 0
		if resp.StatusCode != http.StatusOK {
			report.Errors++
			continue
		}
		mediaType, _, perr := mime.ParseMediaType(resp.Header.Get("Content-Type"))
		if perr != nil || mediaType != "image/jpeg" {
			report.Errors++
			continue
		}
		if err := writeAtomic(dest, resp.Body, 0o644); err != nil {
			return report, fmt.Errorf("no se pudo guardar %s: %w", dest, err)
		}
		report.PhotosFetched++
	}
	for _, id := range nonExtraIDs {
		base := photoBase[id]
		if base == "" {
			continue
		}
		if exists, err := photoFileExists(filepath.Join(fotosDir, base+".jpg")); err == nil && exists {
			report.Photos++
		}
	}
	progress(fmt.Sprintf("tmdb: retratos %d, bajados %d, errores %d",
		report.Photos, report.PhotosFetched, report.Errors))

	// 5. Salida.
	changed, err := writeOutput(opts.Dir, opts.Limit > 0, fotosDir, movies, movieCaches, personas, personNames, photoBase, nowFn())
	if err != nil {
		return report, err
	}
	report.Changed = changed
	progress("tmdb: salida escrita")
	return report, nil
}

func validIMDbPerson(id string) bool {
	if !strings.HasPrefix(id, "nm") || len(id) <= 2 {
		return false
	}
	for _, r := range id[2:] {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func convertCredits(payload *creditsResponse, imdb string, now time.Time) *movieCache {
	cache := &movieCache{
		FetchedAt: now.Format(time.RFC3339),
		IMDb:      imdb,
		Status:    "ok",
		Cast:      make([]castEntry, 0, len(payload.Cast)),
		Crew:      make([]crewEntry, 0),
	}
	for _, c := range payload.Cast {
		if c.ID <= 0 {
			continue
		}
		cache.Cast = append(cache.Cast, castEntry{
			ID:        c.ID,
			Name:      c.Name,
			Character: c.Character,
			Order:     c.Order,
			Profile:   c.ProfilePath,
		})
	}
	for _, c := range payload.Crew {
		if c.ID <= 0 {
			continue
		}
		if c.Department != "Visual Effects" && c.Department != "Sound" {
			continue
		}
		lowerJob := strings.ToLower(c.Job)
		if strings.Contains(lowerJob, "music") || strings.Contains(lowerJob, "composer") {
			continue
		}
		cache.Crew = append(cache.Crew, crewEntry{
			ID:         c.ID,
			Name:       c.Name,
			Job:        c.Job,
			Department: c.Department,
			Profile:    c.ProfilePath,
		})
	}
	return cache
}

// profileFile devuelve el nombre del retrato (profile sin / ni extensión) si
// solo tiene letras y dígitos.
func profileFile(profile string) (string, bool) {
	p := strings.TrimPrefix(strings.TrimSpace(profile), "/")
	if p == "" || strings.Contains(p, "/") {
		return "", false
	}
	ext := filepath.Ext(p)
	base := strings.TrimSuffix(p, ext)
	if base == "" || ext != ".jpg" {
		return "", false
	}
	for _, r := range base {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')) {
			return "", false
		}
	}
	return base, true
}

func movieCachePath(dir string, tmdbID int) string {
	return filepath.Join(dir, strconv.Itoa(tmdbID)+".json")
}

var errDamagedMovieCache = errors.New("caché de película dañada")

func loadMovieCache(dir string, tmdbID int) (*movieCache, error) {
	path := movieCachePath(dir, tmdbID)
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("no se pudo leer %s: %w", path, err)
	}
	var cache movieCache
	if err := json.Unmarshal(data, &cache); err != nil {
		return nil, fmt.Errorf("%w: %s no es una caché válida: %v", errDamagedMovieCache, path, err)
	}
	return &cache, nil
}

func saveMovieCache(dir string, tmdbID int, cache *movieCache) error {
	data, err := json.Marshal(cache)
	if err != nil {
		return fmt.Errorf("no se pudo serializar la caché de %d: %w", tmdbID, err)
	}
	path := movieCachePath(dir, tmdbID)
	if err := writeAtomic(path, data, 0o644); err != nil {
		return fmt.Errorf("no se pudo guardar %s: %w", path, err)
	}
	return nil
}

func loadPersonas(path string, progress func(string)) (map[int]string, error) {
	personas := map[int]string{}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return personas, nil
		}
		return nil, fmt.Errorf("no se pudo leer %s: %w", path, err)
	}
	lines := strings.Split(string(data), "\n")
	for i, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) != 3 {
			warnDamagedPerson(progress, i+1)
			continue
		}
		id, err := strconv.Atoi(parts[0])
		if err != nil || id <= 0 {
			warnDamagedPerson(progress, i+1)
			continue
		}
		imdb := parts[1]
		if imdb != "" && !validIMDbPerson(imdb) {
			warnDamagedPerson(progress, i+1)
			continue
		}
		if _, err := strconv.ParseInt(parts[2], 10, 64); err != nil {
			warnDamagedPerson(progress, i+1)
			continue
		}
		personas[id] = imdb
	}
	return personas, nil
}

func warnDamagedPerson(progress func(string), line int) {
	if progress != nil {
		progress(fmt.Sprintf("personas.tsv línea %d dañada: se volverá a pedir", line))
	}
}

func writeAtomic(path string, data []byte, perm os.FileMode) error {
	tmp := path + ".part"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// photoFileExists dice si el retrato existe y no está vacío.
func photoFileExists(path string) (bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	return info.Size() > 0, nil
}
