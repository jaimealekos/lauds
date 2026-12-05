package colecciones

import "testing"

func TestParametro(t *testing.T) {
	casos := []struct {
		consulta string
		esperado string
	}{
		{"url=/a;b", "/a;b"},
		{"url=/a%zz", "/a%zz"},
		{"url=/a%", "/a%"},
		{"url=/a%2", "/a%2"},
		{"url=/a%%41", "/a%A"},
		{"url=/a+b", "/a b"},
		{"url=%2Fa%2fb", "/a/b"},
		{"url=/a=b", "/a=b"},
		{"url", ""},
		{"url=", ""},
		{"&&url=/x", "/x"},
		{"x=1&url=/a&url=/b", "/a"},
		{"%75rl=/x", "/x"},
		{"url%3D=/x", ""},
		{"url+=/x", ""},
		{"URL=/x", ""},
		{"", ""},
	}
	for _, caso := range casos {
		if got := parametro(caso.consulta, "url"); got != caso.esperado {
			t.Errorf("parametro(%q, \"url\") = %q; se esperaba %q", caso.consulta, got, caso.esperado)
		}
	}
}

func TestSeccionDe(t *testing.T) {
	casos := []struct {
		consulta string
		esperado string
		falla    bool
	}{
		{"section=5", "5", false},
		{"section=%205", "5", false},
		{"section=+5", "5", false},
		{"section=%2B5", "5", false},
		{"section=5abc", "5", false},
		{"section=5.9", "5", false},
		{"section=1e3", "1", false},
		{"section=5%ZZ", "5", false},
		{"section=-3", "-3", false},
		{"x=1&section=7&y=2", "7", false},
		{"section=abc&section=5", "", true},
		{"", "", true},
		{"section=", "", true},
		{"section=0", "", true},
		{"section=-0", "", true},
		{"section=00", "", true},
		{"section=abc", "", true},
		{"section=0x10", "", true},
		{"section=%ZZ5", "", true},
		{"SECTION=5", "", true},
	}
	for _, caso := range casos {
		got, err := seccionDe(caso.consulta)
		if caso.falla {
			if err == nil {
				t.Errorf("seccionDe(%q) = %q; se esperaba 400", caso.consulta, got)
				continue
			}
			if err.Error() != "Falta la sección" {
				t.Errorf("seccionDe(%q) = %q; se esperaba «Falta la sección»", caso.consulta, err.Error())
			}
			continue
		}
		if err != nil {
			t.Errorf("seccionDe(%q) devolvió %v; se esperaba %q", caso.consulta, err, caso.esperado)
			continue
		}
		if got != caso.esperado {
			t.Errorf("seccionDe(%q) = %q; se esperaba %q", caso.consulta, got, caso.esperado)
		}
	}
}

func TestUriDeAlbumes(t *testing.T) {
	prefijo := "server://maquina-1/com.plexapp.plugins.library/library/metadata/"
	casos := []struct {
		nombre   string
		claves   []*int64
		esperado string
	}{
		{"dos claves", []*int64{p(10), p(20)}, prefijo + "10,20"},
		{"con un nil en medio", []*int64{p(10), nil, p(20)}, prefijo + "10,,20"},
		{"solo un nil", []*int64{nil}, prefijo},
		{"lista nil", nil, prefijo},
		{"lista vacía", []*int64{}, prefijo},
		{"negativa", []*int64{p(-1)}, prefijo + "-1"},
	}
	for _, caso := range casos {
		if got := uriDeAlbumes("maquina-1", caso.claves); got != caso.esperado {
			t.Errorf("%s: uriDeAlbumes = %q; se esperaba %q", caso.nombre, got, caso.esperado)
		}
	}

	if got := uriDeAlbumes("", []*int64{p(10)}); got != "server:///com.plexapp.plugins.library/library/metadata/10" {
		t.Errorf("con machineID vacío, uriDeAlbumes = %q", got)
	}
}
