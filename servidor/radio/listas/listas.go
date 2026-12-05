// Lee y escribe listas de emisoras en .m3u/.m3u8 (no HLS), .pls y OPML.
//
// Es un paquete puro: ni red ni disco, solo bytes. `Leer` detecta el formato por
// el contenido —PLS si el primer renglón es [playlist], OPML si aparece <opml, y
// M3U en cualquier otro caso— y devuelve las entradas en orden. `URLs` es la
// puerta que usa radio-origen para resolver una URL que apunta a una lista.
//
// Las tres funciones de escritura generan el texto para exportar y, al volver a
// leerlo, devuelven las mismas entradas.
package listas

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Entrada es una emisora tal como viene en una lista.
type Entrada struct {
	Nombre  string // puede ir vacío
	URL     string // siempre http:// o https://
	Logo    string // URL del logo, o ""
	Carpeta string // grupo o carpeta, o ""
}

// ErrVacia: la lista no contiene ninguna URL http/https válida.
var ErrVacia = errors.New("El fichero no contiene ninguna emisora: se esperaba una lista .m3u, .pls u OPML con direcciones http o https")

// Leer detecta el formato por el contenido y devuelve las entradas en orden.
func Leer(datos []byte) ([]Entrada, error) {
	texto := preparar(datos)
	switch {
	case esPLS(texto):
		return leerPLS(texto)
	case esOPML(texto):
		return leerOPML(texto)
	default:
		return leerM3U(texto)
	}
}

// URLs devuelve solo las URL de Leer, o nil si no hay (nunca error). La usa
// radio-origen para resolver una URL que apunta a una lista.
func URLs(datos []byte) []string {
	entradas, err := Leer(datos)
	if err != nil {
		return nil
	}
	urls := make([]string, 0, len(entradas))
	for _, entrada := range entradas {
		urls = append(urls, entrada.URL)
	}
	if len(urls) == 0 {
		return nil
	}
	return urls
}

// EscribirM3U genera un .m3u con las entradas, en su orden.
func EscribirM3U(entradas []Entrada) []byte {
	var b strings.Builder
	b.WriteString("#EXTM3U\n")
	for _, entrada := range entradas {
		b.WriteString("#EXTINF:-1")
		if entrada.Logo != "" {
			b.WriteString(` tvg-logo="`)
			b.WriteString(sinComillas(sinSaltos(entrada.Logo)))
			b.WriteString(`"`)
		}
		if entrada.Carpeta != "" {
			b.WriteString(` group-title="`)
			b.WriteString(sinComillas(sinSaltos(entrada.Carpeta)))
			b.WriteString(`"`)
		}
		b.WriteString(",")
		b.WriteString(sinSaltos(entrada.Nombre))
		b.WriteString("\n")
		b.WriteString(sinSaltos(entrada.URL))
		b.WriteString("\n")
	}
	return []byte(b.String())
}

// EscribirPLS genera un .pls con las entradas, numeradas desde 1.
func EscribirPLS(entradas []Entrada) []byte {
	var b strings.Builder
	b.WriteString("[playlist]\n")
	for i, entrada := range entradas {
		n := i + 1
		fmt.Fprintf(&b, "File%d=%s\nTitle%d=%s\nLength%d=-1\n",
			n, sinSaltos(entrada.URL), n, sinSaltos(entrada.Nombre), n)
	}
	fmt.Fprintf(&b, "NumberOfEntries=%d\nVersion=2\n", len(entradas))
	return []byte(b.String())
}

// EscribirOPML genera un OPML con las entradas sin carpeta primero y, después,
// cada carpeta por orden de primera aparición, con sus entradas dentro.
func EscribirOPML(entradas []Entrada, titulo string) []byte {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>`)
	b.WriteString("\n")
	b.WriteString(`<opml version="2.0"><head><title>`)
	b.WriteString(escaparXML(titulo))
	b.WriteString(`</title></head><body>`)

	for _, entrada := range entradas {
		if entrada.Carpeta == "" {
			b.WriteString(nodoEntradaOPML(entrada))
		}
	}

	carpetas := make([]string, 0)
	vistas := make(map[string]bool)
	for _, entrada := range entradas {
		if entrada.Carpeta != "" && !vistas[entrada.Carpeta] {
			vistas[entrada.Carpeta] = true
			carpetas = append(carpetas, entrada.Carpeta)
		}
	}
	for _, carpeta := range carpetas {
		b.WriteString(`<outline text="`)
		b.WriteString(escaparXML(carpeta))
		b.WriteString(`">`)
		for _, entrada := range entradas {
			if entrada.Carpeta == carpeta {
				b.WriteString(nodoEntradaOPML(entrada))
			}
		}
		b.WriteString(`</outline>`)
	}

	b.WriteString(`</body></opml>`)
	return []byte(b.String())
}

// preparar quita el BOM UTF-8 inicial, unifica los finales de línea CRLF a LF y
// recorta los espacios iniciales del texto.
func preparar(datos []byte) string {
	texto := strings.TrimPrefix(string(datos), "\uFEFF")
	texto = strings.ReplaceAll(texto, "\r\n", "\n")
	return strings.TrimLeft(texto, " \t\r\n")
}

// esPLS indica si el primer renglón no vacío es [playlist], sin distinguir
// mayúsculas.
func esPLS(texto string) bool {
	for _, linea := range strings.Split(texto, "\n") {
		linea = strings.TrimSpace(linea)
		if linea == "" {
			continue
		}
		return strings.EqualFold(linea, "[playlist]")
	}
	return false
}

// esOPML indica si el texto contiene <opml, sin distinguir mayúsculas.
func esOPML(texto string) bool {
	return strings.Contains(strings.ToLower(texto), "<opml")
}

// leerM3U recoge cada renglón que empieza por http:// o https:// y le aplica
// los metadatos del #EXTINF, #EXTIMG y #EXTGRP inmediatamente anteriores.
func leerM3U(texto string) ([]Entrada, error) {
	var entradas []Entrada
	var nombre, logo, carpeta string
	for _, cruda := range strings.Split(texto, "\n") {
		linea := strings.TrimSpace(cruda)
		switch {
		case linea == "":
			continue
		case esURLValida(linea):
			entradas = append(entradas, Entrada{
				Nombre:  strings.TrimSpace(nombre),
				URL:     linea,
				Logo:    strings.TrimSpace(logo),
				Carpeta: strings.TrimSpace(carpeta),
			})
			// Los metadatos no pasan a la URL siguiente.
			nombre, logo, carpeta = "", "", ""
		case strings.HasPrefix(linea, "#"):
			switch {
			case strings.HasPrefix(strings.ToUpper(linea), "#EXTINF"):
				resto := trasDosPuntos(linea)
				cabecera := resto
				if i := primerComaFueraDeComillas(resto); i >= 0 {
					cabecera = resto[:i]
					nombre = strings.TrimSpace(resto[i+1:])
				}
				if valor := atributo(cabecera, "tvg-logo"); valor != "" {
					logo = valor
				}
				if valor := atributo(cabecera, "group-title"); valor != "" {
					carpeta = valor
				}
			case strings.HasPrefix(strings.ToUpper(linea), "#EXTIMG"):
				logo = strings.TrimSpace(trasDosPuntos(linea))
			case strings.HasPrefix(strings.ToUpper(linea), "#EXTGRP"):
				carpeta = strings.TrimSpace(trasDosPuntos(linea))
			}
		}
	}
	return conEntradas(entradas)
}

// leerPLS lee las claves FileN y TitleN y ordena por N ascendente.
func leerPLS(texto string) ([]Entrada, error) {
	urls := make(map[int]string)
	nombres := make(map[int]string)
	for _, cruda := range strings.Split(texto, "\n") {
		linea := strings.TrimSpace(cruda)
		if linea == "" || strings.HasPrefix(linea, "#") {
			continue
		}
		i := strings.IndexByte(linea, '=')
		if i < 0 {
			continue
		}
		clave := strings.TrimSpace(linea[:i])
		valor := strings.TrimSpace(linea[i+1:])
		if n, ok := numeroDeClave(clave, "file"); ok {
			urls[n] = valor
		} else if n, ok := numeroDeClave(clave, "title"); ok {
			nombres[n] = valor
		}
	}

	numeros := make([]int, 0, len(urls))
	for n := range urls {
		numeros = append(numeros, n)
	}
	sort.Ints(numeros)

	var entradas []Entrada
	for _, n := range numeros {
		url := strings.TrimSpace(urls[n])
		if !esURLValida(url) {
			continue
		}
		entradas = append(entradas, Entrada{Nombre: strings.TrimSpace(nombres[n]), URL: url})
	}
	return conEntradas(entradas)
}

// nodoOPML es un <outline>: puede ser emisora (con URL) o carpeta (con hijos).
type nodoOPML struct {
	URL    string     `xml:"URL,attr"`
	URLBis string     `xml:"url,attr"`
	Texto  string     `xml:"text,attr"`
	Titulo string     `xml:"title,attr"`
	Imagen string     `xml:"image,attr"`
	Icono  string     `xml:"icon,attr"`
	Hijos  []nodoOPML `xml:"outline"`
}

// cuerpoOPML es el <body> con sus <outline> de primer nivel.
type cuerpoOPML struct {
	Nodos []nodoOPML `xml:"outline"`
}

// raizOPML es el documento entero.
type raizOPML struct {
	XMLName xml.Name   `xml:"opml"`
	Cuerpo  cuerpoOPML `xml:"body"`
}

// leerOPML recorre los <outline> en orden; los que llevan URL son emisoras y
// los que solo contienen otros son carpetas, cuyo text hereda solo el nivel más
// cercano.
func leerOPML(texto string) ([]Entrada, error) {
	var raiz raizOPML
	if err := xml.Unmarshal([]byte(texto), &raiz); err != nil {
		return nil, fmt.Errorf("El OPML no es XML válido: %s", err.Error())
	}
	var entradas []Entrada
	recolectarOPML(raiz.Cuerpo.Nodos, "", &entradas)
	return conEntradas(entradas)
}

// recolectarOPML aplana los nodos, arrastrando la carpeta más cercana.
func recolectarOPML(nodos []nodoOPML, carpeta string, salida *[]Entrada) {
	for _, nodo := range nodos {
		url := strings.TrimSpace(nodo.URL)
		if url == "" {
			url = strings.TrimSpace(nodo.URLBis)
		}
		if url != "" {
			if !esURLValida(url) {
				continue
			}
			nombre := nodo.Texto
			if nombre == "" {
				nombre = nodo.Titulo
			}
			logo := nodo.Imagen
			if logo == "" {
				logo = nodo.Icono
			}
			*salida = append(*salida, Entrada{
				Nombre:  strings.TrimSpace(nombre),
				URL:     url,
				Logo:    strings.TrimSpace(logo),
				Carpeta: strings.TrimSpace(carpeta),
			})
			continue
		}
		if len(nodo.Hijos) > 0 {
			subcarpeta := nodo.Texto
			if subcarpeta == "" {
				subcarpeta = nodo.Titulo
			}
			recolectarOPML(nodo.Hijos, subcarpeta, salida)
		}
	}
}

// nodoEntradaOPML escribe una emisora como <outline type="audio" .../>.
func nodoEntradaOPML(entrada Entrada) string {
	var b strings.Builder
	b.WriteString(`<outline type="audio" text="`)
	b.WriteString(escaparXML(entrada.Nombre))
	b.WriteString(`" URL="`)
	b.WriteString(escaparXML(entrada.URL))
	b.WriteString(`"`)
	if entrada.Logo != "" {
		b.WriteString(` image="`)
		b.WriteString(escaparXML(entrada.Logo))
		b.WriteString(`"`)
	}
	b.WriteString(`/>`)
	return b.String()
}

// escaparXML convierte los caracteres reservados de XML a entidades, válido
// tanto para contenido como para valores de atributo.
func escaparXML(texto string) string {
	var b bytes.Buffer
	// bytes.Buffer nunca devuelve error al escribir.
	_ = xml.EscapeText(&b, []byte(texto))
	return b.String()
}

// conEntradas devuelve las entradas o ErrVacia si no queda ninguna.
func conEntradas(entradas []Entrada) ([]Entrada, error) {
	if len(entradas) == 0 {
		return nil, ErrVacia
	}
	return entradas, nil
}

// esURLValida indica si el texto empieza por http:// o https://, sin distinguir
// mayúsculas en el esquema.
func esURLValida(url string) bool {
	url = strings.TrimSpace(url)
	return tieneEsquema(url, "http://") || tieneEsquema(url, "https://")
}

// tieneEsquema compara el principio de url con el esquema sin distinguir
// mayúsculas.
func tieneEsquema(url, esquema string) bool {
	return len(url) >= len(esquema) && strings.EqualFold(url[:len(esquema)], esquema)
}

// numeroDeClave devuelve el N de una clave tipo FileN o TitleN.
func numeroDeClave(clave, prefijo string) (int, bool) {
	baja := strings.ToLower(clave)
	if !strings.HasPrefix(baja, prefijo) {
		return 0, false
	}
	n, err := strconv.Atoi(baja[len(prefijo):])
	if err != nil {
		return 0, false
	}
	return n, true
}

// trasDosPuntos devuelve lo que va tras el primer dos puntos.
func trasDosPuntos(linea string) string {
	i := strings.IndexByte(linea, ':')
	if i < 0 {
		return ""
	}
	return linea[i+1:]
}

// primerComaFueraDeComillas devuelve el índice de la primera coma que no está
// dentro de comillas dobles, o -1.
func primerComaFueraDeComillas(texto string) int {
	dentro := false
	for i := 0; i < len(texto); i++ {
		switch texto[i] {
		case '"':
			dentro = !dentro
		case ',':
			if !dentro {
				return i
			}
		}
	}
	return -1
}

// reAtributoCabecera localiza un par «clave=» al principio de la cabecera o
// tras un espacio, sin distinguir mayúsculas. El grupo 1 es la clave.
var reAtributoCabecera = regexp.MustCompile(`(?i)(?:^|[ \t])([a-z0-9_-]+)=`)

// atributo devuelve el valor de atributo="…" de la cabecera de un #EXTINF, o ""
// si no está. Busca la clave sin distinguir mayúsculas, pero siempre sobre el
// texto original: pasar todo a minúsculas puede cambiar el número de bytes
// (p. ej. «Ⱥ» ocupa 2 bytes y su minúscula 3) y dejar los índices fuera de rango.
func atributo(texto, clave string) string {
	for _, m := range reAtributoCabecera.FindAllStringSubmatchIndex(texto, -1) {
		if !strings.EqualFold(texto[m[2]:m[3]], clave) {
			continue
		}
		resto := texto[m[1]:] // tras el «=»
		if strings.HasPrefix(resto, `"`) {
			fin := strings.IndexByte(resto[1:], '"')
			if fin < 0 {
				return ""
			}
			return resto[1 : 1+fin]
		}
		if j := strings.IndexAny(resto, " \t"); j >= 0 {
			return resto[:j]
		}
		return resto
	}
	return ""
}

// sinComillas sustituye las comillas dobles por simples, para los valores que
// van entre comillas en un .m3u.
func sinComillas(texto string) string {
	return strings.ReplaceAll(texto, `"`, `'`)
}

// sinSaltos quita los retornos de carro y los saltos de línea, que romperían
// las líneas de un .m3u o un .pls.
func sinSaltos(texto string) string {
	return strings.NewReplacer("\r", "", "\n", "").Replace(texto)
}
