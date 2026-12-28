// Rutas del catálogo de Radio Browser.
package radio

import (
	"net/http"
	"strconv"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/radio/catalogo"
	"lauds/modules/lauds/servidor/web"
)

// registrarCatalogo añade GET /api/radio/catalogo y
// GET /api/radio/catalogo/paises.
func (r *Rutas) registrarCatalogo(e *web.Enrutador) {
	e.Registrar("GET", "/api/radio/catalogo", r.catalogoBuscar)
	e.Registrar("GET", "/api/radio/catalogo/paises", r.catalogoPaises)
}

// catalogoBuscar es GET /api/radio/catalogo: busca en Radio Browser con los
// filtros de la query y devuelve sus emisoras.
func (r *Rutas) catalogoBuscar(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	consulta := req.URL.Query()
	limite := 0
	if valor := consulta.Get("limite"); valor != "" {
		num, err := strconv.Atoi(valor)
		if err != nil {
			return fallo.Nuevo(http.StatusBadRequest, "El límite tiene que ser un número entero")
		}
		limite = num
	}
	encontradas, err := r.catalogo.Buscar(req.Context(), catalogo.Consulta{
		Nombre:   consulta.Get("nombre"),
		Pais:     consulta.Get("pais"),
		Etiqueta: consulta.Get("etiqueta"),
		Limite:   limite,
	})
	if err != nil {
		return err
	}
	web.EnviarJSON(w, http.StatusOK, encontradas, nil)
	return nil
}

// catalogoPaises es GET /api/radio/catalogo/paises.
func (r *Rutas) catalogoPaises(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	if err := r.comprobar(req, true); err != nil {
		return err
	}
	paises, err := r.catalogo.Paises(req.Context())
	if err != nil {
		return err
	}
	web.EnviarJSON(w, http.StatusOK, paises, nil)
	return nil
}
