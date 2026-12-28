package imdb

import (
	"reflect"
	"testing"
)

func TestNormalize(t *testing.T) {
	cases := map[string]string{
		"Pedro Almodóvar":             "pedro almodovar",
		"  Björk  Guðmundsdóttir":     "bjork gudmundsdottir",
		"Jean-Luc Godard":             "jean luc godard",
		"Straße Æon Œuvre Łódź Đorđe": "strasse aeon oeuvre lodz dorde",
		"  ¿Quién?  ¡Niño, 42%!  ":    "quien nino 42",
		"ÀÉÎÕÜ ÇÑ":                    "aeiou cn",
		"":                            "",
		"---":                         "",
		"Œuvre":                       "oeuvre",
		"İstanbul":                    "istanbul",
		"combining e\u0301":           "combining e",
	}
	for in, want := range cases {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, quiero %q", in, got, want)
		}
	}
}

func TestWords(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"Jean-Luc Godard", []string{"jean", "luc", "godard"}},
		{"J. Doe", []string{"doe"}},
		{"Doe Doe de j.", []string{"doe", "de"}},
		{"  Ana María  Ana  ", []string{"ana", "maria"}},
		{"", []string{}},
		{"a b c", []string{}},
	}
	for _, tc := range cases {
		got := Words(tc.in)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("Words(%q) = %v, quiero %v", tc.in, got, tc.want)
		}
	}
}
