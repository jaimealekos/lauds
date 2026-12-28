// Lo que Edición (y Soulseek) piden a Plex: secciones de música y sus carpetas,
// escaneo parcial de una carpeta con espera y vaciado de la papelera.
//
// Porta las llamadas de server.js que tocan la biblioteca de Plex y espera a
// que Plex se asiente, igual que el refresco de metadatos de `biblioteca`. El
// resto de operaciones (leer discos, fijar campos, refrescar) vive en los otros
// ficheros del paquete.
package plexed

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"lauds/modules/lauds/servidor/carpetas"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/js"
	"lauds/modules/lauds/servidor/modelo"
	"lauds/modules/lauds/servidor/plex"
)

// Plazos y esperas del paquete. Están con nombre para que las pruebas los
// acorten por los campos privados de Plex y no queden números sueltos.
const (
	// IntervaloSondeo es lo que se espera entre dos sondeos de Plex.
	IntervaloSondeo = 2 * time.Second
	// TopeEscaneo es lo máximo que se espera a que acabe un escaneo parcial.
	TopeEscaneo = 10 * time.Minute
	// EsperaInicioEscaneo es lo que se espera a ver refreshing=true: un escaneo
	// de una carpeta pequeña puede acabar antes del primer sondeo.
	EsperaInicioEscaneo = 15 * time.Second
	// TopeRefresco es lo máximo que se espera a que un disco se asiente.
	TopeRefresco = 60 * time.Second
	// PlazoPeticion es el timeoutMs de cada petición a Plex.
	PlazoPeticion = 20 * time.Second
)

// Plex habla con un servidor Plex para la edición. Los cuatro plazos son
// privados: las pruebas los acortan para no esperar de verdad.
type Plex struct {
	Cliente *plex.Cliente
	// Traductor pasa las rutas de Plex a las de este equipo al entrar.
	Traductor carpetas.Fuente

	intervalo    time.Duration
	topeEscaneo  time.Duration
	esperaInicio time.Duration
	topeRefresco time.Duration
}

// Nuevo crea el acceso a Plex con los plazos por defecto.
func Nuevo(c *plex.Cliente) *Plex {
	return &Plex{
		Cliente:      c,
		intervalo:    IntervaloSondeo,
		topeEscaneo:  TopeEscaneo,
		esperaInicio: EsperaInicioEscaneo,
		topeRefresco: TopeRefresco,
	}
}

// Seccion es una sección de música de Plex.
type Seccion struct {
	ID          int64
	Titulo      string
	Ubicaciones []string // Location[].path
	Refrescando bool
}

// directorioSeccion es un Directory de /library/sections.
type directorioSeccion struct {
	Key        modelo.Numero      `json:"key"`
	Title      modelo.Texto       `json:"title"`
	Type       modelo.Texto       `json:"type"`
	Refreshing json.RawMessage    `json:"refreshing"`
	Location   []ubicacionSeccion `json:"Location"`
}

// ubicacionSeccion es Location[] de una sección.
type ubicacionSeccion struct {
	Path modelo.Texto `json:"path"`
}

// respuestaSecciones es el cuerpo de GET /library/sections.
type respuestaSecciones struct {
	MediaContainer struct {
		Directory []directorioSeccion `json:"Directory"`
	} `json:"MediaContainer"`
}

// Secciones devuelve las secciones de música (type "artist") en el orden de
// Plex.
func (p *Plex) Secciones(ctx context.Context, srv plex.Servidor) ([]Seccion, error) {
	var respuesta respuestaSecciones
	if err := p.Cliente.JSON(ctx, srv.BaseURI, "/library/sections", p.opciones(srv), &respuesta); err != nil {
		return nil, err
	}
	secciones := make([]Seccion, 0, len(respuesta.MediaContainer.Directory))
	for _, d := range respuesta.MediaContainer.Directory {
		if d.Type != "artist" {
			continue
		}
		s := Seccion{
			ID:          d.Key.Entero(),
			Titulo:      string(d.Title),
			Refrescando: verdadero(d.Refreshing),
		}
		for _, u := range d.Location {
			s.Ubicaciones = append(s.Ubicaciones, p.Traductor.Actual().LocalOIgual(string(u.Path)))
		}
		secciones = append(secciones, s)
	}
	return secciones, nil
}

// SeccionDeRuta devuelve la sección cuya ubicación contiene ruta (por
// componentes), la primera que case.
func SeccionDeRuta(secciones []Seccion, ruta string) (Seccion, bool) {
	for _, s := range secciones {
		for _, u := range s.Ubicaciones {
			if dentroDeRuta(u, ruta) {
				return s, true
			}
		}
	}
	return Seccion{}, false
}

// EscanearCarpeta pide el escaneo parcial y espera a que la sección deje de
// refrescar. terminado=false si venció TopeEscaneo (no es error).
func (p *Plex) EscanearCarpeta(ctx context.Context, srv plex.Servidor, seccion int64, carpeta string) (bool, error) {
	rutaPlex := carpeta
	if traductor := p.Traductor.Actual(); traductor.Hay() {
		traducida, ok := traductor.APlex(carpeta)
		if !ok {
			return false, fallo.Nuevo(400, fmt.Sprintf("«%s» no está dentro de tus carpetas de música", carpeta))
		}
		rutaPlex = traducida
	}
	valores := url.Values{}
	valores.Set("path", rutaPlex)
	ruta := "/library/sections/" + js.CodificarComponente(strconv.FormatInt(seccion, 10)) +
		"/refresh?" + valores.Encode()
	respuesta, err := p.Cliente.Pedir(ctx, srv.BaseURI, ruta, p.opciones(srv))
	if err != nil {
		return false, err
	}
	estado := respuesta.StatusCode
	respuesta.Body.Close()
	if estado < 200 || estado > 299 {
		return false, fallo.Nuevo(estado, fmt.Sprintf("Plex rechazó el cambio (%d)", estado))
	}
	return p.esperarEscaneo(ctx, srv, seccion)
}

// esperarEscaneo sondea la sección hasta que deje de refrescar. Primero espera
// a verla refrescando o a que pase esperaInicio (el escaneo pudo acabar antes
// del primer sondeo), y luego hasta que refreshing sea false. Pasado
// topeEscaneo desde el principio devuelve false sin error.
func (p *Plex) esperarEscaneo(ctx context.Context, srv plex.Servidor, seccion int64) (bool, error) {
	inicio := time.Now()
	fin := inicio.Add(p.topeEscaneo)
	limiteInicio := inicio.Add(p.esperaInicio)
	vistoRefresco := false
	sondeo := time.NewTicker(p.intervalo)
	defer sondeo.Stop()

	for {
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-sondeo.C:
			restante := time.Until(fin)
			if restante <= 0 {
				return false, nil
			}
			// Cada sondeo se acota con lo que queda de tope, para no pasarse.
			ctxSondeo, cancelar := context.WithTimeout(ctx, restante)
			secciones, err := p.Secciones(ctxSondeo, srv)
			agotado := ctxSondeo.Err() != nil
			cancelar()
			if err != nil {
				if ctx.Err() != nil {
					return false, ctx.Err()
				}
				if agotado {
					return false, nil // venció el tope acotado
				}
				// Plex se atasca mientras escanea: se registra y se sigue.
				log.Printf("[plexed] sondeo de escaneo falló: %v", err)
				continue
			}
			refrescando := false
			for _, s := range secciones {
				if s.ID == seccion {
					refrescando = s.Refrescando
					break
				}
			}
			if vistoRefresco {
				if !refrescando {
					return true, nil
				}
				continue
			}
			if refrescando {
				vistoRefresco = true
				continue
			}
			if time.Now().After(limiteInicio) {
				return true, nil
			}
		}
	}
}

// VaciarPapelera vacía la papelera de la sección.
func (p *Plex) VaciarPapelera(ctx context.Context, srv plex.Servidor, seccion int64) error {
	ruta := "/library/sections/" + js.CodificarComponente(strconv.FormatInt(seccion, 10)) + "/emptyTrash"
	respuesta, err := p.Cliente.Pedir(ctx, srv.BaseURI, ruta,
		plex.Opciones{Token: srv.Token, Metodo: "PUT", Plazo: PlazoPeticion})
	if err != nil {
		return err
	}
	estado := respuesta.StatusCode
	respuesta.Body.Close()
	if estado < 200 || estado > 299 {
		return fallo.Nuevo(estado, fmt.Sprintf("Plex rechazó el cambio (%d)", estado))
	}
	return nil
}

// opciones son las de una petición de lectura a Plex.
func (p *Plex) opciones(srv plex.Servidor) plex.Opciones {
	return plex.Opciones{Token: srv.Token, Plazo: PlazoPeticion}
}

// verdadero es la lista blanca de Node para un campo crudo: true, 1, "1" o
// "true". La usan refreshing y locked.
func verdadero(crudo json.RawMessage) bool {
	s := string(crudo)
	return s == "true" || s == "1" || s == `"1"` || s == `"true"`
}

// dentroDeRuta compara por componentes: true si `objetivo` está dentro de
// `base` o es `base`. `/x/MUSICA-FLACX` no cae dentro de `/x/MUSICA-FLAC`.
func dentroDeRuta(base, objetivo string) bool {
	rel, err := filepath.Rel(base, objetivo)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return true
}
