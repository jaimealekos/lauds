// El almacén de la lista de emisoras y carpetas de radio.
//
// Los datos viven en `DATA_DIR/radio/emisoras.json`, con la forma
// {"carpetas":[...],"emisoras":[...]}. `Cargar` lo lee al arrancar: sin fichero
// deja la lista vacía y, si el JSON está roto, aparta el fichero como
// `<ruta>.roto-<AAAAMMDD-HHMMSS>` para empezar de cero sin perder lo anterior;
// si falla la lectura, devuelve el error sin tocar el fichero. El `Almacen`
// guarda la lista en memoria y la reescribe entera
// con `disco.GuardarJSON` en cada cambio, siempre bajo el mutex: así una
// escritura fallida no deja la memoria a medias (solo se asigna si el guardado
// fue bien).
//
// `ahora` es el reloj del almacén. `Cargar` lo deja en `time.Now`; las pruebas
// del mismo paquete lo sustituyen por un reloj fijo para que `Alta` sea
// determinista (no hay constructor `CargarCon` justamente por eso).
package emisoras

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"lauds/modules/lauds/servidor/disco"
	"lauds/modules/lauds/servidor/fallo"
)

// Emisora es una emisora de la lista. Los campos opcionales van con omitempty
// para que el JSON guardado solo lleve lo que se sabe.
type Emisora struct {
	ID          string  `json:"id"` // 12 cifras hex al azar (crypto/rand)
	Nombre      string  `json:"nombre"`
	URL         string  `json:"url"`
	UUID        string  `json:"uuid,omitempty"` // Radio Browser
	Web         string  `json:"web,omitempty"`
	Pais        string  `json:"pais,omitempty"`
	Codec       string  `json:"codec,omitempty"`   // "mp3" | "aac" | ""
	Bitrate     int     `json:"bitrate,omitempty"` // kbps
	HLS         bool    `json:"hls,omitempty"`
	Carpeta     string  `json:"carpeta,omitempty"`
	Volumen     float64 `json:"volumen"`           // 0.05..1
	Favicon     string  `json:"favicon,omitempty"` // URL de logo conocida (catálogo o lista importada)
	Logo        string  `json:"logo,omitempty"`    // fichero en DATA_DIR/radio/logos, o ""
	LogoManual  bool    `json:"logoManual,omitempty"`
	LogoIntento int64   `json:"logoIntento,omitempty"` // unix s del último intento automático
	LogoVer     int64   `json:"logoVer,omitempty"`     // unix s del último guardado del logo
	Color       string  `json:"color,omitempty"`       // "#rrggbb"
	Caida       bool    `json:"caida,omitempty"`
	Comprobada  int64   `json:"comprobada,omitempty"` // unix s
	Renovada    int64   `json:"renovada,omitempty"`   // unix s en que se renovó sola la URL
	URLAnterior string  `json:"urlAnterior,omitempty"`
	Alta        int64   `json:"alta"` // unix s
}

// Lista es el contenido entero del fichero. Al serializar, Carpetas y Emisoras
// nunca son null.
type Lista struct {
	Carpetas []string  `json:"carpetas"` // orden de las carpetas
	Emisoras []Emisora `json:"emisoras"` // orden de la lista
}

// Nueva son los datos con los que se crea una emisora desde la API.
type Nueva struct {
	Nombre, URL, UUID, Web, Pais, Codec, Carpeta, Favicon string
	Bitrate                                               int
	HLS                                                   bool
}

// Cambios son los campos editables de una emisora; nil es «no lo toques».
type Cambios struct {
	Nombre  *string
	URL     *string
	Carpeta *string
	Volumen *float64
}

// MaxEmisoras es el tope de emisoras de la lista.
const MaxEmisoras = 500

// Límites de las reglas del contrato.
const (
	maxURLCaracteres = 2048
	maxNombreRunas   = 120
	maxCarpetaRunas  = 60
)

// Mensajes exactos de los fallos (los ve quien usa lauds).
const (
	mensajeURL        = "La URL tiene que empezar por http:// o https:// y llevar un servidor"
	mensajeNombre     = "El nombre no puede quedar vacío"
	mensajeVolumen    = "El volumen tiene que estar entre 0,05 y 1"
	mensajeNoEsta     = "Esa emisora ya no está en tu lista"
	mensajeOrden      = "El orden no cuadra con la lista: recarga la página y vuelve a intentarlo"
	mensajeSinCarpeta = "Esa carpeta ya no existe"
)

// PlantillaRepetida y PlantillaTope son los dos 409 de la lista de emisoras,
// exportados para que la API los responda con el mismo texto (el primero ya
// antes de probar la URL).
const (
	PlantillaRepetida = "Esa emisora ya está en tu lista como «%s»"
	PlantillaTope     = "Ya tienes %d emisoras, que es el máximo: quita alguna antes de añadir otra"
)

// Almacen guarda la lista en memoria y en `ruta`. El mutex protege la lista y
// la escritura: dos cambios seguidos no se pisan en disco.
type Almacen struct {
	mu    sync.Mutex
	ruta  string
	lista Lista
	ahora func() time.Time
}

// Cargar lee `ruta`. Sin fichero devuelve la lista vacía y aviso "". Un fichero
// con JSON roto se aparta como `<ruta>.roto-<AAAAMMDD-HHMMSS>` y se devuelve la
// lista vacía con el aviso correspondiente. Un error de E/S (distinto de «no
// existe») no es corrupción: no se aparta el fichero ni se arranca vacío —el
// usuario vería su lista borrada—, sino que se devuelve el error para que no se
// siga con una lista vacía.
func Cargar(ruta string) (*Almacen, string, error) {
	lista := Lista{Carpetas: []string{}, Emisoras: []Emisora{}}

	datos, err := os.ReadFile(ruta)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nuevoAlmacen(ruta, lista), "", nil
		}
		return nil, "", err
	}

	var leida Lista
	if err := json.Unmarshal(datos, &leida); err != nil {
		almacen, aviso := apartar(ruta, lista, err.Error())
		return almacen, aviso, nil
	}
	if leida.Carpetas == nil {
		leida.Carpetas = []string{}
	}
	if leida.Emisoras == nil {
		leida.Emisoras = []Emisora{}
	}
	return nuevoAlmacen(ruta, leida), "", nil
}

// Leer devuelve una copia profunda de la lista (GET /api/radio).
func (a *Almacen) Leer() Lista {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.copiaLista()
}

// Obtener devuelve la emisora con ese id.
func (a *Almacen) Obtener(id string) (Emisora, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	i := a.indice(id)
	if i < 0 {
		return Emisora{}, false
	}
	return a.lista.Emisoras[i], true
}

// Crear añade una emisora nueva (POST /api/radio/emisoras). Valida la URL, la
// repetición y el tope, genera el id y el `Alta`, y guarda.
func (a *Almacen) Crear(n Nueva) (Emisora, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	urlLimpia, normalizada, err := validarURL(n.URL)
	if err != nil {
		return Emisora{}, err
	}
	if existente, repetida := a.buscarNormalizada(normalizada, -1); repetida {
		return Emisora{}, repetidaError(existente.Nombre)
	}
	if len(a.lista.Emisoras) >= MaxEmisoras {
		return Emisora{}, fallo.Nuevo(409, fmt.Sprintf(PlantillaTope, MaxEmisoras))
	}

	id, err := nuevoID()
	if err != nil {
		return Emisora{}, err
	}

	carpeta := limpiarCarpeta(n.Carpeta)
	nombre := recortarNombre(n.Nombre)
	if nombre == "" {
		nombre = nombrePorDefecto(urlLimpia)
	}
	emisora := Emisora{
		ID:      id,
		Nombre:  nombre,
		URL:     urlLimpia,
		UUID:    n.UUID,
		Web:     n.Web,
		Pais:    n.Pais,
		Codec:   n.Codec,
		Bitrate: n.Bitrate,
		HLS:     n.HLS,
		Carpeta: carpeta,
		Volumen: 1,
		Favicon: n.Favicon,
		Alta:    a.ahora().Unix(),
	}

	lista := a.copiaLista()
	lista.Emisoras = append(lista.Emisoras, emisora)
	lista.Carpetas = conCarpeta(lista.Carpetas, carpeta)
	if err := disco.GuardarJSON(a.ruta, lista); err != nil {
		return Emisora{}, err
	}
	a.lista = lista
	return emisora, nil
}

// Cambiar aplica los campos no nulos de `c` (PUT /api/radio/emisoras/:id).
func (a *Almacen) Cambiar(id string, c Cambios) (Emisora, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	i := a.indice(id)
	if i < 0 {
		return Emisora{}, fallo.Nuevo(404, mensajeNoEsta)
	}

	lista := a.copiaLista()
	emisora := &lista.Emisoras[i]

	if c.Nombre != nil {
		nombre := recortarNombre(*c.Nombre)
		if nombre == "" {
			return Emisora{}, fallo.Nuevo(400, mensajeNombre)
		}
		emisora.Nombre = nombre
	}

	if c.URL != nil {
		urlLimpia, normalizada, err := validarURL(*c.URL)
		if err != nil {
			return Emisora{}, err
		}
		if existente, repetida := a.buscarNormalizada(normalizada, i); repetida {
			return Emisora{}, repetidaError(existente.Nombre)
		}
		if normalizada != normalizarURL(emisora.URL) {
			// URL distinta: lo comprobado de la anterior ya no vale. También se
			// sueltan el UUID y el HLS, para que la curación no machaque una URL
			// puesta a mano con los datos de la emisora vieja.
			emisora.Caida = false
			emisora.Comprobada = 0
			emisora.Codec = ""
			emisora.Bitrate = 0
			emisora.HLS = false
			emisora.UUID = ""
		}
		emisora.URL = urlLimpia
	}

	if c.Carpeta != nil {
		emisora.Carpeta = limpiarCarpeta(*c.Carpeta)
		lista.Carpetas = conCarpeta(lista.Carpetas, emisora.Carpeta)
	}

	if c.Volumen != nil {
		volumen := *c.Volumen
		if volumen < 0.05 || volumen > 1 {
			return Emisora{}, fallo.Nuevo(400, mensajeVolumen)
		}
		emisora.Volumen = volumen
	}

	if err := disco.GuardarJSON(a.ruta, lista); err != nil {
		return Emisora{}, err
	}
	a.lista = lista
	return *emisora, nil
}

// Quitar saca la emisora de la lista y devuelve la quitada
// (DELETE /api/radio/emisoras/:id).
func (a *Almacen) Quitar(id string) (Emisora, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	i := a.indice(id)
	if i < 0 {
		return Emisora{}, fallo.Nuevo(404, mensajeNoEsta)
	}

	lista := a.copiaLista()
	quitada := lista.Emisoras[i]
	lista.Emisoras = append(lista.Emisoras[:i], lista.Emisoras[i+1:]...)
	if err := disco.GuardarJSON(a.ruta, lista); err != nil {
		return Emisora{}, err
	}
	a.lista = lista
	return quitada, nil
}

// Ordenar fija el orden de las emisoras y de las carpetas (PUT /api/radio/orden).
func (a *Almacen) Ordenar(ids []string, carpetas []string) (Lista, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if !esPermutacion(a.lista.Emisoras, ids) {
		return Lista{}, fallo.Nuevo(400, mensajeOrden)
	}

	limpias := make([]string, 0, len(carpetas))
	vistas := make(map[string]bool, len(carpetas))
	for _, c := range carpetas {
		nombre := limpiarCarpeta(c)
		if nombre == "" {
			continue
		}
		if vistas[nombre] {
			return Lista{}, fallo.Nuevo(400, mensajeOrden)
		}
		vistas[nombre] = true
		limpias = append(limpias, nombre)
	}
	for _, e := range a.lista.Emisoras {
		if e.Carpeta != "" && !vistas[e.Carpeta] {
			return Lista{}, fallo.Nuevo(400, mensajeOrden)
		}
	}

	porID := make(map[string]Emisora, len(a.lista.Emisoras))
	for _, e := range a.lista.Emisoras {
		porID[e.ID] = e
	}
	nuevas := make([]Emisora, 0, len(ids))
	for _, id := range ids {
		nuevas = append(nuevas, porID[id])
	}

	lista := Lista{Carpetas: limpias, Emisoras: nuevas}
	if err := disco.GuardarJSON(a.ruta, lista); err != nil {
		return Lista{}, err
	}
	a.lista = lista
	return a.copiaLista(), nil
}

// RenombrarCarpeta renombra, fusiona o quita una carpeta
// (PUT /api/radio/carpetas). `nueva` vacía la quita; si coincide con otra
// existente, las fusiona.
func (a *Almacen) RenombrarCarpeta(vieja, nueva string) (Lista, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	pos := indiceCarpeta(a.lista.Carpetas, strings.TrimSpace(vieja))
	if pos < 0 {
		return Lista{}, fallo.Nuevo(404, mensajeSinCarpeta)
	}

	lista := a.copiaLista()
	destino := limpiarCarpeta(nueva)
	if destino == "" {
		lista.Carpetas = append(lista.Carpetas[:pos], lista.Carpetas[pos+1:]...)
	} else if destino != a.lista.Carpetas[pos] {
		if otra := indiceCarpeta(lista.Carpetas, destino); otra >= 0 {
			// Ya existe: se fusiona y desaparece la vieja.
			lista.Carpetas = append(lista.Carpetas[:pos], lista.Carpetas[pos+1:]...)
		} else {
			lista.Carpetas[pos] = destino
		}
	}
	for i := range lista.Emisoras {
		if lista.Emisoras[i].Carpeta == a.lista.Carpetas[pos] {
			lista.Emisoras[i].Carpeta = destino
		}
	}

	if err := disco.GuardarJSON(a.ruta, lista); err != nil {
		return Lista{}, err
	}
	a.lista = lista
	return a.copiaLista(), nil
}

// Anotar aplica `f` a la emisora `id` y guarda: lo usa el servidor para logo,
// color, caída, comprobación y renovación. `f` no debe cambiar el ID.
func (a *Almacen) Anotar(id string, f func(*Emisora)) (Emisora, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	i := a.indice(id)
	if i < 0 {
		return Emisora{}, fallo.Nuevo(404, mensajeNoEsta)
	}

	lista := a.copiaLista()
	f(&lista.Emisoras[i])
	if err := disco.GuardarJSON(a.ruta, lista); err != nil {
		return Emisora{}, err
	}
	a.lista = lista
	return lista.Emisoras[i], nil
}

// AnotarLogo fija el logo de una emisora (`nombre` no vacío) o lo quita (`""`),
// y sella `LogoVer` con el momento del cambio para que las rutas y la caché del
// navegador sepan cuándo cambió. `manual` distingue el logo puesto a mano del
// automático.
func (a *Almacen) AnotarLogo(id, nombre, color string, manual bool) (Emisora, error) {
	return a.Anotar(id, func(e *Emisora) {
		e.Logo = nombre
		e.Color = color
		e.LogoManual = manual
		if nombre == "" {
			e.LogoVer = 0
		} else {
			e.LogoVer = a.ahora().Unix()
		}
	})
}

// BuscarPorURL devuelve la emisora con esa URL, comparando normalizada.
func (a *Almacen) BuscarPorURL(url string) (Emisora, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	objetivo := normalizarURL(url)
	for _, e := range a.lista.Emisoras {
		if normalizarURL(e.URL) == objetivo {
			return e, true
		}
	}
	return Emisora{}, false
}

// nuevoAlmacen arma el almacén con la lista leída y el reloj real.
func nuevoAlmacen(ruta string, lista Lista) *Almacen {
	return &Almacen{ruta: ruta, lista: lista, ahora: time.Now}
}

// apartar renombra el fichero ilegible y devuelve el almacén vacío con el aviso.
func apartar(ruta string, lista Lista, motivo string) (*Almacen, string) {
	destino := ruta + ".roto-" + time.Now().Format("20060102-150405")
	if err := os.Rename(ruta, destino); err != nil {
		// Aun sin poder apartarlo, se arranca con la lista vacía.
		return nuevoAlmacen(ruta, lista), fmt.Sprintf(
			"emisoras.json: %s; no se ha podido apartar el fichero (%s) y se empieza con la lista vacía",
			motivo, err.Error())
	}
	return nuevoAlmacen(ruta, lista), fmt.Sprintf(
		"emisoras.json: %s; se ha apartado como %s y se empieza con la lista vacía", motivo, destino)
}

// copiaLista devuelve una copia profunda con las dos listas no nulas.
func (a *Almacen) copiaLista() Lista {
	carpetas := make([]string, len(a.lista.Carpetas))
	copy(carpetas, a.lista.Carpetas)
	emisoras := make([]Emisora, len(a.lista.Emisoras))
	copy(emisoras, a.lista.Emisoras)
	return Lista{Carpetas: carpetas, Emisoras: emisoras}
}

// indice devuelve la posición de la emisora o -1. Hay que tener el mutex.
func (a *Almacen) indice(id string) int {
	for i, e := range a.lista.Emisoras {
		if e.ID == id {
			return i
		}
	}
	return -1
}

// buscarNormalizada busca por URL normalizada saltándose `excepto` (para que
// una emisora no choque consigo misma al cambiar la URL). Hay que tener el
// mutex.
func (a *Almacen) buscarNormalizada(normalizada string, excepto int) (Emisora, bool) {
	for i, e := range a.lista.Emisoras {
		if i != excepto && normalizarURL(e.URL) == normalizada {
			return e, true
		}
	}
	return Emisora{}, false
}

// validarURL comprueba y recorta la URL, y devuelve también su forma
// normalizada para comparar.
func validarURL(cruda string) (string, string, error) {
	limpia := strings.TrimSpace(cruda)
	if utf8.RuneCountInString(limpia) > maxURLCaracteres {
		return "", "", fallo.Nuevo(400, mensajeURL)
	}
	u, err := url.Parse(limpia)
	if err != nil {
		return "", "", fallo.Nuevo(400, mensajeURL)
	}
	esquema := strings.ToLower(u.Scheme)
	if (esquema != "http" && esquema != "https") || u.Hostname() == "" {
		return "", "", fallo.Nuevo(400, mensajeURL)
	}
	return limpia, normalizarURL(limpia), nil
}

// normalizarURL deja esquema y host en minúsculas y quita el `/` final. Si no
// se puede analizar, devuelve el texto recortado tal cual.
func normalizarURL(cruda string) string {
	limpia := strings.TrimSpace(cruda)
	u, err := url.Parse(limpia)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return limpia
	}
	canonica := strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host) + u.RequestURI()
	return strings.TrimSuffix(canonica, "/")
}

// nombrePorDefecto saca el host de la URL sin `www.`.
func nombrePorDefecto(urlLimpia string) string {
	u, err := url.Parse(urlLimpia)
	if err != nil {
		return urlLimpia
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	if host == "" {
		return urlLimpia
	}
	return host
}

// recortarNombre recorta, quita saltos de línea (rompen M3U/PLS) y limita el
// nombre a maxNombreRunas.
func recortarNombre(nombre string) string {
	return truncarRunas(sinSaltos(strings.TrimSpace(nombre)), maxNombreRunas)
}

// limpiarCarpeta recorta, quita saltos de línea y limita a maxCarpetaRunas.
func limpiarCarpeta(carpeta string) string {
	return truncarRunas(sinSaltos(strings.TrimSpace(carpeta)), maxCarpetaRunas)
}

// sinSaltos quita los retornos de carro y los saltos de línea.
func sinSaltos(texto string) string {
	return strings.NewReplacer("\r", "", "\n", "").Replace(texto)
}

// truncarRunas corta el texto a `max` runas.
func truncarRunas(texto string, max int) string {
	if utf8.RuneCountInString(texto) <= max {
		return texto
	}
	return string([]rune(texto)[:max])
}

// conCarpeta añade la carpeta al final si no está (vacía no cuenta).
func conCarpeta(carpetas []string, carpeta string) []string {
	if carpeta == "" {
		return carpetas
	}
	for _, c := range carpetas {
		if c == carpeta {
			return carpetas
		}
	}
	return append(carpetas, carpeta)
}

// indiceCarpeta devuelve la posición de la carpeta o -1.
func indiceCarpeta(carpetas []string, nombre string) int {
	for i, c := range carpetas {
		if c == nombre {
			return i
		}
	}
	return -1
}

// esPermutacion indica si `ids` es exactamente una permutación de los ids
// existentes.
func esPermutacion(actuales []Emisora, ids []string) bool {
	if len(ids) != len(actuales) {
		return false
	}
	vistos := make(map[string]bool, len(ids))
	for _, id := range ids {
		if vistos[id] {
			return false
		}
		vistos[id] = true
	}
	for _, e := range actuales {
		if !vistos[e.ID] {
			return false
		}
	}
	return true
}

// nuevoID genera 12 cifras hex al azar con crypto/rand.
func nuevoID() (string, error) {
	var crudo [6]byte
	if _, err := rand.Read(crudo[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(crudo[:]), nil
}

// repetidaError es el 409 de URL repetida.
func repetidaError(nombre string) error {
	return fallo.Nuevo(409, fmt.Sprintf(PlantillaRepetida, nombre))
}
