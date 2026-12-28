// Búsqueda del logo de una emisora en Wikidata (propiedad P154).
//
// Primero se buscan entidades por nombre y luego se leen sus claims. Los
// ficheros de Commons se convierten en una URL de miniatura de 512 px.
package logos

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"lauds/modules/lauds/servidor/version"
)

const (
	// wikidataBasePorDefecto es el host de Wikidata si no se configura otro.
	wikidataBasePorDefecto = "https://www.wikidata.org"
	// AgenteWikimedia es el User-Agent descriptivo que Wikimedia exige.
	AgenteWikimedia = version.Agente + " (radio; https://github.com/jaimealekos/lauds)"
	// plazoPeticionWikimedia es el tiempo máximo de cada petición a Wikimedia.
	plazoPeticionWikimedia = 8 * time.Second
	// wikidataTope es el tamaño máximo de una respuesta de la API.
	wikidataTope = 1 << 20
	// wikidataLimite es cuántas entidades se piden en la búsqueda.
	wikidataLimite = 5
	// wikidataAncho es el ancho de la miniatura de Commons.
	wikidataAncho = 512
)

// clienteWikimediaPorDefecto pone plazo a cada petición a Wikidata o Wikipedia.
var clienteWikimediaPorDefecto = &http.Client{Timeout: plazoPeticionWikimedia}

// Wikidata busca logos en la propiedad P154 de las entidades de Wikidata.
type Wikidata struct {
	HTTP   *http.Client // nil = http.DefaultClient
	Base   string       // "" = https://www.wikidata.org
	Agente string       // "" = AgenteWikimedia
}

// Logos devuelve las URL de los logos de las entidades que casan con el
// nombre. Prueba sus variantes hasta reunir cinco entidades. Sin resultados
// devuelve una lista vacía y ningún error. El plazo lo pone el contexto.
func (w *Wikidata) Logos(ctx context.Context, nombre string) ([]string, error) {
	nombre = strings.TrimSpace(nombre)
	if nombre == "" {
		return []string{}, nil
	}

	ids, err := w.entidadesDeVariantes(ctx, nombre)
	if err != nil {
		return nil, err
	}
	return w.LogosDeEntidades(ctx, ids)
}

// entidadesDeVariantes busca las variantes del nombre hasta reunir cinco
// entidades. Una variante que falla no impide probar las siguientes.
func (w *Wikidata) entidadesDeVariantes(ctx context.Context, nombre string) ([]string, error) {
	ids := make([]string, 0, wikidataLimite)
	var ultimo error
	for _, variante := range VariantesNombre(nombre) {
		encontrados, err := w.buscarEntidades(ctx, variante)
		if err != nil {
			ultimo = err
			continue
		}
		ids = JuntarSinRepetidos(ids, encontrados)
		if len(ids) >= wikidataLimite {
			break
		}
	}
	if len(ids) > wikidataLimite {
		ids = ids[:wikidataLimite]
	}
	if len(ids) == 0 && ultimo != nil {
		return nil, ultimo
	}
	return ids, nil
}

// LogosDeEntidades devuelve las URL de los P154 de unas entidades ya
// conocidas, como las que encuentra Wikipedia.
func (w *Wikidata) LogosDeEntidades(ctx context.Context, ids []string) ([]string, error) {
	if len(ids) == 0 {
		return []string{}, nil
	}
	ficheros, err := w.logosDeEntidades(ctx, ids)
	if err != nil {
		return nil, err
	}
	ficheros = JuntarSinRepetidos(ficheros)
	salida := make([]string, 0, len(ficheros))
	for _, fichero := range ficheros {
		salida = append(salida, direccionCommons(fichero))
	}
	return salida, nil
}

// buscarEntidades pide a la API las entidades que casan con el nombre.
func (w *Wikidata) buscarEntidades(ctx context.Context, nombre string) ([]string, error) {
	valores := url.Values{}
	valores.Set("action", "wbsearchentities")
	valores.Set("search", nombre)
	valores.Set("language", "es")
	valores.Set("uselang", "es")
	valores.Set("type", "item")
	valores.Set("limit", fmt.Sprint(wikidataLimite))
	valores.Set("format", "json")

	var respuesta struct {
		Search []struct {
			ID string `json:"id"`
		} `json:"search"`
	}
	if err := w.pedir(ctx, valores, &respuesta); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(respuesta.Search))
	for _, entidad := range respuesta.Search {
		if entidad.ID != "" {
			ids = append(ids, entidad.ID)
		}
	}
	return ids, nil
}

// logosDeEntidades pide los claims de las entidades y saca sus P154, en el
// orden en que llegaron las entidades.
func (w *Wikidata) logosDeEntidades(ctx context.Context, ids []string) ([]string, error) {
	valores := url.Values{}
	valores.Set("action", "wbgetentities")
	valores.Set("ids", strings.Join(ids, "|"))
	valores.Set("props", "claims")
	valores.Set("format", "json")

	var respuesta struct {
		Entities map[string]struct {
			Claims map[string][]struct {
				MainSnak struct {
					DataValue struct {
						Value any `json:"value"`
					} `json:"datavalue"`
				} `json:"mainsnak"`
			} `json:"claims"`
		} `json:"entities"`
	}
	if err := w.pedir(ctx, valores, &respuesta); err != nil {
		return nil, err
	}

	var ficheros []string
	for _, id := range ids {
		entidad, ok := respuesta.Entities[id]
		if !ok {
			continue
		}
		for _, claim := range entidad.Claims["P154"] {
			if fichero, ok := claim.MainSnak.DataValue.Value.(string); ok && fichero != "" {
				ficheros = append(ficheros, fichero)
			}
		}
	}
	return ficheros, nil
}

// pedir hace una llamada a la API de Wikidata y descodifica su JSON.
func (w *Wikidata) pedir(ctx context.Context, valores url.Values, destino any) error {
	direccion := strings.TrimRight(w.base(), "/") + "/w/api.php?" + valores.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, direccion, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", w.agente())

	respuesta, err := w.cliente().Do(req)
	if err != nil {
		return fmt.Errorf("no se pudo hablar con Wikidata: %w", err)
	}
	defer respuesta.Body.Close()
	if respuesta.StatusCode < 200 || respuesta.StatusCode >= 300 {
		return fmt.Errorf("Wikidata respondió %s", respuesta.Status)
	}
	datos, err := io.ReadAll(io.LimitReader(respuesta.Body, wikidataTope+1))
	if err != nil {
		return fmt.Errorf("no se pudo leer la respuesta de Wikidata: %w", err)
	}
	if len(datos) > wikidataTope {
		return fmt.Errorf("la respuesta de Wikidata supera el tope de %d bytes", wikidataTope)
	}
	if err := json.Unmarshal(datos, destino); err != nil {
		return fmt.Errorf("la respuesta de Wikidata no es JSON: %w", err)
	}
	return nil
}

// direccionCommons convierte el nombre de un fichero de Commons en la URL de
// su miniatura de 512 px.
func direccionCommons(fichero string) string {
	nombre := url.PathEscape(strings.ReplaceAll(fichero, " ", "_"))
	return fmt.Sprintf("https://commons.wikimedia.org/wiki/Special:FilePath/%s?width=%d", nombre, wikidataAncho)
}

// base devuelve la base configurada o la de Wikidata.
func (w *Wikidata) base() string {
	if w.Base != "" {
		return w.Base
	}
	return wikidataBasePorDefecto
}

// agente devuelve el User-Agent configurado o el que Wikimedia exige.
func (w *Wikidata) agente() string {
	if w.Agente != "" {
		return w.Agente
	}
	return AgenteWikimedia
}

// cliente devuelve el cliente HTTP configurado o el de por defecto.
func (w *Wikidata) cliente() *http.Client {
	if w.HTTP != nil {
		return w.HTTP
	}
	return clienteWikimediaPorDefecto
}
