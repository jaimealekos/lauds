package tmdb

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"lauds/common/model"
)

// Movie es una película de la biblioteca con sus ids de TMDb e IMDb.
type Movie struct {
	TMDb int    // id de TMDb > 0
	IMDb string // "tt0133093"
}

// LibraryMovies lee items.jsonl de la exportación (model.Item por línea) y
// devuelve las películas (Type "movie") con ExternalIDs["tmdb"] entero > 0 y
// ExternalIDs["imdb"] con forma tt<dígitos>, sin repetir id de TMDb ni de IMDb
// (de un mismo IMDb se queda la de menor TMDb), por id de TMDb ascendente.
// Líneas que no son JSON → error con el número de línea.
func LibraryMovies(itemsPath string) ([]Movie, error) {
	f, err := os.Open(itemsPath)
	if err != nil {
		return nil, fmt.Errorf("no se pudo abrir %s: %w", itemsPath, err)
	}
	defer f.Close()

	seen := map[int]bool{}
	movies := make([]Movie, 0)
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := scanner.Bytes()
		var item model.Item
		if err := json.Unmarshal(line, &item); err != nil {
			return nil, fmt.Errorf("línea %d de %s no es JSON válido: %w", lineNo, itemsPath, err)
		}
		if item.Kind != model.KindMovie {
			continue
		}
		tmdbRaw := item.ExternalIDs["tmdb"]
		tmdbID, err := strconv.Atoi(tmdbRaw)
		if err != nil || tmdbID <= 0 {
			continue
		}
		imdb := item.ExternalIDs["imdb"]
		if !validIMDbID(imdb) {
			continue
		}
		if seen[tmdbID] {
			continue
		}
		seen[tmdbID] = true
		movies = append(movies, Movie{TMDb: tmdbID, IMDb: imdb})
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("no se pudo leer %s: %w", itemsPath, err)
	}
	sort.SliceStable(movies, func(i, j int) bool { return movies[i].TMDb < movies[j].TMDb })
	seenIMDb := map[string]bool{}
	filtered := movies[:0]
	for _, movie := range movies {
		if seenIMDb[movie.IMDb] {
			continue
		}
		seenIMDb[movie.IMDb] = true
		filtered = append(filtered, movie)
	}
	return filtered, nil
}

func validIMDbID(id string) bool {
	if !strings.HasPrefix(id, "tt") || len(id) <= 2 {
		return false
	}
	for _, r := range id[2:] {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// IsExtra dice si un personaje de TMDb es de figurante.
func IsExtra(character string) bool {
	lower := strings.ToLower(character)
	if strings.Contains(lower, "uncredited") || strings.Contains(lower, "sin acreditar") {
		return true
	}
	if strings.TrimSpace(lower) == "background" {
		return true
	}
	fields := strings.Fields(lower)
	if len(fields) == 0 {
		return false
	}
	first := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return -1
	}, fields[0])
	return first == "extra" || first == "extras"
}
