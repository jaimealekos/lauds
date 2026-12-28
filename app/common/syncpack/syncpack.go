// Formato genérico de los paquetes de sincronización: filas troceadas en
// paquetes JSON comprimidos con su hash, y extensiones que publican otros
// módulos en el manifiesto.
package syncpack

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"sort"
)

const gzipLevel = 6

// Extension es una parte del manifiesto y sus paquetes que publica un módulo.
type Extension struct {
	Doc    any               // va al manifiesto bajo la clave name (hoy "cine")
	Hashes []string          // entran en el cálculo de la versión, en el mismo lugar que hoy los de cine
	Chunks map[string][]byte // paquetes servidos por /api/biblioteca/sync/chunk/<hash>
}

// ChunkRef referencia un paquete por su hash y su número de filas.
type ChunkRef struct {
	Hash string `json:"hash"`
	Rows int    `json:"rows"`
}

type packageBody struct {
	Family  string   `json:"family"`
	Library string   `json:"library"`
	Bucket  int      `json:"bucket"`
	Cols    []string `json:"cols"`
	Rows    [][]any  `json:"rows"`
}

// BucketCount devuelve el número de paquetes para rows filas con chunkRows
// filas objetivo; siempre al menos uno.
func BucketCount(rows, chunkRows int) int {
	n := (rows + chunkRows - 1) / chunkRows
	if n < 1 {
		n = 1
	}
	return n
}

// AddPackage serializa un paquete, guarda su versión comprimida en chunks,
// añade su hash a hashes y devuelve la referencia del manifiesto.
func AddPackage(
	family, library string,
	bucket int,
	cols []string,
	rows [][]any,
	chunks map[string][]byte,
	hashes *[]string,
) (ChunkRef, error) {
	body, err := json.Marshal(packageBody{
		Family:  family,
		Library: library,
		Bucket:  bucket,
		Cols:    cols,
		Rows:    rows,
	})
	if err != nil {
		return ChunkRef{}, fmt.Errorf("syncpack: empaquetando %s de %s: %w", family, library, err)
	}
	hash := sha256Hex(body)
	compressed, err := Gzip(body)
	if err != nil {
		return ChunkRef{}, err
	}
	chunks[hash] = compressed
	*hashes = append(*hashes, hash)
	return ChunkRef{Hash: hash, Rows: len(rows)}, nil
}

// BuildKeyedFamily reparte count filas en cubos por keyOf, ordena cada cubo
// con less y empaqueta las filas que devuelve rowOf.
func BuildKeyedFamily(
	family string,
	cols []string,
	count int,
	chunkRows int,
	keyOf func(int) string,
	less func(i, j int) bool,
	rowOf func(int) []any,
	chunks map[string][]byte,
	hashes *[]string,
) ([]ChunkRef, error) {
	n := BucketCount(count, chunkRows)
	buckets := make([][]int, n)
	for i := 0; i < count; i++ {
		bucket := int(FNV32a(keyOf(i)) % uint32(n))
		buckets[bucket] = append(buckets[bucket], i)
	}
	refs := make([]ChunkRef, 0, n)
	for k := 0; k < n; k++ {
		indices := buckets[k]
		sort.SliceStable(indices, func(a, b int) bool {
			return less(indices[a], indices[b])
		})
		values := make([][]any, len(indices))
		for pos, idx := range indices {
			values[pos] = rowOf(idx)
		}
		ref, err := AddPackage(family, "", k, cols, values, chunks, hashes)
		if err != nil {
			return nil, err
		}
		refs = append(refs, ref)
	}
	return refs, nil
}

// Gzip comprime data con el nivel fijado para los paquetes.
func Gzip(data []byte) ([]byte, error) {
	var buf bytes.Buffer
	writer, err := gzip.NewWriterLevel(&buf, gzipLevel)
	if err != nil {
		return nil, fmt.Errorf("syncpack: gzip nivel %d: %w", gzipLevel, err)
	}
	if _, err := writer.Write(data); err != nil {
		return nil, fmt.Errorf("syncpack: comprimiendo paquete: %w", err)
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("syncpack: cerrando gzip: %w", err)
	}
	return buf.Bytes(), nil
}

// FNV32a devuelve el hash FNV-1a de 32 bits de s, usado para repartir filas
// en cubos de forma determinista.
func FNV32a(s string) uint32 {
	h := fnv.New32a()
	h.Write([]byte(s))
	return h.Sum32()
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
