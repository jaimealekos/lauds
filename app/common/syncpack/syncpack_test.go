package syncpack

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"testing"
)

func TestBucketCount(t *testing.T) {
	for _, tc := range []struct {
		rows, chunkRows, want int
	}{
		{0, 2, 1},
		{1, 2, 1},
		{2, 2, 1},
		{3, 2, 2},
		{9, 4, 3},
	} {
		if got := BucketCount(tc.rows, tc.chunkRows); got != tc.want {
			t.Errorf("BucketCount(%d, %d) = %d, se esperaba %d", tc.rows, tc.chunkRows, got, tc.want)
		}
	}
}

func TestBuildKeyedFamilySortsAndPackages(t *testing.T) {
	keys := []string{"b", "a", "c", "d"}
	chunks := map[string][]byte{}
	var hashes []string
	refs, err := BuildKeyedFamily(
		"demo", []string{"key"}, len(keys), 2,
		func(i int) string { return keys[i] },
		func(i, j int) bool { return keys[i] < keys[j] },
		func(i int) []any { return []any{keys[i]} },
		chunks, &hashes,
	)
	if err != nil {
		t.Fatalf("BuildKeyedFamily: %v", err)
	}
	if len(refs) != 2 || len(hashes) != 2 || len(chunks) != 2 {
		t.Fatalf("refs/hashes/chunks = %d/%d/%d, se esperaban 2", len(refs), len(hashes), len(chunks))
	}
	var seen []string
	for i, ref := range refs {
		if ref.Hash != hashes[i] {
			t.Errorf("ref %d: hash %q != %q", i, ref.Hash, hashes[i])
		}
		compressed := chunks[ref.Hash]
		zr, err := gzip.NewReader(bytes.NewReader(compressed))
		if err != nil {
			t.Fatalf("gzip: %v", err)
		}
		plain, err := io.ReadAll(zr)
		zr.Close()
		if err != nil {
			t.Fatalf("gunzip: %v", err)
		}
		var body packageBody
		if err := json.Unmarshal(plain, &body); err != nil {
			t.Fatalf("cuerpo no JSON: %v", err)
		}
		if body.Family != "demo" || body.Bucket != i || len(body.Rows) != ref.Rows {
			t.Errorf("cubo %d inesperado: %+v", i, body)
		}
		last := ""
		for _, row := range body.Rows {
			key := row[0].(string)
			if last != "" && last >= key {
				t.Errorf("cubo %d desordenado: %q >= %q", i, last, key)
			}
			last = key
			seen = append(seen, key)
		}
	}
	if len(seen) != len(keys) {
		t.Errorf("filas = %d, se esperaban %d", len(seen), len(keys))
	}
}
