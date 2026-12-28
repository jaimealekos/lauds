// Acceso por PIN de plex.tv desde la web.
//
// POST /api/auth/pin pide un PIN y guarda la sesión a la espera; GET
// /api/auth/pin sondea hasta que la cuenta lo reclame y entonces termina el
// mismo camino que el acceso por contraseña.
package cuenta

import (
	"errors"
	"net/http"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/sesiones"
	"lauds/modules/lauds/servidor/web"
)

// intervaloSondeoPIN es lo que la web espera entre sondeos, en milisegundos:
// lo que pide la guía de Plex.
const intervaloSondeoPIN = 1000

// respuestaPIN es la respuesta 200 de POST /api/auth/pin.
type respuestaPIN struct {
	URL         string `json:"url"`
	IntervaloMs int    `json:"intervaloMs"`
}

// respuestaEstadoPIN es la respuesta 200 de GET /api/auth/pin mientras el PIN
// sigue sin reclamar.
type respuestaEstadoPIN struct {
	Listo bool `json:"listo"`
}

// nuevoPIN equivale a POST /api/auth/pin: crea el PIN y lo deja pendiente en la
// sesión.
func (c *Rutas) nuevoPIN(w http.ResponseWriter, r *http.Request, _ web.Params) error {
	s := c.Sesiones.Asegurar(w, r)

	pin, err := c.Plex.CrearPIN(r.Context())
	if err != nil {
		return err
	}
	c.Sesiones.Actualizar(s.ID, func(x *sesiones.Sesion) {
		copia := pin
		x.PendingPIN = &copia
	})

	web.EnviarJSON(w, 200, respuestaPIN{
		URL:         c.Plex.URLAccesoPIN(pin),
		IntervaloMs: intervaloSondeoPIN,
	}, nil)
	return nil
}

// estadoPIN equivale a GET /api/auth/pin: un sondeo del PIN pendiente.
func (c *Rutas) estadoPIN(w http.ResponseWriter, r *http.Request, _ web.Params) error {
	s, ok := c.Sesiones.Obtener(r)
	if !ok || s.PendingPIN == nil {
		return fallo.Nuevo(400, "Primero pulsa «Entrar con Plex»")
	}

	token, err := c.Plex.ConsultarPIN(r.Context(), *s.PendingPIN)
	if err != nil {
		var propio *fallo.Error
		if errors.As(err, &propio) && propio.Estado == 410 {
			c.Sesiones.Actualizar(s.ID, func(x *sesiones.Sesion) { x.PendingPIN = nil })
		}
		return err
	}
	if token == "" {
		web.EnviarJSON(w, 200, respuestaEstadoPIN{Listo: false}, nil)
		return nil
	}

	c.Sesiones.Actualizar(s.ID, func(x *sesiones.Sesion) { x.PendingPIN = nil })
	usuarioPlex, err := c.Plex.UsuarioDeToken(r.Context(), token)
	if err != nil {
		return err
	}
	return c.ofrecerServidores(r.Context(), w, s, usuarioPlex, true)
}
