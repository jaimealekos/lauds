// Sesiones de quien usa lauds: la cookie gbsid, los datos de la cuenta y del
// servidor Plex elegido, en memoria y en sessions.json.
//
// Los dos servidores (Node y Go) comparten sessions.json, así que el formato y
// los nombres de campo son los del JavaScript. El toque de cada petición se
// hace solo en memoria: guardar en cada petición reescribiría el fichero sin
// parar. Del guardado periódico se encarga Vigilar.
package sesiones

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"lauds/modules/lauds/servidor/disco"
	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/js"
	"lauds/modules/lauds/servidor/plex"
)

const (
	// NombreCookie es el nombre de la cookie de sesión.
	NombreCookie = "gbsid"
	// EdadMaxima es SESSION_MAX_AGE_S: 180 días.
	EdadMaxima = 180 * 24 * time.Hour
	// IntervaloGuardado es el periodo del setInterval de Node.
	IntervaloGuardado = 2 * time.Second
)

// edadMaximaSegundos es la EdadMaxima expresada como la espera el Max-Age de la
// cookie, para no repetir la cuenta.
const edadMaximaSegundos = int64(EdadMaxima / time.Second)

// reCookie es la expresión de Node para sacar el identificador de la cookie. Su
// \s es el de JavaScript, así que se usa js.ClaseEspacio y nunca el de Go.
var reCookie = regexp.MustCompile(`(?:^|;` + js.ClaseEspacio + `*)` + NombreCookie + `=([A-Za-z0-9_-]+)`)

// Usuario son los datos de la cuenta que viajan en la sesión.
type Usuario struct {
	Username string `json:"username"`
	Email    string `json:"email"`
	Thumb    string `json:"thumb"`
	UUID     string `json:"uuid,omitempty"`
}

// Pendiente es un servidor ofrecido al entrar, antes de elegirlo.
type Pendiente struct {
	Name             string          `json:"name"`
	ClientIdentifier string          `json:"clientIdentifier"`
	AccessToken      string          `json:"accessToken"`
	Connections      []plex.Conexion `json:"connections"`
}

// Sesion es una sesión completa, tal y como se guarda en sessions.json.
type Sesion struct {
	ID             string         `json:"id"`
	CreatedAt      int64          `json:"createdAt"`
	TouchedAt      int64          `json:"touchedAt"`
	User           *Usuario       `json:"user,omitempty"`
	Server         *plex.Servidor `json:"server,omitempty"`
	PendingToken   string         `json:"pendingToken,omitempty"`
	PendingServers []Pendiente    `json:"pendingServers,omitempty"`
	PendingPIN     *plex.PIN      `json:"pendingPin,omitempty"`
	AccountToken   string         `json:"accountToken,omitempty"`
}

// Almacen guarda las sesiones en memoria y sabe volcarlas a sessions.json.
type Almacen struct {
	ruta      string
	ahora     func() int64
	intervalo time.Duration
	// CookieSegura añade «; Secure» a la Set-Cookie: solo con HTTPS en todos
	// los clientes.
	CookieSegura bool

	mu         sync.Mutex
	sesiones   map[string]*Sesion
	sucio      bool
	escribirMu sync.Mutex
}

// Cargar lee el fichero de sesiones. Nunca falla: lo que no se pueda leer se
// pierde con un aviso en el registro. Un fichero ausente es simplemente un
// almacén vacío, sin aviso.
func Cargar(ruta string) *Almacen {
	a := &Almacen{
		ruta:      ruta,
		ahora:     func() int64 { return time.Now().UnixMilli() },
		intervalo: IntervaloGuardado,
		sesiones:  make(map[string]*Sesion),
	}
	datos, err := os.ReadFile(ruta)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			log.Printf("[sesiones] no se pudo leer %s: %v", ruta, err)
		}
		return a
	}
	var crudo map[string]json.RawMessage
	if err := json.Unmarshal(datos, &crudo); err != nil || crudo == nil {
		if err == nil {
			err = errors.New("no es un objeto JSON")
		}
		log.Printf("[sesiones] no se pudo leer %s: %v", ruta, err)
		return a
	}
	descartadas := 0
	for clave, valor := range crudo {
		var s *Sesion
		if err := json.Unmarshal(valor, &s); err != nil || s == nil {
			descartadas++
			continue
		}
		if s.ID == "" {
			s.ID = clave
		}
		a.sesiones[clave] = s
	}
	if descartadas > 0 {
		log.Printf("[sesiones] descartadas %d sesiones ilegibles de %s", descartadas, ruta)
	}
	return a
}

// DescartarSinCuenta borra las sesiones sin cuenta verificada: las que no
// tienen User o las que lo tienen sin UUID. La llama Montar tras Cargar, para
// que al migrar a la versión con propietario nadie herede una sesión antigua.
func (a *Almacen) DescartarSinCuenta() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	descartadas := 0
	for id, s := range a.sesiones {
		if s.User == nil || s.User.UUID == "" {
			delete(a.sesiones, id)
			descartadas++
		}
	}
	if descartadas > 0 {
		a.sucio = true
	}
	return descartadas
}

// DescartarAjenas borra las sesiones cuya cuenta no es uuid. Sin uuid (la
// instalación todavía no tiene dueño) no descarta nada. La llama Montar después
// de DescartarSinCuenta, para que al atar la instalación a una cuenta no
// sobrevivan sesiones de otras que entraron antes.
func (a *Almacen) DescartarAjenas(uuid string) int {
	if uuid == "" {
		return 0
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	descartadas := 0
	for id, s := range a.sesiones {
		if s.User == nil || s.User.UUID != uuid {
			delete(a.sesiones, id)
			descartadas++
		}
	}
	if descartadas > 0 {
		a.sucio = true
	}
	return descartadas
}

// Obtener equivale a getSession: saca el identificador de la cookie y devuelve
// una copia de la sesión, con el toque al día. La copia es profunda para que
// quien la modifique no toque lo guardado. La sesión caducada se borra y marca
// cambios; el toque, en cambio, no se persiste.
func (a *Almacen) Obtener(r *http.Request) (Sesion, bool) {
	cabecera := strings.Join(r.Header.Values("Cookie"), "; ")
	coincidencia := reCookie.FindStringSubmatch(cabecera)
	if coincidencia == nil {
		return Sesion{}, false
	}
	id := coincidencia[1]

	a.mu.Lock()
	defer a.mu.Unlock()
	s, ok := a.sesiones[id]
	if !ok {
		return Sesion{}, false
	}
	ahora := a.ahora()
	if ahora-s.TouchedAt > EdadMaxima.Milliseconds() {
		delete(a.sesiones, id)
		a.sucio = true
		return Sesion{}, false
	}
	s.TouchedAt = ahora
	return copiar(*s), true
}

// Asegurar equivale a ensureSession: la sesión de la cookie o una nueva con su
// Set-Cookie.
func (a *Almacen) Asegurar(w http.ResponseWriter, r *http.Request) Sesion {
	if s, ok := a.Obtener(r); ok {
		return s
	}
	id := nuevoID()
	ahora := a.ahora()
	s := &Sesion{ID: id, CreatedAt: ahora, TouchedAt: ahora}
	a.mu.Lock()
	a.sesiones[id] = s
	a.sucio = true
	copia := copiar(*s)
	a.mu.Unlock()

	cookie := NombreCookie + "=" + id + "; Path=/; HttpOnly; SameSite=Lax; Max-Age=" +
		strconv.FormatInt(edadMaximaSegundos, 10)
	if a.CookieSegura {
		cookie += "; Secure"
	}
	w.Header().Set("Set-Cookie", cookie)
	return copia
}

// Actualizar aplica cambiar a la sesión guardada. cambiar recibe el puntero de
// la sesión almacenada, así que no debe guardarlo fuera ni hacer entrada/salida
// con el cerrojo cogido. Devuelve false si la sesión ya no existe.
func (a *Almacen) Actualizar(id string, cambiar func(*Sesion)) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	s, ok := a.sesiones[id]
	if !ok {
		return false
	}
	cambiar(s)
	a.sucio = true
	return true
}

// Borrar quita la sesión id. Si no existe, no hay nada que hacer.
func (a *Almacen) Borrar(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.sesiones[id]; ok {
		delete(a.sesiones, id)
		a.sucio = true
	}
}

// Servidor equivale a requireServer(getSession(req)): devuelve una copia del
// servidor Plex elegido o el 401 de siempre si no hay ninguno configurado.
func (a *Almacen) Servidor(r *http.Request) (plex.Servidor, error) {
	s, ok := a.Obtener(r)
	if !ok || s.Server == nil || s.Server.BaseURI == "" {
		return plex.Servidor{}, fallo.Nuevo(401, "Sesión sin servidor Plex configurado")
	}
	return *s.Server, nil
}

// BorrarCookie pone la Set-Cookie que caduca la cookie (signout).
func (a *Almacen) BorrarCookie(w http.ResponseWriter) {
	cookie := NombreCookie + "=; Path=/; HttpOnly; SameSite=Lax; Max-Age=0"
	if a.CookieSegura {
		cookie += "; Secure"
	}
	w.Header().Set("Set-Cookie", cookie)
}

// Guardar escribe ya si hubo cambios desde la última escritura. Coge primero el
// cerrojo de escritura, de modo que dos Guardar no se cruzan, y después el del
// mapa, que solo se mantiene mientras se codifica y se lee o pone la marca de
// cambios. Antes purga las caducadas, que de otro modo solo se borran si vuelve
// su cookie. Si la escritura falla, vuelve a marcar cambios para reintentarlo.
func (a *Almacen) Guardar() error {
	a.escribirMu.Lock()
	defer a.escribirMu.Unlock()

	a.mu.Lock()
	a.purgarCaducadas()
	if !a.sucio {
		a.mu.Unlock()
		return nil
	}
	datos, err := json.Marshal(a.sesiones)
	if err != nil {
		a.mu.Unlock()
		return err
	}
	a.sucio = false
	a.mu.Unlock()

	if err := disco.EscribirAtomico(a.ruta, datos); err != nil {
		a.mu.Lock()
		a.sucio = true
		a.mu.Unlock()
		return err
	}
	return nil
}

// purgarCaducadas borra las sesiones caducadas y marca cambios si había alguna.
// Se llama con a.mu cogido.
func (a *Almacen) purgarCaducadas() {
	ahora := a.ahora()
	for id, s := range a.sesiones {
		if ahora-s.TouchedAt > EdadMaxima.Milliseconds() {
			delete(a.sesiones, id)
			a.sucio = true
		}
	}
}

// Vigilar guarda cada intervalo si hubo cambios, hasta que ctx termine; al
// terminar guarda por última vez y vuelve. Un fallo de guardado se registra y
// se reintenta en el siguiente tic; Node, en cambio, se caía.
func (a *Almacen) Vigilar(ctx context.Context) {
	ticker := time.NewTicker(a.intervalo)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			a.guardarYRegistrar()
			return
		case <-ticker.C:
			a.guardarYRegistrar()
		}
	}
}

// guardarYRegistrar es el Guardar de Vigilar: registra el fallo con la ruta,
// nunca un identificador ni un token, y deja que el siguiente tic reintente.
func (a *Almacen) guardarYRegistrar() {
	if err := a.Guardar(); err != nil {
		log.Printf("[sesiones] no se pudo guardar %s: %v", a.ruta, err)
	}
}

// nuevoID son 24 bytes de azar en base64url sin relleno: los 32 caracteres de
// Node. crypto/rand.Read de Go 1.27 nunca devuelve error.
func nuevoID() string {
	var buf [24]byte
	_, _ = rand.Read(buf[:])
	return base64.RawURLEncoding.EncodeToString(buf[:])
}

// copiar devuelve una copia profunda de la sesión: los punteros y las listas que
// salen al exterior son nuevos, de modo que modificarlos no cambia lo guardado.
func copiar(s Sesion) Sesion {
	copia := s
	if s.User != nil {
		usuario := *s.User
		copia.User = &usuario
	}
	if s.Server != nil {
		servidor := *s.Server
		copia.Server = &servidor
	}
	if s.PendingPIN != nil {
		pin := *s.PendingPIN
		copia.PendingPIN = &pin
	}
	if s.PendingServers != nil {
		copia.PendingServers = make([]Pendiente, len(s.PendingServers))
		for i, pendiente := range s.PendingServers {
			copia.PendingServers[i] = pendiente
			if pendiente.Connections != nil {
				conexiones := make([]plex.Conexion, len(pendiente.Connections))
				copy(conexiones, pendiente.Connections)
				copia.PendingServers[i].Connections = conexiones
			}
		}
	}
	return copia
}
