// Cliente del catálogo de Apple Podcasts (itunes.apple.com).
//
// Buscar podcasts por término y pedirlos por su id de Apple. Es un paquete
// pequeño y sin estado: la base de la API se puede inyectar para las pruebas y
// no depende de nada más que la biblioteca estándar. Nunca devuelve un
// resultado sin `feedUrl`: sin feed no hay nada que suscribir.
package catalogo

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/version"
)

// Parámetros del cliente. Están con nombre para no dejar números sueltos.
const (
	// basePorDefecto es la base de la API cuando no se inyecta otra.
	basePorDefecto = "https://itunes.apple.com"
	// plazo es el Timeout del http.Client propio.
	plazo = 10 * time.Second
	// agentePorDefecto es el User-Agent cuando no se indica otro.
	agentePorDefecto = version.Agente + " (podcasts)"
	// pais es el país de la tienda que se consulta.
	pais = "ES"
	// limitePorDefecto es el «limit» cuando la consulta no trae uno.
	limitePorDefecto = 50
	// limiteMaximo es el tope de resultados que se piden a Apple.
	limiteMaximo = 200
	// tamanoMaximo es lo máximo que se acepta del cuerpo de una respuesta.
	tamanoMaximo = 4 << 20
)

// Resultado es un podcast del catálogo, ya en nuestros nombres.
type Resultado struct {
	AppleID int64    `json:"appleId"`
	Titulo  string   `json:"titulo"`
	Autor   string   `json:"autor"`
	Portada string   `json:"portada"`
	Feed    string   `json:"feed"`
	Generos []string `json:"generos"`
}

// Cliente habla con el catálogo. BaseURL y HTTP son la configuración.
type Cliente struct {
	BaseURL string       // "" = https://itunes.apple.com
	HTTP    *http.Client // nil = cliente con Timeout 10 s
}

// respuesta es el sobre JSON que devuelven tanto search como lookup.
type respuesta struct {
	Results []resultado `json:"results"`
}

// resultado es un elemento tal cual lo manda Apple.
type resultado struct {
	CollectionID int64    `json:"collectionId"`
	Collection   string   `json:"collectionName"`
	Autor        string   `json:"artistName"`
	Artwork      string   `json:"artworkUrl600"`
	Feed         string   `json:"feedUrl"`
	Generos      []string `json:"genres"`
}

// aResultado traduce un elemento al modelo de la casa; ok=false si no trae
// feed.
func (r resultado) aResultado() (Resultado, bool) {
	feed := strings.TrimSpace(r.Feed)
	if feed == "" {
		return Resultado{}, false
	}
	generos := make([]string, 0, len(r.Generos))
	for _, genero := range r.Generos {
		if genero = strings.TrimSpace(genero); genero != "" {
			generos = append(generos, genero)
		}
	}
	return Resultado{
		AppleID: r.CollectionID,
		Titulo:  strings.TrimSpace(r.Collection),
		Autor:   strings.TrimSpace(r.Autor),
		Portada: strings.TrimSpace(r.Artwork),
		Feed:    feed,
		Generos: generos,
	}, true
}

// base es la URL base del catálogo.
func (c *Cliente) base() string {
	if c.BaseURL != "" {
		return strings.TrimRight(c.BaseURL, "/")
	}
	return basePorDefecto
}

// clienteHTTP devuelve el transporte a usar.
func (c *Cliente) clienteHTTP() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: plazo}
}

// Buscar pide al catálogo los podcasts que casan con el término. Un término
// vacío es un 400 sin llamar a Apple. Los resultados sin feedUrl se descartan.
func (c *Cliente) Buscar(ctx context.Context, termino string, limite int) ([]Resultado, error) {
	termino = strings.TrimSpace(termino)
	if termino == "" {
		return nil, fallo.Nuevo(400, "Escribe qué podcast buscas")
	}
	if limite <= 0 {
		limite = limitePorDefecto
	}
	if limite > limiteMaximo {
		limite = limiteMaximo
	}

	valores := url.Values{}
	valores.Set("media", "podcast")
	valores.Set("entity", "podcast")
	valores.Set("term", termino)
	valores.Set("limit", strconv.Itoa(limite))
	valores.Set("country", pais)

	var sobre respuesta
	if err := c.pedir(ctx, "/search?"+valores.Encode(), &sobre); err != nil {
		return nil, err
	}
	return convertir(sobre.Results), nil
}

// PorAppleID pide un podcast por su id de Apple. Si Apple no lo conoce o no
// trae feedUrl, devuelve un 404.
func (c *Cliente) PorAppleID(ctx context.Context, id int64) (Resultado, error) {
	if id <= 0 {
		return Resultado{}, fallo.Nuevo(400, "El id de Apple no es válido")
	}
	valores := url.Values{}
	valores.Set("id", strconv.FormatInt(id, 10))

	var sobre respuesta
	if err := c.pedir(ctx, "/lookup?"+valores.Encode(), &sobre); err != nil {
		return Resultado{}, err
	}
	for _, r := range convertir(sobre.Results) {
		return r, nil
	}
	return Resultado{}, fallo.Nuevo(404, "Ese podcast no está en Apple Podcasts")
}

// convertir traduce los elementos que traen feed, en su orden.
func convertir(elementos []resultado) []Resultado {
	salida := make([]Resultado, 0, len(elementos))
	for _, r := range elementos {
		if resultado, ok := r.aResultado(); ok {
			salida = append(salida, resultado)
		}
	}
	return salida
}

// pedir hace una petición GET al catálogo y descodifica el sobre JSON.
func (c *Cliente) pedir(ctx context.Context, ruta string, destino any) error {
	peticion, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base()+ruta, nil)
	if err != nil {
		return fallo.Nuevo(502, "La dirección del catálogo de Apple no es válida")
	}
	peticion.Header.Set("User-Agent", agentePorDefecto)

	respuestaHTTP, err := c.clienteHTTP().Do(peticion)
	if err != nil {
		return fallo.Nuevo(502, "No se pudo conectar con Apple Podcasts; revisa la conexión del NAS a internet")
	}
	defer respuestaHTTP.Body.Close()

	if respuestaHTTP.StatusCode < 200 || respuestaHTTP.StatusCode > 299 {
		if _, err := io.Copy(io.Discard, io.LimitReader(respuestaHTTP.Body, tamanoMaximo)); err != nil {
			return fallo.Nuevo(502, "No se pudo leer la respuesta de Apple Podcasts")
		}
		return fallo.Nuevo(502, fmt.Sprintf("Apple Podcasts respondió %d", respuestaHTTP.StatusCode))
	}

	datos, err := io.ReadAll(io.LimitReader(respuestaHTTP.Body, tamanoMaximo+1))
	if err != nil {
		return fallo.Nuevo(502, "No se pudo leer la respuesta de Apple Podcasts")
	}
	if len(datos) > tamanoMaximo {
		return fallo.Nuevo(502, "La respuesta de Apple Podcasts pasa de 4 MB")
	}
	if err := json.Unmarshal(datos, destino); err != nil {
		return fallo.Nuevo(502, "La respuesta de Apple Podcasts no es JSON")
	}
	return nil
}
