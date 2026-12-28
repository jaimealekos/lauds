package tmdb

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLibraryMovies(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "items.jsonl")
	content := strings.Join([]string{
		`{"id":"a","kind":"movie","external_ids":{"tmdb":"200","imdb":"tt0000002"}}`,
		`{"id":"b","kind":"movie","external_ids":{"full":"x","imdb":"tt0000099"}}`,
		`{"id":"c","kind":"show","external_ids":{"tmdb":"300","imdb":"tt0000003"}}`,
		`{"id":"d","kind":"movie","external_ids":{"tmdb":"100","imdb":"tt0000001"}}`,
		`{"id":"e","kind":"movie","external_ids":{"tmdb":"100","imdb":"tt0000004"}}`,
		`{"id":"f","kind":"movie","external_ids":{"tmdb":"400","imdb":"ttabc"}}`,
		`{"id":"g","kind":"movie","external_ids":{"tmdb":"0","imdb":"tt0000005"}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	movies, err := LibraryMovies(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(movies) != 2 {
		t.Fatalf("películas = %+v, quiero 2", movies)
	}
	if movies[0] != (Movie{TMDb: 100, IMDb: "tt0000001"}) || movies[1] != (Movie{TMDb: 200, IMDb: "tt0000002"}) {
		t.Fatalf("películas = %+v", movies)
	}
}

func TestLibraryMoviesDedupIMDb(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "items.jsonl")
	content := strings.Join([]string{
		`{"id":"a","kind":"movie","external_ids":{"tmdb":"222","imdb":"tt0133093"}}`,
		`{"id":"b","kind":"movie","external_ids":{"tmdb":"111","imdb":"tt0133093"}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	movies, err := LibraryMovies(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(movies) != 1 || movies[0] != (Movie{TMDb: 111, IMDb: "tt0133093"}) {
		t.Fatalf("películas = %+v; se esperaba solo la de menor TMDb", movies)
	}
}

func TestLibraryMoviesBrokenLine(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "items.jsonl")
	content := `{"id":"a","kind":"movie","external_ids":{"tmdb":"1","imdb":"tt0000001"}}` + "\n" +
		`{roto` + "\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := LibraryMovies(path)
	if err == nil {
		t.Fatal("quería error por línea rota")
	}
	if !strings.Contains(err.Error(), "línea 2") {
		t.Fatalf("el error no dice la línea: %v", err)
	}
}

func TestIsExtra(t *testing.T) {
	cases := map[string]bool{
		"Party Guest (uncredited)": true,
		"Extra":                    true,
		"Extras":                   true,
		"Extra (uncredited)":       true,
		"Sin acreditar":            true,
		"Background":               true,
		"Extraterrestrial":         false,
		"Alfredo":                  false,
		"":                         false,
		"Extraordinary Man":        false,
	}
	for input, want := range cases {
		if got := IsExtra(input); got != want {
			t.Errorf("IsExtra(%q) = %v, quiero %v", input, got, want)
		}
	}
}

func TestProfileFile(t *testing.T) {
	cases := map[string]string{
		"/abc123.jpg": "abc123",
		"abc123.jpg":  "abc123",
		"/x.png":      "",
		"/x.jpg?a=b":  "",
		"/../x.jpg":   "",
		"/a/b.jpg":    "",
		"/a_b.jpg":    "",
		"/.jpg":       "",
		"":            "",
	}
	for in, want := range cases {
		got, ok := profileFile(in)
		if got != want || ok != (want != "") {
			t.Errorf("profileFile(%q) = %q, %v; quiero %q", in, got, ok, want)
		}
	}
}
