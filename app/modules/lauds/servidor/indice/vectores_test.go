package indice

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"os"
	"reflect"
	"regexp"
	"testing"

	"lauds/modules/lauds/servidor/modelo"
)

// casoIndice es un caso de ../testdata/indice.json.
type casoIndice struct {
	Nombre   string `json:"nombre"`
	Servidor struct {
		Name      string `json:"name"`
		MachineID string `json:"machineId"`
	} `json:"servidor"`
	Seccion    Seccion                      `json:"seccion"`
	Paginas    map[string][]json.RawMessage `json:"paginas"`
	Notas      []json.RawMessage            `json:"notas"`
	Peticiones []string                     `json:"peticiones"`
	Salida     json.RawMessage              `json:"salida"`
}

// notasDePares convierte los pares [clave, {r, at}] del vector en el mapa de
// notas del paquete.
func notasDePares(t *testing.T, pares []json.RawMessage) map[int64]modelo.NotaReciente {
	t.Helper()
	notas := make(map[int64]modelo.NotaReciente, len(pares))
	for _, par := range pares {
		var partes []json.RawMessage
		if err := json.Unmarshal(par, &partes); err != nil || len(partes) != 2 {
			t.Fatalf("par de notas %s no es una lista de dos elementos", par)
		}
		var clave int64
		if err := json.Unmarshal(partes[0], &clave); err != nil {
			t.Fatalf("clave de nota %s no es un entero: %v", partes[0], err)
		}
		var nota modelo.NotaReciente
		if err := json.Unmarshal(partes[1], &nota); err != nil {
			t.Fatalf("valor de nota %s no es válido: %v", partes[1], err)
		}
		notas[clave] = nota
	}
	return notas
}

// formatoEtag es la forma del ETag: 27 caracteres base64url entre comillas.
var formatoEtag = regexp.MustCompile(`^"[A-Za-z0-9_-]{27}"$`)

// TestVectoresIndice reproduce con Go los casos que generó el servidor Node.
func TestVectoresIndice(t *testing.T) {
	datos, err := os.ReadFile("../testdata/indice.json")
	if err != nil {
		t.Fatalf("no se pudo leer indice.json: %v", err)
	}
	var v struct {
		Casos []casoIndice `json:"casos"`
	}
	if err := json.Unmarshal(datos, &v); err != nil {
		t.Fatalf("no se pudo descodificar indice.json: %v", err)
	}
	if len(v.Casos) == 0 {
		t.Fatal("indice.json no trae casos")
	}

	for i, caso := range v.Casos {
		t.Run(caso.Nombre, func(t *testing.T) {
			p := plexFalso(t)
			for tipo, cuerpos := range caso.Paginas {
				textos := make([]string, len(cuerpos))
				for j, cuerpo := range cuerpos {
					textos[j] = string(cuerpo)
				}
				p.paginas(tipo, textos...)
			}
			servidor := p.servidor
			servidor.Nombre = caso.Servidor.Name
			servidor.MachineID = caso.Servidor.MachineID

			a, _ := almacenDePrueba(t)
			a.mu.Lock()
			a.notas[servidor.MachineID] = notasDePares(t, caso.Notas)
			a.mu.Unlock()

			publicado, err := a.Obtener(context.Background(), servidor, caso.Seccion, false)
			if err != nil {
				t.Fatalf("Obtener devolvió error: %v", err)
			}
			a.esperarFondo()

			obtenido := cargaDe(t, publicado.GZ)
			if obtenido["builtAt"] != float64(T0) {
				t.Errorf("builtAt = %v, se esperaba %d", obtenido["builtAt"], T0)
			}
			delete(obtenido, "builtAt")
			var esperado any
			if err := json.Unmarshal(caso.Salida, &esperado); err != nil {
				t.Fatalf("la salida del vector no es JSON: %v", err)
			}
			if !reflect.DeepEqual(obtenido, esperado) {
				obtenidos, _ := json.Marshal(obtenido)
				t.Errorf("índice distinto:\n obtenido: %s\n esperado: %s", obtenidos, caso.Salida)
			}

			if obtenidas := p.peticiones(); !reflect.DeepEqual(obtenidas, caso.Peticiones) {
				t.Errorf("peticiones = %q, se esperaban %q", obtenidas, caso.Peticiones)
			}

			estado := a.Estado(servidor, caso.Seccion.ID)
			if estado.Construyendo || estado.Progreso != nil {
				t.Errorf("Estado = %+v, se esperaba sin construcción", estado)
			}
			if estado.ConstruidoEn == nil || *estado.ConstruidoEn != T0 {
				t.Errorf("Estado.ConstruidoEn = %v, se esperaba %d", estado.ConstruidoEn, T0)
			}
			enDisco, err := os.ReadFile(a.rutaFichero(servidor, caso.Seccion.ID, ""))
			if err != nil {
				t.Fatalf("no se pudo leer el fichero del índice: %v", err)
			}
			if !bytes.Equal(enDisco, publicado.GZ) {
				t.Error("el fichero no tiene los mismos bytes que el índice publicado")
			}

			if i == 0 {
				if !formatoEtag.MatchString(publicado.ETag) {
					t.Errorf("ETag = %q, no tiene la forma esperada", publicado.ETag)
				}
				suma := sha1.Sum(publicado.GZ)
				esperadoEtag := `"` + base64.RawURLEncoding.EncodeToString(suma[:]) + `"`
				if publicado.ETag != esperadoEtag {
					t.Errorf("ETag = %q, se esperaba %q", publicado.ETag, esperadoEtag)
				}

				segundo, err := a.Obtener(context.Background(), servidor, caso.Seccion, false)
				if err != nil {
					t.Fatalf("el segundo Obtener devolvió error: %v", err)
				}
				if segundo.ETag != publicado.ETag {
					t.Error("el segundo Obtener cambió el ETag")
				}
				if len(segundo.GZ) == 0 || len(publicado.GZ) == 0 ||
					&segundo.GZ[0] != &publicado.GZ[0] {
					t.Error("el segundo Obtener no devolvió el GZ de la caché")
				}
				if len(p.peticiones()) != len(caso.Peticiones) {
					t.Error("el segundo Obtener volvió a pedir a Plex")
				}
			}
		})
	}
}
