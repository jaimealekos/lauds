// Registro en memoria de las sesiones de reproducción abiertas.
package playback

import (
	"crypto/rand"
	"encoding/hex"
	"sort"
	"sync"
	"time"
)

// Session es una reproducción abierta de una parte de un elemento.
type Session struct {
	ID          string // 32 caracteres hex aleatorios (crypto/rand), lo pone Add
	ItemID      string // id del modelo del elemento
	RatingKey   string // id nativo de Plex del elemento ("1441")
	PartID      string // id del modelo de la parte
	PartPath    string // ruta del fichero
	DurationMs  int64
	Plan        Plan
	PlexSession string // = ID cuando Plan.Mode == transcode; "" si no
	Scrobbled   bool   // ya se marcó como visto en esta sesión
	Created     time.Time
	LastUsed    time.Time
}

// Registry guarda las sesiones abiertas, con un tope y caducidad por inactividad.
type Registry struct {
	mu       sync.Mutex
	max      int
	ttl      time.Duration
	now      func() time.Time
	sessions map[string]*Session
}

// NewRegistry crea un registro con tope max y caducidad ttl. now nil = time.Now.
func NewRegistry(max int, ttl time.Duration, now func() time.Time) *Registry {
	if now == nil {
		now = time.Now
	}
	return &Registry{
		max:      max,
		ttl:      ttl,
		now:      now,
		sessions: make(map[string]*Session),
	}
}

// Add guarda s con un ID nuevo, Created y LastUsed, y devuelve también las
// sesiones expulsadas para que quien llama pare lo que tengan en marcha.
func (r *Registry) Add(s Session) (Session, []Session) {
	r.mu.Lock()
	defer r.mu.Unlock()

	now := r.now()
	var expelled []Session
	if r.max > 0 && len(r.sessions) >= r.max {
		expired := make([]Session, 0)
		for id, sess := range r.sessions {
			if r.isExpired(sess, now) {
				expired = append(expired, *sess)
				delete(r.sessions, id)
			}
		}
		sortSessions(expired)
		expelled = append(expelled, expired...)

		for len(r.sessions) >= r.max {
			id := oldestID(r.sessions)
			if id == "" {
				break
			}
			expelled = append(expelled, *r.sessions[id])
			delete(r.sessions, id)
		}
	}

	id := r.newID()
	s.ID = id
	s.Created = now
	s.LastUsed = now
	if s.Plan.Mode == ModeTranscode {
		s.PlexSession = id
	} else {
		s.PlexSession = ""
	}
	stored := s
	r.sessions[id] = &stored
	return stored, expelled
}

// Get devuelve la sesión y marca LastUsed. Una sesión caducada no se devuelve
// aunque Expire no haya pasado todavía.
func (r *Registry) Get(id string) (Session, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	sess, ok := r.sessions[id]
	if !ok {
		return Session{}, false
	}
	now := r.now()
	if r.isExpired(sess, now) {
		return Session{}, false
	}
	sess.LastUsed = now
	return *sess, true
}

// Update aplica fn a la sesión con ese id.
func (r *Registry) Update(id string, fn func(*Session)) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	sess, ok := r.sessions[id]
	if !ok {
		return false
	}
	fn(sess)
	return true
}

// Remove quita la sesión y la devuelve.
func (r *Registry) Remove(id string) (Session, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	sess, ok := r.sessions[id]
	if !ok {
		return Session{}, false
	}
	delete(r.sessions, id)
	return *sess, true
}

// Expire quita y devuelve las sesiones que llevan más de ttl sin usarse.
func (r *Registry) Expire() []Session {
	r.mu.Lock()
	defer r.mu.Unlock()

	now := r.now()
	var expired []Session
	for id, sess := range r.sessions {
		if r.isExpired(sess, now) {
			expired = append(expired, *sess)
			delete(r.sessions, id)
		}
	}
	sortSessions(expired)
	return expired
}

func (r *Registry) isExpired(s *Session, now time.Time) bool {
	return now.Sub(s.LastUsed) > r.ttl
}

func (r *Registry) newID() string {
	for {
		var b [16]byte
		if _, err := rand.Read(b[:]); err != nil {
			panic("playback: no se pudo generar el id de sesión: " + err.Error())
		}
		id := hex.EncodeToString(b[:])
		if _, exists := r.sessions[id]; !exists {
			return id
		}
	}
}

func oldestID(sessions map[string]*Session) string {
	var bestID string
	var best *Session
	for id, sess := range sessions {
		if best == nil {
			best, bestID = sess, id
			continue
		}
		if sess.LastUsed.Before(best.LastUsed) ||
			(sess.LastUsed.Equal(best.LastUsed) &&
				(sess.Created.Before(best.Created) ||
					(sess.Created.Equal(best.Created) && id < bestID))) {
			best, bestID = sess, id
		}
	}
	return bestID
}

func sortSessions(sessions []Session) {
	sort.Slice(sessions, func(i, j int) bool {
		a, b := sessions[i], sessions[j]
		if !a.LastUsed.Equal(b.LastUsed) {
			return a.LastUsed.Before(b.LastUsed)
		}
		if !a.Created.Equal(b.Created) {
			return a.Created.Before(b.Created)
		}
		return a.ID < b.ID
	})
}
