package web

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	"lauds/modules/lauds/servidor/fallo"
)

// Params son los parámetros de una ruta, por nombre. Se pasan al manejador ya
// descodificados.
type Params map[string]string

// Manejador atiende una petición que ha casado con una ruta. Devuelve error
// para que un fallo se traduzca a la respuesta correspondiente.
type Manejador func(w http.ResponseWriter, r *http.Request, p Params) error

// ruta es una ruta registrada, con su expresión ya compilada.
type ruta struct {
	metodo     string
	expresion  *regexp.Regexp
	parametros []string
	manejador  Manejador
}

// Enrutador guarda las rutas de la API en orden de registro. La primera que
// casa es la que atiende.
type Enrutador struct {
	rutas []ruta
}

// NuevoEnrutador crea un enrutador sin rutas.
func NuevoEnrutador() *Enrutador {
	return &Enrutador{}
}

// Registrar añade una ruta con su método y su patrón. Cada tramo que empieza
// por «:» es un parámetro que casa con un segmento; el resto casa literal.
func (e *Enrutador) Registrar(metodo, patron string, m Manejador) {
	tramos := strings.Split(patron, "/")
	parametros := make([]string, 0)
	partes := make([]string, 0, len(tramos))
	for _, tramo := range tramos {
		if strings.HasPrefix(tramo, ":") {
			parametros = append(parametros, tramo[1:])
			partes = append(partes, "([^/]+)")
			continue
		}
		partes = append(partes, regexp.QuoteMeta(tramo))
	}
	e.rutas = append(e.rutas, ruta{
		metodo:     metodo,
		expresion:  regexp.MustCompile("^" + strings.Join(partes, "/") + "$"),
		parametros: parametros,
		manejador:  m,
	})
}

// Atender busca la primera ruta registrada cuyo método coincida exactamente y
// cuyo patrón case con el camino escapado de la petición. Sin ninguna devuelve
// false sin escribir nada. Con una: descodifica los parámetros (400 si no son
// UTF-8 válido), exige la cabecera X-GB en las mutaciones (403) y llama al
// manejador dentro de Proteger. En los tres casos devuelve true.
func (e *Enrutador) Atender(w http.ResponseWriter, r *http.Request) bool {
	camino := r.URL.EscapedPath()
	for _, rt := range e.rutas {
		if rt.metodo != r.Method {
			continue
		}
		coincidencia := rt.expresion.FindStringSubmatch(camino)
		if coincidencia == nil {
			continue
		}
		params := make(Params, len(rt.parametros))
		malCodificada := false
		for i, nombre := range rt.parametros {
			valor, err := url.PathUnescape(coincidencia[i+1])
			if err != nil || !utf8.ValidString(valor) {
				malCodificada = true
				break
			}
			params[nombre] = valor
		}
		if malCodificada {
			EnviarError(w, fallo.Nuevo(http.StatusBadRequest, "Ruta mal codificada"))
			return true
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get("X-GB") != "1" {
			EnviarError(w, fallo.Nuevo(http.StatusForbidden, "Falta cabecera X-GB"))
			return true
		}
		Proteger(w, r, func(w http.ResponseWriter, r *http.Request) error {
			return rt.manejador(w, r, params)
		})
		return true
	}
	return false
}
