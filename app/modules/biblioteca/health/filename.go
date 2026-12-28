package health

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Parsed contiene lo que se puede sacar de una ruta de fichero.
type Parsed struct {
	Title string
	Year  int64
	TMDB  string
	IMDB  string
}

var (
	reTMDBID   = regexp.MustCompile(`(?i)tmdbid=(\d+)`)
	reTMDBDash = regexp.MustCompile(`(?i)tmdb-(\d+)`)
	reIMDBID   = regexp.MustCompile(`(?i)imdbid=tt(\d+)`)
	reIMDBTT   = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])tt(\d{7,8})(?:[^0-9]|$)`)
)

// ParsePath saca título, año e identificadores de una ruta.
func ParsePath(path string) Parsed {
	fileBase := filepath.Base(path)
	fileStem := strings.TrimSuffix(fileBase, filepath.Ext(fileBase))
	folder := filepath.Base(filepath.Dir(path))

	var p Parsed
	fileTMDB, fileIMDB := extractIDs(fileStem)
	folderTMDB, folderIMDB := extractIDs(folder)
	p.TMDB = fileTMDB
	if p.TMDB == "" {
		p.TMDB = folderTMDB
	}
	p.IMDB = fileIMDB
	if p.IMDB == "" {
		p.IMDB = folderIMDB
	}

	normalizedFolder := normalizeSeparators(folder)
	normalizedFile := normalizeSeparators(fileStem)

	year, yearStart := findYear(normalizedFolder)
	source := normalizedFolder
	if year == 0 {
		source = normalizedFile
		year, yearStart = findYear(source)
	}
	p.Year = year
	p.Title = extractTitle(source, yearStart)
	return p
}

func extractIDs(s string) (tmdb, imdb string) {
	if m := reTMDBID.FindStringSubmatch(s); m != nil {
		tmdb = m[1]
	} else if m := reTMDBDash.FindStringSubmatch(s); m != nil {
		tmdb = m[1]
	}
	if m := reIMDBID.FindStringSubmatch(s); m != nil {
		imdb = "tt" + m[1]
	} else if m := reIMDBTT.FindStringSubmatch(s); m != nil {
		imdb = "tt" + m[1]
	}
	return tmdb, imdb
}

func normalizeSeparators(s string) string {
	return strings.NewReplacer(".", " ", "_", " ").Replace(s)
}

func isDigitByte(c byte) bool {
	return c >= '0' && c <= '9'
}

// findYear busca el último año válido entre paréntesis, corchetes o rodeado
// de espacios. Devuelve 0 y -1 si no hay ninguno.
func findYear(s string) (int64, int) {
	maxYear := int64(time.Now().Year() + 1)
	foundYear := int64(0)
	foundStart := -1
	for i := 0; i+4 <= len(s); i++ {
		if !isDigitByte(s[i]) {
			continue
		}
		if i > 0 && isDigitByte(s[i-1]) {
			continue
		}
		if i+4 < len(s) && isDigitByte(s[i+4]) {
			continue
		}
		validDigits := true
		for k := 1; k < 4; k++ {
			if !isDigitByte(s[i+k]) {
				validDigits = false
				break
			}
		}
		if !validDigits {
			continue
		}
		value, err := strconv.ParseInt(s[i:i+4], 10, 64)
		if err != nil || value < 1900 || value > maxYear {
			continue
		}
		leftSpace := i == 0 || s[i-1] == ' '
		rightSpace := i+4 == len(s) || s[i+4] == ' '
		delimited := leftSpace && rightSpace
		if !delimited {
			j := i - 1
			for j >= 0 && s[j] == ' ' {
				j--
			}
			k := i + 4
			for k < len(s) && s[k] == ' ' {
				k++
			}
			var left, right byte
			if j >= 0 {
				left = s[j]
			}
			if k < len(s) {
				right = s[k]
			}
			if (left == '(' || left == '[') && (right == ')' || right == ']') {
				delimited = true
			}
		}
		if delimited && i > foundStart {
			foundYear = value
			foundStart = i
		}
	}
	return foundYear, foundStart
}

func extractTitle(s string, yearStart int) string {
	var prefix string
	if yearStart >= 0 {
		prefix = s[:yearStart]
	} else if idx := strings.IndexAny(s, "(["); idx >= 0 {
		prefix = s[:idx]
	} else {
		prefix = s
	}
	prefix = stripBrackets(prefix)
	return strings.Join(strings.Fields(prefix), " ")
}

func stripBrackets(s string) string {
	var b strings.Builder
	depth := 0
	for _, r := range s {
		switch r {
		case '(', '[':
			depth++
		case ')', ']':
			if depth > 0 {
				depth--
			}
		default:
			if depth == 0 {
				b.WriteRune(r)
			}
		}
	}
	return b.String()
}

// normalizeTitle deja el texto en minúsculas, sin diacríticos y con un solo
// espacio entre palabras.
func normalizeTitle(s string) string {
	lower := strings.ToLower(s)
	var b strings.Builder
	for _, r := range lower {
		switch r {
		case 'á', 'à', 'â':
			r = 'a'
		case 'é', 'è', 'ê':
			r = 'e'
		case 'í', 'ì', 'î':
			r = 'i'
		case 'ó', 'ò', 'ô':
			r = 'o'
		case 'ú', 'ù', 'û', 'ü':
			r = 'u'
		case 'ñ':
			r = 'n'
		case 'ç':
			r = 'c'
		}
		if isLetterOrDigit(r) {
			b.WriteRune(r)
		} else {
			b.WriteByte(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func isLetterOrDigit(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || (r >= 'A' && r <= 'Z')
}
