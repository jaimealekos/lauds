package imdb

import (
	"strings"
	"testing"
)

func TestBitset(t *testing.T) {
	var b bitset
	if b.Has(0) || b.Has(100) {
		t.Fatal("un conjunto vacío no debe tener ids")
	}
	ids := []uint64{0, 1, 63, 64, 65, 1000, 10000000}
	for _, id := range ids {
		if err := b.Set(id); err != nil {
			t.Fatalf("Set(%d): %v", id, err)
		}
	}
	for _, id := range ids {
		if !b.Has(id) {
			t.Errorf("falta el id %d", id)
		}
	}
	if b.Has(2) || b.Has(62) || b.Has(999) || b.Has(10000001) {
		t.Error("presencia inesperada de un id")
	}
}

func TestBitsetRejectsHugeID(t *testing.T) {
	var b bitset
	if err := b.Set(99999999999); err == nil {
		t.Fatal("se esperaba error por id enorme")
	}
	if len(b.words) != 0 {
		t.Fatalf("el bitset reservó %d palabras con un id rechazado", len(b.words))
	}
	if err := b.Set(maxIDValue - 1); err != nil {
		t.Fatalf("Set(maxIDValue-1): %v", err)
	}
	if err := b.Set(maxIDValue); err == nil {
		t.Fatal("se esperaba error en el tope")
	}
}

func TestParseIDRejectsHugeID(t *testing.T) {
	if _, _, err := parseID("tt99999999999", "tt"); err == nil {
		t.Fatal("se esperaba error por id enorme")
	} else if !strings.Contains(err.Error(), "tt99999999999") {
		t.Errorf("el error no lleva el valor: %v", err)
	}
}
