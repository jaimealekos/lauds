// Plex falso en memoria para las pruebas de identidad: modela pistas, discos,
// playlists y colecciones y atiende las rutas que usa el módulo modificando su
// estado. Nada sale a la red.
package identidad

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	"lauds/modules/lauds/servidor/edicion/plexed"
	"lauds/modules/lauds/servidor/plex"
)

// pistaFalsa es una pista de Plex.
type pistaFalsa struct {
	clave     int64
	disco     int64
	fichero   string
	estrellas float64
	resumen   string
	guid      string
}

// discoFalso es un álbum de Plex.
type discoFalso struct {
	clave       int64
	titulo      string
	estrellas   float64
	resumen     string
	addedAt     int64
	updatedAt   int64
	colecciones map[int64]bool
}

// elemLista es un elemento de una playlist.
type elemLista struct {
	id    int64
	pista int64
}

// listaFalsa es una playlist.
type listaFalsa struct {
	clave int64
	smart bool
	items []elemLista
}

// coleccionFalsa es una colección de la sección.
type coleccionFalsa struct {
	clave  int64
	titulo string
}

// plexFalso es el Plex de mentira.
type plexFalso struct {
	srv      *httptest.Server
	servidor plex.Servidor
	seccion  int64

	mu            sync.Mutex
	pistas        map[int64]*pistaFalsa
	discos        map[int64]*discoFalso
	listas        map[int64]*listaFalsa
	colecciones   map[int64]*coleccionFalsa
	ordenDiscos   []int64
	ordenListas   []int64
	ordenCols     []int64
	siguienteItem int64
	escrituras    []string

	// falloPlaylists, falloItems y falloMove hacen que esas rutas devuelvan ese
	// estado en vez de su respuesta normal.
	falloPlaylists int
	falloItems     int
	falloMove      int
}

// nuevoPlexFalso levanta el servidor y devuelve el Plex de pruebas.
func nuevoPlexFalso(t *testing.T) *plexFalso {
	t.Helper()
	p := &plexFalso{
		pistas:        map[int64]*pistaFalsa{},
		discos:        map[int64]*discoFalso{},
		listas:        map[int64]*listaFalsa{},
		colecciones:   map[int64]*coleccionFalsa{},
		siguienteItem: 1000,
		seccion:       1,
	}
	p.srv = httptest.NewServer(http.HandlerFunc(p.manejar))
	t.Cleanup(p.srv.Close)
	p.servidor = plex.Servidor{
		BaseURI:   p.srv.URL,
		Token:     "TOKEN-SECRETO",
		Nombre:    "Servidor",
		MachineID: "m1",
	}
	return p
}

// nuevo devuelve el acceso a Plex del módulo.
func (p *plexFalso) nuevo() *plexed.Plex {
	return plexed.Nuevo(plex.Nuevo("id-prueba"))
}

// ponPista añade o reemplaza una pista.
func (p *plexFalso) ponPista(pi pistaFalsa) {
	p.mu.Lock()
	defer p.mu.Unlock()
	copia := pi
	p.pistas[pi.clave] = &copia
}

// ponDisco añade o reemplaza un disco.
func (p *plexFalso) ponDisco(d discoFalso) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if d.colecciones == nil {
		d.colecciones = map[int64]bool{}
	}
	copia := d
	if _, ok := p.discos[d.clave]; !ok {
		p.ordenDiscos = append(p.ordenDiscos, d.clave)
	}
	p.discos[d.clave] = &copia
}

// ponLista añade o reemplaza una playlist.
func (p *plexFalso) ponLista(l listaFalsa) {
	p.mu.Lock()
	defer p.mu.Unlock()
	copia := l
	copia.items = append([]elemLista(nil), l.items...)
	if _, ok := p.listas[l.clave]; !ok {
		p.ordenListas = append(p.ordenListas, l.clave)
	}
	p.listas[l.clave] = &copia
}

// ponColeccion añade o reemplaza una colección.
func (p *plexFalso) ponColeccion(c coleccionFalsa) {
	p.mu.Lock()
	defer p.mu.Unlock()
	copia := c
	if _, ok := p.colecciones[c.clave]; !ok {
		p.ordenCols = append(p.ordenCols, c.clave)
	}
	p.colecciones[c.clave] = &copia
}

// borrarDisco quita el disco y sus pistas, como tras un escaneo que pierde las
// claves.
func (p *plexFalso) borrarDisco(clave int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.discos, clave)
	for _, pi := range p.pistas {
		if pi.disco == clave {
			delete(p.pistas, pi.clave)
		}
	}
}

// estadoPista devuelve una copia de la pista, o false.
func (p *plexFalso) estadoPista(clave int64) (pistaFalsa, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	pi, ok := p.pistas[clave]
	if !ok {
		return pistaFalsa{}, false
	}
	return *pi, true
}

// estadoDisco devuelve una copia del disco, o false.
func (p *plexFalso) estadoDisco(clave int64) (discoFalso, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	d, ok := p.discos[clave]
	if !ok {
		return discoFalso{}, false
	}
	return *d, true
}

// itemsDeLista devuelve los elementos de la playlist.
func (p *plexFalso) itemsDeLista(clave int64) []elemLista {
	p.mu.Lock()
	defer p.mu.Unlock()
	l, ok := p.listas[clave]
	if !ok {
		return nil
	}
	return append([]elemLista(nil), l.items...)
}

// listaDeEscrituras devuelve las rutas de escritura, en orden.
func (p *plexFalso) listaDeEscrituras() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.escrituras...)
}

// manejar atiende una petición según su método y su ruta.
func (p *plexFalso) manejar(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	ruta := r.URL.Path
	switch {
	case r.Method == "PUT" && ruta == "/:/rate":
		p.ratear(w, r)
	case r.Method == "PUT" && strings.HasPrefix(ruta, "/library/metadata/"):
		p.fijarResumen(w, r)
	case r.Method == "GET" && strings.HasSuffix(ruta, "/children"):
		p.hijos(w, r)
	case r.Method == "GET" && strings.HasPrefix(ruta, "/library/metadata/"):
		p.disco(w, r)
	case r.Method == "GET" && strings.HasSuffix(ruta, "/collections"):
		p.coleccionesDeSeccion(w, r)
	case r.Method == "GET" && strings.Contains(ruta, "/all"):
		p.recientes(w, r)
	case r.Method == "GET" && ruta == "/playlists":
		p.playlists(w, r)
	case r.Method == "PUT" && strings.Contains(ruta, "/library/collections/"):
		p.anadirAColeccion(w, r)
	case r.Method == "GET" && strings.HasSuffix(ruta, "/items"):
		p.items(w, r)
	case r.Method == "PUT" && strings.HasSuffix(ruta, "/items"):
		p.anadirAPlaylist(w, r)
	case r.Method == "PUT" && strings.HasSuffix(ruta, "/move"):
		p.moverEnPlaylist(w, r)
	case r.Method == "DELETE" && strings.Contains(ruta, "/playlists/"):
		p.quitarDePlaylist(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (p *plexFalso) disco(w http.ResponseWriter, r *http.Request) {
	clave, ok := segmento(r.URL.Path, "/library/metadata/", "")
	if !ok {
		http.NotFound(w, r)
		return
	}
	d, ok := p.discos[clave]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	metadata := map[string]any{
		"ratingKey":  d.clave,
		"title":      d.titulo,
		"userRating": d.estrellas,
		"summary":    d.resumen,
	}
	cols := []map[string]any{}
	ids := make([]int64, 0, len(d.colecciones))
	for id := range d.colecciones {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		if c, ok := p.colecciones[id]; ok {
			cols = append(cols, map[string]any{"tag": c.titulo})
		}
	}
	metadata["Collection"] = cols
	escribirJSON(w, map[string]any{"MediaContainer": map[string]any{"Metadata": []any{metadata}}})
}

func (p *plexFalso) hijos(w http.ResponseWriter, r *http.Request) {
	clave, ok := segmento(r.URL.Path, "/library/metadata/", "/children")
	if !ok {
		http.NotFound(w, r)
		return
	}
	if _, ok := p.discos[clave]; !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	metadata := []any{}
	claves := make([]int64, 0)
	for k, pi := range p.pistas {
		if pi.disco == clave {
			claves = append(claves, k)
		}
	}
	sort.Slice(claves, func(i, j int) bool { return claves[i] < claves[j] })
	for _, k := range claves {
		pi := p.pistas[k]
		metadata = append(metadata, map[string]any{
			"ratingKey":   pi.clave,
			"title":       "t" + strconv.FormatInt(pi.clave, 10),
			"index":       1,
			"parentIndex": 1,
			"userRating":  pi.estrellas,
			"summary":     pi.resumen,
			"guid":        pi.guid,
			"Media": []any{map[string]any{
				"Part": []any{map[string]any{"file": pi.fichero}},
			}},
		})
	}
	escribirJSON(w, map[string]any{"MediaContainer": map[string]any{"Metadata": metadata}})
}

func (p *plexFalso) coleccionesDeSeccion(w http.ResponseWriter, r *http.Request) {
	metadata := []any{}
	for _, id := range p.ordenCols {
		c := p.colecciones[id]
		metadata = append(metadata, map[string]any{"ratingKey": c.clave, "title": c.titulo})
	}
	escribirJSON(w, map[string]any{"MediaContainer": map[string]any{"Metadata": metadata}})
}

func (p *plexFalso) recientes(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if titulo := q.Get("title"); titulo != "" {
		metadata := []any{}
		for _, id := range p.ordenDiscos {
			d := p.discos[id]
			if d != nil && strings.Contains(d.titulo, titulo) {
				metadata = append(metadata, map[string]any{"ratingKey": d.clave, "title": d.titulo})
			}
		}
		escribirJSON(w, map[string]any{"MediaContainer": map[string]any{"Metadata": metadata}})
		return
	}
	campo := "addedAt"
	if _, hay := q["updatedAt>>"]; hay {
		campo = "updatedAt"
	}
	desde, _ := strconv.ParseInt(q.Get(campo+">>"), 10, 64)
	metadata := []any{}
	for _, id := range p.ordenDiscos {
		d := p.discos[id]
		if d == nil {
			continue
		}
		valor := d.addedAt
		if campo == "updatedAt" {
			valor = d.updatedAt
		}
		if valor >= desde {
			metadata = append(metadata, map[string]any{"ratingKey": d.clave, campo: valor})
		}
	}
	escribirJSON(w, map[string]any{"MediaContainer": map[string]any{"Metadata": metadata}})
}

func (p *plexFalso) playlists(w http.ResponseWriter, r *http.Request) {
	if p.falloPlaylists != 0 {
		w.WriteHeader(p.falloPlaylists)
		return
	}
	metadata := []any{}
	for _, id := range p.ordenListas {
		l := p.listas[id]
		metadata = append(metadata, map[string]any{
			"ratingKey": l.clave,
			"title":     "L" + strconv.FormatInt(l.clave, 10),
			"smart":     l.smart,
			"leafCount": len(l.items),
		})
	}
	escribirJSON(w, map[string]any{"MediaContainer": map[string]any{"Metadata": metadata}})
}

func (p *plexFalso) items(w http.ResponseWriter, r *http.Request) {
	if p.falloItems != 0 {
		w.WriteHeader(p.falloItems)
		return
	}
	clave, ok := segmento(r.URL.Path, "/playlists/", "/items")
	if !ok {
		http.NotFound(w, r)
		return
	}
	l, ok := p.listas[clave]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	metadata := []any{}
	for _, it := range l.items {
		metadata = append(metadata, map[string]any{"ratingKey": it.pista, "playlistItemID": it.id})
	}
	escribirJSON(w, map[string]any{"MediaContainer": map[string]any{"Metadata": metadata}})
}

func (p *plexFalso) anadirAPlaylist(w http.ResponseWriter, r *http.Request) {
	clave, ok := segmento(r.URL.Path, "/playlists/", "/items")
	if !ok {
		http.NotFound(w, r)
		return
	}
	l, ok := p.listas[clave]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	pista := pistaDeURI(r.URL.Query().Get("uri"))
	p.siguienteItem++
	l.items = append(l.items, elemLista{id: p.siguienteItem, pista: pista})
	p.escrituras = append(p.escrituras, r.Method+" "+r.URL.RequestURI())
	escribirJSON(w, map[string]any{"MediaContainer": map[string]any{}})
}

func (p *plexFalso) moverEnPlaylist(w http.ResponseWriter, r *http.Request) {
	if p.falloMove != 0 {
		w.WriteHeader(p.falloMove)
		return
	}
	// /playlists/<k>/items/<id>/move
	partes := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(partes) != 5 {
		http.NotFound(w, r)
		return
	}
	clave, err1 := strconv.ParseInt(partes[1], 10, 64)
	id, err2 := strconv.ParseInt(partes[3], 10, 64)
	if err1 != nil || err2 != nil {
		http.NotFound(w, r)
		return
	}
	l, ok := p.listas[clave]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	destino, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	var mover elemLista
	encontrado := false
	nuevos := make([]elemLista, 0, len(l.items))
	for _, it := range l.items {
		if it.id == id {
			mover = it
			encontrado = true
			continue
		}
		nuevos = append(nuevos, it)
	}
	if !encontrado {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	p.escrituras = append(p.escrituras, r.Method+" "+r.URL.RequestURI())
	if destino == 0 {
		l.items = append([]elemLista{mover}, nuevos...)
		return
	}
	pos := -1
	for i, it := range nuevos {
		if it.id == destino {
			pos = i
			break
		}
	}
	if pos < 0 {
		l.items = nuevos
		return
	}
	reordenada := make([]elemLista, 0, len(nuevos)+1)
	reordenada = append(reordenada, nuevos[:pos+1]...)
	reordenada = append(reordenada, mover)
	reordenada = append(reordenada, nuevos[pos+1:]...)
	l.items = reordenada
}

func (p *plexFalso) quitarDePlaylist(w http.ResponseWriter, r *http.Request) {
	// /playlists/<k>/items/<id>
	partes := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(partes) != 4 {
		http.NotFound(w, r)
		return
	}
	clave, err1 := strconv.ParseInt(partes[1], 10, 64)
	id, err2 := strconv.ParseInt(partes[3], 10, 64)
	if err1 != nil || err2 != nil {
		http.NotFound(w, r)
		return
	}
	l, ok := p.listas[clave]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	existe := false
	for _, it := range l.items {
		existe = existe || it.id == id
	}
	if !existe {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	nuevos := make([]elemLista, 0, len(l.items))
	for _, it := range l.items {
		if it.id != id {
			nuevos = append(nuevos, it)
		}
	}
	l.items = nuevos
	p.escrituras = append(p.escrituras, r.Method+" "+r.URL.RequestURI())
	escribirJSON(w, map[string]any{"MediaContainer": map[string]any{}})
}

func (p *plexFalso) anadirAColeccion(w http.ResponseWriter, r *http.Request) {
	clave, ok := segmento(r.URL.Path, "/library/collections/", "/items")
	if !ok {
		http.NotFound(w, r)
		return
	}
	c, ok := p.colecciones[clave]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	disco := pistaDeURI(r.URL.Query().Get("uri"))
	if d, ok := p.discos[disco]; ok {
		if d.colecciones == nil {
			d.colecciones = map[int64]bool{}
		}
		d.colecciones[c.clave] = true
	}
	p.escrituras = append(p.escrituras, r.Method+" "+r.URL.RequestURI())
	escribirJSON(w, map[string]any{"MediaContainer": map[string]any{}})
}

func (p *plexFalso) ratear(w http.ResponseWriter, r *http.Request) {
	clave, _ := strconv.ParseInt(r.URL.Query().Get("key"), 10, 64)
	valor := 0.0
	if rating := r.URL.Query().Get("rating"); rating != "-1" && rating != "" {
		valor, _ = strconv.ParseFloat(rating, 64)
	}
	if pi, ok := p.pistas[clave]; ok {
		pi.estrellas = valor
	} else if d, ok := p.discos[clave]; ok {
		d.estrellas = valor
	} else {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	p.escrituras = append(p.escrituras, r.Method+" "+r.URL.RequestURI())
	escribirJSON(w, map[string]any{"MediaContainer": map[string]any{}})
}

func (p *plexFalso) fijarResumen(w http.ResponseWriter, r *http.Request) {
	clave, ok := segmento(r.URL.Path, "/library/metadata/", "")
	if !ok {
		http.NotFound(w, r)
		return
	}
	valor := r.URL.Query().Get("summary.value")
	if pi, ok := p.pistas[clave]; ok {
		pi.resumen = valor
	} else if d, ok := p.discos[clave]; ok {
		d.resumen = valor
	} else {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	p.escrituras = append(p.escrituras, r.Method+" "+r.URL.RequestURI())
	escribirJSON(w, map[string]any{"MediaContainer": map[string]any{}})
}

// segmento saca el entero entre prefijo y sufijo de la ruta.
func segmento(ruta, prefijo, sufijo string) (int64, bool) {
	if !strings.HasPrefix(ruta, prefijo) || !strings.HasSuffix(ruta, sufijo) {
		return 0, false
	}
	s := strings.TrimSuffix(strings.TrimPrefix(ruta, prefijo), sufijo)
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

// pistaDeURI saca la clave del último componente de una uri server://…
func pistaDeURI(uri string) int64 {
	i := strings.LastIndexByte(uri, '/')
	if i < 0 {
		return 0
	}
	n, _ := strconv.ParseInt(uri[i+1:], 10, 64)
	return n
}

// escribirJSON vuelca v como JSON.
func escribirJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}
