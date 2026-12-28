// La ficha técnica de una pista y sus metadatos crudos.
//
// Plex no devuelve los Stream en los listados, así que la ficha se pide pista a
// pista cuando se necesita y se guarda en una caché por clave. Los metadatos
// crudos de /api/track/:key salen tal cual llegaron, sin descodificar.
package medios

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/js"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/web"
)

// datosTec es la ficha técnica, con sus cinco claves en este orden.
type datosTec struct {
	Codec string          `json:"codec"`
	Br    json.RawMessage `json:"br"`
	Hz    json.RawMessage `json:"hz"`
	Bd    json.RawMessage `json:"bd"`
	Ch    json.RawMessage `json:"ch"`
}

// respuestaPista es el cuerpo de /api/track/:key.
type respuestaPista struct {
	Track json.RawMessage `json:"track"`
}

// atenderTec sirve GET /api/tec/:key, con la caché por delante.
func (m *Rutas) atenderTec(w http.ResponseWriter, r *http.Request, p web.Params) error {
	servidor, err := m.Sesiones.Servidor(r)
	if err != nil {
		return err
	}
	clave := p["key"]
	guardada := claveTec(servidor.MachineID, clave)
	if datos, hay := m.tecGuardado(guardada); hay {
		web.EnviarJSON(w, 200, datos, nil)
		return nil
	}
	var crudo json.RawMessage
	plazo := m.plazoTec
	if plazo == 0 {
		plazo = PlazoTec
	}
	if err := m.Plex.JSON(r.Context(), servidor.BaseURI,
		"/library/metadata/"+js.CodificarComponente(clave),
		plex.Opciones{Token: servidor.Token, Plazo: plazo}, &crudo); err != nil {
		return fallo.Nuevo(502, "No se pudo consultar la pista")
	}
	md, err := primeraPista(crudo)
	if err != nil {
		return fallo.Nuevo(502, "No se pudo consultar la pista")
	}
	if !verdadero(md) {
		return fallo.Nuevo(404, "Pista no encontrada")
	}
	datos, err := datosTecnicos(md)
	if err != nil {
		return err
	}
	m.guardarTec(guardada, datos)
	web.EnviarJSON(w, 200, datos, nil)
	return nil
}

// atenderPista sirve GET /api/track/:key, con el primer Metadata crudo.
func (m *Rutas) atenderPista(w http.ResponseWriter, r *http.Request, p web.Params) error {
	servidor, err := m.Sesiones.Servidor(r)
	if err != nil {
		return err
	}
	var crudo json.RawMessage
	if err := m.Plex.JSON(r.Context(), servidor.BaseURI,
		"/library/metadata/"+js.CodificarComponente(p["key"]),
		plex.Opciones{Token: servidor.Token}, &crudo); err != nil {
		return err
	}
	md, err := primeraPista(crudo)
	if err != nil {
		return err
	}
	if !verdadero(md) {
		return fallo.Nuevo(404, "Pista no encontrada")
	}
	web.EnviarJSON(w, 200, respuestaPista{Track: md}, nil)
	return nil
}

// claveTec es la clave de cacheTec: un ratingKey solo vale dentro de su servidor,
// y el proceso atiende a sesiones de servidores distintos.
func claveTec(maquina, clave string) string {
	return maquina + "/" + clave
}

// tecGuardado lee cacheTec con el cerrojo cogido.
func (m *Rutas) tecGuardado(clave string) (json.RawMessage, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	datos, hay := m.cacheTec[clave]
	return datos, hay
}

// guardarTec guarda la ficha de clave, expulsando la más antigua si la caché
// está llena. Map.set de una clave que ya existe no cambia su puesto.
func (m *Rutas) guardarTec(clave string, datos json.RawMessage) {
	m.mu.Lock()
	defer m.mu.Unlock()
	tope := m.topeTec
	if tope == 0 {
		tope = TopeCacheTec
	}
	if m.cacheTec == nil {
		m.cacheTec = make(map[string]json.RawMessage)
	}
	if len(m.cacheTec) >= tope && len(m.ordenTec) > 0 {
		delete(m.cacheTec, m.ordenTec[0])
		m.ordenTec = m.ordenTec[1:]
	}
	if _, hay := m.cacheTec[clave]; !hay {
		m.ordenTec = append(m.ordenTec, clave)
	}
	m.cacheTec[clave] = datos
}

// primeraPista es (data.MediaContainer.Metadata || [])[0]. Si datos es nil se
// usa {}, porque plexJson devuelve {} con el cuerpo vacío.
func primeraPista(datos json.RawMessage) (json.RawMessage, error) {
	if datos == nil {
		datos = json.RawMessage("{}")
	}
	raiz, err := propiedades(datos, "MediaContainer")
	if err != nil {
		return nil, err
	}
	contenedor, err := propiedades(raiz["MediaContainer"], "Metadata")
	if err != nil {
		return nil, err
	}
	return primero(contenedor["Metadata"])
}

// datosTecnicos recorre la pista como el JavaScript y devuelve el JSON de la
// última corriente de audio, o {} si no hay ninguna. Cualquier error sale en el
// acto y lo encontrado se pierde, como con el TypeError de Node.
func datosTecnicos(md json.RawMessage) (json.RawMessage, error) {
	resultado := json.RawMessage("{}")
	propsMd, err := propiedades(md, "Media")
	if err != nil {
		return nil, err
	}
	medias, err := elementos(propsMd["Media"])
	if err != nil {
		return nil, err
	}
	for _, m := range medias {
		propsM, err := propiedades(m, "Part")
		if err != nil {
			return nil, err
		}
		partes, err := elementos(propsM["Part"])
		if err != nil {
			return nil, err
		}
		for _, p := range partes {
			propsP, err := propiedades(p, "Stream")
			if err != nil {
				return nil, err
			}
			corrientes, err := elementos(propsP["Stream"])
			if err != nil {
				return nil, err
			}
			for _, st := range corrientes {
				propsSt, err := propiedades(st, "streamType")
				if err != nil {
					return nil, err
				}
				tipo := propsSt["streamType"]
				if claseDe(tipo) != numero || numeroDe(tipo) != 2 {
					continue
				}
				codec, err := codecDe(propsSt, propsM)
				if err != nil {
					return nil, err
				}
				datos, err := json.Marshal(datosTec{
					Codec: codec,
					Br:    ceroSiNil(primerVerdadero(propsSt["bitrate"], propsM["bitrate"])),
					Hz:    ceroSiNil(primerVerdadero(propsSt["samplingRate"])),
					Bd:    ceroSiNil(primerVerdadero(propsSt["bitDepth"])),
					Ch:    ceroSiNil(primerVerdadero(propsSt["channels"], propsM["audioChannels"])),
				})
				if err != nil {
					return nil, err
				}
				resultado = datos
			}
		}
	}
	return resultado, nil
}

// codecDe es (st.codec || m.audioCodec || "").toLowerCase(). El texto de V8
// sale literal cuando el valor elegido no es un texto.
func codecDe(propsSt, propsM map[string]json.RawMessage) (string, error) {
	c := primerVerdadero(propsSt["codec"], propsM["audioCodec"])
	if c == nil {
		return "", nil
	}
	if claseDe(c) != texto {
		return "", errors.New(`(st.codec || m.audioCodec || "").toLowerCase is not a function`)
	}
	var s string
	if err := json.Unmarshal(c, &s); err != nil {
		return "", err
	}
	return strings.ToLower(s), nil
}

// ceroSiNil cambia el undefined por el 0 que Node escribe en el JSON.
func ceroSiNil(v json.RawMessage) json.RawMessage {
	if v == nil {
		return json.RawMessage("0")
	}
	return v
}
