// La marca de la app de Windows en la página servida.
//
// WebView2 manda el mismo User-Agent que Edge, así que el servidor no puede
// distinguir la app de Windows mirando la petición. La carcasa pone el marcador
// en la URL (`?app=windows`) y el servidor decide: cuando sirve `index.html` con
// ese parámetro devuelve una variante con `data-app="windows"` en `<body>`, y
// la web pinta los tres botones de ventana solo si ve esa marca.
//
// Las dos funciones son puras, sin red ni disco, para poder probarlas sin
// arrancar el servidor: `EsAppWindows` mira la consulta y `MarcarHtml` reescribe
// el HTML. Porta server/carcasa.js.
package carcasa

import (
	"errors"
	"regexp"
	"strings"

	"lauds/modules/lauds/servidor/js"
)

// MensajeSinBody es el error de MarcarHtml, literal de carcasa.js.
const MensajeSinBody = "No se encontró la etiqueta <body en index.html: el marcado ha cambiado de forma, revisa el índice"

// etiquetaBody es /<body[\s>]/i de JavaScript. La clase de espacio se escribe
// con la de js, porque el \s de Go es solo ASCII y no incluye U+000B.
var etiquetaBody = regexp.MustCompile(`(?i)<body(?:` + js.ClaseEspacio + `|>)`)

// EsAppWindows equivale a esAppWindows(new URL(req.url).searchParams), con
// consulta = r.URL.RawQuery (lo de después de «?», sin él): true solo si el
// primer par `app` vale exactamente `windows`. Se analiza con las reglas del
// application/x-www-form-urlencoded del estándar WHATWG y no con
// url.ParseQuery, que descarta los pares con escapes inválidos y cambiaría cuál
// es el primer `app`.
func EsAppWindows(consulta string) bool {
	for _, trozo := range strings.Split(consulta, "&") {
		if trozo == "" {
			continue
		}
		nombre, valor := trozo, ""
		if i := strings.IndexByte(trozo, '='); i >= 0 {
			nombre, valor = trozo[:i], trozo[i+1:]
		}
		if desescapar(nombre) != "app" {
			continue
		}
		return desescapar(valor) == "windows"
	}
	return false
}

// MarcarHtml equivale a marcarHtml(html): pone data-app="windows" en la primera
// etiqueta <body del HTML. Si no la encuentra devuelve "" y el error de
// MensajeSinBody: que index.html haya cambiado de forma es un fallo de
// programación, y callarlo dejaría a la app de Windows sin botones sin decir
// por qué.
func MarcarHtml(html string) (string, error) {
	coincidencia := etiquetaBody.FindStringIndex(html)
	if coincidencia == nil {
		return "", errors.New(MensajeSinBody)
	}
	// El regexp casa también el espacio o el `>` que sigue a `<body`; de la
	// coincidencia solo se sustituyen los cinco bytes de la etiqueta, que es lo
	// que hace el `replace` de JavaScript con su lookahead.
	return html[:coincidencia[0]] + `<body data-app="windows"` + html[coincidencia[0]+len("<body"):], nil
}

// desescapar aplica el paso 3 del contrato: cada `+` pasa a ser un espacio y
// cada `%` seguido de dos cifras hexadecimales pasa a ser ese byte; cualquier
// otro `%` se queda como está.
func desescapar(s string) string {
	if !strings.ContainsAny(s, "+%") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '+':
			b.WriteByte(' ')
		case c == '%' && i+2 < len(s) && esHex(s[i+1]) && esHex(s[i+2]):
			b.WriteByte(hexValor(s[i+1])<<4 | hexValor(s[i+2]))
			i += 2
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// esHex indica si el byte es una cifra hexadecimal, en mayúscula o minúscula.
func esHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

// hexValor devuelve el valor de una cifra hexadecimal; no se llama con otra cosa.
func hexValor(c byte) byte {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10
	default:
		return c - 'A' + 10
	}
}
