package exportar

import (
	"strconv"
	"strings"
	"testing"
)

// TestDisposicionAdjuntoCasos recorre la cabecera: acentos y comillas para los
// clientes viejos, la normalización NFD, el Hangul, los emojis, los controles y
// los caracteres que sobran en filename*.
func TestDisposicionAdjuntoCasos(t *testing.T) {
	casos := map[string]string{
		"Canción ñ.zip":        `attachment; filename="Cancion n.zip"; filename*=UTF-8''Canci%C3%B3n%20%C3%B1.zip`,
		"Canción (2019)*'.zip": `attachment; filename="Cancion (2019)*'.zip"; filename*=UTF-8''Canci%C3%B3n%20%282019%29%2A%27.zip`,
		"\u212B.zip":           `attachment; filename="A.zip"; filename*=UTF-8''%E2%84%AB.zip`,
		"\uAC00":               `attachment; filename="__"; filename*=UTF-8''%EA%B0%80`,
		"\uAC01":               `attachment; filename="___"; filename*=UTF-8''%EA%B0%81`,
		"\uD7A3":               `attachment; filename="___"; filename*=UTF-8''%ED%9E%A3`,
		"\U0001F600":           `attachment; filename="__"; filename*=UTF-8''%F0%9F%98%80`,
		"\u0301":               `attachment; filename=""; filename*=UTF-8''%CC%81`,
		"a\u0301\u0327":        `attachment; filename="a"; filename*=UTF-8''a%CC%81%CC%A7`,
		"\u0085":               `attachment; filename="_"; filename*=UTF-8''%C2%85`,
		"\u00A0":               `attachment; filename="_"; filename*=UTF-8''%C2%A0`,
		"\u007F":               `attachment; filename="_"; filename*=UTF-8''%7F`,
		`"`:                    `attachment; filename="_"; filename*=UTF-8''%22`,
		`\`:                    `attachment; filename="_"; filename*=UTF-8''%5C`,
		"~":                    `attachment; filename="~"; filename*=UTF-8''~`,
		"\u1FEF":               "attachment; filename=\"`\"; filename*=UTF-8''%E1%BF%AF",
		"\u037E":               `attachment; filename=";"; filename*=UTF-8''%CD%BE`,
		"":                     `attachment; filename=""; filename*=UTF-8''`,
	}
	for nombre, esperado := range casos {
		if obtenido := DisposicionAdjunto(nombre); obtenido != esperado {
			t.Errorf("DisposicionAdjunto(%q) = %q, se esperaba %q", nombre, obtenido, esperado)
		}
	}
}

// TestDisposicionDescomposiciones comprueba que cada punto de la tabla deja en
// el filename= de DisposicionAdjunto exactamente su valor.
func TestDisposicionDescomposiciones(t *testing.T) {
	v := leerVectores(t)
	for clave, texto := range v.Descomposiciones {
		punto, err := strconv.ParseUint(clave, 16, 32)
		if err != nil {
			t.Fatalf("la clave %q de descomposiciones no es hexadecimal: %v", clave, err)
		}
		prefijo := `attachment; filename="` + texto + `"; filename*=UTF-8''`
		if obtenido := DisposicionAdjunto(string(rune(punto))); !strings.HasPrefix(obtenido, prefijo) {
			t.Errorf("DisposicionAdjunto(%U) = %q, se esperaba que empezara por %q", rune(punto), obtenido, prefijo)
		}
	}
}
