package listas

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"lauds/modules/lauds/servidor/fallo"
)

func TestParametro(t *testing.T) {
	casos := []struct {
		consulta string
		esperado string
	}{
		{"url=a&url=b", "a"},
		// El contrato espera «x», pero Node (URLSearchParams) no parte por «;»:
		// esta consulta es un solo par «a=1;url=x» y buscar «url» da null. El
		// servidor Node del commit 37ba733 hace lo mismo, y los contratos de
		// servidor-medios y servidor-colecciones también parten solo por «&».
		{"a=1;url=x", ""},
		{"url=http%3A%2F%2Fx%2Fy", "http://x/y"},
		{"url=a+b%20c", "a b c"},
		{"url=%ZZ", "%ZZ"},
		{"url=%e2%82%ac", "€"},
		{"url=%FF", "\uFFFD"},
		{"url", ""},
		{"u%72l=x", "x"},
		{"", ""},
		{"otro=x", ""},
		{"&&", ""},
		{"URL=x", ""},
	}
	for _, caso := range casos {
		if got := parametro(caso.consulta, "url"); got != caso.esperado {
			t.Errorf("parametro(%q, \"url\") = %q; se esperaba %q", caso.consulta, got, caso.esperado)
		}
	}
}

func TestUriDePistas(t *testing.T) {
	const prefijo = "server://maquina-1/com.plexapp.plugins.library/library/metadata/"
	if got := uriDePistas("maquina-1", nil); got != prefijo {
		t.Errorf("uriDePistas con nil = %q; se esperaba %q", got, prefijo)
	}
	if got := uriDePistas("maquina-1", []*int64{}); got != prefijo {
		t.Errorf("uriDePistas con lista vacía = %q; se esperaba %q", got, prefijo)
	}
	diez := int64(10)
	veinte := int64(20)
	if got := uriDePistas("maquina-1", []*int64{&diez, nil, &veinte}); got != prefijo+"10,,20" {
		t.Errorf("uriDePistas con nil en medio = %q; se esperaba %q", got, prefijo+"10,,20")
	}
}

func TestLeerObjeto(t *testing.T) {
	leer := func(cuerpo string) (*cuerpoCrear, error) {
		r := httptest.NewRequest("POST", "/", strings.NewReader(cuerpo))
		var c cuerpoCrear
		return &c, leerObjeto(r, &c)
	}

	for _, cuerpo := range []string{"", "{}"} {
		c, err := leer(cuerpo)
		if err != nil {
			t.Errorf("leerObjeto(%q) devolvió %v; se esperaba nil", cuerpo, err)
			continue
		}
		if c.Title != "" || c.Keys != nil {
			t.Errorf("leerObjeto(%q) rellenó %+v; se esperaba la estructura a cero", cuerpo, c)
		}
	}

	c, err := leer(`{"title":"a","keys":[1,null]}`)
	if err != nil {
		t.Fatalf("leerObjeto lleno devolvió %v", err)
	}
	if c.Title != "a" || len(c.Keys) != 2 || c.Keys[0] == nil || *c.Keys[0] != 1 || c.Keys[1] != nil {
		t.Errorf("leerObjeto lleno dio %+v", c)
	}

	if c, err = leer(" {\"title\":\"a\"} "); err != nil || c.Title != "a" {
		t.Errorf("leerObjeto con espacios dio %+v, %v", c, err)
	}

	for _, cuerpo := range []string{"null", "[]", "5", `"x"`, "true", "{", `{"title":5}`, `{"keys":[1.5]}`} {
		if _, err := leer(cuerpo); err == nil {
			t.Errorf("leerObjeto(%q) = nil; se esperaba 400", cuerpo)
		} else {
			var propio *fallo.Error
			if !errors.As(err, &propio) || propio.Estado != 400 || propio.Mensaje != "JSON inválido" {
				t.Errorf("leerObjeto(%q) = %v; se esperaba 400 «JSON inválido»", cuerpo, err)
			}
		}
	}

	grande := strings.Repeat("a", 5*1024*1024+1)
	r := httptest.NewRequest("POST", "/", strings.NewReader(grande))
	var c2 cuerpoCrear
	if err := leerObjeto(r, &c2); err == nil {
		t.Fatal("leerObjeto con 5 MB y un byte = nil; se esperaba 413")
	} else {
		var propio *fallo.Error
		if !errors.As(err, &propio) || propio.Estado != 413 || propio.Mensaje != "Cuerpo demasiado grande" {
			t.Errorf("leerObjeto grande = %v; se esperaba 413 «Cuerpo demasiado grande»", err)
		}
	}
}
