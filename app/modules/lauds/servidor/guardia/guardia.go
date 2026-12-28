// Paquete guardia envuelve el manejador del servidor en modo local para que
// solo atienda a la ventana de lauds de este arranque.
//
// Tres comprobaciones, en este orden: el Host tiene que ser la IP y el puerto
// exactos (frena el reenlace DNS), un Origin que venga tiene que ser el propio,
// y el secreto de arranque vale como consulta en la primera navegación o como
// cookie en todas las demás. Lo que no pase se queda en un 403 que no dice qué
// regla falló.
package guardia

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/web"
)

const (
	// ParametroSecreto es la query de la primera navegación, la que deja la
	// cookie y desaparece de la URL con un 303.
	ParametroSecreto = "lauds_secreto"
	// NombreCookie es la cookie que guarda el secreto mientras viva el
	// proceso de WebView2.
	NombreCookie = "lauds_local"
)

const (
	prefijoAPI = "/api/"
	// mensajeAPI es el 403 de la API; pub-web-entrada lo enseña en
	// errores-servidor.js.
	mensajeAPI = "Acceso no autorizado: abre lauds desde su ventana"
	// textoNavegador es el 403 de la web, el que se ve al abrir el puerto a
	// mano.
	textoNavegador = "Esta dirección solo se abre desde la ventana de lauds."
)

// NuevoSecreto devuelve 32 bytes de crypto/rand en hexadecimal. Uno por
// arranque: no se escribe a mano en disco ni se registra, pero WebView2 lo deja
// en su carpeta de datos (EBWebView/Default/History y Favicons), así que no
// desaparece; cambia en cada arranque y lo que quede no sirve para el siguiente.
func NuevoSecreto() (string, error) {
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		return "", fmt.Errorf("no se pudo generar el secreto de arranque: %w", err)
	}
	return hex.EncodeToString(bytes), nil
}

// Nuevo devuelve la guardia que envuelve siguiente. El Host tiene que ser
// exactamente 127.0.0.1:<puerto>; localhost no vale porque localStorage va por
// origen y la ventana siempre usa la IP.
func Nuevo(puerto int, secreto string, siguiente http.Handler) http.Handler {
	host := fmt.Sprintf("127.0.0.1:%d", puerto)
	origen := "http://" + host
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host {
			rechazar(w, r)
			return
		}
		if pedido := r.Header.Get("Origin"); pedido != "" && pedido != origen {
			rechazar(w, r)
			return
		}
		if valor, viene := secretoEnLaQuery(r.URL.RawQuery); viene {
			if (r.Method != http.MethodGet && r.Method != http.MethodHead) || !iguales(valor, secreto) {
				rechazar(w, r)
				return
			}
			http.SetCookie(w, &http.Cookie{
				Name:     NombreCookie,
				Value:    secreto,
				Path:     "/",
				HttpOnly: true,
				SameSite: http.SameSiteStrictMode,
			})
			web.Enviar(w, http.StatusSeeOther, nil, map[string]string{"Location": destino(r)})
			return
		}
		cookie, err := r.Cookie(NombreCookie)
		if err != nil || !iguales(cookie.Value, secreto) {
			rechazar(w, r)
			return
		}
		siguiente.ServeHTTP(w, r)
	})
}

// rechazar responde el 403 de la guardia sin decir qué regla falló: JSON en la
// API y texto en la web.
func rechazar(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, prefijoAPI) {
		web.EnviarError(w, fallo.Nuevo(http.StatusForbidden, mensajeAPI))
		return
	}
	web.Enviar(w, http.StatusForbidden, []byte(textoNavegador), map[string]string{
		"Content-Type": "text/plain; charset=utf-8",
	})
}

// destino devuelve la misma ruta y la misma consulta sin el parámetro del
// secreto, conservando el orden del resto.
func destino(r *http.Request) string {
	ruta := r.URL.EscapedPath()
	if ruta == "" {
		ruta = "/"
	}
	// Colapsar las barras iniciales evita que una ruta como //evil.example/ se
	// convierta en un Location protocolo-relativo y saque del origen.
	for strings.HasPrefix(ruta, "//") {
		ruta = ruta[1:]
	}
	if resto := sinParametroSecreto(r.URL.RawQuery); resto != "" {
		return ruta + "?" + resto
	}
	return ruta
}

// secretoEnLaQuery dice si la consulta trae el parámetro del secreto y con qué
// valor, ya descodificado.
func secretoEnLaQuery(raw string) (string, bool) {
	for _, parte := range strings.Split(raw, "&") {
		clave, ok := claveDe(parte)
		if !ok || clave != ParametroSecreto {
			continue
		}
		valor := ""
		if i := strings.IndexByte(parte, '='); i >= 0 {
			valor = parte[i+1:]
			if descodificado, err := url.QueryUnescape(valor); err == nil {
				valor = descodificado
			}
		}
		return valor, true
	}
	return "", false
}

// sinParametroSecreto quita los pares del secreto y deja el resto tal cual.
func sinParametroSecreto(raw string) string {
	partes := strings.Split(raw, "&")
	resto := partes[:0]
	for _, parte := range partes {
		if clave, ok := claveDe(parte); ok && clave == ParametroSecreto {
			continue
		}
		resto = append(resto, parte)
	}
	return strings.Join(resto, "&")
}

// claveDe devuelve la clave descodificada de un par de la consulta.
func claveDe(parte string) (string, bool) {
	clave := parte
	if i := strings.IndexByte(parte, '='); i >= 0 {
		clave = parte[:i]
	}
	descodificada, err := url.QueryUnescape(clave)
	if err != nil {
		return "", false
	}
	return descodificada, true
}

// iguales compara sin filtrar por tiempo qué byte falla. Un valor vacío nunca
// vale: sin secreto de arranque la guardia no debe dejar pasar nada.
func iguales(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
