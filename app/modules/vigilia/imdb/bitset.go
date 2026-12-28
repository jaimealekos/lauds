package imdb

import "fmt"

// bitset es un conjunto de ids numéricos que crece según el id más alto.
type bitset struct {
	words []uint64
}

func (b *bitset) Set(id uint64) error {
	if id >= maxIDValue {
		return fmt.Errorf("id %d fuera de rango (máximo permitido: menor que %d)", id, maxIDValue)
	}
	idx := int(id >> 6)
	if idx >= len(b.words) {
		newLen := idx + 1
		if newLen > cap(b.words) {
			newCap := cap(b.words) * 2
			if newCap < newLen {
				newCap = newLen
			}
			if newCap < 16 {
				newCap = 16
			}
			grown := make([]uint64, newLen, newCap)
			copy(grown, b.words)
			b.words = grown
		} else {
			b.words = b.words[:newLen]
		}
	}
	b.words[idx] |= uint64(1) << (id & 63)
	return nil
}

func (b *bitset) Has(id uint64) bool {
	idx := id >> 6
	if idx >= uint64(len(b.words)) {
		return false
	}
	return b.words[idx]&(uint64(1)<<(id&63)) != 0
}
