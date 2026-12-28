package health

import "testing"

func TestParsePathExamples(t *testing.T) {
	cases := []struct {
		name string
		path string
		want Parsed
	}{
		{
			name: "como la espuma",
			path: `/x/PELIS/ESP/2017/Como la espuma (2017) [tmdbid=456280] 1080p AC3 2ch (h264) (3,59 G)/Como la espuma (2017) [tmdbid=456280] 1080p AC3 2ch (h264) (3,59 G).mp4`,
			want: Parsed{Title: "Como la espuma", Year: 2017, TMDB: "456280"},
		},
		{
			name: "the woman next door",
			path: `/x/PELIS/NONESP/1981/The.Woman.Next.Door.1981.FRENCH.1080p.BluRay.x265-VXT/The Woman Next Door (1981).mp4`,
			want: Parsed{Title: "The Woman Next Door", Year: 1981},
		},
		{
			name: "vice",
			path: `/x/PELIS/NONESP/2022/Vice (2022)/Vice.mkv`,
			want: Parsed{Title: "Vice", Year: 2022},
		},
		{
			name: "fados",
			path: `/x/DOCUS/Fados (2007)/Fados.[2007.Carlos.Saura,Chico.Buarque].mkv`,
			want: Parsed{Title: "Fados", Year: 2007},
		},
		{
			name: "dos monjes",
			path: `/x/PELIS/ESP/1934/Dos Monjes (1934) [Ed. Criterion][BDRip 1080p AVC ES FLAC 1.0][HDO]/Dos Monjes (1934) [Ed. Criterion].mp4`,
			want: Parsed{Title: "Dos Monjes", Year: 1934},
		},
		{
			name: "sin año",
			path: `/x/PELIS/Alien/Alien.mkv`,
			want: Parsed{Title: "Alien"},
		},
		{
			name: "sin nada aprovechable",
			path: `/x/[].mkv`,
			want: Parsed{},
		},
		{
			name: "ids en fila",
			path: `/x/Una pelicula (2020) tt1234567/tmdb-42.mkv`,
			want: Parsed{Title: "Una pelicula", Year: 2020, TMDB: "42", IMDB: "tt1234567"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ParsePath(tc.path)
			if got != tc.want {
				t.Fatalf("ParsePath(%q) = %+v, quiero %+v", tc.path, got, tc.want)
			}
		})
	}
}

func TestNormalizeTitle(t *testing.T) {
	if got, want := normalizeTitle("El Bebé  Conductor: ¡Ñandú!"), "el bebe conductor nandu"; got != want {
		t.Fatalf("normalizeTitle = %q, quiero %q", got, want)
	}
}
