package estatico

import (
	"net/http"
	"strings"
)

// Camino equivale a new URL(req.url, 'http://x').pathname del manejador
// principal de server.js: el camino de la petición sin consulta, fragmento ni
// autoridad, con las barras invertidas cambiadas por «/» en los esquemas
// especiales y los segmentos «.» y «..» (también escritos con «%2e») resueltos.
// Nunca descodifica los escapes «%XX». main se lo pasa a Servir.
//
// Un esquema no especial (foo://h) se resuelve como camino opaco: el
// analizador real nunca llega ahí porque net/http solo deja pasar destinos
// absolutos y el de Node habría respondido 400. Se porta igual para no mirar el
// destino con reglas distintas que el resto de la casa.
func Camino(r *http.Request) string {
	ruta, _ := trocear(destino(r))
	esquema, resto := separarEsquema(ruta)
	if esEspecial(esquema) {
		resto = strings.ReplaceAll(resto, "\\", "/")
	}
	return caminoDe(esquema, resto)
}

// destino es el paso 1 de Camino: el destino tal como llegó en la línea de
// petición. Una petición construida a mano (http.NewRequest, un &http.Request)
// no lo trae, y entonces vale su URL.
func destino(r *http.Request) string {
	if r.RequestURI != "" {
		return r.RequestURI
	}
	return r.URL.RequestURI()
}

// trocear es el paso 2 de Camino: quita el fragmento (desde el primer «#») y
// separa la consulta (lo de después del primer «?», sin el «?»). Así «/?a#b?c»
// tiene la consulta «a».
func trocear(destino string) (ruta, consulta string) {
	if i := strings.IndexByte(destino, '#'); i >= 0 {
		destino = destino[:i]
	}
	if i := strings.IndexByte(destino, '?'); i >= 0 {
		return destino[:i], destino[i+1:]
	}
	return destino, ""
}

// separarEsquema es el paso 3 de Camino: una letra ASCII seguida de cero o más
// letras, cifras, «+», «-» o «.» y un «:» al final. El esquema sale en
// minúsculas y el resto es lo de después de los dos puntos.
func separarEsquema(ruta string) (esquema, resto string) {
	if ruta == "" || !esLetraASCII(ruta[0]) {
		return "", ruta
	}
	i := 1
	for i < len(ruta) && esCaracterDeEsquema(ruta[i]) {
		i++
	}
	if i < len(ruta) && ruta[i] == ':' {
		return strings.ToLower(ruta[:i]), ruta[i+1:]
	}
	return "", ruta
}

// caminoDe aplica los pasos 4 a 8 sobre el esquema ya separado. Devuelve el
// camino escapado, o «» para un esquema no especial sin resto (paso 5.4).
func caminoDe(esquema, resto string) string {
	// Paso 4: la autoridad solo la marca el «//» o los esquemas que siempre la
	// llevan. Las barras invertidas ya se cambiaron en Camino.
	if strings.HasPrefix(resto, "//") || esquema == "https" || esquema == "ws" ||
		esquema == "wss" || esquema == "ftp" {
		resto = quitarAutoridad(esquema, resto)
		if resto == "" {
			if !esEspecial(esquema) {
				return ""
			}
			resto = "/"
		}
	}

	// Paso 6: se antepone «/» a un resto que no empieza por «/», como «*».
	if !strings.HasPrefix(resto, "/") {
		resto = "/" + resto
	}

	// Paso 7: se resuelven los segmentos «.» y «..» sobre una pila.
	salida := make([]string, 0, strings.Count(resto, "/")+1)
	segmentos := strings.Split(resto[1:], "/")
	for i, segmento := range segmentos {
		ultimo := i == len(segmentos)-1
		switch {
		case esPuntoDoble(segmento):
			if len(salida) > 0 && !soloUnidadDeRaiz(esquema, salida) {
				salida = salida[:len(salida)-1]
			}
			if ultimo {
				salida = append(salida, "")
			}
		case esPuntoSimple(segmento):
			if ultimo {
				salida = append(salida, "")
			}
		case esquema == "file" && len(salida) == 0 && esLetraDeUnidad(segmento):
			salida = append(salida, segmento[:1]+":")
		default:
			salida = append(salida, segmento)
		}
	}

	// Paso 8: se escapan los bytes que el estándar WHATWG escapa en un camino.
	return escapar("/" + strings.Join(salida, "/"))
}

// quitarAutoridad es el paso 5 de caminoDe: quita las barras del principio,
// separa el host (que no se valida ni se usa) y, con «file», devuelve la
// unidad que el host pudiera llevar.
func quitarAutoridad(esquema, resto string) string {
	if esquema == "" || esquema == "http" || esquema == "https" ||
		esquema == "ws" || esquema == "wss" || esquema == "ftp" {
		resto = strings.TrimLeft(resto, "/")
	} else {
		// «file» y los esquemas no especiales: solo las dos primeras.
		if strings.HasPrefix(resto, "//") {
			resto = resto[2:]
		}
	}
	host, cola := resto, ""
	if i := strings.IndexByte(resto, '/'); i >= 0 {
		host, cola = resto[:i], resto[i:]
	}
	resto = cola
	if esquema == "file" && esLetraDeUnidad(host) {
		resto = "/" + host + resto
	}
	return resto
}

// soloUnidadDeRaiz indica la excepción de la regla de punto doble: con «file»,
// una pila de un solo elemento que sea una unidad («C:» o «h:12») no se toca.
func soloUnidadDeRaiz(esquema string, salida []string) bool {
	return esquema == "file" && len(salida) == 1 && empiezaPorUnidad(salida[0])
}

// esEspecial es el paso 4 de Camino: los esquemas que resuelven las barras
// invertidas como separadores, más la cadena vacía (destino relativo a la base
// «http://x»).
func esEspecial(esquema string) bool {
	switch esquema {
	case "", "http", "https", "ws", "wss", "ftp", "file":
		return true
	}
	return false
}

// esLetraDeUnidad es «C:» o «C|», exactamente dos caracteres.
func esLetraDeUnidad(texto string) bool {
	return len(texto) == 2 && esLetraASCII(texto[0]) && (texto[1] == ':' || texto[1] == '|')
}

// empiezaPorUnidad casa «C:» y quizá algo detrás: al menos dos caracteres, el
// primero una letra ASCII y el segundo «:».
func empiezaPorUnidad(segmento string) bool {
	return len(segmento) >= 2 && esLetraASCII(segmento[0]) && segmento[1] == ':'
}

// esPuntoSimple casa «.» o «%2e», sin distinguir mayúsculas.
func esPuntoSimple(segmento string) bool {
	return segmento == "." || strings.EqualFold(segmento, "%2e")
}

// esPuntoDoble casa «..», «.%2e», «%2e.» o «%2e%2e», sin distinguir mayúsculas.
func esPuntoDoble(segmento string) bool {
	s := strings.ToLower(segmento)
	return s == ".." || s == ".%2e" || s == "%2e." || s == "%2e%2e"
}

// esLetraASCII indica si el byte es una letra de la A a la Z o de la a a la z.
func esLetraASCII(c byte) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z'
}

// esCaracterDeEsquema es lo que vale dentro de un esquema después de la primera
// letra: letras, cifras, «+», «-» o «.».
func esCaracterDeEsquema(c byte) bool {
	return esLetraASCII(c) || c >= '0' && c <= '9' ||
		c == '+' || c == '-' || c == '.'
}

// escapar es el paso 8 de Camino: cada byte de control (<= 0x20), no ASCII
// (>= 0x7F) o de la lista `"<>^` + "`" + `{}` sale como «%XX» en mayúsculas.
// Los «%» que ya había se quedan como están.
func escapar(camino string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	b.Grow(len(camino))
	for i := 0; i < len(camino); i++ {
		c := camino[i]
		if c <= 0x20 || c >= 0x7F ||
			c == '"' || c == '<' || c == '>' || c == '^' || c == '`' || c == '{' || c == '}' {
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&0x0F])
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}
