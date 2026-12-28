// La valoración de una pista y la edición de metadatos de Plex.
//
// Porta de server/server.js CAMPOS_META y editarMeta (1357-1375), el
// PUT /api/rate/:key (1134-1157) y las dos rutas de metadatos (1407-1435).
// editarMeta escribe siempre por /library/metadata/{key} y deja los campos
// bloqueados para que el siguiente refresco del agente de Plex no pise la
// corrección del usuario.
package biblioteca

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/js"
	"lauds/modules/lauds/servidor/modelo"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/web"
)

const (
	// plazoEdicion es el timeoutMs de la escritura de metadatos en Plex.
	plazoEdicion = 20 * time.Second
	// maximoEdiciones es el tope de cambios de POST /api/meta/batch.
	maximoEdiciones = 2000
	// notaQuitada es el rating que Plex entiende como «sin nota».
	notaQuitada = "-1"
)

// camposMeta es CAMPOS_META: los únicos campos de metadatos que se escriben.
// Cualquier otro se ignora sin avisar.
var camposMeta = map[string]bool{
	"title": true, "titleSort": true, "originalTitle": true,
	"index": true, "year": true, "summary": true,
}

// cuerpoNota es el cuerpo de PUT /api/rate/:key.
type cuerpoNota struct {
	Rating *float64 `json:"rating"` // nil si falta o vale null
}

// cuerpoEdicion es el cuerpo de PUT /api/meta/:key.
type cuerpoEdicion struct {
	Fields  map[string]json.RawMessage `json:"fields"`
	Section modelo.Numero              `json:"section"`
}

// cuerpoTanda es el cuerpo de POST /api/meta/batch.
type cuerpoTanda struct {
	Edits   []edicion     `json:"edits"`
	Section modelo.Numero `json:"section"`
}

// edicion es un elemento de edits. Key viaja cruda porque vuelve tal cual en
// la lista de errores.
type edicion struct {
	Key    json.RawMessage            `json:"key"`
	Fields map[string]json.RawMessage `json:"fields"`
}

// respuestaTanda es el cuerpo 200 de POST /api/meta/batch.
type respuestaTanda struct {
	OK      bool           `json:"ok"`
	Hechos  int            `json:"hechos"`
	Errores []errorEdicion `json:"errores"` // nunca nil: sale []
}

// errorEdicion es un elemento de errores.
type errorEdicion struct {
	Key   json.RawMessage `json:"key"`
	Error string          `json:"error"`
}

// textoJS es el String(valor) de JavaScript sobre un valor recién salido de
// JSON.parse. Un nil o un null dan ""; un texto, su texto; una lista, cada
// elemento por textoJS unido con ","; un objeto, "[object Object]"; y un
// número o un booleano, sus bytes tal cual (que es como los escribe
// JSON.stringify).
func textoJS(crudo json.RawMessage) string {
	if len(crudo) == 0 || string(crudo) == "null" {
		return ""
	}
	switch crudo[0] {
	case '"':
		var s string
		if err := json.Unmarshal(crudo, &s); err != nil {
			return ""
		}
		return s
	case '[':
		var elementos []json.RawMessage
		if err := json.Unmarshal(crudo, &elementos); err != nil {
			return ""
		}
		textos := make([]string, 0, len(elementos))
		for _, elemento := range elementos {
			textos = append(textos, textoJS(elemento))
		}
		return strings.Join(textos, ",")
	case '{':
		return "[object Object]"
	default:
		return string(crudo)
	}
}

// editarMeta equivale a editarMeta (server.js 1359-1375): escribe en Plex los
// campos del elemento y los deja bloqueados.
func (b *Rutas) editarMeta(ctx context.Context, servidor plex.Servidor, clave string, campos map[string]json.RawMessage) error {
	valores := url.Values{}
	n := 0
	for campo, val := range campos {
		if !camposMeta[campo] {
			continue
		}
		var objeto map[string]json.RawMessage
		bloquear := false
		if len(val) > 0 && val[0] == '{' && json.Unmarshal(val, &objeto) == nil {
			_, bloquear = objeto["locked"]
		}
		valor := val
		if bloquear {
			valor = objeto["value"]
		}
		valores.Set(campo+".value", textoJS(valor))
		if bloquear {
			if veraz(objeto["locked"]) {
				valores.Set(campo+".locked", "1")
			} else {
				valores.Set(campo+".locked", "0")
			}
		} else {
			valores.Set(campo+".locked", "1")
		}
		n++
	}
	if n == 0 {
		return fallo.Nuevo(400, "Nada que cambiar")
	}

	ruta := "/library/metadata/" + js.CodificarComponente(clave) + "?" + valores.Encode()
	respuesta, err := b.Plex.Pedir(ctx, servidor.BaseURI, ruta,
		plex.Opciones{Token: servidor.Token, Metodo: "PUT", Plazo: plazoEdicion})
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

// valorar equivale a PUT /api/rate/:key (server.js 1134-1157).
func (b *Rutas) valorar(w http.ResponseWriter, r *http.Request, p web.Params) error {
	servidor, err := b.Sesiones.Servidor(r)
	if err != nil {
		return err
	}

	var cuerpo cuerpoNota
	if err := leerObjeto(r, &cuerpo); err != nil {
		return err
	}

	nota := notaQuitada
	if cuerpo.Rating != nil {
		nota = strconv.FormatFloat(*cuerpo.Rating, 'f', -1, 64)
	}
	valores := url.Values{}
	valores.Set("key", p["key"])
	valores.Set("identifier", "com.plexapp.plugins.library")
	valores.Set("rating", nota)

	respuesta, err := b.Plex.Pedir(r.Context(), servidor.BaseURI, "/:/rate?"+valores.Encode(),
		plex.Opciones{Token: servidor.Token, Metodo: "PUT"})
	if err != nil {
		return err
	}
	estado := respuesta.StatusCode
	respuesta.Body.Close()
	if estado < 200 || estado > 299 {
		return fallo.Nuevo(estado, "No se pudo valorar")
	}

	// Plex aceptó: se apunta la nota para el índice en caché. Una nota
	// negativa se apunta como quitada, igual que en Node.
	var apuntada *float64
	if cuerpo.Rating != nil && *cuerpo.Rating >= 0 {
		valor := *cuerpo.Rating
		apuntada = &valor
	}
	b.Indice.ApuntarNota(servidor, claveDeTexto(p["key"]), apuntada)

	web.EnviarJSON(w, 200, respuestaOK{OK: true}, nil)
	return nil
}

// editar equivale a PUT /api/meta/:key (server.js 1408-1414).
func (b *Rutas) editar(w http.ResponseWriter, r *http.Request, p web.Params) error {
	servidor, err := b.Sesiones.Servidor(r)
	if err != nil {
		return err
	}

	var cuerpo cuerpoEdicion
	if err := leerObjeto(r, &cuerpo); err != nil {
		return err
	}
	if err := b.editarMeta(r.Context(), servidor, p["key"], cuerpo.Fields); err != nil {
		return err
	}
	if seccion := cuerpo.Section.Entero(); seccion != 0 {
		b.reindex.programar(servidor, seccion)
	}
	web.EnviarJSON(w, 200, respuestaOK{OK: true}, nil)
	return nil
}

// editarTanda equivale a POST /api/meta/batch (server.js 1418-1435).
func (b *Rutas) editarTanda(w http.ResponseWriter, r *http.Request, _ web.Params) error {
	servidor, err := b.Sesiones.Servidor(r)
	if err != nil {
		return err
	}

	var cuerpo cuerpoTanda
	if err := leerObjeto(r, &cuerpo); err != nil {
		return err
	}
	if len(cuerpo.Edits) == 0 {
		return fallo.Nuevo(400, "Nada que cambiar")
	}
	if len(cuerpo.Edits) > maximoEdiciones {
		return fallo.Nuevo(400, "Demasiados cambios de una vez")
	}

	errores := make([]errorEdicion, 0)
	hechos := 0
	for _, e := range cuerpo.Edits {
		err := b.editarMeta(r.Context(), servidor, textoJS(e.Key), e.Fields)
		if err != nil {
			errores = append(errores, errorEdicion{Key: e.Key, Error: err.Error()})
			continue
		}
		hechos++
	}
	if seccion := cuerpo.Section.Entero(); seccion != 0 {
		b.reindex.programar(servidor, seccion)
	}
	web.EnviarJSON(w, 200, respuestaTanda{OK: true, Hechos: hechos, Errores: errores}, nil)
	return nil
}

// claveDeTexto es el +params.key de Node saturado a los enteros de 64 bits.
func claveDeTexto(s string) int64 {
	v := modelo.NumeroDeTexto(s)
	if v >= math.MaxInt64 {
		return math.MaxInt64
	}
	if v <= math.MinInt64 {
		return math.MinInt64
	}
	return int64(v)
}
