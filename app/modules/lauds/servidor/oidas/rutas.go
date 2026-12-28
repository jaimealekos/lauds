// Rutas de los ajustes de oídas: GET /api/oidas y PUT /api/oidas/:key.
//
// Exigen sesión con su servidor de Plex. Cambiar pide además la opción «Cheat
// codes» encendida; leer no, para que los números ya cambiados sigan a la
// vista con la opción apagada.
// No hablan con Plex: todo se guarda en el almacén del paquete.
package oidas

import (
	"fmt"
	"net/http"
	"strconv"

	"lauds/modules/lauds/servidor/ajustes"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/sesiones"
	"lauds/modules/lauds/servidor/web"
)

// AjusteMinimo y AjusteMaximo acotan el ajuste que admite la ruta.
const (
	AjusteMinimo = -999999
	AjusteMaximo = 999999
)

// mensajeApagado es el 403 cuando la opción «Cheat codes» está apagada.
const mensajeApagado = "La opción «Cheat codes» está apagada: actívala en Ajustes › Sonido"

// Rutas atiende los ajustes de oídas de la sesión.
type Rutas struct {
	Almacen  *Almacen
	Sesiones *sesiones.Almacen
	Ajustes  func() ajustes.Ajustes
}

// respuestaLeer es el cuerpo de GET /api/oidas.
type respuestaLeer struct {
	Ajustes map[string]int `json:"ajustes"`
}

// respuestaOK es el cuerpo de PUT /api/oidas/:key.
type respuestaOK struct {
	OK bool `json:"ok"`
}

// Registrar añade las rutas al enrutador.
func (r *Rutas) Registrar(e *web.Enrutador) {
	e.Registrar(http.MethodGet, "/api/oidas", r.leer)
	e.Registrar(http.MethodPut, "/api/oidas/:key", r.fijar)
}

// identidad exige sesión con servidor y devuelve quién y en qué servidor se
// guardan los ajustes.
func (r *Rutas) identidad(req *http.Request) (string, string, error) {
	if r.Sesiones == nil {
		return "", "", fallo.Nuevo(http.StatusUnauthorized, "Sesión no iniciada")
	}
	s, ok := r.Sesiones.Obtener(req)
	if !ok || s.User == nil {
		return "", "", fallo.Nuevo(http.StatusUnauthorized, "Sesión no iniciada")
	}
	if s.Server == nil {
		return "", "", fallo.Nuevo(http.StatusUnauthorized, "Sesión sin servidor Plex configurado")
	}
	usuario := s.User.Username
	if usuario == "" {
		usuario = s.User.UUID
	}
	return usuario, s.Server.MachineID, nil
}

// almacen devuelve el almacén o el 503 si el montaje no lo trajo.
func (r *Rutas) almacen() (*Almacen, error) {
	if r.Almacen == nil {
		return nil, fallo.Nuevo(http.StatusServiceUnavailable, "Los ajustes de oídas no están disponibles")
	}
	return r.Almacen, nil
}

// leer atiende GET /api/oidas: los ajustes de esta sesión, objeto vacío si no
// hay ninguno.
func (r *Rutas) leer(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	usuario, maquina, err := r.identidad(req)
	if err != nil {
		return err
	}
	almacen, err := r.almacen()
	if err != nil {
		return err
	}
	web.EnviarJSON(w, http.StatusOK, respuestaLeer{Ajustes: almacen.De(usuario, maquina)}, nil)
	return nil
}

// cuerpoFijar es el cuerpo de PUT /api/oidas/:key.
type cuerpoFijar struct {
	Ajuste *int `json:"ajuste"`
}

// fijar atiende PUT /api/oidas/:key: guarda el ajuste o, con 0, lo borra.
func (r *Rutas) fijar(w http.ResponseWriter, req *http.Request, p web.Params) error {
	usuario, maquina, err := r.identidad(req)
	if err != nil {
		return err
	}
	if r.Ajustes == nil || !r.Ajustes().CheatCodes {
		return fallo.Nuevo(http.StatusForbidden, mensajeApagado)
	}
	clave, valida := normalizarClave(p["key"])
	if !valida {
		return fallo.Nuevo(http.StatusBadRequest, "La clave de la pista no es válida")
	}
	var cuerpo cuerpoFijar
	if err := web.LeerJSON(req, &cuerpo); err != nil {
		return err
	}
	if cuerpo.Ajuste == nil {
		return fallo.Nuevo(http.StatusBadRequest, "Falta el ajuste")
	}
	ajuste := *cuerpo.Ajuste
	if ajuste < AjusteMinimo || ajuste > AjusteMaximo {
		return fallo.Nuevo(http.StatusBadRequest,
			fmt.Sprintf("El ajuste tiene que ser un entero entre %d y %d", AjusteMinimo, AjusteMaximo))
	}
	almacen, err := r.almacen()
	if err != nil {
		return err
	}
	if err := almacen.Fijar(usuario, maquina, clave, ajuste); err != nil {
		return err
	}
	web.EnviarJSON(w, http.StatusOK, respuestaOK{OK: true}, nil)
	return nil
}

// normalizarClave valida la clave de pista: un entero positivo en cifras.
func normalizarClave(texto string) (string, bool) {
	if texto == "" {
		return "", false
	}
	for i := 0; i < len(texto); i++ {
		if texto[i] < '0' || texto[i] > '9' {
			return "", false
		}
	}
	n, err := strconv.ParseInt(texto, 10, 64)
	if err != nil || n <= 0 {
		return "", false
	}
	return strconv.FormatInt(n, 10), true
}
