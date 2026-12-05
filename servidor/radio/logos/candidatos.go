// Búsqueda de las direcciones donde puede vivir el logo de una emisora.
//
// Todo lo de este fichero es puro: recibe el favicon del catálogo, la web de la
// emisora y su HTML (ya descargado) y devuelve una lista ordenada de URL
// absolutas, sin repetir y solo http/https. No toca la red.
package logos

import (
	"encoding/json"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// reEtiqueta localiza las etiquetas del HTML que interesan (link, meta y base),
// con su nombre y el resto del texto de la etiqueta.
var reEtiqueta = regexp.MustCompile(`(?is)<\s*(link|meta|base)\b([^>]*)>`)

// reAtributo saca los pares atributo="valor" de una etiqueta, con comillas
// dobles, simples o sin comillas.
var reAtributo = regexp.MustCompile(`(?is)([a-z_:][-a-z0-9_:.]*)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+))`)

// parseado es el resultado de analizar el HTML: la base de resolución, los
// candidatos hallados y la dirección del manifest si la hay.
type parseado struct {
	base       *url.URL
	apple      []string
	iconos     []string
	metas      []string
	manifiesto string
	defecto    []string
}

// Candidatos devuelve, sin repetir y en orden de preferencia, las URL absolutas
// donde buscar: el favicon del catálogo; del HTML de la web, los <link rel>
// apple-touch-icon(-precomposed) e icon/shortcut icon (los de atributo sizes
// mayor primero); y al final <origen de web>/apple-touch-icon.png y
// <origen de web>/favicon.ico. Los <meta property="og:image"> y
// <meta name="twitter:image"> van los últimos, como último recurso.
// Las relativas se resuelven contra web (o contra <base href> si el HTML lo
// trae). Solo http/https.
func Candidatos(favicon, web string, html []byte) []string {
	p := analizarHTML(web, html)
	var urls []string
	urls = append(urls, absoluta(favicon, p.base))
	urls = append(urls, p.apple...)
	urls = append(urls, p.iconos...)
	urls = append(urls, p.defecto...)
	urls = append(urls, p.metas...)
	return unicos(urls)
}

// IconosManifest saca de un manifest web (JSON) las URL absolutas de icons[],
// mayor sizes primero.
func IconosManifest(manifest []byte, base string) []string {
	var m struct {
		Icons []struct {
			Src   string `json:"src"`
			Sizes string `json:"sizes"`
		} `json:"icons"`
	}
	if err := json.Unmarshal(manifest, &m); err != nil {
		return nil
	}
	baseURL := parseURL(base)
	type icono struct {
		url string
		tam int
	}
	lista := make([]icono, 0, len(m.Icons))
	for _, ic := range m.Icons {
		u := absoluta(ic.Src, baseURL)
		if u == "" {
			continue
		}
		lista = append(lista, icono{url: u, tam: parseMaxLado(ic.Sizes)})
	}
	sort.SliceStable(lista, func(i, j int) bool { return lista[i].tam > lista[j].tam })
	urls := make([]string, 0, len(lista))
	for _, ic := range lista {
		urls = append(urls, ic.url)
	}
	return unicos(urls)
}

// analizarHTML recorre el HTML y reparte los candidatos por clase. La base de
// resolución es web salvo que el HTML traiga un <base href>, que manda sobre
// ella. Los ficheros por defecto se cuelgan siempre del origen de web.
func analizarHTML(web string, html []byte) parseado {
	var p parseado
	webURL := parseURL(web)
	p.base = webURL

	etiquetas := reEtiqueta.FindAllSubmatch(html, -1)
	// El <base href> afecta a todo el documento, así que se busca primero.
	for _, m := range etiquetas {
		if !strings.EqualFold(string(m[1]), "base") {
			continue
		}
		href := atributos(string(m[2]))["href"]
		if href == "" {
			continue
		}
		if b := resolURL(webURL, href); b != nil {
			p.base = b
		}
		break
	}

	type icono struct {
		url string
		tam int
	}
	var iconos []icono
	for _, m := range etiquetas {
		at := atributos(string(m[2]))
		switch strings.ToLower(string(m[1])) {
		case "link":
			href := at["href"]
			if href == "" {
				continue
			}
			rel := campos(at["rel"])
			switch {
			case rel["apple-touch-icon"] || rel["apple-touch-icon-precomposed"]:
				if u := absoluta(href, p.base); u != "" {
					p.apple = append(p.apple, u)
				}
			case rel["icon"]:
				if u := absoluta(href, p.base); u != "" {
					iconos = append(iconos, icono{url: u, tam: parseMaxLado(at["sizes"])})
				}
			case rel["manifest"]:
				if p.manifiesto == "" {
					p.manifiesto = absoluta(href, p.base)
				}
			}
		case "meta":
			contenido := at["content"]
			if contenido == "" {
				continue
			}
			if strings.EqualFold(at["property"], "og:image") || strings.EqualFold(at["name"], "twitter:image") {
				if u := absoluta(contenido, p.base); u != "" {
					p.metas = append(p.metas, u)
				}
			}
		}
	}
	sort.SliceStable(iconos, func(i, j int) bool { return iconos[i].tam > iconos[j].tam })
	for _, ic := range iconos {
		p.iconos = append(p.iconos, ic.url)
	}

	if webURL != nil {
		origen := webURL.Scheme + "://" + webURL.Host
		p.defecto = append(p.defecto, origen+"/apple-touch-icon.png", origen+"/favicon.ico")
	}
	return p
}

// atributos extrae los atributos de una etiqueta en minúsculas. Si un atributo
// se repite, se queda con el primero.
func atributos(texto string) map[string]string {
	at := make(map[string]string)
	for _, m := range reAtributo.FindAllStringSubmatch(texto, -1) {
		clave := strings.ToLower(m[1])
		if _, ya := at[clave]; ya {
			continue
		}
		valor := m[2]
		if valor == "" {
			valor = m[3]
		}
		if valor == "" {
			valor = m[4]
		}
		at[clave] = valor
	}
	return at
}

// campos parte el valor de un rel por espacios, en minúsculas.
func campos(texto string) map[string]bool {
	m := make(map[string]bool)
	for _, f := range strings.Fields(strings.ToLower(texto)) {
		m[f] = true
	}
	return m
}

// parseMaxLado devuelve el mayor lado de un atributo sizes ("48x48 96x96"). Si
// aparece "any" lo trata como un tamaño enorme para que vaya el primero.
func parseMaxLado(texto string) int {
	mayor := 0
	for _, f := range strings.Fields(strings.ToLower(texto)) {
		if f == "any" {
			return tamanoAny
		}
		partes := strings.SplitN(f, "x", 2)
		if len(partes) != 2 {
			continue
		}
		for _, n := range partes {
			if v, err := strconv.Atoi(strings.TrimSpace(n)); err == nil && v > mayor {
				mayor = v
			}
		}
	}
	return mayor
}

// parseURL valida una URL absoluta http/https.
func parseURL(texto string) *url.URL {
	u, err := url.Parse(strings.TrimSpace(texto))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil
	}
	return u
}

// resolURL resuelve ref contra base y exige que quede una URL http/https.
func resolURL(base *url.URL, ref string) *url.URL {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil
	}
	u, err := url.Parse(ref)
	if err != nil {
		return nil
	}
	if base != nil {
		u = base.ResolveReference(u)
	}
	if u.Scheme != "http" && u.Scheme != "https" || u.Host == "" {
		return nil
	}
	return u
}

// absoluta devuelve la URL resuelta como texto, o "" si no es utilizable.
func absoluta(ref string, base *url.URL) string {
	if u := resolURL(base, ref); u != nil {
		return u.String()
	}
	return ""
}

// unicos quita vacíos y repetidos conservando el orden.
func unicos(urls []string) []string {
	vistos := make(map[string]bool)
	salida := make([]string, 0, len(urls))
	for _, u := range urls {
		if u == "" || vistos[u] {
			continue
		}
		vistos[u] = true
		salida = append(salida, u)
	}
	return salida
}
