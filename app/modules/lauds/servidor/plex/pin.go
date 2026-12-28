// Acceso por PIN a plex.tv y cuenta asociada a un token.
//
// plex.tv deja entrar sin contraseña: se crea un PIN, se abre la página de
// autorización en el navegador y se sondea hasta que la cuenta lo reclama.
package plex

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/version"
)

// topeCuerpoPIN limita lo que se lee de las respuestas de plex.tv.
const topeCuerpoPIN = 1 << 16

// PIN es el código de un solo uso con el que plex.tv autoriza una cuenta.
type PIN struct {
	ID   int64  `json:"id"`
	Code string `json:"code"`
}

// CrearPIN pide a plex.tv un PIN nuevo para el acceso por navegador.
func (c *Cliente) CrearPIN(ctx context.Context) (PIN, error) {
	const ruta = "/api/v2/pins?strong=true"
	respuesta, err := c.pedir(ctx, c.PlexTV, ruta, Opciones{Metodo: http.MethodPost}, "plex.tv")
	if err != nil {
		return PIN{}, err
	}
	defer respuesta.Body.Close()

	if respuesta.StatusCode < 200 || respuesta.StatusCode > 299 {
		descartarCuerpoPIN(respuesta)
		return PIN{}, fallo.Nuevo(502, "plex.tv no devolvió un PIN")
	}
	datos, err := c.leerCuerpoPIN(ctx, respuesta, ruta)
	if err != nil {
		return PIN{}, err
	}

	var pin PIN
	if err := json.Unmarshal(datos, &pin); err != nil || pin.ID == 0 || pin.Code == "" {
		return PIN{}, fallo.Nuevo(502, "plex.tv no devolvió un PIN")
	}
	return pin, nil
}

// ConsultarPIN pregunta si la cuenta ya reclamó el PIN. Devuelve "" mientras
// siga sin reclamar.
func (c *Cliente) ConsultarPIN(ctx context.Context, pin PIN) (string, error) {
	ruta := "/api/v2/pins/" + strconv.FormatInt(pin.ID, 10) + "?code=" + url.QueryEscape(pin.Code)
	respuesta, err := c.pedir(ctx, c.PlexTV, ruta, Opciones{}, "plex.tv")
	if err != nil {
		return "", err
	}
	defer respuesta.Body.Close()

	if respuesta.StatusCode == http.StatusNotFound {
		descartarCuerpoPIN(respuesta)
		return "", fallo.Nuevo(410, "El PIN caducó: vuelve a pulsar «Entrar con Plex»")
	}
	if respuesta.StatusCode < 200 || respuesta.StatusCode > 299 {
		descartarCuerpoPIN(respuesta)
		return "", fallo.Nuevo(502, "plex.tv no devolvió el PIN")
	}
	datos, err := c.leerCuerpoPIN(ctx, respuesta, ruta)
	if err != nil {
		return "", err
	}

	var sobre struct {
		AuthToken *string `json:"authToken"`
	}
	if err := json.Unmarshal(datos, &sobre); err != nil {
		return "", fallo.Nuevo(502, "Respuesta de plex.tv no es JSON")
	}
	if sobre.AuthToken == nil {
		return "", nil
	}
	return *sobre.AuthToken, nil
}

// UsuarioDeToken devuelve la cuenta dueña del token, con el token puesto.
func (c *Cliente) UsuarioDeToken(ctx context.Context, token string) (Usuario, error) {
	const ruta = "/api/v2/user"
	respuesta, err := c.pedir(ctx, c.PlexTV, ruta, Opciones{Token: token}, "plex.tv")
	if err != nil {
		return Usuario{}, err
	}
	defer respuesta.Body.Close()

	if respuesta.StatusCode == http.StatusUnauthorized {
		descartarCuerpoPIN(respuesta)
		return Usuario{}, fallo.Nuevo(401, "plex.tv no acepta esa sesión: vuelve a entrar")
	}
	if respuesta.StatusCode < 200 || respuesta.StatusCode > 299 {
		descartarCuerpoPIN(respuesta)
		return Usuario{}, fallo.Nuevo(502, "plex.tv no devolvió tu cuenta")
	}
	datos, err := c.leerCuerpoPIN(ctx, respuesta, ruta)
	if err != nil {
		return Usuario{}, err
	}

	var usuario Usuario
	if err := json.Unmarshal(datos, &usuario); err != nil {
		return Usuario{}, fallo.Nuevo(502, "Respuesta de plex.tv no es JSON")
	}
	if usuario.UUID == "" {
		return Usuario{}, fallo.Nuevo(502, "plex.tv no dio un identificador para tu cuenta")
	}
	usuario.AuthToken = token
	return usuario, nil
}

// URLAccesoPIN es la página donde la cuenta introduce el código del PIN.
func (c *Cliente) URLAccesoPIN(pin PIN) string {
	valores := url.Values{}
	valores.Set("clientID", c.IDCliente)
	valores.Set("code", pin.Code)
	valores.Set("context[device][product]", version.Nombre)
	return "https://app.plex.tv/auth#?" + valores.Encode()
}

// leerCuerpoPIN lee el cuerpo con tope y traduce el fallo de red.
func (c *Cliente) leerCuerpoPIN(ctx context.Context, respuesta *http.Response, ruta string) ([]byte, error) {
	datos, err := io.ReadAll(io.LimitReader(respuesta.Body, topeCuerpoPIN))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, c.falloConexion(c.PlexTV, ruta, "plex.tv", err)
	}
	return datos, nil
}

// descartarCuerpoPIN vacía el cuerpo para poder reutilizar la conexión.
func descartarCuerpoPIN(respuesta *http.Response) {
	io.Copy(io.Discard, io.LimitReader(respuesta.Body, topeCuerpoPIN))
}
