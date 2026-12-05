package estatico

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

// TestCaminoTabla recorre los destinos del criterio de aceptación. La mayoría
// salen de new URL(destino, 'http://x').pathname de Node; los dos grupos
// comentados son los que difieren a propósito (camino opaco y host inválido).
func TestCaminoTabla(t *testing.T) {
	casos := []struct {
		destino  string
		esperado string
	}{
		{"/", "/"},
		{"/index.html", "/index.html"},
		{"/js/main.js?v=1", "/js/main.js"},
		{"/?app=windows", "/"},
		{"/index.html#x", "/index.html"},
		{"/#x?app=windows", "/"},
		{"/..", "/"},
		{"/../etc/passwd", "/etc/passwd"},
		{"/js/..", "/"},
		{"/js/../", "/"},
		{"/js/.", "/js/"},
		{"/js/./main.js", "/js/main.js"},
		{"/a//b", "/a//b"},
		{"/.//index.html", "//index.html"},
		{"/index.html/", "/index.html/"},
		{"/index.html/.", "/index.html/"},
		{"/%2e%2e/%2E%2e/etc/passwd", "/etc/passwd"},
		{"/js/.%2E/css/app.css", "/css/app.css"},
		{"/js/%2e/main.js", "/js/main.js"},
		{"/x/%2E%2E", "/"},
		{"/.%2e/", "/"},
		{"/..%2f..%2fetc/passwd", "/..%2f..%2fetc/passwd"},
		{"/%2e%2e%2f", "/%2e%2e%2f"},
		{"/...", "/..."},
		{"/a/..%2F", "/a/..%2F"},
		{"/js/main%2Ejs", "/js/main%2Ejs"},
		{"/%5C..%5Cx", "/%5C..%5Cx"},
		{`/..\..\windows\win.ini`, "/windows/win.ini"},
		{`/js\main.js`, "/js/main.js"},
		{`/js\..\index.html`, "/index.html"},
		{`/a\`, "/a/"},
		{"//evil.com/index.html", "/index.html"},
		{"///index.html", "/"},
		{`/\evil/js/main.js`, "/js/main.js"},
		{"//x", "/"},
		{"//x?app=windows", "/"},
		{"//a:b@h/p", "/p"},
		{`//x\index.html?app=windows`, "/index.html"},
		{"/C:/Windows/win.ini", "/C:/Windows/win.ini"},
		{"/%00", "/%00"},
		{"/ñ.txt", "/%C3%B1.txt"},
		{"/a\"b", "/a%22b"},
		{"/a<b>", "/a%3Cb%3E"},
		{"/a`b", "/a%60b"},
		{"/a{b}", "/a%7Bb%7D"},
		{"/a^b", "/a%5Eb"},
		{"/a|b", "/a|b"},
		{"/a'b", "/a'b"},
		{"*", "/*"},
		{"http://host/x/../y?app=windows", "/y"},
		{"HTTP://H/x", "/x"},
		{"https://h", "/"},
		{"http:h/x", "/h/x"},
		{"https:h/x", "/x"},
		{"http:", "/"},
		{"ws://h/index.html", "/index.html"},
		{"WSS://h/a/../b", "/b"},
		{"ftp://h/js/./main.js", "/js/main.js"},
		{"file:///index.html", "/index.html"},
		{"file://h", "/"},
		{"file://localhost/js/main.js", "/js/main.js"},
		{"file:////index.html", "//index.html"},
		{"file://C:/../index.html", "/C:/index.html"},
		{"file://C:", "/C:"},
		{"file:///C|/x", "/C:/x"},
		{"file:///c:/x/../..", "/c:/"},
		{"file:///h:12/..", "/h:12/"},
		{"file:///C|x/..", "/"},
		{`file://h/a\..\x`, "/x"},
		{"foo://h/a/../b", "/b"},
		{`foo://h/a\..\x`, `/a\..\x`},
		{"foo://h", ""},
		{"foo://h?app=windows", ""},
		{"foo://h/", "/"},
		{"foo:////x", "//x"},
		{"FOO://H/X", "/X"},
		{"foo:/x/../y", "/y"},
		{"c:/Windows/win.ini", "/Windows/win.ini"},
		{"a+b.c-d://h/%2e%2e/x", "/x"},
		// Camino opaco: new URL da "x" y "a/../b"; Node responde 400 antes.
		{"foo:x", "/x"},
		{"mailto:a/../b", "/b"},
		// new URL lanza y Node no responde.
		{"//", "/"},
		{"//@/", "/"},
		{"//a:99999/", "/"},
		{"//[::1/", "/"},
		{"wss://", "/"},
		{"https:", "/"},
		{"foo://a:b@h:99999/x", "/x"},
	}
	for _, caso := range casos {
		peticion := httptest.NewRequest("GET", caso.destino, nil)
		if obtenido := Camino(peticion); obtenido != caso.esperado {
			t.Errorf("Camino(%q) = %q, se esperaba %q", caso.destino, obtenido, caso.esperado)
		}
	}
}

// TestCaminoSinRequestURI cubre el paso 1: una petición hecha a mano no trae
// RequestURI y Camino usa su URL.
func TestCaminoSinRequestURI(t *testing.T) {
	peticion, err := http.NewRequest("GET", "http://h/a/./b/../c?app=windows", nil)
	if err != nil {
		t.Fatalf("no se pudo construir la petición: %v", err)
	}
	peticion.RequestURI = ""
	if obtenido := Camino(peticion); obtenido != "/a/c" {
		t.Errorf("Camino(%q) = %q, se esperaba %q", peticion.URL.String(), obtenido, "/a/c")
	}

	aMano := &http.Request{Method: "GET", URL: &url.URL{Path: "/js/../index.html"}}
	if obtenido := Camino(aMano); obtenido != "/index.html" {
		t.Errorf("Camino(a mano) = %q, se esperaba %q", obtenido, "/index.html")
	}
}
