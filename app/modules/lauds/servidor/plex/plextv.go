// Cuenta de Plex y lista de servidores de plex.tv.
//
// Porta plexTvSignin y plexTvResources de server.js: entrar en una cuenta con
// usuario y contraseña, resolver el segundo factor y pedir los servidores a los
// que esa cuenta tiene acceso.
package plex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"lauds/modules/lauds/servidor/fallo"
)

// necesitaSegundoFactor reconoce los mensajes con los que plex.tv pide el
// código de verificación, tal como los buscaba el JavaScript.
var necesitaSegundoFactor = regexp.MustCompile(`(?i)verification|verificación|code`)

// Usuario es la cuenta de Plex devuelta por plex.tv al entrar. La API v2 manda
// tipos fijos, así que se descodifica con tipos concretos.
type Usuario struct {
	AuthToken string `json:"authToken"`
	Username  string `json:"username"`
	Title     string `json:"title"`
	Email     string `json:"email"`
	Thumb     string `json:"thumb"`
	// UUID identifica la cuenta aunque cambien usuario o correo.
	UUID string `json:"uuid"`
}

// Recurso es un servidor al que la cuenta tiene acceso, con sus conexiones.
type Recurso struct {
	Name             string     `json:"name"`
	ClientIdentifier string     `json:"clientIdentifier"`
	Provides         string     `json:"provides"`
	Owned            bool       `json:"owned"`
	Product          string     `json:"product"`
	Platform         string     `json:"platform"`
	PublicAddress    string     `json:"publicAddress"`
	AccessToken      string     `json:"accessToken"`
	Connections      []Conexion `json:"connections"`
}

// Entrar equivale a plexTvSignin; codigo "" = sin código de verificación.
func (c *Cliente) Entrar(ctx context.Context, login, password, codigo string) (Usuario, error) {
	form := url.Values{}
	form.Set("login", login)
	form.Set("password", password)
	form.Set("rememberMe", "true")
	if codigo != "" {
		form.Set("verificationCode", codigo)
	}

	ruta := "/api/v2/users/signin"
	respuesta, err := c.pedir(ctx, c.PlexTV, ruta, Opciones{
		Metodo: http.MethodPost,
		Plazo:  PlazoPorDefecto,
		Cuerpo: []byte(form.Encode()),
		Cabeceras: map[string]string{
			"Content-Type": "application/x-www-form-urlencoded",
		},
	}, "plex.tv")
	if err != nil {
		return Usuario{}, err
	}
	defer respuesta.Body.Close()

	datos, err := io.ReadAll(respuesta.Body)
	if err != nil {
		if ctx.Err() != nil {
			return Usuario{}, ctx.Err()
		}
		return Usuario{}, c.falloConexion(c.PlexTV, ruta, "plex.tv", err)
	}

	if respuesta.StatusCode == http.StatusOK || respuesta.StatusCode == http.StatusCreated {
		var usuario Usuario
		// Un cuerpo vacío o que no casa no es un fallo: el JavaScript se
		// quedaba con {}.
		if err := json.Unmarshal(datos, &usuario); err != nil {
			return Usuario{}, nil
		}
		return usuario, nil
	}

	var sobre struct {
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	// Si el cuerpo no se puede analizar, la lista se queda vacía.
	_ = json.Unmarshal(datos, &sobre)
	mensajes := make([]string, 0, len(sobre.Errors))
	for _, e := range sobre.Errors {
		mensajes = append(mensajes, e.Message)
	}
	mensaje := strings.Join(mensajes, " · ")
	if mensaje == "" {
		mensaje = fmt.Sprintf("Error %d", respuesta.StatusCode)
	}
	return Usuario{}, &fallo.Error{
		Estado:      respuesta.StatusCode,
		Mensaje:     mensaje,
		Necesita2FA: respuesta.StatusCode == http.StatusUnauthorized && necesitaSegundoFactor.MatchString(mensaje),
	}
}

// Recursos equivale a plexTvResources.
func (c *Cliente) Recursos(ctx context.Context, token string) ([]Recurso, error) {
	ruta := "/api/v2/resources?includeHttps=1&includeRelay=1&includeIPv6=1"
	respuesta, err := c.pedir(ctx, c.PlexTV, ruta, Opciones{Token: token}, "plex.tv")
	if err != nil {
		return nil, err
	}
	defer respuesta.Body.Close()

	if respuesta.StatusCode < 200 || respuesta.StatusCode > 299 {
		io.Copy(io.Discard, respuesta.Body)
		return nil, fallo.Nuevo(respuesta.StatusCode, "No se pudo obtener la lista de servidores")
	}
	datos, err := io.ReadAll(respuesta.Body)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, c.falloConexion(c.PlexTV, ruta, "plex.tv", err)
	}
	recursos := make([]Recurso, 0)
	err = json.Unmarshal(datos, &recursos)
	if err == nil && recursos == nil {
		// Un null en la raíz deja la lista a nil; no es una lista de recursos.
		err = errors.New("no es una lista de recursos")
	}
	if err != nil {
		log.Printf("[plex] respuesta inesperada de %s%s: %v", origenDe(c.PlexTV), caminoSinQuery(ruta), err)
		return nil, fallo.Nuevo(502, "Respuesta de plex.tv no es JSON")
	}
	return recursos, nil
}
