// Elección de la conexión que funciona desde la máquina del servidor.
//
// Un servidor de Plex se anuncia con varias conexiones (local, remota, relay);
// desde el NAS unas responden y otras no. Se prueban todas a la vez por tandas
// y se prefiere la mejor puntuada, no la más rápida: interesa la local aunque
// tarde más que la remota.
package plex

import (
	"context"
	"encoding/json"
	"io"
	"sort"
	"sync"
	"time"
)

// Elegida es la conexión que respondió y el identificador de su servidor.
type Elegida struct {
	URI       string
	MachineID string // "" si /identity no lo trae
}

// ElegirConexion equivale a pickConnection; false si ninguna responde.
func (c *Cliente) ElegirConexion(ctx context.Context, conexiones []Conexion, token string) (Elegida, bool) {
	ordenadas := make([]Conexion, len(conexiones))
	copy(ordenadas, conexiones)
	// Orden ascendente estable: a igual puntuación manda el orden de llegada.
	sort.SliceStable(ordenadas, func(i, j int) bool {
		return puntuacionConexion(ordenadas[i]) < puntuacionConexion(ordenadas[j])
	})

	plazo := PlazoIdentidad
	if c.plazoIdentidad != 0 {
		plazo = c.plazoIdentidad
	}

	directas := make([]Conexion, 0, len(ordenadas))
	relay := make([]Conexion, 0, len(ordenadas))
	for _, conexion := range ordenadas {
		if conexion.Relay {
			relay = append(relay, conexion)
		} else {
			directas = append(directas, conexion)
		}
	}

	// Las directas primero; el relay solo como último recurso.
	for _, grupo := range [][]Conexion{directas, relay} {
		if len(grupo) == 0 {
			continue
		}
		resultados := make([]intentoConexion, len(grupo))
		var espera sync.WaitGroup
		for i, conexion := range grupo {
			espera.Add(1)
			go func(i int, conexion Conexion) {
				defer espera.Done()
				resultados[i] = c.probarIdentidad(ctx, conexion, token, plazo)
			}(i, conexion)
		}
		espera.Wait()
		// Gana la primera de la tanda según el orden por puntuación, no la
		// que haya respondido antes.
		for _, resultado := range resultados {
			if resultado.vale {
				return Elegida{URI: resultado.uri, MachineID: resultado.machineID}, true
			}
		}
	}
	return Elegida{}, false
}

// puntuacionConexion ordena las conexiones: el relay es el último recurso, la
// remota va antes que la local y el https antes que el resto.
func puntuacionConexion(conexion Conexion) int {
	puntuacion := 0
	if conexion.Relay {
		puntuacion += 100
	}
	if !conexion.Local {
		puntuacion += 10
	}
	if conexion.Protocol != "https" {
		puntuacion += 1
	}
	return puntuacion
}

// topeIdentidad son los bytes que se leen de /identity: su JSON cabe de sobra, y
// uno más largo queda cortado, no se puede analizar y la conexión no vale.
const topeIdentidad = 1 << 20

// intentoConexion es el resultado de probar una conexión. Los fallos no se
// registran: solo importa si vale.
type intentoConexion struct {
	uri       string
	machineID string
	vale      bool
}

// probarIdentidad pide /identity a una conexión. El plazo cubre la petición y
// la lectura del cuerpo, y al vencer no se registra nada.
func (c *Cliente) probarIdentidad(ctx context.Context, conexion Conexion, token string, plazo time.Duration) intentoConexion {
	ctxPlazo, cancelar := context.WithTimeout(ctx, plazo)
	defer cancelar()

	respuesta, err := c.Pedir(ctxPlazo, conexion.URI, "/identity", Opciones{Token: token})
	if err != nil {
		return intentoConexion{}
	}
	defer respuesta.Body.Close()
	if respuesta.StatusCode < 200 || respuesta.StatusCode > 299 {
		return intentoConexion{}
	}
	datos, err := io.ReadAll(io.LimitReader(respuesta.Body, topeIdentidad))
	if err != nil {
		return intentoConexion{}
	}
	var cuerpo *struct {
		MediaContainer struct {
			MachineIdentifier string `json:"machineIdentifier"`
		} `json:"MediaContainer"`
	}
	if err := json.Unmarshal(datos, &cuerpo); err != nil || cuerpo == nil {
		return intentoConexion{}
	}
	// Sin machineIdentifier, MachineID sale vacío.
	return intentoConexion{uri: conexion.URI, machineID: cuerpo.MediaContainer.MachineIdentifier, vale: true}
}
