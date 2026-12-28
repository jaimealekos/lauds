// Rutas de la cuenta y de los ajustes.
//
// Porta de server/server.js el registro con la cuenta de Plex (con el código
// 2FA cuando plex.tv lo pide), la elección del servidor de la sesión (entre los
// que ofrece plex.tv o por una URL escrita a mano), la salida, GET /api/meta
// con las bibliotecas de música del servidor elegido y GET/PUT /api/ajustes.
//
// Aquí se decide qué se guarda en la sesión; ningún token (el de la cuenta, el
// accessToken de un recurso ni el del servidor elegido) sale en una respuesta ni
// en un registro.
package cuenta

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"lauds/modules/lauds/servidor/ajustes"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/js"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/sesiones"
	"lauds/modules/lauds/servidor/version"
	"lauds/modules/lauds/servidor/web"
)

const (
	// plazoSecciones es el timeoutMs de /library/sections en /api/meta.
	plazoSecciones = 10 * time.Second
	// plazoSeccionesManual es el de /library/sections al elegir por URL.
	plazoSeccionesManual = 8 * time.Second
	// plazoIdentidadManual es el de /identity al elegir por URL.
	plazoIdentidadManual = 6 * time.Second
)

// reEsquema es el /^https?:\/\//i de server.js con clases ASCII: el (?i) de Go
// casaría también «ſ» (U+017F) con la «s», y el de JavaScript no.
var reEsquema = regexp.MustCompile(`^[hH][tT][tT][pP][sS]?://`)

// reMaquina es la lista blanca del machineIdentifier de un servidor: acaba en
// nombres de fichero (índice), así que no admite separadores de ruta.
var reMaquina = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)

// Rutas atiende las rutas de cuenta y de ajustes (server.js 631-776). Plex,
// Sesiones, Ajustes y Propietario son obligatorios.
type Rutas struct {
	Plex        *plex.Cliente     // plex.tv y los servidores Plex
	Sesiones    *sesiones.Almacen // sesiones del navegador (cookie gbsid)
	Ajustes     *ajustes.Almacen  // ajustes.json de la instalación
	Propietario *Propietario      // cuenta dueña de la instalación
	// SoloPIN deja solo el acceso por PIN; lo pone pub-modo-local.
	SoloPIN bool
	// Capacidades las rellena el servidor al montar; la web las lee en
	// /api/meta.
	Capacidades Capacidades
}

// Capacidades son las funciones disponibles en esta instalación.
type Capacidades struct {
	Laudstats  bool `json:"laudstats"`
	FechasAlta bool `json:"fechasAlta"`
	Contrasena bool `json:"contrasena"`
	Local      bool `json:"local"`
}

// cuerpoEntrar es el cuerpo de POST /api/auth/signin.
type cuerpoEntrar struct {
	Login    string `json:"login"`
	Password string `json:"password"`
	Code     string `json:"code"`
}

// cuerpoServidor es el cuerpo de POST /api/auth/server.
type cuerpoServidor struct {
	ClientIdentifier string `json:"clientIdentifier"`
	ManualURI        string `json:"manualUri"`
	ManualToken      string `json:"manualToken"`
}

// respuestaEntrar es la respuesta 200 de POST /api/auth/signin y de GET
// /api/auth/pin cuando el PIN ya se reclamó.
type respuestaEntrar struct {
	OK      bool               `json:"ok"`
	User    sesiones.Usuario   `json:"user"`
	Servers []servidorOfrecido `json:"servers"`
	Listo   bool               `json:"listo,omitempty"`
}

// servidorOfrecido es un servidor de la lista de signin. No tiene accessToken:
// nunca va al navegador.
type servidorOfrecido struct {
	Name             string             `json:"name"`
	ClientIdentifier string             `json:"clientIdentifier"`
	Owned            bool               `json:"owned"`
	Product          string             `json:"product"`
	Platform         string             `json:"platform"`
	PublicAddress    string             `json:"publicAddress"`
	Connections      []conexionOfrecida `json:"connections"`
}

// conexionOfrecida es una conexión de servidorOfrecido, con las cinco claves
// que copia server.js (sin protocol).
type conexionOfrecida struct {
	URI     string `json:"uri"`
	Local   bool   `json:"local"`
	Relay   bool   `json:"relay"`
	Address string `json:"address"`
	Port    int    `json:"port"`
}

// respuestaServidor es la respuesta 200 de POST /api/auth/server.
type respuestaServidor struct {
	OK     bool            `json:"ok"`
	Server servidorPublico `json:"server"`
}

// servidorPublico es lo que el navegador ve del servidor elegido: ni token ni
// baseUri.
type servidorPublico struct {
	Name      string `json:"name"`
	MachineID string `json:"machineId"`
}

// respuestaOK es la respuesta {"ok":true} de POST /api/auth/signout.
type respuestaOK struct {
	OK bool `json:"ok"`
}

// respuestaMeta es la respuesta de GET /api/meta. Server, Sections y
// SectionsError solo salen cuando server.js los pone.
type respuestaMeta struct {
	App           string            `json:"app"`
	Version       string            `json:"version"`
	SignedIn      bool              `json:"signedIn"`
	User          *sesiones.Usuario `json:"user"`
	Server        *servidorPublico  `json:"server,omitempty"`
	Sections      []seccion         `json:"sections,omitzero"`
	SectionsError string            `json:"sectionsError,omitempty"`
	Capacidades   Capacidades       `json:"capacidades"`
}

// seccion es una biblioteca de música de /api/meta.
type seccion struct {
	ID        int64    `json:"id"`
	Title     string   `json:"title"`
	Locations []string `json:"locations"`
}

// seccionesPlex es lo que se lee de /library/sections.
type seccionesPlex struct {
	MediaContainer *contenedorSecciones `json:"MediaContainer"`
}

// contenedorSecciones es el MediaContainer de /library/sections.
type contenedorSecciones struct {
	Directory []directorioPlex `json:"Directory"`
}

// directorioPlex es una sección de Plex; sus campos sueltos quedan crudos.
type directorioPlex struct {
	Key      json.RawMessage `json:"key"`
	Type     json.RawMessage `json:"type"`
	Title    json.RawMessage `json:"title"`
	Location []ubicacionPlex `json:"Location"`
}

// ubicacionPlex es una carpeta de una sección.
type ubicacionPlex struct {
	Path json.RawMessage `json:"path"`
}

// identidadPlex es lo que se lee de /identity al elegir por URL.
type identidadPlex struct {
	MediaContainer struct {
		MachineIdentifier string `json:"machineIdentifier"`
	} `json:"MediaContainer"`
}

// Registrar añade las ocho rutas al enrutador, en el orden de server.js.
func (c *Rutas) Registrar(e *web.Enrutador) {
	e.Registrar("POST", "/api/auth/signin", c.entrar)
	e.Registrar("POST", "/api/auth/server", c.elegirServidor)
	e.Registrar("POST", "/api/auth/signout", c.salir)
	e.Registrar("POST", "/api/auth/pin", c.nuevoPIN)
	e.Registrar("GET", "/api/auth/pin", c.estadoPIN)
	e.Registrar("GET", "/api/meta", c.meta)
	e.Registrar("GET", "/api/ajustes", c.leerAjustes)
	e.Registrar("PUT", "/api/ajustes", c.cambiarAjustes)
}

// entrar equivale a POST /api/auth/signin (server.js 631-675).
func (c *Rutas) entrar(w http.ResponseWriter, r *http.Request, _ web.Params) error {
	s := c.Sesiones.Asegurar(w, r)
	if c.SoloPIN {
		return fallo.Nuevo(404, "Esta versión de lauds entra con el botón «Entrar con Plex»")
	}

	var cuerpo cuerpoEntrar
	if err := leerObjeto(r, &cuerpo); err != nil {
		return err
	}
	if cuerpo.Login == "" || cuerpo.Password == "" {
		return fallo.Nuevo(400, "Faltan usuario o contraseña")
	}

	usuarioPlex, err := c.Plex.Entrar(r.Context(), cuerpo.Login, cuerpo.Password, cuerpo.Code)
	if err != nil {
		var propio *fallo.Error
		if errors.As(err, &propio) && propio.Necesita2FA {
			return &fallo.Error{
				Estado:      401,
				Mensaje:     "Introduce el código de verificación (2FA)",
				Necesita2FA: true,
			}
		}
		return err
	}

	if usuarioPlex.UUID == "" {
		cuenta, err := c.Plex.UsuarioDeToken(r.Context(), usuarioPlex.AuthToken)
		if err != nil {
			return err
		}
		usuarioPlex.UUID = cuenta.UUID
	}
	return c.ofrecerServidores(r.Context(), w, s, usuarioPlex, false)
}

// ofrecerServidores fija la cuenta propietaria, guarda la sesión y responde con
// los servidores de plex.tv. Admitir va antes de guardar nada en la sesión: una
// cuenta ajena no deja PendingToken ni User.
func (c *Rutas) ofrecerServidores(ctx context.Context, w http.ResponseWriter, s sesiones.Sesion, usuarioPlex plex.Usuario, listo bool) error {
	usuario := sesiones.Usuario{
		Username: usuarioPlex.Username,
		Email:    usuarioPlex.Email,
		Thumb:    usuarioPlex.Thumb,
		UUID:     usuarioPlex.UUID,
	}
	if usuario.Username == "" {
		usuario.Username = usuarioPlex.Title
	}
	if err := c.Propietario.Admitir(usuarioPlex.UUID, usuario.Username); err != nil {
		return err
	}
	c.Sesiones.Actualizar(s.ID, func(x *sesiones.Sesion) {
		copia := usuario
		x.PendingToken = usuarioPlex.AuthToken
		x.User = &copia
	})

	recursos, err := c.Plex.Recursos(ctx, usuarioPlex.AuthToken)
	if err != nil {
		return err
	}

	servidores := make([]servidorOfrecido, 0)
	pendientes := make([]sesiones.Pendiente, 0)
	for _, recurso := range recursos {
		if !strings.Contains(recurso.Provides, "server") {
			continue
		}
		conexiones := make([]conexionOfrecida, 0, len(recurso.Connections))
		for _, conexion := range recurso.Connections {
			conexiones = append(conexiones, conexionOfrecida{
				URI:     conexion.URI,
				Local:   conexion.Local,
				Relay:   conexion.Relay,
				Address: conexion.Address,
				Port:    conexion.Port,
			})
		}
		servidores = append(servidores, servidorOfrecido{
			Name:             recurso.Name,
			ClientIdentifier: recurso.ClientIdentifier,
			Owned:            recurso.Owned,
			Product:          recurso.Product,
			Platform:         recurso.Platform,
			PublicAddress:    recurso.PublicAddress,
			Connections:      conexiones,
		})
		conexionesPendiente := recurso.Connections
		if conexionesPendiente == nil {
			conexionesPendiente = make([]plex.Conexion, 0)
		}
		pendientes = append(pendientes, sesiones.Pendiente{
			Name:             recurso.Name,
			ClientIdentifier: recurso.ClientIdentifier,
			AccessToken:      recurso.AccessToken,
			Connections:      conexionesPendiente,
		})
	}
	c.Sesiones.Actualizar(s.ID, func(x *sesiones.Sesion) { x.PendingServers = pendientes })

	web.EnviarJSON(w, 200, respuestaEntrar{OK: true, User: usuario, Servers: servidores, Listo: listo}, nil)
	return nil
}

// elegirServidor equivale a POST /api/auth/server (server.js 677-718).
func (c *Rutas) elegirServidor(w http.ResponseWriter, r *http.Request, _ web.Params) error {
	s := c.Sesiones.Asegurar(w, r)

	var cuerpo cuerpoServidor
	if err := leerObjeto(r, &cuerpo); err != nil {
		return err
	}

	var servidor plex.Servidor
	var err error
	if cuerpo.ManualURI != "" {
		servidor, err = c.servidorManual(r.Context(), s, cuerpo)
	} else {
		servidor, err = c.servidorPendiente(r.Context(), s, cuerpo.ClientIdentifier)
	}
	if err != nil {
		return err
	}
	if !reMaquina.MatchString(servidor.MachineID) {
		return fallo.Nuevo(502, "El servidor no se identificó correctamente")
	}

	c.Sesiones.Actualizar(s.ID, func(x *sesiones.Sesion) {
		copia := servidor
		x.Server = &copia
		x.AccountToken = x.PendingToken
		x.PendingServers = nil
	})

	web.EnviarJSON(w, 200, respuestaServidor{
		OK:     true,
		Server: servidorPublico{Name: servidor.Nombre, MachineID: servidor.MachineID},
	}, nil)
	return nil
}

// servidorManual es la rama manualUri de POST /api/auth/server (server.js
// 681-697).
func (c *Rutas) servidorManual(ctx context.Context, s sesiones.Sesion, cuerpo cuerpoServidor) (plex.Servidor, error) {
	if s.User == nil || !c.Propietario.EsDueno(s.User.UUID) {
		return plex.Servidor{}, fallo.Nuevo(401, "Primero inicia sesión")
	}
	token := cuerpo.ManualToken
	if token == "" {
		token = s.PendingToken
	}
	if token == "" {
		return plex.Servidor{}, fallo.Nuevo(401, "Primero inicia sesión")
	}
	if !reEsquema.MatchString(cuerpo.ManualURI) {
		return plex.Servidor{}, fallo.Nuevo(400, "La URL debe empezar por http:// o https://")
	}
	if !soloOrigen(cuerpo.ManualURI) {
		return plex.Servidor{}, fallo.Nuevo(400, "La URL solo puede llevar esquema, host y puerto")
	}

	base := strings.TrimRight(cuerpo.ManualURI, "/")
	respuesta, err := c.Plex.Pedir(ctx, base, "/library/sections",
		plex.Opciones{Token: token, Plazo: plazoSeccionesManual})
	if err != nil {
		return plex.Servidor{}, err
	}
	estado := respuesta.StatusCode
	respuesta.Body.Close()
	if estado == http.StatusUnauthorized {
		return plex.Servidor{}, fallo.Nuevo(401, "Ese servidor no acepta tu cuenta")
	}
	if estado < 200 || estado > 299 {
		return plex.Servidor{}, fallo.Nuevo(502, "No se pudo conectar con esa URL")
	}

	var identidad identidadPlex
	err = c.Plex.JSON(ctx, base, "/identity",
		plex.Opciones{Token: token, Plazo: plazoIdentidadManual}, &identidad)
	identificador := ""
	if err == nil {
		identificador = identidad.MediaContainer.MachineIdentifier
	}
	if identificador == "" {
		return plex.Servidor{}, fallo.Nuevo(502, "El servidor no se identificó correctamente")
	}

	return plex.Servidor{
		BaseURI:   base,
		Token:     token,
		Nombre:    "Servidor manual",
		MachineID: identificador,
	}, nil
}

// soloOrigen dice si uri se queda en esquema, host y puerto, con barras finales
// como mucho. Con un camino, una query, un fragmento o credenciales, las rutas
// de Plex que se le pegan detrás pedirían otra URL.
func soloOrigen(uri string) bool {
	if strings.ContainsAny(uri, "?#") {
		return false
	}
	u, err := url.Parse(uri)
	return err == nil && u.Hostname() != "" && u.User == nil && strings.Trim(u.EscapedPath(), "/") == ""
}

// servidorPendiente es la rama de los servidores ofrecidos en signin (server.js
// 698-713).
func (c *Rutas) servidorPendiente(ctx context.Context, s sesiones.Sesion, clientIdentifier string) (plex.Servidor, error) {
	if s.PendingToken == "" || s.PendingServers == nil {
		return plex.Servidor{}, fallo.Nuevo(401, "Primero inicia sesión")
	}
	var pendiente *sesiones.Pendiente
	for i := range s.PendingServers {
		if s.PendingServers[i].ClientIdentifier == clientIdentifier {
			pendiente = &s.PendingServers[i]
			break
		}
	}
	if pendiente == nil {
		return plex.Servidor{}, fallo.Nuevo(404, "Servidor no encontrado")
	}

	token := pendiente.AccessToken
	if token == "" {
		token = s.PendingToken
	}
	elegida, ok := c.Plex.ElegirConexion(ctx, pendiente.Connections, token)
	if !ok {
		return plex.Servidor{}, fallo.Nuevo(502, "Ninguna conexión al servidor de Plex funciona desde lauds")
	}
	machineID := elegida.MachineID
	if machineID == "" {
		machineID = pendiente.ClientIdentifier
	}
	return plex.Servidor{
		BaseURI:   strings.TrimRight(elegida.URI, "/"),
		Token:     token,
		Nombre:    pendiente.Name,
		MachineID: machineID,
	}, nil
}

// salir equivale a POST /api/auth/signout (server.js 720-725).
func (c *Rutas) salir(w http.ResponseWriter, r *http.Request, _ web.Params) error {
	if s, ok := c.Sesiones.Obtener(r); ok {
		c.Sesiones.Borrar(s.ID)
	}
	c.Sesiones.BorrarCookie(w)
	web.EnviarJSON(w, 200, respuestaOK{OK: true}, nil)
	return nil
}

// meta equivale a GET /api/meta (server.js 727-752). Esta ruta nunca responde
// un error: los fallos de Plex van en sectionsError con 200. Solo lee la sesión
// de la cookie: sin ella contesta signedIn false y no crea ninguna, porque es la
// primera petición de cualquiera que llegue.
func (c *Rutas) meta(w http.ResponseWriter, r *http.Request, _ web.Params) error {
	s, _ := c.Sesiones.Obtener(r)
	respuesta := respuestaMeta{
		App:         version.Nombre,
		Version:     version.Numero,
		SignedIn:    s.Server != nil && s.Server.BaseURI != "",
		User:        s.User,
		Capacidades: c.Capacidades,
	}
	if respuesta.SignedIn {
		respuesta.Server = &servidorPublico{Name: s.Server.Nombre, MachineID: s.Server.MachineID}
		lista, err := c.secciones(r.Context(), *s.Server)
		if err != nil {
			respuesta.SectionsError = err.Error()
		} else {
			respuesta.Sections = lista
		}
	}
	web.EnviarJSON(w, 200, respuesta, nil)
	return nil
}

// secciones pide /library/sections y devuelve las bibliotecas de música
// (server.js 737-746).
func (c *Rutas) secciones(ctx context.Context, servidor plex.Servidor) ([]seccion, error) {
	var datos seccionesPlex
	if err := c.Plex.JSON(ctx, servidor.BaseURI, "/library/sections",
		plex.Opciones{Token: servidor.Token, Plazo: plazoSecciones}, &datos); err != nil {
		return nil, err
	}
	if datos.MediaContainer == nil {
		return nil, fallo.Nuevo(502, "Respuesta de Plex no es JSON")
	}

	traductor := c.Ajustes.Leer().Traductor()
	lista := make([]seccion, 0)
	for _, d := range datos.MediaContainer.Directory {
		if textoDe(d.Type) != "artist" {
			continue
		}
		rutas := make([]string, 0, len(d.Location))
		for _, u := range d.Location {
			rutas = append(rutas, traductor.LocalOIgual(textoDe(u.Path)))
		}
		lista = append(lista, seccion{
			ID:        numeroDe(d.Key),
			Title:     textoDe(d.Title),
			Locations: rutas,
		})
	}
	return lista, nil
}

// leerAjustes equivale a GET /api/ajustes (server.js 760-763).
func (c *Rutas) leerAjustes(w http.ResponseWriter, r *http.Request, _ web.Params) error {
	if _, err := c.Sesiones.Servidor(r); err != nil {
		return err
	}
	web.EnviarJSON(w, 200, c.Ajustes.Leer(), nil)
	return nil
}

// cambiarAjustes equivale a PUT /api/ajustes (server.js 765-776).
func (c *Rutas) cambiarAjustes(w http.ResponseWriter, r *http.Request, _ web.Params) error {
	if _, err := c.Sesiones.Servidor(r); err != nil {
		return err
	}

	var recibido json.RawMessage
	if err := web.LeerJSON(r, &recibido); err != nil {
		return err
	}
	if len(recibido) == 0 {
		recibido = json.RawMessage("{}")
	}
	nuevos, err := c.Ajustes.Cambiar(recibido)
	if err != nil {
		return err
	}
	web.EnviarJSON(w, 200, nuevos, nil)
	return nil
}

// leerObjeto lee un cuerpo JSON que tiene que ser un objeto (o venir vacío),
// como readJsonBody (server.js 579-585) más la desestructuración de las rutas.
func leerObjeto(r *http.Request, destino any) error {
	var crudo json.RawMessage
	if err := web.LeerJSON(r, &crudo); err != nil {
		return err
	}
	if len(crudo) == 0 {
		return nil
	}
	if string(crudo) == "null" {
		return fallo.Nuevo(400, "JSON inválido")
	}
	if err := json.Unmarshal(crudo, destino); err != nil {
		return fallo.Nuevo(400, "JSON inválido")
	}
	return nil
}

// textoDe convierte un campo crudo de Plex en texto. Solo un texto JSON vale;
// cualquier otra cosa (nil, null, número, booleano, lista u objeto) da "".
func textoDe(crudo json.RawMessage) string {
	if len(crudo) == 0 || crudo[0] != '"' {
		return ""
	}
	var texto string
	if err := json.Unmarshal(crudo, &texto); err != nil {
		return ""
	}
	return texto
}

// numeroDe es el +d.key de JavaScript limitado a enteros: si el crudo es un
// texto se recorta con js.Recortar y se analiza en base 10; si no, se analiza su
// contenido tal cual. Cualquier cosa que no sea un entero da 0.
func numeroDe(crudo json.RawMessage) int64 {
	texto := string(crudo)
	if len(crudo) > 0 && crudo[0] == '"' {
		var cadena string
		if err := json.Unmarshal(crudo, &cadena); err != nil {
			return 0
		}
		texto = js.Recortar(cadena)
	}
	n, err := strconv.ParseInt(texto, 10, 64)
	if err != nil {
		return 0
	}
	return n
}
