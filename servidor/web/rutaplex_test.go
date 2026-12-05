package web

import "testing"

func TestRutaPlexSegura(t *testing.T) {
	seguras := []string{"/library/metadata/1/thumb/2"}
	for _, p := range seguras {
		if !RutaPlexSegura(p) {
			t.Fatalf("RutaPlexSegura(%q) = false, se esperaba true", p)
		}
	}
	inseguras := []string{"", "library/x", "//otro/x", "/a/../b", `/a\b`}
	for _, p := range inseguras {
		if RutaPlexSegura(p) {
			t.Fatalf("RutaPlexSegura(%q) = true, se esperaba false", p)
		}
	}
}
