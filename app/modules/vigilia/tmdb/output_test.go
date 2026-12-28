package tmdb

import (
	"strings"
	"testing"
)

func TestBuildTSVSanitizes(t *testing.T) {
	creditos := string(buildCreditosTSV([]creditRow{{
		title:  "tt1",
		person: 7,
		role:   "actor",
		ord:    3,
		part:   "A\tB\nC\rD",
		extra:  1,
	}}))
	lines := strings.Split(strings.TrimSuffix(creditos, "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("líneas de creditos.tsv = %d: %q", len(lines), creditos)
	}
	fields := strings.Split(lines[1], "\t")
	if len(fields) != 6 {
		t.Fatalf("campos de la fila = %d: %q", len(fields), lines[1])
	}
	if fields[4] != "A B C D" {
		t.Fatalf("part = %q", fields[4])
	}

	personas := string(buildPersonasTSV([]personRow{{
		id:    5,
		imdb:  "nm1",
		name:  "Nombre\tcon\nsaltos",
		photo: "tmdb-x",
	}}))
	plines := strings.Split(strings.TrimSuffix(personas, "\n"), "\n")
	if len(plines) != 2 {
		t.Fatalf("líneas de personas.tsv = %d", len(plines))
	}
	pfields := strings.Split(plines[1], "\t")
	if len(pfields) != 4 || pfields[2] != "Nombre con saltos" {
		t.Fatalf("fila de personas = %v", pfields)
	}

	titulos := string(buildTitulosTSV([]string{"tt1", "tt2"}))
	if titulos != "title\ntt1\ntt2\n" {
		t.Fatalf("titulos.tsv = %q", titulos)
	}
}

func TestFingerprintOrder(t *testing.T) {
	a := fingerprintOf([]byte("a"), []byte("b"), []byte("c"))
	b := fingerprintOf([]byte("ab"), []byte(""), []byte("c"))
	if a != b {
		t.Fatalf("la huella debe ser sha256 de la concatenación: %s != %s", a, b)
	}
	c := fingerprintOf([]byte("c"), []byte("b"), []byte("a"))
	if a == c {
		t.Fatal("la huella debe depender del orden")
	}
}
