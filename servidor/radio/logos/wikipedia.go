// Búsqueda del logo de una emisora en las Wikipedias en español e inglés.
//
// Se piden las imágenes originales del recuadro de las páginas encontradas y
// los identificadores de Wikidata, que luego se pueden consultar por P154.
package logos

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
)

const (
	// wikipediaTope es el tamaño máximo de una respuesta de la API.
	wikipediaTope = 1 << 20
	// wikipediaLimite es cuántas páginas se piden por idioma.
	wikipediaLimite = 3
)

// Wikipedia busca logos en las Wikipedias en español e inglés.
type Wikipedia struct {
	HTTP   *http.Client // nil = http.DefaultClient
	Base   string       // "" = https://<idioma>.wikipedia.org; admite %s
	Agente string       // "" = AgenteWikimedia
}

// resultadoIdioma es lo que deja una Wikipedia al terminar.
type resultadoIdioma struct {
	direcciones []string
	entidades   []string
	err         error
}

// Logos busca en las dos Wikipedias a la vez y devuelve las URL de las
// imágenes originales y los identificadores de Wikidata de las páginas. Si una
// Wikipedia falla, se queda con lo que dé la otra. Si fallan las dos, devuelve
// el último error.
func (w *Wikipedia) Logos(ctx context.Context, nombre string) ([]string, []string, error) {
	nombre = strings.TrimSpace(nombre)
	if nombre == "" {
		return []string{}, []string{}, nil
	}

	idiomas := []string{"es", "en"}
	resultados := make([]resultadoIdioma, len(idiomas))
	var espera sync.WaitGroup
	for i, idioma := range idiomas {
		espera.Add(1)
		go func(i int, idioma string) {
			defer espera.Done()
			resultados[i] = w.buscarIdioma(ctx, idioma, nombre)
		}(i, idioma)
	}
	espera.Wait()

	direcciones := make([]string, 0)
	entidades := make([]string, 0)
	var ultimo error
	for _, resultado := range resultados {
		if resultado.err != nil {
			ultimo = resultado.err
			continue
		}
		direcciones = append(direcciones, resultado.direcciones...)
		entidades = append(entidades, resultado.entidades...)
	}
	direcciones = JuntarSinRepetidos(direcciones)
	entidades = JuntarSinRepetidos(entidades)
	if len(direcciones) == 0 && len(entidades) == 0 && ultimo != nil {
		return nil, nil, ultimo
	}
	return direcciones, entidades, nil
}

// buscarIdioma hace una búsqueda en una Wikipedia.
func (w *Wikipedia) buscarIdioma(ctx context.Context, idioma, nombre string) resultadoIdioma {
	valores := url.Values{}
	valores.Set("action", "query")
	valores.Set("generator", "search")
	valores.Set("gsrsearch", nombre+" radio")
	valores.Set("gsrlimit", fmt.Sprint(wikipediaLimite))
	valores.Set("prop", "pageimages|pageprops")
	valores.Set("piprop", "original")
	valores.Set("ppprop", "wikibase_item")
	valores.Set("format", "json")

	direccion := strings.TrimRight(w.baseDe(idioma), "/") + "/w/api.php?" + valores.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, direccion, nil)
	if err != nil {
		return resultadoIdioma{err: err}
	}
	req.Header.Set("User-Agent", w.agente())

	respuesta, err := w.cliente().Do(req)
	if err != nil {
		return resultadoIdioma{err: fmt.Errorf("no se pudo hablar con Wikipedia (%s): %w", idioma, err)}
	}
	defer respuesta.Body.Close()
	if respuesta.StatusCode < 200 || respuesta.StatusCode >= 300 {
		return resultadoIdioma{err: fmt.Errorf("Wikipedia (%s) respondió %s", idioma, respuesta.Status)}
	}
	datos, err := io.ReadAll(io.LimitReader(respuesta.Body, wikipediaTope+1))
	if err != nil {
		return resultadoIdioma{err: fmt.Errorf("no se pudo leer la respuesta de Wikipedia (%s): %w", idioma, err)}
	}
	if len(datos) > wikipediaTope {
		return resultadoIdioma{err: fmt.Errorf("la respuesta de Wikipedia (%s) supera el tope de %d bytes", idioma, wikipediaTope)}
	}

	var respuestaAPI struct {
		Query struct {
			Pages map[string]struct {
				Original struct {
					Source string `json:"source"`
				} `json:"original"`
				PageProps struct {
					WikibaseItem string `json:"wikibase_item"`
				} `json:"pageprops"`
			} `json:"pages"`
		} `json:"query"`
	}
	if err := json.Unmarshal(datos, &respuestaAPI); err != nil {
		return resultadoIdioma{err: fmt.Errorf("la respuesta de Wikipedia (%s) no es JSON: %w", idioma, err)}
	}

	claves := make([]string, 0, len(respuestaAPI.Query.Pages))
	for clave := range respuestaAPI.Query.Pages {
		claves = append(claves, clave)
	}
	sort.Strings(claves)

	var resultado resultadoIdioma
	for _, clave := range claves {
		pagina := respuestaAPI.Query.Pages[clave]
		if pagina.Original.Source != "" {
			resultado.direcciones = append(resultado.direcciones, pagina.Original.Source)
		}
		if pagina.PageProps.WikibaseItem != "" {
			resultado.entidades = append(resultado.entidades, pagina.PageProps.WikibaseItem)
		}
	}
	return resultado
}

// baseDe devuelve la base de una Wikipedia. Si Base trae «%s», se sustituye
// por el idioma; si no, se le añade el idioma como primer tramo.
func (w *Wikipedia) baseDe(idioma string) string {
	if w.Base == "" {
		return "https://" + idioma + ".wikipedia.org"
	}
	if strings.Contains(w.Base, "%s") {
		return strings.ReplaceAll(w.Base, "%s", idioma)
	}
	return strings.TrimRight(w.Base, "/") + "/" + idioma
}

// agente devuelve el User-Agent configurado o el que Wikimedia exige.
func (w *Wikipedia) agente() string {
	if w.Agente != "" {
		return w.Agente
	}
	return AgenteWikimedia
}

// cliente devuelve el cliente HTTP configurado o el de por defecto.
func (w *Wikipedia) cliente() *http.Client {
	if w.HTTP != nil {
		return w.HTTP
	}
	return clienteWikimediaPorDefecto
}
