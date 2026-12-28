// Escuchas: el navegador avisa y el servidor las anota en Plex.
//
// Plex solo apunta una reproducción cuando alguien se lo pide con
// /:/scrobble, y lauds sirve el audio directamente, así que la tabla
// metadata_item_views —la única fuente de escuchas de laudstats— se queda
// quieta. El navegador detecta cuándo una pista cuenta y manda POST
// /api/escucha; aquí se exige sesión, se evita repetir una misma pasada y se
// llama a Plex con el token de esa sesión. Un fallo de Plex no tumba la
// música: se devuelve 502 y el registro dice qué pasó, sin token ni query.
package registro

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"sync"
	"time"

	"lauds/modules/lauds/servidor/fallo"
	"lauds/modules/lauds/servidor/laudstats/tiempo"
	"lauds/modules/lauds/servidor/plex"
	"lauds/modules/lauds/servidor/sesiones"
	"lauds/modules/lauds/servidor/web"
)

// Ruta es la ruta HTTP del módulo. Vive fuera de /api/laudstats/ a propósito:
// así funciona aunque el almacén de laudstats no cargue y no la tapa el
// comodín /api/laudstats/:resto que responde 503.
const Ruta = "/api/escucha"

// RutaTiempo es donde el navegador avisa de los segundos de música oídos en
// lauds. Vive, como Ruta, fuera de montarLaudstats.
const RutaTiempo = "/api/escucha/tiempo"

// segundosMaximosPorAviso es lo máximo que se suma de una vez al tiempo de
// escucha de lauds (una hora: el navegador avisa cada minuto y al pausar).
const segundosMaximosPorAviso = 3600

// identificadorPlex es el identifier que Plex espera al anotar una escucha.
const identificadorPlex = "com.plexapp.plugins.library"

// Vidas de las marcas de idempotencia y tope del mapa de pasadas.
const (
	// vidaEnCurso es lo que se considera viva una llamada a Plex en marcha.
	vidaEnCurso = 30 * time.Second
	// vidaHecha es lo que se recuerda una pasada ya anotada.
	vidaHecha = 6 * time.Hour
	// maxPasadas es el tope del mapa: al pasarlo se poda.
	maxPasadas = 4096
)

// Peticion es el cuerpo de POST /api/escucha.
type Peticion struct {
	Key int64  `json:"key"` // ratingKey de la pista (modelo.Pista.Clave)
	ID  string `json:"id"`  // identificador de la pasada, para no repetirla
}

// reID es la forma válida del identificador de una pasada.
var reID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// Estados de una pasada en el mapa de idempotencia.
const (
	enCurso = iota
	hecha
)

// estadoPasada es lo que se recuerda de una pasada: si Plex ya la anotó y
// cuándo se marcó, para poder caducarla.
type estadoPasada struct {
	estado int
	en     time.Time
}

// Indice es lo que registro necesita de la caché del índice: apuntar una
// escucha para que se parchee sin reconstruirlo. Lo cumple *indice.Almacen.
type Indice interface {
	ApuntarEscucha(servidor plex.Servidor, clavePista int64, en int64)
}

// Rutas atiende POST /api/escucha exigiendo sesión de lauds.
type Rutas struct {
	Plex     *plex.Cliente
	Sesiones *sesiones.Almacen
	// Indice es la caché del índice que se parchea con la escucha. Puede ser
	// nil (las pruebas o un montaje sin índice): entonces no se apunta.
	Indice Indice
	// Tiempo es el almacén del tiempo oído en lauds. nil = la ruta responde
	// 503 y el resto de lauds sigue igual.
	Tiempo *tiempo.Almacen

	mu      sync.Mutex
	pasadas map[string]estadoPasada
}

// Nuevo crea las rutas.
func Nuevo(p *plex.Cliente, s *sesiones.Almacen) *Rutas {
	return &Rutas{Plex: p, Sesiones: s, pasadas: make(map[string]estadoPasada)}
}

// Registrar apunta POST /api/escucha. Montar lo llama fuera de
// montarLaudstats, para que no dependa de que el almacén de laudstats cargue.
func (r *Rutas) Registrar(e *web.Enrutador) {
	e.Registrar(http.MethodPost, Ruta, r.atender)
	e.Registrar(http.MethodPost, RutaTiempo, r.atenderTiempo)
}

// atender valida la petición, evita repetir una pasada y pide a Plex que la
// anote.
func (r *Rutas) atender(w http.ResponseWriter, req *http.Request, p web.Params) error {
	servidor, err := r.Sesiones.Servidor(req)
	if err != nil {
		return err
	}
	var pet Peticion
	if err := web.LeerJSON(req, &pet); err != nil {
		return err
	}
	if pet.Key <= 0 {
		return fallo.Nuevo(http.StatusBadRequest, "Falta el ratingKey de la pista")
	}
	if !reID.MatchString(pet.ID) {
		return fallo.Nuevo(http.StatusBadRequest, "El identificador de la pasada no es válido")
	}

	if !r.empezarPasada(pet.ID) {
		web.EnviarJSON(w, http.StatusOK, map[string]any{"ok": true, "duplicada": true}, nil)
		return nil
	}
	// El momento se toma ANTES de llamar a Plex: es cuándo sonó de verdad, no
	// cuándo terminó el scrobble.
	en := time.Now().UnixMilli()
	if err := r.anotar(req.Context(), servidor, pet.Key); err != nil {
		// Si se fue quien pidió, se deja la marca: un reenvío con el mismo id
		// responde duplicada en vez de volver a llamar a Plex.
		if req.Context().Err() == nil {
			r.olvidar(pet.ID)
		}
		return err
	}
	if r.Indice != nil {
		r.Indice.ApuntarEscucha(servidor, pet.Key, en)
	}
	r.marcarHecha(pet.ID)
	web.EnviarJSON(w, http.StatusOK, map[string]any{"ok": true}, nil)
	return nil
}

// atenderTiempo es POST /api/escucha/tiempo: el navegador avisa de los
// segundos de música oídos en lauds y se suman al almacén del tiempo.
func (r *Rutas) atenderTiempo(w http.ResponseWriter, req *http.Request, _ web.Params) error {
	s, ok := r.Sesiones.Obtener(req)
	if !ok || s.User == nil {
		return fallo.Nuevo(http.StatusUnauthorized, "Sesión no iniciada")
	}
	if r.Tiempo == nil {
		return fallo.Nuevo(http.StatusServiceUnavailable, "El tiempo de escucha no está disponible")
	}
	var cuerpo struct {
		Segundos int64 `json:"segundos"`
	}
	if err := web.LeerJSON(req, &cuerpo); err != nil {
		return err
	}
	if cuerpo.Segundos < 1 || cuerpo.Segundos > segundosMaximosPorAviso {
		return fallo.Nuevo(http.StatusBadRequest, fmt.Sprintf("Los segundos tienen que estar entre 1 y %d", segundosMaximosPorAviso))
	}
	if err := r.Tiempo.Sumar(s.User.Username, time.Now(), cuerpo.Segundos); err != nil {
		log.Printf("[registro] no se pudo guardar el tiempo de escucha: %v", err)
		return fallo.Nuevo(http.StatusInternalServerError, "No se pudo guardar el tiempo de escucha")
	}
	web.Enviar(w, http.StatusNoContent, nil, nil)
	return nil
}

// anotar pide a Plex la reproducción. El token viaja en la cabecera, la
// respuesta no se analiza y los fallos se registran sin token ni query.
func (r *Rutas) anotar(ctx context.Context, servidor plex.Servidor, key int64) error {
	ruta := "/:/scrobble?key=" + strconv.FormatInt(key, 10) + "&identifier=" + identificadorPlex
	resp, err := r.Plex.Pedir(ctx, servidor.BaseURI, ruta, plex.Opciones{Token: servidor.Token})
	if err != nil {
		log.Printf("[registro] no se pudo anotar la escucha %d: %v", key, err)
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		log.Printf("[registro] Plex %d al anotar la escucha %d", resp.StatusCode, key)
		return fallo.Nuevo(http.StatusBadGateway, "Plex no anotó la escucha")
	}
	return nil
}

// empezarPasada marca la pasada como en curso. Devuelve false si ya estaba en
// curso o hecha y no ha caducado, que es lo que responde «duplicada».
func (r *Rutas) empezarPasada(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	ahora := time.Now()
	if e, ok := r.pasadas[id]; ok && !caducada(e, ahora) {
		return false
	}
	r.pasadas[id] = estadoPasada{estado: enCurso, en: ahora}
	r.podar(ahora)
	return true
}

// marcarHecha anota que Plex aceptó la pasada.
func (r *Rutas) marcarHecha(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pasadas[id] = estadoPasada{estado: hecha, en: time.Now()}
}

// olvidar borra la marca para que un reintento vuelva a valer.
func (r *Rutas) olvidar(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.pasadas, id)
}

// caducada dice si una marca ya no protege: una llamada en curso de hace más
// de 30 s se considera muerta y una pasada hecha caduca a las 6 h.
func caducada(e estadoPasada, ahora time.Time) bool {
	if e.estado == hecha {
		return ahora.Sub(e.en) > vidaHecha
	}
	return ahora.Sub(e.en) > vidaEnCurso
}

// podar deja el mapa en su tope: primero tira las caducadas y, si aún sobran,
// las más viejas.
func (r *Rutas) podar(ahora time.Time) {
	if len(r.pasadas) <= maxPasadas {
		return
	}
	for id, e := range r.pasadas {
		if caducada(e, ahora) {
			delete(r.pasadas, id)
		}
	}
	if len(r.pasadas) <= maxPasadas {
		return
	}
	ids := make([]string, 0, len(r.pasadas))
	for id := range r.pasadas {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return r.pasadas[ids[i]].en.Before(r.pasadas[ids[j]].en) })
	for _, id := range ids[:len(r.pasadas)-maxPasadas] {
		delete(r.pasadas, id)
	}
}
