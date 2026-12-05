package logos

import (
	"reflect"
	"testing"
)

func TestJuntarSinRepetidos(t *testing.T) {
	got := JuntarSinRepetidos(
		[]string{"a", "b", ""},
		[]string{"b", "c"},
		nil,
		[]string{"c", "d"},
	)
	quiero := []string{"a", "b", "c", "d"}
	if !reflect.DeepEqual(got, quiero) {
		t.Fatalf("JuntarSinRepetidos = %v, quería %v", got, quiero)
	}
	if vacia := JuntarSinRepetidos(nil); vacia == nil {
		t.Error("JuntarSinRepetidos(nil) devolvió nil, quería lista vacía")
	}
}
